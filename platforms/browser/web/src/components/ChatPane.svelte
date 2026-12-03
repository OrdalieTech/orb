<script>
  import { orb } from "../lib/store.svelte.js";
  import Icon from "./Icon.svelte";
  import { ago, busyActivity, hasVisibleText, stripAnsi, tidy, tightestWindow, usageLabel, word } from "../lib/utils.js";
  import VirtualTranscript from "./VirtualTranscript.svelte";
  import PromptBox from "./PromptBox.svelte";
  import LiveActivityBar from "./LiveActivityBar.svelte";

  let { tab, tileId = "" } = $props();

  let transcriptRef = $state(null);
  let expandedSlots = $state({});
  let dismissedActing = $state(false);

  $effect(() => {
    if (!tab.acting) dismissedActing = false;
  });

  let rows = $derived(orb.rowsByTab[tab.id] || []);
  let statusWord = $derived(tab.ask ? "asks" : tab.busy ? busyActivity(tab, rows) : word(tab));
  let contextPct = $derived(tab.context > 0 ? Math.round(tab.context * 100) : 0);
  let tightWin = $derived(tightestWindow(tab.usage));
  let visibleSlots = $derived((tab.slots || []).filter(s => hasVisibleText(s.lines)));
  let isFocusedPane = $derived(orb.isSplit && orb.activeTileId === tileId);
  let isZoomed = $derived(orb.zoomedTileId === tileId);

  async function openTileMenu(e) {
    e.preventDefault();
    const opts = [
      { label: "split right", detail: "⌘/Alt+D" },
      { label: "split down", detail: "⌘/Alt+Shift+D" },
      ...(orb.isSplit
        ? [
            { label: isZoomed ? "unzoom tile" : "zoom tile", detail: "⌘⇧↩" },
            { label: "even out tiles" },
            { label: "close tile", detail: "Alt+Shift+W" },
          ]
        : []),
    ];
    const what = await orb.pick(tab.title || "tile", opts);
    if (what === "split right") orb.splitActiveTile("right", "", tileId);
    if (what === "split down") orb.splitActiveTile("bottom", "", tileId);
    if (what === "zoom tile" || what === "unzoom tile") orb.toggleZoomTile(tileId);
    if (what === "even out tiles") orb.equalizeTiles();
    if (what === "close tile") orb.closeTile(tileId);
  }

  function showPlan() {
    const u = tab.usage;
    if (!u?.windows?.length) return;
    orb.pick(
      [tab.model?.split("/")[0], u.plan, `read ${ago(u.at)}`].filter(Boolean).join(" · "),
      u.windows.map(w => ({
        label: `${w.name} · ${Math.round(w.left)}% left`,
        detail: w.resets
          ? `resets ${new Date(w.resets).toLocaleString([], { weekday: "short", hour: "2-digit", minute: "2-digit" })}`
          : "",
      })),
    );
  }
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  class="chat-pane"
  class:split-focus={isFocusedPane}
