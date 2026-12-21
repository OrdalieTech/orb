<script>
  import { closeHeld } from "./lib/overlay.js";
  import { onDestroy, onMount } from "svelte";
  import { orb } from "./lib/store.svelte.js";
  import {
    createBottomPullController,
    createEdgeBack,
    createPinchOverviewController,
    extractTransferFiles,
    isExternalFileTransfer,
    stepGallery,
  } from "./lib/utils.js";
  import PairScreen from "./components/PairScreen.svelte";
  import Home from "./components/Home.svelte";
  import { reduced } from "./lib/motion.js";
  import Sidebar from "./components/Sidebar.svelte";
  import Overview from "./components/Overview.svelte";
  import MitosisMap from "./components/MitosisMap.svelte";
  import TileTree from "./components/TileTree.svelte";
  import TerminalDrawer from "./components/TerminalDrawer.svelte";
  import Settings from "./components/Settings.svelte";
  import Interrupt from "./components/Interrupt.svelte";
  import Usage from "./components/Usage.svelte";
  import ModelPanel from "./components/ModelPanel.svelte";
  import FolderExplorer from "./components/FolderExplorer.svelte";
  import CommandPalette from "./components/CommandPalette.svelte";
  import ImageViewer from "./components/ImageViewer.svelte";
  import { launcherShortcut } from "./lib/launcher.js";
  import { isFileTabId } from "./lib/tiles.js";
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
    // A question put off with esc stays put off until it is opened again.
    if (focused?.ask && !orb.isAskDeferred(focused)) return focused;
    for (const id of visible) {
      const t = orb.getTab(id);
      if (t?.ask && !orb.isAskDeferred(t)) return t;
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
    if (closeHeld()) return true;
    if (orb.messageMenuClose) { orb.messageMenuClose(); return true; }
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
      if (orb.usageOpen) {
        e.preventDefault();
        orb.toggleUsage(false);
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
          orb.openSettings("", orb.defaultPeer());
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

    // Shift+Tab: cycle reasoning / thinking level (TUI app.thinking.cycle); a file editor outdents.
    if (e.key === "Tab" && e.shiftKey && !e.ctrlKey && !e.metaKey && !e.altKey && !e.target?.closest?.(".file-ed")) {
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
        if (isFileTabId(orb.shown)) orb.newFileBeside(orb.shown);
        else orb.focus("");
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
      if (altMatches(e, "n", "KeyN") && isFileTabId(orb.shown)) {
        e.preventDefault();
        orb.newFileBeside(orb.shown);
        return;
      }
      if (altMatches(e, "h", "KeyH") || code === "Digit0" || altMatches(e, "n", "KeyN")) {
        e.preventDefault();
        orb.focus("");
        return;
      }
      if (altMatches(e, "g", "KeyG") || altMatches(e, "o", "KeyO")) {
        e.preventDefault();
        orb.toggleOverview();
        return;
      }
      if (altMatches(e, "d", "KeyD")) {
        e.preventDefault();
        orb.splitActiveTile(e.shiftKey ? "bottom" : "right");
        return;
      }
      // Conversations are never closed: Alt+W closes the focused pane of a split, nothing else.
      if (altMatches(e, "w", "KeyW")) {
        e.preventDefault();
        if (orb.isSplit) orb.closeTile();
        return;
      }
      if (e.shiftKey && (key === "=" || code === "Equal") && orb.isSplit) {
        e.preventDefault();
        orb.equalizeTiles();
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

  // Phones: a conversation, a file or the terminal is pushed over Home and goes back with its
  // chevron or a swipe from the left edge; there is no sideways paging between conversations.
  let backDx = $state(0);
  let backing = $state(false); // the finger pulls the page
  let leaving = $state(false); // the page finishes leaving after the finger let go
  let pushing = $state(false); // the 280 ms push in from the right
  const edgeBack = createEdgeBack();
  let pushedOver = $derived(!orb.wide && !orb.isHome && !orb.overview && !orb.mitosisMap);
  let underHome = $derived(!orb.wide && !termTab && (backing || leaving || pushing));

  // A page arriving over Home comes in from the right, the drawer curve over 280 ms.
  let wasPushed = false;
  $effect(() => {
    const now = pushedOver;
    if (now && !wasPushed && !reduced()) {
      pushing = true;
      setTimeout(() => (pushing = false), 280);
    }
    wasPushed = now;
  });

  function goBack() {
    if (orb.terminalTab) orb.terminalTab = "";
    else orb.focus("");
  }

  // The page leaves the rest of the way, then the screen under it takes over.
  function finishBack() {
    if (reduced()) {
      backing = false;
      backDx = 0;
      goBack();
      return;
    }
    backing = false;
    leaving = true;
    backDx = window.innerWidth;
    setTimeout(() => {
      goBack();
      leaving = false;
      backDx = 0;
    }, 180);
  }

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
    pinchActive = false;
    pinchScale = 1;
    pinchRadius = 0;
    pinchProgress = 0;
  }

  function onWorkspaceTouchStart(e) {
    const baseOk = canTouchGestures();
    const hasTabs = (orb.state.tabs?.length || 0) > 0;

    // 2-finger pinch-to-overview (enter or exit).
    if (e.touches.length === 2) {
      bottomPull.release();
      edgeBack.cancel();
      pullActive = false;
      pullProgress = 0;
      pullArmed = false;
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
      edgeBack.cancel();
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

    edgeBack.start({
      x: t.clientX,
      y: t.clientY,
      width: window.innerWidth || 390,
      enabled: !orb.wide && orb.screen === "app" && !askingTab && !orb.launcherMode && !orb.modelDeckOpen &&
        !orb.shortcutsOpen && !orb.spreadModalOpen && !orb.explorerPeer && !orb.overview && !orb.mitosisMap &&
        (!!orb.terminalTab || !orb.isHome),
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

    // The edge swipe back and the bottom pull: whichever locks first owns the gesture.
    if (!pullActive) {
      const b = edgeBack.move({ x: t.clientX, y: t.clientY, now: e.timeStamp || performance.now() });
      if (b.locked) {
        bottomPull.release();
        backing = true;
        backDx = b.dx;
        if (e.cancelable) e.preventDefault();
        return;
      }
    }

    if (!backing) {
      const res = bottomPull.move({ x: t.clientX, y: t.clientY });
      if (res.active) {
        edgeBack.cancel();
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
      const wasBacking = backing;
      const swipe = edgeBack.end();
      const pullCommit = bottomPull.release();
      resetTouchVisuals();
      if (wasBacking) {
        if (swipe.back) finishBack();
        else {
          backing = false;
          backDx = 0;
        }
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
    if ((backing || leaving) && backDx !== 0 && !termTab) {
      return `transform: translate3d(${backDx.toFixed(1)}px, 0, 0);`;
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
    {#if orb.wide}
      <Sidebar />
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
      {#if underHome}
        <!-- What the page goes back to, under it while it is pushed in or pulled away. -->
        <div class="under-home" inert aria-hidden="true"><Home tileId="under-home" /></div>
      {/if}
      <div
        class="workspace-card"
        class:pulling={pullActive || backing || pinchActive}
        class:leaving
        class:push-in={pushing}
        class:shrunk={pullProgress > 0.01 || (pinchActive && !orb.overview && pinchProgress > 0.01)}
        style={workspaceCardStyle}
      >
        {#if orb.mitosisMap}
          <MitosisMap />
        {:else if orb.overview}
          <Overview />
        {:else if orb.usageOpen && orb.wide}
          <Usage />
        {:else}
          <div class="panes">
            <TileTree node={displayTree} />
          </div>
        {/if}

        {#if termTab}
          <!-- A drawer opens its terminal on its conversation's machine: another conversation gets its own. -->
          {#key termTab.id}
            <div class="term-wrap" class:leaving style:transform={backDx && !orb.wide ? `translate3d(${backDx}px, 0, 0)` : undefined}>
              <TerminalDrawer tab={termTab} onClose={() => (orb.terminalTab = "")} />
            </div>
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
{#if orb.usageOpen && !orb.wide && orb.screen === "app"}
  <Usage sheet />
{/if}
<ModelPanel />
<FolderExplorer />
<CommandPalette />
<ImageViewer />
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
    position: relative;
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
  /* Phones: pushed in from the right over Home, and back the same way. */
  .under-home {
    position: absolute;
    inset: 0;
    display: flex;
    flex-direction: column;
    background: var(--panel);
  }
  .workspace-card.push-in { animation: push-in 280ms var(--ease-drawer); }
  .workspace-card.leaving, .term-wrap.leaving { transition: transform 180ms var(--ease-drawer); }
  .term-wrap { flex-shrink: 0; }
  @keyframes push-in { from { transform: translate3d(100%, 0, 0); } to { transform: none; } }
  .workspace-card.shrunk {
    border-radius: var(--r-win);
  }
  .pull-grid-hint {
    position: absolute;
    left: 0;
    right: 0;
    bottom: 14px;
    text-align: center;
    font-size: var(--caption);
    color: var(--meta);
    pointer-events: none;
    z-index: 0;
  }
  .pull-grid-hint.armed {
    color: var(--fg);
    font-weight: 500;
  }
  /* Switching conversations is instant: no entrance on the panes. */
  .panes {
    flex: 1;
    min-height: 0;
    display: flex;
  }
  .global-err {
    position: fixed;
    left: 50%;
    bottom: 18px;
    transform: translateX(-50%);
    z-index: 30;
    max-width: min(560px, calc(100vw - 32px));
    border-radius: var(--r-box);
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 8px 8px 8px 14px;
    font-size: var(--secondary);
    background: var(--float);
    animation: fade-in 160ms var(--ease-out);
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
    border-radius: var(--r-box);
    background: var(--float);
    color: var(--fg);
    font-size: var(--ui);
    font-weight: 600;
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
    padding: 6px 8px 6px 12px;
    font-size: var(--secondary);
    font-weight: 500;
    color: var(--fg);
    background: var(--float);
    border-radius: var(--r-box);
    animation: toast-in 160ms var(--ease-out);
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
  .toast-x {
    flex-shrink: 0;
    padding: 0 3px;
    border: 0;
    background: none;
    color: var(--meta);
    font-size: 14px;
    line-height: 1;
    cursor: pointer;
  }
  .toast-x:hover { color: var(--fg); }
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
