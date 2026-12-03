<script>
  import { orb } from "../lib/store.svelte.js";
  import { isFileTabId, parseFileTabId } from "../lib/tiles.js";
  import { fileIconName, named, word } from "../lib/utils.js";
  import Icon from "./Icon.svelte";

  let tabs = $derived(orb.state.tabs || []);
  let workspaces = $derived(orb.workspaces);
  let strip = $state(null);

  // The active workspace/tab keeps its chip in sight when the strip scrolls (phones).
  let activeWsId = $derived(orb.overview || orb.mitosisMap ? "" : orb.activeWorkspaceId);
  let wsCount = $derived(workspaces.length);
  $effect(() => {
    void wsCount;
    if (activeWsId) {
      strip?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: "nearest", inline: "nearest" });
    }
  });

  function leafMeta(tabId) {
    if (!tabId) {
      return { kind: "home", title: "New session", hue: "var(--mute)", tooltip: "Home", busy: false, ask: false, unread: 0, dirty: false, tab: null };
    }
    if (isFileTabId(tabId)) {
      const f = orb.openFiles.find(x => x.id === tabId);
      const parsed = f || parseFileTabId(tabId);
      const isShared = parsed?.machine === "mitosis";
      const m = isShared ? null : orb.getMachine(parsed?.machine || "");
      return {
        kind: "file",
        icon: isShared ? "shared" : fileIconName(parsed?.name || "", false),
        title: parsed?.name || "file",
        hue: isShared ? "var(--accent)" : `var(--hue${m?.hue || 0})`,
        tooltip: `${isShared ? "mitosis shared" : (m?.name || parsed?.machine || "")} · ${parsed?.path || ""}`,
        busy: false,
        ask: false,
        unread: 0,
        dirty: !!f?.dirty,
        tab: null,
      };
    }
    const c = orb.getTab(tabId);
    const m = c ? orb.getMachine(c.peer) : null;
    return {
      kind: "chat",
      title: c ? named(c.title) : "New session",
      hue: `var(--hue${m?.hue || 0})`,
      tooltip: c ? [c.where, word(c)].filter(Boolean).join(" · ") : "",
      busy: !!c?.busy,
      ask: !!c?.ask,
      unread: c?.unread || 0,
      dirty: false,
      tab: c,
    };
  }

  function onDragStart(e, tabId) {
    if (tabId) e.dataTransfer.setData("text/orb-tab", tabId);
  }

  function onDropOnTab(e, targetTabId) {
    e.preventDefault();
    const id = e.dataTransfer.getData("text/orb-tab");
    if (!id || !targetTabId || id === targetTabId) return;
    const targetIdx = tabs.findIndex(t => t.id === targetTabId);
    if (targetIdx >= 0 && tabs.some(t => t.id === id)) {
      orb.send({ do: "move", tab: id, to: targetIdx });
    }
  }
</script>

