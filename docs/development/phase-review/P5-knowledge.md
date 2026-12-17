# P5 Knowledge base and code knowledge graph

Scope: `repo_map` and its related-file expansion (`internal/tools`), project memory (`internal/memory`),
language servers (`internal/lspclient`), skills (`internal/skills`), and how `internal/runtime` exposes
them. Reviewed 2026-12-18 against the code at `main`.

## 1. Current state (checklist)

Repo map
- [x] `repo_map` tool: declarations without bodies, with line numbers, filtered by `path`/`query`, up to 500 symbols — `internal/tools/tools.go:197`
- [x] Exact Go parsing with `go/parser` (functions, methods with receiver, types, consts/vars) — `internal/tools/repomap.go:140`
- [x] Regex declaration rules for Python, JS/TS, Rust, Java/Kotlin/C#/Scala, C/C++, Ruby; every symbol carries line and file hash so the model can check it — `internal/tools/repomap_langs.go:9`
- [x] Honours `.gitignore`/`.ignore`, deny rules, skips vendor/cache dirs and generated files — `internal/tools/repomap.go:247`, `:307`
- [x] Hard budgets: 256 files, 8 MiB, 2000 symbols, 32 KiB result; reports `truncated` — `internal/tools/repomap.go:21-26`, `:367`
- [x] Content-hash parse cache (not mtime) — `internal/tools/repomap.go:204`
- [x] One-hop "related files" expansion (files that mention a matched symbol, lexical, with provenance), behind the `retrieval-expansion` experiment — `internal/tools/related.go:69`, `internal/runtime/runtime.go:198`
- [x] Session-start project listing for projects up to 80 files — `internal/runtime/todo.go:113`; measured −18% input tokens (`docs/BENCHMARKS.md:61-70`)
- [ ] **No ranking.** Symbols are sorted by path then line (`repomap.go:338-349`); the tool itself says "no graph ranking" (`repomap.go:363`). Without a query, a 256-file cap keeps the alphabetically first files, not the important ones.
- [ ] **Query is one substring.** `query` must appear whole in `name + " " + path` (`repomap.go:326`); "parse config" matches nothing that `parse` or `config` alone would match.
- [ ] **Parse cache is smaller than one scan.** It keeps 32 files FIFO (`repomap.go:25`, `:216`) while a scan reads up to 256 (`:23`); the identifier cache is wiped at 32 (`related.go:60`). On any project above 32 source files, a second unfiltered `repo_map` re-parses nearly everything (`parse_cache_hits` stays near 0).
- [ ] No reference graph used for ranking or localization; the identifier index in `related.go:35` is only used for one hop.

Memory
- [x] Project-scoped notes with 1–4 evidence files and SHA-256 fingerprints; at most 256 notes — `internal/memory/ledger.go:24-40`, `:212`
- [x] Recall ranks by distinct matched words, then rechecks evidence hashes, returns at most 3 fresh notes — `internal/memory/ledger.go:270`
- [x] Notes are re-validated before every replay and stripped from summaries, so stale notes never reach the model again — `internal/runtime/recall_replay.go:17`, `internal/runtime/experiments.go:175`
- [x] Results are framed as untrusted data, 16 KiB cap — `internal/runtime/memory.go:52`
- [ ] **Write path is operator-only** (`goh memory add`, `cmd/harness/memory.go:73`), and memory is off unless `memory` is set (`internal/core/config.go:116`). The agent cannot propose a lesson it learned, so the ledger stays empty in practice.
- [ ] Recall scoring treats every word equally (no rarity weighting): "the test" ranks like "deadlock ledger" — `internal/memory/ledger.go:290-305`.

LSP
- [x] Eleven operations incl. definition, references, implementation, type definition, workspace symbols, call hierarchy, diagnostics — `internal/lspclient/client.go:42-44`
- [x] Auto-detected servers (gopls, typescript-language-server, pyright, rust-analyzer, clangd) — `internal/core/lsp_detect.go:13-17`
- [x] Post-edit diagnostics returned with the edit result — `internal/runtime/runtime.go:1315`
- [x] Start requires approval; failures degrade, not crash — `internal/runtime/runtime.go:636-642`
- [ ] `repo_map` and `lsp` do not cooperate: related-file expansion is lexical even when a running server could answer `findReferences` exactly.

