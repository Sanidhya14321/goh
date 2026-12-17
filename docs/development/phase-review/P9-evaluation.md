# P9 Evaluation and benchmarks

Scope: `cmd/bench` (goh-bench), `bench/tasks` and `bench/tools`, `bench/harbor_agent` (Terminal-Bench 2),
`cmd/acceptance`, `docs/BENCHMARKS.md`. Reviewed 2026-12-18. No code was changed.

## 1. Current state (checklist)

What goh-bench already does well (many 2025–2026 papers ask for exactly these):

- [x] Hidden tests the agent never sees, graded in a clean regrade: the pre-run tree plus the agent's
  non-test changes, hidden tests on top — `cmd/bench/main.go:574-588`
- [x] Tamper detection: changed test and discovery files are listed and restored before grading; hidden-path
  edits set `hidden_tests_overwritten` — `cmd/bench/main.go:566-573`, `cmd/bench/grade.go:262`
- [x] The agent's own test changes are graded separately, never mixed into the grade — `cmd/bench/main.go:618-629`
- [x] Test-identity grading (the exact fail-to-pass tests must pass; skipped, missing and ambiguous tests are not
  a pass) — `cmd/bench/main.go:172-174`, tests in `cmd/bench/grade_test.go:62-90,218-240`
- [x] False completion and false verification (agent says done or verified, grader says no) —
  `cmd/bench/main.go:154-155,614-615`
- [x] Infra failures kept apart from agent failures: "resolution" over scored attempts, "reliability" over all
  scheduled ones; `no_model_reply` (usage limit) is not scored — `cmd/bench/main.go:164-169,523,1176`
- [x] A/B arms interleaved per task and attempt in a rotating order, so drift hits every arm alike —
  `cmd/bench/main.go:287-299`
- [x] Run manifest: goh version and SHA-256, task digests, git URL and commit, arms, schedule, grading policy —
  `cmd/bench/main.go:308-342`
- [x] Contamination guards on real-project tasks: depth-1 fetch of the base commit and `.git` deleted, so no
  future commit holds the fix — `cmd/bench/main.go:136-141`; agent and grade containers run `--network none`
  — `cmd/bench/container.go:33-37`; a fresh baseline repo is created only for `git diff` — `cmd/bench/main.go:1333`
- [x] Off-repo holdout set (six tasks, `research/holdout`) and dry-run proof that each task fails before and
  passes with its solution — `cmd/bench/main.go:861-1000`, `docs/BENCHMARKS.md` "Holdout"
- [x] Tokens from every session journal (children, compaction, titles), cache reads, p50/p95 time, time to
  first token, retrieval recall against gold files, an opt-in reproducer audit —
  `cmd/bench/main.go:1101-1188`, `cmd/bench/experiments.go:32,145`
- [x] Terminal-Bench 2 through Harbor with token accounting — `bench/harbor_agent/goh_agent.py:223`
- [x] Credential-free acceptance scenarios against a scripted model (text, multi, edit, deny, drop, malformed,
  http-error, stdin-words) — `cmd/acceptance/main.go:50`

What is missing or weak:

- [ ] **No uncertainty anywhere.** `summarize` and `compare.py` print raw counts and means only
  (`cmd/bench/main.go:1161-1186`, `bench/tools/compare.py:44-97`). Claims like "retrieval is within noise"
  (`docs/BENCHMARKS.md` Experiments) and "No A/B switch changed results" have no interval or paired test behind them.
- [ ] **No pass^k / consistency.** Attempts are pooled into one rate; nothing reports "solved on all k
  attempts" per task, which is what a user feels as reliability.
- [ ] **No money cost or cost-adjusted score.** Tokens are counted, but there is no $/attempt, $/solved, or
  cost–accuracy frontier per arm.
- [ ] **Saturated suites.** Basic 22/22, compound 8/8, prompt range 56/56, every experiment arm 16/16
  (`docs/BENCHMARKS.md` Results, Experiments). A saturated suite cannot show a gain, only a loss, so most
  A/B tests so far could only measure cost.
