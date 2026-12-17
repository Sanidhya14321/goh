# P6 Model and provider layer: adapters, routing, failover, streaming, retries

Scope: `internal/provider` (Anthropic Messages SSE, OpenAI Chat Completions, OpenAI Responses and
the `openai_chatgpt` protocol), routing and profiles in `internal/core`, and the failover and
retry code in `internal/runtime/routing.go` that calls the provider. Reviewed 18 Dec 2026.

## 1. Current state (checklist)

Adapters and wire formats
- [x] Three wire protocols with validation — `internal/core/routing.go:19-26`
- [x] One HTTP loop for all protocols, with redirects refused so prompts and keys never reach an unselected host — `internal/provider/chat.go:157-159`
- [x] Chat Completions falls back to a plain JSON reply, and drops `stream_options` once if the server rejects it — `internal/provider/chat.go:198-216`
- [x] Responses runs stateless (`store:false`) and replays encrypted reasoning only on the same route — `internal/provider/responses.go:37-41,66-67`
- [x] Anthropic thinking blocks, signatures included, are replayed verbatim; thinking is turned off when the tool loop has no thinking to replay — `internal/provider/anthropic.go:329-343,393-397`
- [x] Adaptive thinking (`type: adaptive`), manual budget, and `output_config.effort` — `internal/provider/anthropic.go:244-253`
- [x] Reasoning summaries and thinking stream to a display-only sink — `internal/core/reasoning.go:9-18`
- [x] Prompt-cache breakpoints (Anthropic) and `prompt_cache_key` plus `session_id` (Responses) — `internal/provider/anthropic.go:856-881`, `internal/provider/chat.go:177-182`
- [x] Tool-call progress while arguments stream — `internal/provider/progress.go:26-50`
- [ ] Strict (schema-constrained) tool calls: Responses sends `"strict": false` — `internal/provider/responses.go:87`; Chat and Anthropic send none. A malformed tool call costs a full resample (`ErrRejectedOutput`, up to 2 retries — `internal/runtime/routing.go:64-66`)

Errors and retries
- [x] Status classification (401/403, 408, 413, 429, 5xx, 3xx) — `internal/provider/errors.go:54-75`
- [x] In-stream "busy" errors from both vendors mapped to `ErrBusy` — `internal/provider/errors.go:77-102`
- [x] 3 HTTP attempts; 429 waits for `Retry-After` up to 30 s, quotas longer than 2 min fail fast with the reset time — `internal/provider/chat.go:161,250-266,517-527`
- [x] Request caps learned from 413/429 bodies, with only numbers read from the body — `internal/provider/errors.go:116-141`
- [x] ChatGPT token renewed once on 401 — `internal/provider/chat.go:230-238`
- [ ] `Retry-After` in HTTP-date form is ignored (parsed only as a number) — `internal/provider/chat.go:523`; the header may be a date (RFC 9110 §10.2.3)
- [ ] No jitter: HTTP retries wait 100/200 ms or 2/4 s exactly — `internal/provider/chat.go:192,519-521`; busy retries wait exactly 5/10/20 s — `internal/runtime/routing.go:401`. Parallel subagents that hit the same limit retry at the same moment
- [ ] Unknown Anthropic stop reasons fail the turn — `internal/provider/anthropic.go:749-750`. `model_context_window_exceeded` (default on Sonnet 4.5 and later) and `pause_turn` are documented values that become a hard "unsupported finish reason" error

Streaming robustness
- [x] Truncated streams (no terminal event) become `ErrInterrupted`; `retry_interrupted_streams` 0–2 resends — `internal/provider/chat.go:430-441`, `internal/runtime/routing.go:59-61`, `internal/core/config.go:206,393`
- [x] Streamed text reconciled with the final reply; the UI gets `stream_retry` and `assistant_reset` — `internal/runtime/routing.go:89-118`
- [x] Byte cap on streams and requests — `internal/provider/chat.go:146-148,417-419`
- [ ] No idle (stall) timeout. The only limit is a 10-minute total timeout on the HTTP client — `internal/provider/chat.go:77`. A stream that stops sending bytes hangs the turn for up to 10 minutes, and a healthy, long, high-effort reply is cut off at 10 minutes
- [ ] A reply cut by the output cap (`finish=length`) ends the run as `budget_exhausted` — `internal/runtime/runtime.go:802-804`; there is no resend with a larger output budget

