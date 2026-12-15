<script>
  import { onDestroy, onMount } from "svelte";
  import { orb } from "./lib/store.svelte.js";
  import {
    createBottomPullController,
    createMobilePagerController,
    createPinchOverviewController,
    extractTransferFiles,
    isExternalFileTransfer,
    stepGallery,
  } from "./lib/utils.js";
  import PairScreen from "./components/PairScreen.svelte";
  import TopBar from "./components/TopBar.svelte";
  import Sidebar from "./components/Sidebar.svelte";
  import Overview from "./components/Overview.svelte";
  import MitosisMap from "./components/MitosisMap.svelte";
  import TileTree from "./components/TileTree.svelte";
  import WorkspaceCarousel from "./components/WorkspaceCarousel.svelte";
  import TerminalDrawer from "./components/TerminalDrawer.svelte";
  import Settings from "./components/Settings.svelte";
  import Interrupt from "./components/Interrupt.svelte";
  import ModelDeck from "./components/ModelDeck.svelte";
  import FolderExplorer from "./components/FolderExplorer.svelte";
  import CommandPalette from "./components/CommandPalette.svelte";
  import { launcherShortcut } from "./lib/launcher.js";
  import SpreadModal from "./components/SpreadModal.svelte";

  onMount(() => {
    orb.init();
  });

  let displayTree = $derived(orb.displayTree);
  let termTab = $derived(orb.terminalTab ? orb.getTab(orb.terminalTab) : null);

  // Only visible panes can interrupt the current workspace.
  let askingTab = $derived.by(() => {
    if (orb.screen !== "app") return null;
    const visible = orb.visibleTabs;
    const focused = visible.includes(orb.shown) && orb.getTab(orb.shown);
    if (focused?.ask) return focused;
    for (const id of visible) {
      const t = orb.getTab(id);
      if (t?.ask) return t;
    }
    return null;
  });

  function isEditable(target) {
    if (!target) return false;
    const tag = target.tagName;
    return tag === "INPUT" || tag === "TEXTAREA" || target.isContentEditable;
  }

  function hasTextSelection(target) {
    if (target && (target.tagName === "INPUT" || target.tagName === "TEXTAREA")) {
      return target.selectionStart !== target.selectionEnd;
    }
    const sel = window.getSelection?.();
    return !!sel && !sel.isCollapsed;
  }

  function altMatches(e, letter, code) {
    return e.key.toLowerCase() === letter || e.code === code;
  }

  function isInTerminal(target) {
    return !!target?.closest?.(".term-drawer");
  }

  function focusActivePromptInput() {
    const el =
      document.querySelector(".tile-leaf.focused textarea.prompt-input") ||
      document.querySelector("textarea.prompt-input");
    if (el) {
      el.focus({ preventScroll: true });
      return true;
    }
    return false;
  }

  function closeTopOverlay() {
    if (orb.viewerImage) { orb.viewerImage = null; return true; }
    if (orb.pickerState) { orb.pickerState.resolve(null); return true; }
    if (orb.shortcutsOpen) { orb.shortcutsOpen = false; return true; }
    if (orb.spreadModalOpen) { orb.spreadModalOpen = false; return true; }
    if (orb.launcherMode) { orb.launcherMode = ""; return true; }
    if (orb.modelDeckOpen) { orb.modelDeckOpen = false; return true; }
    if (orb.explorerPeer) { orb.explorerPeer = ""; return true; }
    if (orb.terminalTab) { orb.terminalTab = ""; return true; }
    return false;
  }

  function onGlobalKeyDown(e) {
    if (askingTab || e.isComposing) return; // The modal dialog owns Escape and all answer shortcuts.
    const key = (e.key || "").toLowerCase();
    const code = e.code;
    const alt = e.altKey && !e.ctrlKey && !e.metaKey;
    const mod = (e.ctrlKey || e.metaKey) && !e.altKey;
    const ctrlOnly = e.ctrlKey && !e.metaKey && !e.altKey;
    const inApp = orb.screen === "app";
    const inAppOrSettings = inApp || orb.screen === "settings";

    if (orb.viewerImage && e.key !== "Escape") {
      if (!mod && !e.altKey && !e.shiftKey && (e.key === "ArrowLeft" || e.key === "ArrowRight")) {
        e.preventDefault();
        e.stopPropagation();
        orb.viewerImage = stepGallery(orb.viewerImage, e.key === "ArrowLeft" ? -1 : 1);
      }
      return;
    }

    // Keep Ctrl chords in xterm and Ctrl+P in a list that owns navigation.
    if (inAppOrSettings && !orb.pickerState && !orb.viewerImage && (!isInTerminal(e.target) || e.metaKey)) {
      const mode = launcherShortcut(e, orb.launcherMode || orb.modelDeckOpen);
      if (mode) {
        e.preventDefault();
        e.stopPropagation();
        if (!e.repeat) orb.launcherMode = orb.launcherMode === mode ? "" : mode;
        return;
      }
    }
    if (isInTerminal(e.target)) {
      if ((ctrlOnly && key === "j") || (alt && altMatches(e, "j", "KeyJ"))) {
        e.preventDefault();
        orb.terminalTab = "";
      }
      return;
    }

    // Deterministic capture-phase Escape stack: ALWAYS closes the topmost overlay regardless of focus.
    if (e.key === "Escape") {
      if (closeTopOverlay()) {
        e.preventDefault();
        e.stopPropagation();
        return;
      }
      if (orb.screen === "settings") {
        e.preventDefault();
        orb.screen = "app";
        orb.bumpFocus();
        return;
      }
      if (orb.mitosisMap) {
        e.preventDefault();
        orb.toggleMitosisMap();
        return;
      }
      if (orb.overview) {
        e.preventDefault();
        orb.toggleOverview();
        return;
      }
      if (orb.inlinePaletteOpen) {
        // Let PromptBox dismiss its inline /command or @file palette first.
        return;
      }
      const active = orb.getTab(orb.activeTabId());
      if (active?.busy) {
        // TUI parity (app.interrupt): Esc stops the active turn.
        e.preventDefault();
        orb.send({ do: "abort", tab: active.id });
        return;
      }
      if (orb.shown) {
        e.preventDefault();
        orb.focus("");
      }
      return;
    }

    // Primary TUI palette & model toggles work even from Settings or another non-blocking modal
    // (layout-independent e.key match so AZERTY Ctrl+M / Ctrl+P work reliably).
    if (!askingTab && !orb.pickerState && !orb.viewerImage && inAppOrSettings) {
      if ((ctrlOnly && key === "m") || (alt && !e.shiftKey && altMatches(e, "m", "KeyM"))) {
        e.preventDefault();
        if (orb.screen === "settings") orb.screen = "app";
        orb.launcherMode = "";
        orb.shortcutsOpen = false;
        orb.spreadModalOpen = false;
        orb.explorerPeer = "";
        if (orb.modelDeckOpen) {
          orb.modelDeckOpen = false;
          orb.bumpFocus();
        } else {
          orb.openModelDeck();
        }
        return;
      }
      if (!orb.launcherMode && mod && (key === "l" || code === "KeyL")) {
        const sel = window.getSelection?.()?.toString().trim() || "";
        e.preventDefault();
        if (sel) {
          orb.quoteIntoPrompt(sel);
        } else {
          orb.bumpFocus();
        }
        return;
      }
      if (!orb.launcherMode && (mod || alt) && !e.shiftKey && (e.key === "\\" || code === "Backslash")) {
        e.preventDefault();
        orb.toggleCarousel();
        return;
      }
      if (mod && (key === "/" || code === "Slash")) {
        e.preventDefault();
        if (orb.launcherMode || orb.modelDeckOpen || orb.explorerPeer || orb.spreadModalOpen) closeTopOverlay();
        orb.shortcutsOpen = !orb.shortcutsOpen;
        return;
      }
      if (mod && (key === "," || code === "Comma")) {
        e.preventDefault();
        closeTopOverlay();
        if (orb.screen === "settings") {
          orb.screen = "app";
          orb.bumpFocus();
        } else {
          orb.openSettings("general", orb.defaultPeer());
        }
        return;
      }
    }

    // Let active modal / interrupt handle its own navigation keys (↑/↓/Enter/etc.)
    if (askingTab || orb.pickerState || orb.viewerImage || orb.explorerPeer || orb.modelDeckOpen || orb.launcherMode || orb.shortcutsOpen || orb.spreadModalOpen) {
      return;
    }

    if (!inApp) return;

    const tabs = orb.state.tabs || [];
    const active = orb.getTab(orb.activeTabId());

    // ? opens Keyboard Shortcuts when not typing in an input
    if (e.key === "?" && !e.ctrlKey && !e.metaKey && !e.altKey && !isEditable(e.target)) {
      e.preventDefault();
      orb.shortcutsOpen = true;
      return;
    }

    // Type-to-focus: starting to type any printable character anywhere in the app
    // focuses the active tile's prompt box and lets the character land in it naturally.
    // Shift+Arrow and other non-printable / modified keys pass through untouched.
    if (
      !orb.overview &&
      !orb.mitosisMap &&
      !isEditable(e.target) &&
      !e.ctrlKey && !e.metaKey && !e.altKey &&
      e.key && e.key.length === 1 && e.key !== " "
    ) {
      focusActivePromptInput();
      return;
    }

    // Shift+Left / Shift+Right (or Shift+Up / Shift+Down in sidebar mode): switch tabs
    if (
      e.shiftKey && !e.ctrlKey && !e.metaKey && !e.altKey &&
      !isEditable(e.target) && !hasTextSelection(e.target)
    ) {
      if (e.key === "ArrowLeft" || e.key === "ArrowRight") {
        e.preventDefault();
        orb.stepTab(e.key === "ArrowRight" ? 1 : -1);
        return;
      }
      if (orb.navMode === "sidebar" && (e.key === "ArrowUp" || e.key === "ArrowDown")) {
        e.preventDefault();
        orb.stepWorkspace(e.key === "ArrowDown" ? 1 : -1);
        return;
      }
    }

    // Cmd/Ctrl+Shift+Up / Down: switch sidebar workspaces from anywhere (even while typing)
    if (mod && e.shiftKey && orb.navMode === "sidebar" && (e.key === "ArrowUp" || e.key === "ArrowDown")) {
      e.preventDefault();
      orb.stepWorkspace(e.key === "ArrowDown" ? 1 : -1);
      return;
    }

    // Shift+Tab: cycle reasoning / thinking level (TUI app.thinking.cycle)
    if (e.key === "Tab" && e.shiftKey && !e.ctrlKey && !e.metaKey && !e.altKey) {
      e.preventDefault();
      orb.cycleReasoning();
      return;
    }

    // Ctrl+Tab / Ctrl+Shift+Tab: step conversations
    if (e.key === "Tab" && e.ctrlKey && !e.metaKey && !e.altKey) {
      e.preventDefault();
      orb.stepTab(e.shiftKey ? -1 : 1);
      return;
    }

    // Desktop-aligned Cmd/Ctrl split & tile shortcuts
    if (mod) {
      if (!e.shiftKey && (key === "b" || code === "KeyB")) {
        e.preventDefault();
        orb.toggleSidebar();
        return;
      }
      if (key === "d" || code === "KeyD") {
        e.preventDefault();
        orb.splitActiveTile(e.shiftKey ? "bottom" : "right");
        return;
      }
      if (e.shiftKey && e.key === "Enter" && orb.isSplit) {
        e.preventDefault();
        // The prompt box reads Ctrl/⌘+Enter as send (or stop, when empty on a running turn).
        e.stopPropagation();
        orb.toggleZoomTile();
        return;
      }
      if ((key === "[" || code === "BracketLeft") || (key === "]" || code === "BracketRight")) {
        const dir = (key === "]" || code === "BracketRight") ? 1 : -1;
        if (e.shiftKey) {
          e.preventDefault();
          orb.stepTab(dir);
          return;
        }
        if (orb.isSplit) {
          e.preventDefault();
          orb.cycleTile(dir);
          return;
        }
      }
      if (e.shiftKey && (key === "=" || code === "Equal") && orb.isSplit) {
        e.preventDefault();
        orb.equalizeTiles();
        return;
      }
    }

    // TUI-aligned Ctrl+<key> bindings (layout-independent via e.key)
    if (ctrlOnly) {
      if (key === "o") {
        e.preventDefault();
        orb.toggleToolsExpanded();
        return;
      }
      if (key === "n") {
        e.preventDefault();
        orb.focus("");
        return;
      }
      if (key === "r" && active) {
        e.preventDefault();
        orb.renamePrompt(active.title, name => orb.send({ do: "rename", tab: active.id, name }));
        return;
      }
      if (key === "x" && active && !hasTextSelection(e.target)) {
        e.preventDefault();
        orb.submitMessage(active.id, "/copy").catch(() => {});
        return;
      }
      if (key === "g") {
        e.preventDefault();
        orb.toggleOverview();
        return;
      }
      if (key === "j" && active?.remote) {
        e.preventDefault();
        orb.terminalTab = orb.terminalTab === active.id ? "" : active.id;
        return;
      }
    }

    // Alt+<key> aliases (safe fallback for browser-reserved Ctrl keys on Linux/Windows)
    if (alt) {
      if (altMatches(e, "h", "KeyH") || code === "Digit0" || altMatches(e, "n", "KeyN")) {
        e.preventDefault();
        orb.focus("");
        return;
      }
      if (altMatches(e, "g", "KeyG")) {
        e.preventDefault();
        orb.toggleOverview();
        return;
      }
      if (altMatches(e, "d", "KeyD")) {
        e.preventDefault();
        orb.splitActiveTile(e.shiftKey ? "bottom" : "right");
        return;
      }
      if (altMatches(e, "w", "KeyW")) {
        e.preventDefault();
        if (e.shiftKey && orb.isSplit) {
          orb.closeTile();
        } else if (active) {
          orb.closeTab(active);
        }
        return;
      }
      if (e.shiftKey && (key === "=" || code === "Equal") && orb.isSplit) {
        e.preventDefault();
        orb.equalizeTiles();
        return;
      }
      if (altMatches(e, "t", "KeyT") && e.shiftKey) {
        e.preventDefault();
        orb.reopenClosed();
        return;
      }
      if (altMatches(e, "m", "KeyM") && e.shiftKey) {
        e.preventDefault();
        orb.cycleReasoning();
        return;
      }
      if (altMatches(e, "l", "KeyL")) {
        const sel = window.getSelection?.()?.toString().trim() || "";
        e.preventDefault();
        if (sel) {
          orb.quoteIntoPrompt(sel);
        } else {
          orb.bumpFocus();
        }
        return;
      }
      if (altMatches(e, "r", "KeyR") && active) {
        e.preventDefault();
        orb.renamePrompt(active.title, name => orb.send({ do: "rename", tab: active.id, name }));
        return;
      }
      if (altMatches(e, "j", "KeyJ") && active?.remote) {
        e.preventDefault();
        orb.terminalTab = orb.terminalTab === active.id ? "" : active.id;
        return;
      }
      if ((key === "." || code === "Period") && active) {
        e.preventDefault();
        orb.send({ do: "abort", tab: active.id });
        return;
      }
      if (altMatches(e, "c", "KeyC") && e.shiftKey && active) {
        e.preventDefault();
        orb.submitMessage(active.id, "/copy").catch(() => {});
        return;
      }
      if (key === "]" || code === "BracketRight") {
        e.preventDefault();
        orb.stepTab(1);
        return;
      }
      if (key === "[" || code === "BracketLeft") {
        e.preventDefault();
        orb.stepTab(-1);
        return;
      }
      if (key === "/" || key === "?" || code === "Slash") {
        e.preventDefault();
        orb.shortcutsOpen = true;
        return;
      }
      const digit = /^Digit([1-9])$/.exec(code)?.[1] || (/^[1-9]$/.test(key) ? key : "");
      if (digit) {
        e.preventDefault();
        const target = digit === "9" ? tabs.at(-1) : tabs[Number(digit) - 1];
        if (target) orb.focus(target.id);
        return;
      }
    }
  }

  let dragDepth = 0;
  let fileDragging = $state(false);

  function onWindowDragEnter(e) {
    if (orb.screen !== "app" || !isExternalFileTransfer(e)) return;
    e.preventDefault();
    dragDepth++;
    fileDragging = true;
  }

  function onWindowDragOver(e) {
    if (!isExternalFileTransfer(e)) return;
    e.preventDefault();
    if (e.dataTransfer) e.dataTransfer.dropEffect = "copy";
    if (orb.screen === "app") fileDragging = true;
  }

  function onWindowDragLeave(e) {
    if (!isExternalFileTransfer(e)) return;
    dragDepth = Math.max(0, dragDepth - 1);
    if (dragDepth === 0) fileDragging = false;
  }

  function onWindowDrop(e) {
    if (!isExternalFileTransfer(e)) return;
    e.preventDefault();
    e.stopPropagation();
    dragDepth = 0;
    fileDragging = false;
    if (orb.screen !== "app") return;
    const files = extractTransferFiles(e.dataTransfer);
    if (!files.length) return;
    const deck = e.target?.closest?.(".prompt-deck");
    const targetKey = deck ? deck.getAttribute("data-prompt-key") : undefined;
    orb.dispatchDroppedFiles(files, targetKey);
  }

  let pullProgress = $state(0);
  let pullArmed = $state(false);
  let pullActive = $state(false);
  const bottomPull = createBottomPullController({ deadzone: 28, commit: 128 });

  // Mobile 1:1 horizontal touch swipe pager (< 1160px) across [Home, ...workspaces].
  let pagerDx = $state(0);
  let pagerActive = $state(false);
  const mobilePager = createMobilePagerController();

  // 2-finger pinch-to-overview (enter/exit Overview).
  let pinchActive = $state(false);
  let pinchScale = $state(1);
  let pinchRadius = $state(0);
  let pinchProgress = $state(0);
  const pinchOverview = createPinchOverviewController({
    detent: 0.42,
    autoCommit: 0.85,
    minScale: 0.78,
    maxRadius: 20,
  });

  function touchDistance(t1, t2) {
    const dx = t1.clientX - t2.clientX;
    const dy = t1.clientY - t2.clientY;
    return Math.hypot(dx, dy);
  }

  function isInsideHorizontalScroller(target) {
    let el = target instanceof Element ? target : null;
    while (el && !el.classList?.contains("workspace")) {
      const tag = el.tagName;
      if ((tag === "PRE" || tag === "CODE" || tag === "TABLE") && el.scrollWidth > el.clientWidth + 4) {
        return true;
      }
      const st = getComputedStyle(el);
      if ((st.overflowX === "auto" || st.overflowX === "scroll") && el.scrollWidth > el.clientWidth + 4) {
        return true;
      }
      el = el.parentElement;
    }
    return false;
  }

  function isScrolledToBottom(target) {
    const scroller = target?.closest?.(".transcript, .home, .file-body, .scroll");
    if (!scroller) return true;
    return scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight <= 2;
  }

  function canTouchGestures() {
    return (
      orb.screen === "app" &&
      !orb.mitosisMap &&
      !askingTab &&
      !orb.launcherMode &&
      !orb.modelDeckOpen &&
      !orb.shortcutsOpen &&
      !orb.spreadModalOpen &&
      !orb.explorerPeer &&
      !orb.terminalTab
    );
  }

  function resetTouchVisuals() {
    pullActive = false;
    pullProgress = 0;
    pullArmed = false;
    pagerActive = false;
    pagerDx = 0;
    pinchActive = false;
    pinchScale = 1;
    pinchRadius = 0;
    pinchProgress = 0;
  }

  function stepMobilePager(dir) {
    const workspaces = orb.workspaces || [];
    const curIdx = orb.isHome
      ? 0
      : Math.max(0, workspaces.findIndex(w => w.id === orb.activeWorkspaceId)) + 1;
    const nextIdx = Math.max(0, Math.min(workspaces.length, curIdx + dir));
    if (nextIdx === curIdx) return;
    try { navigator.vibrate?.(6); } catch {}
    if (nextIdx === 0) {
      orb.focus("");
    } else {
      const ws = workspaces[nextIdx - 1];
      if (ws) orb.focusWorkspacePane(ws.id);
    }
  }

  function onWorkspaceTouchStart(e) {
    const baseOk = canTouchGestures();
    const hasTabs = (orb.state.tabs?.length || 0) > 0;

    // 2-finger pinch-to-overview (enter or exit).
    if (e.touches.length === 2) {
      bottomPull.release();
      mobilePager.cancel();
      pullActive = false;
      pullProgress = 0;
      pullArmed = false;
      pagerActive = false;
      pagerDx = 0;
      if (baseOk && hasTabs) {
        pinchOverview.start({
          dist: touchDistance(e.touches[0], e.touches[1]),
          mode: orb.overview ? "exit" : "enter",
          enabled: true,
        });
      }
      return;
    }

    if (e.touches.length !== 1) {
      bottomPull.release();
      mobilePager.cancel();
      pinchOverview.cancel();
      resetTouchVisuals();
      return;
    }

    const t = e.touches[0];
    const editable = isEditable(e.target);
    const canGrid = baseOk && !orb.overview && hasTabs && !editable;
    bottomPull.start({
      x: t.clientX,
      y: t.clientY,
      atBottom: isScrolledToBottom(e.target),
      enabled: canGrid,
    });

    const isNarrow = window.innerWidth < 1160;
    const workspaces = orb.workspaces || [];
    const curIdx = orb.isHome
      ? 0
      : Math.max(0, workspaces.findIndex(w => w.id === orb.activeWorkspaceId)) + 1;
    const canPage =
      isNarrow &&
      baseOk &&
      !orb.overview &&
      workspaces.length > 0 &&
      !editable &&
      !isInsideHorizontalScroller(e.target);
    mobilePager.start({
      x: t.clientX,
      y: t.clientY,
      width: window.innerWidth || 390,
      canPrev: curIdx > 0,
      canNext: curIdx < workspaces.length,
      enabled: canPage,
      now: e.timeStamp || performance.now(),
    });
  }

  function onWorkspaceTouchMove(e) {
    if (e.touches.length === 2 && pinchOverview.isActive()) {
      const res = pinchOverview.move({ dist: touchDistance(e.touches[0], e.touches[1]) });
      if (res.crossedDetent) {
        try { navigator.vibrate?.(8); } catch {}
      }
      if (res.autoCommitted) {
        pinchActive = false;
        pinchScale = 1;
        pinchRadius = 0;
        pinchProgress = 0;
        if (e.cancelable) e.preventDefault();
        orb.overview = res.mode === "enter";
        return;
      }
      if (res.active && res.progress > 0.01) {
        pinchActive = true;
        pinchScale = res.scale;
        pinchRadius = res.radius;
        pinchProgress = res.progress;
        if (e.cancelable) e.preventDefault();
      }
      return;
    }

    if (e.touches.length !== 1 || pinchActive) return;
    const t = e.touches[0];

    // Coordinate horizontal swipe pager & vertical bottom-pull: whichever axis locks first owns the gesture.
    if (!pullActive) {
      const pRes = mobilePager.move({
        x: t.clientX,
        y: t.clientY,
        now: e.timeStamp || performance.now(),
      });
      if (pRes.locked) {
        bottomPull.release();
        pagerActive = true;
        pagerDx = pRes.dx;
        if (e.cancelable) e.preventDefault();
        return;
      }
    }

    if (!pagerActive) {
      const res = bottomPull.move({ x: t.clientX, y: t.clientY });
      if (res.active) {
        mobilePager.cancel();
        pullActive = true;
        pullProgress = res.progress;
        pullArmed = res.armed;
        if (res.progress > 0 && e.cancelable) e.preventDefault();
        if (res.crossedDetent) {
          try { navigator.vibrate?.(8); } catch {}
        }
      } else if (pullActive) {
        pullActive = false;
        pullProgress = 0;
        pullArmed = false;
      }
    }
  }

  function onWorkspaceTouchEnd(e) {
    if (pinchOverview.isActive() && (e?.touches?.length || 0) < 2) {
      const pRes = pinchOverview.end();
      pinchActive = false;
      pinchScale = 1;
      pinchRadius = 0;
      pinchProgress = 0;
      if (pRes.committed && (orb.state.tabs?.length || 0) > 0) {
        try { navigator.vibrate?.(10); } catch {}
        orb.overview = pRes.mode === "enter";
      }
    }

    if ((e?.touches?.length || 0) === 0) {
      const swipeRes = mobilePager.end();
      const pullCommit = bottomPull.release();
      resetTouchVisuals();
      if (swipeRes.committed && swipeRes.dir !== 0) {
        stepMobilePager(swipeRes.dir);
        return;
      }
      if (pullCommit && !orb.overview && (orb.state.tabs?.length || 0) > 0) {
        try { navigator.vibrate?.(12); } catch {}
        orb.overview = true;
      }
    }
  }

  let workspaceCardStyle = $derived.by(() => {
    if (pinchActive && pinchProgress > 0.01) {
      return `transform: scale(${pinchScale.toFixed(4)}); border-radius: ${pinchRadius.toFixed(1)}px;`;
    }
    if (pagerActive && pagerDx !== 0) {
      return `transform: translate3d(${pagerDx.toFixed(1)}px, 0, 0);`;
    }
    if (pullProgress > 0.01) {
      return `transform: translate3d(0, ${(-24 * pullProgress).toFixed(1)}px, 0) scale(${(1 - 0.11 * pullProgress).toFixed(4)}); border-radius: ${(20 * pullProgress).toFixed(1)}px;`;
    }
    return "";
  });

  window.addEventListener("keydown", onGlobalKeyDown, true);
  window.addEventListener("dragenter", onWindowDragEnter, true);
  window.addEventListener("dragover", onWindowDragOver, true);
  window.addEventListener("dragleave", onWindowDragLeave, true);
  window.addEventListener("drop", onWindowDrop, true);
  onDestroy(() => {
    window.removeEventListener("keydown", onGlobalKeyDown, true);
    window.removeEventListener("dragenter", onWindowDragEnter, true);
    window.removeEventListener("dragover", onWindowDragOver, true);
    window.removeEventListener("dragleave", onWindowDragLeave, true);
    window.removeEventListener("drop", onWindowDrop, true);
  });
