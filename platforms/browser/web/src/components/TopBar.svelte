<script>
  import { orb } from "../lib/store.svelte.js";
  import { isFileTabId, parseFileTabId } from "../lib/tiles.js";
  import { fileIconName, named, word } from "../lib/utils.js";
  import { computeTabLayout } from "../lib/tabDensity.js";
  import Icon from "./Icon.svelte";

  let tabs = $derived(orb.state.tabs || []);
  let workspaces = $derived(orb.workspaces);
  let waiting = $derived(tabs.filter(t => t.ask).length);
  let running = $derived(tabs.filter(t => !t.ask && (t.busy || t.streaming)).length);
  let overviewLabel = $derived(`Overview grid · ${workspaces.length} tabs · ${running} running · ${waiting} need input`);
  let topbar = $state(null);
  let strip = $state(null);
  let stripAvail = $state(0);

  // Horizontal overflow state for subtle edge fade masks and quiet count pill.
  let canScrollLeft = $state(false);
  let canScrollRight = $state(false);
  let isOverflowing = $state(false);

  // Drag-and-drop state for tactile insertion bars and split-pane detach.
  let dragInfo = $state(null); // { tabId, wsId, leafId, fromSplit }
  let dropTarget = $state(null); // { wsId, side: "before" | "after" } | { kind: "detach" }

  function measureAvailable() {
    if (!topbar) return;
    // Account for topbar horizontal padding (16px), flex gaps (12px), and strip inner padding (4px) + rounding buffer.
    let used = 36;
    for (const child of topbar.children) {
      if (child !== strip) used += child.offsetWidth;
    }
    const next = Math.max(120, topbar.clientWidth - used);
    if (Math.abs(next - stripAvail) > 1) stripAvail = next;
  }

  function updateScrollEdges() {
    if (!strip) return;
    const overflow = strip.scrollWidth - strip.clientWidth > 2;
    isOverflowing = overflow;
    canScrollLeft = overflow && strip.scrollLeft > 2;
    canScrollRight = overflow && strip.scrollLeft < strip.scrollWidth - strip.clientWidth - 2;
  }

  // A reorder or a different focused pane can move the selection without resizing the strip.
  let tabOrder = $derived(workspaces.map(ws =>
    [ws.id, ws.activeTileId, ...ws.leaves.map(leaf => leaf.id)].join("/")
  ).join("|"));
  $effect(() => {
    if (!strip) return;
    void tabOrder;
    const active = !orb.overview && !orb.mitosisMap && orb.activeWorkspaceId;
    function fitSelection() {
      measureAvailable();
      updateScrollEdges();
      if (!active || strip.scrollWidth <= strip.clientWidth) return;
      const pane = strip.querySelector('[aria-selected="true"]');
      const group = pane?.closest(".tab-group");
      // Keep the focused close button clear of the two 18px edge fades.
      const target = group && group.offsetWidth <= strip.clientWidth - 36 ? group : pane;
      target?.scrollIntoView({ block: "nearest", inline: "nearest" });
    }
    fitSelection();
    if (typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(fitSelection);
    if (topbar) ro.observe(topbar);
    ro.observe(strip);
    for (const tab of strip.children) ro.observe(tab);
    return () => ro.disconnect();
  });

  function onStripWheel(e) {
    if (!strip || e.ctrlKey) return;
    if (strip.scrollWidth <= strip.clientWidth + 1) return;
    if (Math.abs(e.deltaY) > Math.abs(e.deltaX)) {
      e.preventDefault();
      strip.scrollLeft += e.deltaY;
      updateScrollEdges();
    }
  }

  function leafMeta(tabId, wsIndex = -1, isSplitPane = false) {
    const shortcut = wsIndex >= 0 && wsIndex < 9 ? `Alt+${wsIndex + 1}` : "";
    const hints = [shortcut, !isSplitPane ? "Alt+Click split" : "", "Middle-click close"].filter(Boolean).join(" · ");

    if (!tabId) {
      return {
        kind: "home",
        title: "New session",
        hue: "var(--mute)",
        tooltip: ["Home", hints].filter(Boolean).join(" · "),
        busy: false,
        ask: false,
        unread: 0,
        dirty: false,
        tab: null,
      };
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
        tooltip: [isShared ? "mitosis shared" : (m?.name || parsed?.machine || ""), parsed?.path || "", hints]
          .filter(Boolean)
          .join(" · "),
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
      tooltip: [c?.title, c?.where, c ? word(c) : "", hints].filter(Boolean).join(" · "),
      busy: !!c?.busy,
      ask: !!c?.ask,
      unread: c?.unread || 0,
      dirty: false,
      tab: c,
    };
  }

  function clearDrag() {
    dragInfo = null;
    dropTarget = null;
  }

  function onDragStart(e, wsId, leafId, tabId, fromSplit) {
    dragInfo = { tabId: tabId || "", wsId, leafId: leafId || "", fromSplit: !!fromSplit };
    if (e.dataTransfer) {
      e.dataTransfer.effectAllowed = "move";
      if (tabId) e.dataTransfer.setData("text/orb-tab", tabId);
      e.dataTransfer.setData("text/orb-ws", wsId);
    }
  }

  function onWorkspaceDragOver(e, targetWsId) {
    if (!dragInfo) return;
    if (dragInfo.wsId === targetWsId && !dragInfo.fromSplit) return;
    e.preventDefault();
    if (e.dataTransfer) e.dataTransfer.dropEffect = "move";
    const rect = e.currentTarget.getBoundingClientRect();
    const side = e.clientX < rect.left + rect.width / 2 ? "before" : "after";
    if (dropTarget?.wsId !== targetWsId || dropTarget?.side !== side) {
      dropTarget = { wsId: targetWsId, side };
    }
  }

  function onWorkspaceDrop(e, targetWsId) {
    e.preventDefault();
    e.stopPropagation();
    const info = dragInfo;
    const side = dropTarget?.wsId === targetWsId ? dropTarget.side : "before";
    clearDrag();
    if (!info) return;

    const targetIdx = workspaces.findIndex(w => w.id === targetWsId);
    if (targetIdx < 0) return;

    // Dragging a sub-tab out of a split group onto another tab detaches it and places it there.
    if (info.fromSplit && info.wsId !== targetWsId) {
      orb.detachWorkspacePane(info.wsId, info.leafId);
      const detachedWsId = orb.activeWorkspaceId;
      if (detachedWsId) {
        const nextIdx = workspaces.findIndex(w => w.id === targetWsId);
        if (nextIdx >= 0) {
          const fromIdx = workspaces.findIndex(w => w.id === detachedWsId);
          let dest = side === "after" ? nextIdx + 1 : nextIdx;
          if (fromIdx >= 0 && fromIdx < dest) dest -= 1;
          orb.moveWorkspace(detachedWsId, dest);
        }
      }
      return;
    }

    if (info.wsId === targetWsId) return;
    const fromIdx = workspaces.findIndex(w => w.id === info.wsId);
    if (fromIdx < 0) return;
    let toIdx = side === "after" ? targetIdx + 1 : targetIdx;
    if (fromIdx < toIdx) toIdx -= 1;
    orb.moveWorkspace(info.wsId, toIdx);
  }

  function onStripDragOver(e) {
    if (!dragInfo?.fromSplit) return;
    if (e.target !== strip) return;
    e.preventDefault();
    if (e.dataTransfer) e.dataTransfer.dropEffect = "move";
    if (dropTarget?.kind !== "detach") dropTarget = { kind: "detach" };
  }

  function onStripDrop(e) {
    if (!dragInfo?.fromSplit) return;
    if (e.target !== strip) return;
    e.preventDefault();
    const info = dragInfo;
    clearDrag();
    orb.detachWorkspacePane(info.wsId, info.leafId);
  }

  function onPlusDragOver(e) {
    if (!dragInfo?.fromSplit) return;
    e.preventDefault();
    if (e.dataTransfer) e.dataTransfer.dropEffect = "move";
    if (dropTarget?.kind !== "detach") dropTarget = { kind: "detach" };
  }

  function onPlusDrop(e) {
    if (!dragInfo?.fromSplit) return;
    e.preventDefault();
    const info = dragInfo;
    clearDrag();
    orb.detachWorkspacePane(info.wsId, info.leafId);
  }
  let wsEntries = $derived(workspaces.map((ws, i) => {
    const wsActive = !orb.overview && !orb.mitosisMap && ws.id === orb.activeWorkspaceId;
    if (!ws.isSplit) {
      const leaf = ws.leaves[0];
      const meta = leafMeta(leaf?.tab, i, false);
      return { ws, wsActive, leaf, meta, split: false };
    }
    const panes = ws.leaves.map(leaf => ({
      leaf,
      meta: leafMeta(leaf.tab, i, true),
      active: wsActive && ws.activeTileId === leaf.id,
    }));
    return { ws, wsActive, panes, split: true };
  }));

  let tabLayout = $derived.by(() => {
    const mobile = stripAvail > 0 && stripAvail < 500;
    const descriptors = wsEntries.map(entry =>
      entry.split
        ? {
            active: entry.wsActive,
            panes: entry.panes.map(p => ({ ...p.meta, active: p.active })),
          }
        : {
            ...entry.meta,
            active: entry.wsActive,
          },
    );
    return computeTabLayout(descriptors, stripAvail, mobile);
  });
</script>

<nav class="topbar" bind:this={topbar} aria-label="Conversations">
  <button
    type="button"
    class="orb-mark"
    class:on={!orb.shown && !orb.overview && !orb.mitosisMap}
    onclick={() => orb.focus("")}
    title="Home (Alt+H)"
    aria-label="Home"
  >
    <b>ORB</b>
  </button>

  <div
    class="tab-strip scroll"
    role="tablist"
    tabindex="-1"
    aria-label="Open tabs"
    class:fade-left={canScrollLeft}
    class:fade-right={canScrollRight}
    class:no-anim={!!dragInfo}
    style:gap={`${tabLayout.gap}px`}
    bind:this={strip}
    onscroll={updateScrollEdges}
    onwheel={onStripWheel}
    ondragover={onStripDragOver}
    ondrop={onStripDrop}
  >
    {#each wsEntries as entry, i (entry.ws.id)}
      {@const ws = entry.ws}
      {@const wsActive = entry.wsActive}
      {@const lay = tabLayout.items[i]}
      {@const dropBefore = dropTarget?.wsId === ws.id && dropTarget?.side === "before"}
      {@const dropAfter = dropTarget?.wsId === ws.id && dropTarget?.side === "after"}
      {#if !entry.split}
        {@const leaf = entry.leaf}
        {@const meta = entry.meta}
        <div
          class="tab-chip"
          class:on={wsActive}
          class:pip-only={lay?.mode === "pip"}
          class:mono={lay?.mode === "mono"}
          class:ask-chip={meta.ask && !wsActive}
          class:dragging={dragInfo?.wsId === ws.id && !dragInfo?.fromSplit}
          class:drop-before={dropBefore}
          class:drop-after={dropAfter}
          style:width={lay ? `${lay.w}px` : undefined}
          style:padding-left={lay ? `${lay.padL}px` : undefined}
          style:padding-right={lay ? `${lay.padR}px` : undefined}
          style:gap={lay ? `${lay.innerGap}px` : undefined}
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
          ondragstart={e => onDragStart(e, ws.id, leaf?.id, leaf?.tab, false)}
          ondragend={clearDrag}
          ondragover={e => onWorkspaceDragOver(e, ws.id)}
          ondrop={e => onWorkspaceDrop(e, ws.id)}
        >
          {#if meta.kind === "file"}
            <Icon name={meta.icon} size={12} class="tab-ico" />
          {:else}
            <i class="led" class:live={meta.busy} class:asks={meta.ask} style="--hue: {meta.hue}"></i>
          {/if}
          {#if lay?.mode !== "pip"}
            <span class="tab-label">{lay ? lay.label : meta.title}</span>
          {/if}
          {#if meta.dirty}<span class="tab-dirty">•</span>{/if}
          {#if meta.ask && lay?.badgeMode !== "dot"}
            <small class="tab-asks">{lay?.badgeMode === "compact" ? "!" : "asks"}</small>
          {:else if meta.unread > 0 && !wsActive && lay?.badgeMode !== "dot"}
            <small class="tab-unread">{lay?.badgeMode === "compact" ? (meta.unread > 99 ? "99" : meta.unread) : `(${meta.unread > 99 ? "99+" : meta.unread})`}</small>
          {/if}
          <button
            type="button"
            class="tab-x"
            class:overlay-x={!wsActive}
            aria-label="Close {meta.title}"
            onclick={e => { e.stopPropagation(); orb.closeWorkspacePane(ws.id, leaf?.id); }}
          >×</button>
        </div>
      {:else}
        <div
          class="tab-group"
          style:width={lay ? `${lay.w}px` : undefined}
          class:on={wsActive}
          class:drop-before={dropBefore}
          class:drop-after={dropAfter}
          role="group"
          aria-label="Split workspace"
          ondragover={e => onWorkspaceDragOver(e, ws.id)}
          ondrop={e => onWorkspaceDrop(e, ws.id)}
        >
          {#each entry.panes as p, index (p.leaf.id)}
            {@const leaf = p.leaf}
            {@const meta = p.meta}
            {@const paneActive = p.active}
            {@const pLay = lay?.panes?.[index]}
            <div
              class="sub-tab"
              style:width={pLay ? `${pLay.w}px` : undefined}
              style:padding-left={pLay ? `${pLay.padL}px` : undefined}
              style:padding-right={pLay ? `${pLay.padR}px` : undefined}
              style:gap={pLay ? `${pLay.innerGap}px` : undefined}
              class:active={paneActive}
              class:dragging={dragInfo?.wsId === ws.id && dragInfo?.leafId === leaf.id}
              role="tab"
              tabindex="0"
              aria-selected={paneActive}
              title={meta.tooltip}
              draggable="true"
              onclick={() => orb.focusWorkspacePane(ws.id, leaf.id)}
              onkeydown={e => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); orb.focusWorkspacePane(ws.id, leaf.id); } }}
              onauxclick={e => { if (e.button === 1) orb.closeWorkspacePane(ws.id, leaf.id); }}
              oncontextmenu={e => { if (meta.tab) { e.preventDefault(); orb.openTabMenu(meta.tab); } }}
              ondragstart={e => onDragStart(e, ws.id, leaf.id, leaf.tab, true)}
              ondragend={clearDrag}
            >
              {#if meta.kind === "file"}
                <Icon name={meta.icon} size={12} class="tab-ico" />
              {:else}
                <i class="led" class:live={meta.busy} class:asks={meta.ask} style="--hue: {meta.hue}"></i>
              {/if}
              <span class="tab-label">{pLay ? pLay.label : meta.title}</span>
              {#if meta.dirty}<span>•</span>{/if}
              {#if meta.ask && lay?.badgeMode !== "dot"}
                <small class="tab-asks">{lay?.badgeMode === "compact" ? "!" : "asks"}</small>
              {/if}
              <button
                type="button"
                class="tab-x"
                class:overlay-x={!paneActive}
                aria-label="Close {meta.title}"
                onclick={e => { e.stopPropagation(); orb.closeWorkspacePane(ws.id, leaf.id); }}
              >×</button>
            </div>
          {/each}
          {#if wsActive}
            <button
              type="button"
              class="tab-unsplit"
              title="Separate split tabs"
              aria-label="Separate split tabs"
              onclick={e => { e.stopPropagation(); orb.unsplitWorkspace(ws.id); }}
            >
              <Icon name="external" size={11} />
            </button>
          {/if}
        </div>
      {/if}
    {/each}
  </div>

  <button
    type="button"
    class="bar-btn plus"
    class:drop-detach={dropTarget?.kind === "detach"}
    onclick={() => (orb.launcherMode = "new")}
    ondragover={onPlusDragOver}
    ondrop={onPlusDrop}
    title="New tab (⌘T or Alt+T)"
    aria-label="New tab"
  >+</button>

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
        class="bar-btn overview-toggle"
        class:on={orb.overview}
        onclick={() => orb.toggleOverview()}
        title="{overviewLabel} (Ctrl+G)"
        aria-label={overviewLabel}
        aria-pressed={orb.overview}
      >
        <span class="matrix" aria-hidden="true">
          {#each Array(9) as _, i}
            <i class:waiting={i < waiting} class:running={i >= waiting && i < waiting + running} class:idle={i >= waiting + running && i < tabs.length}></i>
          {/each}
        </span>
        {#if isOverflowing}<span class="overflow-count">{workspaces.length}</span>{/if}
      </button>
    {/if}

    <button
      type="button"
      class="bar-btn menu-btn"
      onclick={() => orb.openSettings("general", orb.defaultPeer())}
      title="Settings (Ctrl/⌘+,)"
      aria-label="Settings"
    >
      <Icon name="menu" size={15} />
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
    z-index: 5;
  }
  .orb-mark {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    height: 28px;
    padding: 0 8px;
    border: 0;
    border-radius: var(--radius-sm);
    background: transparent;
    cursor: pointer;
    flex-shrink: 0;
    transition: background-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  .orb-mark b {
    display: inline-block;
    font-size: 16px;
    font-weight: 700;
    line-height: 1;
    letter-spacing: 0.02em;
    transform: scale(0.92, 1.48);
    color: var(--mute);
  }
  .orb-mark.on { background: var(--fg); }
  .orb-mark.on b { color: var(--bg); }

  .tab-strip {
    display: flex;
    align-items: center;
    gap: 3px;
    min-width: 0;
    overflow-x: auto;
    overflow-y: hidden;
    scrollbar-width: none;
    padding: 0 2px;
    scroll-padding-inline: 18px;
  }
  .tab-strip::-webkit-scrollbar {
    display: none;
  }
  .tab-strip.fade-left {
    -webkit-mask-image: linear-gradient(to right, transparent 0, #000 18px, #000 100%);
    mask-image: linear-gradient(to right, transparent 0, #000 18px, #000 100%);
  }
  .tab-strip.fade-right {
    -webkit-mask-image: linear-gradient(to right, #000 0, #000 calc(100% - 18px), transparent 100%);
    mask-image: linear-gradient(to right, #000 0, #000 calc(100% - 18px), transparent 100%);
  }
  .tab-strip.fade-left.fade-right {
    -webkit-mask-image: linear-gradient(to right, transparent 0, #000 18px, #000 calc(100% - 18px), transparent 100%);
    mask-image: linear-gradient(to right, transparent 0, #000 18px, #000 calc(100% - 18px), transparent 100%);
  }

  .tab-chip {
    position: relative;
    display: flex;
    align-items: center;
    flex-shrink: 0;
    gap: 4px;
    height: 28px;
    padding: 0 4px 0 7px;
    border: 0;
    border-radius: var(--radius-sm);
    background: transparent;
    color: var(--meta);
    font-size: 12px;
    font-weight: 500;
    cursor: pointer;
    user-select: none;
    overflow: hidden;
    transition:
      width 165ms cubic-bezier(0.22, 1, 0.36, 1),
      padding 165ms cubic-bezier(0.22, 1, 0.36, 1),
      gap 165ms cubic-bezier(0.22, 1, 0.36, 1),
      background-color 140ms var(--ease),
      color 140ms var(--ease),
      opacity var(--t-fast) var(--ease);
  }
  .tab-chip.pip-only { justify-content: center; }
  .tab-chip.mono { justify-content: center; font-size: 11px; font-weight: 600; letter-spacing: -0.02em; }
  .tab-chip.ask-chip { background: color-mix(in srgb, var(--amber) 12%, transparent); color: var(--amber); }
  .tab-chip.on {
    color: var(--bg);
    font-weight: 600;
    background: var(--fg);
  }
  .tab-strip.no-anim .tab-chip,
  .tab-strip.no-anim .tab-group,
  .tab-strip.no-anim .sub-tab { transition: none; }
  .tab-chip.on .led, .tab-group.on .sub-tab.active .led { background: currentColor; }
  .tab-chip.on .tab-asks, .tab-group.on .sub-tab.active .tab-asks { color: inherit; }
  .tab-chip.dragging,
  .sub-tab.dragging {
    opacity: 0.45;
  }

  /* Crisp 2px drag-over insertion indicator */
  .tab-chip.drop-before::before,
  .tab-group.drop-before::before {
    content: "";
    position: absolute;
    left: -2px;
    top: 4px;
    bottom: 4px;
    width: 2px;
    border-radius: 1px;
    background: var(--accent);
    pointer-events: none;
    z-index: 2;
  }
  .tab-chip.drop-after::after,
  .tab-group.drop-after::after {
    content: "";
    position: absolute;
    right: -2px;
    top: 4px;
    bottom: 4px;
    width: 2px;
    border-radius: 1px;
    background: var(--accent);
    pointer-events: none;
    z-index: 2;
  }

  /* Arc-style unified split-tab group */
  .tab-group {
    position: relative;
    display: inline-flex;
    align-items: center;
    flex-shrink: 0;
    height: 28px;
    border: 1px solid var(--rule);
    border-radius: 7px;
    background: var(--recessed);
    overflow: hidden;
    transition:
      width 165ms cubic-bezier(0.22, 1, 0.36, 1),
      background-color 140ms var(--ease);
  }
  .tab-group.on {
    background: var(--raised);
  }
  .sub-tab {
    position: relative;
    display: flex;
    align-items: center;
    flex-shrink: 0;
    gap: 4px;
    height: 100%;
    padding: 0 4px 0 7px;
    color: var(--mute);
    font-size: 12px;
    font-weight: 500;
    cursor: pointer;
    user-select: none;
    overflow: hidden;
    transition:
      width 165ms cubic-bezier(0.22, 1, 0.36, 1),
      padding 165ms cubic-bezier(0.22, 1, 0.36, 1),
      gap 165ms cubic-bezier(0.22, 1, 0.36, 1),
      background-color 140ms var(--ease),
      color 140ms var(--ease),
      opacity var(--t-fast) var(--ease);
  }
  .sub-tab:first-child {
    border-top-left-radius: 6px;
    border-bottom-left-radius: 6px;
  }
  .sub-tab:last-child {
    border-top-right-radius: 6px;
    border-bottom-right-radius: 6px;
  }
  .tab-group.on .sub-tab.active {
    color: var(--bg);
    background: var(--fg);
    font-weight: 600;
  }

  .tab-label {
    flex: 1 1 auto;
    min-width: 0;
    max-width: 203px;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .sub-tab .tab-label { max-width: 119px; }
  .tab-asks, .tab-unread, .tab-strip :global(.tab-ico) { flex-shrink: 0; }
  .tab-asks {
    font-size: 11px;
    font-weight: 600;
    color: var(--amber);
  }
  .tab-unread {
    font-size: 11px;
    font-weight: 600;
    color: var(--meta);
  }
  .tab-chip.on .tab-unread { color: inherit; }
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
    line-height: 1;
    cursor: pointer;
    opacity: 0;
    transition: opacity var(--t-fast) var(--ease), background-color var(--t-fast) var(--ease);
  }
  .tab-x.overlay-x {
    position: absolute;
    right: 2px;
    top: 50%;
    transform: translateY(-50%);
    pointer-events: none;
    background: var(--hover);
  }
  .tab-chip.pip-only .tab-x.overlay-x,
  .tab-chip.mono .tab-x.overlay-x { display: none; }
  .tab-chip.on .tab-x,
  .tab-group.on .sub-tab.active .tab-x { opacity: 0.65; }
  .tab-unsplit {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 24px;
    height: 100%;
    border: 0;
    border-top-right-radius: 6px;
    border-bottom-right-radius: 6px;
    background: transparent;
    color: var(--meta);
    cursor: pointer;
    flex-shrink: 0;
    transition: background-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  .tab-unsplit:hover {
    color: var(--fg);
    background: var(--hover);
  }

  .bar-btn {
    display: grid;
    place-items: center;
    height: 28px;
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
    min-width: 30px;
    font-size: 16px;
    font-weight: 500;
    color: var(--meta);
  }
  .bar-btn.plus.drop-detach {
    background: var(--recessed);
    color: var(--accent);
  }
  .bar-btn.on {
    background: var(--recessed);
    color: var(--fg);
  }
  .overview-toggle { display: flex; justify-content: center; gap: 6px; }
  .overflow-count { font-size: 11px; font-weight: 600; }
  .matrix { display: grid; grid-template-columns: repeat(3, 4px); gap: 2px; }
  .matrix i { height: 4px; background: var(--rule); }
  .matrix .idle { background: var(--meta); }
  .matrix .running { background: var(--active); }
  .matrix .waiting { background: var(--amber); }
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

  @media (hover: hover) {
    .orb-mark:hover:not(.on),
    .tab-chip:hover:not(.on),
    .sub-tab:hover:not(.active),
    .bar-btn:hover:not(.on) {
      background: var(--hover);
      color: var(--fg);
    }
    .tab-chip:hover .tab-x,
    .sub-tab:hover .tab-x { opacity: 1; pointer-events: auto; }
    .tab-x:hover { opacity: 1; background: rgba(128, 128, 128, 0.25); }
  }
  @media (prefers-reduced-motion: reduce) {
    .tab-chip, .tab-group, .sub-tab { transition: none; }
  }
  @media (max-width: 720px) {
    .topbar { height: 46px; padding-inline: 4px; gap: 2px; }
    .tab-chip { height: 34px; }
    .tab-chip .tab-x { width: 24px; height: 28px; }
    .orb-mark { height: 34px; padding-inline: 6px; }
    .orb-mark b { letter-spacing: -0.03em; transform: scale(0.84, 1.38); }
    .bar-btn, .bar-btn.plus { min-width: 34px; height: 34px; }
    .tab-chip:not(.on) .tab-x { display: none; }
  }
</style>
