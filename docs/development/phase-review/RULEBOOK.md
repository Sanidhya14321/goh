# Phase review rulebook

Nine agents each review one phase of the harness. Every agent follows these rules, so the
reports can be compared and graded side by side.

## Phases

| # | Phase | Main code |
|---|-------|-----------|
| P1 | CLI, TUI and integration surface (headless, ACP, serve/attach) | `cmd/harness`, `internal/tui`, `internal/acp`, `internal/localapi`, `internal/remote` |
| P2 | Agent main loop: planning, stop conditions, verify/repair, subagents | `internal/runtime` (loop, subagents, todos) |
| P3 | Tool calling and execution (schemas, patch grammar, shell, parallel calls, MCP) | `internal/tools`, `internal/mcpclient`, runtime dispatch |
| P4 | Context engineering: system prompt, compaction, prompt caching, token budget | `internal/runtime` (prompts, compaction), `internal/provider` (cache) |
| P5 | Knowledge base and code knowledge graph: repo map, memory, LSP, retrieval, skills | `internal/tools` (repo map), `internal/memory`, `internal/lspclient`, `internal/skills` |
| P6 | Model and provider layer: adapters, routing, failover, streaming, retries | `internal/provider`, `internal/core` (routing) |
| P7 | Safety: permissions, sandbox, secrets, rewind/undo | `internal/sandbox`, runtime policy, `internal/rewind`, `internal/snapshots`, `internal/secretstore` |
| P8 | Persistence and observability: journal, resume/fork, traces, cost, telemetry | `internal/session`, runtime events |
| P9 | Evaluation and benchmarks | `cmd/bench`, `bench/`, `cmd/acceptance`, `docs/BENCHMARKS.md` |

## Rules

- **R1 Read first.** Read the code for your phase and the related parts of `docs/ARCHITECTURE.md` and `docs/development/STATUS.md` before you research. Cite `file:line` for every claim about the current state.
- **R2 Primary sources.** Back each improvement with a paper (arXiv or a venue), official docs or a well-known open-source design, and link it. Prefer 2024–2026 work. Never invent a citation. If you cannot find a source, mark the idea `unsourced`.
- **R3 Clean room.** Never copy code, prompts or fixtures from `research/` or from any other project. Describe ideas only. Keep to the `docs/ORIGIN_LEDGER.md` rules.
- **R4 Read-only.** Do not edit code. Write one file only: `docs/development/phase-review/P<n>-<slug>.md`.
- **R5 Gaps before features.** First list what is missing or weak compared with the state of the art. Then propose fixes. Skip ideas the harness already has.
- **R6 Measurable.** Each proposal names a metric and how to measure it with `goh-bench`, `make test` or a new test. If it cannot be measured, say so.
- **R7 Smallest change.** Give each proposal an effort (S < 1 day, M 1–3 days, L > 3 days) and the smallest version that still pays off. Do not add dependencies without saying so.
- **R8 Stay in your phase.** Name ideas that belong to another phase as handoffs. Do not develop them.
- **R9 Short.** Keep the report under about 250 lines, written in plain words.

## Report template

```
# P<n> <Phase name>

## 1. Current state (checklist)
- [x] <capability that exists> — `path:line`
- [ ] <capability that is missing or weak> — why it matters

## 2. Findings from research
| Idea | Source (link) | What it shows | Does goh have it? |

## 3. Proposals (ranked by value ÷ effort)
### <ID> <title>  — Impact H/M/L · Effort S/M/L · Risk H/M/L
- What: ...
- How (files to touch): ...
- Metric and test: ...
- Smallest version: ...

## 4. Handoffs to other phases
## 5. Rule compliance
- [x] R1 … R9 (one line each, with any exceptions)
```
