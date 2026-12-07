<script>
  import { orb } from "../lib/store.svelte.js";
  import TileTree from "./TileTree.svelte";

  let { node } = $props();

  let workspaces = $derived(orb.workspaces || []);
  let activeIdx = $derived(Math.max(0, workspaces.findIndex(w => w.id === orb.activeWorkspaceId)));

  let wheelCoolUntil = 0;

  function selectNeighbor(ws) {
    if (!ws) return;
    orb.focusWorkspacePane(ws.id);
    orb.bumpFocus();
  }

  function onRailWheel(e) {
    const absX = Math.abs(e.deltaX);
    const absY = Math.abs(e.deltaY);
    if (absX < 18 || absX < absY * 1.2) return;
    const now = Date.now();
    if (now < wheelCoolUntil) return;
    wheelCoolUntil = now + 200;
    e.preventDefault();
    orb.stepWorkspace(e.deltaX > 0 ? 1 : -1);
  }
</script>

<!-- Full-width horizontal carousel ("barillet"): every workspace keeps its real full reading
     width on a continuous horizontal rail, so left/right neighbors are naturally clipped by the
     window edges and rotate snappily into center stage via translateX. -->
<div class="carousel-viewport" style={`--active-idx:${activeIdx}`}>
  <!-- Narrow fallback (< 1160px): render active workspace full-bleed with zero margins -->
  <div class="carousel-narrow-only">
    <TileTree {node} />
  </div>

  <!-- Wide continuous horizontal rail (>= 1160px) -->
  <div class="carousel-track">
    {#each workspaces as ws, i (ws.id)}
      {@const dist = Math.abs(i - activeIdx)}
      {@const isActive = i === activeIdx}
      <div
        class="carousel-card"
        class:active={isActive}
        class:neighbor={dist === 1}
      >
        {#if isActive}
          <TileTree {node} />
        {:else if dist === 1}
          <div class="neighbor-real" aria-hidden="true">
            <TileTree node={ws.tree} />
          </div>
          <button
            type="button"
            class="neighbor-hit"
            onclick={() => selectNeighbor(ws)}
            onwheel={onRailWheel}
            aria-label={`Switch to workspace ${i + 1}`}
            title={`Switch to workspace ${i + 1}`}
          ></button>
        {/if}
      </div>
    {/each}
  </div>
</div>

<style>
  .carousel-viewport {
    position: relative;
    flex: 1 1 0;
    min-height: 0;
    width: 100%;
    overflow: hidden;
    background: var(--recessed);
  }

  .carousel-narrow-only {
    display: flex;
    width: 100%;
    height: 100%;
    min-height: 0;
  }

  .carousel-track {
    display: none;
  }

  @media (min-width: 1160px) {
    .carousel-narrow-only {
      display: none;
    }

    .carousel-track {
      --card-w: clamp(760px, 58vw, 860px);
      --card-gap: 14px;
      display: flex;
      align-items: stretch;
      gap: var(--card-gap);
      height: 100%;
      will-change: transform;
      transform: translate3d(
        calc(50% - var(--card-w) / 2 - var(--active-idx) * (var(--card-w) + var(--card-gap))),
        0,
        0
      );
      transition: transform 170ms cubic-bezier(0.2, 0.9, 0.2, 1);
    }

    .carousel-card {
      position: relative;
      flex: 0 0 var(--card-w);
      width: var(--card-w);
      height: 100%;
      min-height: 0;
      display: flex;
      background: var(--bg);
      border-left: 1px solid color-mix(in srgb, var(--rule) 75%, transparent);
      border-right: 1px solid color-mix(in srgb, var(--rule) 75%, transparent);
      overflow: hidden;
      transition: opacity 150ms ease;
    }

    .carousel-card.active {
      opacity: 1;
    }

    .carousel-card.neighbor {
      opacity: 0.45;
    }

    .carousel-card.neighbor:hover {
      opacity: 0.74;
    }

    .neighbor-real {
      flex: 1 1 0;
      width: 100%;
      height: 100%;
      min-height: 0;
      display: flex;
      pointer-events: none;
      user-select: none;
    }

    .neighbor-hit {
      position: absolute;
      inset: 0;
      z-index: 5;
      appearance: none;
      border: 0;
      margin: 0;
      padding: 0;
      background: transparent;
      cursor: pointer;
    }

    .neighbor-hit:focus-visible {
      outline: none;
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .carousel-track {
      transition: none !important;
    }
  }
</style>
