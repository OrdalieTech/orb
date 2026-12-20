<script>
  import { onDestroy, onMount } from "svelte";
  import { orb } from "../lib/store.svelte.js";
  import { orbitWindows, resetSentence, windowWords } from "../lib/instrument.js";
  import { contextOf, readAgo, usageOf } from "../lib/conversation.js";
  import { reduced, easeDrawer } from "../lib/motion.js";
  import Dial from "./Dial.svelte";
  import Orbits from "./Orbits.svelte";

  // sheet: the phone's bottom sheet over the conversation; otherwise the wide page.
  let { sheet = false } = $props();

  let tab = $derived(orb.getTab(orb.activeTabId()));
  let usage = $derived(usageOf(orb, tab));
  let ctx = $derived(contextOf(tab));
  let now = $state(Date.now());
  const timer = setInterval(() => (now = Date.now()), 30000);
  onDestroy(() => clearInterval(timer));

  let wins = $derived(usage ? orbitWindows(usage.windows, now) : []);
  let caption = $derived([usage?.plan, readAgo(usage?.at, now)].filter(Boolean).join(" · "));
  let ow = $derived(sheet ? 340 : 520);
  let oh = $derived(sheet ? 236 : 360);

  function close() {
    orb.toggleUsage(false);
  }

  function onKey(e) {
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      close();
    }
  }

  // The sheet slides up with the drawer curve.
  function sheetIn(node) {
    if (reduced()) return { duration: 0 };
    return { duration: 260, easing: easeDrawer, css: t => `transform: translateY(${(1 - t) * 100}%)` };
  }
  function sheetOut() {
    if (reduced()) return { duration: 0 };
    return { duration: 200, easing: easeDrawer, css: t => `transform: translateY(${(1 - t) * 100}%)` };
  }

  onMount(() => {
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  });
</script>

{#snippet body()}
  <div class="title-card head">
    <span class="kanji">活動限界</span>
    <h1>Usage</h1>
    {#if caption}<span class="cap cap-line">{caption}</span>{/if}
  </div>
  <div class="use">
    {#if wins.length}
      <figure class="orbit-fig">
        <Orbits windows={usage.windows} big w={ow} h={oh} draw {now} />
      </figure>
    {/if}
    <div class="readouts">
      {#each wins as w (w.name)}
        <div class="ro">
          <span class="th big-num">{Math.round(w.used * 100)}</span>
          <span class="lbl"><b>% of the {windowWords(w)} used</b>{resetSentence(w.resets, now)}</span>
        </div>
      {/each}
      {#if ctx}
        <div class="ctx-row">
          <Dial value={ctx.value} size={96} big label="context {Math.round(ctx.value * 100)}%" />
          <div class="ro">
            <span class="th mid-num">{Math.round(ctx.value * 100)}</span>
            <span class="lbl"><b>% context, this conversation</b>{#if ctx.used && ctx.of}{ctx.used} of {ctx.of} tokens{/if}</span>
          </div>
        </div>
      {/if}
      {#if !wins.length && !ctx}
        <p class="meta">This conversation has not reported its plan or context yet.</p>
      {/if}
    </div>
  </div>
{/snippet}

{#if sheet}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="scrim" onclick={close}></div>
  <div class="sheet scroll" role="dialog" aria-label="Usage" in:sheetIn out:sheetOut>
    {@render body()}
    <button type="button" class="btn sheet-close" onclick={close}>close</button>
  </div>
{:else}
  <section class="page scroll" aria-label="Usage">
    {@render body()}
  </section>
{/if}

<style>
  .page {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 0 32px 24px;
    background: var(--panel);
  }
  .head { padding: 26px 0 72px; }
  .head .kanji { font-size: 34px; }
  .cap-line { padding-bottom: 2px; font-size: 13px; color: var(--meta); }
  .use {
    display: grid;
    grid-template-columns: minmax(0, 1.25fr) minmax(0, 1fr);
    gap: 0 40px;
    align-items: center;
  }
  .orbit-fig { margin: 0; display: flex; flex-direction: column; align-items: center; gap: 4px; }
  .readouts { display: flex; flex-direction: column; gap: 26px; justify-content: center; min-width: 0; }
  .ro { display: flex; align-items: baseline; gap: 12px; min-width: 0; }
  .big-num { font-size: 72px; line-height: 0.9; color: var(--fg); min-width: 1.2em; }
  .mid-num { font-size: 40px; line-height: 0.9; color: var(--fg); }
  .lbl { display: flex; flex-direction: column; font-size: 13.5px; color: var(--meta); line-height: 1.5; }
  .lbl b { font-weight: 500; color: var(--fg); }
  .ctx-row { display: flex; align-items: center; gap: 22px; }
  @media (max-width: 1100px) {
    .use { grid-template-columns: 1fr; gap: 32px; }
  }

  .scrim {
    position: fixed;
    inset: 0;
    z-index: 30;
    background: var(--backdrop);
    animation: fade-in 200ms var(--ease-out);
  }
  .sheet {
    position: fixed;
    left: 0;
    right: 0;
    bottom: 0;
    z-index: 31;
    max-height: 88dvh;
    overflow-y: auto;
    padding: 6px 20px calc(16px + var(--sab));
    border-radius: var(--r-box) var(--r-box) 0 0;
    background: var(--float);
  }
  .sheet .head { padding: 18px 0 20px; flex-wrap: wrap; row-gap: 6px; }
  .sheet .cap-line { flex-basis: 100%; padding: 0; }
  .sheet .use { grid-template-columns: 1fr; gap: 20px; }
  .sheet .readouts { gap: 20px; }
  .sheet .big-num { font-size: 60px; }
  .sheet-close { width: 100%; margin-top: 22px; min-height: 44px; }
</style>
