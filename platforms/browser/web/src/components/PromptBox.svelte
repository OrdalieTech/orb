<script>
  import { onDestroy, untrack } from "svelte";
  import { orb } from "../lib/store.svelte.js";
  import { ago, base, extractTransferFiles, formatTokens, HOME_COMMANDS, isExternalFileTransfer, tidy, tightestWindow, usageLabel } from "../lib/utils.js";
  import Icon from "./Icon.svelte";

  let {
    tab = null, // null = Home prompt
    tileId = "",
    assetsCount = 0,
    assetsOpen = false,
    onToggleAssets = null,
    onSent = () => {},
  } = $props();

  let textarea = $state(null);
  let mirrorEl = $state(null);
  let fileInput = $state(null);

  function syncScroll() {
    if (mirrorEl && textarea) {
      mirrorEl.scrollTop = textarea.scrollTop;
      mirrorEl.scrollLeft = textarea.scrollLeft;
    }
  }

  function escapeHtml(s) {
    return s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
  }

  function highlightInline(escaped) {
    return escaped
      .replace(/(`[^`\n]+`)/g, '<span class="hl-code">$1</span>')
      .replace(/(\*\*[^*\n]+\*\*)/g, '<span class="hl-b">$1</span>')
      .replace(/(^|[^*])(\*[^*\n]+\*)(?!\*)/g, '$1<span class="hl-i">$2</span>')
      .replace(/(~~[^~\n]+~~)/g, '<span class="hl-s">$1</span>')
      .replace(/(^|\s)(\/skill:[\w.-]+|@[^\s]+|#[\w-]+)/g, '$1<span class="hl-tok">$2</span>');
  }

  function highlightDraft(src) {
    if (!src) return "";
    const lines = src.split("\n");
    const out = lines.map((line, idx) => {
      const esc = escapeHtml(line);
      if (idx === 0 && /^\/\S+/.test(line)) {
        return esc.replace(/^(\/\S+)/, '<span class="hl-cmd">$1</span>');
      }
      if (/^#{1,6}\s/.test(line)) {
        return `<span class="hl-h">${highlightInline(esc)}</span>`;
      }
      if (/^>\s?/.test(line)) {
        return `<span class="hl-q">${highlightInline(esc)}</span>`;
      }
      return highlightInline(esc);
    });
    const joined = out.join("\n");
    return src.endsWith("\n") ? `${joined}\u200b` : joined;
  }
  let tabKey = $derived(tab?.id || tileId);
  let draft = $state("");
  let dragging = $state(false);
  let localDragDepth = 0;
  let attachments = $state([]); // { id, name, path, previewUrl, uploading, error }
  let attachSeq = 0;
  let uploading = $derived(attachments.some(a => a.uploading));

  function revokePreview(att) {
    if (att?.previewUrl) {
      try {
        URL.revokeObjectURL(att.previewUrl);
      } catch {}
    }
  }

  function clearAttachments() {
    for (const att of attachments) revokePreview(att);
    attachments = [];
  }

  function removeAttachment(id) {
    const target = attachments.find(a => a.id === id);
    if (target) revokePreview(target);
    attachments = attachments.filter(a => a.id !== id);
  }

  onDestroy(() => {
    clearAttachments();
  });

  // Register this PromptBox as the drop target for its tabKey (Home or conversation).
  $effect(() => {
    const key = tabKey;
    return orb.registerPromptDrop(key, files => handleFiles(files));
  });

  // History navigation index (-1 = current draft)
  let histIdx = -1;
  let savedDraftBeforeHist = "";

  // Palette state (slash commands & @ completions)
  let chosen = $state(-1);
  let dismissed = $state(null);
  let found = $state({ tab: null, token: null, items: [] });
  let findTimer = null;
  let cursorPos = $state(0);

  // Sync draft when switching conversations
  let loadedKey = null;
  $effect(() => {
    const k = tabKey;
    if (k !== loadedKey) {
      if (loadedKey !== null) orb.setDraft(loadedKey, draft);
      loadedKey = k;
      draft = orb.getDraft(k);
      histIdx = -1;
      dismissed = null;
    }
  });

  // Focus textarea ONLY when explicitly requested (Alt+L / bumpFocus), never on tab switch or mount.
  let seenFocusTick = 0;
  $effect(() => {
    const tick = orb.focusTick;
    if (tick === 0 || tick === seenFocusTick) return;
    seenFocusTick = tick;
    if (orb.screen === "app" && !orb.overview && !orb.modelDeckOpen && !orb.launcherMode && !orb.shortcutsOpen && !orb.explorerPeer && !orb.terminalTab) {
      if (tab ? orb.activeTabId() === tab.id : orb.activeTileId === tileId) {
        textarea?.focus({ preventScroll: true });
      }
    }
  });

  // Insert quoted selection from Cmd+L / Ctrl+L / Alt+L into this PromptBox.
  $effect(() => {
    const q = orb.pendingQuote;
    if (!q) return;
    if (q.tabId !== tabKey) return;
    const inserted = untrack(() => orb.consumeQuote(tabKey));
    if (!inserted) return;
    const sep = draft && !draft.endsWith("\n") ? "\n\n" : "";
    draft = `${draft}${sep}${inserted}`;
    orb.setDraft(tabKey, draft);
    queueMicrotask(() => {
      if (textarea) {
        textarea.focus({ preventScroll: true });
        textarea.selectionStart = textarea.selectionEnd = draft.length;
        syncScroll();
      }
    });
  });

  // Current target machine & model metadata
  let aim = $derived.by(() => {
    void orb.aimVersion;
    void orb.home;
    void orb.state;
    return orb.getAim();
  });

  let unavailable = $derived(!tab && aim.machine && !aim.machine.self && (!aim.machine.connected || !aim.machine.launch));
  $effect(() => {
    const machineId = !tab && !unavailable ? aim.machine?.id : "";
    if (machineId) {
      untrack(() => orb.ensureDefaults(machineId));
    }
  });

  let fresh = $derived(!tab && aim.machine ? orb.defaultsByPeer[aim.machine.id] : null);
  let modelInfo = $derived(
    tab || (fresh ? { model: fresh.default, levels: fresh.levels, thinking: fresh.thinking } : null),
  );
  let modelLabel = $derived.by(() => {
    const raw = modelInfo?.model;
    if (raw) return raw.split("/").slice(1).join("/") || raw;
    if (tab?.loaded && !tab.asleep && !tab.models?.length) return "add API key";
    if (!tab && aim.machine?.self && fresh && !fresh.models?.length) return "add API key";
    return "model";
  });
  let shownLevels = $derived((modelInfo?.levels || []).filter(l => l !== "off"));
  let litCount = $derived(shownLevels.indexOf(modelInfo?.thinking) + 1);
  let targetPeer = $derived(tab ? tab.peer : aim.machine?.id || orb.state.self);
  let targetHue = $derived(orb.getMachine(targetPeer)?.hue || 0);
  let previousPeer;
  $effect(() => {
    if (!tab && previousPeer && previousPeer !== targetPeer && attachments.length) {
      clearAttachments();
      orb.showToast("Device changed. Reattach files for this device.");
    }
    previousPeer = targetPeer;
  });
  let aimLabel = $derived.by(() => {
    if (tab) return tab.remote ? tab.where : "this tab";
    if (!aim.machine) return "no device";
    const name = aim.machine.self ? "this tab" : aim.machine.name;
    return `${name}${aim.cwd ? ` · ${base(aim.cwd)}` : ""}`;
  });
  let homePlaceholder = $derived.by(() => {
    if (unavailable) return `${aim.machine.name} is unavailable`;
    if (aim.cwd) return `Work in ${base(aim.cwd)}…`;
    return "New conversation…";
  });

  // Compute slash / @ palette choices
  let paletteChoices = $derived.by(() => {
    if (draft === dismissed) return [];
    const typed = /^\/(\S*)$/.exec(draft)?.[1];
    if (typed !== undefined) {
      const all = tab
        ? [...(orb.state.commands || []), ...(tab.commands || [])]
        : (orb.state.commands || []).filter(c => HOME_COMMANDS.has(c.name));
      const starts = all.filter(c => c.name.startsWith(typed));
      const contains = all.filter(c => !c.name.startsWith(typed) && c.name.includes(typed));
      return [...starts, ...contains].slice(0, 28).map(c => ({
        label: `/${c.name}`,
        detail: c.hint || "",
        pick: () => {
          draft = `/${c.name}${c.now ? "" : " "}`;
          orb.setDraft(tabKey, draft);
          if (c.now) submit();
          else textarea?.focus();
        },
      }));
    }
    const token = /(?:^|\s)(@\S*)$/.exec(draft.slice(0, cursorPos))?.[1];
    if (token && tab) {
      if (found.tab === tab.id && found.token === token) {
        return found.items.map(f => ({
          label: f.text.startsWith("/skill:") ? `◆ ${f.label}` : f.label,
          detail: f.detail || "",
          pick: () => {
            const after = draft.slice(cursorPos);
            const end = cursorPos + Math.max(0, after.search(/\s|$/));
            const gap = /\/"?$/.test(f.text) ? "" : " ";
            draft = draft.slice(0, cursorPos - token.length) + f.text + gap + draft.slice(end);
            orb.setDraft(tabKey, draft);
            const caret = cursorPos - token.length + f.text.length + gap.length - (f.text.endsWith('/"') ? 1 : 0);
            requestAnimationFrame(() => {
              textarea?.focus();
              textarea?.setSelectionRange(caret, caret);
              cursorPos = caret;
            });
          },
        }));
      }
    }
    return [];
  });

  // Debounced @ completion fetch
  $effect(() => {
    const token = /(?:^|\s)(@\S*)$/.exec(draft.slice(0, cursorPos))?.[1];
    if (!token || !tab) return;
    if (found.tab === tab.id && found.token === token) return;
    clearTimeout(findTimer);
    const tid = tab.id;
    findTimer = setTimeout(() => {
      orb
        .ask("complete", { tab: tid, text: token.slice(1) })
        .then(items => {
          found = { tab: tid, token, items: items || [] };
        })
        .catch(() => {});
    }, 100);
  });

  $effect(() => {
    orb.inlinePaletteOpen = paletteChoices.length > 0;
    if (paletteChoices.length === 0) chosen = -1;
    else if (chosen < 0 || chosen >= paletteChoices.length) chosen = /^\/\S*$/.test(draft) ? 0 : -1;
    return () => {
      orb.inlinePaletteOpen = false;
    };
  });

  async function submit(mode = "send") {
    if (unavailable) return orb.showToast("Choose an online device to send this draft.");
    const raw = textarea?.value ?? draft;
    const text = raw.trim();
    const ready = attachments.filter(a => a.path && !a.uploading && !a.error);
    const hasReady = ready.length > 0;
    // An empty box stops a running turn on send; an empty queue (Alt/Ctrl+Enter) has nothing to do.
    if (tab?.busy && !text && !hasReady && mode !== "queue") {
      orb.send({ do: "abort", tab: tab.id });
      return;
    }
    if (!text && !hasReady) return;
    const prefix = ready.map(a => `@${a.path}`).join(" ");
    const payload = prefix ? (text ? `${prefix} ${text}` : prefix) : text;
    const key = tabKey;
    draft = "";
    if (textarea) textarea.value = "";
    orb.setDraft(key, "");
    clearAttachments();
    histIdx = -1;
    dismissed = null;
    onSent();
    try {
      await orb.submitMessage(tab?.id || "", payload, mode, tileId);
    } catch (err) {
      if (!orb.error) orb.showError(err?.message || String(err));
      if (!orb.getDraft(key)) {
        orb.setDraft(key, text);
        if (tabKey === key) draft = text;
      }
    }
  }

  function onInput(e) {
    draft = e.currentTarget.value;
    cursorPos = e.currentTarget.selectionStart;
    orb.setDraft(tabKey, draft);
    dismissed = null;
    histIdx = -1;
  }

  function onKeyUp(e) {
    cursorPos = e.currentTarget.selectionStart;
  }

  function onKeyDown(e) {
    if (paletteChoices.length > 0) {
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        chosen = (chosen + (e.key === "ArrowDown" ? 1 : -1) + paletteChoices.length) % paletteChoices.length;
        return;
      }
      if (e.key === "Tab" || (e.key === "Enter" && !e.shiftKey && chosen >= 0)) {
        e.preventDefault();
        paletteChoices[Math.max(chosen, 0)].pick();
        return;
      }
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        dismissed = draft;
        return;
      }
    }

    // Shift+Left/Right (and Shift+Up/Down in sidebar mode): switch tabs when prompt is empty
    if (
      e.shiftKey && !e.ctrlKey && !e.metaKey && !e.altKey &&
      draft === ""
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

    // Edit last user message on ArrowUp in an empty PromptBox (or fall back to history recall)
    if (e.key === "ArrowUp" && draft === "" && histIdx < 0 && tab?.id && e.currentTarget.selectionStart === 0) {
      const rows = orb.rowsByTab[tab.id] || [];
      for (let i = rows.length - 1; i >= 0; i--) {
        if (rows[i]?.kind === "you" && rows[i]?.entry_id) {
          e.preventDefault();
          orb.startEditingEntry(tab.id, rows[i].entry_id);
          return;
        }
      }
    }

    // History recall with ↑ / ↓
    const hist = orb.getHistory();
    if (e.key === "ArrowUp" && hist.length > 0 && (draft === "" || histIdx >= 0)) {
      if (e.currentTarget.selectionStart === 0) {
        e.preventDefault();
        if (histIdx < 0) {
          savedDraftBeforeHist = draft;
          histIdx = hist.length - 1;
        } else if (histIdx > 0) {
          histIdx--;
        }
        draft = hist[histIdx];
        orb.setDraft(tabKey, draft);
        return;
      }
    }
    if (e.key === "ArrowDown" && histIdx >= 0) {
      e.preventDefault();
      if (histIdx < hist.length - 1) {
        histIdx++;
        draft = hist[histIdx];
      } else {
        histIdx = -1;
        draft = savedDraftBeforeHist;
      }
      orb.setDraft(tabKey, draft);
      return;
    }

    // Alt+Enter or Ctrl/Cmd+Enter queues when busy (or sends)
    if (e.key === "Enter" && (e.altKey || e.ctrlKey || e.metaKey) && !e.isComposing) {
      e.preventDefault();
      submit(tab?.busy ? "queue" : "send");
      return;
    }
    if (e.key === "Enter" && !e.shiftKey && !e.isComposing) {
      e.preventDefault();
      submit("send");
    }
  }

  async function chooseWhere() {
    const self = orb.getMachine(orb.state.self);
    const now = aim;
    const options = [];
    for (const m of orb.launchers()) {
      const at = now.machine?.id === m.id && tidy(now.cwd);
      const hue = orb.getMachine(m.id)?.hue ?? 0;
      options.push({
        label: m.name,
        detail: "home folder",
        hue,
        on: at === "" || at === "~",
        value: () => orb.aimAt(m.id),
      });
      for (const f of (m.folders || []).filter(f => tidy(f.cwd) !== "~").slice(0, 5)) {
        options.push({
          label: tidy(f.cwd),
          detail: `${m.name} · ${f.threads} thread${f.threads === 1 ? "" : "s"}`,
          hue,
          on: at === tidy(f.cwd),
          value: () => orb.aimAt(m.id, f.cwd),
        });
      }
      options.push({
        label: `browse folders on ${m.name} ›`,
        detail: "interactive explorer",
        hue,
        value: () => {
          orb.explorerPeer = m.id;
        },
      });
    }
    for (const m of orb.home.machines || []) {
      const hue = orb.getMachine(m.id)?.hue ?? 0;
      for (const r of m.running || []) {
        if (!r.open && !m.self) {
          options.push({
            label: r.label,
            detail: r.busy ? "working · open it" : "running · open it",
            hue,
            value: () => orb.openEntry(`i:${r.instance}`),
          });
        }
      }
    }
    if (self) {
      options.push({
        label: "this tab",
        detail: "its own Orb · sandboxed js + workspace",
        hue: self.hue ?? 0,
        on: now.machine?.self,
        value: () => orb.aimAt(orb.state.self),
      });
    }
    const picked = await orb.pick("run on", options);
    picked?.();
  }

  function isExternalFileDrag(e) {
    const types = e.dataTransfer?.types;
    if (!types) return false;
    const arr = Array.from(types);
    if (arr.includes("text/orb-tab")) return false;
    return arr.includes("Files");
  }

  function normalizeFile(file) {
    if (file.name) return file;
    const ext = file.type === "image/jpeg" ? "jpg" : file.type === "image/webp" ? "webp" : file.type === "image/gif" ? "gif" : "png";
    const fallbackName = file.type?.startsWith("image/") ? `pasted-image-${Date.now()}.${ext}` : `attachment-${Date.now()}`;
    try {
      return new File([file], fallbackName, { type: file.type || "application/octet-stream" });
    } catch {
      return Object.assign(file, { name: fallbackName });
    }
  }

  async function handleFiles(fileList) {
    if (unavailable) return orb.showToast("Choose an online device to attach files.");
    const rawFiles = [...(fileList || [])];
    if (!rawFiles.length) return;
    const files = rawFiles.map(normalizeFile);
    const pending = files.map(file => {
      const id = ++attachSeq;
      const previewUrl = file.type?.startsWith("image/") ? URL.createObjectURL(file) : "";
      return { id, name: file.name || "attachment", path: "", previewUrl, uploading: true, error: "" };
    });
    attachments = [...attachments, ...pending];
    textarea?.focus();
    const results = await orb.attachFiles(targetPeer, files);
    const byId = new Map(pending.map((p, i) => [p.id, results[i] || { path: "", error: "upload failed" }]));
    let firstErr = "";
    attachments = attachments.map(att => {
      const res = byId.get(att.id);
      if (!res) return att;
      if (res.error && !firstErr) firstErr = res.error;
      return { ...att, path: res.path || "", error: res.error || "", uploading: false };
    });
    if (firstErr) orb.showError(firstErr);
  }

  function onDragEnter(e) {
    if (!isExternalFileTransfer(e)) return;
    localDragDepth++;
    dragging = true;
  }

  function onDragOver(e) {
    if (!isExternalFileTransfer(e)) return;
    e.preventDefault();
    dragging = true;
  }

  function onDragLeave(e) {
    if (!isExternalFileTransfer(e)) return;
    localDragDepth = Math.max(0, localDragDepth - 1);
    if (localDragDepth === 0) dragging = false;
  }

  function onDrop(e) {
    if (!isExternalFileTransfer(e)) return;
    e.preventDefault();
    localDragDepth = 0;
    dragging = false;
    const files = extractTransferFiles(e.dataTransfer);
    if (files.length) handleFiles(files);
  }

  function onPaste(e) {
    const cd = e.clipboardData;
    if (!cd) return;
    const files = [];
    if (cd.items?.length) {
      for (const item of cd.items) {
        if (item.kind === "file") {
          const f = item.getAsFile();
          if (f) files.push(f);
        }
      }
    }
    if (files.length === 0 && cd.files?.length) {
      for (const f of cd.files) files.push(f);
    }
    if (files.length > 0) {
      e.preventDefault();
      handleFiles(files);
    }
  }

  let busy = $derived(!!tab?.busy);
  let hasText = $derived(draft.trim().length > 0);
  let hasReadyAttachments = $derived(attachments.some(a => a.path && !a.uploading && !a.error));
  let canSend = $derived(hasText || hasReadyAttachments);

  let contextPct = $derived(tab && tab.context > 0 ? Math.round(tab.context * 100) : 0);
  let contextTooltip = $derived.by(() => {
    if (!tab || !(tab.context > 0)) return "";
    const used = tab.tokens ? formatTokens(tab.tokens) : "";
    const limit = tab.contextWindow ? formatTokens(tab.contextWindow) : "";
    if (used && limit) return `Context window: ${contextPct}% (${used} / ${limit} tokens)`;
    if (used) return `Context window: ${contextPct}% (${used} tokens)`;
    return `Context window: ${contextPct}% used`;
  });
  let tightWin = $derived.by(() => {
    const w = tightestWindow(tab?.usage);
    return w && w.left <= 35 ? w : null;
  });

  function showPlan() {
    const u = tab?.usage;
    if (!u?.windows?.length) return;
    orb.pick(
      [tab.model?.split("/")[0], u.plan, `read ${ago(u.at)}`].filter(Boolean).join(" · "),
      u.windows.map(w => ({
        label: `${w.name} · ${Math.round(w.left)}% left`,
        detail: w.resets
          ? `resets ${new Date(w.resets).toLocaleString([], { weekday: "short", hour: "2-digit", minute: "2-digit" })}`
          : "",
      })),
    );
  }
</script>

<form
  class="prompt-deck"
  class:dragging
  data-prompt-key={tabKey}
  onsubmit={e => { e.preventDefault(); submit("send"); }}
  ondragenter={onDragEnter}
  ondragover={onDragOver}
  ondragleave={onDragLeave}
  ondrop={onDrop}
>
  {#if !orb.launcherMode && paletteChoices.length > 0}
    <div class="palette scroll" role="listbox">
      {#each paletteChoices as ch, i}
        <button
          type="button"
          class="pal-row"
          class:on={i === chosen}
          onmousedown={e => e.preventDefault()}
          onclick={ch.pick}
        >
          <b>{ch.label}</b>
          <span>{ch.detail}</span>
        </button>
      {/each}
    </div>
  {/if}

  {#if attachments.length > 0}
    <div class="attach-strip" aria-label="Attachments">
      {#each attachments as att (att.id)}
        <div class="attach-chip" class:err={!!att.error} title={att.error || att.name}>
          {#if att.previewUrl}
            <img class="attach-thumb" src={att.previewUrl} alt={att.name} />
          {/if}
          <span class="attach-name">{att.name}</span>
          {#if att.uploading}
            <span class="sig-loader" aria-hidden="true"><i></i><i></i><i></i><i></i></span>
          {/if}
          <button
            type="button"
            class="attach-x"
            aria-label="Remove {att.name}"
            onclick={() => removeAttachment(att.id)}
          >×</button>
        </div>
      {/each}
    </div>
  {/if}

  <div class="input-row">
    <div class="input-stack">
      <div class="prompt-mirror" bind:this={mirrorEl} aria-hidden="true">{@html highlightDraft(draft)}</div>
      <textarea
        bind:this={textarea}
        class="prompt-input scroll"
        rows="2"
        maxlength="16384"
        bind:value={draft}
        oninput={e => { onInput(e); syncScroll(); }}
        onscroll={syncScroll}
        onkeyup={onKeyUp}
        onkeydown={onKeyDown}
        onpaste={onPaste}
        placeholder={tab ? (busy ? "Steer…" : "Message…") : homePlaceholder}
        aria-label="Message"
      ></textarea>
    </div>
  </div>

  <div class="deck-bar">
    <button
      type="button"
      class="deck-chip aim"
      disabled={!!tab}
      onclick={chooseWhere}
      aria-label={aimLabel}
      title={tab ? [aimLabel, tidy(tab.cwd)].filter(Boolean).join(" · ") : "Where new sessions run"}
    >
      <i class="led" style="--hue: var(--hue{targetHue})"></i>
      <span>{aimLabel}{!tab ? " ▾" : ""}</span>
    </button>

    <button
      type="button"
      class="deck-chip model"
      onclick={() => {
        if (modelLabel === "add API key") orb.openSettings("providers", targetPeer);
        else orb.openModelDeck(tab);
      }}
      title={`${modelLabel} · Model and reasoning (Ctrl+M · Shift+Tab cycles reasoning)`}
    >
      <span class="model-name">{#if modelLabel.startsWith("claude-")}<span class="vendor">claude-</span>{modelLabel.slice(7)}{:else}{modelLabel}{/if}</span>
      {#if shownLevels.length > 0}
        <span class="meter" aria-hidden="true">
          {#each shownLevels as _, i}
            <i class:lit={i < litCount}></i>
          {/each}
        </span>
      {/if}
    </button>

    {#if contextPct > 0}
      <span class="deck-ctx" class:alarm={contextPct >= 80} title={contextTooltip}>{contextPct}%</span>
    {/if}

    {#if tightWin}
      <button
        type="button"
        class="deck-quota"
        class:alarm={tightWin.left < 15}
        onclick={showPlan}
        title={`${usageLabel(tab.usage)} · click for all windows`}
      >
        {Math.round(tightWin.left)}%
      </button>
    {/if}

    {#if tab && assetsCount > 0 && onToggleAssets}
      <button
        type="button"
        class="deck-assets"
        class:on={assetsOpen}
        onclick={onToggleAssets}
        title="Conversation media & files"
        aria-pressed={assetsOpen}
        aria-label={`Assets (${assetsCount})`}
      >
        <Icon name="image" size={13} />
        <span>{assetsCount}</span>
      </button>
    {/if}

    {#if tab && tab.remote}
      <button
        type="button"
        class="deck-icon"
        class:on={orb.terminalTab === tab.id}
        onclick={() => orb.toggleTerminal(tab.id)}
        title="Terminal (Alt+J)"
        aria-label="Terminal"
      >
        <Icon name="terminal" size={14} />
      </button>
    {/if}

    <input
      bind:this={fileInput}
      type="file"
      multiple
      hidden
      onchange={e => { handleFiles(e.currentTarget.files); e.currentTarget.value = ""; }}
    />

    <button
      type="button"
      class="deck-icon"
      onclick={() => fileInput?.click()}
      disabled={uploading || unavailable}
      title="Attach file or drop anywhere in box"
      aria-label="Attach file"
    >
      {#if uploading}…{:else}<Icon name="paperclip" size={14} />{/if}
    </button>

    {#if busy && canSend}
      <button type="button" class="deck-queue" onclick={() => submit("queue")} title="Queue for after this turn (Alt+Enter)">
        queue
      </button>
    {/if}

    <button
      type="submit"
      class="te-action"
      class:stop={busy && !canSend}
      disabled={unavailable || (!canSend && !busy)}
      aria-label={busy && !canSend ? "Stop" : busy ? "Steer" : "Send"}
      title={busy && !canSend ? "Stop (Esc)" : busy ? "Steer (Enter)" : "Send (Enter · Shift+Enter newline)"}
    ></button>
  </div>
</form>

<style>
  .prompt-deck {
    position: relative;
    flex-shrink: 0;
    width: calc(100% - 2 * var(--margin));
    max-width: 780px;
    margin: 6px auto max(14px, env(safe-area-inset-bottom));
    padding: 0;
    border: 1px solid var(--rule);
    border-radius: 5px;
    background: var(--raised);
    container-type: inline-size;
  }
  .attach-strip {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    padding: 10px 14px 0;
  }
  .attach-chip {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    max-width: 220px;
    padding: 3px 6px 3px 5px;
    border: 1px solid var(--rule);
    border-radius: 6px;
    background: var(--recessed);
    font-size: 11.5px;
    color: var(--fg);
  }
  .attach-chip.err {
    border-color: var(--rupture);
    color: var(--rupture);
  }
  .attach-thumb {
    width: 28px;
    height: 28px;
    border-radius: 4px;
    object-fit: cover;
    flex-shrink: 0;
  }
  .attach-name {
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .attach-x {
    flex-shrink: 0;
    padding: 0 3px;
    border: 0;
    border-radius: var(--radius-sm);
    background: none;
    color: var(--meta);
    font-size: 14px;
    line-height: 1;
    cursor: pointer;
  }
  .attach-x:hover {
    background: var(--hover);
    color: var(--fg);
  }
  .input-row {
    display: flex;
    align-items: flex-start;
    padding: 12px 15px 4px;
    gap: 8px;
  }
  .input-stack {
    position: relative;
    flex: 1;
    min-width: 0;
  }
  .prompt-mirror,
  .prompt-input {
    display: block;
    width: 100%;
    min-height: 2.3em;
    max-height: min(14lh, 30dvh);
    padding: 0 0 2px;
    border: 0;
    font-family: inherit;
    font-size: var(--body);
    line-height: 1.5;
    letter-spacing: inherit;
    white-space: pre-wrap;
    word-break: break-word;
    overflow-wrap: break-word;
    box-sizing: border-box;
  }
  .prompt-mirror {
    position: absolute;
    inset: 0;
    z-index: 0;
    pointer-events: none;
    overflow: hidden;
    color: var(--fg);
  }
  .prompt-mirror :global(.hl-b) { color: var(--fg); text-decoration: underline; text-decoration-color: var(--line); text-underline-offset: 2px; }
  .prompt-mirror :global(.hl-i) { font-style: italic; color: var(--fg); }
  .prompt-mirror :global(.hl-s) { text-decoration: line-through; color: var(--dim); }
  .prompt-mirror :global(.hl-code) { color: var(--accent, var(--fg)); background: var(--chip); border-radius: 3px; }
  .prompt-mirror :global(.hl-h) { color: var(--fg); text-decoration: underline; text-decoration-color: var(--line); text-underline-offset: 3px; }
  .prompt-mirror :global(.hl-q) { color: var(--dim); }
  .prompt-mirror :global(.hl-cmd),
  .prompt-mirror :global(.hl-tok) { color: var(--accent, var(--fg)); }
  .prompt-input {
    position: relative;
    z-index: 1;
    field-sizing: content;
    resize: none;
    background: transparent;
    color: transparent;
    -webkit-text-fill-color: transparent;
    caret-color: var(--fg);
  }
  .prompt-input::placeholder {
    color: var(--meta);
    -webkit-text-fill-color: var(--meta);
  }
  .prompt-input:focus-visible { outline: 0; }
  @media (max-width: 600px) {
    .prompt-mirror,
    .prompt-input { font-size: 16px; }
  }

  .deck-bar {
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 4px 10px 8px;
  }
  .deck-chip {
    display: flex;
    align-items: center;
    gap: 7px;
    min-width: 0;
    height: 26px;
    padding: 0 8px;
    border: 1px solid transparent;
    border-radius: var(--radius-sm);
    background: none;
    cursor: pointer;
    font-size: 12px;
    transition: background-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  .deck-chip.aim {
    flex: 0 1 auto;
    font-weight: 700;
    color: var(--fg);
  }
  .deck-chip.aim:disabled { opacity: 1; cursor: default; }
  .deck-chip.aim span {
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .deck-chip.model {
    flex: 1 1 auto;
    justify-content: flex-start;
    font-size: 12px;
    color: var(--mute);
  }
  .model-name {
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .deck-ctx {
    flex-shrink: 0;
    font-size: 11px;
    font-weight: 500;
    color: var(--meta);
    padding: 0 4px;
    font-variant-numeric: tabular-nums;
  }
  .deck-ctx.alarm {
    color: var(--rupture);
    font-weight: 600;
  }
  .deck-quota {
    flex-shrink: 0;
    height: 22px;
    padding: 0 6px;
    border: 0;
    border-radius: var(--radius-sm);
    background: var(--recessed);
    font-size: 11px;
    font-weight: 500;
    color: var(--meta);
    font-variant-numeric: tabular-nums;
    cursor: pointer;
    transition: background-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  .deck-quota.alarm {
    color: var(--rupture);
  }
  .deck-quota:hover {
    background: var(--hover);
    color: var(--fg);
  }
  .deck-icon.on {
    color: var(--fg);
    background: var(--recessed);
  }
  .deck-assets {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    height: 26px;
    padding: 0 6px;
    border: 0;
    border-radius: var(--radius-sm);
    background: transparent;
    color: var(--meta);
    font: inherit;
    font-size: 11px;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    cursor: pointer;
    flex-shrink: 0;
  }
  .deck-assets:hover, .deck-assets.on { background: var(--recessed); color: var(--fg); }
  @media (max-width: 380px) {
    .deck-assets span { display: none; }
    .deck-assets { padding: 0 4px; }
  }
  .meter {
    display: inline-flex;
    align-items: flex-end;
    gap: 2px;
    flex-shrink: 0;
  }
  .meter i {
    width: 3px;
    background: var(--rule);
    transition: background-color var(--t-med) var(--ease);
  }
  .meter i:nth-child(1) { height: 4px; }
  .meter i:nth-child(2) { height: 6px; }
  .meter i:nth-child(3) { height: 8px; }
  .meter i:nth-child(4) { height: 10px; }
  .meter i:nth-child(5) { height: 12px; }
  .meter i:nth-child(6) { height: 14px; }
  .meter i.lit { background: var(--fg); }

  .deck-icon {
    display: grid;
    place-items: center;
    width: 26px;
    height: 26px;
    flex-shrink: 0;
    border: 0;
    border-radius: var(--radius-sm);
    background: transparent;
    color: var(--mute);
    font-size: 13px;
    font-weight: 600;
    cursor: pointer;
    transition: background-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  .deck-queue {
    padding: 4px 9px;
    border: 0;
    border-radius: var(--radius-sm);
    background: var(--recessed);
    color: var(--fg);
    font-size: 11.5px;
    font-weight: 600;
    cursor: pointer;
    transition: background-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  @media (hover: hover) {
    .deck-chip:hover:enabled {
      background: var(--hover);
      color: var(--fg);
    }
    .deck-icon:hover:enabled,
    .deck-queue:hover {
      background: var(--hover);
      color: var(--fg);
    }
  }

  /* The ONE circular element in the entire console: iconic TE Orange hardware record/send key */
  .te-action {
    display: grid;
    place-items: center;
    width: var(--round);
    height: var(--round);
    flex-shrink: 0;
    margin-left: 4px;
    padding: 0;
    border: 0;
    border-radius: 50%;
    cursor: pointer;
    color: #FFFFFF;
    background: var(--rupture);
    transition: background-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  .te-action:hover:enabled {
    background: var(--fg);
    color: var(--bg);
  }
  .te-action:disabled {
    opacity: 1;
    background: var(--recessed);
    color: var(--meta);
    border: 1px solid var(--rule);
    cursor: default;
  }
  .te-action.stop {
    background: var(--rupture);
    color: #FFFFFF;
  }
  .te-action::before {
    content: "";
    width: 52%;
    height: 52%;
    background: currentColor;
    mask: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 16 16'%3E%3Cpath d='M8 13.5V3.5M2.75 8.25 8 3l5.25 5.25' fill='none' stroke='black' stroke-width='3' stroke-miterlimit='8'/%3E%3C/svg%3E") center / contain no-repeat;
  }
  .te-action.stop::before {
    width: 34%;
    height: 34%;
    border-radius: 0;
    mask: none;
  }

  .palette {
    position: absolute;
    left: -1px;
    right: -1px;
    bottom: calc(100% + 4px);
    max-height: 260px;
    overflow-y: auto;
    display: flex;
    flex-direction: column;
    padding: 0;
    border: 1px solid var(--rule);
    border-radius: var(--radius-md);
    background: var(--raised);
    z-index: 6;
    animation: drop-in 90ms var(--ease);
  }
  .pal-row {
    display: flex;
    align-items: baseline;
    gap: 12px;
    padding: 6px 10px;
    border: 0;
    border-bottom: 1px solid var(--rule-soft);
    background: none;
    text-align: left;
    cursor: pointer;
    font-size: var(--small);
    transition: background-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  .pal-row:last-child { border-bottom: 0; }
  .pal-row b { font-weight: 700; flex-shrink: 0; }
  .pal-row span { color: var(--meta); overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .pal-row.on { background: var(--fg); color: var(--bg); }

  /* A narrow split needs the same space for model names as a phone. */
  @container (max-width: 520px) {
    .deck-bar { gap: 2px; padding: 0 7px 6px; }
    .deck-chip { padding-inline: 4px; gap: 5px; height: 38px; border: 0; }
    .deck-chip.aim { max-width: 40%; }
    .deck-ctx, .deck-quota, .deck-queue { padding-inline: 4px; }
    .deck-icon { width: 36px; height: 40px; }
    .deck-queue { min-height: 36px; flex: none; }
  }
  /* An existing tab's device is fixed. Keep the picker labelled on Home. */
  @container (max-width: 420px) {
    .deck-chip.aim:disabled { flex: none; }
    .deck-chip.aim:disabled span { display: none; }
    .deck-bar:has(.deck-queue, .deck-quota) :is(.meter, .vendor) { display: none; }
  }
  @container (max-width: 310px) {
    .vendor, .meter, .deck-bar:has(.deck-queue, .deck-quota) .deck-ctx:not(.alarm) { display: none; }
    .deck-icon { width: 32px; }
  }
  .pal-row.on span { color: color-mix(in srgb, var(--bg) 72%, transparent); }
  @media (hover: hover) {
    .pal-row:hover:not(.on) { background: var(--hover); }
  }
</style>
