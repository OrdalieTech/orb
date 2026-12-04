<script>
  import { untrack } from "svelte";
  import { orb } from "../lib/store.svelte.js";
  import { collectTabActivity, processIconName } from "../lib/utils.js";
  import Icon from "./Icon.svelte";

  let { tab = null, defaultOpen = false } = $props();

  const urlExpand =
    typeof location !== "undefined" &&
    new URLSearchParams(location.search).get("expand") === "activity";

  // Folded or not per conversation (as the apps keep it): a pane that switches tabs shows each its own.
  const initialOpen = untrack(() => defaultOpen) || (urlExpand && orb.isBench);
  let openByTab = $state({});
  let open = $derived(openByTab[tab?.id || ""] ?? initialOpen);
  let expandedProc = $state({});
  let procDetail = $state({});
  let procLoading = $state({});

  let rows = $derived(tab ? orb.rowsByTab[tab.id] || [] : []);
  let activity = $derived(collectTabActivity(tab, rows));
  let hasActivity = $derived(!!activity.input || activity.processes.length > 0);
  let hasInput = $derived(!!activity.input);

  const procId = (proc, idx) => `${tab?.id || ""}:${proc.key || idx}`;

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
      onclick={() => (openByTab = { ...openByTab, [tab?.id || ""]: !open })}
    >
      <i class="led" class:live={!hasInput} class:asks={hasInput} aria-hidden="true"></i>
      <span class="la-summary" class:asks={hasInput}>{activity.summary}</span>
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
          {@const canInspect = (proc.kind === "action" && !!proc.key) || !!proc.detail}
          {@const isOpen = !!expandedProc[id]}
          {@const det = procDetail[id]}
          {@const isError = proc.state === "error" || proc.state === "input"}
          {@const isLive = !isError && proc.state !== "done"}
          {#if canInspect}
            <button
              type="button"
              class="la-proc clickable"
              aria-expanded={isOpen}
              onclick={() => toggleProcess(proc, idx)}
            >
              <span class="la-proc-main">
                <i class="led" class:live={isLive} class:asks={isError} aria-hidden="true"></i>
                <Icon name={processIconName(proc.kind, proc.verb)} size={12} class="la-proc-ico" />
                <span class="la-verb">{proc.verb}</span>
                {#if proc.target}<span class="la-target">{proc.target}</span>{/if}
                <span class="la-proc-chev" class:open={isOpen} aria-hidden="true">›</span>
              </span>
              {#if proc.detail && !isOpen}
                <span class="la-proc-sub">{proc.detail}</span>
              {/if}
            </button>
            {#if isOpen}
              <div class="la-detail">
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
            <div class="la-proc">
              <span class="la-proc-main">
                <i class="led" class:live={isLive} class:asks={isError} aria-hidden="true"></i>
                <Icon name={processIconName(proc.kind, proc.verb)} size={12} class="la-proc-ico" />
                <span class="la-verb">{proc.verb}</span>
                {#if proc.target}<span class="la-target">{proc.target}</span>{/if}
              </span>
              {#if proc.detail}
                <span class="la-proc-sub">{proc.detail}</span>
              {/if}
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

  .la-summary, .la-title, .la-target {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .la-summary, .la-title { font-weight: 500; color: var(--fg); }
  .la-summary.asks, .la-tag.asks { color: var(--rupture); }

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
    gap: 2px;
    margin: 2px 0 4px 4px;
    padding: 4px 0 4px 11px;
    border-left: 1px solid var(--rule);
    max-height: 220px;
    overflow-y: auto;
  }

  .la-tag { font-size: 10.5px; font-weight: 600; letter-spacing: 0.02em; text-transform: lowercase; }
  .la-detail-muted { font-size: 11px; color: var(--meta); }

  .la-proc {
    display: flex;
    flex-direction: column;
    gap: 1px;
    width: 100%;
    padding: 3px 5px;
    border: 0;
    border-radius: var(--radius-sm);
    background: none;
    text-align: left;
    font-size: 11.5px;
    line-height: 1.35;
    color: var(--meta);
  }
  .la-proc-main {
    display: flex;
    align-items: center;
    gap: 6px;
    width: 100%;
    min-width: 0;
  }
  .la-proc-sub {
    padding-left: 13px;
    font-size: 11px;
    color: var(--meta);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .la-proc.clickable { cursor: pointer; transition: background-color var(--t-fast) var(--ease); }
  .la-verb { font-weight: 500; color: var(--fg); }
  .la-target { font-family: var(--mono); font-size: 11px; color: var(--meta); }
  .la-proc-chev { font-size: 11px; color: var(--meta); transition: transform var(--t-fast) var(--ease); }

  .la-detail {
    margin: 2px 4px 4px 6px;
    padding: 6px 8px;
    border-left: 1px solid var(--rule);
    background: var(--hover);
    border-radius: 0 var(--radius-sm) var(--radius-sm) 0;
    max-height: 120px;
    overflow: auto;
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
    border-top: 1px solid var(--rule);
  }
</style>
