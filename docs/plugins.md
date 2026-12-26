# Plugins, permissions, and MCP — configuration reference

Settings use the `settings.json` schema. Native global settings live in SQLite; trusted project
overrides remain in `.orb/settings.json` (merged one level deep, project wins). File-backed SDK
and explicit Pi-file compatibility keep global settings at `~/.orb/agent/settings.json`.

Three surfaces expose the same configuration:

- **In the app**: `/plugins`, `/permissions`, and `/mcp` open configuration
  windows; `/model` picks models with context, cost, and capability columns.
  The `/plugins` window is the hub: type to filter, toggle plugins and
  external sub-agent CLIs (known CLIs found on PATH appear ready to enable),
  and install packages without leaving the session.
- **From the shell**: `orb plugins …` and `orb mcp …` work without a session.
- **By hand**: export native global settings with `orb storage config export settings.json file.json`,
  edit that file, then apply it with `orb storage config import settings.json file.json`. Project
  settings remain directly editable. Invalid plugin values fail closed at startup with the key named.

## Plugins

Bundled plugins are **off by default** (`orb plugins list` shows the available modules).
A plugin's value is either a boolean or an object holding its settings:

```json
{
  "plugins": {
    "tasks": true,
    "subagents": { "enabled": true, "external": { "claude": "claude -p --output-format text" } }
  }
}
```

`orb plugins enable <name>` / `disable <name>` toggle the gate and preserve any
object settings; `orb plugins set <name> <key> <json>` writes one setting and leaves the gate as it
was. Settings that take one of a few values (`permissions.mode`) are checked
against them, and the whole object is checked as the plugin reads it before anything is saved.
`orb plugins list --json` prints what `/plugins` lists (Mitosis and provider usage have pages of
their own), one object per plugin with its gate and those choices, which the apps draw. `orb plugins list --all` prints the full resolved composition
(compiled extensions, plugins, MCP row, discovered JS extensions) with the
settings layer that decided each state — through the same code path the real
boot uses.

### Where plugins run

An Orb reads its plugins when it starts; `/plugins` reloads the session it runs in.

- **Terminal, Mac and Android:** every Orb is the `orb` CLI, so every bundled plugin is there.
  The phone's own Orb leaves out those that read a computer's Claude Code or Codex.
- **Apps:** Settings › Plugins shows the plugins of any paired machine the app may start Orb on,
  through that machine's Mitosis (`host.plugins`, `host.plugins.set`), and opens on the machine of
  the conversation in front. The Orbs that Mitosis started for the app reopen with a change at
  their next message: at once between turns, after the running one otherwise. A conversation there shows
  what its plugins show beside it in a terminal: widget lines (the task list), statuses, and the
  last notice until the next turn; widgets drawn only for a terminal (activity) stay there.
- **Worker:** an object, or a browser tab running the Worker runtime as a Mitosis peer, runs
  `titles`, `tasks`, `questions`, `memory` (a journal in its Store) and `wake` (on by default,
  backed by Durable Object alarms on Cloudflare or a timer over IndexedDB in a browser tab) from
  its own settings, its questions answered by whatever app or peer drives it; the others need
  processes or files of their own.
- **SDK:** an embedder picks factories from `assembly.Catalog`, or registers its own (`wake` stays
  off by default unless the embedder supplies `CatalogOptions.Wake` and advances it).

Bundled plugins are named `builtin:<name>` in errors and diagnostics, and
`-e builtin:<name>` loads one for a single run, even with `--no-extensions`.
The MCP plugin steps aside, with a startup warning, when another extension
registers one of its tool, command, or flag names (its own `/mcp`, say).

### subagents

```json
"subagents": {
  "enabled": true,
  "external": {
    "claude": "claude -p --output-format text",
    "codex": "codex exec --skip-git-repo-check -"
  },
  "models": ["openai-codex/gpt-6-luna", "openai-codex/gpt-6-sol"]
}
```

A child runs on the parent's model. `models` lists others, as `provider/id`, that the parent
may give a child: the tool then has an optional `model` field limited to that list, for one
call or each parallel task. Without `models` the field does not exist.

Built-in children inherit the parent's current thinking level. Selecting an offered model uses
its configured level if set. Optional `thinking` on the call overrides either default, and
`thinking` on an individual parallel task takes precedence over the call. The child's model
limits the effective level, so `off` becomes `low` on a model whose lowest effort is `low`.
External CLIs keep their own settings.

