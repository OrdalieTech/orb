<script>
  import { onDestroy, untrack } from "svelte";
  import { orb } from "../lib/store.svelte.js";
  import { clock, liveStep } from "../lib/instrument.js";
  import { capRows, LINGER_MS, listRows, listWanted, pillSlot, pillState, queuedRows, rowStamp } from "../lib/pill.js";
  import { chipLabel } from "../lib/log.js";
  import Stamp from "./Stamp.svelte";
  import Trace from "./Trace.svelte";
  import { easeOut, reduced } from "../lib/motion.js";

  // The running pill, centred above the composer (docs/DESIGN.md, Running pill, Waiting, Process
  // list, Queued messages): 作業中 and the step in the present with `+N`, the live trace, the run's
  // time and esc. A turn left open on background work says 待機 and `waiting on` its newest job.
  // Over it, the process list of everything else the turn runs; under it, what was sent during
  // the run and has not landed. chip: the log's new message chip, which takes the pill's place
  // (never both, docs/DESIGN.md, New message chip); remote and hue give it the device diamond.
  let { tab, activity, rows = [], entry = null, chip = null, remote = false, hue = 0, onChip = () => {} } = $props();

  let tabKey = $derived(tab?.id || "");
  // The view reports a turn left open on background work as waiting, not busy: the pill stays.
  let working = $derived(!!tab?.busy || !!tab?.waiting);
  let deferred = $derived(!!tab?.ask && orb.isAskDeferred(tab));

  // The view's processes, in the present tense. None (null or left out) is none: the log's steps
  // say what was done, in the past, and are never read as what runs now.
  let procs = $derived((tab?.processes || []).map((p, i) => ({ ...p, id: p.id || `p${i}` })));
  let step = $derived(liveStep(rows));
  let ps = $derived(pillState(tab, procs));

  let now = $state(Date.now());
  let timer = null;
  $effect(() => {
    clearInterval(timer);
    if (working) timer = setInterval(() => (now = Date.now()), 1000);
    return () => clearInterval(timer);
  });
  onDestroy(() => clearInterval(timer));
  // Working: the run's time in amber. Waiting: the newest job's time in meta. The view leaves the
  // run's start out while it waits and when it answers after the job, so the pill keeps it for
  // the whole turn.
  let turnSince = $state({});
  $effect(() => {
    const id = tabKey, since = tab?.since || 0, on = working;
    untrack(() => {
      if (since && turnSince[id] !== since) turnSince = { ...turnSince, [id]: since };
      else if (!on && turnSince[id]) turnSince = { ...turnSince, [id]: 0 };
    });
  });
  let started = $derived(ps.waiting ? ps.started : tab?.since || turnSince[tabKey] || step?.started || 0);
  let time = $derived(started ? clock(Math.max(0, now - started)) : "");

  // The list keeps a finished process 1.5 s with 完了 before it goes.
  let listed = $state([]);
  $effect(() => {
    const next = procs;
    const except = ps.current;
    listed = listRows(untrack(() => listed), next, Date.now(), except);
  });
  $effect(() => {
    const pending = listed.filter(p => p.doneAt);
    if (!pending.length) return;
    const wait = Math.max(0, Math.min(...pending.map(p => p.doneAt + LINGER_MS - Date.now()))) + 20;
    const t = setTimeout(() => (listed = listRows(listed, untrack(() => procs), Date.now(), untrack(() => ps.current))), wait);
    return () => clearTimeout(t);
  });

  // Shown by itself while a subagent, a job or a peer is live; the pill toggles it.
  let toggled = $state({});
  let listOpen = $derived(toggled[tabKey] ?? (listWanted(procs) || ps.waiting));
  let allRows = $state({});
  let cap = $derived(capRows(listed, !!allRows[tabKey]));
  let showList = $derived(working && listOpen && listed.length > 0);
  let foldable = $derived(listed.length > 0);

  let queued = $derived(queuedRows(tab?.queued));

  // A row opens what it was given and returned.
  let expanded = $state({});
  let detail = $state({});
  async function toggleRow(p) {
    const id = `${tabKey}:${p.id}`;
    const next = !expanded[id];
    expanded = { ...expanded, [id]: next };
    if (!next || p.kind !== "tool" || detail[id] !== undefined) return;
    detail = { ...detail, [id]: null };
    try {
      const res = await orb.ask("detail", { tab: tab.id, key: String(p.id).replace(/^tool:/, "") });
      detail = { ...detail, [id]: res || false };
    } catch {
      detail = { ...detail, [id]: false };
    }
  }

  // Appears with a 160 ms fade and 6px rise when the agent starts, leaves with a 120 ms fade.
  function pillIn() {
    if (reduced()) return { duration: 0 };
    return { duration: 160, easing: easeOut, css: t => `opacity: ${t}; transform: translateY(${(1 - t) * 6}px)` };
  }
  // The step's fly: in from below, out upward, 160 ms; cut under reduced motion.
  function stepIn() {
    if (reduced()) return { duration: 0 };
    return { duration: 160, easing: easeOut, css: (t, u) => `transform: translateY(${u * 100}%); opacity: ${t}` };
  }
  function stepOut() {
    if (reduced()) return { duration: 0 };
    return { duration: 160, easing: easeOut, css: (t, u) => `transform: translateY(${-u * 100}%); opacity: ${t}` };
  }
  function fadeOut() {
    if (reduced()) return { duration: 0 };
    return { duration: 120, easing: easeOut, css: t => `opacity: ${t}` };
  }
  const elapsed = p => (p.started ? clock(Math.max(0, (p.doneAt || now) - p.started)) : "");
