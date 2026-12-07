<script>
  import { orb } from "../lib/store.svelte.js";
  import TileTree from "./TileTree.svelte";

  let { node } = $props();

  let workspaces = $derived(orb.workspaces || []);
  let activeIdx = $derived(workspaces.findIndex(w => w.id === orb.activeWorkspaceId));
  let leftWs = $derived(activeIdx > 0 ? workspaces[activeIdx - 1] : null);
  let rightWs = $derived(activeIdx >= 0 && activeIdx + 1 < workspaces.length ? workspaces[activeIdx + 1] : null);

  let wheelCoolUntil = 0;

  function flattenRowText(row) {
    if (!row) return "";
    if (row.kind === "you") {
      const first = (row.text || "").split("\n")[0].trim();
      return first ? `› ${first}` : "";
    }
    if (row.kind === "run") {
      return row.what ? `worked · ${row.what}` : "";
    }
    if (row.kind === "md" && row.block) {
      if (Array.isArray(row.block.spans)) {
        return row.block.spans.map(s => s.t || s.text || "").join("").trim();
      }
      if (row.block.text) return String(row.block.text).trim();
    }
    if (row.text) return String(row.text).split("\n")[0].trim();
    return "";
  }

  function peekMeta(ws) {
    if (!ws) return null;
    const leaves = ws.leaves || [];
    const leaf = leaves[0];
    const tabId = leaf?.tab || "";
    const openFile = tabId ? (orb.openFiles || []).find(f => f.id === tabId) : null;

    if (openFile) {
      const lines = (openFile.content || "").split("\n").slice(0, 16);
      return {
        id: ws.id,
        title: openFile.name || openFile.path || "file",
        subtitle: openFile.path || "",
        hue: openFile.machine ? (orb.getMachine(openFile.machine)?.hue || 0) : 0,
        busy: false,
        asking: false,
        unread: 0,
        lines: lines.length && lines.some(Boolean) ? lines : ["Open file"],
      };
    }

    const tab = tabId ? orb.getTab(tabId) : null;
    if (!tab) {
      return {
        id: ws.id,
        title: "new session",
        subtitle: "",
        hue: 0,
        busy: false,
        asking: false,
        unread: 0,
        lines: ["Start a conversation…"],
      };
    }

    const rows = (orb.rowsByTab?.[tab.id] || []).slice(-14);
    const lines = rows.map(flattenRowText).filter(Boolean).slice(-12);
    const subParts = [
      leaves.length > 1 ? `${leaves.length} panes` : "",
      tab.where || "",
      tab.model || "",
    ].filter(Boolean);

    return {
      id: ws.id,
      title: tab.title || "new session",
      subtitle: subParts.join(" · "),
      hue: orb.getMachine(tab.peer)?.hue || 0,
      busy: !!(tab.busy || (tab.status && tab.status.trim())),
      asking: !!tab.ask,
      unread: tab.unread || 0,
      lines: lines.length ? lines : [tab.status || "Ready for your next prompt."],
    };
  }

  let leftMeta = $derived(peekMeta(leftWs));
  let rightMeta = $derived(peekMeta(rightWs));

  function selectNeighbor(ws) {
    if (!ws) return;
    orb.focusWorkspacePane(ws.id);
    orb.bumpFocus();
  }

  function onPeekWheel(e) {
    const absX = Math.abs(e.deltaX);
    const absY = Math.abs(e.deltaY);
    if (absX < 18 || absX < absY * 1.2) return;
    const now = Date.now();
    if (now < wheelCoolUntil) return;
    wheelCoolUntil = now + 260;
    e.preventDefault();
    orb.stepWorkspace(e.deltaX > 0 ? 1 : -1);
  }
</script>

