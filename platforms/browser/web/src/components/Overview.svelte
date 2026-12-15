<script>
  import AgentSignal from "./AgentSignal.svelte";
  import { orb } from "../lib/store.svelte.js";
  import { overviewFolder, overviewTurn, shortModel } from "../lib/overview.js";
  import { formatTokens, named } from "../lib/utils.js";

  let serverTabs = $derived(orb.state.tabs || []);
  let dragId = $state("");
  let overId = $state("");

  // Touch long-press drag state for mobile reordering.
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

  let cards = $derived(
    tabs.map((t, index) => {
      const rows = orb.rowsByTab[t.id] || [];
      const info = overviewTurn(t, rows);
      const m = orb.getMachine(t.peer);
      return { t, index, info, m, hue: m?.hue || 0 };
    }),
  );

  let filter = $state("all");
  let waiting = $derived(cards.filter(c => c.info.status === "input").length);
  let running = $derived(cards.filter(c => c.info.status === "running").length);
  let done = $derived(cards.filter(c => c.info.status === "done").length);
  let counts = $derived({ all: cards.length, running, input: waiting, done });
  let dense = $derived(counts[filter] >= 5);
  let spacious = $derived(counts[filter] <= 2);
  $effect(() => { if (!counts[filter]) filter = "all"; });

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
  {#if cards.length > 1}
    <div class="channels" role="group" aria-label="Filter conversations">
      {#each [["all", "All"], ["running", "Running"], ["input", "Needs you"], ["done", "Done"]] as [key, name]}
        <button type="button" aria-pressed={filter === key} disabled={!counts[key]} onclick={() => filter = key}>
          {name} <b class:attention={key === "input" && waiting > 0} class:done-count={key === "done" && done > 0}>{counts[key]}</b>
        </button>
      {/each}
    </div>
  {/if}
  <div class="ov-grid" class:dense class:spacious>
    {#each cards as { t, index: i, info, m, hue } (t.id)}
      {#if filter === "all" || filter === info.status}
      {@const tok = formatTokens(t.tokens)}
      {@const pct = t.context > 0 ? Math.min(100, Math.round(t.context * 100)) : 0}
      {@const cost = t.cost >= 0.01 ? `$${t.cost.toFixed(2)}` : ""}
      {@const metrics = [cost, tok, t.context > 0 ? `${pct}%` : ""].filter(Boolean).join(" · ")}
      {@const whereLabel = m?.self ? "this tab" : (m?.name || t.where || "")}
      {@const folder = overviewFolder(t.cwd)}
      {@const model = shortModel(t.model)}
      {@const lifted = touchDragId === t.id}
      {@const statusLabel = info.status === "input" ? "needs you" : info.status === "running" ? "working" : info.status === "done" ? (t.unread > 0 ? `✓ done · ${t.unread}` : "✓ done") : (t.asleep ? "asleep" : "ready")}
      <div
        class="ov-card"
        class:asks={info.status === "input"}
        class:busy={info.status === "running"}
        class:done={info.status === "done"}
        class:done-unread={info.status === "done" && t.unread > 0}
        class:asleep={t.asleep}
        class:dragging={dragId === t.id || lifted}
        class:drop-over={overId === t.id}
        data-tab-id={t.id}
        draggable="true"
        style:--tab-hue={`var(--hue${hue})`}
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
          aria-label={`${named(t.title)}, ${statusLabel}`}
          aria-keyshortcuts="Shift+ArrowUp Shift+ArrowDown"
          onclick={() => { if (!suppressClick) orb.focus(t.id); }}
          oncontextmenu={e => { e.preventDefault(); orb.openTabMenu(t); }}
          onkeydown={e => {
            if (!e.shiftKey || e.ctrlKey || e.altKey || e.metaKey || !["ArrowUp", "ArrowDown"].includes(e.key)) return;
            e.preventDefault();
            const button = e.currentTarget;
            const curIdx = cards.findIndex(x => x.t.id === t.id);
            const step = e.key === "ArrowUp" ? -1 : 1;
            let dest = curIdx + step;
            while (cards[dest] && filter !== "all" && cards[dest].info.status !== filter) dest += step;
            if (cards[dest]) orb.moveTab(t.id, dest);
            queueMicrotask(() => button.focus());
          }}
        ></button>

        <div class="ov-top">
          <AgentSignal state={info.status === "done" ? "idle" : info.status} />
          <span class="ov-name">{named(t.title)}</span>
          <span class="ov-state" class:ask={info.status === "input"} class:run={info.status === "running"} class:done={info.status === "done"}>{statusLabel}</span>
          <button
            type="button"
            class="ov-x"
            aria-label={`Close ${named(t.title)}`}
            onclick={e => { e.stopPropagation(); orb.closeTab(t); }}
          >×</button>
        </div>

        <div class="ov-info">
          {#if whereLabel}
            <span class="ov-where" style:color={!m?.self ? `var(--hue${hue})` : undefined}>{whereLabel}</span>
          {/if}
          {#if folder || model}
            <span class="ov-meta-tail">{[folder, model].filter(Boolean).join(" · ")}</span>
          {/if}
        </div>

        <div class="ov-tail">
          <pre>{info.preview}</pre>
        </div>

        <div class="ov-foot">
          <span class="ov-work" class:alarm={info.failed > 0} class:live-step={info.status === "running" && info.failed === 0 && !!info.liveStep}>
            {#if info.failed > 0}
              {info.failed} failed
            {:else if info.status === "running" && info.liveStep}
              {info.liveStep}
            {:else if info.work}
              {info.work}
            {/if}
          </span>
          {#if metrics || t.context > 0}
            <span class="ov-metrics">
              {#if metrics}
                <span class:alarm={t.context > 0.8} title={metrics}>{metrics}</span>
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
    padding: 12px var(--margin) 20px;
    animation: view-in var(--t-med) var(--ease);
  }
  .overview.reordering { touch-action: none; user-select: none; }
  .channels {
    display: flex;
    gap: 4px;
    max-width: 1240px;
    margin: 0 auto 14px;
  }
  .channels button {
    padding: 6px 12px;
    font-size: 12px;
    font-weight: 600;
    letter-spacing: -0.015em;
    background: transparent;
    border: 0;
    border-radius: 0;
    color: var(--mute);
    cursor: pointer;
  }
  .channels button[aria-pressed=true] { background: var(--fg); color: var(--bg); }
  .channels button:nth-child(2):enabled[aria-pressed=false] b { color: var(--fg); }
  .channels button[aria-pressed=false] .attention { color: var(--rupture); }
  .channels button[aria-pressed=false] .done-count { color: var(--active); }
  .channels button:disabled { opacity: 0.45; cursor: default; }

  .ov-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
    gap: 10px;
    max-width: 1240px;
    margin: 0 auto;
  }
  .ov-grid.spacious { grid-template-columns: repeat(auto-fill, minmax(340px, 1fr)); }
  .ov-grid.dense { grid-template-columns: repeat(auto-fill, minmax(252px, 1fr)); gap: 8px; }

  .ov-card {
    position: relative;
    display: flex;
    flex-direction: column;
    gap: 5px;
    height: 204px;
    padding: 12px 14px 10px;
    border: 1px solid transparent;
    border-radius: 0;
    background: var(--raised);
    overflow: hidden;
    cursor: pointer;
    content-visibility: auto;
    contain-intrinsic-size: 280px 204px;
    transition: background-color var(--t-fast) var(--ease), border-color var(--t-fast) var(--ease), opacity var(--t-fast) var(--ease);
  }
  .ov-card.asks { border-color: var(--rupture); }
  .ov-card.busy { border-color: var(--tab-hue, var(--fg)); }
  .ov-card.done-unread { border-color: var(--active); }
  .ov-card.asks pre { color: var(--rupture); font-weight: 600; }
  .ov-card.dragging { opacity: 0.72; }
  .ov-card.drop-over { background: var(--hover); }
  .ov-grid.dense .ov-card { height: 178px; }
  .ov-card.asleep { opacity: 0.56; }
  @media (hover: hover) {
    .ov-card:hover { background: var(--hover); }
    .ov-card:hover .ov-x { opacity: 1; }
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
    white-space: nowrap;
    text-overflow: ellipsis;
    font-size: 14px;
    font-weight: 700;
    letter-spacing: -0.025em;
    line-height: 1.2;
    color: var(--fg);
  }
  .ov-state {
    flex-shrink: 0;
    font-size: 11px;
    font-weight: 700;
    letter-spacing: 0.02em;
    color: var(--meta);
    font-variant-numeric: tabular-nums;
  }
  .ov-state.ask { color: var(--rupture); }
  .ov-state.run { color: var(--tab-hue, var(--fg)); }
  .ov-state.done { color: var(--active); }

  .ov-info {
    display: flex;
    align-items: center;
    gap: 5px;
    min-width: 0;
    font-size: 10.5px;
    letter-spacing: 0.03em;
    color: var(--meta);
    flex-shrink: 0;
  }
  .ov-where { font-weight: 500; flex-shrink: 0; }
  .ov-meta-tail {
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .ov-where + .ov-meta-tail::before { content: "·"; margin-right: 5px; color: var(--meta); }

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
    background: transparent;
    color: var(--meta);
    font: inherit;
    font-size: 14px;
    line-height: 1;
    cursor: pointer;
    flex-shrink: 0;
    opacity: 0;
    transition: opacity var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  .ov-x:hover { color: var(--fg); }

  .ov-tail {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
    justify-content: flex-start;
    padding-top: 2px;
    overflow: hidden;
    pointer-events: none;
  }
  .ov-tail pre {
    margin: 0;
    font-family: var(--font-mono);
    font-size: 11.5px;
    line-height: 1.44;
    color: var(--mute);
    white-space: pre-wrap;
    word-break: break-word;
    display: -webkit-box;
    -webkit-line-clamp: 5;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .ov-grid.dense .ov-tail pre { -webkit-line-clamp: 4; }

  .ov-foot {
    display: flex;
    align-items: center;
    gap: 8px;
    padding-top: 4px;
    font-size: 10.5px;
    color: var(--meta);
    flex-shrink: 0;
    font-variant-numeric: tabular-nums;
  }
  .ov-work {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .ov-work.alarm { color: var(--rupture); font-weight: 700; }
  .ov-work.live-step { color: var(--tab-hue, var(--fg)); font-weight: 600; }
  .ov-metrics {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    flex-shrink: 0;
  }
  .ov-metrics .alarm { color: var(--rupture); font-weight: 600; }
  .ov-bar {
    position: relative;
    width: 34px;
    height: 4px;
    background: var(--recessed);
    overflow: hidden;
  }
  .ov-bar::after {
    content: "";
    position: absolute;
    inset: 0;
    background: repeating-linear-gradient(to right, transparent 0 4px, var(--raised) 4px 5px);
  }
  .ov-bar i { display: block; height: 100%; background: var(--mute); }
  .ov-bar i.alarm { background: var(--rupture); }

  @media (max-width: 560px) {
    .overview { padding: 8px 10px 14px; }
    .ov-grid, .ov-grid.dense, .ov-grid.spacious { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 6px; }
    .ov-card, .ov-grid.dense .ov-card { height: 158px; padding: 8px 9px 7px; }
    .ov-x { opacity: 0.72; width: 22px; height: 22px; }
    .ov-bar { display: none; }
  }
</style>
