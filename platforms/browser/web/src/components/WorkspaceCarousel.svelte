<script>
  import { onDestroy, onMount } from "svelte";
  import { innerWidth } from "svelte/reactivity/window";
  import { CAROUSEL_MIN_VIEWPORT_WIDTH } from "../lib/tiles.js";
  import { orb } from "../lib/store.svelte.js";
  import TileTree from "./TileTree.svelte";
  import Home from "./Home.svelte";

  let { node } = $props();

  const CARD_GAP = 24;
  let wide = $derived(innerWidth.current >= CAROUSEL_MIN_VIEWPORT_WIDTH);

  let workspaces = $derived(orb.workspaces || []);
  // Unified horizontal rail matching mobile & desktop: [Home (index 0), ws[0], ws[1], ...].
  let cards = $derived([
    { kind: "home", id: "__home__", ws: null },
    ...workspaces.map(ws => ({ kind: "ws", id: ws.id, ws })),
  ]);
  let activeIdx = $derived.by(() => {
    if (orb.isHome || !orb.activeWorkspaceId) return 0;
    const idx = workspaces.findIndex(w => w.id === orb.activeWorkspaceId);
    return idx >= 0 ? idx + 1 : 0;
  });

  // Keep the outgoing neighbor mounted until the glide settles.
  let mountIdx = $state(0);
  let mountTimer = null;
  $effect(() => {
    const target = activeIdx;
    clearTimeout(mountTimer);
    if (Math.abs(target - mountIdx) > 1) {
      mountIdx = target;
      return;
    }
    mountTimer = setTimeout(() => {
      mountIdx = target;
    }, 190);
  });

  // Relative trackpad gesture state: 1:1 progressive drag while held + zero-lockout rapid flick-to-snap.
  let dragX = $state(0);
  let dragging = $state(false);
  let viewportEl = $state(null);
  let viewportWidth = $state(typeof window !== "undefined" ? window.innerWidth : 1440);

  let settleTimer = null;
  let lastWheelAt = 0;
  let peakVel = 0;
  let intentX = 0;
  let vertical = false;

  // Velocity-envelope momentum tail absorption (zero fixed lockout!).
  let absorbingTail = false;
  let snapAt = 0;
  let snapDir = 0;
  let tailAbsX = 0;
  let decaying = false;

  let vpObserver = null;
  onMount(() => {
    if (viewportEl) {
      viewportWidth = viewportEl.clientWidth || window.innerWidth || 1440;
      vpObserver = new ResizeObserver(entries => {
        const w = entries[0]?.contentRect.width;
        if (w > 0) viewportWidth = w;
      });
      vpObserver.observe(viewportEl);
    }
  });
  onDestroy(() => {
    vpObserver?.disconnect();
    clearTimeout(settleTimer);
    clearTimeout(mountTimer);
  });

  function isSplitWorkspace(ws) {
    return !!ws?.tree && ws.tree.type === "split";
  }

  function cardWidthFor(ws) {
    const w = viewportWidth || 1440;
    if (isSplitWorkspace(ws)) {
      const maxW = Math.max(960, w - 110);
      return Math.max(960, Math.min(w * 0.82, maxW));
    }
    return Math.min(860, Math.max(760, w * 0.58));
  }

  // Exact per-card widths & center offset so Home, single-pane, and split workspaces sit centered seamlessly on the same rail.
  let layout = $derived.by(() => {
    const widths = cards.map(card => (card.kind === "home" ? cardWidthFor(null) : cardWidthFor(card.ws)));
    let leftBeforeActive = 0;
    for (let i = 0; i < activeIdx && i < widths.length; i++) {
      leftBeforeActive += widths[i] + CARD_GAP;
    }
    const activeW = widths[activeIdx] || cardWidthFor(null);
    const centerX = viewportWidth / 2 - leftBeforeActive - activeW / 2;
    return { widths, centerX, activeW };
  });

  let trackTransform = $derived(
    `translate3d(${(layout.centerX + dragX).toFixed(1)}px, 0, 0)`,
  );

  function cardPitch(dir = 0) {
    const activeW = layout.widths[activeIdx] || layout.activeW;
    const neighborIdx = dir > 0 ? activeIdx + 1 : dir < 0 ? activeIdx - 1 : activeIdx;
    const neighborW = layout.widths[neighborIdx] || activeW;
    return (activeW + neighborW) / 2 + CARD_GAP;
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

  function commitSnap(dir, absX = 0) {
    clearTimeout(settleTimer);
    settleTimer = null;
    dragging = false;
    dragX = 0;
    peakVel = 0;
    intentX = 0;
    if (dir !== 0) {
      absorbingTail = true;
      snapAt = performance.now();
      snapDir = dir;
      tailAbsX = Math.max(absX, 1);
      decaying = false;
      orb.stepWorkspace(dir);
    }
  }

  function onWheel(e) {
    if (!wide || cards.length < 2 || e.ctrlKey || e.defaultPrevented) return;
    const absX = Math.abs(e.deltaX);
    const absY = Math.abs(e.deltaY);
    // A busy frame can delay delivery without the fingers having paused.
    const gap = e.timeStamp - lastWheelAt;
    lastWheelAt = e.timeStamp;
    if (gap >= 120) {
      if (gap >= 220) vertical = false;
      intentX = 0;
      absorbingTail = false;
    }
    if (dragging && absY >= 4 && absY > absX * 1.5) commitSnap(0);
    if (absX <= absY * (vertical ? 4 : 3)) {
      if (absY >= 2 && !dragging) vertical = true;
      intentX = 0;
      return;
    }
    if (isInsideHorizontalScroller(e.target)) {
      intentX = 0;
      return;
    }

    // The snap can precede peak speed. A second impulse needs a slowdown first,
    // but reversing direction can always start a new flick.
    if (absorbingTail) {
      const evDir = e.deltaX > 0 ? 1 : -1;
      const elapsed = performance.now() - snapAt;
      const unlocked =
        evDir !== snapDir ||
        (decaying && absX > tailAbsX * 1.45 + 3) ||
        (absX < 1.2 && elapsed >= 120) ||
        gap >= 90 ||
        elapsed >= 600;
      if (!unlocked) {
        if (absX < tailAbsX) decaying = true;
        tailAbsX = decaying ? Math.min(tailAbsX, absX) : absX;
        e.preventDefault();
        return;
      }
      absorbingTail = false;
    }

    // Match Desktop: a turn while reading needs more travel, not a pause or a finger lift.
    const turning = vertical;
    if (!dragging) {
      intentX += e.deltaX;
      if (Math.abs(intentX) < (vertical ? 48 : 24)) return;
      vertical = false;
    }
    e.preventDefault();
    const vel = absX / Math.max(4, gap); // px/ms
    if (vel > peakVel) peakVel = vel;

    const canLeft = activeIdx > 0;
    const canRight = activeIdx + 1 < cards.length;
    const nextRaw = dragX - e.deltaX;
    const pitch = cardPitch(nextRaw < 0 ? 1 : -1);

    // Apply soft rubber-band resistance past Home (far left) or the last workspace (far right).
    let next = nextRaw;
    if ((next > 0 && !canLeft) || (next < 0 && !canRight)) {
      next = dragX - e.deltaX * 0.22;
      next = Math.max(-72, Math.min(72, next));
    } else {
      next = Math.max(-pitch * 0.92, Math.min(pitch * 0.92, next));
    }

    dragging = true;
    dragX = next;

    // Quick flick: snap immediately to the neighbor.
    if ((turning && absX >= 14) || (absX >= 36 && Math.abs(dragX) >= 24) || (peakVel >= 0.9 && Math.abs(dragX) >= 32)) {
      const dir = dragX < 0 ? 1 : -1;
      if ((dir > 0 && canRight) || (dir < 0 && canLeft)) {
        commitSnap(dir, absX);
        return;
      }
    }

    // Progressive held drag: settle once fingers lift (110ms idle).
    clearTimeout(settleTimer);
    settleTimer = setTimeout(() => {
      const dir = dragX < 0 ? 1 : -1;
      const threshold = cardPitch(dir) * 0.24;
      if (dragX < -threshold && activeIdx + 1 < cards.length) {
        commitSnap(1, absX);
      } else if (dragX > threshold && activeIdx > 0) {
        commitSnap(-1, absX);
      } else {
        commitSnap(0);
      }
    }, 110);
  }

  function selectCard(card) {
    if (!card) return;
    commitSnap(0);
    vertical = false;
    absorbingTail = false;
    if (card.kind === "home") {
      orb.focus("");
    } else {
      orb.focusWorkspacePane(card.ws.id);
    }
    orb.bumpFocus();
  }

  // Live progressive saturation & opacity interpolation while dragging on touchpad (0.34 <-> 1.0).
  function cardStyle(i, w) {
    const size = `width:${w}px;flex:0 0 ${w}px;`;
    if (!dragging || dragX === 0) return size;
    const dir = dragX < 0 ? 1 : -1;
    const pitch = cardPitch(dir);
    const progress = Math.min(1, Math.abs(dragX) / pitch);
    const targetIdx = dragX < 0 ? activeIdx + 1 : activeIdx - 1;
    if (i === activeIdx) {
      const g = progress.toFixed(3);
      const op = (1 - 0.66 * progress).toFixed(3);
      return `${size}filter:grayscale(${g});opacity:${op};transition:none;`;
    }
    if (i === targetIdx) {
      const g = (1 - progress).toFixed(3);
      const op = (0.34 + 0.66 * progress).toFixed(3);
      return `${size}filter:grayscale(${g});opacity:${op};transition:none;`;
    }
    return size;
  }
</script>

<!-- Full-width seamless horizontal O(1) carousel ("barillet"):
     - Only mounts <TileTree> for cards within |i - activeIdx| <= 1 (at most 3 cards in DOM even at 50+ tabs!).
     - Dynamic card widths: single-pane clamp(760px, 58vw, 860px), split clamp(960px, 82vw, calc(100vw - 110px)).
     - Neighbor workspaces sit at grayscale(1) + 0.34 opacity with subtle 110px Linear-style edge fades. -->
<div
  bind:this={viewportEl}
  class="carousel-viewport"
  class:dragging
  onwheel={onWheel}
>
  <!-- Linear-style 110px atmospheric edge fades (>= 1160px) -->
  <div class="edge-fade edge-fade-left" aria-hidden="true"></div>
  <div class="edge-fade edge-fade-right" aria-hidden="true"></div>

  <!-- Wide continuous seamless horizontal rail (>= 1160px): Home at far left (index 0), workspaces 1..N -->
  <div class="carousel-track" style:transform={wide ? trackTransform : undefined}>
    {#each cards as card, i (card.id)}
      {@const isActive = i === activeIdx}
      {@const mounted = isActive || (wide && Math.abs(i - mountIdx) <= 1)}
      {@const w = wide ? layout.widths[i] : 0}
      {#if mounted}
        <div
          class="carousel-card"
          class:active={isActive}
          class:neighbor={!isActive}
          style={wide ? cardStyle(i, w) : undefined}
        >
          <div class="card-inner" class:inert={!isActive} inert={!isActive} aria-hidden={!isActive ? "true" : undefined}>
            {#if card.kind === "home"}
              <Home />
            {:else}
              <TileTree node={isActive ? node : card.ws.tree} />
            {/if}
          </div>
          {#if !isActive}
            <button
              type="button"
              class="neighbor-hit"
              onclick={() => selectCard(card)}
              aria-label={card.kind === "home" ? "Switch to Home" : `Switch to workspace ${i}`}
              title={card.kind === "home" ? "Home" : `Switch to workspace ${i}`}
            ></button>
          {/if}
        </div>
      {:else if wide}
        <div
          class="carousel-card spacer"
          aria-hidden="true"
          style={`width:${w}px;flex:0 0 ${w}px;`}
        ></div>
      {/if}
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

  /* Keep the same keyed editor mounted when the window crosses the breakpoint. */
  .carousel-track, .carousel-card, .card-inner {
    display: flex;
    width: 100%;
    height: 100%;
    min-height: 0;
  }

  .edge-fade { display: none; }

  @media (min-width: 1160px) {

    .edge-fade {
      display: block;
      position: absolute;
      top: 0;
      bottom: 0;
      width: 110px;
      pointer-events: none;
      z-index: 8;
    }

    .edge-fade-left {
      left: 0;
      background: linear-gradient(to right, var(--bg) 0%, transparent 100%);
    }

    .edge-fade-right {
      right: 0;
      background: linear-gradient(to left, var(--bg) 0%, transparent 100%);
    }

    .carousel-track {
      --card-gap: 24px;
      align-items: stretch;
      gap: var(--card-gap);
      will-change: transform;
      transition: transform 170ms cubic-bezier(0.2, 0.9, 0.2, 1);
    }

    .carousel-viewport.dragging .carousel-track {
      transition: none;
    }

    .carousel-card {
      position: relative;
      background: var(--bg);
      overflow: hidden;
      contain: layout style paint;
      transition: filter 220ms ease, opacity 180ms ease;
    }

    .carousel-card.spacer {
      contain: strict;
      pointer-events: none;
    }

    .carousel-card.active {
      opacity: 1;
      filter: grayscale(0);
    }

    .carousel-card.neighbor {
      opacity: 0.34;
      filter: grayscale(1);
    }

    .carousel-card.neighbor:hover,
    .carousel-card.neighbor:focus-within {
      opacity: 0.68;
      filter: grayscale(0.35);
    }

    .card-inner {
      flex: 1 1 0;
    }

    .card-inner.inert {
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
      outline: 1px solid var(--rule-focus);
      outline-offset: -1px;
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .carousel-track,
    .carousel-card {
      transition: none !important;
    }
  }
</style>
