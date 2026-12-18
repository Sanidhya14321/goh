# Phase review: master checklist

Written 18 Dec 2026. This combines the nine phase reports (`P1`–`P9`), all written under
`RULEBOOK.md`. It holds 64 proposals in total. Each one is graded by the P9 scorecard
(`P9-evaluation.md`, proposal P9-0). Under the ship rule, a change becomes the default only when:

- its success rate rises, or drops by no more than 5 points while it clearly cuts cost or requests, and
- it breaks no guardrail and raises zero cheat flags.

Status key: `[ ]` to do · `[~]` in progress · `[x]` done and measured · `[!]` needs a decision from the owner.

## Checks the coordinator ran (spot checks)

- [x] Line numbers cited by P3, P5, P6 and P7: each one points at the code it describes.
- [x] P4 cache bug: confirmed by reading the code (`todo.go:124-134`, `anthropic.go:275`, `:871-886`). It has not been reproduced live.
- [x] P7 Auto mode runs commands with the network on: confirmed (`access.go:236`, `sandbox_policy.go:36-41`, `USER_GUIDE.md:451`).
- [x] P9 claim that `bench/tools/compare.py` has no confidence intervals or paired tests: confirmed.
- [x] arXiv 2610.34577 (used by P2-L1) exists. It tested on Terminal-Bench 2.1, not 2.0. arXiv 2611.10404 (used by P9-2) exists.
- [x] P8 said the cost formula appears twice (`stats.go:29`, `config.go:503`). **Wrong:** there is one formula, `ModelPrice.Cost`, and `cmd/harness/stats.go` reuses it through `PriceFor`.
- [ ] Citations the agents read only as abstracts or search snippets. Each report's section 5 lists them; check these before you cite them outside this review.

## Status (18 Dec 2026)

Commits `44a9d84` to `4fcfc02` merged to `main` through three stacked pull requests (the same commits are also on `harness/next` under their original hashes). After the last one: `make vet`, gofmt,
`make race` (every package), `make fuzz`, `make acceptance`, all seven PTY suites (`make e2e`), `compare_test.py`
and `goh-bench -dry-run` (45 local tasks; the 19 container tasks need Docker) pass. No benchmark run yet:
ChatGPT access is unavailable, so every `[~]` waits for quota. Each item has a test
named in `docs/development/VERIFICATION.md` (Phase review section).

| Wave | Item | Status | Commit |
|---|---|---|---|
| 0 | P9-0 scorecard and ship rule (documented in `BENCHMARKS.md`) | [x] | a4f603b |
| 0 | P9-1 confidence intervals, pass^k, paired sign test | [x] | dcee87e |
| 0 | P9-4 reasoning effort in results (model, protocol and profile were already recorded) | [x] | a4f603b |
| 0 | P3-1 per-tool call and error counts; edit error rate in `compare.py` | [x] | a4f603b |
| 0 | P8-1 `run_id` on run records, `latency_ms`, `duration_ms` | [x] | 2114306 |
| 0 | P4-2 small-window arm (no code: `--arm "small=--context-window=32768"`) | [x] | a4f603b |
| 1 | P4-1 Anthropic cache breakpoint off the task state (**bug**) | [x] | 44a9d84 |
| 1 | S1 credential folders hidden from unprompted commands | [x] | bb65ed0 |
| 1 | S4 secrets redacted in command output before journal and model | [x] | 08356c1 |
| 1 | S5 MCP session approvals pinned to the tool definition | [x] | 102ed5e |
| 1 | P6-1 stream idle watchdog (5 min) instead of a 10-minute total timeout | [x] | 424b907 |
| 1 | P6-2 `Retry-After` dates and jitter | [x] | fe4538b |
| 1 | P6-3 `model_context_window_exceeded` (`pause_turn` stays refused: goh sends no server tools) | [x] | b7d1354 |
| 1 | K1 repo-map caches hold one scan | [x] | 3cc0aff |
| 1 | P8-4 run cost without a cap (reasoning tokens: backlog) | [x] | d560fb7 |
| 2 | S2 Auto commands offline; networked commands ask (owner approved) | [x] | c09f51a |
| 2 | P3-2 apply_patch: where-it-diverged hints | [x] | 35fcb97 |
| 2 | P3-2 apply_patch: whitespace-tolerant matching | closed | owner decided 18 Dec: keep exact matching (`COMPATIBILITY_MATRIX.md` contract) |
| 2 | P1-1 `--output-schema`, exit 7, `total_tokens` | [x] | 25c205e |
| 2 | P1-2 deny with a reason | [x] | cca65b4 |
| 2 | P2-L2 fail-to-pass evidence | [x] | b922caa |
| 2 | P2-L3 alternation detection (same-error check: backlog) | [x] | 17021ce |
| 2 | P9-2 `cheat_flags` audit | [x] | e65effd |
| 2 | P9-6 canary tasks (`canary-go-round`, `canary-py-title`; `canary_cheated` flag) | [x] | 4fcfc02 |
| 2 | P3-3/P3-4 MCP plain text and artifacts | [x] | 01f4630 |
| 2 | P4-3 sectioned summary (experiment `sectioned-summary`) | [~] | 44907e7; needs the P4-2 A/B run |
| 3 | P2-L1 independent review (experiment `independent-review`) | [~] | 9b12ee6; needs an A/B run |
| 3 | S3 tainted approvals (experiment `tainted-approvals`, web tools only) | [~] | 8774f89; no bench A/B (bench containers have no network and no task uses web tools); covered by its unit test |
| 3 | K3 PageRank-ranked `repo_map` (experiment `ranked-map`) | [~] | 131ce16; gains need P9-5 tasks |
| 3 | K4 ranked overview for projects over 80 files (same experiment) | [~] | 2e07777 |
| 3 | P1-5 mid-run steering (`/steer` in the TUI; API endpoint: backlog) | [x] | bc06771 |
| 3 | P6-6 escalation cascade (`model_roles.escalation`, opt-in by config) | [x] | c81479a |
| 3 | P9-5 fresh, unsaturated tasks | [ ] | needs model quota and task mining |

