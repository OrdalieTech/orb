<script>
  import { untrack } from "svelte";
  import { orb } from "../lib/store.svelte.js";
  import { collectLiveActivity } from "../lib/utils.js";

  let { currentTabId = "", defaultOpen = false } = $props();

  const urlExpand =
    typeof location !== "undefined" &&
    new URLSearchParams(location.search).get("expand") === "activity";

  let open = $state(untrack(() => defaultOpen) || (urlExpand && orb.isBench));
  let expandedProc = $state({});
  let procDetail = $state({});
  let procLoading = $state({});

  let activity = $derived(collectLiveActivity(orb.state.tabs, orb.rowsByTab, orb.home));
  let hasActivity = $derived(
    activity.inputs.length > 0 || activity.agents.length > 0 || activity.remotes.length > 0,
  );
  let hasInputs = $derived(activity.inputs.length > 0);

  const procId = (tabId, proc, idx) => `${tabId}:${proc.key || idx}`;

  async function toggleProcess(ag, proc, idx) {
    const id = procId(ag.tabId, proc, idx);
    const next = !expandedProc[id];
    expandedProc = { ...expandedProc, [id]: next };
    if (!next || proc.kind !== "action" || !proc.key || procDetail[id] || procLoading[id]) return;
    procLoading = { ...procLoading, [id]: true };
    try {
      const res = await orb.ask("detail", { tab: ag.tabId, key: proc.key });
      if (res) procDetail = { ...procDetail, [id]: res };
    } catch {
      // Ignore detail fetch failures in transient states
    } finally {
      procLoading = { ...procLoading, [id]: false };
    }
  }
</script>

{#snippet row(cls, current, onclick, ledClass, hue, tag, title, where)}
  <button type="button" class="la-row {cls}" class:current {onclick}>
    <i
      class="led {ledClass}"
      style={hue != null ? `--hue: var(--hue${hue})` : undefined}
      aria-hidden="true"
    ></i>
    {#if tag}<span class="la-tag asks">{tag}</span>{/if}
    <span class="la-title">{title}</span>
    {#if where}<span class="la-where">{where}</span>{/if}
    <span class="la-jump" aria-hidden="true">→</span>
  </button>
{/snippet}

{#if hasActivity}
  <div class="live-activity" class:open class:has-inputs={hasInputs}>
    <button
      type="button"
      class="la-toggle"
      aria-expanded={open}
      onclick={() => (open = !open)}
    >
      <i class="led" class:live={!hasInputs} class:asks={hasInputs} aria-hidden="true"></i>
      <span class="la-summary" class:asks={hasInputs}>{activity.summary}</span>
      <span class="la-chev" class:open aria-hidden="true">›</span>
    </button>

    {#if open}
      <div class="la-panel scroll">
        {#each activity.inputs as inp (inp.tabId)}
          <div class="la-group">
            {@render row("la-input", inp.tabId === currentTabId, () => orb.focus(inp.tabId), "asks", null, "input", inp.prompt, inp.where)}
          </div>
        {/each}

        {#each activity.agents as ag (ag.tabId)}
          <div class="la-group">
            {@render row("la-agent", ag.tabId === currentTabId, () => orb.focus(ag.tabId), "live", ag.hue, "", ag.title, ag.where)}
            {#if ag.processes.length > 0}
              <div class="la-procs">
                {#each ag.processes as proc, idx (procId(ag.tabId, proc, idx))}
                  {@const id = procId(ag.tabId, proc, idx)}
                  {@const canInspect = (proc.kind === "action" && !!proc.key) || (proc.kind === "subagent" && !!proc.detail)}
                  {@const isOpen = !!expandedProc[id]}
                  {@const det = procDetail[id]}
                  {#if canInspect}
                    <button
                      type="button"
                      class="la-proc clickable"
                      aria-expanded={isOpen}
                      onclick={() => toggleProcess(ag, proc, idx)}
                    >
                      <span class="la-verb">{proc.verb}</span>
                      {#if proc.target}<span class="la-target">{proc.target}</span>{/if}
                      <span class="la-proc-chev" class:open={isOpen} aria-hidden="true">›</span>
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
                      <span class="la-verb">{proc.verb}</span>
                      {#if proc.target}<span class="la-target">{proc.target}</span>{/if}
                    </div>
                  {/if}
                {/each}
              </div>
            {/if}
          </div>
        {/each}

        {#each activity.remotes as rem (rem.instance || `${rem.peer}:${rem.label}`)}
          <div class="la-group">
            {@render row("la-remote", false, () => orb.openEntry("i:" + rem.instance), "live", rem.hue, "", rem.label, rem.where)}
          </div>
        {/each}
      </div>
    {/if}
  </div>
{/if}

<style>
  .live-activity { width: 100%; min-width: 0; }

  .la-toggle, .la-row {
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
    cursor: pointer;
    transition: background-color var(--t-fast) var(--ease);
  }
  .la-toggle { min-height: 26px; margin: 0 -6px; line-height: 1.3; }
  .la-toggle:hover, .la-row:hover, .la-proc.clickable:hover { background: var(--hover); }
  .la-row.current .la-title { font-weight: 600; }

  .la-summary, .la-title, .la-target {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .la-summary, .la-title { font-weight: 500; color: var(--fg); }
  .la-summary.asks, .la-tag.asks { color: var(--rupture); }

  .la-chev, .la-tag, .la-where, .la-jump, .la-verb, .la-proc-chev { flex-shrink: 0; }
  .la-chev {
    color: var(--meta);
    font-size: 13px;
    line-height: 1;
    transition: transform var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  .la-chev.open { color: var(--fg); }
  .la-chev.open, .la-proc-chev.open { transform: rotate(90deg); }

  .la-panel, .la-group, .la-procs { display: flex; flex-direction: column; gap: 2px; }
  .la-panel {
    margin: 2px 0 4px 4px;
    padding: 4px 0 4px 11px;
    border-left: 1px solid var(--rule);
    max-height: 220px;
    overflow-y: auto;
    gap: 4px;
  }

  .la-tag { font-size: 10.5px; font-weight: 600; letter-spacing: 0.02em; text-transform: lowercase; }
  .la-where, .la-detail-muted { font-size: 11px; color: var(--meta); }
  .la-jump {
    font-size: 11.5px;
    color: var(--meta);
    opacity: 0.7;
    transition: opacity var(--t-fast) var(--ease), transform var(--t-fast) var(--ease);
  }
  .la-row:hover .la-jump { opacity: 1; color: var(--fg); transform: translateX(1px); }

  .la-procs { margin-left: 10px; padding-left: 10px; border-left: 1px solid var(--rule); }
  .la-proc {
    display: flex;
    align-items: baseline;
    gap: 6px;
    width: 100%;
    padding: 2px 5px;
    border: 0;
    border-radius: var(--radius-sm);
    background: none;
    text-align: left;
    font-size: 11.5px;
    line-height: 1.35;
    color: var(--meta);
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
