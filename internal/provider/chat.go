// Package provider adapts model APIs to one streaming interface: OpenAI Chat
// Completions, OpenAI Responses (including the ChatGPT sign-in) and Anthropic
// Messages. Each adapter implements only the subset the runtime needs.
package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Sanidhya14321/goh/internal/core"
)

const maxResponse = 16 << 20

// MaxRequestBytes is the largest encoded request goh sends to any provider.
const MaxRequestBytes = maxResponse

var ErrConnection = errors.New("provider connection failed")
var ErrInterrupted = errors.New("interrupted stream: missing finish or DONE")

// ErrRejectedOutput marks a reply the provider refused while generating it,
// such as a malformed or unknown tool call that Groq validates server-side
// (tool_use_failed). Nothing was executed and sampling differs on each
// attempt, so the request can simply be sent again.
var ErrRejectedOutput = errors.New("the provider rejected the model's output")

var errorIdentifier = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

// streamError reports an error object sent inside a stream. Only its short
// code and type identifiers are shown: messages can reflect request data.
func streamError(raw json.RawMessage) error {
	var body struct {
		Code any    `json:"code"`
		Type string `json:"type"`
	}
	json.Unmarshal(raw, &body)
	code, _ := body.Code.(string)
	var ids []string
	for _, id := range []string{code, body.Type} {
		if errorIdentifier.MatchString(id) {
			ids = append(ids, id)
		}
	}
	if code == "tool_use_failed" {
		return fmt.Errorf("%w: an invalid tool call (tool_use_failed)", ErrRejectedOutput)
	}
	if len(ids) == 0 {
		return errors.New("provider stream error")
	}
	return markBusy(fmt.Errorf("provider stream error (%s)", strings.Join(ids, ", ")), code, body.Type)
}

type FinishError struct{ Reason string }

func (e *FinishError) Error() string { return "provider finish reason: " + e.Reason }

type Client struct {
	Config core.Config
	HTTP   *http.Client
}

// streamIdle ends a request that has sent nothing for this long. There is no
// total timeout, so a long but live reply is never cut off. Five minutes
// leaves room for silent reasoning and local model loads before first byte.
var streamIdle = 5 * time.Minute

// idleBody re-arms the idle timer on every read that returns data.
type idleBody struct {
	io.Reader
	t *time.Timer
}

func (b idleBody) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	if n > 0 {
		b.t.Reset(streamIdle)
	}
	return n, err
}

