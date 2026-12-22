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
  import { onDestroy, onMount, tick, untrack } from "svelte";
  import { SvelteMap } from "svelte/reactivity";
  import { orb } from "../lib/store.svelte.js";
  import { selectionToMarkdown } from "../lib/markdownCopy.js";
  import TranscriptRow from "./TranscriptRow.svelte";
  import MessageMenu from "./MessageMenu.svelte";
  import { actionEffect, messageActions, messageTarget } from "../lib/actions.js";
  import { bubbleRuns, bubbleSpace } from "../lib/bubbles.js";
  import { answerStart, arrivals, lastYouIndex, newMessageStart, silentRow } from "../lib/log.js";
  import { blocksToMarkdown } from "../lib/markdownCopy.js";
  import { firstLine } from "../lib/pill.js";
  import { easeOut, reduced } from "../lib/motion.js";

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
    dockSpace = 0, // the floating dock's height: the log scrolls under it
    composerSpace = 0, // the composer's height: the log runs down to its top edge
    pieces = false, // the dock floats more than the composer (process rows, pill, chip, queued)
    chip = $bindable(null), // the new message chip, drawn by the dock in the pill's place
    waiting = false, // the run answered and its turn waits on background work
    onEarlier = () => {},
  } = $props();

  const OVERSCAN_ABOVE = 6;
  const OVERSCAN_BELOW = 8;

  let scroller = $state(null);
  let viewportHeight = $state(700);
  let scrollTop = $state(0);
  let pinned = $state(true);
  // The end of the log is out of view: only then is there a latest to jump to.
  let behind = $state(false);
  let under = $state(false); // any of the log lies below the end: it fades under the dock
  function measureBehind() {
    const below = scroller ? scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight : 0;
    behind = below > 24;
    under = below > 1;
  }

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
    for (const r of rows) {
      if (r.kind !== "run") continue;
      // Collapsing closes the work lines a failure opened too.
      expandedMap.set(r.k, expand);
      if (expand) for (const a of r.actions || []) expandedMap.set(a.k, true);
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
      // A failed group opens by itself: its step list is drawn too.
      const list = row.open ? 40 + 22 * Math.min(8, row.actions?.length || 0) : 0;
      return 30 + list + (row.images?.length ? 116 : 0);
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
  // Space above each row: paragraphs of one answer sit closer than the turn's other blocks; inside
  // a bubble the space is the bubble's own (inner), and two bubbles in a row stack 4px apart.
  let runs = $derived(bubbleRuns(rows));
  function spaceAt(i) {
    if (silentRow(rows[i])) return { gap: 0, inner: 0 };
    const base = i === 0 ? 0 : rows[i]?.kind === "md" && rows[i - 1]?.kind === "md" ? 14 : 18;
    return bubbleSpace(rows, runs, i, base);
  }
  const gapAt = i => spaceAt(i).gap;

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

  // Earlier messages never move what is on screen. Pressing records the row on screen and its
  // offset from the top; the older rows are inserted above and, through every re-measurement
  // that follows, the scroll keeps that row at that offset until the person scrolls. The control
  // waits (`Loading earlier messages`) until they arrive, or 10 s.
  let loadingEarlier = $state(false);
  let earlierTimer = 0;
  let anchor = null; // { key, offset }, until the person scrolls
  // Room under the last row when the rows on screen did not fill it: without it the scroll could
  // not keep the anchor where it was. It shrinks to what shows as the person scrolls.
  let slack = $state(0);

  // A row's content starts below the space above it, which changes when rows arrive before it
  // (the first row has none): the anchor is the content, where the eye is.
  const contentTop = el => el.getBoundingClientRect().top + (+el.dataset.gap || 0);

  function rowOnScreen() {
    const top = scroller.getBoundingClientRect().top;
    for (const el of scroller.querySelectorAll(".virt-row")) {
      if (el.getBoundingClientRect().bottom > top + 1) return { key: el.dataset.k, offset: contentTop(el) - top };
    }
    return null;
  }

  function setTop(v) {
    scroller.scrollTop = v;
    scrollTop = lastScrollTop = scroller.scrollTop;
  }

  function holdAnchor(depth = 0) {
    if (!anchor || !scroller) return;
    // Rows drawn but not yet reported by the observer: take their heights now, or a row that
    // leaves the drawn range before it is measured would come back at its estimate and move the
    // anchor each time the range shifts.
    let measured = false;
    for (const el of scroller.querySelectorAll(".virt-row")) {
      const h = el.getBoundingClientRect().height;
      const prev = heightCache.get(el.dataset.k);
      if (h > 0 && (prev === undefined || Math.abs(prev - h) > 0.5)) {
        heightCache.set(el.dataset.k, h);
        measured = true;
      }
    }
    if (measured) measureVersion++;
    const box = scroller.getBoundingClientRect().top;
    const el = scroller.querySelector(`.virt-row[data-k="${CSS.escape(anchor.key)}"]`);
    let want;
    if (el) want = scroller.scrollTop + contentTop(el) - box - anchor.offset;
    else {
      // Not drawn at the new offsets yet: place it by the layout, then by its measured place.
      const i = rows.findIndex(r => r.k === anchor.key);
      const list = scroller.querySelector(".virt-list");
      if (i < 0 || !list) {
        anchor = null;
        return;
      }
      want = list.getBoundingClientRect().top - box + scroller.scrollTop + layout.offsets[i] + gapAt(i) - anchor.offset;
    }
    const short = want - (scroller.scrollHeight - scroller.clientHeight);
    if (short > 0.5) slack += Math.ceil(short);
    if (Math.abs(want - scroller.scrollTop) > 0.5) setTop(want);
    if ((!el || short > 0.5) && depth < 3) tick().then(() => holdAnchor(depth + 1));
  }

  // The person scrolls: the anchor has done its job.
  function letGo() {
    anchor = null;
  }

  function loadEarlier() {
    if (loadingEarlier || !scroller) return;
    anchor = rowOnScreen();
    pinned = false;
    loadingEarlier = true;
    clearTimeout(earlierTimer);
    earlierTimer = setTimeout(() => (loadingEarlier = false), 10_000);
    onEarlier();
  }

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
      measureList();
      if (anchor) tick().then(() => holdAnchor());
      else if (pinned && scroller) {
        scroller.scrollTop = scroller.scrollHeight;
        scrollTop = scroller.scrollTop;
      }
      measureBehind();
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
      if (!changed) return;
      // Holding a row (earlier messages, a scroll to a message): correct it now, after layout and
      // before paint, and again once the re-measured offsets are drawn, so a picture or a block
      // that lays out late above it never moves it for a frame.
      if (anchor) {
        measureVersion++;
        holdAnchor();
        tick().then(() => holdAnchor());
        return;
      }
      pendingHeightChanges = true;
      scheduleMeasureFlush();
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
    clearTimeout(earlierTimer);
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
      anchor = null;
      slack = 0;
      loadingEarlier = false;
      clearTimeout(earlierTimer);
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

    // Earlier messages arrived: the control can be pressed again, the row on screen stays put.
    const prepended = !!prevFirstKey && !!firstKey && firstKey !== prevFirstKey && len > prevLen;
    if (prepended) {
      loadingEarlier = false;
      clearTimeout(earlierTimer);
    }
    if (anchor) {
      prevFirstKey = firstKey;
      prevLen = len;
      tick().then(() => holdAnchor());
      return;
    }

    // Rows prepended some other way: keep the place by their estimated height.
    if (prepended && !pinned) {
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

  // The dock grows and shrinks (the running pill comes and goes): stay on the end when pinned.
  $effect(() => {
    void dockSpace;
    if (!pinned) return;
    tick().then(() => {
      if (scroller && pinned) {
        scroller.scrollTop = scroller.scrollHeight;
        scrollTop = scroller.scrollTop;
      }
    });
  });

  // The control going away when nothing earlier is left moves the rows up: hold them too.
  $effect(() => {
    void earlier;
    if (anchor) tick().then(() => holdAnchor());
  });

  function onScroll() {
    if (!scroller) return;
    const top = scroller.scrollTop;
    scrollTop = top;
    measureList();
    if (anchor) {
      // Our own scroll, or the browser clamping it as heights change: hold the row again.
      lastScrollTop = top;
      holdAnchor();
      measureBehind();
      return;
    }
    if (slack > 0) {
      const showing = top + scroller.clientHeight - (scroller.scrollHeight - slack);
      slack = Math.max(0, Math.ceil(showing));
    }
    const distFromBottom = scroller.scrollHeight - top - scroller.clientHeight;
    if (top > lastScrollTop && distFromBottom < 10) {
      pinned = true;
      slack = 0;
    } else if (top < lastScrollTop && distFromBottom > 24) {
      pinned = false;
    }
    lastScrollTop = top;
    measureBehind();
    if (tabId) saveTabScroll(tabId, top, pinned);
  }

  function onWheel(e) {
    letGo();
    if (e.deltaY < 0) pinned = false;
  }

  function onTouchMove() {
    letGo();
    pinned = false;
  }

  function onKeyDown(e) {
    if (["ArrowUp", "ArrowDown", "PageUp", "PageDown", "Home", "End", " "].includes(e.key)) letGo();
    if (["ArrowUp", "PageUp", "Home"].includes(e.key)) pinned = false;
    if (e.key === "End") scrollToBottom();
  }

  export function scrollToBottom() {
    letGo();
    cancelAnimationFrame(easing);
    chip = null;
    slack = 0;
    pinned = true;
    if (scroller) {
      scroller.scrollTop = scroller.scrollHeight;
      scrollTop = scroller.scrollTop;
    }
  }

  // Copying an answer takes its blocks from first to last.
  let copied = $state("");
  let lastAnswer = $derived.by(() => {
    for (let i = rows.length - 1; i >= 0; i--) if (answerStart(rows, i, streaming) >= 0) return i;
    return -1;
  });
  function copyAnswer(from, to) {
    const md = blocksToMarkdown(rows.slice(from, to + 1).map(r => r.block).filter(Boolean));
    const key = rows[to].k;
    navigator.clipboard?.writeText(md).then(() => {
      copied = key;
      setTimeout(() => { if (copied === key) copied = ""; }, 1200);
    }).catch(() => orb.showToast("Copying needs clipboard access."));
  }

  // Message actions: a right-click, the `⋯` on hover, or on touch a long press opens the menu
  // (docs/DESIGN.md, Message actions). On touch the text is not selectable until `Select text`.
  let menu = $state(null); // { x, y, target, items, touch }
  let selectable = $state("");
  let copiedFlag = $state(null); // { x, y }
  function openMenu(i, x, y, touch = false) {
    const target = messageTarget(rows, i);
    if (!target || orb.editingEntry) return false;
    const share = typeof navigator !== "undefined" && typeof navigator.share === "function";
    menu = { x, y, target, touch, items: messageActions(target, { share, touch }) };
    return true;
  }
  // Escape goes to the open menu before anything else (App's overlay stack).
  $effect(() => {
    orb.messageMenuClose = menu ? () => (menu = null) : null;
    return () => (orb.messageMenuClose = null);
  });
  let heldAt = 0;
  function onContext(e, i) {
    if (e.target.closest?.("a, input, textarea, .you-edit-box")) return;
    // A long press already opened it (Android fires contextmenu for the same press).
    if (Date.now() - heldAt < 800) return e.preventDefault();
    if (openMenu(i, e.clientX, e.clientY)) e.preventDefault();
  }
  let hold = null;
  function holdStart(e, i) {
    if (e.pointerType !== "touch") return;
    const at = { x: e.clientX, y: e.clientY };
    hold = { at, timer: setTimeout(() => {
      if (openMenu(i, at.x, at.y, true)) heldAt = Date.now();
      hold = null;
    }, 480) };
  }
  function holdMove(e) {
    if (hold && Math.hypot(e.clientX - hold.at.x, e.clientY - hold.at.y) > 10) holdEnd();
  }
  function holdEnd() {
    if (hold) clearTimeout(hold.timer);
    hold = null;
  }
  async function pick(item) {
    const { target, x, y } = menu;
    menu = null;
    const fx = actionEffect(item.id, target);
    if (fx.clipboard != null) {
      try {
        await navigator.clipboard.writeText(fx.clipboard);
        copiedFlag = { x, y };
        const mine = copiedFlag;
        setTimeout(() => { if (copiedFlag === mine) copiedFlag = null; }, 1200);
      } catch {
        orb.showToast("Copying needs clipboard access.");
      }
    }
    if (fx.composer) (item.id === "quote" ? orb.quoteIntoPrompt(target.text) : orb.insertIntoPrompt(fx.composer));
    if (fx.share) navigator.share?.({ text: fx.share }).catch(() => {});
    if (fx.edit) orb.startEditingEntry(tabId, fx.edit);
    if (fx.select) selectable = fx.select;
  }

  // The band and the chip fade in and out in 120 ms.
  function bandT() {
    if (reduced()) return { duration: 0 };
    return { duration: 120, easing: easeOut, css: t => `opacity: ${t}` };
  }

  // was: whether it shows open now, for a line that opens by itself (a failed work line).
  function handleToggle(key, singletonParent, was) {
    const open = !(was ?? expandedMap.get(key));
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

  // Where the rows sit in the scroll: the list starts below the earlier-messages control.
  let listOffset = $state(0);
  function measureList() {
    const list = scroller?.querySelector(".virt-list");
    if (list) listOffset = list.getBoundingClientRect().top - scroller.getBoundingClientRect().top + scroller.scrollTop;
  }
  const rowTop = i => listOffset + layout.offsets[i] + gapAt(i);
  const rowBottom = i => listOffset + layout.offsets[i + 1];
  // The part of the log not under the dock.
  const seenBottom = () => scrollTop + viewportHeight - dockSpace;
  const startSeen = i => rowTop(i) >= scrollTop - 1 && rowTop(i) + 18 <= seenBottom();

  // Scroll so row i's first line sits just under the header, where the log's top fade ends so
  // it reads whole: eased 240 ms (cut under reduced motion), then held there while the rows
  // around it are measured.
  const UNDER = 32;
  let easing = 0;
  function bringToTop(i) {
    if (!scroller || i < 0 || i >= rows.length) return;
    cancelAnimationFrame(easing);
    letGo();
    pinned = false;
    const key = rows[i].k;
    const to = () => Math.max(0, Math.min(scroller.scrollHeight - scroller.clientHeight, rowTop(i) - UNDER));
    const settle = () => {
      anchor = { key, offset: UNDER };
      holdAnchor();
    };
    if (reduced()) {
      setTop(to());
      tick().then(settle);
      return;
    }
    const from = scroller.scrollTop, t0 = performance.now();
    const frame = t => {
      const k = Math.min(1, (t - t0) / 240);
      setTop(from + (to() - from) * easeOut(k));
      if (k < 1) easing = requestAnimationFrame(frame);
      else tick().then(settle);
    };
    easing = requestAnimationFrame(frame);
  }

  // The dock's chip: to where the new message starts.
  export function openChip() {
    if (chip) bringToTop(rows.findIndex(r => r.k === chip.key));
  }

  // Your last message: a band under the header while it is scrolled above the log's top edge.
  let youAt = $derived(lastYouIndex(rows));
  let youLine = $derived(youAt >= 0 ? firstLine(rows[youAt].text || (rows[youAt].images?.length ? "Images" : "")) : "");
  let band = $derived(!!youLine && youAt >= 0 && rowBottom(youAt) <= scrollTop + 1);

  // New message: when the agent finishes while the start of its new message is not on screen, or
  // messages arrive from elsewhere while scrolled up. It goes once that start is seen.
  let wasWorking = untrack(() => busy && !waiting);
  $effect(() => {
    const working = busy && !waiting;
    const done = wasWorking && !working;
    wasWorking = working;
    if (!done) return;
    untrack(() => tick().then(() => {
      measureList();
      const i = newMessageStart(rows);
      if (i >= 0 && !startSeen(i)) chip = { key: rows[i].k, count: 1 };
    }));
  });
  let lastKeySeen = "";
  let lastTabSeen = "";
  $effect(() => {
    const list = rows;
    untrack(() => {
      const last = list[list.length - 1]?.k || "";
      if (tabId !== lastTabSeen) {
        lastTabSeen = tabId;
        chip = null;
      } else {
        // A newer message of yours makes a chip about an older answer moot.
        const you = lastYouIndex(list);
        if (chip && you >= 0 && list.findIndex(r => r.k === chip.key) < you) chip = null;
      }
      if (tabId === lastTabSeen && !pinned) {
        const sent = new Set(orb.getHistory());
        const fresh = arrivals(list, lastKeySeen, text => sent.has(text));
        if (fresh.length) chip = { key: chip?.key || list[fresh[0]].k, count: (chip?.count || 0) + fresh.length };
      }
      lastKeySeen = last;
    });
  });
  // Gone once its start is seen.
  $effect(() => {
    void scrollTop;
    void viewportHeight;
    if (!chip) return;
    const i = rows.findIndex(r => r.k === chip.key);
    if (i < 0 || startSeen(i)) chip = null;
  });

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
    class:above={scrollTop > 1}
    class:banded={band}
    class:below={under}
    class:pieces
    style:--composer="{composerSpace}px"
    style:--dock="{dockSpace}px"
    role="log"
    aria-live="off"
    aria-label="Messages"
    bind:this={scroller}
    onscroll={onScroll}
    onwheel={onWheel}
    onpointerdown={e => { if (e.target === scroller) letGo(); }}
    ontouchmove={onTouchMove}
    onkeydown={onKeyDown}
    oncopy={handleCopy}
    tabindex="-1"
  >
    <div class="chat-col">
      {#if earlier}
        <button class="earlier-btn" class:press={!loadingEarlier} class:loading={loadingEarlier} type="button"
          aria-disabled={loadingEarlier} aria-busy={loadingEarlier} onclick={loadEarlier}>
          {#if loadingEarlier}
            <span class="sig-loader" aria-hidden="true"><i></i><i></i><i></i><i></i></span>Loading earlier messages
          {:else}
            Earlier messages
          {/if}
        </button>
      {/if}

      {#if rows.length === 0}
        <div class="empty-state">
          {#if statusAlarm || status.startsWith("offline") || sync.includes("interrupted")}
            <p class="status-banner" class:alarm={statusAlarm} role="alert">{status || sync}</p>
            <button type="button" class="btn subtle" onclick={() => orb.send({ do: "tab.sync", tab: tabId })}>Refresh conversation</button>
          {:else if !loaded && !statusWorking}
            <span>loading…</span>
          {:else if statusWorking}
            <span>{status}</span>
          {:else if busy}
            <span class="empty-working">{status || "working…"}</span>
          {:else if asleep}
            <span>asleep, a message wakes it</span>
          {:else}
            <span>ready</span>
          {/if}
        </div>
      {:else}
        <div class="virt-list" style="padding-top:{visibleRange.padTop}px;padding-bottom:{visibleRange.padBottom}px;">
          {#each visibleRows as row, i (row.k)}
            {@const space = spaceAt(visibleRange.start + i)}
            {@const from = answerStart(rows, visibleRange.start + i, streaming)}
            {@const holdable = row.kind === "you" || (row.kind === "md" && !!row.block)}
            <!-- svelte-ignore a11y_no_static_element_interactions -->
            <div class="virt-row" class:answer-end={from >= 0} class:selectable={selectable === row.k} data-k={row.k} data-gap={space.gap} use:observeRow={row.k}
              oncontextmenu={e => onContext(e, visibleRange.start + i)}
              onpointerdown={e => holdStart(e, visibleRange.start + i)} onpointermove={holdMove} onpointerup={holdEnd} onpointercancel={holdEnd}>
              <TranscriptRow {row} {tabId} {expandedMap} onToggle={handleToggle} gap={space.gap} bubble={runs[visibleRange.start + i]} inner={space.inner} />
              {#if holdable}
                <button type="button" class="msg-more" class:you={row.kind === "you"} style:top="{space.gap + 2}px" aria-label="Message actions" title="Actions"
                  onclick={e => { const r = e.currentTarget.getBoundingClientRect(); openMenu(visibleRange.start + i, r.left, r.bottom + 4); }}>⋯</button>
              {/if}
              {#if from >= 0}
                <!-- The whole answer, as markdown; shown under the latest answer, on hover for the rest. -->
                <div class="answer-acts" class:latest={!busy && visibleRange.start + i === lastAnswer} data-no-copy>
                  <button type="button" class="act" onclick={() => copyAnswer(from, visibleRange.start + i)}>{copied === row.k ? "copied" : "copy answer"}</button>
                </div>
              {/if}
            </div>
          {/each}
        </div>
      {/if}

      <div class="tail-space" style:padding-bottom="{dockSpace + 12 + slack}px">
        {#if streaming}
          <span class="caret" aria-hidden="true"></span>
        {:else if showingTailWorking && (!hasLiveActivity || status === 'reconnecting')}
          <div class="working-line">{status || "working…"}</div>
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

  {#if menu}
    {#key menu}
      <MessageMenu x={menu.x} y={menu.y} items={menu.items} touch={menu.touch} onPick={pick} onClose={() => (menu = null)} />
    {/key}
  {/if}
  {#if copiedFlag}
    <span class="copied-flag" style:left="{copiedFlag.x}px" style:top="{copiedFlag.y}px" transition:bandT>copied</span>
  {/if}

  {#if band}
    <button class="you-band" type="button" transition:bandT onclick={() => bringToTop(youAt)} title="Back to your last message">
      <span class="you-col"><span class="arr" aria-hidden="true">↑</span><span class="you-text">{youLine}</span></span>
    </button>
  {/if}

  {#if !chip && !pinned && behind && rows.length > 0}
    <button class="jump-live press" type="button" style:bottom="{dockSpace + 6}px" onclick={scrollToBottom} title="Jump to the end (End)">
      <span class="key">end</span>latest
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
    padding: 0 24px;
    /* The log fades under the header over 32 while more of it lies above, and runs down to the
       composer's top edge (docs/DESIGN.md, Conversation). While more lies below it fades into
       the panel from 24 above the dock's top edge to 16 below it and stays under the panel from
       there down, so no fragment of text peeks between the dock's rows; with nothing over the
       composer, its last 32 fade. --solid and --clear are measured up from the pane's bottom. */
    --edge: calc(var(--composer, 0px) + var(--dock-pad, 0px));
    --fs: 0px;
    --ft: 0px;
    --solid: var(--edge);
    --clear: var(--edge);
    -webkit-mask-image: linear-gradient(180deg, transparent 0, transparent var(--fs), #000 var(--ft), #000 calc(100% - var(--solid)), transparent calc(100% - var(--clear)));
    mask-image: linear-gradient(180deg, transparent 0, transparent var(--fs), #000 var(--ft), #000 calc(100% - var(--solid)), transparent calc(100% - var(--clear)));
  }
  .transcript.above { --ft: 32px; }
  /* Under your last message's band the log fades in over 12 from its edge. */
  .transcript.banded { --fs: 28px; --ft: 40px; }
  .transcript.below { --solid: calc(var(--edge) + 32px); }
  .transcript.below.pieces { --solid: calc(var(--dock) + 24px); --clear: calc(var(--dock) - 16px); }
  .transcript:focus-visible { outline: 0; }
  .chat-col {
    width: 100%;
    max-width: var(--col);
    margin: 0 auto;
    padding-top: 28px;
  }
  .earlier-btn {
    display: inline-flex;
    margin: 0 0 14px;
    padding: 0 12px;
    height: 30px;
    align-items: center;
    border: 0;
    border-radius: var(--r-row);
    background: var(--raised);
    color: var(--meta);
    font-size: var(--caption);
    cursor: pointer;
  }
  .earlier-btn:hover:not(.loading) { color: var(--fg); background: var(--recessed); }
  .earlier-btn { gap: 8px; }
  .earlier-btn.loading { cursor: default; }
  .empty-state {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 12px;
    padding: 64px 0;
    font-size: var(--secondary);
    color: var(--faint);
  }
  .virt-row {
    position: relative;
    contain: layout style;
  }
  /* The quiet `⋯` beside a message, in the gutter, on hover. */
  .msg-more {
    position: absolute;
    right: -24px;
    width: 20px;
    height: 20px;
    padding: 0;
    border: 0;
    border-radius: var(--r-row);
    background: transparent;
    color: var(--faint);
    font-size: 15px;
    line-height: 1;
    cursor: pointer;
    opacity: 0;
    transition: opacity var(--t-fast) var(--ease-out);
  }
  .msg-more:hover { color: var(--fg); background: var(--float-hover); }
  @media (hover: hover) {
    .virt-row:hover .msg-more, .msg-more:focus-visible { opacity: 1; }
  }
  @media (hover: none) {
    .msg-more { display: none; }
    /* On touch a long press opens the menu instead of selecting a word; Select text lifts that. */
    .virt-row:not(.selectable) { -webkit-user-select: none; user-select: none; -webkit-touch-callout: none; }
  }
  .copied-flag {
    position: fixed;
    z-index: 41;
    padding: 3px 8px;
    border-radius: var(--round);
    background: var(--float);
    box-shadow: var(--lift-pill);
    color: var(--fg);
    font: 400 12px var(--font-human);
    pointer-events: none;
  }
  /* What the tail shows (the caret, a status) sits 8 under the last row; an empty tail adds
     nothing, so at rest the last line clears the dock by its 12. */
  .tail-space > :first-child { margin-top: 8px; }
  .caret {
    display: block;
    width: 8px;
    height: 17px;
    background: var(--amber);
    animation: led-step 0.9s steps(1) infinite;
  }
  .empty-working { color: var(--amber); }
  .working-line {
    padding-top: 6px;
    font-size: var(--caption);
    color: var(--amber);
  }
  .status-line {
    font-size: var(--caption);
    color: var(--meta);
    padding-top: 6px;
    white-space: pre-wrap;
  }
  .status-line.alarm { color: var(--rupture-ink); }
  .status-banner {
    max-width: 540px;
    padding: 10px 14px;
    border-radius: var(--r-row);
    background: var(--raised);
    color: var(--rupture-ink);
    font-size: var(--secondary);
    line-height: 1.5;
    text-align: left;
    white-space: pre-wrap;
  }
  /* The jump to latest key: at the column's right edge, the chip's height. */
  .jump-live {
    position: absolute;
    right: max(24px, calc((100% - var(--col)) / 2));
    bottom: 10px;
    display: inline-flex;
    align-items: center;
    gap: 8px;
    height: 30px;
    padding: 0 12px 0 7px;
    border: 0;
    border-radius: var(--round);
    background: var(--float);
    box-shadow: var(--lift);
    color: var(--fg);
    font-size: var(--caption);
    cursor: pointer;
    z-index: 2;
    animation: menu-in 160ms var(--ease-out);
  }
  .jump-live .key { background: var(--float-hover); }
  .answer-acts { display: flex; gap: 12px; padding: 4px 0 0 2px; }
  .act {
    padding: 2px 0;
    border: 0;
    background: none;
    color: var(--faint);
    font: 400 12px var(--font-human);
    cursor: pointer;
  }
  .act:hover { color: var(--fg); }
  /* The whole answer's copy shows under the latest answer only, on hover for the rest; a touch
     screen has no hover, so there the rest stay hidden (the held message's menu copies them). */
  .answer-acts:not(.latest) { opacity: 0; transition: opacity var(--t-fast) var(--ease-out); }
  .answer-acts:not(.latest):focus-within { opacity: 1; }
  @media (hover: hover) {
    .virt-row:hover .answer-acts { opacity: 1; }
  }
  /* Your last message: 28 tall under the header, the column's width, on the pill's fill, opaque
     (at 92% the text scrolling under it showed through its words), with a hairline under it. */
  .you-band {
    position: absolute;
    top: 0;
    left: 0;
    right: 0;
    z-index: 2;
    width: min(var(--col), calc(100% - 48px));
    height: 28px;
    margin: 0 auto;
    padding: 0 12px;
    border: 0;
    border-bottom: 1px solid var(--track);
    border-radius: 0 0 var(--r-row) var(--r-row);
    background: var(--float);
    color: var(--meta);
    font: 400 12.5px var(--font-human);
    text-align: left;
    cursor: pointer;
  }
  .you-col { display: flex; align-items: center; gap: 8px; min-width: 0; }
  .you-band .arr { flex-shrink: 0; color: var(--faint); }
  .you-text { min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .you-band:hover .you-text { color: var(--fg); }
  @media (max-width: 799px) {
    .transcript { padding: 0 16px; }
    .you-band { width: calc(100% - 32px); }
    .chat-col { padding-top: 16px; }
  }
</style>
