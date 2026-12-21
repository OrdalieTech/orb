<script>
  import { orb } from "../lib/store.svelte.js";
  import { stepGallery } from "../lib/utils.js";
  import { FIT, clampView, fitSize, panBy, stepZoom, toggleAt, wheelFactor, zoomAt, zoomLabel } from "../lib/zoom.js";

  // The image viewer (docs/DESIGN.md, Image viewer), for message images and Files alike.
  // orb.viewerImage: { tabId, refs, labels, index } for a conversation's gallery, or
  // { srcs, labels, index } for images already loaded. The image fits the window with 24 around
  // it (none on phones) and zooms from fit to 8x about the pointer or the fingers; zoomed, a drag
  // or a scroll pans it, never past its edges. A click on the veil closes it, one on the image
  // does not.
  let v = $derived(orb.viewerImage);
  let index = $derived(v?.index || 0);
  let count = $derived((v?.srcs || v?.refs || []).length);
  let ref = $derived(v?.refs?.[index] || "");
  let label = $derived(v?.labels?.[index] || "");
  let filePath = $derived(ref.startsWith("file:") ? ref.slice(5) : "");

  let src = $state("");
  let natural = $state({ w: 0, h: 0 });
  let bw = $state(0);
  let bh = $state(0);
  let view = $state(FIT);
  // Zoom from a key, a double click or a wheel notch eases over 160 ms; fingers and drags follow
  // at once. Reduced motion cuts every transition (tokens.css).
  let smooth = $state(false);
  let dragging = $state(false);
  let stage = $state(null);

  let box = $derived({ w: bw, h: bh });
  // 24 around the image, and at fit it also clears the bar above it and the gallery's arrows
  // beside it, so no chrome covers it until it is zoomed.
  let fit = $derived(orb.wide
    ? fitSize(natural, { w: box.w - (count > 1 ? 72 : 0), h: box.h - 64 }, 24)
    : fitSize(natural, box, 0));
  let shown = $derived(clampView(view, fit, box));
  let zoomed = $derived(shown.k > 1.001);

  function set(next, ease = false) {
    smooth = ease;
    view = next;
  }

  const close = () => (orb.viewerImage = null);
  function step(delta) {
    const next = stepGallery(orb.viewerImage, delta);
    if (next !== orb.viewerImage) orb.viewerImage = next;
  }

  $effect(() => {
    const cur = orb.viewerImage;
    const i = cur?.index || 0;
    view = FIT;
    natural = { w: 0, h: 0 };
    if (!cur) return void (src = "");
    if (cur.srcs) return void (src = cur.srcs[i] || "");
    const r = cur.refs?.[i];
    if (!r) return void (src = "");
    src = orb.getCachedImage(r, 2048) || "";
    let stale = false;
    orb.getImage(cur.tabId, r, 2048).then(url => { if (!stale && url) src = url; }).catch(() => {});
    if (i > 0) orb.getImage(cur.tabId, cur.refs[i - 1], 2048).catch(() => {});
    if (i + 1 < cur.refs.length) orb.getImage(cur.tabId, cur.refs[i + 1], 2048).catch(() => {});
    return () => { stale = true; };
  });

  // A point from the window's centre, as the zoom arithmetic takes it.
  function at(e) {
    const r = stage.getBoundingClientRect();
    return { x: e.clientX - r.left - r.width / 2, y: e.clientY - r.top - r.height / 2 };
  }
  function onImage(p) {
    return fit.w > 0 && Math.abs(p.x - shown.x) <= (fit.w * shown.k) / 2 && Math.abs(p.y - shown.y) <= (fit.h * shown.k) / 2;
  }

  // Pointers: one drags (pans when zoomed; on touch at fit, swipes), two pinch.
  const pointers = new Map();
  let gesture = null;
  let lastTap = { t: 0, x: 0, y: 0 };
  let lastType = "";
  const mid = () => {
    const [a, b] = [...pointers.values()];
    return { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2, d: Math.hypot(a.x - b.x, a.y - b.y) };
  };
  function begin() {
    if (pointers.size >= 2) {
      const m = mid();
      gesture = { pinch: true, m0: m, v0: shown };
    } else {
      const [p] = pointers.values();
      gesture = { start: p, v0: shown, moved: 0, touch: gesture?.touch ?? false };
    }
  }

  function onDown(e) {
    if (e.pointerType === "mouse" && e.button !== 0) return;
    stage.setPointerCapture?.(e.pointerId);
    lastType = e.pointerType;
    pointers.set(e.pointerId, at(e));
    begin();
    gesture.touch = e.pointerType !== "mouse";
    dragging = zoomed;
  }

  function onMove(e) {
    if (!pointers.has(e.pointerId) || !gesture) return;
    const p = at(e);
    pointers.set(e.pointerId, p);
    if (gesture.pinch && pointers.size >= 2) {
      const m = mid();
      const k = gesture.v0.k * (m.d / Math.max(1, gesture.m0.d));
      const z = zoomAt(gesture.v0, k, gesture.m0, fit, box);
      set(panBy(z, m.x - gesture.m0.x, m.y - gesture.m0.y, fit, box));
      return;
    }
    const dx = p.x - gesture.start.x, dy = p.y - gesture.start.y;
    gesture.moved = Math.max(gesture.moved, Math.hypot(dx, dy));
    if (gesture.v0.k > 1.001) set(panBy(gesture.v0, dx, dy, fit, box));
  }

  function onUp(e) {
    if (!pointers.has(e.pointerId)) return;
    const p = at(e);
    pointers.delete(e.pointerId);
    const g = gesture;
    if (pointers.size) {
      // The finger left after a pinch pans on; lifting it later is no tap or swipe.
      begin();
      gesture.afterPinch = !!(g?.pinch || g?.afterPinch);
      return;
    }
    gesture = null;
    dragging = false;
    if (!g || g.pinch || g.afterPinch) return;
    const dx = p.x - g.start.x, dy = p.y - g.start.y;
    if (g.touch && g.v0.k <= 1.001 && g.moved > 24) {
      // At fit, a swipe down closes and a sideways one moves through the gallery.
      if (dy > 80 && dy > Math.abs(dx) * 1.2) close();
      else if (Math.abs(dx) > 48 && Math.abs(dx) > Math.abs(dy) * 1.2) step(dx < 0 ? 1 : -1);
      return;
    }
    if (g.moved > 6) return;
    if (!onImage(p)) return close();
    if (g.touch) {
      const now = performance.now();
      if (now - lastTap.t < 300 && Math.hypot(p.x - lastTap.x, p.y - lastTap.y) < 30) {
        set(toggleAt(shown, p, fit, box), true);
        lastTap = { t: 0, x: 0, y: 0 };
      } else lastTap = { t: now, ...p };
    }
  }

  function onCancel(e) {
    pointers.delete(e.pointerId);
    if (!pointers.size) {
      gesture = null;
      dragging = false;
    }
  }

  function onDouble(e) {
    if (lastType !== "mouse") return; // touch double taps are counted on their own
    const p = at(e);
    if (onImage(p)) set(toggleAt(shown, p, fit, box), true);
  }

  // ctrl (a trackpad's pinch) or ⌘ with the wheel zooms about the pointer; zoomed, the wheel pans.
  function wheel(node) {
    const on = e => {
      e.preventDefault();
      if (e.ctrlKey || e.metaKey) {
        const px = e.deltaMode === 1 ? e.deltaY * 33 : e.deltaY;
        set(zoomAt(shown, shown.k * wheelFactor(e.deltaY, e.deltaMode), at(e), fit, box), Math.abs(px) >= 50);
      } else if (zoomed) {
        const f = e.deltaMode === 1 ? 33 : 1;
        set(panBy(shown, -e.deltaX * f, -e.deltaY * f, fit, box));
      }
    };
    node.addEventListener("wheel", on, { passive: false });
    return { destroy: () => node.removeEventListener("wheel", on) };
  }

  function onKey(e) {
    if (e.metaKey || e.ctrlKey || e.altKey || e.isComposing) return;
    if (e.key === "+" || e.key === "=") set(stepZoom(shown, 1, fit, box), true);
    else if (e.key === "-") set(stepZoom(shown, -1, fit, box), true);
    else if (e.key === "0") set(FIT, true);
    else return;
    e.preventDefault();
  }

  function modal(node) {
    const origin = document.activeElement;
    node.showModal();
    return { destroy() {
      node.close();
      if (document.activeElement === document.body && origin?.isConnected) origin.focus({ preventScroll: true });
    } };
  }
