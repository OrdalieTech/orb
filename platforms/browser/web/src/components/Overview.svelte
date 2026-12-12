<script>
  import AgentSignal from './AgentSignal.svelte';
  import { orb } from "../lib/store.svelte.js";
  import { formatTokens, named, tailPreview } from "../lib/utils.js";

  let serverTabs = $derived(orb.state.tabs || []);
  let dragId = $state("");
  let overId = $state("");

  // Touch long-press drag state for effortless mobile reordering.
  let touchDragId = $state("");
  let touchStartIdx = -1;
  let touchCurIdx = -1;
  let touchOrigin = { x: 0, y: 0 };
  let touchOffset = $state({ x: 0, y: 0 });
  let touchTimer = null;
  let touchOrdered = $state(null);
  let suppressClick = false;

  let tabs = $derived.by(() => {
    if (!touchOrdered) return serverTabs;
    const byId = new Map(serverTabs.map(t => [t.id, t]));
    return touchOrdered.map(id => byId.get(id)).filter(Boolean);
  });

  const status = t => t.ask ? 'input' : t.busy || t.streaming ? 'running' : 'idle';
  let filter = $state('all');
  let waiting = $derived(tabs.filter(t => status(t) === 'input').length);
  let running = $derived(tabs.filter(t => status(t) === 'running').length);
  let counts = $derived({ all: tabs.length, running, input: waiting });
  let dense = $derived(counts[filter] >= 5);
  let spacious = $derived(counts[filter] <= 2);
  $effect(() => { if (!counts[filter]) filter = 'all'; });

  function onDragStart(e, t) {
    dragId = t.id;
    e.dataTransfer.effectAllowed = "move";
    e.dataTransfer.setData("text/orb-tab", t.id);
    e.dataTransfer.setData("text/plain", named(t.title));
  }

  function onDragOver(e, t) {
    if (!dragId || dragId === t.id) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = "move";
    overId = t.id;
  }

  function onDragLeave(t) {
    if (overId === t.id) overId = "";
  }

  function onDrop(e, targetIdx) {
    e.preventDefault();
    const id = dragId || e.dataTransfer.getData("text/orb-tab");
    dragId = "";
    overId = "";
    if (!id) return;
    orb.moveTab(id, targetIdx);
  }

  function onDragEnd() {
    dragId = "";
    overId = "";
  }

  function cancelTouchHold() {
    if (touchTimer) {
      clearTimeout(touchTimer);
      touchTimer = null;
    }
  }

  function onTouchDown(e, t, idx) {
    if (e.pointerType !== "touch" || e.target.closest(".ov-x")) return;
    cancelTouchHold();
    const x0 = e.clientX;
    const y0 = e.clientY;
    touchOrigin = { x: x0, y: y0 };
    touchTimer = setTimeout(() => {
      touchTimer = null;
      touchDragId = t.id;
      touchStartIdx = idx;
      touchCurIdx = idx;
      touchOffset = { x: 0, y: 0 };
      touchOrdered = serverTabs.map(x => x.id);
      suppressClick = true;
      navigator.vibrate?.(12);
    }, 240);
  }

  function onTouchMove(e) {
    if (e.pointerType !== "touch") return;
    if (!touchDragId) {
      if (touchTimer && (Math.abs(e.clientX - touchOrigin.x) > 10 || Math.abs(e.clientY - touchOrigin.y) > 10)) {
        cancelTouchHold();
      }
      return;
    }
    e.preventDefault();
    touchOffset = { x: e.clientX - touchOrigin.x, y: e.clientY - touchOrigin.y };
    const els = document.elementsFromPoint(e.clientX, e.clientY);
    const card = els.find(el => el.classList?.contains("ov-card") && el.dataset.tabId && el.dataset.tabId !== touchDragId);
    if (!card || !touchOrdered) return;
    const targetIdx = touchOrdered.indexOf(card.dataset.tabId);
    if (targetIdx >= 0 && targetIdx !== touchCurIdx) {
      const next = touchOrdered.slice();
      const [moved] = next.splice(touchCurIdx, 1);
      next.splice(targetIdx, 0, moved);
      touchOrdered = next;
      touchCurIdx = targetIdx;
      touchOrigin = { x: e.clientX, y: e.clientY };
      touchOffset = { x: 0, y: 0 };
      navigator.vibrate?.(6);
    }
  }

  function onTouchEnd(e) {
    if (e.pointerType !== "touch") return;
    cancelTouchHold();
    if (!touchDragId) return;
    const id = touchDragId;
    const from = touchStartIdx;
    const to = touchCurIdx;
    touchDragId = "";
    touchStartIdx = -1;
    touchCurIdx = -1;
    touchOffset = { x: 0, y: 0 };
    touchOrdered = null;
    if (from >= 0 && to >= 0 && from !== to) {
      orb.moveTab(id, to);
    }
    setTimeout(() => { suppressClick = false; }, 60);
  }
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  class="overview scroll"
  class:reordering={!!touchDragId}
  onpointermove={onTouchMove}
  onpointerup={onTouchEnd}
  onpointercancel={onTouchEnd}
