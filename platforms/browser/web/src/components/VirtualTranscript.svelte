<script module>
  // Bounded LRU scroll memory across O(1) carousel unmount/remount cycles (capped at 100 tabs).
  const MAX_SCROLL_MEMORY = 100;
  const tabScrollMemory = new Map(); // tabId -> { scrollTop, pinned }

  function saveTabScroll(id, top, isPinned) {
    if (!id) return;
    tabScrollMemory.delete(id);
    tabScrollMemory.set(id, { scrollTop: top, pinned: isPinned });
    if (tabScrollMemory.size > MAX_SCROLL_MEMORY) {
      const oldest = tabScrollMemory.keys().next().value;
      if (oldest !== undefined) tabScrollMemory.delete(oldest);
    }
  }
</script>

<script>
  import { onDestroy, onMount, tick } from "svelte";
  import { SvelteMap } from "svelte/reactivity";
  import { orb } from "../lib/store.svelte.js";
  import { selectionToMarkdown } from "../lib/markdownCopy.js";
  import TranscriptRow from "./TranscriptRow.svelte";

  let {
    tabId,
    rows = [],
    earlier = false,
    loaded = false,
    asleep = false,
    busy = false,
    streaming = false,
    hasLiveActivity = false,
    status = "",
    sync = "",
    onEarlier = () => {},
  } = $props();

  const OVERSCAN_ABOVE = 6;
  const OVERSCAN_BELOW = 8;

  let scroller = $state(null);
  let viewportHeight = $state(700);
  let scrollTop = $state(0);
  let pinned = $state(true);

  // Height cache keyed by row.k, persisted while this component stays mounted for the tab.
  const heightCache = new Map();
  let measureVersion = $state(0);

  // Persistent expanded state for actions & run groups inside this tab.
  const expandedMap = new SvelteMap();

  // Ctrl+O (TUI app.tools.expand): expand or collapse all tool runs & actions in this tab.
  let lastToolsSeq = orb.toolsToggleSeq;
  $effect(() => {
    const seq = orb.toolsToggleSeq;
    if (seq === lastToolsSeq) return;
    lastToolsSeq = seq;
    if (orb.shown !== tabId) return;
    const expand = orb.toolsDefaultExpanded;
    expandedMap.clear();
    if (expand) {
      for (const r of rows) {
        if (r.kind === "run") {
          expandedMap.set(r.k, true);
          for (const a of r.actions || []) expandedMap.set(a.k, true);
        }
      }
    }
  });

  function estimateRowHeight(row) {
    if (!row) return 36;
    if (row.kind === "you") {
      const len = row.text?.length || 0;
      const lines = Math.max(1, Math.ceil(len / 68));
      return 48 + lines * 22 + (row.images?.length ? 116 : 0);
    }
    if (row.kind === "run") {
      return 30 + (row.images?.length ? 116 : 0);
    }
    if (row.kind === "peer") {
      const len = row.exchange?.text?.length || row.text?.length || 0;
      const lines = Math.max(1, Math.ceil(len / 68));
      return 34 + lines * 20 + (row.exchange?.reply ? 24 : 0);
    }
    if (row.kind === "note") return 32;
    if (row.kind === "md") {
      const b = row.block;
      if (!b) return 28;
      if (b.type === "code" || b.type === "art") {
        const lines = (b.text || "").split("\n").length;
        return 52 + Math.min(lines, 24) * 20;
      }
      if (b.type === "table") return 40 + (b.rows?.length || 2) * 32;
      if (b.type === "h") return 38;
      if (b.type === "rule") return 18;
      const textLen = (b.spans || []).reduce((n, s) => n + (s.t?.length || 0), 0);
      return Math.max(28, Math.ceil(textLen / 76) * 22 + 8);
    }
    return 36;
  }

  // Recompute cumulative prefix sums in Float64Array (O(n), <0.1ms for 5000 rows).
  let layout = $derived.by(() => {
    void measureVersion;
    const n = rows.length;
    const offsets = new Float64Array(n + 1);
    let y = 0;
    for (let i = 0; i < n; i++) {
      offsets[i] = y;
      const k = rows[i].k;
      const h = heightCache.get(k) ?? estimateRowHeight(rows[i]);
      y += h;
    }
    offsets[n] = y;
    return { offsets, total: y };
  });

  function lowerBound(offsets, n, target) {
    let lo = 0;
    let hi = n;
    while (lo < hi) {
      const mid = (lo + hi) >>> 1;
      if (offsets[mid + 1] <= target) lo = mid + 1;
      else hi = mid;
    }
    return lo;
  }

  let visibleRange = $derived.by(() => {
    const n = rows.length;
    if (n === 0) return { start: 0, end: 0, padTop: 0, padBottom: 0 };
    const { offsets, total } = layout;
    const first = lowerBound(offsets, n, scrollTop);
    const last = lowerBound(offsets, n, scrollTop + viewportHeight);
    const start = Math.max(0, first - OVERSCAN_ABOVE);
    const end = Math.min(n, last + 1 + OVERSCAN_BELOW);
    return {
      start,
      end,
      padTop: offsets[start],
      padBottom: Math.max(0, total - offsets[end]),
    };
  });

  let visibleRows = $derived(rows.slice(visibleRange.start, visibleRange.end));

  // Shared ResizeObserver for all currently mounted rows + viewport container.
  let rowObserver = null;
  let vpObserver = null;
  const observedEls = new Map(); // el -> row.k
  let pendingMeasureRaf = 0;
  let pendingHeightChanges = false;
  let pendingViewportHeight = 0;

  // Track tab switching and prepended earlier-messages anchoring.
  let prevTabId = "";
  let prevFirstKey = "";
  let prevLen = 0;
  let lastScrollTop = 0;

  function scheduleMeasureFlush() {
    if (pendingMeasureRaf) return;
    pendingMeasureRaf = requestAnimationFrame(() => {
      pendingMeasureRaf = 0;
      if (pendingViewportHeight > 0) {
        viewportHeight = pendingViewportHeight;
        pendingViewportHeight = 0;
      }
      if (pendingHeightChanges) {
        pendingHeightChanges = false;
        measureVersion++;
      }
      if (pinned && scroller) {
        scroller.scrollTop = scroller.scrollHeight;
        scrollTop = scroller.scrollTop;
      }
    });
  }

  onMount(() => {
    rowObserver = new ResizeObserver(entries => {
      let changed = false;
      for (const entry of entries) {
        const key = observedEls.get(entry.target);
        if (!key) continue;
        const h = entry.borderBoxSize?.[0]?.blockSize ?? entry.contentRect.height;
        if (h > 0) {
          const prev = heightCache.get(key);
          if (prev === undefined || Math.abs(prev - h) > 0.5) {
            heightCache.set(key, h);
            changed = true;
          }
        }
      }
      if (changed) {
        pendingHeightChanges = true;
        scheduleMeasureFlush();
      }
    });

    vpObserver = new ResizeObserver(entries => {
      const h = entries[0]?.contentRect.height;
      if (h > 0) {
        pendingViewportHeight = h;
        scheduleMeasureFlush();
      }
    });

    if (scroller) {
      vpObserver.observe(scroller);
      viewportHeight = scroller.clientHeight || 700;
    }
  });

  onDestroy(() => {
    if (prevTabId) {
      saveTabScroll(prevTabId, scroller ? scroller.scrollTop : scrollTop, pinned);
    }
    rowObserver?.disconnect();
    vpObserver?.disconnect();
    if (pendingMeasureRaf) cancelAnimationFrame(pendingMeasureRaf);
  });

  // Svelte action to register/unregister a row wrapper element with the shared ResizeObserver.
  function observeRow(el, key) {
    observedEls.set(el, key);
    rowObserver?.observe(el);
    return {
      update(nextKey) {
        observedEls.set(el, nextKey);
      },
      destroy() {
        rowObserver?.unobserve(el);
        observedEls.delete(el);
      },
    };
  }

  // Reset pinning on tab switch; preserve scroll position on prepend (`earlier`); follow tail when pinned.
  $effect(() => {
    const currentTab = tabId;
    const len = rows.length;
    const firstKey = rows[0]?.k || "";

    if (currentTab !== prevTabId) {
      if (prevTabId) {
        saveTabScroll(prevTabId, scroller ? scroller.scrollTop : scrollTop, pinned);
      }
      prevTabId = currentTab;
      prevFirstKey = firstKey;
      prevLen = len;
      const saved = tabScrollMemory.get(currentTab);
      pinned = saved ? saved.pinned : true;
      heightCache.clear();
      measureVersion++;
      tick().then(() => {
        if (!scroller) return;
        if (saved && !saved.pinned) {
          scroller.scrollTop = saved.scrollTop;
          scrollTop = scroller.scrollTop;
          lastScrollTop = scrollTop;
        } else {
          scroller.scrollTop = scroller.scrollHeight;
          scrollTop = scroller.scrollTop;
          lastScrollTop = scrollTop;
        }
      });
      return;
    }

    // Detect prepended rows (`earlier messages`)
    if (prevFirstKey && firstKey && firstKey !== prevFirstKey && len > prevLen && !pinned) {
      const shiftIndex = rows.findIndex(r => r.k === prevFirstKey);
      if (shiftIndex > 0) {
        let addedHeight = 0;
        for (let i = 0; i < shiftIndex; i++) {
          addedHeight += heightCache.get(rows[i].k) ?? estimateRowHeight(rows[i]);
        }
        prevFirstKey = firstKey;
        prevLen = len;
        tick().then(() => {
          if (scroller) {
            scroller.scrollTop += addedHeight;
            scrollTop = scroller.scrollTop;
          }
        });
        return;
      }
    }

    prevFirstKey = firstKey;
    prevLen = len;

    if (pinned) {
      tick().then(() => {
        if (scroller && pinned) {
          scroller.scrollTop = scroller.scrollHeight;
          scrollTop = scroller.scrollTop;
        }
      });
    }
  });

  function onScroll() {
    if (!scroller) return;
    const top = scroller.scrollTop;
    scrollTop = top;
    const distFromBottom = scroller.scrollHeight - top - scroller.clientHeight;
    if (top > lastScrollTop && distFromBottom < 10) {
      pinned = true;
    } else if (top < lastScrollTop && distFromBottom > 24) {
      pinned = false;
    }
    lastScrollTop = top;
    if (tabId) saveTabScroll(tabId, top, pinned);
  }

  function onWheel(e) {
    if (e.deltaY < 0) pinned = false;
  }

  function onTouchMove() {
    pinned = false;
  }

  function onKeyDown(e) {
    if (["ArrowUp", "PageUp", "Home"].includes(e.key)) pinned = false;
    if (e.key === "End") scrollToBottom();
  }

  export function scrollToBottom() {
    pinned = true;
    if (scroller) {
      scroller.scrollTop = scroller.scrollHeight;
      scrollTop = scroller.scrollTop;
    }
  }

  function handleToggle(key, singletonParent) {
    const open = !expandedMap.get(key);
    // A detail already open when a second action arrives stays visible.
    if (singletonParent) expandedMap.set(singletonParent, open);
    if (open) pinned = false;
    expandedMap.set(key, open);
  }

  function handleCopy(e) {
    const md = selectionToMarkdown(window.getSelection());
    if (md && e.clipboardData) {
      e.clipboardData.setData("text/plain", md);
      e.preventDefault();
    }
  }

  let statusWorking = $derived(
    status === "sending…" ||
      status === "opening the thread…" ||
      status === "reconnecting" ||
      (busy && !!status && !status.startsWith("error") && !status.startsWith("failed") && !status.startsWith("refused")),
  );
  let statusAlarm = $derived(
    !!status && !statusWorking && !status.startsWith("asleep") && !status.startsWith("offline"),
  );
  let lastRowLive = $derived(rows.length > 0 && !!rows[rows.length - 1]?.live);
  let showingTailWorking = $derived(
    !streaming && rows.length > 0 && (statusWorking || (busy && !lastRowLive)),
  );
