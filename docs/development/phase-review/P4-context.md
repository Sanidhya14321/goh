# P4 Context engineering: system prompt, compaction, prompt caching, token budget

Reviewed 2026-12-18 against `main`. Read-only review; no code changed.

## 1. Current state (checklist)

System prompt and stable prefix
- [x] Very short fixed system prompt (one sentence block, about 57 tokens) — `internal/runtime/runtime.go:31`; size compared with other harnesses in `docs/BENCHMARKS.md` ("Other harnesses" table)
- [x] Plan mode and user guidance appended to the system message once, at session start — `internal/runtime/runtime.go:230-241`
- [x] Project guidance and project listing sent as fixed user messages right after the system message, so the prefix stays stable — `internal/runtime/todo.go:109-120`
- [x] Todo/task state sent as a trailing "[Session state, not a new request]" message, never journaled, so earlier turns stay byte-identical — `internal/runtime/todo.go:124-134`
- [x] Tool results rendered as plain text by a pure function of the stored content (byte-stable across turns) — `internal/provider/tool_results.go:10-22`
- [x] Budget notes (50/75/90%) attached once to the newest tool result and saved with it, so they never rewrite history — `internal/runtime/budget.go:10-17`, `internal/runtime/runtime.go:1096-1098`

Compaction
- [x] Soft trigger at `compaction_threshold` percent (default 75) plus a hard request ceiling (window less output budget and a margin) — `internal/core/config.go:610-615`, `internal/runtime/runtime.go:1395-1408`, `:1413`
- [x] Ladder: observation masking first (keeps the newest 10 results, as in "The Complexity Trap"), then large-result excerpts, then LLM summary only if masking leaves no headroom — `internal/runtime/masking.go:17-22`, `:165-178`, `internal/runtime/runtime.go:1468-1525`
- [x] Never splits a call from its result; keeps the active request and two newest assistant groups — `internal/runtime/runtime.go:1415-1441`
- [x] Oversized single result becomes head excerpt plus receipt, with paging hint for `read_file` — `internal/runtime/masking.go:116-160`
- [x] Earlier user instructions pinned verbatim across summaries (bounded 30 items / 16 KB) — `internal/runtime/pinned.go:10-22`, `internal/runtime/runtime.go:1562-1570`
- [x] Historical tool observations appended to the summary for revalidation — `internal/runtime/compaction_evidence.go:15`, `internal/runtime/runtime.go:1591-1600`
- [x] Summary framed as untrusted data; summarizer can be a separate model role with failover — `internal/runtime/runtime.go:1543-1554`, `:1567`
- [x] Manual `/compact` with a user focus — `internal/runtime/compact.go:10-26`, `internal/runtime/runtime.go:1539-1541`
- [x] Recalled memory notes rechecked before every request — `internal/runtime/recall_replay.go:14-17`
- [x] Recoverable compression (model re-fetches a masked result) as an opt-in experiment — `internal/core/config.go:358-360`; measured as +20% tokens for no gain (`docs/BENCHMARKS.md`, "Experiments")
- [ ] Summary prompt is free-form ("Summarize ... Be concise") — `internal/runtime/runtime.go:1538`. Structured, sectioned summaries do better on file-tracking and continuation probes (see section 2).
- [ ] Masking only starts at 75% of the window — `internal/runtime/runtime.go:1413`. On 200k–1M windows that is 150k–750k tokens, far past where long-context accuracy drops (context rot). No absolute working-set limit exists.
- [ ] Compaction is unmeasured: no benchmark trial reached compaction (largest context about 63k) — `docs/BENCHMARKS.md` ("No trial reached compaction"). Every compaction change today ships on unit tests alone.