Routing and failover
- [x] Named profiles; model roles for `compaction`, `task`, `explore`, `title` — `internal/core/routing.go:28-44,90-106`
- [x] Explicit ordered `fallback_profiles` (≤ 8), used only for failures before any body — `internal/core/routing.go:109-150`, `internal/provider/errors.go:104-114`
- [x] Per-route 1-minute cooldown after a failure — `internal/runtime/routing.go:349-367`
- [x] Failed attempts' usage charged and journaled as `discarded` — `internal/runtime/routing.go:131-175`
- [ ] Routing is static. Nothing moves a turn to a stronger or cheaper model based on difficulty or on failure signals (failed verification, repeated tool errors). Cost-aware routing is the main open idea in the literature
- [ ] Anthropic `refusal` is mapped to `content_filter` and fails — `internal/provider/anthropic.go:747-748`; Anthropic's docs suggest retrying on a fallback model, and a configured fallback is never tried for it

Already fine, no action: token-efficient tool use is on by default for Claude 4 models; interleaved thinking comes with adaptive thinking, which goh already sends.

## 2. Findings from research

| Idea | Source (link) | What it shows | Does goh have it? |
|------|---------------|---------------|-------------------|
| Learned strong/weak router | RouteLLM, ICLR 2025 — https://arxiv.org/abs/2406.18665 | A router trained on preference data cuts cost by over 2x with little quality loss, and still works for model pairs it was not trained on | No; routing by role only |
| LLM cascade | FrugalGPT — https://arxiv.org/abs/2305.05176 | Try a cheap model first, score the answer, escalate if the score is low. Up to 98% cost cut at equal quality on their tasks | No |
| Router evaluation | RouterBench — https://arxiv.org/abs/2403.12031 | Judge routers on a cost/quality curve from pre-recorded outcomes, without running inference again | No; goh-bench A/B arms could produce the same curve |
| Backoff with jitter | AWS Architecture Blog — https://aws.amazon.com/blogs/architecture/exponential-backoff-and-jitter/ ; Builders' Library — https://aws.amazon.com/builders-library/timeouts-retries-and-backoff-with-jitter | Without jitter, clients retry in sync. "Full jitter" does the least work. Cap the number of retries as well as the delay | Retry counts are capped; no jitter |
| `Retry-After` forms | MDN, citing RFC 9110 §10.2.3 — https://developer.mozilla.org/docs/Web/HTTP/Headers/Retry-After | The value is either seconds or an HTTP-date | Seconds only |
| SDK retry defaults | Anthropic errors — https://platform.claude.com/docs/en/api/errors | SDKs retry connection errors, 429 and 5xx twice with exponential backoff and honour `retry-after`. A spend-cap 429 has no `retry-after` and does not clear by waiting | Matches, minus jitter. Spend-cap 429 without a header still costs 2 retries |
| Stop reasons | Anthropic — https://platform.claude.com/docs/en/build-with-claude/handling-stop-reasons | `model_context_window_exceeded`: treat the reply as truncated. `pause_turn`: send the content back so the model continues. `refusal`: retry on a fallback model | No; all three fail the turn |
| Adaptive thinking and effort | Anthropic — https://platform.claude.com/docs/en/build-with-claude/adaptive-thinking ; https://platform.claude.com/docs/en/build-with-claude/extended-thinking | Adaptive thinking interleaves with tool calls with no beta header. `effort` goes in `output_config`. Change thinking config only between turns, not inside a tool loop | Yes (`anthropic.go:244-253`). The drop-thinking guard covers the turn rule |
| Token-efficient tools | Anthropic — https://docs.anthropic.com/en/docs/agents-and-tools/tool-use/token-efficient-tool-use | On by default on Claude 4; the beta header is not needed | Not needed |
| Strict tool use (Anthropic) | https://platform.claude.com/docs/en/agents-and-tools/tool-use/strict-tool-use | `strict: true` constrains sampling so the tool name and input always match the schema. Only a subset of JSON Schema is supported | No |
| Strict function calling (OpenAI) | https://developers.openai.com/api/docs/guides/structured-outputs | `strict: true` guarantees schema-valid arguments; refusals and incomplete replies still need handling | No (`strict:false`) |
| Resumable streams | OpenAI background mode — https://developers.openai.com/api/docs/guides/background | Background responses can be reconnected with `starting_after=<sequence_number>`, but they are stored for about 10 minutes and are not compatible with zero data retention | No, and not proposed: goh deliberately sends `store:false` |

## 3. Proposals (ranked by value ÷ effort)