Each `external` value is either the command string or
`{"command": "…", "enabled": false}` — the object form switches a CLI off
without losing its configuration (the `/plugins` window toggles between the
two). The subagent tool gains the enabled names as child roles next to the
built-in `scout` / `worker` / `reviewer`, in single or parallel mode (up to 32
children, 4 concurrent). An external CLI receives the task text on stdin, must
answer on stdout, runs in the session's working directory under the operator's
environment, and is bounded: 10-minute timeout, 1 MiB output caps, whole
process group killed on cancellation. The model can only ever pick a
configured name — never supply a command.

### mitosis

Managed from `/mitosis` (not duplicated in `/plugins`). Turning Mitosis on shares this Orb's
conversations with paired devices and gives the agent an `agents` tool for its owner's agents,
this machine's and those of connected devices: `list` gives each agent's id and name and the
conversations open in it, each with its id, folder, title and state (idle, working, waiting for an
answer); `read` shows a conversation's latest messages (tool output left out), and `send` gives it a
message, queued after its current turn while it works, opening with a line that names the sender
(its agent, conversation, title and machine) so the recipient can answer. An agent is named by its
device name, id, or an unambiguous start of it; without a conversation, `read` and `send` go to the
agent's default one, its latest. The agent acts with your reach, as the apps do. The tool exists
for the model only while Mitosis is on and another conversation is reachable, so it costs nothing
otherwise.

### jobs

Background commands for Orb's own models, as Claude Code runs them. `bash` gains
`run_in_background`: the call returns a job ID and its log file at once, and a message reports
the job's end (exit code, duration, last lines), starting a turn if the model is idle.
`monitor` does the same and also reports each line the command prints, at most once a second.
`stop_job` ends a job's whole process group (TERM, then KILL after two seconds); every job
ends with the session, and its log, in a temporary directory, with it. Jobs run
through the same bash as foreground commands, so the sandbox, shell, command prefix and
`permissions` rules for `bash` apply unchanged. At most 8 run at once. Claude models keep
Claude Code's own background tasks and `Monitor`.

### wake

The agent wakes itself later. `schedule_wake` takes a prompt and one of `at` (RFC 3339, or a
local time with `timezone`), `delay` (`30m`) or `cron` (5 fields, at most every 5 minutes); the
prompt comes back as a message in the conversation that scheduled it and starts a turn.
`list_wakes` and `cancel_wake` manage this conversation's wakes, 50 at most per conversation. A
host calls `Advance`, which delivers what is due and returns the next due time, so the plugin runs
no goroutine or timer. Wakes live in a `wake.Store`, one record each (`Put`, `List`, `Due`, `Next`),
and `Claim` takes a wake only if its due time is unchanged, so a wake is delivered, and a held call
runs, at most once, across replicas too: a table indexed by due time or a Redis sorted set
implements it directly, and `wake.InDocument` keeps them in one JSON file. `orb chat` advances it
for team agents, where it is on, in the agent's `wake.json`. An SDK host builds
`wake.New(store, clock, deliver)` and calls `Advance` when it likes: a plain `engine.Agent` takes
`Tools(conversation, cwd)` (see the package example), and an Orb session takes `Extension()`, set
as `permissions.Policy.Defer` for held asks. With it on, an ask no UI can answer is held instead of denied: the user's next
message approves it (yes, oui, ok) and the plugin runs the call, or denies it, and after 30
minutes without an answer the call does not run. Plain `orb` does not advance it yet, so enabling it
there reports that it needs a host.

### activity

Enable with `orb plugins enable activity` (or `/plugins`). One line above the TUI input
summarizes live agents and background processes. Click the line to expand/collapse statuses;
`/activity` is the keyboard alternative. Scroll the expanded list or use `/activity next`
and `/activity prev`; `/activity close` folds it without affecting execution. At most six
rows show at once, fewer on short terminals. Recent completions clear on the next prompt.

Native Claude tasks, Orb subagents, configured external CLIs (including Claude and Codex),
and background bash jobs feed the same session-local state and renderer. A parent's
answer or tool-launch result never completes a child; lost native outcomes show as unknown.
The bar observes work only: it grants no permissions and never cancels a session or task.

SDK consumers can use the headless `plugins/activity.Store` with normalized `Record` observations
on the extension bus's `orb:activity` channel. Publishers bind IDs and updates to their originating
session; each registry attachment has its own store. No new agent events or session records are
persisted, and the observation path adds no model turns or context.