</script>

<div class="transcript-shell">
  <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
  <div
    class="transcript scroll"
    role="log"
    aria-live="off"
    aria-label="Messages"
    bind:this={scroller}
    onscroll={onScroll}
    onwheel={onWheel}
    ontouchmove={onTouchMove}
    onkeydown={onKeyDown}
    oncopy={handleCopy}
    tabindex="-1"
  >
    <div class="chat-col">
      {#if earlier}
        <button class="earlier-btn btn subtle" type="button" onclick={() => { pinned = false; onEarlier(); }}>
          ↑ earlier messages
        </button>
      {/if}

      {#if rows.length === 0}
        <div class="empty-state">
          {#if statusAlarm || status.startsWith("offline") || sync.includes("interrupted")}
            <p class="status-banner" class:alarm={statusAlarm} role="alert">{status || sync}</p>
            <button type="button" class="btn subtle" onclick={() => orb.send({ do: "tab.sync", tab: tabId })}>Refresh conversation</button>
          {:else if !loaded && !statusWorking}
            <i class="led round live"></i>
            <span>loading…</span>
          {:else if statusWorking}
            <i class="led round live"></i>
            <span>{status}</span>
          {:else if busy}
            <i class="led round live"></i>
            <span class="empty-working">{status || "working…"}</span>
          {:else if asleep}
            <span>asleep · a message wakes it</span>
          {:else}
            <span class="empty-mark"></span>
            <span>ready</span>
          {/if}
        </div>
      {:else}
        <div class="virt-list" style="padding-top:{visibleRange.padTop}px;padding-bottom:{visibleRange.padBottom}px;">
          {#each visibleRows as row (row.k)}
            <div class="virt-row" use:observeRow={row.k}>
              <TranscriptRow {row} {tabId} {expandedMap} onToggle={handleToggle} />
            </div>
          {/each}
        </div>
      {/if}

      <div class="tail-space">
        {#if streaming}
          <span class="caret" aria-hidden="true"></span>
        {:else if showingTailWorking && (!hasLiveActivity || status === 'reconnecting')}
          <div class="working-line">
            <i class="led round live"></i>
            <span>{status || "working…"}</span>
          </div>
        {/if}
        {#if sync && rows.length > 0}
          <p class="status-line">{sync}</p>
        {/if}
        {#if status && !statusWorking && !showingTailWorking && rows.length > 0}
          <p class="status-line" class:alarm={statusAlarm}>{status}</p>
        {/if}
      </div>
    </div>
  </div>

  {#if !pinned && rows.length > 0}
    <button class="jump-live btn" type="button" onclick={scrollToBottom} title="Jump to bottom (End)">
      ↓ live
    </button>
  {/if}
</div>

<style>
  .transcript-shell {
    position: relative;
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
  }
  .transcript {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    overflow-anchor: none;
    overflow-wrap: anywhere;
    contain: layout style;
    padding: 10px var(--margin) 0;
  }
  .transcript:focus-visible { outline: 0; }
  .chat-col {
    max-width: 780px;
    margin-inline: auto;
  }
  .earlier-btn {
    display: flex;
    margin: 0 auto 14px;
    font-size: 11.5px;
    padding: 4px 12px;
    border-radius: var(--radius-sm);
  }
  .empty-state {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 12px;
    padding: 64px 0;
    font-size: var(--small);
    font-weight: 600;
    color: var(--meta);
    animation: view-in var(--t-med) var(--ease);
  }
  .empty-mark {
    width: 24px;
    height: 24px;
    background: var(--rule);
    mask: url(ordalie.svg) center / contain no-repeat;
  }
  .virt-row {
    contain: layout style;
  }
  .tail-space {
    padding: 8px 0 12px;
  }
  .caret {
    display: block;
    width: 8px;
    height: 16px;
    border-radius: 0;
    background: var(--rupture);
    animation: led-step 0.9s steps(1) infinite;
  }
  .empty-working {
    color: var(--fg);
    font-weight: 500;
  }
  .working-line {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    padding-top: 6px;
    font-size: 12px;
    font-weight: 500;
    color: var(--fg);
  }
  .status-line {
    font-size: 12px;
    color: var(--meta);
    padding-top: 6px;
    white-space: pre-wrap;
  }
  .status-line.alarm {
    color: var(--rupture);
    font-weight: 600;
  }
  .status-banner {
    max-width: 540px;
    padding: 10px 14px;
    border: 1px solid color-mix(in srgb, var(--rupture) 40%, transparent);
    border-radius: var(--radius-sm);
    background: var(--rupture-soft);
    font-size: var(--small);
    font-weight: 500;
    line-height: 1.5;
    text-align: left;
    white-space: pre-wrap;
  }
  .jump-live {
    position: absolute;
    right: 20px;
    bottom: 12px;
    padding: 4px 10px;
    border-radius: var(--radius-sm);
    font-size: 12px;
    background: var(--fg);
    color: var(--bg);
    animation: drop-in var(--t-fast) var(--ease);
    z-index: 2;
  }
</style>
