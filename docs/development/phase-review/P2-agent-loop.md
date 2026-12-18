# P2 Agent main loop: planning, stop conditions, verify/repair, subagents

Scope: `internal/runtime` turn loop (`runtime.go` `Run`), completion checks and outcomes (`outcome.go`,
`experiments.go`), the verify/repair cycle (`verify.go`), budgets and loop guard (`budget.go`, `repeat.go`),
todos, plan mode, questions and subagents (`todo.go`, `plan_exit.go`, `question.go`, `subagents.go`).

## 1. Current state (checklist)

Loop and stop conditions
- [x] ReAct-style turn loop bounded by `MaxTurns` (default 64) — `internal/runtime/runtime.go:763`, `internal/core/config.go:251`
- [x] Distinct end states: `completed`, `failed`, `budget_exhausted`, `needs_input`, `needs_permission` — `runtime.go:879`, `runtime.go:949`, `runtime.go:1011`, `runtime.go:1109`
- [x] Run budgets for tool calls, tokens, cost, time, shared with children — `runtime.go:879`, `subagents.go` (child budget checks in `executeTask`)
- [x] Budget notes at 50/75/90% of a cap, on the newest tool result so the cache prefix holds (BATS-style) — `budget.go:10-19`
- [x] Empty reply is a failure, never committed — `runtime.go:810-815`
- [x] Loop guard: third identical consecutive call needs fresh approval — `repeat.go:17`, `repeat.go:26-45`
- [ ] Loop guard only sees *identical consecutive* calls. Alternating A/B/A/B calls, the same error from different calls, or many turns with no file or check progress go unnoticed until `MaxTurns` — wastes budget on stuck runs.

Completion and verification
- [x] Run outcome separate from status: `no_changes`, `verified`, `unverified`, `failed_verification` — `outcome.go:14-19`, `outcome.go:218-229`, `verify.go:16`
- [x] Evidence record (what check, scope, revision, exit code) in `run_finished` — `outcome.go:37-52`, `outcome.go:232-249`
- [x] Change tracking via project fingerprint, also for shell/task/jobs — `outcome.go:28-32`, `outcome.go:191`
- [x] One-time completion check when changes are unchecked, tests were name-filtered only, or a test double was written in this run — `outcome.go:302-322`, `outcome.go:442-452`
- [x] User-configured `verify` command with bounded repair (default 1, max 3), re-run when the verifier rewrites files, durable effect journaling — `verify.go:24-127`, `config.go:94`, `config.go:301`
- [x] Experiments (off): `submission-evidence`, `task-recitation` — `experiments.go:101-106`, `experiments.go:244-249`; both measured as no gain (`docs/BENCHMARKS.md` "Experiments" and TB2 "After the research round")
- [ ] No *independent* check of whether the change does what was asked. All gates are self-checks by the same context (reminder, recitation, evidence) or the user's test command. The remaining misses are exactly this kind: "incomplete fixes that pass the project's own tests but not the hidden ones" (`docs/BENCHMARKS.md:19-20`) and 12 TB2 tasks with a wrong solution (`docs/BENCHMARKS.md:82`), where recitation fixed 0 of 7 (`docs/BENCHMARKS.md:106-109`).
- [ ] Evidence does not record *fail-to-pass*: whether some check failed before the change and passed after it. A pass on a test that never exercised the bug looks the same as a real reproduction — `outcome.go:37-52` has no such field.
- [ ] Without `verify` configured (the default), nothing runs a check after the model's last word; only a reminder is sent — `verify.go:26`, `outcome.go:302-305`.

Planning, todos, questions
- [x] Read-only plan agent that proposes the switch to build via `plan_exit` approval — `plan_exit.go:12-19`
- [x] Todo list re-injected after the conversation as data, not in the system prompt (cache-safe, recency) — `todo.go:98-135`
- [x] Structured `question` tool, run pauses as `needs_input` headless — `question.go:21-27`, `runtime.go:935-949`