### P6-1 Stream idle watchdog instead of a 10-minute total timeout — Impact H · Effort S · Risk L
- What: Close the response body when no bytes arrive for an idle window (proposal: 120 s, a config value). Return `ErrInterrupted` so the existing `retry_interrupted_streams` and failover paths handle it. Drop the 10-minute total cap on the stream itself, keeping only a dial and response-header timeout. Long, healthy high-effort replies then finish, and a stall fails in 2 minutes, not 10. Anthropic sends `ping` events and Responses sends events steadily during reasoning, so a 2-minute silence is a real stall. The exact window is `unsourced`; tune it with data.
- How: `internal/provider/chat.go:77,184` — wrap `resp.Body` in a reader that resets a `time.AfterFunc` on every `Read` and closes the body when the timer fires. Use `http.Transport.ResponseHeaderTimeout` for the wait before the first byte. No new dependency.
- Metric and test: new `internal/provider/stream_idle_test.go` with an `httptest` server that sends one event and then blocks. Assert `errors.Is(err, ErrInterrupted)` within idle + 1 s, using a short idle window set for the test. Count `stream_retry` events and wall time per task in goh-bench runs.
- Smallest version: a fixed 120 s idle timer on the body, plus keeping 10 min as a header timeout only.

### P6-2 Full `Retry-After` support plus full jitter — Impact M · Effort S · Risk L
- What: Parse `Retry-After` as seconds or as an HTTP-date (`http.ParseTime` in the standard library). Apply "full jitter" (random value in `[0, delay]`) to the fallback delays when no header is given, and to `busyWait`. Keep the exact wait whenever a header is present.
- How: `retryDelay` and the 429 wait in `internal/provider/chat.go:256-260,517-527`; `busyWait` in `internal/runtime/routing.go:401`. It is already a `var`, so tests can pin it.
- Metric and test: table test for `retryDelay` covering a date header, a seconds header and no header (with a seeded random source); assert jittered values stay in bounds. Extend `cmd/scripted-model` so a scripted step can set a status and a `Retry-After` header (`cmd/scripted-model/main.go:20,163`), then check that the wait shown in `provider_retry` matches.
- Smallest version: HTTP-date parsing only (one `http.ParseTime` call). Add jitter as a second, still small, step.

### P6-3 Handle every documented Anthropic stop reason — Impact M · Effort S · Risk L
- What: Map `model_context_window_exceeded` to `length` (the reply is truncated) instead of a protocol error. Map `refusal` to a typed error that counts as failover-eligible when `fallback_profiles` is set, as Anthropic's docs suggest. Map `pause_turn` (server tools such as `web_search`, used in `websearch.go:70`) to a request that sends the partial content back and continues. Any other unknown value becomes `FinishError{Reason: raw}`, not a parse failure.
- How: `internal/provider/anthropic.go:740-751`; `Failoverable` in `internal/provider/errors.go:108` gets a refusal case. Refusal failover belongs only in the turn path; record it with `recordFailover` reason `refusal`.
- Metric and test: extend `anthropic_test.go` with one SSE fixture for each stop reason. A runtime test with a scripted Anthropic refusal then a fallback reply asserts that the fallback served the turn.
- Smallest version: `model_context_window_exceeded` → `length`, and unknown → `FinishError`. Refusal failover and `pause_turn` come after.

### P6-4 One resend with a larger output budget on `finish=length` — Impact M · Effort S · Risk M
- What: When a reply stops at the output cap with no complete tool call, and the model's context still has room, resend the same request once with `OutputBudget` doubled (capped at the context headroom), instead of ending the run as `budget_exhausted`. This matters most for large file writes cut off mid-argument.
- How: provider side, expose the cap that applied; runtime side, `internal/runtime/runtime.go:802-804`. The runtime half is P2's loop, so keep the provider half here (a typed `FinishError` already exists) and hand the decision to P2.
- Metric and test: goh-bench count of runs ending `budget_exhausted` with `finish=length`, before and after. Unit test: a scripted model returns `length` once, then `stop`.
- Smallest version: a single retry at 2× budget, journaled as a discarded attempt.

