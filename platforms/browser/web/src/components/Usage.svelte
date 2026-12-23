<script module>
  // The last accounts read on each device, so Usage opens on it at once, after a reload too.
  const KEY = "orb.tab.usageRead";
  let kept = null;
  function keptReads() {
    if (!kept) {
      try { kept = JSON.parse(localStorage.getItem(KEY) || "{}") || {}; } catch { kept = {}; }
    }
    return kept;
  }
  function keepRead(peer, list, at) {
    kept = { ...keptReads(), [peer]: { at, list } };
    try { localStorage.setItem(KEY, JSON.stringify(kept)); } catch {}
    return kept;
  }
</script>

<script>
  import { onDestroy, onMount, untrack } from "svelte";
  import { Tween } from "svelte/motion";
  import { orb } from "../lib/store.svelte.js";
  import { orbitWindows, resetSentence, warmth, windowWords } from "../lib/instrument.js";
  import { dollars, modelOf, nameParts, readAgo, shareStep, spendRows, spentOn, usageAccounts, usageNote, usageOf } from "../lib/conversation.js";
  import { reduced, easeDrawer, easeOut } from "../lib/motion.js";
  import Orbits from "./Orbits.svelte";

  // sheet: the phone's bottom sheet over the conversation; otherwise the wide page.
  let { sheet = false } = $props();

  // On New, the route stands for the conversation: its device, its model's provider and that
  // provider's plan on the device, never another conversation's (docs/DESIGN.md, Plan or spend).
  let tab = $derived(orb.getTab(orb.activeTabId()));
  let from = $derived.by(() => {
    void orb.aimVersion;
    void orb.defaultsByPeer;
    if (tab) return tab;
    const machine = orb.getAim().machine;
    return machine ? { peer: machine.id, model: modelOf(orb, null).model, usage: usageOf(orb, null) } : null;
  });
  let peer = $derived(from?.peer || orb.getAim().machine?.id || orb.state.self);
  let reads = $state.raw(keptReads());
  let u = $derived(usageAccounts(orb.accountsByPeer[peer] || reads[peer]?.list, from));
  // What the device spent this week on providers it pays by API key: on their accounts, and a
  // row of its own only for a provider no account lists (docs/DESIGN.md, Plan or spend).
  let machine = $derived(orb.getMachine(peer));
  let spend = $derived(spendRows(machine, orb.accountsByPeer[peer] || reads[peer]?.list, u.current));
  const spentIf = a => (a?.windows || []).some(w => Number.isFinite(w?.left)) ? 0 : spentOn(machine, a?.provider);
  let now = $state(Date.now());
  const timer = setInterval(() => (now = Date.now()), 30000);
  onDestroy(() => clearInterval(timer));

  // Every opening reads the accounts again; the page shows the last read meanwhile.
  let reading = $state(false);
  $effect(() => {
    const p = peer;
    if (!p) return;
    untrack(() => {
      reading = true;
      orb.readMeta(p, "accounts")
        .then(() => {
          const list = orb.accountsByPeer[p];
          if (list) reads = keepRead(p, list, Date.now());
        })
        .catch(() => {})
        .finally(() => {
          if (peer === p) reading = false;
        });
    });
  });

  const plural = (n, w) => `${n} ${w}${n === 1 ? "" : "s"}`;
  const title = s => (s ? s[0].toUpperCase() + s.slice(1) : "");
  // Before the first read only the model's provider id is known: the device's provider list names it.
  const providerName = a => (a.provider_name && a.provider_name !== a.provider ? a.provider_name : (orb.providersByPeer[peer] || []).find(p => p.id === a.provider)?.name || a.provider);
  // An API key has no plan to name: the provider as the accounts list it.
  const label = a => [providerName(a), a.auth === "api_key" || /^api$/i.test(a.plan || "") ? "" : title(a.plan)].filter(Boolean).join(" · ");
  const keyOf = a => `${a.provider}/${a.id || ""}`;

  // Numbers and arcs ease from what they showed to what was read.
  let shares = $derived.by(() => {
    const out = {};
    for (const a of [u.current, ...u.others]) {
      if (!a) continue;
      for (const w of orbitWindows(a.windows, now)) out[`${keyOf(a)}|${w.name}`] = w.used;
    }
    return out;
  });
  const shown = Tween.of(() => shares, { duration: reduced() ? 0 : 420, easing: easeOut, interpolate: shareStep });
  const used = (a, w) => shown.current[`${keyOf(a)}|${w.name}`] ?? w.used;
  const pct = (a, w) => Math.round(used(a, w) * 100);
  const easedWindows = a => (a.windows || []).map(w => {
    const v = shown.current[`${keyOf(a)}|${w.name}`];
    return Number.isFinite(v) ? { ...w, left: 100 - v * 100 } : w;
  });

  let wins = $derived(u.current ? orbitWindows(u.current.windows, now) : []);
  let readAt = $derived(reads[peer]?.at || from?.usage?.at || 0);
  let summary = $derived([
    u.accounts && `${plural(u.accounts, "account")} on ${plural(u.providers, "provider")}`,
    readAgo(readAt, now) || (reading ? "reading" : ""),
  ].filter(Boolean).join(" · "));
  let currentSub = $derived(u.current ? [u.current.name, tab ? "this conversation's provider" : "the new conversation's provider"].filter(Boolean).join(" · ") : "");

  // The pane's width decides the arrangement: under 720 the current account stacks (name and
  // numbers, then the orbits at most 300 wide), under 560 each account's bars go under its name.
  let paneW = $state(typeof window === "undefined" ? 1280 : sheet ? window.innerWidth : window.innerWidth - (orb.wide ? orb.sidebarWidth : 0));
  let narrow = $derived(paneW < 720);
  let phone = $derived(paneW < 560);
  let pad = $derived(sheet ? 40 : paneW < 560 ? 40 : 64);
  let ow = $derived.by(() => {
    const room = Math.min(960, paneW - pad);
    return Math.max(200, Math.round(narrow ? Math.min(300, room) : Math.min(480, ((room - 40) * 1.1) / 2.1)));
  });
  let oh = $derived(Math.round(ow * 0.625));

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

