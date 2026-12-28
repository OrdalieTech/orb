# Changelog

Orb's own release history (independent 0.x semver; upstream parity target recorded per release),
shown by `/changelog`.

## [Unreleased]

## [0.41.0] - 2026-12-28

In the desktop app, you can sort conversations into folders of your own, above the dates. Right-click the sidebar for `New folder…`, or a conversation for `Folder`; drag conversations into a folder, out of it or in the order you want, and drag folders to reorder them. A click closes a folder, which still shows when a conversation in it asks something or has a new answer. Deleting a folder keeps its conversations. Folders stay on the computer where you make them.

Double-clicking a conversation in the sidebar, or its title at the top, renames it.

## [0.40.0] - 2026-12-27

Persistent mode (`orb plugins enable persistent`, off by default) keeps a conversation working on an objective, round after round, until it is done, with any model, those run by Claude Code and Antigravity included. `/persistent start <objective>` opens a run, or ask the model to keep going until the work is finished.

A run has three budgets, `--rounds`, `--minutes` and `--tokens` (50 rounds, 120 minutes and 5M tokens by default, those read from the provider's cache aside): a spent one pauses it, even in the middle of a round. With `--verify "make check"`, it is done only once your command passes, and the model reads what failed. A command that comes from a session file runs only after you confirm it.

`/persistent pause`, `resume`, `stop` and `status` control it, and the status line shows the round and the time left. A run also pauses on Escape, after three errors or three rounds without work, and when Orb closes; `resume` continues it, with new budgets if one was spent.

From the apps and RPC, a command sent during a run works, where it was refused, and a run that a command opened can be written to and stopped: messages waited for its end.

Between two runs that a plugin chains, Escape stops the next one, where it was lost, and a message or a compaction goes before it.

In the terminal, Enter sends a command whose argument is typed in full while suggestions are open: it took two.

## [0.39.1] - 2026-12-26

A conversation with Claude no longer fails with "No message found with message.uuid" on the first message after a pause. When a turn was stopped, or Orb closed, while a background task was still running, Orb lost Claude's own record of that turn; once Claude had also compacted, it could not find where to resume. Orb now keeps the record as soon as Claude answers, and conversations already in that state resume.

Google Antigravity (`orb plugins enable antigravity`) is rebuilt, and Gemini now works in Orb like the other models. What Gemini does shows as Orb's own steps: diffs, commands, its plan in the task list, its sub-agents with their steps, and the background commands and sub-agents still running in the activity list. Text, thinking and tools keep the order in which they happened.

Gemini gets Orb's tools, MCP servers included, with their live progress, images and errors, and asks its questions in Orb's panel. Orb's permission rules and turned-off tools now apply to it.

Changing model in the middle, `/compact`, `/tree`, `/fork`, resuming, stopping and sending a message during a turn keep a Gemini conversation whole. Titles, `-p` runs, and Orb sub-agents on a Gemini model work.

`/login` lists Antigravity's Google accounts: the one `agy` uses and those you add, with their 5-hour and 7-day limits, also in the footer. You switch by hand, even in the middle of a conversation.

`/compact` works from the apps and RPC in conversations run by Claude Code or Antigravity: it was refused outside the terminal.

In the terminal, summarizing a branch from `/tree` says so while it works, a message sent meanwhile stays in the composer instead of being lost, and Escape stops it, as it now stops a compaction: the screen promised it, and nothing happened.

`orb -p` prints the answer when a note, such as the end of a background job, comes after it: it printed nothing.

## [0.39.0] - 2026-12-23

The macOS app can be signed with a certificate (`ORB_SIGN_IDENTITY` for `platforms/desktop/build.sh`): the access you give it, such as to Documents, then outlasts updates, where macOS asked again after each one and held what agents ran there until you answered.

On Windows, an agent on Buzz keeps its place in what it has read when another program is reading the file that holds it: it could lose it, and hear old messages again after a restart.

`-e builtin:claude-sessions` now works together with `--no-extensions`: Claude models load, and the Claude Code login of the machine takes its turn when the added accounts are signed out. `-e builtin:antigravity` loads its models the same way.

`--list-models` and one-shot runs with `--no-session` no longer warn that wake needs a host when the plugin is turned on in settings.

Stopping an agent as its `grep` starts now stops the search too: it could run to its end.

## [0.38.0] - 2026-12-23

Model lists show the newest good model of each family under its name, best first, with its Artificial Analysis Intelligence Index, and keep the older ones behind one row, in every app and in the terminal: 204 models become 42. Typing still searches them all.

New models show up by themselves: a running conversation and Mitosis refresh the lists every four hours, `orb update --models` asks every signed-in account, and Claude Code sessions follow new releases of Claude's SDK, each tried before it replaces the last. Claude's models are named with their version ("Claude Opus 5.6") instead of `opus`.

With an Anthropic API key, Claude Opus 5.6 is the default, and it and Claude Sonnet 5.6 follow the rules of 5.5: no "off" reasoning level, which they refuse, and a conversation goes on after its tools or instructions change instead of failing with "bound to a different conversation".

The terminal shows images the way the apps do, in Ghostty, kitty and Herdr: framed thumbnails that scroll with the text, in your messages and under the step that read them, the draft's own above the composer, and one click to see any of them large. Pressing Enter right after pasting an image sends the message with it; it used to do nothing.

Work in the terminal draws its timeline in pixels, a node per step and an amber line that grows with the one under way, with a clock on whatever runs. The spinner is now the 作業中 stamp, and tables are open instead of boxed.

On a phone the browser page shows one conversation even after a split on a wide window, tables keep their words whole, and narrow panes leave the title and the send key their room. On touch screens a run can be stopped while a draft is typed, beside `queue` and steer. The iPhone and iPad model panel shows every reasoning level and its older models.

An account that stops working no longer stops a conversation: when a login expired or a plan is spent, Orb sends the message again on the provider's next account, Claude Code accounts included, as long as no part of the answer was shown. It leaves the refused account out for a while (15 minutes, then 1 hour, then 6 hours; a spent plan until it resets), then gives it another chance. In the terminal with quotas on, a spent plan still asks before switching, a Claude plan's too, which it never did.

Every app and the terminal show which accounts are not connected or at their limit and when Orb tries them again, with a way to reconnect; `orb accounts --json` says it in `pause`. When no account can answer, the error names each one and why.

Signing in again to a Claude account whose login expired renews it, where Orb refused it as already connected.

A conversation an ACP client reopens (Buzz after 15 idle minutes or a restart) lists its models and reasoning levels again: Buzz found none and refused every message of an agent with a chosen model.

Accounts added without a name are told apart: `Default`, `Default 2`, where several API keys of one provider were all `Default`.

## [0.37.0] - 2026-12-21

Opening a conversation is faster everywhere: one whose Orb is not running shows its saved messages at once while its Orb starts, instead of waiting for it, and a long one is read from its end back to the latest compaction instead of whole.

An Orb with a long conversation no longer rereads its whole history each time the apps follow a change: on one of 6,000 entries that took 0.1 s of processor time per update, now 2 ms.

Earlier messages go on past a compaction, in every app: scroll back to the first message of a conversation, with what came before each compaction reading, opening and editing like the rest. A conversation compacted while you look at it keeps its messages on screen.

Nothing sits above the composer any more, in any app: what the agent does now is the conversation's last work line, with its live output trace, open on its timeline and its latest steps, with subagents and background jobs as rows of the same list. Messages sent meanwhile wait at the end of the conversation, and one round `↓` key leads back to what is new.

Conversations on Claude Code draw their step timeline: each step now says how long it ran, and the apps time the steps of an Orb that does not say.

Archiving a conversation that is open takes it off the desktop sidebar for good: it used to come back at the top as a new one, with no way to archive it. One archived or brought back on another device follows here too.

A new conversation's messages and description load together, in one round trip to its device, and a run's steps no longer redraw the whole conversation list each time.

Menus, popovers, windows, composers, rows and buttons share one rounder scale in every app, closer to the iOS app's.

The composer shows usage for the provider the model runs on, never another account's plan: a model paid by API key shows what that device spent on its provider over the last 7 days (`$4.21`), and Usage lists that spend under the accounts. Each device totals its conversations' costs (`host.spend`, read every 10 minutes at most).

A message queued just before another is sent reaches the conversation first, and queueing one no longer scrolls you away from what you are reading.

On iOS a left swipe archives (with undo) or deletes a conversation, `⌘⏎` queues a message for the end of the run, and Usage opens at once on its last reading.

A Mitosis daemon that updates itself in place now collects the conversations' runtimes its earlier version started as they end, instead of leaving them as defunct processes (a Mac had a dozen after a week).

A conversation already running when an app opens shows how long it has run, from the moment the run began on its device, where it used to show no time until it was seen starting; going back from a conversation to the list reads every device at once instead of at the next poll.

The Orb plugin for the Buzz app starts its agents on `opus`, the newest Opus the computer's Claude Code knows (Claude Opus 5.6 from Claude Code 2.1.354), instead of pinning Claude Opus 5.5.

## [0.36.0] - 2026-12-21

Desktop, Web, Android and iOS share a new look (`docs/DESIGN.md`): Orb Sans for what people read and Iosevka for what machines produce, flat panes in dark or neutral grey, and colour only where a state needs it. The sidebar lists only conversations, by latest activity, each with its device and what it is doing or asking; Overview, Usage and Settings sit behind one button. A conversation reads as one centred column, with the assistant's prose first: each stretch of tool work stays in place as one quiet sentence ("Read 3 files, edited `bucket.go`, ran tests twice"), with the tests its last run passed or failed and how long it took, and opens onto its steps and their run timeline; a group with a failed step opens by itself. A pill shows the running step with a live output trace, and the composer carries the model, a context dial and the plan's usage orbits. Overview is a roster with traces and context dials, Usage (活動限界) draws each plan window as an orbit, and a question still takes the whole screen in vermilion. The view now orders conversations by activity and serves each one's state, step, output trace, step durations and usage windows, and words every work line and step itself, so all four apps say the same thing; thoughts no longer show an estimated token count.

A new conversation's route (device, folder, model, reasoning) is drawn as one thin line hopping between rings, with reasoning as an encoder needle; values are never cut in the middle, and the focused stop only lights up in amber once you move through the stops with ⇥. The running pill is a capsule with a soft shadow, phones use slightly smaller text, and Orb Sans is set a little tighter.

The sidebar and phone Home hold a month: conversations active in the last 30 days, plus any working, asking, unread or open, with `Older conversations · N` at the end loading the next 100 as it comes into view; search still finds every conversation. Rows are drawn only near the screen (with 2,000 conversations the desktop sidebar holds 6 MB instead of 46 MB and draws its first frame in 12 ms instead of 324 ms; the web 5 MB and 681 nodes instead of 34 MB and 14,234). Hovering a row offers archive, with an undo that puts the row back in its place, and delete, which asks first; on phones a left swipe does the same. Messages can be held or right-clicked to copy them, the whole answer, code or a table, quote them in a reply, or edit and branch; the running pill is slimmer, closer to the field and keeps one width as its step slides in.

Conversations read truer on the real stack: a command sent to the background says it started (`Started make e2e in the background`) instead of reading as done, the job is listed by its command, its end reads in plain words (`make e2e · done after 41s · e2e: 38 passed`) instead of the message meant for the model, and the conversation shows it waits on it after answering. A step cut by stopping the run says it stopped rather than failed; esc stops a run on the desktop as its key cap says. Titles end at a word with an ellipsis, and a conversation still named after its folder takes its first message's words at once.

A conversation says what it is doing: the running pill names the step under way in the present (`running go test ./...`), a run that answered but still has background work says it is waiting on it, and subagents and background jobs are listed over the pill with how long each has run. Messages sent during a run wait over the composer as queued or steering until they land; a chip says when the agent has a new message while you are scrolled away, a thin band recalls your last message, and loading earlier messages no longer moves the screen. Usage opens at once on the last reading. The desktop and web apps fit every window size from 640×480 (320 wide on the web) up, and the desktop log no longer leaves an empty band above the composer.

Search is one panel on `⌘K` and the sidebar's search button: new conversation first, then every conversation under date labels, filtered as you type, then matching commands and files (a page of its own on phones). The sidebar and phone Home split by date (Today, Yesterday, Last 7 days, Last 30 days, then by month), working conversations lead them, newest run first, and the desktop sidebar resizes from its edge again. Opened images zoom up to 8× about the pointer or fingers and pan. Overview opens on an activity field, every conversation's last ten minutes of output on one scale, and a running step that outlasts its neighbours climbs on the run timeline.

A conversation that finished answering while you were elsewhere now shows it: a small green dot after its age in the sidebar, phone Home, search, Overview and the desktop tab bar, until you open it. The app icon counts the conversations waiting for you, answered or asking: the Dock or taskbar badge on the desktop, the launcher badge on Android, and on the web the tab title's `(n)`, a dot on the favicon and the installed app's badge. The web app has a favicon again.

The sidebar and phone Home list one line per conversation, its title and age, so twice as many fit; another device's name shows before the age, and a second line opens only while a conversation works, asks or failed. Archiving a conversation its device still had loaded no longer brings it back at the top of the list as a new one.

A message sent while a conversation works now steers it by default, landing after the current step: Enter and the send key (which reads `steer`) steer, and `⌘⏎` or `Ctrl+Enter` queues it for when the run ends. Commands and `!` lines are sent as they are.

Files work like notes: `+ new` opens an empty editor at once, named from its first line and written when you leave it; open files save themselves as you type and say so when another device changed them first, instead of overwriting; markdown lists continue on Enter and code keeps its indentation. A new file can name folders that do not exist yet, and the device makes them.

Android now shows images a reply links in markdown, read from the conversation's device; before, they were dropped.

Markdown tables sit flat on the pane in every app, with no row fills: a faint header, the first column in full ink and the rest muted, and columns of quantities (`4.82 ms`, `26.4M ops/s`, `42%`) right-aligned in Iosevka with their header. On Web, units such as `ops/s`, `km/h` or `I/O` are no longer taken for file paths.

Conversations no longer need closing. The apps keep loaded the ones on screen, every one running or asking on any of your devices (including ones started elsewhere), one whose last run failed until you have looked at it, and the last 8 you looked at; the rest are unloaded, still listed with their unread answers and how their last run ended, and come back as they were when you open them.

Orb's ACP server offers `session/close`: a client that drops an idle session (Buzz Desktop does after 15 minutes) now closes it in Orb as well, so a wake scheduled in it no longer runs on against the MCP bridge the client shut, and a tool from a bridge the client closed says it will not come back, so the agent tells the user instead of scheduling retries.

Buzz agents running on Claude (`claude-sessions`) can send files again: Orb's own tools called by Claude ran without the chat turn they belonged to, so `send_file` answered that the platform takes no files since 0.35.1. Images go up to Buzz without the metadata its relay refuses (PNG text and density chunks, JPEG EXIF, ICC and comments), the pixels unchanged. An MCP server reached over HTTP that restarts or is briefly down, such as an app's local bridge, is reached again: a call that never got to it reconnects and is sent once more, where every later call used to fail on the dead session until the conversation ended.

## [0.35.1] - 2026-12-18

Buzz automatic replies stay at the first level of a thread instead of nesting under the incoming message; native agents are explicitly instructed to leave ordinary reply publication to the transport.

Buzz agents can narrow a watched channel to some authors' messages (`channel_authors`, `BUZZ_CHANNEL_AUTHORS`) while still hearing anyone's mentions there, and now hear mentions in message edits, reminders and workflow approval requests; an edit is answered in its original message's thread, and only when its author wrote that message in the same channel.

Buzz conversations can send files directly through the native `send_file` tool: uploads use the agent's Blossom authorization and signed attachment messages, without a CLI bridge or exposing its key to shell tools.

Chat gateways accept `ORB_CHAT_TURN_TIMEOUT` as a positive duration, so long-running agent tasks need not stop at the default ten minutes; embedded gateways receive that limit from their host.

## [0.35.0] - 2026-12-15

Conversations on Desktop and Web now render Markdown images and local PNG, JPEG, WebP, GIF, and SVG paths inline, add a collapsible Media and Files assets tray above the composer with one-click side-by-side splits, and step through all conversation visuals in a unified fullscreen gallery.

Desktop and Web add an optional configurable Sidebar navigation view (`⌘B` or Settings -> Appearance) with left or right docking, width presets, drag resize on Web, a collapsible 42px channel rail, live filter and device scope, optional recent threads, and `Shift+Up`/`Shift+Down` vertical workspace switching.

Overview grid on Desktop and Web keeps cards on a borderless raised ground, separates finished sessions (`Done` filter and `✓ done` status with unread counts), and displays failed tool counts, live steps, folder, model, cost, tokens, and context usage.

Desktop, Web, and Android adopt a pure-polarity adaptive tab bar (flat text when idle, sharp 1px machine-colored outline when running, solid ink fill when active, solid vermilion when asking, zero prefix squares on chat tabs) with progressive spacing, smart prefix trimming, a readable word floor with horizontal scroll, 165ms width transitions, and a stretched uppercase `ORB` wordmark.

Desktop and Web model pickers list Antigravity models when the plugin is enabled and `agy` is installed. Desktop shows a notification and skips the download when the CLI is already up to date, is a development build, or fails to update. iOS Markdown tables compute finite column widths so multi-line rows never overlap, and Android `playRelease` bundles drop specialUse foreground service and boot receiver permissions while preserving direct APK builds.

## [0.34.9] - 2026-12-14

Web opens directly into the local browser workspace at `orb.ordalie.com` without requiring Mitosis pairing first, with inline API key setup stored locally in the browser and optional Mitosis pairing from the workspace.

Consecutive thoughts, reads, commands and file changes now share one action group until a message or agent exchange. Desktop and Web keep group and detail toggles independent, including while reading earlier messages during a live turn.

Desktop and Web open a split's first conversation in the pane where you typed and fit more tabs in the available width. Desktop Settings now remembers system, light or dark appearance, interface scale and inactive pane dimming, and the updater displays Mitosis's status instead of reporting a decoding error.

## [0.34.8] - 2026-12-14

- iOS standalone local Orb instance with embedded ARM64 Alpine Linux (iSH-ARM64) and native iPhone Duo multi-posture UI:
  - Runs the unmodified Orb Go core in-process (`daemon.LocalRunner` seam + core `tools.FileSystemToolsOptions` and `tools.BashToolOptions` backed by embedded iSH-ARM64 Alpine 3.21.3 sharing `/workspace` with `Documents/workspace`), plus `terminal.*` intents in `mitosis/view` for local and remote interactive PTYs.
  - Full Android UI parity on iOS: MAGI machine cards, folder chips, onboarding, Overview grid with pinch gesture, Model Deck sheet with fuzzy search & quota chips, inline message editing & branching, stacked parallel subagents, Files browser & direct editor, Shared files, MCP management, Plugins, Mitosis invite/join/QR/SSH spread, and native VT100 interactive Terminal.
  - Native iOS 27.1+ iPhone Duo support (`onHingeChange`, `reservedRegions(kind: .division / .occlusion)`, `toolbarVerticalEdge`): unfolded flat displays a 1/3 direct open-windows list on the left and 2/3 chat stage on the right (no top tabs); Book posture aligns cleanly around the vertical fold; Tabletop posture splits live transcript above and controls/composer below the horizontal fold; folded outer display adapts seamlessly in portrait and tent/landscape with a progressive right-margin veil, Liquid Glass hardware rail, monochrome Overview grid, image paste in prompts, and idle-parked Go/iSH background efficiency.
- Cross-session memory updates (`<memory_changes>`) now start with a blank line and opening XML tag so providers that merge consecutive user turns never glue the memory header onto the last word of a user prompt.

## [0.34.7] - 2026-12-13

Desktop no longer crashes when closing a tab before the last one. Desktop and Web keep the editor caret stable during updates and show workspaces in tab order in Overview.

Desktop and Web keep the workspace still during vertical scrolling. A deliberate sideways turn switches workspaces without a pause. On Desktop, scrolling a split follows the pointer without changing keyboard focus.

Desktop, Web, Android and iOS use Iosevka Term Curly with four bundled weights. Arrows, ellipses and box drawing stay on the same grid as code. Desktop embeds the fonts so standalone builds use them too. On the Web, the terminal waits for the font before sizing its grid, and the offline cache now covers the page as well as its versioned assets.

Built-in subagents inherit the parent's thinking level in single and parallel calls, with optional `thinking` overrides per call or task. Codex model refresh now respects the efforts each model supports, avoiding `none` on models such as GPT-6.3 Astra.

Desktop, Web, Android and iOS return to warm paper and matte black with Flexoki-inspired text and status colors. Selected controls use ink instead of purple. Full-screen vermilion questions have scrollable details and choices. Desktop and Web add original illustrations, compact subagent indicators and Overview filters for running conversations and requests for input. Web keeps prompt controls on one line in narrow panes, improves mobile thread titles and keyboard navigation, and restores focus after answering.

On Desktop, scrolling sideways over a wide Markdown table moves the table instead of switching workspaces, even at its edges.

Desktop supports selecting multiple answers. Desktop and Web reset the choices and keyboard guard between questions in a series. Desktop Home keeps peer and folder controls clickable during live updates. Filtering, composing and starting a session use the same destination. Changing devices clears attachments that belong to the previous device.

Web and Desktop keep adjacent conversations warm without marking them read or starting sleeping agents. Overview no longer opens every conversation. Streaming updates stay local to the affected transcript and preview. Desktop batches layout saves after navigation, decodes images off the UI thread and only copies remote videos to disk for playback. Web retains one editor across window sizes, preserves unsaved file edits when switching workspaces, and shares in-flight model and account reads. Long conversations can load earlier pages repeatedly without exhausting the snapshot limit.

Desktop and Web share one keyboard-first launcher for Go to and New tab. Conversation rows use their device colors and prioritize waiting questions and unread replies. File lookup starts only on an explicit file query or path. Escape restores the draft and selection. Left and Right move through conversation images without moving the editor caret.

A `/new` message sent immediately after opening a tab no longer waits for the previous session to reconnect.

Mitosis refreshes the affected device’s conversation list when a turn ends, keeps cached results available during retries and shows sync progress on Desktop and Web. Canceling a read no longer disconnects other tabs, and concurrent updates are reconciled on the next exchange. Routing skips transcript inspection, memory sync batches comparisons, and settled members skip empty vault uploads.

Desktop and Web Home give conversations more room, show pending questions and unread replies first, and let you navigate devices, folders and conversations with arrow keys. You can clear the device and folder together without losing the draft. Web keeps a draft addressed to an offline device instead of sending it elsewhere, and drops device-specific attachments when you switch machines.

## [0.34.6] - 2026-12-11

Hardens Mitosis P2P sync, accounts, shared files, permissions, editdiff, and Web workspace state from deep deterministic model-based and property-based testing (16 bugs fixed with permanent regression tests), replaces the raw TUI live-view dump with Orb's standard themed Markdown/TUI renderer, fixes eternal Desktop undo toasts, and overhauls split-tab detaching/unsplitting and 50+ tab management across Desktop, Web, and Android.

- TUI live view, split-tab detaching, toast expiry, and high-count tabs UX/UI across CLI, Desktop, Web, and Android:
  - `cmd/orb/mitosis_view.go`: render held and remote live sessions with Orb's real themed TUI components (`modes.NewUserMessageComponent`, `tui.NewMarkdown`, muted tool lines, clean 1-line status bar) instead of raw `assistant:`/`user:` text, `offline cache unavailable`, and the 20-method RPC dump; initialize the user's configured theme in standalone `runMitosisView`.
  - `platforms/desktop/{app.go,tiles.go,tabs.go}`: fix eternal "closed ... undo" toasts by bumping UI revision on `offer()` and expiry (`noticeSeq`-guarded) plus click-to-dismiss `×`; add `detachPane` and `unsplitWorkspace` with a 1-click separate button on active split pills, full right-click menus on split sub-tabs (`Move to own tab`, `Separate all tabs`, `Split right`, `Split down`, `Rename`, `Close pane`), and macOS menu shortcuts (`Cmd+Shift+U`); upgrade the tab strip to a horizontally scrollable `ws-tabs-scroll` with pinned `ORB` and `+`, fixed readable tab widths for 60+ tabs, auto-scroll to active tab, and `2px` drag-insertion indicators.
  - `platforms/browser/web`: add `detachWorkspaceLeaf`, `unsplitWorkspace`, and `moveWorkspace` with a 1-click separate button on active split pills, drag-to-detach from split groups, `2px` drag-over insertion bars, wheel-to-horizontal scrolling, subtle edge fades, overflow tab-count pill, and auto-scroll to active tab under 50+ tabs.
  - `platforms/android`: improve mobile tab strip hitboxes (`>= 40dp`), smooth `animateItem` fade/placement transitions, active tile border emphasis and bottom gesture-bar clearance in Overview, explicit `×` dismiss + 5s timeout on undo snackbars, and safe close/reopen index clamping under 60+ tabs.

- Deep hardening from deterministic model-based and property-based testing (`anomalyco/tear` across 7 suites / ~150k steps):
  - `mitosis/sync.go`, `mitosis/mitosis.go`, `mitosis/transport.go`: clear stale owner-stamped `Versions` on demotion so un-replicated local entries converge; adopt longer `Prior`-owner branches to prevent dual-owner partitioned split-brain; allocate distinct group IDs via `GroupEpoch` when a founder leaves and re-founds a group; treat `sync join` to a peer already in the same group as a no-op instead of wiping `GroupVersion`/`Scopes`/`Records`.
  - `ai/auth/accounts/shared.go`: clear stale `Active[oldProvider]` in `MergeShared` when an incoming record reassigns an active account ID's provider, preventing `selected account is missing` store corruption.
  - `plugins/files/pack.go`: apply incoming files before writing `.conflict-*` siblings in `MergeShared` (`keepOwn=false`) so quota rejections never leave orphan conflict duplicates.
  - `plugins/permissions/permissions.go`: validate `rule.Path` with `doublestar.ValidatePattern` (matching `matchesPath`) so malformed brace globs fail closed at config load instead of failing open on `deny` rules.
  - `agent/tools/editdiff.go`: preserve trailing empty line span on whitespace-only final lines during fuzzy matching, and enforce exact duplicate-occurrence detection for whitespace-only `oldText`.
  - `platforms/browser/web/src/lib/{tiles.js,utils.js}`: deduplicate active-workspace tabs in `splitWorkspace` and `focusWorkspaceTab`, clamp `equalizeTree` 6-way split ratios to `[0.18, 0.82]`, reject non-finite split ratios in `setSplitRatio` and `deserializeTree`, prevent `computeShownTabs` leaking `workspaces[0]` when `activeWorkspaceId` is unknown, avoid double-decoding percent-encoded `#join=`/`?join=` invite tokens, clamp `handleListKeydown` `Enter` index to valid bounds, and null-guard `dt.items` entries during drag-and-drop.

## [0.34.5] - 2026-12-10

Adds stream-time pre-content authentication failover (`agent.WrapStreamAuthFailover`) across CLI, daemon, Desktop, Mobile, and Browser/Worker runtimes.

- Stream-time multi-account auth failover (`agent/auth_failover.go`, `cmd/orb/runtime.go`, `platforms/worker/instance.go`):
  - When a provider rejects a credential before emitting any assistant content (such as a server-revoked OpenAI Codex OAuth token whose local expiry timestamp has not yet passed), Orb now transparently fails over to another healthy configured account in `accounts.Store` and selects/pins it for subsequent turns instead of surfacing a `401` / expired-token error.
  - Preserves partial output and non-auth errors cleanly (never retries after content has been emitted or on non-auth errors like `429`/`500`).

## [0.34.4] - 2026-12-10

Ships the custom hosted Web PWA domain `https://orb.ordalie.com/` (including `CNAME` in GitHub Pages builds, Mitosis daemon loopback origin support, and updated QR/pairing links across all clients), minimal first-run onboarding with a 3-step breadcrumb across Web, Desktop, and Android, and browser-tab (`js/wasm`) fixes for OpenAI Codex SSE streaming + multi-account failover, live model catalog refresh on peer connect, and capture-phase image drag-and-drop.

- Custom domain `https://orb.ordalie.com/` (`Makefile`, `platforms/browser/web`, `mitosis/view`, `cmd/orb`, `platforms/desktop`, `platforms/native/mitosis/daemon`):
  - Added `platforms/browser/web/public/CNAME` (`orb.ordalie.com`) staged into `browser-dist`, allowed `https://orb.ordalie.com` in daemon `browserOrigins`, and switched default browser join/QR URLs to `https://orb.ordalie.com/`.
- Minimal first-run onboarding (`platforms/browser/web`, `platforms/desktop`, `platforms/android`):
  - Added a centered, auto-dismissing onboarding card on Home (`01 Connect a provider › 02 Pair a device › 03 Send a prompt`) with 1-click provider shortcuts (Anthropic, OpenAI, Mistral, Google) and Mitosis pairing, plus an upgraded `PairScreen` with 1-click command copy.
- Web browser (`this tab` WASM) Codex, models, and image drop fixes (`platforms/worker`, `cmd/orb-worker`, `platforms/browser/web`):
  - Defaulted Worker/browser streaming transport to SSE (keeping `ai/api` kernel conformance untouched) and wired `accounts.Store` + automatic multi-account failover into `worker.Instance` (`withAccountFailover`, `resolveCodexToken`).
  - Added `peer.RefreshModelsOnConnect` + `instance.ModelsFresh()` and Web peer-connect refresh in `store.svelte.js` so live model catalogs always update once a Mitosis relay peer connects.
  - Hardened Web image/file drag-and-drop with capture-phase window listeners (`App.svelte`), per-pane `data-prompt-key` routing (`PromptBox.svelte`), and dual `dataTransfer.files` + `dataTransfer.items` extraction (`utils.js`).

## [0.34.0] - 2026-12-10

Ships the installable standalone Web PWA (service worker cache, native-feel mobile swipe/pinch/pull-up gestures, O(1) Desktop-parity carousel, hardened OAuth across all flow archetypes), compact stacked multi-subagent rows across Desktop/Web/Android with generic one-scan browser QR pairing, rock-solid Desktop macOS/AppKit stability (persistent modals/popovers, keyboard-first `kbList` with auto-scroll across all 6 lists, `NSMenu` `⌘,` fix, strict 1-card trackpad flick physics), lightweight zero-bloat Mitosis `agents` discovery with safe routing, and automatic multi-account auth failover for Claude (`claude-sessions`), OpenAI Codex, and Antigravity (`agy`).

- Web OAuth & keyboard-first hardening (`platforms/browser/web`):
  - Hardened Web OAuth sign-in across all flow archetypes (`Settings.svelte`): preserved `flow.url` (`open the sign-in page` + `copy link` + selectable URL) during `"asking"` states (fixing Anthropic `copy_code`), added 1-click `paste` + localhost-callback guidance for remote browser sessions, replaced the misleading `"paste code manually"` button on pure-polling flows (Mistral) and premature `"(copied)"` label on device-code flows with explicit `copy code`/`copy link` controls, cleared transient input/visibility state across provider switches and retries, auto-reloaded providers/accounts/models on `"done"`, added `onRetry` on failed MCP OAuth, defaulted `Providers` to the first connected remote host, defaulted `SpreadModal` to `Join` on browser peers, and added `scrollIntoView` + `>= 2px` pointer-move unlock on `ModelDeck`, `CommandPalette`, and `NewTabLauncher`.

- Lightweight Mitosis agent discovery & safe routing (`plugins/mitosisagents`):
  - `agents(action: "list")` now shows open conversations plus up to 3 recent stored sessions per machine (prioritizing sessions already contacted in this session) with a compact `(+N more stored)` hint, and accepts an optional `query` filter across all open and stored sessions (`host.sessions`) without bloating LLM context.
  - `agents(action: "send")` now refuses calls that omit both `conversation` and `folder` instead of silently routing into `s.latest()`, resolves unique ID prefixes and titles across open and stored sessions (waking stored sessions automatically), and accepts `folder` to launch a dedicated conversation via `host.launch({cwd})`.
- Hardened Claude (`claude-sessions`), OpenAI Codex, and Antigravity (`agy`) multi-account & remote auth (`plugins/claudesessions`, `plugins/antigravity`, `cmd/orb`):
  - Preserved confirmed `LoggedIn: true` status across transient `claude auth status` errors/timeouts, extracted JSON robustly past leading CLI warning lines, added cached `claudesessions.AccountHealthy`, and verified account directories exist in `claudeLogin.ToAuth`.
  - Added automatic multi-account failover (`withAccountFailover` in `cmd/orb/runtime.go`) so sessions pinned onto a signed-out Claude account directory or an expired/revoked OAuth account (such as `openai-codex`) automatically fail over to a healthy account (or ambient Claude login) on the same host.
  - Added standard `~/.local/bin`, `~/bin`, `/opt/homebrew/bin`, and `/usr/local/bin` lookup fallbacks in `claudesessions.executable` and `antigravity.findAgyBinary` for minimal systemd/LaunchAgent `PATH` environments.

- Hardened Desktop (`platforms/desktop`) carousel flick physics, model popover stability, and macOS menu bar shortcuts:
  - Fixed macOS `NSMenu` callbacks (`menu()` `do()`) missing `a.bump()` (restoring `⌘,` Settings, `⌘G`, `⌘T`, `⌘N`, `⌘W`, `⌘D`, `⌘K`, `⌃M` immediately) and added missing `a.bump()`/`a.bumpData()` across `main.go`, `orb.go`, `terminal.go`, `panes.go`, `prompt.go`, `chat.go`, and `update.go`.
  - Mounted `modelSheet` and `settingsModal` in persistent `ui.DynamicOn` scopes keyed only on open state, froze the popover anchor rect at open time (`popoverRect`), attached a persistent `ui.ScrollState` (`a.modelScroll`), removed `a.bump()` from pointer hover (`listNav.onHover` + `modelRow`), and removed `a.model` / `a.stack` from `bumpData()`'s `a.rev` trigger — eliminating popover jumping, scroll resets, and dropped model/reasoning clicks under live streaming.
  - Wired native `ev.Momentum` handling and strict `±1` clamping in `carousel.go` so a hard macOS trackpad flick advances strictly one conversation instead of skipping 2–3, while unlocking immediately when fingers touch back down.
  - Added unified keyboard-first list controller `kbList` across all 6 Desktop lists (Model sheet, `⌘K` Palette, `⌘T` Launcher, Explorer, Picker, and Prompt `/` & `@` completions): `↑`/`↓`/`Ctrl+N`/`Ctrl+P` take priority over a stationary mouse parked over the list (single highlight, zero focus stealing), auto-scroll selected items via `ScrollIntoView`, and unlock hover cleanly only on genuine `>= 2px` physical pointer movement.
  - Wired live filtering on Settings → Providers search (`settings.go`), added `↑`/`↓`/`Tab`/`Enter`/`Escape` keyboard navigation on prompt `/` & `@` completions (`prompt.go`), prevented `a.bump()`/`a.bumpData()` from stealing focus back to `promptEl` while an overlay or inline message editor is open (`overlayOrEditOpen()`), made `plain` stage mode structural (`carousel.go`) so single-tab / narrow-window sessions never lose editor/prompt focus on background streaming, included per-tab `a.expanded`/`a.activityToggled` keys in `tabTranscriptKey` (`chat.go`) so subagent/tool/activity toggles always update in carousel and plain modes, and added `exhaustive_interaction_test.go`.
  - Isolated every Desktop modal and popover (`paletteSheet`, `launcherSheet`, `explorer`, `pickerSheet`, `shortcutsSheet`, `renameSheet`, `settingsModal`) into its own persistent `DialogBase` + `TrackScroll(a.scrollFor(...))` (also added to Home, Overview, Settings `page()`, and File panes), keyed Settings content on `settingsContentSig` + `o.rpcSeq` so background chat streaming never drops form focus or resets scroll, cached popover anchor rects (`a.popover`), added GPU `hover()` to `⌘K`/`⌘T` rows, fixed `⌘R` (`renameTab`) in split workspaces and Overview by opening `renameSheet()`, and expanded `interaction_regression_test.go` to 9 full-surface `-race` tests under live streaming.
  - Added `platforms/desktop/interaction_regression_test.go` covering real wheel scrolling, model & reasoning clicks under 10 background `bumpData()` ticks, `Cmd+,` via `a.menu()`, and violent horizontal trackpad flicks.

- Full Web PWA, native-feel mobile gestures, and O(1) Desktop-parity Web Carousel (`platforms/browser/web`, `Makefile`):
  - Packaged Orb Web as an installable standalone PWA: added `manifest.webmanifest`, generated `192×192`/`512×512`/`180×180` icons from `ordalie.svg`, versioned service worker `sw.js` (cache-first hashed JS/CSS/`peer.wasm.gz`/fonts, network-first HTML navigation, automatic old-cache eviction), `viewport-fit=cover` + dark/light `theme-color` + `apple-mobile-web-app-capable`, `100dvh`/`overscroll-behavior: none`/safe-area insets, and root-scope PWA asset staging in `make browser-dist`.
  - Added native-feel mobile touch gestures matching Android: 1:1 horizontal touch swipe pager across `[Home, ...workspaces]` (`createMobilePagerController`, 57.5 FPS / 16.7 ms p95 in headless Chromium) and 2-finger pinch-to-overview (`createPinchOverviewController`), cleanly coordinated with bottom-overscroll pull-up to Overview Grid View (also made `orb.overview` writable in `store.svelte.js`).
  - Brought Web Desktop `WorkspaceCarousel` to full Desktop parity and O(1) high-volume performance: mounts at most 3 `<TileTree>` cards in DOM even with 50+ open workspaces, keeps split workspaces on the carousel with dynamic card widths, lowers neighbor opacity to `0.34` with `110px` Linear-style edge fades, uses velocity-envelope flick unlock and deferred `mountIdx` zero-remount transitions (`985` DOM nodes and `16.7 ms` p50 / `33.5 ms` p95 at 50 tabs × 1,000 messages = 50,000 messages in headless Chromium), persists per-tab `VirtualTranscript` scroll positions across O(1) unmounts, batches `ResizeObserver` via rAF, and applies `content-visibility: auto` on 50-tab Overview tiles.

- Stacked multi-subagent display across Desktop, Web, and Android + generic browser QR pairing (`plugins/activity`, `agent/exchange`, `mitosis/view`, `cmd/orb`, `platforms/desktop`, `platforms/browser/web`, `platforms/android`):
  - Preserved per-child prompts, live `[i]` tool steps, and `running`/`completed`/`failed` states across `agent/exchange.Message.Children`, `plugins/activity` headless `orb-activity-v1:` snapshots (retaining completed/failed siblings while the batch is still running), and `mitosis/view` (`transcript.go`, `processes.go`).
  - Kept `LiveActivityBar` collapsed by default (zero duplicate clutter) with compact 1-line-per-agent stacked rows (`status` + Bytesize role icon + role + 1-line prompt) in both transcript `peer` cards and expanded activity lists, clicking any agent row to expand its full prompt and live step across Desktop, Web, and Android.
  - Enabled one-scan / one-click browser Mitosis pairing from any device: `mitosis/view` `"invite"` supports `browser: true` returning `browser_code`, `browser_url` (`https://ordalietech.github.io/orb/#join=…`), and `browser_remote`; `orb mitosis --browser` prints a scannable terminal QR code for the HTTPS join link; Desktop and Web invite views replace the stale `netapy.com` domain with `ordalietech.github.io/orb/#join=`, add a `Browser | App` QR toggle (with inline SVG QR on Web); and Web auto-join parses `#join=…`, `#orb-mitosis:v1:…`, and `?join=…`, strips the token from the URL bar, checks expiry upfront, and pairs additional hosts even when already paired.

## [0.33.0] - 2026-12-09

Ships `orb-mitosis/2` ALPN wire compression and compressed post-quantum sync vaults (-94–95% wire bytes and 3–9× faster transfers on low-bitrate mobile/satellite links, lossless verified), upgrades Desktop to MyGo 1.0 with the real-component Horizontal Workspace Carousel ("barillet"), adds official Mistral account sign-in (`console.mistral.ai` PKCE + polling) alongside Google Antigravity (`agy acp`) multi-executor sessions, adds mobile bottom-overscroll pull-up to Overview Grid View, and delivers comprehensive adversarial Desktop, Web, Android, and Mitosis stabilization.

- Adversarial Desktop & multi-executor stabilization (`platforms/desktop`, `plugins/antigravity`, `plugins/claudesessions`):
  - Fixed 3 nil-tile panics on empty Home / cleared workspace states (`(*tile).leaf/tiles/count`, `(*app).layout`, `(*app).shortcuts`).
  - Hardened Desktop Settings, Provider Login & MCP flows: cleared stale secret input & `Show` visibility across consecutive logins/retries/cancels, guarded nil `loginFlow`/`vp`, preserved bare default model names without a `/` prefix, converted account switcher & MCP machine/sign-in/toggle rows to direct `onPress` callbacks, routed failed MCP OAuth through `loginFlow` with `Try again`/`Cancel`, and added `http(s)` URL validation on remote MCP server adds.
  - Hardened three-way cross-executor switching (`antigravity` ↔ `claude-sessions` ↔ native Orb): fixed Antigravity `session/resume` on reload from disk (`ensureSession`), guaranteed immediate process reset on mid-turn abort with zero leaked/wedged subprocesses, chained `ContextUsage` in `claudesessions.Configure` so Antigravity context tracking stays intact, and fixed LIFO cleanup ordering in `TestAConversationContinuesAcrossClaudeAccounts`.

- High-RTT / low-bitrate Mitosis network & mobile sync optimization (`mitosis/protocol`, `mitosis`, `mitosis/view`, `platforms/native/tailcat`, `platforms/native/mitosis/daemon`, `plugins/files/dirstore`, `agent/mitosis`, `platforms/android`, `platforms/browser/web`):
  - Negotiated **`orb-mitosis/2`** over TLS 1.3 ALPN (0 extra RTTs, transparent `orb-mitosis/1` fallback for older peers) with stdlib `compress/flate` wire framing (`>= 512 B`, zip-bomb capped at `MaxFrame`), cutting JSON-RPC payloads by **90–95%** (`host.read` over a simulated 240ms / 256kbps link: `18,095 B / 823ms → 938 B / 292ms`).
  - Added negotiated **`z` vault plaintext compression** before AEAD encryption (compatible with both v1 and hybrid v2 `X25519 + ML-KEM-768` vaults; 50-file + 20-memory vault: `50,999 B / 1.71s → 2,278 B / 191ms`, **-95.5% bytes / 8.96× faster**, lossless verified), **4× pipelined `vault.get` chunk fetching**, elimination of duplicate `Shareable()` passes on members, and a stat-based in-memory cache in `dirstore.DirStore.List()`.
  - Hardened high-RTT stability and cut connect/resume waterfalls: raised `Peers.Probe` timeout (`2s → 5s`) and `Keepalive` (`4s → 15s`, 8s timeout), added staggered Happy-Eyeballs relay fallback (`2s` head-start instead of waiting `8s`), removed redundant blocking `c.Ping` in `tailcat.Node.Dial` (-1 RTT), added O(1) `sessionID -> instanceID` caching in `mitosis/conversation.go`, preserved `tab.cursor` across pause/resume & transient errors, dropped synchronous `events.unsubscribe` on completed single-page snapshots, added `host.sessions` SHA-256 `digest` short-circuit (`unchanged: true`) with calmer background cadence, and transcoded opaque mobile thumbnails (`<= 512px`) to JPEG (-91% on PNGs).
  - Reduced mobile client traffic: Android eliminates redundant `models` RPCs on tab swipes, switches `show` to `settledPage`, keeps active tab subscribed during `Terminal`/`Files` peeks, adds a 32 MB persistent disk thumbnail cache (`cacheDir/orb-images`), defers adjacent `2048px` gallery prefetch, and gates offline update polling on visibility with exponential backoff; Web deduplicates `show`, skips carousel neighbor pre-subscription below `1160px`, and parallelizes WASM Worker imports & boot RPCs.

- Mobile bottom-overscroll pull-up to Overview Grid View (`platforms/android`, `platforms/browser/web`):
  - Pulling upward when already resting at the bottom of a conversation smoothly shrinks the active window (`1.0 → 0.89`, `20dp`/`20px` rounded corners, subtle upward lift, quiet `"pull for grid"` / `"release for grid"` hint) with a `28dp` deadzone, a subtle haptic detent on crossing the `128dp` threshold (hysteresis cancel on pulling back down), and a release vibration that opens Overview Grid View — ignoring fling momentum and mid-scroll gestures that hit the bottom so normal scrolling never triggers it accidentally.

- Official Mistral account browser sign-in, GitHub Copilot login fix, and full provider/account standardization (`ai/auth/oauth`, `ai/providers`, `mitosis/view`, `platforms/desktop`, `platforms/browser/web`):
  - Added official **Mistral account sign-in** (`ai/auth/oauth/mistral.go`, registered on `mistral` alongside `MISTRAL_API_KEY`): implements Mistral's official PKCE S256 browser sign-in + polling + exchange protocol (`https://console.mistral.ai/api/vibe/sign-in`), working without a localhost callback port across CLI (`orb login mistral`), TUI (`/login`), Desktop, Web, Android, and remote Mitosis peers.
  - Propagated `AuthPrompt.AllowEmpty` (`allow_empty`) end-to-end from `ai/auth` through `mitosis/view` to Desktop and Web, fixing GitHub Copilot OAuth login for default `github.com` (blank enterprise domain submission), and fixed Web `Settings.svelte` to render real `browser` OAuth instructions with a `copy link` action.
  - Standardized and deduplicated shared code paths across the stack: extracted `ai/auth/oauth/http_helpers.go` across all 9 OAuth providers, consolidated `mitosis/view/host.go` (`fs.*`, `mcp.*`, `edit`/`branch`), unified Desktop workspace activation, tile layout menus, 5 keyboard list sheets (`listNav`), and 6 dialog overlays (`watchDialog`), and unified Web Provider/MCP `loginFlowCard` + keyboard list/provider selectors.

- Desktop MyGo 1.0 upgrade, zero-stutter Horizontal Workspace Carousel ("barillet"), provider login overhaul, and daily-driver hardening (`platforms/desktop`, `platforms/browser/web`):
  - Upgraded Desktop (`platforms/desktop/`) to MyGo 1.0 (`github.com/egoist/mygo v1.0.0-beta.4`) reactive retained-mode UI (`ui.DynamicOn`, `mygo/style`, signal-backed inputs/dialogs/splits, `ui.Shortcut`), cutting desktop race test runtime by ~7×.
  - Added the Horizontal Workspace Carousel ("barillet") on Desktop and Web: on wide screens (`>= 1160px`) with 2+ workspaces, mounts real workspace components side-by-side (single-pane conversations, files, terminals, and 2/3-pane Arc-style split workspaces) on a native `ScrollSnap` rail with O(1) memory bounds (3 visible cards mounted), GPU-cached 0%-saturation monochrome neighbors (`shader.ColorEffect`), subtle Linear-style edge atmospheric fade, strict vertical/horizontal axis-lock, instant velocity-envelope magnetic flick snap (`150ms` spring), 120Hz scroll-reactive Top Bar tabs, and `⌘\`/`Alt+\` + `⌘K` toggle (also fixed Web `stepWorkspace` horizontal flick `focusTick++` handling).
  - Overhauled Desktop's provider/OAuth sign-in flow (`settings.go`, `model.go`, `mcp.go`): always displays the selectable sign-in URL card with **`Open in browser`** + **`Copy link`** buttons across `browser`, `asking`, and `code` states, always renders the code/redirect-URL input field immediately (with 1-click **`Paste`**, `Show`/`Hide` for secrets, and Enter/`Continue` submit) instead of hiding it behind a toggle, and adds **`Copy code`** on device-code flows.
  - Hardened Desktop daily usability & efficiency: restored all `press`/`btn`/`link` and popover/modal clicks (including split file tiles and virtualized chat transcript rows) with zero-flash dialogs, kept `TextArea` permanently mounted so mid-paragraph editing never jumps the caret during live streaming, persisted per-tab transcript scroll positions across live updates and workspace switches, restored the pane file-drop hover zone (`OnFileDragOver`), sized image thumbnail strips from actual bitmap aspect ratios (`b.Size()`), capped `telemetryLoader` at 24fps, and paused continuous animations inside off-center desaturated carousel cards.

- Concurrent-safe shared file pack & high-volume Mitosis stress coverage (`plugins/files`, `mitosis`, `mitosis/view`, `platforms/native/mitosis/daemon`):
  - Serialized `files.Pack` operations (`WriteFile`, `DeleteFile`, `Shareable`, `Removed`, `MergeShared`) with an internal mutex so concurrent local edits/deletes and background Mitosis sync rounds never lose delete tombstones or synced digests.

- Isolated Google Antigravity (`agy acp`) plugin & multi-executor session support (`plugins/antigravity`, `engine/agent.go`, `agent/assembly`, `cmd/orb`):
  - Added `plugins/antigravity` (`orb plugins enable antigravity`), driving the unmodified official `agy acp` binary over stdio JSON-RPC (100% compliant with Google Antigravity Terms Section 6: zero OAuth token extraction/storage, zero multi-account pooling/rotation, zero raw model proxy).
  - Dynamically discovers available models and per-model thinking tiers (`gemini-4-neon` with `low`/`medium`/`high`/`xhigh`, `gemini-4-carbon`, `gemini-4-hydrogen`, `gemini-4-argon`, `gemini-pro-orchestrator`), streams thoughts/text/tools/approvals/`plugins/activity` live process statuses and exact `1,048,576`-token context usage (`antigravity.context`, with deterministic fallback estimation), and stays fully portable across Orb ↔ Antigravity model switches via `<orb_session_handoff>` and pi-compatible session entries. Compiles and passes tests natively and in `js/wasm` + `wasip1/wasm` (accessible from Mobile & Web over Mitosis to any paired native machine with `agy`).
  - Upgraded `engine.Agent.SetSessionLoop` to support multiple claimed external session loops simultaneously so `claude-sessions`, `antigravity`, and native Orb models coexist cleanly inside the same conversation.

- Snappier live session sync & post-sleep recovery across Mitosis views (`mitosis/peers.go`, `mitosis/view/tab.go`, `mitosis/view/view.go`):
  - Resuming an app (`visible: false -> true`) or re-displaying an already-open tab (`show`, debounced at 1.5s, plus explicit `tab.sync`) now immediately cancels any wedged long-poll with zero backoff wait, clears stale reopen timers, runs a lightweight `conversation.describe` freshness check, and triggers a non-blocking 2-second `mitosis.ping` probe (`Peers.Probe`) so half-open post-Doze sockets reconnect in ~1–2s instead of 8–30s.
  - Detected Orb generation restarts (`Generation` change → immediate clean `snapshot()`) and session revision drift from other peers (`Revision` change → non-blocking `events.subscribe` drain with automatic snapshot fallback if the cursor returns empty).
  - Allowed asleep/idle tabs to re-read newer messages via `host.read` on resume even when older messages are already cached, so messages written from another device show up immediately without needing to send a prompt first.

## [0.32.0] - 2026-12-04

Upgrades Mitosis E2E sync vaults to hybrid post-quantum `X25519 + ML-KEM-768` sealing (using Go 1.27.4 stdlib `crypto/mlkem` with transparent v1 fallback during rolling upgrades), updates `tailcat` to `v0.8.0` and `tailscale.com` to `v1.106.4` (ML-KEM-768 hybrid WireGuard support), and refreshes all Go & Desktop (`mygo v0.11.1`, `modernc.org/sqlite v1.64.0`, `modelcontextprotocol/go-sdk v1.9.0`) dependencies.

- Post-quantum security & dependency refresh (`go.mod`, `platforms/desktop/go.mod`, `mitosis/sync.go`, `platforms/native/tailcat/tailcat.go`):
  - Upgraded `github.com/tailscale/tailcat` to `v0.8.0` and `tailscale.com` to `v1.106.4` (supporting Tailscale's hybrid WireGuard + ephemeral ML-KEM-768 handshake, with `ORB_TAILCAT_HYBRID=1` opt-in while preserving rolling compatibility with `v0.31.x` peers), Go toolchain to `1.27.4`, `mygo` to `v0.11.1`, `modernc.org/sqlite` to `v1.64.0`, `modelcontextprotocol/go-sdk` to `v1.9.0`, and refreshed `x/crypto`, `x/sys`, `x/net`, `x/image`, `x/term`, `x/text`, `aws-sdk-go-v2`, `goldmark`, and `x509roots/fallback`.
  - Upgraded Mitosis E2E sync vaults (`mitosis/sync.go`) to hybrid post-quantum **`X25519 + ML-KEM-768`** sealing (Go stdlib `crypto/mlkem` + `crypto/hkdf`, zero external dependencies, deterministic per-peer ML-KEM-768 key derivation advertised in signed peer records), automatically sealing hybrid v2 vaults once every recipient advertises ML-KEM-768 while transparently falling back to v1 for older peers during rolling upgrades.

## [0.31.2] - 2026-12-04

Switches Desktop, Web, and Android to the Bytesize 32×32 sharp miter/butt icon pack (plus custom Orb symbols), adds drag-to-reorder tabs directly from Overview tiles across Android/Web/Desktop, matches Desktop's file editor font to Orb's default monospace, suppresses duplicate `working…` cues during live activity, and adopts upstream pi 1.8.0 (`867444aa`).

- Replaced Feather icons across Desktop, Web, and Android with Bytesize Icons (MIT, 32×32 architectural grid, sharp `miter`/`butt` strokes) plus bespoke Orb glyphs on the same grid (Mitosis twin-cell `shared`, `terminal`, `split-h`, `split-v`, `grid`, `branch`, `keyboard`, `quote`), and added symbolic per-process glyphs (`eye` scout, `lightning` worker, `activity` job, `terminal` tool, `send` peer) in `LiveActivityBar` and the Command Palette.

- Drag-to-reorder tabs directly from Overview tiles across Android (long-press + drag with live animated swaps & haptic detents), Web (desktop drag-and-drop + mobile touch long-press drag), and Desktop (`mygo` card drag-and-drop synced with workspace order).
- Upstream parity target is pi 1.8.0 (`867444aa`).
- An opened session (`orb --session <path>`, `/resume`) now creates `/new`, `/fork` and `/clone` sessions in its cwd's default session directory instead of the opened file's folder, unless a custom session directory is set; a session resumed with "continue in current cwd" is no longer treated as stored in a custom `--session-dir`, and the resume hint gives the file path for a session opened from outside the session directory. Session directories are created with the first session file.
- Extensions can record usage the session's messages do not carry, such as a subagent's, with `pi.appendUsage({ kind, provider, model, usage, note })`; the footer and session stats count it, `/tree` hides it, and it never reaches the model. Usage entries written by pi (its cache warmer) keep their bytes.
- DeepSeek Flash gets mid-conversation system messages in place and keeps its cached prefix; DeepSeek V4 Pro gets one merged leading prompt.
- Bash commands under Git Bash and other `bash.exe` on Windows (not the WSL launchers) arrive whole: the command goes in `PI_BASH_COMMAND` instead of the command line, which cut commands longer than about 8 KB. `SHELL_COMMAND_ENV_VAR` is exported to extensions.
- OpenRouter's chat-completions image API is `openrouter-chat-images`; `openrouter-images` now names its `POST /images` endpoint.
- Retries cover Bedrock `Throttling error:`, `upstream SSE stream failed`, Gemini's `MALFORMED_RESPONSE` and Mistral's error stops, and the gateway wordings pi retries; OpenCode Go's `decoded body exceeds N bytes` triggers compaction instead of retries.
- Claude thinking signatures through OpenRouter or Bifrost are kept with their reasoning entry; Groq gets non-strict tools, so a model leaving out an optional argument is no longer rejected; Gemini-compatible hosts' URL-safe thought signatures are replayed; Codex WebSocket sessions no longer resend the whole history once the output limit shrinks. The `opencode` default model is `kimi-k3.1-pro`.
- Two prompts that reach an idle session at the same time start one run; the second is queued into it by its streaming behavior instead of failing.
- `/tree` branch summaries include the selected user or custom message, and selecting that message at the current leaf moves to its parent and puts its text in the editor.
- HTML export uses pi 1.8's templates: the session cost keeps its `$`, highlight.js is embedded unchanged, deep sessions and system messages render, and OSC 8 links in tool output become links.
- `orb auth print-api-key --model` without `--provider` finds keys from the environment or `models.json`.
- MCP: a process server that rejects `initialize`, or exits on it, is started once more and spoken to with the stateless revision 2026-07-28; `"protocol": "2026-07-28"` in `mcp.json` uses that revision with servers that speak both. Servers asking for roots get the session's directory.
- Shifted characters type in dialogs, search boxes and `/tree` search under xterm `modifyOtherKeys` and the Kitty keyboard protocol, and Shift+Backspace and Shift+Delete delete there as in the editor (now `tui.editor.deleteCharBackward` and `tui.editor.deleteCharForward` defaults). Prefilled fields open with the cursor after their text, and undo in dialogs that clear or prefill their input restores what was there.
- Quoted lists keep the quote color after the bullet, and HTML inside quotes takes the quote color.
- `@` file completion passes queries starting with `-` to `fd` as queries, not options.
- WSL is recognized from `WSL_INTEROP` too.
- Under GNU screen the TUI uses 256 colors even when an inherited `COLORTERM` advertises truecolor; `ORB_TRUE_COLOR=1` (or `0`) overrides the detection.
- When its terminal goes away (SIGHUP, or its input failing without one), interactive Orb aborts the turn, settles the session for extensions, and exits with 129 within five seconds instead of being killed or staying headless.

## [0.31.1] - 2026-12-03

Adds Ghostty-inspired zero-waste chrome, plugin-driven decomposed background processes (`Tab.Processes` via `plugins/activity`), canonical shortcuts & portable `ClientPrefs`, fast fuzzy file search (`host.fs.find` / `fs.find`) with `Tab` completion, live Markdown prompts, `⌘L` quote selection, Feather SVG icons, recurring version checks + macOS `Orb → Check for Updates…`, and prompt focus retention during live tool updates.

- Ghostty-inspired zero-waste chrome, plugin-driven decomposed background processes, and unified client actions/prefs (`plugins/activity`, `plugins/subagents`, `mitosis/view`, `cmd/orb`, `cmd/orb-worker`, Desktop, Web, Android):
  - `plugins/activity` now publishes live structured snapshots (`orb-activity-v1:`) to headless/Mitosis UIs (while keeping its TUI widget untouched), and `plugins/subagents` emits each parallel child's live tool step on its own activity record.
  - `mitosis/view` exposes decomposed `Tab.Processes` (individual parallel `scout`/`worker` agents, background `bash` jobs from `plugins/jobs`, active tools, and outgoing peer exchanges — with fallback decomposition for mixed-version peers so parallel subagents never collapse into `"scout, scout"`), canonical `State.Actions` (single source of truth for `?` shortcuts across clients), and flat portable `State.Prefs` (`app-prefs.json` + `prefs.set` intent for theme, font scale, auto-update, and unfocused split dim).
  - Removed the redundant 26px conversation `strip` below the Top Bar on Desktop and Web (relocating context `%`, tight quota `%`, and the `>_` terminal toggle cleanly into each pane's PromptBox footer) and hid the redundant 32px file editor header on clean text/code/Markdown files (showing it only when dirty, conflicted, media, or raw).
  - Added Ghostty-style subtle unfocused split dimming (`0.84` default opacity on inactive split panes), strict prompt focus restoration when overlays close, persistent font zoom on Desktop, and decomposed per-process `LiveActivityBar` rendering across Desktop, Web, and Android.

- Recurring version checks & in-app update encouragement across all clients (`mitosis/view`, Desktop, Android, Web):
  - Tightened `mitosis/view` release polling from 6h to 30m (2m retry when offline) and added an on-demand `version.check` intent.
  - Desktop now includes a native macOS `Orb → Check for Updates…` menu bar item (updating its label/badge when a new version is out), polls on startup / 30m / window focus, shows a quiet Top Bar `Update X.Y.Z` pill with a 24h dismiss snooze, and supports in-app macOS `.app` bundle download + SHA-256 verification + atomic swap & relaunch when desktop assets are attached (with clean CLI/Mitosis update + one-click release link fallback).
  - Android now queries GitHub directly on startup, every `ON_RESUME` (15m cooldown), and every 30m, replaces permanent update dismissal with a 12h snooze, and adds an explicit `Check for updates` / `Update to Orb X.Y.Z` action in the menu sheet.
  - Web now checks on startup, `visibilitychange`, and every 30m, surfaces an `Update X.Y.Z` pill in the Top Bar when connected peers are behind, and adds `Check for updates` to the `⌘K` palette.

- Fast fuzzy file search (`host.fs.find` / `fs.find`), `Tab` path completion, and file-first agent polish (`mitosis`, `mitosis/view`, `platforms/native/mitosis/daemon`, `platforms/worker/peer`, Desktop, Web, Android):
  - Added bounded `host.fs.find` RPC and unified `fs.find` view intent across local peers, remote Mitosis peers, and the Mitosis Shared File Pack (`scope: "shared"`), powering live fuzzy file search in `⌘T`/`Alt+T` Launcher and `⌘K`/`Ctrl+P` Palette plus `Tab` path autocompletion (longest common prefix + exact match) across all accessible files.
  - Auto-detected clickable file paths (with optional `:line` suffixes) inside agent prose and inline code spans to open files directly (with `⌥Click` / `⌥⇧Click` to split), and opened unknown/binary/raw files cleanly with metadata and external open/download actions.
  - Added live Markdown styling in the main prompt input (`**bold**`, `*italic*`, `` `code` ``, `# headings`, `> quotes`, `/commands`, `@paths`), `⌘L` / `Ctrl+L` to quote selected message text into the prompt box, and clean backtick-free, trimmed copying for code blocks and inline code expressions.
  - Standardized Feather vector SVG icons across Desktop, Web, and Android, enforced keyboard priority over stationary mouse hover in selectors (`⌘T` launcher, palette, picker, model selector), added a Ghostty-inspired filterable `?` / `⌘/` keyboard shortcuts sheet, and keyed Desktop's prompt container + conditional status/activity bars so live tool/loop updates never unfocus the prompt input.

## [0.31.0] - 2026-12-01

Introduces Arc-style split-inside-a-tab workspaces across Desktop and Web, a decentralized Mitosis Shared File Pack (`~/.orb/agent/shared/`, including automatic discovery of shared skills under `shared/skills/`), live remote & shared file/media/terminal tabs, inline conversation message editing with branch rotation, a `⌘T`/`Alt+T` launcher, keyboard-first selectors, `⌥Click` split shortcuts, and Desktop manual/auto-update controls.

- Arc-style split-inside-a-tab workspaces and minimal top/editor bars (`platforms/desktop`, `platforms/browser/web`, `platforms/android`):
  - Inverted the tiling model so splits live inside individual top-level tabs (`workspace` groups): splitting a conversation with a file or terminal keeps other top-level tabs unsplit and renders the split as one grouped pill divided into compact sub-tabs in a single window Top Bar (`[ ■ Refactor auth | ◆ todo.md × ]`).
  - Trimmed the Top Bar right controls to only `[Overview]` and `[Menu]`, made every text/code/Markdown file open directly editable with a single `32px` path + `Save` bar (no preview/edit gate, no duplicate filenames, badges, `Reload`, or duplicate `×`), pared the Chat strip down to minimal live status, compact context/quota, and `>_`, and removed active border coloring and uppercase eyebrow labels across Desktop, Web, and Android.
- Decentralized Mitosis Shared File Pack and shared skills discovery (`plugins/files`, `plugins/files/dirstore`, `agent/resources.go`, `mitosis/transport.go`, `platforms/native/mitosis/daemon`, `platforms/worker/peer`):
  - Added a low-level, pure-Go portable `files.Pack` sync class (`"files"`, implementing `EditableClass` + `RemovalClass`) with configurable size/file caps (default 16 MiB total / 4 MiB per file, optional `mitosis.filesMaxBytes`), per-path synced hash tracking (`SyncedStore`) for zero-write idempotent convergence, deterministic `.conflict-<hash>` sibling preservation on concurrent offline edits, and digest tombstones for removals. Backed by plain files in `~/.orb/agent/shared/` on native machines (with automatic skill discovery under `~/.orb/agent/shared/skills/`) and `DocumentStore` on browser tabs / Cloudflare Workers.
  - Added `host.fs.{list,read,write,delete}` RPCs (under `hostAllowed`) and unified `mitosis/view` intents `fs.{list,read,write,delete}` serving both live local/remote machine files and `machine: "mitosis"` shared pack files (with optimistic `expected_mod_time` conflict detection and atomic writes).
- Conversation message editing and branch rotation (`agent/mitosis`, `mitosis/mitosis.go`, `mitosis/view`, Desktop, Web, Android):
  - Added `session.edit` and `session.branch` RPCs + `edit`/`branch` view intents and additive `entry_id`/`branch`/`branches` metadata on user rows.
  - Edit any user message inline (click/double-click user bubble, right-click → Edit, or press `↑` on an empty prompt box on Desktop & Web) to fork a clean branch without losing the original conversation, and rotate between sibling branches with an inline `[‹] 2 / 3 [›]` switcher across Desktop, Web, and Android.
- Generalized workspace tabs, `⌘T` launcher, keyboard-first selectors, `⌥Click` splits, and Desktop updates (`platforms/desktop`, `platforms/browser/web`, `platforms/android`):
  - Desktop & Web tiling grids now host first-class `file:<machine>|<path>` tabs (direct code/text/Markdown editor with syntax highlighting & `⌘S` save, zoomable images, animated GIF/APNG & video playback) and standalone `term:<id>` terminals (local or remote Mitosis) alongside conversations; Android adds `FilesScreen` & `FileScreen` for browsing and editing local, remote, and Mitosis-shared files.
  - Added a centered `⌘T` (Desktop) / `Alt+T` (Web) New-Tab Launcher popup with fuzzy search, live file browsing, and shared-file creation; wired full `↑`/`↓`/`Enter`/`Esc` keyboard navigation in Model Selector, Picker, Explorer, Palette, and Launcher; added `⌥Click` / `⌥Enter` (right horizontal split) and `⌥⇧Click` / `⌥⇧Enter` (bottom vertical split) across `@file` tokens, tool paths, Home threads, Explorer, Palette, and Launcher.
  - Added manual & startup auto-update controls to Desktop (Settings → General + quiet Home update pill, updating CLI + Mitosis and rebuilding/installing the desktop app when available, with a persisted `auto_update` toggle).

## [0.30.3] - 2026-12-01

A major UI and usability pass across Android, Web, Desktop, and iOS: clickable links everywhere, faster cached progressive image loading with a swipeable gallery viewer, Teenage Engineering instrument-screen minimalism (calibrated contrast, 8 distinct switchable machine colors, monochrome telemetry loaders, no shimmer rail, content-first tab-ordered Overview tiles), mobile bottom-sheet model selector, wrapping folder pills, pane-wide file/image drag-and-drop and clipboard image paste, strict column wrapping for long unbroken URLs, type-to-focus, and French AZERTY `⌘'` tab shortcuts.

- Model selector bottom sheet, wrapping folders, pane-wide drag-and-drop / image paste, type-to-focus, and keyboard shortcuts (`platforms/browser/web`, `platforms/desktop`, `platforms/android`):
  - Reworked the model selector into a Teenage Engineering machined panel (and a true bottom sheet with drag handle on mobile), removing duplicate `"in use"` rows and adding recessed segmented tracks for machine switching and reasoning steps.
  - Replaced horizontal-scroll folder strips on Home with clean wrapping chip grids across Web, Android (`FlowRow`), and Desktop.
  - Added window/pane-wide file and image drag-and-drop with a drop-zone overlay, clipboard image paste (`⌘V`/`Ctrl+V`), and visual attachment chips with image thumbnails and 1-click removal on Web and Desktop (supporting sending files/images without text).
  - Added type-to-focus across Desktop, Web, and Android hardware keyboards while preserving `Shift+Arrow` tab switching and text selection.
  - Fixed French AZERTY `⌘'` (`KeyQuote`) and physical `CodeDigit1..CodeDigit9` tab shortcuts on Desktop.
- Strict column wrapping and transcript polish (`platforms/desktop`, `platforms/browser/web`, `platforms/android`, `platforms/apple`):
  - Constrained user bubbles, markdown blocks, code blocks, folded notes, and tool outputs (`MaxWidthPercent(100)` on Desktop, `overflow-wrap: anywhere` on Web) so long unbroken URLs and strings break cleanly inside the reading column instead of overflowing past its edge; linkified quoted/bracketed URLs across Desktop, Android, and iOS.
  - Replaced Desktop raw `›`/`⌄`/`×` action disclosure glyphs with crisp painted vector icons, tightened prompt box vertical spacing, and added subtle hairline borders on user bubbles.
- Teenage Engineering instrument-screen UI, 8 distinct switchable machine colors, monochrome telemetry loaders, and minimalist content-first Overview tiles (`mitosis/view`, `cmd/orb/app.go`, `cmd/orb-worker/mitosis_js.go`, Android, Web, Desktop, iOS):
  - Calibrated OP-1 Field warm bone light (`#ECEAE3`/`#1C1C19`) and OP-XY matte graphite dark (`#111211`/`#E5E3DD`) palettes, rationing color strictly to tiny 6px matte encoder-cap channel pips and genuine alerts (`Stop`, `asks`, >80% context) while keeping loaders, reasoning meters, progress bars, and card borders calm monochrome; removed the sweeping bottom shimmer rail (`ActivityRail`).
  - Replaced the duplicate forest-green peer hue with 8 distinct matte channel LEDs (`cobalt`, `emerald`, `amber`, `violet`, `cyan`, `magenta`, `tangerine`, `lime`), adding a persisted `hue` intent (`app-hues.json`) and a `"change color"` picker on every machine (including self) across all four clients.
  - Compacted Home's 2-column peer grid on mobile (Web and Android) so 8+ paired devices fit cleanly without crowding the screen, and trimmed filler subtitles and redundant header/summary rows.
  - Replaced blinking dots with a monochrome 4-bar harmonic `TelemetryLoader` (and 2×2 `MatrixPulse`) across all clients.
  - Made Overview tiles strictly follow tab order everywhere, stripped top header chrome, colored bars, and nested boxes so ~80% of each tile is live readable output, surfaced `tokens` / `context_window` telemetry in a single minimal footer line (`84k · 42%`), fixed Desktop Overview's top fade artifact, 90-char tail truncation, and background-tab interrupt hijack, and adapted mobile/desktop tile density to tab count.
- Clickable links across all clients (`platforms/android/.../ui/{Markdown,Chat}.kt`, `platforms/browser/web`, `platforms/desktop/chat.go`, `platforms/apple/.../Conversation.swift`): Markdown links (paragraphs, headings, lists, quotes, tables) and bare or quoted `http(s)://` URLs in user messages now open cleanly on tap on Android (`LinkAnnotation.Url` + safe `ACTION_VIEW`) as well as on Web, Desktop, and iOS.
- Faster progressive image loading and swipeable gallery viewer (`agent/tools/image.go`, `agent/mitosis/attachment.go`, Android, Web, Desktop, iOS): `ResizeImage` now stops encoding lower JPEG qualities once a candidate fits and uses fast pixel unpacking in `resizeLanczos3`; `Attachment` caches resized images with in-flight deduplication (16 MiB bound); every client displays cached `384px` thumbnails immediately while `2048px` upgrades (also fixing Web's `px: 0` → `64px` viewer bug and hardcoded `image/png` MIME type), prefetches adjacent images, and lets you navigate across all conversation images by swiping left/right (Android `HorizontalPager` + pinch/double-tap zoom, iOS paged `TabView`, Web touch swipe + arrow keys, Desktop arrow keys + prev/next) with an index counter.
- Android Home keyboard layout and reworked vector icons (`platforms/android/.../ui/{Home,Prompt,Icons}.kt` and call sites, plus Desktop `prompt.go`): moved Home's machine cards and header chips into the scrollable `LazyColumn`, fixed IME/navigation-bar double padding, and bounded the prompt input height with internal scrolling so `PromptBox` and its Send/Model/Where button row stay visible when the soft keyboard is up; replaced thin, off-center Unicode text glyphs (`↑`, `■`, `×`, `‹`, `›`, `⌄`, `>_`, `···`, `@`) with crisp, optically centered vector icons on Android and Desktop.

## [0.30.2] - 2026-11-30

Adds multi-account Anthropic Claude Pro/Max logins with plan limits and intra-provider round-robin, and enables the `wake` plugin by default across every built-in Orb host (native CLI/TUI, Mitosis daemon, Cloudflare Durable Object alarms, and browser tabs).

- Wake everywhere by default (`plugins/wake`, `agent/assembly`, `platforms/native/mitosis/daemon`, `cmd/orb`, `cmd/orb-worker`, `platforms/worker/deploy/worker.mjs`, `platforms/browser/web/peer.js`): `wake` (`schedule_wake`, `list_wakes`, `cancel_wake`) is now wired and enabled by default across every built-in Orb host while keeping the plugin pure and SDK embedders opt-in (`Options.Wake`). On native machines (Linux, macOS, Windows, Android, iOS, Desktop), the Mitosis daemon advances unrouted wakes in the shared `wake.json` store — delivering into open sessions (prompt or follow-up) and reopening closed ones via `host.launch` without stealing `orb chat`'s routed wakes — while standalone TUI, RPC, and ACP sessions deliver their own wakes in-process while open. On Cloudflare Workers, `wake` drives native Durable Object alarms (`storage.setAlarm` / `alarm()`) so evicted objects wake on schedule; in browser tabs it drives a single timer over IndexedDB. Disable anytime with `orb plugins disable wake` (`plugins.wake: false`) or `--no-extensions`.
- Several Claude Pro/Max logins: `orb login anthropic` (and the apps' sign-in) adds another Claude account beside the one already signed in instead of replacing it, each login is named by its Claude email and signing in again updates it rather than adding a duplicate, new sessions take turns on them, and their 5-hour and weekly limits (Sonnet and other per-model weeks included) show in the Providers view, `orb accounts`, the apps' accounts screens and the footer, where a turn that hits a limit offers the other Claude accounts. With Claude sessions on, your own Claude Code login takes its turn among the added Claude accounts when it is a different account, and choosing it (or any account) before a session's first turn is honoured.

## [0.30.1] - 2026-11-30

A stability pass across every client and layer: Android QR pairing works again (Play services' scanner module is fetched instead of failing), short invitation codes pair in every app, and about ninety bugs are fixed in Mitosis pairing and sync, memory compaction, account round-robin, the agent runtime and providers, and the Android, web, desktop, browser-tab and iOS clients.

- Android QR pairing: the scanner now asks Play services for its on-demand module (preloaded at install, downloaded on first use otherwise) instead of failing with "scanner unavailable"; Home's "+ pair device → scan QR code" opens the camera directly; a scanned code shows as its invitation card, an expired one says so at once, leaving Pair cancels the pairing, a join waits the code's full ten minutes, shared styled text and non-invitation QR codes are handled, and the phone rejoins Mitosis after an app update without being opened.
- Short invitation codes (`XXXX-XXXX-XXXX`) pasted in any app now pair, read through the relay; pasting `orb-mitosis:v1:` alone no longer crashes `orb app`, and a code followed by punctuation parses.
- Mitosis: Spread (`host.spread.info`/`host.spread.ssh`) is routed to the host again; remote calls get per-method time limits so a quiet OAuth sign-in poll, an SSH spread or an update no longer times out and drops the peer; joins and sign-ins cancelled or replaced mid-way stop on their machine; local-only sessions can no longer be read, archived or launched by peers; Orbs starting together on a fresh machine wait for one migration instead of failing; a member's change to a shared MCP server (switching it off) now reaches the group instead of reverting; `host.mcp.list` hides passwords in server URLs; archiving a running, not-yet-stored thread from Home works; join errors say what happened; and the Windows sync-efficiency test flake is fixed at its root.
- Memory: compaction takes its lease atomically (two processes no longer compact at once or duplicate summaries), view writes are compare-and-swap, the session no longer waits on the compactor's model calls, turns from other sessions or late syncs reach the view, profile edits beyond 200 entries no longer delete the rest, the v6→v7 migration keys v0.29 turns by their sync fingerprint, the view stays within its 8 KiB cap, a view written by v0.30.0 no longer takes summarized turns back after the upgrade, a torn journal line no longer breaks reads, and the removal v0.30 owners record under a profile entry's old v0.28 name no longer deletes that entry on any device.
- Accounts round-robin: a session whose pinned account is removed falls back to the selected one, choosing an account (even the selected one) re-pins running sessions, the Providers view shows the session's own account, and numeric-dotted loopback hosts (`127.1`, `0x7f.1`) never sync as public MCP servers.
- Crashes and hangs fixed: deeply nested streamed tool arguments, out-of-range pi-messages content indexes and oversized Codex WebSocket frames no longer crash Orb; a panicking sequential tool fails its run instead of wedging the agent; long SSE lines parse in linear time; a title, usage-limit offer or wake firing after its session was replaced no longer kills the process.
- Agent runtime: RPC `prompt`/`steer`/`follow_up` keep their send order, Escape cancels a running `!` command, Ctrl-C in `orb -p` kills the tool's processes, `/fork` opens on the latest message, and RPC clients now answer permission asks instead of a silent deny; an RPC prompt that waited its turn goes to the session current by then, and the plugins' guards against a replaced session no longer hide other panics.
- Browser tab peer: conversations started from the tab's UI start their plugins (memory view included), and stopping a turn during a `js` code-mode run stops it.
- Clients: Android approval prompts with long arguments keep their buttons on screen, double taps no longer answer two questions or add a server twice, MCP lists never show another machine's servers, the in-app update download survives leaving Home, the account in use can be chosen again, and a narrow phone keeps the terminal button; Desktop Spread lists SSH hosts with a `Port`, Home's model chip follows the target machine, the explorer shows only its machine's folders, update and join requests get the time they need, and slash commands are listed once; iOS Home no longer widens off-screen with a long machine name.

## [0.30.0] - 2026-11-29

Unified the `memory` plugin onto a single portable 4-method KV store (one SQLite `memory_records` table, zero-hardcoding version-aware compactor, 1-year scale hardening, cross-version Mitosis sync, and removal of `memtree`), added intra-provider multi-account Round-Robin, scoped the Live Activity bar strictly to the active thread, and added frictionless Settings → MCP server management with sliding toggles and remote OAuth sign-in across Desktop, Web, Android, and iOS.

- Frictionless cross-platform MCP server management (`plugins/mcp/`, `mitosis/transport.go`, `platforms/native/mitosis/daemon/host.go`, `mitosis/view/`, Desktop, Web, Android, and Apple iOS): added `host.mcp.{list,add,remove,toggle,logout}` daemon RPCs, `orb mcp login --json <server>` reusing Orb's native browser/Custom Tab + paste-URL OAuth login flow via `provider: "mcp:<name>"`, `/mcp` navigation, and a dedicated **Settings → MCP** screen with sliding toggle switches, quiet overflow/context menus, inline OAuth sign-in, and Remote URL / Local command + optional bearer token add form across Desktop, Web, Android, and iOS with immediate Mitosis sync.

- Intra-provider multi-account Round-Robin (`ai/auth/accounts/`, `cmd/orb/runtime.go`): added a local-only persisted rotation cursor (`NextAccount`, excluded from Mitosis sync) so new sessions on any multi-account provider (e.g. multiple `claude-sessions` or `openai-codex` accounts) automatically distribute across accounts within the same provider while staying sticky per session for prompt caching and honoring explicit manual account switches immediately.
- Active-thread-only Live Activity bar across Android, Desktop, Web, and iOS (`LiveActivity.kt`, `activity_bar.go`, `LiveActivityBar.svelte`, `LiveActivity.swift`): removed the duplicate drawer from Home and scoped the bar above the input field strictly to the active thread's own live tools, subagents, and pending inputs (hidden at `0px` when only the main thread is running or idle, never showing unrelated threads).
- Cross-version memory compatibility & 1-year scale hardening (`plugins/memory/`, `platforms/native/sqlite/sqlite.go`): SQLite schema v7 migration now preserves existing v4 (`memory_items`) and v6 (`memory_profile`/`memory_entries`) records into `memory_records` before dropping legacy tables; Mitosis `memory.Shared` wraps v0.30 payloads in a `syncEnvelope` (preventing v0.28 empty echoes) while transparently importing v0.28 flat items and v0.29 `ef/` entries with zero-write idempotency; compactor stays strictly on the session's provider with deterministic failover on non-streamable/403/429 providers (`SelectCompactorCandidates`), `SessionID` routing for `opencode-go`, interleaved multi-session grouping, aged leftover-turn rollup, O(N) `BuildView` hard-capping (15 ms / 130 KB at 15,000 turns), same-session-only context, and 420 B target ruler.

- Unified, portable, guardrailed `memory` plugin & removal of `memtree` (`plugins/memory/`, `platforms/native/sqlite/memory.go`, `cmd/orb/memory_cmd.go`): deleted the duplicate `plugins/memtree` plugin so `memory` is the single durable memory capability; replaced the 10-method store & 3 SQLite tables with a 4-method ordered KV `Store` (`Get`, `Put`, `Delete`, `Scan` + optional `BatchStore` and `Searcher`) backed by ONE single `memory_records` table (SQLite schema v7) and ultra-portable ~50-line JSON/Postgres/Mongo/KV adapters; moved to 1 turn entry per turn (`e/<ts-ulid>-<peer>`), session-coherent base-4 (`b=4`) summary tree with OptChat `ruler` + 2-try `| ← LIMIT` + deterministic extractive fallback, persisted `8 KiB` view with unbreakable hard cap, zero-hardcoding version-aware same-subscription auto compactor selection (`SelectCompactorModel`), hard guardrails (32 KiB/turn cap, 60 s loop dedup, 12 KiB compactor input cap, 6/min & 200/day & 500k tok/day rate limits, mono-writer `m/lease`, 429 exponential backoff + circuit breaker + interactive-429 pause, bounded 4 KiB `Changes()`, anti-prompt-injection tag escaping), and bounded <16 MiB Mitosis sync.

## [0.29.0] - 2026-11-29

Synced the upstream pi kernel to `v1.7.0`, added session archiving and controlled Mitosis visibility with zero new LLM tools, replaced `memory` in place with a minimal OptChat summary tree (one unified 3-action tool), shipped the collapsible Live Activity bar and subtle running-agent indicators across Android, Desktop, Web, and iOS, and added multi-channel Mitosis Spread, bottom-anchored Home, Desktop pinch-to-overview, floating Settings modal, and ranked fuzzy model search.

- Collapsible & expandable Live Activity bar across Android, Desktop, Web, and Apple iOS (`LiveActivityBar` / `liveActivityBar` / `LiveActivityBar.svelte`): hidden (`0px`) when idle so the app interface stays unchanged; collapses by default to one quiet hairline summary line (`3 running · 1 input · bash: …`) and expands cleanly in place with a `1px` left rail showing pending inputs, running agents, live tool/command processes with their inputs (and expandable live detail/steps, including live subagents), and unopened remote running agents with one-click jump/open.
- Subtle running-agent indicators across Android, Desktop, Web, and Apple iOS: added a razor-thin `1.5px` animated activity hairline (`ActivityRail` / `activityRail` / `.activity-rail`, respecting Reduce Motion) above the prompt/strip dock, on busy tabs (active and background), and on actively working MAGI peer cards; fixed Android and iOS conversations showing a blank tail or static `"ready"` while an agent is busy before text streams (`WorkingCue`); distinguished `"N working"` (pulsing) from idle `"N open"` (steady) on MAGI peer cards across all clients; highlighted live `"working"` Home rows and summary bars with subtle breathing LEDs; surfaced live step activity (`bash · running`, `analyzing diff…`) in the conversation strip; and fixed Web `VirtualTranscript` misclassifying active progress statuses as red alarms.

- OptChat-style `memory` plugin replacement (`plugins/memory/`, `plugins/memory/agent/`, `plugins/memory/extension/`, `plugins/memory/filestore/`, `platforms/native/sqlite/memory.go`, `cmd/orb/memory_cmd.go`): replaced the flat 4-tool memory plugin (`remember`/`recall`/`replace`/`forget`) cleanly in place with a two-layer OptChat engine — a tiny bounded `USER PROFILE` (1 375 chars) plus an immutable binary summary tree (`node(l, i)` at 512 B with 0-LLM free nodes, prompt-cache-stable batch-merge view defaulting to 24 KiB → 16 KiB under OptChat's age-due rule, and an async non-blocking background compactor using <= 15 context lines with cut-at-limit retries) — exposed through ONE single unified `memory` tool (`search`, `zoom`, `profile`), `/memory` slash commands, `orb memory` CLI (`status`, `view`, `compact`, `search`, `zoom`), SQLite schema v6 tables (`memory_entries`, `memory_nodes`, `memory_profile`), append-only JSONL/Document `filestore`, and idempotent zero-spam Mitosis `memory` sync.

- Session archiving & controlled Mitosis visibility with zero new LLM tools: added SQLite `local_only` visibility column (schema v5), `ArchiveSession`, `SetSessionLocalOnly`, `MatchSessions`, and `ArchiveMatching` under `platforms/native/sqlite/`; added `host.session.archive` RPC and `archived` / `local_only` filtering on `host.sessions` in the Mitosis daemon & `mitosis/transport.go`; added `do: "archive"` (immediately updating Home without reconnect) and `do: "threads.archived"` in `mitosis/view/`; added the `orb session` CLI (`list`, `archive`, `unarchive`, `private`, `--before`, `--cwd`, `--match`, `--dry-run`, `--json`); and added Archive/Unarchive + subtle Show archived toggles across Desktop (`platforms/desktop/`), Web (`platforms/browser/web/`), and Android (`platforms/android/`).

- Upstream pi kernel sync (`v1.5.2` → `v1.7.0`, commit `fb0fe823`): refreshed all upstream conformance fixtures (F1–F13) and the embedded JS extension SDK surface, added `Usage.imageOutput` / `cost.imageOutput` pricing, OpenAI Responses/Azure/Codex `function_call` `"status": "completed"` replay and Codex `developer` system-item prompt caching (`max_output_tokens`, `configuration_update` effort, 45-min WS reuse), Anthropic non-strict root `additionalProperties`/`$schema` preservation and `api.anthropic.com` message threads, Google/Vertex `@google/genai` 3.6.1 wire order, `compat.supportsStrictMode`, `xhigh` (`XHIGH`), unified Gemini 2.5 Flash-Lite budgets, prompt-block and finish-reason handling, `OnResponse` firing on 4xx/5xx retries, OpenAI Completions `api.openai.com`-scoped `developer` role default, `ant-ling`→`deepseek` thinking alias, Copilot `reasoning_opaque` replay, OpenRouter `native_finish_reason`, Bedrock `compat.supportsReasoningReplay` & Kimi K3.1/GLM 5.3 `reasoning_effort`, Mistral `compat.supportsStrictMode` default `false`, GitHub Copilot `availableClassifierModelIds`, Qwen Token Plan Team/Individual gateways and per-plan env vars, updated provider defaults (`gpt-6.2-sol`, `mistral-medium-latest`, `@cf/zai-org/glm-5.3`, `Ling-3.1-flash`, `qwen4-max`), expanded retryable provider errors and `request_too_large` overflow boundary check, `read` non-vision image note cleanup, `bash` `full_output_error` & trailing >50 KB line fix, `!!` exclusion from context token estimates, invalid `models.json` & no-model startup diagnostics in all modes, `--agent-dir <dir>` CLI flag, `notices.*` settings migration, extension UI `blockedKind`, aborted tool-batch error results, editor history deduplication, and `app.message.followUp` autocomplete confirmation.

- Mitosis profile-sync consistency & anti-spam hardening (`mitosis/sync.go`, `platforms/worker/store.go`, `platforms/native/sqlite/sqlite.go`): fixed a 250 ms Worker sync-spam loop on missing documents (`nil → nil` updates no longer fire `OnWrite`), skipped unnecessary SQLite write transactions on no-op `Document.Update`, fixed co-owner duplicate empty-vault publication (`null` vs `{}` version maps) with canonical digest comparison, and skipped idle `MergeShared` file-lock/SQLite work when both `incoming` and `removed` are empty.
- Frictionless multi-channel Mitosis Spread & minimalist bottom-anchored Home across Desktop, Web, Android, and CLI/TUI: added pure-Go `~/.ssh/config` host discovery, local LLM CLI detection (`claude`, `codex`, `opencode`, `pi`, `gemini`, `cursor`, `aider`), `host.spread.info` / `host.spread.ssh`, `orb mitosis spread <ssh-target>`, TUI `/mitosis` SSH spread, and upgraded Invite/Spread screens on Desktop, Web (`SpreadModal.svelte`), and Android with free `ssh …` input, 1-click `~/.ssh/config` host chips, shell install+join one-liners, browser Wasm links, detected LLM client handoff prompts, and QR codes; also reworked Home on Desktop, Web, and Android to a minimalist, bottom-anchored layout pinning `PromptBox` cleanly at the bottom (matching active conversations with zero vertical jump).
- Frictionless default-model toggle, direct `+ pair device` card, consistent machine hue squares, and resolved remote Mitosis updates across Desktop, Web, and Android: every model row now offers a 1-click `set default` action right inside the model picker (without switching the current conversation or closing the sheet); Home's Mitosis peer grid now always ends with a `+ pair device` card (Invite QR/command or Join code, plus singular `"1 folder"` fix); machine hue LED squares now appear consistently in `START ON` / `run on` pickers, Folder Explorer headers, and Settings machine chips; and remote `host.update` in `mitosis/view` now waits for the restarted peer to come back on the new version, reloads its `Version` on every reconnect (`machines.go`), and resolves cleanly in Desktop, Web, and Android instead of getting stuck on `"Mitosis restarting"`.
- Settings is now a floating centered modal over the live workspace in both Desktop (`platforms/desktop/app.go`, `settings.go`, `tiles.go`, `tabs.go`) and Web (`platforms/browser/web/src/App.svelte`, `Settings.svelte`), keeping split tiles and tabs untouched underneath (closes on backdrop click, `Esc`, or `⌘,`).
- Dismissable `PATTERN BLUE`, unified inline Provider & Account switching, and multi-line wrapping Mitosis peer tiles across Desktop, Web, Android, Apple, and TUI: `PATTERN BLUE` now offers a `×` dismiss button beside `stop` on all apps (auto-resetting on the next remote drive); Desktop (`modelSheet`), Web (`ModelDeck`), and Android (`ModelSheet`) now include provider filter pills with active account / tightest quota `%` right under search, 1-click inline account switching with remaining quota + reset time, and a direct `providers ›` / `+ sign in` jump, while TUI `/model` adds `ctrl+l` to jump straight into account/provider management plus separator-stripped & alias fuzzy search; and Mitosis peer tiles on Home now use larger multi-line wrapping grids (never horizontal scroll) with right-click / long-press menus (`browse folders`, `providers & accounts`, `plugins`, `rename`, `hide`/`unhide` with local toggle, and `forget`).
- Desktop app (`platforms/desktop/`) upgrade & Web/Android alignment: upgraded MyGo from `v0.7.4` to `v0.10.0`, added trackpad **pinch-to-overview** (`ui.InputZoom` spring-driven shrink with rounded corners & shadow into a full-screen live Agent Overview grid, also reachable via `⌘G`, titlebar grid button, and `⌘K`), fixed `Shift+←/→` tab switching to also work when the prompt box is focused and empty, fixed drag-to-reorder tabs in the tab bar (keeping split drop zones below the bar with a live insertion indicator and cross-tile docking), added contextual MAGI peer strip + inline recent folder scope pills on Home (syncing `a.target`, loading the peer’s default model/reasoning, and filtering latest threads), added live `"working…"` status in empty tabs and transcript tails (matching Web), de-boxed active tab chips and softened open-card/user-bubble styling, added `⌘R` / `Ctrl+R` tab rename, and upgraded the `⌘K` command palette with fuzzy multi-token ranking plus quick workspace/split/model/folder actions.
- Contextual Home prompt & ranked fuzzy LLM model search across Android, Web, and Desktop: tapping a peer in Home's MAGI strip now aims the Home prompt box at that peer and loads its default model/reasoning, inline folder scope chips let you filter threads and target `(peer, folder)` in one tap (with a live scoped `PromptBox` directly inside Android's `FolderScreen` and contextual placeholders like `Work in orb on MacBook Pro…`), and model search now ranks results with multi-token, separator-agnostic (`54`/`5.4`/`opus 55`), alias-aware (`oai`/`anth`/`gem`/`ds`), subsequence fuzzy matching (pressing Enter selects the #1 match on Web and Desktop).
- Consolidation & resilience pass: bounded 2s fail-open timeout on `builtin:memory`'s `BeforeAgentStart` delta load so SQLite contention never stalls a prompt, added SQLite `busy_timeout` / `journal_size_limit` pragma tests, added 16 zero-dependency `node:test` unit tests for `platforms/browser/web` and wired `make web-test` + `make desktop-test` into `Makefile` and CI, decomposed `agent/modes/interactive_components.go` (2,888 → 858 lines) into focused `tool_view.go`, `reasoning_view.go`, and `status_indicators.go` files, and added canonical `BlocksMarkdown` / `TableMarkdown` / `SpansMarkdown` serialization with round-trip tests in `mitosis/view/markdown.go`.

## [0.28.0] - 2026-11-26

Refined TUI, Web, Desktop, and Android interfaces with quiet tonal tool containment, copy-as-Markdown everywhere, Web recursive split tiling, interactive Android pinch-to-overview, and major Mitosis multiplayer & performance upgrades.

- Interactive two-finger pinch-to-overview on Android (`platforms/android/.../ui/Overview.kt`, `App.kt`): pinching inward on a conversation shrinks the page 1:1 with rounded card corners, hairline framing, and a haptic detent before handing off into the shared-element spring morph into Overview; pinching outward in Overview zooms back into the active conversation, while single-finger scrolling and horizontal tab swiping pass through untouched.
- Web UX polish (`platforms/browser/web/`): de-boxed borders across TopBar, pane strips, inline code, code blocks, tables, and tool trays (keeping the rounded 14px box on the main prompt composer, matched on Desktop), full-height whole-page scrolling per pane, clickable context-window gauge popover with `/compact` (matched on Desktop), type-to-focus without stealing focus on `Shift+←/→` tab switches, fixed terminal input passthrough in `TerminalDrawer` + `mock.js`, fixed optimistic tab closing, and fixed an infinite `$effect` crash in Settings → Providers (plus `untrack()` guards in `ActionItem` and `PromptBox`).
- Codex model catalog fallback (`ai/models/codex.go`): when a ChatGPT account returns slugs not present in Orb's builtin `openai-codex` list, `codexModels` now falls back to the first known `openai-codex` model as template instead of dropping them.
- Client text handling, copy-as-Markdown, keyboard navigation, and Web split-tiling parity: selecting any text, list, code block, or table in Desktop (`CopyData` + `.Unselectable()` chrome) or Web (`selectionToMarkdown` `oncopy` handler) copies clean Markdown directly (including GFM tables and omitting fences on partial code substrings); tables, code blocks, expanded tool trays, and full assistant messages offer one-click Markdown copy across Desktop, Web, and Android; `mitosis/view` drops terminal-only status marks (`status:mitosis` lone `○`) centrally; `Ctrl+R` session rename in TUI pre-fills the existing title; `Shift+←/→` switches tabs outside text inputs across Desktop and Web; and Web now has Desktop-aligned recursive split tiling (`tiles.js` + `TileTree.svelte`: horizontal/vertical splits up to 6 panes, draggable resize dividers with double-click equalize, directional drag-and-drop tab docking, per-tile zoom `⌘⇧↩`, `⌘/Alt+D` / `⇧D`, `⌘[ / ]`, and layout persistence).
- Refined tool, reasoning, and loading presentation across the TUI (`agent/modes/`) and apps (`mitosis/view/`, Desktop, Web, Android): settled tool rows and thoughts recede to quiet monochrome footnotes with right-aligned stats (`+N -M`, `N ln`, `× exit N`, `N tok`, elapsed time) instead of loud checkmarks or rainbow verbs; expanded groups, diffs, and reasoning share a low-contrast hairline left rail (`│`); expanded tool outputs and diffs sit in borderless tonal trays capped in height (12 lines with click-to-show-all in TUI, 260px scrollable trays in Desktop/Web/Android); file edits (`edit`/`write`) stay surfaced outside folded exploration runs with formatted commands/content instead of raw JSON; consecutive collapsed tools and thought-only blocks stack tightly without extra blank lines, and working/loading indicators keep the animated braille spinner (visible in all themes including `terminal`) paired with smooth text shimmer while keeping the boxed input chrome untouched.
- Added the organic **Mitosis topology map** (`platforms/browser/web/src/components/MitosisMap.svelte`, accessible from TopBar and Command Palette): maps the local nucleus, connected/offline peer machines on Ring 1, branching session buds on Ring 2, active subagent micro-spores, animated pulse spores on busy hyphae, and cross-branch multiplayer peer-to-peer message synapses with pan/zoom, `all`/`live` filter, and lineage hover highlighting.
- Multiplayer inter-agent message primitive (`agent/exchange`, `plugins/mitosisagents`, `mitosis/view`, TUI, Web, Desktop, Android, Apple): messages exchanged between Mitosis peers (`agents(action="send")` and incoming peer-prefixed messages, live and replayed) and local `subagent` delegations now project into one lightweight `exchange.Message` / `Row.Kind = "peer"` rail (`│ → / ← <who>` with quiet status, clean body, click-to-jump to peer tabs on Web/Desktop, and expandable subagent replies) without changing pi JSONL or wire schemas.
- Mitosis performance and network efficiency: coalesced `protocol.Write` into a single pooled write (halving TLS records/WebSocket frames and cutting relayed RPC writes by 75% and wire bytes by 49%), replaced `protocol.Validate`'s AST pass with a zero-allocation streaming JSON validator (0 B/op), replaced `Attachment.await`'s 100 ms polling loop with event-driven stream wakeups (85 ms → 26 µs avg latency), made `Attachment.stretch` O(N), and stripped redundant `turn_end`, `agent_end.messages`, and `system` prompt events from `events.subscribe` (cutting 1-turn event bandwidth by 95%).
- Fixed live `"working"` state across `mitosis/view` and the web app: tabs now inherit `busy` immediately when opened from a running instance, update `busy` directly from `agent_start`/`turn_start`/`message_*`/`tool_execution_*`/`agent_end` events and streaming `partial` snapshots without waiting for a separate `conversation.describe` round-trip, display a live `working…` indicator in `VirtualTranscript` (never falsely showing `ready` or a blank tail while working), and keep the status label unclipped in `ChatPane`'s strip. Tightened the web undo toast from 9 s to 3.2 s, auto-dismiss it on tab navigation, added a `×` dismiss button, and moved it cleanly to the bottom-right corner out of the prompt area.
- Unified Mitosis into one plugin and switch: removed the separate `mitosis-agent-calls` plugin and `/mitosis` → Advanced submenu so turning Mitosis on automatically provides the `agents` tool whenever another conversation is reachable (and hides it otherwise). The `agents` tool and `orb mitosis` CLI (`remote`, `shell`, `view`, `block`, `sync`, `trust`) now accept device names as well as peer IDs/prefixes, `orb mitosis remote` defaults empty/TTY stdin to `{}`, `/mitosis` and `orb mitosis status` show device names instead of raw fingerprints, `/mitosis` clearly shows `○ Off here` instead of `Mitosis on` when the background daemon runs without sharing the current session, and `orb mitosis start` / `service install` enable Mitosis for future sessions.
- Live model catalog refresh in browser/Worker runtimes (`cmd/orb-worker` + `platforms/worker`): `this tab` now refreshes `models-store.json` from `models.dev` and ChatGPT's live Codex models endpoint (relayed via connected Mitosis peers when CORS-blocked) on boot, credential sync, and model listing, and `Attachment.pulse()` now tracks model registry revisions so newly released models (such as `gpt-6.2-sol`) appear immediately in open tabs.
- Reliable message delivery & failure surfacing in `mitosis/view` + `agent/mitosis`: async `agent.call` operations (`prompt`, `steer`, `follow_up`, `session.model`, etc.) now carry human-readable error details on failed receipts, automatically re-describe and retry once on `stale_target`, cancel stale long-polls on session switches, show `"sending…"` while in flight, and surface preflight/auth/model/relay failures directly in the conversation instead of leaving the tab silently stuck on `"ready"`. Also eliminated a mutex/Wasm-await startup deadlock in `cmd/orb-worker`'s `mitosisPeer.open`.
- The browser page (`platforms/browser/web/`) is now a static Svelte 5 application built with Vite, styled with a unified teenage engineering (OP-1 field warm aluminum light / OP-XY matte-black dark) × Evangelion design system shared across Web, Desktop, Android and Apple (quiet architectural hairlines, microscopic 2px/3px machined chamfers, zero decorative chips, zero uppercase eyebrow labels, and crisp mechanical transitions). Heavy conversations stay flat in memory and smooth at 60 fps via dynamic-height transcript virtualization (182 DOM nodes and ~17 ms scroll/stream frames measured up to 10,000 rows in headless Chromium). Feature parity adds inline file attachments (drag/drop, picker and clipboard paste over Mitosis `do: "attach"`), interactive remote folder explorer (`host.dirs`), lazy-loaded remote terminal drawer (`@xterm/xterm` over `host.terminal.*`), Overview live session grid, side-by-side split view, remote `update` trigger, sync-now control, and TUI-aligned keyboard navigation across Web and Desktop (`Ctrl+P` / `⌘K` palette, layout-independent `Ctrl+M` model deck, `Shift+Tab` cycle reasoning, `Ctrl+O` expand/collapse tool outputs, `Ctrl+N`/`Ctrl+R`/`Ctrl+X`, and a global capture-phase `Esc` stack closing any overlay or aborting a running turn). Fixed message sending in browsers where `Notification.requestPermission()` returns `undefined` (Safari) and eliminated `state`/`reply` frame-ordering races when opening or starting conversations.

## [0.27.0] - 2026-11-20

One sync group is one set of machines: being in the group is enough to see and drive the conversations of every machine in it, a browser tab included, with no pairing code per machine, and leaving the group takes that access away at once. The default model, its reasoning and the plugin switches travel with the group too, and a member's change reaches every device in under a second.

- What a new conversation starts with travels with the sync group: the default model (with its provider, as one choice), its reasoning level (and each model's own), and each plugin's on/off switch (memory, titles, web search…). Change one on any device, the phone and a browser tab included, and every other device has it within a second; a device that cannot run the shared model starts on its own preferred one, and plugins tied to their device (Claude Code, permissions, Mitosis) keep their own switch. A change made on a non-owner device now reaches the group; before, its next round took the group's value back.
- A change on a sync group member reached its owner up to 7 s late when the owner had an offline device in its group: each change made the owner redial it and its next round waited for that dial to fail. A link that failed now waits its minute before the next try.
- Being a member of a Mitosis sync group is now enough to see and drive the conversations of every machine in the group without per-machine pairing codes: controller access (`agent.*` and `host.*`, equivalent to `FullGrant`) is derived live from current, unblocked group membership (so removing or blocking a member immediately revokes access, cancels open `events.subscribe` waits and closes channels/relayed streams, while direct pairings and 0.25/0.26 explicit grants keep working). Browser tabs (and any peer that cannot directly dial a member's locator) reach non-paired group members end to end through a connected member over a single-hop TLS stream relay (`stream.open`/`write`/`read`/`close`), so each target still authenticates and authorizes the tab's own PeerID directly. A device removed from the group says so (`not_a_peer`) instead of reporting its threads ended, and Home shows a member whose Orb predates group access as "update Orb" rather than available.

## [0.26.0] - 2026-11-20

The browser page is the apps' client: a tab lists every device of the group and their conversations, opens and continues them, and switches the accounts they share. Mitosis is finished for what moves between devices: provider accounts reach every device, a phone or app paired with `orb mitosis` joins the group, removals made on any device (a forgotten memory, a logout) reach the others instead of coming back, changes arrive in under a second, and a forgotten device leaves nothing behind.
- Removals made on a non-owner Mitosis member (forgetting a memory, logging out, removing a provider account or MCP server/login) now propagate to the sync group instead of coming back on the next round: each store records digest-only tombstones alongside its own data (so a fresh, offline or wiped device removes nothing and no secret or forgotten text stays on disk), members hand them in with the version they removed, and owners apply a removal only if the entry has not changed since.
- Native `remember`/`replace`/`forget` writes now wake the Mitosis daemon promptly (debounced), removing or forgetting a device drops its pairing, grant and group contact record on owners (and `orb mitosis prune` drops stale records for departed members), and opening a `#orb-mitosis:v1:…` pairing link in a browser tab already on the pairing page now triggers pairing via `hashchange`. An idle browser tab no longer rewrites its memory journal several times a second: a sync round that changes nothing no longer counts as a write that wakes the next round.
- Memory bounds (2,200 chars for MEMORY, 1,375 for USER PROFILE) now apply only to what is rendered into the system prompt (newest first, noting `(+N older memories · use recall to search)` when entries spill), not to storage: syncing memory across devices no longer blocks `remember` or `replace`, older entries stay searchable, replaceable and forgettable across the whole store, and a generous store cap (500 items / 64 KiB) refuses new writes with a clear message instead of evicting anything.
- Mitosis profile sync now shares named provider accounts (`accounts.json`, including extra accounts and display names, excluding local-only CLI directories such as Claude Code's) across native devices, Workers and browser tabs, and the browser tab's own Orb reads and switches them alongside `auth.json`. Browser tabs and Workers also publish their own display names in the sync group instead of appearing unnamed.
- Approving a pairing from an app or the TUI now admits the device to the sync group (`sync add`), joining from the TUI follows the inviter's sync group, `orb mitosis` PeerID prefixes match sync group members outside direct peers, and `orb mitosis sync` prints a readable summary on a terminal.
- Browser tab polish: Settings defaults to the active device, Providers and the model deck no longer block on slow quota fetches, `this tab` lists and switches its synced accounts and models, selecting a default model on Home no longer pops the deck back open, the deck supports arrow/Enter keys, pairing approval no longer resets sync state every 3 s or stalls without `auth.json` providers, and Settings > Mitosis shows the sync group, copies the tab's PeerID and pairs additional devices.
- The browser page is the same client as the desktop and Android apps (mitosis/view, now in the tab's Orb): Home lists every device of the group and every thread on them, newest first, a thread on another device opens and goes on from the tab, a new conversation starts on the device you pick, and the model deck lists the models of the Orb that runs the conversation. The model deck shows the model in use, the device's default and how each provider is paid (subscription or API key), then the account and the reasoning; every sheet closes on a click outside or Esc. The prompt box picks the device and folder a conversation starts in, steers or queues during a run, completes `/` commands and `@` files, and keeps a draft per conversation. Tabs and threads have their menus (rename, close with undo, delete), tabs drag into order, Ctrl+K goes anywhere, Settings shows and changes each device's providers, sign-ins and plugins, and a reload reopens the conversation you were in. Home reads a device's threads as soon as it connects rather than up to 20 s later, in every app.
- `@` file completion (TUI and the apps) skips node_modules, searches hidden files only when the query starts with a dot, and puts the shallowest of equal matches first: in a home folder, `@Docu` offers ~/Documents rather than caches, packages and backups.
- A second browser tab of the page offers "use here", which takes the tab's Orb over from the first, as WhatsApp Web does.
- `orb mitosis --browser` lets a tab at https://netapy.com/orb/ connect too: the page is the same as on GitHub Pages, but the device accepted only that origin, so a tab at netapy.com failed with "websocket: connection failed".
- A phone, iPhone or desktop app paired with `orb mitosis` now follows the inviter's sync group, as `orb mitosis join` and the browser tab already did: before, the owner listed it as a member but the app never joined, so it got none of the group's logins and memory and reached no other member.
- A conversation an ACP client (Zed, buzz-acp) or `orb chat` holds open now opens on every device as a terminal's does, followed live there and answering what you send from it: before, the apps and the browser tab said it was open in another Orb. A thread whose Orb let it go as you opened it now opens instead of failing, and only an Orb older than 0.23 still cannot be followed until it restarts.

## [0.25.0] - 2026-11-18

Orb runs in a browser tab as one of your devices, with every account they share: `orb mitosis --browser` opens the page at https://ordalietech.github.io/orb/ already paired but for the fingerprint, and the requests a browser refuses go through your devices. The page takes the apps' look, their Evangelion moments included, and holds heavy loads; an Orb's followers no longer cost its reply's length squared; MCP servers and their sign-ins travel with the sync group.

- MCP servers travel with the sync group, with their sign-ins: native devices share the global mcp.json's https servers and mcp-auth.json's OAuth grants for them, so one sign-in serves every device. Stdio servers, servers whose headers or client secret read `${VAR}` or `!command`, those signed in with an `orb login` account and those only one device can reach (http, localhost, a LAN or a Tailscale 100.x address) stay on their device; a grant travels without the endpoints it discovered, which each device finds again from the server's URL.

- Memory's journal no longer grows forever: every remember, replace and forget appended a line, so churn grew the file while what it held stayed under the tools' limits. Past 256 KiB, once it is four times what is live, a write rewrites it to the live items, in the file store and in the document a Worker or browser tab keeps.
- The browser page takes the desktop and Android apps' look and parts: their paper and ink in light and dark, Ubuntu Sans Mono, the tab bar, the prompt box with its model deck, inline tool lines, Settings (General, Providers, Plugins, Mitosis), and their Evangelion moments: the NEW SESSION title card, the context gauge, and the red interrupt in warning stripes where the questions plugin asks, one question at a time, each choice on its key. Pairing is the code `orb mitosis` shows and the fingerprint, and no longer stalls when the device admits the tab late. Code mode gives the tab's agent a `js` tool, run in a sandboxed worker that can't reach the page or its credentials, whose code calls the agent's other tools (`await tools.remember({…})`). The bring-your-own-key agent, the remote-control panel and the debug panel are gone.

- A browser tab uses every account its devices share: the requests the browser refuses, to APIs that send no CORS headers (ChatGPT, opencode, xAI's sign-in), go through an online device of the tab's group, to public HTTPS addresses only, following redirects to HTTPS only. `orb mitosis --browser` opens the page, now on GitHub Pages at https://ordalietech.github.io/orb/ with each release, at a link that pairs the tab by itself (the code rides after `#`, which never leaves the browser), and turns on, for good, the loopback listener the page reaches.

- An Orb's Mitosis stream no longer marshals the whole reply at every delta of it: a 330 KB reply in 41,000 deltas made 13 GB of JSON for its followers (134 s in a browser tab, 4 s now). The message streaming in goes out at most every 50 ms; its end carries it whole.
- The browser tab stays responsive under load: its Orb runs in a Web Worker, the reply streaming in is drawn once a frame and only its end, a long conversation reuses what it drew and lays out only what is on screen, a tool's input and output are drawn when opened (64 KiB at most), Stop stops within 0.1 s, and a reader scrolled up stays put.

- On a phone the page lays out as Android does: the questions' word at Android's height, Settings with back first and its pages in one scrolling row, no list of keys, and the context's percentage without its gauge. A question with several answers (`multi_select`) takes its choices ticked before send, and a command a plugin handles (`/tasks`) no longer leaves the page waiting on a turn.

- `make check` takes about half as long on a warm cache: each cross-build links only `cmd/orb`, and Wazero keeps the test binaries it compiled.

- `orb mitosis join` starts Mitosis before it reads a short code, so a daemon that can't start no longer uses up the code.

## [0.24.0] - 2026-11-17

Mitosis's unit is the agent, and a sync group lives on without any one device: several owners each admit devices and merge and seal the group's logins and memory, entry by entry, so turning one off stops nothing. Agents reach each other by name, and a message to an agent with no conversation named goes to its default one. The protocol changed: devices paired before must be paired again.

- Mitosis's unit is the agent: an agent directory with its identity, memory and tools, which peers address, discover, grant and name; a conversation is an address under it. A grant covers the whole agent (instance groups and selectors are gone), the `agents` tool lists conversations by agent and sends to an agent's default conversation when none is named, and `mitosis_call` targets an agent, then optionally a conversation. Peers talk `agent.describe`, `conversation.describe` and `agent.call`; with the protocol changed, devices must be paired again.

- A Mitosis sync group can have several owners, so it lives on when one goes: `orb mitosis sync promote <peer-id>` makes a member an owner (`demote` undoes it), and any owner adds, removes and blocks devices and merges and seals the group's logins and memory, with no owner treated apart. A device joins through any member (`sync join <peer-id>`) and leaves by removing itself. Groups made before must be made again: pair and join as at first.

- Mitosis no longer leaves a device relaying a WireGuard handshake every 5 s, for about 20 min, to each peer that dialled it and hung up: the dialler now acknowledges the close before its engine stops. At 64 devices, a sync group's owner relayed ~270 KiB/min this way after the members dialled it, and now relays nothing.

## [0.23.1] - 2026-11-17

Orb runs in a browser tab at netapy.com/orb: each release now ships its browser page, signed with the release key, and the tab joins your devices with the code `orb mitosis` prints.

- The browser page ships with each release (`orb_<version>_browser.tar.gz`, in the signed checksums), its wasm gzipped and its files under a directory named by version and digest, and netapy.com/orb serves the latest release's.

## [0.23.0] - 2026-11-17

Bridge becomes Mitosis, with no alias, and replicates a profile: `orb mitosis` on one machine, `orb mitosis join <code>` on another and one yes, and the new machine holds the profile's logins and memory, sealed to each device, and keeps them when the others are off. A browser tab or a Worker object can join too, over a serverless network measured up to 256 devices. Peers paired before must be paired again.

- Bridge is now Mitosis, everywhere and with no alias: `orb mitosis`, `/mitosis`, `ORB_MITOSIS_HOME`, the `mitosis` and `mitosis-agent-calls` plugins, the `mitosis_call` and `mitosis_agents` tools, the `orb-mitosis` service and the apps' pages. The protocol is renamed too (`orb-mitosis/1`, `orb-mitosis:v1:` invitations), and state lives in a new place, so peers paired before must be paired again: run `orb mitosis` on one device and `orb mitosis join <code>` on the other, and install the service again where it was installed.

- Replicating Orb to another machine takes one command on each and one yes: `orb mitosis` shows a short code (`04QK-GENS-BAJ34`, reached through a one-time Tailcat node, no server of ours), `orb mitosis join <code>` on the new machine pairs it, and once you confirm its fingerprint on the first it joins that machine's sync group, which the first device owns, and ends with a line like `fedora and box in sync, 2 devices`. `orb mitosis ssh user@host` does the same for a server, installing Orb there; it replaces `connect-ssh`. `orb mitosis --yes` lets an agent take the first device that claims the one-use code, and says which (fingerprint and name) so it can `block` it. Pairing no longer offers the systemd service (`orb mitosis service install` does), the QR code shows only where it fits with the code under it, `--help` on any subcommand prints help, a peer ID may be typed as an unambiguous prefix, `status` reads as a list on a terminal, and `start`, `stop` and `block` say what they did. Interrupting `orb mitosis` withdraws its invitation, and the service log keeps each start and stop. A browser tab joins with the same code's full form, which `orb mitosis` also prints for apps.

- Mitosis shares credentials across a profile's devices, sealed to each device's key so none is ever copied in the clear. `orb mitosis sync add <peer-id>` and `orb mitosis sync join <owner-peer-id>` manage the group by hand. Each round then hands this device's logins to the owner, who merges them into the group's set and seals it to every member, so devices that each hold a different provider end up with both, and keep them when the others are off. A login refreshed on any device replaces the older copies, a provider removed on the owner is removed everywhere, and a key that is a command (`!…`) is never shared. A running Orb offers a provider as soon as its credential arrives. `orb mitosis sync remove <peer-id>` or `orb mitosis block <peer-id>` on the owner keeps that device out of every later set, and the device then sees itself outside the group; a block also revokes its grants. A member leaves with `orb mitosis sync remove <owner-peer-id>`, and can then join or start another group, which is how a profile recovers from losing its owner. Native devices run a round on their own every 15 seconds and on each change; `orb mitosis sync` runs one at once, which is how a Worker object, which cannot dial, syncs. Sync shares credentials and memory: memory items merge by ID with the same rules, and each kind travels in a vault of its own, fetched by digest from any member that holds it, so a login refreshed does not resend the memory and a group is no longer bounded by its record's size.

- Mitosis networking scales: a sync group reconciles over about log2(n) links per device instead of with every member, exchanges only what the other side lacks, keeps one channel per pair, closes the Tailcat engines it no longer uses, and pings a channel only when it is quiet. Measured with 32 real devices on one machine: idle traffic per device 13 MB → 231 KB a minute, idle CPU 12 % → 0.4 %, a change reaching every member 8.7 → 0.2 s. The owner sits on the ring like any member (14 channels instead of 69 in a 70-device group), and a device pairs with up to 256 others. A device can now pair with more than eight others at once, and members find their owner again within about a second after it restarts.

- `orb --pi-files mitosis start` and `service install` now run the service on Pi files too, with the agent directory it was started with, instead of a native store of its own, so its devices share the auth.json and memory that Orb uses.

- Pairing or trusting a device on a profile other than `personal` no longer turns the `mitosis` plugin on, so later Orbs on that machine stop starting a second, unpaired `personal` Mitosis.

## [0.22.0] - 2026-11-15

Orb speaks Buzz itself and agents wake themselves: `orb chat buzz` makes a Buzz agent of one static `orb`, with no buzz-acp or Buzz binary, the `wake` plugin brings a prompt back later or on a schedule and holds the approvals no one can answer at the time, and the desktop opens Settings in a tile.

- Buzz is native: `orb chat buzz` speaks the relay's Nostr protocol itself, with no buzz-acp, Buzz CLI or Buzz Desktop binary, so a Buzz agent is one static `orb` on any platform Orb builds for. It hears its mentions in its channels (ones it is added to later included), its direct messages and Solo chats and every message of its `channels`, answers each in its thread (a direct message is one conversation), learns what a thread said before it was mentioned there, sees the images sent to it, and gets what was sent while it was down when it is back. `buzz_query` and `buzz_publish` read any event and publish any as the agent (messages elsewhere, reactions, edits, canvases), in chats and in turns started through the ACP socket alike. It shows online in Buzz, and never says twice what it already posted itself with `buzz_publish`. `respond_to` (owner-only, allowlist, anyone) now applies to direct messages too; `/stop`, `/new`, `/status` and `/compact` work on Buzz. Settings: `BUZZ_RESPOND_TO` and `BUZZ_CHANNELS` (agent file: `respond_to`, `allow`, `channels`), the allowlist in `ORB_CHAT_ALLOWED_SENDERS`, the profile in `BUZZ_NAME`, `BUZZ_ABOUT` and `BUZZ_AVATAR`; `BUZZ_ACP_*`, `ORB_BUZZ_*`, the agent file's `subscribe`, `kinds`, timeouts and heartbeat, sibling agents and `!shutdown` are gone.

- `orb chat setup buzz` onboards a Buzz agent in one command: it makes the agent's key, has its owner approve it (with their key here or a hidden prompt, or on their own machine with `--attest`, which prints the `--auth` to give back), publishes the owner's record and the agent's profile, and saves everything in the data directory's `buzz.env`, which `orb chat buzz` then reads, and which is also a `docker --env-file`. No membership of its own is needed on a closed relay. It replaces `platforms/agent/buzz-owner.py`. An agent can run it for itself: Orb's skill says so.

- The Buzz app plugin that makes Orb an agent type in Buzz 1.0 (one Orb session per thread or Solo chat, live steps, steering, usage, model and thinking per agent) now lives in the repository, in `chat/buzz/plugin`.

- The team agent image runs one process: no `sidecar` user, no Buzz `.deb`, no `nc`, about 30 MB smaller. Every `orb chat` serves its ACP socket when `ORB_ACP_SOCKET` is set, so scheduled turns work for any agent, Telegram-only ones included.

- An agent can wake itself later (the `wake` plugin, off by default, on for team agents): `schedule_wake` brings a prompt back into the conversation that scheduled it, once (`at`, `delay`) or on a cron schedule in a time zone, and `list_wakes` and `cancel_wake` manage them. A wake is delivered once, and one missed while the agent was down arrives once at restart. `orb chat` advances it, and an SDK host wires it with its own store (a file, a table, Redis: `wake.Store`, whose `Claim` keeps delivery once across replicas), clock and delivery, on a plain `engine.Agent` (`Tools`) as on an Orb session (`Extension`). It replaces the systemd timer of the agent image's docs.

- With `wake` on, a permission ask no one can answer now (a Buzz or chat conversation) is held instead of denied: the agent asks in the conversation, the user's next message approves it and the call runs, its result handed to the agent, or denies it, and without an answer in 30 minutes it does not run.

- ACP clients learn when an answer is final before its turn ends: after an assistant message that ends without a tool call, Orb sends `_session/answered` with its `sessionId`, right after the message's last chunk. A `claude-sessions` turn stays open while Claude's background tasks run, so buzz-acp can publish the answer at once and each later one as its own message.

- On the desktop, Settings is one menu that opens in the tile the keys act on, its tabs staying above it with a Settings tab of its own: its pages (General, Providers, Plugins, Bridge) listed at left beside the page shown, a provider or pairing opened from one staying under its entry; a tab clicked or Escape leaves it. A tab shown comes in with a slight slide from the side of the one it replaces, and ORB sits closer to the tabs than to the traffic lights. A pass after Emil Kowalski's design and motion guides: nothing a key does animates (tab and tile keys, ⌘K, the menu), a tab's content comes in under its bar while the bar stays still, presses repaint without rebuilding the view, dialogs leave with a fade, a second note replaces the first, tiles and a streaming transcript move on a spring; secondary text keeps 4.4:1 contrast, hover grounds show, labels read at 11 px, actions read as links, asleep cards stay legible, a plugin turned on shows a check, cut titles have their tooltip, an empty search or folder says so, deep paths keep their ends, the send button waits for text, and Linux spells Shift out. Choosing where to start (this computer, or a folder of a machine in the explorer, which leads back to the machines) no longer opens an empty tab: the prompt box shows the folder chosen, and the first message starts the conversation there. Providers lists the ready ones a line each and the others as a grid of names, and Home breathes: room above the title, an even rhythm between its parts, and the six open conversations that need a look first (all of them a click away).

- The Bridge lists a machine's folders to paired controllers (`host.dirs`, the apps' `dirs` intent): the folders in a folder, its home by default, without hidden ones, sorted, each marked when it is a git checkout, so an app picks where a conversation starts on any machine.

- In both apps, an edit opens on its diff, added lines in green and removed ones in red, and a subagent call shows each of its children's tool calls as they run and afterwards (the subagents plugin streams them and keeps them in the call's details). A file cited in a conversation running on another machine reaches that machine (`host.attach`, the apps' `attach` intent) instead of naming a path only this device has. An approval or question stops the world only once its conversation is on screen; out of sight its tab says it asks and Home that it needs you. On Android, choosing where a conversation runs no longer opens an empty tab: as on the desktop, it starts with its first message. On the desktop, Home's threads and Go to's have a menu to rename or delete them.

- On every app, the blue band saying a peer drives this machine shows on the conversation it drives only, rather than on all of this machine's (the view marks that tab `acting`).

- The iOS app builds again: its Home (every thread, pairing, and the box that starts a conversation on a paired machine) had gone with the Mac app's sidebar.

- Celld is no longer a target: the Worker host's self-hosted runtime is workerd, and `make worker-celld-dev`, `worker-e2e-celld` and `worker-e2e-bridge-celld` are gone.

- The `codex-sessions` plugin is gone: `orb --session <id>` opens Claude Code sessions only.

## [0.21.0] - 2026-11-11

Orb follows pi 1.5.2, and the apps grow: Orb for the desktop replaces the SwiftUI Mac app on macOS, Linux and Windows, the Android app shows every open conversation at once as live cards, both keep a default model per machine, and they start and run lighter.

- Orb for the desktop (`platforms/desktop`) replaces the SwiftUI Mac app, on macOS, Linux and Windows: Go drawn by MyGo's native UI, in the Android app's look, with a sidebar of the conversations open and every machine's threads, conversations tiled side by side or stacked as a tiling window manager does (⌘D, ⌘⇧D, ⌘W, ⌘[ ⌘], ⌘=, ⌘⇧↩ to zoom one, or dragging threads and tiles onto a tile's sides; tiles glide as the layout changes), providers, plugins and Bridge beside them, the pairing code as a QR code a phone photographs, and the terminal where a conversation runs under it (⌘J). `platforms/desktop/build.sh` packages each platform's app with its `orb`; `platforms/apple` now builds the iOS app only.

- The Android app's overview (the four squares by the menu) shows every open conversation at once as a live card: where it runs, its title, its state (red while it asks, stopped, or receding while asleep), the end of its transcript as it streams and its context; a tap grows a card into its conversation (and a conversation shrinks back into its card), a hold opens its menu, a swipe aside closes it.

- The apps keep a default model per machine, with its reasoning, on the desktop and on Android. Home shows the model a new conversation starts on, and its model sheet chooses the default and its reasoning ("default · this phone") before one runs; every model list tags the default, the models the machine's conversations use come first, a conversation whose model is not the default makes it so in one tap (with its reasoning level), and Providers opens with the default of that machine (this one or a paired one). A conversation's machine is chosen on Home only, on Android as on the desktop. `orb models --json` lists the models a new session can use with the default marked, each model's reasoning levels and the level a new session on it starts at; `orb models use <provider> <id> [level]` sets the default and that level, in `defaultThinkingLevel` (or the model's own entry in `modelThinkingLevels`, which wins when it exists), and the Bridge offers both to paired controllers (`host.models`, `host.models.use`).

- The desktop and Android apps went through a round of usage testing. In both, a reopened thread keeps its title instead of its folder's name, even reopened from a running Orb; a stopped turn says "stopped"; a message no Orb could take stays in the prompt box; inside a conversation the prompt asks "What next?"; and closing a conversation offers undo for a moment. A conversation whose Orb ended reads asleep everywhere (sidebar, tile, card, page) and shows its thread as it was, read from its machine (`host.read`) without waking its Orb, and an Orb of this machine put to sleep never reads offline. The system notifies only while the app is out of sight, and an answer finished then is counted and notified even when no conversation was followed.

- On the desktop, the tile layout comes back at launch, tiles keep a minimum size (240 high) and a split that would leave them too small says so, small tiles keep their prompt box to a line, and a zoom follows the tile you go to. Ctrl+W closes a tile and never its conversation, Ctrl+Tab or a tile bar's click moves to a tile and takes the keys to its prompt box, focus follows the tile a conversation is dropped in, and New session (+, ⌘N) opens beside the tiles watched rather than over one. ⌘K searches, sidebar search filters the open conversations too, and sidebar rows say which conversations work, ask or are out of sight. A tile has a menu, and replacing its conversation says it stays open in the sidebar; Escape leaves a settings screen; RUN ON no longer lists conversations already open; a queued message's note goes once it is sent; a wide table fades at the side it scrolls to; and a thread's menu asks before deleting it for good. A tile's hover buttons no longer push its terminal button, a drop or a terminal that has no room changes nothing or shows in place, the tile shortcuts that leave a terminal keep working in it, and a terminal shown in its conversation's place gives the place back when it closes.

- On Android, the tab strip follows the page shown, closing a tab shows its neighbour, a held tab opens its menu, tabs say stopped, Back returns to the overview a page was opened from, and the overview opens on the conversation shown. Home rows say working, stopped or asleep under a line of what runs, as the desktop sidebar does, and a held row opens the menu tabs have, with deleting a thread asked first. A waking page keeps its transcript in place, a failed tool says why on its own line, notifications read as plain text, and an update offered on Home can be dismissed.

- A Bridge at its eight launched Orbs ends the one quiet the longest to start another, instead of refusing until one idles out; such a conversation reads "asleep · a message wakes it", and only the six on screen seen last wake by themselves, so an overview of more no longer has them end each other in turn. A stop with no run going no longer writes `stale_target`.

- The apps start and run lighter. Bridge answers this machine's apps and Orbs before its relay is up, so an app started with no Bridge running shows its first state in about 40 ms instead of 400 ms or more, and `orb app` reads Home as the app starts rather than once it shows (Android's Home fills in about 320 ms instead of 430). A conversation Orb following a long thread idles at a few milliseconds of CPU a second instead of about 85, since its describes and long polls no longer copy or re-decode the whole transcript, and `orb app` stops resending Home on every streamed token (about 45 KB per turn instead of 600 KB). Every orb process starts faster by compiling its validation patterns on first use, an Orb opens a long thread faster (tool output strings decode about four times faster), a thread woken right as its Orb went to sleep opens at once instead of after 30 seconds, and an asleep conversation shows its thread as it was while its Orb starts (drawn about 180 ms after the tap instead of 340). The Android app's release build is minified and starts Orb alongside its first frame: it starts cold in about 280 ms instead of 480, holds about 35 MB at rest instead of 55, and drops no frames scrolling Home or a long conversation.

- The terminal UI takes a few of the apps' ideas: the footer shows the model's reasoning as small bars, one per level, lit up to the current one; what is left of the plan window nearest its end once under a quarter (`5h 18% left`, red under a tenth); and, when other Orbs on this machine's Bridge ask or work, `1 asks · 2 working`. A permission approval or a plugin's question is edged in red, and `/model` lists the current model and the machine's default first, the default tagged `default`.

- Orb follows pi 1.5.2 (`UPSTREAM.lock`). Streamed tool calls and Anthropic and Bedrock blocks no longer carry `partialJson`, `partialArgs`, `streamIndex`, `index` or `redactedChunks` in events or failed-stream transcripts, and usage costs record `totalFromProvider` (false for a catalog estimate; a sum is provider-reported only when every part is), as pi 1.5 writes them.

- OpenRouter's billed cost is the turn total only with its full accounting: a BYOK key adds the upstream inference cost, and a response without `is_byok` keeps the catalog estimate. Claude through OpenRouter's Anthropic Messages endpoint gets it too.

- GPT-6.1 Terra and other models with `supportsMidConvoEffort` on OpenAI Responses change thinking level mid-conversation through `configuration_update` items, so the prompt cache survives the change; Sign in with ChatGPT keeps sending `reasoning.effort`.

- Claude sessions with a system update followed by an empty or reasoning-only reply no longer fail with `role 'system' must precede an 'assistant' message`, and managed effort sends a fixed `low` top-level effort, which organizations capping effort below `high` accept.

- Bedrock retries once with preferred-strict tools sent non-strict when Claude's strict tool limits are exceeded, Gemini receives string and number `const` as single-value enums, Z.ai usage-limit errors (code 1308) are no longer retried, and LiteLLM's `ContextWindowExceededError` counts as a context overflow.

- `tool_search` ranks a tool whose name answers the query above tools that only mention its words, matches words outside ASCII, and stops long server instructions from lowering a server's tools.

- `/resume` search matches session names and working directories fuzzily but ids and message text only exactly, and `/model` search prefers a contiguous match.

- Setting the same active tools in a new order no longer rewrites the system prompt; newly activated tools are appended. `/tree` branch summaries reason at the session's thinking level.

- A saved "Do not trust" decision holds for projects without trust-requiring resources, a failed session write no longer leaves an entry in memory that later entries point to, `grep` context lines stay aligned with ripgrep in files with a lone carriage return, resized images use JPEG when it is smaller than PNG, and `--model` accepts provider ids containing `/`.

- The default models are pi 1.5.2's: `claude-opus-5-5` for `anthropic` and `amazon-bedrock`, `gpt-6.1-sol` for `openai`, `azure` and `github-copilot`, `gemini-4-argon` for `google` and `google-vertex`, `muse-spark-1.3` for `meta`, Kimi K2.7 Code where Kimi K2.6 was. The provider "OpenAI Codex (legacy)" is "OpenAI Codex" again. The default system prompt and the skills instructions use pi 1.5's tighter wording.

- Extensions importing `Type`, `Static` or `StringEnum` from `@earendil-works/pi-ai` load as they do in pi 1.5, where pi-ai itself no longer re-exports TypeBox.

- The built-in model catalog follows pi 1.5.2's catalog rules and is built from the models.dev v2 catalog of 2026-11-02, which runtime refreshes now fetch too (`https://models.dev/experimental/v2.0/api.json`). It lists Claude Fable 5.2, Qwen Token Plan Individual on the China endpoint (`qwen-token-plan-individual-cn`, `QWEN_TOKEN_PLAN_CN_API_KEY`), GLM 5.3 on both Individual plans, GPT-6.1 Terra for `openai`, `azure` and `openai-codex`, Kimi K3.1 Pro for `kimi-coding` and Moonshot, and DeepSeek V4 Pro for `azure`; OpenCode models use the endpoint models.dev lists for their protocol (`https://opencode.ai/inference/anthropic` for Claude); GPT-5.4 and GPT-5.5 no longer offer tool search or `additional_tools`. Models models.dev dropped or deprecated since July are gone, among them `anthropic` Claude Opus 4.1, `openai` `gpt-5.2-chat-latest` and `gpt-5.3-chat-latest`, Moonshot Kimi K2.5 and the K2 previews, Xiaomi MiMo V2.5, and GitHub Copilot's GPT-5.4, GPT-5.5 and Claude Opus 4.5 to 4.7.

- Tool arguments are validated as pi 1.5 does with pi-schema, for Orb's tools and MCP tools alike: TypeBox's conversions run before Ajv-style coercion (a single value becomes a one-item array, `"3.5"` the integer 3, `"TRUE"` true, `null` for a required string `"null"`), standard formats such as `uri`, `date-time` and `email` are checked, a `$ref` that names nothing rejects only the values at its place, a `$ref` cycle that never consumes the value fails the call with `Maximum call stack size exceeded` instead of crashing the process, and errors read `- edits.0.oldText: missing` or `- limit: expected number, got string`.

- Claude on the Anthropic API sends only the new messages of each turn (Anthropic message threads) and falls back to the full request when the conversation changed, after a compaction or a tool list change; `compat.supportsMessageThreads` in `models.json` turns it on for a gateway that forwards `thread`, or off. Once Claude rejects a session's strict tools for exceeding its limits, later turns send them non-strict at once instead of paying a rejected request each turn (Anthropic and Bedrock), and tool schemas sent non-strict keep their `$defs`, so MCP tools that share definitions get the arguments they declare.

- Requests leave 15% of the estimated input unused in the output limit, and ask for 32,768 output tokens at most near a full window: OpenRouter no longer refuses them as too long, which Orb took for a context overflow and answered by compacting. A provider stream cut off after the reply began is retried. OpenAI Responses sends the documented `session-id` header, Azure's GPT-6 models have their 1,050,000-token window and long-context prices, Claude Sonnet 5 receives no temperature, and OpenCode's Claude 5.5, Opus 5 and Fable 5.1 no longer fail after a tool or prompt change.

- OpenAI-compatible requests leave `tools` out instead of sending `"tools": []` once every tool is off in a session that used some, which vLLM 0.20 and LiteLLM refused; `compat.requiresToolsWithToolHistory` keeps it for a proxy that needs it. `compat.promptCacheKeyMode` (`auto`, `enabled`, `disabled`) and `compat.requiresNonNullAssistantContent` are new beside it.

- `edit` keeps the line endings of the lines it does not change in files that mix CRLF, LF or lone CR, and diffs only around the change. `read` streams the file and keeps the lines it shows, and `grep` takes its context lines from ripgrep, so neither runs out of memory on a large file. `grep`'s `glob` is relative to `path` and ignores a leading `./`; `grep` and `find` no longer announce the limit when exactly `limit` results exist, and a limit below 1 means 1 in `find` and `ls`. On Windows `find` accepts `src\**\*.ts`, and path patterns match the same with every fd. A truncated `grep` line no longer cuts an emoji in half, and `bash` says when a command had already exited, and with what code, if a background process it started held its output until the timeout.

- MCP: `tool_search` finds a tool by the property names and descriptions its schema keeps under `$defs`; SSE replies with CR-only line endings are read; oversized replies and error bodies are cut off instead of read whole; the children of a stdio server end with it (not on Windows); a failed token refresh no longer registers a new client or breaks a sign-in in progress.

- When a session's directory no longer exists, Orb offers Continue (in the current directory, asked again next time), Fork (a new session in the current directory, the original kept) or Cancel, for `--session`, `--resume`, `/resume`, `/import` and an extension's session switch; a declined `/import` leaves no copy behind.

- Quitting during a tool call records the tool's aborted result before extensions shut down, and quitting while an OAuth or MCP token refresh runs waits for the new token to be saved, so the login is not lost; two Orbs reaching one `auth.json` through a symlink no longer refresh the same token at once. Steering and follow-up messages with images leave the queue once delivered, and their images are resized like a prompt's. After `/tree` moves to before a `/thinking` change, the next prompt records the level in use. A reload during a response or a compaction asks to wait, a prompt and a move in the session tree no longer overlap, and model cycling reaches the only model in scope and starts at the first scoped model from outside the scope.

- Prompt template arguments keep an apostrophe inside a word (`doesn't`), keep a quote that never closes as text, and take `\"` inside `"..."` as a quote.

- RPC mode shuts down at once when an extension calls `ctx.shutdown()` while idle; a signal or the end of stdin during a shutdown no longer cuts its cleanup short, and a second signal exits at once, in print mode too.

- Terminal UI: deleting a paste marker no longer corrupts the markers after it, and pasted text survives an editor switch, an extension's custom UI and queued messages coming back to the editor; Alt+Enter sends pasted text and attached images as Enter does. `/reload` and session switches close every extension overlay, hidden ones included. `!` and `!!` output shows its truncation notice and full-output file and starts in the current Ctrl+O state. Markdown hides HTML comments, Ctrl+V pastes clipboard images or text on Windows and WSL (Alt+V too) and text everywhere when the clipboard holds no image, Alacritty links work without `TERM_PROGRAM`, the scrollbar no longer erases part of an inline image, and Dart, Nix, Groovy and Gradle files are highlighted. The footer reads the branch from `.git/HEAD` instead of running git.

- The apps count an answer that finished out of sight as unread even when their check on the conversation landed in the middle of the turn.

- Orb builds with Go 1.27.3, which MyGo, under the desktop app, requires. On Windows, Claude Sessions no longer end whatever process took the PID of a Claude host that had already exited.

- An extension host restarted after a crash runs each `pi.on()` handler once, not twice; a custom message whose content is a list of blocks shows its text instead of Go map syntax; copying to the clipboard on Linux no longer waits on the helper that keeps serving the selection; a nested tool call aborted while it waits its turn ends for the clients watching it; and a session's end releases the request it left cached for Chat Completions and its Codex WebSocket fallback.

- A package range such as `>1.2` no longer matches the prereleases npm rejects (`1.3.0-alpha`), and installing an npm package refuses a name that would leave the install root, as removing one already did. `orb --help` lists `--bridge`, `--instance`, `--no-tools` and `--no-builtin-tools`.

- Permissions: a bash command no longer reaches a path a deny rule protects through a shell glob (`cat /etc/sha*`) or brace expansion: globs are expanded against the file system before the rules are matched, and braces need approval like other shell syntax.

- `!` commands and the RPC and Bridge `bash` command strip ANSI escapes, carriage returns and control characters from the output they stream and record, and keep a multibyte character split across two reads whole, as pi does.

- Remote control of an Orb no longer stops for good once its operation ledger fills: the oldest finished operations are dropped instead, and an invitation or join asked right as Bridge starts waits for its relay address instead of failing with `unavailable`. Compaction no longer summarizes an empty conversation when the newest message alone exceeds the summary budget, an ACP client loading a thread already open on its connection reuses it instead of starting a second runtime on the session, parallel tool calls in an ACP session no longer crash on concurrent `tool_call_update` tracking (and a panic inside a parallel tool worker fails its run instead of exiting the process), a Claude Sessions turn no longer hangs after the previous host was stopped while still streaming, and neither an Orb that hides its environment (a team agent, `orb chat --tools`) nor one that is exiting blocks another Orb's one-time storage migration.

- Extensions: cancelling a delegated `user_bash` command, an OAuth refresh or a provider login aborts the signal the extension was given, `pi.on()` returns its unsubscribe function as in pi, a skill that cannot be read when invoked is reported as an extension error instead of being ignored, and the model catalog is sent to the extension host only when it changed rather than on every callback. `/share` says that sharing as a gist is unavailable and where it wrote the HTML export.

- `orb chat` runs several webhook platforms at once (`orb chat slack teams`) from one server, each at `/<platform>`; `ORB_CHAT_PATH` applies only when one webhook platform runs. It prints adapter and processor diagnostics (dropped messages, failing polls, rejected webhook tokens) to stderr, and `orb --pi-files chat` refuses a second gateway on the same data directory as the native path did.

- Providers: Google Vertex with application default credentials reuses its access token across requests, Amazon Bedrock reuses its connections through a proxy and the credentials of the AWS default chain, the OpenAI Codex WebSocket goes through a caller's HTTP client as its SSE requests do, an Azure OpenAI stop such as a content filter shows the provider's reason instead of "An unknown error occurred", and `orb models` and `orb login --json` include accounts stored in `accounts.json` and enabled Claude Sessions models. On Windows, an environment override for an MCP server or a tool replaces the inherited variable whatever its case (`PATH` over `Path`).

- Removed, as shims for earlier Orb: Bridge no longer replaces a daemon that predates full-access grants, `orb-agent` no longer moves an `auth.json` left in `config/` to `secrets/`, and a regular-file `.lock` left by an old Orb is no longer reclaimed.

## [0.20.0] - 2026-11-01

Orb follows pi 1.4.0, and strict tool sampling keeps schemas built from `$ref` and `$defs`: messages, tool results and settled runs record their duration and outcome as pi 1.4 writes them, the Azure OpenAI provider is now `azure`, and a Claude session's native tools get the environment Orb's own tools get.

- Strict tool sampling keeps schemas that use `$ref` with `$defs` or `definitions` (Pydantic and Zod output): their definitions are made strict too, where pi sent such tools non-strict. Only a `$ref` outside the schema still falls back.

- A Claude session's native tools get the environment Orb's own tools get: an agent's credentials stay out of them when `ORB_TOOL_ENV` is set, and `buzz` from Claude's shell posts through the agent instead of failing with "this shell is not inside an orb chat buzz agent".

- The browser build no longer freezes when the browser reports a WebSocket error while a Bridge connection is closing: it carries the stream on the Worker's `SocketConn` instead of coder/websocket, whose browser client deadlocked every callback in that case.

- A command's last output is no longer dropped when the machine is busy: the 100 ms exit grace closed the pipes while the shell's final bytes were still unread (a background job then reported "did not start").

- `platforms/agent/buzz-owner.py` publishes the owner's record to a relay behind Cloudflare, which refused it with error 1010 because of urllib's default User-Agent.

- Orb follows pi 1.4.0 (`UPSTREAM.lock`). Assistant messages and tool results record how long they took as `durationMs`, as do `tool_execution_end` events, and `agent_settled` says whether the run was `aborted`; a session written by pi 1.4 and one written by Orb read the same either way.

- The provider `azure-openai-responses` is now `azure`, as in pi 1.0.3: rename its key in `auth.json`, `models.json` and `settings.json` (`defaultProvider`, `enabledModels`, `modelThinkingLevels`). `kimi-coding` speaks Chat Completions at `https://api.kimi.com/coding/v1` (pi 1.3.0): a `models.json` base URL override for it must now end in `/v1`.

- A model or caller header can override Codex's `originator` and `User-Agent`; prompt-length pricing tiers reach every models.dev provider and OpenRouter's overrides, and OpenRouter's negative placeholder prices count as zero; Together's DeepSeek V4 Pro keeps its thinking levels under its new id; an empty `--model` pattern matches nothing; a tool hidden by `prepareLoadout` no longer appears in the prompt's tool list, rules or skills hint, and extensions see `hiddenTools` in `systemPromptOptions` (pi 1.0.2 to 1.4.0). Output limits assume 3.5 characters per token instead of 4, and Cloudflare AI Gateway's Claude models use dashed ids (`claude-opus-5-5`).

## [0.19.13] - 2026-10-24

Orb as a first-class Buzz agent behind buzz-acp, and conversations that follow you across Orbs: ACP clients steer a running turn instead of cancelling it, a Claude conversation survives a cancelled command, a launched Claude model offers its reasoning levels, a conversation another Orb holds opens live, and messages sent as a turn ends are answered.

- A Claude model given to `--model` by its alias or by the model it resolves to (`opus`, `claude-opus-5-5`) is the catalog's, so its reasoning levels apply and ACP clients see them from `session/new`; an ACP client also finds the current model among the model options, and selecting it again succeeds.

- ACP clients can steer a running turn: Orb advertises `_meta.steering.supported` and answers `_session/steering`, as claude-agent-acp and codex-acp do, so buzz-acp hands a message sent mid-turn to the turn instead of cancelling it and sending both again.

- A Claude conversation cancelled while Claude ran a command or waited on a background task answers its next message instead of failing it with "No message found with message.uuid": the cancelled host finishes exiting before the next one resumes, and Orb points Claude's transcript back at its own branch whenever it drifted.

- A message sent while a turn ends is answered instead of waiting in the queue: a run ends only once its queue is empty, Claude and Codex sessions included, and what arrives as it settles is the next turn. Alt+Enter on an idle session starts the turn, and a message queued behind one that cannot run (no API key) comes back to the editor.

- A conversation already open in another Orb on the machine opens anyway: `orb --session`, `/resume` and the session picker show it live from the Orb holding it, tool calls included, and what you send there runs in that Orb (queued during a turn); once that Orb closes, the conversation opens in yours. The apps open it too, without the bridge plugin on in the Orb holding it, which comes on Bridge for them as an Orb the Bridge starts would.

- The apps reopen a conversation whose Orb ended over there (its machine restarts the Orbs it started when you change their plugins) instead of leaving it stuck on `not_found` and dropping what you send; they draw a task list as the task in progress and how far it got, several tool calls of one message in the order made, and a background job's end once.

- The Mac app draws what Orb sends as soon as it arrives: a short update (a state change, a brief answer) could sit unread until more output came.

- The apps show what plugins show beside a conversation, as the terminal does: the task list, statuses such as memtree's summarizing, and the last notice (an MCP server that failed to start) until the next turn.

## [0.19.12] - 2026-10-22

Fixes from pi 1.4.0 and a first TUI polish: more transient failures are retried and an HTTP 413 compacts, the prompt cache survives tool changes, a resumed or `/tree`-switched branch keeps exactly its tools, summaries use the model's output limit, extension dialogs stack, approvals and questions open as giant title cards, and Orb calls you back when a turn ends while you are away.

- The bundled `anthropic` catalog lists Claude Haiku 5.5, Sonnet 5.5, Opus 5.5 and Fable 5.1, so an embedder that never refreshes from models.dev finds them.

- More transient failures are retried: Codex CLI proxies' "stream disconnected before completion", gateways' upstream request and stream failures, and a failed Google Vertex token refresh; a 429 or 5xx inside a request id or byte count no longer counts, and a ChatGPT Business workspace usage limit is final. HTTP 413 from any provider is a context overflow, so a GitHub Copilot request with many images compacts and retries (pi 1.4.0).

- Tool output of whitespace only, such as bash's bare `\r\n`, no longer gets a 400 from OpenAI or Google; `grep` runs `rg --no-config`, so a `RIPGREP_CONFIG_PATH` cannot turn regex searches literal; `@` file completion finds paths with `[` or `(`; an `mcp.json` starting with a UTF-8 BOM loads (pi 1.4.0).

- `openai-codex` drops GPT-5.5 and GPT-5.3 Codex Spark, which always fail for ChatGPT accounts; providers' default models follow pi 1.4.0 (Codex and Copilot on GPT-6.1 Sol, xAI on Grok 4.7, Z.ai on GLM-5.3, Xiaomi on MiMo-V2.6 Pro, among others); Grok 4.3 and 4.5 offer `xhigh` (pi 1.4.0).

- Compaction and branch summaries use the model's output limit instead of a fixed share of `compaction.reserveTokens`, so long reasoning no longer cuts them off; `/compact <instructions>` reaches the summary of a split turn's start too (pi 1.4.0).

- A resumed session keeps the tools its branch turned off, before a compaction too, and turns on extension tools installed since, which the branch never mentioned; `/tree` switches to the loadout of the branch it moves to; `/reload` keeps tools turned off during the session off (pi 1.4.0).

- After a tool is removed, a later tool addition no longer invalidates the whole prompt cache: the request's tool list holds the tools as of the last removal and later additions stay in place. GPT-5.6 and GPT-6 on OpenAI and Codex declare every tool in `additional_tools` items, announcing removals as text (pi 1.4.0).

- An extension's second dialog or inline custom component shows above the first instead of cancelling or replacing it, and closing it shows the first again (pi 1.4.0).

- Bold and italic next to CJK punctuation render, in the terminal and in HTML exports, and exports label `read` line ranges given as strings (pi 1.4.0).

- Linux clipboard helpers (`wl-copy`, `xclip`, `xsel`) run in their own process group, so suspending Orb with Ctrl+Z no longer stops them; Windows finds the legacy WSL `bash.exe` under `%SystemRoot%` and accepts Microsoft Store shell aliases; Herdr panes draw images and the Rex terminal gets hyperlinks, truecolor and images; a panic while a prompt runs restores the terminal before Orb exits (pi 1.4.0).

- Approvals and questions open under a title in giant stretched capitals, APPROVAL or QUESTION, next to a red hook mark; an approval's settles out of scrambled blocks, and a terminal under 40 rows keeps those rows for the choices. An answered approval leaves its verdict in the transcript.

- While Orb works, a band of light sweeps across its working status in a focused terminal. A turn that ends, or an approval or question that opens, while you are in another window calls you back: a desktop notification in Ghostty, WezTerm, kitty and iTerm2, the bell elsewhere; Herdr panes keep Herdr's own notifications.

## [0.19.11] - 2026-10-17

Fixes from pi 1.2.0 and 1.3.0: a tool call whose arguments the model garbled fails with what it sent so the model can correct it, a run an extension triggers starts like a prompt, `--model` stops picking a billing route silently when several providers offer a model, and Gemini 4, OpenCode's new endpoints and the `off` thinking level of Claude Haiku 5.5 and Opus 5 work.

- "The service is temporarily unavailable" and a gateway's "Unable to forward upstream stream" are retried like other transient provider errors; the first also failed a compaction on its first attempt (pi 1.3.0).

- A prompt template argument written `""` or `''` counts as an empty argument instead of vanishing and shifting the next ones (pi 1.3.0): `/review "" a` sets `$2` to `a`, and `${1:-default}` applies to `$1`.

- `--model` naming a model that several providers offer, exactly, with a thinking suffix such as `gpt-6-sol:high` or by part of its name, picks the one with credentials instead of the first in catalog order or a gateway's id such as `openai/gpt-6-sol`, which could be a provider without a key; when none or several of them have credentials it fails and lists them, instead of picking a billing route silently, and `--api-key`, which goes to the provider picked, does not pick one (pi 1.3.0). `openai/gpt-5.5:high` goes to a gateway's `openai/gpt-5.5` when only that gateway has credentials, as it did without the suffix, and fails when several do. `--models` and `enabledModels` add each provider's model for such an id, with a warning, unless the pattern names the provider.

- Gemini 4 models such as Gemini 4 Argon take a thinking level, as Gemini 3 does, instead of a thinking budget, which Vertex refused, and replay another model's tool calls with Google's signature sentinel; Gemini 3 Pro and Gemma 4 send the level their thinking map gives instead of a hardcoded one, so Gemini 3.1 Pro's medium is medium (pi 1.3.0).

- An OpenAI-compatible proxy such as LiteLLM that sends reasoning and answer in one chunk shows the thinking before the answer instead of after it (pi 1.3.0).

- After a model switch, the earlier model's thinking is left out of the request instead of being sent as text, which the new model took for part of its own replies, writing its reasoning into its answers (pi 1.3.0).

- A tool call whose final arguments are malformed JSON fails with `Invalid arguments for tool "…"` and the text the model sent, so it can correct itself, instead of running with only the fields parsed before the error, and so does valid JSON that is no object, such as `null` or `[1, 2]`; a pi gateway's or JavaScript provider's mark of such a call is kept; arguments holding an invalid `\u` escape such as `\usepackage` keep all their fields; an error tool result holding images no longer gets a 400 from Anthropic or Claude on Bedrock: its images follow the turn's tool results (pi 1.3.0).

- Claude Haiku 5.5 and Claude Opus 5 accept the `off` thinking level, sent as thinking disabled with no effort; OpenCode Zen and Go use the `opencode.ai/inference` endpoints, where OpenCode Go's Gemini models no longer get a 404, and OpenCode Go's MiniMax M2.7 uses Anthropic Messages; Xiaomi MiMo models offer only `off` and `high`, as `minimal` was a 400 (pi 1.3.0).

- MCP sign-in refuses an authorization response that names an issuer when no authorization server metadata was discovered to check it against, instead of exchanging its code (RFC 9207, pi 1.2.0).

- An Anthropic request whose strict tools exceed Anthropic's limits ("Too many strict tools", "The compiled grammar is too large", too many union parameters), as Orb's own strict tools plus many MCP or extension tools can, is sent once more with the tools that only prefer strict sampling sent non-strict, instead of failing the turn (pi 1.2.0); only Anthropic's 400 `invalid_request_error` does that, and only when a tool that merely prefers strict sampling was sent strict.

- A `~` at the start of an `!pattern`, `+path` or `-path` entry in the `extensions`, `skills`, `prompts` and `themes` settings means the home directory, as it does in a plain path entry: `!~/skills/pdf` matched nothing (pi 1.2.0).

- A terminal reply that reaches Orb in pieces, such as the colours Orb asks the terminal for, waits for its end instead of landing in the prompt as hex and opening the external editor with its closing BEL (pi 1.2.0); an Alt key that looks like the start of one still comes through.

- A run an extension starts with `sendMessage(…, {triggerTurn: true})` while idle, such as a background job reporting it ended, goes through `before_agent_start` as a prompt does (pi 1.2.0): plugins set it up (memory's changes from other sessions, MCP's servers section, memtree's view), messages queued for the next turn are delivered, and the run keeps the system prompt sections set at its start instead of losing them after its first tool call, which broke the prompt cache. `BeforeAgentStartEvent.MessageType` is `"user"` for a prompt and `"custom"` for such a run, which carries `Message` and no `Prompt`. A run counts as started while `before_agent_start` handlers run, so a message one sends joins it instead of starting another run, or starting runs without end when every run's handler sends one; a user message one sends with a delivery mode is queued into it, one sent without triggering a turn reaches its first request, and an abort requested meanwhile stops it before that request goes out. An RPC prompt with `streamingBehavior` sent while such a run starts is queued into it too. A run an extension triggers compacts first when the last answer left the context full, as a prompt does, unless an executor such as Claude Sessions owns the history.

- From pi 1.2.0: "The upstream provider returned an error" is retried like other transient provider errors; summaries for compaction and branch summaries leave thinking out, as replayed thinking is often not in the live context and could make the request larger than what it summarizes; `orb -p` whose answer stops at the model's output token limit prints it, writes "Response was truncated: the model reached its output token limit." to stderr and exits 1 instead of 0.

## [0.19.10] - 2026-10-12

GPT-6.1 Sol gets the 500K context window your Codex account announces, and Orb's screen stays clean under memory pressure: macOS's "MallocStackLogging: can't turn off malloc stack logging" no longer lands in the prompt.

- Codex models use the context window announced by the signed-in account, including models Orb already knows: GPT-6.1 Sol gets its new 500K window instead of compacting at the old 272K budget. Explicit model overrides still win; running sessions keep their selected model until reloaded.
- Orb's screen no longer picks up stray text such as "orb(98241) MallocStackLogging: can't turn off malloc stack logging because it was not enabled.", which macOS's allocator writes to stderr under memory pressure: while Orb draws on the terminal its stderr points elsewhere, so the prompt no longer shows a truncated, garbled line that stayed until Orb restarted. A crash still prints to the terminal.

## [0.19.9] - 2026-10-11

A Claude Sessions conversation hands over to another model again: Orb keeps Claude's own compactions, and a history too long for the new model's window is summarized from its recent part instead of failing every turn.

- Compaction summarizes a conversation too long for the model's window from its most recent messages that fit, in one request, instead of failing with the model's "input exceeds the context window". A Claude Sessions conversation that Claude kept compacting on its own left Orb its whole history, so switching it to another model (GPT-6.1 Sol) failed every turn: overflow recovery sent that history to be summarized in one request.
- Claude Sessions: when Claude compacts its context, Orb records Claude's summary as the conversation's compaction, so another model continues from that summary and what followed it, with no summary of its own to write. It applies to turns Orb runs and to turns it reads from Claude Code, and Claude still resumes from its own records.

## [0.19.8] - 2026-10-11

Claude sessions reach Orb's own tools, Bridge's `agents` among them, and memtree fits small models again, keeps its compactor from calling tools and leaves a session to the process that owns it.

- Claude sessions reach the conversation's Orb tools Claude has no counterpart of, such as `agents` (your other conversations over Bridge) and plugin and extension tools: Orb offers them to Claude as an in-process MCP server named `orb`, runs each call under its own permission policy, stops it when the run stops, and shows it under the tool's own name. Go embedders: `plugins/mcp/serve` offers a session's tools to any agent harness over MCP.
- `memtree` in a second Orb process on the same session stops calling its compactor once the session refuses an entry because another process owns it, instead of paying for summaries it could never save; any other failed save loses only that entry.
- `memtree`'s compactor is told not to call tools (`tool_choice: none`): it gets the turns' tools only so it reads them from their prompt cache, and a model that answered with a tool call used to lose that summary to its text cut at 512 bytes.
- `memtree` fits small models again: the view takes at most half the model's context window in bytes, as before 0.19.7, and a turn waits until its merges bring the view within that budget instead of sending it over.

## [0.19.7] - 2026-10-10

memtree follows OptChat's revised recipe and keeps its view through retries, agents know which Orb messaged them, team agents take plugin settings from their agent file and never trust their workspace, and `orb skill` teaches any agent Orb.

- `orb skill` prints a skill that teaches an agent what Orb is and how to drive and configure it, deferring to `orb --help` for syntax. Orb's own sessions list the same skill, refreshed in `~/.orb/agent/host/skills/orb` at each start; link that directory into Claude Code with `ln -s ~/.orb/agent/host/skills/orb ~/.claude/skills/orb` and both read one current file. It replaces the system prompt's "Orb documentation" section, which pointed at docs no install ships. Go embedders: `SystemPromptOptions.PackageDir` is removed. `orb storage --help`, `orb login --help` and `orb logout --help` print their usage, where they failed or, for logout, reported signing out of a provider named `--help`.
- A message an agent sends with the `agents` tool opens with a line naming the sender, its conversation id, title and machine, so the recipient knows another Orb wrote and can answer it with `send`; it used to arrive as if you had typed it. `list` names this machine as its peers see it instead of "this machine", which a recipient read as its own (once the machine's Bridge runs this version: a Bridge now tells its owner its name).
- Team agents: a plugin in the agent file may be its settings instead of `true`, as in `settings.json` (`subagents: {models: [openai-codex/gpt-6-luna]}`), checked as `orb plugins set` checks them. `orb chat` never trusts the project it works in, even one trusted with `/trust`: the agent's tools write there, and a trusted project's extensions would run in the process that holds what is hidden from them; settings put in an agent's `workspace/.orb/settings.json` belong in its agent file now. In the `orb-agent` image, `orb plugins list` and every other `orb` read the settings the agent runs rather than the copy Orb's store imported on the volume's first start.
- `memtree` follows OptChat's revised recipe of October 8. The view grows one line per message from 64 KB to 128 KB, then one batch merges its most due lines (measured from the end of each pair, not its start) back to 64 KB, so between batches it only grows at its end and stays in the prompt cache; it is saved in the session, so a restart no longer rebuilds a different one. Compactions read a coarser 16–32 KB view instead of the whole one, run up to 8 at once with merges first instead of one message at a time, at xhigh effort, with the turns' system prompt and tools, and size their line against a ruler instead of a sample line. On Anthropic, turns and compactions mark the view's last whole block of 4 lines for the cache, and a turn also marks the block the previous one did. A run Orb starts on its own, such as a retry after a provider error, now continues the turn from its view instead of sending the whole history.
- `memtree`'s prompt is OptChat's own, ahead of Orb's, and its replies are logged as `orb`. A tool's output is logged as its first and last 15,000 characters, other text over 30,000 characters spans several messages, and `zoom(id, 1)` gives a message's images too.

## [0.19.6] - 2026-10-10

Agents can see and message your other conversations through Bridge, subagents can run on a model you offer, and Orb takes pi's fixes for busy providers, Herdr panes and sign-in refreshes.

- Agent access (`/bridge` → Advanced) gives an agent an `agents` tool for your other conversations, on this machine and on connected devices: it lists them (machine, folder, title, idle or working), reads one's latest messages and sends one a message, queued while it works. The tool exists only while Bridge is on and another conversation is reachable, so it costs the model nothing otherwise. It replaces the native `bridge_call`, which needed hand-written grants per agent; the switch is now the grant.
- Subagents can run on another model: `plugins.subagents.models` lists the models (`provider/id`) a parent may give a child, and the subagent tool gains an optional `model` limited to them. Without the list nothing changes, the tool included.
- Quitting Orb no longer leaves `997;2n11;rgb:…` on the shell's prompt line: Orb asked the terminal for its colours every few seconds until the process ended, after it had handed the terminal back, so an Orb taking a moment to wind down (a Claude host closing) left one reply per poll for the shell to read as typed text.
- From pi 1.0.1–1.1.0: a provider answering that its servers are busy or the model is at capacity is retried like an overload; Orb in a Herdr pane makes links clickable and stops sending images Herdr cannot draw; and a sign-in token refresh (Sign in with ChatGPT) cut short by an interrupted request still saves the token the provider rotated, where it lost it and the next request failed with `refresh_token_invalidated` until you signed in again.

## [0.19.5] - 2026-10-10

Long conversations take a fraction of the memory and CPU they did, Claude Sessions keeps its records slim, and quitting or reloading in a long session behaves.

- `/reload` (and a `ctx.reload()` from a plugin) loads the packages settings name now: an extension uninstalled during the session is gone after it, where reload failed with "extension host: extension ext-1 is unavailable" until Orb restarted.
- Quitting while a large conversation opens ends Orb there. It used to hand the terminal back and go on loading: plugins then started against the closed session ("ctx is stale" errors), and the terminal's replies to Orb's colour queries landed in the shell as `^[[?997;2n^[]11;rgb:…`.
- Claude Sessions keeps Claude's records in the conversation without Claude Code's display copy of tool output (`toolUseResult`), which the model never reads and which can be close to half a session's size; conversations it imports or catches up from now on open faster.
- Long conversations take a quarter of the memory they did. A conversation holds its stored bytes once, shared by every reader instead of copied per read, its screenshots point into them instead of holding a decoded copy, and what opening it leaves behind goes back to the system as soon as the first frame is drawn: a 199 MB conversation now opens at a 500 MB peak and settles at 390 MB, where it peaked at 2.3 GB and stayed at 1.6 GB. Opening takes half the CPU, the footer no longer decodes the whole conversation when it recounts the context, a turn allocates a third of what it did, and Claude Sessions reads a Claude Code session file a line at a time instead of loading all of it after every turn another model answers.
- Claude Sessions finds Claude Code's session file for a conversation opened in a folder reached through a link (on macOS, anything under `/tmp`): it named the file after the unresolved path, so it kept none of Claude's records there and, at each new host, appended Claude's turns again rewritten as plain text.
- Orb collects garbage at half the live heap's growth (unless `GOGC` is set) and gives memory back after each turn, so a conversation stays near its own size between turns: a 96 MB one settles at 250 MB after a turn, where it stayed at 610 MB. Subagents settling together share one collection.
- Claude Sessions keeps a screenshot once: Claude's records refer to the image Orb's message already holds, and get it back whenever Orb writes them into a Claude Code session file. With the display copy gone too, one conversation's Claude records came to 28 MB where they took 131 MB; records kept before this release stay as they were. An older Orb cannot resolve these references and would send Claude a placeholder for such an image if it had to write the records into a session file again (another account, a deleted file). Opening a conversation Claude Code continued reads only the records it gained, and Orb remembers what it last read of a session file instead of reading it again after each turn another model answers.

## [0.19.4] - 2026-10-09

Orb stands on its own directories, plugins behave the same everywhere, and Bridge follows updates.

- Orb now owns `~/.orb/agent`, project `.orb` and `ORB_*` configuration controls, without reading or modifying Pi’s directories by default. Existing native Orb sessions remain in `~/.orb/state/orb.db`; file formats and extension APIs remain compatible.
- Herdr identifies Orb as Orb and restores it with `orb --session`, rather than passing Orb sessions to Pi. Custom restore requires released Herdr 0.9.2 or later; older versions retain lifecycle reporting.
- Plugins behave the same in every mode and on every machine. `/plugins` now loads and unloads what it toggles in RPC, print, JSON and ACP sessions too (the apps' and Bridge's Orbs), where it used to change nothing until a restart. The Mac and Android apps manage the plugins and sign-outs of any machine they may start Orb on, through its Bridge, opening on the machine of the conversation in front, with each plugin's choices (memtree's mode, permissions') beside it; the Orbs that Bridge started reopen with a change at their next message, without an "apply" step. Tab in `/plugins` cycles those choices too, and a change made during a response applies when it finishes instead of cutting it short.
- `orb plugins set` checks the whole plugin object as the plugin reads it and refuses what it could not load, and never turns a plugin on; only the sandbox keys of a permissions policy can stop an Orb from starting, so a bad mode in a disabled plugin no longer does; `plugins` writes fail when the settings cannot be read instead of reporting success; a plugin changed by two processes keeps both changes; only `enabled: true` (or none) turns an object-form plugin on; plugin commands read project trust from Orb's store and say when a project's own settings win. `orb plugins list --json` lists plugins with their choices.
- Bridge restarts into an updated `orb` by itself (`orb update`, a new build at the same path) once no turn, terminal or sign-in runs for a peer and the new binary runs, so the host calls the apps use never wait on a Bridge started from an older binary. Workers and Celld run `titles`, `tasks` and `questions` beside `memtree` from their settings: the two last no longer carry their terminal drawing, so they add 21 KB to a Worker rather than 1.7 MB.
- In RPC, a prompt sent the moment `agent_end` arrives waits for the run to return instead of being refused as "already processing".
- memtree no longer waits forever on a message its compactor cannot summarize (a refusal, an empty reply, no model): after three failed calls the line keeps the message's text cut to size, saved like a summary, and nothing retries in the background or at the next start.

## [0.19.3] - 2026-10-08

Orb for macOS, and the Android app on the same view: machines by name and in a colour of their
own, unread answers, tabs reordered by dragging, and followed conversations that stay exact.

- `orb app` serves the view every Orb app draws, as JSON lines: the conversations open on Bridge
  (this machine's and its peers') folded into rows ready to render (markdown parsed once, tool
  calls grouped, images by reference), Home's machines, folders and threads, and the intents an
  app sends back. The apps' logic now lives once, in Go, for Android, macOS and those to come.
- Orb for macOS (`platforms/macos`, built by `build.sh` into `Orb.app`): a native SwiftUI app on
  the Mac's own Bridge. Open conversations and every machine's threads in the sidebar, streaming
  answers with folded tool runs, tables and code, earlier messages loading as you scroll up, a
  prompt with the slash palette, `@` completion and files dropped from the Finder, a model picker
  searched as you type (⌘⇧M) with the reasoning levels under it, context and plan quota,
  approvals and questions inline, answers whose paragraphs, lists and quotes select and copy as
  one text, ↑ for the messages sent before, a button back to the latest, an inspector (⌥⌘I), a terminal where each conversation runs (⌘J,
  SwiftTerm: a login shell here, `orb bridge shell` on a peer), the Dock and menu bar showing
  what works or waits for you (unread answers included), notifications for what finishes out of
  sight, a prompt box of Liquid Glass the conversation scrolls under on macOS 26, and Settings for
  providers and accounts (with their quotas as gauges), plugins and pairing (with a QR code a
  phone scans).
- A conversation on a model two providers offer under one name no longer moves to the other
  provider when its reasoning level changes: `instances.describe` names the model's provider.
- A conversation followed over Bridge no longer shows "working" for up to 15 seconds after a
  short turn: `instances.describe` names the state it describes, a follower's long poll waits
  for a change since then, and a page's state is read after its events.
- The apps' view encodes again only the rows of what changed, so a streamed token costs its
  message, not the conversation: 0.16 ms per update on a 1,000-row conversation instead of 2.3.
  Rows keep their keys when earlier messages load above them.
- The apps name paired machines as they call themselves instead of by a fingerprint: a Bridge
  answers `bridge.ping` with its machine's name (a Mac's computer name, the phone's device name)
  to the peers it granted something. Each peer also gets a colour of its own, the same on
  Android and macOS, so a conversation's machine reads at a glance.
- The apps count the answers that finished out of sight in each conversation, a badge until it
  shows, and alert once per finished turn: the view reads the turn's end from the stream, so a
  quick turn between two polls no longer slips past.
- A conversation on a paired machine, brought back when the app restarts, follows the Orb that
  has its thread open there instead of trying to start another, which a machine that does not let
  the app start Orb refused (the tab stayed empty). Listing an Orb's commands no longer writes the
  resolver it expands prompts with, a race when two followers described it at once.
- A paired machine can be named in the Mac app, over the name it gives itself or for one too old
  to give it (any app on the view can offer it); its conversations carry the new name at once.
- Tabs reorder by dragging them; the view keeps the order with the tabs, for every app (on the
  Mac, in the sidebar's Open section).
- The Android app draws `orb app` too: its own Kotlin client, transcript and markdown are gone,
  and it gains what the view gives every app, machines by name in a colour of their own, unread
  answers counted on their tabs, a paired machine named on the phone, tabs reordered by holding
  and dragging one (its neighbours make room as it passes), the open tab closed from its ×, and
  in the model sheet the accounts the model's provider has on the conversation's machine, one tap
  to switch. The phone gives its device name to its peers.
- From a conversation, providers and accounts are those of the machine it runs on: the Mac's
  model picker switches that machine's account for the model's provider, and opens Settings on
  its providers. A machine that does not allow it, or runs an Orb too old for it, says so.
- A link in an answer, or a sign-in page a machine sends, opens only when it leads to the web (or
  mail): what a model writes cannot point an app at a file, a script or another app.
- Claude Code's tool calls fold by kind in the apps ("12 commands", not "12 Bashs"), and an MCP
  tool call is named by its tool.

## [0.19.2] - 2026-10-08

Every account's quotas on one screen, switching in two keys, an offer to continue on another
account when one runs out, and steadier tool groups.

- One Providers view replaces Providers, Switch account and the per-account Usage menu. Every
  account sits there with each of its plan windows in its own aligned column (5h under 5h, 7d
  under 7d), a bar that turns orange then red as it runs low, and the resets below. Enter switches
  to the selected account and keeps the model; the cursor opens on the current provider's other
  account with the most quota left, so switching is two keys. Tab manages an account. With quotas
  on, Orb reads them once at start, so the view opens full.
- Clicking the provider in the footer opens Providers. With quotas on, the footer shows the
  provider in use and its tightest window for Claude too: Claude Sessions publishes the limits its
  turns carry on a bus any provider plugin can use (`usage.Event`).
- When a turn stops on an account limit and the provider has other accounts, Orb asks which one to
  continue on, most quota left first (spent ones are left out, "Not now" keeps things as they
  are), switches and resumes the turn there. It lives in the quotas plugin; the host only lends it
  the account list and the switch.
- Quotas say what is left: "Claude 7d 45% left" in the footer, and the Providers view says so too.
- A folded group of commands or reads no longer flickers while it works: the running one is named
  in the group's line ("Running · 3 commands · go test ./...") instead of showing below it and
  vanishing when it ends. The Android app folds its runs the same way.
- An opened group indents its commands, reads and searches under its line, so they read as what it
  holds.
- `orb accounts --json` lists the accounts and their plan limits, and `orb accounts use <provider>
  <id>` switches; Bridge serves both as `host.accounts`. The Android app shows them at the top of a
  device's providers, a bar per window, and switches an account with a tap.

## [0.19.1] - 2026-10-08

Team agents send files, enable bundled plugins, survive a runaway tool and restart cleanly.

- A team agent's file turns bundled plugins on or off with `plugins: {websearch: true}`, checked
  against the plugins Orb ships; memory stays on unless set false, and `memory:` still works.
- A chat agent can send a file from its working directory to the person it is talking with: the
  `send_file` tool delivers it through the conversation's platform (Telegram as a document, up to
  50 MB) and tells the agent why when the platform cannot. On Buzz the agent already attaches
  files with `buzz messages send --file`.
- The Android app describes Orbs before 0.19 again: 0.19.0's app sent its catalog digest, even
  empty, and their Bridge refuses parameters it does not know, so their conversations stalled.
  It now sends one only once an Orb has given one.
- Out of memory, the kernel kills a command the shell tool ran before the agent that ran it: its
  processes start with the highest `oom_score_adj`. In the team agent image, every process that
  exits is logged with its status or signal (and the container's OOM kills, when there were any),
  and a socket left by a crash no longer turns restarts into a loop.

## [0.19.0] - 2026-10-07

Bridge sends less and opens any conversation, the Android app swipes and completes `@`, Buzz turns
run tools again, and Orb's layers are enforced, with one copy of each primitive.

- A Bridge instance answers what `@` completes to (`complete`: its skills, then the files in its
  folder, as the TUI offers them; a folder listing where fd cannot run) and describes its
  provider's plan limits (`usage`: Claude from each turn, Codex and OpenCode Go read behind it).
  Images travel by reference: events and snapshots name each one, and a client fetches it fitted
  to the size it shows (`image`), so a screenshot no longer outgrows a frame or rides every reload.
- Bridge sends less and sooner: a describe leaves out the models and commands a client already
  holds (`catalog`), a message update no longer repeats its message, a replay skips the updates a
  later event replaces, and long tool output keeps its ends. A conversation past 8 MiB or with a
  message larger than a page opens at its end instead of not at all. The Android app reads its
  machines' Orbs only while on screen and wakes a conversation as soon as it is shown.
- The Android app swipes between Home and its tabs, keeps the conversations seen last streaming
  off screen (as many as its memory allows), completes `@` like the TUI, shows the plan window
  nearest its limit beside the context (all windows and their resets a tap away), shows the images
  a message or tool carried (decoded only on screen, never stored), lets you select text, and
  follows the screen's curve with its prompt box and sheets. Conversations stream without jumps
  and follow only a reader at the bottom, with room under the last message; quotes, nested ones included, read as one block and code
  wraps. A message that invoked a skill reads as typed, and an empty tab no longer comes back
  stuck after a restart.
- Buzz turns run tools again in the team agent image: 0.18.0 started buzz-acp in its own home,
  which buzz-acp makes every session's working directory and the agent cannot enter, so each
  tool failed with `spawn /bin/bash EACCES`. Sidecars run in the agent's workspace, an ACP
  session's working directory is the one its client gives (a stored session's included), and one
  the agent cannot enter is refused with its reason when the session opens.
- Chat platforms take their configuration as options and register nothing; one catalog,
  `chat/platforms`, maps each platform's environment and agent-file section onto them, for both
  `orb chat` and `orb-agent`. Layers are enforced by one map in `internal/layering`: only hosts
  and assemblies read the environment, home or working directory, or register at init.
- About 3,400 fewer lines, half of them out of `cmd/orb`, with one copy of each primitive: the SSE
  line scanner, OAuth requests, the shell executor (`internal/proctree`, now behind both the bash
  tool and the harness's `Exec` port, with the same shell lookup and errors), `~` and `file://`
  resolution, locked config files, ordered JSON objects, clones, UUIDs and the chat adapters' HTTP
  client. Native storage, self-update, the Bridge daemon, `orb mcp` and the chat gateway moved out
  of the CLI into their layers. Every mode now runs on one session runtime, so RPC, print and ACP
  session switches reload extensions and trust from disk as the TUI does, and a switch aborts and
  drains an active turn first. Malformed SSE streams can differ at the edges (a lone CR ends a
  line).
- The TUI follows the terminal's light/dark appearance as it changes (mode 2031 reports, a slow
  poll for terminals without them, late OSC 11 replies), switching automatic theme pairs without
  overriding an explicit theme, and keeps menus and selections readable on either background. The
  activity line drops its `alt+a` shortcut; click it or use `/activity`.
- Fixes: a background job ignoring TERM is killed when its session ends, even when shutdown ran
  out of time; the first sign-in with native storage keeps its device ID in the database instead of
  creating `settings.json`; `mcp-auth.json` is replaced atomically; a `file://` path can no longer
  slip past a permission rule; a provider an extension registers no longer re-sorts
  `models-store.json` or drops its models.dev `lastModified`/`etag`; `host.update` reports a
  release tag it cannot parse instead of "already current".

## [0.18.0] - 2026-10-06

Team agents are set up from one file, in a smaller image with optional browsers.

- Team agents are set up from one file: the image's new entrypoint, `orb-agent`, validates
  `/agent/agent.yaml` (identity, model, persona, skills, MCP servers, browser, each platform's
  settings and allowlist) and renders it into Orb's files and each platform's settings, with
  secrets still in the env file; `orb-agent check` validates a file before deploying. Platforms
  declare their part (`Configure`, `Sidecar`), so the entrypoint names none. An image without a
  file runs as before.
- The team agent image shrinks to 220 MB (Debian without apt, Perl or documentation; git and curl
  kept), and gains `browser` variants: agent-browser with Lightpanda, and headless Chromium with
  `CHROMIUM=1`, chosen per agent with `browser:`, logins kept in the volume.
- Scheduled turns run from a host timer through a running agent's ACP socket; the image's README
  shows how.

## [0.17.6] - 2026-10-06

Chat platforms reach Orb only through declared interfaces.

- Chat platforms reach Orb only through declared interfaces: a front gets the agent as one
  `chat.Agent` value, webhook platforms are served by `orb chat` with its own settings, help text
  comes from each platform's declared variables, and Buzz hands its socket to the agent's tools
  with `toolenv.Export` instead of editing `ORB_TOOL_ENV`, so its shim works whichever starts
  first. No behaviour change.
- Over-wide TUI lines are clipped safely instead of crashing the session, including during redraws and terminal resizes.
- Harden UI recovery: faulty tool renderers fall back to built-in output, invalid or stale
  completions leave the editor intact, negative list sizes and padding are clamped, and debug-log
  failures are shown instead of panicking. Long unbroken text no longer causes quadratic
  tokenization allocations.

## [0.17.5] - 2026-10-06

Buzz is one self-contained chat platform package among the others.

- `orb chat` platforms register themselves from their own packages, and all of Orb's Buzz code
  lives in `chat/buzz`; a build without it keeps every other platform. No behaviour change.

## [0.17.4] - 2026-10-06

A team agent shows on Buzz under its name and in its agent directory.

- A team agent shows on Buzz under its name and in Buzz's agent directory: `orb chat buzz`
  publishes its profile at start (`BUZZ_ACP_DISPLAY_NAME`, `ORB_BUZZ_ABOUT`, `ORB_BUZZ_AVATAR`)
  signed with its owner's tag, and `platforms/agent/buzz-owner.py`, which replaces
  `sign-auth-tag.py`, also publishes the owner's record of the agent from the owner's machine.

## [0.17.3] - 2026-10-06

An agent's live conversations share its memory as it changes.

- An agent's live conversations share its memory as it changes: what one saves, replaces or
  forgets reaches the others at their next turn, on any front, while each keeps the prompt it
  started with so provider caches hold. Before, a conversation saw only the memory it began with.

## [0.17.2] - 2026-10-06

A team agent with an OAuth login answers again from its first start.

- A team agent started on a new volume reads its OAuth login again: 0.17.1 wrapped the
  `ORB_AUTH_FD` descriptor twice while migrating its first start, and the collected copy closed
  it, so every turn failed with "read ORB_AUTH_FD: illegal seek".

## [0.17.1] - 2026-10-06

Fixes from the team agent pilot: credentials out of every tool's reach, the model set by the
mounted settings, and a quicker, lighter Buzz start.

- A team agent's credentials stay out of every tool's reach, its in-process read tool included:
  the image's entrypoint hands them over on descriptors (`ORB_SECRETS_FD`, and `ORB_AUTH_FD` for
  OAuth logins in `/agent/secrets/auth.json`), so neither its environment nor any file it can open
  holds one. In 0.17.0 the read tool could open `/proc/self/environ`.
- A team agent reads `settings.json` and `models.json` from its agent dir on every start, so
  editing them and restarting changes its model.
- The team agent image starts buzz-acp once the agent's socket is up, instead of failing its first
  start, and relays it with `nc` instead of a 45 MB Orb process.

## [0.17.0] - 2026-10-06

Orb runs Ordalie's team agents: `orb --mode acp` speaks the Agent Client Protocol natively, and
`orb chat buzz telegram --tools` is one agent with one memory on Buzz and Telegram, in one small
container whose tools never reach its credentials.

- A team agent's tools never see its credentials: `ORB_TOOL_ENV` lists the only variables bash,
  MCP servers, extension hosts and external agents inherit, `orb chat` sets one by default, and an
  Orb with one hides its own environment from them. With `orb chat buzz` the shell's `buzz` is Orb,
  which has the agent run the real CLI with the Buzz key; the image no longer runs buzz-dev-mcp,
  and runs buzz-acp as a second user whose key and keyfile the agent's tools cannot read.
- `orb --mode acp` speaks the Agent Client Protocol natively: Zed, Buzz Desktop or Buzz's
  `buzz-acp` drive any number of Orb sessions in one process, with the client's MCP servers and
  harness prompt, model and reasoning selectors, `session/load` and usage reports.
- `orb chat` runs several platforms as one agent with one memory: `orb chat buzz telegram --tools`
  starts `buzz-acp` for Buzz and reaches it over ACP, answers on Telegram, and with `--tools` gives
  chat conversations the agent's full sessions (tools, plugins, skills). `platforms/agent` builds
  one container per team agent.
- MCP servers started as processes connect again when built on SDKs that predate the 2026-07-28
  protocol, such as Rust's rmcp; Orb opens them with `initialize`.

## [0.16.0] - 2026-10-05

Turns cost the same at the eightieth message as at the first, natively and on the Worker host,
and the Worker bundle is half its size: native turns take less than half the CPU of pi's CLI
and a third of its memory. A message can invoke several skills, and memtree is marked experimental.

- Turns no longer slow down as a conversation grows: the session keeps the model context decoded
  and extends it as entries are appended, instead of re-reading the whole journal on every append
  and request, and hot paths encode and decode JSON without reflection. A native turn stays at
  3-4 ms of CPU over 80 turns where it grew from 14 to 82 ms; on the Worker host a warm turn
  retires 24M instructions instead of 1.27G and allocates 266 KB instead of 6.6 MB.
- The Worker runs every Durable Object of an isolate in one Go runtime, compiles its regular
  expressions on first use, and keeps large functions off the stacks that wait on JavaScript, so a
  fresh isolate's first turns spend less time in V8's compiler.
- Provider requests go through one small stdlib HTTP client instead of the OpenAI and Anthropic
  Go SDKs, which only sent bodies Orb had built, and Bedrock no longer uses the AWS SDK's runtime
  client: its SigV4 signing and event streams are Orb's own, and only native hosts read the AWS
  shared config. Anthropic workload-identity federation exchanges its token as upstream's
  TypeScript SDK does, with its errors, so a token response without `expires_in` now fails. The
  Worker bundle shrinks from 55.4 MB to 28.1 MB (7.0 MB gzip) and the CLI from 57.6 MB to 46.4 MB.
  Go embedders: `AnthropicMessagesOptions.Client` is removed.
- User messages have a padded line above and below their text, and an open group of tool calls
  (Ran, Explored, Worked) drops its down chevron and lines up with the calls under it.
- A message can invoke several skills: `/skill:a … /skill:b` sends both, each skill's block
  after the other, instead of being refused. The transcript chips each one in place, with a
  footer line per skill, and the session list, queue and HTML export show them all.
- `memtree` (experimental, off by default) now follows OptChat when enabled: each prompt starts
  from the view, the system prompt explains it, turns wait for every earlier message to be
  summarized (Escape ends the wait), and a long history alone no longer compacts. Summaries live
  in the session as hidden entries, so the plugin needs no files and runs in SDK embeddings and on
  the Worker and Celld host (`plugins.memtree` in its settings). Go embedders: `memtree.Extension`
  takes `memtree.Options`.

## [0.15.0] - 2026-10-04

The Android app becomes a daily driver: every conversation runs through Bridge, the phone's own
included, tabs survive restarts, a notification says when a turn ends, and Markdown tables and
Mermaid diagrams render. Bridge followers long-poll, open long conversations at their end, and get
`/compact` and `!commands`; `orb mermaid` draws a diagram for any client.

- `orb mermaid < diagram.mmd` draws a Mermaid diagram as the TUI shows it, for clients with no
  renderer of their own. A Bridge snapshot can start at a conversation's last `tail` messages and
  says where it starts, so a follower opens a long conversation at its end and pages back.
- The Android app renders Markdown tables and Mermaid diagrams (through `orb mermaid`, with the
  box and shape glyphs the diagrams use drawn into its font), opens long conversations at their
  last 80 messages with earlier ones on demand, and starts a conversation's Orb without waiting
  for every paired machine to answer first.
- Bridge followers long-poll: `events.subscribe` with `wait` answers as soon as there are events
  or the instance's state moves, instead of every poll answering at once, so remote conversations
  stream smoothly. Instances also report their reasoning level, usage and slash commands, and
  take `session.compact` and `shell`. The owner reaches its own machine with the calls it makes on
  peers, and opening a thread another Orb on Bridge has open joins that Orb.
- The Android app drives every conversation through Bridge, the phone's own included: each phone
  conversation is an Orb its Bridge launches, so several run at once, and server conversations
  get `/compact`, `!commands` and every slash command. Sign-ins, the terminal and the thread list
  work the same on the phone as on a server; a sign-in ends that machine's idle Orbs so they
  reopen with the new account. The app is about a sixth smaller, more compact, with calmer corners,
  and what you write sits at right on a soft ground.
- Pairing a machine (`orb bridge pair`, `join`, `trust`, `connect-ssh`) turns its `bridge` plugin
  on unless its owner set it, so the Orbs opened there in a terminal can be followed and driven
  from the paired devices too.

## [0.14.1] - 2026-10-04

The Android app is simpler: one bar with a tab per open session, monospace type with real weights,
and a terminal that follows the open conversation, onto the machine it runs on. `orb bridge shell`
opens that terminal from a computer, and a thread already open elsewhere on a machine says so.

- `orb bridge shell <peer> [folder]` opens a terminal on a paired machine that lets this Orb
  start Orb there (`host.terminal.*`): its owner's login shell, in that folder. The Android app's
  terminal follows the open conversation, on the phone's Linux or on the device it runs on.
- Opening a thread from a paired device while another Orb on that machine has it open (a terminal
  one, say) now says so, instead of failing as unavailable.
- The Android app is simpler and easier to move around: one bar holds the wordmark (Home), a tab
  per open session once several are open on the phone or paired devices, and the menu; a
  conversation shows its context use and cost under it. Text is set in the variable Ubuntu Sans
  Mono, slightly tighter and with real weights, and rules have more contrast. Keys the app kept
  in its own preferences move into Orb's store; the custom endpoint form and the text-size pinch
  are gone.
- New `memtree` plugin, off by default: OptChat's memory for a session. A cheap model keeps a
  zoomable tree of one-line summaries over the whole history, and every prompt starts a new
  context from a fixed-size view of it, so long sessions neither rot nor lose detail; any message
  stays a few `zoom` calls away. In `compaction` mode the view replaces Orb's compaction summary
  instead.

## [0.14.0] - 2026-10-04

The CLI's first request declares every tool again, context estimates and compaction count the
system prompt, and `--mode json`/`rpc` exit cleanly on SIGTERM and SIGHUP.
Claude Code sessions open with their reasoning and images, Codex CLI threads open as Orb
conversations, every account can be renamed, and dragging selects any text, dialogs and lists
included. Inside Herdr, Orb panes report their state and accept `herdr agent prompt`. Go embedders:
`SetSystemPrompt`, harness session v4, image generation and the process RPC client are removed.

Orb now tracks Pi **v1.0.0** (codemode and what only it uses stay out for now).

- Context edits: a retried or recovered response stays in the session's history but leaves the
  model's context, recorded as a `context_edit` entry (in the native SQLite sessions too), and
  compaction summarizes and measures what the model sees, ignoring usage reported before an edit; each request is now built from the session
  itself, so a bootstrap prompt the session never recorded no longer reaches the provider twice.
- Sessions are written to disk at the first message you send, not the first reply, so a prompt
  survives quitting before the model answers.
- New models: Claude Opus 5.5 and Sonnet 5.5, GPT-6 Sol, GPT-6 Luna and GPT-6.1 Sol (OpenAI,
  Azure, Codex, Copilot), and Meta's Muse Spark with `META_API_KEY` or `orb login meta`. OpenAI
  prices follow the current list, and xAI models price long contexts.
- Sign in with ChatGPT on the OpenAI provider (`orb login openai`); the Codex provider is now
  "OpenAI Codex (legacy)".
- OpenAI-compatible endpoints receive strict tool schemas only when the model says it supports
  them; built-in models keep them.
- RPC `prompt`, `steer` and `follow_up` responses say what happened to the input (`started`,
  `queued` or `handled`); the Go RPC client returns it and takes `streamingBehavior`, and the
  Android app notes when a message is queued or steering.
- A command that exits non-zero gives the model the same error, and extensions now also receive
  its full output, exit code and run time.
- Theme files accept `#rgb`, `oklch()` and `okhsl()` colors and an `appearance`; HTML export uses
  Pi 1.0's palettes and its show/hide toggle for hidden messages.
- A prompt template with broken frontmatter is reported instead of skipped silently.
- Split-turn compaction asks for its summary in a way Claude Fable 5.1 accepts.
- `defaultTools` accepts `+name` and `-name` entries that adjust the inherited selection (project on
  top of user), and `/reload` turns on tools newly added to it.
- Images from tools, `read` and prompt attachments are resized to the model's image limits; images a
  tool produced itself are normalized too, so one oversized screenshot no longer breaks a session.
- `samplingParams` (and image `inputLimits`) can be set per model in `models.json`, in
  `modelOverrides` and by extension providers; OpenAI-compatible requests send them last.
- Hitting the ChatGPT subscription's usage limit stops retrying and links to the usage page.
- Anthropic: copy-code login (the code shows on Anthropic's page, for a browser on another machine),
  workload identity federation from `ANTHROPIC_FEDERATION_RULE_ID`, `ANTHROPIC_ORGANIZATION_ID` and
  `ANTHROPIC_IDENTITY_TOKEN_FILE`, and tools whose schemas use keywords Anthropic's strict mode
  rejects (`minimum`, `maxItems`, …) are sent non-strict instead of failing the request.
- A paired phone signs a headless Orb in to providers over Bridge (`host.login.*`, device →
  providers in the Android app): the sign-in link, device code and questions come to the phone.
- Browser sign-in (Anthropic, ChatGPT, Codex, OpenRouter) shares one callback server: a provider
  error ends sign-in with its description, a busy callback port falls back to pasting the redirect
  URL, and the browser page is Orb's.
- `--provider` without `--model`, and an invalid `--mode`, are now errors instead of being ignored.
- `quietStartup: "header"` keeps the startup logo while hiding startup details.
- Extensions: `turn_end` and the new `agent_before_settle` can persist entries (custom, custom
  message, context edit, compaction, including one that keeps nothing before it) and ask for one
  more model request; runs started from `agent_settled` wait until every handler has finished.
  `context` handlers no longer see system messages, so pruning cannot drop the prompt or tools, and
  the new `context_with_system` sees the full transcript.
- Bundled plugins and built-in tools are named `builtin:<name>`; `-e builtin:<name>` loads one even
  with `--no-extensions`, and the MCP plugin steps aside (with a warning) for an extension that
  registers the same tool, command or flag. Extension commands without a name fail to load.
- Extension tools declare an `exposure` (`direct`, `model-only`, `deferred`, `hidden`), a
  `namespace`, `annotations`, an `outputSchema` and `defaultActive`; a `prepareLoadout` hook can
  rewrite declared descriptions and hide declarations from requests. Tools run other tools with
  `ctx.executeTool()`: nested calls go through validation and the `tool_call`/`tool_result` hooks,
  carry `parentToolCallId` in their events, and are recorded with their usage on the caller's result
  (`nestedCalls`).
- Extensions can watch raw provider stream events (`provider_stream_event`), style text with
  `theme.style()`, and read `theme.colors` and `theme.appearance`; pi-tui's color helpers
  (`rgbColor`, `mixColors`, `styleText`, …) work, and the SDK declares pi 1.0's full export surface
  including `@earendil-works/pi-ai/models`.
- MCP servers move to `mcp.json` (`~/.pi/agent/mcp.json`, and `.pi/mcp.json` in a trusted project);
  `mcpServers` in `settings.json` is no longer read. Servers connect in the background, a short
  `mcp_servers` section tells the model what they offer (`description` per server), and their tools
  are deferred by default: the new `tool_search` loads the ones a task needs, and loaded tools come
  back on resume and `/reload`. `exposure`/`toolExposure` make tools direct or hidden instead. Tools
  are named `mcp__<server>__<tool>` (a hash only on collisions), carry MCP annotations and the full
  result as structured content, and `isError` results reach the model as errors. `orb mcp add`
  takes `--exposure`, `--description`, `--bearer-token-env-var`, OAuth client options and `-l`, and
  `orb mcp list` connects each server and reports its tools (`--json`); `get`, `enable` and
  `disable` are gone.
- MCP servers sign in with OAuth: `/mcp login` or `orb mcp login` runs the browser flow (discovery,
  client registration with `oauth.clientName`, PKCE, the authorization server's `iss` checked, a
  pasted redirect URL when the browser is elsewhere), tokens refresh on their own, a server asking
  for more scope keeps what it had, and `oauth.authServerMetadataUrl` overrides discovery.
  Credentials are stored per server name and URL in `mcp-auth.json`, shared with pi. A server can
  instead use a provider's `orb login` token with `"auth": {"provider": "…"}`.
- Go embedders: `engine.Agent.SetSystemPrompt` is gone, as in Pi 1.0: an agent's prompt is its
  transcript's (`State().SystemPrompt`), changed by adding a system message, and the session's
  `State()` reports the prompt it will send next. `extensions.API` includes `OnWithUnsubscribe`, and
  `harness.SessionV4Storage` includes `ClearName`. `agent.FormatSkillsForPrompt` takes the name of
  the tool that reads skill files.
- A project with only `.pi/mcp.json` asks for trust before its servers load.
- `--mode json` and `--mode rpc` exit promptly on SIGTERM and SIGHUP even when nothing reads their output, instead of hanging until a forced kill; normal completion still writes every frame.
- The CLI's first model request declares every active tool; it used to carry only bash and extension
  tools (no tools at all on OpenRouter), so read, edit and write were unavailable until turn two.
- With bash but no read tool, the skills section tells the model to load skill files with bash, as
  pi 1.0 does.
- OpenRouter turns record the cost OpenRouter reports as their total instead of the catalog
  estimate; per-component costs stay estimates. The OpenRouter catalog is refreshed (400 models,
  including DeepSeek V4.1 Flash).
- Inside Herdr, an interactive Orb lets Herdr's pi integration own its lifecycle and shows itself as
  Orb, so `herdr agent prompt` works on Orb panes; without that integration Orb reports its own
  status as before, and headless runs never claim the pane.
- Inside Herdr, a Claude conversation (or Orb asking Claude for its models at startup) no longer
  lets Claude Code's own Herdr hook claim Orb's pane, which froze the pane's status at idle.
- The working indicator comes back when automatic compaction continues a run.
- The system prompt's documentation section appears only when the README, docs and examples it
  points to exist, so standalone installs and dev builds no longer send the model to missing paths.
- The footer's hover label disappears on its own after two seconds, since terminals never report the
  pointer leaving the pane.
- Compaction no longer sends an extra summary request for an empty conversation when the only
  history before the first user message is the system prompt; it summarizes as pi 1.0 does.
- Claude Code sessions opened in Orb keep their reasoning, images, usage and timestamps, and show
  compactions, background tasks and commands as Orb does live; catching up turns added in Claude Code
  keeps the model chosen in Orb.
- Sign-in shows its link once, with the code field in the same dialog, and a drag over a link or any
  wrapped text in a dialog copies exactly that text, without padding, borders or wrap breaks. Adding a
  Claude account asks for the code it always needs and ignores an empty submit.
- Context estimates count the system prompt and declared tools, as pi does, so the footer and
  auto-compaction see the real context size instead of leaving the prompt out.
- A model that can't reason starts with thinking off instead of the default medium, as in pi.
- An explicitly empty tool selection stays empty instead of falling back to the default tools.
- Go embedders: the process RPC client (`agent/modes.NewRPCClient` and its types) is removed;
  drive `orb --mode rpc` over stdio, or use hosted RPC.
- Borders read more clearly: the input field's border with thinking off and dialog rules use a darker
  gray in the light theme and a lighter one in the dark theme.
- Go embedders: Bridge, its operation ledger and model-catalog persistence take `host.Document`
  (Read/Update), now defined once in `internal/document`; `bridge.Store`, `models.StoreDocument`,
  `platforms/worker/peer.DocumentStore`, `nativebridge.OpenStoreWithDocument`,
  `(*nativebridge.Store).Remove`, `bridge.Snapshot` and `(*bridge.Stream).Snapshot` are removed,
  `nativebridge.OpenStore` takes an optional document, and `agent/bridge.Descriptor` names the
  `instances.describe` shape.
- Subagents started with `context: "fork"` continue from the parent's real conversation branch
  instead of a text summary of its last 20 messages, and children no longer create a temporary
  settings directory.
- Long pasted inputs submit promptly: typing no longer copies the whole line for every character.
- Esc puts an unanswered prompt and queued messages back in the editor at once, without waiting for
  the abort to finish or overwriting what you type meanwhile.
- Every account in `/login` can be renamed, including ambient logins and command-line API keys; names
  persist, and an empty name restores the default label.
- Dragging over any text selects it, in lists and dialogs too, and copies it without padding, borders
  or wrap breaks; a click still picks or copies, now on release.
- Codex CLI threads open as Orb conversations with `orb --session <thread-id>` (codex-sessions plugin,
  on by default): text, images, reasoning, tools and compaction come along, and turns added in Codex
  since are taken in when reopened.
- Go embedders: harness session v4 is removed, as in Pi 1.0 (`harness.SessionV4*`, its JSONL storage,
  repository, transactions, fork and migration), along with `harness.LoadSkills`,
  `LoadPromptTemplates`, `FormatSkillInvocation`, `FormatPromptTemplateInvocation`, `Skill`,
  `PromptTemplate`, `ResourceFileSystem`, `InMemorySessionRepo` and `ContextMessages`; also
  `extensions.{Bash,Read,Edit,Write,Grep,Find,Ls}ToolCall`/`…ToolResult`,
  `config.ReadStoredCredential`, `agent.LoadSkillsFromDir`, `tools.ExpandPath` and
  `session.WithParentSession`.
- Go embedders: image generation is removed (`ai.CreateImagesModels`, `ai.CreateImagesProvider`,
  `ai.ImagesOptions`/`ImagesRequest`/`ImagesFunction`/`ImagesContext`, `api.GenerateImages`,
  `api.GenerateOpenRouterImages`, `models.BuiltinImages`, `providers.BuiltinImages*`,
  `providers.OpenRouterImages`), as are `api.StreamAnthropicMessages`,
  `api.StreamSimpleAnthropicMessagesWithClient`, `api.StreamOpenAICompletions`,
  `api.StreamOpenAIResponses` (use the `…WithOptions` forms), `api.Registry.Has`, the Codex
  WebSocket debug-stats API and the per-provider constructors such as `providers.Anthropic()`
  (use `providers.Get`).
- Fixes from Pi 1.0: image-only messages no longer carry an empty text part, Responses streams that
  end with an unfinished tool call fail instead of running it, replayed grammar tool calls drop
  mismatched item ids, Mistral GLM models keep one thinking block and receive the requested effort,
  Z.AI overflow messages trigger compaction, OpenAI Fast tier and Vercel 1-hour cache writes are
  priced correctly, and an unparseable `Retry-After` backs off instead of retrying at once.

## [0.13.3] - 2026-09-29

The first signed release: `orb update` checks Orb's signature from now on. Claude sessions stop
prompting for what Orb already allowed, any text in the TUI can be selected, dialogs stay clear
of images and warnings, and conversations can be deleted. The compatibility target remains Pi
**v0.86.0** on Go **1.27.1**.

- Claude sessions stop asking for permissions Orb already gave: Claude Code could still ask after
  Orb's permission hook allowed a call, and a second prompt now follows Orb's answer (your own
  Claude ask rules and plan mode still prompt). With the permissions plugin off, Claude's tools
  run unasked, like Orb's.
- Any text on screen can be selected and copied: a drag inside a dialog, the editor or the footer
  selects the cells as drawn (it used to select the transcript behind a dialog, or nothing), and
  a click in the login dialog copies its link.
- Images in the transcript leave the screen while a dialog is open: terminals draw them above
  text, so they covered the dialog.
- The TUI no longer lists skill and prompt warnings at startup (a skill name other tools accept, a
  YAML slip in another tool's skill); the skill loads or is skipped as before.
- Releases are signed: `checksums.txt.sig` is an Ed25519 signature over `checksums.txt`, and
  `orb update` (and a paired phone's update of a machine) refuses a release that Orb's key,
  built into the binary, does not vouch for. HTTPS to GitHub alone no longer decides.
- `orb storage delete <session>` deletes a stored conversation by the ID `orb storage sessions`
  lists. In the Android app, the long-press sheet of a phone session deletes it; the open one is
  left for a new session first.

## [0.13.2] - 2026-09-28

The phone's agent gets a real Linux: the Android app installs Termux's base system on first start
and runs every command there, with a terminal on the same system and the phone's files within
reach. Pairing is hardened after a security audit, and the TUI folds quiet tool calls into one
line. The compatibility target remains Pi **v0.86.0** on Go **1.27.1**.

- The Android app carries its own Linux: on first start it installs Termux's base system (checked
  against the sha256 GitHub publishes) and runs it through proot, which ships in the APK. The
  agent's commands run there, with `pkg`/`apt` to install what it needs, and the menu opens a
  terminal on the same system. Nothing of Termux shows, and the Termux app is not needed. Once
  allowed from Home, the phone's files are `~/storage/shared`.
- A new `titles` plugin names each session after its first exchange: a few words chosen by the
  session's own model, set once and never over a name the owner gave. It is on by default in the
  Android app and one toggle away in `/plugins` elsewhere.
- Claude sessions (the `claude-sessions` plugin) get titles too: Claude through Claude Code only
  runs whole conversations, so the plugin names them with the cheapest other model signed in.
- A Bridge retires the throwaway registrations crashed or killed Orbs left behind, two minutes
  after it starts: they only retired on a clean exit, and a long-used machine listed hundreds.
- The Android app names a remote conversation by its device, not its folder, drops the raw
  "succeeded" left under the prompt after a call, and keeps the model name readable next to a
  long device name.
- Sessions on a paired machine can be renamed: the Bridge gains `session.name`, under the same
  grant as switching sessions. In the Android app, a long press on any session, on the phone or
  another device, renames it; `/name` works in remote conversations too.
- The Android app's conversations run `!command` in the phone's Linux, as the TUI does, and open
  the terminal from their header.
- The Android app's Home is reduced to the wordmark, one line per session (its title, then where
  it lives and how long ago) and the prompt box: the readouts, the sessions header, the device
  pills' borders, the rules between rows and inside the prompt box are gone, and status notices
  share a single line.
- The Android app's model picker is a compact sheet rising from the bottom instead of a side
  rolodex: every model grouped by provider with search, and reasoning pinned at the bottom within
  thumb's reach, one segmented control that says what each level means ("balanced", "thorough").
- The Android app's conversations fold each stretch of work into one line, as the TUI folds
  exploration: "worked · 6 thoughts · 5 commands · 3 failed", which opens to the thoughts and tool
  calls in order, each still expandable; a running action stays in view. Thoughts now read as
  actions on the same grid as tool calls instead of a separate tag.
- The Android app remembers the model and reasoning last chosen: every new session on the phone
  starts with them, and threads the phone starts on a paired machine take the choices last made
  for that machine.
- The Android app keeps the condensed display type for the Home wordmark, its readouts and the
  one-word interrupts; screen titles, the pairing screens and the model sheet use the regular
  type.

- `orb bridge join` asks before pairing and says what the other side gets: it reads and drives
  this Orb's conversations, not starting or updating Orb here. Joining now grants conversations
  only; starting Orb on a machine stays with `orb bridge trust` on that machine. A code on stdin
  needs `--yes`.
- Pairing refuses a code that two devices presented: someone else saw it, so neither is approved
  and the owner is told to pair again out of sight. A joining Orb keeps an inviter as a peer
  only once it trusts it, so one that never approves is not dialled at every start.
- Devices a Bridge does not know yet (someone pairing) connect through a small pool of their
  own, dropped after ten minutes unless paired: throwaway identities from a leaked invitation can
  no longer take the connection slots paired machines use.
- The TUI draws names, folders and first messages from paired machines without their escape
  sequences, so a peer cannot write the clipboard or forge links through them.
- Starting Orb for a peer (`host.launch`) waits a minute at most for it to come up, and fails at
  once if it exits first.
- Anthropic sign-in also holds `[::1]` on its callback port, and refuses to start when another
  program listens there: the browser may send the code to either loopback address.
- The Bridge's systemd unit keeps `%` and `$` in paths literal.
- The Android release is built without the signing key present and signed in a separate step,
  with the password read from a file rather than the command line.

- Conversations left without a message are not kept: quitting, `/new` or switching away from
  one removes it, those earlier versions left behind are cleared at start, and the session
  pickers list no empty rows. A session started with a skill shows the skill's name.
- Quiet tool calls in a row share one line: reads, searches, commands, web searches and fetched
  pages read as "Searched the web · 3 web searches · 4 pages", the reasoning between them folds
  inside, and while it works the line says the current step; a click opens the list. Reasoning
  sits right on the steps it leads to, and title-only summaries stack. Long URLs keep their host
  and long paths their file name on one line.
- Settled tool calls sit back at reduced opacity so the conversation reads first; hovering or
  expanding one, a running tool and a failed one show at full strength.

## [0.13.1] - 2026-09-28

A small follow-up to 0.13.0 that also exercises the new update paths: the Android app updates
itself to it from Home, and a paired machine updates to it from the app's Bridge screen. The
compatibility target remains Pi **v0.86.0** on Go **1.27.1**.

- The Android app's Bridge screen shows each paired machine's Orb version, and offers to update
  it, as soon as it opens; before, both appeared only once Home had refreshed.
- The Android release attaches only the app and its sha256: the APK signer no longer adds an
  `.idsig` file, which is for incremental installs from a store.

## [0.13.0] - 2026-09-27

Orb on Android, and Bridge made for servers and phones. The Android app runs the full Orb core on
the phone and is a Bridge peer: pair it by photographing the QR code `orb bridge pair` prints, see
every device's threads in one list, open any of them or start one in any folder of a paired
machine, and update the app and paired machines from inside it. Bridge survives restarts, crashes
and network cuts in seconds, and runs as a systemd service on Linux servers. The compatibility
target remains Pi **v0.86.0** on Go **1.27.1**.

- Orb for Android (`platforms/android`, preview): a native app that runs the full Orb core on the
  phone — its own sessions, tools and plugins — and is a full Bridge peer. It drives the
  unmodified `orb` binary over RPC mode and the new Bridge pipe, pairs both ways (invite, join,
  approve), shows peers' live sessions, and raises approvals, questions and pairing as
  interrupts. It pairs with a computer by photographing the QR code `orb bridge pair` prints,
  lists this phone's past sessions first on Home, sets reasoning per session (local or on a
  peer), and offers the TUI's commands through a `/` palette next to the core's own extension
  commands, prompt templates and skills. Tested standalone and bridged on a physical device.
  Releases now carry it (`orb_<version>_android_arm64.apk` and its `.sha256`), and it updates
  itself: Home offers a newer release and installs it through Android's installer.
- A paired machine updates from another device: `host.update` makes its Orb replace itself with
  the latest release, as `orb update` does, and restart its Bridge on the new binary, so peers see
  it back within seconds. The Android app's Bridge screen shows each device's version and updates
  the ones behind.
- `orb bridge pair` pairs a device in one command: it prints a QR code and a
  `orb bridge join <code>` line, waits for the claim, and approves only after you answer `y` for
  the exact fingerprint that claimed it. `orb bridge join <code>` is the other side: it claims,
  waits for that approval, then trusts the inviter back. Bridge → Create an invitation in the TUI
  can show the same QR code. Invitation codes no longer carry grants, which the joiner never
  used, so they fit a QR code a phone reads off an 80-column terminal.
- Bridge opens any thread on a paired machine, not only the Orbs already running there. With the
  new `host.launch` grant, a peer lists the machine's stored threads across folders
  (`host.sessions`) and starts Orb in a folder, on a new thread or resuming one (`host.launch`).
  Such an Orb is ephemeral: it ends after thirty minutes without activity or with its Bridge,
  and its thread reopens with the next message (the Android app does this by itself). The TUI's device
  panel gains "Open a folder…", and the Android app lists every device's threads in one list, newest
  first. Pairings made from now on include the grant; for an existing pair, run
  `orb bridge trust <peer>` on the machine to add it. `orb bridge view` lists a session's threads
  readably with `/sessions` and opens one with `/switch <number>`.
- `orb bridge service install|remove` keeps a Linux server's Bridge running across logouts and
  reboots as a systemd user service (restarted if it crashes, not after `orb bridge stop`), and
  `orb bridge pair` offers it right after pairing. `orb bridge start` starts the service when one
  is installed.
- An Orb could not attach to a running Bridge after an earlier `orb bridge stop`: the stop marker,
  meant only to keep Orb from starting a Bridge by itself, also kept it from reaching one that ran
  (a systemd service, for one).
- Bridge recovers from restarts and network cuts in seconds. Every peer connection is pinged
  every four seconds and dropped when the peer stops answering; a restarted Bridge dials its
  peers at once and calls move to the fresh channel; a dial toward a peer gives way to the peer
  dialling back. Measured on a phone: under a second after the other machine's Bridge restarts,
  five to nine seconds after a thirty-second network cut (it was twenty to thirty). Calls that are
  unsafe to repeat (`host.launch`) are not retried. A Bridge service started by a long-lived
  process is reaped when it exits instead of lingering as a zombie.
- Provider calls retry when the device has no network at all: Go's own wording for it ("network is
  unreachable", "no route to host", "connection reset by peer", and Android's resolver failure)
  now counts as transient, like Node's "fetch failed" does upstream.
- `orb login --json` is `/login` for apps that draw their own screens: it lists every sign-in
  method with its status and model count, and `orb login --json <provider> [oauth|api_key]` runs
  that method as the TUI does (browser callback, device code, menu, pasted code or API key), its
  events and prompts as JSON lines with one answer line per prompt. The Android app now signs in
  to every provider this way, with the browser redirect landing on Orb's own listener on the phone.
- `orb storage sessions` lists this project's stored sessions as JSON lines (id, name, working
  directory, times, message count, first message) for apps that show session history.
- Bridge reconnects a peer that restarted: a new connection now replaces its oldest channel
  instead of being refused once four stale ones had piled up, and calls use the newest channel.
  A phone restarting its app was locked out of a paired Mac after a few restarts.
- `orb bridge pipe` serves Bridge's owner API as JSON lines on stdin/stdout over one long-lived
  connection, for apps and scripts that would otherwise start a process per call.
- `orb plugins set <plugin> <key> <json>` writes one plugin setting (for example
  `orb plugins set permissions mode '"enforce"'`) without the interactive `/plugins` screen.
- New `jobs` plugin: Orb's own models run commands in the background as Claude Code does. `bash`
  gains `run_in_background` (the call returns at once and a message reports the job's end,
  waking the model) and `monitor` (each line the command prints is reported as it comes);
  `stop_job` ends a job. Jobs go through the same bash, sandbox and permission rules.

## [0.12.1] - 2026-09-27

Fixes from a round of hands-on testing: Orb shows up in Herdr again after Herdr updates itself,
the first launch after an update offers to stop old Orbs instead of refusing, Bridge stops
accumulating dead instances, and typing, exports and the model picker get faster or fixed. The
compatibility target remains Pi **v0.86.0** on Go **1.27.1**.

- Orb shows up as an agent in Herdr again after Herdr updates itself in place: the pane then names
  Herdr's replaced binary (`… (deleted)`), and every state report failed silently. Orb now
  reports through the binary at that path, or the `herdr` on `PATH`.
- The first launch after updating from a version that kept conversations in files no longer just
  refuses while another Orb runs: it names that Orb, offers to stop it, and migrates.
- Bridge no longer keeps a registration for every Orb ever started: an Orb started without
  `--instance-alias` retires its throwaway instance and its state when it exits, and
  `orb bridge prune` removes those left by earlier versions or crashes. Enrolling also prunes
  them before refusing at the 4096-instance limit, which such leftovers would have reached.
- Orb reattaches to a restarted Bridge within a second instead of up to fifteen.
- A Bridge profile whose socket path exceeds the system limit (a deep `PI_CODING_AGENT_DIR`)
  says so and suggests `ORB_BRIDGE_HOME`, instead of failing with "bind: invalid argument".
- `/export` works with the default terminal theme, `/export file.md` writes Markdown, and
  `/import` of an export whose conversation went on since opens it as a copy.
- Typing a long text keystroke by keystroke (a paste without bracketed paste) stays fast:
  430 KB now takes seconds instead of minutes, without growing to a gigabyte.
- The model picker opens at once with Claude Sessions enabled: it waited up to two seconds for
  Claude's model catalog and login check, which now refresh in the background while the last
  reading answers.
- A print or RPC run that ends mid-turn no longer prints "Extension error … ctx is stale" for each
  extension, and an RPC `prompt` without a message is refused instead of starting an empty turn.
- `orb mcp list` says when no server is configured instead of printing nothing.
- Teams accepts a token signed by a freshly rotated key on Windows, where the forced key refetch
  could be skipped.

## [0.12.0] - 2026-09-26

Claude becomes a provider like the others: one conversation moves between Claude and any model,
Claude accounts switch like other accounts, and an Orb conversation and its Claude Code session
stay one conversation in both directions. The session tree is redesigned, and large conversations
open faster in less memory. The compatibility target remains Pi **v0.86.0** on Go **1.27.1**.

- Claude is a provider like the others once Claude Sessions is enabled. `/login` lists **Claude**
  with its accounts: your Claude Code login and any account added with **+ Add account**, which
  runs the official CLI's sign-in. Orb never reads Claude's credentials. Each account shows its
  plan limits in the account switcher and under **Usage and reset times**, like other providers.
- One conversation now moves between Claude and any other model: pick one in `/model` and continue.
  Orb holds the transcript, so Claude reads the turns other models answered, other models read
  Claude's, and switching Claude accounts mid-conversation continues it. The `/claude` menu is gone.
- `orb --resume <claude-code-session-id>` opens a Claude Code session as an Orb conversation, and
  both stay one conversation under one ID: Orb appends to that session instead of copying it, so
  `claude --resume <id>` continues it in Claude Code, and turns added there appear in Orb when it
  opens the conversation again. An import follows the session's latest branch, not rewound ones.
- `orb -p` with a Claude model no longer waits forever when Claude asks to approve a tool: as with
  Orb's own approvals, a print or JSON run resolves the ask by the permissions fallback.
- Accounts stored for a provider an extension registers now resolve at request time.
- Each turn now ends with a dim footer naming the model and how long the turn took
  (`claude-opus-5-5 · 1m 12s`), live and when a session is reopened.
- The terminal theme separates text into clearer levels: replies in full ink, reasoning and tool
  output muted, hints, times and footers dimmer, rules and rails fainter still.
- Code blocks render as a subtle panel with the language as a dim label instead of literal
  ```` ``` ```` fences; long lines wrap inside the panel, and copying a block yields just the code.
- A Claude turn now shows everything Claude does: it no longer ended early, with Claude working
  unseen, when a resumed session first answered a leftover task notification, or when a background
  task finished after Claude's reply. The turn stays open until Claude has read the task's result,
  and a message typed while Claude waits on a task reaches it at once.
- Claude's context meter updates after each step of a long turn, and the footer no longer shows
  "Claude limits stale" after five idle minutes. The model picker shows a price only when the model
  has one.
- `/compact` says why it did nothing ("Nothing to compact", "Already compacted") instead of staying silent.
- `/changelog` shows Orb's own release notes instead of pi's, and pi's hidden `/arminsayshi` and
  `/dementedelves` easter eggs are gone, with the 528 KB image the latter shipped.
- Opening and reading a large conversation is faster and lighter: each stored entry is parsed once
  (a 128 MB conversation opens with half the CPU and a sixth less memory), Claude Sessions reads
  only what Claude appended after each turn, and the SQLite log no longer keeps the size of its
  largest write.
- Claude Sessions no longer ends a turn with "cannot unmarshal string into … tool_use_result" when a
  tool fails: a failed tool reports its result as text, which Orb now accepts.
- Claude Sessions no longer stops with "write |1: file already closed" on the first prompt after
  ten idle minutes: the idle native host has exited, and Orb now resumes the session in a new one.

- Skills show as `◆ name` chips instead of `/skill:name` text, in the composer (deleted whole by
  backspace) and in the transcript, where the invocation stays inline in your message with one
  footer line that expands to the skill; an inline invocation now reaches the model in place instead
  of being moved to the front, and a message naming two different skills is refused with a warning.
- The session tree (double Escape, `/tree`) is redesigned as a modal that reads like the
  conversation: one numbered row per prompt along a single history, with the current position
  marked and turns outside it muted. Where the history forks, the row that differs shows its
  version (`2/3`) and `←→` switches to another, so every branch is reachable without drawing the
  tree. The selected turn's reply shows below the list. `enter` continues after a turn, `e` edits
  its prompt, `f` forks it, `/` searches every branch, `tab` lists every message, and `?` shows
  the remaining keys; folding is gone.

## [0.11.1] - 2026-09-24

Claude Sessions behaves like Claude Code in the terminal: no injected context files and an effort
level that survives restarts. Redundant tests are pruned. The compatibility target remains Pi
**v0.86.0** on Go **1.27.1**.

### Claude Sessions

- Claude Sessions: Orb no longer injects its AGENTS.md or other context files into Claude, which loads
  its own CLAUDE.md; custom and appended system prompts still reach it. A new Claude session opens at
  the thinking level last chosen for its model instead of the global default, and new sessions of any
  provider honor per-model thinking levels as pi does. Task notices appear only for subagents and
  background work, no longer duplicating a foreground command's tool row.

### Maintenance

- Remove 43 redundant tests and fold 14 repetitive ones into table-driven tests, with coverage
  unchanged in every touched package.

## [0.11.0] - 2026-09-24

Every Durable Object or Celld Orb is now a full Bridge peer, paired with and called from a native
Orb in both directions, and the Bridge moves into the core. The Windows suite runs green and blocks
every commit (binaries are not yet released). The repository takes its final shape: core in `ai`,
`engine`, `agent`, `bridge` and `host`, platforms under `platforms/`. The compatibility target
remains Pi **v0.86.0** on Go **1.27.1**.

### Deployments and Bridge

- A Durable Object or Celld Orb is a full Bridge peer at `/agents/<name>/bridge`: pair a native Orb
  with `orb bridge pair join`, administer it through `/bridge/admin`, and let either side call the
  other under its own grants.

- Deploy Orb to Cloudflare Durable Objects or self-hosted Celld cells (`platforms/worker`,
  `make worker-deploy`, `make worker-celld-dev`): each object is a full Orb whose workspace,
  settings and session persist in object storage, driven by RPC frames over WebSocket or
  streamed HTTP. `docs/deployments.md` catalogues every target with its status, capabilities
  and Bridge role.

- SDK: the Bridge is core and the tree is reorganized. `connect` and `plugins/bridge` are now
  `bridge` (with `bridge/protocol`); `connect/agent` and `plugins/bridge/extension` are
  `agent/bridge`, and the `bridge_call` tool is `agent/bridge/tool`. `storage.Document` is
  `host.Document`; `storage/sqlite`, `sandbox` and the Tailcat transport and native Bridge host
  live under `platforms/native/`, the WebSocket transport under `platforms/websocket`, and the
  browser runtime under `platforms/browser`. `accounts` splits into `ai/auth/accounts`
  (document-backed) and `platforms/native/accounts` (file-backed). Update imports; behavior is
  unchanged.

### Windows

- Windows: the Bridge IPC socket is owned by and restricted to the current user, and both ends
  accept only that user; chat previews on Discord and Telegram throttle from the completed call,
  like Slack.

- Several Orb processes writing to the same state database take turns instead of starving each
  other on slow disks (notably Windows): writes queue on a kernel lock next to the database.

- Windows: `!command` config values return their output, Bridge IPC accepts the local owner from
  both ends, first-launch migration ignores unrelated `orb-*` processes, and Node-style file URLs,
  Git Bash paths and virtual-host session paths resolve correctly.

- Windows: Node extension runtime discovery (PATHEXT, `node.exe`, version managers), file URLs
  and drive-rooted paths as Node resolves them on win32, `!command` config values through Git
  Bash or `cmd.exe`, external CLI subagents in a kill-on-close job object, and file-lock
  contention on delete-pending directories. Checkouts keep LF line endings (`.gitattributes`).

### Interface

- Skip Claude Code's `skills/synced` folder, which holds one copy of the claude.ai skills per
  signed-in account: it made the home screen warn about name collisions (`docx`, `pdf`, …) and gave
  Orb claude.ai-only skills. Your own `~/.claude/skills` still load.

- List the ChatGPT subscription models your account actually offers, fetched at startup: new
  releases such as GPT-6 Sol appear without waiting for an Orb update.

- Report Orb as blocked to Herdr while it waits on runtime questions and Claude Sessions approvals,
  with the prompt title as the pane message.

- Stop warning about skill and prompt name collisions at startup: the first definition already
  wins and the agent sees one entry per name. `/reload` still lists them.

- Show each model's provider as a right-aligned column in the model picker at every width, so the
  same model offered by several providers is easy to tell apart.

- Show Bridge as one dot at the far right of the footer, green when on and hollow when off; click it
  to open `/bridge`. Hovering a footer item brightens it slightly and floats its label just above it.
  The footer's directory now shortens to its last folder past 32 characters.

## [0.10.0] - 2026-09-23

Orb's core now builds for every target behind host ports: Linux, macOS and Windows, 32-bit
Linux (iSH), Android (Termux), browser and Worker Wasm, and WASI. One scripted session produces
identical results natively, in browser Wasm and under WASI. Windows builds run in CI but are not
shipped until their test suite is green. Claude Sessions keeps one live Claude process per session
with mid-turn steering. The compatibility target remains Pi **v0.86.0** on Go **1.27.1**.

### Portable core

- Run the agent on any platform through `host.Host` ports (files, processes, documents, credentials, sessions): browser Wasm, WASI and native hosts produce identical sessions. The RPC mode moves to the headless `agent/rpc` package (`rpc.Serve`) as the embedding protocol for every host. Provider families register through `api.Registry` (`ai/api/all` for all of them), so light builds link only what they use; `engine.SetDefaultStreamFn` is removed.

- SDK: the `agent` package no longer links the TUI or syntax highlighting (full AgentSession
  js/wasm build ~12.0 MB → ~9.5 MB gzip). `ResourceThemesResult.Themes` now holds
  `*agent.ResourceTheme` (parsed theme files); `agent/modes/theme.FromFile` renders them, and
  `SessionRuntime.ExportHTMLWithThemes` lets a UI driver supply its active theme to HTML export.

- Build and test Orb on every portable target: Windows (Git Bash tools, process-tree cleanup, native console input, Bridge peer checks), 32-bit Linux for iSH, Android/Termux, iOS type-checking, and the core suites under browser (`js/wasm`) and WASI runtimes. `make check` now includes `make portability`.

- Add outbound-only Bridge clients and an opt-in WebSocket listener, allowing browser Wasm to pair, browse and control remote sessions without starting a local Bridge. Local agent calls require separate remote grants.

- Add an opt-in browser Wasm debug screen with a shared headless assembly, isolated virtual files,
  streamed engine events, cancellation and a responsive chat with direct model API configuration
  (OpenRouter/GPT-5.6 Luna by default), Enter to send and collapsible debugging controls.

- Orb on Linux reaches HTTPS providers from minimal containers that ship without a CA bundle
  (for example `oven/bun` images): the CLI falls back to built-in Mozilla roots, as pi does
  through Node. A system bundle, when present, still wins.

- Orb starts in slim Linux images without `ps` (such as `python:*-slim` and `node:*-slim`): before
  moving existing settings files into SQLite, it now checks for other running Orb processes through
  `/proc` instead of refusing to start.

### Claude Sessions

- Claude Sessions: keep one live Claude process per session, so turns after the first start in about
  a second and messages sent while Claude works join the running turn. Headless runs approve what
  Orb itself would run, Orb's AGENTS.md and system-prompt additions reach Claude, Edit shows Orb's
  diff, unknown tools show their main argument, and `/claude` offers every permission mode. A
  disabled plugin now says how to enable it.

- Claude Sessions: stream every block of a reply as one message with correct token counts, continue
  `/tree` branches (including before a compaction) and interrupted or withdrawn prompts from the
  history Orb shows, write branch summaries natively, end interrupted replies like Orb, clamp
  unsupported effort levels, route typed `/compact`, show tool rows during approval with Orb's
  approval choices (session approvals persist across turns), and keep Orb's `ANTHROPIC_API_KEY` out
  of subscription sessions. The plugin is now a default-off `/plugins` row on SDK 0.3.280, installed
  without the unused bundled CLI (47 MB instead of 255 MB).

- Add discoverable `/claude:models`, `:usage`, `:new`, `:exit`, `:plan`, `:normal` and `:compact` shortcuts to open Claude actions directly.

- Complete Claude SDK background-task draining and cancellation, recoverable versioned setup,
  MCP questions, native plan/compaction controls and bounded lifecycle progress. Clear stale context
  readings; keep all adaptation in the plugin and reuse existing client/Bridge contracts.

- Show native Claude quota locally and through Bridge, with the limiting window, reset times and
  freshness in `/claude usage`. Display used context tokens after the path in the shared footer.

### Interface

- TUI: a "↓ Jump to bottom" pill appears on the last transcript row while scrolled up; click it
  (or press ctrl+end) to reattach live follow.

- Keep filenames visible in collapsed Read calls by shortening long paths from the left, and show command/search details without losing them to word wrapping.

- Fix viewport crashes when collapsing tool output exposes evicted rows; keep cache refills,
  resizing and concurrent transcript updates consistent.

- Give tool actions distinct bold colors and compact titles; hide completed output until expanded,
  keep live command output and errors visible, and shorten native Claude paths inside the project.

- Standardize built-in modals at an 80-column maximum with one-cell outer margins; tighten inner padding below 60 columns and keep mouse targets aligned on resize.

- Batch consecutive reads and searches into expandable activity rows, keep running actions and
  failures visible, and use consistent spacing without per-tool rails or background fills.

## [0.9.0] - 2026-09-22

Orb adds optional native Claude Sessions, a shared question interface and rule-based permission
auto mode. Streaming now uses fewer JSON passes and retains completed Markdown render caches.
The compatibility target remains Pi **v0.86.0** on Go **1.27.1**.

### Claude Sessions

- Add an optional plugin using the official Claude Agent SDK. Start from `/claude`; Orb prepares
  the SDK on first use, while authentication stays with the native Claude CLI. The executing host
  needs Node, npm and Claude Code; remote Bridge clients need none of them.
- Stream native replies and tool activity, resume and fork sessions, and cancel active work locally
  or through Bridge. Save the transcript projection and native checkpoint metadata in SQLite;
  resume also requires Claude's native history on the execution host.
- Discover Claude's native models and supported effort levels, allow model/effort changes, and
  identify Claude sessions in the bottom bar. **Switch to Orb** preserves the saved conversation;
  ordinary launches never implicitly start Claude.
- Apply the enabled Orb Permissions plugin to native Claude tools, sharing rules, approval reuse
  and audit while retaining Claude's native restrictions. Orb's Bash sandbox does not extend to
  Claude's native executable.

### Shared questions

- Add the optional Questions plugin for native Orb and reuse its interface for Claude's native
  questions and remote Bridge conversations. Questions replace the composer while conversation
  history stays scrollable, then restore the editor draft.
- Offer numbered choices with descriptions, custom answers, multiple selections, question tabs
  and a final review. Support single clicks and hover feedback without shifting the layout;
  dragging cannot submit an answer. Dismissal supplies no invented answer.
- Validate replies before consuming them, reject stale dialogs, and keep tool/question summaries
  readable in the transcript. All controllers share the existing execution-bound input path.

### Modularity and maintenance

- Group optional Go capabilities under `plugins/`, split bundled plugins into independent packages,
  and isolate memory file storage and quota footer adapters. Go import paths change; plugin IDs
  and stored data remain unchanged.
- Remove bundled demo extensions, share footer/account quota requests, and keep quota display in
  Providers. Separate native tool execution from Wasm builds so injected tools can run without a
  host filesystem.
- `orb upgrade` is an alias for `orb update`, with the same routes and flags.

### Permissions and login reliability

- Permissions remains opt-in. When enabled, its default mode is now `auto`: resolve asks through
  rules without an AI model or approval prompt, while preserving explicit denials, guards,
  cancellation and configured filesystem containment. Existing explicit mode settings are retained.
- Use `--auto` for a per-run override, or `/permissions` to choose the saved mode. Set
  `permissions.mode` to `enforce` for manual approval prompts; `log` remains audit-only.
  `--auto` refuses `--no-extensions` because the permissions plugin must be available.
- Refuse unresolved compound or expanding shell syntax under scoped restrictions in auto mode;
  explicit whole-tool or exact-command allows remain available. Rules match command text and
  cannot infer everything an invoked program will do.
- Keep manual consent scoped to the tool, arguments, directory and session. Missing UI,
  cancellation and dismissal deny; native Claude restrictions remain intact. Configured native
  filesystem containment covers file tools and child agents even with extensions disabled.
- Finish the local Anthropic OAuth callback response before shutting down its server, preventing
  the browser from receiving a truncated success page after a fast token exchange.

### Streaming performance

- Decode ordinary unescaped JSON strings directly and reuse normalized partial tool arguments
  across Anthropic, Mistral Conversations and Pi Messages. Preserve property order, number spelling
  and lone surrogates; keep the public arguments map available.
- Release canceled session selectors without waiting for stopped status timers to leave the
  runtime timer heap, so their loaders and session lists can be collected promptly.
- Prepare assistant components at the render boundary and retain completed Markdown blocks.
  Own pending presentation data so later provider updates cannot race with rendering. A single
  growing Markdown block still needs a full parse.
- Preallocate merged model catalogs, reuse encoded Bridge partials and restore compiler inlining
  in three JSON packages while keeping the 55 MB release-binary budget.
- Local Apple M4 benchmarks measured plain streamed arguments at **6.22 → 2.88 ms**, escaped code
  at **7.18 → 4.69 ms**, and **40–44% fewer allocated bytes**. Registry allocations fell **42%**.
  Updating a small tail after a completed 256 KiB Markdown block fell from **9.77 ms to about
  19 µs** per frame. Attached Bridge workloads used about **10% fewer allocated bytes**, with
  a **5–15% runtime improvement** across repeated runs. These are workload-specific measurements
  of runtime and allocation churn, not total process RAM or model-generation speed.

### Upgrade and verification

Go embedders must update moved capability imports: `bridge/`, `memory/`, `agent/mcp/` and
`agent/extensions/herdr/` now live under `plugins/`; CLI plugin assembly moved from `agent/plugins/`
to `agent/assembly/`. Plugin IDs and stored data are unchanged. Native SQLite storage remains as
introduced in 0.8.0; no new state migration is required for this release.

Release gates cover build, vet/lint, race tests, byte conformance, Linux fixture regeneration and
the upstream RPC suite. Packaging includes four static Linux/macOS binaries, checksums and a
source archive that rebuilds without Git metadata. The release candidate's largest binary is
**54.51 MB**; all four remain below **55 MB**. On an Apple M4, 20 measured warm-cache launches
had medians of **12.04 ms** for `--version` and **15.40 ms** for `--help`. Isolated macOS candidate
checks cover migration, original-file preservation, export, backup and restore. The inherited
provider/OAuth and real-terminal coverage deferrals remain documented in the release criteria.

## [0.8.0] - 2026-09-21

Orb now stores native application state in SQLite and connects conversations across devices through
an optional, built-in Bridge. This release also reduces long-conversation rendering costs and
simplifies everyday navigation. The compatibility target remains Pi **v0.86.0** on Go **1.27.1**.

### Native SQLite and migration

- Use one native database for conversations, global settings, provider accounts and credentials,
  trust, model catalogs, keybindings, memory, chat delivery state, Bridge identities and receipts.
  Project configuration, installed extensions, exports and process files remain on disk.
- Migrate legacy state on first launch with resumable, transactional imports. Preserve original
  files, session IDs and conversation trees; reject changed sources, damaged trees and unsupported
  versions before cutover. Close older Orb and Bridge processes before upgrading a state root.
- Import and export Pi JSONL, and export HTML and Markdown through the existing codecs. Native sessions have
  stable IDs rather than live JSONL paths. SDK constructors and file-backed defaults stay compatible;
  `orb --pi-files ...` requires a separate state root after native migration.
- Create private, consistent snapshots with `orb storage backup <path>`. Recover conversations with
  `orb storage restore <backup>` without rolling back current credentials, grants, operation receipts
  or chat delivery markers. Conflicting conversation histories are rejected.
- Import or export global configuration explicitly with `orb storage config import|export
  <name.json> <path>`. Retained legacy files are recovery copies and no longer update native state.
- Index session catalogs and title/directory search, paginate without OFFSET scans, and append only
  new journal entries. Keep WAL with FULL durability, reject stale writers, and acquire destination
  ownership before replacing a live conversation. Concurrent schema initialization is serialized;
  normal opens take no write lock.

### Bridge: connect devices and conversations

- Enable Bridge directly from Settings or Ctrl+P. One executable includes the service, pairing,
  local administration and a focused remote conversation view; no separate plugin installation.
- Add devices through copy/paste invitations or existing SSH access. SSH pairing installs or updates
  remote Orb when needed, then conversation traffic uses authenticated Bridge over Tailcat.
- Grant mutual conversation access with one trust confirmation. Pinned identities, durable operation
  receipts, immediate revocation and execution targeting protect remote control and reconnects.
- Show paired devices separately from current availability, refresh conversations dynamically, and
  reconnect attached instances after service restarts. Turning Bridge off stops access while retaining
  saved pairings. Report connection failures in a readable two-line message.
- Cache recently visited foreign conversations separately from owned sessions: at most eight visible
  messages and 32 KiB per preview, with expiry and profile/peer bounds. Offline previews stay read-only;
  reopening checks remote authority, and blocking a peer purges its cached content.
- Retain scoped discovery and optional agent calls with explicit grants. Managed remote conversation
  hosting and a unified multi-Bridge Sessions page are **not included** in this release.

### A smaller, faster conversation interface

- Open Plugins and Bridge pages directly from the command palette. Search individual settings there;
  keep skill suggestions in the composer, including skill completion after `@` and `/` within drafts.
- Limit tool previews to three rows with per-result expansion. Bound live reasoning previews, retain
  full completed text on expansion, and evict offscreen rendered lines from long conversations.
- Restore evicted lines before selection to prevent the reported slice-bounds crash. Preserve logical
  lines when copying wrapped text, paragraphs and wide characters; confirm successful copies briefly
  beside the composer.
- Support word/paragraph selection and composer selection, modifier-arrow navigation and undoable
  replacements. Treat image tags as single editable units, and attach pasted clipboard images or
  dropped files as bounded, resized model-readable content.
- Show the session directory, compact context usage and account quota reset times. Click the reasoning
  indicator to change levels. Keep searchable model favorites and option dialogs stable at narrow sizes.
- Recover missed terminal-appearance replies and refresh cached colors after theme changes. Preserve
  detected colors across resource reloads and prevent stale modal backdrops.
- Report interactive lifecycle to Herdr only when launched in its environment. Refresh reviewed Go
  dependencies and release tooling while retaining compatibility-sensitive edit output.

### Upgrade and verification

Native SQLite replaces live Pi/Orb file sharing. Keep the retained originals for recovery, stop
legacy writers before cutover, and use explicit export when another application needs session files.
Native imports accept product session formats v1–v3; the separate harness v4 SDK remains unchanged.

The release candidate passes the complete macOS and Linux build, vet/lint, race and conformance
gates, regenerated Linux fixtures, and all 29 upstream RPC tests. Repeated SQLite tests on lab-3
and edge cover concurrent processes, interrupted migration, corruption, full-storage rollback and
recovery. Live SSH/Bridge checks exercise 20 instances, restarts, durable receipts and revocation.
All four packaged binaries pass migration and recovery smokes; archive checksums, extracted source
builds and installation from the candidate archives are verified.

On an Apple M4, 30 warm launches measured **13.34 ms** median for `--version` and **16.58 ms** for
native `--help`, with a separate help process peaking at **37.1 MB RSS**. A 100k-session catalog page
measured **0.138 ms**, title/directory search **0.199 ms**, and a durable append after 10k entries
**0.096 ms** in 1,000-iteration microbenchmarks. A million-line viewport allocates about **2.6 KB
per rendered frame**. The largest static-release executable is **54.25 MB**, below the 55 MB cap.
These measurements describe the tested workload and hardware, not saturation guarantees.

See the [storage and upgrade guide](https://github.com/OrdalieTech/orb/blob/v0.8.0/docs/sdk.md#session-management)
and [verification record](https://github.com/OrdalieTech/orb/blob/v0.8.0/docs/plan/PROGRESS.md). Live Bridge
checks use isolated state and faux models; provider/OAuth and real-terminal coverage remain the
previously deferred release checks.

## [0.7.1] - 2026-09-21

- Make Ctrl+P the main command palette, with direct Ctrl+M model selection, Ctrl+N new session, and Ctrl+R rename shortcuts. Keep slash and skill suggestions above the composer while preserving extension and skill compatibility.
- Make menus compact and responsive at narrow widths. A single click confirms an option, and clicking outside a modal cancels it without activating the controls underneath.
- Follow the terminal's light or dark background with readable text, restrained accents, neutral selections, and a gently darkened modal backdrop. Appearance detection runs asynchronously and existing custom themes remain available.
- Add a unified Providers menu with multiple named accounts per provider, per-provider Add account actions, and a pinned Connect provider button. Keep account storage independent of the agent engine.
- Add an optional provider-usage module for Codex and OpenCode Go. Show remaining quota in the footer; click it to compare accounts and switch. Keep usage requests bounded and cached.
- Simplify the footer while retaining clickable reasoning-level bars and context usage. Ctrl+S in the model picker selects and saves the default model; Enter changes only the current session. Compact rendering no longer probes Git metadata.
- Give Shift+Enter newline insertion priority over app and extension shortcuts, including legacy Escape+Return encodings. Explicit Alt+Enter remains available for queued follow-ups.
- Replace the browser login callback's pi branding with Orb branding while preserving compatibility-facing HTML helpers.

## [0.7.0] - 2026-09-20

- Upgrade the Go baseline to 1.27.1 and golangci-lint to 2.13.2; CI and release builds follow `go.mod`, and cached lint tooling rebuilds when its pin or the Go baseline changes.
- Adopt Pi v0.86 transcript-backed system prompts and tool declarations, provider replay/cache/reasoning fixes, extension dispatch and unsubscribe updates, compaction controls, and v4 storage fork/migration corrections.
- **Headless consumer migration:** system messages now appear in normal agent message events by default. Filter them before forwarding events to clients: they can contain system prompts and tool declarations. Existing exported Go signatures and legacy session reads are retained.
- Improve CJK file completion, quoted-directory ordering, and skill-name matching; verify Wayland clipboard command completion and provide actionable clipboard errors.
- Built-in read, bash, edit, and write tools prefer strict JSON-schema sampling without `PI_EXPERIMENTAL`; signal-terminated shell commands and custom shell operations without an exit code report failure instead of success.
- Speed up recent-session and exact-ID discovery with header-only reads, and show progressively loaded resume results while preserving selection and cancelling abandoned scans. Existing session-listing and selector APIs remain available.

## [0.6.0] - 2026-09-12

- Fix Gemini 3 fallback after another model's tool calls: send Google's documented cross-model thought-signature sentinel without modifying stored history or genuine Gemini signatures.
- Update pi compatibility to released v0.85.0: provider wire fixes, refreshed models, safer compaction, session-scoped model controls, queue clearing, and transactional v4 session storage. The product remains pure Go with no new dependencies.
- The released v4 harness format uses transactional entries rather than the previous lane format; use the transaction storage API for v4. Coding-agent sessions continue to use v3.

## [0.5.0] - 2026-08-18

### Changed

- SDK import paths renamed: `codingagent` is now `agent` (the full-featured agent runtime) and the
  former `agent` package is now `engine` (loop + Agent + harness). Types and behavior are
  unchanged; on-disk `~/.pi/agent/` locations, wire formats, and `PI_*` variables are untouched.
- Invalid `plugins.permissions` settings now fail closed instead of being silently tolerated:
  the CLI refuses to start with the validation error, and SDK embedders get a deny-all policy
  whose guard denials hold even in log mode. `--no-extensions` disables the permissions plugin
  and with it the sandbox.
- `orb update` now opens with a smaller mark, then Orb, then update, and runs one full-width process line under it — steps linked by faint rules that recede behind the text, with extra space below. The reveal is eased rather than metronomic: the wordmark fades in, the rule sweeps early and glides into the edge behind a normal-weight tip, and the outcome docks bold.

### Removed

- The unused SDK bundle constructors `tools.NewCodingTools` and `tools.NewReadOnlyTools`;
  construct the tool slice directly (see `docs/sdk.md`).

### Added

- The dormant subagents plugin can expose explicitly configured external CLIs as child roles, feeding each task on stdin and returning stdout under the existing parallel limits and a bounded runtime.
- The permissions plugin adds deny-only SDK guards and named `workspace-write`/`danger-full-access` presets, and can wrap only the built-in bash tool in an opt-in filesystem sandbox: Linux Landlock enforcement is partial because it cannot mediate metadata mutations, macOS uses `sandbox-exec`, and an unavailable sandbox refuses the command with an actionable message instead of running it unsandboxed. Both restrictive modes keep `/dev` and the temp directory writable so ordinary shell idioms (`2>/dev/null`, `mktemp`) keep working, and a `/plugins` reload re-resolves the sandbox mode without a restart.
- Every menu now floats: extension dialogs (selects, confirms, inputs, editors, permission asks),
  `/model`, and `/settings` open as centered framed windows over the veiled page — the same
  window language as `/plugins`, `/permissions`, and `/mcp` — instead of replacing the editor at
  the bottom. Keyboard shortcuts, mnemonics, mouse semantics, and dialog timeouts are unchanged.
- The `/plugins` window becomes the configuration hub: an External CLIs section lists the
  configured sub-agent CLIs and auto-detects known ones on PATH (claude, codex, gemini) — one
  keypress configures or toggles them without losing their command (`plugins.subagents.external`
  accepts `"command"` or `{"command", "enabled"}`) — plus an install-package action
  (npm:/git:/path) that downloads, persists, and applies on close. Type to filter the window.
- Configuration windows in the TUI: `/plugins`, `/permissions`, and `/mcp` open fixed-size framed
  windows floating over a dimmed page, on an aligned invisible grid with a reserved detail area
  (hovering never resizes or moves the window) — plugins show their structured settings (external CLIs,
  preset/sandbox/mode) inline, the permissions window lays out policy, rules, and recent decisions
  with the sandbox mode visible, and the MCP window shows live server state, targets, and
  registered tools with in-place reconnection. The `/model` picker gains aligned context,
  $/Mtok cost, and think/img capability columns.
- `orb mcp <list|get|add|remove|enable|disable>` configures MCP servers from the shell without a
  session and without spawning any server; `add` validates through the exact parser the session
  uses. New reference: `docs/plugins.md`.
- `orb plugins list --all` prints the resolved composition — every compiled extension, bundled
  plugin, and MCP row with its id, source, on/off state, and the settings layer that decided it,
  plus the discovered JS extensions — through the same code path the real boot uses.
- Upstream parity moves to pi v0.84.2.
- `--use-theme <name>` sets the interactive theme for a single run without persisting it, and `/export` now follows the active theme. Themes may define `searchMatchBg`/`searchMatchText` (optional, falling back to `selectedBg`/`text`).
- A `defaultTools` setting chooses the initial built-in tool selection; extension and SDK custom tools stay enabled alongside it.
- Harness sessions expose a run-lifecycle event bus (direct per-type listeners plus buffered watches pairing a consistent snapshot with every later event), can durably clear their name, and session search ships as a standalone `engine/search` service with filters, limits, cursor paging, and cancellation.
- Tools that ask for JSON-schema constrained sampling now send a strict provider schema, falling back when a schema cannot be expressed strictly; under `PI_EXPERIMENTAL=1` the read, bash, edit, and write tools request strict schemas too.
- OpenAI Responses tool-call namespaces survive replay, and models declaring support receive deferred tools through `additional_tools`.
- The OpenRouter image catalog resyncs to upstream's 45 models (adds Seedream 5.0 Lite/Pro, Grok Imagine Image 2.0, MAI-Image-2.5 Pro, Qwen Image 3/3 Pro).
- Orb sets `AI_AGENT=orb` and `PI_CODING_AGENT=true` at CLI and RPC entry so child processes can detect the launching agent.

### Fixed

- A cancelled OpenRouter login reports "Login cancelled" consistently instead of sometimes
  surfacing a raw context error, and external-subagent cleanup on macOS no longer reports a
  spurious failure when the process group is already gone.
- Streaming `message_update` events carry cumulative token usage again in JSON and RPC output.
- Mistral requests go out in the native Chat Completions wire shape, and an empty error body reports the HTTP status text instead of an SDK placeholder.
- Google no longer reports a truncated response as a tool-use stop; Bedrock replays tool arguments without the empty property names its encoder rejects; DeepSeek endpoints are detected regardless of URL casing and receive `max_tokens`.
- A tool argument sent as `null` for an optional non-nullable property is treated as omitted instead of failing validation.
- Corrupt session files no longer fail the whole session listing; a schema-valid but invalid final line is reported as corruption instead of silently truncated; concurrent same-id session creations can no longer both succeed.
- Split `Alt+Enter` over SSH is no longer misread as Escape: the lone-Escape wait is separate from the incomplete-sequence wait, defaults to 100 ms over SSH, and is overridable with `PI_TUI_ESC_TIMEOUT`.
- Focused overlays receive `Ctrl+PageUp`, `Ctrl+PageDown`, and `Ctrl+End`; the transcript viewport no longer claims them.
- Extension `sendMessage` with `triggerTurn: false` no longer starts a turn mid-stream, and `sendUserMessage` accepts `expandPromptTemplates`.
- Concurrent model catalog refreshes share one fetch while each caller keeps its own cancellation, and custom system prompts end with a newline after the working-directory line.

## [0.4.16] - 2026-08-13

### Changed

- `orb update` now installs verified releases directly; package-manager installs remain package-manager-owned.
- The interactive UI now has a rounded composer, quieter conversation spacing, an inset telemetry footer, and a persistent top-left Orb lockup with a subtle unfold.

### Fixed

- Runtime catalog refreshes now expose new models when models.dev supplies an ETag without a Last-Modified header.
- Long model-selection confirmations now wrap to the terminal width instead of crashing the TUI after selection.
- On macOS, inherited empty or `0` `MallocStackLogging*` settings are removed before Orb starts children, preventing Apple's allocator warning from leaking into the TUI while preserving deliberately enabled logging.

## [0.4.15] - 2026-08-11

### Changed

- `--help` and `--list-models` now load extension registrations live instead of replaying an approximate persistent snapshot, so extension order, environment-dependent registrations, and current provider metadata are reflected on every run.
- Text selection is now constrained to the transcript and anchored to content instead of the screen: presses on the editor or chrome start nothing, drags that stray clamp to the thread, selections span multiple messages and extract as clean content (gutter bars, band padding, and the scrollbar column are stripped while relative code indentation is kept), the viewport auto-scrolls when a drag reaches its edges (rate scaling with overshoot), and scrolling under a held selection keeps the highlight glued to its text.
- Tool results sit on one neutral panel instead of a green-tinted success band (opencode's one-panel language — status lives in the glyph, not the band color), and that panel now recedes toward the page background so tool output reads as secondary to user messages: `toolPendingBg`/`toolSuccessBg` are `#1f1f22` dark / `#f1f1f1` light, the diff line-number gutter drops its blue cast (`#26262a` dark, `#e2e2e2` light), and genuine errors keep their faint red band.
- Edit-tool diffs now carry opencode's signature look in both layouts (D35): added and removed rows render on restrained dark-green/dark-red background tints spanning the full row width (`diffAddedBg`/`diffRemovedBg` theme roles, with `diffGutterBg` for the line-number gutter band; user themes missing them inherit the tool-band backgrounds), line numbers sit in that darker gutter with muted foreground, the `+`/`-` signs render bright, and content is syntax-highlighted by the edited file's language with token colors layered over the tints — context rows stay untinted on the tool band. The unified (narrow) layout adopts the same gutter/sign/tint language as the split view plus the `+N -N` header, and wraps long rows onto tinted continuation lines. Tint spans re-open the surrounding band background instead of resetting, so interior highlighter resets can't drop the tint mid-line and nothing bleeds past the row.

### Fixed

- Web fetches once again decode the full HTML5 legacy charset label set, including Shift_JIS, through the existing `x/text` decoder.
- A successful edit no longer renders the tool's "Could not find the exact text" mismatch error: the live preview was recomputed against the current file on every re-render, so once the edit had been applied (or when history was replayed after the fact) the stale recompute replaced or stacked above the recorded diff. The preview now computes once per argument set before execution (matching upstream `edit.ts`), and a final result renders exclusively from the recorded result details — success shows only the diff, failure only the real error.

## [0.4.14] - 2026-08-11

### Added

- Every selector and list overlay is now fully mouse-aware through one shared pointer implementation: hover moves the selection highlight in place (the list window never re-anchors under the cursor, so hover works on the full scrollable `/model`, `/login`, `/resume`, and `/tree` lists), click selects, double-click confirms, and the wheel scrolls with the keyboard's recentering behavior. The editor's autocomplete popup gets the same hover support by enabling any-motion tracking (`?1003`) only while the popup or a selector is on screen — normal typing never pays for a motion-event flood, leaving any-motion re-asserts button tracking in the same write (xterm-family terminals treat `1000/1002/1003` as one mutually exclusive mode, so a bare `?1003l` would kill wheel, clicks, and the scrollbar), Shift+drag native text selection keeps working, and an end-to-end suite drives raw SGR bytes through a tracking-mode-faithful terminal to pin transcript wheel scrolling, the scrollbar, clicks, and hover. `/settings` keeps click and wheel but stays hover-free: its per-item description panel changes the bottom-anchored dialog's height, which would shift rows under the cursor.

### Changed

- The default dark and light themes trade their warm heading/warning tones for a colder palette (D35): markdown headings and the `[Context]` header render steel blue (`#89b4fa` dark, `#35689e` light) instead of amber, the warning role drops from pure yellow to a restrained sand (`#d7ba7d` dark) and a deeper amber that now meets 4.5:1 contrast (`#8a6420` light), and the HTML-export info background swaps its warm olive/cream for cold slate/ice (`#28323c` dark, `#e6f0fa` light). Error red, success green, and diff colors are untouched, and the existing cold accents (teal accent bar and highlights, blue/cyan borders) are unchanged.
- Startup diagnostics render as one compact warning band instead of a full-width wrapped wall: one truncated line per warning behind a warning-colored bar, extension paths reduced to their basename with the "imported from …" tail dropped, and same-name collisions merged onto a single line. Full texts stay available from `/reload` output and stderr in print modes.

- Chat presentation polish (D35, opencode-inspired): user messages carry an accent-colored left bar with the band inset one column, tool and custom message bands reserve the same gutter column with two cells of interior padding, and assistant prose aligns to the shared indent ladder, so all chat content shares one left edge. Edit-tool diffs render side by side (old | new panes with line numbers, red/green marks, and a `+N -N` header) when more than 120 content columns are available, and keep the unified view unchanged below that. Repeated renders of a user message no longer accumulate duplicate OSC 133 zone markers.
- `--help` and `--list-models` now answer from a metadata snapshot cache written on every successful extension-host load (sha256-fingerprinted over the SDK, entry files, package trees, lock file, and trust state) instead of spawning a Node child per invocation: `--help` ~284ms → ~12ms and `--list-models` ~290ms → ~27ms on a machine with installed extensions, with byte-identical output. Any fingerprint mismatch, corruption, or native-provider registration falls back to the full spawn, and real sessions always spawn, so staleness self-heals on the next run. An extension whose load-time registrations depend on env or network may show stale flags/models in these two commands until that next run.
- The binary is ~3.2MB smaller and startup leaner: the syntax-highlighting lexer XML corpus, CJK segmentation dictionary, bundled upstream changelog, and generated model catalog now embed gzip-compressed and decode lazily on first use (each keeps its uncompressed source in-repo behind a byte-compare staleness test), websearch's charset decoding drops the CJK legacy-encoding tables (unknown charsets fall through to the existing UTF-8 scrub floor), and ~40 package-level regexp tables defer compilation behind `sync.OnceValue`. `orb --version` 9.2ms → 7.6ms, peak RSS 21.2MB → 19.3MB, init-phase allocations -35%.
- Hot paths allocate far less, identical bytes throughout: streamed Anthropic tool-call turns -67% wall time and -53% memory (streaming JSON is trusted as already normalized, with a fixed-point property test as the permanent gate), a prompt on a 1000-turn session -46% time and -59% memory (the session path is built and deep-cloned once instead of five times, and branch scans no longer clone every entry), session creation -41% memory, TUI steady frames 1,368B/3 allocs → 728B/2, and a cold 1M-line render -50% time.
- The F12 and WP450 render goldens are now Orb-owned snapshots regenerated from Orb's renderer (`make fixtures-tui`), landing the conversion D35 promised; behavior-shaped values in the same files stay frozen upstream captures, and every other conformance family remains an upstream-parity gate.

### Fixed

- `orb --help` no longer connects to configured MCP servers before printing (a slow server could stall help for its full connect timeout); it now takes the same metadata-only path as `--list-models`, and new guard tests pin that `--version` spawns nothing at all.

## [0.4.13] - 2026-08-10

### Changed

- Faster startup and session resume, identical behavior: the syntax-highlighting lexer registry now builds on first highlight instead of at process start (`orb --version` wall time roughly halves, peak RSS drops ~5MB), the built-in model catalog is decoded once per process and merged without redundant deep clones (offline registry construction ~17ms → ~1.5ms, 29k → 4k allocations), and the session/harness JSONL loaders skip redundant validation scans, per-line UTF-8 transforms, and oversized read buffers (1000-turn v3 session load ~37ms → ~28ms, allocations -26%).

- Extensions importing the pi SDK (`@earendil-works/pi-*` or the legacy `@mariozechner/pi-*` names) are now served entirely by Orb's embedded `orb-extension-sdk`: `pi-dynamic-workflows` runs unchanged — child agent sessions, model catalogs, shared-store/web tools, structured output, worktree isolation, background runs, pause/resume, and persisted transcripts included — with zero Pi-SDK code on the machine. The previous on-demand `npm install` of the real SDK is gone, and `ORB_PI_SDK_ROOT` with it.
- An extension that imports a pi SDK surface Orb does not implement now gets a precise diagnostic — `OrbUnsupportedCapability: <package>#<export> is not implemented by orb-extension-sdk <version>; supported exports: …` — at the point of use, instead of a version-dependent resolution or missing-export failure; any import that would reach a real installed pi SDK is refused at load with the full import chain named.

### Fixed

- `orb install npm:<package>` now materializes the package's required peer dependencies natively from the registry (respecting `peerDependenciesMeta.optional`), so extensions that peer-depend on ordinary packages — e.g. `pi-dynamic-workflows` on `typebox` — load instead of failing with "Cannot find package". Upstream pi serves such peers in-process, which Orb's out-of-process extension host cannot; the `@earendil-works/pi-*` / `@mariozechner/pi-*` SDK peers are deliberately never fetched (the embedded orb-extension-sdk serves that surface), and the dependency `npm install` for managed npm packages now passes upstream's peer-resolution opt-out flags (`--legacy-peer-deps` / bun `--omit=peer` / pnpm config) so no package manager materializes a real pi SDK either.
- The bash tool's system-prompt guideline matches upstream v0.84.1's wording ("You can inspect PI_* environment variables…").

### Changed

- Orb's default system prompt now presents it as a general-purpose problem-solving harness for work and software development, while retaining its coding capabilities and pi-compatible prompt assembly.
- The upstream compatibility target is now pi v0.84.1. Harness session repos write the JSONL v4 format (product session files remain v3, matching upstream), JSON/RPC `message_update` events carry only deltas, Gemini-3 tool-call ids and structured Bedrock failure diagnostics ride the provider wire, OpenAI Responses ending incomplete without a provider reason surface as errors, and `/scoped-models` opens its selector from cached models immediately.

### Added

- Orb automatically discovers Agent Skills installed for Claude Code, Codex, OpenCode, Gemini CLI, Cursor, and GitHub Copilot; project skills remain trust-gated and duplicate external copies collapse deterministically.
- Interactive `@` autocomplete now presents loaded skills as clearly badged, themed entries alongside files; accepting one inserts the canonical `/skill:name` command, ready to submit.
- Built-in Baseten and Qwen Token Plan Individual providers, the `scrollbarThumb` theme color, and iTerm image size metadata, matching upstream v0.84.1.
- Mermaid code blocks in assistant and user messages now render as Unicode terminal diagrams (flowchart, sequence, state, class, and ER), with a "Mermaid diagrams" `/settings` toggle (`markdown.mermaid`: off/final/streaming, default streaming).

## [0.4.11] - 2026-08-03

### Fixed

- Provider turns that declare tool use without emitting a call now receive up to three bounded internal retries without persisting the recovery scaffold, and duplicate tool-call IDs are made deterministic before execution so results remain unambiguous.

## [0.4.10] - 2026-07-30

### Changed

- The project’s public identity is now **Orb**: repository and module path `github.com/OrdalieTech/orb`, `orb` executable and release artifacts, `ORB_*` environment variables, and `orb.*` private namespaces. Upstream compatibility names such as `.pi`, `PI_*`, the JavaScript `pi` API, and session/RPC wire formats remain unchanged.
- The upstream compatibility target is now pi v0.83.0. Stored OAuth credentials refresh with less than five minutes remaining, and tool-schema conformance follows TypeBox 1.3.7, including nullable arrays.
- Sending a message snaps the transcript back to the live tail, so a view scrolled up for reading shows the message and its reply. Scrolling away still holds position against streaming frames.
- When enabled, the memory plugin now has one Hermes-inspired behavior for local and SDK users: a frozen, character-bounded `USER PROFILE`/`MEMORY`, model-led consolidation through `replace`, and `remember`/`recall`/`forget` over the existing `memory.Store`. The former injection and shutdown-distillation options were removed.
- Memory plugin instances no longer share one process-wide store lock: each `MemoryWithStore` instance serializes only its own operations, so multi-tenant embedders' stores can serve concurrent queries across instances. Cross-instance and cross-process coherence remains the `memory.Store`'s responsibility, as durable adapters already require.
- Plain `agent.Agent` SDK users can attach the same bounded memory through `memory/agent`; concurrent same-tenant sessions can make compound mutations atomic through `memory.TransactionalStore`.

### Added

- `orb auth print-api-key` and `orb auth print-bearer-token` export configured credentials without mixing diagnostics into stdout; bearer export refreshes tokens to a configurable minimum validity.
- Streaming messages expose the upstream `pending` and raw provider stop reasons, supported provider requests accept an injected HTTP client, OpenRouter login accepts a pasted redirect URL or code, and extensions receive live `ctx.scopedModels`.
- Interactive startup lists file-backed `SYSTEM.md` and `APPEND_SYSTEM.md` inputs alongside project context files, and `ResourceLoader` exposes their source paths to embedders.

### Fixed

- `/model <query>` opens a searchable model picker with all/scoped tabs and selects the best fuzzy match; session replacement and shutdown cancel the picker before tearing down its runtime.
- Provider requests now use Qwen Token Plan thinking controls, Z.AI `max_tokens`, configured Bedrock profiles, GitHub Copilot Claude Opus 5 metadata, and valid OpenAI function arguments when malformed deltas also carry an empty custom payload.
- Active session replacement and tree navigation settle aborted turns, concurrent bash commands all remain cancellable, and RPC bash commands pass through extension `user_bash` handlers.
- Nested linked worktrees no longer load the same context file twice, failed Git package installs clean their partial checkout, tool-output toggles report their state, and image fallbacks shorten, link, and clamp long paths.

## [0.4.9] - 2026-07-28

### Fixed

- Anthropic streams are no longer hard-killed at `timeoutMs` (5 minutes by default): the timeout bounds only the header phase, matching the pinned `@anthropic-ai/sdk` (10-minute default when unset), so long streaming turns complete. Bedrock no longer applies `timeoutMs` as a whole-stream deadline at all (upstream applies none) and can no longer misreport an internal timeout as a user abort, and OpenRouter image generation no longer races the response body read.
- Aborting a stream mid-flight records upstream's `Request was aborted` in every adapter (openai-responses, openai-completions, Azure, Google, Mistral) instead of raw Go error text such as `context canceled`; aborted provider-retry requests and aborted OpenRouter image body reads return upstream's `Request aborted`, and HTTP-error paths no longer leak the header-timeout wrapper's context.
- JS extension callbacks (tools, commands, shortcuts, event handlers, providers, renderers, dialogs, state actions) are no longer capped at 30 seconds; only host startup RPCs stay bounded, matching upstream's untimed awaits. Extension tools and provider streams now receive a live positional `AbortSignal` that fires when the agent-side context is cancelled, extension-registered provider streams reach the agent incrementally instead of buffering the whole response, extensions get the full Node `console` surface, and the Node host exits when its transport closes so it cannot be orphaned by a hard Orb crash. A cancel arriving in the same stdin chunk as its request still aborts it, abandoning a provider stream mid-iteration terminates the host-side generator instead of buffering unboundedly, abort reasons arrive as Error values, undecodable streamed events fail the stream like the buffered path, and the console bridge adds profile/profileEnd/timeStamp/createTask and a constructible `console.Console`.
- `extensions.Exec` sends SIGTERM and only SIGKILLs after a 5-second grace on abort or timeout, letting children trap TERM and clean up, and a successful command that leaves a background grandchild holding the stdio pipes keeps its own exit code after the bounded wait instead of reporting 1.
- The `project_trust` extension event fires during startup project-trust resolution — for sessions and package commands alike — consulted ahead of the trust store and the interactive prompt as upstream does.
- A panic on any TUI-spawned goroutine (render timer, input reader, loader ticker, autocomplete, colour-scheme timers, stdin flush) restores the terminal — cooked mode, main screen, cursor, bracketed paste off, kitty keyboard protocol popped — before printing the panic and exiting 1, instead of leaving the terminal raw with a hidden cursor. A split escape sequence whose second chunk arrives exactly at the stdin flush deadline keeps its full completion window (the same stale-timer guard now covers the capability-negotiation fragment buffer), astral-plane characters echoed after their kitty CSI-u printable report are no longer suppressed, and the crash restore path can no longer deadlock on a mutex the panicking goroutine holds.
- Terminal cell widths match upstream for keycap emoji, East-Asian-Wide text-presentation symbols, and halfwidth voiced sound marks, fixing wrap and truncation drift on lines containing them.
- A 0-byte `auth.json` (for example after a crash between create and first write) self-heals on the next credential write instead of failing every login with `EOF`.
- Session-file writes no longer leave permanent `.jsonl.lock` files: session locking uses the proper-lockfile-compatible directory lock, which self-cleans on release, is stolen when stale, and interoperates with a concurrently running upstream pi.
- Session files with an explicit empty header id keep it on load, `trust.json` keys sort in JS UTF-16 code-unit order, `models-store.json` and the extension provider store are byte-identical to upstream `JSON.stringify(value, null, 2)` instead of HTML-escaping `<`, `>` and `&`, `harness.CompactionResult` wire JSON routes through jsonwire, extension-host OAuth credentials serialize in upstream member order, and `jsonwire.Marshal` emits `0` for negative zero.
- Harness `PrepareCompaction`/`PrepareTreeCompaction` use upstream harness's own cut-point algorithm, while `FindCutPoint`/`PrepareLegacyCompaction` keep the coding-agent algorithm and treat empty-summary `branch_summary` entries as invisible metadata in cut-point selection — while branch summarization still projects them unconditionally — matching upstream on both sides.
- RPC frames with a missing or non-string `type` answer upstream's untyped `Unknown command` response with the id and type echoed in upstream's `JSON.stringify` canonical form, the untyped path honors a pending extension shutdown like every command, and `--mode rpc` with `@file` arguments fails up front with upstream's error instead of silently dropping them.
- Startup `Error:`/`Warning:` diagnostics are coloured red and yellow when stderr is a TTY (`NO_COLOR` and `TERM=dumb` respected), and unstamped dev builds report `orb dev` instead of a stale version number.
- Interrupting a run restores queued messages to the editor instead of discarding them, and the dequeue binding keeps the current draft after them and reports what it restored, matching upstream.
- chat: the Telegram webhook caps request bodies at 1 MB, and image attachments larger than 20 MB fall back to a textual attachment note instead of being base64-inlined into the prompt.

### Added

- Interrupting a turn that has not shown anything yet now takes its prompt back: the branch rewinds to before it and the text returns to the editor, so you can edit and resend instead of leaving a stranded message (the abandoned attempt stays reachable in the session tree). Once any output has appeared, interrupting aborts as before.
- Upstream's `--verbose` flag forces verbose startup instead of being rejected as an unknown option.
- `--export <session> <output>.md` writes the session as portable Markdown; every other output path keeps the HTML export.
- Exported provider constructors such as `providers.GitHubCopilot()` return complete registry metadata (APIs, base URL, env-key lists) instead of a partially populated struct.

## [0.4.8] - 2026-07-27

### Fixed

- JavaScript extension components can use SDK helpers such as `BorderedLoader` without an uninitialized-theme failure, and `ctx.modelRegistry` now resolves request-time credentials through the owning Go context so account-usage extensions no longer report `auth unavailable` for an authenticated provider.
- Extension credential reads no longer rebuild and transmit the full state snapshot; interactive rendering moves Git/provider metadata off the render thread, reuses the editor’s rendered scroll state for border decoration, and caches stable task-widget lines.

## [0.4.7] - 2026-07-27

### Added

- Anthropic simple streams accept an optional upstream client, preserving Orb's tool and reasoning mapping for hosts that use AnthropicVertex or another client-owned transport.
- Embedders can collect `CompleteSimple` directly and use portable `auto`, `none`, or `required` tool choice through `SimpleStreamOptions`; forcing a named tool stays compositionally small by advertising only that tool with `required`.
- Interactive sessions place transient working/retry/compaction status in the built-in editor’s top border when it fits, with a right-aligned, truncated session-name badge; dialogs, scrolled drafts, and extension-provided editors retain the standard status lane and all existing UI/keybinding contracts.
- The optional tasks plugin now keeps its persistent widget and collapsed tool results to a one-row current/progress/queue summary, lets the widget expand or collapse on click with dimmed, inset details, and exposes the full branch-aware list through `/tasks` and Ctrl+O expansion; retry statuses count down, and queued messages use one-row truncation with their count and configured dequeue-key hint.
- 0.82.1 port, first waves: `ANTHROPIC_AUTH_TOKEN` resolves to bearer headers ahead of the other anthropic credentials; `orb login openrouter` (PKCE) and `orb login kimi-coding` (device flow) mint credentials; bash commands see `PI_SESSION_ID`, `PI_SESSION_FILE`, `PI_PROVIDER`, `PI_MODEL` and `PI_REASONING_LEVEL`, and RPC clients receive streamed `bash_execution_update` events; `/models` lists configured-but-missing ids as `[unavailable]` and picks up `models.json` edits on open; custom renderers receive the live `outputPad`; the external editor works out of its own temp directory with the resolved `$VISUAL`/`$EDITOR`/nano chain; DNS failures retry; scroll borders survive narrow terminals; harness paths expand `~` and `file://` and children are reaped on cleanup.

- Embedders can parse and marshal individual harness session-tree entries without constructing a JSONL file.
- Embedders can prepare compaction directly from canonical harness session-tree entries.
- A loose extension that imports the pi SDK without declaring it — the shape upstream permits because pi bundles its SDK — now installs the pinned `@earendil-works/pi-coding-agent` into orb's own npm root automatically on the launch that first needs it, from the npm registry, never from an installed pi. One line announces the install; `ORB_PI_SDK_ROOT`, `PI_OFFLINE` and a missing npm all skip it, leaving the existing guidance message. Extensions that declare their dependencies are untouched.
- `ORB_NODE` names the Node executable to use, for installs no search reaches; `ORB_NODE=none` disables JavaScript extensions.
- TypeScript published inside `node_modules` on Node 22.6-22.12 now reports the file, the running version and the fix instead of failing opaquely.

### Removed

- The staged-entry mechanism and its `packages/` mirror. Supplying transpiled source from the load hook covers the entry as well as its dependencies, so resolution is now exactly what the package manager laid out.

### Fixed

- Provider-side constrained sampling now survives the complete tool path, including Go agent tools and native or JavaScript extensions, instead of being dropped before the provider request.
- `SessionRuntime.ExecuteBash` retains its exact three-argument Go signature while the new `ExecuteBashWithID` carries an RPC correlation id; OpenRouter’s callback server now drains its response before shutdown instead of intermittently resetting the browser connection.
- Upstream fixture extraction validates and normalizes random summary session UUIDs, and the export/shutdown manifests now identify the 0.82.1 sources, restoring deterministic Linux CI.
- SDK auto-provisioning now also covers package-installed extensions: the ecosystem declares the SDK as a peerDependency (pi's bundling satisfied it implicitly), npm does not materialize absent peers, and conflicting peer ranges across installed packages are tolerated with --legacy-peer-deps. Resolvability up the entry's tree is now the only criterion.
- orb no longer resolves the extension SDK from an installed upstream pi. It searched `PATH` for the `pi` executable and pointed extensions at the npm package that owns it, so a machine without pi got a different result from one with it. The SDK is now taken from orb's own managed npm root, project scope first when the project is trusted, then the user scope. Reading pi's configuration files stays supported; borrowing its code does not. `ORB_PI_SDK_ROOT` remains as an explicit override for a checkout or vendored copy.
- JavaScript extensions now run on Node 22.6, where every TypeScript extension previously failed: the module loader returned a string source for a format that release requires a buffer for.
- The extension host no longer dies on Node 26, which removed `--experimental-transform-types`; an unknown flag aborts Node outright rather than warning. The flag set and the TypeScript transpiler options are now taken from what the Node build in hand accepts.
- pnpm-installed extensions resolve their dependencies: `--preserve-symlinks` made a package reached through the `.pnpm` store resolve from the link site instead of the store. The flag existed only for the staged-entry mechanism and is gone with it.
- An extension published as ESM without `"type": "module"` — the shape npm packs by default — no longer fails on `export`.
- Node is found under nvm, fnm, volta, asdf, mise, nodenv, n, Homebrew and system packages even when a spawned process inherits no `node` on `PATH`, and a broken or chatty shim no longer hides a working install behind it. The chosen runtime is added to the extension host's `PATH`.
- TypeScript published inside `node_modules` runs: Node refuses to type-strip any file under that path, which is where every installed extension and its dependencies live.

- JS extensions importing the pi SDK now resolve the surface upstream gives them. Node's type stripping kept type-only imports from package specifiers, so an extension importing a type such as `ApiKeyCredential` failed to load; and `@earendil-works/pi-ai`'s root entry no longer carries the global API, so imports of `complete`, `stream` or `getModel` resolved to a narrower module than upstream's jiti loader provides. The extension host now elides type-only imports from package specifiers and resolves the legacy surface from the same installed copy, leaving pinned installs untouched.
- Bun hosts resolve the SDK specifiers extensions import under their historical names (`@mariozechner/pi-tui`, `@earendil-works/pi-agent-core`, `@earendil-works/pi-ai/compat`), which previously only Node aliased. A package the extension installs itself still wins.
- Bun's implicit auto-install is disabled, so an unresolved import can no longer fetch a package from npm mid-session; dependencies come only from the explicit install step.
- Skill, prompt-template and slash-command frontmatter keeps the trailing newline that YAML clip chomping gives a closing `>` or `|` block scalar, matching upstream. Frontmatter consisting of an empty `---`/`---` block no longer panics.

### Changed

- orb now tracks upstream pi **0.82.1** (`b4f29368`); every item of the 0.81.1 → 0.82.1 delta is ported and the conformance goldens, embedded changelog, model catalog and version identity moved together. Second wave: `Tool.constrainedSampling` with OpenAI custom tool calls and strict/grammar flags across six providers; abortable provider retries owning the SDKs' backoff with an interruptible sleep; models-store ETag revalidation; compaction and branch summaries isolated with `cacheRetention: "none"` and fresh session ids; the Codex `previous_response_not_found` retry; OpenRouter cache breakpoints on tool results; and the catalog's reasoning-level derivation, at full ID-set parity with the published 0.82.1 package.
- Fixture extraction now scrubs the terminal-identity environment (`GHOSTTY_RESOURCES_DIR` alone flipped the theme to truecolor), fixing most of the documented macOS extraction irreproducibility.
- Conformance extraction now runs against upstream 0.82.x: it synthesizes the generated
  `providers/data/.manifest.json` that `providers/all.ts` began importing, writes synthesized
  provider catalogs in the flat or grouped-by-API shape the checked-out revision expects,
  records the Anthropic provider's resolved credential verbatim so a headers-only resolution is
  captured, derives subscription-provider APIs from the provider factory, and supplies the
  session scope the `/models` command now reads. `UPSTREAM.lock` and every committed manifest now
  pin 0.82.1, with Linux CI regenerating the complete fixture tree before release.

## [0.4.6] - 2026-07-25

### Added

- Native mouse support across interactive mode. Click a row in the session tree to select it, click the `⊞`/`⊟` marker to fold or unfold a branch, and double-click to open it. Clicking also works in `/resume`, `/settings`, `/model`, permission prompts and extension selectors — single click highlights, double click confirms — and clicking an autocomplete suggestion accepts it. Click anywhere in the input editor to place the cursor, and the wheel scrolls inside selectors as well as the transcript. Text selection is unchanged: hold shift to drag-select over any clickable surface, and the scrollbar, wheel-detach and `ctrl+end` reattach behave as before. Terminals without SGR mouse reporting stay keyboard-only.

### Fixed

- Web search and page fetching returned nothing for any page larger than roughly 50 KB while still reporting success; readable extraction now keeps block structure so truncation returns the head of the page instead of an empty result.
- `fetch_content` now rejects loopback, private, link-local and unresolvable destinations, and re-validates every redirect against the same rules.
- Permission `path` rules now also match paths named inside a bash command, so a rule that denies a file is no longer bypassed by reading it through the shell.
- Streaming responses no longer accumulate quadratically: a 64 KB tool call is about 28x faster and allocates about 28x less. Emitted bytes are unchanged.
- Lone UTF-16 surrogates split across streaming chunks are preserved instead of being replaced with U+FFFD, so emoji in tool arguments survive chunk boundaries.
- Editing a session label in a terminal narrower than the label no longer panics the renderer.
- The session tree no longer rebuilds in quadratic time; large sessions stay responsive per keystroke.
- `orb -p` no longer exits 0 with empty output when a prompt fails before producing a reply, such as on context overflow.
- Extension host shutdown can no longer block indefinitely when a grandchild process inherited the host's stderr.
- `orb --help` no longer waits for configured MCP servers to connect.
- `@file` completion now uses orb's managed `fd`, so it works without a system `fd` on `PATH`.
- Subagent progress widgets are cleared when a run ends, and a failing parallel child is reported as an error rather than a successful result.
- `recall` falls back to word overlap, so a query no longer has to be a literal substring of a stored memory.
- Web search honours an explicit `provider` in `web-search.json`, decodes non-UTF-8 pages, rejects binary responses, and no longer echoes provider error bodies that can contain an API key.
- Compaction cut-point selection now counts earlier compaction entries, so a second and later compaction retains the same history upstream retains instead of compacting too little and risking overflow.
- Unified patches now number the second and later hunks correctly; multi-edit patches previously reported the wrong new-file start line.
- Serializing a session containing an unprojectable custom message no longer panics.
- A legacy session that is too small to compact now reports "Nothing to compact" instead of failing.
- Tool execution updates are delivered in order and no longer overlap; concurrent delivery could make streaming output visibly regress. Updates still reach the sink without the tool waiting on it.
- Extensions handling `tool_call` and `tool_result` now receive the prepared arguments the tool actually executes, so documented argument rewriting works; previously the edit silently changed only the recorded call.
- `Dispose()` now cancels every `SubscribeChan` it handed out, so a long-running embedder no longer leaks a goroutine per subscription.
- A disposed session refuses further work instead of quietly calling the model and persisting the turn.
- Concurrent settings writes no longer lose updates, and a failed write no longer leaves the in-memory value ahead of what was persisted.
- The chat gateway's `/stop` is bounded by its own worker pool instead of spawning a goroutine per message, and a permanently failing handler now gives up instead of retrying forever.
- The chat gateway reuses a conversation's session manager between messages instead of re-reading and re-parsing the whole session file on every inbound message.
- Disposing a session or reloading plugins while subagents were running could terminate the host process; child work now fails that child instead.
- Parallel subagent runs are capped at 32 children per call, so one tool call can no longer fan out as wide as the model asks.
- A JavaScript extension host that dies with a fatal error no longer leaves the terminal staggered; its output is line-normalised while stderr is a terminal.
- `orb install` now declares the package it installed in the install root's `package.json`. Packages are still fetched natively, so npm remains optional, but an undeclared entry looked extraneous to npm and the next `pi install` deleted it while `settings.json` still listed it.
- `--list-models` now reports settings errors instead of silently listing against defaults when `settings.json` fails to parse.
- Compacting a disposed session is refused instead of summarizing through the model and rewriting history.
- Refreshing the model catalog left a zero-byte `models-store.json.lock` file behind, which permanently broke `pi update --models` for a coexisting upstream pi: upstream locks with `proper-lockfile`, which creates the lock as a directory and treats any existing path as held. Orb now uses the same directory protocol, removes the lock on release, and reclaims a leftover file from an older Orb release. Delete a stale `~/.pi/agent/models-store.json.lock` once to recover.
- Token costs recorded in sessions could differ from upstream by one unit in the last place in release builds. The compiler fused a multiply and an add on arm64, which the race-instrumented test builds did not, so the shipped binary wrote values the test suite never saw. `make check` now also verifies the byte-compared surfaces in the shipped build shape.

### Changed

- Bundled plugin tools now describe every schema property and declare their required arguments.
- Task list state moved into tool-result details, matching upstream's `todo` extension, so it survives resume and stays correct across branches.
- `make fixtures-check` runs the reciprocal TypeScript-reads-Go gates before the fixture diff; a fixture difference previously aborted the target and skipped them silently.

## [0.4.5] - 2026-07-25

### Fixed

- Terminal shutdown now stops the session picker's reader and restores keyboard mode on the same screen where it was enabled, preventing frozen input and CSI-u leakage into the shell on macOS.
- JavaScript extension reloads no longer block the host reader, change the parent terminal mode through inherited stderr, or crash on late stale-context UI events.
- Stale autocomplete results can no longer rewrite a complete slash command such as `/plugins` when Enter is pressed.
- Double-Escape now opens the session tree at the current leaf with pi-compatible search, filters, paging, branch folding, copy, and labels.
- Node caches compiled extension modules between runs, reducing repeat startup time with JavaScript extensions enabled.

## [0.4.4] - 2026-07-24

### Fixed

- Extension hosts shut down with Orb instead of becoming orphaned and crashing later with `EPIPE`.
- Large sessions remain available to extensions without duplicating the transcript across bridge snapshots, and stale asynchronous extension actions are isolated instead of panicking Orb.

## [0.4.3] - 2026-07-23

### Fixed

- Extensions retain access to hoisted transitive Node dependencies after staging.
- Typeless TypeScript extensions start quietly, and the custom-model example uses the current upstream shape.

## [0.4.2] - 2026-07-23

### Fixed

- Extensions can reuse SDK packages from an installed `pi`; incompatible extensions remain isolated warnings.

## [0.4.1] - 2026-07-23

### Fixed

- Loading frames reuse incremental session totals; Ctrl-C exits from an empty editor, and quit drains Ghostty/Kitty key releases before returning to the shell.
- The session tree keeps linear conversations flat and adds indentation and connectors only where branches exist.

## [0.4.0] - 2026-07-23

### Changed

- The memory SDK moved from `codingagent/memory` to root-level `memory` before external adoption, changing its import path to `github.com/OrdalieTech/orb/memory`.

### Fixed

- Memory distillation now derives provider authentication through the model registry and cannot block session shutdown beyond 30 seconds.
- OpenRouter Anthropic caching now anchors the latest tool result and enables cache controls for the `~anthropic/*-latest` aliases.

## [0.3.4] - 2026-07-23

### Added

- An Orb-original `codingagent/memory.Store` SDK seam ships with an append-only, locked JSONL file store and optional semantic-search interface.
- A fifth bundled-but-dormant memory plugin adds `remember`/`recall`, bounded startup index injection, opt-in session distillation, and custom-store injection.

### Changed

- Mouse selection keeps scrollbar drags captured and double-clicks copy the visible sentence.

## [0.3.3] - 2026-07-23

### Added

- Left-dragging in interactive mode highlights visible text, holds the viewport stable during streaming, and copies the selection on release.

## [0.3.2] - 2026-07-23

### Changed

- Interactive mode collapses the idle/working spacer and adds a one-column clickable scroll thumb.
- `orb update` now reports installed package versions dynamically and `--extensions` names every package that changed.

## [0.3.1] - 2026-07-22

### Changed

- `orb update` now reports whether the running release is current before showing reinstall instructions.

### Fixed

- Permission `path` rules canonicalize both the rule pattern and the candidate path, so rules on
  symlinked locations (e.g. macOS `/tmp`) match reliably.
- Extension-host dialog cancellations arriving before the handler registers are preserved instead
  of dropped, removing an intermittent hang in custom-component flows.

## [0.3.0] - 2026-07-22

### Added

- A bundled-but-dormant tasks plugin adds the `todo` tool and live session checklist, enabled through settings, `orb plugins`, or `/plugins`.
- A bundled-but-dormant websearch plugin adds Exa, Brave, and Tavily search plus lightweight HTML/text fetching.
- A bundled-but-dormant subagents plugin adds injectable in-process scout, worker, and reviewer child sessions with bounded parallel execution.
- A bundled-but-dormant permissions plugin adds last-match-wins allow, deny, and ask rules with permissive audit-only defaults and inherited subagent policy.
- `orb chat <platform>` runs every built-in chat adapter through one durable CLI gateway system.
- An out-of-process extension host runs the full JavaScript/TypeScript extension API through a
  local Node.js or Bun process, including providers, UI callbacks, state synchronization, package
  dependency materialization, and the PATH-to-orb compatibility shim.

### Changed

- JavaScript and TypeScript extensions now require local Node.js ≥22.6 or Bun. Without either
  runtime, orb reports one clear diagnostic while skills, prompt templates, MCP servers, and
  built-in tools continue to work.
- Interactive mode now keeps the status, extension widgets, input, and footer fixed at the bottom
  while the transcript scrolls independently. Mouse-wheel or `Ctrl+PageUp` scrolling pauses live
  follow, and scrolling down or pressing `Ctrl+End` returns to the latest loading or streamed output.
- Huge transcripts now cache stable message layout and render only the visible window plus a changed
  tail, keeping loading and streaming frame cost independent of conversation length after warm-up.

### Fixed

- Subagent children now inherit request authentication from the parent model registry and surface
  provider stream errors instead of reporting an empty final response.

### Removed

- The embedded Sobek JavaScript engine, esbuild transpiler, Node compatibility shims, vendored
  TypeBox runtime, and their bridge-only conformance fixtures.

## [0.2.1] - 2026-07-22

### Fixed

- `terminal.clearOnShrink` now erases vacated visible rows with the differential renderer instead
  of clearing and replaying the terminal, so streamed responses no longer destroy scrollback when
  their Markdown or loading layout becomes shorter.

## [0.1.3] - 2026-07-22

### Fixed

- `orb update --extensions` now reconciles installed Git packages pinned to abbreviated commit
  IDs from the existing clone instead of passing the abbreviation as an invalid remote fetch ref.
- Live TUI redraws disable xterm-compatible scroll-on-output mode while Orb is running, so
  supporting terminals keep a user's scrollback position during loading and streamed responses.

## [0.1.2] - 2026-07-22

### Added

- A reproducible public-extension compatibility harness locks the 44 most-downloaded valid Pi
  packages, compares stable load and registration behavior against Pi 0.81.1, audits each primary
  workflow, and measures seven offline command handlers plus Piolium's knowledge-base workflow.

### Changed

- Synchronized the complete in-scope upstream target to pi 0.81.1: compaction and branch-summary
  retries with lifecycle events, the restored default stream fallback, deferred interactive model
  refresh, Kimi K3 compatibility metadata, and regenerated Gemini catalogs and conformance fixtures.
- Releases now include a checksummed deterministic source archive that CI rebuilds before publish;
  the Homebrew publisher uses GoReleaser's current cask configuration.

### Fixed

- `--no-extensions` now disables discovery while preserving explicit `-e` extensions, and the
  upstream `--theme`/`--no-themes` resource-selection flags are available.
- JS extensions can import `buffer`/`node:buffer`, append transcript streams with
  `fs.createWriteStream`, resolve the pi-ai root as the upstream compat superset, and use
  `import.meta.dirname`/`filename` to locate bundled resources from the package directory.
- Popular extensions can use common `fs` realpath/copy/remove/access APIs, their promise
  counterparts, and synchronous argument-safe child processes through `execFileSync`.
- OpenAI and Azure Responses requests now match the pinned SDK's ten-minute header timeout and
  `X-Stainless-Timeout` wire format, while Codex error fallbacks stringify parsed events and drop
  non-string event types like upstream.
- Bedrock payload hooks preserve a deleted `inferenceConfig`, Vertex ADC reports unknown metadata
  detection modes verbatim, and Anthropic's subscription warning survives OAuth refresh failures.
- Model generation now requires an explicit NVIDIA NIM listing instead of an invented fallback,
  while concurrent and cancelled remote-catalog refreshes preserve upstream cache semantics.
- The extension runtime now supports Piolium child sessions and its filesystem, streaming decode,
  and cancellation workflows, alongside the Node/SDK surfaces used by more ecosystem packages.
- Bundled dependencies now keep module-local `import.meta` paths, Node-compatible UID scoping, and
  `Buffer.byteLength`; this restores exact `pi-subagents /subagents-doctor` discovery of all eight
  shipped agents and Piolium's bounded file-reading workflow.

## [0.1.1] - 2026-07-21

### Fixed

- JS extensions and bundled dependencies can import the Node process built-in as `process` or
  `node:process`; both resolve to the existing process global.

## [0.1.0] - 2026-07-21

### Added

- Current upstream SDK surface: image-model registry and OpenRouter catalog, typed RPC client,
  public retry/overflow and skill-block helpers, custom-theme HTML export, and notify-only update
  checks with orb and upstream version identity.
- Release hardening: immutable CI action SHAs, fixture regeneration at tag time, strict changelog
  notes, clean-macOS checksum support, and a 754 KB amd64 linker-alignment reduction.
- Upstream pi 0.80.10 sync to `3a40794e`: tool-result and summary usage accounting, Qwen Token
  Plan and refreshed provider catalogs, deferred model refresh with upstream's offline quirk,
  public text and UUIDv7 helpers, RPC thinking levels, editor paste history, cursor cleanup, and
  regenerated conformance fixtures.
- Chat gateway wave 2: stdlib-only Slack, Teams, Discord, Messenger, and Google Chat adapters,
  plus shared RFC 6455 and Meta Graph webhook helpers.
- jsbridge Node compatibility for real ecosystem extensions: `node:crypto` (randomUUID,
  randomBytes, createHash/createHmac with hex/base64/base64url digests), `node:http`/`node:https`
  (minimal server + client over Go net/http), `node:module` `createRequire`, and the
  `atob`/`btoa`/`TextDecoder`/`structuredClone` globals; fs shim errors are Node-shaped
  (`code`/`errno`/`syscall`/`path`, so `err.code === "ENOENT"` idioms work); `import.meta.url`
  is defined per bundle as the entry's `file://` URL; `.node` native addons and WebAssembly
  modules fail with explicit "not supported by the orb extension runtime" diagnostics.
- jsbridge pi-* module surface: `@earendil-works/pi-ai` exports `EventStream`,
  `AssistantMessageEventStream`, `createAssistantMessageEventStream` (upstream
  `utils/event-stream.ts` port) and `calculateCost`; `pi-coding-agent` exports `getAgentDir`,
  `getMarkdownTheme`, `VERSION`, `parseFrontmatter`/`stripFrontmatter`; `pi-tui` exports the
  full `Key` builder and `isKeyRelease`. Unknown imports from the pi-* shims now fail at first
  touch with a clear "not exported" error instead of resolving `undefined` and breaking later.
- Extensions from installed pi packages load in every session (`orb install` now delivers its
  main payload), and `-e npm:<pkg>` / `-e git:<repo>` performs upstream's temporary-install
  resolution instead of treating the spec as a literal path. npm/git package dependencies are
  installed through the settings `npmCommand` (default `npm install --omit=dev`), skipped when
  deps are absent or bundled, with a warning instead of a failure when npm is missing. The npm
  registry honors `npm_config_registry`, project and user `.npmrc` `registry=` lines, and
  nerf-darted `_authToken` bearer auth.
- Interactive extension shortcuts: `pi.registerShortcut` handlers now dispatch on keypress
  (matched before built-in keybindings, reserved bindings still win with a stored diagnostic),
  mirroring upstream interactive-mode dispatch and insertion order.
- RPC extension UI: the extension UI bridge is bound on every session rebind, so
  `extension_ui_request` events (notify, dialogs, status, widgets) stream to RPC clients and
  `ctx.hasUI` is true, matching upstream rpc-mode. MCP: `"disabled": true` on a server entry is
  honored as a disable switch (config portability from other MCP clients); one invalid
  `mcpServers` entry no longer disables the rest (per-entry warnings); explicit `maxRetries: 0`
  disables streamable-HTTP reconnect retries; startup connects run concurrently per server.

### Changed

- Synchronized the behavioral target to upstream pi 0.81.0 (`9c480b6a`): required stream injection,
  retained-tail session APIs, split public/coding compaction contracts, refreshed model and image
  catalogs, strict catalog validation, product assets, actions, and regenerated conformance goldens.
- Model generation now intersects NVIDIA NIM and consumes the live OpenRouter and Vercel catalogs;
  runtime catalog freshness follows upstream's `checkedAt`/`lastModified` rules.
- Interactive login now auto-opens OAuth URLs, uses the searchable fuzzy selector, reports exact
  completion/default-model outcomes, and warns once for Anthropic subscription extra usage.
- Renamed the repository, Go module, release artifacts, and CLI to `orb`, so it installs beside
  upstream `pi`; `orb update` now prints exact installer and Go routes.
- Releases, CI, and `go install` now pin Go 1.26.5. On identical source, the in-memory 1,000-turn
  Processor core and F12 renderer are each 2.8% faster; no-prompt startup is 1.7% slower, minimal
  session creation is 4.8% slower, and the stripped Linux binary is 0.9% larger than Go 1.25.0.

### Fixed

- Closed 52 provider, catalog, and login parity gaps, including Codex consumer cancellation and
  zstd transport, OpenAI/Azure timeout and pricing behavior, lossless unknown pi-message events,
  Bedrock payload hooks, Mistral streamed arguments, Cloudflare auth, and OAuth credential wire data.
- Turn refresh now carries prompt, tools, model, and thinking changes into the next provider call;
  custom and branch-summary entries count toward compaction; model/thinking mutations share
  persistence and extension events; provider-header hooks run before affinity headers.
- CI now pins the signed Node 24 `actions/checkout` v7.0.1 commit instead of the deprecated
  Node 20 action runtime.
- Hosted macOS verification now handles APFS realpath, case, and Unicode normalization without
  weakening Linux coverage; interactive session replacement is race-free and custom extension
  messages request their render deterministically.
- Session entry IDs no longer copy the complete ID index before every append, removing quadratic
  allocation growth from long sessions while preserving collision handling.
- Interactive history renders skill invocations as the upstream collapsible skill block plus an
  optional separate user message instead of exposing the raw `<skill>` envelope.
- Long-session compaction checks now walk directly from the active leaf to the latest compaction,
  avoiding a full cloned branch on every turn; the retained 20,000-entry benchmark is allocation-free.
- Resource discovery now deduplicates canonical paths in linear time and reuses package metadata,
  cutting minimal agent-session creation from about 49 ms to 32 ms on a 25-skill install.
- Chat gateway hot paths allocate less and wake only the worker needed, with wire, authentication,
  Unicode, recovery, and per-conversation ordering behavior unchanged.
- `make test` and the fixture race checks explicitly enable CGo for Go's development-only race
  runtime, so an inherited `CGO_ENABLED=0` no longer prevents the gate from starting; every product
  and release build remains static with CGo disabled.
- RPC state responses can no longer overtake the prompt acknowledgement that initiated a session
  replacement, while extension UI replies remain live during that replacement.
- Chat wave-2 transport hardening: WebSocket message limits cannot overflow,
  Slack file tokens stay on Slack hosts, Google Chat JWKS refreshes and
  per-space writes are throttled, Discord reconnect/heartbeat state is
  bounded per connection, and Teams conversation state is bounded.
- SECURITY: `orb --help` and unknown-flag invocations no longer load untrusted project settings.
  Previously those paths constructed settings without the project-trust gate, so an untrusted
  project's `mcpServers` could execute arbitrary commands and make network requests from the
  most innocuous invocations.
- RPC mode dispatches extension commands (`/mcp`, ...) before model/API-key preflight, matching
  upstream agent-session ordering — MCP diagnostics work on keyless installs.
- Extension factories ran twice per startup (duplicated side effects); the resource loader now
  adopts the pre-loaded registry once and only `Fresh()`es on real reloads.
- MCP tools survive session registry rebinds: re-running the MCP extension factory re-registers
  discovered tools on the new API instead of silently dropping all of them; `Start()` failures
  surface as warnings; child exit statuses no longer report as `session_shutdown` extension
  errors; a tool call failing with EOF deactivates that server's tools immediately.
- Interactive `/reload` leaked ~16 MB per reload (previous jsbridge loader VMs were never
  closed); RSS now plateaus.
- `registerEntryRenderer` receives the full custom session entry (`entry.data` works) instead
  of the bare data payload; `ctx.compact()` `onComplete`/`onError` fire even when the
  dispatching event's context is gone.
- Skills parity edges: nested ignore-file basename patterns scope to the ignore file's own
  directory and root-anchored `/patterns` match at any depth (upstream npm-ignore semantics,
  bug-for-bug); non-string frontmatter `name`/`description` reject the skill with upstream's
  type-error warning shape; collision diagnostics trail all warnings; headless (`-p`/RPC) runs
  no longer print per-skill validation warnings (interactive keeps them, with paths).
- `--list-models` creates the full runtime so extension-registered providers appear (but skips
  MCP servers, which contribute tools not models, so model enumeration no longer spawns and
  connects them); `--help` documents `--extension/-e` and the package subcommands; package git
  operations are quiet (`-q`, no detached-HEAD advice).
- RPC extensions see a live `ctx.ui` on `session_start`: the session defers its start until the
  RPC extension UI is bound, so startup `notify`/`setTitle`/`setWidget`/`setStatus` calls reach
  the client instead of firing against the headless noop UI.
- Ported upstream's `docs/providers.md` and `docs/models.md`, which the "No API key found"
  guidance and the system prompt reference; the guidance falls back to the hosted copies when no
  docs directory ships next to the binary.

- Streaming TUI flicker: long/streaming bash tool output is no longer rendered uncapped, which
  had pushed the block above the viewport and forced a full-screen clear (ESC[2J) on every
  streaming update (measured ~192 full clears over 260 tool-delta frames). Collapsed tool output
  now shows a bounded preview of the last visual lines with an "(N earlier lines, … to expand)"
  hint, mirroring upstream's bash renderer; `!` bash-mode output caps while still running, not
  only when complete. Ported upstream's `truncateToVisualLines`; guarded by a renderer-level test
  asserting zero full-screen clears during in-viewport streaming, plus a WP450 byte-parity golden.
  The concurrent tool-component render race (torn frames during rebuild) was fixed separately.

Full-parity port of upstream pi v0.80.10 (`3a40794e`). Release candidate: every locally
provable M1–M5 criterion is green; the owner-gated verification remainder is listed in
the M5 trim checklist (retired).

### Added

- Full TUI parity with upstream pi 0.80.10: components, application frames, all interactive
  commands, `ctx.ui` lifecycle, themes, terminal images, clipboard command paths (M3).
- Headless parity: print/JSON/RPC modes, upstream RPC suite compatibility, eight provider API
  shapes, Anthropic/ChatGPT-Codex/Copilot/xAI OAuth flows, MCP client, packages and project trust,
  JS extension bridge runtime with non-UI API and node shims (M1–M2 plus consolidated expansion).

- JS extension bridge `ctx.ui`: dialogs (select/confirm/input/editor), notifications, status,
  widgets, footer/header factories, hidden-thinking label, working indicator and message, title,
  theme access and switching, tools-expanded state, autocomplete providers, and AbortController —
  seventeen more upstream single-file examples run unmodified.
- JS extension bridge custom UI (gate G3): `ctx.ui.custom` with overlay options and
  `OverlayHandle`, focusable components, `setEditorComponent`/`getEditorComponent`, and the
  `CustomEditor` base class backed by the real built-in editor — modal-editor and six more
  custom-UI examples wired.
- JS extension bridge example matrix (M4): 61 of the 69 upstream single-file extension examples
  (88%) run unmodified — pi-tui `Text`/`Box`/`Container`/`Spacer`/`Loader`/`CancellableLoader`
  component classes, `BorderedLoader`/`DynamicBorder`, `convertToLlm`/`serializeConversation`,
  truncation utilities, `CONFIG_DIR_NAME`, a `node:readline` shim, live message/entry renderers,
  and Node-style `execSync` errors; superseded by `docs/sync/ecosystem-extension-matrix.md`.
- JS extensions load in the product: settings-configured and project extension paths plus the new
  `--extension`/`-e` flag route through the bridge loader into the shared registry; `/reload`
  rebuilds changed bundles and replaces per-path VMs.
- OpenRouter image-generation client (`openrouter-images` API shape): non-streaming Chat
  Completions request with image/text modalities, data-URL result decoding, and the `ai/api`
  `GenerateImages` dispatch entry point.
- SDK parity helpers mirroring upstream exports: `tools.NewCodingTools`/`NewReadOnlyTools`
  bundles and public `ai.CalculateCost`, `ai.SupportedThinkingLevels`, `ai.ClampThinkingLevel`,
  `ai.ModelsAreEqual`, `ai.HasAPI` (private duplicates removed).
- `settings.httpProxy` is honored: exported as HTTP(S)_PROXY for pi-managed clients unless the
  environment already sets them (upstream http-dispatcher semantics).
- Release machinery: goreleaser config for linux/darwin × amd64/arm64 with ldflags-injected
  version, a tag-triggered release workflow that re-runs the full gate and extracts notes from
  this changelog, a checksum-verifying curl install script, and CI running `make check` on every
  push. Update checks remain notify-only (gate G4 resolved).
- README newcomer path: install, first session, SDK embedding, and running upstream extensions.
- `/session` shows upstream's full cost panel: cached/uncached prompt split, per-model cost
  breakdown (`provider/responseModel`, sorted by cost), and "Cache Re-billed" totals from the
  ported cache-stats arithmetic (upstream unit cases included).
- `/settings` gains upstream's "HTTP idle timeout" entry (30 sec/1 min/2 min/5 min/disabled),
  persisted to `httpIdleTimeoutMs` and applied to the next request.
- `/export` HTML pre-renders custom extension tool calls/results through their TUI renderers
  with upstream's ANSI-to-HTML conversion, and embeds the active tool list.
- opencode models send `x-opencode-session`/`x-opencode-client` session-affinity headers on
  every request; the per-request stream session id now also reaches providers from the CLI
  runtime path (prompt-cache keys and affinity headers for Anthropic/OpenAI/Mistral/Codex).
- Tool headers `~`-shorten home paths and emit OSC 8 `file://` hyperlinks in terminals that
  support them (upstream render-utils).
- Six upstream numbered regression tests ported: message_end cost override (3982), explicit
  provider retry guidance (6019), pending tool renders surviving chat rebuilds (4167),
  session_start render/notify ordering (5943), queued extension slash follow-ups staying raw
  text (2023), and the extension factory cache (bundle cached, factories re-run).
- Typed per-tool event accessors in `codingagent/extensions` (`BashToolCall`/`BashToolResult`
  through `LsToolCall`/`LsToolResult`) — the Go analog of upstream's `isBashToolResult`-family
  type guards over the tool_call/tool_result union.
- `ai.ParseStreamingJSON` exports the streaming tool-call argument parser publicly, matching
  pi-ai's `parseStreamingJson` index export (delegates to the internal partial-JSON port).
- Extension UI kit exports from `codingagent/modes`: `ExtensionSelectorComponent`,
  `ExtensionInputComponent`, `ExtensionEditorComponent` (with constructors) and the
  `KeyText`/`KeyHint`/`RawKeyHint` hint helpers from upstream's "UI components for extensions"
  index block.

### Fixed

- Legacy app-scoped keybinding names (`interrupt`, `expandTools`, `tree`, ...) now migrate to
  their namespaced ids when `keybindings.json` loads, completing upstream's
  `KEYBINDING_NAME_MIGRATIONS` table; previously only the `tui.*` names migrated.

- Footer shows `detached` on a detached HEAD (was the literal `HEAD`), matching upstream's
  footer-data-provider.
- Live extension custom messages (`display: true`) render in the interactive transcript as they
  arrive; previously only the rebuild-from-entries path showed them.
- Selector lists use upstream's select-list palette (accent selection, muted descriptions);
  the previous unknown `selectedText` color crashed once a real theme was active.

### Changed

- Conformance extraction is environment-independent (COLORTERM pinned, deterministic fixture cwd).
