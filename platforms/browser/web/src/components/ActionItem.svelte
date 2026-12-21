<script>
  import { onDestroy, untrack } from "svelte";
  import { orb } from "../lib/store.svelte.js";
  import { clock, diffCounts, seconds } from "../lib/instrument.js";
  import Stamp from "./Stamp.svelte";

  // One step of an opened work line: the verb, the target, what came of it (失敗 when it
  // failed) and how long it took; its detail unfolds below. In the live list (lib/live.js) the
  // step under way and what runs beside it carry their `stamp` in the verb's place.
  let { action, tabId, expandedMap, onToggle } = $props();

  let open = $derived(!!expandedMap.get(action.k));
  let detail = $state(null);
  let loading = $state(false);
  let copied = $state(false);
  let fetched = "";

  let diff = $derived(diffCounts(action.result));

  // A running step shows how long it has run, from when the view saw it start.
  let now = $state(Date.now());
  let timer = null;
  $effect(() => {
    clearInterval(timer);
    if (action.live && action.started) timer = setInterval(() => (now = Date.now()), 1000);
    return () => clearInterval(timer);
  });
  onDestroy(() => clearInterval(timer));

  function copyDetail() {
    if (!detail) return;
    const text =
      action.verb === "thought"
        ? detail.text || ""
        : detail.diff
          ? detail.diff.trimEnd()
          : [detail.args?.trim(), detail.output].filter(Boolean).join("\n");
    if (!text) return;
    navigator.clipboard?.writeText(text).then(() => {
      copied = true;
      setTimeout(() => (copied = false), 1200);
    });
  }

  $effect(() => {
    if (!open || action.given) return;
    const key = action.k;
    const version = `${tabId}\0${key}\0${action.result || ""}`;
    const live = action.live;
    if (!live && fetched === version) return;
    let current = true;
    loading = !untrack(() => detail);
    orb.ask("detail", { tab: tabId, key }).catch(() => null).then(d => {
      if (!current) return;
      fetched = d && !live ? version : "";
      detail = d;
      loading = false;
    });
    return () => { current = false; };
  });
</script>