### permissions

```json
"permissions": {
  "enabled": true,
  "preset": "workspace-write",
  "mode": "enforce",
  "rules": [ { "tool": "bash", "command": "git push*", "action": "ask" } ]
}
```

- `preset`: `workspace-write` (sandbox `workspace-write`, default mode `auto`) or
  `danger-full-access` (no sandbox + mode `log`). Explicit keys override the
  preset.
- `sandbox`: `read-only` | `workspace-write` | `danger-full-access` — native bash, edit and write
  filesystem containment (`os.Root` for file tools; Linux Landlock or macOS
  `sandbox-exec` for bash). Both restrictive modes keep the temp directory writable;
  bash also keeps `/dev` writable so
  `2>/dev/null` and `mktemp` keep working; `workspace-write` adds the session
  working directory. Enforcement is fail-closed: without Landlock or
  `sandbox-exec` the command refuses to run (exit 126) with the remedy named.
  Coverage is partial by nature (Landlock does not mediate chmod/chown-style
  metadata mutations).
- `mode`: `auto` (default), `enforce` (manual prompts), or `log` (audit only). Auto
  resolves asks without a model or prompt while preserving explicit denials, guards, cancellation
  and containment. Existing explicit modes remain unchanged. Guard denials and authorizer
  failures hold even in log mode; audit-only decisions never approve external tools.
- `rules`: last match wins; `tool` / `command` / `path` globs, `action` is
  `allow` | `deny` | `ask`. Paths support recursive `**`; an allow must cover all
  canonical targets. Bash rules match command text, not the effects of an invoked program.
  Compound/expanding syntax under scoped rules asks unless explicitly allowed as a whole tool
  or exact command. Auto mode denies these unresolved asks. Use host containment for filesystem limits.
- `askFallback`: `allow` | `deny` (default) in manual mode when no UI can prompt. Cancellation,
  prompt errors and invalid replies always deny. Approval dialogs show the actual arguments
  and working directory; session approvals cannot cross tools or working directories.

Use `/permissions` to save the mode, or `--auto` to enable auto mode for one run without
persisting settings. `--auto` cannot be combined with `--no-extensions`. The example above
selects manual mode so the `ask` rule prompts before a push.

Any unknown or malformed key refuses startup with the key named; SDK embedders
get a deny-all policy instead.

Configured filesystem containment remains active with `--no-extensions` or a disabled
permissions plugin. Select `danger-full-access` explicitly to remove it. In-process and external
subagents inherit containment; external CLIs retain their own internal tool policy. SDK hosts
use `plugins/permissions/native.ToolOptions` explicitly for local tools; browser/VFS hosts
supply their own operations. Reads and network access are not restricted.

### memory

Unified cross-session timeline memory, enabled with `"plugins": { "memory": true }`. Every turn is
recorded in a portable 4-method KV `Store` (1-table SQLite `memory_records` on schema v7 natively,
or a JSONL journal for file/Worker hosts) and compacted in the background into a `b=4`
session-coherent summary tree by a zero-hardcoding auto-selected compactor with hard guardrails
(pausing on interactive 429s and falling back cleanly on failures). At session start, `memory`
freezes a bounded `USER PROFILE` and OptChat `<memory_view>` into the system prompt and exposes a
single `memory` tool with three actions (`search`, `zoom`, `profile`). Mitosis syncs bounded memory
records across the agent's sync group.

### persistent

```json
"persistent": {
  "enabled": true,
  "defaultMaxRounds": 50,
  "defaultMaxMinutes": 120,
  "defaultMaxTokens": 5000000,
  "maxConsecutiveErrors": 3,
  "verifyTimeoutSeconds": 180
}
```

Off by default. `/persistent start [--rounds N] [--minutes M] [--tokens T] [--verify "cmd"] <objective>`
works on the objective round after round: a round is a turn, and the next one opens when it ends,
until the model calls `persistent_finish`. The model can open a run itself (`persistent_start`), only
in answer to what the user typed, once per message, and within the defaults above.

- **Budgets** count active time and the conversation's tokens, those read from the provider's cache and
  those of its sub-agents aside. Time and tokens end even a round under way. `/persistent resume` gives a spent run the same budgets again.
