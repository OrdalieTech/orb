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
  import WorkLine from "./WorkLine.svelte";
  import Stamp from "./Stamp.svelte";
  import MessageMenu from "./MessageMenu.svelte";
  import { actionEffect, messageActions, messageTarget } from "../lib/actions.js";
  import { bubbleRuns, bubbleSpace } from "../lib/bubbles.js";
  import { arrivals, firstLine, lastYouIndex, newMessageStart } from "../lib/log.js";
  import { isWorking, liveRowKey, liveState, logRows, queuedRows } from "../lib/live.js";
  import { easeOut, reduced } from "../lib/motion.js";

  // dockSpace: the floating dock's height, the log scrolls under it.
  let { tab, rows: served = [], dockSpace = 0 } = $props();

  let tabId = $derived(tab.id);
  let earlier = $derived(!!tab.earlier);
  let status = $derived(tab.status || "");
  let sync = $derived(tab.sync || "");
  let working = $derived(isWorking(tab));
  let rows = $derived(logRows(served, tab));

  // The live work line: the last group of steps, or a line of its own under the log. Only the row
  // it is on is given its state, so a run redraws nothing else.
  let held = "";
  let liveKey = $derived.by(() => (held = liveRowKey(rows, tab, held)));
  let live = $derived(working ? liveState(tab, rows, liveKey ? rows[rows.length - 1].actions : []) : null);
  let question = $derived(tab.ask && orb.isAskDeferred(tab) ? tab.ask : null);
  let queued = $derived(queuedRows(tab.queued));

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

  // The first row whose start is on screen, else the one that fills it.
  function rowOnScreen() {
    const { top, bottom } = scroller.getBoundingClientRect();
    let filling = null;
    for (const el of scroller.querySelectorAll(".virt-row")) {
      const box = el.getBoundingClientRect();
      if (box.bottom <= top + 1 || box.top >= bottom) continue;
      const row = { key: el.dataset.k, offset: contentTop(el) - top };
      if (row.offset >= 0) return row;
      filling ??= row;
    }
    return filling;
  }

  // A group of steps folds when prose follows it: scrolled up, what is being read stays put.
  let wasLive = "";
  $effect.pre(() => {
    const key = liveKey;
    untrack(() => {
      if (wasLive && key !== wasLive && !pinned && !anchor && scroller) anchor = rowOnScreen();
      wasLive = key;
    });
  });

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
    cancelAnimationFrame(easing);
    anchor = null;
  }

  function loadEarlier() {
    if (loadingEarlier || !scroller) return;
    anchor = rowOnScreen();
    pinned = false;
    loadingEarlier = true;
    clearTimeout(earlierTimer);
    earlierTimer = setTimeout(() => (loadingEarlier = false), 10_000);
    orb.send({ do: "earlier", tab: tabId });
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
      // Pinned, the end stays in view in the same frame the live list grows or folds.
      if (pinned && scroller) setTop(scroller.scrollHeight);
      pendingHeightChanges = true;
      scheduleMeasureFlush();
    });

    // The first rows are drawn before the observer exists.
    for (const el of observedEls.keys()) rowObserver.observe(el);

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

  // What is under the rows grows and shrinks (the live line, queued messages, the dock's height):
  // stay on the end when pinned.
  let tailH = $state(0);
  $effect(() => {
    void tailH;
    if (!scroller) return;
    if (untrack(() => pinned)) setTop(scroller.scrollHeight);
    measureBehind();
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
    fresh = "";
    slack = 0;
    pinned = true;
    if (scroller) {
      scroller.scrollTop = scroller.scrollHeight;
      scrollTop = scroller.scrollTop;
    }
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

  // The band and the jump key fade in and out in 120 ms.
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

  // Scroll to where `to` says, eased 240 ms (cut under reduced motion), then `settle`.
  let easing = 0;
  function glide(to, settle) {
    letGo();
    pinned = false;
    if (reduced()) {
      setTop(to());
      tick().then(settle);
      return;
    }
    const from = scroller.scrollTop, t0 = performance.now();
    const frame = t => {
      const k = Math.max(0, Math.min(1, (t - t0) / 240));
      setTop(from + (to() - from) * easeOut(k));
      if (k < 1) easing = requestAnimationFrame(frame);
      else tick().then(settle);
    };
    easing = requestAnimationFrame(frame);
  }
  const lastTop = () => scroller.scrollHeight - scroller.clientHeight;

  // Row i's first line just under the header, clear of the band and the fade, then held there
  // while the rows around it are measured.
  const UNDER_HEADER = 44;
  function bringToTop(i) {
    if (!scroller || i < 0 || i >= rows.length) return;
    const key = rows[i].k;
    glide(() => Math.max(0, Math.min(lastTop(), rowTop(i) - UNDER_HEADER)), () => {
      anchor = { key, offset: UNDER_HEADER };
      holdAnchor();
    });
  }

  // To the start of what is new, or to the end when nothing is.
  function jump() {
    const i = fresh ? rows.findIndex(r => r.k === fresh) : -1;
    if (i >= 0) bringToTop(i);
    else glide(lastTop, scrollToBottom);
  }

  // Your last message: a band under the header while it is scrolled above the log's top edge.
  let youAt = $derived(lastYouIndex(rows));
  let youLine = $derived(youAt >= 0 ? firstLine(rows[youAt].text || (rows[youAt].images?.length ? "Images" : "")) : "");
  let band = $derived(!!youLine && youAt >= 0 && rowBottom(youAt) <= scrollTop + 1);

  // What arrived below while scrolled up (the key of its first row): the agent's new message once
  // it finishes, or messages from elsewhere. It goes once that start is seen.
  let fresh = $state("");
  let wasWorking = untrack(() => !!tab.busy && !tab.waiting);
  $effect(() => {
    const running = !!tab.busy && !tab.waiting;
    // The live line at the log's end has one key for every run: each opens anew.
    if (running !== wasWorking) for (const k of ["live", "live:more", "live:all"]) untrack(() => expandedMap.delete(k));
    const done = wasWorking && !running;
    wasWorking = running;
    if (!done) return;
    untrack(() => tick().then(() => {
      measureList();
      const i = newMessageStart(rows);
      if (!pinned && i >= 0 && !startSeen(i)) fresh = rows[i].k;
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
        fresh = "";
      } else {
        // A newer message of yours makes an older answer old news.
        const you = lastYouIndex(list);
        if (fresh && you >= 0 && list.findIndex(r => r.k === fresh) < you) fresh = "";
      }
      if (tabId === lastTabSeen && !pinned) {
        const sent = new Set(orb.getHistory());
        const came = arrivals(list, lastKeySeen, text => sent.has(text));
        if (came.length) fresh ||= list[came[0]].k;
      }
      lastKeySeen = last;
    });
  });
  // Gone once its start is seen.
  $effect(() => {
    void scrollTop;
    void viewportHeight;
    if (!fresh) return;
    const i = rows.findIndex(r => r.k === fresh);
    if (i < 0 || startSeen(i)) fresh = "";
  });

  let statusWorking = $derived(
    status === "sending…" ||
      status === "opening the thread…" ||
      status === "reconnecting" ||
      (working && !!status && !status.startsWith("error") && !status.startsWith("failed") && !status.startsWith("refused")),
  );
  let statusAlarm = $derived(
    !!status && !statusWorking && !status.startsWith("asleep") && !status.startsWith("offline"),
  );
  // The live line says what a run does; the status speaks for the rest.
  let statusSaid = $derived(!!status && (!working || !statusWorking || status === "reconnecting"));
</script>

<div class="transcript-shell">
  <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
  <div
    class="transcript scroll"
    class:scrolled={scrollTop > 0}
    class:below={under}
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

      {#if rows.length === 0 && (!working || statusAlarm)}
        <div class="empty-state">
          {#if statusAlarm || status.startsWith("offline") || sync.includes("interrupted")}
            <p class="status-banner" class:alarm={statusAlarm} role="alert">{status || sync}</p>
            <button type="button" class="btn subtle" onclick={() => orb.send({ do: "tab.sync", tab: tabId })}>Refresh conversation</button>
          {:else if !tab.loaded && !statusWorking}
            <span>loading…</span>
          {:else if statusWorking}
            <span>{status}</span>
          {:else if tab.asleep}
            <span>asleep, a message wakes it</span>
          {:else}
            <span>ready</span>
          {/if}
        </div>
      {:else}
        <div class="virt-list" style="padding-top:{visibleRange.padTop}px;padding-bottom:{visibleRange.padBottom}px;">
          {#each visibleRows as row, i (row.k)}
            {@const space = spaceAt(visibleRange.start + i)}
            {@const holdable = row.kind === "you" || (row.kind === "md" && !!row.block)}
            <!-- svelte-ignore a11y_no_static_element_interactions -->
            <div class="virt-row" class:selectable={selectable === row.k} data-k={row.k} data-gap={space.gap} use:observeRow={row.k}
              oncontextmenu={e => onContext(e, visibleRange.start + i)}
              onpointerdown={e => holdStart(e, visibleRange.start + i)} onpointermove={holdMove} onpointerup={holdEnd} onpointercancel={holdEnd}>
              <TranscriptRow {row} {tabId} {expandedMap} onToggle={handleToggle} gap={space.gap} bubble={runs[visibleRange.start + i]} inner={space.inner} live={row.k === liveKey ? live : null} />
              {#if holdable}
                <button type="button" class="msg-more" class:you={row.kind === "you"} style:top="{space.gap + 2}px" aria-label="Message actions" title="Actions"
                  onclick={e => { const r = e.currentTarget.getBoundingClientRect(); openMenu(visibleRange.start + i, r.left, r.bottom + 4); }}>⋯</button>
              {/if}
            </div>
          {/each}
        </div>
      {/if}

      <div class="tail-space" bind:offsetHeight={tailH} style:padding-bottom="{dockSpace + 14 + slack}px">
        {#if question}
          <button type="button" class="question press" onclick={() => orb.openAsk(tabId)}>
            <Stamp state="asking" /><span>{question.title || question.message || "A question waits"}</span>
          </button>
        {:else if live && !liveKey}
          <div class="live-line"><WorkLine row={{ k: "live" }} {live} {tabId} {expandedMap} onToggle={handleToggle} /></div>
        {/if}
        <!-- Each leaves as its message lands in the log, so nothing shows twice. -->
        {#each queued as q (q.k)}
          <div class="queued">
            <TranscriptRow row={q} {tabId} {expandedMap} onToggle={handleToggle} gap={0} />
            <small>{q.steer ? "steering" : "queued"}</small>
          </div>
        {/each}
        {#if sync && rows.length > 0}
          <p class="status-line">{sync}</p>
        {/if}
        {#if statusSaid && rows.length > 0}
          <p class="status-line" class:alarm={statusAlarm} class:amber={statusWorking}>{status}</p>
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

  {#if !pinned && behind && rows.length > 0}
    <button class="jump press" type="button" style:bottom="{dockSpace + 16}px" transition:bandT onclick={jump}
      aria-label={fresh ? "Jump to what is new" : "Jump to the end"} title={fresh ? "Jump to what is new" : "Jump to the end (End)"}>
      <span aria-hidden="true">↓</span>{#if fresh}<i class="dot"></i>{/if}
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
    /* It fades under the header and into the dock's top edge, each only while more lies that way,
       and stops there: no text shows beside or below the composer. */
    --ft: 0px;
    --fb: 0px;
    --fades: linear-gradient(180deg, transparent 0, #000 var(--ft), #000 calc(100% - var(--dock) - var(--fb)), transparent calc(100% - var(--dock)));
    -webkit-mask-image: var(--fades);
    mask-image: var(--fades);
  }
  .transcript.scrolled { --ft: 48px; }
  .transcript.below { --fb: 32px; }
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
    box-shadow: var(--lift);
    color: var(--fg);
    font: 400 12px var(--font-human);
    pointer-events: none;
  }
  .live-line, .question { margin-top: 18px; }
  .question {
    display: flex;
    align-items: center;
    gap: 9px;
    max-width: 100%;
    padding: 2px 0;
    border: 0;
    background: none;
    color: var(--rupture-ink);
    font: 400 13px/1.6 var(--font-human);
    text-align: left;
    cursor: pointer;
  }
  .queued { margin-top: 14px; text-align: right; }
  .queued > :global(.rec) { opacity: 0.6; text-align: left; }
  .queued small { font: 400 12px var(--font-mono); color: var(--faint); }
  .status-line {
    font-size: var(--caption);
    color: var(--meta);
    padding-top: 6px;
    white-space: pre-wrap;
  }
  .status-line.amber { color: var(--amber); }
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
  .jump {
    position: absolute;
    right: 16px;
    z-index: 2;
    display: grid;
    place-items: center;
    width: 36px;
    height: 36px;
    padding: 0;
    border: 0;
    border-radius: var(--round);
    background: var(--float);
    box-shadow: var(--float-ring), var(--lift);
    color: var(--fg);
    font: 400 15px/1 var(--font-mono);
    cursor: pointer;
  }
  .jump .dot { position: absolute; top: 2px; right: 2px; width: 8px; height: 8px; border-radius: var(--round); background: var(--active); }
  /* Your last message: 28 tall under the header, the column's width, on the composer's fill. */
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
    border-radius: var(--r-row);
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