>
  <VirtualTranscript
    bind:this={transcriptRef}
    tabId={tab.id}
    {rows}
    earlier={!!tab.earlier}
    loaded={!!tab.loaded}
    asleep={!!tab.asleep}
    busy={!!tab.busy}
    streaming={!!tab.streaming}
    status={tab.status || ""}
    onEarlier={() => orb.send({ do: "earlier", tab: tab.id })}
  />

  <div class="strip-dock">
    <div class="strip" class:busy={tab.busy} oncontextmenu={openTileMenu}>
      <span class="strip-where" title={tidy(tab.cwd || tab.where)}>
        {#if tab.busy && !tab.ask}
          <span class="sig-loader" aria-hidden="true"><i></i><i></i><i></i><i></i></span>
        {:else if tab.ask}
          <i class="led asks" style="--hue: var(--hue{orb.getMachine(tab.peer)?.hue || 0})"></i>
        {/if}
        {#if statusWord}
          <span class="strip-status" class:live={tab.busy} class:asks={!!tab.ask}>{statusWord}</span>
        {/if}
      </span>

      {#if contextPct > 0}
        <span class="strip-ctx" class:alarm={tab.context > 0.8} title="Context window used">{contextPct}%</span>
      {/if}

      {#if tightWin}
        <button
          type="button"
          class="strip-pill"
          class:alarm={tightWin.left < 15}
          onclick={showPlan}
          title="Activity limit · click for all windows"
        >
          <span>{usageLabel(tab.usage)}</span>
        </button>
      {/if}

      {#if tab.remote}
        <button
          type="button"
          class="strip-term"
          class:on={orb.terminalTab === tab.id}
          onclick={() => (orb.terminalTab = orb.terminalTab === tab.id ? "" : tab.id)}
          title="Remote terminal (Ctrl/Alt+J)"
          aria-label="Remote terminal"
        ><Icon name="terminal" size={13} /></button>
      {/if}
    </div>

    {#if tab.acting && !dismissedActing}
      <div class="acting">
        <b class="stretch">PATTERN BLUE</b>
        <p>パターン青 · another Orb is driving this tab</p>
        <div class="acting-actions">
          <button type="button" class="btn" onclick={() => orb.send({ do: "abort", tab: tab.id })}>stop</button>
          <button
            type="button"
            class="acting-dismiss"
            onclick={() => (dismissedActing = true)}
            title="Hide banner (peer keeps running)"
            aria-label="Dismiss banner"
          >×</button>
        </div>
      </div>
    {/if}
  </div>

  <div class="composer-dock">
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
          >
            {stripAnsi(s.lines.join("\n"))}
          </button>
        {/each}
      </div>
    {/if}

    <div class="composer-activity">
      <LiveActivityBar {tab} />
    </div>

    <PromptBox {tab} onSent={() => transcriptRef?.scrollToBottom()} />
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
  }
  .strip-dock {
    position: absolute;
    top: 0;
    left: 0;
    right: 0;
    z-index: 3;
    pointer-events: none;
    background: linear-gradient(to bottom, var(--bg) 68%, transparent);
    padding-bottom: 10px;
  }
  .composer-activity {
    width: 100%;
    max-width: calc(780px + 2 * var(--margin));
    margin: 0 auto 4px;
    padding: 4px var(--margin) 2px;
    background: var(--bg);
  }
  .composer-activity:empty {
    display: none;
  }
  .strip {
    pointer-events: auto;
    display: flex;
    align-items: center;
    gap: 10px;
    width: 100%;
    max-width: calc(780px + 2 * var(--margin));
    margin: 0 auto;
    padding: 7px var(--margin) 4px;
    font-size: 11.5px;
    color: var(--meta);
  }
  .composer-dock {
    position: absolute;
    left: 0;
    right: 0;
    bottom: 0;
    z-index: 3;
    pointer-events: none;
    background: linear-gradient(to bottom, transparent, var(--bg) 34%);
    padding-top: 20px;
  }
  .composer-dock > :global(*) {
    pointer-events: auto;
  }
  .strip.busy .strip-where { color: var(--fg); }
  .strip-where {
    flex: 1;
    min-width: 0;
    display: flex;
    align-items: center;
    gap: 8px;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .strip-status {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    flex-shrink: 1;
    color: var(--meta);
  }
  .strip-status.live {
    color: var(--fg);
    font-weight: 600;
  }
  .strip-status.asks {
    color: var(--rupture);
    font-weight: 700;
  }
  .strip-ctx {
    font-size: 11px;
    font-weight: 500;
    color: var(--meta);
    flex-shrink: 0;
  }
  .strip-ctx.alarm {
    color: var(--rupture);
    font-weight: 600;
  }
  .strip-pill {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 2px 6px;
    border: 0;
    border-radius: var(--radius-sm);
    background: transparent;
    font-size: 11px;
    font-weight: 500;
    color: var(--meta);
    cursor: pointer;
    flex-shrink: 0;
    transition: background-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  .strip-pill.alarm {
    color: var(--rupture);
  }
  .strip-term {
    padding: 2px 6px;
    border: 0;
    border-radius: var(--radius-sm);
    background: transparent;
    font-size: 11.5px;
    font-weight: 600;
    color: var(--meta);
    cursor: pointer;
    flex-shrink: 0;
    transition: background-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  .strip-term.on {
    color: var(--fg);
    background: var(--recessed);
  }
  @media (hover: hover) {
    .strip-pill:hover, .strip-term:hover:not(.on) {
      background: var(--hover);
      color: var(--fg);
    }
  }
  .acting {
    pointer-events: auto;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 16px;
    flex-shrink: 0;
    padding: 10px var(--margin);
    color: var(--paper-ink);
    background: var(--blue);
    border-top: 4px solid;
    border-image: repeating-linear-gradient(45deg, #FFFFFF66 0 6px, transparent 6px 12px) 4;
    animation: drop-in var(--t-med) var(--ease);
  }
  .acting b { font-size: 14px; line-height: 20px; }
  .acting p {
    flex: 1;
    font-size: 12px;
    opacity: 0.85;
  }
  .acting-actions {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    flex-shrink: 0;
  }
  .acting .btn {
    color: var(--blue);
    background: var(--paper-ink);
    border-color: transparent;
  }
  .acting-dismiss {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 26px;
    height: 26px;
    padding: 0;
    border: 1px solid #FFFFFF44;
    border-radius: var(--radius-sm);
    background: transparent;
    color: var(--paper-ink);
    font-size: 16px;
    line-height: 1;
    cursor: pointer;
    transition: background-color var(--t-fast) var(--ease), border-color var(--t-fast) var(--ease);
  }
  .acting-dismiss:hover {
    background: #FFFFFF22;
    border-color: #FFFFFF88;
  }
  .slots {
    width: 100%;
    max-width: 752px;
    margin: 0 auto;
    padding: 4px var(--margin) 0;
    flex-shrink: 0;
  }
  .slot-line {
    display: block;
    width: 100%;
    padding: 5px 10px;
    margin: 2px 0;
    border: 1px solid var(--rule);
    border-radius: 0;
    background: var(--recessed);
    text-align: left;
    font-size: 11.5px;
    color: var(--mute);
    white-space: pre-wrap;
    cursor: pointer;
    transition: background-color var(--t-fast) var(--ease);
  }
  .slot-line:hover { background: var(--hover); }
  .slot-line.folded {
    display: -webkit-box;
    -webkit-line-clamp: 3;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
</style>