func New(c core.Config) *Client {
	return &Client{Config: c, HTTP: &http.Client{}}
}
func (c *Client) Complete(ctx context.Context, messages []core.Message, tools []core.Tool, delta func(string)) (core.Reply, error) {
	if err := c.Config.ValidateProtocol(); err != nil {
		return core.Reply{}, err
	}
	endpoint, err := c.Config.ProviderEndpoint()
	if err != nil {
		return core.Reply{}, err
	}
	protocol := c.Config.EffectiveProtocol()
	chatGPT := protocol == core.ChatGPTProtocol
	responses := chatGPT || protocol == "openai_responses"
	key, err := c.Config.ProviderKey()
	if chatGPT {
		key, err = core.ChatGPTAccessToken(ctx)
	}
	if err != nil {
		return core.Reply{}, err
	}
	var b []byte
	var e error
	progress := core.ToolProgressSink(ctx)
	parse := func(r io.Reader, d func(string)) (core.Reply, error) { return parseChat(r, d, progress) }
	anthropic := protocol == "anthropic_messages"
	var body map[string]any
	if anthropic {
		b, e = EncodeAnthropic(c.Config, messages, tools)
		sink, progress := core.ReasoningSink(ctx), core.ToolProgressSink(ctx)
		parse = func(r io.Reader, d func(string)) (core.Reply, error) {
			return parseAnthropicStream(r, d, sink, progress)
		}
	} else if responses {
		b, e = encodeResponses(c.Config, messages, tools)
		sink, progress := core.ReasoningSink(ctx), core.ToolProgressSink(ctx)
		parse = func(r io.Reader, d func(string)) (core.Reply, error) {
			return parseResponsesStream(r, d, sink, progress)
		}
	} else {
		wire := chatWireMessages(messages, responsesRoute(c.Config))
		body = map[string]any{"model": c.Config.Model, "messages": wire, "stream": true, "stream_options": map[string]any{"include_usage": true}}
		if len(tools) > 0 {
			body["tools"] = tools
		}
		if c.Config.ReasoningEffort != "" {
			body["reasoning_effort"] = c.Config.ReasoningEffort
		}
		if parameter := c.Config.OutputParameter; parameter != "" {
			u, _ := url.Parse(endpoint)
			if parameter == "max_tokens" && u.Scheme == "https" && strings.EqualFold(u.Hostname(), "api.openai.com") {
				parameter = "max_completion_tokens"
			}
			body[parameter] = c.Config.OutputBudget
		}
		b, e = json.Marshal(body)
	}
	if e != nil {
		return core.Reply{}, e
	}
	if len(b) > maxResponse {
		return core.Reply{}, fmt.Errorf("provider request is %.1f MiB, over goh's 16 MiB request limit; nothing was sent. Run /compact, or attach fewer or smaller images", float64(len(b))/(1<<20))
	}
	if c.HTTP == nil {
		return core.Reply{}, errors.New("provider HTTP client unavailable")
	}
	// Redirects never forward prompts or credentials to an unselected endpoint.
	client := *c.HTTP
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	renewed, droppedCacheKey, droppedThinking := false, false, false
	sentReasoning := !anthropic && !responses && slices.ContainsFunc(messages, func(m core.Message) bool {
		return m.Reasoning+m.ReasoningContent != "" && m.ResponsesRoute == responsesRoute(c.Config)
	})
	var cancels []context.CancelFunc
	defer func() {
		for _, cancel := range cancels {
			cancel()
		}
	}()
	for attempt := 0; attempt < 3; attempt++ {
		// Each attempt gets its own idle watchdog; a stall surfaces as a
		// dropped stream (ErrInterrupted), which retry and failover handle.
		actx, cancel := context.WithCancel(ctx)
		cancels = append(cancels, cancel)
		idle := time.AfterFunc(streamIdle, cancel)
		req, e := http.NewRequestWithContext(actx, "POST", endpoint, bytes.NewReader(b))
		if e != nil {
			return core.Reply{}, errors.New("invalid provider request configuration")
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "text/event-stream")
		if anthropic {
			req.Header.Set("anthropic-version", "2023-06-01")
			if key != "" {
				req.Header.Set("x-api-key", key)
			}
		} else {
			if !responses {
				req.Header.Set("Accept", "text/event-stream, application/json")
			}
			if key != "" {
				req.Header.Set("Authorization", "Bearer "+key)
			}
			if responses && c.Config.CacheKey != "" && !droppedCacheKey {
				// The ChatGPT service routes requests with the same session_id
				// to the same prompt cache; prompt_cache_key alone rarely hit
				// (0 of 6 follow-up requests in a live probe, 3 of 4 with it).
				req.Header.Set("session_id", c.Config.CacheKey)
			}
		}
		resp, err := client.Do(req)
		retry := err != nil
		if err != nil {
			err = ErrConnection
		}
		delay := time.Duration(attempt+1) * 100 * time.Millisecond
		if err == nil {
			retry = resp.StatusCode == 429 || resp.StatusCode == 408 || resp.StatusCode >= 500
			if resp.StatusCode == 200 {
				mediaType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
				read := parse
				if !anthropic && !responses && mediaType == "application/json" {
					read = parseJSONCompletion
				}
				reply, e := read(idleBody{resp.Body, idle}, delta)
				idle.Stop()
				resp.Body.Close()
				if e == nil && (responses && len(reply.Message.ResponsesReasoning) != 0 || anthropic && len(reply.Message.AnthropicThinking) != 0 || reply.Message.Reasoning+reply.Message.ReasoningContent != "") {
					reply.Message.ResponsesRoute = responsesRoute(c.Config)
				}
				return reply, e
			}
			// Provider bodies can reflect credentials. Inspect only a bounded
			// structured capability error and never expose the body.
			if !anthropic && !responses && resp.StatusCode == 400 && attempt < 2 && body["stream_options"] != nil &&
				rejectsStreamOptions(resp.Body) {
				resp.Body.Close()
				delete(body, "stream_options")
				b, e = json.Marshal(body)
				if e != nil {
					return core.Reply{}, e
				}
				continue
			}
			// Some servers return reasoning but refuse it as input, and say
			// so in no standard way: any 400 gets one try without it.
			if sentReasoning && resp.StatusCode == 400 && attempt < 2 && !droppedThinking {
				resp.Body.Close()
				droppedThinking = true
				body["messages"] = chatWireMessages(messages, "")
				if b, e = json.Marshal(body); e != nil {
					return core.Reply{}, e
				}
				continue
			}
			// Current Claude models refuse a thinking block once anything
			// before it changed (compaction, masking, project files read
			// again on resume). Continue without the old thinking.
			if anthropic && resp.StatusCode == 400 && attempt < 2 && !droppedThinking && rejectsThinking(resp.Body) {
				resp.Body.Close()
				droppedThinking = true
				bare := append([]core.Message(nil), messages...)
				for i := range bare {
					bare[i].AnthropicThinking = nil
				}
				if b, e = EncodeAnthropic(c.Config, bare, tools); e != nil {
					return core.Reply{}, e
				}
				continue
			}
			// The ChatGPT preview rejects some standard fields; drop the
			// optional cache key once if it is named as unsupported.
			if responses && resp.StatusCode == 400 && attempt < 2 && c.Config.CacheKey != "" && !droppedCacheKey &&
				rejectsParam(resp.Body, "prompt_cache_key") {
				resp.Body.Close()
				droppedCacheKey = true
				cfg := c.Config
				cfg.CacheKey = ""
				if b, e = encodeResponses(cfg, messages, tools); e != nil {
					return core.Reply{}, e
				}
				continue
			}
			var limit, requested int
			var wait time.Duration
			if resp.StatusCode == 413 || resp.StatusCode == 429 {
				limit, requested, wait = requestCap(resp.Body)
			}
			resp.Body.Close()
			// A ChatGPT token can be revoked before its recorded expiry. A 401
			// means nothing was generated, so renew once and resend.
			if chatGPT && resp.StatusCode == 401 && !renewed {
				renewed = true
				if next, renewErr := core.RenewChatGPTAccessToken(ctx, key); renewErr == nil && next != "" {
					key = next
					attempt--
					continue
				}
			}
			failure := classifyHTTP(resp.StatusCode)
			failure.Limit, failure.Requested = limit, requested
			if failure.TooLarge() {
				// A rate limit smaller than the request itself (Groq states
				// "Limit 8000, Requested 19000") never clears by waiting.
				failure.Kind, failure.Retryable, retry = "request_too_large", false, false
			}
			delay = retryDelay(resp.StatusCode, resp.Header.Get("Retry-After"), attempt, delay)
			if resp.StatusCode == 429 && retry {
				if d, ok := parseRetryAfter(resp.Header.Get("Retry-After")); ok {
					wait = max(wait, d)
				}
				if wait > maxRateLimitWait {
					// A quota that resets in minutes or hours: retrying
					// within this request only spends the time.
					failure.Wait, retry = wait, false
				}
			}
			err = failure
		}
		if ctx.Err() != nil {
			return core.Reply{}, ctx.Err()
		}
		if !retry || attempt == 2 {
			return core.Reply{}, err
		}
		if notify := core.RetryNotifier(ctx); notify != nil {
			notify(core.RetryNotice{Attempt: attempt + 2, Max: 3, DelayMS: delay.Milliseconds(), Reason: err.Error()})
		}
		select {
		case <-ctx.Done():
			return core.Reply{}, ctx.Err()
		case <-time.After(delay):
		}
	}
	panic("unreachable")
}