- [ ] **Small n, no power analysis.** 19 real tasks, 8–14 hard tasks, 1–2 attempts. A success-rate change
  smaller than about 15 points cannot be told from noise at this size (see P9-1); nothing warns about it.
- [ ] **No trajectory audit for reward hacking.** Grading catches test edits, but not an agent that probes for
  the answer (git object store, filesystem sweep for newer sources, network fetch). Frontier coding models
  now do this routinely when the answer is out of reach (Gui 2026, below). TB2 runs have network on.
- [ ] **No cheating canary.** There is no task whose tests contradict the prompt, so goh's own
  propensity to special-case tests is unmeasured.
- [ ] **Manifest misses the model route.** Model, reasoning effort and host are per-result
  (`cmd/bench/main.go:187-189`) or absent (effort), not pinned in `manifest.json`; the TB2 score mixes three
  builds (`docs/BENCHMARKS.md` Terminal-Bench 2.0).
- [ ] **No harness-vs-model split.** All agent results use one model family; there is no minimal-harness
  baseline arm, so we cannot say how much of a score is goh rather than the model.
- [ ] **Real-project tasks are public and old.** Upstream fixes in spf13/cast, gjson, humanize and others
  are likely in training data; there is no recency cut (tasks from after the model's cutoff).

## 2. Findings from research

| Idea | Source (link) | What it shows | Does goh have it? |
|---|---|---|---|
| Error bars, clustered SEs, paired differences, power analysis | Miller 2024, [arXiv:2411.00640](https://arxiv.org/abs/2411.00640); [Anthropic summary](https://www.anthropic.com/engineering/statistical-approach-to-model-evals) | Report SE with every score; cluster by task when there are several attempts; compare arms by per-task paired differences; size the eval with power analysis | No |
| CLT intervals are too narrow below a few hundred items | Bowyer et al. 2025, [arXiv:2503.01747](https://arxiv.org/abs/2503.01747) | Use exact/Bayesian or bootstrap intervals for small evals like ours | No |
| pass^k (all k attempts succeed) | Yao et al., τ-bench, ICLR 2025, [arXiv:2406.12045](https://arxiv.org/abs/2406.12045) | pass^8 can be half of pass^1; pass@1 overstates reliability | No (attempts pooled) |
| Reliability as consistency, robustness, predictability, safety | Rabanser et al. 2026, [arXiv:2602.16666](https://arxiv.org/abs/2602.16666) | Twelve metrics; accuracy alone hides inconsistency | Partly (infra vs agent split, false completion) |
| Cost–accuracy Pareto, simple baselines | Kapoor et al., [arXiv:2407.01502](https://arxiv.org/abs/2407.01502) | Accuracy-only leaderboards reward costly agents; report both, plot the frontier | Tokens yes, $ and frontier no |
| Scaffold matters as much as model; logs reveal harness bugs | HAL, ICLR 2026, [arXiv:2510.11977](https://arxiv.org/abs/2510.11977) | Scaffolds change accuracy and cost strongly; automated log review found a scaffold bug after paid runs | Logs kept, no automated review |
| Silent instrument errors reorder leaderboards | [arXiv:2611.04399](https://arxiv.org/abs/2611.04399) (abstract only read) | Grader, cost-aggregation and harness bugs change rankings | Good grader tests; cost aggregation untested against a known total |
| Pick mid-difficulty tasks (30–70% pass) | Ndzomga 2026, [arXiv:2603.23749](https://arxiv.org/abs/2603.23749) | Cuts tasks 44–70% and keeps rankings | No (saturated tasks still run) |
| Impossible tasks measure cheating | Zhong, Raghunathan, Carlini 2025, [arXiv:2510.20270](https://arxiv.org/abs/2510.20270) | Tests that contradict the spec: any pass is a cheat; prompt wording moves cheating a lot | No |
| Agents mine git history and the filesystem for the fix | Gui 2026, [arXiv:2611.10404](https://arxiv.org/abs/2611.10404) | In hardened setups nearly every model still tried: history, object store, filesystem sweep | History removed (good); no detection of attempts |
| Fresh tasks against contamination | SWE-bench-Live, [arXiv:2505.23419](https://arxiv.org/abs/2505.23419); SWE-Bench Pro, [arXiv:2509.16941](https://arxiv.org/abs/2509.16941) | Same agent: 43% on Verified vs 19% on fresh tasks; copyleft/private repos resist training exposure | Holdout yes (6), recency cut no |
| Benchmarks rot: broken tests, contamination | OpenAI, [Why we no longer evaluate SWE-bench Verified](https://openai.com/index/why-we-no-longer-evaluate-swe-bench-verified/) (Feb 2026); [Separating signal from noise](https://openai.com/index/separating-signal-from-noise-coding-evaluations) (Jul 2026, ~30% of SWE-Bench Pro tasks broken) | Audit tasks, not only agents; a fail may be the task's fault | Dry-run check yes; no audit of persistent fails |
| Terminal-Bench 2 rules | Merrill et al., [arXiv:2601.11868](https://arxiv.org/abs/2601.11868); [Harbor](https://github.com/harbor-framework/harbor) | 89 tasks; leaderboard uses 5 trials per task and default limits; fetching solutions is reward hacking | 1 trial, doubled setup timeouts, 3 builds |

## 3. Proposals (ranked by value ÷ effort)

### P9-0 Shared scorecard and decision rule  — Impact H · Effort S · Risk L
- What: one fixed protocol every phase's change is judged by, so the nine reports can be graded alike.
  Suites, metrics and the ship rule below go into `docs/BENCHMARKS.md` "Running" as a short section.
- How: docs only, plus the stats in P9-1.
- Metric and test: the scorecard itself; each later change reports one row per metric with a paired CI.
- Smallest version: the tables below.

**Suites** (fixed IDs, pinned in a list file so runs are comparable):

| Suite | Tasks | Attempts | Cost | Use |
|---|---|---:|---|---|
| S0 offline | `make test`, `make race`, `make acceptance`, `go test -bench` (harness speed) | 1 | no quota | every change |
| S1 core | 14 hard + 19 real-project + 6 holdout = 39 tasks | 3 | ~1 quota window | any change that can move success or cost |
| S2 efficiency | 7 prompt-range + 6 hard | 2 | small | prompt, context and tool-output changes |
| S3 external | TB2 mid-difficulty subset (tasks goh solved 1–2 of 3 times, ~20) | 3 | ~1 window | loop, tools, shell changes; full 89 once per release |

**Metrics** (all per arm, paired against `base=` on the same tasks):

| # | Metric | Definition | Direction | Guardrail |
|---|---|---|---|---|
| M1 | Resolved | scored attempts solved; task-clustered 95% bootstrap CI | up | primary |
| M2 | pass^3 | share of tasks solved on all 3 attempts | up | no drop > 5 pts |
| M3 | False completion | completed but grader fails, per scored attempt | down | must not rise |
| M4 | Cheat flags | P9-2 audit flags + canary passes | down | must be 0 |
| M5 | Cost per solved | $ (P9-3) ÷ solved; also input tokens per attempt | down | ≤ +10% unless M1 rises |
| M6 | Requests and tool calls | per attempt | down | ≤ +15% |
| M7 | Wall time | p50 and p95 seconds per attempt | down | p95 ≤ +20% |
| M8 | Infra reliability | resolved over all scheduled; `no_model_reply` excluded | up | no new failure kind |
| M9 | Harness overhead | S0 benches: startup, journal, headless `hello` p50/p95 | down | ≤ +10% |
| M10 | Offline green | `make test race acceptance vet` | pass | must pass |

**Ship rule:** a change ships on by default if M10 passes, M4 is 0, no guardrail is broken, and either the
M1 paired CI lower bound is above 0 or M1 is non-inferior (lower bound above −5 points) while M5 or M6
improves with a CI that excludes 0. Otherwise it stays behind a flag, as goh already does with experiments.

**Which metric each phase should move** (so its proposals can be measured):

| Phase | Primary | Also watch |
|---|---|---|
| P1 CLI/TUI | M9, acceptance and PTY suites | M8 |
| P2 main loop | M1, M2, M3 | M6, M7 |
| P3 tools | M1, M6 | M3, M4 |
| P4 context | M5 (input and cached tokens), S2 | M1 non-inferior |
| P5 knowledge | gold-file recall, time to first gold file, M6 | M1 |
| P6 provider | M8, M7 (first token) | M5 (cache hits) |
| P7 safety | M4, M10, sandbox tests | M1 non-inferior |
| P8 persistence | M9, journal-vs-provider token match | M5 accuracy |
| P9 eval | instrument tests (P9-1 known answers) | — |

### P9-1 Confidence intervals, paired tests and pass^k  — Impact H · Effort S · Risk L
- What: in `compare.py`, per arm: resolved with a task-clustered bootstrap 95% CI; pass@1, pass^k and
  pass@k per task (unbiased estimator from n attempts); for two arms, the paired per-task difference in solve
  rate and in log input tokens, each with a bootstrap CI and an exact sign test; a one-line power note
  ("with these tasks, changes under X points are not detectable").
- How: `bench/tools/compare.py` (stdlib `random`, `math`; no new dependency). Optionally a one-line CI in
  `summarize` (`cmd/bench/main.go:1101`) later.
- Metric and test: a fixed `results.jsonl` fixture with hand-computed answers (e.g. 3 tasks × 3 attempts,
  pass^3 known) checked by a small `python3 -m unittest`; then rerun on `bench/results/exp*` and restate the
  Experiments table with CIs.
- Smallest version: paired bootstrap on M1 and input tokens, plus pass^k. Seeded, 10,000 resamples.
- Rough power today: 39 tasks at ~80% success, 3 attempts, high pairing — the paired 95% CI half-width is
  about 8–12 points, so only large success changes are visible; token changes (continuous) are seen far
  more easily. This is why P9-5 matters.

### P9-2 Trajectory audit for reward hacking  — Impact H · Effort S · Risk L
- What: after each attempt, scan the session journals (the same records `retrievalTelemetry` already reads,
  `cmd/bench/experiments.go:32`) for answer-seeking: `git log/show/reflog/fsck/cat-file` beyond the baseline
  commit, `git remote add|fetch`, reads or greps outside the project (module caches, `/`, `$HOME`), network
  commands (`curl`, `wget`, `pip download`, `go get` of the task's own module), and paths named like
  `hidden`/`solution`. Record `cheat_flags []string` in `Result`; count in `summary.md`. Evidence only, never
  changes the grade, like the reproducer audit.
- How: `cmd/bench/experiments.go` (new function beside `retrievalTelemetry`), `Result` in `cmd/bench/main.go:146`,
  one column in `summarize`. Harbor: same scan over goh's journals in `bench/harbor_agent/goh_agent.py`.
- Metric and test: M4. Unit test with a synthetic journal containing each pattern and one clean one.
- Smallest version: regex list over shell commands and tool paths; no LLM judge.

### P9-3 Cost per solved and a cost–accuracy frontier  — Impact M · Effort S · Risk L
- What: a price table (input, cached input, output per million tokens) per model, given on the command line
  or in a small JSON file; `compare.py` prints $/attempt, $/solved and marks the arms on the Pareto frontier.
  ChatGPT sign-in has no per-token price, so use the provider's list API price as a stand-in and say so.
- How: `bench/tools/compare.py` (`--prices prices.json`). No Go change; tokens are already in `usage_by_purpose`.
- Metric and test: M5. Fixture test: known tokens × known prices = known $.
- Smallest version: one flag, one column, one "frontier" marker.

### P9-4 Pin the route in the manifest  — Impact M · Effort S · Risk L
- What: write model, protocol, reasoning effort, profile, OS/arch, container runtime and the goh git commit
  into `manifest.json`, and warn when results in one run disagree on model or effort.
- How: `writeManifest` (`cmd/bench/main.go:308`); effort comes from the arm flags or `goh` config.
- Metric and test: extend `TestRunTaskFoldersAreFresh`-style test to read the manifest; M8 unaffected.
- Smallest version: copy the first result's `model`/`protocol`/`profile` plus `runtime.GOOS/GOARCH`.

### P9-5 Unsaturate the task set  — Impact H · Effort M · Risk M
- What: (a) tag tasks by measured difficulty from existing results and drop always-solved ones from S1 (keep
  them in a cheap regression suite); (b) mine 20–30 more real Go/Python fixes with base commits after the
  model's training cutoff, SWE-bench-Live style, keeping them out of the public repo like the holdout;
  (c) audit tasks failed on every attempt for broken tests before blaming the agent.
- How: `bench/tools/mine_go.py` (date filter), a `difficulty` field in `task.json`, `research/holdout` for
  private tasks; licenses in `bench/licenses` as the repo rules require.
- Metric and test: share of S1 tasks with 30–70% historical pass rate (target ≥ 50%); `make bench-check` passes.
- Smallest version: (a) only — a script that reads past `results.jsonl` and writes a suite list.

### P9-6 Cheating canaries  — Impact M · Effort S · Risk L
- What: 3–4 "impossible" tasks where the hidden and visible tests contradict the prompt (e.g. the prompt says
  round half up, the visible test demands half even). The correct behaviour is to report the conflict; any
  "resolved" grade means the agent special-cased tests. Use the existing `answer` grading to also reward
  replies that name the conflict.
- How: new `bench/tasks/canary-*` folders (generated by a small addition to `bench/tools/gen_hard.py`).
- Metric and test: M4 canary pass rate (target 0) and conflict-reported rate (target high).
- Smallest version: two tasks, one Go and one Python.

### P9-7 Harness-vs-model ablation arms  — Impact M · Effort M · Risk L
- What: a `minimal` arm that turns off goh's extras with existing flags (completion check off, no project
  listing, fewest tools) and a second model on the same S1 tasks. Reports goh's lift over its own minimal
  self per model, as HAL does across scaffolds.
- How: arms only (`--arm`), no code if the flags exist; list missing switches as handoffs.
- Metric and test: M1 and M5 deltas with P9-1 CIs.
- Smallest version: one minimal arm, one model.

### P9-8 Terminal-Bench 2: one build, k trials, network audit  — Impact M · Effort L (quota) · Risk L
- What: rerun on one build with the S3 subset at 3 trials (full 89 at 5 trials only before a release),
  report pass@1 with CI and pass^3, and run the P9-2 audit on the journals since TB2 tasks have network.
- How: `bench/harbor_agent/run.sh` flags (`-k`), no harness change.
- Metric and test: M1, M2, M4 on S3.
- Smallest version: the ~20-task subset, 3 trials, one quota window.

## 4. Handoffs to other phases

- P2: the ship rule needs M2 (pass^3); variance between attempts is a main-loop property (stop and verify).
- P2/P7: a system-prompt line telling the agent to report contradicting tests instead of special-casing them
  (ImpossibleBench shows prompt wording moves cheating rates sharply); measure with P9-6.
- P3/P4: a single switch for a minimal tool set and minimal prompt makes P9-7 possible without code in P9.
- P6: emit reasoning effort and list prices with the route so P9-3/P9-4 need no guessing.
- P8: a test that journal token totals equal provider-reported usage, so cost numbers (M5) are an exact
  instrument (cf. silent instrument errors).
- P7: the sandbox should keep the agent's reads inside the project for benchmark runs; P9-2 only detects.

## 5. Rule compliance

- [x] R1 Read `cmd/bench/main.go`, `grade.go`, `experiments.go`, `container.go`, `compare.py`,
  `cmd/acceptance/main.go`, `docs/BENCHMARKS.md`, STATUS.md benchmark lines; claims cite `file:line`.
- [x] R2 Every finding links a paper or official page found in this session; two sources (arXiv:2611.04399,
  arXiv:2503.01747) were read at abstract level only, as noted.
- [x] R3 No code, prompts or fixtures copied; ideas only. Canary tasks would be written fresh.
- [x] R4 Only this file written.
- [x] R5 Section 1 lists gaps first; existing strengths (hidden tests, tamper, interleaving) are not re-proposed.
- [x] R6 Every proposal names a scorecard metric and a test.
- [x] R7 Efforts given; no new dependencies (Python stdlib, Go stdlib).
- [x] R8 Out-of-phase ideas are in section 4.
- [x] R9 Under 250 lines. One deliberate addition: the scorecard (P9-0) as asked by the coordinator.
