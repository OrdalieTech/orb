<script>
  import { onDestroy, onMount, tick } from "svelte";
  import { orb } from "../lib/store.svelte.js";
  import { clock, entryState, fieldTraces, finishedDot, money, STATE_RANK, traceTone } from "../lib/instrument.js";
  import { flip } from "svelte/animate";
  import { easeOut, firstThisSession, reduced } from "../lib/motion.js";
  import { createOrderHold, touchFirst } from "../lib/orderHold.js";
  import { named } from "../lib/utils.js";
  import ActivityField from "./ActivityField.svelte";
  import Dial from "./Dial.svelte";
  import Trace from "./Trace.svelte";

  // One row per open conversation: what needs you first, then what works, then the rest, each
  // group by latest activity as the view orders Home.
  let entries = $derived(orb.home.entries || []);
  let rows = $derived.by(() => {
    const order = new Map(entries.map((e, i) => [e.tab, i]));
    return (orb.state.tabs || [])
      .map(t => {
        const e = entries.find(x => x.tab === t.id) || null;
        const m = orb.getMachine(t.peer);
        const state = entryState(e, t);
        return {
          t,
          e,
          state,
          where: e?.where || (m?.self ? "this tab" : m?.name || t.where || ""),
          hue: e?.hue ?? m?.hue ?? 0,
          detail: e?.detail || (t.ask ? t.ask.title || t.ask.message : ""),
          at: order.get(t.id) ?? 1e9,
        };
      })
      .sort((a, b) => STATE_RANK[a.state] - STATE_RANK[b.state] || a.at - b.at);
  });

  let query = $state("");
  let filterOpen = $state(false);
  let filterEl = $state(null);
  let matched = $derived.by(() => {
    const q = query.trim().toLowerCase();
    if (!q) return rows;
    return rows.filter(r => [named(r.t.title), r.where, r.detail].some(x => String(x || "").toLowerCase().includes(q)));
  });

  // The roster holds its order while someone is about to tap or click a row, as the sidebar does
  // (docs/DESIGN.md, "Sidebar order"): under the pointer, while filtering, and on touch while a
  // finger is down or it scrolls, for 1.5 s after, then at most once every 2 s.
  const touch = touchFirst();
  const orderHold = createOrderHold(touch ? {} : { quiet: 0, every: 0 });
  let hovering = $state(false);
  let down = $state(false);
  let pulse = $state(0);
  const touched = () => {
    orderHold.touched(Date.now());
    pulse++;
  };
  let held = $derived.by(() => {
    pulse;
    return orderHold.order(matched.map(r => r.t.id), hovering || down || filterOpen || !!query, Date.now());
  });
  $effect(() => {
    const wait = held.wait;
    if (!wait) return;
    const t = setTimeout(() => pulse++, wait);
    return () => clearTimeout(t);
  });
  let shown = $derived.by(() => {
    const byId = new Map(matched.map(r => [r.t.id, r]));
    return held.keys.map(id => byId.get(id)).filter(Boolean);
  });
  const moveMs = () => (reduced() ? 0 : 180);

  // The activity field heads the roster while at least one listed conversation has a trace.
  let traced = $derived(fieldTraces(shown));
  let fieldW = $state(0);

  let working = $derived(rows.filter(r => r.state === "working").length);
  let asking = $derived(rows.filter(r => r.state === "asking").length);
  let failed = $derived(rows.filter(r => r.state === "failed").length);

  let selected = $state(0);
  $effect(() => {
    if (selected >= shown.length) selected = Math.max(0, shown.length - 1);
  });

  // A row starts with its title; state is carried by text only: the preview line under the title
  // and the elapsed cell (the running time in amber while working, "now" in red ink when it needs
  // you). At rest the view has no duration, so the cell stays empty.
  // On the first opening of a session the rows rise in; later openings are instant.
  const stagger = !reduced() && firstThisSession("overview");

  let now = $state(Date.now());
  const timer = setInterval(() => (now = Date.now()), 1000);
  onDestroy(() => clearInterval(timer));

  let listEl = $state(null);

  // Wide panes drop columns as they narrow (docs/DESIGN.md, Layout): below 720 cost goes, then
  // context under 600, then the trace under 480; device and trace slim down from 1100.
  let paneW = $state(typeof window === "undefined" ? 1280 : window.innerWidth - (orb.wide ? orb.sidebarWidth : 0));
  let roomy = $derived(paneW >= 1100);
  let showCost = $derived(paneW >= 720);
  let showCtx = $derived(paneW >= 600);
  let showTrace = $derived(paneW >= 480);
  let traceW = $derived(roomy ? 136 : showCost ? 96 : 72);
  let cols = $derived(["minmax(0, 1fr)", roomy ? "150px" : showCost ? "120px" : "110px", showTrace && `${traceW}px`, "60px", showCost && "56px", showCtx && "64px"].filter(Boolean).join(" "));

  function open(r) {
    if (!r) return;
    if (r.t.ask) orb.openAsk(r.t.id);
    else orb.focus(r.t.id);
  }

  async function select(i) {
    selected = Math.max(0, Math.min(shown.length - 1, i));
    await tick();
    listEl?.querySelector(`[data-i="${selected}"]`)?.scrollIntoView({ block: "nearest" });
  }

  function onKey(e) {
    if (e.ctrlKey || e.metaKey || e.altKey || e.isComposing) return;
    if (orb.launcherMode || orb.modelDeckOpen || orb.pickerState || orb.shortcutsOpen || orb.screen !== "app") return;
    const inFilter = e.target === filterEl;
    if (inFilter) {
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        query = "";
        filterOpen = false;
        filterEl.blur();
      } else if (e.key === "ArrowDown" || e.key === "ArrowUp" || e.key === "Enter") {
        filterEl.blur();
      } else {
        return;
      }
    }
    const t = e.target;
    if (!inFilter && t && (t.tagName === "INPUT" || t.tagName === "TEXTAREA" || t.isContentEditable)) return;
    const r = shown[selected];
    if (e.key === "ArrowDown" || e.key === "j") { e.preventDefault(); select(selected + 1); }
    else if (e.key === "ArrowUp" || e.key === "k") { e.preventDefault(); select(selected - 1); }
    else if (e.key === "Enter") { e.preventDefault(); open(r); }
    else if (e.key === "a" && r?.t.ask) { e.preventDefault(); orb.openAsk(r.t.id); }
    else if (e.key === "/") {
      e.preventDefault();
      filterOpen = true;
      tick().then(() => filterEl?.focus());
    }
  }

  onMount(() => {
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  });
</script>