</script>

{#if showList}
  <div class="procs" in:pillIn out:fadeOut role="list" aria-label="What runs">
    {#if cap.more}
      <button type="button" class="more-row press" onclick={() => (allRows = { ...allRows, [tabKey]: true })}>+{cap.more} more</button>
    {/if}
    {#each cap.rows as p (p.id)}
      {@const id = `${tabKey}:${p.id}`}
      {@const d = detail[id]}
      <div class="prow" role="listitem" out:fadeOut>
        <button type="button" class="proc" aria-expanded={!!expanded[id]} onclick={() => toggleRow(p)}>
          <Stamp state={rowStamp(p.state)} size={18} />
          <!-- The verb says what runs; once it is done the stamp says so. -->
          {#if p.verb && !p.doneAt}<span class="pverb">{p.verb}</span>{/if}
          <span class="ptarget">{p.target || p.verb}</span>
          {#if p.detail}<span class="pdet">· {p.detail}</span>{/if}
          {#if elapsed(p)}<span class="pel lt">{elapsed(p)}</span>{/if}
        </button>
        {#if expanded[id]}
          <div class="pdetail">
            {#if d === null}
              <span class="reading">reading…</span>
            {:else if d && (d.args || d.output || d.text)}
              {#if d.args}<pre>{d.args}</pre>{/if}
              {#if d.output}<pre>{d.output}</pre>{/if}
              {#if !d.args && !d.output && d.text}<pre>{d.text}</pre>{/if}
            {:else}
              <pre>{[p.target, p.detail].filter(Boolean).join("\n")}</pre>
            {/if}
          </div>
        {/if}
      </div>
    {/each}
  </div>
{/if}

{#if chip}
  <button type="button" class="new-chip press" in:pillIn out:fadeOut onclick={onChip}>
    {#if remote}<span class="dev" style:--u={hue ? `var(--hue${hue})` : undefined} aria-hidden="true"></span>{/if}
    <span aria-hidden="true">↓</span>{chipLabel(chip.count)}
  </button>
{:else if deferred}
  <button type="button" class="pill ask press" in:pillIn out:fadeOut onclick={() => orb.openAsk(tab.id)}>
    <Stamp state="asking" />
    <span class="what">{tab.ask.title || tab.ask.message || "A question waits"}</span>
    <span class="key">⏎</span><span class="hint">answer</span>
  </button>
{:else if working}
  <div class="pill" class:waiting={ps.waiting} in:pillIn out:fadeOut>
    <!-- As wide as 作業中, so 待機 keeps the pill's width. -->
    <span class="st"><Stamp state={ps.waiting ? "idle" : "working"} /></span>
    <button type="button" class="what-btn" onclick={() => (toggled = { ...toggled, [tabKey]: !listOpen })}
      aria-expanded={showList} disabled={!foldable} title={foldable ? (showList ? "Hide what runs" : "Show what runs") : ps.text}>
      <!-- A fixed slot: the pill never changes width while it runs. A new step flies in from
           below as the old one leaves upward, both clipped by the slot. -->
      <span class="slot" style:--slot="{pillSlot(orb.wide)}px">
        <span class="clip">
          {#key ps.text}
            <span class="what step" class:mono={ps.mono} title={ps.text} in:stepIn out:stepOut>{ps.text}</span>
          {/key}
        </span>
        {#if ps.more}<span class="more num">+{ps.more}</span>{/if}
      </span>
    </button>
    <!-- The trace's room is kept before samples come and while waiting (its baseline alone), so
         nothing resizes the pill. -->
    {#if orb.wide}
      <span class="tr"><Trace trace={ps.waiting ? null : tab.trace || null} w={120} h={18} tone={ps.waiting ? "faint" : "amber"} live={!ps.waiting} /></span>
    {/if}
    {#if time}<span class="lt time">{time}</span>{/if}
    <button type="button" class="stop press" onclick={() => orb.send({ do: "abort", tab: tab.id })} title="Stop (esc)" aria-label="Stop">
      <span class="key">esc</span>
    </button>
  </div>
{/if}

{#if working && queued.rows.length}
  <div class="queued" role="list" aria-label="Queued messages">
    <!-- A row leaves the moment its message lands in the log, so nothing shows twice. -->
    {#each queued.rows as q (q.key)}
      <div class="qrow" role="listitem">
        <span class="qtag">{q.steer ? "steering" : "queued"}</span>
        <span class="qtext">{q.text}</span>
      </div>
    {/each}
    {#if queued.more}<div class="qmore">+{queued.more} queued</div>{/if}
  </div>
{/if}

<style>
  .pill {
    align-self: center;
    display: inline-flex;
    align-items: center;
    gap: 11px;
    max-width: 100%;
    height: 30px;
    padding: 0 10px;
    border: 0;
    border-radius: var(--round);
    background: var(--float);
    /* Lighter than the other floating controls (owner on the Duo: "too big shadow"). */
    box-shadow: var(--float-ring), 0 1px 3px rgba(0, 0, 0, 0.05);
    font-size: var(--ui);
    color: var(--mute);
    min-width: 0;
    text-align: left;
  }
  .pill.ask { cursor: pointer; color: var(--fg); padding-right: 14px; }
  .pill.ask .what { color: var(--rupture-ink); }
  .pill .key { background: var(--float-hover); }
  .what-btn {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    min-width: 0;
    flex: 0 1 auto;
    padding: 0;
    border: 0;
    background: none;
    color: var(--fg);
    cursor: pointer;
    font-size: inherit;
  }
  .what-btn:disabled { opacity: 1; cursor: default; }
  .what { min-width: 0; max-width: 360px; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .what.mono { font-family: var(--font-mono); font-size: 12.5px; }
  .more { flex-shrink: 0; font: 400 12px var(--font-mono); color: var(--faint); }
  /* The step's slot: 260 on wide panes, 150 on phones; narrower only when the window is. */
  .slot { display: flex; align-items: center; gap: 6px; width: var(--slot); flex: 0 1 auto; min-width: 0; height: 30px; }
  .clip { position: relative; flex: 1; min-width: 0; height: 100%; overflow: hidden; }
  .step { position: absolute; inset: 0; max-width: none; line-height: 30px; text-align: left; }
  .tr { flex: 0 0 120px; height: 18px; overflow: hidden; }
  .st { display: inline-flex; justify-content: center; min-width: 46px; flex-shrink: 0; }
  .time { flex-shrink: 0; color: var(--amber); font-size: var(--ui); }
  .waiting .time { color: var(--meta); }
  .hint { font-size: var(--caption); color: var(--faint); }
  .stop {
    display: inline-flex;
    align-items: center;
    flex-shrink: 0;
    padding: 0;
    border: 0;
    background: none;
    cursor: pointer;
  }
  .stop .key { background: var(--float-hover); }
  .stop:hover .key { color: var(--fg); }

  /* The process list: one quiet line per process on the pill's fill, newest last. It shares
     its width and edges with the queued rows; the pill and the chip centre over them. */
  .procs, .queued {
    align-self: center;
    width: min(600px, 100%);
  }
  .procs {
    display: flex;
    flex-direction: column;
    gap: 2px;
    max-height: min(40dvh, 300px);
    overflow-y: auto;
  }
  .prow { display: flex; flex-direction: column; gap: 2px; }
  .proc, .more-row {
    display: flex;
    align-items: center;
    gap: 9px;
    width: 100%;
    height: 32px;
    padding: 0 10px 0 7px;
    border: 0;
    border-radius: var(--r-box);
    background: var(--float);
    box-shadow: var(--float-ring), var(--lift-pill);
    color: var(--fg);
    font-size: var(--secondary);
    text-align: left;
    cursor: pointer;
    container-type: inline-size;
  }
  .more-row { justify-content: center; color: var(--meta); font: 400 12px var(--font-mono); }
  .pverb { flex-shrink: 0; color: var(--faint); }
  .ptarget { flex: 0 1 auto; min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; font-family: var(--font-mono); font-size: 12.5px; }
  .pdet { flex: 0 10 auto; min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; color: var(--meta); }
  @container (max-width: 380px) { .pdet { display: none; } }
  .pel { margin-left: auto; flex-shrink: 0; padding-left: 8px; color: var(--mute); font-size: 13px; font-variant-numeric: tabular-nums; }
  .pdetail {
    padding: 8px 12px;
    border-radius: var(--r-box);
    background: var(--float);
    box-shadow: var(--float-ring), var(--lift-pill);
    max-height: 160px;
    overflow: auto;
  }
  .pdetail pre { margin: 0; font-size: var(--caption); line-height: 1.5; white-space: pre-wrap; word-break: break-word; color: var(--mute); }
  .pdetail pre + pre { margin-top: 6px; }
  .reading { font-size: var(--caption); color: var(--faint); }

  /* Queued messages wait over the composer, one compact row each. */
  .queued { display: flex; flex-direction: column; gap: 2px; }
  .qrow {
    display: flex;
    align-items: baseline;
    gap: 10px;
    min-height: 30px;
    padding: 6px 12px;
    border-radius: var(--r-box);
    background: var(--float);
    box-shadow: var(--float-ring), var(--lift-pill);
  }
  .qtag { flex-shrink: 0; font: 400 12px var(--font-mono); color: var(--faint); }
  .qtext { min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; font-size: 13px; color: var(--fg); }
  /* Over the log it needs a fill of its own to stay readable: a small capsule like the rows. */
  .qmore { align-self: flex-start; padding: 2px 10px; border-radius: var(--round); background: var(--float); box-shadow: var(--float-ring), var(--lift-pill); font: 400 12px var(--font-mono); color: var(--faint); }
  /* New message: in the pill's place, a capsule on the pill's fill. */
  .new-chip {
    align-self: center;
    display: inline-flex;
    align-items: center;
    gap: 8px;
    max-width: 100%;
    height: 32px;
    padding: 0 14px;
    border: 0;
    border-radius: var(--round);
    background: var(--float);
    box-shadow: var(--float-ring), var(--lift-pill);
    color: var(--fg);
    font: 400 13px var(--font-human);
    cursor: pointer;
  }

  @media (max-width: 799px) {
    .tr { display: none; }
    .pill { gap: 9px; }
    .what { max-width: none; }
  }
</style>
