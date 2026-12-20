<script module>
  import { orb } from "../lib/store.svelte.js";
  import { createFileDoc } from "../lib/autosave.js";
  import { detectIndent, dirOf, fileMode } from "../lib/editor.js";
  import { listLeaves, parseFileTabId } from "../lib/tiles.js";

  // An open file outlives its pane: switching away and back, or a split moving the pane, finds
  // the same text, the same pending save and the same conflict.
  const files = new Map();

  function sessionKeep(id) {
    const key = `orb.file.unwritten:${id}`;
    return {
      get() {
        try {
          return JSON.parse(sessionStorage.getItem(key) || "null");
        } catch {
          return null;
        }
      },
      set(value) {
        try {
          sessionStorage.setItem(key, JSON.stringify(value));
        } catch {}
      },
      clear() {
        try {
          sessionStorage.removeItem(key);
        } catch {}
      },
    };
  }

  function fileFor(id) {
    if (files.has(id)) return files.get(id);
    // A draft tab restored without its entry still opens as an (empty) draft.
    const parsed = parseFileTabId(id) || {};
    const entry = orb.openFiles.find(f => f.id === id)
      || (/\/?\+new-[a-z0-9]+$/.test(parsed.path || "") ? { ...parsed, draft: true, folder: dirOf(parsed.path) } : parsed);
    const machine = entry.machine || "mitosis";
    const file = createFileDoc({
      fs: {
        list: dir => orb.fsList(machine, dir),
        read: path => orb.fsRead(machine, path),
        write: (path, content, modTime) => orb.fsWrite(machine, path, content, { modTime }),
      },
      path: entry.draft ? "" : entry.path,
      folder: entry.folder || "",
      draft: !!entry.draft,
      name: entry.draft && entry.named ? entry.name : "",
      keep: sessionKeep(id),
      onWrite: doc => orb.updateFile(id, { path: doc.path, name: doc.name, draft: false, named: false }),
    });
    file.machine = machine;
    files.set(id, file);
    return file;
  }

  // The app going to the background writes every open file and draft.
  if (typeof document !== "undefined") {
    const flushAll = () => files.forEach(f => f.flush());
    document.addEventListener("visibilitychange", () => document.hidden && flushAll());
    window.addEventListener("pagehide", flushAll);
  }

  // Each file reopens with the caret where it was left.
  const CARETS = "orb.file.carets";
  function carets() {
    try {
      return JSON.parse(localStorage.getItem(CARETS) || "{}");
    } catch {
      return {};
    }
  }
  function rememberCaret(key, value) {
    const all = carets();
    delete all[key];
    all[key] = value;
    const keys = Object.keys(all);
    for (const k of keys.slice(0, Math.max(0, keys.length - 60))) delete all[k];
    try {
      localStorage.setItem(CARETS, JSON.stringify(all));
    } catch {}
  }
</script>

