# P3 Tool calling and execution

Scope: `internal/tools`, `internal/mcpclient`, tool dispatch in `internal/runtime`.
Reviewed 18 Dec 2026 against MCP revision 2026-07-28 and 2024–2026 edit-format and tool-design work.

## 1. Current state (checklist)

Tool surface and schemas
- [x] 12 built-in tools plus 3 job tools, strict JSON Schema (`additionalProperties:false`) — `internal/tools/tools.go:168-212`
- [x] Arguments are decoded against the widest schema; unknown, null and missing keys are refused by name — `internal/tools/tools.go:213-245`
- [x] Tool descriptions change with the config (sandbox, kept jobs, line edits) so the model gets the true contract — `internal/tools/tools.go:122-155`
- [x] The default setup offers 17 tools, down from 21 (measured) — `docs/BENCHMARKS.md:37`
- [ ] `grep` and `search` overlap (both run a regex over the project, with different caps) — `internal/tools/tools.go:202-203`. Overlapping tools cost tokens and split the model's choice.

Editing
- [x] Exact `edit_file` with a hash guard; falls back to whitespace-tolerant matching only when exactly one place matches, and refuses when several do — `internal/tools/flexible_edit.go:8-40`, `internal/tools/tools.go:610`
- [x] A failed edit names nearby lines so the model can re-anchor — `internal/tools/flexible_edit.go:36,88`
- [x] Optional line-range edits (`LineEdits`) — `internal/tools/tools.go:52,124-138`
- [x] Multi-file `apply_patch` (Add/Update/Delete/Move), one approval, staged writes — `internal/tools/README.md`, `internal/tools/patch.go`
- [x] Language-server errors are added to a successful edit's result (lint-on-edit) — `internal/runtime/runtime.go:1283-1298`
- [ ] `apply_patch` context must match exactly. It has no whitespace-tolerant fallback and no "nearest lines" hint, unlike `edit_file` — `internal/tools/patch.go:224,268`. Models that prefer patches (GPT family) get a weaker recovery path.
- [ ] Nothing records how often each edit tool fails. Bench results count tool calls but not failed edits — `cmd/bench/main.go:156`

Shell and long-running work
- [x] Process-group shell with TERM→KILL, 1 MiB private artifact, head+tail preview so the error at the end survives — `internal/tools/process.go:19,36-77,236`
- [x] `read_artifact` with byte ranges, tail and regex lines to page through long output — `internal/tools/tools.go:198`
- [x] Background jobs (`job_start/output/stop`), at most 8, `wait_seconds` + `until` regex instead of sleep loops — `internal/tools/jobs.go:63-80,208`
- [x] Old tool results are masked to receipts and can be recalled — `internal/runtime/masking.go:15-40`

Dispatch and error recovery
- [x] Parallel execution of adjacent read-only calls, up to 4 — `internal/runtime/runtime.go:1056-1080`
- [x] Bad JSON arguments are refused with an excerpt; the same invalid call 3 times halts the run — `internal/runtime/runtime.go:899-911`
- [x] Repeat guard on identical calls — `internal/runtime/repeat.go:26,59`
- [x] Later calls in a batch are skipped once a call stops the run — `internal/runtime/runtime.go:889-896`

MCP
- [x] stdio and Streamable HTTP via the official Go SDK v1.8.0, OAuth, form elicitation, prompts, resources, `list_changed` refresh, reconnect without replay — `internal/mcpclient/client.go:1-4`, `go.mod:8`
- [x] Input validated with a compiled JSON Schema; exactly the validated object is sent — `internal/mcpclient/client.go:395,490-493`
- [x] Tools sorted by name, so the tool list is stable for prompt caching — `internal/mcpclient/client.go:357-368`
- [x] Large results are reported as completed (not as an error to retry) with a 4 KB head — `internal/mcpclient/client.go:501-512`
- [ ] Every MCP tool is treated as side-effecting; `readOnlyHint` is ignored, so read-only MCP tools never run in parallel and always need approval — `internal/runtime/runtime.go:1201`
- [ ] The MCP result is sent to the model as the whole SDK result marshalled to JSON (content array, type tags, escaped text) — `internal/mcpclient/client.go:497`. Built-in tools already gained 14% fewer input tokens by switching to plain text (`docs/BENCHMARKS.md:35`).
- [ ] A truncated MCP result keeps only 4 KB and is not saved as an artifact, so `read_artifact` cannot reach the rest — `internal/mcpclient/client.go:504-511` (shell saves it: `process.go:236`)
- [ ] Fixed 60 s call timeout, not configurable, no use of progress notifications — `internal/mcpclient/client.go:32`
- [ ] One bad tool (name with a dot, name over 64 bytes, `$ref` schema) fails discovery for the whole server — `internal/mcpclient/client.go:795,799,337`
- [ ] `$ref` in schemas is refused outright — `internal/mcpclient/client.go:337-356`. The 2026-07-28 spec now defines `$ref` resolution rules for tool schemas.
- [ ] `input_required` (MRTR) results fail the call — `internal/mcpclient/client.go:494`
- [ ] No deferred loading or tool search: every MCP tool definition (up to 128 per server, `client.go:792`) is sent on every request.

