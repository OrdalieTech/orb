<script module>
  let fields = 0;
</script>

<script>
  import { onMount } from "svelte";
  import { SAMPLE_MS, activityField, traceDrift } from "../lib/instrument.js";
  import { reduced } from "../lib/motion.js";

  // Overview's activity field (docs/DESIGN.md, Components): the last ten minutes of output from
  // every listed conversation on one time axis and one shared scale. traces: [{ key, trace, tone }]
  // as fieldTraces gives them; w × h its size. Every line slides like a live trace, paused off
  // screen and in a hidden page, and stays where it was drawn under reduced motion.
  let { traces = [], w = 0, h = 136 } = $props();

  // Term Curly 12's ascent and descent: the scale hangs from the top edge, the ruler's numerals
  // stand on the bottom one.
  const ASCENT = 12, DESCENT = 3;

  const clip = `field-clip-${++fields}`;
  const moving = !reduced();
  let el = $state(null);
  let onScreen = $state(true);
  let pageShown = $state(typeof document === "undefined" ? true : !document.hidden);

  let f = $derived(w > 0 ? activityField(traces, w, h) : null);
  let crosses = $derived(f ? f.crosses.map(([x, y]) => `M${x - 3} ${y}h6M${x} ${y - 3}v6`).join("") : "");
  let ticks = $derived(f ? f.ticks.filter(t => !t.minute).map(t => `M${t.x} ${f.bottom}v${t.len}`).join("") : "");
  let minutes = $derived(f ? f.ticks.filter(t => t.minute).map(t => `M${t.x} ${f.bottom}v${t.len}`).join("") : "");

  // How far a line has slid when it is drawn, in sample widths since its newest sample. Set once
  // per sample, so a resize or a state that repeats the sample does not restart the slide.
  function ride(node, at) {
    const drift = traceDrift(at);
    node.style.setProperty("--drift", String(drift));
    node.style.animationDelay = `${-Math.round(drift * SAMPLE_MS)}ms`;
  }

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

<svg bind:this={el} class="field" width={w} height={h} viewBox="0 0 {w} {h}" fill="none" aria-hidden="true">
  {#if f}
    <path class="track" d={crosses} />
    <text class="lbl" x={f.plot.x} y={ASCENT}>{f.scale}</text>
    <path class="track" d="M{f.plot.x} {f.bottom}H{f.right}{ticks}" />
    <path class="minute" d={minutes} />
    {#each f.ticks as t}
      {#if t.label}<text class="lbl" x={t.x} y={h - DESCENT} text-anchor={t.anchor}>{t.label}</text>{/if}
    {/each}
    <clipPath id={clip}><rect width={w} height={h} /></clipPath>
    <g clip-path="url(#{clip})" style:--step="{f.step}px">
      {#each f.lines as l (l.key)}
        {#key l.at}
          <g class="ride" class:moving use:ride={l.at} style:animation-play-state={onScreen && pageShown ? "running" : "paused"}>
            <path class="line {l.tone}" d={l.d} stroke-width={l.width} />
            {#if l.dot}<circle class="dot {l.tone}" cx={l.last[0]} cy={l.last[1]} r="2.4" />{/if}
          </g>
        {/key}
      {/each}
    </g>
  {/if}
</svg>

<style>
  .field { display: block; overflow: visible; }
  .track, .minute { stroke-width: 1; stroke-linecap: round; }
  .track { stroke: var(--track); }
  .minute { stroke: var(--faint); }
  .lbl { fill: var(--faint); font: 400 12px var(--font-mono); font-variant-numeric: tabular-nums; }
  .line { stroke-linecap: round; stroke-linejoin: round; }
  .line.amber { stroke: var(--amber); }
  .line.fg { stroke: var(--fg); }
  .line.faint { stroke: var(--faint); }
  .dot.amber { fill: var(--amber); }
  .ride { transform: translateX(calc(var(--step) * var(--drift, 0) * -1)); }
  .ride.moving { animation: trace-ride 20s linear forwards; }
</style>
