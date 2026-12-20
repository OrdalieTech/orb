<script module>
  let traces = 0;
</script>

<script>
  import { onMount } from "svelte";
  import { SAMPLE_MS, TRACE_SLOTS, tracePath, traceDrift } from "../lib/instrument.js";
  import { reduced } from "../lib/motion.js";

  // trace: { at, cps } as the view serves it. tone: amber · fg · faint. live: the line keeps
  // sliding. dot: the newest sample carries a dot (by default while live).
  let { trace = null, w = 136, h = 24, tone = "faint", live = false, dot = live, slots = TRACE_SLOTS } = $props();

  const clip = `trace-clip-${++traces}`;
  let el = $state(null);
  let onScreen = $state(true);
  let pageShown = $state(typeof document === "undefined" ? true : !document.hidden);

  let geo = $derived(trace?.cps?.length ? tracePath(trace.cps, w, h, slots) : null);
  // Where the line sits now, in sample widths: drawn once per sample, then slid by CSS.
  let drift = $derived.by(() => {
    void trace?.at;
    return traceDrift(trace?.at);
  });
  let moving = $derived(live && !!geo && !reduced());
  let delay = $derived(-Math.round(drift * SAMPLE_MS));

  onMount(() => {
    const vis = () => (pageShown = !document.hidden);
    document.addEventListener("visibilitychange", vis);
    let io;
    if (typeof IntersectionObserver !== "undefined" && el) {
      io = new IntersectionObserver(([e]) => (onScreen = e.isIntersecting));
      io.observe(el);
    }
    return () => {
      document.removeEventListener("visibilitychange", vis);
      io?.disconnect();
    };
  });
</script>

<svg
  bind:this={el}
  class="trace {tone}"
  width={w}
  height={h}
  viewBox="0 0 {w} {h}"
  fill="none"
  aria-hidden="true"
>
  <line class="base" x1="1" y1={h - 1.5} x2={w - 1} y2={h - 1.5} />
  {#if geo}
    <clipPath id={clip}><rect x="0" y="-2" width={w} height={h + 4} /></clipPath>
    <g clip-path="url(#{clip})">
      {#key trace.at}
        <!-- One sample width per sample period, linear; paused off-screen and in a hidden page. -->
        <g
          class="ride"
          class:moving
          style:--step="{geo.step}px"
          style:animation-delay="{delay}ms"
          style:animation-play-state={onScreen && pageShown ? "running" : "paused"}
          style:transform={moving ? undefined : `translateX(${(-drift * geo.step).toFixed(2)}px)`}
        >
          <path class="line" d={geo.d} />
          {#if dot}<circle class="dot" cx={geo.last[0]} cy={geo.last[1]} r="2.4" />{/if}
        </g>
      {/key}
    </g>
  {/if}
</svg>

<style>
  .trace { display: block; overflow: visible; flex-shrink: 0; }
  .base { stroke: var(--track); stroke-width: 1; }
  .line { stroke-width: var(--stroke); stroke-linecap: round; stroke-linejoin: round; }
  .amber .line { stroke: var(--amber); }
  .amber .dot { fill: var(--amber); }
  .fg .line { stroke: var(--fg); }
  .fg .dot { fill: var(--fg); }
  .faint .line { stroke: var(--faint); }
  .faint .dot { fill: var(--faint); }
  .ride.moving {
    animation: ride 20s linear forwards;
  }
  /* Two sample periods: a late sample keeps the line moving until the next state arrives. */
  @keyframes ride {
    from { transform: translateX(0); }
    to { transform: translateX(calc(var(--step) * -2)); }
  }
</style>
