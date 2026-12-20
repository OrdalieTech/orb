<script>
  import { arcPath, dialAngle, dialTicks, warmth } from "../lib/instrument.js";

  // value: share 0..1, or null when unknown (draw no value). big: 31 ticks and a needle.
  let { value = null, size = 16, big = false, hot = 0.7, label = "" } = $props();

  let known = $derived(Number.isFinite(value) && value >= 0);
  let v = $derived(known ? Math.min(1, value) : 0);
  let tone = $derived(warmth(v, hot));
  let c = $derived(size / 2);
  let r = $derived(c - 1.2);
  // The needle rotates about the centre; CSS eases it to a new value over 240 ms.
  let deg = $derived((dialAngle(v) * 180) / Math.PI);
  let ticks = $derived(big ? dialTicks(size) : []);
  let rn = $derived(big ? c - size * 0.13 - 10 : r - 1);
</script>

<svg
  class="dial {tone}"
  class:big
  width={size}
  height={size}
  viewBox="0 0 {size} {size}"
  fill="none"
  role="img"
  aria-label={label || (known ? `${Math.round(v * 100)}%` : "unknown")}
>
  {#if big}
    {#each ticks as t, i (i)}
      <line class="tick" class:on={known && t.t <= v + 1e-6} x1={t.x1} y1={t.y1} x2={t.x2} y2={t.y2} />
    {/each}
  {:else}
    <path class="track" d={arcPath(c, r, 0, 1)} />
    {#if known}
      <path class="value" d={arcPath(c, r, 0, 1)} pathLength="1" stroke-dasharray="{v} 1" />
    {/if}
  {/if}
  {#if known}
    <g class="needle" style:transform="rotate({deg}deg)" style:transform-origin="{c}px {c}px">
      <line x1={c} y1={c} x2={c + rn} y2={c} />
    </g>
    {#if big}<circle class="hub" cx={c} cy={c} r="2.5" />{/if}
  {/if}
</svg>

<style>
  .dial { display: block; flex-shrink: 0; overflow: visible; }
  .track { stroke: var(--track); stroke-width: var(--stroke); stroke-linecap: round; }
  .value {
    stroke-width: var(--stroke);
    stroke-linecap: round;
    transition: stroke-dasharray 240ms var(--ease-out), stroke 240ms var(--ease-out);
  }
  .tick { stroke: var(--track); stroke-width: var(--stroke); stroke-linecap: round; transition: stroke 240ms var(--ease-out); }
  .fg .value, .fg .tick.on { stroke: var(--fg); }
  .amber .value, .amber .tick.on { stroke: var(--amber); }
  .rupture .value, .rupture .tick.on { stroke: var(--rupture); }
  .needle { transition: transform 240ms var(--ease-out); }
  .needle line { stroke: var(--fg); stroke-width: var(--stroke); stroke-linecap: round; }
  .hub { fill: var(--fg); }
</style>