Skills
- [x] Progressive disclosure: names and descriptions in the tool description (16 KiB cap), body loaded on demand with bundled file list — `internal/skills/catalog.go:177`, `:198`
- [x] Project roots `.agents/skills`, `.claude/skills`, `.opencode/skills`, `.harness/skills`; extra roots only from user config; symlinks refused — `internal/skills/catalog.go:60`, `:270`
- [x] Skill text framed as untrusted guidance, no permission grants — `internal/runtime/skill.go:46`, `:60`
- [ ] When the catalog passes 16 KiB, later skills are cut in discovery order, not by relevance (`catalog.go:190`). Minor; few projects have that many.

Measurement
- [x] `goh-bench` records retrieval telemetry: gold files, gold files read, seconds to first gold read — `cmd/bench/experiments.go:19-32`
- [ ] Current tasks are small; every arm already reads every gold file (`docs/BENCHMARKS.md:54-56`). Retrieval changes cannot show a gain on them (handoff to P9).

## 2. Findings from research

| Idea | Source (link) | What it shows | Does goh have it? |
|---|---|---|---|
| Rank a definition→reference file graph with personalized PageRank, render top symbols within a token budget | Aider repo map post, [aider.chat/2023/10/22/repomap](https://aider.chat/2023/10/22/repomap.html) | A ranked, budgeted map gives the model repo-wide orientation cheaply; personalization toward files in the chat focuses it | No: lexical filter, alphabetical order |
| Line-level code graph; retrieve the ego-subgraph around a hit | RepoGraph, ICLR 2025, [arXiv:2410.14684](https://arxiv.org/abs/2410.14684) | Plug-in graph context improved Agentless, SWE-agent and others on SWE-bench | Partly: one lexical hop (`related.go`) |
| Heterogeneous graph (file/class/function, contains/calls/imports/inherits) with multi-hop search tools | LocAgent, ACL 2025, [arXiv:2503.09089](https://arxiv.org/abs/2503.09089) | Graph search finds code an issue does not name; better file/function localization | No |
| Code graph in a graph DB queried by the agent | CodexGraph, NAACL 2025, [arXiv:2408.03910](https://arxiv.org/abs/2408.03910) | Similarity retrieval has low recall on complex tasks; structured queries help | No, and a graph DB would break zero-dependency; not proposed |
| Requirement graph + code graph for repo-level generation | CodeRAG / GraphCodeAgent, [arXiv:2504.10046](https://arxiv.org/abs/2504.10046) | Retrieve APIs the target code will call, not just similar text | No; out of scope for a bug-fix harness |
| Coarse-to-fine localization: files → classes/functions → lines, mixing LLM and IR | Agentless, [arXiv:2407.01489](https://arxiv.org/abs/2407.01489) | Cheap hierarchical localization is competitive | Partly: `repo_map` gives the middle level, unranked |
| Grep vs vector retrieval in agent harnesses | "Is Grep All You Need?", [arXiv:2605.15184](https://arxiv.org/abs/2605.15184) (memory QA, not code) | Inline grep beat inline vector retrieval across harness/model pairs | Yes (grep/search tools); supports not adding embeddings |
| Practitioner reports: agentic grep beat embeddings for SWE-bench agents | [jxnl.co, Sep 2025](https://jxnl.co/writing/2025/09/11/why-grep-beat-embeddings-in-our-swe-bench-agent-lessons-from-augment/) (secondary) | Indexes go stale; embeddings help mainly on very large codebases | n/a: confirms the current choice |
| LSP navigation tools for agents | HyperAgent [arXiv:2409.16299](https://arxiv.org/abs/2409.16299); Lanser-CLI [arXiv:2510.22907](https://arxiv.org/abs/2510.22907); OpenDev [arXiv:2603.05344](https://arxiv.org/abs/2603.05344) | Definition/reference facts from a server beat text search for "all usages" | Yes (`lsp` tool); not used by `repo_map` |
| OS-style memory tiers, agent moves data between context and store | MemGPT, [arXiv:2310.08560](https://arxiv.org/abs/2310.08560) | Agent-managed memory extends effective context | Partly: `recall_observation` pages journal results; notes are operator-only |
| LLM extracts salient facts into a store, update/merge on write | Mem0, [arXiv:2504.19413](https://arxiv.org/abs/2504.19413) | Large token and latency savings vs full-history context | No agent-side write |
| Linked, evolving notes (Zettelkasten) | A-MEM, [arXiv:2502.12110](https://arxiv.org/abs/2502.12110) | New notes link to and update old ones | No; evidence hashes already give a cheaper freshness signal |
| Induce reusable workflows from past trajectories | Agent Workflow Memory, ICML 2025, [arXiv:2409.07429](https://arxiv.org/abs/2409.07429) | Higher success and fewer steps on web tasks | No |
| Skills with progressive disclosure | Anthropic, [Equipping agents with Agent Skills](https://www.anthropic.com/engineering/equipping-agents-for-the-real-world-with-agent-skills); spec [agentskills.io](https://agentskills.io/) | Metadata first, body on demand, files on demand | Yes (`internal/skills`) |

Takeaway: the field moved from embedding RAG toward agentic search plus a cheap structural map, and toward
graph-guided localization. goh already has agentic search, LSP and skills. Its weakest piece is the
structural map: unranked, single-substring, with a cache too small for one scan. Vector indexes are not
worth their staleness, dependency and CGO cost here.

## 3. Proposals (ranked by value ÷ effort)

### K1 Size the repo-map caches to one scan — Impact M · Effort S · Risk L
- What: raise `mapCacheEntries` to at least `mapMaxFiles` (256), or bound by bytes, and give `refCache` the same FIFO eviction as `mapCache` instead of wiping it (`related.go:60`).
- How: `internal/tools/repomap.go:25`, `:216`; `internal/tools/related.go:56-61`.
- Metric and test: new unit test in `internal/tools` that maps a 100-file fixture twice and asserts `parse_cache_hits == files_scanned` on the second call. Benchmark: Go microbenchmark of a second `repo_map` on this repo (expect most of the parse time gone).
- Smallest version: change the one constant and the wipe to FIFO. Memory cost: symbols for 256 files, well under a few MiB.

### K2 Multi-term queries in `repo_map` — Impact M · Effort S · Risk L
- What: split `query` into words (reuse the `words` logic from `memory/ledger.go:255` style), match a symbol if any word hits its name or path, score by number of words hit, exact name match first.
- How: `internal/tools/repomap.go:285-349`; update the tool description at `tools.go:197`.
- Metric and test: table test (query "parse config" finds `ParseConfig`, `parseFile` in `config.go`). `goh-bench` arm comparing requests and input tokens on the Go tasks; expect fewer follow-up `repo_map`/`grep` calls.
- Smallest version: OR-match plus score; no stemming, no fuzzy matching.

### K3 Personalized PageRank over a file reference graph — Impact H · Effort M · Risk M
- What: build a file graph from what goh already computes: definitions from `parseSymbols` and identifier occurrences from `identifiers` (`related.go:35`). Edge A→B when A mentions a symbol defined in B (skip short and very common names, weight by name length and rarity). Run personalized PageRank (stdlib, ~40 lines of power iteration) seeded by query hits, files the session read or edited, and the path filter. Order candidates and symbols by rank instead of by path, so caps cut the least relevant files first. Replace the "no graph ranking" scope line.
- How: new `internal/tools/rank.go`; call sites in `repomap.go` pass 2 and the final sort; seed files from the runtime's change tracker (`internal/tools` already tracks edits). Behind a new experiment flag first, like `retrieval-expansion`.
- Metric and test: unit test on a tiny fixture graph (hub file ranks first; seeding moves rank). `goh-bench` A/B arm: `gold_files_read`, `seconds_to_first_gold`, input tokens, requests. Needs tasks where the gold file is not obvious from the issue text (handoff P9) or it will tie, as `retrieval-expansion` did.
- Smallest version: file-level graph only, Go plus the regex languages, no line-level graph, no new tool. Graph is built from files already read in the scan, so the byte budget does not grow.
- Sources: Aider repo map, RepoGraph, LocAgent, Agentless (table above). Clean-room: describe-only, no code from any of them.

### K4 Ranked map up front for medium projects — Impact H · Effort M · Risk M (depends on K3)
- What: today projects up to 80 files get a file list at session start (`todo.go:113`); larger ones get nothing. Send a ranked, budgeted map (top files and their top symbols, e.g. ≤1.5k tokens) for projects above 80 files.
- How: `internal/runtime/todo.go` listing builder calls the K3 ranker with no seeds. Placement and cache stability are P4's call (handoff).
- Metric and test: `goh-bench` arm vs base on the real-project `git` tasks: input tokens, requests, `seconds_to_first_gold`, solve rate. The project listing precedent cut 18% tokens.
- Smallest version: fixed token budget, computed once per session, never refreshed (stays prompt-cache friendly).

### K5 Agent-proposed memory notes, operator-approved — Impact M · Effort M · Risk M
- What: a `memory_propose` tool: the agent proposes a short lesson with 1–4 evidence paths (same validation as `Ledger.Add`); the user approves it through the normal permission prompt; headless runs deny by default. Keeps the hash-freshness design, which is stronger than A-MEM/Mem0 style rewriting for code.
- How: `internal/runtime/memory.go` (definition, prepare, execute); policy entry in `internal/runtime/policy.go:14` as a write, not a read; `Ledger.Add` unchanged.
- Metric and test: unit tests (denied in plan mode and headless; invalid paths rejected; note recalled next session). Bench: a paired "same repo, second task" arm measuring requests and tokens on the second task. Current bench tasks are independent, so this needs a new paired task (handoff P9); until then report it as not measured.
- Smallest version: propose and approve only; no automatic extraction, no linking, no workflow induction (AWM is a later step if K5 shows use).
- Risk: prompt injection could persist bad notes; approval gate and "untrusted data" framing stay mandatory (handoff P7).

### K6 Rarity-weighted memory recall — Impact L · Effort S · Risk L
- What: weight matched words by inverse note frequency across the ≤256 notes, so common words stop deciding rank.
- How: `internal/memory/ledger.go:285-312`.
- Metric and test: unit test with 20 notes where a rare term must outrank two common ones. Not measurable on `goh-bench` today.
- Smallest version: `score += log(N/df)` in place of `+1`.

### K7 Use the language server for related files when one is running — Impact M · Effort M · Risk M
- What: when `retrieval-expansion` is on and an LSP server for the file type is already started, ask `findReferences` for the top matched symbols instead of the lexical identifier scan; fall back to lexical otherwise. Provenance changes to "type-checked by <server>".
- How: `internal/runtime` passes an optional reference resolver into the tools engine; `related.go:69`. Must never start a server (that needs approval).
- Metric and test: fake LSP server test (existing pattern in `internal/lspclient/client_test.go`): references come from the server when ready, lexical when not. Bench: precision of `related` against gold files.
- Smallest version: Go only via gopls, top 3 symbols, 2 s timeout.

Not proposed: embedding/vector index (staleness, size, likely CGO or a new dependency; evidence above
favours grep plus structure); graph database or query language (CodexGraph) for the same reasons;
skill relevance ranking (catalog truncation rarely happens; revisit if a project passes 16 KiB).

## 4. Handoffs to other phases
- P9: add localization-heavy tasks (larger repos, issue text that does not name the file), and a paired same-repo task for memory. Without them K3, K4, K5, K7 will tie with base as `retrieval-expansion` did.
- P4: where the K4 map goes in the prompt, its token budget, and keeping it stable for prompt caching.
- P7: permission class and headless default for `memory_propose` (K5); injection risk of persisted notes.
- P3: tool description wording for `repo_map` after K2/K3 (schema stays the same).

## 5. Rule compliance
- [x] R1 Read `repomap.go`, `repomap_langs.go`, `related.go`, `ledger.go`, `catalog.go`, LSP client excerpts, runtime memory/skill/recall code, `ARCHITECTURE.md`, `STATUS.md`, `BENCHMARKS.md`; claims cite `file:line`.
- [x] R2 Every research row links a paper, official post or docs; the grep-vs-embeddings practitioner post is marked secondary. Aider's details beyond its 2023 post were not verified against its source.
- [x] R3 Ideas only; nothing read from `research/`; no code from Aider, RepoGraph or LocAgent.
- [x] R4 No code edited; only this file written.
- [x] R5 Gaps listed first; existing features (LSP ops, skills disclosure, evidence hashes, retrieval telemetry) not re-proposed.
- [x] R6 Each proposal names a unit test and/or `goh-bench` metric; K5 and K6 bench effect marked not measurable today.
- [x] R7 Efforts S/M given with smallest versions; no new dependencies (PageRank is stdlib).
- [x] R8 Prompt placement, permissions and benchmark tasks handed off.
- [x] R9 About 190 lines.