- **Verification**, `--verify` or `/persistent verify <cmd>`, runs in the host's bash, sandbox
  included, when the model finishes; the run is done only if it exits 0, and its output goes to the
  next round otherwise. A command read from a session file runs only once the user confirmed it.
- **Pauses:** a spent budget, Escape, an answer cut at the model's output limit, as many failed
  rounds in a row as `maxConsecutiveErrors`, three rounds in a row without a tool call, and Orb
  closing. `/persistent stop` ends the round under way too; `/persistent pause` lets it end.

### tasks, websearch

Boolean gates. `tasks` adds the todo tool and live task widget; `websearch` adds web search and
readable page fetching.

## MCP servers

Servers live in `mcp.json`: `~/.orb/agent/mcp.json`, plus `.orb/mcp.json` in a
trusted project (its entries replace global ones of the same name). The shape is
the `mcpServers` object other MCP clients use:

```json
{
  "mcpServers": {
    "files":  { "command": "mcp-files", "args": ["--root", "."], "env": { "TOKEN": "${FILES_TOKEN}" } },
    "remote": { "url": "https://example.com/mcp", "exposure": "direct", "description": "Docs search" }
  }
}
```

Optional per server: `enabled: false`, `cwd`, `timeout` (seconds per request,
default 60), `exposure` (`codemode`, the default, and `deferred` load through
`tool_search`; `direct`; `hidden`), `toolExposure` per tool or `*` pattern, and
`description`, which the `mcp_servers` system prompt section shows. Exactly one
of `command` / `url`; `args`, `env`, and `cwd` are stdio-only. See
`plugins/mcp/README.md`.

From the shell (no session):

```
orb mcp list [--json]          # connects each server once and reports it
orb mcp add files --env TOKEN=x -- mcp-files --root .
orb mcp add remote --url https://example.com/mcp --bearer-token-env-var REMOTE_TOKEN
orb mcp remove <name> [-l]     # -l / --local edits the project's .orb/mcp.json
orb mcp login <name>           # OAuth sign-in through the browser
orb mcp logout <name>
```

HTTP servers without an `Authorization` header sign in with OAuth (`oauth.clientId`,
`clientName`, `callbackPort`, `authServerMetadataUrl`, …); `"auth": {"provider": "anthropic"}`
in the global file sends that provider's `orb login` token instead.

Servers connect in the background when a session starts. `/mcp` opens the
live status window (state, transport, target, tools, errors) with in-place
reconnection; `/mcp login|logout|reconnect [server]` work everywhere.

## Questions

Enable **Questions** in `/plugins` to expose `ask_user_question` to Orb's agent. It accepts one to
four questions with stable IDs, optional described choices, multiple selection and free text.
Questions temporarily replace the composer, keeping conversation history scrollable and restoring
the previous draft afterward. Click choices, question tabs and Continue/Submit directly; dragging
does not submit an answer. The shared panel shows descriptions below numbered options. Use arrows or number keys to choose,
Enter or Space to toggle multiple choices, and select **Type your own answer** for custom text.
Tab and Left/Right move between questions and the final review; Enter submits the review. A single
choice submits immediately. Escape leaves custom editing first, then dismisses without answering.
Answers remain normal tool results in the session transcript; there is no separate question store.
Headless hosts need an attached controller to answer. Claude uses this same panel for its native
`AskUserQuestion`, independently of whether the Orb tool is enabled. Mitosis views render the same
panel and send execution-bound replies; disconnecting never invents an answer.

## Claude Sessions

Enable **claude-sessions** in `/plugins` (or set `"plugins": {"claude-sessions": true}`) and pick a
Claude model in `/model`. Orb prepares the SDK automatically on first use. The executing host needs
Node ≥22.6, npm and the official Claude Code executable.

Claude is then a provider like the others. `/login` lists it as **Claude** with its accounts: the
Claude Code login you already have, and any account added with **+ Add account**, which runs the
official CLI's own sign-in (the first account opens the browser; a further one shows the link to
open where that account is signed in, then takes the code it shows). Each account is a Claude Code
configuration directory under `<agent-dir>/plugins/claude-sessions/accounts`; the CLI keeps its
credential and Orb never reads it. Everything but the sign-in (settings, skills, agents, hooks,
MCP servers) is shared with your own Claude configuration, and switching accounts, even in the
middle of a conversation, continues it. Accounts are named, switched, reconnected
and disconnected like any provider's, and each shows its plan limits (5-hour, 7-day, per model)
under **Usage and reset times** and in the account switcher, as Codex and OpenCode accounts do. Existing native API-key/cloud authentication is also
available.