### P6-5 Opt-in strict tool schemas — Impact M · Effort M · Risk M
- What: A config switch `strict_tools` that sends `strict: true` on Responses and Chat tools and on Anthropic tools, but only for tools whose schema fits the strict subset (all properties required, `additionalProperties:false`, no unsupported keywords). Other tools stay non-strict. This removes malformed-argument resamples (`ErrRejectedOutput`) and the `sanitizeToolArguments` repairs (`internal/runtime/runtime.go:426`).
- How: `internal/provider/responses.go:84-88`, the Chat body at `chat.go:132-134`, and the Anthropic tool encoding near `anthropic.go:255`. A checker function `strictCompatible(schema) bool`. Making the schemas themselves strict-ready is P3's job.
- Metric and test: goh-bench A/B arms (`cmd/bench/grade.go:352`), `strict_tools` on vs off. Measure rejected-output retries per task, sanitized-argument count, pass rate, and time to first token, since compiling the schema adds latency to the first request.
- Smallest version: Responses only, behind the flag, for tools that already fit the subset.

### P6-6 Escalation cascade between two profiles — Impact H · Effort M · Risk M
- What: A simple FrugalGPT-style cascade, with no learned router. The run starts on a `cheap` profile and moves to a `strong` profile for the rest of the run after a defined signal: a failed verify step, N consecutive tool errors, or a refusal. It is explicit and journaled like failover, and never sends history to a profile the user did not name. A learned router (RouteLLM) only pays off once goh has preference data from its own runs, so it stays future work.
- How: a new model role `escalate` (beside `task`, `explore` and the rest in `internal/core/routing.go:31`), resolved through the existing `WithModelRole`. The trigger lives in the runtime loop (P2 handoff); P6 provides the routing and the journaled `route_escalated` event, reusing `recordFailover` (`internal/runtime/routing.go:385`).
- Metric and test: a RouterBench-style cost/quality curve from goh-bench arms: strong-only, cheap-only, cascade. Report pass rate and dollar cost per task from `usage` records. Unit test: a scripted verify failure triggers the switch exactly once.
- Smallest version: one trigger (a failed verify step) and one escalation per run.

### P6-7 Skip retries on a 429 with no `Retry-After` that names a spend cap — Impact L · Effort S · Risk L
- What: Anthropic's docs say a spend-cap 429 has no `retry-after` and does not clear by waiting. When a 429 body has an `error.type` or message pointing at a billing or spend limit, fail at once with a clear message instead of retrying twice.
- How: the 429 branch in `internal/provider/chat.go:250-266`; reuse the bounded-body inspection pattern from `rejectsParam` (`completion_json.go:15`).
- Metric and test: fixture test with a spend-cap body asserting a single request. The exact body text is `unsourced` until it is captured live; only the missing header is documented.
- Smallest version: on the Anthropic route only, after capturing a real body.

Considered and not proposed: OpenAI background mode with resumable streams (needs stored responses, which conflicts with `store:false` and zero data retention), and the token-efficient-tools beta header (already the default).

## 4. Handoffs to other phases
- P2 (loop): who decides to resend on `length` (P6-4) and when to escalate (P6-6); the trigger signals come from verify/repair.
- P3 (tools): making tool schemas strict-compatible (all-required, `additionalProperties:false`) so P6-5 covers most tools.
- P4 (context): the idle watchdog and the larger-budget resend change the output headroom that compaction plans for; prompt-cache invalidation when strict schemas are first sent.
- P8 (observability): new `route_escalated` and `refusal` failover reasons, the jittered wait in `provider_retry`, and idle-timeout counts in run traces.
- P9 (eval): a cost/quality curve for routing arms in `docs/BENCHMARKS.md`; per-task retry, stall and rejected-output counters.

## 5. Rule compliance
- [x] R1 Read `internal/provider`, `internal/core/routing.go`, `reasoning.go`, `internal/runtime/routing.go` and the provider section of `docs/ARCHITECTURE.md` and `STATUS.md` first. Every current-state claim has a `file:line`.
- [x] R2 Each idea links a paper or official doc. The idle-window value (P6-1) and the spend-cap body text (P6-7) are marked `unsourced`.
- [x] R3 Nothing was read from or copied out of `research/`; ideas only.
- [x] R4 No code edited; this is the only file written.
- [x] R5 Gaps listed before proposals; ideas goh already has (adaptive and interleaved thinking, token-efficient tools, encrypted reasoning replay) were skipped.
- [x] R6 Each proposal names a unit test or a goh-bench measurement.
- [x] R7 Effort and a smallest version for each proposal; no new dependencies (standard library `http.ParseTime`, `time.AfterFunc`, `math/rand/v2`).
- [x] R8 Loop, tool-schema, context and eval work named as handoffs only.
- [x] R9 About 150 lines, plain words.
