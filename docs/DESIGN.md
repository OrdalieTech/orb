# Orb design system

Orb should be as calm and easy as the best chat apps, and still feel like an instrument. Prose
comes first in a comfortable reading column. The machine's work folds into quiet lines you can
open. Every drawn line carries a real value. And Orb keeps its own identity: kanji stamps and
title cards, the Iosevka family, and one full-vermilion moment when the agent needs you. It
draws on ChatGPT's calm, the warmth of friendly chat apps, Evangelion's interfaces and
instruments (Teenage Engineering's screens, music plugins, terminals that draw). This file is
the contract for Web, Desktop, Android and iOS; when a platform can't do something exactly,
match the intent and say so in the commit body.

## Principles

1. **Two voices.** Orb Sans (proportional) for what people read and write: prose, titles,
   messages, labels, buttons. Iosevka Term Curly (monospace) for what machines produce: code,
   commands, paths, step lines, numbers, keys.
2. **Reading first.** One centred column (740 max), prose at 15.5 with generous line height, the
   work of tools folded into one line per turn. Nothing competes with the answer.
3. **Every drawn line is a measurement.** Dials, orbits, traces and timelines encode a number the
   view really has. No decorative lines, stripes, glows, mascots or illustrations, and a grid or
   ruler only where it marks real units. Curves draw relations (the route), straight lines draw
   time. The one spectacular piece is Overview's activity field; everything else stays quiet.
4. **Colour is a touch, never a pane.** State colour lives in stamps, short text, keys, traces and
   dial arcs. The one exception is the question takeover, which is full vermilion on purpose.
5. **Flat content, lifted controls.** Everything is separated by tone, never by lines: no
   outlined boxes, no side borders or accent stripes, no seams. What floats over content
   (composer, menus, sheets) sits one fill step brighter than what is under it.
   Only floating controls (the Duo rail, round icon buttons, the jump to latest key) also lift, with one soft shadow; content surfaces never cast one.
6. **Lowercase, plain labels.** No uppercase or letter-spaced micro-labels, no numbered section
   labels, no text under 12px, prose at most 70 characters wide.
7. **Frequent actions are instant.** Anything done 100 times a day (switching conversations,
   typing, sending) has no animation or at most 120 ms.

## Tokens

Two themes. Dark is the default; light is neutral aluminium grey (never beige or warm paper).
All text is at least 4.5:1 against its surface; `faint` is the floor for text.

| token | dark | light | use |
|---|---|---|---|
| `side` | `#0A0B0A` | `#DADAD8` | sidebar |
| `panel` | `#121312` | `#E7E7E5` | main pane background |
| `raised` | `#191A18` | `#F3F3F2` | composer, code, roster hover, assistant bubble (dark) |
| `recessed` | `#1F201D` | `#DCDCDA` | assistant bubble (light), inline code, keys, chip hover |
| `sunk` | `#2A2B27` | `#CDCDCA` | user bubble, active and hovered sidebar row, done stamp |
| `track` | `#34352F` | `#C2C2BF` | the faint full-range line under every drawn value |
| `fg` | `#E8E6E0` | `#111111` | primary text, needles, dots, send button |
| `mute` | `#C9C7BF` | `#333333` | secondary text |
| `meta` | `#A5A29A` | `#4F4F4D` | labels, previews, device names |
| `faint` | `#85827B` | `#686866` | ages, captions, key hints, group labels |
| `rupture` | `#FF4E26` | `#EC401A` | needs-you: stamp fill, question takeover |
| `rupture-ink` | `#FF4E26` | `#B8300F` | red text on panes (question preview, "now") |
| `crimson` | `#C73D1E` | `#A52D12` | failed stamp, failure text |
| `amber` | `#F9AE77` | `#B5480C` | working: stamp, running time, live trace |
| `on-amber` | `#101110` | `#FFFFFF` | text on the amber stamp |
| `active` | `#5ABDAC` | `#0F6B5C` | approved (承認), timeline end node |
| `plus` / `minus` | `#5CC48F` / `#FF7A5C` | `#1E7E5B` / `#B23A1E` | diff counts |

Floating surfaces (composer, menus, sheets) use `raised` in light and `recessed`
in dark. Floating controls add one soft shadow, `0 2px 8px` black at 6%, in both themes;
the composer stays flat. Panels and windows over content (the model
panel, menus, pickers, the Settings window) get a hairline edge, `0 0 0 1px` black at 9% in light
and white at 8% in dark, and a two-layer shadow: panels `0 2px 6px` at 6% plus `0 8px 24px` at
10% (dark 40% and 50%), windows `0 2px 6px` at 6% plus `0 18px 50px` at 16% (dark 40% and 60%).
A window's veil blurs what is behind it (10px, saturation 85%) and lightens it in light
(`#E7E7E5` at 35%) or darkens it in dark (black at 40%), so the window is the clearest thing on
screen. Prototype `v23-modal-d-*`.
On iOS, Settings and the model selector are the system's own sheet and popover instead (owner on
the Duo, 2026-12-20: "closer to native components", "round much more the modals", "blur looks
like shit"): Settings is a sheet fitted to its list (about 600×540 on wide screens, the full
sheet folded) with the system's slide, dimming, corner rounding and swipe down; the model
selector is a 280-wide popover on the composer's chip; its rows sit in grouped cards of radius 12
and its switches are the system toggle tinted `fg`. No hand-made veil, blur or shadow on iOS.

Device hues keep each platform's existing hue table (a peer keeps its hue everywhere). Syntax
colours stay as they are. Dial and orbit arcs use `fg` below 50%, `amber` from 50%, `rupture`
from 70% (context) or 90% (plan windows).

