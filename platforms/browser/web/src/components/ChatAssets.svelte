<script>
  import { untrack } from "svelte";
  import { orb } from "../lib/store.svelte.js";
  import Icon from "./Icon.svelte";

  let { tab, assets, onClose = () => {} } = $props();

  let filter = $state("all"); // all | media | files
  let thumbs = $state({});

  let showMedia = $derived((filter === "all" || filter === "media") && assets.media.length > 0);
  let showFiles = $derived((filter === "all" || filter === "files") && assets.files.length > 0);

  $effect(() => {
    if (filter === "media" && !assets.media.length) filter = "all";
    if (filter === "files" && !assets.files.length) filter = "all";
  });

  // Load visible image thumbnails lazily (both tool refs and disk files over Mitosis).
  $effect(() => {
    if (!showMedia) return;
    const tid = tab.id;
    const items = assets.media.filter(m => m.kind === "image" && m.ref);
    untrack(() => {
      for (const item of items) {
        if (thumbs[item.ref]) continue;
        const cached = orb.getCachedImage(item.ref, 384);
        if (cached) {
          thumbs = { ...thumbs, [item.ref]: cached };
          continue;
        }
        orb.getImage(tid, item.ref, 384).then(url => {
          if (url) thumbs = { ...thumbs, [item.ref]: url };
        });
      }
    });
  });

  function openMedia(item, e) {
    const split = e?.altKey ? (e.shiftKey ? "bottom" : "right") : "";
    if (item.kind === "image" && item.ref && !split) {
      orb.openImageViewer(tab.id, item.ref);
      return;
    }
    if (item.path) {
      orb.openFile(tab.peer || "mitosis", item.path, split || (window.innerWidth >= 860 ? "right" : ""));
    }
  }

  function openFileItem(item, e) {
    const split = e?.altKey ? (e.shiftKey ? "bottom" : "right") : (window.innerWidth >= 860 ? "right" : "");
    orb.openFile(tab.peer || "mitosis", item.fullPath, split);
  }
</script>

