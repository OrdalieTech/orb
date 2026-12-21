<script>
  import { orb } from "../lib/store.svelte.js";
  import { entryLabel } from "../lib/instrument.js";
  import { easeOut, fadeT, reduced, slideTo } from "../lib/motion.js";
  import { createOrderHold, touchFirst } from "../lib/orderHold.js";
  import ActivityRow from "./ActivityRow.svelte";

  // entries: Home's rows in the view's order (latest activity first), never grouped by device.
  // The list never reorders under someone about to tap it (docs/DESIGN.md, "Sidebar order"):
  // with a pointer it holds while the pointer is over it or focus is inside it, and applies the
  // order when they leave; on touch it holds while a finger is down, while it scrolls or is
  // searched and for 1.5 s after the last touch, then applies at most once every 2 s.
  // hold: something else holds it too (the pointer elsewhere in the sidebar, a search).
  let { entries = [], onOpen, phone = false, hold = false } = $props();

  let listEl = $state(null);
  let hovering = $state(false);
  let focused = $state(false);
  let down = $state(false);
  let pulse = $state(0); // a touch, a scroll, or a wait that ended: look at the order again

  const touch = touchFirst();
  const orderHold = createOrderHold(touch ? {} : { quiet: 0, every: 0 });
  const touched = () => {
    orderHold.touched(Date.now());
    pulse++;
  };

  let now = $state(Date.now());
  $effect(() => {
    const t = setInterval(() => (now = Date.now()), 60_000);
    return () => clearInterval(t);
  });

  let holding = $derived(down || hovering || (focused && !touch) || hold);
  let shown = $derived.by(() => {
    pulse;
    return orderHold.order(entries.map(e => e.key), holding, Date.now(), orb.restored);
  });
  $effect(() => {
    const wait = shown.wait;
    if (!wait) return;
    const t = setTimeout(() => pulse++, wait);
    return () => clearTimeout(t);
  });

  // Scrolling the list's pane counts as touching it.
  $effect(() => {
    if (!touch || !listEl) return;
    const onScroll = e => {
      if (e.target instanceof Node && e.target.contains(listEl)) touched();
    };
    window.addEventListener("scroll", onScroll, { capture: true, passive: true });
    return () => window.removeEventListener("scroll", onScroll, { capture: true });
  });

  // Day labels hold with the order: the groups as of the order last applied.
  let groupsShown = new Map();
  let ordered = $derived.by(() => {
    const byKey = new Map(entries.map(e => [e.key, e]));
    return shown.keys.map(k => byKey.get(k)).filter(Boolean);
  });

  // Sentence-case date labels split the one list (Today, Yesterday, Last 7 days, Last 30 days,
  // then months; working rows always under Today). They are items of the same list so rows can
  // slide across them, and they hold with the order.
  let items = $derived.by(() => {
    const out = [];
    const seen = new Map();
    let last = "";
    if (!shown.held) groupsShown = new Map(ordered.map(e => [e.key, entryLabel(e, now)]));
    for (const e of ordered) {
      const g = (shown.held && groupsShown.get(e.key)) || entryLabel(e, now);
      if (g && g !== last) {
        const n = seen.get(g) || 0;
        seen.set(g, n + 1);
        out.push({ key: n ? `g:${g}:${n}` : `g:${g}`, label: g });
        last = g;
      }
      out.push({ key: e.key, entry: e });
    }
    return out;
  });

  let activeTab = $derived(orb.shown);
  const moveMs = () => (reduced() ? 0 : 180);

  // Rows mount as the list scrolls (docs/DESIGN.md, Sidebar length): the first screens, then more
  // as a sentinel a screen below comes near; rows off screen skip rendering (content-visibility).
  const STEP = 80;
  let limit = $state(STEP);
  let drawn = $derived(items.length > limit ? items.slice(0, limit) : items);
  let sentinel = $state(null);
  $effect(() => {
    if (!sentinel || drawn.length >= items.length || typeof IntersectionObserver === "undefined") return;
    const io = new IntersectionObserver(([e]) => { if (e.isIntersecting) limit += STEP; }, { root: listEl?.closest(".scroll") || null, rootMargin: "0px 0px 100% 0px" });
    io.observe(sentinel);
    return () => io.disconnect();
  });

  // What Home holds back (older than 30 days, at rest): the list ends with how many, and reaching
  // that line or clicking it asks for the next page, once per count.
  let older = $derived(orb.home.older || 0);
  let olderEl = $state(null);
  let askedAt = -1;
  function askOlder() {
    if (!older || askedAt === older) return;
    askedAt = older;
    orb.send({ do: "older" });
  }
  $effect(() => {
    if (!olderEl || typeof IntersectionObserver === "undefined") return;
    const io = new IntersectionObserver(([e]) => { if (e.isIntersecting) askOlder(); }, { root: listEl?.closest(".scroll") || null });
    io.observe(olderEl);
    return () => io.disconnect();
  });
</script>

<div
  class="list"
  class:phone
  role="tablist"
  aria-orientation="vertical"
  aria-label="Conversations"
  tabindex="-1"
  bind:this={listEl}
  onpointerenter={e => { if (e.pointerType === "mouse") hovering = true; }}
  onpointerleave={() => (hovering = false)}
  onpointerdown={e => { if (e.pointerType !== "mouse") { down = true; touched(); } }}
  onpointerup={e => { if (e.pointerType !== "mouse") { down = false; touched(); } }}
  onpointercancel={e => { if (e.pointerType !== "mouse") { down = false; touched(); } }}
  onfocusin={() => (focused = true)}
  onfocusout={e => { if (!listEl?.contains(e.relatedTarget)) focused = false; }}
>
  {#each drawn as it (it.key)}
    <!-- Rows slide to their new place over 180 ms; a new row fades in over 150 ms. -->
    <div class="slot" class:label={!!it.label} animate:slideTo={{ duration: moveMs, easing: easeOut }} in:fadeT={{ duration: 150 }}>
      {#if it.label}
        <div class="group">{it.label}</div>
      {:else}
        <ActivityRow entry={it.entry} active={!!it.entry.tab && it.entry.tab === activeTab} {onOpen} {phone} list />
      {/if}
    </div>
  {/each}
  {#if drawn.length < items.length}
    <div class="sentinel" bind:this={sentinel} aria-hidden="true"></div>
  {:else if older > 0}
    <button type="button" class="group older press" bind:this={olderEl} onclick={askOlder}>Older conversations · {older}</button>
  {/if}
</div>

<style>
  .list {
    display: flex;
    flex-direction: column;
    gap: 2px;
    outline: none;
  }
  /* Off-screen rows skip layout and paint; their room is kept at their last size. */
  /* Their room is the one-line row's (34, 48 on a phone) and a label's (36) until first drawn. */
  .slot { min-width: 0; content-visibility: auto; contain-intrinsic-size: auto 34px; }
  .phone .slot { contain-intrinsic-size: auto 48px; }
  .slot.label { contain-intrinsic-size: auto 36px; }
  .sentinel { height: 1px; }
  .older { display: block; width: 100%; border: 0; background: none; text-align: left; cursor: pointer; }
  .older:hover { color: var(--fg); }
  /* Caption size, faint, no line or fill; 14 above each label but the first. */
  .group {
    padding: 14px 8px 4px;
    line-height: 18px;
    font-size: var(--caption);
    color: var(--faint);
  }
  .slot.label:first-child .group { padding-top: 4px; }
  .phone .group { padding: 14px 12px 4px; }
</style>