## 2. Findings from research

| Idea | Source (link) | What it shows | Does goh have it? |
|------|---------------|---------------|-------------------|
| Edit format matters per model | [Aider edit formats](https://aider.chat/docs/more/edit-formats.html), [Aider unified diffs](https://aider.chat/docs/unified-diffs.html) | Udiff raised GPT-4 Turbo's refactor score from 20% to 61% and cut "lazy" edits 3×; whole-file is easiest but token heavy | Yes: exact edit, line edit and patch all exist |
| Search/replace is best for large models | [Diff-XYZ, arXiv:2510.12487](https://arxiv.org/abs/2510.12487) | Search-replace beats udiff variants for larger models on most diff tasks; small models gain little from any format | Yes (`edit_file` is search/replace) |
| Tolerant matching, refuse ambiguity | [arXiv:2609.11957](https://arxiv.org/pdf/2609.11957) (already cited in `DESIGN_DECISIONS.md:13`) | Fuzzy search/replace applies 97.7% vs 17.6% exact, but misapplies ~2.3% unless ambiguity is refused | `edit_file` yes; `apply_patch` no |
| Agent-computer interface design | [SWE-agent, arXiv:2405.15793](https://arxiv.org/abs/2405.15793), [ACI docs](https://princeton-nlp.github.io/SWE-agent/background/aci) | Lint-on-edit guard, windowed viewer, bounded search results all raise solve rate | Yes (LSP errors after edit, line ranges, caps) |
| Tool search / deferred loading | [Anthropic tool search docs](https://platform.claude.com/docs/en/agents-and-tools/tool-use/tool-search-tool), [Advanced tool use](https://www.anthropic.com/engineering/advanced-tool-use) | Load only the search tool plus 3–5 hot tools; others on demand. Cuts tool-definition tokens and improves selection with large tool sets | No |
| Programmatic tool calling | [Advanced tool use](https://www.anthropic.com/engineering/advanced-tool-use) | Model writes code that calls tools; only the final output enters context | No (out of scope for now, see 3.7) |
| Token-efficient tool responses | [Writing tools for agents](https://www.anthropic.com/engineering/writing-tools-for-agents) | Concise responses, explicit truncation notes that point to filters/paging, merge overlapping tools | Mostly (truncation notes, paging); `grep`/`search` overlap remains |
| Observation masking | [The Complexity Trap, arXiv:2508.21433](https://arxiv.org/abs/2508.21433) | Masking old tool output matches LLM summarisation at lower cost | Yes (`masking.go`) |
| Tool annotations | [MCP 2025-03-26 changelog](https://modelcontextprotocol.io/specification/2025-03-26/changelog) | `readOnlyHint`, `destructiveHint` describe behaviour; untrusted unless the server is trusted ([tools spec](https://modelcontextprotocol.io/specification/2026-07-28/server/tools)) | No |
| Structured output | [MCP 2025-06-18 changelog](https://modelcontextprotocol.io/specification/2025-06-18/changelog), [tools spec](https://modelcontextprotocol.io/specification/2026-07-28/server/tools) | `structuredContent` + `outputSchema`; text block kept for compatibility; clients SHOULD validate | Passed through as raw JSON, not validated |
| Tool names may contain `.`, up to 128 chars; drop only the bad tool | [tools spec](https://modelcontextprotocol.io/specification/2026-07-28/server/tools) | One malformed tool must not block the others (stated for `x-mcp-header`) | No: whole server fails |
| Stateless MCP, MRTR, tasks extension | [MCP 2026-07-28 changelog](https://modelcontextprotocol.io/specification/2026-07-28/changelog) | No `initialize`/sessions; `input_required` results retried with `inputResponses`; long work via `io.modelcontextprotocol/tasks` polling; `$ref` resolution rules; sampling/roots deprecated | No. Depends on SDK support (not verified for go-sdk v1.8.0) |
| Client timeouts | [tools spec, security](https://modelcontextprotocol.io/specification/2026-07-28/server/tools) | Clients SHOULD implement timeouts | Yes, but fixed at 60 s |

## 3. Proposals (ranked by value ÷ effort)

### P3-1 Edit-failure telemetry in bench — Impact H · Effort S · Risk L
- What: count, per run, calls and failures for `edit_file`, `apply_patch`, `write_file`, and failure reasons (not found, ambiguous, stale hash). Every later edit proposal needs this number.
- How: the runtime already emits `tool_requested`/finish events; add a per-tool `{calls, errors}` map to the bench result (`cmd/bench/main.go` result struct near `:156`) from the session journal. No runtime change.
- Metric and test: `edit_error_rate` per arm in `goh-bench`; unit test that a scripted run with one failed edit reports `errors:1`.
- Smallest version: only `edit_file` and `apply_patch`, errors only.

### P3-2 Tolerant matching and hints for `apply_patch` — Impact H · Effort S · Risk M
- What: when an Update hunk's context is not found exactly, retry ignoring leading/trailing whitespace, apply only if exactly one place matches, otherwise return the nearest lines — the same rule `edit_file` uses.
- How: reuse `flexibleReplace`/`nearLines` logic from `internal/tools/flexible_edit.go` at the two failure points in `internal/tools/patch.go:224,268`. Keep the re-indent rule.
- Metric and test: P3-1's `apply_patch` error rate on an A/B arm (OpenAI route, which prefers patches); table tests in `patch_test.go` for one-match, zero-match and two-match cases; extend the existing fuzz target.
- Smallest version: whitespace fallback for hunk context only; anchors (`@@`) stay exact.
- Risk: silent misapply (the 2.3% in arXiv:2609.11957) — mitigated by refusing ambiguity and by the hash guard.

### P3-3 Plain-text MCP results — Impact M · Effort S · Risk L
- What: send text content blocks as plain text joined by newlines; keep `structuredContent` as compact JSON only when no text block carries it; replace image/audio data with a short note (or pass images through the existing image path).
- How: `internal/mcpclient/client.go:497` builds the model string from `result.Content` instead of `json.Marshal(result)`. Keep `isError`.
- Metric and test: input tokens per MCP call on the DeepWiki live check and a scripted stdio MCP fixture; unit test that a text result has no `"type":"text"` wrapper.
- Smallest version: text-only results flattened; everything else unchanged.

### P3-4 Save oversized MCP results as artifacts — Impact M · Effort S · Risk L
- What: when a result is over 64 KB, write it to the same private artifact directory the shell uses and return `artifact_id` with head+tail, so `read_artifact` can page or grep it.
- How: `internal/mcpclient/client.go:501-512`; reuse the artifact writer from `internal/tools/process.go`. Keep the "completed, do not repeat" note.
- Metric and test: test that a 200 KB MCP result is readable via `read_artifact` with a pattern; count repeated MCP calls in bench traces (should drop).
- Smallest version: write the bytes and return the id; no tail.

### P3-5 Per-tool discovery failures and MCP-legal names — Impact M · Effort S · Risk L
- What: skip (and report through `Failures()`) a single bad tool instead of failing the server; map `.` to `_` (with a collision check) instead of refusing; keep the 64-byte provider limit by refusing only that tool.
- How: `internal/mcpclient/client.go:783-830` (`continue` instead of `return`), `validComponent` at `:85`. Map back to `original` already stored in `binding`.
- Metric and test: unit test with a server listing one good and one dotted/overlong tool: the good one is callable, the bad one is in `Failures()`.
- Smallest version: skip-and-report only; name mapping later.

### P3-6 Trusted read-only MCP tools join parallel batches — Impact M · Effort M · Risk M
- What: a per-server config flag `trust_annotations` (default false). When true and a tool has `readOnlyHint: true`, it counts as read-only for batching. Permission prompts stay as they are unless the user's existing permission rules allow it — the hint never grants permission by itself, as the spec requires.
- How: store the annotation in `binding` at discovery (`client.go:806`); expose `ReadOnly(name)`; `internal/runtime/runtime.go:1201` uses it for the batch decision only. Split "side" into "needs approval" and "may run concurrently" if they are one bit today.
- Metric and test: wall time of a scripted turn with four read-only MCP calls (expect ~4× fewer sequential waits); test that an untrusted server's hint is ignored.
- Smallest version: batching only, no change to approval.

### P3-7 Tool search for large MCP tool sets — Impact M · Effort M · Risk M
- What: when MCP tools exceed a threshold (say 20), send only built-ins plus an `mcp_tool_search` tool that matches names/descriptions and returns full schemas; matched tools join the definitions for the rest of the session. On the Anthropic route, the native `defer_loading` flag could be used instead (handoff to P6).
- How: `internal/mcpclient` already has `Definitions()`; add a search over bindings and a "loaded" set; runtime appends loaded definitions where it builds `defs` (`internal/runtime/runtime.go:751` area). Loading a tool mid-session breaks the prompt cache once — record it.
- Metric and test: tokens per request with a fixture server exposing 100 tools (before/after); tool-selection accuracy on a small scripted set; check P4's cache-hit metric does not fall.
- Smallest version: lexical match on name + description, no ranking model, no new dependency.

### P3-8 Configurable MCP timeout and progress-aware wait — Impact L · Effort S · Risk L
- What: `timeout_seconds` per server in `MCPConfig` (default 60, max 600); if the SDK surfaces progress notifications, reset the idle timer on each one.
- How: `internal/core/config.go:16` and `internal/mcpclient/client.go:32,488`.
- Metric and test: fixture server sleeping 90 s succeeds with `timeout_seconds:120`.
- Smallest version: the config field only.

### P3-9 Merge `grep` and `search` — Impact L · Effort S · Risk M
- What: one regex search tool. Fewer overlapping tools is a stated guideline and the last cut (21→17) was measured.
- How: `internal/tools/tools.go:202-203`; keep an alias in `decode` so old sessions replay.
- Metric and test: `goh-bench` A/B on tool calls and tokens; existing `grep_test.go`.
- Smallest version: hide `search` from definitions, keep it callable.

### P3-10 MCP 2026-07-28 compatibility (MRTR, `$ref`, tasks) — Impact M · Effort L · Risk M
- What: answer `input_required` by routing form requests to the existing elicitation ask and retrying with `inputResponses`; accept local `$ref` (`#/$defs/...`) using the compiler already in use with network loading still off; later, poll the tasks extension for long jobs.
- How: depends on go-sdk support (not verified); `internal/mcpclient/client.go:494,337`, `elicit.go`.
- Metric and test: fixture server returning `input_required` once; schema with `$defs` compiles and validates.
- Smallest version: local `$ref` only (the `noLoader` at `client.go:334` already blocks remote loads).
- Unsourced part: whether go-sdk v1.8.0 implements 2026-07-28; check before planning.

Not proposed: programmatic tool calling (needs a code sandbox for tool orchestration; large and overlaps P7), a new edit format (goh already offers search/replace, line ranges and patches; measure P3-1 first).

## 4. Handoffs to other phases
- P4: tool search changes the tool block mid-session and so prompt-cache hits; MCP result flattening changes token budgets.
- P6: Anthropic native `defer_loading`/tool search, and provider `parallel_tool_calls` flags per adapter.
- P7: `trust_annotations` and whether `readOnlyHint` may ever skip approval; MCP OAuth changes in 2026-07-28 (issuer `iss` check, Client ID Metadata Documents).
- P8: per-tool error counts in the journal/trace (P3-1 reads them).
- P9: add `edit_error_rate` and MCP token metrics to `docs/BENCHMARKS.md` reporting.

## 5. Rule compliance
- [x] R1 Read `internal/tools`, `internal/mcpclient`, runtime dispatch, `STATUS.md`, `BENCHMARKS.md`; every claim has `file:line`. `ARCHITECTURE.md` was not read in full (CLAUDE.md summary used).
- [x] R2 Each finding links an official spec, docs, arXiv paper or well-known design; the go-sdk support question is marked unsourced.
- [x] R3 No code, prompts or fixtures from `research/` or other projects; ideas only.
- [x] R4 Only this file was written; no code edits.
- [x] R5 Section 1 lists gaps first; existing features (masking, head+tail, lint-on-edit, parallel reads) are not re-proposed.
- [x] R6 Each proposal names a metric and a test; P3-7 accuracy needs a new small scripted set.
- [x] R7 Effort and smallest version given; no new dependencies proposed.
- [x] R8 Cache, provider, safety, trace and bench work listed as handoffs.
- [x] R9 About 200 lines, plain words.
