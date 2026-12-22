<script>
  import { clock, seconds } from "../lib/instrument.js";
  import { easeOut, fadeT, reduced } from "../lib/motion.js";
  import ActionItem from "./ActionItem.svelte";
  import Stamp from "./Stamp.svelte";
  import Trace from "./Trace.svelte";
  import Timeline from "./Timeline.svelte";

  // One quiet line per group of steps, where they happened: the view's sentence of the steps
  // done, the outcome of the last test run, how long they took, and a chevron. Opening it shows
  // the step list under the labelled run timeline. A group where a step failed opens by itself
  // until someone closes it.
  // live (lib/live.js): the turn's last line while the run goes. Its list is open, the step under
  // way last with everything else that runs under it, and its time is the run's. With no steps of
  // its own the line itself says what the agent does.
  let { row, tabId, expandedMap, onToggle, live = null } = $props();

  // A long run shows its last steps; the rest unfold on demand.
  const STEPS_SHOWN = 8, LIVE_STEPS = 5, BESIDE = 4;

  let actions = $derived(row.actions || []);
  let say = $derived(row.say || []);
  let open = $derived(expandedMap.has(row.k) ? !!expandedMap.get(row.k) : !!row.open || !!live);
  let since = $derived(live?.since || 0);
  let now = $state(Date.now());
  $effect(() => {
    if (!since) return;
    now = Date.now();
    const t = setInterval(() => (now = Date.now()), 1000);
    return () => clearInterval(t);
  });
  let time = $derived(live ? (since ? clock(Math.max(0, now - since)) : "") : row.ms > 0 ? seconds(row.ms) : "");
  let passed = $derived(row.passed > 0 ? row.passed : 0);
  let failed = $derived(row.failed > 0 ? row.failed : 0);
  // 承認: the group's last test run passed every test it reported.
  let approved = $derived(!live && passed > 0 && !failed);
  let stepping = $derived(!!live && actions.length > 0 && (live.tool || live.steps.length > 0));
  let listed = $derived(!live || stepping || live.beside.length > 0);
  // The line says what runs when no list under it does.
  let says = $derived(!!live && (!stepping || !open));
  let shown = $derived(!!live || say.length > 0 || passed > 0 || failed > 0);
  let steps = $derived(live ? (stepping ? [...live.steps, live.now] : []) : actions);
  let all = $derived(!!expandedMap.get(`${row.k}:all`));
  // One step alone never hides: its row takes the room of the words that would.
  let hidden = $derived.by(() => {
    const n = steps.length - (live ? LIVE_STEPS : STEPS_SHOWN);
    return all || n < 2 ? 0 : n;
  });
  let beside = $derived(live?.beside || []);
  let more = $derived(expandedMap.get(`${row.k}:more`) ? 0 : Math.max(0, beside.length - BESIDE));
  let timed = $derived(actions.some(a => Number.isFinite(a?.ms) || (a?.live && a.started > 0)));
  let room = $state(420);

  // Opening and closing the step list animates its height over 180 ms ease-out.
  function grow(node) {
    if (reduced()) return { duration: 0 };
    const h = node.scrollHeight;
    return { duration: 180, easing: easeOut, css: t => `height: ${t * h}px; overflow: hidden;` };
  }
</script>

