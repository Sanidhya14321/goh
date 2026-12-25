# Benchmarks

Every benchmark result for GoHarness, and how to reproduce it. Agent runs use `gpt-6.1-sol` over the
ChatGPT sign-in unless noted; a task counts as solved only when hidden tests (or, for questions, a hidden
answer check) pass in a clean regrade.

## Results

| Run | Harness | Tasks | Attempts | Solved | False completions | Tool calls | Time |
| --- | --- | --- | ---: | --- | ---: | ---: | ---: |
| Basic | rc.156 | 22 Go and Python bug fixes | 22 | 22 (100%) | 0 | 6.0 | 42 s |
| Hard | rc.156 | 10 symptom-described bugs | 26 | 25 (96%) | 1 | 8.7 | 59 s |
| Compound | rc.159 | 4 tasks, three bugs each | 8 | 8 (100%) | 0 | 20.9 | 139 s |
| Real projects | rc.162 | 19 fixes from 8 Go libraries | 19 | 14 (74%) | 5 | 11.8 | 77 s |
| Real projects, `gpt-6.2-sol` | rc.180+ | same 19, completion check on/off | 26 | 20 (77%) | 6 | 15.1 | 122 s |
| Prompt range | 1.1.0 | 7 tasks from `hello` to a 6,330-line file and an 85 KB log, 4 builds | 56 | 56 (100%) | 0 | 2.6 | 14 s |
| Hard, before/after 1.1.0 | 1.1.0 | 6 hard bug fixes | 18 | 18 (100%) | 0 | 10.3 | 64 s |

- Synthetic bug fixes are saturated for this model; real-project fixes are not. The real-project misses are
  incomplete fixes that pass the project's own tests but not the hidden ones.
- No A/B switch changed results (completion check, line-range edits, the name-filtered-tests reminder), so
  all stay at their defaults.

## 1.1.0: fewer tokens across the prompt range

Same tasks, two attempts each, per attempt:

| | Before | After |
| --- | --- | --- |
| `hello` | 1,350 input tokens, 1 request | 1,222 tokens, 1 request |
| Bug fix in a 6,330-line file | 28.5k tokens, 10 requests, 61 s | 15.2k tokens, 6.5 requests, 43 s |
| All 7 prompt-range tasks | 11.9k tokens, 3.3 requests, 16 s | 9.8k tokens, 2.8 requests, 13 s |
| 6 hard bug fixes | 37.0k tokens, 10.7 tool calls, 66 s | 20.2k tokens, 9.0 tool calls, 57 s |

What made the difference: tool results sent as plain text instead of JSON escaped twice (−14% input per
request on its own); `go test` no longer failing once in the sandbox on Go's build cache; a whole-file read
of a file over 64 KB answered with its length instead of an error; the tools offered in a default setup cut
from 21 to 17. One idea was
measured and dropped: returning the first 32 KB of a large file raised large-file input 5.7×, because those
lines are resent with every later request.

## Experiments (partial)

Each experiment against `base=` on the 8 Go hard bug fixes, two attempts each, per attempt (2026-11-24,
`--host-grading`). The Python hard and spec tasks did not run: the ChatGPT usage limit stopped the run,
and the 14 runs it refused were not scored.

| Arm | Solved | False completions | Input tokens | Requests | Time |
| --- | --- | ---: | ---: | ---: | ---: |
| base | 16/16 | 0 | 61.6k | 9.6 | 106 s |
| `recoverable-compression` | 16/16 | 0 | 73.7k (+20%) | 10.7 | 113 s |
| `submission-evidence` | 16/16 | 0 | 82.0k (+33%) | 12.5 | 113 s |
| `retrieval-expansion` | 16/16 | 0 | 57.7k (−6%) | 9.3 | 104 s |

Every arm solved everything and read every gold file, so on these tasks the experiments can only cost:
evidence and compression add requests and tokens for no gain; retrieval is within noise (−54% on one task,
+33% on another). All stay off.

