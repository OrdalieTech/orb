<script>
  import { orb } from "../lib/store.svelte.js";
  import { parseFileTabId } from "../lib/tiles.js";
  import { tidy } from "../lib/utils.js";

  let { fileId, tileId = "" } = $props();

  let parsed = $derived(parseFileTabId(fileId));
  let isShared = $derived(parsed?.machine === "mitosis");
  let machineObj = $derived(isShared ? null : orb.getMachine(parsed?.machine || ""));
  let isMarkdown = $derived(
    /\.(md|markdown|mdx)$/i.test(parsed?.name || "") || mime === "text/markdown",
  );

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
  let mdMode = $state("preview"); // "preview" | "edit"
  let imgZoom = $state(1);

  let dirty = $derived(!binary && content !== savedContent);
  let isImage = $derived(mime.startsWith("image/"));
  let isVideo = $derived(mime.startsWith("video/"));
  let mediaSrc = $derived(binary ? `data:${mime};base64,${content}` : "");

  $effect(() => {
    orb.setFileDirty(fileId, dirty);
  });

  $effect(() => {
    const p = parsed;
    if (!p) return;
    loadFile(p.machine, p.path);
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
      if (/\.(md|markdown|mdx)$/i.test(path) || mime === "text/markdown") {
        mdMode = "preview";
      }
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
      const res = await orb.fsWrite(parsed.machine, parsed.path, content, {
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
      savedContent = content;
      modTime = res.mod_time || Date.now();
      size = res.size ?? content.length;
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

  // Minimal, safe Markdown block parser for preview (no raw HTML injection).
  function parseMdLines(src) {
    const lines = (src || "").split(/\r?\n/);
    const blocks = [];
    let i = 0;
    while (i < lines.length) {
      const line = lines[i];
      if (line.startsWith("```")) {
        const lang = line.slice(3).trim();
        const code = [];
        i++;
        while (i < lines.length && !lines[i].startsWith("```")) {
          code.push(lines[i]);
          i++;
        }
        blocks.push({ type: "code", lang, text: code.join("\n") });
        i++;
        continue;
      }
      const h = /^(#{1,4})\s+(.*)$/.exec(line);
      if (h) {
        blocks.push({ type: "h", level: h[1].length, text: h[2] });
        i++;
        continue;
      }
      if (/^\s*[-*+]\s+/.test(line)) {
        const items = [];
        while (i < lines.length && /^\s*[-*+]\s+/.test(lines[i])) {
          items.push(lines[i].replace(/^\s*[-*+]\s+/, ""));
          i++;
        }
        blocks.push({ type: "ul", items });
        continue;
      }
      if (/^---+$/.test(line.trim())) {
        blocks.push({ type: "hr" });
        i++;
        continue;
      }
      if (!line.trim()) {
        i++;
        continue;
      }
      const para = [];
      while (i < lines.length && lines[i].trim() && !lines[i].startsWith("#") && !lines[i].startsWith("```") && !/^\s*[-*+]\s+/.test(lines[i])) {
        para.push(lines[i]);
        i++;
      }
      blocks.push({ type: "p", text: para.join(" ") });
    }
    return blocks;
  }

  let mdBlocks = $derived(isMarkdown && mdMode === "preview" ? parseMdLines(content) : []);
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<section class="file-pane" onkeydown={onKeydown}>
  <header class="file-head">
    <div class="file-head-left">
      {#if isShared}
        <span class="shared-badge">mitosis</span>
      {:else}
        <i class="led" style="--hue: var(--hue{machineObj?.hue || 0})"></i>
      {/if}
      <strong class="file-name">{parsed?.name || "file"}</strong>
      {#if dirty}
        <span class="dirty-dot" title="Unsaved changes"></span>
      {/if}
      <span class="file-path">{tidy(parsed?.path || "")}</span>
    </div>

    <div class="file-head-actions">
      {#if isMarkdown && !binary}
        <div class="seg">
          <button type="button" class:on={mdMode === "preview"} onclick={() => (mdMode = "preview")}>Preview</button>
          <button type="button" class:on={mdMode === "edit"} onclick={() => (mdMode = "edit")}>Edit</button>
        </div>
      {/if}
      {#if isImage}
        <div class="seg">
          <button type="button" onclick={() => (imgZoom = Math.max(0.25, +(imgZoom - 0.25).toFixed(2)))}>−</button>
          <button type="button" onclick={() => (imgZoom = 1)}>{Math.round(imgZoom * 100)}%</button>
          <button type="button" onclick={() => (imgZoom = Math.min(4, +(imgZoom + 0.25).toFixed(2)))}>+</button>
        </div>
      {/if}
      {#if dirty && !binary}
        <button type="button" class="btn-save" disabled={saving} onclick={() => saveFile(false)}>
          {saving ? "Saving…" : "Save ⌘S"}
        </button>
      {/if}
      <button type="button" class="btn-subtle" onclick={() => parsed && loadFile(parsed.machine, parsed.path)} title="Reload">
        Reload
      </button>
      {#if orb.isSplit && tileId}
        <button type="button" class="btn-subtle" onclick={() => orb.closeTile(tileId)} title="Close split pane">×</button>
      {/if}
    </div>
  </header>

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
  {:else if isImage && binary}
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
  {:else if binary}
    <div class="file-state">Binary file · {mime} · {size} bytes</div>
  {:else if isMarkdown && mdMode === "preview"}
    <article class="md-preview scroll">
      {#each mdBlocks as b}
        {#if b.type === "h"}
          {#if b.level === 1}<h1>{b.text}</h1>
          {:else if b.level === 2}<h2>{b.text}</h2>
          {:else if b.level === 3}<h3>{b.text}</h3>
          {:else}<h4>{b.text}</h4>{/if}
        {:else if b.type === "code"}
          <pre><code>{b.text}</code></pre>
        {:else if b.type === "ul"}
          <ul>
            {#each b.items as item}
              <li>{item}</li>
            {/each}
          </ul>
        {:else if b.type === "hr"}
          <hr />
        {:else}
          <p>{b.text}</p>
        {/if}
      {/each}
    </article>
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
    padding: 8px 14px;
    border-bottom: 1px solid var(--hair);
    background: var(--well);
    flex-shrink: 0;
  }
  .file-head-left {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }
  .led {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--hue, var(--accent));
    flex-shrink: 0;
  }
  .shared-badge {
    font-family: var(--mono);
    font-size: 9px;
    text-transform: uppercase;
    letter-spacing: 0.08em;
    padding: 1px 6px;
    border-radius: 999px;
    border: 1px solid var(--line);
    color: var(--accent);
    background: var(--bg);
    flex-shrink: 0;
  }
  .file-name {
    font-family: var(--mono);
    font-size: 12px;
    font-weight: 600;
    white-space: nowrap;
  }
  .dirty-dot {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--accent);
    flex-shrink: 0;
  }
  .file-path {
    font-family: var(--mono);
    font-size: 11px;
    color: var(--ink3);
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
  .seg button.on {
    background: var(--ink);
    color: var(--bg);
  }
  .btn-subtle,
  .btn-save {
    font-family: var(--mono);
    font-size: 10px;
    padding: 4px 8px;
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
    font-family: var(--mono);
    font-size: 12.5px;
    line-height: 1.6;
    tab-size: 2;
  }
  .md-preview {
    flex: 1;
    min-height: 0;
    overflow: auto;
    padding: 24px 32px;
    max-width: 780px;
    line-height: 1.65;
    font-size: 14px;
  }
  .md-preview h1,
  .md-preview h2,
  .md-preview h3 {
    font-weight: 600;
    margin: 1.2em 0 0.5em;
  }
  .md-preview h1 { font-size: 1.45em; }
  .md-preview h2 { font-size: 1.2em; }
  .md-preview pre {
    background: var(--well);
    border: 1px solid var(--hair);
    border-radius: 6px;
    padding: 12px 14px;
    overflow: auto;
    font-family: var(--mono);
    font-size: 12px;
  }
  .md-preview ul {
    padding-left: 20px;
  }
  .md-preview hr {
    border: 0;
    border-top: 1px solid var(--hair);
    margin: 16px 0;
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
</style>