</script>

{#if v}
  <dialog use:modal class="viewer" aria-label="Image viewer" oncancel={e => { e.preventDefault(); close(); }} onkeydown={onKey}>
    <!-- svelte-ignore a11y_no_static_element_interactions -->
    <div
      class="stage"
      class:zoomed
      class:dragging
      bind:this={stage}
      bind:clientWidth={bw}
      bind:clientHeight={bh}
      use:wheel
      onpointerdown={onDown}
      onpointermove={onMove}
      onpointerup={onUp}
      onpointercancel={onCancel}
      ondblclick={onDouble}
    >
      {#if src}
        <img
          {src}
          alt={label}
          draggable="false"
          class:smooth
          class:ready={fit.w > 0}
          style:width="{fit.w}px"
          style:height="{fit.h}px"
          style:transform="translate(-50%, -50%) translate({shown.x}px, {shown.y}px) scale({shown.k})"
          onload={e => (natural = { w: e.currentTarget.naturalWidth, h: e.currentTarget.naturalHeight })}
        />
      {/if}
    </div>
    <div class="bar">
      {#if label}<span class="lbl" title={filePath || label}>{label}</span>{/if}
      {#if count > 1}<span class="count" aria-live="polite">{index + 1} / {count}</span>{/if}
      {#if filePath}
        <button type="button" class="btn" onclick={() => {
          const peer = orb.getTab(v.tabId)?.peer || "mitosis";
          close();
          orb.openFile(peer, filePath, "right");
        }}>split</button>
      {/if}
      <button type="button" class="btn" onclick={close}>close</button>
    </div>
    {#if count > 1}
      <button type="button" class="nav prev" aria-label="Previous image" disabled={index <= 0} onclick={() => step(-1)}>←</button>
      <button type="button" class="nav next" aria-label="Next image" disabled={index >= count - 1} onclick={() => step(1)}>→</button>
    {/if}
    {#if zoomed}<span class="pct">{zoomLabel(shown.k)}</span>{/if}
  </dialog>
{/if}

<style>
  .viewer {
    position: fixed;
    inset: 0;
    z-index: 50;
    width: 100%;
    height: 100%;
    max-width: none;
    max-height: none;
    margin: 0;
    padding: 0;
    border: 0;
    color: var(--fg);
    background: color-mix(in srgb, var(--panel) 96%, transparent);
    animation: backdrop-in 160ms var(--ease-out);
  }
  .viewer::backdrop { background: transparent; }
  .stage {
    position: absolute;
    inset: 0;
    overflow: hidden;
    touch-action: none;
    user-select: none;
  }
  .stage img {
    position: absolute;
    left: 50%;
    top: 50%;
    max-width: none;
    opacity: 0;
    transform-origin: center;
    cursor: zoom-in;
  }
  .stage img.ready { opacity: 1; }
  .stage img.smooth { transition: transform 160ms var(--ease-out); }
  .stage.zoomed img { cursor: grab; }
  .stage.dragging img { cursor: grabbing; }
  /* Over a zoomed image the bar keeps a little of the veil, so its words stay legible. */
  .bar {
    position: absolute;
    top: calc(12px + var(--sat));
    right: 16px;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 3px 3px 3px 10px;
    border-radius: var(--r-row);
    background: color-mix(in srgb, var(--panel) 85%, transparent);
  }
  .lbl, .count {
    font: 400 12px var(--font-mono);
    color: var(--meta);
    white-space: nowrap;
  }
  .lbl { max-width: 240px; overflow: hidden; text-overflow: ellipsis; }
  .count { font-variant-numeric: tabular-nums; }
  .nav {
    position: absolute;
    top: 50%;
    transform: translateY(-50%);
    width: 36px;
    height: 36px;
    display: grid;
    place-items: center;
    padding: 0;
    border: 0;
    border-radius: var(--r-row);
    background: var(--raised);
    color: var(--fg);
    font: 400 15px var(--font-mono);
    cursor: pointer;
  }
  .nav.prev { left: 16px; }
  .nav.next { right: 16px; }
  .nav:disabled { opacity: 0.35; cursor: default; }
  /* The zoom, only while zoomed: Term Curly 12 faint, bottom right. */
  .pct {
    position: absolute;
    right: 16px;
    bottom: calc(14px + var(--sab));
    font: 400 12px var(--font-mono);
    font-variant-numeric: tabular-nums;
    color: var(--faint);
    pointer-events: none;
  }
</style>
