<script>
  import { STAMPS } from "../lib/instrument.js";
  import { fadeT } from "../lib/motion.js";

  // state: asking · working · failed · done · idle · approved. short: one-character form.
  let { state = "idle", short = false, size = 20, title = "" } = $props();
  let s = $derived(STAMPS[state] || STAMPS.idle);
</script>

<!-- State changes cross-fade in 150 ms: the old stamp fades out over the new one. -->
<span class="stamp-slot" style:--h="{size}px" title={title || s.word}>
  {#key state}
    <span class="stamp kanji {state}" class:short in:fadeT={{ duration: 150 }} out:fadeT={{ duration: 150 }}>
      {short ? s.short : s.kanji}
    </span>
  {/key}
</span>

<style>
  .stamp-slot {
    display: inline-grid;
    vertical-align: middle;
    flex-shrink: 0;
  }
  .stamp {
    grid-area: 1 / 1;
    display: inline-grid;
    place-items: center;
    height: var(--h);
    min-width: var(--h);
    padding: 0 5px;
    font-size: calc(var(--h) * 0.6);
    line-height: 1;
    border-radius: var(--r);
    white-space: nowrap;
  }
  .stamp.short { padding: 0; width: var(--h); }
  .asking { background: var(--rupture); color: #FFFFFF; }
  .working { background: var(--amber); color: var(--on-amber); }
  .failed { background: var(--crimson); color: #FFFFFF; }
  .approved { background: var(--active); color: var(--panel); }
  .done, .idle { background: var(--done); color: var(--meta); }
</style>