>
  {#if tabs.length > 1}
    <div class="channels" role="group" aria-label="Filter conversations">
      {#each [['all', 'All'], ['running', 'Running'], ['input', 'Needs you']] as [key, name]}
        <button type="button" aria-pressed={filter === key} disabled={!counts[key]} onclick={() => filter = key}>
          {name} <b class:attention={key === 'input' && waiting > 0}>{counts[key]}</b>
        </button>
      {/each}
    </div>
  {/if}
  <div class="ov-grid" class:dense class:spacious>
    {#each tabs as t, i (t.id)}
      {#if filter === 'all' || filter === status(t)}
      {@const m = orb.getMachine(t.peer)}
      {@const hue = m?.hue || 0}
      {@const rows = orb.rowsByTab[t.id] || []}
      {@const tail = t.ask?.title || t.ask?.message || tailPreview(rows, 8)}
      {@const tok = formatTokens(t.tokens)}
      {@const pct = t.context > 0 ? Math.min(100, Math.round(t.context * 100)) : 0}
      {@const metrics = [tok, t.context > 0 ? `${pct}%` : ""].filter(Boolean).join(" · ")}
      {@const lifted = touchDragId === t.id}
      <div
        class="ov-card"
        class:asks={!!t.ask}
        class:busy={status(t) === 'running'}
        class:asleep={t.asleep}
        class:dragging={dragId === t.id || lifted}
        class:drop-over={overId === t.id}
        data-tab-id={t.id}
        draggable="true"
        style={lifted ? `transform: translate3d(${touchOffset.x}px, ${touchOffset.y}px, 0) scale(1.03); z-index: 10;` : undefined}
        role="group"
        ondragstart={e => onDragStart(e, t)}
        ondragover={e => onDragOver(e, t)}
        ondragleave={() => onDragLeave(t)}
        ondrop={e => onDrop(e, i)}
        ondragend={onDragEnd}
        onpointerdown={e => onTouchDown(e, t, i)}
      >
        <button
          type="button"
          class="ov-open"
          aria-label={`${named(t.title)}, ${status(t) === 'input' ? 'needs input' : status(t)}`}
          aria-keyshortcuts="Shift+ArrowUp Shift+ArrowDown"
          onclick={() => { if (!suppressClick) orb.focus(t.id); }}
          oncontextmenu={e => { e.preventDefault(); orb.openTabMenu(t); }}
          onkeydown={e => {
            if (!e.shiftKey || e.ctrlKey || e.altKey || e.metaKey || !["ArrowUp", "ArrowDown"].includes(e.key)) return;
            e.preventDefault();
            const button = e.currentTarget;
            const index = tabs.findIndex(x => x.id === t.id);
            const step = e.key === 'ArrowUp' ? -1 : 1;
            let dest = index + step;
            while (tabs[dest] && filter !== 'all' && status(tabs[dest]) !== filter) dest += step;
            if (tabs[dest]) orb.moveTab(t.id, dest);
            queueMicrotask(() => button.focus());
          }}
        ></button>
        <div class="ov-top">
          <AgentSignal state={status(t)} />
          <span class="ov-name">{named(t.title)}</span>
          {#if t.unread > 0}
            <span class="ov-unread">{t.unread}</span>
          {/if}
          <button
            type="button"
            class="ov-x"
            aria-label={`Close ${named(t.title)}`}
            onclick={e => { e.stopPropagation(); orb.closeTab(t); }}
          >×</button>
        </div>

        <div class="ov-tail">
          <pre>{tail || (t.asleep ? "asleep · a message wakes it" : t.loaded ? "ready" : "loading…")}</pre>
        </div>

          <div class="ov-foot">
            <i class="led" style="--hue: var(--hue{hue})"></i>
            <span class="machine">{m?.name || t.where}</span>
            {#if metrics || t.context > 0}
              <span class="ov-metrics">
                {#if metrics}
                  <span class:alarm={t.context > 0.8} title={metrics}>{pct ? `${pct}%` : tok}</span>
                {/if}
                {#if t.context > 0}
                  <span class="ov-bar" aria-hidden="true">
                    <i class:alarm={t.context > 0.8} style="width:{Math.round(pct / 10) * 10}%"></i>
                  </span>
                {/if}
              </span>
            {/if}
          </div>
      </div>
      {/if}
    {/each}
  </div>
</div>

<style>
  .overview {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 10px var(--margin) 16px;
    animation: view-in var(--t-med) var(--ease);
  }
  .overview.reordering {
    touch-action: none;
    user-select: none;
  }
  .channels {
    display: flex;
    gap: 4px;
    max-width: 1180px;
    margin: 0 auto 12px;
  }
  .channels button {
    padding: 8px clamp(6px, 2vw, 14px);
    font-size: 12px;
    font-weight: 600;
    background: transparent;
    border: 0;
    border-radius: 3px;
    color: var(--mute);
    cursor: pointer;
  }
  .channels button[aria-pressed=true] { background: var(--violet); color: var(--bg); }
  .channels button:nth-child(2):enabled[aria-pressed=false] b { color: var(--active); }
  .channels button[aria-pressed=false] .attention { color: var(--amber); }
  .channels button:disabled { opacity: .55; cursor: default; }
  .ov-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
    gap: 8px;
    max-width: 1180px;
    margin: 0 auto;
  }
  .ov-grid.spacious {
    grid-template-columns: repeat(auto-fill, minmax(320px, 1fr));
  }
  .ov-grid.dense {
    grid-template-columns: repeat(auto-fill, minmax(232px, 1fr));
    gap: 7px;
  }
  .ov-card {
    position: relative;
    display: flex;
    flex-direction: column;
    height: 196px;
    padding: 8px 10px 7px;
    border-radius: 3px;
    background: var(--raised);
    overflow: hidden;
    cursor: pointer;
    content-visibility: auto;
    contain-intrinsic-size: 260px 180px;
    transition: background-color var(--t-fast) var(--ease), opacity var(--t-fast) var(--ease);
  }
  .ov-card.asks { background: color-mix(in srgb, var(--amber) 11%, var(--raised)); }
  .ov-card.asks pre { color: var(--amber); font-weight: 600; }
  .ov-card.dragging {
    opacity: 0.72;
  }
  .ov-card.drop-over {
    background: var(--hover);
  }
  .ov-grid.dense .ov-card {
    height: 168px;
  }
  .ov-card.asleep {
    opacity: 0.58;
  }
  @media (hover: hover) {
    .ov-card:hover {
      background: var(--hover);
    }
    .ov-card:hover .ov-x {
      opacity: 1;
    }
  }
  .ov-top {
    display: flex;
    align-items: center;
    gap: 7px;
    min-width: 0;
    flex-shrink: 0;
  }
  .ov-name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    -webkit-box-orient: vertical;
    font-size: 14px;
    font-weight: 600;
    line-height: 1.2;
    color: var(--fg);
  }
  .ov-unread {
    font-size: 11px;
    font-weight: 600;
    color: var(--fg);
    font-variant-numeric: tabular-nums;
  }
  .ov-open {
    position: absolute;
    inset: 0;
    z-index: 1;
    border: 0;
    background: none;
    cursor: pointer;
  }
  .ov-open:focus-visible { outline-offset: -3px; }
  .ov-x {
    position: relative;
    z-index: 2;
    width: 18px;
    height: 18px;
    border: 0;
    border-radius: 4px;
    background: transparent;
    color: var(--meta);
    font: inherit;
    font-size: 14px;
    line-height: 1;
    cursor: pointer;
    opacity: 0;
    display: grid;
    place-items: center;
    padding: 0;
    transition: opacity var(--t-fast) var(--ease), background-color var(--t-fast) var(--ease);
  }
  .ov-card:focus-within .ov-x {
    opacity: 1;
  }
  .ov-x:hover {
    background: var(--recessed);
    color: var(--fg);
  }
  .ov-tail {
    position: relative;
    flex: 1;
    min-height: 0;
    overflow: hidden;
    display: flex;
    flex-direction: column;
    justify-content: flex-end;
    margin: 5px 0;
    mask-image: linear-gradient(to bottom, transparent 0%, #000 18%);
  }
  .ov-tail pre {
    margin: 0;
    flex: none;
    font-family: var(--font-mono);
    font-size: 11px;
    line-height: 1.42;
    color: var(--mute);
    white-space: pre-wrap;
    word-break: break-word;
  }
  .ov-foot {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 10.5px;
    color: var(--meta);
    font-variant-numeric: tabular-nums;
    flex-shrink: 0;
  }
  .machine { min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .ov-metrics {
    margin-left: auto;
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
  .ov-metrics .alarm {
    color: var(--rupture);
  }
  .ov-bar {
    width: 40px;
    height: 8px;
    background: var(--rule);
    mask-image: repeating-linear-gradient(90deg, black 0 3px, transparent 3px 4px);
    overflow: hidden;
    display: inline-block;
  }
  .ov-bar i {
    display: block;
    height: 100%;
    background: var(--mute);
  }
  .ov-bar i.alarm {
    background: var(--rupture);
  }
  @media (max-width: 640px) {
    .overview { padding: 8px 10px 14px; }
    .ov-grid, .ov-grid.spacious, .ov-grid.dense {
      grid-template-columns: repeat(2, minmax(0, 1fr));
      gap: 7px;
    }
    .ov-card, .ov-grid.dense .ov-card { height: 184px; }
    .ov-foot, .ov-metrics { gap: 4px; }
    .ov-top { flex-wrap: wrap; gap: 2px 6px; }
    .ov-top :global(.signal) { margin-right: auto; }
    .ov-name { font-size: 13px; flex: none; order: 1; width: 100%; }
    .ov-card { padding: 10px 8px; }
    .ov-x { width: 36px; height: 36px; margin: -7px -8px -7px 0; opacity: 0.85; }
  }
</style>
