<script>
  import { untrack } from "svelte";
  import { orb } from "../lib/store.svelte.js";
  import { parseFileTabId } from "../lib/tiles.js";
  import { tidy } from "../lib/utils.js";
  import Icon from "./Icon.svelte";

  let { fileId } = $props();

  let parsed = $derived(parseFileTabId(fileId));

  let loading = $state(true);
  let saving = $state(false);
  let error = $state("");
  let conflict = $state(false);
  let content = $state("");
  let savedContent = $state("");
  let modTime = $state(0);
  let binary = $state(false);
  let mime = $state("text/plain");
  let size = $state(0);
  let imgZoom = $state(1);

  let dirty = $derived(!binary && content !== savedContent);
  let isImage = $derived(mime.startsWith("image/"));
  let isVideo = $derived(mime.startsWith("video/"));
  let isAudio = $derived(mime.startsWith("audio/"));
  let isPdf = $derived(mime === "application/pdf");
  let isSvg = $derived(mime === "image/svg+xml");
  let kind = $derived(
    isImage && (binary || isSvg)
      ? "image"
      : isVideo && binary
        ? "video"
        : binary || isAudio || isPdf
          ? "raw"
          : "text",
  );
  let showHeader = $derived(dirty || conflict || !!error || kind !== "text");
  let mediaSrc = $derived(
    binary
      ? `data:${mime};base64,${content}`
      : isSvg
        ? `data:image/svg+xml;charset=utf-8,${encodeURIComponent(content)}`
        : "",
  );

  function downloadFile() {
    if (!parsed) return;
    const a = document.createElement("a");
    if (binary) {
      a.href = `data:${mime || "application/octet-stream"};base64,${content}`;
    } else {
      const blob = new Blob([content], { type: mime || "text/plain;charset=utf-8" });
      a.href = URL.createObjectURL(blob);
      setTimeout(() => URL.revokeObjectURL(a.href), 10000);
    }
    a.download = parsed.name || "file";
    a.click();
  }

  $effect(() => {
    if (loading) return;
    const draft = dirty ? { content, savedContent, modTime, mime, size, conflict } : null;
    untrack(() => orb.setFileDraft(fileId, draft));
  });

  $effect(() => {
    const p = parsed;
    if (!p) return;
    const draft = orb.fileDrafts.get(fileId);
    if (draft) {
      ({ content, savedContent, modTime, mime, size, conflict } = draft);
      loading = false;
    } else loadFile(p.machine, p.path);
  });

  async function loadFile(machine, path) {
    loading = true;
    error = "";
    conflict = false;
    try {
      const res = await orb.fsRead(machine, path);
      if (res?.error) {
        error = res.error === "not_found" ? "File not found" : res.error;
        loading = false;
        return;
      }
      content = res.content ?? "";
      savedContent = content;
      modTime = res.mod_time || 0;
      binary = !!res.binary;
      mime = res.mime || "text/plain";
      size = res.size || 0;
      imgZoom = 1;
    } catch (err) {
      error = err?.message || "Failed to load file";
    } finally {
      loading = false;
    }
  }

  async function saveFile(force = false) {
    if (!parsed || binary || saving) return;
    saving = true;
    error = "";
    conflict = false;
    try {
      const written = content;
      const res = await orb.fsWrite(parsed.machine, parsed.path, written, {
        binary: false,
        modTime: force ? 0 : modTime,
      });
      if (res?.error === "conflict") {
        conflict = true;
        saving = false;
        return;
      }
      if (res?.error) {
        error = res.error;
        saving = false;
        return;
      }
      savedContent = written;
      modTime = res.mod_time || Date.now();
      size = res.size ?? written.length;
      orb.showToast(`Saved ${parsed.name}`);
    } catch (err) {
      if (err?.message?.includes("conflict")) {
        conflict = true;
      } else {
        error = err?.message || "Save failed";
      }
    } finally {
      saving = false;
    }
  }

  function onKeydown(e) {
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "s") {
      e.preventDefault();
      if (dirty || conflict) saveFile(false);
    }
  }
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<section class="file-pane" onkeydown={onKeydown}>
  {#if showHeader}
    <header class="file-head">
      <div class="file-head-left">
        <span class="file-path">{tidy(parsed?.path || parsed?.name || "file")}</span>
        {#if dirty}
          <span class="dirty-dot" title="Unsaved changes">•</span>
        {/if}
      </div>

      <div class="file-head-actions">
        {#if dirty && !binary}
          <button type="button" class="btn-save" disabled={saving} onclick={() => saveFile(false)}>
            {saving ? "Saving…" : "Save ⌘S"}
          </button>
        {/if}
        {#if kind === "image"}
          <div class="seg">
            <button type="button" onclick={() => (imgZoom = Math.max(0.25, +(imgZoom - 0.25).toFixed(2)))}>−</button>
            <button type="button" onclick={() => (imgZoom = 1)}>{Math.round(imgZoom * 100)}%</button>
            <button type="button" onclick={() => (imgZoom = Math.min(4, +(imgZoom + 0.25).toFixed(2)))}>+</button>
          </div>
        {/if}
        {#if !loading && !error}
          {#if mediaSrc}
            <a class="btn-icon" href={mediaSrc} target="_blank" rel="noreferrer" title="Open in new tab" aria-label="Open in new tab">
              <Icon name="external" size={13} />
            </a>
          {/if}
          <button type="button" class="btn-icon" onclick={downloadFile} title="Download file" aria-label="Download file">
            <Icon name="download" size={13} />
          </button>
        {/if}
      </div>
    </header>
  {/if}

  {#if conflict}
    <div class="conflict-bar" role="alert">
      <span>File changed on disk since you opened it.</span>
      <div class="conflict-actions">
        <button type="button" class="btn-subtle" onclick={() => parsed && loadFile(parsed.machine, parsed.path)}>Reload</button>
        <button type="button" class="btn-save" onclick={() => saveFile(true)}>Overwrite</button>
      </div>
    </div>
  {/if}

  {#if error}
    <div class="file-state error">{error}</div>
  {:else if loading}
    <div class="file-state">Loading…</div>
  {:else if isImage && (binary || isSvg)}
    <div class="media-stage scroll">
      <button type="button" class="img-zoom-btn" onclick={() => (imgZoom = imgZoom === 1 ? 2 : 1)} aria-label="Toggle image zoom">
        <img
          src={mediaSrc}
          alt={parsed?.name || "image"}
          style="transform: scale({imgZoom}); transform-origin: center center;"
        />
      </button>
    </div>
  {:else if isVideo && binary}
    <div class="media-stage">
      <!-- svelte-ignore a11y_media_has_caption -->
      <video controls playsinline src={mediaSrc}></video>
    </div>
  {:else if isAudio && binary}
    <div class="media-stage">
      <audio controls src={mediaSrc}></audio>
    </div>
  {:else if isPdf && binary}
    <iframe class="pdf-frame" src={mediaSrc} title={parsed?.name || "PDF"}></iframe>
  {:else if binary}
    <div class="file-state binary-state">
      <span>Binary file · {mime} · {size} bytes</span>
      <button type="button" class="btn-download" onclick={downloadFile}>
        <Icon name="download" size={13} />
        <span>Download</span>
      </button>
    </div>
  {:else}
    <textarea
      class="code-editor scroll"
      bind:value={content}
      spellcheck="false"
      aria-label={parsed?.name || "File editor"}
    ></textarea>
  {/if}
</section>

<style>
  .file-pane {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
    background: var(--bg);
    color: var(--ink);
  }
  .file-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    height: 32px;
    padding: 0 14px;
    border-bottom: 1px solid var(--hair);
    background: var(--well);
    flex-shrink: 0;
  }
  .file-head-left {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
  }
  .dirty-dot {
    color: var(--accent);
    font-size: 13px;
    line-height: 1;
    flex-shrink: 0;
  }
  .file-path {
    font-family: var(--mono);
    font-size: 11.5px;
    color: var(--ink2);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .file-head-actions {
    display: flex;
    align-items: center;
    gap: 6px;
    flex-shrink: 0;
  }
  .seg {
    display: inline-flex;
    border: 1px solid var(--line);
    border-radius: 4px;
    overflow: hidden;
  }
  .seg button {
    font-family: var(--mono);
    font-size: 10px;
    padding: 3px 8px;
    background: transparent;
    color: var(--ink2);
    border: 0;
    cursor: pointer;
  }
  .btn-subtle,
  .btn-save {
    font-family: var(--mono);
    font-size: 10px;
    padding: 3px 8px;
    border-radius: 4px;
    border: 1px solid var(--line);
    background: var(--bg);
    color: var(--ink2);
    cursor: pointer;
  }
  .btn-save {
    border-color: var(--accent);
    color: var(--accent);
    font-weight: 600;
  }
  .btn-save:hover {
    background: var(--accent);
    color: #fff;
  }
  .conflict-bar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 8px 14px;
    background: color-mix(in srgb, var(--accent) 12%, var(--well));
    border-bottom: 1px solid var(--accent);
    font-family: var(--mono);
    font-size: 11px;
  }
  .conflict-actions {
    display: flex;
    gap: 6px;
  }
  .file-state {
    padding: 24px;
    font-family: var(--mono);
    font-size: 12px;
    color: var(--ink3);
  }
  .file-state.error {
    color: var(--err, #d93829);
  }
  .code-editor {
    flex: 1;
    width: 100%;
    min-height: 0;
    border: 0;
    outline: 0;
    resize: none;
    padding: 16px 20px;
    background: var(--bg);
    color: var(--ink);
    font-family: var(--font-mono);
    font-size: 14px;
    line-height: 1.5;
    tab-size: 2;
  }
  .media-stage {
    flex: 1;
    min-height: 0;
    overflow: auto;
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 24px;
    background: var(--well);
  }
  .img-zoom-btn {
    border: 0;
    padding: 0;
    background: transparent;
    cursor: zoom-in;
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }
  .media-stage img {
    max-width: 100%;
    max-height: 100%;
    border-radius: 4px;
    cursor: zoom-in;
    transition: transform 0.12s ease;
  }
  .media-stage video {
    max-width: 100%;
    max-height: 100%;
    border-radius: 6px;
    background: #000;
  }
  .media-stage audio {
    width: min(460px, 100%);
  }
  .pdf-frame {
    flex: 1;
    width: 100%;
    min-height: 0;
    border: 0;
    background: var(--well);
  }
  .binary-state {
    flex-direction: column;
    gap: 12px;
  }
  .btn-icon {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 24px;
    height: 24px;
    border: 0;
    border-radius: 5px;
    background: transparent;
    color: var(--mute);
    cursor: pointer;
    text-decoration: none;
  }
  .btn-icon:hover {
    background: var(--hover);
    color: var(--fg);
  }
  .btn-download {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 6px 12px;
    border: 0;
    border-radius: 6px;
    background: var(--chip);
    color: var(--fg);
    font-size: 12.5px;
    cursor: pointer;
  }
  .btn-download:hover {
    background: var(--hover);
  }
</style>
