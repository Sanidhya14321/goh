# P1 CLI, TUI and integration surface

*Reviewed 18 Dec 2026 against `main` (v1.1.0). Scope: `cmd/harness`, `internal/tui`, `internal/acp`,
`internal/localapi`, `internal/remote`, headless text/JSON mode.*

## 1. Current state (checklist)

Headless (`goh run`)
- [x] Text or JSON output; JSON is the raw versioned event stream — `cmd/harness/main.go:314`, `:718-720`
- [x] Event envelope: `version`, `session_id`, `run_id`, `sequence`, `timestamp`, `type`, `data` — `internal/core/types.go:85-93`
- [x] Exactly one terminal `run_finished` with `status`, `outcome`, `verification_detail`, `error` — `internal/runtime/runtime.go:1659-1676`
- [x] Exit codes for automation: 3 permission, 4 input, 5 budget, 6 failed verification, 130 cancel — `cmd/harness/main.go:818-842`
- [x] Piped stdin as the prompt (1 MiB cap) — `cmd/harness/main.go:369`, `:947`
- [x] Budgets (`--max-tool-calls/-run-seconds/-run-tokens/-run-cost`), `--verify`, `--allow`, `--access` — `cmd/harness/main.go:324-340`
- [x] Fan-out and watch modes — `cmd/harness/parallel.go:48`, `cmd/harness/watch.go:57`
- [ ] **No schema-constrained final answer for the top-level run.** `internal/structured` validates JSON only for child tasks (`internal/structured/output.go:1-3`); CI callers must scrape free text.
- [ ] **No single result record.** `run_finished` has no final reply text, token totals or cost (`runtime.go:1659-1671`); a consumer must fold `assistant_*` and usage events itself.
- [ ] **No published event catalog/schema.** The spec gives only the envelope (`docs/plan/specs/parts/02-cli-events.md:5-6`); payload shapes are documented piecemeal in `docs/USER_GUIDE.md:300-343`. Nothing fails when a new event type ships undocumented.
- [ ] Headless runs cannot be approved by an outside program: a permission request exits 3 (`docs/USER_GUIDE.md:304-305`). `goh serve` covers this for embedders, so this is minor.

TUI
- [x] Bubble Tea host, palette, dialogs, approvals with diff preview — `internal/tui/layout.go:316`, `internal/tui/style.go:117`
- [x] Prompt queue while a run is active (max 5, sent only after a completed run) — `internal/tui/queue.go:13`, `:80-86`
- [x] Cancel run (Ctrl+C / Esc) — `internal/tui/tui.go:660-679`
- [x] Plan mode and approved plan hand-off — `internal/tui/status.go:126`, `internal/runtime/plan_exit.go:53`
- [x] Per-session change list with diffs — `internal/tui/changes.go:10-12`
- [ ] **No mid-run steering.** A typed prompt waits for the run to end (`queue.go:17-39`); the only way to redirect a drifting run is cancel and re-prompt, which loses the in-flight turn.
- [ ] **Deny carries no reason.** Choices are once/session/all/deny (`internal/tui/access.go:135-143`); a denial reaches the model as a fixed string "Permission denied; no operation executed" (`internal/runtime/runtime.go:980-981`). `core.Decision` has no text field (`internal/core/types.go:99-109`).

ACP (`goh acp`)
- [x] ACP v1: `initialize`, `session/new|resume|close|prompt`, `session/cancel` — `internal/acp/server.go:141-202`
- [x] Per-approval `session/request_permission`; tool calls mapped to kinds — `internal/acp/turn.go:66-76`, `:221`
- [x] Client-supplied MCP servers (HTTP capability advertised) — `internal/acp/server.go:169`, `:226`
- [ ] **Tool content is text only.** `toolContent` always sends `type: content` (`internal/acp/turn.go:53-55`); edits never use ACP `diff` content and calls carry no `locations`, so editors cannot show a native diff or follow along.
- [ ] **No `plan` updates.** Todos are not mapped to `sessionUpdate: plan` (no todo handling in `internal/acp/`).
- [ ] **No modes / config options.** Ask/plan/build cannot be switched from the editor.
- [ ] **No `session/load`** (history replay), no client fs/terminal — `docs/USER_GUIDE.md:1070-1075`. Only the fixture client is tested; Zed is unverified (`docs/development/STATUS.md:23`, `:57`).