Subagents
- [x] `task` tool with `explore` (read-only) and `general` children, resumable `task_id`, `output_schema` validated JSON answers — `subagents.go:40-49`, `subagents.go` `executeTask` (`structured.Validate`)
- [x] Child limits: 16 turns, 180 s, 8 tasks per run, no nested delegation, separate approvals — `subagents.go:21-23`, `subagents.go:150-151`, `policy.go:21`
- [x] Children are sequential by design (`docs/development/DESIGN_DECISIONS.md` "Subagents"); only adjacent read-only tools batch, max 4 — `runtime.go:1056-1077`
- [ ] No reviewer/critic child type. The `explore` child plus `output_schema` already has all parts needed for one, but nothing in the loop calls it.

## 2. Findings from research

| Idea | Source (link) | What it shows | Does goh have it? |
| --- | --- | --- | --- |
| Reason-act loop | [ReAct, arXiv:2210.03629](https://arxiv.org/abs/2210.03629) | Interleaved thought and tool use | Yes, the base loop |
| Verbal self-reflection after failure | [Reflexion, arXiv:2303.11366](https://arxiv.org/abs/2303.11366) | Feeding failure feedback back improves retries | Yes, verify output handed back (`verify.go:117-124`) |
| Self-repair has quickly diminishing returns | [Is Self-Repair a Silver Bullet?, arXiv:2306.09896](https://arxiv.org/abs/2306.09896) | Gains depend on feedback quality; more rounds rarely pay | Yes, repair capped at 1 by default, 3 max — keep |
| Agent-computer interface, guarded edits | [SWE-agent, arXiv:2405.15793](https://arxiv.org/abs/2405.15793), [ACI docs](https://princeton-nlp.github.io/SWE-agent/background/aci) | Linter-guarded edits, bounded viewers help | Mostly (P3 owns edit tools) |
| Reproduction tests filter patches | [Agentless, arXiv:2407.01489](https://arxiv.org/abs/2407.01489) | Generate a test that reproduces the issue, use it plus old tests to select patches | No fail-to-pass notion |
| Fail-to-pass tests as a fix filter | [SWT-Bench, arXiv:2406.12952](https://arxiv.org/abs/2406.12952) | Generated reproduction tests double SWE-agent's precision as a filter | No |
| Relevant regression subset | [TestPrune, arXiv:2510.18270](https://arxiv.org/abs/2510.18270) | Small relevant old-test subset: +8.0–12.9% relative resolution across 4 agents, ~$0.02–0.05/task | Partly: narrow-tests reminder (`outcome.go:317`), A/B showed no change |
| Independent critic before finishing | [Rethinking Verification in Agent Harnesses, arXiv:2610.34577](https://arxiv.org/abs/2610.34577) | Across 17 designs and 7 models, independent review gives +5.9–9.5 pts on Terminal-Bench at 1.13–1.25× cost, +3.9–6.6 on SWE-bench Verified at 1.00–1.04×; reminders are modest; completion gates cost more | **No** — goh has reminders and gates only |
| Trained trajectory verifiers | [SWE-Critix, arXiv:2610.13356](https://arxiv.org/abs/2610.13356), [R4P, arXiv:2510.22775](https://arxiv.org/abs/2510.22775) | Critic models judge patches without gold tests (R4P 72.2% accuracy) | No (needs a model; out of scope now) |
| Evidence-gated completion | [ECLoop, arXiv:2607.28815](https://arxiv.org/pdf/2607.28815), [DeepSWE, arXiv:2607.07946](https://arxiv.org/pdf/2607.07946) | Commit only on task evidence; weak models submit untested | Yes (completion check, evidence experiment) |
| Stuck detection beyond identical calls | [OpenHands SDK stuck detector](https://docs.openhands.dev/sdk/guides/agent-stuck-detector), [issue #762](https://github.com/OpenHands/software-agent-sdk/issues/762), [OpenHands, arXiv:2407.16741](https://arxiv.org/abs/2407.16741) | Detects repeated action-observation pairs, repeated errors, monologues, A/B ping-pong (6 cycles); fixed thresholds false-fire on polling | Partly: identical consecutive calls only (`repeat.go:26-37`), polling exempt |
| Budget tracker | [BATS, arXiv:2511.17006](https://arxiv.org/abs/2511.17006) | Telling the agent its remaining budget keeps scaling where ReAct plateaus | Yes (`budget.go`) |
| Parallel trajectories + selection | [CodeMonkeys, arXiv:2501.14723](https://arxiv.org/abs/2501.14723), [SWE-Replay, arXiv:2601.22129](https://arxiv.org/pdf/2601.22129) | Sampling several (edit, test) candidates and selecting lifts SWE-bench Verified (57.4%, ~$2,300 total) | No; expensive |
| Orchestrator + parallel subagents | [Anthropic multi-agent research system](https://www.anthropic.com/engineering/multi-agent-research-system) | +90.2% on breadth-first research, ~15× chat tokens; scale effort to the query | Deliberately no (sequential children); A/B candidate |

Takeaway: goh already has most loop mechanics the literature recommends. The one well-measured lever it
lacks is an *independent* reviewer, and its own data (recitation and evidence gave nothing, misses are
wrong-but-tested solutions) matches the paper's finding that self-reminders are weak and fresh-context
review is strong.

## 3. Proposals (ranked by value ÷ effort)

### L1 Independent review before completion (experiment `independent-review`) — Impact H · Effort M · Risk M
- What: when a top-level run is about to return `completed` with changed files, run one read-only child with
  a fresh context. It gets the original user request (`a.runPrompt`), the diff of this run, and the evidence
  record, and must return JSON `{verdict: "pass"|"fail", missing: [..], checks_to_run: [..]}`. On `fail`,
  commit one automatic message listing `missing` and continue the loop once (same shape as the repair
  hand-back). Never more than one review round per run by default.
- How (files to touch): `runtime.go` final-answer branch (after `needsRecitation`, before
  `verifyAndMaybeRepair`, ~`runtime.go:842-849`); reuse `subagents.go` child setup with
  `subagent_type: explore` and `output_schema` (already validated by `structured.Validate`); new flag in
  `internal/core/config.go` beside `ExperimentTaskRecitation` (`config.go:366`); event `completion_check`
  with reason `independent review`. Review prompt is new, original text (R3).
- Metric and test: `goh-bench` A/B `base=` vs `--experiment independent-review` on the 19 real-project
  tasks and the 8 TB2 wrong-solution tasks: solved, false completions, tokens and time per attempt. Success
  = fewer false completions at < 1.3× tokens. Unit test with `cmd/scripted-model`: a reviewer reply of
  `fail` produces exactly one extra turn; `pass` ends the run; a malformed reply ends the run unchanged.
- Smallest version: same model as the parent, one round, only when `mayHaveChanged()`, off by default.
  Critic on a different/cheaper model is a later arm.

### L2 Record fail-to-pass evidence — Impact M · Effort S · Risk L
- What: remember, per recognized test command (normalized text), whether it failed earlier in the run before
  the last change; when the same command later passes, set `evidence.fail_to_pass = true`. Report it in
  `outcomeDetail`. No new prompts; measurement first.
- How (files to touch): `outcome.go` `trackOutcome` (`outcome.go:108`) and `Evidence` (`outcome.go:37-52`);
  test in `verification_truth_test.go`.
- Metric and test: unit test for fail→edit→pass (true), pass→edit→pass (false), fail on a different command
  (false). In `goh-bench`, cross-tab `fail_to_pass` against hidden-test pass across existing tasks. If
  runs with `fail_to_pass=false` fail hidden tests much more often, that justifies a reminder ("reproduce the
  bug first") as a follow-up A/B (Agentless, SWT-Bench).
- Smallest version: one map keyed by command, one bool in the evidence; no prompt change.

### L3 Broader stuck detection — Impact M · Effort S · Risk L
- What: extend `checkRepeat` with two cheap patterns: (a) A/B alternation of the same two call keys for
  ≥ 4 cycles; (b) the same error text from ≥ 3 consecutive failing calls. Same response as today (ask for
  approval, or stop for review headless). Keep `question` and `job_output` exempt (OpenHands issue #762
  shows fixed thresholds false-fire on polling).
- How (files to touch): `repeat.go` (keep a short ring of the last 8 keys and last error hash),
  `repeat_test.go`.
- Metric and test: unit tests for both patterns and for polling not firing; in `goh-bench`, count runs that
  end `budget_exhausted` by turn limit before and after (should not rise; stuck runs should end earlier and
  cheaper).
- Smallest version: alternation check only.

### L4 Default verify inferred from the project, opt-in — Impact M · Effort M · Risk M
- What: when no `verify` is configured, offer an inferred check for the touched packages only (for
  example `go test` on the packages of changed `.go` files) as the final gate, reusing the existing
  `verifyAndMaybeRepair` path. Opt-in with `verify: "auto"` so the default stays as today.
- How (files to touch): `verify.go:24-36`, `internal/core/config.go` (accept `auto`), a small resolver per
  ecosystem starting with Go only.
- Metric and test: real-project tasks, A/B with and without `verify: auto`; metric = false completions and
  the "broke an existing test in the same package" class (`outcome.go:317-321` comment). Unit test that the
  resolver maps changed files to packages.
- Smallest version: Go only, touched packages only, timeout 120 s. Ties to TestPrune's "small relevant
  subset" finding.

### L5 Parallel read-only explore children (A/B only) — Impact L/M · Effort M · Risk M
- What: let several `task` calls with `subagent_type: explore` in one reply run concurrently (cap 3),
  sharing the parent budgets. Editing children stay sequential.
- How (files to touch): the batching loop at `runtime.go:1056-1077` (today `task` never batches),
  `subagents.go` budget accounting must be made concurrency-safe.
- Metric and test: `make race`; `goh-bench` wall time and tokens on compound tasks. Expect time down, tokens
  up (Anthropic reports ~15× chat tokens for multi-agent). Keep only if time drops ≥ 25% at ≤ 1.2× tokens.
- Smallest version: explore children only, cap 2.

### L6 Best-of-N attempts with check-based selection — Impact M · Effort L · Risk M
- What: headless `--attempts N` runs N isolated attempts (worktree or project snapshot each) and keeps the
  one whose verify/fail-to-pass evidence is strongest, then the critic's verdict.
- How: `cmd/harness` headless path plus `internal/projectsnap`; loop itself unchanged.
- Metric and test: `goh-bench` solved per dollar at N=1,2,4 (CodeMonkeys, SWE-Replay).
- Smallest version: N=2, selection by `outcome` only. Do after L1 and L2 give a selection signal.

Not proposed (already present or measured as no gain): more repair rounds (Self-Repair paper; cap 3 is
enough), task recitation and submission evidence (measured, no gain), budget tracker (present).

## 4. Handoffs to other phases
- P3: guarded edits/linter-on-edit (SWE-agent ACI) and making `task` batchable needs the dispatch side.
- P4: where the reviewer's prompt and diff sit in context, and cache cost of an extra child request.
- P6: running the critic on a cheaper or different provider (routing).
- P7: isolated worktrees/snapshots for best-of-N attempts.
- P8: journal fields for review verdicts and `fail_to_pass`; trace views of stuck detections.
- P9: add the A/B arms (`independent-review`, `verify: auto`), a "fail_to_pass vs hidden pass" table, and a
  stuck-run fixture to `bench/tasks`.

## 5. Rule compliance
- [x] R1 Code read first; every current-state claim cites `file:line` (subagent internals cite the function where lines shift).
- [x] R2 Every finding links a paper, official docs or a known OSS design; no idea is marked unsourced.
- [x] R3 Ideas only; no code, prompts or fixtures copied from `research/` or other projects.
- [x] R4 No code edited; this file is the only file written.
- [x] R5 Gaps listed first in section 1; present features (budget tracker, repair cap, evidence gate) are not re-proposed.
- [x] R6 Each proposal names a metric and a unit test or `goh-bench` A/B.
- [x] R7 Effort and smallest version given; no new dependencies.
- [x] R8 Edit tools, context, routing, sandboxing, journal and bench items handed off in section 4.
- [x] R9 Under 250 lines, plain words.