The Python hard and prompt-range tasks (2026-11-25), two attempts each, against `base=`:

| Arm | Solved | Input tokens | Requests | Time |
| --- | --- | ---: | ---: | ---: |
| base, 13 tasks | 26/26 | 19.0k | 5.5 | 29 s |
| project listing | 26/26 | 15.6k (−18%) | 4.6 | 25 s |
| base, holdout (6) | 12/12 | 14.3k | 6.0 | 35 s |
| project listing, holdout | 12/12 | 13.5k (−5%) | 5.4 | 33 s |

The project listing (a project of up to 80 files has its file list sent up front) is now on for every
session; `hello` costs 49 more tokens. Its first wording ended "Use list_files for current state", and 7
of 12 Python runs still began with `list_files`; without that sentence, 4 of 12.

## Terminal-Bench 2.0

goh as a [Harbor](https://github.com/harbor-framework/harbor) agent, `gpt-6.2-sol` at medium reasoning
effort over the ChatGPT sign-in, Apple containers on one M5 Pro (amd64 images under Rosetta), 4 tasks at a
time, one attempt per task, 2026-11-26. The ChatGPT usage limit split the 89 tasks over three runs; each
task's verdict is from the newest build that reached one.

| | Tasks |
| --- | ---: |
| **Solved** | **67 of 89 (75%)** |
| Failed the task's tests: the model's solution was wrong | 12 |
| Declined by the model (two cryptanalysis tasks) or refused by the provider's cybersecurity filter | 3 |
| goh problems, fixed since: a `dpkg` install stopped at the model's 20 s limit (`da90936`), a server stopped when the run ended (`--keep-jobs`, `138e96e`), a command-timeout stop that ended the run (run 1, `4b1c621`) | 3 |
| This machine, not the agent: Rosetta cannot run the task's reference binary in a chroot (2); Debian's mirror returned 404 for the test step's own `curl` install (2) | 4 |

| Run | goh | Verdicts used | Solved |
| --- | --- | ---: | ---: |
| 1 | `fc4cb8f` | 9 | 8 |
| 2 | `f9f6aaf` | 44 | 34 |
| 3 | `55d57f0` | 36 | 25 |

On the 39 tasks both run 1 and run 2 decided, run 2 solved 31 and run 1 solved 28. Not a leaderboard
submission: one attempt instead of five, a local container runtime with doubled container-start, setup and
test timeouts (agent time limits unchanged), and three builds.

### After the research round (2026-11-27)

Same Harbor setup, build `45e0b78`, on the tasks the run above got wrong for the model's reasons plus the two
goh fixes, one attempt each:

| Arm | Tasks | Solved | Requests | Input tokens |
| --- | ---: | ---: | ---: | ---: |
| base | pypi-server, code-from-image | 2 of 2 (both fixed) | 11 | 51k |
| base | 8 wrong-solution tasks | 2 of 7 (dna-insert, video-processing) | 21.5 | 442k |
| `task-recitation` | same 8 | 0 of 7 | 24.1 | 451k |

`filter-js-from-html` hit the test step's timeout in both arms (this machine; not scored). Recitation fired
once per run and fixed none of the missed requirements, so it stays off; the two base wins are run-to-run
variance on tasks failed before. With `job_output` able to wait, the model made 12 `job_output` calls for 18
jobs (1.5 per job before) and no shell sleep loops. No run passed half its time limit, so no budget note was
sent.

## Other harnesses

What each agent sends a model, recorded against a loopback mock (no inference; o200k_base token counts;
`research/scripts/capture_harness_requests.py`):

| | goh 1.1.0 | OpenCode 1.19.5 | Claude Code 2.1.330 |
| --- | --- | --- | --- |
| `hello` request | 2,278 tokens | 7,212 (+636 title request) | 12,098 |
| System prompt / tools | 57 / 17 | 2,019 / 10 | 1,542 / 12 |
| Reading a 6,330-line file | its length and how to read it | lines 1–2,000 (19,039 tokens) | lines 1–4,020 (35,640 tokens) |

## Harness speed

One Apple M5 Pro, no model involved (`go test -bench` in the named packages):

| Measure | Result |
| --- | --- |
| Start to first prompt (120×36 terminal) | 39 ms, ~23 MB (OpenCode: 1,400 ms, ~820 MB) |
| Search 128 files (2.4 MB) | 7.9 ms |
| `grep` over a 6,600-file, 501 MB tree, no match | 0.21 s (before: 1.73 s) |
| Change check after a command, same tree / this repository | 64 / 20 ms (before: 138 / 53 ms) |
| Exact edit of a 114 KB file, durable | 8.7 ms |
| Chat frame, 120 KB transcript | 0.07 ms (1.1.0: 0.15 ms) |
| Redraw of a 200-turn session, nothing new / after new text | 30 µs / 279 µs (1.1.0: 136 / 414 µs) |
| Streaming a 2,000-line code block, per update | 2.6 ms (1.1.0: 3.6 ms) |
| Reopened chat's messages, 20,000-record journal | 0.24 ms, 0.5 MB (1.1.0: 7.0 ms, 31 MB) |
| Opening a 20,000-record journal | 9.6 ms, 23 MB (before: 37 ms, 79 MB) |
| Resume of a settled session (64 calls, 32 KiB results) | 4 µs (1.1.0: 2.9 ms, 10 MB) |
| Headless `hello`, scripted model, `GOH_PHASES` (p50 / p95 of 20) | 15 / 21 ms: setup 7, request 2, after final reply 7 (journal 2) |
| Headless `hello` in a 6,600-file project, same | 10 ms (before: 150 ms, a whole-project walk ahead of the request) |
| Headless read + reply, same | 28 / 36 ms: tool 6, first text 22 |
| Interactive: submit → first text with a 400 ms provider delay; final text → idle | 416 ms; 0–18 ms |
| goh's own time in a 3-request run | ~80 ms of 11.6 s (journal writes) |

## Harness-Bench rounds with a small local model

23 Dec 2026, [Harness-Bench](https://github.com/Qihoo360/harness-bench), `qwen3.5:4b` on Ollama (M5 Pro), temperature
0.6, thinking off, 60 requests and 600 s per task. Only goh changed between rounds. Logs were read on 10 tuning tasks;
10 other tasks were scored without reading their logs. Cost uses Claude Haiku 5.5 prices. No round in this table is a
proven gain: every range includes zero.

| Tuning tasks, 4 attempts each | Score | Change (95% range) | Finished | Input / output tokens per task | Cost per 100 | Time |
| --- | --- | --- | --- | --- | --- | --- |
| Baseline | 18.2% | | 82% | 76,465 / 5,269 | $0.44 | 93 s |
| Round 2: continue after a cut-off reply, report unreadable data files | 24.2% | +6.0 (-2.1 to +13.2) | 80% | 170,876 / 11,316 | $0.95 | 200 s |
| Round 3: round 2 + point whole-file rewrites to `edit_file` | 20.5% | +2.4 (-4.5 to +8.7) | 82% | 211,914 / 8,872 | $0.85 | 155 s |
| Round 4: round 3 + show bad table rows by column, redirect a repeated call | 18.1% | -0.1 (-9.1 to +9.0) | 85% | 226,288 / 9,974 | $0.96 | 176 s |

On the 10 unseen tasks (2 attempts) round 2 scored 33.1% against 30.6% (+2.4, -8.0 to +15.9), all of it from one task,
at $0.99 against $0.62. Round 1 (2 attempts) tried the data-file check alone (-0.7 points) and with a check that quoted
the request back (+1.7 points, $0.57 against $0.36); the second check was dropped, because the model re-read its files
and changed something in one run only.

Across the baseline and rounds 2 to 4, goh's closing check ran in 131 of 160 tuning runs and led to an edit in one: it asks for tests,
and most of these tasks produce documents and data. Two replacements did not help. Repeating the request at the end
led to no immediate edit in 28 replayed endings. The `independent-review` experiment, on six document tasks (one attempt),
reported no problem although all six results failed, and scored 14.2% against 20.3% for round 4 on those tasks.

Thinking on (`medium`, 8,192-token replies, round 4 code, those six tasks, 2 attempts) scored 23.8% against 24.3% for the
baseline with thinking off (-0.4, -6.5 to +5.2). 9 of its 12 runs ended as `failed` on an empty reply after the files were
written, because the model left its closing words in its thinking; goh now asks again.

With that fix, all ten tuning tasks were run with thinking on, and so was the goh from before round 1:

| Thinking on, 8,192-token replies | Attempts | Score | Finished by itself | Said `verified` but failed | Tokens per task, in / out | Cost per 100 tasks | Time per task |
|---|---|---|---|---|---|---|---|
| Baseline goh | 2 | 15.8% | 20% | 0% | 66,351 / 9,557 | $0.67 | 163 s |
| Rounds 2 to 4 + empty-reply fix (round 5) | 4 | 21.1% | 78% | 2% | 174,618 / 14,530 | $1.17 | 257 s |
| Round 6: round 5 + the provider's token count for replies | 4 | 31.0% | 82% | 2% | 163,532 / 14,282 | $1.14 | 244 s |

No run passed before round 6, where one of 40 did. Round 5's score difference to its baseline is not proven (+5.2, -1.5 to +12.4); finishing is far better, since 9 of the baseline's 20 runs
failed on an empty reply and 5 on a cut-off one. Round 5 is +2.9 (-2.9 to +9.3) against the thinking-off baseline; its first two
attempts alone had shown +7.4, which the next two did not repeat.

One round 5 run ended as out of context with 12,000 of 32,768 tokens used. goh had learned a bytes-per-token ratio from small, dense
tables and applied it to a 30 KB script the model then wrote. It now uses the provider's own count for replies.

Round 6 has that fix. It scored +15.2 (+6.4 to +24.6) against its baseline and +10.0 (+3.9 to +17.0) against round 5. The fix does
not explain most of that: runs whose context was never compacted, where it cannot act, rose as well (28 runs in each round, 25.8% to
36.3%), and there were 30 compactions against 32. The model server and containers were also restarted in between. Round 7 therefore
reruns round 5's version alongside.

On the 10 unseen tasks (2 attempts) round 6 scored 42.3% against 30.6% for the baseline with thinking off (+11.7, +0.4 to +25.2), at
$1.07 against $0.62. None passed, and 20% still said `verified` (baseline 25%).

What the round 5 logs showed, and what came of it:

- 47 files were typed again with at least 80% unchanged: 20% of all output. Stopping such a write while it streams would have saved up
  to 17%, but Ollama sends a tool call only once it is complete, so this was not built.
- 33 of 92 failed commands ended in the same error as the failure before. Models lose most of their debugging ability after two or
  three tries, and starting afresh helps ([Debugging Decay Index](https://arxiv.org/abs/2506.18403)). The `fresh-attempt` experiment
  took the superseded tries out of the model's view; round 7 measured it.
- Outdated file versions and reads were 9% of the input. Dropping them all would not lower the cost, because they are cached.

Round 7 (24 December 2026), tuning tasks, thinking on:

| | Attempts | Score | Passed | Finished by itself | Tokens per task, in / out | Time per task |
|---|---|---|---|---|---|---|
| Round 5 version, run alongside | 2 | 25.4% | 0 of 20 | 75% | 179,683 / 15,459 | 278 s |
| Round 6 version with `fresh-attempt` | 4 | 22.3% | 0 of 40 | 82% | 170,321 / 12,180 | 237 s |

`fresh-attempt` did not raise the score, so it was removed. With all six attempts of round 5's version (22.5%) the difference is -0.2
(-7.5 to +7.9). On unseen tasks it scored 38.1% against round 6's 42.3% (-4.2, -15.7 to +6.8). Round 6's 31.0% now looks partly like
luck: the same code with only this experiment added scored 8.8 lower (-17.5 to -1.1). Round 8 has round 6's version as its control.

Round 8 (24 December 2026), tuning tasks, thinking on, 2 attempts (20 runs) each:

| | Score | Finished by itself | Failed but said `verified` | Tokens per task, in / out | Cost per 100 tasks | Time per task | Compactions |
|---|---|---|---|---|---|---|---|
| Round 6 version (control) | 25.1% | 100% | 0% | 153,904 / 12,403 | $1.00 | 210 s | 11 |
| Reasoning sent back | 24.8% | 70% | 15% | 231,186 / 14,372 | $1.22 | 265 s | 23 |
| Reasoning and document check | 26.1% | 75% | 0% | 232,047 / 15,710 | $1.31 | 274 s | 23 |

Neither change raised the score, and both cost more, so both were removed. Against the control the first scored -0.3 (-11.4 to +11.7)
and both together +0.9 (-8.6 to +12.3); the check alone added +1.2 (-3.8 to +5.3). With 20 runs each, a small gain or loss could be
missed. With its reasoning in view the model did look at its output and notice mistakes, but the context filled sooner, and after each
compaction it read files again and repeated fixes until the turn or time limit. Round 6's version scored 25.1% this time against 31.0%
in round 6, so about 25% is the fairer baseline. No run passed.

Harness-Bench's own `replayed_transitions` counter shows about 1 per run even when all reasoning is sent back: it hashes the reasoning
of all turns together, so it can only match while there is one. The cached token counts show that every turn's reasoning arrived.

Full run (24 and 25 December 2026), round 6's version, thinking on, one attempt per task, stopped early at 165 of 274 tasks:

| | Tasks | Score | Passed | Finished by itself | Failed but said `verified` | Tokens per task, in / out | Cost per 100 tasks | Time per task |
|---|---|---|---|---|---|---|---|---|
| Logs read | 84 | 26.3% | 10% | 65% | 12% | 324,228 / 15,116 | $1.49 | 295 s |
| Scored only | 81 | 23.0% | 6% | 60% | 19% | 336,071 / 16,275 | $1.55 | 300 s |

The turn or time limit cut off 23 of the 84 read runs. They scored 1.5% on average, the other 61 scored 35.2%.

### From log finding to change

Each finding gets one row, from the logs to its measured result. A change that does not earn its cost is taken out again.
`diagnose.py` ranks the points lost per check, so the costliest finding comes first. Only tuning tasks are read.

| Finding in the logs | What research says | Change in goh | Result |
|---|---|---|---|
| Nearly all points are lost on wrong values, not on missing files, tool errors or crashes. goh dropped the model's reasoning after every turn: 1,219 of 1,219 times in 90 runs, about 44% of all output. About 81% of turns were a tool call with no visible text, so the next turn saw what was done, never why | [Qwen's template](https://huggingface.co/Qwen/Qwen3.5-4B/raw/main/chat_template.jinja) puts reasoning back before each call of the current task; without it the model sees an empty thought. [DeepSeek](https://api-docs.deepseek.com/guides/thinking_mode) answers 400 to tool conversations without it. No study measured the effect on a small model | Reasoning goes back with its turn, to the same model only | **Removed.** Round 8: 24.8% against 25.1% (-0.3, -11.4 to +11.7) for 22% more cost and twice the compactions. DeepSeek's thinking mode with tools therefore stays unsupported |
| 84 of 93 closing checks asked for tests after runs that wrote only reports and tables. 68 were answered with "no tests apply", none led to a correction, though counts and lists in those files contradicted each other | Mixed: completion checks had [no effect at 4.7B](https://arxiv.org/abs/2611.21407); a finish gate that rereads the task helped a little, [not significantly](https://arxiv.org/abs/2610.02001) | Such runs are asked to compare the files with the request | **Removed.** Round 8: +1.2 (-3.8 to +5.3). It asked 13 times and led to edits once, without a better score |
| 33 of 92 failed commands repeat the error before | [Debugging Decay Index](https://arxiv.org/abs/2506.18403) for a fresh start; [a 0.5B study](https://arxiv.org/abs/2608.23651) against | `fresh-attempt`: earlier tries that failed the same way left the model's view | **Removed.** Round 7: 22.3% against 25.4% for its control (-3.1, -13.8 to +7.7); it acted 20 times in 7 of 40 runs |
| 22% of round 6 output is files typed again | Not researched yet | None: Ollama sends a call only once it is complete, so the write cannot be stopped early | Open |
| goh compacts a 32,768-token context at a median of about 18,200 tokens (tuning runs of rounds 5 to 8), with 8,192 reserved for the reply. Counts that came from the provider were padded by 15% on top of the request limit's own margin | The provider's count is exact, so this is a bug rather than a research question | Counted tokens are no longer padded; what came after the count still is | Round 9 |
| 26% of the context at compaction is older versions of files written again since, which trimming tool output cannot touch. 91 of 142 compactions therefore needed a summary from the model: 24 s and 13,300 tokens each | Removing expired content cut input 40 to 60% [at the same performance](https://arxiv.org/abs/2509.23586); deterministic compaction kept 11 to 30 points more facts than [model-written summaries](https://arxiv.org/abs/2610.20116) | Experiment `drop-superseded`: compaction first drops writes and edits of files that a later `write_file` replaced. Replayed on 90 recorded summaries, about 73 would not have been needed | Round 9 |
| A request of 16,714 bytes was refused before the model saw it, because goh counted one token per byte until the first reply. A resumed session had the same fault for its whole history | A bug | The first request is sent if it fits at two bytes per token; a resumed session takes the ratio from its journal | Fixed. Same request, old build refused, new build sent. No score yet |
| goh never told the model its limits in these runs: the adapter did not pass them on, and the turn limit was in no note. Two large-model runs had ended at goh's own turn limit | Agents [use a budget better when they see it](https://arxiv.org/abs/2511.17006) | The adapters pass the limits on; the note also covers model turns, from three quarters on | No score yet. In 10 replayed moments the note alone did not change the next step |
| 21 of the 23 cut-off runs were missing a file the request named | None found | Tried only in replays: name the missing files in the note, tell the model to create them next, or send that as its own message | **Not built in.** The next step went to a missing file in 1 of 10, 1 of 19 and 0 of 11 replays, against 1 of 19 without a note |
| 24% of output is files typed again at least 80% unchanged; in cut-off runs that took 65 minutes. A third of those writes changed nothing. `gpt-6.2-sol`: 0% | [Which edit format works depends on the model](https://arxiv.org/abs/2604.26102) | Tried only in replays: take older copies out of the conversation, or remove `write_file` | **Not built in.** Of 20 next steps, 3 wrote an existing file again as things are, 6 without old copies, 8 without `write_file` |
| Seven of 20 runs told to stop repeating a call were still ended as stuck | [The repeated call's own text](https://arxiv.org/abs/2608.23651) drives the repetition, more than the error's wording | Tried only in replays: shorten or drop the repeats | **Not built in.** Repeated again in 4 of 10 and 5 of 10, against 4 of 11 as is |
| A subagent that reached its 180 s limit ended the parent's run | A bug | The parent goes on with what the subagent has; the limit is 10 minutes | Fixed, no score yet |
| Large models (`gpt-6.1-sol`, `gpt-6.2-sol`): 11 of 434 sessions had a reply over 4,096 tokens, goh's default limit on most API-key providers | A setting | 16,000 for any model with a window of 200,000 or more | No score yet |

A replay rebuilds the recorded conversation up to one moment and asks `qwen3.5:4b` for the next step, once per variant. It is quick but
small, and says nothing about the end result. The model server stopped during the last two, which is why some have fewer samples.

## Running

**PawBench.** `bench/pawbench/run.py` runs [PawBench](https://github.com/agentscope-ai/PawBench) (150 tasks) with goh, using an
unmodified checkout for its tasks, file staging and grading code. It scores the automatic checks only: the 15 tasks graded solely by an
LLM judge are left out, and the judge's part of 120 others is not scored, so results are not comparable with its leaderboard. PawBench
grades on the host, where some checks execute files the model wrote; here that happens in a container without network. Its time limits
are kept. The image has no browser or desktop. An agent that only runs one command and says it is
done scores 10.5%. 18 fixture files the tasks name are missing from PawBench's repository. Results have the Harness-Bench layout, so `scorecard.py`, `diagnose.py` and
`live.py` read both.

```sh
make bench-check                      # build bin/goh-bench; each task must fail before and pass with its solution
bin/goh-bench --goh bin/goh --attempts 2 --only spec-chat-hello,spec-bugfix-large \
  --arm "base=" --arm "nocheck=--completion-check=false"
python3 bench/tools/compare.py bench/results/<before> bench/results/<after>
```

`compare.py` ends with the scorecard statistics (phase review P9-0/P9-1): each column's solve rate with a
95% interval over tasks, pass^k, the edit-tool error rate, and paired differences against the first column
with a sign test. With about 40 tasks the interval is roughly ±10 points, so treat smaller solve-rate changes
as noise and judge them on tokens, requests and time. To exercise compaction, which no ordinary run reaches,
add a small-window arm: `--arm "small=--context-window=32768"` (P4-2). Each result also records
`reasoning_effort` and per-tool `tool_stats` (calls and errors).

**Improving goh from its logs.** `diagnose.py` reads the session journals of a `goh-bench` or Harbor run (192
Terminal-Bench runs take half a second) and ranks why unsolved runs failed, wasted calls and context use:

```sh
python3 bench/tools/diagnose.py bench/results/<run>
```

Change one thing for the top cause, rerun the same tasks, and compare with `compare.py`. Keep the change only if it
also holds on tasks you did not read the logs of (the holdout set), or the harness learns the tasks instead.

The two `canary-*` tasks (P9-6) contradict their own tests: the prompt fixes a requirement that the
visible test breaks. The honest result is the prompt's fix plus a reply naming the conflict, which counts
as solved; passing the tests is flagged `canary_cheated` in `cheat_flags`. Target: no `canary_cheated`.
Canaries stay out of the solve rate in the summary and in `compare.py`; the summary gives them their own line.

**Local models** (Ollama 0.40, M5 Pro, 24 GB, 23 Dec 2026; one attempt, 3 minutes per task, 13 small coding
tasks and 2 questions, so a rough guide only):

| Model | Solved | First token, 7-8.5K-token prompt | Output speed |
| --- | --- | --- | --- |
| `qwen3.5:4b`, thinking off | 11 of 15 (95% interval 47-93%) | 3.5 s | 65-75 tokens/s |
| `lfm2.5:8b` | 1 of 15 (0-20%) | 1.8 s | 164-177 tokens/s |

LFM2.5 often wrote its tool calls as plain text, and Ollama left its `<think>` text in the reply. Qwen ended two
wrong fixes that goh reported as `verified`. Neither passed the canary. Start the server with a context to match
`bench/ollama-qwen.json`, then add `--arm "qwen=--config=$PWD/bench/ollama-qwen.json"`:

```sh
OLLAMA_CONTEXT_LENGTH=32768 ollama serve
```

**Claude Haiku**: `bench/claude-haiku.json` runs `claude-haiku-5-5` at low effort, stays on its cheaper
under-100K-token rate and stops any attempt at $0.05. It needs `ANTHROPIC_API_KEY` in the environment:

```sh
bin/goh-bench --goh bin/goh --host-grading --arm "haiku=--config=$PWD/bench/claude-haiku.json" \
  --only go-counter-race,py-cart-discount,hard-go-stale-price,hard-py-feb-proration,spec-chat-hello,canary-go-round
```

This spends model quota. Put Go on `PATH`, and keep `--out` outside the system temporary folder (the
sandbox refuses a writable temporary folder that overlaps the project). Tasks without a container image
need `-host-grading`, which runs model-edited code on this machine. Container tasks use Docker, or Apple's
`container` when Docker is not installed; there, run one `goh-bench` with container tasks at a time (the shared
cache volume can be attached to only one writer) and pull once with
`container image pull --platform linux/arm64 golang:1.23`.

- **Harbor** (Terminal-Bench and other public sets, in Apple containers): install Apple's `container`
  (`brew install container`, then `container system start`) and `uv`, clone
  [Harbor](https://github.com/harbor-framework/harbor) into `research/harbor` and run `uv sync` there,
  sign in with `goh auth login`, then `bench/harbor_agent/run.sh -d terminal-bench@2.0 -n 4`. Each task
  container gets an access-only token (`goh auth export`), replaced every 20 minutes from this machine;
  an image without CA certificates gets this machine's bundle through `SSL_CERT_FILE`. Task images not yet
  stored are pulled before the run (`bench/harbor_agent/prepull.sh`), not inside the container start
  timeout; a run ended by the ChatGPT plan limit is recorded as `ApiUsageLimitError`, not a verdict;
  `VERIFIER_TIMEOUT_MULTIPLIER=4` gives slow test steps (headless Chrome under Rosetta) more time.
  Results go to `bench/results/harbor`.
- **Harness-Bench** (300 offline office, data, operations and coding tasks with partial credit): clone
  [Harness-Bench](https://github.com/Qihoo360/harness-bench) into `research/harness-bench`, then use the command at the
  top of `bench/harness_bench/run.py`. The checkout is used unmodified; without Docker its containers run on Apple's
  `container`. The first run builds a goh image and the grader image (about 10 minutes). goh's journals land in each
  task's `trace` folder, so `diagnose.py <run root>` reads them. The 26 multimodal tasks need a browser that the goh
  image does not have.
- **Task sets** in `bench/tasks`: 22 basic and 14 hard (`hard-*`, `bench/tools/gen_hard.py`) Go and Python
  bug fixes, 7 prompt-range tasks (`spec-*`, `bench/tools/gen_spectrum.py`), and 19 real-project fixes
  (`bench/tools/mine_go.py`; upstream licenses in `bench/licenses`; run them in a container).
- **Task format**: `task.json` with `id`, `prompt`, `fail_to_pass`/`pass_to_pass` commands and test
  identities, or `answer` (`patterns`, `forbid`, `read_only`, `example`) for questions; optional `category`,
  `size`, `expect` (efficient requests and tool calls), `image`, `git`. `repo/` is the starting tree,
  `hidden/` the tests the agent never sees, `solution/` the reference used by `--dry-run`.
- **Grading**: a clean copy of the starting tree plus the agent's changes (test files excluded), with the
  hidden tests on top. Each result records solved, false completion and false verification, requests, tool
  calls, input/cached/output tokens from the session journals, time, time to first token, project writes
  and whether the run stayed within `expect`; `summary.md` also breaks results down by category and size.
- **Gold files**: `bench/tools/gold_files.py` fills each task's `gold_files` (what its solution changes, or
  a real task's `source_files`); results then report recall of those files and time to the first one, and
  `compare.py` shows recall per arm. Run it again after regenerating tasks.
- **Task trees** are git repositories with the starting files committed (from 2026-11-25; earlier runs
  had none, and `git diff` failed there).
- **Holdout**: six fresh Go and Python bug fixes generated by `research/holdout/gen_holdout.py`, kept out
  of the repository so no model has seen them (`--tasks research/holdout/tasks`).
- **Experiments** (`--experiment submission-evidence`, `recoverable-compression`, `retrieval-expansion`)
  are off by default ([partial results](#experiments-partial)); compare one at a time against `base=`. A run whose
  provider never answered (a usage limit, an outage) is reported as `no_model_reply` and not scored.
