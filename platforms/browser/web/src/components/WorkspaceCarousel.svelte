<script>
  import { orb } from "../lib/store.svelte.js";
  import TileTree from "./TileTree.svelte";

  let { node } = $props();

  let workspaces = $derived(orb.workspaces || []);
  let activeIdx = $derived(Math.max(0, workspaces.findIndex(w => w.id === orb.activeWorkspaceId)));

  // Relative trackpad gesture state: 1:1 progressive drag while held + snappy flick-to-snap.
  let dragX = $state(0);
  let dragging = $state(false);
  let viewportEl = $state(null);

  let settleTimer = null;
  let lastWheelAt = 0;
  let peakVel = 0;
  let lockedUntil = 0;

  function cardPitch() {
    const w = viewportEl?.clientWidth || 1440;
    const cardW = Math.min(860, Math.max(760, w * 0.58));
    return cardW + 24;
  }

  function isInsideHorizontalScroller(target) {
    let el = target instanceof Element ? target : null;
    while (el && el !== viewportEl) {
      const tag = el.tagName;
      if (tag === "PRE" || tag === "CODE" || tag === "TABLE") {
        if (el.scrollWidth > el.clientWidth + 4) return true;
      }
      const st = getComputedStyle(el);
      if ((st.overflowX === "auto" || st.overflowX === "scroll") && el.scrollWidth > el.clientWidth + 4) {
        return true;
      }
      el = el.parentElement;
    }
    return false;
  }

  function commitSnap(dir) {
    clearTimeout(settleTimer);
    settleTimer = null;
    dragging = false;
    dragX = 0;
    peakVel = 0;
    // Absorb macOS trackpad momentum tail so one flick never skips two workspaces.
    lockedUntil = performance.now() + 340;
    if (dir !== 0) {
      orb.stepWorkspace(dir);
    }
  }

  function onWheel(e) {
    if (workspaces.length < 2) return;
    // Touchpad horizontal scroll only: require horizontal dominance and non-zero deltaX.
    const absX = Math.abs(e.deltaX);
    const absY = Math.abs(e.deltaY);
    if (absX < 1.5 || absX <= absY * 1.15) return;
    if (isInsideHorizontalScroller(e.target)) return;

    e.preventDefault();
    const now = performance.now();
    if (now < lockedUntil) return;

    const dt = Math.max(4, now - lastWheelAt);
    lastWheelAt = now;
    const vel = absX / dt; // px/ms
    if (vel > peakVel) peakVel = vel;

    const pitch = cardPitch();
    const canLeft = activeIdx > 0;
    const canRight = activeIdx + 1 < workspaces.length;

    // Apply soft rubber-band resistance past the first/last workspace.
    let next = dragX - e.deltaX;
    if ((next > 0 && !canLeft) || (next < 0 && !canRight)) {
      next = dragX - e.deltaX * 0.22;
      next = Math.max(-72, Math.min(72, next));
    } else {
      next = Math.max(-pitch * 0.92, Math.min(pitch * 0.92, next));
    }

    dragging = true;
    dragX = next;

    // Quick flick ("mettre un coup"): snap immediately to the neighbor.
    if ((absX >= 36 || (peakVel >= 0.9 && Math.abs(dragX) >= 32)) && Math.abs(dragX) >= 24) {
      const dir = dragX < 0 ? 1 : -1;
      if ((dir > 0 && canRight) || (dir < 0 && canLeft)) {
        commitSnap(dir);
        return;
      }
    }

    // Progressive held drag: settle once fingers lift (110ms idle).
    clearTimeout(settleTimer);
    settleTimer = setTimeout(() => {
      const threshold = pitch * 0.24;
      if (dragX < -threshold && activeIdx + 1 < workspaces.length) {
        commitSnap(1);
      } else if (dragX > threshold && activeIdx > 0) {
        commitSnap(-1);
      } else {
        dragging = false;
        dragX = 0;
        peakVel = 0;
      }
    }, 110);
  }

  function selectNeighbor(ws) {
    if (!ws) return;
    dragging = false;
    dragX = 0;
    orb.focusWorkspacePane(ws.id);
    orb.bumpFocus();
  }

  // Live progressive saturation & opacity interpolation while dragging on touchpad.
  function cardVisualStyle(i) {
    if (!dragging || dragX === 0) return "";
    const pitch = cardPitch();
    const progress = Math.min(1, Math.abs(dragX) / pitch);
    const targetIdx = dragX < 0 ? activeIdx + 1 : activeIdx - 1;
    if (i === activeIdx) {
      const g = progress.toFixed(3);
      const op = (1 - 0.55 * progress).toFixed(3);
      return `filter:grayscale(${g});opacity:${op};transition:none;`;
    }
    if (i === targetIdx) {
      const g = (1 - progress).toFixed(3);
      const op = (0.45 + 0.55 * progress).toFixed(3);
      return `filter:grayscale(${g});opacity:${op};transition:none;`;
    }
    return "";
  }
</script>

<!-- Full-width seamless horizontal carousel ("barillet"):
     - Zero vertical separator bars or gutters: pure seamless bg canvas.
     - Parallel/side workspaces sit at 0% saturation (grayscale(1)) + calm 0.45 opacity,
       blooming smoothly back to full color as they enter focus.
     - Relative touchpad horizontal scroll anywhere: flick to snap immediately, or hold to scroll progressively. -->
<div
  bind:this={viewportEl}
  class="carousel-viewport"
  class:dragging
  style={`--active-idx:${activeIdx};--drag-x:${dragX.toFixed(1)}px`}
  onwheel={onWheel}
>
  <!-- Narrow fallback (< 1160px): active workspace full-bleed -->
  <div class="carousel-narrow-only">
    <TileTree {node} />
  </div>

  <!-- Wide continuous seamless horizontal rail (>= 1160px) -->
  <div class="carousel-track">
    {#each workspaces as ws, i (ws.id)}
      {@const dist = Math.abs(i - activeIdx)}
      {@const isActive = i === activeIdx}
      <div
        class="carousel-card"
        class:active={isActive}
        class:neighbor={dist === 1}
        style={cardVisualStyle(i)}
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
    background: var(--bg);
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
      --card-gap: 24px;
      display: flex;
      align-items: stretch;
      gap: var(--card-gap);
      height: 100%;
      will-change: transform;
      transform: translate3d(
        calc(50% - var(--card-w) / 2 - var(--active-idx) * (var(--card-w) + var(--card-gap)) + var(--drag-x, 0px)),
        0,
        0
      );
      transition: transform 170ms cubic-bezier(0.2, 0.9, 0.2, 1);
    }

    .carousel-viewport.dragging .carousel-track {
      transition: none;
    }

    .carousel-card {
      position: relative;
      flex: 0 0 var(--card-w);
      width: var(--card-w);
      height: 100%;
      min-height: 0;
      display: flex;
      background: var(--bg);
      overflow: hidden;
      transition: filter 220ms ease, opacity 180ms ease;
    }

    .carousel-card.active {
      opacity: 1;
      filter: grayscale(0);
    }

    .carousel-card.neighbor {
      opacity: 0.45;
      filter: grayscale(1);
    }

    .carousel-card.neighbor:hover {
      opacity: 0.72;
      filter: grayscale(0.35);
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
    .carousel-track,
    .carousel-card {
      transition: none !important;
    }
  }
</style>