<section class="assets-tray" aria-label="Conversation assets">
  <div class="assets-head">
    <div class="assets-tabs" role="tablist">
      {#if assets.media.length > 0 && assets.files.length > 0}
        <button type="button" role="tab" aria-selected={filter === "all"} onclick={() => (filter = "all")}>
          All <b>{assets.total}</b>
        </button>
        <button type="button" role="tab" aria-selected={filter === "media"} onclick={() => (filter = "media")}>
          Media <b>{assets.media.length}</b>
        </button>
        <button type="button" role="tab" aria-selected={filter === "files"} onclick={() => (filter = "files")}>
          Files <b>{assets.files.length}</b>
        </button>
      {:else if assets.media.length > 0}
        <span class="assets-solo">Media <b>{assets.media.length}</b></span>
      {:else}
        <span class="assets-solo">Files <b>{assets.files.length}</b></span>
      {/if}
    </div>
    <button type="button" class="assets-close" onclick={onClose} aria-label="Close assets">×</button>
  </div>

  <div class="assets-body scroll">
    {#if showMedia}
      <div class="media-strip scroll">
        {#each assets.media as item (item.key)}
          <div class="media-card">
            <button
              type="button"
              class="media-open"
              title={`${item.label}${item.path ? ` · ${item.path}` : ""}`}
              onclick={e => openMedia(item, e)}
            >
              {#if item.kind === "image" && thumbs[item.ref]}
                <img src={thumbs[item.ref]} alt={item.label} loading="lazy" />
              {:else}
                <span class="media-ph">{item.kind}</span>
              {/if}
            </button>
            <div class="media-foot">
              <span class="media-lbl" title={item.label}>{item.label}</span>
              {#if item.path}
                <button
                  type="button"
                  class="media-split"
                  title="Open side by side"
                  onclick={() => orb.openFile(tab.peer || "mitosis", item.path, "right")}
                >split</button>
              {/if}
            </div>
          </div>
        {/each}
      </div>
    {/if}

    {#if showFiles}
      <div class="file-list">
        {#each assets.files as f (f.fullPath)}
          <button
            type="button"
            class="file-row"
            title={f.fullPath}
            onclick={e => openFileItem(f, e)}
          >
            <Icon name={f.mediaKind ? "image" : "file"} size={12} class="f-ico" />
            <span class="f-name">{f.name}</span>
            {#if f.dir}<span class="f-dir">{f.dir}</span>{/if}
            <span class="f-verb" class:wrote={f.verb === "wrote"} class:edited={f.verb === "edited"}>{f.verb}</span>
            {#if f.result}<span class="f-res">{f.result}</span>{/if}
          </button>
        {/each}
      </div>
    {/if}
  </div>
</section>

<style>
  .assets-tray {
    width: 100%;
    max-width: calc(780px + 2 * var(--margin));
    margin: 0 auto 6px;
    padding: 0 var(--margin);
  }
  .assets-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 6px 10px 4px;
    background: var(--raised);
  }
  .assets-tabs { display: flex; gap: 4px; }
  .assets-tabs button {
    padding: 3px 8px;
    border: 0;
    background: transparent;
    color: var(--meta);
    font: inherit;
    font-size: var(--caption);
    font-weight: 600;
    cursor: pointer;
  }
  .assets-tabs button[aria-selected="true"] { background: var(--sunk); color: var(--fg); }
  .assets-solo {
    padding: 3px 4px;
    font-size: var(--caption);
    font-weight: 600;
    color: var(--mute);
  }
  .assets-close {
    width: 22px;
    height: 22px;
    border: 0;
    background: transparent;
    color: var(--meta);
    font: inherit;
    font-size: 15px;
    cursor: pointer;
  }
  .assets-close:hover { color: var(--fg); }

  .assets-body {
    max-height: 260px;
    overflow-y: auto;
    padding: 6px 10px 10px;
    background: var(--raised);
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  .media-strip {
    display: flex;
    gap: 8px;
    overflow-x: auto;
    padding-bottom: 2px;
  }
  .media-card {
    flex-shrink: 0;
    width: 148px;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .media-open {
    width: 148px;
    height: 92px;
    padding: 0;
    border: 1px solid var(--rule-soft);
    background: var(--bg);
    overflow: hidden;
    display: grid;
    place-items: center;
    cursor: pointer;
  }
  .media-open img {
    width: 100%;
    height: 100%;
    object-fit: cover;
    display: block;
  }
  .media-ph {
    font-size: var(--caption);
    font-weight: 600;
    color: var(--meta);
  }
  .media-foot {
    display: flex;
    align-items: center;
    gap: 4px;
    min-width: 0;
  }
  .media-lbl {
    flex: 1;
    min-width: 0;
    font-size: var(--caption);
    color: var(--mute);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .media-split {
    border: 0;
    background: transparent;
    color: var(--meta);
    font: inherit;
    font-size: var(--caption);
    font-weight: 600;
    padding: 0 3px;
    cursor: pointer;
    flex-shrink: 0;
  }
  .media-split:hover { color: var(--fg); }

  .file-list {
    display: flex;
    flex-direction: column;
    gap: 1px;
  }
  .file-row {
    display: flex;
    align-items: center;
    gap: 7px;
    padding: 4px 6px;
    border: 0;
    background: transparent;
    color: var(--mute);
    font: inherit;
    font-size: 12px;
    text-align: left;
    cursor: pointer;
  }
  .file-row:hover { background: var(--hover); color: var(--fg); }
  .f-name { font-weight: 600; color: var(--fg); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .f-dir { font-size: var(--caption); color: var(--meta); flex: 1; min-width: 0; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .f-verb { font-size: var(--caption); color: var(--meta); flex-shrink: 0; }
  .f-verb.wrote, .f-verb.edited { color: var(--active); font-weight: 600; }
  .f-res { font-size: var(--caption); color: var(--meta); flex-shrink: 0; font-variant-numeric: tabular-nums; }
</style>