<nav class="topbar" aria-label="Conversations">
  <button
    type="button"
    class="orb-mark"
    class:on={!orb.shown && !orb.overview && !orb.mitosisMap}
    onclick={() => orb.focus("")}
    title="Home (Alt+H)"
    aria-label="Home"
  >
    <b class="stretch">ORB</b>
  </button>

  <div class="tab-strip scroll" bind:this={strip}>
    {#each workspaces as ws (ws.id)}
      {@const wsActive = !orb.overview && !orb.mitosisMap && ws.id === orb.activeWorkspaceId}
      {#if !ws.isSplit}
        {@const leaf = ws.leaves[0]}
        {@const meta = leafMeta(leaf?.tab)}
        <div
          class="tab-chip"
          class:on={wsActive}
          role="tab"
          tabindex="0"
          aria-selected={wsActive}
          title={meta.tooltip}
          draggable="true"
          onclick={e => {
            if (e.altKey && leaf?.tab) orb.splitActiveTile(e.shiftKey ? "bottom" : "right", leaf.tab);
            else orb.focusWorkspacePane(ws.id, leaf?.id);
          }}
          onkeydown={e => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); orb.focusWorkspacePane(ws.id, leaf?.id); } }}
          onauxclick={e => { if (e.button === 1) orb.closeWorkspacePane(ws.id, leaf?.id); }}
          oncontextmenu={e => { if (meta.tab) { e.preventDefault(); orb.openTabMenu(meta.tab); } }}
          ondblclick={e => { if (meta.tab) { e.preventDefault(); orb.openTabMenu(meta.tab); } }}
          ondragstart={e => onDragStart(e, leaf?.tab)}
          ondragover={e => e.preventDefault()}
          ondrop={e => onDropOnTab(e, leaf?.tab)}
        >
          {#if meta.kind === "file"}
            <Icon name={meta.icon} size={12} class="tab-ico" />
          {:else}
            <i class="led" class:live={meta.busy} class:asks={meta.ask} style="--hue: {meta.hue}"></i>
          {/if}
          <span class="tab-label">{meta.title}{meta.dirty ? " •" : ""}</span>
          {#if meta.ask}
            <small class="tab-asks">asks</small>
          {:else if meta.unread > 0}
            <small class="tab-unread">({meta.unread > 99 ? "99+" : meta.unread})</small>
          {/if}
          <button
            type="button"
            class="tab-x"
            aria-label="Close {meta.title}"
            onclick={e => { e.stopPropagation(); orb.closeWorkspacePane(ws.id, leaf?.id); }}
          >×</button>
        </div>
      {:else}
        <div class="tab-group" class:on={wsActive} role="group" aria-label="Split workspace">
          {#each ws.leaves as leaf (leaf.id)}
            {@const meta = leafMeta(leaf.tab)}
            {@const paneActive = wsActive && ws.activeTileId === leaf.id}
            <div
              class="sub-tab"
              class:active={paneActive}
              role="tab"
              tabindex="0"
              aria-selected={paneActive}
              title={meta.tooltip}
              draggable="true"
              onclick={() => orb.focusWorkspacePane(ws.id, leaf.id)}
              onkeydown={e => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); orb.focusWorkspacePane(ws.id, leaf.id); } }}
              onauxclick={e => { if (e.button === 1) orb.closeWorkspacePane(ws.id, leaf.id); }}
              oncontextmenu={e => { if (meta.tab) { e.preventDefault(); orb.openTabMenu(meta.tab); } }}
              ondragstart={e => onDragStart(e, leaf.tab)}
            >
              {#if meta.kind === "file"}
                <Icon name={meta.icon} size={12} class="tab-ico" />
              {:else}
                <i class="led" class:live={meta.busy} class:asks={meta.ask} style="--hue: {meta.hue}"></i>
              {/if}
              <span class="tab-label">{meta.title}{meta.dirty ? " •" : ""}</span>
              {#if meta.ask}
                <small class="tab-asks">asks</small>
              {/if}
              <button
                type="button"
                class="tab-x"
                aria-label="Close {meta.title}"
                onclick={e => { e.stopPropagation(); orb.closeWorkspacePane(ws.id, leaf.id); }}
              >×</button>
            </div>
          {/each}
        </div>
      {/if}
    {/each}
  </div>

  <button type="button" class="bar-btn plus" onclick={() => (orb.launcherOpen = true)} title="New tab / file (Alt+T)" aria-label="New tab">+</button>

  <div class="bar-right">
    {#if orb.shouldShowUpdatePill}
      <button
        type="button"
        class="update-pill"
        onclick={() => orb.openSettings("mitosis", orb.defaultPeer())}
        title="Orb {orb.latestRelease} is available"
      >
        Update {orb.latestRelease}
      </button>
    {/if}
    {#if tabs.length > 0}
      <button
        type="button"
        class="bar-btn"
        class:on={orb.overview}
        onclick={() => orb.toggleOverview()}
        title="Overview grid (Alt+G)"
        aria-label="Overview grid"
      >
        <span class="grid-ico" class:filled={orb.overview}><i></i><i></i><i></i><i></i></span>
      </button>
    {/if}

    <button
      type="button"
      class="bar-btn menu-btn"
      onclick={() => orb.openSettings("general", orb.defaultPeer())}
      title="Settings (Ctrl/⌘+,)"
      aria-label="Settings"
    >
      <span class="menu-lines"></span>
    </button>
  </div>
</nav>

<style>
  .topbar {
    display: flex;
    align-items: center;
    gap: 4px;
    height: 38px;
    flex-shrink: 0;
    padding: 0 8px;
    background: var(--bg);
    border-bottom: 1px solid var(--rule-soft);
    z-index: 5;
  }
  .orb-mark {
    display: inline-flex;
    align-items: center;
    height: 26px;
    padding: 0 10px;
    border: 0;
    border-radius: var(--radius-sm);
    background: transparent;
    cursor: pointer;
    flex-shrink: 0;
    transition: background-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  .orb-mark b {
    font-size: 11px;
    line-height: 14px;
    letter-spacing: 0.08em;
    color: var(--mute);
  }
  .orb-mark.on {
    background: var(--recessed);
  }
  .orb-mark.on b { color: var(--fg); }

  .tab-strip {
    display: flex;
    align-items: center;
    gap: 3px;
    min-width: 0;
    overflow-x: auto;
    scrollbar-width: none;
  }
  .tab-chip {
    position: relative;
    display: flex;
    align-items: center;
    gap: 7px;
    flex-shrink: 1;
    height: 26px;
    min-width: 72px;
    max-width: 210px;
    padding: 0 5px 0 10px;
    border: 0;
    border-radius: var(--radius-sm);
    background: transparent;
    color: var(--meta);
    font-size: 12px;
    font-weight: 500;
    cursor: pointer;
    user-select: none;
    transition: background-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  .tab-chip.on {
    color: var(--fg);
    font-weight: 600;
    background: var(--recessed);
  }

  /* Arc-style unified split-tab group */
  .tab-group {
    display: inline-flex;
    align-items: center;
    height: 26px;
    flex-shrink: 0;
    border: 1px solid var(--rule);
    border-radius: 7px;
    background: var(--recessed);
    overflow: hidden;
    transition: background-color var(--t-fast) var(--ease);
  }
  .tab-group.on {
    background: var(--raised);
  }
  .sub-tab {
    display: flex;
    align-items: center;
    gap: 6px;
    height: 100%;
    min-width: 60px;
    max-width: 164px;
    padding: 0 5px 0 9px;
    color: var(--mute);
    font-size: 12px;
    font-weight: 500;
    cursor: pointer;
    user-select: none;
    transition: background-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  .sub-tab + .sub-tab {
    border-left: 1px solid var(--rule);
  }
  .sub-tab.active {
    color: var(--fg);
    font-weight: 600;
  }

  .tab-label {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .tab-asks {
    font-size: 11px;
    font-weight: 600;
    color: var(--rupture);
  }
  .tab-unread {
    font-size: 11px;
    font-weight: 600;
    color: var(--meta);
  }
  .tab-chip.on .tab-unread {
    color: var(--mute);
  }
  .tab-x {
    display: grid;
    place-items: center;
    width: 18px;
    height: 18px;
    flex-shrink: 0;
    border: 0;
    border-radius: var(--radius-sm);
    background: none;
    color: inherit;
    font-size: 13px;
    cursor: pointer;
    opacity: 0;
    transition: opacity var(--t-fast) var(--ease), background-color var(--t-fast) var(--ease);
  }
  .tab-chip.on .tab-x,
  .tab-group.on .sub-tab.active .tab-x { opacity: 0.65; }

  .bar-btn {
    display: grid;
    place-items: center;
    height: 26px;
    min-width: 28px;
    padding: 0 7px;
    flex-shrink: 0;
    border: 0;
    border-radius: var(--radius-sm);
    background: transparent;
    color: var(--meta);
    cursor: pointer;
    transition: background-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  .bar-btn.plus {
    font-size: 15px;
    font-weight: 500;
    color: var(--meta);
  }
  .bar-btn.on {
    background: var(--recessed);
    color: var(--fg);
  }
  .bar-right {
    display: flex;
    align-items: center;
    gap: 4px;
    margin-left: auto;
    flex-shrink: 0;
  }
  .update-pill {
    height: 24px;
    padding: 0 9px;
    border: 0;
    border-radius: 99px;
    background: var(--fg);
    color: var(--bg);
    font: inherit;
    font-size: 11px;
    font-weight: 500;
    cursor: pointer;
    white-space: nowrap;
  }
  .update-pill:hover { opacity: 0.86; }

  .grid-ico {
    display: grid;
    grid-template-columns: 5px 5px;
    gap: 2px;
  }
  .grid-ico i {
    width: 5px;
    height: 5px;
    border: 1.4px solid currentColor;
  }
  .grid-ico.filled i { background: currentColor; }

  .menu-lines {
    width: 14px;
    height: 10px;
    background:
      linear-gradient(currentColor 0 0) top / 100% 1.6px no-repeat,
      linear-gradient(currentColor 0 0) center / 100% 1.6px no-repeat,
      linear-gradient(currentColor 0 0) bottom / 100% 1.6px no-repeat;
    color: var(--fg);
  }

  @media (hover: hover) {
    .orb-mark:hover:not(.on),
    .tab-chip:hover:not(.on),
    .sub-tab:hover:not(.active),
    .bar-btn:hover:not(.on) {
      background: var(--hover);
      color: var(--fg);
    }
    .tab-chip:hover .tab-x,
    .sub-tab:hover .tab-x { opacity: 1; }
    .tab-x:hover { opacity: 1; background: rgba(128, 128, 128, 0.25); }
  }
  @media (max-width: 720px) {
    .tab-chip { flex-shrink: 0; min-width: 0; max-width: 136px; }
    .sub-tab { max-width: 112px; }
    .tab-chip:not(.on) .tab-x { display: none; }
  }
</style>