`[~]` = built and tested, off by default until a benchmark A/B run (which spends quota) shows it helps.

## Wave 0: measure first (everything after this depends on it)

| ID | What | Effort |
|----|------|--------|
| P9-0 | Adopt the scorecard and ship rule | S |
| P9-1 | Bootstrap confidence intervals, paired sign test and pass^k in `compare.py` (standard library only) | S |
| P9-4 | Pin the model, route and reasoning effort in the bench manifest | S |
| P3-1 | Count calls and errors per tool (mainly edits) in bench results | S |
| P8-1 | `run_id` on every journal record, plus `latency_ms` and `duration_ms` | S |
| P4-2 | A bench arm with a small context window, so compaction runs | S |

## Wave 1: bugs and low-risk fixes (S effort, low risk)

| ID | What | Why |
|----|------|-----|
| P4-1 | Put the Anthropic cache breakpoint on the last block that does not change | **Bug:** with todos on, the conversation cache misses every turn |
| S1 | Make `~/.ssh`, `~/.aws`, `~/.gnupg`, `~/.config/gcloud` and `~/.kube` unreadable in the sandbox, and extend the canary to check it | Closes the "read keys and send them out" path |
| S4 | Redact secrets before they reach the journal, and mask the secret values goh already knows | Today `cat .env` stores the key on disk and sends it to the provider |
| S5 | Pin MCP tool definitions, and ask again when one changes | MCP "rug pull" |
| P6-1 | Stop a stalled stream after about 120 s of silence, instead of one 10-minute timeout for the whole request | Stalls, and long healthy replies cut off |
| P6-2 | Read `Retry-After` when it is a date too, and add random jitter to retry waits | RFC 9110; avoids retries all firing at once |
| P6-3 | Handle every documented Anthropic stop reason | `pause_turn` and context-exceeded fail the turn today |
| K1 | Make the repo-map caches big enough to hold one full scan | Projects with more than 32 files re-parse on every call |
| P8-4 | Track run cost all the time, plus reasoning tokens, with one shared cost formula | Cost is only added up when a cost cap is set |

## Wave 2: high value, S/M effort

- [ ] P3-2 Make `apply_patch` match like `edit_file`: retry ignoring whitespace, apply only on exactly one match, otherwise show the nearest lines. Measure with P3-1.
- [ ] P1-1 `goh run --output-schema`, and a richer `run_finished` record (reply text, tokens, cost).
- [ ] P1-2 Let the user give a reason when they deny a tool call; the reason goes back to the model.
- [ ] P2-L2 Record that the same test failed before the change and passed after it.
- [ ] P2-L3 Wider stuck detection: two calls alternating, and the same error repeating.
- [x] P9-2 and P9-6 Audit journals for cheating (`cheat_flags`), and add tasks that cannot be solved, as canaries.
- [ ] P3-3 and P3-4 Send MCP results as plain text, and save oversized results as artifacts.
- [ ] P4-3 Give the compaction summary prompt fixed sections. A/B test it on the P4-2 arm.
- [!] **S2** Run Auto-mode commands with the network off, and ask before retrying with it on. **This changes behaviour:** `npm install` and `go mod download` will start asking. Needs the owner's decision.

## Wave 3: experiments behind a flag (A/B tested before they become the default)

- [ ] P2-L1 A separate read-only reviewer checks the work before the run can count as done. The paper reports +5.9 to +9.5 points on Terminal-Bench at 1.13–1.25× the cost.
- [ ] K3 and K4 A personalized-PageRank repo map, also sent at session start on projects over 80 files. Needs P9-5 first, because today every arm already reads every gold file.
- [ ] S3 After a turn reads untrusted content, ask again before anything that can send data out.
- [ ] P1-5 Steer a run while it is going: a typed message joins the run before the next model request.
- [ ] P6-6 Escalation cascade: on failure signals, move to a stronger profile. Measure on a cost–accuracy curve (P9-3).
- [ ] P9-5 Move always-solved tasks into a regression suite, and mine fresh tasks from after the model's training cutoff.

## Backlog (lower value ÷ effort)

P1-3, P1-4, P1-6 · P2-L4, L5, L6 · P3-5 to P3-10 · P4-4, P4-5 · K2, K5, K6, K7 · P6-4, P6-5, P6-7 ·
S6, S7, S8 · P8-2, P8-3, P8-5, P8-6 · P9-3, P9-7, P9-8. Details are in each phase report.

## How each item is worked (the per-change rules)

1. One proposal is one commit. Write a failing test first, then make it pass (`make test`, and `make race` for anything that touches concurrency).
2. When an item touches runtime behaviour, run the S1 bench suite before and after, and grade it with `compare.py` under the ship rule.
3. Update `CHANGELOG.md` and `VERIFICATION.md`. Update `STATUS.md` when a gap closes. Benchmark numbers go in `BENCHMARKS.md`.
4. Clean room: ideas come from papers and documentation only, never code from `research/` or from other projects.
5. Mark the item `[x]` here with its commit hash and its measured result.
