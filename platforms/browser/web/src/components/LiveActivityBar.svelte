<script>
  import { onDestroy } from "svelte";
  import { orb } from "../lib/store.svelte.js";
  import { clock, liveStep } from "../lib/instrument.js";
  import { processIconName } from "../lib/utils.js";
  import Icon from "./Icon.svelte";
  import AgentSignal from "./AgentSignal.svelte";
  import Stamp from "./Stamp.svelte";
  import Trace from "./Trace.svelte";
  import { easeOut, menuT, reduced } from "../lib/motion.js";

  // The running pill, centred above the composer: 作業中, the current step, the live trace, the
  // running time and esc to stop. Its processes (subagents, tools) unfold above it.
  let { tab, activity, rows = [], entry = null } = $props();

  let openByTab = $state({});
  let expandedProc = $state({});
  let procDetail = $state({});
  let procLoading = $state({});

  let tabKey = $derived(tab?.id || "");
  let open = $derived(!!openByTab[tabKey]);
  let working = $derived(!!tab?.busy);
  let deferred = $derived(!!tab?.ask && orb.isAskDeferred(tab));
  let step = $derived(liveStep(rows));
  let what = $derived(step?.target || entry?.detail || activity?.summary || (tab?.streaming ? "writing" : "thinking"));
  let procs = $derived(activity?.processes || []);

  let now = $state(Date.now());
  let timer = null;
  $effect(() => {
    clearInterval(timer);
    if (working) timer = setInterval(() => (now = Date.now()), 1000);
    return () => clearInterval(timer);
  });
  onDestroy(() => clearInterval(timer));
  let started = $derived(tab?.since || step?.started || 0);

  // Appears with a 160 ms fade and 6px rise when the agent starts, leaves with a 120 ms fade.
  function pillIn() {
    if (reduced()) return { duration: 0 };
    return { duration: 160, easing: easeOut, css: t => `opacity: ${t}; transform: translateY(${(1 - t) * 6}px)` };
  }
  function pillOut() {
    if (reduced()) return { duration: 0 };
    return { duration: 120, easing: easeOut, css: t => `opacity: ${t}` };
  }
  let running = $derived(started ? clock(Math.max(0, now - started)) : "");

  const procId = (proc, idx) => `${tabKey}:${proc.key || idx}`;

  function procStateKind(state) {
    if (state === "completed" || state === "done") return "completed";
    if (state === "failed" || state === "error" || state === "input") return "failed";
    if (state === "queued" || state === "waiting") return "queued";
    return "running";
  }

  async function toggleProcess(proc, idx) {
    if (!tab) return;
    const id = procId(proc, idx);
    const next = !expandedProc[id];
    expandedProc = { ...expandedProc, [id]: next };
    if (!next || proc.kind !== "action" || !proc.key || procDetail[id] || procLoading[id]) return;
    procLoading = { ...procLoading, [id]: true };
    try {
      const res = await orb.ask("detail", { tab: tab.id, key: proc.key });
      if (res) procDetail = { ...procDetail, [id]: res };
    } catch {
      // A detail can vanish with its run.
    } finally {
      procLoading = { ...procLoading, [id]: false };
    }
  }
</script>

