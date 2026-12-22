<script>
  import { orb } from "../lib/store.svelte.js";
  import { collectConversationAssets } from "../lib/assets.js";
  import { clock, money } from "../lib/instrument.js";
  import { starterName } from "../lib/conversation.js";
  import { collectTabActivity, hasVisibleText, named, stripAnsi } from "../lib/utils.js";
  import VirtualTranscript from "./VirtualTranscript.svelte";
  import PromptBox from "./PromptBox.svelte";
  import LiveActivityBar from "./LiveActivityBar.svelte";
  import ChatAssets from "./ChatAssets.svelte";
  import Icon from "./Icon.svelte";

  let { tab, tileId = "" } = $props();

  let transcriptRef = $state(null);
  let expandedSlots = $state({});
  let dismissedActing = $state(false);
  let assetsOpen = $state(false);
  let dockH = $state(0);
  let composerH = $state(0);
  let colH = $state(0);
  // The log's new message chip, drawn in the dock in the pill's place.
  let chip = $state(null);

  $effect(() => {
    if (!tab.acting) dismissedActing = false;
  });

  let rows = $derived(orb.rowsByTab[tab.id] || []);
  let assets = $derived(collectConversationAssets(rows, tab.cwd || ""));
  let visibleSlots = $derived((tab.slots || []).filter(s => hasVisibleText(s.lines)));
  let activity = $derived(collectTabActivity(tab, rows));
  let hasLiveActivity = $derived(!!activity.input || activity.processes.length > 0 || !!tab.busy);
  let entry = $derived((orb.home.entries || []).find(e => e.tab === tab.id) || null);
  let machine = $derived(orb.getMachine(tab.peer));
  let where = $derived(entry?.where || (machine?.self ? "this tab" : machine?.name || tab.where || ""));
  let hue = $derived(entry?.hue ?? machine?.hue ?? 0);
  let folder = $derived(entry?.folder || (tab.cwd || "").split(/[\\/]/).filter(Boolean).pop() || "");
  // Another agent started this conversation: `↳ <starter>` after the device line opens it.
  let from = $derived(entry?.from || null);
  let starter = $derived(from ? starterName(from, orb.home.entries) : "");

  // Elapsed is the run under way, as the view dates it; at rest there is none to show. The clock
  // follows the run's start alone: state arriving more often than once a second must not restart it.
  let since = $derived(tab.since || 0);
  let now = $state(Date.now());
  $effect(() => {
    if (!since) return;
    now = Date.now();
    const t = setInterval(() => (now = Date.now()), 1000);
    return () => clearInterval(t);
  });
  let elapsed = $derived(since ? clock(Math.max(0, now - since)) : "");
  let cost = $derived(money(tab.cost));

  $effect(() => {
    if (assetsOpen && assets.total === 0) assetsOpen = false;
  });
</script>