Claude's models are listed in `/model` beside every other provider's, and one conversation moves
freely between them: Claude runs its turns through the SDK, Orb's own loop runs the others. Orb
holds the transcript. Claude's records are copied into the Orb conversation after each turn, and
whenever Claude must start again (another model answered, `/tree` moved, the account changed) Orb
brings the Claude Code session up to date: Claude's own records, and other models' turns as plain
messages, their tool calls and results as text. Other models read Claude's turns like any other.
An Orb conversation and its Claude Code session share one ID and one transcript file: `orb --resume
<claude-code-session-id>` (or `--session`) opens a Claude Code session as an Orb conversation that
Claude, or any model, continues, `claude --resume <id>` continues an Orb conversation in Claude
Code, and turns added there appear in Orb the next time it opens the conversation. Native terms, model entitlements and usage
limits apply; SDK cost metadata is not your subscription invoice.

For headless use, with the plugin enabled and the same automatic first-use setup: `orb --provider claude-sessions --model sonnet -p "your task"`.
The model picker uses the executing Claude CLI's `supportedModels()` catalog: native aliases,
resolved model names and supported effort levels. A Claude model opens at the thinking level last
chosen for it (kept as its
`modelThinkingLevels` entry, leaving `defaultThinkingLevel` to Orb's own providers). The existing model footer is retained, with a single compact Claude quota status. Discovery starts no model turn and writes no Claude transcript.

`/tree`, withdrawn prompts and branch summaries work as in any Orb session; Claude writes the
summary. Native approvals use Orb's choices, and **approve for this
session** lasts as long as the running Orb session. Claude also gets the session's Orb tools it has
no counterpart of (the `agents` tool, plugin and extension tools) from an in-process MCP server
named `orb`; Orb runs each call under its own policy, stops it when the run stops, and shows and records it under the tool's
own name. Messages sent while Claude works join the running
turn after its next tool result. Orb's system-prompt additions reach Claude; context files such as CLAUDE.md
are Claude's own and load natively, and Orb does not inject its AGENTS.md. In `-p`/JSON runs, approvals Claude would ask for run as Orb's own tools would,
unless one of your Claude ask rules forces the prompt. `--no-extensions`
disables this optional capability. There is no fallback to another account or model on errors.

Advanced settings use `plugins.claude-sessions`: `model`, `node`, `claude`, and `sdk`
(the absolute path to the official package's `sdk.mjs`). `ANTHROPIC_API_KEY` and
`ANTHROPIC_AUTH_TOKEN` are removed from the Claude process so a key exported for Orb's own providers
never bills a subscription session; set `inheritApiKey: true` to pass them through. The standard install goes into
`<agent-dir>/plugins/claude-sessions/sdk-<version>` and follows the SDK's compatible releases from
0.3.354 on: each model refresh installs the newest one, and it takes over for new sessions only once it has
listed Claude's models. Older installations stay two weeks for the sessions still running them. A
failed download can be retried. Custom SDK paths remain host-owned.
The SDK and native executable are not bundled in Orb's static binary. Installation happens when
starting a Claude session; opening settings installs nothing.

The same host can attach with `--mitosis <profile> --instance <alias>`. Pairing and routing are
unchanged; the remote device needs neither Node nor Claude credentials. A pending permission or
question appears in the remote view. Questions use the shared panel; `/reply <choice or text>`
answers ordinary approvals, and `/cancel` cancels the execution. `/models` lists the executing host's models and effort levels; `/model <provider/id>
[effort]` changes the model while idle, under the existing session-management grant and revision
fence. Answers require the explicit `agent.input.reply` grant (included in newly created
full-access peer grants). Existing grants are not silently expanded. Closing a view leaves execution
and pending permission decisions on the host. Local TUI approvals use Orb's native dialogs.
Clarifying questions retain their descriptions and
previews; choose one answer, write your own, or toggle several choices and confirm them. Multiple
questions are presented in order. Dismissing a question sends a denial rather than inventing an
answer. Native plan approvals and readable question/task/tool summaries stay inside the plugin;
Orb never executes the presentation-only tool definitions. MCP form requests use the same shared
questions, validating each answer against the requested schema. MCP URL requests show the link on
the controlling client and require explicit confirmation; Orb never opens a browser on the execution
host. Cancelling a request returns cancellation to the SDK.

`/compact` in a Claude turn submits Claude's own compaction command.

When the **Permissions** plugin is enabled, Claude's native pre-tool hooks use its existing rules,
approval cache and audit log. Native tool names and paths are normalized only for policy evaluation;
Claude still executes its own tools and retains native restrictions. With Permissions disabled,
Claude's native permission behavior applies. Claude Sessions refuses restricted Orb filesystem
sandbox configurations because it cannot enforce them for Claude's native executable.

The footer shows subscription quota from native SDK rate-limit events, for example
`Claude 7d 40% left`, identifying the active window with the least quota remaining.
It appears after Claude reports a reading, normally after the first
reply, and is also shown in Mitosis views. These are subscription limits, not session token counts.
Readings older than five minutes are marked stale; expired windows are omitted, and missing
percentages remain an explicit status rather than a fabricated number. Another Claude client can
consume quota between updates. Orb never reads native credentials. After each reply the plugin requests the SDK context summary
(without per-category token-count API calls) and displays used tokens and context percentage as `24k|12%`, matching
Orb’s compact footer after the working directory. The plugin supplies context through the generic
executor telemetry callback; Orb owns the layout. Context metadata survives session resume, but
new work, model changes and compaction invalidate the previous reading. Failed refreshes leave
context unknown and never fail a turn.

Claude owns native tools, skills, MCP, project settings and compaction. Orb's tool plugins are not
injected into that agent loop. Queued steer/follow-up messages enter at native turn boundaries.
A turn stays active until its non-ambient background tasks complete and the SDK stream drains;
cancellation interrupts that work. Retry, compaction and task notices use ordinary transcript events;
task notices cover subagents and background work only, since a foreground command already has its
tool row. Tool/task progress uses bounded updates. Subagent transcripts remain separate.
Orb stores the conversation and Claude's transcript records in its own journal, so any branch,
fork or copied session resumes on any host with the plugin. Interrupted operations are never
automatically replayed.
Headless runs without a local UI or an attached controller deny interactive permission requests;
native settings may already authorize individual actions.

## Google Antigravity

Enable **antigravity** in `/plugins` (or `orb plugins enable antigravity`) and pick a Gemini model in
`/model`. The executing host needs the official `agy` CLI (tested with 1.6.4). Orb drives it through
`agy acp`, one process per conversation, closed after ten idle minutes and resumed on the next turn.

`/login` lists **Google Antigravity** with its accounts: the sign-in `agy` already has on the machine,
and any Google account added with **+ Add account**, which runs `agy login` and takes the code Google
shows. `agy` keeps one sign-in per home directory, so each added account has its own under
`<agent-dir>/plugins/antigravity/accounts`; the commands Gemini runs there still see your real home.
Orb never reads a credential, and refuses to add an account where `agy` would replace the sign-in you
already have (Windows, or a build that ignores the separate home). You change account by hand, even in
the middle of a conversation; Orb never rotates between Google accounts. Each shows its 5-hour and
7-day limits under **Usage and reset times** and in the footer.

One conversation moves freely between Gemini and the other models. Orb holds the transcript. Gemini
resumes its own `agy` session and is told what other models said since; after `/tree` or `/fork` it
continues a copy of that session up to the point you went back to; and where `agy` no longer has the
session, or another account takes over, a new one opens with the whole conversation as text.
`/compact` and automatic compaction of a Gemini conversation are `agy`'s own; its summary becomes the
conversation's compaction, so other models continue from it too.

What Gemini does appears as Orb's own work: file edits as diffs, commands as `bash`, plans in the task
list, native sub-agents as sub-agent rows with their steps, background commands and sub-agents in the
activity list until they end. `agy` shows the output of a command only once it ends or, after about ten
seconds, moves to the background. Gemini also gets the session's Orb tools it has no counterpart of,
MCP tools included, from a local server named `orb`; `agy` reads its tool list once per session, so a
tool loaded in the middle of a turn is called through `call_loaded_tool` and shown under its own name.

Orb's permission rules judge each action `agy` asks about, and a tool turned off in Orb is refused.
`agy` stops its turn at a refused action. Its processes are outside Orb's sandbox, so Gemini does not
start under a restricted sandbox mode. `complete`-style requests such as titles, and Orb sub-agents on
a Gemini model, run in `agy` sessions of their own.

For headless use: `orb --provider antigravity --model gemini-4-neon -p "your task"`.