**Type.** Orb Sans Regular, Medium and Semibold for the human voice (`orb_sans_*`: a custom
Iosevka build with Aile's letterforms, 640 wide, x-height 505, from
`platforms/desktop/orb-sans.toml`, with tracking of -65 units and word spacing of -50 baked in by
`fonts.py`, so no app adds letter spacing of its own, with one exception: the assistant's prose
(paragraphs, headings, list items, quotes) reads -0.017 em tighter, about -0.25 at 15, while
inline code in it stays at 0; owner on the Duo, 2026-12-20); Iosevka Term Curly
Regular to Bold for the machine voice, plus Light 300 for numerals in headers, rows and pills,
and Thin 100 for the big Usage numerals. All are in `platforms/desktop/assets/font` and
`platforms/browser/web/src/fonts` (regenerated by `platforms/desktop/fonts.py`). Kanji use the
platform's serif CJK face (Hiragino Mincho, Yu Mincho, Noto Serif CJK JP) at weight 800,
squeezed horizontally to 80%; Android bundles only the kanji the apps write (`KANJI` in
`fonts.py`, which rebuilds `kanji.otf`), so a new title or stamp adds its glyphs there. Desktop sizes: 12 caption, 12.5 previews and labels, 13.5 UI and
step lines, 14 sidebar titles, 15 messages and composer, 15.5 prose, 15 header and
pane titles, 22 Light header numerals, 40 and 72 Usage numerals, kanji 34 on pane headers, 56
on New, 76 on the question. Phones and the Duo's outer screen read a little smaller and denser:
14.5 prose, 14 messages and composer, 13.5 UI, 12.5 step lines, 15 titles, 12 captions; the
Duo's inner screen uses 15, 14.5, 14, 13, 15 and 12.5.

