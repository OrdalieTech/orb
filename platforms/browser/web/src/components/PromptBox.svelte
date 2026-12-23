<script>
  import { onDestroy, untrack } from "svelte";
  import { orb } from "../lib/store.svelte.js";
  import { extractTransferFiles, HOME_COMMANDS, isExternalFileTransfer } from "../lib/utils.js";
  import { modKey } from "../lib/keys.js";
  import { touchFirst } from "../lib/orderHold.js";
  import Icon from "./Icon.svelte";
  import Dial from "./Dial.svelte";
  import Orbits from "./Orbits.svelte";
  import { contextOf, instrumentOf, levelBars, planShare } from "../lib/conversation.js";
  import { modelName } from "../lib/settings.js";

  let {
    tab = null, // null = Home prompt
    tileId = "",
    assetsCount = 0,
    assetsOpen = false,
    onToggleAssets = null,
    onSent = () => {},
    onTab = null, // New: ⇥ walks the route's stops
    onEmptyEnter = null, // New: ⏎ on an empty line opens the current stop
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

  let targetPeer = $derived(tab ? tab.peer : aim.machine?.id || orb.state.self);
  let previousPeer;
  $effect(() => {
    if (!tab && previousPeer && previousPeer !== targetPeer && attachments.length) {
      clearAttachments();
      orb.showToast("Device changed. Reattach files for this device.");
    }
    previousPeer = targetPeer;
  });
  let homePlaceholder = $derived.by(() => {
    if (unavailable) return `${aim.machine.name} is unavailable`;
    return "Message, or / for commands";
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

  const stopRun = () => orb.send({ do: "abort", tab: tab.id });

  async function submit(mode = "send") {
    if (unavailable) return orb.showToast("Choose an online device to send this draft.");
    const raw = textarea?.value ?? draft;
    const text = raw.trim();
    const ready = attachments.filter(a => a.path && !a.uploading && !a.error);
    const hasReady = ready.length > 0;
    // The send key on an empty box stops a running turn; an empty Enter has nothing to do.
    if (tab?.busy && !text && !hasReady && mode === "stop") {
      stopRun();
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
    // A queued message waits in the dock, so the log stays where it is read.
    onSent(tab?.busy && mode === "queue" ? "queue" : "send");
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
      if (e.key === "ArrowUp" || e.key === "ArrowDown") {
        e.preventDefault();
        orb.stepActivity(e.key === "ArrowDown" ? 1 : -1);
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

    // While a run is under way Enter steers it (lands after the current step), the default
    // (owner, 2026-12-21); ⌘/Ctrl/Alt+Enter queues for when it ends.
    if (e.key === "Enter" && (e.altKey || e.ctrlKey || e.metaKey) && !e.isComposing) {
      e.preventDefault();
      submit(tab?.busy ? "queue" : "send");
      return;
    }
    if (e.key === "Tab" && !e.shiftKey && !e.ctrlKey && !e.metaKey && !e.altKey && onTab) {
      e.preventDefault();
      onTab(1);
      return;
    }
    if (e.key === "Enter" && !e.shiftKey && !e.isComposing) {
      e.preventDefault();
      if (!draft.trim() && !attachments.some(a => a.path) && onEmptyEnter) onEmptyEnter();
      else submit("send");
    }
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
  // Nothing typed while the agent works, or its turn waits on background work: the key stops it.
  let stops = $derived(tab?.busy && !canSend);
  const touch = touchFirst();
  // A draft typed during a run on a touch screen: its keys (stop, queue, steer) take the instruments' room.
  let steering = $derived(touch && busy && canSend);
  let hasText = $derived(draft.trim().length > 0);
  let hasReadyAttachments = $derived(attachments.some(a => a.path && !a.uploading && !a.error));
  let canSend = $derived(hasText || hasReadyAttachments);

  // The instruments in the foot: where it runs, the model and its reasoning, the context in use
  // and the plan's windows.
  let whereMachine = $derived(tab ? orb.getMachine(tab.peer) : null);
  let whereEntry = $derived(tab ? (orb.home.entries || []).find(e => e.tab === tab.id) : null);
  let whereName = $derived(whereEntry?.where || (whereMachine?.self ? whereMachine.name || "this tab" : whereMachine?.name || tab?.where || ""));
  let whereHue = $derived(whereEntry?.hue ?? whereMachine?.hue ?? 0);
  let whereFolder = $derived(whereEntry?.folder || (tab?.cwd || "").split(/[\\/]/).filter(Boolean).pop() || "");
  let bars = $derived(tab ? levelBars(tab.levels, tab.thinking) : { count: 0, lit: 0 });
  let ctx = $derived(contextOf(tab));
  // The model's provider's plan, else its week's spend (docs/DESIGN.md, Plan or spend).
  let inst = $derived.by(() => {
    void orb.aimVersion;
    void orb.defaultsByPeer;
    return instrumentOf(orb, tab);
  });
  let usage = $derived(inst?.usage || null);
  let plan = $derived(planShare(usage));

</script>

<form
  class="composer"
  class:dragging
  data-prompt-key={tabKey}
  onsubmit={e => { e.preventDefault(); submit(stops ? "stop" : "send"); }}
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
          <button type="button" class="attach-x" aria-label="Remove {att.name}" onclick={() => removeAttachment(att.id)}>
            <Icon name="x" size={10} />
          </button>
        </div>
      {/each}
    </div>
  {/if}

  <div class="field">
    <div class="prompt-mirror" bind:this={mirrorEl} aria-hidden="true">{@html highlightDraft(draft)}</div>
    <textarea
      bind:this={textarea}
      class="prompt-input scroll"
      rows="1"
      maxlength="16384"
      bind:value={draft}
      oninput={e => { onInput(e); syncScroll(); }}
      onscroll={syncScroll}
      onkeyup={onKeyUp}
      onkeydown={onKeyDown}
      onpaste={onPaste}
      placeholder={tab ? (busy ? (touchFirst() ? "Steer, or queue a message" : `Steer, or ${modKey("⏎")} to queue`) : "Message, or / for commands") : homePlaceholder}
      aria-label="Message"
    ></textarea>
  </div>

  <div class="foot">
    <input
      bind:this={fileInput}
      type="file"
      multiple
      hidden
      onchange={e => { handleFiles(e.currentTarget.files); e.currentTarget.value = ""; }}
    />
    <button type="button" class="ico press" onclick={() => fileInput?.click()} disabled={uploading || unavailable} title="Attach files, or drop them here" aria-label="Attach">
      {#if uploading}<span class="sig-loader" aria-hidden="true"><i></i><i></i><i></i><i></i></span>{:else}<svg width="15" height="15" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" aria-hidden="true"><path d="M8 3v10M3 8h10" /></svg>{/if}
    </button>
    {#if onTab}
      <span class="hint"><span class="key">⇥</span>next stop</span>
    {:else if tab}
      <button type="button" class="chip where press" onclick={() => (tab.remote ? (orb.explorerPeer = tab.peer) : orb.openDeviceMenu(orb.getMachine(tab.peer)))} title={[whereName, tab.cwd].filter(Boolean).join(" · ")}>
        <span class="dev" style:--u={whereHue ? `var(--hue${whereHue})` : undefined}></span>
        <span class="ctext">{[whereName, whereFolder].filter(Boolean).join(" · ")}</span>
      </button>
      {#if assetsCount > 0 && onToggleAssets}
        <button type="button" class="ico press" class:on={assetsOpen} onclick={onToggleAssets} title="Media and files in this conversation" aria-pressed={assetsOpen} aria-label={`Assets (${assetsCount})`}>
          <Icon name="image" size={14} /><span class="num">{assetsCount}</span>
        </button>
      {/if}
      {#if tab.remote}
        <button type="button" class="ico press" class:on={orb.terminalTab === tab.id} onclick={() => orb.toggleTerminal(tab.id)} title="Terminal (Alt+J)" aria-label="Terminal">
          <Icon name="terminal" size={14} />
        </button>
      {/if}
    {/if}

    <div class="right">
      {#if tab}
        <button type="button" class="chip model press" onclick={e => orb.openModelDeck(tab, { anchor: e.currentTarget })} title="Model and reasoning">
          <span class="mname">{modelName(tab.model, tab.models) || "model"}</span>
          {#if bars.count > 0}
            <span class="lvl" aria-label="reasoning {tab.thinking || ''}">
              {#each Array(bars.count) as _, i}<i class:on={i < bars.lit} style:height="{4 + i * (bars.count > 1 ? 9 / (bars.count - 1) : 0)}px"></i>{/each}
            </span>
          {/if}
        </button>
        {#if !steering}
        <button type="button" class="chip ctx press" onclick={() => orb.toggleUsage(true)} title={ctx ? `Context ${Math.round(ctx.value * 100)}%${ctx.used && ctx.of ? `, ${ctx.used} of ${ctx.of} tokens` : ""}` : "Context"}>
          <Dial value={ctx ? ctx.value : null} size={15} />
          {#if ctx}<span class="num">{Math.round(ctx.value * 100)}%</span>{/if}
        </button>
        {/if}
      {/if}
      {#if steering}
        <button type="button" class="ico press" onclick={stopRun} title="Stop" aria-label="Stop"><svg width="11" height="11" viewBox="0 0 10 10" aria-hidden="true"><rect width="10" height="10" rx="1.5" fill="currentColor" /></svg></button>
        <!-- No ⌘ on a touch screen: queueing gets its own key there. -->
        <button type="button" class="chip press" onclick={() => submit("queue")} title="Queue: sends when this run ends">queue</button>
      {:else if plan}
        <button type="button" class="chip plan press" onclick={() => orb.toggleUsage(true)} title="Usage">
          <Orbits windows={usage.windows} w={26} h={14} />
          <span class="num">{plan.pct}%</span>
        </button>
      {:else if inst?.spend}
        <button type="button" class="chip spend press" onclick={() => orb.toggleUsage(true)} title={inst.label} aria-label={inst.label}>
          <span class="num">{inst.text}</span>
        </button>
      {/if}
      <button
        type="submit"
        class="send press"
        class:off={!stops && !canSend}
        class:word={busy && canSend}
        disabled={unavailable || (!canSend && !stops)}
        aria-label={stops ? "Stop" : busy ? "Steer" : "Send"}
        title={stops ? "Stop (esc)" : busy ? `Steer it now (Enter), queue for when this run ends (${modKey("⏎")})` : "Send (Enter, Shift+Enter for a new line)"}
      >
        {#if stops}
          <svg width="11" height="11" viewBox="0 0 10 10" aria-hidden="true"><rect width="10" height="10" rx="1.5" fill="currentColor" /></svg>
        {:else if busy}
          <span class="sendword">steer</span>
        {:else}
          <svg width="13" height="13" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true"><path d="M8 13V3M3.5 7.5 8 3l4.5 4.5" /></svg>
        {/if}
      </button>
    </div>
  </div>
</form>

<style>
  .composer {
    position: relative;
    flex-shrink: 0;
    width: 100%;
    margin: 0;
    padding: 14px 12px 10px 16px;
    border-radius: var(--r-box);
    background: var(--float);
    container-type: inline-size;
  }
  .composer.dragging { background: var(--float-hover); }
  .field { position: relative; min-width: 0; }
  .prompt-mirror,
  .prompt-input {
    display: block;
    width: 100%;
    min-height: 1.6em;
    max-height: min(14lh, 30dvh);
    padding: 0;
    border: 0;
    font-family: var(--font-human);
    font-size: var(--message);
    line-height: 1.6;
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
  .prompt-mirror :global(.hl-b) { color: var(--fg); font-weight: 600; }
  .prompt-mirror :global(.hl-i) { font-style: italic; color: var(--fg); }
  .prompt-mirror :global(.hl-s) { text-decoration: line-through; color: var(--meta); }
  .prompt-mirror :global(.hl-code) { color: var(--fg); background: var(--recessed); border-radius: var(--r); }
  .prompt-mirror :global(.hl-h) { color: var(--fg); font-weight: 600; }
  .prompt-mirror :global(.hl-q) { color: var(--meta); }
  .prompt-mirror :global(.hl-cmd),
  .prompt-mirror :global(.hl-tok) { color: var(--amber); }
  .prompt-input {
    position: relative;
    z-index: 1;
    field-sizing: content;
    resize: none;
    background: transparent;
    color: transparent;
    -webkit-text-fill-color: transparent;
    caret-color: var(--amber);
  }
  .prompt-input::placeholder {
    color: var(--faint);
    -webkit-text-fill-color: var(--faint);
  }
  .prompt-input:focus-visible { outline: 0; }
  .foot {
    display: flex;
    align-items: center;
    gap: 4px;
    margin: 10px 0 0 -6px;
    min-width: 0;
  }
  .right {
    margin-left: auto;
    display: flex;
    align-items: center;
    gap: 2px;
    min-width: 0;
  }
  .hint {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    margin-left: 4px;
    font-size: var(--secondary);
    color: var(--faint);
    white-space: nowrap;
  }
  .hint .key { background: var(--float-hover); }
  .ico {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 5px;
    height: 30px;
    min-width: 30px;
    padding: 0 6px;
    border: 0;
    border-radius: var(--r-row);
    background: transparent;
    color: var(--meta);
    font-size: var(--caption);
    cursor: pointer;
  }
  .ico:hover:enabled, .ico.on { color: var(--fg); background: var(--float-hover); }
  .chip {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    height: 30px;
    min-width: 0;
    padding: 0 9px;
    border: 0;
    border-radius: var(--r-row);
    background: transparent;
    color: var(--mute);
    font-size: 13px;
    white-space: nowrap;
    cursor: pointer;
  }
  .chip:hover { background: var(--float-hover); color: var(--fg); }
  .chip .num { font-size: 12.5px; }
  .chip.ctx, .chip.plan, .chip.spend { color: var(--meta); }
  .chip.spend .num { font-weight: 300; }
  .where { flex-shrink: 1; }
  .ctext, .mname { min-width: 0; overflow: hidden; text-overflow: ellipsis; }
  .mname { max-width: 220px; }
  .lvl { display: inline-flex; align-items: flex-end; gap: 2px; height: 13px; }
  .lvl i { display: block; width: 3px; background: var(--track); }
  .lvl i.on { background: var(--fg); }
  .send {
    display: grid;
    place-items: center;
    flex-shrink: 0;
    width: 34px;
    height: 34px;
    margin-left: 6px;
    padding: 0;
    border: 0;
    border-radius: var(--r-row);
    background: var(--fg);
    color: var(--panel);
    cursor: pointer;
  }
  .send:disabled, .send.off { opacity: 0.3; }
  /* While a run is under way the send key reads steer. */
  .send.word { width: auto; padding: 0 12px; }
  .sendword { font: 500 13px var(--font-human); }

  .attach-strip {
    display: flex;
    flex-wrap: wrap;
    gap: 2px;
    margin: -4px 0 10px -4px;
  }
  .attach-chip {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    max-width: 240px;
    height: 32px;
    padding: 0 4px 0 6px;
    border-radius: var(--r-row);
    background: var(--float-hover);
    font-size: var(--caption);
    color: var(--fg);
  }
  .attach-chip.err { color: var(--rupture-ink); }
  .attach-thumb { width: 24px; height: 24px; border-radius: var(--r); object-fit: cover; flex-shrink: 0; }
  .attach-name { min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .attach-x {
    display: grid;
    place-items: center;
    width: 22px;
    height: 22px;
    flex-shrink: 0;
    padding: 0;
    border: 0;
    border-radius: var(--r-seg);
    background: none;
    color: var(--meta);
    cursor: pointer;
  }
  .attach-x:hover { background: var(--sunk); color: var(--fg); }

  .palette {
    position: absolute;
    left: 0;
    right: 0;
    bottom: calc(100% + 6px);
    max-height: 280px;
    overflow-y: auto;
    display: flex;
    flex-direction: column;
    gap: 2px;
    padding: 4px;
    border-radius: var(--r-box);
    background: var(--float);
    box-shadow: var(--shadow-panel);
    z-index: 6;
    transform-origin: bottom left;
    animation: menu-in 160ms var(--ease-out);
  }
  .pal-row {
    display: flex;
    align-items: baseline;
    gap: 14px;
    min-height: 32px;
    padding: 6px 12px;
    border: 0;
    border-radius: var(--r-row);
    background: transparent;
    text-align: left;
    cursor: pointer;
    font-size: var(--ui);
  }
  .pal-row b { font: 500 13px var(--font-mono); flex-shrink: 0; color: var(--fg); }
  .pal-row span { color: var(--meta); overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .pal-row.on { background: var(--float-hover); }
  @media (hover: hover) {
    .pal-row:hover:not(.on) { background: var(--float-hover); }
  }
  @container (max-width: 560px) {
    .where { display: none; }
    .hint { display: none; }
    .mname { max-width: 110px; }
    .chip { padding: 0 6px; gap: 6px; }
  }
  @container (max-width: 420px) {
    .foot { gap: 0; }
    .ico { min-width: 28px; padding: 0 4px; }
    .ico .num { display: none; }
    .chip { padding: 0 4px; gap: 4px; }
    .chip .num { font-size: 12px; }
    .mname { max-width: 110px; }
    .right { gap: 0; }
    .send { margin-left: 4px; }
  }
  /* The dials and rings still tell the level without their figures. */
  @container (max-width: 350px) {
    .chip:not(.spend) .num { display: none; }
  }
  @container (max-width: 280px) {
    .chip.plan, .chip.spend { display: none; }
  }
  @media (max-width: 799px) {
    .composer { padding: 12px 10px 8px 14px; }
  }
  /* iOS WebKit zooms the page into any field under 16px when it takes focus. */
  @supports (-webkit-touch-callout: none) {
    @media (max-width: 799px) {
      .prompt-mirror, .prompt-input { font-size: 16px; }
    }
  }
</style>