<div class="carousel-stage">
  <!-- Left peek margin -->
  <div class="carousel-margin carousel-margin-left" onwheel={onPeekWheel}>
    {#if leftMeta && leftWs}
      <button
        type="button"
        class="carousel-peek peek-left"
        onclick={() => selectNeighbor(leftWs)}
        title={`Switch to ${leftMeta.title} (${activeIdx})`}
        aria-label={`Switch to previous workspace: ${leftMeta.title}`}
      >
        <div class="peek-head">
          <span class="peek-chevron" aria-hidden="true">‹</span>
          {#if leftMeta.hue >= 0}
            <i class="led" class:asks={leftMeta.asking} style="--hue: var(--hue{leftMeta.hue || 0})"></i>
          {/if}
          <span class="peek-title">{leftMeta.title}</span>
          {#if leftMeta.asking}
            <span class="peek-badge asking">asks</span>
          {:else if leftMeta.busy}
            <span class="peek-badge">live</span>
          {:else if leftMeta.unread > 0}
            <span class="peek-badge">({leftMeta.unread})</span>
          {/if}
        </div>
        {#if leftMeta.subtitle}
          <div class="peek-sub">{leftMeta.subtitle}</div>
        {/if}
        <div class="peek-rule"></div>
        <div class="peek-body">
          {#each leftMeta.lines as line}
            <div class="peek-line" class:you={line.startsWith("› ")} class:run={line.startsWith("worked · ")}>{line}</div>
          {/each}
        </div>
        <div class="peek-foot">{activeIdx} / {workspaces.length}</div>
      </button>
    {/if}
  </div>

  <!-- Center stage: active workspace at ideal readable width -->
  <div class="carousel-center">
    {#key orb.activeWorkspaceId}
      <div
        class="carousel-slide"
        class:from-right={orb.carouselDir > 0}
        class:from-left={orb.carouselDir < 0}
      >
        <TileTree {node} />
      </div>
    {/key}
  </div>

  <!-- Right peek margin -->
  <div class="carousel-margin carousel-margin-right" onwheel={onPeekWheel}>
    {#if rightMeta && rightWs}
      <button
        type="button"
        class="carousel-peek peek-right"
        onclick={() => selectNeighbor(rightWs)}
        title={`Switch to ${rightMeta.title} (${activeIdx + 2})`}
        aria-label={`Switch to next workspace: ${rightMeta.title}`}
      >
        <div class="peek-head">
          {#if rightMeta.hue >= 0}
            <i class="led" class:asks={rightMeta.asking} style="--hue: var(--hue{rightMeta.hue || 0})"></i>
          {/if}
          <span class="peek-title">{rightMeta.title}</span>
          {#if rightMeta.asking}
            <span class="peek-badge asking">asks</span>
          {:else if rightMeta.busy}
            <span class="peek-badge">live</span>
          {:else if rightMeta.unread > 0}
            <span class="peek-badge">({rightMeta.unread})</span>
          {/if}
          <span class="peek-chevron" aria-hidden="true">›</span>
        </div>
        {#if rightMeta.subtitle}
          <div class="peek-sub">{rightMeta.subtitle}</div>
        {/if}
        <div class="peek-rule"></div>
        <div class="peek-body">
          {#each rightMeta.lines as line}
            <div class="peek-line" class:you={line.startsWith("› ")} class:run={line.startsWith("worked · ")}>{line}</div>
          {/each}
        </div>
        <div class="peek-foot right">{activeIdx + 2} / {workspaces.length}</div>
      </button>
    {/if}
  </div>
</div>

<style>
  .carousel-stage {
    flex: 1 1 0;
    min-height: 0;
    min-width: 0;
    width: 100%;
    height: 100%;
    display: flex;
    align-items: stretch;
    background: var(--bg);
    overflow: hidden;
  }

  .carousel-margin {
    display: none;
  }

  .carousel-center {
    flex: 1 1 0;
    min-width: 0;
    min-height: 0;
    display: flex;
    background: var(--bg);
    overflow: hidden;
  }

  .carousel-slide {
    flex: 1 1 0;
    min-width: 0;
    min-height: 0;
    display: flex;
  }

  @media (min-width: 1160px) {
    .carousel-stage {
      background: var(--recessed, var(--surface-alt, var(--bg)));
    }

    .carousel-margin {
      display: flex;
      flex: 1 1 0;
      min-width: 0;
      overflow: hidden;
    }

    .carousel-center {
      flex: 0 0 clamp(780px, 58vw, 840px);
      width: clamp(780px, 58vw, 840px);
      max-width: 840px;
      border-left: 1px solid color-mix(in srgb, var(--rule) 75%, transparent);
      border-right: 1px solid color-mix(in srgb, var(--rule) 75%, transparent);
      background: var(--bg);
    }

    .carousel-slide.from-right {
      animation: carousel-in-right 240ms cubic-bezier(0.22, 1, 0.36, 1) both;
    }

    .carousel-slide.from-left {
      animation: carousel-in-left 240ms cubic-bezier(0.22, 1, 0.36, 1) both;
    }
  }

  @keyframes carousel-in-right {
    from {
      opacity: 0.72;
      transform: translateX(38px);
    }
    to {
      opacity: 1;
      transform: translateX(0);
    }
  }

  @keyframes carousel-in-left {
    from {
      opacity: 0.72;
      transform: translateX(-38px);
    }
    to {
      opacity: 1;
      transform: translateX(0);
    }
  }

  .carousel-peek {
    appearance: none;
    border: 0;
    margin: 0;
    width: 100%;
    height: 100%;
    padding: 18px 20px;
    background: var(--bg);
    color: var(--fg);
    text-align: left;
    display: flex;
    flex-direction: column;
    gap: 10px;
    cursor: pointer;
    opacity: 0.44;
    transition: opacity 180ms ease;
    overflow: hidden;
    font-family: inherit;
  }

  .carousel-peek:hover,
  .carousel-peek:focus-visible {
    opacity: 0.76;
    outline: none;
  }

  .peek-head {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }

  .peek-chevron {
    font-size: 14px;
    color: var(--meta);
    flex: 0 0 auto;
    opacity: 0.7;
  }

  .peek-title {
    flex: 1 1 0;
    min-width: 0;
    font-size: 13px;
    font-weight: 600;
    color: var(--fg);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .peek-badge {
    font-size: 11px;
    color: var(--meta);
    flex: 0 0 auto;
  }

  .peek-badge.asking {
    color: var(--rupture, #e04f33);
    font-weight: 600;
  }

  .peek-sub {
    font-size: 11px;
    color: var(--meta);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .peek-rule {
    height: 1px;
    width: 100%;
    background: color-mix(in srgb, var(--rule) 60%, transparent);
    flex: 0 0 auto;
  }

  .peek-body {
    flex: 1 1 0;
    min-height: 0;
    overflow: hidden;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .peek-line {
    font-size: 12px;
    line-height: 1.45;
    color: var(--mute, var(--meta));
    overflow: hidden;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    -webkit-box-orient: vertical;
  }

  .peek-line.you {
    color: var(--fg);
  }

  .peek-line.run {
    color: var(--meta);
  }

  .peek-foot {
    font-size: 11px;
    color: var(--meta);
    flex: 0 0 auto;
  }

  .peek-foot.right {
    text-align: right;
  }
</style>