<script>
  import { onDestroy, untrack } from "svelte";
  import { modKey } from "../lib/keys.js";
  import { tidy } from "../lib/utils.js";
  import Editor from "./Editor.svelte";
  import Icon from "./Icon.svelte";

  let { fileId } = $props();

  // The pane is keyed by its file, so the file is fixed for this instance (the prop already
  // names the next tab while this pane is being destroyed).
  const id = untrack(() => fileId);
  const file = fileFor(id);
  const startedDraft = file.doc.draft;
  let d = $state.raw({ ...file.doc });
  // The file's own indentation, read once from the text it opened with.
  const indentOf = doc => detectIndent(doc.content, doc.name || doc.path);
  let unit = $state(file.doc.loaded ? indentOf(file.doc) : "  ");
  const unsubscribe = file.subscribe(doc => {
    if (doc.loaded && !d.loaded) unit = indentOf(doc);
    d = { ...doc };
  });
  if (!file.doc.loaded && !file.loading) {
    file.loading = true;
    file.load().finally(() => (file.loading = false));
  }

  let editor = $state(null);
  let imgZoom = $state(1);
  let seenRev = file.doc.rev;
  const caretKey = () => (file.doc.draft ? id : `${file.machine}|${file.doc.path}`);
  const caret = carets()[untrack(caretKey)] || null;

  let machine = $derived(file.machine === "mitosis" ? null : orb.getMachine(file.machine));
  let device = $derived(file.machine === "mitosis" ? "shared files" : machine?.self ? "this computer" : machine?.name || "");
  let dir = $derived(d.draft ? d.folder : dirOf(d.path));
  let folder = $derived(tidy(dir || "").split("/").filter(Boolean).pop() || (dir ? tidy(dir) : ""));
  let name = $derived(d.name || d.path.split("/").pop() || "file");
  let mode = $derived(fileMode(d.draft && !d.named ? "draft.md" : name));

  let isImage = $derived(d.mime.startsWith("image/"));
  let isSvg = $derived(d.mime === "image/svg+xml");
  let kind = $derived(
    isImage && (d.binary || isSvg) ? "image"
      : d.mime.startsWith("video/") && d.binary ? "video"
        : d.binary || d.mime.startsWith("audio/") || d.mime === "application/pdf" ? "raw"
          : "text",
  );
  let mediaSrc = $derived(
    d.binary ? `data:${d.mime};base64,${file.doc.content}`
      : isSvg && kind === "image" ? `data:image/svg+xml;charset=utf-8,${encodeURIComponent(file.doc.content)}` : "",
  );
  let failed = $derived(d.failed);

  // The sidebar shows a draft's live name, and marks what is not on disk: a draft with text,
  // or a file that could not be written.
  $effect(() => {
    const fields = {
      dirty: (d.draft && !!d.content.trim()) || d.status === "conflict" || d.status === "error",
      ...(d.draft ? { name: d.name, named: d.named } : {}),
    };
    untrack(() => orb.updateFile(id, fields));
  });

  // Reload replaced the text from disk: the editor takes it as one undoable change.
  $effect(() => {
    if (d.rev !== seenRev) {
      seenRev = d.rev;
      untrack(() => editor?.replace(file.doc.content));
    }
  });

  function onKeydown(e) {
    if ((e.metaKey || e.ctrlKey) && !e.altKey && e.key.toLowerCase() === "s") {
      e.preventDefault();
      file.flush();
    }
  }

  function download() {
    const a = document.createElement("a");
    if (d.binary) a.href = `data:${d.mime || "application/octet-stream"};base64,${file.doc.content}`;
    else {
      a.href = URL.createObjectURL(new Blob([file.doc.content], { type: d.mime || "text/plain;charset=utf-8" }));
      setTimeout(() => URL.revokeObjectURL(a.href), 10000);
    }
    a.download = name;
    a.click();
  }

  async function menu() {
    const options = [{ label: "new file", detail: `in ${folder || device}`, value: "new" }];
    if (!d.draft) options.push({ label: "download", value: "download" });
    if (mediaSrc) options.push({ label: "open in a new tab", value: "open" });
    options.push({ label: "close", value: "close" });
    const picked = await orb.pick(d.draft ? "New file" : name, options);
    if (picked === "new") orb.newFileBeside(id);
    else if (picked === "download") download();
    else if (picked === "open") window.open(mediaSrc, "_blank", "noreferrer");
    else if (picked === "close") orb.closeFileTab(id);
  }

  // Leaving writes the file; an empty draft leaves nothing behind once it is off screen.
  onDestroy(() => {
    unsubscribe();
    if (editor && kind === "text") rememberCaret(caretKey(), editor.caretState());
    file.flush().then(result => {
      if (listLeaves(orb.displayTree).some(l => l.tab === id)) return;
      if (result === "empty") {
        files.delete(id);
        orb.closeFileTab(id);
      } else if (file.doc.status === "saved") files.delete(id);
    });
  });
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<section class="file-pane" onkeydown={onKeydown}>
  <header class="head">
    {#if !orb.wide}
      <button type="button" class="icon press back" onclick={() => orb.focus("")} aria-label="Back">
        <Icon name="chevron-left" size={16} />
      </button>
    {/if}
    <div class="name">
      <h1 title={d.draft ? "" : tidy(d.path)}>{d.draft ? "New file" : name}</h1>
      <span class="where">
        <span class="dev" style:--u={machine?.hue ? `var(--hue${machine.hue})` : undefined}></span>
        <span class="wtext">{[device, folder].filter(Boolean).join(" · ")}</span>
      </span>
    </div>
    <div class="right">
      {#if d.status === "conflict"}
        <span class="status alarm" role="alert">
          changed on {machine?.name || "another device"}:
          <button type="button" class="ink" onclick={() => file.reload()}>reload</button>, or
          <button type="button" class="ink" onclick={() => file.keepMine()}>keep mine</button>
        </span>
      {:else if d.status === "error" && !failed}
        <span class="status alarm" role="alert">{d.error}</span>
      {:else if d.loaded && kind === "text"}
        <span class="status" aria-live="polite">{d.status === "saving" ? "saving" : d.draft ? "draft" : "saved"}</span>
      {/if}
      {#if kind === "image"}
        <span class="seg">
          <button type="button" onclick={() => (imgZoom = Math.max(0.25, +(imgZoom - 0.25).toFixed(2)))} aria-label="Zoom out">−</button>
          <button type="button" onclick={() => (imgZoom = 1)}>{Math.round(imgZoom * 100)}%</button>
          <button type="button" onclick={() => (imgZoom = Math.min(4, +(imgZoom + 0.25).toFixed(2)))} aria-label="Zoom in">+</button>
        </span>
      {/if}
      <button type="button" class="new press" onclick={() => orb.newFileBeside(id)} title="New file ({modKey("N", true)})">+ new</button>
      <button type="button" class="icon press" onclick={menu} aria-label="File options" title="File options">
        <svg width="15" height="15" viewBox="0 0 16 16" fill="currentColor" aria-hidden="true"><circle cx="3" cy="8" r="1.3" /><circle cx="8" cy="8" r="1.3" /><circle cx="13" cy="8" r="1.3" /></svg>
      </button>
    </div>
  </header>

  {#snippet nameLine()}
    {#if startedDraft}
      <div class="name-line">
        {#if d.draft}
          <input
            class="fname"
            value={d.named ? d.name : ""}
            placeholder={d.name}
            oninput={e => file.rename(e.currentTarget.value)}
            onkeydown={e => {
              if (e.key === "Enter" || e.key === "ArrowDown") {
                e.preventDefault();
                editor?.focus();
              }
            }}
            aria-label="File name"
            autocomplete="off"
            autocapitalize="off"
            spellcheck="false"
          />
        {:else}
          <span class="fname">{name}</span>
        {/if}
      </div>
    {/if}
  {/snippet}

  {#if !d.loaded}
    <p class="state">Loading…</p>
  {:else if failed}
    <p class="state alarm">{d.error}</p>
  {:else if kind === "image"}
    <div class="media scroll">
      <button type="button" class="zoom" onclick={() => (imgZoom = imgZoom === 1 ? 2 : 1)} aria-label="Toggle image zoom">
        <img src={mediaSrc} alt={name} style="transform: scale({imgZoom});" />
      </button>
    </div>
  {:else if kind === "video"}
    <div class="media">
      <!-- svelte-ignore a11y_media_has_caption -->
      <video controls playsinline src={mediaSrc}></video>
    </div>
  {:else if kind === "raw" && d.mime === "application/pdf" && d.binary}
    <iframe class="pdf" src={mediaSrc} title={name}></iframe>
  {:else if kind === "raw" && d.mime.startsWith("audio/") && d.binary}
    <div class="media"><audio controls src={mediaSrc}></audio></div>
  {:else if kind === "raw"}
    <div class="state binary">
      <span>Binary file · {d.mime} · {d.size} bytes</span>
      <button type="button" class="btn" onclick={download}><Icon name="download" size={13} /><span>Download</span></button>
    </div>
  {:else}
    {#key mode}
      <Editor
        bind:this={editor}
        text={file.doc.content}
        {mode}
        {unit}
        caret={d.draft ? null : caret}
        autofocus={d.draft || (orb.wide && !matchMedia("(pointer: coarse)").matches)}
        placeholder={d.draft ? "Start writing" : ""}
        label={name}
        head={nameLine}
        onchange={text => file.edit(text)}
      />
    {/key}
  {/if}
</section>

<style>
  .file-pane {
    flex: 1;
    min-width: 0;
    min-height: 0;
    display: flex;
    flex-direction: column;
    height: 100%;
    background: var(--panel);
    color: var(--fg);
  }
  .head {
    display: flex;
    align-items: center;
    gap: 12px;
    height: 52px;
    flex-shrink: 0;
    padding: 0 16px 0 24px;
  }
  .name {
    display: flex;
    align-items: center;
    gap: 12px;
    min-width: 0;
  }
  h1 {
    min-width: 0;
    font-size: var(--titles);
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .where {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    min-width: 0;
    color: var(--meta);
    font-size: 13px;
    white-space: nowrap;
  }
  .wtext { overflow: hidden; text-overflow: ellipsis; }
  .right {
    margin-left: auto;
    display: flex;
    align-items: center;
    gap: 14px;
    flex-shrink: 0;
    min-width: 0;
  }
  .status {
    font-size: var(--secondary);
    color: var(--faint);
    white-space: nowrap;
  }
  .status.alarm {
    color: var(--rupture-ink);
    white-space: normal;
    text-align: right;
  }
  .ink {
    padding: 0;
    border: 0;
    background: none;
    color: inherit;
    font: inherit;
    font-weight: 600;
    text-decoration: underline;
    text-decoration-thickness: 1px;
    text-underline-offset: 3px;
    cursor: pointer;
  }
  .new {
    height: 30px;
    padding: 0 10px;
    border: 0;
    border-radius: var(--r-row);
    background: transparent;
    color: var(--meta);
    font-size: var(--ui);
    white-space: nowrap;
    cursor: pointer;
  }
  .icon {
    display: grid;
    place-items: center;
    width: 30px;
    height: 30px;
    padding: 0;
    border: 0;
    border-radius: var(--r-row);
    background: transparent;
    color: var(--meta);
    cursor: pointer;
  }
  .new:hover, .icon:hover { background: var(--recessed); color: var(--fg); }
  .back { margin-left: -8px; }
  .seg {
    display: inline-flex;
    gap: 2px;
    padding: 2px;
    border-radius: var(--r-row);
    background: var(--recessed);
  }
  .seg button {
    padding: 3px 8px;
    border: 0;
    background: transparent;
    color: var(--mute);
    font: var(--caption) var(--font-mono);
    cursor: pointer;
  }
  .name-line { margin: 0 0 14px; }
  .fname {
    display: block;
    width: 100%;
    padding: 0;
    border: 0;
    outline: none;
    background: transparent;
    color: var(--meta);
    font: 400 13px/1.6 var(--font-mono);
  }
  .fname::placeholder { color: var(--faint); opacity: 1; }
  .fname:focus { color: var(--fg); }
  .fname:focus::placeholder { color: var(--meta); }
  .state {
    padding: 28px 24px;
    font-size: var(--secondary);
    color: var(--faint);
  }
  .state.binary { display: flex; flex-direction: column; align-items: flex-start; gap: 12px; color: var(--meta); }
  .media {
    flex: 1;
    min-height: 0;
    overflow: auto;
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 24px;
    background: var(--raised);
  }
  .zoom { padding: 0; border: 0; background: transparent; cursor: zoom-in; }
  .media img { max-width: 100%; max-height: 100%; border-radius: var(--r-row); transition: transform 120ms var(--ease-out); }
  .media video { max-width: 100%; max-height: 100%; border-radius: var(--r-row); background: #000; }
  .media audio { width: min(460px, 100%); }
  .pdf { flex: 1; width: 100%; min-height: 0; border: 0; background: var(--raised); }
  @media (max-width: 799px) {
    .head { height: auto; min-height: 56px; padding: 8px 8px 8px 12px; gap: 8px; flex-wrap: wrap; }
    .name { flex-direction: column; align-items: flex-start; gap: 0; flex: 1; }
    h1 { max-width: 100%; }
    .where { font-size: var(--caption); }
    .right { gap: 6px; }
    .status.alarm { order: 9; flex-basis: 100%; text-align: left; }
    .right:has(.alarm) { flex-wrap: wrap; flex-basis: 100%; justify-content: flex-end; }
  }
</style>