<section class="overview" class:wide={orb.wide} class:slim={!roomy} aria-label="Overview" bind:clientWidth={paneW}>
  <div class="title-card ov-head">
    {#if !orb.wide}
      <button type="button" class="back press" onclick={() => orb.toggleOverview()} aria-label="Back">
        <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path d="M10 3 5 8l5 5" /></svg>
      </button>
    {/if}
    <span class="kanji">一覧</span>
    <h1>Overview</h1>
    <span class="counts num">
      <span>{rows.length} conversation{rows.length === 1 ? "" : "s"}</span>{#if working}{" · "}<b class="a">{working} working</b>{/if}{#if asking}{" · "}<b class="r">{asking} needs you</b>{/if}{#if failed}{" · "}<span>{failed} failed</span>{/if}
    </span>
    {#if filterOpen || query}
      <input bind:this={filterEl} class="filter" type="search" bind:value={query} placeholder="filter" aria-label="Filter conversations" spellcheck="false" />
    {/if}
  </div>

  {#if traced.length}
    <div class="field" bind:clientWidth={fieldW}>
      <ActivityField traces={traced} w={fieldW} h={orb.wide ? 136 : 118} />
    </div>
  {/if}

  <div class="roster scroll" bind:this={listEl} role="listbox" aria-label="Conversations" tabindex="-1"
    onpointerenter={e => { if (e.pointerType === "mouse") hovering = true; }}
    onpointerleave={() => (hovering = false)}
    onpointerdown={e => { if (e.pointerType !== "mouse") { down = true; touched(); } }}
    onpointerup={e => { if (e.pointerType !== "mouse") { down = false; touched(); } }}
    onpointercancel={e => { if (e.pointerType !== "mouse") { down = false; touched(); } }}
    onscroll={() => { if (touch) touched(); }}>
    {#if orb.wide}
      <div class="rh" aria-hidden="true" style:grid-template-columns={cols}>
        <span>conversation</span><span>device</span>{#if showTrace}<span>output, 10 min</span>{/if}
        <span class="n">elapsed</span>{#if showCost}<span class="n">cost</span>{/if}{#if showCtx}<span class="n">context</span>{/if}
      </div>
    {/if}
    {#each shown as r, i (r.t.id)}
      {@const since = r.t.since || r.e?.since || 0}
      {@const elapsed = r.state === "asking" ? "now" : r.state === "working" && since > 0 ? clock(Math.max(0, now - since)) : ""}
      {@const pct = r.t.context > 0 ? Math.round(r.t.context * 100) : null}
      {@const dot = finishedDot(r.e, r.t)}
      <div
        class="rr press {r.state}"
        animate:flip={{ duration: moveMs, easing: easeOut }}
        class:sel={i === selected}
        class:strong={dot}
        class:rise={stagger}
        style:animation-delay={stagger ? `${i * 20}ms` : undefined}
        role="option"
        tabindex="-1"
        aria-selected={i === selected}
        data-i={i}
        style:grid-template-columns={orb.wide ? cols : undefined}
        onclick={() => { selected = i; open(r); }}
        onkeydown={() => {}}
        onpointerenter={() => (selected = i)}
        oncontextmenu={ev => { ev.preventDefault(); orb.openTabMenu(r.t); }}
      >
        <div class="c">
          <div class="t" title={named(r.t.title)}>{named(r.t.title)}</div>
          {#if r.detail}<div class="s" class:mono={r.state === "working" && !!r.e?.detail} title={r.detail}>{r.detail}</div>{/if}
        </div>
        <span class="w" title={r.where}><span class="dev" style:--u={r.hue ? `var(--hue${r.hue})` : undefined}></span><span class="wn">{r.where}</span></span>
        {#if showTrace || !orb.wide}
          <span class="tr">
            <Trace trace={r.t.trace} w={orb.wide ? traceW : paneW < 380 ? 52 : 76} h={orb.wide ? 24 : 18} tone={traceTone(r.state)} live={r.state === "working"} />
          </span>
        {/if}
        <span class="lt n el" class:run={r.state === "working"} class:ask={r.state === "asking"}>{elapsed}{#if dot}<i class="dot" aria-label="New answer"></i>{/if}</span>
        {#if showCost && orb.wide}<span class="lt n cost">{money(r.t.cost)}</span>{/if}
        {#if showCtx || !orb.wide}<span class="x n">{#if pct !== null}<Dial value={r.t.context} size={18} />{pct}{/if}</span>{/if}
      </div>
    {/each}
    {#if !shown.length}
      <p class="none">{query ? "Nothing matches." : "No conversations yet."}</p>
    {/if}
  </div>

  {#if orb.wide}
    <div class="keys">
      <span><span class="key">↑↓</span>select</span>
      <span><span class="key">⏎</span>open</span>
      <span><span class="key">a</span>answer</span>
      <span><span class="key">/</span>filter</span>
    </div>
  {/if}
</section>

<style>
  .dot { display: inline-block; width: 7px; height: 7px; margin-left: 6px; border-radius: 50%; background: var(--active); vertical-align: 1px; }
  .overview {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
    padding: 0 28px;
    background: var(--panel);
  }
  /* Content keeps its reading width and centres on large windows; the roster scrolls full width. */
  .ov-head, .keys { width: 100%; max-width: 1200px; margin-inline: auto; }
  .rh, .rr { width: 100%; max-width: 1200px; margin-inline: auto; }
  .ov-head { padding: 26px 4px 18px; flex-wrap: wrap; row-gap: 8px; }
  .counts { color: var(--meta); font-size: 13px; padding-bottom: 2px; }
  .counts b { font-weight: 600; }
  .counts > * { white-space: nowrap; }
  .counts .a { color: var(--amber); }
  .counts .r { color: var(--rupture-ink); }
  .back {
    display: grid;
    place-items: center;
    width: 36px;
    height: 36px;
    margin: 0 -6px 0 -10px;
    align-self: center;
    padding: 0;
    border: 0;
    border-radius: var(--r-row);
    background: transparent;
    color: var(--meta);
    cursor: pointer;
  }
  /* Inset 32 from the pane's sides (its own 28 plus 4) and 16 above the roster. */
  .field { flex-shrink: 0; min-width: 0; margin: 0 max(4px, calc((100% - 1192px) / 2)) 16px; }
  .filter {
    margin-left: auto;
    width: 220px;
    height: 30px;
    padding: 0 10px;
    border: 0;
    border-radius: var(--r-row);
    background: var(--raised);
    color: var(--fg);
    font-size: var(--ui);
    outline: none;
  }
  .roster {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    display: flex;
    flex-direction: column;
    gap: 2px;
    outline: none;
  }
  .rh, .rr {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 150px 136px 60px 56px 64px;
    column-gap: 16px;
    align-items: center;
    padding: 0 12px;
  }
  .slim .rh, .slim .rr { column-gap: 12px; }
  .rh { min-height: 30px; font-size: var(--secondary); color: var(--faint); flex-shrink: 0; }
  .n { text-align: right; justify-content: flex-end; }
  /* Rows are transparent; hover and selection are a raised fill. */
  .rr {
    min-height: 60px;
    flex-shrink: 0;
    border-radius: var(--r-row);
    background: transparent;
    cursor: pointer;
    transition: background-color var(--t-fast) var(--ease-out), transform 100ms var(--ease-out);
  }
  .rr.sel { background: var(--raised); }
  /* On the first opening of a session rows fade and rise 4px over 180 ms, 20 ms apart. */
  .rr.rise { animation: rise-in 180ms var(--ease-out) both; }
  .c { min-width: 0; padding: 8px 0; }
  /* A title wraps to a second line before it ellipsizes; the row's title attribute shows it whole. */
  .t {
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    overflow: hidden;
    overflow-wrap: break-word;
    font-size: 14.5px;
    font-weight: 600;
    line-height: 1.35;
  }
  .s { font-size: 13px; color: var(--meta); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .s.mono { font-family: var(--font-mono); font-size: 12.5px; }
  .asking .s { color: var(--rupture-ink); }
  .failed .s { color: var(--fail-ink); }
  .done .t, .idle .t { font-weight: 500; color: var(--mute); }
  /* A finished answer not seen yet: the title semibold, the elapsed column in ink with its dot. */
  .rr.strong .t { font-weight: 600; color: var(--fg); }
  .rr.strong .el { color: var(--fg); }
  .w {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
    font-size: 13px;
    color: var(--mute);
    white-space: nowrap;
  }
  .wn {
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    overflow: hidden;
    overflow-wrap: break-word;
    white-space: normal;
    line-height: 1.3;
  }
  .tr { display: flex; min-width: 0; }
  .lt { font-size: 14px; color: var(--mute); }
  .el { color: var(--faint); }
  .el.run { color: var(--amber); }
  .el.ask { color: var(--rupture-ink); font-weight: 400; }
  .x {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    font-family: var(--font-mono);
    font-size: var(--secondary);
    color: var(--meta);
  }
  .none { padding: 18px 12px; font-size: var(--secondary); color: var(--faint); }
  .keys {
    display: flex;
    gap: 18px;
    padding: 16px 4px 20px;
    font-size: var(--secondary);
    color: var(--faint);
    flex-shrink: 0;
  }
  .keys span { display: inline-flex; align-items: center; gap: 7px; }

  /* Phones: the roster as two-line rows with no leading mark: title and preview, then device,
     trace, elapsed and the context dial. */
  @media (max-width: 799px) {
    .overview { padding: 0 10px; }
    .ov-head { padding: 12px 8px 12px; }
    .ov-head .kanji { font-size: 30px; }
    .counts { flex-basis: 100%; font-size: var(--secondary); }
    .filter { margin-left: 0; width: 100%; }
    /* 16 from the sides (the pane's 10 plus 6), 10 above the roster. */
    .field { margin: 0 6px 10px; }
    .roster { padding-bottom: calc(12px + var(--sab)); }
    .rr {
      grid-template-areas:
        "c c c c"
        "w tr el x";
      grid-template-columns: minmax(0, 1fr) 76px 46px 48px;
      column-gap: 12px;
      row-gap: 4px;
      padding: 10px 12px 12px;
    }
    @media (max-width: 379px) {
      .rr { grid-template-columns: minmax(0, 1fr) 52px 42px 44px; column-gap: 8px; padding-inline: 10px; }
    }
    .rr.sel { background: transparent; }
    .rr:active { background: var(--raised); }
    .c { grid-area: c; padding: 0; }
    .w { grid-area: w; }
    .tr { grid-area: tr; }
    .el { grid-area: el; }
    .cost { display: none; }
    .x { grid-area: x; }
  }
</style>