Prompt caching
- [x] Anthropic: breakpoints on last tool, last system block, last block of the newest message — `internal/provider/anthropic.go:851-883`
- [x] OpenAI Responses: per-session `prompt_cache_key` (session id) plus `session_id` header, dropped once if refused — `internal/runtime/runtime.go:191`, `internal/provider/responses.go:73-76`, `internal/provider/chat.go:180-184`, `:222-225`
- [x] Cache reads parsed and priced for Anthropic, Responses and Chat Completions — `internal/provider/anthropic.go:441-519`, `internal/provider/responses.go:239-240`, `internal/provider/completion_json.go:61-65`; `goh-bench` records `cache_read_tokens` — `cmd/bench/main.go:159`
- [ ] **Bug (Anthropic, when todos exist):** the newest-message breakpoint lands on the trailing session-state text. `appendMessage` merges that user message into the same user turn as the tool results (`internal/provider/anthropic.go:275-281`), and `markAnthropicCache` marks its last block (`:866-882`). That block changes or disappears on the next request, so the message prefix is written to the cache every turn and never read. Only tools+system (small, maybe below the 512–4,096 token minimum) can hit.
- [ ] Chat Completions never sends `prompt_cache_key`, even to the official OpenAI host — only the Responses path does (`internal/provider/chat.go:180`, `internal/provider/responses.go:73`).

Token budget
- [x] Estimate starts at 1 token per byte and is calibrated from the provider's own prompt counts — `internal/runtime/request_cap.go:11-57`, `:76-90`
- [x] Learns a provider's per-request cap from a 413/length error and adapts — `internal/runtime/request_cap.go:96`
- [x] Run caps (`max_run_tokens`, seconds, tool calls) with budget awareness — `internal/runtime/budget.go:10-17`

## 2. Findings from research

