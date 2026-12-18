# P8 Persistence and observability

Scope: `internal/session` (journal, export, fork, salvage, stats, compaction records), runtime
events and journal writes in `internal/runtime`, cost and usage accounting, `goh replay`.

## 1. Current state (checklist)

Already strong (do not redo):
- [x] Append-only JSONL journal, one writer (flock), `fsync` after every record — `internal/session/session.go:358-412`
- [x] Crash recovery: a torn tail is truncated and a `recovery` record is written — `internal/session/session.go:226-241`
- [x] Write-ahead tool start: `tool_start` is durable before the tool runs; a start without a result is an "uncertain effect", never replayed, needs an explicit `recovery_ack` — `internal/session/session.go:1-3,432-473`, `internal/runtime/runtime.go:1111-1118,659-660`
- [x] Sticky failure: after one failed write the journal refuses more writes — `internal/session/session.go:380-382,404-407`
- [x] Read-only view for attach (no lock, no repair) — `internal/session/session.go:65-68`
- [x] Salvage of a damaged journal into a new session — `internal/session/salvage.go:114`
- [x] Fork, fork before turn N, portable export/import with strict validation — `internal/session/portable.go:79-215`
- [x] Compaction records with a hash receipt over the saved view and evidence — `internal/session/compaction.go:41-62`
- [x] Markdown and HTML transcripts with secret redaction — `internal/session/transcript.go:77,94`, `internal/session/html.go:49`
- [x] Usage per model call with cache read/write tokens, purpose and `discarded` flag — `internal/runtime/routing.go:147-164`
- [x] Usage normalized so `Prompt` includes cached tokens on every adapter — `internal/core/types.go:67-76`, `internal/provider/anthropic.go:506-528`, `internal/provider/responses.go:237-241`
- [x] `goh stats`: tokens, tool calls and tool errors per model/tool, optional cost from configured prices — `internal/session/stats.go:63-140`, `cmd/harness/stats.go:73`
- [x] Versioned public event stream (session_id, run_id, sequence, time) — `internal/core/types.go:85-93`, `internal/runtime/runtime.go:306-315`
- [x] Opt-in phase timing (`GOH_PHASES=1`): per-request latency, first-text time, retry wait, tool time; not journaled — `internal/runtime/phases.go:10-17`
- [x] Run outcome on `run_finished` (status, duration, run_id, verification outcome, usage_missing_calls) — `internal/runtime/runtime.go:1660-1676`
- [x] Cross-model replay of a session's prompts — `cmd/harness/replay.go:20-28`
- [x] Subagent child sessions linked to the parent — `internal/runtime/subagents.go:203`

Missing or weak:
- [ ] **Journal records cannot be grouped by run.** `run_started`, `tool_start`, `usage`, `model_route` carry no `run_id`; only `run_finished` does (`internal/runtime/runtime.go:655,1114,1660`, `internal/runtime/routing.go:160`). Grouping relies on record order, which breaks for interleaved subagents and makes trace export and failure analysis fragile.
- [ ] **No per-call latency in the journal.** `usage` has no duration; tool time is only derivable from record times (ms) and phase timing is off and never saved (`internal/runtime/phases.go:10-17`). Post-hoc "where did the time go" for a bench run is not possible.
- [ ] **No standard trace export.** No OpenTelemetry anywhere (`grep -r otel internal cmd` finds nothing). Users cannot load a session into Jaeger, Langfuse, Phoenix, Datadog, Honeycomb.
- [ ] **No trajectory failure analysis.** Failures end as `status` + `error` string. Nothing tags loops, tool-error streaks, missing verification, or premature stop. Bench (P9) cannot say *why* runs fail without manual reading.
- [ ] **Cost only computed when a cap is set.** `runCost` is summed only when `max_run_cost > 0` (`internal/runtime/routing.go:152`); no per-run cost on `run_finished`.
- [ ] **Reasoning tokens not recorded.** `core.Usage` has no reasoning field (`internal/core/types.go:67-76`); OpenAI reports them in output details. Cost is right (they are in completion) but the split is lost.
- [ ] **Two copies of the cost formula** — `internal/session/stats.go:29-39` and `internal/core/config.go:503-514`. Same math today; can drift.
- [ ] **No tamper evidence.** Compaction has a receipt, but ordinary records do not; an edited journal is undetectable. Matters for bench tamper detection and audit.
- [ ] **Open reads every record** (9.6 ms, 23 MB at 20,000 records) — already listed in `docs/development/STATUS.md:59-60`; no snapshot/checkpoint record.

