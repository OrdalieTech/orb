<script>
  import { untrack } from "svelte";
  import { orb } from "../lib/store.svelte.js";
  import { processIconName } from "../lib/utils.js";
  import Icon from "./Icon.svelte";
  import AgentSignal from "./AgentSignal.svelte";

  let { tab, activity, defaultOpen = false } = $props();

  const urlExpand =
    typeof location !== "undefined" &&
    new URLSearchParams(location.search).get("expand") === "activity";

  // Folded by default per conversation: click the 1-line summary bar to inspect.
  const initialOpen = untrack(() => defaultOpen) || (urlExpand && orb.isBench);
  let openByTab = $state({});
  let expandedProc = $state({});
  let procDetail = $state({});
  let procLoading = $state({});

  let hasActivity = $derived(!!activity.input || activity.processes.length > 0);
  let hasInput = $derived(!!activity.input);
  let tabKey = $derived(tab?.id || "");
  let open = $derived(openByTab[tabKey] ?? initialOpen);

  function toggleBar() {
    openByTab = { ...openByTab, [tabKey]: !open };
  }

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
      // Ignore detail fetch failures in transient states
    } finally {
      procLoading = { ...procLoading, [id]: false };
    }
  }
</script>

{#if hasActivity}
  <div class="live-activity" class:open class:has-inputs={hasInput}>
    <button
      type="button"
      class="la-toggle"
      aria-expanded={open}
      onclick={toggleBar}
    >
      {#if !hasInput && activity.processes.length > 1 && activity.processes.every(p => p.kind === 'subagent')}
        <span class="la-summary">{activity.processes.map(p => p.verb).join(' · ')}</span>
        <span class="leader" aria-hidden="true"></span>
        {#each activity.processes.slice(0, 4) as proc}
          <AgentSignal state={proc.state} />
        {/each}
      {:else}
        <i class="led" class:live={!hasInput} class:asks={hasInput} aria-hidden="true"></i>
        <span class="la-summary" class:asks={hasInput}>{activity.summary}</span>
      {/if}
      <span class="la-chev" class:open aria-hidden="true">›</span>
    </button>

    {#if open}
      <div class="la-panel scroll">
        {#if activity.input}
          <div class="la-input-row">
            <i class="led asks" aria-hidden="true"></i>
            <span class="la-tag asks">input</span>
            <span class="la-title">{activity.input.prompt}</span>
          </div>
        {/if}

        {#each activity.processes as proc, idx (procId(proc, idx))}
          {@const id = procId(proc, idx)}
          {@const st = procStateKind(proc.state)}
          {@const canInspect = (proc.kind === "action" && !!proc.key) || !!proc.detail || !!proc.target}
          {@const isOpen = !!expandedProc[id]}
          {@const det = procDetail[id]}
          {#if canInspect}
            <button
              type="button"
              class="la-proc clickable"
              class:is-done={st === "completed"}
              class:is-failed={st === "failed"}
              aria-expanded={isOpen}
              onclick={() => toggleProcess(proc, idx)}
            >
              <span class="la-proc-line1">
                <span class="la-status" aria-label={st}>
                  {#if st === "completed"}
                    <span class="la-mark done" aria-hidden="true">✓</span>
                  {:else if st === "failed"}
                    <span class="la-mark failed" aria-hidden="true">!</span>
                  {:else if st === "queued"}
                    <i class="led dim" aria-hidden="true"></i>
                  {:else}
                    <i class="led live" aria-hidden="true"></i>
                  {/if}
                </span>
                <span class="la-role-pill">
                  <Icon name={processIconName(proc.kind, proc.verb)} size={11} class="la-proc-ico" />
                  <span class="la-verb">{proc.verb}</span>
                </span>
                {#if proc.target}<span class="la-prompt">{proc.target}</span>{/if}
                <span class="la-proc-chev" class:open={isOpen} aria-hidden="true">›</span>
              </span>
            </button>
            {#if isOpen}
              <div class="la-detail">
                {#if proc.target}
                  <div class="la-detail-prompt">{proc.target}</div>
                {/if}
                {#if procLoading[id]}
                  <span class="la-detail-muted">loading…</span>
                {:else if det}
                  {#if det.args}<pre class="la-detail-pre">{det.args}</pre>{/if}
                  {#if det.output}<pre class="la-detail-pre">{det.output}</pre>{/if}
                  {#if !det.args && !det.output && det.text}<pre class="la-detail-pre">{det.text}</pre>{/if}
                {:else if proc.detail}
                  <pre class="la-detail-pre">{proc.detail}</pre>
                {/if}
              </div>
            {/if}
          {:else}
            <div class="la-proc" class:is-done={st === "completed"} class:is-failed={st === "failed"}>
              <span class="la-proc-line1">
                <span class="la-status" aria-label={st}>
                  {#if st === "completed"}
                    <span class="la-mark done" aria-hidden="true">✓</span>
                  {:else if st === "failed"}
                    <span class="la-mark failed" aria-hidden="true">!</span>
                  {:else if st === "queued"}
                    <i class="led dim" aria-hidden="true"></i>
                  {:else}
                    <i class="led live" aria-hidden="true"></i>
                  {/if}
                </span>
                <span class="la-role-pill">
                  <Icon name={processIconName(proc.kind, proc.verb)} size={11} class="la-proc-ico" />
                  <span class="la-verb">{proc.verb}</span>
                </span>
                {#if proc.target}<span class="la-prompt">{proc.target}</span>{/if}
              </span>
            </div>
          {/if}
        {/each}
      </div>
    {/if}
  </div>
{/if}

<style>
  .live-activity { width: 100%; min-width: 0; }

  .la-toggle, .la-input-row {
    display: flex;
    align-items: center;
    gap: 7px;
    width: 100%;
    padding: 3px 6px;
    border: 0;
    border-radius: var(--radius-sm);
    background: none;
    color: var(--fg);
    font-size: 12px;
    text-align: left;
  }
  .la-toggle {
    min-height: 26px;
    margin: 0 -6px;
    line-height: 1.3;
    cursor: pointer;
    transition: background-color var(--t-fast) var(--ease);
  }
  .la-toggle:hover, .la-proc.clickable:hover { background: var(--hover); }

  .la-summary, .la-title {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .la-summary, .la-title { font-weight: 500; color: var(--fg); }
  .la-summary.asks, .la-tag.asks { color: var(--amber); }
  .la-summary:has(+ .leader) { flex: 0 1 auto; }

  .la-chev, .la-tag, .la-verb, .la-proc-chev { flex-shrink: 0; }
  .la-chev {
    color: var(--meta);
    font-size: 13px;
    line-height: 1;
    transition: transform var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  .la-chev.open { color: var(--fg); }
  .la-chev.open, .la-proc-chev.open { transform: rotate(90deg); }

  .la-panel {
    display: flex;
    flex-direction: column;
    gap: 4px;
    margin: 2px 0 4px 4px;
    padding: 4px 0 4px 11px;
    max-height: 280px;
    overflow-y: auto;
  }

  .la-tag { font-size: 10.5px; font-weight: 600; letter-spacing: 0.02em; text-transform: lowercase; }
  .la-detail-muted { font-size: 11px; color: var(--meta); }

  .la-proc {
    display: flex;
    flex-direction: column;
    gap: 3px;
    width: 100%;
    padding: 5px 6px;
    border: 0;
    border-radius: var(--radius-sm);
    background: none;
    text-align: left;
    font-size: 11.5px;
    line-height: 1.38;
    color: var(--meta);
  }
  .la-proc.is-done { opacity: 0.78; }
  .la-proc.is-failed { color: var(--rupture); }
  .la-proc-line1 {
    display: flex;
    align-items: center;
    gap: 6px;
    width: 100%;
    min-width: 0;
  }
  .la-status {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 12px;
    height: 16px;
    flex-shrink: 0;
  }
  .la-status .led.dim {
    opacity: 0.35;
    animation: none;
  }
  .la-mark {
    font-size: 11px;
    font-weight: 700;
    line-height: 1;
  }
  .la-mark.done { color: var(--ok, #4ade80); }
  .la-mark.failed { color: var(--rupture); }
  .la-role-pill {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 2px 4px;
    color: var(--fg);
    font-size: 10.5px;
    font-weight: 600;
    line-height: 1.35;
    flex-shrink: 0;
  }
  .la-prompt {
    flex: 1;
    min-width: 0;
    color: var(--fg);
    font-size: 12px;
    line-height: 1.38;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .la-proc.clickable { cursor: pointer; transition: background-color var(--t-fast) var(--ease); }
  .la-verb { font-weight: 600; color: var(--fg); }
  .la-proc-chev { font-size: 11px; color: var(--meta); transition: transform var(--t-fast) var(--ease); }

  .la-detail {
    margin: 2px 4px 4px 18px;
    padding: 6px 8px;
    background: var(--hover);
    border-radius: var(--radius-sm);
    max-height: 140px;
    overflow: auto;
  }
  .la-detail-prompt {
    margin-bottom: 5px;
    font-size: 11.5px;
    line-height: 1.4;
    color: var(--fg);
    white-space: pre-wrap;
    word-break: break-word;
  }
  .la-detail-pre {
    margin: 0;
    font-family: var(--mono);
    font-size: 11px;
    line-height: 1.4;
    color: var(--fg);
    white-space: pre-wrap;
    word-break: break-word;
  }
  .la-detail-pre + .la-detail-pre {
    margin-top: 5px;
    padding-top: 5px;
  }
</style>
