<script>
  import { orb } from "../lib/store.svelte.js";
  import { isFileTabId, parseFileTabId } from "../lib/tiles.js";
  import { ago, fileIconName, named, word } from "../lib/utils.js";
  import Icon from "./Icon.svelte";

  let tabs = $derived(orb.state.tabs || []);
  let workspaces = $derived(orb.workspaces);
  let machines = $derived(
    (orb.home.machines || []).filter(m => !orb.isPeerHidden(m.id)),
  );
  let waiting = $derived(tabs.filter(t => t.ask).length);
  let running = $derived(tabs.filter(t => !t.ask && (t.busy || t.streaming)).length);
  let overviewLabel = $derived(
    `Overview · ${workspaces.length} tabs · ${running} running · ${waiting} need input`,
  );

  let search = $state("");
  let machineFilter = $state("");
  let listEl = $state(null);
  let dragInfo = $state(null);
  let dropTarget = $state(null);
  let resizing = $state(false);

  function leafMeta(tabId, wsIndex = -1) {
    const shortcut = wsIndex >= 0 && wsIndex < 9 ? `Alt+${wsIndex + 1}` : "";
    if (!tabId) {
      return {
        kind: "home",
        title: "New session",
        where: "",
        detail: "",
        peer: orb.state.self,
        hue: "var(--fg)",
        busy: false,
        ask: false,
        question: "",
        unread: 0,
        dirty: false,
        tab: null,
        tooltip: ["New session", shortcut].filter(Boolean).join(" · "),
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
        where: isShared ? "shared" : (m && !m.self ? m.name : ""),
        detail: "",
        peer: isShared ? "" : (parsed?.machine || ""),
        hue: isShared ? "var(--active)" : `var(--hue${m?.hue || 0})`,
        busy: false,
        ask: false,
        question: "",
        unread: 0,
        dirty: !!f?.dirty,
        tab: null,
        tooltip: [parsed?.path || parsed?.name, shortcut].filter(Boolean).join(" · "),
      };
    }
    const c = orb.getTab(tabId);
    const m = c ? orb.getMachine(c.peer) : null;
    const where = c && c.remote ? c.where : "";
    const status = c ? word(c) : "";
    const question = c?.ask?.title || c?.ask?.message || "";
    const detail = question || (c?.busy || c?.streaming ? (status || "working") : "");
    return {
      kind: "chat",
      title: c ? named(c.title) : "New session",
      where,
      detail,
      peer: c?.peer || orb.state.self,
      hue: `var(--hue${m?.hue || 0})`,
      busy: !!(c?.busy || c?.streaming),
      ask: !!c?.ask,
      question,
      unread: c?.unread || 0,
      dirty: false,
      tab: c,
      tooltip: [c?.title, where, status, shortcut].filter(Boolean).join(" · "),
    };
  }

  let wsEntries = $derived.by(() => {
    const q = search.trim().toLowerCase();
    const out = [];
    for (let i = 0; i < workspaces.length; i++) {
      const ws = workspaces[i];
      const wsActive = !orb.overview && !orb.mitosisMap && ws.id === orb.activeWorkspaceId;
      const panes = ws.leaves.map(leaf => ({
        leaf,
        meta: leafMeta(leaf.tab, i),
        active: wsActive && ws.activeTileId === leaf.id,
      }));
      const matchesMachine =
        !machineFilter || panes.some(p => p.meta.peer === machineFilter);
      const matchesQuery =
        !q ||
        panes.some(
          p =>
            p.meta.title.toLowerCase().includes(q) ||
            p.meta.where.toLowerCase().includes(q) ||
            p.meta.detail.toLowerCase().includes(q),
        );
      if (!matchesMachine || !matchesQuery) continue;
      out.push({ ws, index: i, wsActive, panes, split: ws.isSplit });
    }
    return out;
  });

  let recentEntries = $derived.by(() => {
    if (!orb.sidebarRecent) return [];
    const q = search.trim().toLowerCase();
    const openKeys = new Set(tabs.map(t => t.id));
    const rows = [];
    for (const e of orb.home.entries || []) {
      if (e.open || (e.tab && openKeys.has(e.tab)) || e.unstored) continue;
      if (orb.isPeerHidden(e.machine)) continue;
      if (machineFilter && e.machine !== machineFilter) continue;
      const title = named(e.title);
      const m = orb.getMachine(e.machine);
      const where = m && !m.self ? m.name : "";
      if (q && !title.toLowerCase().includes(q) && !where.toLowerCase().includes(q)) continue;
      rows.push({
        e,
        title,
        sub: [where, e.live ? "working" : ago(e.modified)].filter(Boolean).join(" · "),
      });
      if (rows.length >= 40) break;
    }
    return rows;
  });

  let filterMachine = $derived(
    machineFilter ? machines.find(m => m.id === machineFilter) || null : null,
  );

  $effect(() => {
    void orb.activeWorkspaceId;
    void orb.overview;
    void orb.sidebarCollapsed;
    if (!listEl) return;
    const active = listEl.querySelector('[aria-selected="true"]');
    active?.scrollIntoView({ block: "nearest", behavior: "smooth" });
  });

  function cycleMachineFilter() {
    if (machines.length < 2) {
      machineFilter = "";
      return;
    }
    const ids = ["", ...machines.map(m => m.id)];
    const cur = ids.indexOf(machineFilter);
    machineFilter = ids[(cur + 1) % ids.length];
  }

  function clearDrag() {
    dragInfo = null;
    dropTarget = null;
  }

  function onDragStart(e, wsId) {
    dragInfo = { wsId };
    if (e.dataTransfer) {
      e.dataTransfer.effectAllowed = "move";
      e.dataTransfer.setData("text/orb-ws", wsId);
    }
  }

  function onRowDragOver(e, targetWsId) {
    if (!dragInfo || dragInfo.wsId === targetWsId) return;
    e.preventDefault();
    const rect = e.currentTarget.getBoundingClientRect();
    const side = e.clientY < rect.top + rect.height / 2 ? "before" : "after";
    dropTarget = { wsId: targetWsId, side };
  }

  function onRowDrop(e, targetWsId) {
    if (!dragInfo || dragInfo.wsId === targetWsId) return;
    e.preventDefault();
    const fromIdx = workspaces.findIndex(w => w.id === dragInfo.wsId);
    let toIdx = workspaces.findIndex(w => w.id === targetWsId);
    if (fromIdx >= 0 && toIdx >= 0) {
      if (dropTarget?.side === "after") toIdx += 1;
      if (fromIdx < toIdx) toIdx -= 1;
      orb.reorderWorkspaces(fromIdx, toIdx);
    }
    clearDrag();
  }

  function startResize(e) {
    e.preventDefault();
    resizing = true;
    const startX = e.clientX;
    const startW = orb.sidebarWidth;
    const sign = orb.sidebarSide === "right" ? -1 : 1;
    function onMove(ev) {
      const next = Math.max(190, Math.min(360, Math.round(startW + (ev.clientX - startX) * sign)));
      orb.setSidebarWidth(next, false);
    }
    function onUp() {
      resizing = false;
      orb.setSidebarWidth(orb.sidebarWidth, true);
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
      window.removeEventListener("pointercancel", onUp);
    }
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
    window.addEventListener("pointercancel", onUp);
  }