{#snippet nm(name)}{#each nameParts(name) as part, i}{#if i}<wbr />{/if}{part}{/each}{/snippet}

{#snippet body()}
  <div class="col" class:narrow class:phone>
    <div class="title-card head">
      <span class="kanji">活動限界</span>
      <h1>Usage</h1>
      {#if summary}<span class="cap-line">{summary}</span>{/if}
    </div>
    <div class="read" class:on={reading} aria-hidden="true"><i></i></div>
    {#if u.current}
      {@const cur = u.current}
      <div class="use" class:alone={!wins.length}>
        <div class="readouts">
          <p class="who">
            <span class="clamp" title={label(cur)}>{label(cur)}</span>
            {#if currentSub}<small class="clamp" title={currentSub}>{@render nm(currentSub)}</small>{/if}
          </p>
          {#each wins as w (w.name)}
            {@const v = used(cur, w)}
            <div class="ro">
              <span class="th big-num {warmth(v, 0.9)}">{pct(cur, w)}</span>
              <span class="lbl"><b>% of the {windowWords(w)} used</b>{resetSentence(w.resets, now)}</span>
            </div>
          {:else}
            {#if spentIf(cur) && !cur.paused}
              <div class="ro">
                <span class="th big-num">{dollars(spentIf(cur))}</span>
                <span class="lbl"><span><b>spent on {cur.provider} this week</b>, on {machine?.name || "this computer"}</span></span>
              </div>
            {:else}
              <p class="none">{usageNote(cur, u.read)}</p>
            {/if}
          {/each}
        </div>
        {#if wins.length}
          <figure class="orbit-fig">
            <Orbits windows={easedWindows(cur)} big w={ow} h={oh} draw {now} />
          </figure>
        {/if}
      </div>
    {/if}
    {#if u.others.length || spend.length}
      <p class="gl">{u.current ? "other accounts" : "accounts"}</p>
      <div class="grp">
        {#each u.others as a (keyOf(a))}
          {@const ws = orbitWindows(a.windows, now)}
          <div class="row" class:sp={!ws.length && !!spentIf(a) && !a.paused}>
            <p class="n">
              <span class="clamp" title={label(a)}>{label(a)}</span>
              {#if a.name}<small class="clamp" title={a.name}>{@render nm(a.name)}</small>{/if}
            </p>
            <div class="bars" class:two={ws.length > 1}>
              {#each ws as w (w.name)}
                {@const tone = warmth(used(a, w), 0.9)}
                <div class="bar">
                  <span>{w.name}</span>
                  <span class="t"><b class={tone} style:width="{pct(a, w)}%"></b></span>
                  <span class="v {tone}">{pct(a, w)}%</span>
                  <small>{resetSentence(w.resets, now, true)}</small>
                </div>
              {:else}
                {#if spentIf(a) && !a.paused}
                  <span class="sv num">{dollars(spentIf(a))} this week</span>
                {:else}
                  <span class="none">{usageNote(a, u.read)}</span>
                {/if}
              {/each}
            </div>
          </div>
        {/each}
        {#each spend as s (s.provider)}
          <div class="row sp">
            <p class="n"><span class="clamp" title={s.label}>{s.label}</span></p>
            <span class="sv num">{s.value}</span>
          </div>
        {/each}
      </div>
    {/if}
    {#if !u.current && !u.others.length && !spend.length}
      <p class="meta">{reading ? "Reading the connected accounts." : "No connected account has reported its plan yet."}</p>
    {/if}
  </div>
{/snippet}

{#if sheet}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="scrim" onclick={close}></div>
  <div class="sheet scroll" role="dialog" aria-label="Usage" bind:clientWidth={paneW} in:sheetIn out:sheetOut>
    {@render body()}
    <button type="button" class="btn sheet-close" onclick={close}>close</button>
  </div>
{:else}
  <section class="page scroll" aria-label="Usage" bind:clientWidth={paneW}>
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
  .page:has(.phone) { padding: 0 20px 20px; }
  /* Content keeps its reading width and centres on large windows. */
  .col { max-width: 960px; margin: 0 auto; }
  .head { padding: 26px 0 0; flex-wrap: wrap; row-gap: 8px; }
  /* Four kanji squeeze by twice what a two-kanji card does. */
  .head .kanji { margin-right: -0.72em; }
  .cap-line { flex-basis: 100%; font-size: 13px; color: var(--meta); }

  /* The read line: 2px under the summary while the accounts are read; its room is kept so
     nothing moves when it goes. */
  .read { position: relative; height: 2px; margin: 12px 0 24px; overflow: hidden; }
  .read i {
    position: absolute;
    top: 0;
    bottom: 0;
    left: 0;
    width: 28%;
    background: var(--faint);
    opacity: 0;
    transition: opacity 120ms var(--ease-out);
  }
  .read.on i { opacity: 1; animation: reading 1.1s var(--ease-in-out) infinite; }
  @keyframes reading { from { transform: translateX(-100%); } to { transform: translateX(360%); } }
  @media (prefers-reduced-motion: reduce) {
    .read.on i { width: 100%; opacity: 0.5; animation: none; }
  }

  .use {
    display: grid;
    grid-template-columns: minmax(0, 1.1fr) minmax(0, 1fr);
    grid-template-areas: "orbit text";
    gap: 0 40px;
    align-items: center;
    margin-bottom: 28px;
  }
  .use.alone { grid-template-columns: minmax(0, 1fr); grid-template-areas: "text"; }
  .orbit-fig { grid-area: orbit; margin: 0; display: flex; justify-content: center; min-width: 0; }
  .readouts { grid-area: text; display: flex; flex-direction: column; gap: 18px; justify-content: center; min-width: 0; }
  .who { font-size: 14px; font-weight: 500; color: var(--fg); min-width: 0; }
  .who small, .n small { font-weight: 400; font-size: 12.5px; color: var(--meta); }
  /* Names and accounts wrap to a second line before they ellipsize; the title shows them whole. */
  .clamp {
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    overflow: hidden;
    overflow-wrap: anywhere;
  }
  .ro { display: flex; align-items: baseline; gap: 14px; min-width: 0; }
  .big-num { flex: none; font-size: 64px; line-height: 0.9; color: var(--fg); min-width: 1.25em; letter-spacing: -0.03em; }
  .big-num.amber { color: var(--amber); }
  .big-num.rupture { color: var(--rupture); }
  .lbl { display: flex; flex-direction: column; min-width: 0; font-size: 13.5px; color: var(--meta); line-height: 1.5; }
  .lbl b { font-weight: 500; color: var(--fg); }

  /* Narrow panes: the account and its numbers first, then the orbits, centred. */
  .narrow .use { grid-template-columns: minmax(0, 1fr); grid-template-areas: "text" "orbit"; gap: 24px; }
  .narrow .readouts { gap: 14px; }
  .narrow .big-num { font-size: 54px; }

  /* Every other account: one tonal group, a row each, its windows as short bars. */
  .gl { margin: 0 0 6px 2px; font-size: var(--secondary); color: var(--faint); }
  .grp { display: flex; flex-direction: column; gap: 2px; border-radius: var(--r-box); overflow: hidden; }
  .row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: 10px 18px;
    align-items: center;
    padding: 11px 14px;
    background: var(--group);
  }
  .n { font-size: 14px; color: var(--fg); min-width: 0; }
  .bars { display: grid; grid-template-columns: 230px; gap: 8px 18px; }
  .bars.two { grid-template-columns: repeat(2, 230px); }
  .narrow .bars.two { grid-template-columns: 230px; }
  .phone .row { grid-template-columns: minmax(0, 1fr); }
  .phone .bars, .phone .bars.two { grid-template-columns: minmax(0, 1fr); }
  /* A provider paid by API key: its week's spend on the right, on phones too. */
  .phone .row.sp { grid-template-columns: minmax(0, 1fr) auto; }
  .sv { justify-self: end; font-size: 12.5px; font-weight: 300; color: var(--meta); white-space: nowrap; }
  .bar {
    display: grid;
    grid-template-columns: 30px minmax(0, 1fr) 40px;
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
    border-radius: var(--r-win) var(--r-win) 0 0;
    background: var(--float);
  }
  .sheet .head { padding-top: 18px; }
  .sheet .read { margin: 10px 0 18px; }
  .sheet .use { margin-bottom: 22px; }
  /* The sheet is already the group's tone, so its rows sit a step down on the panel's. */
  .sheet .row { padding: 10px 12px; background: var(--panel); }
  .sheet-close { display: block; width: 100%; max-width: 960px; margin: 22px auto 0; min-height: 44px; }
</style>