## 2. Findings from research

| Idea | Source (link) | What it shows | Does goh have it? |
|------|---------------|---------------|-------------------|
| GenAI spans: `invoke_agent`, `chat {model}`, `execute_tool {tool}` | [OTel GenAI agent spans](https://raw.githubusercontent.com/open-telemetry/semantic-conventions-genai/main/docs/gen-ai/gen-ai-agent-spans.md), [OTel GenAI spans](https://opentelemetry.io/docs/specs/semconv/gen-ai/gen-ai-spans/) | Vendor-neutral span tree for an agent run; status "Development", so pin the version | No |
| Cache token attributes | [OTel gen-ai attribute registry](https://opentelemetry.io/docs/specs/semconv/attributes-registry/gen-ai/) | `gen_ai.usage.cache_read.input_tokens`, `gen_ai.usage.cache_creation.input_tokens` used by cost tools | Data yes, export no |
| Back-ends accept these spans | [Datadog OTel instrumentation](https://docs.datadoghq.com/llm_observability/instrument/otel_instrumentation.md), [Honeycomb agents](https://docs.honeycomb.io/send-data/use-cases/agents.md) | One export reaches many tools | No |
| Durable execution = event log + replay of finished steps | [DBOS/Temporal/LangGraph compared](https://hackernoon.com/durable-execution-for-ai-agents-langgraph-dbos-inngest-and-temporal-compared), [InfoQ: Temporal + OpenAI Agents SDK](https://www.infoq.com/news/2025/09/temporal-aiagent) | Steps are journaled before/after; non-idempotent side effects still need care; async checkpoints can lose the tail | Yes, with a stricter rule (never replay uncertain tools, fsync per record) |
| MAST failure taxonomy | [Cemri et al., arXiv:2503.13657 (NeurIPS 2025)](https://arxiv.org/abs/2503.13657) | 14 failure modes in 3 groups (specification, inter-agent misalignment, task verification); LLM judge agrees well with humans (kappa 0.88 between annotators) | No |
| TRAIL trace error taxonomy | [Deshpande et al., arXiv:2505.08638](https://arxiv.org/abs/2505.08638) | Reasoning / planning / execution error types located on OTel spans; best model ~11% at locating errors → cheap deterministic signals matter | No |
| Failure attribution (which step) | [Zhang et al., Who&When, ICML 2025](https://proceedings.mlr.press/v267/zhang25cq.html) | Locating the decisive error step is hard even for strong models | No |
| Cached-token pricing | [Anthropic prompt caching](https://platform.claude.com/docs/en/build-with-claude/prompt-caching) | Writes 1.25x (5 min) or 2x (1 h), reads ~0.1x base input, model-dependent | Partly: one write price, no 5 min vs 1 h split |
| Reasoning tokens in usage | [OpenAI Agents SDK usage ref](https://openai.github.io/openai-agents-python/ref/usage) | Usage carries cached input and reasoning output details | Cached yes, reasoning no |
| Hash-chained append-only log | [RFC 6962 Certificate Transparency](https://www.rfc-editor.org/rfc/rfc6962) | Append-only logs made tamper-evident with hashes | Only compaction receipts |

## 3. Proposals (ranked by value ÷ effort)

### P8-1 Correlation and latency fields on every journal record — Impact H · Effort S · Risk L
- What: add `run_id` to `run_started`, `tool_start`, `tool_result`, `usage`, `model_route`, `provider_failover`, `permission`; add `latency_ms` (and `first_token_ms` when streaming) to `usage`; add `duration_ms` to `tool_result`. Optional fields, so old journals and readers still work.
- How: `internal/runtime/runtime.go` (`start`, `finish`, run start at :655), `internal/runtime/routing.go` (`recordUsage`, route/failover). Phase timer already measures these; pass the numbers through.
- Metric and test: new runtime test with `cmd/scripted-model` asserting every record between `run_started` and `run_finished` has the same `run_id`, and `usage.latency_ms > 0`. `make test` green; portable export round-trip test still passes.
- Smallest version: `run_id` on the four record types plus `latency_ms` on `usage`. Everything below builds on this.

### P8-2 Offline OpenTelemetry trace export from the journal — Impact H · Effort M · Risk L
- What: `goh sessions export ID --format otlp-json` writes OTLP/JSON spans: one `invoke_agent` span per run, `chat {model}` per `usage` record, `execute_tool {name}` per tool pair, child sessions nested via `subagent_parent`. Attributes: `gen_ai.operation.name`, `gen_ai.request.model`, `gen_ai.usage.input_tokens`/`output_tokens`/`cache_read.input_tokens`/`cache_creation.input_tokens`, `gen_ai.conversation.id` = session id, error status from `tool_result.error` and `run_finished.status`. No prompt or output content (content capture is opt-in in the spec and goh journals hold code); semconv version pinned in resource attributes.
- How: new `internal/session/otlp.go` beside `html.go`; one case in `cmd/harness/sessions.go:159`. Hand-written structs with `encoding/json`, **no new dependency**. Trace/span IDs derived from session id + record index so exports are deterministic.
- Metric and test: golden-file test from a fixed journal in `internal/session/testdata`; manual check that the file loads in a local Jaeger/Phoenix (OTLP/JSON file import). Metric: 100% of `usage` and tool records map to a span.
- Smallest version: file export only. Live OTLP push from `goh run` (needs the OTel Go SDK = new dependency, update `DEPENDENCIES.md`) stays a later, separate decision.

### P8-3 Deterministic trajectory failure tags — Impact H · Effort M · Risk M
- What: `goh sessions analyze ID [--format json]` scans a journal and emits tags with the record index where each starts, grouped by MAST/TRAIL-style families:
  - execution: tool-error streak (≥3 consecutive errors), repeated identical tool call (same name+args ≥3), invalid tool call halt, uncertain effects left;
  - planning/loop: budget exhausted, turn limit, compaction followed by repeated reads of the same file;
  - verification (MAST "task verification"): completed with no verification run, verification failed then stop, edits after the last passing verification;
  - specification: run ended asking a question / needs_permission.
  No LLM judge in the first version (TRAIL shows models locate errors poorly; deterministic rules are cheap and reproducible).
- How: new `internal/session/analyze.go` reading records like `stats.go:63`; one subcommand in `cmd/harness/sessions.go`. Bench handoff: `goh-bench` aggregates tags per failed task.
- Metric and test: unit tests with small synthetic journals per tag. Quality: hand-label 20 failed Terminal-Bench sessions; report precision/recall of tags vs labels (target: ≥1 correct tag on ≥70% of failures).
- Smallest version: four tags (error streak, repeated call, no verification, budget exhausted).

### P8-4 Always-on run cost and reasoning tokens — Impact M · Effort S · Risk L
- What: compute `runCost` whenever a price exists, not only under `max_run_cost` (`routing.go:152`); write `estimated_cost_usd` and per-run token totals on `run_finished`; add `ReasoningTokens` to `core.Usage` (Responses and Chat adapters) and to `usage` records; show cache hit ratio (`cache_read / prompt`) in `goh stats`. Make `session.ModelUsage.Estimate` call `core.ModelPrice.Cost` so there is one formula.
- How: `internal/runtime/routing.go`, `internal/runtime/runtime.go:1660`, `internal/core/types.go`, `internal/provider/responses.go`, `internal/provider/chat.go`, `internal/session/stats.go`, `cmd/harness/stats.go`.
- Metric and test: extend `cmd/harness/stats_cost_test.go` and a scripted-model run with a configured price; assert `run_finished.estimated_cost_usd` equals the sum over `usage`. Cache hit ratio becomes a reported number in `docs/BENCHMARKS.md` runs (feeds P4).
- Smallest version: cost on `run_finished` plus one shared formula. Separate 5-min vs 1-h cache-write price only if a provider adapter starts sending 1-h TTL.

### P8-5 Hash-chained journal records — Impact M · Effort M · Risk M
- What: each version 3 record carries `prev` = SHA-256 of the previous line. `goh sessions verify ID` checks the chain; salvage and import start a new chain and say so. Detects edits, deletions and reordering (not a determined attacker who rewrites the whole file; that would need an external anchor, out of scope).
- How: `internal/session/session.go` (`appendAt`, `readRecords`, `validVersion`), `portable.go` derive path. Keep reading v1/v2.
- Metric and test: fuzz target (`make fuzz`) that flips a byte in a middle record and expects verify to fail; benchmark `Append` before/after (hashing one line is negligible next to `fsync`). Bench handoff: `goh-bench` tamper detection can check the agent did not rewrite its own journal.
- Smallest version: write `prev`, verify on `sessions verify` only (never block open).

### P8-6 Checkpoint record for fast open — Impact L · Effort L · Risk M
- What: event-sourcing snapshot: a `checkpoint` record every N records holding the derived state (history length, pending effects, last compaction index) so resume/attach can read from the last checkpoint. Already noted as open in `STATUS.md:59-60`.
- Metric and test: open time and memory at 20,000 records (existing measurement: 9.6 ms, 23 MB). Only worth doing if a real session gets slow; today it is not.
- Smallest version: none yet; keep as a watch item.

## 4. Handoffs to other phases
- P2 (main loop): use P8-3 tags live (e.g. stop or re-plan on a repeated-call loop) — detection lives here, reaction belongs to the loop.
- P3 (tools): idempotency keys / "safe to retry" flags per tool so uncertain effects of read-only tools could be auto-acknowledged.
- P4 (context): cache hit ratio from P8-4 as the metric for prompt-cache work; 1-h cache TTL pricing.
- P6 (providers): populate reasoning tokens and cache-write tokens on every adapter; per-request latency source for P8-1.
- P7 (safety): hash chain (P8-5) as part of audit; redaction policy for any future content capture in traces.
- P9 (bench): aggregate P8-3 tags and P8-4 cost per task in `goh-bench` results and `docs/BENCHMARKS.md`; journal tamper check with P8-5.
- P1 (CLI/TUI): `/status` or `/timeline` could show per-call latency and cost once P8-1/P8-4 land.

## 5. Rule compliance
- [x] R1 Read `internal/session`, runtime journal writes, `ARCHITECTURE.md` journal section and `STATUS.md`; claims cite `file:line`.
- [x] R2 Every research row links a paper, spec or official doc found in this session; none invented. The 1.25x/2x/0.1x cache prices are model-dependent per the Anthropic page.
- [x] R3 No code, prompts or fixtures from `research/` or other projects; ideas only.
- [x] R4 No code edited; this file is the only write.
- [x] R5 Section 1 lists existing strengths first so proposals skip them (durable tool starts, salvage, fork, receipts, stats).
- [x] R6 Each proposal names a test (`make test`, `make fuzz`, golden file) or a bench metric; P8-6 marked as measure-only.
- [x] R7 Effort and smallest version given; only P8-2's optional live push would add a dependency, called out.
- [x] R8 Loop reaction, tool idempotency, provider fields and bench aggregation handed off in section 4.
- [x] R9 About 150 lines, plain words.