</script>

<aside
  class="sidebar"
  class:collapsed={orb.sidebarCollapsed}
  class:right={orb.sidebarSide === "right"}
  class:resizing
  style:width={orb.sidebarCollapsed ? "42px" : `${orb.sidebarWidth}px`}
  aria-label="Conversations sidebar"
>
  {#if orb.sidebarCollapsed}
    <div class="rail">
      <button
        type="button"
        class="orb-mark compact"
        class:on={!orb.shown && !orb.overview && !orb.mitosisMap}
        onclick={() => orb.focus("")}
        title="Home"
        aria-label="Home"
      >
        <b>ORB</b>
      </button>
      <button
        type="button"
        class="rail-btn"
        onclick={() => orb.toggleSidebarCollapse()}
        title="Expand sidebar (⌘B)"
        aria-label="Expand sidebar"
      >{orb.sidebarSide === "right" ? "‹" : "›"}</button>
      <button
        type="button"
        class="rail-btn"
        onclick={() => (orb.launcherMode = "new")}
        title="New tab (⌘T)"
        aria-label="New tab"
      >+</button>

      <div class="rail-tabs scroll" bind:this={listEl} role="tablist" aria-orientation="vertical">
        {#each workspaces as ws, i (ws.id)}
          {@const wsActive = !orb.overview && !orb.mitosisMap && ws.id === orb.activeWorkspaceId}
          {@const first = leafMeta(ws.leaves[0]?.tab, i)}
          {@const anyAsk = ws.leaves.some(l => leafMeta(l.tab, i).ask)}
          {@const anyBusy = ws.leaves.some(l => leafMeta(l.tab, i).busy)}
          <button
            type="button"
            role="tab"
            aria-selected={wsActive}
            class="rail-slot"
            class:on={wsActive}
            class:live={anyBusy && !wsActive && !anyAsk}
            class:ask={anyAsk && !wsActive}
            style:--tab-hue={first.hue}
            title={first.tooltip}
            onclick={() => orb.focusWorkspacePane(ws.id, ws.activeTileId)}
          >{String(i + 1).padStart(2, "0")}</button>
        {/each}
      </div>

      <div class="rail-foot">
        {#if workspaces.length > 0}
          <button
            type="button"
            class="rail-btn"
            class:on={orb.overview}
            onclick={() => orb.toggleOverview()}
            title={overviewLabel}
            aria-label={overviewLabel}
          >
            <span class="matrix" aria-hidden="true">
              {#each Array(9) as _, idx}
                {@const cell = tabs[idx]}
                <i class:waiting={!!cell?.ask} class:running={!!cell && !cell.ask && (cell.busy || cell.streaming)} class:idle={!!cell && !cell.ask && !cell.busy && !cell.streaming}></i>
              {/each}
            </span>
          </button>
        {/if}
        <button
          type="button"
          class="rail-btn"
          onclick={() => orb.openSettings("general", orb.defaultPeer())}
          title="Settings (⌘,)"
          aria-label="Settings"
        >
          <Icon name="menu" size={14} />
        </button>
      </div>
    </div>
  {:else}
    <div class="sb-head">
      <button
        type="button"
        class="orb-head-btn"
        class:home-on={!orb.shown && !orb.overview && !orb.mitosisMap}
        onclick={() => orb.focus("")}
        title="Home"
        aria-label="Home"
      >
        <span class="orb-word"><b>ORB</b></span>
      </button>
      <div class="sb-tools">
        <button
          type="button"
          class="sb-ico"
          onclick={() => (orb.launcherMode = "new")}
          title="New tab (⌘T)"
          aria-label="New tab"
        >+</button>
        {#if workspaces.length > 0}
          <button
            type="button"
            class="sb-ico"
            class:on={orb.overview}
            onclick={() => orb.toggleOverview()}
            title={overviewLabel}
            aria-label={overviewLabel}
          >
            <span class="matrix" aria-hidden="true">
              {#each Array(9) as _, idx}
                {@const cell = tabs[idx]}
                <i class:waiting={!!cell?.ask} class:running={!!cell && !cell.ask && (cell.busy || cell.streaming)} class:idle={!!cell && !cell.ask && !cell.busy && !cell.streaming}></i>
              {/each}
            </span>
          </button>
        {/if}
        <button
          type="button"
          class="sb-ico"
          onclick={() => orb.toggleSidebarCollapse()}
          title="Collapse sidebar (⌘B)"
          aria-label="Collapse sidebar"
        >{orb.sidebarSide === "right" ? "›" : "‹"}</button>
        <button
          type="button"
          class="sb-ico"
          onclick={() => orb.openSettings("general", orb.defaultPeer())}
          title="Settings (⌘,)"
          aria-label="Settings"
        >
          <Icon name="menu" size={14} />
        </button>
      </div>
    </div>

    <div class="sb-scroll scroll" bind:this={listEl} role="tablist" aria-orientation="vertical">
      {#each wsEntries as entry (entry.ws.id)}
        {@const ws = entry.ws}
        {@const dropBefore = dropTarget?.wsId === ws.id && dropTarget?.side === "before"}
        {@const dropAfter = dropTarget?.wsId === ws.id && dropTarget?.side === "after"}
        {#if !entry.split}
          {@const p = entry.panes[0]}
          {@const meta = p.meta}
          <div
            class="sb-row"
            class:on={entry.wsActive}
            class:live={meta.busy && !entry.wsActive && !meta.ask}
            class:ask={meta.ask && !entry.wsActive}
            class:drop-before={dropBefore}
            class:drop-after={dropAfter}
            style:--tab-hue={meta.hue}
            role="tab"
            tabindex="0"
            aria-selected={entry.wsActive}
            title={meta.tooltip}
            draggable="true"
            onclick={e => {
              if (e.altKey && p.leaf?.tab) orb.splitActiveTile(e.shiftKey ? "bottom" : "right", p.leaf.tab);
              else orb.focusWorkspacePane(ws.id, p.leaf?.id);
            }}
            onkeydown={e => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); orb.focusWorkspacePane(ws.id, p.leaf?.id); } }}
            onauxclick={e => { if (e.button === 1) orb.closeWorkspacePane(ws.id, p.leaf?.id); }}
            oncontextmenu={e => { if (meta.tab) { e.preventDefault(); orb.openTabMenu(meta.tab); } }}
            ondragstart={e => onDragStart(e, ws.id)}
            ondragend={clearDrag}
            ondragover={e => onRowDragOver(e, ws.id)}
            ondrop={e => onRowDrop(e, ws.id)}
          >
            <span class="sb-gut" aria-hidden="true">{entry.wsActive ? "→" : meta.ask ? "!" : ""}</span>
            <div class="sb-row-main">
              <div class="sb-row-title-line">
                {#if meta.kind === "file"}
                  <Icon name={meta.icon} size={12} class="sb-ico-inline" />
                {/if}
                <span class="sb-row-title">{meta.title}</span>
                {#if meta.dirty}<span class="sb-dirty">•</span>{/if}
              </div>
              {#if meta.where || meta.detail}
                <span class="sb-row-sub">
                  {#if meta.where}<span class="sb-where" style:color={!meta.ask ? meta.hue : undefined}>{meta.where}</span>{/if}{#if meta.where && meta.detail} · {/if}{#if meta.detail}<span class:sb-live-word={meta.busy && !meta.ask}>{meta.detail}</span>{/if}
                </span>
              {/if}
            </div>
            {#if meta.unread > 0 && !entry.wsActive && !meta.ask}
              <span class="sb-unread">{meta.unread > 99 ? "99+" : meta.unread}</span>
            {/if}
            <button
              type="button"
              class="sb-close"
              aria-label="Close {meta.title}"
              onclick={e => { e.stopPropagation(); orb.closeWorkspacePane(ws.id, p.leaf?.id); }}
            >×</button>
          </div>
        {:else}
          <div
            class="sb-split"
            class:on={entry.wsActive}
            class:drop-before={dropBefore}
            class:drop-after={dropAfter}
            role="group"
            aria-label="Split workspace"
            draggable="true"
            ondragstart={e => onDragStart(e, ws.id)}
            ondragend={clearDrag}
            ondragover={e => onRowDragOver(e, ws.id)}
            ondrop={e => onRowDrop(e, ws.id)}
          >
            {#each entry.panes as p (p.leaf.id)}
              {@const meta = p.meta}
              <div
                class="sb-sub"
                class:active={p.active}
                class:live={meta.busy && !p.active && !meta.ask}
                class:ask={meta.ask && !p.active}
                style:--tab-hue={meta.hue}
                role="tab"
                tabindex="0"
                aria-selected={p.active}
                title={meta.tooltip}
                onclick={() => orb.focusWorkspacePane(ws.id, p.leaf.id)}
                onkeydown={e => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); orb.focusWorkspacePane(ws.id, p.leaf.id); } }}
                onauxclick={e => { if (e.button === 1) orb.closeWorkspacePane(ws.id, p.leaf.id); }}
                oncontextmenu={e => { if (meta.tab) { e.preventDefault(); orb.openTabMenu(meta.tab); } }}
              >
                <span class="sb-gut" aria-hidden="true">{p.active ? "→" : meta.ask ? "!" : "·"}</span>
                <span class="sb-row-title">{meta.title}</span>
                <button
                  type="button"
                  class="sb-close"
                  aria-label="Close {meta.title}"
                  onclick={e => { e.stopPropagation(); orb.closeWorkspacePane(ws.id, p.leaf.id); }}
                >×</button>
              </div>
            {/each}
            {#if entry.wsActive}
              <button
                type="button"
                class="sb-unsplit"
                onclick={() => orb.unsplitWorkspace(ws.id)}
                title="Separate split"
              >unsplit</button>
            {/if}
          </div>
        {/if}
      {/each}

      {#if recentEntries.length > 0}
        <div class="sb-recent-list">
          {#each recentEntries as r (r.e.key)}
            <button
              type="button"
              class="sb-recent"
              onclick={ev => {
                const split = ev.altKey ? (ev.shiftKey ? "bottom" : "right") : "";
                orb.openEntry(r.e.key, split);
              }}
              oncontextmenu={ev => { ev.preventDefault(); orb.openThreadMenu(r.e); }}
              title={`${r.title} · ${r.sub}`}
            >
              <span class="sb-row-title">{r.title}</span>
              <span class="sb-row-sub">{r.sub}</span>
            </button>
          {/each}
        </div>
      {/if}
    </div>

    <div class="sb-foot">
      <input
        type="search"
        class="sb-search"
        bind:value={search}
        placeholder="Filter…"
        aria-label="Filter sidebar"
        spellcheck="false"
        onkeydown={e => {
          if (e.key === "Escape") {
            search = "";
            e.currentTarget.blur();
          }
        }}
      />
      {#if machines.length > 1}
        <button
          type="button"
          class="sb-peer"
          style:color={filterMachine ? `var(--hue${filterMachine.hue || 0})` : undefined}
          onclick={cycleMachineFilter}
          title="Filter by device"
        >
          {filterMachine ? (filterMachine.self ? "tab" : filterMachine.name) : "all"}
        </button>
      {/if}
    </div>
  {/if}

  {#if !orb.sidebarCollapsed}
    <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
    <div
      class="sb-resize"
      role="separator"
      aria-orientation="vertical"
      aria-label="Resize sidebar"
      onpointerdown={startResize}
    ></div>
  {/if}
</aside>

<style>
  /* One continuous canvas — zero background slab, zero divider lines */
  .sidebar {
    position: relative;
    display: flex;
    flex-direction: column;
    flex-shrink: 0;
    height: 100%;
    background: transparent;
    border-right: 1px solid var(--rule-soft);
    user-select: none;
    transition: width 165ms cubic-bezier(0.22, 1, 0.36, 1);
    z-index: 6;
  }
  .sidebar.right {
    border-right: 0;
    border-left: 1px solid var(--rule-soft);
  }
  .sidebar.resizing { transition: none; }
  .sb-resize {
    position: absolute;
    top: 0;
    bottom: 0;
    right: -3px;
    width: 6px;
    cursor: col-resize;
    z-index: 8;
  }
  .sidebar.right .sb-resize { right: auto; left: -3px; }
  .sb-resize:hover { background: color-mix(in srgb, var(--fg) 8%, transparent); }

  .sb-head {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 14px 10px 10px 16px;
    flex-shrink: 0;
  }
  .orb-head-btn {
    display: flex;
    align-items: center;
    height: 30px;
    flex: 1;
    min-width: 0;
    padding: 0;
    border: 0;
    background: none;
    color: var(--mute);
    text-align: left;
    cursor: pointer;
  }
  .orb-head-btn.home-on, .orb-head-btn:hover { color: var(--fg); }
  .orb-word b {
    display: inline-block;
    font-size: 20px;
    font-weight: 700;
    line-height: 1;
    letter-spacing: -0.02em;
    transform: scale(0.88, 1.48);
    transform-origin: left center;
    color: inherit;
  }
  .sb-tools {
    display: flex;
    align-items: center;
    gap: 1px;
    flex-shrink: 0;
  }
  .sb-ico, .rail-btn {
    display: grid;
    place-items: center;
    width: 26px;
    height: 26px;
    padding: 0;
    border: 0;
    background: transparent;
    color: var(--meta);
    font: inherit;
    font-size: 15px;
    cursor: pointer;
    transition: color var(--t-fast) var(--ease);
  }
  .sb-ico:hover, .rail-btn:hover, .sb-ico.on, .rail-btn.on { color: var(--fg); }

  .sb-scroll {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 4px 10px 12px 10px;
    display: flex;
    flex-direction: column;
    gap: 3px;
  }

  /* Pure typographic pointer + micro-slide — zero boxes, zero backgrounds */
  .sb-row {
    position: relative;
    display: flex;
    align-items: flex-start;
    gap: 6px;
    padding: 5px 4px;
    color: var(--meta);
    cursor: pointer;
    transition: padding-left 165ms cubic-bezier(0.22, 1, 0.36, 1), color 140ms var(--ease);
  }
  .sb-row:hover { color: var(--fg); }
  .sb-row.on { padding-left: 8px; color: var(--fg); }
  .sb-row.live { color: var(--fg); }
  .sb-row.ask { color: var(--rupture); }

  .sb-gut {
    width: 12px;
    flex-shrink: 0;
    font-size: 13px;
    font-weight: 700;
    line-height: 1.3;
    text-align: center;
  }
  .sb-row.drop-before::before, .sb-split.drop-before::before {
    content: ""; position: absolute; left: 16px; right: 4px; top: -2px; height: 2px; background: var(--rupture);
  }
  .sb-row.drop-after::after, .sb-split.drop-after::after {
    content: ""; position: absolute; left: 16px; right: 4px; bottom: -2px; height: 2px; background: var(--rupture);
  }

  .sb-row-main { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 1px; }
  .sb-row-title-line { display: flex; align-items: center; gap: 4px; min-width: 0; }
  .sb-row-title {
    font-size: 13px;
    font-weight: 500;
    letter-spacing: -0.02em;
    line-height: 1.3;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .sb-row.live .sb-row-title { font-weight: 600; }
  .sb-row.on .sb-row-title {
    font-size: 14px;
    font-weight: 700;
    letter-spacing: -0.035em;
  }
  .sb-row.ask .sb-row-title { font-weight: 700; letter-spacing: -0.025em; }
  .sb-row-sub {
    font-size: 10.5px;
    font-weight: 400;
    letter-spacing: 0.03em;
    line-height: 1.25;
    color: var(--meta);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .sb-row.on .sb-row-sub { color: var(--mute); }
  .sb-row.ask .sb-row-sub { color: var(--rupture); opacity: 0.9; }
  .sb-where { font-weight: 500; }
  .sb-live-word { font-weight: 700; color: var(--tab-hue, var(--fg)); letter-spacing: 0.04em; }
  .sb-dirty { color: var(--rupture); font-weight: 700; }
  .sb-unread {
    font-size: 12px;
    font-weight: 700;
    letter-spacing: -0.04em;
    font-variant-numeric: tabular-nums;
    color: var(--fg);
    padding-top: 1px;
    flex-shrink: 0;
  }
  .sb-close {
    display: grid;
    place-items: center;
    width: 18px;
    height: 18px;
    border: 0;
    background: none;
    color: var(--meta);
    font-size: 13px;
    cursor: pointer;
    opacity: 0;
    flex-shrink: 0;
  }
  .sb-row.on .sb-close, .sb-sub.active .sb-close { opacity: 0.65; }
  .sb-row:hover .sb-close, .sb-sub:hover .sb-close { opacity: 1; color: var(--fg); }

  /* Split group — indented gently, zero heavy box */
  .sb-split {
    position: relative;
    display: flex;
    flex-direction: column;
    gap: 1px;
    padding: 3px 0 3px 6px;
  }
  .sb-sub {
    display: flex;
    align-items: center;
    gap: 5px;
    padding: 3px 4px;
    color: var(--meta);
    cursor: pointer;
    transition: padding-left 165ms cubic-bezier(0.22, 1, 0.36, 1), color 140ms var(--ease);
  }
  .sb-sub:hover { color: var(--fg); }
  .sb-sub.active { padding-left: 8px; color: var(--fg); }
  .sb-sub.active .sb-row-title { font-weight: 700; letter-spacing: -0.03em; }
  .sb-sub.ask { color: var(--rupture); }
  .sb-unsplit {
    align-self: flex-start;
    margin-left: 20px;
    border: 0;
    background: transparent;
    color: var(--meta);
    font: inherit;
    font-size: 10.5px;
    padding: 2px 0;
    cursor: pointer;
  }
  .sb-unsplit:hover { color: var(--fg); }

  /* Recent threads separated purely by generous vertical whitespace */
  .sb-recent-list {
    display: flex;
    flex-direction: column;
    gap: 2px;
    margin-top: 20px;
    padding-left: 18px;
  }
  .sb-recent {
    display: flex;
    flex-direction: column;
    gap: 1px;
    padding: 4px 4px;
    border: 0;
    background: transparent;
    color: var(--meta);
    opacity: 0.72;
    text-align: left;
    font: inherit;
    cursor: pointer;
    transition: opacity 140ms var(--ease), color 140ms var(--ease);
  }
  .sb-recent .sb-row-title { font-size: 12px; font-weight: 500; letter-spacing: -0.015em; }
  .sb-recent:hover { opacity: 1; color: var(--fg); }

  /* Bottom filter — quiet inline text input, zero box */
  .sb-foot {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 8px 12px 12px 24px;
    flex-shrink: 0;
  }
  .sb-search {
    flex: 1;
    min-width: 0;
    height: 24px;
    padding: 0 2px;
    border: 0;
    border-bottom: 1px solid transparent;
    background: transparent;
    color: var(--fg);
    font: inherit;
    font-size: 12px;
  }
  .sb-search::placeholder { color: var(--meta); opacity: 0.7; }
  .sb-search:focus-visible { outline: none; border-bottom-color: var(--fg); }
  .sb-peer {
    max-width: 78px;
    height: 24px;
    padding: 0 4px;
    border: 0;
    background: transparent;
    color: var(--meta);
    font: inherit;
    font-size: 11px;
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    cursor: pointer;
    flex-shrink: 0;
  }
  .sb-peer:hover { color: var(--fg); }

  /* Collapsed rail — pure typographic indices floating on same ground */
  .rail {
    display: flex;
    flex-direction: column;
    align-items: center;
    height: 100%;
    padding: 12px 4px;
    gap: 4px;
  }
  .orb-mark.compact {
    display: grid;
    place-items: center;
    width: 34px;
    height: 26px;
    padding: 0;
    border: 0;
    background: transparent;
    cursor: pointer;
    color: var(--meta);
  }
  .orb-mark.compact.on, .orb-mark.compact:hover { color: var(--fg); }
  .orb-mark.compact b {
    display: inline-block;
    font-size: 13px;
    font-weight: 700;
    line-height: 1;
    transform: scale(0.84, 1.38);
    color: inherit;
  }
  .rail-tabs {
    flex: 1;
    min-height: 0;
    width: 100%;
    overflow-y: auto;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 4px;
    padding: 6px 0;
  }
  .rail-slot {
    width: 30px;
    height: 24px;
    padding: 0;
    border: 0;
    background: transparent;
    color: var(--meta);
    opacity: 0.55;
    font: inherit;
    font-size: 12px;
    font-weight: 600;
    letter-spacing: -0.04em;
    font-variant-numeric: tabular-nums;
    cursor: pointer;
    flex-shrink: 0;
    transition: opacity 140ms var(--ease), color 140ms var(--ease), transform 140ms var(--ease);
  }
  .rail-slot:hover { opacity: 1; color: var(--fg); }
  .rail-slot.live { opacity: 1; color: var(--tab-hue, var(--fg)); font-weight: 700; }
  .rail-slot.on { opacity: 1; color: var(--fg); font-size: 13.5px; font-weight: 700; }
  .rail-slot.ask { opacity: 1; color: var(--rupture); font-weight: 700; }
  .rail-foot {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 4px;
    padding-top: 6px;
  }

  .matrix { display: grid; grid-template-columns: repeat(3, 4px); gap: 2px; }
  .matrix i { height: 4px; background: var(--rule); }
  .matrix .idle { background: var(--meta); }
  .matrix .running { background: var(--active); }
  .matrix .waiting { background: var(--amber); }

  @media (prefers-reduced-motion: reduce) {
    .sidebar, .sb-row, .sb-sub, .rail-slot { transition: none; }
  }
</style>
