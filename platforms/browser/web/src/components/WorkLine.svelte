<script>
  import { seconds } from "../lib/instrument.js";
  import { easeOut, reduced } from "../lib/motion.js";
  import ActionItem from "./ActionItem.svelte";
  import Stamp from "./Stamp.svelte";
  import Timeline from "./Timeline.svelte";

  // One quiet line per group of steps, where they happened: the view's sentence of the steps
  // done, the outcome of the last test run, how long they took, and a chevron. Opening it shows
  // the step list under the labelled run timeline. While the run goes the line says only what
  // is done, without a duration; the running pill carries the current step and the time. A
  // group where a step failed opens by itself until someone closes it.
  let { row, tabId, expandedMap, onToggle } = $props();

  // A long run shows its last steps; the rest unfold on demand.
  const STEPS_SHOWN = 8;

  let actions = $derived(row.actions || []);
  let live = $derived(!!row.live);
  let say = $derived(row.say || []);
  let open = $derived(expandedMap.has(row.k) ? !!expandedMap.get(row.k) : !!row.open);
  let time = $derived(!live && row.ms > 0 ? seconds(row.ms) : "");
  let passed = $derived(row.passed > 0 ? row.passed : 0);
  let failed = $derived(row.failed > 0 ? row.failed : 0);
  // 承認: the group's last test run passed every test it reported.
  let approved = $derived(!live && passed > 0 && !failed);
  let shown = $derived(say.length > 0 || passed > 0 || failed > 0);
  let all = $derived(!!expandedMap.get(`${row.k}:all`));
  let hidden = $derived(all ? 0 : Math.max(0, actions.length - STEPS_SHOWN));
  let timed = $derived(actions.some(a => Number.isFinite(a?.ms) || (a?.live && a.started > 0)));
  let room = $state(420);

  // Opening and closing the step list animates its height over 180 ms ease-out.
  function grow(node) {
    if (reduced()) return { duration: 0 };
    const h = node.scrollHeight;
    return { duration: 180, easing: easeOut, css: t => `height: ${t * h}px; overflow: hidden;` };
  }
</script>

<div class="work" class:live>
  {#if shown || open}
    <!-- One line of markup: whitespace between the pieces would add to their 10px spacing. -->
    <button type="button" class="line" data-no-copy aria-expanded={open} onclick={() => onToggle(row.k, "", open)}>{#if say.length}<span class="say">{#each say as s}{#if s.c}<span class="c">{s.t}</span>{:else}{s.t}{/if}{/each}</span>{/if}{#if passed}<span class="ok">{passed} passed</span>{/if}{#if failed}<span class="bad">{failed} failed</span>{/if}{#if time}<span class="t">{time}</span>{/if}<svg class="chev" class:open width="9" height="9" viewBox="0 0 10 10" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path d="M3 1.5 6.5 5 3 8.5" /></svg></button>
  {/if}
  {#if open}
    <div class="steps" transition:grow>
      <div class="list">
        {#if timed || approved}
          <div class="head" bind:clientWidth={room}>
            {#if timed}<Timeline {actions} {live} room={Math.max(120, room - (approved ? 62 : 0))} />{/if}
            {#if approved}<Stamp state="approved" />{/if}
          </div>
        {/if}
        {#if hidden > 0}
          <button type="button" class="more" data-no-copy onclick={() => onToggle(`${row.k}:all`)}>{hidden} earlier steps</button>
        {/if}
        {#each actions.slice(hidden) as a (a.k)}
          <ActionItem action={a} {tabId} {expandedMap} {onToggle} />
        {/each}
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
  .line:hover, .live .line { color: var(--meta); }
  .line > * + * { margin-left: 10px; }
  .c { font: 400 12.5px var(--font-mono); color: var(--meta); }
  .ok { color: var(--active); }
  .bad { color: var(--fail-ink); }
  .ok, .bad, .t { white-space: nowrap; }
  .t { font: 300 12.5px var(--font-mono); font-variant-numeric: tabular-nums; }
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
