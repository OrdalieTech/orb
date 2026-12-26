# Orb — Architecture

Companion to [DECISIONS.md](DECISIONS.md) (the *why*). This document is the *what and how*: layout,
per-package design, cross-cutting mechanics, conformance, dependencies, build. For kernel surfaces
the pinned upstream release is the interop target; this document tells you where to look and what
shape the Go side takes.

Upstream paths below are relative to the upstream repo (`earendil-works/pi` @ `UPSTREAM.lock`),
e.g. `packages/agent/src/agent-loop.ts`. `make upstream` materializes that checkout at `.upstream/`
(gitignored).

## 1. Repository layout

```
orb/
├── go.mod                    module github.com/OrdalieTech/orb   (go ≥ 1.27.3)
├── cmd/orb/                   CLI entry point (thin: arg parsing → agent)
├── ai/                       port of packages/ai        — importable alone
│   ├── api/                  one file per API shape (openairesponses.go, anthropicmessages.go, …)
│   ├── providers/            provider registry + per-provider metadata (generated + hand corrections)
│   ├── auth/                 credential store, OAuth flows (PKCE, device-code)
│   │   └── accounts/         named credential store over ai/auth; explicit document and base store
│   └── models/               catalog: generated data, models.dev refresh, models.json overlay
├── host/                     host ports; Store hands out transactional Documents
├── mitosis/                   core Mitosis: identity, grants, routing, ledger, attachment contracts
│   └── protocol/             bounded strict JSON-RPC stream
├── platforms/native/         native host: State (the CLI's stores over sqlite/ or files), sandbox/, accounts/
│                             sidecar file, mitosis/ IPC, persistence and daemon, tailcat/ network transport,
│                             selfupdate/, teamenv/ (team agent credentials received off the environment)
├── platforms/websocket/      Mitosis's pinned TLS stream over WebSockets (browser, Worker, native listener)
├── platforms/agent/          container image for one team agent; harness/ is its entrypoint, orb-agent
├── platforms/desktop/        the desktop app (macOS, Linux, Windows): `orb app` drawn by MyGo, a module of its own
├── engine/                    port of packages/agent     — loop, Agent, harness
│   └── harness/              session repo, compaction, skills, system-prompt, env abstraction
├── tui/                      port of packages/tui       — renderer + components, zero framework
├── agent/              port of packages/coding-agent — the product wiring
│   ├── tools/                read, bash, edit, write, grep, find, ls (+ operations interfaces)
│   ├── extensions/           Go-native extension API: types, registry, runner (event dispatch)
│   │   └── host/             Node/Bun child host, protocol, JS ExtensionAPI bindings
│   ├── session/              session manager (JSONL v3 tree, migrations), export-html
│   ├── config/               settings manager, trust, keybindings, auth storage, models.json
│   ├── modes/                tui, print, json, rpc
│   ├── acp/                  Agent Client Protocol server: one client, many sessions (`orb --mode acp`)
│   ├── mitosis/               runtime attachment, operation ledger adapter
│   │   └── tool/             headless mitosis_call tool (Workers)
│   └── assembly/             product catalog, enablement and plugin management UI
├── chat/                     chat processing + platform adapters, configured by options (chat → agent only)
│   ├── gateway/              runs an agent's platforms as one process: ingress (polling or webhooks) → processor
│   └── platforms/            the catalog: each platform's environment and agent-file section → its options
├── plugins/                  optional capabilities, independently importable Go packages
│   ├── memory/               4-method portable KV Store (+ optional BatchStore, Searcher), b=4 summary tree, compactor
│   │   ├── agent/            engine attachment, frozen OptChat view, unified memory tool
│   │   ├── extension/        public extension API adapter; explicit Store
│   │   └── filestore/        native JSONL storage and migration reader
│   ├── usage/                quota client + cache; ai/auth and stdlib only
│   │   └── footer/           optional extension status display
│   ├── tasks/                task tool and its optional TUI rendering
│   ├── titles/               names a session after its first exchange, once
│   ├── persistent/           works on an objective round after round, within budgets and a verification command
│   ├── websearch/            HTTP search/fetch, native credential and DNS defaults
│   ├── subagents/            child agents and native CLI execution
│   ├── mitosisagents/         agents tool: list, read and message the owner's other conversations
│   ├── activity/             headless session-local work observations; TUI view in agent/assembly
│   ├── permissions/          policy, hooks and configuration UI
│   │   └── native/           native bash/file containment through tool-operation options
│   ├── questions/            shared human-question tool and choice panel over RequestInput
│   ├── claudesessions/       official Claude SDK host behind the engine.SessionLoop seam
│   ├── mcp/                  MCP client for configured servers; cli/ is `orb mcp`
│   │   └── serve/            MCP server offering a session's tools to another agent harness
│   ├── herdr/                Herdr pane reporting, attached only inside Herdr
│   └── internal/toolutil/    argument decoding and text results shared by plugin tools
├── internal/
│   ├── jsonschema/           Schema type + reflection helper (gate G1)
│   ├── jsonwire/             JSON.stringify-compatible wire encoder
│   ├── partialjson/          streaming tool-arg parser (port of `partial-json`)
│   ├── truncate/             shared output truncation (50KB / 2000-line rules)
│   ├── jstrim/               ECMAScript String.prototype.trim whitespace predicate
│   ├── filelock/             proper-lockfile-compatible mkdir+heartbeat lock; locked file documents
│   ├── layering/             the layer map and its ratchets, checked by make check
│   ├── nodepath/             Node's ~, file:// and agent-directory resolution
│   ├── proctree/             the one shell executor: process trees run, isolated and killed whole
│   ├── toolenv/              tool environments: case-aware get/set, PATH, lookup
│   ├── ptr/                  pointer clone helper
│   ├── cjksegment/           CJK segmentation helper
│   ├── localecompare/        JS localeCompare ordering
│   ├── skilllocations/       external Agent Skills compatibility roots
│   ├── semver/               semver range matching (packages)
│   └── uuidv7/               uuidv7 generation (upstream sequence scheme)
├── conformance/
│   ├── extract/              TS scripts run inside .upstream/ to emit fixtures (dev-only Node)
│   ├── fixtures/             committed golden fixtures (F1–F13, see §6)
│   ├── runner/               go test helpers consuming fixtures; RPC black-box adapter
│   └── f7/                   the F7 scenario runtime shared by the runner and the conformance build
├── docs/                     DECISIONS.md, ARCHITECTURE.md, user and embedder guides
├── AGENTS.md                 execution contract for implementing agents
└── UPSTREAM.lock             pinned upstream pi release the fixtures are extracted from
```

### Capability packaging and host boundaries

`plugins/` is an organizational namespace, not a runtime loader or a single Go package. Each capability can be imported independently. The
product catalog and `/plugins` UI live in `agent/assembly`; custom hosts register only their
chosen extension factories. Runtime disablement does not remove compiled dependencies.

Memory keeps three concrete boundaries: its Store contract, the `engine.Agent` attachment,
and the product extension adapter. File storage lives in `plugins/memory/filestore`; only
product assembly selects the default home-directory backend, lazily when enabled. SDK callers
pass an explicit Store. `plugins/usage` stays usable without the optional `footer` adapter.
Mitosis keeps native IPC and Tailcat in separate packages; the protocol stays in `mitosis/protocol`.

`internal/layering` checks both source edges and transitive dependencies: memory and usage
cannot pull in presentation, memory attachments cannot pull in file/SQLite backends, and
portable Mitosis cannot pull in native hosts/transports. The Wasm probe executes injected
filesystem/shell tools plus memory, tasks and quota fetching without a host filesystem on
`js/wasm`; `wasip1/wasm` is compile-checked. This proves selected compositions, not a complete
browser application. Native subagents, process-backed MCP, Herdr and native transports still
require a suitable host. Web search retains native credential/DNS defaults; browser networking
and storage must be explicitly adapted. Permissions currently includes TUI adapters, and the
product agent still has presentation dependencies; tasks and questions take how a terminal draws
them (`Draw`) from the assembly, so hosts without one, the Worker included, link no TUI. The Android app (`platforms/android`)
ships the unmodified CLI rather than a new host; no
Cloudflare lifecycle, universal platform manifest or speculative host framework is introduced.

### Host ports (P10)

`host.Host` bundles what a platform supplies: `AgentDir`, `FS` (the upstream-shaped
`harness.FileSystem`), `Exec` (`harness.Shell`, optional), `Store` (kernel documents keyed by
path, the same keys the native SQLite store uses), `Env` (`aiauth.AuthContext` for ambient
provider credentials) and `Sessions` (optional; JSONL journals on `FS` under
`AgentDir/sessions` by default). `NewAgentSession` and `CreateAgentSessionServices` build every
service left nil from it: settings, credentials and model catalogs from `Store`, the model
registry's ambient credentials from `Env`, the session journal from `Sessions`/`FS`, and
read/write/edit/ls/find over `FS` through `tools.FileSystemToolsOptions`. Bash runs over `Exec`
through `tools.ShellBashOperations`; without `Exec` it is omitted rather than failing at call
time. Project settings stay untrusted on a Host until they are served through `FS`; grep still
needs ripgrep and therefore `Exec`.

The product core is headless: `agent`, `agent/config`, `agent/session`, `agent/extensions` and
`agent/tools` link no `tui`, chroma, CJK segmentation or `agent/modes`
(`TestProductCoreIsHeadless`). Theme files are parsed and discovered by `internal/themefile`;
the resource loader returns `ResourceTheme` values and `agent/modes/theme.FromFile` renders them.
HTML export takes the active theme from its driver through `ExportHTMLWithThemes`, and extension
components receive raw terminal input through `extensions.InputComponent`.

`platforms/memory` is the in-memory `FS` (root confinement, byte and file limits). Every `FS`
implementation passes `engine/harness/envtest.TestFileSystem`, run against the native backend
and the memory backend natively and under both Wasm runtimes. `conformance/scenario` is the
cross-host gate: one scripted tool-using turn through a Host must produce the same session,
tool results, files and journal natively, in `js/wasm` without a host filesystem, and under
WASI without mounts.

### Wasm host and browser page