Serve / attach
- [x] Loopback, bearer-token HTTP API; NDJSON event stream; input challenges; cancel — `internal/localapi/server.go:82-88`, `:294`
- [x] `goh attach` TUI over that API — `internal/remote/client.go`, `cmd/harness/remote_attach.go`
- [ ] **A dropped connection cancels the run** (`internal/localapi/server.go:298-300`; `docs/USER_GUIDE.md:1033-1034`). No way to reconnect and resume the stream; hard 15-minute run deadline (`server.go:245`).
- [ ] No machine-readable API description (OpenAPI or JSON Schema) for embedders.

## 2. Findings from research

| Idea | Source (link) | What it shows | Does goh have it? |
|---|---|---|---|
| Schema-constrained headless answer | [Claude Code headless docs](https://code.claude.com/docs/en/headless) (`--json-schema` → `structured_output`); [Codex non-interactive](https://learn.chatgpt.com/docs/non-interactive-mode) (`--output-schema`, `-o`) | Both leading CLIs let CI ask for a JSON answer validated against a schema and return it in one field | No (child tasks only) |
| One result record with cost/usage | [Claude Code headless docs](https://code.claude.com/docs/en/headless) (`result`, `is_error`, `total_cost_usd`, `session_id`) | Scripts read one object instead of folding a stream | Partly (`run_finished` lacks text/usage) |
| Capability list in the first stream event | [Claude Code headless docs](https://code.claude.com/docs/en/headless) (`system/init` `capabilities`) | Feature-detect instead of version-compare | Envelope `version` only |
| Unattended deny-instead-of-prompt, denials listed in result | [Claude Code headless docs](https://code.claude.com/docs/en/headless) (`--permission-prompts none`, `permission_denials`) | Run continues, model told nobody can approve | goh exits 3 instead; serve covers interactive embedding |
| Steer a running turn | [Codex app-server](https://learn.chatgpt.com/docs/app-server) (`turn/steer` appends input to the in-flight turn) | Redirect without cancelling | No (queue only) |
| Developers intervene when the agent drifts from intent/scope | [arXiv:2611.10058](https://arxiv.org/abs/2611.10058) | Intervention points cluster on drift; >half want agents that are bounded, observable, reversible | Cancel only |
| Incremental, iterative users succeed more | [arXiv:2506.12347](https://arxiv.org/abs/2506.12347) | 19 devs, 33 issues: iterating on agent output beat one-shot | Supports steering + deny-with-reason |
| Fork/correct from execution trace | [arXiv:2611.04466](https://arxiv.org/abs/2611.04466) | Targeted corrections without restarting validated progress improved accuracy | goh has `/fork`, `/timeline`; no mid-run correction |
| Co-planning, action guards | [arXiv:2507.22358 (Magentic-UI)](https://arxiv.org/abs/2507.22358) | Plan editing + text feedback before acting; approvals for irreversible actions | Plan mode yes; text feedback on deny no |
| ACP diff content + locations | [ACP tool calls](https://agentclientprotocol.com/protocol/tool-calls) | `type: diff` with `path/oldText/newText`; `locations` for follow-along | No |
| ACP plan updates | [ACP agent plan](https://agentclientprotocol.com/protocol/agent-plan) | `sessionUpdate: plan` with entries (content, priority, status) | No |
| ACP modes → config options | [ACP session modes](https://agentclientprotocol.com/protocol/session-modes) | Modes (ask/architect/code) settable mid-session; being replaced by session config options | No |
| ACP method surface | [ACP overview](https://agentclientprotocol.com/protocol/overview) | `session/load`, `session/list`, `set_config_option`, fs/terminal client methods, usage/compaction updates | Subset |
| Resumable event streams | [MCP Streamable HTTP, resumability](https://modelcontextprotocol.io/specification/2025-06-18/basic/transports#resumability-and-redelivery); [WHATWG SSE `Last-Event-ID`](https://html.spec.whatwg.org/multipage/server-sent-events.html#the-last-event-id-header) | Disconnect ≠ cancel; client reconnects with last event id and server replays | No (disconnect cancels) |
| Generated protocol schema | [Codex app-server](https://learn.chatgpt.com/docs/app-server) (`generate-json-schema`, `generate-ts`) | Embedders get exact types from the binary | No |

## 3. Proposals (ranked by value ÷ effort)

### P1-1 `goh run --output-schema FILE` and a result summary — Impact H · Effort S · Risk L
- What: (a) Add final reply text, token totals and estimated cost (when priced) to `run_finished`, additively. (b) `--output-schema FILE`: the final reply must be JSON matching the schema; validated with the existing `internal/structured` package (no new dependency, external refs already denied); put the value in `run_finished.structured_output`. Invalid or missing → new exit code 7 and `outcome` unchanged.
- How: `cmd/harness/main.go` (flag, exit code), `internal/runtime/runtime.go:1659` (payload fields), reuse `structured` validate; tell the model the schema in the run message (one line, original wording). Document in `USER_GUIDE.md` exit-code list.
- Metric and test: new `cmd/acceptance` scenario with `cmd/scripted-model` returning valid / invalid / non-JSON replies → exit 0/7/7 and `jq .data.structured_output` present. Unit test in `internal/runtime` for payload fields. `goh-bench` grading can then read one field instead of parsing text (P9 handoff).
- Smallest version: (b) only, prompt-level instruction + post-hoc validation, no repair retry. Note `structured.MaxOutput` is 24 KiB; say so in the flag help.

### P1-2 Deny with a reason — Impact M · Effort S · Risk L
- What: When denying, the user may type one line ("use the existing helper instead"). The text is appended to the tool result so the model changes course instead of guessing.
- How: add `Reason string` to `core.Decision` (`internal/core/types.go:99`); `runtime.go:981` appends it (bounded, e.g. 500 chars, marked as user text); TUI: `r` in the approval bar opens a one-line input (`internal/tui/access.go:135`); localapi input `{"allow": false, "reason": "..."}`; ACP: no change (ACP reject has no text).
- Metric and test: `scripts/e2e/test_tui.py` scenario: deny with reason, assert scripted model's next request contains the reason. Unit test that a reason never sets `Allow`. Real effect measured qualitatively (fewer repeat-denials per session from journal stats).
- Smallest version: TUI + runtime only.

### P1-3 Event catalog + contract test — Impact M · Effort S · Risk L
- What: One generated file listing every public event type and its payload fields; emit a first `run_started` field `capabilities: [...]` for feature detection.
- How: a table in `internal/core` (type → required fields) used by a test that runs the acceptance scenarios and fails on any undocumented type or missing field; render it into `docs/plan/specs/parts/02-cli-events.md`.
- Metric and test: `make test` fails on an undocumented event; count of documented/emitted types = 100%.
- Smallest version: the test plus a Markdown table; skip JSON Schema generation until someone embeds goh.

### P1-4 ACP fidelity: diff, locations, plan — Impact M · Effort S–M · Risk L
- What: For `edit_file/write_file/create_file/apply_patch`, send `type: diff` content (`path`, `oldText`, `newText`) and `locations`; map todo updates to `sessionUpdate: plan`. Then advertise modes via session config options (ask / edits / auto / plan), which map to existing access levels and plan agent.
- How: `internal/acp/turn.go:53-76` (content builder), todo event mapping in `turn.go` event switch; config options in `server.go` `openSession`. File text must come from the change tracker / snapshots already captured, not a re-read.
- Metric and test: extend `scripts/e2e/test_acp.py` to assert diff/plan updates; close STATUS "Manual check: Zed over ACP" with a recorded session.
- Smallest version: diff + locations only (one function).

### P1-5 Mid-run steering — Impact H · Effort M · Risk M
- What: While a run is active, a distinct key (Enter queues as today; e.g. Alt+Enter or `/steer text`) delivers the draft into the running run. The runtime appends it as a user message at the next model-request boundary, never inside a tool batch. Same via localapi `POST /v1/runs/{run}/steer` and attach.
- How: TUI `internal/tui/queue.go` (second path beside queueing); a bounded channel on the agent drained before each request (runtime work → P2 handoff); journal the message so resume/fork see it.
- Metric and test: unit test: steering message lands after the current tool batch, before the next request, and is journaled once. PTY test in `test_tui.py`. Benchmark proxy: number of cancel-and-reprompt events per interactive session (from journals) should drop.
- Smallest version: TUI only, delivered at next request boundary; no API endpoint.

### P1-6 Serve: reconnect instead of cancel — Impact M · Effort M · Risk M
- What: A dropped stream no longer cancels the run. Client reconnects with `GET /v1/runs/{run}/events?after=<sequence>` and gets missed events then the live tail; the run is cancelled only by explicit cancel or a grace timeout (e.g. 60 s with no reader while a challenge is pending).
- How: `internal/localapi/server.go:294-310` (decouple writer from run context; keep a bounded ring of recent events keyed by `sequence`), `internal/remote/client.go` (reconnect loop). Envelope `sequence` already exists.
- Metric and test: `scripts/e2e/test_attach.py`: kill the client mid-run, reattach, assert no gap in `sequence` and one `run_finished`. Unit test for grace timeout.
- Smallest version: in-memory ring only (no journal replay); loopback scope unchanged.

### Considered and not proposed
- `--input-format stream-json` multi-turn stdin (Claude Code style): `goh serve` already gives multi-turn embedding; adding a second protocol doubles the surface.
- Headless deny-instead-of-exit: exit 3 is a clear contract for CI; revisit only if users ask.
- ACP `session/load`, client fs/terminal: wait for a real editor (Zed) check first.

## 4. Handoffs to other phases
- **P2 (loop):** where a steering message enters the loop, how it interacts with stop conditions and verify/repair; plan-mode semantics if ACP config options switch it mid-run.
- **P4 (context):** steering messages and deny reasons should not break the prompt-cache prefix (append-only).
- **P7 (safety):** a deny reason must never be parsed as a grant; consider an ActionGuard-style "maybe irreversible" classifier ([arXiv:2507.22358](https://arxiv.org/abs/2507.22358)).
- **P8 (persistence):** reconnect replay from the journal needs the tail-only open listed in `STATUS.md:59-60`; usage/cost totals in `run_finished` should come from the existing cost accounting.
- **P9 (eval):** let `goh-bench` read `structured_output` / summary fields; add the event contract test to the acceptance gate.

## 5. Rule compliance
- [x] R1 Code read first; every current-state claim cites `file:line`.
- [x] R2 Each idea links official docs, a spec or an arXiv paper; links were opened during this review, except arXiv:2507.22358 (seen via search results and the Microsoft Research page) and the WHATWG SSE link (cited by the MCP spec). arXiv 2611.x papers are recent preprints, not peer reviewed.
- [x] R3 Ideas only; no code, prompts or fixtures copied from `research/` or other projects.
- [x] R4 No code edits; only this file written.
- [x] R5 Gaps listed before proposals; existing features (queue, plan mode, budgets, exit codes, serve/attach) not re-proposed.
- [x] R6 Each proposal names a test (`make test`, acceptance, `scripts/e2e`) and a metric; P1-2 and P1-5 real-world effect is only a journal proxy.
- [x] R7 Effort and smallest version given; no new dependencies (P1-1 reuses `santhosh-tekuri/jsonschema`, already pinned).
- [x] R8 Loop, cache, safety, persistence and bench work named as handoffs only.
- [x] R9 Under 250 lines, plain words.