<div class="work" class:live={!!live}>
  {#if shown || open}
    <div class="top">
    <!-- One line of markup: whitespace between the pieces would add to their 10px spacing. -->
    <button type="button" class="line" data-no-copy disabled={!listed} aria-expanded={listed ? open : undefined} onclick={() => onToggle(row.k, "", open)}>{#if say.length}<span class="say">{#each say as s}{#if s.c}<span class="c">{s.t}</span>{:else}{s.t}{/if}{/each}</span>{:else if live && !says}<span class="say">Working</span>{/if}{#if passed}<span class="ok">{passed} passed</span>{/if}{#if failed}<span class="bad">{failed} failed</span>{/if}{#if says}<span class="now"><Stamp state={live.now.stamp} size={18} /><span class="what" class:c={live.tool}>{live.now.target}</span></span>{/if}{#if time}<span class="t" class:run={live && !live.waiting}>{time}</span>{/if}{#if listed}<svg class="chev" class:open width="9" height="9" viewBox="0 0 10 10" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path d="M3 1.5 6.5 5 3 8.5" /></svg>{/if}</button>
      <!-- What it streams, over the last ten minutes. -->
      {#if live?.trace}<Trace trace={live.trace} w={120} h={18} tone="amber" live />{/if}
    </div>
  {/if}
  {#if open && listed}
    <div class="steps" transition:grow>
      <div class="list">
        {#if timed || approved}
          <div class="head" bind:clientWidth={room}>
            {#if timed}<Timeline {actions} live={!!live} room={Math.max(120, room - (approved ? 62 : 0))} />{/if}
            {#if approved}<Stamp state="approved" />{/if}
          </div>
        {/if}
        {#if hidden > 0}
          <button type="button" class="more" data-no-copy onclick={() => onToggle(`${row.k}:all`)}>{live ? `+${hidden} earlier` : `${hidden} earlier steps`}</button>
        {/if}
        {#each [...steps.slice(hidden), ...beside.slice(0, beside.length - more)] as a (a.k)}
          <div in:fadeT={{ duration: live ? 120 : 0 }}><ActionItem action={a} {tabId} {expandedMap} {onToggle} /></div>
        {/each}
        {#if more > 0}
          <button type="button" class="more" data-no-copy onclick={() => onToggle(`${row.k}:more`)}>+{more} more</button>
        {/if}
      </div>
    </div>
  {/if}
</div>

<style>
  .work { display: flex; flex-direction: column; align-items: flex-start; min-width: 0; }
  /* The sentence flows like text and wraps when it must; the outcome, time and chevron follow it. */
  .line {
    display: inline-block;
    max-width: 100%;
    padding: 2px 0;
    border: 0;
    background: none;
    color: var(--faint);
    font: 400 13px/1.6 var(--font-human);
    text-align: left;
    cursor: pointer;
    user-select: none;
    transition: color var(--t-fast) var(--ease-out);
  }
  .line:hover:enabled, .live .line { color: var(--meta); }
  .line:disabled { cursor: default; opacity: 1; }
  .now { display: inline-flex; align-items: center; gap: 9px; max-width: calc(100% - 20px); vertical-align: bottom; }
  .what { min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .line > * + * { margin-left: 10px; }
  .top { display: flex; align-items: center; justify-content: space-between; gap: 14px; align-self: stretch; min-width: 0; }
  .top > .line { min-width: 0; }
  .top > :global(:not(.line)) { flex: none; }
  .c { font: 400 12.5px var(--font-mono); color: var(--meta); }
  .ok { color: var(--active); }
  .bad { color: var(--fail-ink); }
  .ok, .bad, .t { white-space: nowrap; }
  .t { font: 300 12.5px var(--font-mono); font-variant-numeric: tabular-nums; }
  .t.run { color: var(--amber); }
  .chev { display: inline-block; vertical-align: -0.5px; color: var(--faint); transition: transform var(--t-fast) var(--ease-out); }
  .chev.open { transform: rotate(90deg); }
  .steps { align-self: stretch; margin-top: 8px; }
  .list {
    display: flex;
    flex-direction: column;
    padding: 12px 14px 10px;
    border-radius: var(--r-row);
    background: var(--float);
  }
  .head { display: flex; align-items: flex-start; gap: 14px; margin-bottom: 6px; min-width: 0; }
  /* 承認 (20 tall) centres on the timeline's line, drawn 11px from its top. */
  .head :global(.stamp-slot) { margin-top: 1px; }
  .more {
    align-self: flex-start;
    height: 22px;
    padding: 0;
    border: 0;
    background: none;
    color: var(--faint);
    font-size: var(--secondary);
    cursor: pointer;
  }
  .more:hover { color: var(--fg); }
  @media (max-width: 799px) {
    .line { font-size: 12.5px; }
    .c, .t { font-size: 12px; }
    .list { padding: 10px 12px 8px; }
  }
</style>
