<script>
  import { untrack } from "svelte";
  import MarkdownBlocks from "./MarkdownBlocks.svelte";
  import Icon from "./Icon.svelte";
  import { orb } from "../lib/store.svelte.js";
  import { fileRef, isWebURL, resolveAssetPath } from "../lib/assets.js";
  import { tableToMarkdown } from "../lib/markdownCopy.js";
  import { base, detectFilePath, isSafeHref, numericColumns } from "../lib/utils.js";
  import { highlight, syntaxLang } from "../lib/syntax.js";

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
          <span>{copiedKey === `code:${i}` ? "copied" : "copy"}</span>
        </button>
      </div>
      {#if b.type === "code" && syntaxLang(b.lang)}
        <pre class="md-pre" data-md-lang={b.lang}>{#each highlight(b.text, b.lang) as run}{#if run.c}<span class="syn-{run.c}">{run.t}</span>{:else}{run.t}{/if}{/each}</pre>
      {:else}
        <pre class="md-pre" class:art={b.type === "art"} data-md-lang={b.lang || (b.type === "art" ? "text" : "")}>{b.text}</pre>
      {/if}
    </div>
  {:else if b.type === "table"}
    {@const tRows = b.rows || []}
    {@const nCols = numericColumns(tRows)}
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
                {#each row || [] as cell, ci}
                  {#if ri === 0}
                    <th class:n={nCols[ci]}>
                      {#each cell || [] as s}
                        {@render spanNode(s)}
                      {/each}
                    </th>
                  {:else}
                    <td class:n={nCols[ci]}>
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
  .md-p { white-space: pre-wrap; margin: 0 0 14px; max-width: 70ch; line-height: 1.7; overflow-wrap: anywhere; word-break: break-word; }
  .md-p:last-child { margin-bottom: 0; }
  .md-h3 { margin: 6px 0 8px; font-size: 17px; font-weight: 600; }
  .md-h4 { margin: 4px 0 6px; font-size: var(--prose); font-weight: 600; }
  .md-li { display: flex; gap: 8px; margin: 2px 0; line-height: 1.7; max-width: 70ch; }
  .md-mark { flex-shrink: 0; min-width: 14px; font-family: var(--font-mono); font-size: 13px; color: var(--faint); user-select: none; }
  .md-li-body { flex: 1; min-width: 0; white-space: pre-wrap; }
  .md-quote {
    margin: 8px 0;
    padding: 8px 14px;
    border-radius: var(--r-row);
    background: var(--raised);
    color: var(--mute);
  }
  .md-code {
    padding: 1px 5px;
    font-family: var(--font-mono);
    font-size: 0.87em;
    border-radius: var(--r-row);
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
    text-decoration-color: var(--faint);
    text-underline-offset: 3px;
  }
  @media (hover: hover) {
    .md-file-chip:hover,
    .md-file-link:hover {
      color: var(--fg);
      text-decoration-color: var(--fg);
    }
  }
  .md-pre-wrap {
    border-radius: var(--r-row);
    background: var(--code-bg);
    overflow: hidden;
  }
  .md-pre-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    height: 32px;
    padding: 0 8px 0 14px;
    color: var(--meta);
    user-select: none;
  }
  .md-lang { font: var(--caption) var(--font-mono); color: var(--meta); }
  .md-copy {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    height: 22px;
    cursor: pointer;
    padding: 0 6px;
    font: var(--caption) var(--font-mono);
    color: var(--meta);
    background: transparent;
    border: 0;
    border-radius: var(--r-seg);
    transition: background-color var(--t-fast) var(--ease-out), color var(--t-fast) var(--ease-out);
  }
  @media (hover: hover) {
    .md-copy:hover { background: var(--recessed); color: var(--fg); }
  }
  .md-pre {
    margin: 0;
    padding: 0 14px 13px;
    overflow-x: auto;
    font-family: var(--font-mono);
    font-size: 13px;
    line-height: 1.6;
    white-space: pre;
    tab-size: 4;
  }
  .md-pre.art { white-space: pre; line-height: 1.25; }
  .syn-kw { color: var(--syn-kw); }
  .syn-str { color: var(--syn-str); }
  .syn-fn { color: var(--syn-fn); }
  .syn-com { color: var(--faint); }
  .md-table-box { position: relative; }
  .md-table-copy {
    position: absolute;
    top: 4px;
    right: 4px;
    z-index: 2;
    display: inline-flex;
    align-items: center;
    gap: 6px;
    height: 24px;
    cursor: pointer;
    padding: 0 8px;
    font-size: var(--caption);
    color: var(--meta);
    background: var(--sunk);
    border: 0;
    border-radius: var(--r-seg);
    opacity: 0;
    user-select: none;
    transition: opacity var(--t-fast) var(--ease-out), color var(--t-fast) var(--ease-out);
  }
  .md-table-box:hover .md-table-copy,
  .md-table-copy:focus-visible { opacity: 1; }
  .md-table-copy:hover { color: var(--fg); }
  .md-table-wrap { overflow-x: auto; }
  /* Flat on the pane: no fills, no rules. The first column reads in fg, the rest in mute, and
     columns of quantities sit right in the machine voice with their header. */
  .md-table {
    width: 100%;
    max-width: 560px;
    border-collapse: separate;
    border-spacing: 0 2px;
    font-size: var(--ui);
    line-height: 1.5;
  }
  /* A column is never narrower than its longest word: a table wider than its pane scrolls. */
  .md-table th, .md-table td { text-align: left; vertical-align: baseline; overflow-wrap: break-word; }
  .md-table th { padding: 0 12px 2px 0; font-size: var(--secondary); font-weight: 500; color: var(--faint); }
  .md-table td { padding: 6px 12px 6px 0; color: var(--mute); }
  .md-table td:first-child { color: var(--fg); }
  .md-table .n { text-align: right; }
  .md-table td.n {
    font-family: var(--font-mono);
    font-size: calc(var(--ui) - 0.5px);
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .md-link {
    color: inherit;
    text-decoration: underline;
    text-decoration-color: var(--faint);
    text-underline-offset: 3px;
    overflow-wrap: anywhere;
    word-break: break-word;
    transition: text-decoration-color var(--t-fast) var(--ease-out);
  }
  .md-link:hover { text-decoration-color: var(--fg); }
  .md-hr {
    margin: 12px 0;
    border: 0;
    height: 2px;
    background: var(--raised);
  }
  .md-figure {
    margin: 0;
    display: flex;
    flex-direction: column;
    gap: 6px;
    max-width: 100%;
  }
  .md-img-btn {
    padding: 0;
    border: 0;
    border-radius: var(--r-row);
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
  .md-img-loading { padding: 18px 20px; font-size: var(--caption); color: var(--faint); }
  .md-figcap {
    display: flex;
    align-items: center;
    gap: 10px;
    font-size: var(--caption);
    color: var(--meta);
    max-width: 100%;
  }
  .md-fig-label { overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .md-fig-act {
    border: 0;
    padding: 0 4px;
    background: transparent;
    color: var(--meta);
    font: inherit;
    font-size: var(--caption);
    cursor: pointer;
    flex-shrink: 0;
  }
  .md-fig-act:hover { color: var(--fg); }
</style>