**Shape and space.** One scale on every app (owner, 2026-12-21: "we like the menus with curves",
the iOS app being the reference): 2 for stamps and key glyphs, 6 for a choice inside segmented
keys, 8 for rows, chips, code, step lists, buttons and the send button, 10 for message bubbles
and choices, 12 for the composer, menus, popovers and grouped cards, 16 for windows and sheets
the app draws itself. What sits inset in a panel takes the next step down, so the two curves run
together. Floating controls are fully round: the
Duo rail is a capsule, a floating icon button (the phone's new button, a
rail item's selection) is a circle. 4px grid; rows 7 to 8 vertical padding; 2px between stacked rows. Strokes for drawn data
are 1.25px (scale with density), round caps and joins.

## Layout

Every screen works at every window size the apps allow, desktop from 640×480 and web from 320
wide, up to 2560 and beyond (owner, 2026-12-21, "work out the desktop app and web app on any
screen dimensions"). Content keeps its reading width and centres; nothing grows past what it is
for (an orbit, a field, a list caps its width), and nothing is cut while there is room to wrap:
names, accounts and titles wrap to a second line before they ellipsize, and an ellipsized one
shows whole on hover. Below 720 the desktop and web stack what sat side by side (Usage's
orbits and numbers, Settings' nav and page become a list that pushes, the Overview roster
drops cost, then context, then trace, in that order). Floating windows (Settings, search,
model selector) keep 24 of margin to the window edge and scroll inside. Checked at 640×480,
800×600, 1024×700, 1280×800, 1440×900, 1920×1080 and 2560×1440, and on the web also at 360,
390, 768 and 1024 wide.

**Desktop and wide Web.** Two columns, no seams: a 272px sidebar (`side`) and the main pane
(`panel`). No status line: its controls live in the composer.

- **Sidebar.** Only conversations, as minimal as a good chat app. Top: two square icon buttons
  at the right, search (`⌘K`, opening the search panel) and new conversation (`⌘N`); the web
  puts the wordmark at the left, the desktop app none, since it crowded macOS's window buttons
  (owner, 2026-12-21), and its empty head drags the window. No
  navigation list. Then one list of conversations, never grouped by device: working ones lead,
  newest run first (they are active now, and steps streaming in never make them trade places),
  then the rest by latest activity. Subtle date labels split it, sentence case, caption size,
  `faint`, no line or fill, 14 above each but the first: `Today` (working ones always fall
  here), `Yesterday`, `Last 7 days`, `Last 30 days`, then the month (`November`, with the year
  when it is not this one), by the row's latest activity in local time. The list fades into the
  top bar over its first 32 and into the footer over its last 32, each only while more of it
  lies that way, as the conversation's log fades under its header. The edge between the sidebar
  and the pane drags its width (200 to 420, default 272; the cursor turns to resize over a 6 wide
  strip on the edge) and the width is remembered. Rows carry no prefix of any
  kind (no icon, stamp, trace, avatar or diamond in front): the owner rejected that pattern.
  A row is one line (owner, 2026-12-21, chose it over two tighter lines and over folder
  groups, "really just manage that sidebar better"), 34 tall with 2 between rows, radius 8: the
  title (sans 14, never wrapped, cut with an ellipsis, at a word where the app measures its text) and, right-aligned, the age in
  `faint` numerals, or the running time in amber Light numerals while working, or `now` in red
  ink when it needs you, then the unread dot. A conversation on another device names it before
  the age in `faint` caption (`MacBook Pro 12m`), cut with an ellipsis past 84 wide, enough for
  `MacBook Pro` or `ordalie-lab-3`, so the title keeps the rest and a wider sidebar gives its
  room to titles (a share of the row cut either the title, at 40%, or `MacBook …`, at 30%); this device's name is never shown, nor the folder. A second line,
  caption size, opens under the title only while there is something to say: the current step
  in `muted` while it works, the question in red ink while it asks, `Failed: …` in crimson
  after a failed run until it shows (the row is then 52 tall). Nothing else takes a second line
  (no folder, no starter, no last answer): the conversation's header says those. The title is
  semibold when it needs you or has unread answers. Active and hovered rows are a `sunk` fill,
  the active title semibold. Footer: `this computer` and the device count
  (`3 devices`; `pair a device` when it is alone), opening devices and pairing,, and one square grid button that opens Overview, Usage and
  Settings. The width is resizable by dragging the edge; no settings field.
- **Folders (desktop).** The person's own, never made for them (owner, 2026-12-28): they sit above
  the date groups, and what is in none stays under its date. The header is a date label with the
  count and a chevron, no icon. Right-click makes, renames and deletes them, dragging files and
  reorders, and deleting one returns its conversations to their dates. A closed folder shows the red
  `now` of a question, else the unread dot. They are kept on this computer (`tiles.json`).
- **Rename.** A double click on a conversation's row, or on its title in the header, opens rename;
  the header's title still drags the window.
- **Sidebar length.** The list holds a month (owner, 2026-12-21, "no need to load all of them…
  show them progressively and auto hide convo >30 days"): Home sends the conversations active
  in the last 30 days, plus any working, asking, unread or open whatever its age, and counts the
  rest (`home.older`). The list ends with `Older conversations · 412` in the date labels' style;
  reaching it (scrolled into view, or a click) asks for the next 100 (`older` intent), which
  arrive under their month labels, and so on. Rows draw lazily, only what is on screen and a
  screen around, so a long history costs nothing. Search reaches everything: the panel also
  asks the view (`search` intent, up to 50 matches over every conversation) and shows what
  Home does not list under an `Older` label.
- **Finished answers.** A conversation that answered while it was not on screen (`unread` > 0)
  says so with a badge, not only a heavier title (owner, 2026-12-21, "I never ever get a little
  badge indicating that sessions are finished answering"): a 7px dot in `active` at the right
  end of line one, after the age, which turns to full ink; the title stays semibold. It shows on
  every row of a conversation (sidebar, phone Home, search, Overview, the desktop's tabs and the
  Duo's strip) and clears when the conversation shows. A question keeps its red `now` and no dot.
  The app itself carries the count of conversations waiting for you, those with an unread answer
  plus those asking: the Dock badge on macOS and the taskbar's on Windows, the launcher badge on
  Android, the app icon's on iOS, and on the web the tab title's `(3)` with a dot on the favicon.
  It updates as they are seen and is absent at zero.
- **Row actions.** On hover (desktop and web) a row's age gives way to two quiet square keys,
  archive and delete: 14px glyphs in `faint`, `fg` under the pointer, 24 square, with tooltips.
  Archive takes the row out at once and puts `Archived · undo` at the sidebar's foot for 5 s
  (undo sends `archive` with `archived: false`); an undone row comes back to its place at once,
  even under the pointer: the held order is for what changes elsewhere, not for your own undo. Delete asks in place first: the row opens a
  second line, `Delete forever?` in crimson with `delete` and `keep` keys, and nothing is deleted
  without that second click (`delete`). On phones a left swipe on a Home row reveals the same two
  keys, archive on `sunk` and delete in crimson, with the same confirmation for delete. The
  conversation's ⋯ menu keeps both.
- **Conversation.** One layout for every conversation, agent run or bot chat alike; it adapts to
  what happened in it, never to a mode. Header: title, then the device diamond, device and folder;
  a conversation that belongs to a named bot (a chat-gateway bot such as a Buzz bot) shows the
  bot's seal (one glyph on a 22px square in its hue, radius 2: the seal kanji the bot defines, else
  its initial) and name instead, when the view knows them. A conversation another agent started
  (`entries[].from`) adds `↳ <starter>` after the device and folder, `↳` in `faint` and the
  starter in `meta`: its current title when it is in Home, else the title part of `from.who`; a
  click or tap opens the starter (`open` with `from.key`). An exchange row with another
  conversation on its other end (scope `peer`, with peer and session) carries a quiet link at its
  right, `starter ›` on the incoming exchange and `open ›` on the outgoing one, opening
  `t:<peer>|<session>`, so a relation can be walked both ways. No nesting in the lists: it would
  break their activity order and the order held under a finger. Right: elapsed and
  cost in Light numerals with lowercase captions, then a menu. The log is one centred column and
  puts the assistant's messages first. Messages sit in tinted bubbles (owner, 2026-12-20,
  prototype `v22-balance-*`): the assistant's words in a left-aligned bubble one step darker than
  the pane in light (`recessed`) and one step lighter in dark (`raised`), never brighter than the
  pane in light, radius 10, padding 11×15, at most 620 wide or 86% of the column (92% on phones);
  inline code inside it sits on the next step (`sunk` in light, `recessed` in dark). Only words
  go in the bubble: code blocks, tables, images, diagrams and opened step lists sit under it at
  the column's full width, so nothing wraps inside a narrow bubble. Consecutive bubbles of one
  answer stack 4px apart. The user's message is a right-aligned bubble one step darker still
  (`sunk`, 72% max). The machine's work sits between them as quiet work lines, never in a
  bubble: bubbles change nothing about the work line, its opened step list, the aligned step
  rows or the run timeline, which keep their place, width and alignment in the column. The log runs down to the composer and
  fades into it over its last 32 while more lies below. Under the log comes the composer and nothing
  between them (its model chip hidden when a bot's model is fixed). When the
  assistant offers choices, they sit under its message as `recessed` reply chips.
- **Work line.** Consecutive steps fold into one quiet line where they happened in the turn, so a
  turn that alternates prose and tools keeps its order. The line is one readable sentence in
  `faint` Orb Sans 13 that names what matters, built in the view so every app says the same:
  `Read 3 files, edited bucket.go, ran tests twice`, `Ran the benchmark`, `Searched the web`. A
  named file or command sits in Term Curly `meta`. Then the outcome when there is one (`42 passed`
  in `active`, `1 failed` in crimson), the duration in Light numerals, and a chevron. Collapsed by
  default; a failed step opens its line by itself so nothing that went wrong hides. Opening shows
  the step list: a `raised` (light) or `recessed` (dark) block, radius 8, with the labelled run
  timeline across its top, then one row per step: the verb in Orb Sans `faint` (read, edited, ran,
  searched, fetched, delegated, thought), the target in Term Curly, the result, the duration.
  Thinking is a step like any other (`thought 8s`, opening to the text). While the agent works
  its last line is the live one (see Under way).
- **Under way.** The conversation itself says what the agent does; nothing ever sits above the
  composer (owner, 2026-12-21: "I really don't like the small toasts above the main input… I
  preferred the written steps next to the message with then the box showing the curves"): no
  pill, no stacked rows, no chips. The turn's last work line is live, at the end of the log: what
  is done so far in its sentence, then the running time in amber Light numerals, and at its right
  end the trace of what it streams (120×18, 56×16 on phones; none while it only waits). Its step list is
  open under it while the run lasts: the timeline of curves across the top, the segment under
  way drawn in amber, then the last 5 steps (earlier ones behind `+N earlier`, two or more), the current one
  last: the 作業中 stamp, the step in the present in Term Curly (`running go test ./...`, from
  the view's process) and its own time in amber. Before the first tool, and while the answer
  streams, there is only the line, `thinking` or `writing`, with the stamp and the time; while
  the first step runs and nothing is done yet, it reads `Working`. With several tools at once
  the timeline grows the newest and the others are rows. When
  prose follows, that group folds to its quiet line and the next group is the live one; when the
  run ends the list folds too, unless the person opened it. The composer's stop key and `esc`
  stop the run. A question put off is a line in the same place: 問, the question, and it reopens.
- **Beside the step.** Subagents, background jobs, peer exchanges and parallel tool calls are
  rows of the same list, after the steps, newest last: state stamp (作業中, 待機 when queued,
  完了, 失敗), the verb in Orb Sans `faint`, the title in Term Curly, the latest progress line in
  `meta` when there is room, the time from `started` at the right. Only what this
  run started shows. At most 4, then `+N more`; a row opens what it was given and returned. When only background work is left
  (`tabs[].waiting`), the live line says 待機 `waiting on` and the newest task's title, its time
  in `meta` rather than amber.
- **Message actions.** Any message can be held for its actions (owner, "I should be able to hold
  a message to do actions such as copy it"): a long press on touch, a right-click or a quiet
  `⋯` on hover on desktop and web, opening the platform's own menu. An answer: `Copy` (the
  paragraph held, as text), `Copy whole answer` (markdown), `Quote in reply` (the paragraph as a
  `>` quote in the composer, focused), `Share…` where the platform shares. Your message: `Copy`,
  `Edit and branch` (opens it for editing; sending it branches the conversation through `edit`),
  `Copy into the composer`, `Share…`. A code block: `Copy code`, `Share…`; a table: `Copy table`
  (tab-separated, so it pastes into a sheet), `Share…`. Copying says `copied` in place for 1.2 s.
  On desktop and web the text stays selectable with the pointer; on phones a long press opens
  the menu instead of selecting a word, `Select text` in it makes the bubble selectable, and
  links open on a tap.
- **Queued messages.** What is sent while a run is under way (`tabs[].queued`, oldest first) shows
  at once at the end of the log, under the live work line, as your bubble at 60%, with `steering`
  (lands after the current step) or `queued` (lands when the run ends) in Term Curly 12 `faint`
  under it. When it lands, that bubble leaves as the real one appears in its place in the log, so
  nothing shows twice. Sending during a run steers it by default
  (owner, 2026-12-21, "by default it should be steering"): the send key reads `steer` and Enter
  steers; `⌘⏎` (`Ctrl+Enter` off the Mac) queues for when the run ends, and touch screens put
  quiet stop and `queue` keys beside send, in the room of the context and usage instruments. A command or a `!` line is sent as it is, never steered.
- **Your last message.** While the user's latest message is scrolled above the log's top edge, a
  row sits under the header: 28 tall, the full column width, solid on the composer's fill at
  radius 8, `↑` and the message's first line in Orb Sans 12.5 `meta`, cut with an
  ellipsis. A click scrolls (eased 240 ms) to that message under the header. It fades in and out
  in 120 ms and never shows while the message is on screen.
- **Jump to latest.** Scrolled up from the end, one round `↓` key floats in the log's bottom right
  corner, 16 from the edges, never centred over the composer. When something new arrived below
  (a run ended, an answer, a message from elsewhere) it carries the small `active` dot that means
  unread. A click scrolls (eased 240 ms, cut under reduced motion) to the start of what is new,
  its first line under the header, or to the end when nothing is.
- **Composer.** A floating box (one fill step up, no shadow), radius 12: the text (`Message, or / for commands`),
  then a foot: attach, the device and folder chip, then right-aligned the model with its level
  bars, the context mini dial with percent, the plan mini orbits with percent (opens Usage), and
  the square send button (stop while running).
- **Overview (一覧).** A roster, one row per conversation, rows transparent with a `raised` fill
  on hover and selection. Like the sidebar, a row starts with its title, never with a stamp,
  icon or mark: the title with the question (red ink), step (Term Curly), failure (crimson) or
  result underneath; device; output trace for the last 10 minutes; elapsed (amber while working,
  `now` in red ink when it needs you); cost; context dial and percent. Header: kanji, title, counts with working in amber and needs you in red ink.
  Between the header and the roster sits the activity field (see Components), shown only while at
  least one listed conversation has a trace.
  Keyboard hints under the roster: `↑↓ select`, `⏎ open`, `a answer`, `/ filter` (conversations are never closed; see DECISIONS).
- **New conversation (新規).** Everything centred: the kanji title, the route, and the composer
  just below it. The route is device, folder, model and reasoning as stops, each a control: a
  lowercase caption above (Term Curly 12 `faint`, never numbered), a 14px ring, the value below
  (Orb Sans 14.5). One ink (`faint`) and one weight for every ring and the line; the line hops
  from ring to ring in shallow arcs (a quadratic curve peaking 4 to 8 above, 5% of its length) and
  stops 3 short of each ring. The device ring holds a dot in its hue; reasoning is an encoder whose
  needle sweeps 270° across the levels. Stops share the width equally when they fit, else take
  their natural widths, and only then shrink (model, folder, device, reasoning, never below 56,
  cut at the end). Focus is keyboard only: after `⇥`, the focused ring fills amber inside an amber
  orbit tilted -20°; touch never highlights a stop. Full measurements:
  `platforms/apple/Sources/Orb/Home.swift` (`RouteBar`).
- **Usage (活動限界).** Provider quota only, for every connected account (owner, 2026-12-20,
  prototype `v24-usage-*`). The account the current conversation runs on comes first: big plan
  orbits on the left, Thin numerals for each window's used percent with plain sentences beside
  them ("% of the 5-hour window used", "resets in 3 h 42 min, at 22:24"), and the account under
  its provider and plan. Every other account follows as a row in one tonal group: provider and
  plan, the account, then each
  window as a short bar (track plus used share, amber from 50%, rupture from 90%) with its percent
  and reset. The summary under the title counts accounts and providers and says when it was read.
  Context is not here: it belongs to a conversation and stays on the composer's dial. Opened from
  the composer's plan orbits, the grid button, or Settings. It opens at once on what was read
  last (the summary says how long ago), refreshing in place: a 2px `faint` read line under the
  summary while it reads, numbers easing to their new values, never a blank or loading screen.
  An account with no window read says so in `faint` on its row (`no limits reported`, or
  `not read yet` before its first read), never an empty row. One Orb left out says why and when
  it is tried again (`not connected, next try 16:04`, `limit reached, next try 16:04`), and a
  refused login draws no window: its last reading no longer means anything. In Settings the same
  words follow its provider and plan, and a refused login's action is `reconnect`, which opens its
  provider's sign-in; the machine's own login, renewed outside Orb, has none. Narrow panes (under 720) stack the
  current account: its name and numbers first, then the orbits at most 300 wide, centred; names
  and accounts wrap to two lines rather than cut. Phone width puts each other account's bars
  under its name.
- **Question (質問).** The full-screen vermilion takeover: white 質問 kanji with "Question", the
  device and conversation, the question in Orb Sans 26, the detail block in Term Curly, choices as
  rows with square number keys (the suggested one white with red text), and `1–3 answer`, `tab
  type a reply`, `esc later` at the bottom right.

**Phones and narrow Web.** One column. Home is the activity list (the sidebar's one-line rows, 48 tall
for the finger, 66 with a second line, and its date labels, full width, search and new at the top, the grid button at the bottom; search
pushes the search panel as a page with its field focused) with the composer at the bottom starting a new conversation and the route
above it. A conversation is header, log and composer; the composer foot keeps the model,
context dial and plan orbits (tapping them opens a sheet with the Usage content). Overview is the
roster as two-line rows with no leading stamp: title and preview, then device, trace, elapsed
and the context dial. The question takeover is the same full-screen vermilion page. A
conversation is pushed over Home (in from the right, the drawer curve over 280 ms, cut under
reduced motion) and goes back with the chevron or a swipe to the right that starts anywhere on
the page (owner, 2026-12-20, "pretty much anywhere on the screen"): it takes only a clearly
sideways finger (horizontal speed over 1.5 times the vertical) and never inside something that
scrolls sideways itself (code, tables, images, chips); the page follows the finger and goes
home past a third of the width or on a flick (over 650 per second). Vertical scrolling and taps
are untouched. The web leaves this to the browser's own back gesture; pushed
screens (Files, Settings, Terminal) go back the same way. There is no sideways paging between
conversations: a sideways swipe mid-screen does nothing (owner, 2026-12-20, "we feel like it's
gonna bring us to the previous screen but it moves to the tab next to it"). A conversation
another agent started names its starter in its header and in search (`<device> · from mac · Better-orb`, `entries[].from`); list rows stay one line.

**iPhone Duo.** The Duo is first-class: every posture gets its own arrangement, resolved by
`DuoLayout` from the physical geometry, and nothing ever sits in the crease or under a camera cutout.

- Closed, outer screen (466×678 portrait with a 76 pt trailing rail, 678×466 landscape): the phone layout. In landscape the
  conversation fills the screen with the composer docked; the list stays one swipe away.
- Open flat, inner screen (875×669 landscape, 669×951 portrait): the wide layout, sidebar (250 to
  288) beside the main pane, the reading column centred and capped at 740.
- Book (vertical hinge, half open): the activity list fills the leading page up to the hinge, the
  conversation fills the trailing page, and the hinge gap is plain `panel`. Overview and Usage
  open on the trailing page so the list stays in reach.
- Tabletop (horizontal hinge, half open, like a laptop): the upper page reads (header and log, or
  the Overview roster, or the Usage orbits); the lower page acts (route, composer,
  the window strip of open conversations), where the thumbs and the keyboard are. The question
  takeover splits the same way: kanji, source, question and detail above the hinge, the choices
  and keys below it.
- Posture changes switch arrangement in one 200 ms cross-fade; nothing eases per pixel while the
  hinge moves.

**Settings (設定).** Structured like a good chat app's settings, in Orb's look (prototype
`v20-settings-*`):

- **Window.** On wide screens a window over the frosted veil (see the floating surfaces rule), up to 880×620, radius 16, its fill `#EDEDEB` in light and `#1C1D1B` in dark: a nav on the
  left (`side` fill; `panel` in dark) and the page on the right. `esc` closes it. On phones the
  nav is the first screen and each section pushes as its own page.
- **Nav.** The 設定 Settings title card, then one row per section: a 16px monoline icon (one stroke
  weight, drawn on a 16 grid), the name, and on the right a count or state in Term Curly (red
  ink when it needs you, like an MCP server waiting for sign-in). Sections: General (一般),
  Providers (接続), Usage (活動限界), Mitosis (同期), Plugins (拡張), MCP (連携), Shortcuts (鍵盤).
  Mitosis holds everything about the group of devices: each device with its status, update key
  and menu (folders, providers, plugins, colour, rename, forget), then sync, pairing (invite, scan
  or paste) and shared files; there is no separate Machines section (owner, 2026-12-20). The footer gives the version (`Orb 0.35.1, up to date`).
- **Page.** The section's kanji title card and name, then groups: a lowercase caption in `faint`,
  and rows on a tonal fill (`raised` on light, `recessed` on dark), 2px apart, the group radius 12.
  A row is 48 high: the label in Orb Sans 14, an optional one-line explanation in 12.5 `meta`
  under it, and the control on the right.
- **Controls.** Segmented keys for two to four short choices (Term Curly 12.5, the chosen one
  filled `fg`); a dropdown key for long lists (`recessed`, the value in Term Curly and a chevron);
  a switch for on and off (a 34×18 capsule with a round 12px knob; on is `fg`); actions as
  keys. No outlines, no hairlines between rows.
- Only settings the apps really have go in: each app maps its existing settings and screens
  (providers, accounts, machines, pairing, plugins, MCP servers, Mitosis, shortcuts, appearance,
  default model) into these sections rather than inventing new ones.

**Model selector.** A small panel anchored to the composer's model chip (300 wide; a short
bottom sheet on phones), one fill step up, flat: typing filters at once (no search box, a
`filter 11 models` hint); models grouped by provider with the provider's 5-hour window used on
the right (amber from 50%); a row per model, its name as people say it (`Claude Opus 5.6`, never
the alias it runs under) in Orb Sans 13.5, a tick on the current one, `default` on the default one
(settable from the row); one row of reasoning keys; a footer with the account and `providers ›`.
Prototype `v19-model-*`.
Only good, current models are in sight (owner, 2026-12-22): the newest of each family, scoring at
least half of the best on the Artificial Analysis Intelligence Index, best first, plus the current
and the default one whatever they are. The rest wait behind one quiet `147 older models` line at
the end of the list, which unfolds them in their provider's group; typing always searches them
all. The view decides (`score`, `older` on each model); apps only draw it. A measured model shows
its score at the right end of its row, Term Curly 12 in `faint`, with a 28-wide bar under it on
`track` (score out of the best one listed) in `fg`; one not measured yet shows nothing there.
The scores' source is named once, beside the older line: `scores: Artificial Analysis`. The
composer's chip and Settings write the model's name too.

**Files and the editor.** Writing a file is as quick as writing a note:

- **New** (`+ new`, `⌘N` in Files) opens an empty editor at once, in the folder on screen, with
  the cursor in the text. No form, no create step. The name sits above the text as a quiet,
  editable line, suggested live from the first line (`# Rate limiter notes` gives
  `rate-limiter-notes.md`, an empty draft `untitled.md`, `-2` when the name exists); typing a
  name with a `/` puts it in that subfolder. The draft is written when you leave it (back, another
  conversation, the app going to the background, `⌘S`); an empty draft leaves nothing behind.
- **Saving** is automatic: an open file is written 800 ms after you stop typing and when you
  leave, guarded by its modification time. No save button, no unsaved-changes dialog. The header
  says `saved` (faint), `saving` or, in red ink, why it could not (`changed on MacBook Pro:
  reload, or keep mine`). Undo spans saves.
- **Markdown** edits in Orb Sans 15 with light live styling: headings at their sizes, code spans
  in Term Curly, `⏎` continues a list (`- `, `1. `, `- [ ] `) and ends it on an empty item, `⇥`
  and `⇧⇥` indent list items, a tap on `[ ]` ticks it. **Code** edits in Term Curly 13 with line
  numbers in `faint`, auto-indent on `⏎` following the file's own indentation, `⇥` inserting it.
- **Touch keyboards** get one row of keys above the keyboard, styled as keys: `⇥`, `⇧⇥`, `#`,
  `-`, `` ` ``, `[ ]`, `←`, `→` and `done`. `⌘F` (or the system find) searches the file; each
  file reopens with the cursor where you left it.

**Search (検索).** `⌘K` anywhere, or the sidebar's search button, opens one panel:
a window over the frosted veil, as Settings, 640 wide and at most 560 high, centred a fifth down
the window. On top the field, no box: Orb Sans 15, placeholder `Search conversations`, `esc` in
Term Curly `faint` at the right. Empty, it lists `New conversation` with `⌘N` first, then every
conversation under the sidebar's date labels and in its order. Typing filters at once, on the
title, folder, device and preview line, best matches first; commands and files that match
follow under `Commands` and `Files` labels. Rows keep two lines here, since the device and
folder help pick one among many (title and age, then device, folder or preview); the picked row has the `sunk` fill. `↑↓` move, `⏎` opens,
`esc` closes; a click opens. On phones the search button pushes the same list as a page with
the field focused. Message text is not searched yet: the view does not serve it.

**Image viewer.** An opened image fills the window over a `panel` veil at 96%, fitted with 24
around it (none on phones), with the gallery's `←` `→` when there are several. It zooms from fit
up to 8×, always about the pointer or the fingers: pinch (a trackpad's or the fingers), `⌘`
with the scroll wheel, or a double click or double tap (fit to 2.5× there, and back). Zoomed,
a drag or a scroll pans, never past the image's edges, and the zoom shows as `250%` in Term
Curly 12 `faint` at the bottom right; at fit nothing shows. Keys: `+` and `-` step by 1.5×, `0`
fits, `esc` closes. A click (or tap) on the veil outside the image closes it; a click on the
image no longer does. On phones a swipe down at fit closes it, and at fit a sideways swipe
moves through the gallery. Zoom eases in 160 ms, without easing under reduced motion.

## Components

- **Stamp.** Kanji on a filled radius-2 block, 20px tall: 作業中 `amber` on-amber text, 問
  `rupture` white, 失敗 `crimson` white, 承認 `active`, 完了 `sunk` with `meta` text (done is
  quiet), 待機 `sunk`. Stamps live only in the live work line and its step list (作業中 on the step under
  way, 承認 on a passing test run, 失敗 on a failed step) and the question takeover; never in front
  of a conversation in any list (sidebar, phone Home, Overview) and never in a collapsed work line.
- **Device diamond.** An 8px square rotated 45°, filled with the device hue; this computer uses
  `fg`. No number inside.
- **Trace.** A smooth line through the samples (newest on the right) over a `track` baseline;
  a 2.4px dot on the newest sample while live. Amber while working, `fg` when the conversation
  waits on you (the line drops flat), `faint` once stopped.
- **Activity field.** Overview's head: the last ten minutes of output from every listed
  conversation with a trace, on one time axis and one shared scale so their heights compare.
  136 high on wide panes, 118 on phones, inset 32 (16 on phones) at the sides and 16 (10) below.
  A 16 band on top carries the scale, `N c/s` (the highest sample of all traces) in Term Curly 12
  `faint`, top left. The plot is inset 4 at each side and 26 above the bottom for the ruler.
  Registration crosses in `track` (arms 3, stroke 1) mark a column per minute (11, from 0 to 10)
  and a row per quarter of the scale (5); a `track` baseline closes the plot. The ruler ticks
  every 10 s (61 ticks), 3 long in `track` and 6 long in `faint` on each minute, with Term Curly
  12 `faint` numerals every other minute along the bottom (`-10 -8 -6 -4 -2 now`, the first
  anchored left, `now` right). Each trace steps plot width / 59 per sample with the newest at the
  right edge, slides like a live trace, and is smoothed the same way (cubic, control points at
  mid x). Working traces are `amber` at 1.4, asking `fg` at 1.4, the rest `faint` at 1, drawn
  rest first so the live ones sit on top; working traces end in a 4.8 dot. Hidden from
  assistive technology.
- **Context dial.** 270° arc open at the bottom. Large: 31 ticks, every fifth longer, ticks up
  to the value in the arc colour, a needle and centre dot in `fg`. Small (15 to 18px): a thin
  track arc, the value arc and a needle.
- **Plan or spend.** The composer's usage instrument belongs to the provider the model runs on,
  never another's (owner, 2026-12-21, "it shows 84% even though i'm on an api key gemini 4 neon
  !! ... maybe it should show the total cost of the week in api key"). Its source, in order: the
  conversation's own `tabs[].usage` windows; else `machines[].plans[<provider>]` of the
  conversation's or the route's device, `<provider>` being the part of the model before `/`.
  A provider with no plan windows, one paid by API key, shows instead what that device spent on
  it over the last 7 days, `machines[].spend.providers[<provider>]`: `$4.21` in Light numerals
  `meta`, cents under $100 and whole dollars from there (`$128`), `<$0.01` below a cent, with no
  orbit. Its tooltip and accessible label say `$4.21 on google this week, on this computer`,
  and it opens Usage as the orbits do. Spend counts each message at its provider's billed cost,
  else at list prices. With neither windows nor spend above zero, the instrument is absent.
  Usage shows the same spend on the account it belongs to, in place of `no limits reported`: on
  the current account, `$4.21` in Thin numerals with `spent on google this week, on this
  computer` beside it and no orbits; on another account's row, `$4.21 this week` on the right.
  Only a provider with spend and no account listed gets a row of its own, `google · API key`,
  so no provider shows twice.
- **Plan orbits.** One ellipse per usage window (inner 5-hour, outer weekly). Track ellipse, a
  bright arc from the top clockwise for the share used ending in a dot, a short tick at the top
  marking the window start with the window name beside it, and a hollow ring where now sits in
  the window. Mini version (26×14 in the composer) without labels.
- **Run timeline.** One line, a node per step boundary spaced by duration with a minimum gap,
  drawn across the top of an opened step list with `verb 0.2s` under each segment. The collapsed
  work line carries no timeline. The end node is
  filled `active` when the turn finished; while running the last segment grows in `amber` and
  ends in an amber dot. It draws at most the last 10 steps: a longer run arrives from the left as
  a 28px dashed run-in (`meta`, 2 on, 3 off) standing for the earlier steps, so the line stays
  legible with its labels instead of becoming a chain of dots. A running step that outlasts its
  neighbours climbs: with `ratio` its elapsed time over the median of the finished steps drawn,
  `rise = 0` up to 2 and `min(1, (ratio − 2) / 6) × 8` beyond, and its segment becomes a quadratic
  from `(x0, y)` to `(x1, y − rise)` with the control point at `(x1 − 0.35 (x1 − x0), y)`; the
  amber dot rides its end, and the line goes straight again once the step ends. The timeline is
  34 high with the line at 11, so the climb stays inside. The step list below keeps every
  step: past 8 it shows the last 8 and folds the earlier ones behind `N earlier steps`, one tap
  away.
- **Earlier messages.** Loading older messages never moves what is on screen: the control turns
  into `Loading earlier messages` with the loader and cannot be pressed again, the older messages
  are inserted above with the scroll anchored to the row that was on screen, and after 10 s with
  nothing it becomes pressable again. They go on past a compaction, back to the first message:
  `context compacted · from 312k tokens` marks the place, as any note, and what came before reads,
  opens and edits like the rest. A conversation compacted while it shows keeps its messages.
- **Route.** Stops on one `track` line: the device as a hue diamond, the rest as hollow 5px
  circles, value in Orb Sans 14.5 above a lowercase caption.
- **Keys.** Radius-2 `recessed` blocks with the key glyph in Term Curly (`⌘N`, `/`, `esc`, `⏎`).
- **Title card.** Kanji (squeezed) with a plain sentence-case word beside it, baseline aligned.

## Terminal

The terminal shows one conversation with the same instruments, in the user's own terminal colours.

- **Running is amber**, as everywhere: the pulsing dot, the clock at the end of the row under way
  and the stamp. The composer's top border carries 作業中, what goes on and the run's clock; an
  extension's own indicator replaces the stamp.
- **Run timeline.** Drawn in pixels where the terminal can (Ghostty, kitty, Herdr), in line
  characters elsewhere. A working batch carries it at the right of its row, up to 28 cells, before
  its clock; an opened batch across its width under the header. Its nodes, climb and last-10 rule are
  the apps', and nodes glide to their new place.
- **Images** are thumbnails with rounded corners and a hairline: 44 by 10 cells at most in a
  message or an opened step, 30 by 6 under a closed batch, 24 by 5 for those the draft carries, at the
  right edge above the composer for as long as their `[Image #N]` is in the text. They scroll with
  the text. A click shows one as large as the terminal allows, over the page, with its size below;
  the arrows go to its neighbours and esc or a click closes it.
- **Tables** are open: a hairline under the header and space between the columns.

## Motion

Easing: out `cubic-bezier(0.23, 1, 0.32, 1)`, in-out `cubic-bezier(0.77, 0, 0.175, 1)`, drawer
`cubic-bezier(0.32, 0.72, 0, 1)`. No bounce, no overshoot. Everything respects reduced motion by
cutting straight to the end state.

- **Presses.** Buttons and rows scale to 0.97 for 100 ms on press; hover fills fade in 120 ms.
- **Switching conversations, typing, sending.** Instant. The new message appears without a slide.
- **Sidebar order.** Rows move to their new place with a 180 ms ease-out slide (FLIP), a new row
  fades in over 150 ms. Never reorder while the pointer is over the sidebar or focus is inside
  it: hold the order and apply it when the pointer leaves. On touch, hold it while a finger is
  down, scrolling or searching, and for 1.5 s after the last touch; then apply what changed at
  most once every 2 s, so a row never moves between seeing it and tapping it. The phone's Home list,
  Overview and the Duo's tabletop strip share that one held order (a swipe holds it too), and the
  conversation on screen keeps its place. The view always serves the true order; holding is the
  app's.
- **Stamps and previews.** State changes cross-fade in 150 ms (作業中 to 完了, 問 appearing, the
  preview line changing).
- **Work line.** Opening and closing the step list animates its height over 180 ms ease-out.
- **Live work line.** Its step list opens and folds as any other (180 ms); a new step's row fades
  in over 120 ms. The log stays pinned to its end while it grows, unless the person scrolled up.
- **Live trace.** New samples slide in from the right continuously (one sample width per sample
  period, linear); the newest dot rides the line. Paused off-screen and when the window is hidden.
- **Dial needle and arcs.** Ease to a new value over 240 ms.
- **Orbits.** On opening Usage, arcs draw from the window start to their value in 420 ms
  ease-out, inner first, outer 60 ms later; once per opening.
- **Run timeline.** A node appears with a 120 ms fade and scale from 0.6; the running segment
  grows with elapsed time.
- **Overview.** On first open per session, rows fade and rise 4px over 180 ms, 20 ms apart;
  later openings are instant.
- **Menus, pickers and sheets.** 160 ms ease-out from their anchor (scale 0.98 and fade), 120 ms
  out. Phone sheets slide up over 260 ms with the drawer curve.
- **Question takeover.** Enters as a vermilion wipe from the top (clip from 100% to 0) over
  260 ms with the drawer curve, content fading in over the last 120 ms. Choosing flashes the row
  inverted for 100 ms, then the page wipes away downward over 200 ms ease-in. `esc` leaves the
  same way without the flash.

## Copy

Plain sentence case, no marketing, no helper paragraphs, no em dashes. Kanji always come with
their plain word nearby (stamp states are learned once; title cards carry their English word).
Numbers are tabular. Times are `mm:ss` under an hour, `h:mm:ss` above; ages are `now`, `2m`,
`1h`, `6h`, `1d`.