<div class="chat-pane">
  <header class="head">
    {#if !orb.wide}
      <button type="button" class="back press" onclick={() => orb.focus("")} aria-label="All conversations">
        <Icon name="chevron-left" size={16} />
      </button>
    {/if}
    <div class="name">
      <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
      <h1 title={named(tab.title)} oncontextmenu={e => { e.preventDefault(); orb.openTabMenu(tab); }}>{named(tab.title)}</h1>
      <span class="where">
        <span class="dev" style:--u={hue ? `var(--hue${hue})` : undefined}></span>
        <span class="wtext">{[where, folder].filter(Boolean).join(" · ")}</span>
        {#if starter}
          <button type="button" class="starter press" disabled={!from.key} onclick={() => orb.openEntry(from.key)} aria-label="Started by {starter}" title="Open {starter}">
            <span class="arr" aria-hidden="true">↳</span><span class="sname">{starter}</span>
          </button>
        {/if}
      </span>
    </div>
    <div class="right">
      {#if elapsed}<span class="fig"><span class="lt">{elapsed}</span><span class="cap">elapsed</span></span>{/if}
      {#if cost}<span class="fig cost"><span class="lt">{cost}</span><span class="cap">cost</span></span>{/if}
      <button type="button" class="more press" onclick={() => orb.openTabMenu(tab)} aria-label="Conversation options" title="Conversation options">
        <svg width="15" height="15" viewBox="0 0 16 16" fill="currentColor" aria-hidden="true"><circle cx="3" cy="8" r="1.3" /><circle cx="8" cy="8" r="1.3" /><circle cx="13" cy="8" r="1.3" /></svg>
      </button>
    </div>
  </header>

  {#if tab.acting && !dismissedActing}
    <div class="acting">
      <p>Another device is controlling this session.</p>
      <button type="button" class="btn" onclick={() => orb.send({ do: "abort", tab: tab.id })}>stop</button>
      <button type="button" class="btn plain" onclick={() => (dismissedActing = true)} aria-label="Hide">hide</button>
    </div>
  {/if}

  <VirtualTranscript
    bind:this={transcriptRef}
    bind:chip
    tabId={tab.id}
    {rows}
    earlier={!!tab.earlier}
    loaded={!!tab.loaded}
    asleep={!!tab.asleep}
    busy={!!tab.busy}
    streaming={!!tab.streaming}
    {hasLiveActivity}
    status={tab.status || ""}
    sync={tab.sync || ""}
    dockSpace={dockH}
    composerSpace={composerH}
    pieces={colH - composerH > 2}
    waiting={!!tab.waiting}
    onEarlier={() => orb.send({ do: "earlier", tab: tab.id })}
  />

  <!-- The dock floats over the bottom of the log: the running pill, then the composer. -->
  <div class="dock" bind:clientHeight={dockH}>
    <div class="dock-col" bind:clientHeight={colH}>
    {#if visibleSlots.length > 0}
      <div class="slots">
        {#each visibleSlots as s (s.key)}
          {@const open = !!expandedSlots[s.key]}
          <button
            type="button"
            class="slot-line"
            class:alarm={s.alarm}
            class:folded={!open}
            onclick={() => (expandedSlots = { ...expandedSlots, [s.key]: !open })}
          >{stripAnsi(s.lines.join("\n"))}</button>
        {/each}
      </div>
    {/if}

    {#if assetsOpen && assets.total > 0}
      <ChatAssets {tab} {assets} onClose={() => (assetsOpen = false)} />
    {/if}

    <LiveActivityBar {tab} {activity} {rows} {entry} {chip} remote={!machine?.self} {hue} onChip={() => transcriptRef?.openChip()} />

    <div bind:clientHeight={composerH}>
      <PromptBox
        {tab}
        assetsCount={assets.total}
        {assetsOpen}
        onToggleAssets={() => (assetsOpen = !assetsOpen)}
        onSent={how => { if (how !== "queue") transcriptRef?.scrollToBottom(); }}
      />
    </div>
    </div>
  </div>
</div>

<style>
  .chat-pane {
    flex: 1;
    min-width: 0;
    min-height: 0;
    display: flex;
    flex-direction: column;
    position: relative;
    overflow: hidden;
    background: var(--panel);
    /* Under the composer: the log stops at its top edge, so this strip stays the panel's. */
    --dock-pad: 18px;
  }
  .head {
    display: flex;
    align-items: center;
    gap: 12px;
    height: 52px;
    flex-shrink: 0;
    padding: 0 16px 0 24px;
  }
  .name {
    display: flex;
    align-items: center;
    gap: 12px;
    min-width: 0;
  }
  h1 {
    font-size: var(--titles);
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    min-width: 0;
  }
  .where {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    min-width: 0;
    color: var(--meta);
    font-size: 13px;
    white-space: nowrap;
  }
  .wtext { overflow: hidden; text-overflow: ellipsis; }
  /* `↳` faint, the starter meta, the size of the device line. */
  .starter {
    display: inline-flex;
    gap: 5px;
    min-width: 0;
    padding: 0;
    border: 0;
    background: none;
    color: var(--meta);
    font: inherit;
    cursor: pointer;
  }
  .starter:disabled { cursor: default; }
  .starter .arr { color: var(--faint); }
  .sname { overflow: hidden; text-overflow: ellipsis; }
  @media (hover: hover) { .starter:not(:disabled):hover .sname { color: var(--fg); } }
  .right {
    margin-left: auto;
    display: flex;
    align-items: baseline;
    gap: 18px;
    flex-shrink: 0;
    color: var(--meta);
    font-size: var(--secondary);
  }
  .fig .lt { font-size: 22px; color: var(--mute); margin-right: 5px; }
  .fig .cap { color: var(--meta); font-size: var(--secondary); }
  .more, .back {
    display: grid;
    place-items: center;
    width: 30px;
    height: 30px;
    align-self: center;
    padding: 0;
    border: 0;
    border-radius: var(--r-row);
    background: transparent;
    color: var(--meta);
    cursor: pointer;
  }
  .more:hover, .back:hover { background: var(--recessed); color: var(--fg); }
  .back { margin-left: -8px; }
  .acting {
    display: flex;
    align-items: center;
    gap: 8px;
    width: min(var(--col), calc(100% - 48px));
    margin: 0 auto 8px;
    padding: 6px 6px 6px 14px;
    border-radius: var(--r-row);
    background: var(--raised);
    font-size: var(--secondary);
    color: var(--mute);
  }
  .acting p { flex: 1; }
  .dock {
    position: absolute;
    left: 0;
    right: 0;
    bottom: 0;
    padding: 0 24px var(--dock-pad);
    z-index: 3;
    pointer-events: none;
  }
  .dock-col {
    display: flex;
    flex-direction: column;
    /* The running pill sits 6 above the composer. */
    gap: 6px;
    width: 100%;
    max-width: var(--col);
    margin: 0 auto;
    pointer-events: none;
  }
  /* Only what floats takes the pointer: between and beside them the log stays selectable. */
  .dock-col > :global(*) { pointer-events: auto; }
  .slots { display: flex; flex-direction: column; gap: 2px; }
  .slot-line {
    display: block;
    width: 100%;
    padding: 6px 12px;
    border: 0;
    border-radius: var(--r-row);
    background: var(--float);
    box-shadow: var(--lift-pill);
    text-align: left;
    font: var(--caption)/1.5 var(--font-mono);
    color: var(--mute);
    white-space: pre-wrap;
    cursor: pointer;
  }
  .slot-line:hover { background: var(--float-hover); }
  .slot-line.folded {
    display: -webkit-box;
    -webkit-line-clamp: 3;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  @media (max-width: 799px) {
    .head { height: 56px; padding: 0 8px 0 12px; gap: 8px; }
    .name { flex-direction: column; align-items: flex-start; gap: 0; }
    h1 { max-width: 100%; }
    .where { font-size: var(--caption); }
    .right { gap: 12px; }
    .fig .lt { font-size: 17px; margin-right: 0; }
    .fig .cap { display: none; }
    .chat-pane { --dock-pad: calc(10px + var(--sab)); }
    .dock { padding: 0 10px var(--dock-pad); }
  }
  /* The narrowest phones give the title the room: the run's clock stays, the cost goes. */
  @media (max-width: 419px) {
    .fig.cost { display: none; }
  }
</style>