type chunk struct {
	Error   json.RawMessage `json:"error"`
	Usage   *chatUsage      `json:"usage"`
	Choices []struct {
		Index int `json:"index"`
		Delta struct {
			Content *string `json:"content"`
			Refusal *string `json:"refusal"`
			// Servers name this field differently; some send both.
			Reasoning        string `json:"reasoning"`
			ReasoningContent string `json:"reasoning_content"`
			ToolCalls        []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Type     string `json:"type"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
		Finish *string `json:"finish_reason"`
	} `json:"choices"`
}

func Parse(r io.Reader, delta func(string)) (core.Reply, error) {
	return parseChat(r, delta, nil)
}

// parseChat is Parse that also reports tool calls as they are written to
// progress.
func parseChat(r io.Reader, delta func(string), progress func(core.ToolProgress)) (core.Reply, error) {
	tracker := &toolTracker{sink: progress}
	tracked := -1
	reply := core.Reply{Message: core.Message{Role: "assistant"}}
	calls := map[int]*core.Call{}
	var content, reasoning, reasoningContent strings.Builder
	total := 0
	finished := false
	done := false
	s := bufio.NewScanner(io.LimitReader(r, maxResponse+1))
	s.Buffer(make([]byte, 4096), 2<<20)
	var data []string
	consume := func() error {
		if len(data) == 0 {
			return nil
		}
		raw := strings.Join(data, "\n")
		data = nil
		if raw == "[DONE]" && !done {
			done = true
			return nil
		}
		if done {
			return errors.New("data after DONE")
		}
		if !utf8.ValidString(raw) {
			return errors.New("invalid UTF-8 stream")
		}
		var ch chunk
		if e := json.Unmarshal([]byte(raw), &ch); e != nil {
			return errors.New("invalid SSE JSON")
		}
		if len(ch.Error) > 0 && string(ch.Error) != "null" {
			return streamError(ch.Error)
		}
		if ch.Usage != nil {
			u := ch.Usage.Usage
			if d := ch.Usage.Details; d != nil && d.Cached >= 0 && d.Cached <= u.Prompt {
				u.CacheRead = d.Cached
			}
			reply.Usage = &u
		}
		if len(ch.Choices) > 1 {
			return errors.New("multiple choices unsupported")
		}
		for _, v := range ch.Choices {
			if v.Index != 0 {
				return errors.New("unsupported choice index")
			}
			if finished && (v.Delta.Content != nil || v.Delta.Refusal != nil || len(v.Delta.ToolCalls) > 0) {
				return errors.New("content after finish")
			}
			reasoning.WriteString(v.Delta.Reasoning)
			reasoningContent.WriteString(v.Delta.ReasoningContent)
			// A refusal is the model's reply, as in the non-streaming parser.
			for _, text := range []*string{v.Delta.Content, v.Delta.Refusal} {
				if text != nil {
					content.WriteString(*text)
					if delta != nil {
						delta(*text)
					}
				}
			}
			for _, part := range v.Delta.ToolCalls {
				if part.Index < 0 || part.Index >= 128 {
					return errors.New("tool index outside limit")
				}
				call := calls[part.Index]
				if call == nil {
					call = &core.Call{Index: part.Index, Type: "function"}
					calls[part.Index] = call
				}
				if part.Type != "" && part.Type != "function" {
					return errors.New("unsupported tool type")
				}
				// Some compatible servers repeat the whole id and name in every
				// chunk instead of sending them once; a repeat is not a new part.
				call.ID = joinPart(call.ID, part.ID)
				call.Function.Name = joinPart(call.Function.Name, part.Function.Name)
				call.Function.Arguments += part.Function.Arguments
				if part.Index != tracked && call.Function.Name != "" {
					tracked = part.Index
					tracker.start(call.Function.Name)
				}
				if part.Index == tracked {
					tracker.add(part.Function.Arguments)
				}
				if len(call.Function.Arguments) > 1<<20 || len(call.ID) > 512 || len(call.Function.Name) > 256 {
					return errors.New("tool payload limit")
				}
			}
			if v.Finish != nil {
				if finished {
					return errors.New("duplicate finish")
				}
				finished = true
				reply.Finish = *v.Finish
			}
		}
		return nil
	}
	for s.Scan() {
		line := s.Text()
		total += len(line) + 1
		if total > maxResponse {
			return reply, errors.New("stream exceeds byte limit")
		}
		if line == "" {
			if e := consume(); e != nil {
				return reply, e
			}
		} else if strings.HasPrefix(line, "data:") {
			data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	if e := s.Err(); e != nil {
		if errors.Is(e, bufio.ErrTooLong) {
			return reply, e
		}
		// A dropped or timed-out connection: an interrupted stream, which
		// retry_interrupted_streams may re-send, not a raw socket error.
		return reply, fmt.Errorf("provider stream read failed (connection dropped or timed out): %w", ErrInterrupted)
	}
	if len(data) > 0 {
		if e := consume(); e != nil {
			return reply, e
		}
	}
	if !finished || !done {
		return reply, ErrInterrupted
	}
	if reply.Finish != "stop" && reply.Finish != "tool_calls" {
		return reply, &FinishError{Reason: reply.Finish}
	}
	reply.Message.Content = content.String()
	reply.Message.Reasoning = reasoning.String()
	if reasoning.Len() == 0 {
		reply.Message.ReasoningContent = reasoningContent.String()
	}
	indices := make([]int, 0, len(calls))
	for i := range calls {
		indices = append(indices, i)
	}
	sort.Ints(indices)
	ids := map[string]bool{}
	for n, i := range indices {
		call := calls[i]
		if i != n || call.ID == "" || call.Function.Name == "" || ids[call.ID] {
			return reply, errors.New("invalid or duplicate tool identity")
		}
		ids[call.ID] = true
		reply.Message.ToolCalls = append(reply.Message.ToolCalls, *call)
	}
	if (len(calls) > 0) != (reply.Finish == "tool_calls") {
		return reply, errors.New("finish reason/tool-call mismatch")
	}
	return reply, nil
}

// chatWireMessages sends messages unchanged except user messages with images,
// whose content becomes text plus image_url parts, and reasoning, which only
// the route that produced it gets back.
func chatWireMessages(messages []core.Message, route string) []any {
	out := make([]any, len(messages))
	for i, m := range messages {
		if m.ResponsesRoute != route {
			m.Reasoning, m.ReasoningContent = "", ""
		}
		// Provider-specific state never reaches a Chat Completions request.
		m.AnthropicThinking, m.ResponsesReasoning, m.ResponsesRoute, m.Automatic = nil, nil, "", false
		if m.Role == "tool" {
			m.Content, _, _ = ToolResultText(m.Content) // "Error: " marks a failure here
		}
		if len(m.Images) == 0 {
			out[i] = m
			continue
		}
		parts := []any{map[string]any{"type": "text", "text": m.Content}}
		for _, img := range m.Images {
			parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]any{"url": img.DataURL()}})
		}
		out[i] = map[string]any{"role": m.Role, "content": parts}
	}
	return out
}

// chatUsage is Chat Completions usage, including cached prompt tokens.
type chatUsage struct {
	core.Usage
	Details *struct {
		Cached int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
}

// joinPart adds a streamed id or name fragment, ignoring a chunk that repeats
// the value already received.
func joinPart(have, part string) string {
	if part == "" || part == have {
		return have
	}
	return have + part
}

// retryDelay is how long to wait before resending after an HTTP failure.
// Rate limits (429) usually reset within a minute: waiting a few hundred
// milliseconds just spends the remaining attempts and fails a long run
// midway, so a 429 waits as long as Retry-After asks (up to 30s), or 2s and
// then 4s without one. Other statuses keep short waits (up to 5s).
// maxRateLimitWait is the longest reset a 429 may state and still be
// retried: beyond it the limit is a quota, not a burst.
const maxRateLimitWait = 2 * time.Minute

func retryDelay(status int, retryAfter string, attempt int, fallback time.Duration) time.Duration {
	limit := 5 * time.Second
	if status == 429 {
		limit = 30 * time.Second
		fallback = time.Duration(attempt+1) * 2 * time.Second
	}
	if d, ok := parseRetryAfter(retryAfter); ok {
		return min(d, limit)
	}
	return min(jitter(fallback), limit)
}

// parseRetryAfter reads both Retry-After forms (RFC 9110 §10.2.3): delay
// seconds or an HTTP-date; a date in the past means retry now.
func parseRetryAfter(v string) (time.Duration, bool) {
	v = strings.TrimSpace(v)
	if seconds, err := strconv.ParseFloat(v, 64); err == nil && seconds >= 0 && seconds < 1e6 {
		return time.Duration(seconds * float64(time.Second)), true
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(time.Until(t), 0), true
	}
	return 0, false
}

// jitter spreads a computed backoff over [d/2, d] ("equal jitter") so many
// clients hit by the same outage do not retry in step.
var jitter = func(d time.Duration) time.Duration {
	if d < 2 {
		return d
	}
	return d/2 + rand.N(d/2+1)
}