</script>

{#if orb.screen === "boot"}
  <div class="boot-mark" aria-label="Loading Orb">
    <span class="mark"></span>
  </div>
{:else if orb.screen === "invite" || orb.screen === "approve" || orb.screen === "elsewhere"}
  <PairScreen />
{:else}
  <div
    class="app-shell"
    class:sidebar-layout={orb.navMode === "sidebar"}
    class:sidebar-right={orb.navMode === "sidebar" && orb.sidebarSide === "right"}
  >
    {#if orb.navMode === "sidebar"}
      <Sidebar />
    {:else}
      <TopBar />
    {/if}

    <!-- svelte-ignore a11y_no_static_element_interactions -->
    <div
      class="workspace"
      class:pull-bg={pullProgress > 0.01 || (pinchActive && !orb.overview)}
      ontouchstart={onWorkspaceTouchStart}
      ontouchmove={onWorkspaceTouchMove}
      ontouchend={onWorkspaceTouchEnd}
      ontouchcancel={onWorkspaceTouchEnd}
    >
      {#if pullProgress > 0.12}
        <div
          class="pull-grid-hint"
          class:armed={pullArmed}
          style="opacity: {Math.min(1, (pullProgress - 0.12) / 0.35)}"
          aria-hidden="true"
        >
          {pullArmed ? "release for grid" : "pull for grid"}
        </div>
      {/if}
      <div
        class="workspace-card"
        class:pulling={pullActive || pagerActive || pinchActive}
        class:shrunk={pullProgress > 0.01 || (pinchActive && !orb.overview && pinchProgress > 0.01)}
        style={workspaceCardStyle}
      >
        {#if orb.mitosisMap}
          <MitosisMap />
        {:else if orb.overview}
          <Overview />
        {:else if orb.carouselEnabled && orb.navMode !== "sidebar" && orb.workspaces.length >= 1}
          <WorkspaceCarousel node={displayTree} />
        {:else}
          <div class="panes">
            <TileTree node={displayTree} />
          </div>
        {/if}

        {#if termTab}
          <!-- A drawer opens its terminal on its conversation's machine: another conversation gets its own. -->
          {#key termTab.id}
            <TerminalDrawer tab={termTab} onClose={() => (orb.terminalTab = "")} />
          {/key}
        {/if}
      </div>
    </div>

    {#if orb.error}
      <div class="global-err alarm" role="alert">
        <span>{orb.error}</span>
        <button type="button" class="btn plain" onclick={() => orb.showError("")}>×</button>
      </div>
    {/if}
  </div>
{/if}

<!-- Modals & Overlays -->
{#if orb.screen === "settings"}
  <Settings />
{/if}
{#if askingTab}
  <!-- A series of questions shares an id. Reset the answers and keyboard guard per question. -->
  {#key JSON.stringify([askingTab.id, askingTab.ask])}
    <Interrupt tab={askingTab} ask={askingTab.ask} />
  {/key}
{/if}
<ModelDeck />
<FolderExplorer />
<CommandPalette />
<SpreadModal />

{#if fileDragging}
  <div class="drop-overlay" aria-hidden="true">
    <div class="drop-frame">
      <i class="led round" style="--hue: var(--rupture)"></i>
      <span>Drop files or images</span>
    </div>
  </div>
{/if}

{#if orb.toastState}
  <div class="toast" role="status">
    <span class="toast-text">{orb.toastState.text}</span>
    {#if orb.toastState.undo}
      <button
        type="button"
        class="toast-undo"
        onclick={() => {
          const fn = orb.toastState.undo;
          orb.dismissToast();
          fn();
        }}
      >undo</button>
    {/if}
    <button
      type="button"
      class="toast-x"
      aria-label="Dismiss"
      onclick={() => orb.dismissToast()}
    >×</button>
  </div>
{/if}

<style>
  .boot-mark {
    flex: 1;
    display: grid;
    place-items: center;
    animation: backdrop-in var(--t-med) var(--ease);
  }
  .boot-mark .mark {
    width: 30px;
    height: 30px;
    background: var(--fg);
    mask: url(ordalie.svg) center / contain no-repeat;
    animation: led-breathe 1.6s ease-in-out infinite;
  }
  .app-shell {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
    animation: backdrop-in var(--t-fast) var(--ease);
  }
  .app-shell.sidebar-layout {
    flex-direction: row;
  }
  .app-shell.sidebar-layout.sidebar-right {
    flex-direction: row-reverse;
  }
  .workspace {
    position: relative;
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }
  .workspace.pull-bg {
    background: var(--recessed);
  }
  .workspace-card {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
    background: var(--bg);
    transform-origin: center center;
    will-change: transform;
    transition: transform 210ms cubic-bezier(0.22, 1, 0.36, 1), border-radius 210ms cubic-bezier(0.22, 1, 0.36, 1), box-shadow 210ms ease;
    overflow: hidden;
  }
  .workspace-card.pulling {
    transition: none;
  }
  .workspace-card.shrunk {
    border: 1px solid var(--rule);
    box-shadow: 0 12px 32px rgba(0, 0, 0, 0.18);
  }
  .pull-grid-hint {
    position: absolute;
    left: 0;
    right: 0;
    bottom: 14px;
    text-align: center;
    font-size: 11px;
    color: var(--meta);
    pointer-events: none;
    z-index: 0;
  }
  .pull-grid-hint.armed {
    color: var(--fg);
    font-weight: 500;
  }
  .panes {
    flex: 1;
    min-height: 0;
    display: flex;
    animation: view-in var(--t-med) var(--ease);
  }
  .global-err {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 8px var(--margin);
    font-size: var(--small);
    background: var(--rupture-soft);
    border-top: 1px solid color-mix(in srgb, var(--rupture) 35%, transparent);
    animation: drop-in var(--t-fast) var(--ease);
  }
  .drop-overlay {
    position: fixed;
    inset: 0;
    z-index: 40;
    display: grid;
    place-items: center;
    padding: 18px;
    background: color-mix(in srgb, var(--bg) 72%, transparent);
    backdrop-filter: blur(2px);
    pointer-events: none;
    animation: backdrop-in 90ms var(--ease);
  }
  .drop-frame {
    display: inline-flex;
    align-items: center;
    gap: 10px;
    padding: 12px 18px;
    border: 1px dashed var(--rule-focus);
    border-radius: 10px;
    background: var(--raised);
    color: var(--fg);
    font-size: 13px;
    font-weight: 600;
    letter-spacing: -0.01em;
  }
  .toast {
    position: fixed;
    right: 16px;
    bottom: 16px;
    z-index: 30;
    display: flex;
    align-items: center;
    gap: 8px;
    max-width: min(360px, calc(100vw - 32px));
    padding: 5px 8px 5px 11px;
    font-size: 12px;
    font-weight: 600;
    color: var(--bg);
    background: var(--fg);
    border: 1px solid var(--fg);
    border-radius: var(--radius-sm);
    animation: toast-in 110ms var(--ease);
  }
  @keyframes toast-in {
    from { opacity: 0; transform: translateY(4px); }
    to { opacity: 1; transform: translateY(0); }
  }
  .toast-text {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .toast-undo {
    flex-shrink: 0;
    padding: 1px 7px;
    border: 1px solid color-mix(in srgb, var(--bg) 45%, transparent);
    border-radius: var(--radius-sm);
    background: none;
    color: var(--bg);
    font-size: 11px;
    font-weight: 700;
    cursor: pointer;
  }
  .toast-undo:hover { background: color-mix(in srgb, var(--bg) 16%, transparent); }
  .toast-x {
    flex-shrink: 0;
    padding: 0 3px;
    border: 0;
    background: none;
    color: color-mix(in srgb, var(--bg) 65%, transparent);
    font-size: 14px;
    line-height: 1;
    cursor: pointer;
  }
  .toast-x:hover { color: var(--bg); }
  @media (max-width: 640px) {
    .toast {
      right: auto;
      left: 50%;
      bottom: 14px;
      transform: translateX(-50%);
    }
    @keyframes toast-in {
      from { opacity: 0; transform: translate(-50%, 4px); }
      to { opacity: 1; transform: translate(-50%, 0); }
    }
  }
</style>
