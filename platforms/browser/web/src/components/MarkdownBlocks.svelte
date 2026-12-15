<script>
  import { untrack } from "svelte";
  import MarkdownBlocks from "./MarkdownBlocks.svelte";
  import Icon from "./Icon.svelte";
  import { orb } from "../lib/store.svelte.js";
  import { fileRef, isWebURL, resolveAssetPath } from "../lib/assets.js";
  import { tableToMarkdown } from "../lib/markdownCopy.js";
  import { base, detectFilePath, isSafeHref } from "../lib/utils.js";

  let { blocks = [], onOpenFile = null, tabId = "" } = $props();
  let copiedKey = $state("");
  let imgUrls = $state({});

  $effect(() => {
    const imgs = (blocks || []).filter(b => b?.type === "image" && b.src);
    if (!imgs.length || !tabId) return;
    const cwd = orb.getTab(tabId)?.cwd || "";
    untrack(() => {
      for (const b of imgs) {
        const resolved = resolveAssetPath(b.src, cwd);
        const ref = fileRef(resolved);
        if (imgUrls[ref]) continue;
        const cached = orb.getCachedImage(ref, 1024);
        if (cached) {
          imgUrls = { ...imgUrls, [ref]: cached };
          continue;
        }
        orb.getImage(tabId, ref, 1024).then(url => {
          if (url) imgUrls = { ...imgUrls, [ref]: url };
        });
      }
    });
  });

  function copyText(text, key) {
    if (!text) return;
    navigator.clipboard?.writeText(text).then(() => {
      copiedKey = key;
      setTimeout(() => {
        if (copiedKey === key) copiedKey = "";
      }, 1200);
    });
  }

  function copyCode(text, key) {
    copyText((text || "").trim(), key);
  }

  function openFileClick(e, filePath) {
    if (!onOpenFile || !filePath) return;
    e.preventDefault();
    e.stopPropagation();
    const splitSide = e.altKey ? (e.shiftKey ? "bottom" : "right") : "";
    onOpenFile(filePath, splitSide);
  }

  function openFileKey(e, filePath) {
    if (e.key === "Enter" || e.key === " ") {
      openFileClick(e, filePath);
    }
  }

  function splitFileTokens(text) {
    if (!onOpenFile || !text) return [{ text, file: null }];
    const parts = [];
    const re = /([^\s()[\]{}<>"',;]+)/g;
    let last = 0;
    let m;
    while ((m = re.exec(text)) !== null) {
      const tok = m[1];
      const trimmed = tok.replace(/[.:!?]+$/, "");
      const file = detectFilePath(trimmed);
      if (file) {
        if (m.index > last) parts.push({ text: text.slice(last, m.index), file: null });
        parts.push({ text: trimmed, file });
        last = m.index + trimmed.length;
      }
    }
    if (last === 0) return [{ text, file: null }];
    if (last < text.length) parts.push({ text: text.slice(last), file: null });
    return parts;
  }
</script>

{#each blocks as b, i}
  {@const indent = b.depth ? `margin-left:${b.depth * 2}ch` : undefined}
  {#if b.type === "h"}
    {#if b.level <= 2}
      <h3 class="md-h3" data-md-level={b.level || 2} style={indent}>
        {#each b.spans || [] as s}
          {@render spanNode(s)}
        {/each}
      </h3>
    {:else}
      <h4 class="md-h4" data-md-level={b.level || 3} style={indent}>
        {#each b.spans || [] as s}
          {@render spanNode(s)}
        {/each}
      </h4>
    {/if}
  {:else if b.type === "li"}
    <div class="md-li" data-md-mark={b.mark || "·"} data-md-depth={b.depth || 0} style={indent}>
      <span class="md-mark" data-no-copy>{b.mark}</span>
      <span class="md-li-body">
        {#each b.spans || [] as s}
          {@render spanNode(s)}
        {/each}
      </span>
    </div>
  {:else if b.type === "quote"}
    <blockquote class="md-quote" style={indent}>
      <MarkdownBlocks blocks={b.blocks || []} {onOpenFile} {tabId} />
    </blockquote>
  {:else if b.type === "code" || b.type === "art"}
    <div class="md-pre-wrap" style={indent}>
      <div class="md-pre-head" data-no-copy>
        <span class="md-lang">{b.lang || (b.type === "art" ? "diagram" : "code")}</span>
        <button class="md-copy" type="button" onclick={() => copyCode(b.text || "", `code:${i}`)}>
          <Icon name={copiedKey === `code:${i}` ? "check" : "copy"} size={12} />
          <span>{copiedKey === `code:${i}` ? "copied" : "copy"}</span>
        </button>
      </div>
      <pre class="md-pre" class:art={b.type === "art"} data-md-lang={b.lang || (b.type === "art" ? "text" : "")}>{b.text}</pre>
    </div>
  {:else if b.type === "table"}
    {@const tRows = b.rows || []}
    <div class="md-table-box" style={indent}>
      <button
        class="md-table-copy"
        type="button"
        data-no-copy
        onclick={() => copyText(tableToMarkdown(tRows), `table:${i}`)}
        title="Copy table as Markdown"
      >
        <Icon name={copiedKey === `table:${i}` ? "check" : "copy"} size={12} />
        <span>{copiedKey === `table:${i}` ? "copied" : "copy"}</span>
      </button>
      <div class="md-table-wrap scroll">
        <table class="md-table">
          <tbody>
            {#each tRows as row, ri}
              <tr>
                {#each row || [] as cell}
                  {#if ri === 0}
                    <th>
                      {#each cell || [] as s}
                        {@render spanNode(s)}
                      {/each}
                    </th>
                  {:else}
                    <td>
                      {#each cell || [] as s}
                        {@render spanNode(s)}
                      {/each}
                    </td>
                  {/if}
                {/each}
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    </div>
  {:else if b.type === "image" && b.src}
    {@const cwd = tabId ? (orb.getTab(tabId)?.cwd || "") : ""}
    {@const resolved = resolveAssetPath(b.src, cwd)}
    {@const ref = fileRef(resolved)}
    {@const srcUrl = imgUrls[ref] || (isWebURL(resolved) ? resolved : "")}
    {@const name = base(resolved) || resolved}
    <figure class="md-figure" style={indent}>
      <button
        type="button"
        class="md-img-btn"
        title={b.text || name}
        onclick={e => {
          if (e.altKey && !isWebURL(resolved) && onOpenFile) {
            onOpenFile(resolved, e.shiftKey ? "bottom" : "right");
          } else if (tabId) {
            orb.openImageViewer(tabId, ref);
          }
        }}
      >
        {#if srcUrl}
          <img src={srcUrl} alt={b.text || name} loading="lazy" />
        {:else}
          <span class="md-img-loading">{name}</span>
        {/if}
      </button>
      <figcaption class="md-figcap">
        <span class="md-fig-label" title={resolved}>{b.text || name}</span>
        {#if !isWebURL(resolved) && onOpenFile}
          <button
            type="button"
            class="md-fig-act"
            onclick={() => onOpenFile(resolved, "right")}
            title="Open side by side"
          >split</button>
        {/if}
      </figcaption>
    </figure>
  {:else if b.type === "rule"}
    <hr class="md-hr" />
  {:else}
    <p class="md-p" style={indent}>
      {#each b.spans || [] as s}
        {@render spanNode(s)}
      {/each}
    </p>
  {/if}
{/each}

{#snippet spanNode(s)}
  {#if s.h && isSafeHref(s.h)}
    <a class="md-link" href={s.h} target="_blank" rel="noreferrer">{@render styledText(s)}</a>
  {:else}
    {@render styledText(s)}
  {/if}
{/snippet}

{#snippet styledText(s)}
  {#if s.c}
    {@const detected = onOpenFile ? detectFilePath(s.t) : null}
    {#if detected}
      <button
        type="button"
        class="md-code md-file-chip"
        title="Open · ⌥Click split right"
        onclick={e => openFileClick(e, detected)}
      ><code>{s.t}</code></button>
    {:else}
      <code class="md-code">{s.t}</code>
    {/if}
  {:else if s.b && s.i}
    <strong><em>{s.t}</em></strong>
  {:else if s.b}
    <strong>{s.t}</strong>
  {:else if s.i}
    <em>{s.t}</em>
  {:else if s.s}
    <s>{s.t}</s>
  {:else if onOpenFile}
    {#each splitFileTokens(s.t) as seg}
      {#if seg.file}
        <span
          class="md-file-link"
          role="button"
          tabindex="0"
          title="Open · ⌥Click split right"
          onclick={e => openFileClick(e, seg.file)}
          onkeydown={e => openFileKey(e, seg.file)}
        >{seg.text}</span>
      {:else}
        {seg.text}
      {/if}
    {/each}
  {:else}
    {s.t}
  {/if}
{/snippet}

<style>
  .md-p { white-space: pre-wrap; margin: 0 0 6px; line-height: 1.62; overflow-wrap: anywhere; word-break: break-word; }
  .md-p:last-child { margin-bottom: 0; }
  .md-h3 { margin: 14px 0 5px; font-size: 17px; font-weight: 600; letter-spacing: -0.025em; }
  .md-h4 { margin: 10px 0 4px; font-size: 15px; font-weight: 600; letter-spacing: -0.015em; }
  .md-li { display: flex; gap: 8px; margin: 2px 0; line-height: 1.58; }
  .md-mark { flex-shrink: 0; min-width: 14px; font-family: var(--font-mono); font-size: 13px; font-weight: 600; color: var(--meta); user-select: none; }
  .md-li-body { flex: 1; min-width: 0; white-space: pre-wrap; }
  .md-quote {
    margin: 8px 0;
    padding: 2px 0 2px 14px;
    color: var(--mute);
    font-style: italic;
  }
  .md-code {
    padding: 1px 5px;
    font-size: 0.91em;
    border-radius: var(--radius-sm);
    background: var(--recessed);
  }
  .md-file-chip,
  .md-file-link {
    border: 0;
    color: inherit;
    font-family: inherit;
    cursor: pointer;
    text-decoration: underline;
    text-decoration-style: dotted;
    text-decoration-color: var(--meta);
    text-underline-offset: 2px;
  }
  @media (hover: hover) {
    .md-file-chip:hover,
    .md-file-link:hover {
      color: var(--fg);
      text-decoration-color: var(--fg);
    }
  }
  .md-pre-wrap {
    margin: 10px 0;
    border-radius: var(--radius-md);
    background: var(--recessed);
    overflow: hidden;
  }
  .md-pre-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 6px 12px 2px;
    color: var(--meta);
    user-select: none;
  }
  .md-lang {
    font-size: 11px;
    font-weight: 500;
    color: var(--meta);
  }
  .md-copy {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    cursor: pointer;
    padding: 1px 6px;
    font-size: 11px;
    font-weight: 500;
    color: var(--meta);
    background: transparent;
    border: 0;
    border-radius: var(--radius-sm);
    transition: background-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  @media (hover: hover) {
    .md-copy:hover { background: var(--hover); color: var(--fg); }
  }
  .md-pre {
    margin: 0;
    padding: 6px 12px 11px;
    overflow-x: auto;
    font-size: 14px;
    line-height: 1.5;
    white-space: pre-wrap;
    tab-size: 4;
  }
  .md-pre.art {
    white-space: pre;
    line-height: 1.25;
  }
  .md-table-box {
    position: relative;
    margin: 12px 0;
  }
  .md-table-copy {
    position: absolute;
    top: 4px;
    right: 4px;
    z-index: 2;
    cursor: pointer;
    padding: 2px 7px;
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--meta);
    background: var(--bg);
    border: 0;
    border-radius: var(--radius-sm);
    opacity: 0;
    user-select: none;
    transition: opacity var(--t-fast) var(--ease), color var(--t-fast) var(--ease), background-color var(--t-fast) var(--ease);
  }
  .md-table-box:hover .md-table-copy,
  .md-table-copy:focus-visible {
    opacity: 1;
  }
  .md-table-copy:hover {
    color: var(--fg);
    background: var(--hover);
  }
  .md-table-wrap {
    overflow-x: auto;
  }
  .md-table {
    width: 100%;
    border-collapse: collapse;
    font-size: var(--small);
  }
  .md-table th, .md-table td {
    padding: 7px 12px 7px 0;
    text-align: left;
    vertical-align: top;
    border-bottom: 1px solid var(--rule-soft);
  }
  .md-table th:last-child, .md-table td:last-child { padding-right: 0; }
  .md-table tr:last-child td { border-bottom: 0; }
  .md-table th {
    font-weight: 600;
    font-size: var(--small);
    color: var(--mute);
    border-bottom: 1px solid var(--rule);
  }
  .md-link {
    color: inherit;
    text-decoration: underline;
    text-decoration-color: var(--rule-strong);
    text-underline-offset: 3px;
    overflow-wrap: anywhere;
    word-break: break-word;
    transition: text-decoration-color var(--t-fast) var(--ease);
  }
  .md-link:hover { text-decoration-color: var(--rupture); }
  .md-hr {
    margin: 12px 0;
    border: 0;
    height: 1px;
    background: var(--rule);
  }
  .md-figure {
    margin: 10px 0 12px;
    display: flex;
    flex-direction: column;
    gap: 5px;
    max-width: 100%;
  }
  .md-img-btn {
    padding: 0;
    border: 1px solid var(--rule-soft);
    background: var(--raised);
    overflow: hidden;
    cursor: zoom-in;
    display: inline-flex;
    align-self: flex-start;
    max-width: 100%;
  }
  .md-img-btn img {
    display: block;
    max-width: 100%;
    max-height: 440px;
    width: auto;
    height: auto;
    object-fit: contain;
  }
  .md-img-loading {
    padding: 18px 20px;
    font-size: 12px;
    color: var(--meta);
  }
  .md-figcap {
    display: flex;
    align-items: center;
    gap: 10px;
    font-size: 11.5px;
    color: var(--meta);
    max-width: 100%;
  }
  .md-fig-label {
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .md-fig-act {
    border: 0;
    padding: 0 4px;
    background: transparent;
    color: var(--meta);
    font: inherit;
    font-size: 11px;
    font-weight: 600;
    cursor: pointer;
    flex-shrink: 0;
  }
  .md-fig-act:hover { color: var(--fg); }
</style>