`make browser-serve` builds and serves the browser page at `http://127.0.0.1:8787`
(`BROWSER_PORT` overrides the port; Python 3 serves static assets only). `make browser-build`
writes the deployable assets into `.tools/browser`, including the matching Go toolchain's
`wasm_exec.js`, the apps' Iosevka Term Curly and the desktop's Ordalie mark, with the wasm
gzipped (the page inflates it, and `peer.wasm` alone is over Cloudflare Pages' 25 MiB file cap).
No agent process or model proxy runs on the server. Each release attaches `make browser-dist`'s
`orb_<version>_browser.tar.gz`, listed in the signed `checksums.txt`: an `index.html` whose
`<base>` points at a directory named by version and digest, so a cache never mixes two releases'
files. GitHub Pages serves the latest release's at https://ordalietech.github.io/orb/.

The tab's Orb runs in a Web Worker (`peer.js` is also the worker's script), so what it computes
never holds up the page; its RPC frames cross at most every 16 ms, and a fetch body already
received is read 16 ms at a time, the event loop turning between, so a stop is never stuck behind
a fast stream. The page draws at most once a frame, and a row again only when it changed. The page makes the tab one of the user's devices: the link `orb mitosis --browser`
opens `peer.js` over IndexedDB, which joins, trusts the inviting device and follows its sync
group, and the page shows the fingerprint to confirm there, which approves the tab and adds it to
the group. The first provider the group shares replaces the fingerprint with the app, which is
the client the desktop and Android apps draw: the tab's Orb runs `mitosis/view` over its own peer
(the Worker's `app` entry point takes its intents, and what it sends comes out with the RPC frames,
told apart by their `"t"`), so the page only renders Home (the group's devices and every thread on
them), the open conversations' rows, the model deck of the Orb that runs each one and its
questions, and sends intents back. A thread on a device that granted the tab opens and goes on
there; a new conversation starts on the device the prompt box names, or on the tab's own Orb when
none lets the tab start one. The view keeps its tabs in the object's store, so a reload reopens
them, and the tab's Orb dials its devices again. Settings has General, Providers (the accounts the
group shares), Plugins (those an object runs, set through the Worker's `plugins` entry point for
the sessions started after) and Mitosis (the group's devices, forgetting the tab).
Code mode gives the tab's agent a `js` tool: `openPeer`'s `run` hands its code to a worker inside
a frame sandboxed without same-origin, so it reaches neither the page, its storage nor the synced
credentials, and a run stops after 2 min. Its code calls the session's other tools as
`tools.<name>(args)`, relayed out as nested calls (`ToolContext.ExecuteTool`), so they keep the
model's validation, hooks and permission checks. The page takes the apps' tokens (`platforms/desktop/theme.go`, Android's `ui/Theme.kt`): their
palette in both appearances, their face, radii and type scale, the desktop's on a wide screen and
the phone's on a narrow one.

A device reaches the tab over an outbound WebSocket: `orb mitosis --browser` turns on the device's
loopback listener for the page (127.0.0.1:8789, origins https://ordalietech.github.io and https://netapy.com), which stays
on across restarts, and opens the page at a link carrying the invitation after `#`, which the
browser never sends to the page's host: the tab joins with it at once. `orb mitosis run --web-listen <addr> --web-origin
<page origin>` sets another address or page, and `--web-url wss://host/mitosis` advertises a
reverse-proxied endpoint in invitations. Remote browser URLs require WSS; loopback WS is allowed.
The listener checks exact allowed origins, limits active connections, and exposes the existing peer
protocol without the owner/admin API.

A request the browser refuses, to an API that sends no CORS headers (chatgpt.com, opencode.ai,
xAI's token endpoint), goes through an online device of the tab's group (`mitosis/relay`,
`host.fetch`), which the machine grant the tab holds already covers. The device sends it to public
HTTPS addresses only and streams the response back as a window the tab reads by offset, so a
retried read loses nothing; a long body goes up the same way, in pieces a frame holds. The tab tries fetch first and relays an origin it refused for the rest
of the page's life; a form POST also gets a header that makes the browser ask first, so a refusal
sends nothing and a token refresh is never spent twice.

`cmd/orb-wasm` is the headless Wasm assembly (`platforms/browser`) over `engine`, `ai` and the
existing `agent/tools` operations, with no page of its own. It owns one engine and a bounded
in-memory workspace per session (read/write/edit on a virtual `/workspace` capped at 128 files and
1 MiB, provider calls through browser Fetch, which needs CORS); it contains no JavaScript, DOM,
TUI, settings discovery or native storage, and its entry point alone uses `syscall/js`. It can
also act as a remote controller (`mitosis.ConnectClient` shares pinned TLS and the protocol
handshake, rejects incoming runtime calls, and starts no local Mitosis, listener, subprocess, or
native transport). Layering tests forbid reverse imports and native product dependencies in the
shared assembly, and run the built Wasm without a host filesystem: event forwarding, tool
execution, concurrent-prompt rejection, cancellation and session replacement.

### Permission boundaries

`plugins/permissions` defaults to `auto` when enabled and enforces rule denials. Mode `enforce`
requests explicit consent through the existing runtime input seam. Guards cannot be bypassed by an
authorizer asking a question. In enforce mode, headless requests deny by default; cancellation
always denies. Session approvals bind the session, tool, working directory,
canonical file targets, arguments and matched rule; the bounded cache resets when mode changes.
Approval prompts show the arguments and working directory. Audits omit duplicate argument payloads.
A passive Go hook does not authorize an external executor: the Go-only `Approved` flag carries
positive consent, while `Block` always wins. Neither flag addition changes pi's JSON contracts.

Default mode `auto` resolves policy `ask` to an audited, one-call approval without a model or prompt.
Rules still use last-match-wins `allow`/`ask`/`deny`; resolved denials, guards and host containment
remain enforced. Native executor requests receive explicit consent even with no matching rule.
`orb --auto` enables the plugin in this mode for the run without persisting settings; it conflicts
with `--no-extensions`. `/permissions` cycles `enforce` → `auto` → `log`; choosing a mode there
persists it. SDK callers use `Policy{Mode: "auto"}` or `SetMode("auto")`; in-process children share
that policy. External subagent CLIs retain their own approval settings.

For a persistent configuration, set this under `plugins.permissions`:

```json
{
  "enabled": true,
  "mode": "auto",
  "rules": [
    { "tool": "*", "action": "ask" },
    { "tool": "read", "path": "public/**", "action": "allow" },
    { "tool": "read", "path": "secrets/**", "action": "deny" },
    { "tool": "bash", "command": "git push *", "action": "deny" }
  ]
}
```

Command patterns ending in ` *` also match the command without arguments. In auto mode, opaque
or compound/expanding shell commands that scoped rules cannot resolve are denied, not auto-approved;
use simple commands or an explicit whole-tool/exact-command allow. These textual rules cannot
detect equivalent operations hidden in scripts or wrappers. Auto approvals never enter the session
consent cache, and changing back to enforce restores prompts. Auto does not answer question tools.

`plugins/permissions/native.ToolOptions` supplies the existing SDK `ToolOptions` seam with shell
sandboxing and edit/write operations backed by `sandbox.Files` and `os.Root`. The CLI and built-in
subagents use it; SDK hosts choose it explicitly instead of expecting a policy object to alter
injected tools. Browser/VFS hosts keep their own operations. Linux native hosts must implement the
existing `__sandbox` launcher; unsupported platforms refuse restricted shell execution. File writes
stay within the configured workspace (when writable) or temporary directory; reads and network
remain unrestricted. Agent bash also retains its `/dev` write exception. Direct human/RPC shell
commands and extension code remain trusted host operations. These are filesystem limits, not
isolation of plugins, credentials or network traffic. External subagent executables inherit
filesystem containment while retaining their own internal tool policy. Claude Sessions currently
refuses restricted Orb sandbox modes because it cannot enforce that boundary for its native runtime.

Configured host containment survives `--no-extensions` and disabling the permissions plugin. To
remove it, explicitly select `danger-full-access`. Command globs remain textual rules, not a shell
parser or an analysis of programs invoked by a command. Compound/expanding shell syntax with scoped
rules requires approval unless a matching whole-tool or exact-command allow explicitly authorizes it.
Path rules support recursive `**`; an allow must cover every target, including canonical destinations.

### Upstream package correspondence

1. Package ↔ package: `packages/ai` ↔ `ai/`, `packages/agent` ↔ `engine/`, `packages/tui` ↔ `tui/`,
   `packages/coding-agent` ↔ `agent/`.
2. File ↔ file where idiomatic: `agent-loop.ts` → `engine/loop.go`, `edit-diff.ts` →
   `agent/tools/editdiff.go`. Split only when Go conventions demand (e.g. `_test.go`,
   platform suffixes `bash_unix.go`/`bash_windows.go`).
3. Exported identifiers keep upstream names Go-cased: `AgentEvent`, `ToolResultMessage`,
   `runAgentLoop` → `RunLoop` (receiver-free), event name strings **unchanged** (`"message_update"`).
4. Wire/persisted JSON field names are **byte-identical** to upstream (session entries, events, RPC).
   Struct tags carry the exact upstream field names; fixtures enforce this.
5. The conformance fixtures are the kernel's ground truth: red after a pin bump is the work list.
   There is no upstream-path → go-path mapping table to maintain.

## 2. `ai/` — unified LLM layer

Upstream spec: `packages/ai/src/types.ts` (message/streaming model), `packages/ai/src/api/*`
(API shapes), `packages/ai/src/providers/*` (catalog), `packages/ai/docs/`.

**Types.** `Message = SystemMessage | UserMessage | AssistantMessage | ToolResultMessage` becomes a sealed interface
(`Message` with unexported marker; concrete structs). AssistantMessage content blocks
(`TextContent | ThinkingContent | ToolCall`) likewise. Preserve: `api/provider/model/usage/stopReason/
errorMessage` fields, opaque replay signatures (`thinkingSignature`, `textSignature`,
`thoughtSignature`), `ToolResultMessage.details/isError/addedToolNames`, `Usage` incl.
cacheRead/cacheWrite/cacheWrite1h/reasoning/cost, thinking levels `off|minimal|low|medium|high|xhigh|max`.
Wire emission goes through `ai.Marshal`, which matches `JSON.stringify` escaping and non-finite
tool-argument behavior; protocol code must not call `encoding/json.Marshal` directly.
System messages carry prompt sections and tool-state changes in the transcript. Existing Go
`Context.SystemPrompt`/`Context.Tools` fields remain available to legacy stream functions; provider
adapters project the transcript into their native request format.

**Streaming.** The `AssistantMessageEvent` protocol (`start`, `text_/thinking_/toolcall_` ×
`start/delta/end`, `done`, `error`) is the universal stream contract. Go surface:

```go
type StreamFn func(ctx context.Context, req Request) (iter.Seq2[AssistantMessageEvent, error], error)
```

plus a `Collect` helper folding a stream into the final `AssistantMessage`. An `api.Registry`
maps each `ai.API` to its family (`api.NewRegistry(api.OpenAICompletions(), …)`); `ai/api/all`
holds every family and its `StreamSimple` adapts the common options, including
`auto|none|required` tool choice, with `Registry.CompleteSimple` as the collected form. Bedrock's
transport lives in `ai/api/bedrock`: SigV4 or bearer requests over net/http, the AWS event stream
framing and the SDK's retry policy are Orb's own, and only native hosts link the AWS shared config
chain, for the regions and credentials the options leave open. Tool-call args stream through `internal/partialjson` exactly as upstream uses
`partial-json`.

**API shapes** (one file each under `ai/api/`): openai-responses, openai-completions,
anthropic-messages, google-generative-ai, google-vertex, azure-openai-responses,
openai-codex-responses, mistral-conversations, bedrock-converse-stream, pi-messages (generic SSE
gateway shape — client side). Each adapts `(Context, Options)` → provider request and provider
stream → `AssistantMessageEvent`s. Implementation per D10: official SDK where sound, hand-rolled
`net/http` + SSE otherwise. Request-shaping is fixture-tested (F2) independent of transport.

**Providers & catalog.** A provider = metadata (id, api shape, baseURL, auth kind, compat flags,
models). Generated from models.dev by `go:generate` into `ai/models/generated.go` + hand-maintained
corrections (mirroring upstream `scripts/generate-models.ts` structure); runtime refresh writes
per-provider catalogs under `~/.orb/agent/` as upstream's models-store does: at startup and every four
hours, in a running conversation and in Mitosis. The scores in it, and the version numbers in the names,
decide which models the pickers show first (`ai/models/shelf.go`, D12). `models.json` overlay:
same semantics as upstream `docs/models.md`, including `$ENV` / `!command` apiKey interpolation and
compat flags (`supportsDeveloperRole`, `supportsCacheControlOnTools`, `supportsToolReferences`, …).

**Caching & headers.** Anthropic `cache_control` breakpoints (system/tools/last-user), TTL via
`ORB_CACHE_RETENTION`; OpenAI `prompt_cache_key` + session-affinity header formats
(`packages/ai/src/api/openai-prompt-cache.ts`).

**Auth.** `ai/auth`: credential store interface (file impl lives in `agent/config`), API-key
env resolution, OAuth: anthropic PKCE (localhost :53692 callback + manual paste fallback),
openai-codex, github-copilot device flow, xai. Port from `packages/ai/src/auth/oauth/*`. Radius
excluded (ledger).

## 3. `engine/` — loop, Agent, harness

Upstream spec: `packages/agent/src/agent-loop.ts`, `agent.ts`, `types.ts`, `harness/`.

**Loop contract (load-bearing):** the loop never fails by panic/error-return for model-level
problems — failures are encoded as a final assistant message with `stopReason: "error"|"aborted"`.
`RunLoop(ctx, messages, agentCtx, config, sink)` + `RunLoopContinue`. Abort = context cancellation
mapped to `"aborted"`.

**Agent.** Mirrors upstream methods: `Prompt`, `Continue`, `Steer`, `FollowUp`, `Abort`,
`WaitForIdle`, `Subscribe`, `Reset`; `State()` snapshot (systemPrompt, model, thinkingLevel, tools,
messages, isStreaming, streamingMessage, pendingToolCalls, errorMessage). Hooks as functional
options: `ConvertToLLM`, `TransformContext`, `StreamFn`, `GetAPIKey`, `BeforeToolCall` (block+reason),
`AfterToolCall` (patch result / terminate), `PrepareNextTurn`, `ShouldStopAfterTurn`,
`GetSteeringMessages`/`GetFollowUpMessages`, `ToolExecution: sequential|parallel` (default parallel:
sequential preflight, concurrent execute), `SteeringMode`/`FollowUpMode: all|one-at-a-time`.

**Events.** `AgentEvent` taxonomy verbatim: `agent_start/end`, `turn_start/end`,
`message_start/update/end` (update carries the token-level `AssistantMessageEvent`),
`tool_execution_start/update/end`. Subscriber semantics: listeners invoked in order, their completion
awaited before idle (upstream awaits listener promises — Go: synchronous callbacks; the channel
adapter buffers). Steering drains after the current turn's tools; follow-ups drain when the agent
would stop.

**Tools.** `AgentTool`: name, label, JSON Schema params (`internal/jsonschema.Schema`),
`PrepareArguments` shim, `Execute(ctx, toolCallID, params, onUpdate) (ToolResult, error)` where a
returned error ⇒ error tool-result (upstream throw ⇒ error result), `Terminate`/`AddedToolNames`
result fields, per-tool execution-mode override.

**Harness.** Orb-owned since upstream deleted `packages/agent/src/harness/` in v1.0.0: JSONL session
storage and repository, compaction + branch summarization,
execution-env abstraction (`env` interface — the seam later used by SSH/sandbox extensions). The
`agent` layer's `AgentSession` (upstream `packages/coding-agent/src/core/agent-session.ts`,
spec `packages/coding-agent/docs/sdk.md`) is the high-level embedding API and the thing the SDK
advertises; its 13 upstream SDK examples get Go ports under `agent/examples/`. D29 deliberately
dissolves upstream's parallel `AgentHarness` facade into this runtime; the underlying harness
primitives remain public without duplicating orchestration or making `engine` depend on `agent`.

### Optional native session executors

`engine.SessionLoop` is an optional whole-turn callback, selected at construction through
`WithSessionLoop` or `AgentSessionOptions.SessionLoop`, or installed with `Agent.SetSessionLoop`
for only the models it claims: other models keep Orb's loop, so one conversation moves between
executors. The existing Agent still owns admission,
execution identity, cancellation, queue storage, ordered subscriptions and state snapshots. The
callback owns model/tool iteration and emits existing engine events. SessionRuntime skips its
provider-auth preflight, retry and automatic compaction for these sessions; explicit Orb compaction
becomes the executor's own `/compact` rather than rewriting a foreign engine's context. Default constructors and event shapes
remain unchanged. This seam has three real implementations: Orb's existing loop, Claude Sessions and
Google Antigravity.
The optional `ContextUsage` callback on session options/config supplies executor telemetry to the
existing context APIs and standard footer. Parsing native metadata remains the plugin’s job.

`plugins/claudesessions/` owns the official SDK host, the transcript mirror, event translation,
Claude accounts and configuration. Only CLI assembly imports it. Its embedded JavaScript runs
on user-provided Node with `@anthropic-ai/claude-agent-sdk` (0.3.354 or a later compatible release) and a user-installed, unmodified
Claude executable. No Go dependency, vendor binary, SDK bundle or credential is embedded in Orb.
Importing the package performs no I/O. The CLI supplies it as the default-off `claude-sessions`
catalog row: the Claude provider, its footer and the executor exist only once that plugin is enabled.

Orb holds the transcript. Each time Claude answers, even with background tasks still running, the
plugin copies Claude's conversation records up to that answer from its local transcript into plugin-owned
`claude-sessions.transcript` entries of the normal session journal. Whenever a native session must start (another model answered, a tree move, a
withdrawn prompt, an account change, an exited host), it rebuilds the transcript from the branch:
Claude's own records, and every other turn rewritten as plain messages with UUIDs derived from Orb
entry IDs, so rebuilds chain identically. Each Orb conversation is one Claude Code session under the
same ID, in the directory where the CLI keeps transcripts, so Claude keeps its configuration and
credentials. Orb appends only what that session lacks and resumes it at the branch's last record
(`resumeSessionAt`), with the file's last pointer on the branch's last message, since Claude can
ignore one that names a system record; a record whose parent moved (Orb compacted or repaired the branch) is
appended as a copy under a derived UUID, and branches Orb left stay in the file as Claude Code's
own rewinds do. Native compaction lives in Claude's records; Orb's own compaction becomes a summary
message. A Claude Code session opens in Orb under its own ID, imported as the messages and records
of its latest branch, and opening a conversation takes in the turns its session gained outside Orb. The SDK emits one
assistant record per content block; the raw stream of the same API message is authoritative, so
each API message is one Orb message with its final usage. Native errors
and list-price accounting remain native metadata, not asserted subscription invoices. Each Claude
session owns one live SDK query that serves consecutive turns; a turn settles once its result has no
queued sends and no non-ambient background task remains. The host restarts only when the model,
effort, permission mode or account changes, or the conversation no longer ends where its last turn did, exits after ten idle minutes, and ends with its
runtime. Independent instances have independent drivers. Steering joins the running native turn
after its tool results, as in Orb's loop; follow-ups start the next turn. Native lifecycle/progress events become existing engine
messages and tool updates; MCP forms and URL confirmations become shared execution-bound questions.
Clients and transports never parse Claude SDK payloads. Native permission mode (default, accept-edits, plan, auto, don't-ask) is plugin-owned
session metadata; manual compaction is a native prompt. SDK upgrades use validated, staged,
versioned installations so running sessions retain their module path. Orb's custom/append system
prompts are appended to Claude's preset prompt; context files are Claude's own discovery, and Orb extension
tools are not injected, and Claude's own tools, skills, settings and MCP remain native. Headless
native approvals follow Orb: they run when Orb's permission policy would not prompt, except asks a
user's own Claude ask rule forces.

`plugins/antigravity/` owns the `agy acp` process, its JSON-RPC, event translation, Google accounts
and the handoff between executors. It runs a user-installed, unmodified `agy`; only CLI assembly
imports it, as the default-off `antigravity` catalog row. One goroutine reads agy and applies each
notification under the driver's lock, so events keep agy's order. Each model reply is one Orb message;
agy's own tools are translated to Orb's names and details, and a call agy makes to a tool Orb serves it
(`plugins/mcp/serve`) keeps the outcome of Orb's own run. After each turn an `antigravity.state` entry
names the agy session, its last step and the conversation that owns it. The next turn walks the branch
to that entry: at its end it resumes, elsewhere it forks at the step, and without one it opens a new
session with the conversation as text. agy's summary at a checkpoint becomes a normal compaction entry.
Background commands and sub-agents have no ACP events: they are followed in agy's own session logs and
reach the activity list as records, never as messages. An account is a home directory agy runs in;
credentials stay in it, unread.

`SessionRuntime.RequestInput` is the small, vendor-neutral approval/input seam. A question has an
unguessable, single-use ID, bounded title and choices, and a cancellation context. The owning TUI
and authorized controllers race to provide the first valid answer. Mitosis describes pending input
and routes `input.reply` through the existing durable operation ledger and session/execution fences;
its new `agent.input.reply` grant is explicit. Native model discovery uses the official SDK's
`supportedModels()` control without a prompt or persisted session. The plugin adapts names, resolved
IDs and effort capabilities into an ordinary extension provider, so Claude's models and accounts sit
in the existing pickers; an account is a Claude Code configuration directory, resolved through the
auth pipeline, and no token endpoint is impersonated. `session.model` uses generic model IDs and optional thinking levels, resolves only
the runtime's advertised catalog, and requires an idle revision-fenced session-management grant.
Descriptions include display-only model metadata, never model headers or credentials. No Claude event, tool name, account or session type
enters Mitosis. Disconnect does not answer, cancel or broaden a pending permission request.

For comparison, [Hermes DirectSDK](https://hermes-agent.nousresearch.com/docs/plugins/claude-subscription-directsdk),
source `NousResearch/hermes-plugin-claude-subscription-directsdk@c92c27c9f919178a58974a72333b473c6cb2e71d`,
uses native stream-json as a *model provider*: replay via `shouldQuery:false`, inert tools, extra-body
injection, disabled native compaction and a localhost HTTP admission proxy. Those mechanisms are
not used here. Orb uses the [public SDK session API](https://code.claude.com/docs/en/agent-sdk/sessions)
and [permission callbacks](https://code.claude.com/docs/en/agent-sdk/user-input).
[Anthropic's current terms](https://code.claude.com/docs/en/legal-and-compliance) distinguish a product
offering Claude.ai login or intermediating credentials from an end user authenticating directly in
an unmodified native binary. Orb offers no custom login or subscription-token provider. Users sign
in through `claude auth login` on the execution host, under their own agreement; native API-key and
cloud authentication remain available. The [subscription SDK notice](https://support.claude.com/en/articles/15036540-use-the-claude-agent-sdk-with-your-claude-plan)
says the June 15 billing change is paused; allowances, entitlements and terms remain Anthropic's.

## 4. `tui/` — terminal UI

Upstream spec: `packages/tui/docs/tui.md` + `src/`. Differential line-based renderer; components
implement:

```go
type Component interface{ Render(width int) []string }
type Focusable interface{ Component; HandleInput(ev KeyEvent) }
```

Cursor placement via the zero-width marker convention (upstream `CURSOR_MARKER`). Components to
port: Editor (multi-line, undo stack, kill-ring, word nav, paste collapse), Input, Markdown,
SelectList, SettingsList, Box/Container, Text, TruncatedText, Loader/CancellableLoader, Image,
Spacer; autocomplete + fuzzy; configurable keybindings; kitty + iTerm2 image protocols; kitty
keyboard protocol (incl. key-release); East-Asian width via grapheme-aware width lib. Markdown:
goldmark AST → own ANSI renderer (upstream: marked + own renderer); code highlighting via chroma
(upstream: highlight.js). Native addons (darwin modifier keys, win32 console) are NOT ported —
kitty keyboard protocol covers modifier reporting where the terminal supports it (ledger gap).

Images are text where the terminal has Kitty's Unicode placeholders (Ghostty, kitty, Herdr): a
`Picture`'s pixels go to the terminal once under an id, and its cells, colored with that id, scroll,
clip and sit under overlays like any other line. The renderer sends a picture's pixels before the
first frame that shows it and again only when they change, loads photos off the render path, and
frees what is off screen past 48. Other terminals keep the image drawn at the cursor, or its text.

`Render(width) []string` is pure → TUI components are golden-testable (F12) and host-proxyable.

## 5. `agent/` — the product

Upstream spec: `packages/coding-agent/src/`, `docs/` (usage, settings, extensions, sdk, rpc, json,
session-format, skills, prompt-templates, models, packages, themes).

**Tools** (`agent/tools/`, upstream `src/core/tools/`): read (text + images: decode via
stdlib/x/image, resize ≤2000×2000, EXIF orientation; retain the image block on successful reads,
including upstream's contradictory non-vision note claiming omission), bash (fresh
`bash` spawn per call, command via stdin, streaming through the output accumulator, 50KB/2000-line
truncation with full spill to temp file, process-tree kill, detached-child PID tracking,
`shellCommandPrefix`, spawn-hook seam), edit (exact → fuzzy match: NFKC normalize + trailing-ws
strip + smart-quote/dash folding, normalized-space match mapped back line-by-line; multi-edit
arrays; udiff rendering), write, grep (ripgrep), find (fd), ls. `rg`/`fd`: prefer system binaries,
else auto-download upstream-style into `~/.orb/agent/bin` (`src/utils/tools-manager.ts`). Every tool:
Operations interface (delegation seam), TUI `RenderCall`/`RenderResult`, file-mutation queue
serializing writes per realpath (parallel execution default).

Native shell execution, rg/fd discovery/downloads and Unix permission checks are selected by Go
build constraints. Wasm builds retain the existing tool Operations contracts, refuse unavailable
native operations explicitly, and use delegated path identities for mutation ordering. The Wasm
probe runs read/write/edit and injected bash with no host filesystem. This establishes tool and
agent-package portability, not a complete browser/Worker host or Windows support. Demo extensions
remain in examples and conformance tests; the CLI no longer imports them.

**Sessions** (`agent/session/`): JSONL v3 in-file tree (header line, 8-hex ids, parentId,
leaf = position; entry types `message`, `model_change`, `thinking_level_change`, `compaction`,
`branch_summary`, `custom`, `custom_message`, `label`, `session_info`), v1→v2→v3 auto-migration,
location `~/.orb/agent/sessions/--<cwd-dashed>--/<ts>_<uuid>.jsonl`, overrides
(`--session-dir` > `ORB_SESSION_DIR` > setting). Export to HTML (upstream
`src/core/export-html/`) and markdown. Byte-compatible with TS pi — cross-read fixtures (F6) prove it.

**Config** (`agent/config/`): settings manager (global deep-merged with project
`.orb/settings.json`; unknown keys tolerated), auth storage (0600, legacy `oauth.json` migration),
trust flow, keybindings, `ORB_AGENT_DIR` override, models.json hot reload.

**Extensions — Go-native core** (`agent/extensions/`): the full ExtensionAPI as Go interfaces,
mirroring `docs/extensions.md` and `src/core/extensions/types.ts`:
- Event hooks: `project_trust`; `session_start/shutdown/before_switch/before_fork/before_compact/
  compact/before_tree/tree/info_changed`; `resources_discover`; `input`; `before_agent_start`;
  `agent_start/end/settled`; `turn_start/end`; `message_start/update/end`; `context`;
  `before_provider_headers/request`, `after_provider_response`; `model_select`,
  `thinking_level_select`; `tool_execution_start/update/end`; `tool_call` (block/mutate);
  `tool_result` (middleware chain); `user_bash`.
- Registrations: tools (incl. built-in override), commands (+argument completions), shortcuts,
  flags, providers (full, incl. OAuth + refreshModels), message/entry renderers.
- Messaging/state: `SendMessage` (deliverAs steer|followUp|nextTurn, triggerTurn), `SendUserMessage`,
  `AppendEntry`, session name/label, model + thinking setters, active-tools set (dynamic tool
  loading incl. deferred-loading passthrough), inter-extension event bus, `Exec`.
- `Ctx`: UI surface (dialogs select/confirm/input/editor with timeout+signal, notify, status/widget/
  footer/header/title, working indicator, editor text access, autocomplete providers, editor
  replacement, custom component takeover + overlays, theme), sessionManager, modelRegistry, signal,
  cwd, mode (`tui|rpc|json|print`), hasUI, isIdle/abort/hasPendingMessages, shutdown, compact,
  contextUsage, systemPrompt, trust.
Dispatch semantics ported from `runner.ts`: ordered middleware chains, error isolation (extension
errors logged, agent continues; `tool_call` handler error blocks the call fail-safe), per-mode UI
degradation (RPC bridges dialogs over the protocol; print/json = no-ops).

**Extensions — JavaScript host** (`agent/extensions/host/`): all JavaScript and TypeScript
extensions run in one owned local Node.js ≥22.6 or Bun child process. Discovery covers the
trust-gated project directory, global directory, configured paths, resolved npm/git package paths,
and explicit `-e` entries in upstream order. Node strips TypeScript natively and Bun executes it
directly; where Node refuses type stripping under `node_modules`, the loader supplies transpiled
source from its load hook so the package manager's own layout keeps governing resolution. Every
`@earendil-works/pi-*` (and legacy `@mariozechner/pi-*`) specifier resolves to the embedded
`orb-extension-sdk` (`agent/extensions/host/sdk/`, versioned by `sdk.json`, go:embed-ed and materialized
content-addressed beside `host.mjs`): pure ports of the exercised upstream symbols, thin
session/settings/resource handles, and capability-negotiated services (`sdk_v1`,
`agent_session_v1`, `model_runtime_v1`) that mitosis `createAgentSession`, `ModelRuntime`, and
`ModelRegistry` onto the Go runtime (`agent.ExtensionAgentSessionService`); every other
upstream export throws a precise `OrbUnsupportedCapability` diagnostic. `make sdk-surface`
re-declares that export surface from the pinned upstream sources at each pin bump. The loader refuses — as a
per-extension resolve-time load failure — any resolution reaching a real installed pi SDK.
Missing declared dependencies are materialized with npm or Bun before load.

The embedded `host.mjs` dynamically imports each entry and proxies the complete ExtensionAPI over
versioned bidirectional JSONL. Registrations, events, tools, commands, providers and auth callbacks,
state snapshots/deltas, and the full `ctx.ui` surface terminate in the normal Go registry and UI
interfaces. Component rendering is push-based so Go's synchronous `Render(width)` reads the latest
host-provided frame. A PATH-prepended `pi` symlink points subagent processes back to orb. Hot
`/reload` stops the current generation, starts a fresh child, imports every entry again, and rebinds
stable Go wrappers. Unexpected exits use bounded restart/backoff; shutdown cancels pending UI and
in-flight requests. If neither supported runtime exists, orb emits the D31 diagnostic once and
continues without JavaScript extensions.

**MCP** (`plugins/mcp/`): bundled extension registering MCP servers from settings as tool
sources via `modelcontextprotocol/go-sdk` (stdio + streamable HTTP), tools surfaced through the
normal registration API with dynamic tool loading. Off unless configured. `plugins/mcp/serve` is
the other direction: a session's tools offered to another agent harness, which supplies the
transport and keeps the tools it has its own of; each call runs through `engine.RunToolCall`, so
argument validation and the session's tool-call hooks apply as in Orb's own loop.

**Modes** (`agent/modes/`): TUI (default), print `-p` (stdin merge), json (AgentSessionEvent
JSONL out — adds `queue_update`, `compaction_start/end`, `auto_retry_start/end` per `docs/json.md`),
rpc (bidirectional JSONL stdin/stdout per `docs/rpc.md`: prompt/steer/follow-up/abort, session
mgmt, get_commands, extension-UI bridging; strict LF framing). RPC is a conformance surface —
upstream's RPC tests run against our binary (F7).

**Interactive discovery:** Ctrl+P opens a searchable palette of actions, individual settings, templates, and
extension commands. Ctrl+M selects models when the terminal disambiguates it from Enter; the
palette also exposes model selection on legacy terminals. Ctrl+N starts a session and Ctrl+R renames it. Existing explicit
keybindings win over these new defaults. Native composer slash suggestions appear above the input with commands, skills, and templates;
extension editors keep the complete pi completion surface. Selecting a resource
inserts its canonical invocation into the draft for arguments and explicit submission. Plugins
and Mitosis are page destinations: selecting them opens their UI immediately and preserves the draft. Floating
modals dim the background; non-capturing extension overlays keep their opt-in backdrop. The native
composer reserves Shift+Enter for newlines, including ambiguous legacy Escape+Return input;
explicit protocol Alt+Enter continues to queue follow-ups.

**Provider accounts and usage:** one Providers view (Ctrl+P → Providers, `/login`, or a click on
the footer's provider) lists every connected account, the provider in use first, each with its
plan-limit windows inline and their resets below. Enter switches to the selected account, keeping
the model when the provider has it; the cursor opens on the current provider's other account with
the most quota left. Tab, or Enter on the account in use, renames, reconnects or disconnects it.
`accountBook` (`cmd/orb`) lists accounts, reads limits and switches; the TUI and `orb accounts
--json` / `orb accounts use`, which Mitosis serves as `host.accounts` to the apps, share it.
`accounts.Store` (`ai/auth/accounts`) wraps an explicit `ai/auth.CredentialStore`, keeping the
provider-keyed `auth.json` unchanged when adding accounts and recording extra credentials and
selection in an atomic, locked, 0600 `accounts.json` sidecar (`platforms/native/accounts`). The CLI attaches it; importing the
engine or auth package alone does not pull it in. `BindCredentialStore` pins one account through
OAuth read/refresh/write, and `NewModelRegistryWithCredentials` supplies the same source to model
availability and request resolution. Explicit CLI keys retain precedence; switching that provider
requires restarting without the override. No account file is created until an account action or a
refused account.

An account its provider refuses is paused in the same sidecar, on this machine only: a refused login
for 15 minutes, then 1 hour, then 6 hours while it keeps being refused; a spent plan until the reset
its provider names (at most an hour when only one model's window is spent), else the same steps. A
paused account is left out of the rotation and of the footer's offer, then tried again, so a
provider's own fault never costs an account for good. An answer from it, signing in again or
choosing it ends the pause; when every account is paused, the one due first is tried. Overload,
network errors and passing rate limits pause nothing. `agent.AccountFailover` moves a refused
request to the provider's next account, each tried once, as long as nothing of the answer was shown:
around the provider stream for models Orb calls itself, around the native turn in Claude Sessions,
where a prompt Claude began to answer never goes out twice. In the TUI with quotas on, a spent plan
asks instead of switching. The session records each account it runs on and why it left the last one
(an `account` custom entry), and `orb accounts --json` carries each account's `pause`, from which
every app shows it.

The independent `usage.Client` reads Codex's `backend-api/wham/usage` and OpenCode Go's
`zen/go/v1/usage` endpoints with bounded requests and no credential-bearing redirects. It reports
remaining quota from provider data; missing data stays unavailable. Its cache holds at most 64
account identities. Providers it cannot read publish what they observe on the extension bus
(`usage.Event`): Claude Sessions sends each fresh subscription reading its turns carry. The
default-off `provider-usage` plugin (Show quotas in Providers; hidden from the general Plugins
menu) shows the session's provider and its tightest window in the footer, polls readable
providers once a minute and after each turn, cancels on account/model changes and shutdown, and
gates the quotas in the Providers view, which shows cached readings at once and refreshes at most
four accounts at a time. When a turn ends on a limit (after the session's own retries), the
plugin offers the provider's other accounts that are not spent, most quota first, through the
host-supplied `usage.Accounts` port (assembly `Accounts`; only the interactive host supplies it),
switches to the one chosen and continues with a visible `provider-usage` message. Neither accounts
nor usage imports agent/TUI code, and no quota network
request blocks startup or rendering. The compact footer keeps the model and reasoning level on the
left, with the current session working directory, the provider quota, and a rounded context
percentage on the right. Healthy Mitosis adds no redundant
footer label; startup disconnection stays visible. Compact rendering does not probe Git metadata.

**Slash commands / skills / templates / themes:** resolution order extension → input hook →
`/skill:name` → template. Orb also discovers the standard project/user skill roots of Claude Code,
Codex, OpenCode, Gemini CLI, Cursor, and GitHub Copilot; project roots are trust-gated, native roots
win collisions, and external aliases deduplicate without scanning plugin caches. At any prompt
token, `@` autocomplete mixes clearly badged skills with files and inserts the canonical
`/skill:name` path when a skill is accepted. Built-in interactive commands (`/login /logout /model /resume /new /name
/session /tree /trust /fork /clone /compact /copy /export /import /reload /hotkeys /settings
/changelog /quit`; `/share` → local export per ledger); skills per agentskills.io with progressive
disclosure + trust gating (upstream `src/core/skills.ts`); prompt templates with bash-style arg
expansion (`$1`, `$@`, `${1:-default}`, `${@:N:L}`); themes as data (registerable via resources).

**pi packages:** `orb install/remove/update/list/config` for `npm:`/`git:` extension/skill/theme
packages — npm registry tarball fetch + extract (no node at runtime), git clone; storage
`~/.orb/agent/npm/` + project `.orb/npm/` (upstream `docs/packages.md`). Package installation itself
is native Go; executing package-provided JavaScript requires the D31 Node/Bun runtime.

### ACP and team agents

`agent/acp` serves the Agent Client Protocol over newline-delimited JSON-RPC to any client (an
editor such as Zed, or a timer starting a turn through `orb chat connect`). It names no CLI type: a `Host` opens sessions, and
`cmd/orb` opens each one exactly as the CLI opens its session (settings, plugins, skills, context
files), adding the client's `mcpServers` and harness prompt. Each session claims its conversation
separately, so one process holds many; idle ones past eight are disposed and reopen from the store.

A team agent is one process on all its platforms, every conversation a session of the same agent
dir and store, hence one identity, one memory and one tool set:

```
orb-agent (root, PID 1)              renders agent.yaml, hands over the credentials, ends with the agent
└── orb chat buzz telegram --tools   user agent: the agent (volume /agent, non-dumpable)
    ├── buzz        chat adapter: relay WebSocket in, relay HTTP out, signed as the agent
    ├── telegram    chat adapter
    │               → chat.Processor → sessions built as ACP's are (agentWorkspace)
    └── ACP socket  agent/acp at ORB_ACP_SOCKET, for turns started from outside
```

The agent receives its credentials on descriptors: secrets as KEY=VALUE lines (`ORB_SECRETS_FD`),
OAuth logins as an open `auth.json` (`ORB_AUTH_FD`), so no path its in-process tools can open holds one.

`orb chat` knows its platforms only as rows of the `chat/platforms` catalog, which maps each
one's environment onto its package's options and names its onboarding (`orb chat setup
<platform>`, saving `<data dir>/<platform>.env`, read under the environment). A platform reaches the rest of Orb through
`chat.Inbound.Authorize`, its own sender gate, and `chat.Extended`, an extension of its tools that
`orb chat` adds to every session of the agent: Buzz's `buzz_query` and `buzz_publish`. `chat/buzz`
is the whole Buzz side: BIP-340 signing (`nostr.go`), the subscription, its cursor, the replies and
the tools; an SDK embedder uses it like any adapter, with `chat.New`. `chat/buzz/plugin` is the
other way round, a Buzz app plugin that makes Orb an agent type the app hosts (`orb --mode acp`).

Tools see only the `ORB_TOOL_ENV` allowlist (`internal/toolenv`). Measured natively (one process,
eight sessions, with buzz-acp beside it, before Buzz was native): the agent 36 MB PSS, against
about 650 MB per Hermes agent.

## Native persistence

Runtime identity and configuration are independent of Pi: the default agent directory is
`~/.orb/agent` (`ORB_AGENT_DIR`), and project configuration lives in `.orb`. File-backed
sessions accept `ORB_SESSION_DIR`; Orb’s runtime environment controls use `ORB_*` names.
There is no automatic Pi directory/environment fallback or Pi resource import. Compatible
formats remain readable at explicitly selected paths. Existing native state stays in
`~/.orb/state/orb.db` with unchanged configuration/session namespaces, so the directory
separation does not rename conversations or copy the native database.

`cmd/orb/storage.go` selects one explicitly opened SQLite database for native CLI state.
`platforms/native/sqlite` supplies transactional documents, Pi v3 journals, 1-table `memory_records` (schema v7) and chat-spool
repositories; existing SDK constructors keep file defaults and import no SQLite driver.
Global settings, credentials/accounts, trust, model catalogs, keybindings, Mitosis identity/grants,
attachment credentials/receipts and foreign previews share the database. Project configuration,
installed resources, exports, sockets, process locks and diagnostic logs remain ordinary files.

The first native startup inventories legacy roots, refuses active legacy Orb writers, journals
source hashes and imports each source transactionally before publishing cutover. Interrupted
imports resume; changed/conflicting sources, unsupported session versions and damaged trees
fail closed. Source files remain untouched recovery copies, never live shadows. Native sessions
have real IDs and empty file paths; process locks protect local ownership and journal revisions
reject stale writes. Session replacement claims the destination before aborting the current turn.
No database transaction spans a provider request, approval or model stream.
Initialized databases open without taking a write lock; first opens serialize schema creation.
WAL readers remain independent of writers. Write transactions from every process queue on a
kernel lock beside the database (`<db>.write.lock`: `flock`, `LockFileEx` on Windows), so a writer
that just committed cannot starve the others the way SQLite's retry loop does; readers never take
it. FULL durability is retained, and both the queue and SQLite's own busy wait give up after 30
seconds with an error, never replaying a transaction.

`orb --pi-files ...` explicitly selects the original file assembly for compatibility consumers;
it must use a separate legacy root after native cutover. The unchanged upstream RPC tests run
through this entry point. Native exports use the same Pi JSONL/HTML/Markdown codecs. Backup uses
SQLite `VACUUM INTO`, with private permissions and durability barriers. `storage restore` merges
conversation journals from a backup and rejects conflicting histories; it never rolls back
credentials, Mitosis authority, receipts or chat delivery state. Whole-database authority rollback
is deliberately not exposed. Managed remote hosting and the unified multi-Mitosis selector remain
separate, pending slices of the active plan.

## Orb Mitosis v1 — implementation contract

The owner-approved native delivery is one `orb` executable: `orb mitosis` administers an
explicit profile, while `orb --mitosis <profile> --instance <alias>` attaches a runtime. The unit
peers see is the agent: an agent directory with its identity, memory and tools, one Mitosis
identity. A conversation is an address under its agent, `(peer, session_id)`; the runtimes (one per
running Orb, each holding one conversation at a time) register as instances, an internal detail
that never crosses the wire.
Mitosis management is built into Settings, Ctrl+P, and `/mitosis`; opening it starts no service.
Its home page contains the service switch, Add device, pending approvals, a live device list (by
device name when known), and the local fingerprint when running. Add device offers SSH setup or
invitation exchange; selecting a device opens its live conversations directly. Turning Mitosis on
also exposes the `agents` tool whenever another conversation is reachable. Grants, scopes, and
receipts remain CLI administration. Mitosis has no duplicate toggles in Plugins.
Pairing explicitly activates the service when needed. Invitations are bounded,
versioned copy/paste codes; each owner confirms trust in the other identity. New TUI/SSH pairings
grant full controller access to the agent, every conversation it runs now or later, in both
directions: a grant names a principal, its permissions and, for an agent principal, a destination,
and always covers the whole agent. Trust does not grant remote administration,
discovery scopes, or agent-subject authority. Saved pairings survive service restarts; connection badges derive from
live streams, and stopping waits for the admin connection to close. Open panels refresh bounded
reads once per second, preserve selection by identity, and cancel work on close. The conversation
picker reads bounded pages of the agent's open conversations and reconnects after daemon
restarts without replaying any commands. A previously deliberate Stop remains effective until
explicit activation.
Networking remains explicitly enabled, and its focused remote conversation view requires no local model credentials.
Restricted launching remains excluded; mobile apps and hosted deployments follow P11 and
[deployments.md](deployments.md). The optional
WebSocket transport accepts outbound browser clients without a local Mitosis service.

The owner-requested SSH pairing shortcut lives entirely in `cmd/orb`. It invokes the host's
existing OpenSSH client with strict host-key verification and noninteractive authentication.
Setup checks PATH and the user's install directory, reuses a compatible Orb, or downloads the
server's release through the existing checksum-verifying updater. It streams the verified binary
over SSH, validates Mitosis support in a temporary executable, then atomically installs it in
`~/.local/bin` without elevation or shell edits. An incompatible published release leaves the
existing binary intact. It then starts Orb and approves a one-use invitation through the owner's
SSH session. Invitations never enter command-line arguments. SSH ends after setup; conversation
traffic uses the same pinned Mitosis transport and two directional grants.
No SSH service, helper binary, key copying, or additional Go dependency is shipped.

| Layer | Responsibility |
|---|---|
| `mitosis` | Versioned calls, receipts, observations, non-owning attachment contracts; identity, pairing, directional grants, registration, routing, scoped contacts |
| `agent/mitosis` | Existing `AgentSessionRuntime` adaptation; operation ledger and bounded observations |
| `platforms/native/mitosis`, `platforms/native/tailcat`, `platforms/websocket` | Explicit persistence, profile locks, IPC roles/credentials, network streams |
| `cmd/orb` and UI assemblies | Lifecycle, management, capability selection, remote conversation view |

Existing SDK constructors, interfaces, subscription semantics, and defaults remain unchanged.
Neither `ai`, `engine`, nor the `agent` root package imports Mitosis, Tailcat, or new UI
dependencies; `agent/mitosis` adapts runtimes to Mitosis. Closing an
attachment, view, or Mitosis service never disposes a runtime. Stores, credentials, transports,
and lifetimes are explicit; imports create no files or network activity. Multiple independent
Mitosis identities and runtimes can coexist in one process. Only interchangeable attachment and persistence
boundaries need interfaces. Native storage stays outside Pi-managed files and keeps mitosis
metadata, instance attachment credentials, and operation ledgers separately owned.

Native IPC separates local-owner administration from scoped instance attachment, checks OS peer
credentials, fences registrations with persistent generations, and refuses simultaneous writers.
Mitosis loss marks runtimes unavailable while their local work continues. Pairing pins Ed25519
PeerIDs and requires a recoverable one-use invitation claim plus local-owner approval of exact
grants. Plain discovery scopes grant no execution authority; current, unblocked members of the
owner-managed sync group (`mitosis/sync.go`) hold full controller authority (`FullGrant`: `agent.*`
and `host.launch`), derived live from membership with no minted grants, so removing or blocking a
member cuts its access, event waits and relayed streams immediately (while keeping explicit
pairwise grants on other machines intact for direct pairings and 0.25/0.26 interop). Agent calls
require source and destination grants, derive the agent subject from attachment credentials, and
never transparently forward execution through a third peer. A peer that cannot directly dial a
group member's locator (such as a browser tab) may open a single-hop raw byte tunnel
(`stream.open`/`write`/`read`/`close`) through a connected group member and run its own pinned
TLS 1.3 handshake (`orb-mitosis/1`) directly with the target, so the target authenticates the
caller's PeerID and authorizes it itself while the relay carries only ciphertext. A call addressed to a conversation goes
to the runtime holding it; one no runtime holds is launched where the host launches Orbs
(`host.launch`, native), and a call with no conversation goes to the agent's default one: native,
its stored conversation written in last, resumed, or a new one in `~` when it has none; a Worker
object or browser tab, its one running runtime. A session change answers with the conversation
the runtime holds after it, the address that follows.

The transport is pinned TLS 1.3 with ALPN `orb-mitosis/1` over Tailcat streams, without TLS
resumption or Tailcat shell/file/proxy/exit-node services. Persist transport keys and PSKs.
JSON-RPC frames use four-byte big-endian lengths, at most 1 MiB each, depth 64, 64 in-flight
requests, pages of at most 128 items, and 4 MiB queued output. Reject duplicate keys, invalid
UTF-8, malformed IDs, unknown behavioral arguments, and noncanonical decimal counters.
Signed contact payloads use JCS and are bounded at 16 KiB; reconciliation preserves conflicting
revision diagnostics and durable withdrawal floors within explicit scopes.

`orb.instance/1` maps inspection, prompt, steer, follow-up, cancel, session list/new/switch/fork,
`@` completion, and images. Events and snapshots carry each image as a `ref` in place of its
bytes, so neither outgrows a frame; a client fetches it at the size it shows. Long tool output
and arguments keep their ends; a message update carries its message once, and a replay leaves
out the updates a later event in it replaces. Snapshots window the newest 8 MiB of messages.
Session IDs resolve inside the adapter. Local, extension, and remote work share transition
ordering and execution identity; control locks never span model streams or interactive approvals.
Durably record acceptance before acknowledgment or dispatch. Retain compact deduplication
records within the ledger quota, evicting the oldest terminal receipts first when full while
keeping accepted and running records intact; quota exhaustion with only in-flight records refuses
new acceptance. Identical
retries retrieve authorized receipts before stale-generation checks; conflicting payloads fail.
Recheck authorization and target preconditions at dispatch, never retarget, and reconcile crash
ambiguity as `outcome_unknown` rather than replaying effects. Accepted work belongs to the runtime.
Remote prompts cannot invoke mitosis administration slash commands.

Snapshot state and its continuation cursor are established atomically. Paginated transcript
snapshots have stable identities and explicit expiry. Replay and subscriptions are bounded;
slow consumers receive a resnapshot signal and cannot stall runtimes or other instances.
Use bounded callbacks, never the existing lossless `SubscribeChan` adapter. No transcript replica,
hidden command queue, compression, arbitrary file transfer, or general plugin framework.

Explicit enable starts a background `orb mitosis run` process that survives TUI exit. Enabled
launches restore it if needed; deliberate Stop persists until Start or re-enable. No login service
or implicit SDK startup. Begin with a personal profile/group, with all state profile-scoped.
Mitosis protocol tests are Orb-owned checks, separate from Pi conformance families.

### Profile sync

A profile has at most one sync group (`mitosis/sync.go`): a discovery scope whose ID derives from
its founder's PeerID, with a set of owners among its members. Membership is explicit and the
owners': `sync add|remove|promote|demote` changes it on any owner (add takes paired devices only:
a saved peer or one holding a grant), `sync join <peer>` follows the group of a paired member
(the `sync.group` peer method gives its ID and owners), and a device leaves by removing itself;
nothing rebuilds it from paired peers, so a removed device stays out. A change is a new version
`{version, owners, members}` in the owner's record (`extensions.group`). A device takes, every
round, the newest valid version its owners published: one is valid when its publisher owns the
version it replaces, the highest wins, and of two of one version the smaller SHA-256 digest; an
owner whose change lost makes it once more on top. A device the version leaves out leaves the
group, and one with no owner is refused. Members take owners' records, and those of the owners
before, from anyone. Each device's signed record in the group scope carries pointers to its
vaults, one per data class (`extensions.vaults`, class to `orb.mitosis-vault/3`: SHA-256 digest,
and size). A vault is fetched by digest with the `vault.get` peer method, in 512 KiB chunks, over
any channel already open in either direction, its publisher first, then any other peer: a holder
serves it only to a recipient that is a current, unblocked member of its group, and the fetcher
checks it against the signed digest before opening it. A device holds in memory its own vaults
and the owners' it opened, so any member relays them while the owners are off;
a restart reseals. A vault is the recipient count, one envelope per recipient (its Ed25519 key,
an ephemeral X25519 key, the vault key sealed under ephemeral X25519, SHA-256 key derivation and
AES-256-GCM), then the class's entries sealed once with AES-256-GCM under a fresh 256-bit key, all
stdlib. A class is resealed only when its entries or recipients change, so a refreshed token
resends no memory, and an owner fetches a member's hand-in, or another owner's set, of a class
only when its digest changes. A device's vaults together hold at most 64 MiB: every member holds them whole, a browser
tab included. A peer's X25519 key is the Montgomery form
of its Ed25519 identity (RFC 7748 §4.1), so sealing needs only a PeerID. Recipients are checked
at seal time: an owner seals to every current, unblocked member; a member seals to the owners
alone. Only owners' vaults reach the group, and vaults are opened only from current, unblocked
members.

A round runs on every reconciliation of a native device or browser tab (every 15 s and on each
change), on every record change of a Worker object, and on `orb mitosis sync` (the `sync` admin
method on every host with a Mitosis). The core is format-blind: a host registers each data class
with `SetClass(name, Class)`, a
`Shareable`/`MergeShared` pair over its own store. `credentials` is `ai/auth`'s Store over
auth.json; `accounts` is `ai/auth/accounts`'s Store over accounts.json (named extra accounts and
default-account display names, never local CLI config directories such as `claudeConfigDir`, auto-activating
a newly synced provider when auth.json has none); `memory` is `plugins/memory`'s `Shared` over the memory plugin's `Store`, bounded sync merged by
key (native SQLite `memory_records`, else the agent directory's journal; a Worker object's or tab's
`filestore.Journal` document); `mcp` and `mcp-auth` are `plugins/mcp`'s `SharedServers` and
`SharedLogins` over the agent directory's mcp.json and mcp-auth.json files, which the MCP plugin
reads, on native devices only: the plugin's MCP client would take a fifth of a Worker's 10 MiB
compressed budget, so a Worker object or tab registers them once it runs MCP. A round reads before
it publishes. An owner's vault of a class
holds its entries with each one's version, `{v, by, d}` (a Lamport counter, the owner that set
it, and the value's digest, empty once deleted), and the hand-in it folded in per member; a
member's holds only its hand-in. A device merges every owner's vault it opens entry by entry,
the higher `(v, by)` winning, so all converge whatever order vaults arrive in and an absence
deletes nothing. A member takes the merged set over its own and hands the owners only what it
lacks or holds otherwise; an owner takes what is newer than what it holds, folds in members'
hand-ins (none another owner already folded in), keeping its own, versions anew what it holds
otherwise than its versions say, and seals the result unless another owner's vault already says
it to everyone. A member leaves a class as it was while it cannot open an owner's vault of it,
so a large memory vault still on its way holds back no credential. Between two OAuth logins the one that
expires later wins, so a token refreshed on any device replaces the copies its refresh made
stale. An entry removed on an owner is removed everywhere; one removed on a member comes back
from the group's set. Only API keys and OAuth logins are shared, never one whose key is a command
(`!…`, which would run on every device), invalid entries are ignored, auth.json keeps pi's format
and is written only when an entry changes, and a vault is republished only when what it seals
does. A running session offers a provider as soon as its credential arrives. Mitosis syncs bounded
memory records rather than full session transcripts. A
removed or blocked device keeps what it already received, its OAuth refresh tokens included
(rotate those upstream), and can fetch nothing sealed after; removal only stops sharing, so a
device that must also lose its channels and grants is blocked. A
device that boots unattended holds the key to its own vault, and every Mitosis profile of a
machine shares its agent directory's auth.json and memory, so a low-trust host belongs in a group
of its own, with an agent directory of its own holding capped credentials.

A browser tab is a full peer (`platforms/browser/web/peer.js`): it runs the Worker runtime
(`cmd/orb-worker`, built as `peer.wasm`) over IndexedDB, with its identity, credentials and memory
in the same Store a Worker object keeps, dials its paired peers' `ws://` or `wss://` locators
itself (`platforms/worker/peer` `Dial`, which runs `mitosis.Peers` with a WebSocket dialer), and
reaches other sync-group members end to end through a connected member's `stream.*` single-hop
tunnel (running TLS 1.3 directly against each target). It joins an
invitation, trusts the device it joined, follows its sync group and reconnects on reload like a
native device, though no one dials it; a Worker object only accepts streams. The browser debug
page uses it to make a tab one of the user's devices ("Wasm host and browser page").

### Native v1 method schemas

Every request is one JSON-RPC 2.0 object with a string ID; batches and notifications are
unsupported. `mitosis.hello` exchanges `peer_id`, `mitosis_boot_id`, `protocol`, `max_frame`,
and `max_page` before application methods. Frame limits are the smaller advertised limit
(minimum 1 KiB); oversized results fail explicitly, and pages respect the smaller item limit.
Counters use canonical unsigned decimal strings; operation, instance, scope, and boot
IDs use 16 random bytes encoded as unpadded base64url. Session/entry IDs remain Orb session IDs.

| Method | Parameters and result |
|---|---|
| `mitosis.ping` | `{}` → optional `name`, what the agent is called, for a peer granted anything there |
| `pair.claim` | `invitation_id`, secret `token`, optional claimant `locator` → recoverable invitation status |
| `pair.status` | `invitation_id` → status for its authenticated claimant |
| `agent.describe` | optional `cursor` → optional `name` and the open conversations under `agent.list` as `items` of `{session_id, title, cwd, state}` (`idle`, `running`, `asking`), optional continuation `cursor` |
| `conversation.describe` | `session_id`, optional `catalog` → the holding runtime's generation, session/revision/execution target, optional name/workspace/input request and provider plan limits (`usage`), permitted methods, and models and commands with their `catalog` digest, left out when the request's matches |
| `agent.call` | optional `session_id` (absent: the default conversation), `method`, `args`, optional `expected` and `operation_id` (filled from the holding runtime when absent) → inspection/list result or durable receipt, with the `session_id` the runtime holds after the call |
| `operations.get` | `session_id`, `operation_id` → caller-scoped receipt |
| `events.subscribe` | optional `session_id` (absent means catalog); either replay `cursor`, optional `snapshot_id` and page `offset`, or `past` → replay events; or frozen transcript page plus cursor, partial message and `past`, how many messages a compaction left out before the first; or the page of those ending before index `past` |
| `events.unsubscribe` | `session_id`, `snapshot_id` → release retained snapshot |
| `peers.list` | `scope_id`, `have` (the caller's revision by record peer), optional `cursor` → the scoped signed records newer than `have`, and `behind`, the record peers the caller holds newer or alone |
| `peers.publish` | bounded `records` array → validated, durably merged revisions |
| `stream.open`, `stream.write`, `stream.read`, `stream.close` | single-hop raw byte tunnel between two current, unblocked sync-group members (target locator resolved via `PeerLocator`, bounded at 16 per peer / 32 total, 2 min idle); endpoints run pinned TLS 1.3 end to end inside the tunnel |

`expected` contains `registration_generation` and `session_revision`. Prompt arguments are
`{text}`; steer/follow-up are `{text, execution_id}`; cancel is `{execution_id}`; input replies
are `{execution_id, id, value}` and require `agent.input.reply`; session new
is `{}`, switch is `{session_id}`, fork is `{entry_id}`, and model selection is
`{provider, model, thinking?}`. Session list accepts an optional
`offset`; completion is `{query}` (the text after `@`) → `items` of `{text, label, detail}`, the
session's skills then the files fd finds, under `agent.prompt`; an image is `{ref, size}` →
`{data, mime_type}`, fitted within `size` pixels and half a frame, under `agent.inspect`.
Read-only inspection needs no operation ID. An optional `subject` on remote calls
is restricted to the agent subject and comes from the source mitosis's credential-bound
outbound route; administrative methods never appear in this routing table.

The CLI caches visited remote session summaries and visible message excerpts through
`platforms/native/sqlite`, separately from owned sessions. Cache keys include the profile, pinned peer,
namespace and SessionID; legacy services use an instance-scoped namespace. Limits are eight
completed user/assistant messages, 4 KiB per message / 32 KiB encoded per preview, seven days,
128 sessions per peer and 1,024 per profile. Offline previews are explicitly stale and read-only;
reopening revalidates the destination, and revocation fences delayed refreshes and purges content.
Reasoning, tool payloads and attachments never enter this cache.

Receipts retain the operation ID, target, expected revision/generation, method, acceptance time,
canonical payload digest, status, and bounded result/error. When a write would exceed the ledger
quota, the oldest terminal receipts are evicted first; accepted and running receipts (and the
operation being recorded) are never evicted. A failed storage barrier makes the writer unavailable until reopened; unfinished
receipts recover as `outcome_unknown`. Mitosis profiles and ledgers each cap storage at 1 MiB.
Snapshot retention is four snapshots per attachment for one minute, over a transcript mirror of
the newest 8 MiB/16,384 messages; a message larger than a page keeps the ends of its texts.
Replay retains 2,048 events within 4 MiB. `cursor_expired` explicitly requests resnapshotting. Catalog/contact
cursors bind the complete ordered content digest and expire if that content changes. Catalog
observers return an empty replay while unchanged and explicitly request a fresh snapshot after
a catalog or visibility change; the mitosis retains no per-client catalog history.

The native adapter serves separate `admin.sock` and `attach.sock` endpoints with same-UID checks.
Its stores use an exclusive file lock, private permissions, atomic replacement, file fsync,
and directory fsync. `ORB_MITOSIS_HOME` explicitly overrides the profile root for isolated hosts.
Transport metadata contains the pinned server key, PSK, relay region, and per-peer client keys.
No remote-supplied relay map or embedded relay definition is accepted; the transport keeps the
map it fetched for an hour, then revalidates it, and uses it while the map server is unreachable.
A Tailcat client is a whole WireGuard engine, so one lives only while it carries a stream, and two
peers that dial each other keep the channel the lower PeerID dialled. A quiet channel is pinged
every 4 s by whichever end heard nothing in that time. A pairing device holds one of eight
stranger places only until it is approved. Every change triggers reconciliation, with a
15-second sweep. A device reconciles a scope with the members a power of two ahead of it on the
ring of members by PeerID and any member it has a channel to, so a change crosses n members in
about log2(n) hops over about log2(n) dialled channels a device, owners included. A member
dials its group's owners only while it has something to hand them, since a vault is fetched over
a channel that exists. `peers.list` carries the caller's revisions and returns only what it lacks;
a link whose records and channel are unchanged since its last exchange waits five minutes, and
one that failed a minute. A device hangs up, after a minute without a call, the channels it
dialled to group members off its ring and to scope members it never paired with, and a paired
peer outside its ring whose channel from here died after a minute or more is dialled again at once.
Signed recovery locators must authenticate the already-pinned PeerID. Native direct and
forced-relay tests are separate from the hermetic gate.

### App view (`orb app`)

Every Orb app renders one view and holds no logic of its own. `mitosis/view`, in the portable
core, follows the conversations open on Mitosis (this machine's and its peers', with the owner
calls above), folds their events into rows, keeps machines, threads and tabs, and runs what the
app asks; the host injects the owner API, this machine's CLI (storage), tab persistence and
the latest release. A machine's providers, accounts and plugins are its Mitosis's `host.*` calls,
this machine's included, so every app manages any machine it may start Orb on. `orb app [--name "this phone"]` serves it as JSON lines:

- in, intents `{"do": …}`, with an `id` when a reply is expected;
- out, `state` (tabs with their strip, model catalog and pending ask, pairing, sign-in, summary)
  and `home` (machines by name, each peer with a hue of its own so every app colours it alike,
  their running Orbs and folders, Home's entries), each sent only when it changed; `rows` for a followed tab, `{tab, at, rows}` replacing its rows from `at`; `reply`;
  and `alert` for a turn ending or a question arriving out of the app's sight.

Rows are what the app draws: `you`, `md` (one markdown block, parsed once in Go, so a streamed
token resends one paragraph), `run` (thoughts and tool calls folded with their summary; inputs,
outputs and thoughts in full come with `detail`) and `note`. Images are references fetched at
the size shown. The app reports the tabs on screen and how many it can keep following off
screen; the view paces the rest. Transports differ per platform (a pipe to the bundled `orb` on
Android and the desktop; in-process for iOS and wasm later); the protocol does not.


## 6. Conformance architecture

Fixture families (each = extraction script in `conformance/extract/`, goldens in
`conformance/fixtures/<family>/`, runner in `conformance/runner/`):

| ID | Family | Proves |
|---|---|---|
| F1 | message serialization | unified types marshal byte-identically |
| F2 | provider request shaping | (context, options) → provider payload per API shape |
| F3 | agent-loop event traces | scripted faux-provider runs → identical AgentEvent JSONL |
| F4 | edit fuzzy matching | upstream edit/edit-diff cases pass verbatim |
| F5 | truncation | 50KB/2000-line head/tail rules |
| F6 | session format | v1/v2/v3 parse, migrate, write; cross-read both directions; tree/fork/list/export goldens |
| F7 | RPC transcripts | request/response conversations against the real binary |
| F8 | slash/template expansion | arg expansion + resolution order |
| F9 | system-prompt assembly | context files, SYSTEM/APPEND_SYSTEM, skills disclosure |
| F10 | compaction | summarization boundaries, firstKeptEntryId, token accounting |
| F11 | extension behavior | Go-native extension runner and product-wiring effects |
| F12 | TUI render goldens | Component.Render(width) line snapshots |
| F13 | dynamic-workflows ecosystem replay | `@quintinshaw/pi-dynamic-workflows@3.5.1` behavior goldens from real pinned pi, replayed through the extension host + orb-extension-sdk bridges |

Extraction runs Node/vitest **inside `.upstream/`** (dev-only), emitting JSON the Go tests consume.
Where upstream lacks a directly extractable test, the extractor drives upstream's own faux provider
(`packages/ai/src/providers/faux`) or public APIs to synthesize goldens. LLM-dependent behavior
(compaction summaries) is fixture-tested at the boundary (prompts + structure), not on model output.

**Black-box:** upstream RPC/CLI tests run unmodified against `orb --mode rpc` via a thin adapter
that swaps the spawned binary and maps upstream directory/environment inputs onto Orb’s
independent names. Directory fixtures adapt only complete `.pi` path components to `.orb`;
upstream goldens remain untouched. Host behavior is covered by real Node/Bun end-to-end tests and the
locked 44-package harness under `conformance/extensions/` (run by hand, last against pi 0.81.1,
not the pinned release); F11 remains the extracted Go-native
runner and wiring surface.

## 7. Upstream pin

`UPSTREAM.lock` records `{repo, commit, version}` of a released pi version. Moving it: point the
lock at the release tag's commit, `make fixtures` and `make sdk-surface`, then `make check`; red
conformance is the work list. Only kernel paths carry port obligation (P5); other upstream
changes are cherry-picked on merit.

## 8. Dependency policy

Rule: every direct dependency appears in this table with a justification; adding one without
updating the table fails review. Stdlib first; a few hundred lines of internal code beats a new
dependency; a well-maintained official SDK beats reinventing a provider.

| Dependency | Where | Why |
|---|---|---|
| klauspost/compress | ai/api | zstd request compression required by the OpenAI Codex Responses wire |
| aws-sdk-go-v2/config | ai/api/bedrock (native hosts) | AWS shared config and credential chain for Bedrock (D10) |
| modelcontextprotocol/go-sdk | mcp, mcp/serve | official MCP SDK v1.6+ |
| yuin/goldmark | tui, chat, mitosis/view | CommonMark parsing (render stays ours) |
| alecthomas/chroma/v2 | tui | syntax highlighting (upstream: highlight.js) |
| rivo/uniseg | tui | grapheme/East-Asian width |
| golang.org/x/{term,sys,image,text} | cli, tui, tools | terminal detection/raw mode, signals, image decode/resize, encoding |
| golang.org/x/crypto/x509roots/fallback | cmd/orb (Linux) | Mozilla roots when the host has no CA bundle (minimal containers), matching Node's compiled-in store under pi; the system bundle keeps precedence |
| bmatcuk/doublestar/v4 | tools, skills | `**` globbing (upstream: glob/minimatch) |
| gopkg.in/yaml.v3 | skills, config | frontmatter + YAML settings surfaces |
| aymanbagabas/go-udiff | tools | unified diff for edit rendering (upstream: `diff`) |
| tailscale/tailcat v0.7.0 | CLI transport assembly | Stream-only WireGuard/NAT traversal and DERP; tested below the existing size/startup budgets with upstream omission tags; no SDK dependency |
| coder/websocket v1.8.15 | optional Mitosis WebSocket transport, `chat/discord` gateway | Reuses the installed dependency for native and browser streams; Mitosis retains pinned TLS authentication inside the stream |
| tailscale.com | `platforms/native/tailcat` | the node-key and DERP-region types tailcat's API takes; already in the build through tailcat |
| creack/pty | `platforms/native/mitosis/daemon` | the pseudo-terminal behind a terminal opened on a paired machine |
| dlclark/regexp2/v2 | `internal/chromalexers` | the regexp engine chroma's lexers are written for; already in the build through chroma |
| gofrs/flock | memory, native mitosis storage | file locking for the JSONL memory store (session/config use internal/filelock) |
| @anthropic-ai/claude-agent-sdk ^0.3.354 | optional `plugins/claudesessions` Node host | Official native session, permission and cancellation API; installed automatically on first Claude session, outside Go module and release binary |
| egoist/mygo v0.7.4 | `platforms/desktop` (its own module) | native UI, windows and packaging for the desktop app in pure Go (purego, no cgo); its terminal plugin loads libghostty-vt, pinned and bundled by `mygo build`. Never imported by Orb's module |
| modernc.org/sqlite v1.59.0 | native CLI / opt-in SDK `platforms/native/sqlite` adapter | CGo-free SQLite 3.53.4; WAL/FULL durability, transactional documents, indexed session journals and FTS5 catalogs, memory, chat spool and bounded foreign previews; CLI explicitly owns the database lifetime |

Rejected on measurement: `invopop/jsonschema` (`internal/jsonschema` emits TypeBox-style inline
schemas directly; the probe added five packages and 640 KiB), `google.golang.org/genai` (+8.5 MB
and +35 modules; Gemini and Vertex use stdlib REST/SSE with pure-Go ADC), and the `openai-go/v3`
and Anthropic clients (20.7 MB of the Worker bundle to post bodies Orb builds itself; one stdlib
client serves OpenAI-compatible, Azure and Anthropic requests). Explicitly rejected: TUI
frameworks (D15), langchaingo/fantasy-style unified LLM libs (D10), and cgo bindings of any kind
(P2), including v8go/quickjs and native SQLite.

## 9. Build, size, release

- `CGO_ENABLED=0` for every P2 target. Releases ship `{linux,darwin} × {amd64,arm64}` through
  goreleaser (static binaries + checksums; install via curl script + Homebrew tap); Windows joins
  releases once its CI job has run green. `make portability` (in `make check`) builds and vets
  linux/darwin/windows × amd64/arm64, linux/386, linux/arm and android/arm64, type-checks
  ios/arm64 on macOS hosts (its cgo runtime needs the iOS SDK), vets every package that does not
  link a native-only package on `js/wasm` and `wasip1/wasm`, holds the browser bundle under 8 MB
  gzip, and runs the `ai`, `engine` and portable `internal` suites under Node and wazero. `internal/layering` counts direct platform
  access in the P10 core against `testdata/core_ratchet.txt`, which only shrinks. Development race-test
  binaries may enable CGo only for the Go race runtime (D7). Version checks use GitHub releases.
- Budgets: cold start < 50 ms; release binary ≤ 55 MB decimal; `go vet` + golangci-lint clean;
  race detector on in CI tests. JavaScript startup belongs to the optional external host, while
  > 10% orb binary-size growth still triggers investigation.

## 10. Risks & mitigations

| Risk | Mitigation |
|---|---|
| Node/Bun version or module-resolution drift | minimum runtime probe, protocol handshake, real-host end-to-end tests, and the locked ecosystem matrix |
| Extension API breadth (2,943-line spec) | Go-native API proves semantics; protocol/API inventory and host end-to-end tests cover callbacks and snapshots |
| TUI fidelity drift | Orb-owned F12/WP450 render snapshots guarded by Go comparison tests |
| Provider SDK churn (openai v1→v3 history) | SDK usage confined to `ai/api/*` adapter files; unified types are ours; F2 pins request shapes |
| Upstream velocity (multi-release weeks) | pin released versions only; only kernel paths carry port obligation (P5) |
| Event/serialization drift breaking conformance | F1/F3/F6/F7 fixtures regenerate on every pin bump; wire-format struct tags reviewed against goldens |
| Parallel tool execution races | file-mutation queue per realpath (upstream semantics); race detector in CI |
| Host lifecycle and request races | generation-scoped correlation, bounded restart/backoff, typed UI cancellation, and race tests |

The optional `plugins/questions` module owns the question schema, validation, native tool
and shared TUI panel. Runtime input carries only bounded opaque presentation data and an optional
reply validator. Claude maps native questions inside `plugins/claudesessions`; the CLI renders the shared
panel for remote views, while Mitosis remains unaware of Claude and question schemas. Native Claude
tool permissions adapt through the existing extension `BeforeToolCall` hook, keeping policy in the
Permissions plugin and execution in the native SDK.
