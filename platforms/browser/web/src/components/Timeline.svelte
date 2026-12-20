<script>
  import { onMount } from "svelte";
  import { timelineSteps, timelineView } from "../lib/instrument.js";
  import { easeOut, reduced } from "../lib/motion.js";

  // The labelled run timeline across the top of an opened step list: a node per step boundary,
  // "verb 0.2s" under each segment. room: the width it may take. live: the run still goes, so
  // its last segment grows in amber and ends in an amber dot; once done the end node is filled
  // active, or crimson when a step failed. It draws the last 10 steps at most: a longer run
  // arrives from the left as a dashed run-in standing for the earlier ones.
  let { actions = [], live = false, room = 420 } = $props();
  let failed = $derived(!live && (actions || []).some(a => a?.failed));

  // A running step's segment grows with elapsed time: re-read the clock while one runs.
  let now = $state(Date.now());
  let running = $derived(live && (actions || []).some(a => a?.live && a.started > 0));
  $effect(() => {
    if (!running) return;
    const t = setInterval(() => (now = Date.now()), 500);
    return () => clearInterval(t);
  });

  const H = 30, Y = 6;
  let lay = $derived(timelineView(timelineSteps(actions, now), room));
  let steps = $derived(lay?.steps || []);
  let w = $derived(lay ? Math.ceil(lay.end + 4) : 0);

  // A node that arrives after the line is drawn appears with a 120 ms fade and scale from 0.6.
  let ready = false;
  onMount(() => {
    requestAnimationFrame(() => (ready = true));
  });
  function nodeIn() {
    if (!ready || reduced()) return { duration: 0 };
    return { duration: 120, easing: easeOut, css: t => `opacity: ${t}; transform: scale(${0.6 + 0.4 * t})` };
  }
</script>

{#if lay}
  <svg class="tl" width={w} height={H} viewBox="0 0 {w} {H}" fill="none" role="img" aria-label={[lay.cut ? `${lay.cut} earlier steps` : "", ...lay.labels].filter(Boolean).join(", ")}>
    {#if lay.cut}<line class="run-in" x1="0" y1={Y} x2={lay.xs[0]} y2={Y} />{/if}
    {#each steps as s, i (s.key || i)}
      <line class="seg" class:growing={s.live} x1={lay.xs[i]} y1={Y} x2={lay.xs[i + 1]} y2={Y} />
      {#if lay.shown[i]}
        <text class="lbl" class:growing={s.live} x={(lay.xs[i] + lay.xs[i + 1]) / 2} y={H - 4} text-anchor="middle">{lay.labels[i]}</text>
      {/if}
    {/each}
    {#each lay.xs as x, i (i)}
      {@const end = i === lay.xs.length - 1}
      {#if end && live}
        <circle class="head" cx={x} cy={Y} r="2.6" />
      {:else}
        <circle in:nodeIn class="node" class:end class:fail={end && failed} cx={x} cy={Y} r={end ? 3 : 2.4} style:transform-origin="{x}px {Y}px" />
      {/if}
    {/each}
  </svg>
{/if}

<style>
  .tl { display: block; flex-shrink: 0; overflow: visible; }
  .seg { stroke: var(--meta); stroke-width: var(--stroke); stroke-linecap: round; }
  .seg.growing { stroke: var(--amber); }
  .run-in { stroke: var(--meta); stroke-width: var(--stroke); stroke-dasharray: 2 3; }
  .lbl { fill: var(--faint); font: 400 12px var(--font-mono); }
  .lbl.growing { fill: var(--amber); }
  /* Hollow nodes take the step list's own fill. */
  .node { fill: var(--float); stroke: var(--fg); stroke-width: var(--stroke); }
  .node.end { fill: var(--active); stroke: var(--active); }
  .node.end.fail { fill: var(--crimson); stroke: var(--crimson); }
  .head { fill: var(--amber); }
</style>