<div class="step">
  <button class="line" class:open class:live={action.live} class:failed={action.failed} class:thought={action.verb === "thought"} class:now={action.stamp && !action.did} class:beside={action.stamp && action.did} type="button" disabled={action.k === "now"} data-no-copy onclick={() => onToggle(action.k)} aria-expanded={open}>
    {#if action.stamp}<Stamp state={action.stamp} size={18} />{:else}<span class="v">{action.did}</span>{/if}
    <span class="g" title={action.target}>{#if action.stamp && action.did}<span class="v">{action.did}</span>{/if}{action.target}</span>
    <span class="r">
      {#if action.failed}<Stamp state="failed" />{/if}
      {#if action.live && !action.stamp}
        {#if !action.started}<span class="run">running</span>{/if}
      {:else if diff}
        <span><span class="plus">+{diff.plus}</span> <span class="minus">−{diff.minus}</span></span>
      {:else if action.result}
        <span class="res" class:fail={action.failed}>{action.result}</span>
      {/if}
    </span>
    <span class="d">
      {#if action.live && action.started}<span class="run">{clock(Math.max(0, now - action.started))}</span>{:else if Number.isFinite(action.ms)}{seconds(action.ms)}{/if}
    </span>
  </button>

  {#if open}
    <div class="pane">
      {#if loading && !detail}
        <span class="meta">loading…</span>
      {:else if action.given}
        <pre class="pane-pre scroll">{action.given}</pre>
      {:else if !detail}
        <span class="meta">Details unavailable</span>
      {:else}
        <button class="pane-copy" type="button" data-no-copy onclick={copyDetail}>{copied ? "copied" : "copy"}</button>
        {#if action.verb === "thought"}
          <pre class="pane-pre scroll">{detail?.text || ""}</pre>
        {:else if detail?.diff}
          <pre class="pane-pre diff scroll">{#each detail.diff.trimEnd().split("\n") as line}<span class="diff-line" class:add={line[0] === "+"} class:del={line[0] === "-"}>{line}</span>{/each}</pre>
        {:else}
          {#if detail?.args?.trim()}
            <pre class="pane-pre scroll args">{detail.args}</pre>
          {/if}
          <pre class="pane-pre scroll" class:fail={action.failed}>{detail?.output ?? "…"}</pre>
        {/if}
      {/if}
    </div>
  {/if}
</div>

<style>
  .step { display: flex; flex-direction: column; min-width: 0; }
  .line {
    display: grid;
    grid-template-columns: 64px minmax(0, 1fr) auto 44px;
    column-gap: 14px;
    align-items: center;
    width: 100%;
    min-height: 24px;
    padding: 1px 0;
    border: 0;
    border-radius: var(--r-row);
    background: none;
    text-align: left;
    cursor: pointer;
    font: 400 12.5px/22px var(--font-mono);
    user-select: none;
  }
  @media (hover: hover) {
    .line:hover .g { color: var(--fg); }
  }
  .v { font-family: var(--font-human); color: var(--faint); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .g { color: var(--mute); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-width: 0; }
  .thought .g { font-family: var(--font-human); }
  .line.open .g { color: var(--fg); }
  .line.live:not(.beside) .v { color: var(--amber); }
  .line:disabled { cursor: default; opacity: 1; }
  .line.now .g { color: var(--fg); }
  .line > :global(.stamp-slot) { justify-self: start; }
  .g .v { margin-right: 9px; }
  .beside .run { color: var(--meta); }
  .r {
    display: inline-flex;
    align-items: center;
    justify-content: flex-end;
    gap: 8px;
    color: var(--meta);
    white-space: nowrap;
    max-width: 260px;
    overflow: hidden;
  }
  .d { color: var(--faint); font-weight: 300; text-align: right; font-variant-numeric: tabular-nums; white-space: nowrap; }
  .res { overflow: hidden; text-overflow: ellipsis; }
  .res.fail { color: var(--fail-ink); }
  .run { color: var(--amber); }
  .plus { color: var(--plus); }
  .minus { color: var(--minus); }
  .pane {
    position: relative;
    display: flex;
    flex-direction: column;
    gap: 2px;
    margin: 4px 0 8px 78px;
    border-radius: var(--r-row);
    animation: menu-in 160ms var(--ease-out);
    transform-origin: top left;
  }
  .pane-copy {
    position: absolute;
    top: 6px;
    right: 8px;
    z-index: 2;
    height: 22px;
    padding: 0 8px;
    font-size: var(--caption);
    color: var(--meta);
    background: var(--sunk);
    border: 0;
    border-radius: var(--r-seg);
    opacity: 0;
    cursor: pointer;
  }
  .pane:hover .pane-copy, .pane-copy:focus-visible { opacity: 1; }
  .pane-copy:hover { color: var(--fg); }
  .pane-pre {
    margin: 0;
    max-height: 260px;
    overflow: auto;
    padding: 9px 12px;
    border-radius: var(--r-row);
    background: var(--panel);
    font-family: var(--font-mono);
    font-size: var(--caption);
    line-height: 1.55;
    white-space: pre-wrap;
    color: var(--mute);
  }
  .pane-pre.args { color: var(--meta); }
  .pane-pre.fail { color: var(--fail-ink); }
  .pane-pre.diff { display: flex; flex-direction: column; gap: 1px; }
  .diff-line { display: block; padding: 0 6px; border-radius: var(--r); color: var(--meta); }
  .diff-line.add { color: var(--plus); }
  .diff-line.del { color: var(--minus); }
  @media (max-width: 799px) {
    .line { grid-template-columns: 58px minmax(0, 1fr) auto; column-gap: 10px; }
    .r { max-width: 132px; }
    .d { display: none; }
    .line.live { grid-template-columns: 58px minmax(0, 1fr) auto auto; }
    .line.live .d { display: block; }
    .line.beside { grid-template-columns: 58px minmax(0, 1fr) auto; }
    .beside .r { display: none; }
    .pane { margin-left: 0; }
  }
</style>