| Idea | Source (link) | What it shows | Does goh have it? |
| --- | --- | --- | --- |
| Observation masking vs LLM summary | [The Complexity Trap, arXiv:2508.21433](https://arxiv.org/abs/2508.21433) | Masking matches summary solve rate at about half the cost; window of 10 best; hybrid saves 7–11% more | Yes (`masking.go:20`) |
| Cache writes happen only at the breakpoint; a breakpoint on a block that changes each request never gets a read | [Anthropic prompt caching docs](https://platform.claude.com/docs/en/build-with-claude/prompt-caching) ("Common mistake"; 20-block lookback) | Put the breakpoint on the last *stable* block | **No** — see bug above |
| Cache TTL 5 min default, 1 h option at 2x write cost; minimum cacheable 512–4,096 tokens by model | same page | 1 h pays only for large stable prefixes reused after long pauses | No; goh's tools+system prefix is small, so low value |
| `prompt_cache_key` routes requests to the same cache machine | [OpenAI prompt caching guide](https://developers.openai.com/api/docs/guides/prompt-caching) | Better hit rate for shared prefixes | Responses only, not Chat Completions |
| Tool-result clearing with a minimum clear amount, because each clear breaks the cache | [Anthropic context editing](https://platform.claude.com/docs/en/build-with-claude/context-editing), [announcement](https://www.anthropic.com/news/context-management) | Clear old results past a token trigger, at least N tokens at a time; +29% (with memory +39%) on Anthropic's internal eval | Partly: masking exists but only at 75% of window, no absolute trigger |
| Server-side threshold compaction (`compact_20260112`) | [Anthropic threshold compaction](https://platform.claude.com/docs/en/build-with-claude/compaction-threshold) | API summarizes inside the request | Deliberately no: goh compacts provider-neutrally and the journal is the source of truth |
| Context rot: accuracy falls as input grows, even on simple tasks | [Chroma, Context Rot (2025)](https://research.trychroma.com/context-rot) | Non-uniform use of long context across 18 models | Not addressed for large windows |
| Effective context length far below advertised | [NoLiMa, arXiv:2502.05167 (ICML 2025)](https://arxiv.org/abs/2502.05167) | 11 of 13 models below 50% of baseline at 32k without literal matches | Not addressed |
| Lost in the middle; recite goals at the end | [arXiv:2307.03172](https://arxiv.org/abs/2307.03172), [Manus context engineering](https://manus.im/blog/Context-Engineering-for-AI-Agents-Lessons-from-Building-Manus) | Recency matters; keep prefix stable | Yes (task state at end, `todo.go:124`) |
| Structured summary with fixed sections (intent, file changes, decisions, next steps) | [Factory, Evaluating context compression (Dec 2025, vendor-run)](https://factory.ai/news/evaluating-compression) | Structured summary scored 3.70 vs 3.44/3.35 for two vendor compactors; file tracking weak for all | **No** — free-form prompt |
| Optimize the compression guideline from failure pairs | [ACON, arXiv:2510.00615 (ICLR 2026)](https://arxiv.org/abs/2510.00615) | Guideline refined from "full context succeeded, compressed failed" pairs; up to 46% gain for small models | No |
| Judge each compaction by paired continuations from the same state | [TRACE, arXiv:2608.06503](https://arxiv.org/abs/2608.06503), [PAIR, arXiv:2609.36526](https://arxiv.org/abs/2609.36526) | Compaction can cause repeated exploration and run-to-run instability; tune a sectioned template per section | No |
| Fewer tokens is not always cheaper or faster | [Beyond Token Savings, arXiv:2609.32961](https://arxiv.org/abs/2609.32961) | ~35k runs on SWE-bench Verified / Terminal-Bench: 1/3 tokens took 20–80% longer in one setting | Matches goh's own finding that recoverable compression cost +20% |
| Just-in-time retrieval and structured note-taking | [Anthropic, Effective context engineering](https://www.anthropic.com/engineering/effective-context-engineering-for-ai-agents) | Keep the smallest high-signal context; notes outside the window | Yes: no file preloading, todos and memory exist (memory is P5) |

## 3. Proposals (ranked by value ÷ effort)

### P4-1 Put the Anthropic message breakpoint on the last stable block — Impact H · Effort S · Risk L
- What: when a request ends with the volatile session-state block, mark the block before it (the newest tool result or user text), not the session-state text. Every Anthropic turn with active todos then reads the whole earlier conversation from the cache instead of rewriting it at 1.25x.
- How (files to touch): add a not-serialized flag on `core.Message` (e.g. `Volatile bool \`json:"-"\``) set in `internal/runtime/todo.go:133`; in `internal/provider/anthropic.go` remember the block index where the volatile message starts and have `markAnthropicCache` (`:856`) skip those blocks. No new dependency.
- Metric and test: unit test in `internal/provider/anthropic_cache_test.go` — history ending tool result + volatile session state: `cache_control` is on the `tool_result`, not on the text. Live/bench: `cache_read_tokens / prompt_tokens` on an Anthropic route over tasks that use todos (`goh-bench --arm base=` before/after); expect it to rise from near the tools+system share to the 80–90% seen on Responses (`docs/BENCHMARKS.md`, 88.6%).
- Smallest version: skip a trailing text block whose message is volatile; nothing else.

### P4-2 A compaction-forcing benchmark arm — Impact H · Effort S · Risk L
- What: today no trial compacts, so P4-3/P4-4 and any compaction change cannot be measured. Add an arm that shrinks the window so the existing hard tasks cross the trigger.
- How: no code. Run `goh-bench --arm base= --arm small=--context-window=32768` on the Go/Python hard bug fixes (the `--context-window` flag exists, `cmd/harness/main.go:320`; arms take extra run flags, `cmd/bench/main.go:232`). Record in `docs/BENCHMARKS.md`. Optional S follow-up: add a `compactions` count and `method` to the bench result from the journal's `context_compacted` events.
- Metric: solved, false completions, input tokens, requests, compactions per attempt, and re-reads (same `read_file` path read again after a compaction), small vs base.
- Smallest version: one run of the existing 8 Go hard tasks, two attempts per arm.

### P4-3 Sectioned summary prompt — Impact M · Effort S · Risk L
- What: replace the free-form instruction at `internal/runtime/runtime.go:1538` with fixed headings: goal and constraints; files changed (path, last known hash, state); decisions and reasons; verified results (commands and outcomes); open failures and unknowns; next step. Keep the existing untrusted framing, pinned instructions and evidence addendum. Written fresh in goh's own words (R3).
- How: one string in `runtime.go`; extend the existing compaction test (`internal/runtime/compact_focus_test.go`) to check the headings reach the summarizer.
- Metric and test: P4-2's small arm, A/B against the current prompt — solve rate, re-reads after compaction, requests after the first compaction. Factory's probe types (recall, artifact, continuation) can be added later as a scripted-model test.
- Smallest version: headings only, no length targets, no per-section tuning (ACON/PAIR-style tuning is a later step once P4-2 gives failure pairs).

### P4-4 Absolute working-set trigger for masking — Impact M · Effort M · Risk M
- What: on large windows, start observation masking when the conversation passes an absolute size (for example 64k tokens), not only 75% of the window. Clear at least a minimum amount each time (as Anthropic context editing does) so the cache is broken rarely. Summaries stay tied to the window trigger.
- How: new optional config `mask_after_tokens` (default off at first) read in `compactWithMode` (`internal/runtime/runtime.go:1410-1413`), reusing `maskObservations`/`recentWindowCut` unchanged; masking only proceeds if it frees at least, say, 16k tokens.
- Metric and test: unit test: 1M window, 80k history, older large results are masked and the newest 10 kept. Bench: a large-window model arm `mask=` vs base on long tasks — solve rate, input tokens per attempt, `cache_read` share (must not fall much). Default on only if solve rate holds and tokens drop.
- Smallest version: one threshold, no adaptive tuning. Risk: each masking breaks the cache once; recent studies (arXiv:2609.32961) warn token savings do not always mean faster or cheaper runs, so measure wall time too.

### P4-5 `prompt_cache_key` on official OpenAI Chat Completions — Impact L · Effort S · Risk L
- What: send the session key on Chat Completions to `api.openai.com` as on Responses; reuse the existing refuse-once fallback.
- How: `internal/provider/chat.go:180`, `:222` (drop the `responses &&` guard for the official host) and the chat body builder.
- Metric: `cache_read_tokens` share on a Chat Completions route, before/after; unit test that the key is sent only to the official host.
- Smallest version: official host only; gateways unchanged.

Considered and not proposed: 1 h cache TTL (goh's tools+system prefix is small and may be below the cache minimum, so 2x writes would not pay); Anthropic server-side compaction (would split compaction state between provider and journal); turning on recoverable compression (measured +20% tokens, no gain).

## 4. Handoffs to other phases
- P2 (loop): task recitation and budget notes are loop behavior; P4-1 only changes where the cache breakpoint sits.
- P5 (knowledge): structured note-taking outside the window and memory-tool use belong to memory; P4-3 should not duplicate memory notes.
- P6 (providers): per-route compaction and fallback request caps (`docs/development/STATUS.md:47`); cache-key support per gateway.
- P8 (observability): show cache-read share and compaction method/count in `/status` and the run summary so regressions like the P4-1 bug are visible.
- P9 (evaluation): make P4-2's small-window arm a standing benchmark; a boundary-local check (TRACE/PAIR: replay from the journal at a compaction point with and without it) would need journal replay support.

## 5. Rule compliance
- [x] R1 Read the phase code and the related `ARCHITECTURE.md`, `STATUS.md`, `BENCHMARKS.md` sections; every state claim has `file:line`.
- [x] R2 Every idea links a paper or official doc; vendor-run results (Factory, Anthropic internal eval) are marked as such. No unsourced ideas.
- [x] R3 Nothing read or copied from `research/`; the summary headings in P4-3 are described, not copied from any product.
- [x] R4 Only this file was written; no code edited.
- [x] R5 Section 1 lists gaps first; masking, pinning, budget notes and Responses cache keys already exist and are not re-proposed.
- [x] R6 Each proposal names a metric and a test or `goh-bench` arm; P4-3 and P4-4 depend on P4-2 to be measurable.
- [x] R7 Each has effort and a smallest version; no new dependencies.
- [x] R8 Memory, loop, provider, observability and eval ideas are handed off in section 4.
- [x] R9 Under 250 lines, plain words.
