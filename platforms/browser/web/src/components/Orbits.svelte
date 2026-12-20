<script>
  import { orbitArc, orbitPoint, orbitWindows, warmth } from "../lib/instrument.js";
  import { reduced } from "../lib/motion.js";

  // windows: usage.windows as the view serves them. big: the Usage drawing with labels; the mini
  // one sits in the status line. draw: arcs draw in from each window's start, once per opening.
  let { windows = [], big = false, w = 30, h = 16, draw = false, now = Date.now(), radii = null } = $props();

  let list = $derived(orbitWindows(windows, now));
  let cx = $derived(w / 2);
  let cy = $derived(big ? h / 2 - 6 : h / 2);
  let animate = $derived(draw && big && !reduced());
  let rings = $derived.by(() => {
    const n = list.length;
    if (!n) return [];
    // Inner and outer radii from the drawing's size; rings in between spread evenly.
    // The minis use the prototype's radii: 15×15 in the nav, 26×14 in the composer.
    const mini = w <= 16 ? [[4, 2.2], [7, 5]] : [[w * 0.27, h * 0.23], [w * 0.46, h * 0.43]];
    const r = radii || (big ? [[w * 0.29, h * 0.17], [w * 0.44, h * 0.37]] : mini);
    const [rx0, rx1] = [r[0][0], r[1][0]];
    const [ry0, ry1] = [r[0][1], r[1][1]];
    return list.map((win, i) => {
      const f = n === 1 ? 1 : i / (n - 1);
      const rx = n === 1 ? rx1 * 0.82 : rx0 + (rx1 - rx0) * f;
      const ry = n === 1 ? ry1 * 0.7 : ry0 + (ry1 - ry0) * f;
      const tone = warmth(win.used, 0.9);
      return {
        ...win,
        rx,
        ry,
        tone,
        arc: win.used > 0.001 ? orbitArc(cx, cy, rx, ry, win.used) : "",
        end: orbitPoint(cx, cy, rx, ry, win.used),
        nowAt: win.at === null ? null : orbitPoint(cx, cy, rx, ry, win.at),
        delay: i * 60,
      };
    });
  });
</script>

<svg
  class="orbits"
  class:big
  width={w}
  height={h}
  viewBox="0 0 {w} {h}"
  fill="none"
  role="img"
  aria-label={list.map(x => `${x.name} ${Math.round(x.used * 100)}% used`).join(", ")}
>
  {#each rings as o (o.name)}
    <ellipse class="track" cx={cx} cy={cy} rx={o.rx} ry={o.ry} />
    {#if o.arc}
      <path
        class="arc {o.tone}"
        class:draw={animate}
        style:animation-delay="{o.delay}ms"
        d={o.arc}
        pathLength="1"
        stroke-width={big ? 2 : 1.25}
      />
    {/if}
    {#if big}
      <line class="tick" x1={cx} y1={cy - o.ry - 6} x2={cx} y2={cy - o.ry + 6} />
      <text class="name" x={cx - 10} y={cy - o.ry - 9} text-anchor="end">{o.name}</text>
      {#if o.arc}
        <circle class="end {o.tone}" class:draw-dot={animate} style:animation-delay="{o.delay + 300}ms" cx={o.end[0]} cy={o.end[1]} r="3" />
      {/if}
      {#if o.nowAt}<circle class="now" cx={o.nowAt[0]} cy={o.nowAt[1]} r="4.5" />{/if}
    {:else if o.nowAt}
      <circle class="now-mini" cx={o.nowAt[0]} cy={o.nowAt[1]} r="1.6" />
    {/if}
  {/each}
</svg>

<style>
  .orbits { display: block; flex-shrink: 0; overflow: visible; }
  .track { stroke: var(--track); stroke-width: var(--stroke); }
  .arc { stroke-linecap: round; stroke-linejoin: round; }
  .arc.fg { stroke: var(--fg); }
  .arc.amber { stroke: var(--amber); }
  .arc.rupture { stroke: var(--rupture); }
  .end.fg { fill: var(--fg); }
  .end.amber { fill: var(--amber); }
  .end.rupture { fill: var(--rupture); }
  .tick { stroke: var(--fg); stroke-width: var(--stroke); stroke-linecap: round; }
  .name { fill: var(--meta); font: 400 12.5px var(--font-mono); }
  .now { fill: var(--panel); stroke: var(--fg); stroke-width: var(--stroke); }
  .now-mini { fill: var(--fg); }
  /* On opening Usage: each arc draws from its window's start to its value in 420 ms. */
  .arc.draw {
    stroke-dasharray: 1 1;
    stroke-dashoffset: 1;
    animation: draw 420ms var(--ease-out) forwards;
  }
  .draw-dot { opacity: 0; animation: dot 120ms var(--ease-out) forwards; }
  @keyframes draw { to { stroke-dashoffset: 0; } }
  @keyframes dot { to { opacity: 1; } }
</style>