{#if working && open && procs.length > 0}
  <div class="procs scroll" transition:menuT={{ origin: "bottom center" }}>
    {#each procs as proc, idx (procId(proc, idx))}
      {@const id = procId(proc, idx)}
      {@const st = procStateKind(proc.state)}
      {@const isOpen = !!expandedProc[id]}
      {@const det = procDetail[id]}
      <button type="button" class="proc" class:done={st === "completed"} class:failed={st === "failed"} aria-expanded={isOpen} onclick={() => toggleProcess(proc, idx)}>
        <AgentSignal state={proc.state || "running"} />
        <Icon name={processIconName(proc.kind, proc.verb)} size={12} />
        <span class="pverb">{proc.verb}</span>
        {#if proc.target}<span class="ptarget">{proc.target}</span>{/if}
      </button>
      {#if isOpen}
        <div class="pdetail">
          {#if procLoading[id]}
            <span class="meta">loading…</span>
          {:else if det}
            {#if det.args}<pre>{det.args}</pre>{/if}
            {#if det.output}<pre>{det.output}</pre>{/if}
            {#if !det.args && !det.output && det.text}<pre>{det.text}</pre>{/if}
          {:else if proc.detail}
            <pre>{proc.detail}</pre>
          {:else if proc.target}
            <pre>{proc.target}</pre>
          {/if}
        </div>
      {/if}
    {/each}
  </div>
{/if}

{#if deferred}
  <button type="button" class="pill ask press" in:pillIn out:pillOut onclick={() => orb.openAsk(tab.id)}>
    <Stamp state="asking" />
    <span class="what">{tab.ask.title || tab.ask.message || "A question waits"}</span>
    <span class="key">⏎</span><span class="hint">answer</span>
  </button>
{:else if working}
  <div class="pill" in:pillIn out:pillOut>
    <Stamp state="working" />
    <button type="button" class="what-btn" onclick={() => (openByTab = { ...openByTab, [tabKey]: !open })} aria-expanded={open} disabled={!procs.length} title={procs.length ? "Show what runs" : what}>
      <span class="what" class:mono={!!step?.target}>{what}</span>
      {#if procs.length > 1}<span class="hint num">+{procs.length - 1}</span>{/if}
    </button>
    {#if tab.trace}
      <span class="tr"><Trace trace={tab.trace} w={120} h={18} tone="amber" live /></span>
    {/if}
    {#if running}<span class="lt time">{running}</span>{/if}
    <button type="button" class="stop press" onclick={() => orb.send({ do: "abort", tab: tab.id })} title="Stop (esc)" aria-label="Stop">
      <span class="key">esc</span>
    </button>
  </div>
{/if}

<style>
  .pill {
    align-self: center;
    display: inline-flex;
    align-items: center;
    gap: 11px;
    max-width: 100%;
    height: 34px;
    padding: 0 10px;
    border: 0;
    border-radius: var(--round);
    background: var(--float);
    box-shadow: var(--lift-pill);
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
    gap: 8px;
    min-width: 0;
    flex: 0 1 auto;
    padding: 0;
    border: 0;
    background: none;
    color: inherit;
    cursor: pointer;
    font-size: inherit;
  }
  .what-btn:disabled { opacity: 1; cursor: default; }
  .what { min-width: 0; max-width: 340px; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .what.mono { font-family: var(--font-mono); font-size: 12.5px; }
  .tr { flex-shrink: 1; min-width: 0; overflow: hidden; }
  .time { color: var(--amber); font-size: var(--ui); }
  .hint { font-size: var(--caption); color: var(--faint); }
  .stop {
    display: inline-flex;
    align-items: center;
    padding: 0;
    border: 0;
    background: none;
    cursor: pointer;
  }
  .stop .key { background: var(--float-hover); }
  .stop:hover .key { color: var(--fg); }
  .procs {
    align-self: center;
    display: flex;
    flex-direction: column;
    gap: 2px;
    width: min(560px, 100%);
    max-height: 260px;
    overflow-y: auto;
    padding: 4px;
    border-radius: var(--r-box);
    background: var(--float);
  }
  .proc {
    display: flex;
    align-items: center;
    gap: 10px;
    width: 100%;
    min-height: 32px;
    padding: 0 10px;
    border: 0;
    border-radius: var(--r-row);
    background: transparent;
    color: var(--mute);
    font-size: var(--secondary);
    text-align: left;
    cursor: pointer;
  }
  .proc:hover { background: var(--float-hover); }
  .proc.done { color: var(--meta); }
  .proc.failed { color: var(--rupture-ink); }
  .pverb { font-weight: 600; color: var(--fg); flex-shrink: 0; }
  .ptarget { min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; font-family: var(--font-mono); font-size: 12px; }
  .pdetail {
    padding: 8px 12px;
    border-radius: var(--r-row);
    background: var(--float-hover);
    max-height: 160px;
    overflow: auto;
  }
  .pdetail pre { margin: 0; font-size: var(--caption); line-height: 1.5; white-space: pre-wrap; word-break: break-word; color: var(--mute); }
  .pdetail pre + pre { margin-top: 6px; }
  @media (max-width: 799px) {
    .tr { display: none; }
    .pill { gap: 9px; }
    .what { max-width: 190px; }
  }
</style>
