<script>
  import { orb } from "../lib/store.svelte.js";
  import { collectConversationAssets } from "../lib/assets.js";
  import { collectTabActivity, hasVisibleText, stripAnsi } from "../lib/utils.js";
  import VirtualTranscript from "./VirtualTranscript.svelte";
  import PromptBox from "./PromptBox.svelte";
  import LiveActivityBar from "./LiveActivityBar.svelte";
  import ChatAssets from "./ChatAssets.svelte";

  let { tab, tileId = "" } = $props();

  let transcriptRef = $state(null);
  let expandedSlots = $state({});
  let dismissedActing = $state(false);
  let assetsOpen = $state(false);

  $effect(() => {
    if (!tab.acting) dismissedActing = false;
  });

  let rows = $derived(orb.rowsByTab[tab.id] || []);
  let assets = $derived(collectConversationAssets(rows, tab.cwd || ""));
  let visibleSlots = $derived((tab.slots || []).filter(s => hasVisibleText(s.lines)));
  let activity = $derived(collectTabActivity(tab, rows));
  let hasLiveActivity = $derived(!!activity.input || activity.processes.length > 0);
  let isFocusedPane = $derived(orb.isSplit && orb.activeTileId === tileId);

  $effect(() => {
    if (assetsOpen && assets.total === 0) assetsOpen = false;
  });
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  class="chat-pane"
  class:split-focus={isFocusedPane}
>
  {#if tab.acting && !dismissedActing}
    <div class="acting">
      <p>Another device is controlling this session.</p>
      <div class="acting-actions">
        <button type="button" class="btn" onclick={() => orb.send({ do: "abort", tab: tab.id })}>stop</button>
        <button
          type="button"
          class="acting-dismiss"
          onclick={() => (dismissedActing = true)}
          title="Hide banner (peer keeps running)"
          aria-label="Dismiss banner"
        >×</button>
      </div>
    </div>
  {/if}

  <VirtualTranscript
    bind:this={transcriptRef}
    tabId={tab.id}
    {rows}
    earlier={!!tab.earlier}
    loaded={!!tab.loaded}
    asleep={!!tab.asleep}
    busy={!!tab.busy}
    streaming={!!tab.streaming}
    {hasLiveActivity}
    status={tab.status || ""}
    sync={tab.sync || ""}
    onEarlier={() => orb.send({ do: "earlier", tab: tab.id })}
  />

  <div class="composer-dock">
    {#if visibleSlots.length > 0}
      <div class="slots">
        {#each visibleSlots as s (s.key)}
          {@const open = !!expandedSlots[s.key]}
          <button
            type="button"
            class="slot-line"
            class:alarm={s.alarm}
            class:folded={!open}
            onclick={() => (expandedSlots = { ...expandedSlots, [s.key]: !open })}
          >
            {stripAnsi(s.lines.join("\n"))}
          </button>
        {/each}
      </div>
    {/if}

    <div class="composer-activity">
      <LiveActivityBar {tab} {activity} />
    </div>

    {#if assetsOpen && assets.total > 0}
      <ChatAssets {tab} {assets} onClose={() => (assetsOpen = false)} />
    {/if}

    <PromptBox
      {tab}
      assetsCount={assets.total}
      {assetsOpen}
      onToggleAssets={() => (assetsOpen = !assetsOpen)}
      onSent={() => transcriptRef?.scrollToBottom()}
    />
  </div>
</div>

<style>
  .chat-pane {
    flex: 1;
    min-width: 0;
    min-height: 0;
    display: flex;
    flex-direction: column;
    position: relative;
    overflow: hidden;
  }
  .composer-activity {
    width: 100%;
    max-width: calc(780px + 2 * var(--margin));
    margin: 0 auto 4px;
    padding: 4px var(--margin) 2px;
    background: var(--bg);
  }
  .composer-activity:empty {
    display: none;
  }
  .composer-dock {
    position: relative;
    flex: none;
    display: flex;
    flex-direction: column;
    z-index: 3;
  }
  .acting {
    pointer-events: auto;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 16px;
    flex-shrink: 0;
    padding: 10px var(--margin);
    color: var(--paper-ink);
    background: var(--blue);
    animation: drop-in var(--t-med) var(--ease);
  }
  .acting p {
    flex: 1;
    font-size: var(--small);
  }
  .acting-actions {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    flex-shrink: 0;
  }
  .acting .btn {
    color: var(--blue);
    background: var(--paper-ink);
    border-color: transparent;
  }
  .acting-dismiss {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 26px;
    height: 26px;
    padding: 0;
    border: 1px solid #FFFFFF44;
    border-radius: var(--radius-sm);
    background: transparent;
    color: var(--paper-ink);
    font-size: 16px;
    line-height: 1;
    cursor: pointer;
    transition: background-color var(--t-fast) var(--ease), border-color var(--t-fast) var(--ease);
  }
  .acting-dismiss:hover {
    background: #FFFFFF22;
  }
  .slots {
    width: 100%;
    max-width: 752px;
    margin: 0 auto;
    padding: 4px var(--margin) 0;
    flex-shrink: 0;
  }
  .slot-line {
    display: block;
    width: 100%;
    padding: 5px 10px;
    margin: 2px 0;
    border: 1px solid var(--rule);
    border-radius: 0;
    background: var(--recessed);
    text-align: left;
    font-size: 11.5px;
    color: var(--mute);
    white-space: pre-wrap;
    cursor: pointer;
    transition: background-color var(--t-fast) var(--ease);
  }
  .slot-line:hover { background: var(--hover); }
  .slot-line.folded {
    display: -webkit-box;
    -webkit-line-clamp: 3;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
</style>
