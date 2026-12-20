<script>
  import { onDestroy, onMount, untrack } from "svelte";
  import { orb } from "../lib/store.svelte.js";
  import { orbitWindows, resetSentence, warmth, windowWords } from "../lib/instrument.js";
  import { readAgo, usageAccounts } from "../lib/conversation.js";
  import { reduced, easeDrawer } from "../lib/motion.js";
  import Orbits from "./Orbits.svelte";

  // sheet: the phone's bottom sheet over the conversation; otherwise the wide page.
  let { sheet = false } = $props();

  // Home borrows the latest conversation on the aimed device that reported a plan.
  let tab = $derived(orb.getTab(orb.activeTabId()));
  let from = $derived(tab || (orb.state.tabs || []).find(x => x.peer === orb.getAim().machine?.id && x.usage?.windows?.length) || null);
  let peer = $derived(from?.peer || orb.getAim().machine?.id || orb.state.self);
  let u = $derived(usageAccounts(orb.accountsByPeer[peer], from));
  let now = $state(Date.now());
  const timer = setInterval(() => (now = Date.now()), 30000);
  onDestroy(() => clearInterval(timer));

  $effect(() => {
    const p = peer;
    if (p) untrack(() => orb.readMeta(p, "accounts").catch(() => {}));
  });

  const plural = (n, w) => `${n} ${w}${n === 1 ? "" : "s"}`;
  const title = s => (s ? s[0].toUpperCase() + s.slice(1) : "");
  const label = a => [a.provider_name || a.provider, title(a.plan)].filter(Boolean).join(" · ");
  const pct = w => Math.round(w.used * 100);

  let wins = $derived(u.current ? orbitWindows(u.current.windows, now) : []);
  let summary = $derived([
    u.accounts && `${plural(u.accounts, "account")} on ${plural(u.providers, "provider")}`,
    readAgo(from?.usage?.at, now),
  ].filter(Boolean).join(" · "));
  let ow = $derived(sheet ? 340 : 480);
  let oh = $derived(sheet ? 220 : 300);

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
    {#if summary}<span class="cap-line">{summary}</span>{/if}
  </div>
  {#if u.current}
    <div class="use">
      {#if wins.length}
        <figure class="orbit-fig">
          <Orbits windows={u.current.windows} big w={ow} h={oh} draw {now} />
        </figure>
      {/if}
      <div class="readouts">
        <p class="who">{label(u.current)}<small>{[u.current.name, tab ? "this conversation's provider" : "the latest conversation's provider"].filter(Boolean).join(" · ")}</small></p>
        {#each wins as w (w.name)}
          <div class="ro">
            <span class="th big-num {warmth(w.used, 0.9)}">{pct(w)}</span>
            <span class="lbl"><b>% of the {windowWords(w)} used</b>{resetSentence(w.resets, now)}</span>
          </div>
        {:else}
          <p class="meta">This account has not reported its plan limits yet.</p>
        {/each}
      </div>
    </div>
  {/if}
  {#if u.others.length}
    <p class="gl">{u.current ? "other accounts" : "accounts"}</p>
    <div class="grp">
      {#each u.others as a (a.provider + "/" + a.id)}
        <div class="row">
          <p class="n">{label(a)}<small>{a.name}</small></p>
          <div class="bars">
            {#each orbitWindows(a.windows, now) as w (w.name)}
              {@const tone = warmth(w.used, 0.9)}
              <div class="bar">
                <span>{w.name}</span>
                <span class="t"><b class={tone} style:width="{pct(w)}%"></b></span>
                <span class="v {tone}">{pct(w)}%</span>
                <small>{resetSentence(w.resets, now, true)}</small>
              </div>
            {:else}
              <span class="none">no plan limits reported</span>
            {/each}
          </div>
        </div>
      {/each}
    </div>
  {/if}
  {#if !u.current && !u.others.length}
    <p class="meta">No connected account has reported its plan yet.</p>
  {/if}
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
  .head { padding: 26px 0 28px; flex-wrap: wrap; row-gap: 8px; }
  .head .kanji { font-size: 34px; }
  .cap-line { flex-basis: 100%; font-size: 13px; color: var(--meta); }
  .use {
    display: grid;
    grid-template-columns: minmax(0, 1.1fr) minmax(0, 1fr);
    gap: 0 40px;
    align-items: center;
    margin-bottom: 28px;
  }
  .orbit-fig { margin: 0; display: flex; justify-content: center; }
  .readouts { display: flex; flex-direction: column; gap: 18px; justify-content: center; min-width: 0; }
  .who { font-size: 14px; font-weight: 500; color: var(--fg); }
  .who small, .n small { display: block; font-weight: 400; font-size: 12.5px; color: var(--meta); }
  .ro { display: flex; align-items: baseline; gap: 14px; min-width: 0; }
  .big-num { font-size: 64px; line-height: 0.9; color: var(--fg); min-width: 1.25em; letter-spacing: -0.03em; }
  .big-num.amber { color: var(--amber); }
  .big-num.rupture { color: var(--rupture); }
  .lbl { display: flex; flex-direction: column; font-size: 13.5px; color: var(--meta); line-height: 1.5; }
  .lbl b { font-weight: 500; color: var(--fg); }
  @media (max-width: 1100px) {
    .use { grid-template-columns: 1fr; gap: 24px; }
  }

  /* Every other account: one tonal group, a row each, its windows as short bars. */
  .gl { margin: 0 0 6px 2px; font-size: var(--secondary); color: var(--faint); }
  .grp { display: flex; flex-direction: column; gap: 2px; border-radius: var(--r-box); overflow: hidden; }
  .row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: 18px;
    align-items: center;
    padding: 11px 14px;
    background: var(--group);
  }
  .n { font-size: 14px; color: var(--fg); min-width: 0; }
  .bars { display: grid; grid-template-columns: repeat(2, 230px); gap: 8px 18px; }
  .bar {
    display: grid;
    grid-template-columns: 30px 1fr 40px;
    gap: 2px 8px;
    align-items: center;
    font: 12.5px var(--font-mono);
    color: var(--meta);
  }
  .bar .t { height: 1.25px; background: var(--track); position: relative; }
  .bar .t b { position: absolute; left: 0; top: -0.6px; height: 2.5px; background: var(--fg); }
  .bar .t b.amber { background: var(--amber); }
  .bar .t b.rupture { background: var(--rupture); }
  .bar .v { text-align: right; }
  .bar .v.amber { color: var(--amber); }
  .bar .v.rupture { color: var(--rupture); }
  .bar small { grid-column: 2 / 4; font: 12px var(--font-human); color: var(--faint); }
  .none { grid-column: 1 / -1; font-size: 12.5px; color: var(--faint); }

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
  .sheet .head { padding: 18px 0 18px; }
  .sheet .use { grid-template-columns: 1fr; gap: 16px; margin-bottom: 22px; }
  .sheet .readouts { gap: 14px; }
  .sheet .big-num { font-size: 54px; }
  /* The sheet is already the group's tone, so its rows sit a step down on the panel's. */
  .sheet .row { grid-template-columns: 1fr; gap: 10px; padding: 10px 12px; background: var(--panel); }
  .sheet .bars { grid-template-columns: 1fr; }
  .sheet-close { width: 100%; margin-top: 22px; min-height: 44px; }
</style>
