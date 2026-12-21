<script>
  import { orb } from "../lib/store.svelte.js";
  import { extractMentionedMedia } from "../lib/assets.js";
  import { stripAnsi, tokenizeText } from "../lib/utils.js";
  import MarkdownBlocks from "./MarkdownBlocks.svelte";
  import AgentSignal from "./AgentSignal.svelte";
  import WorkLine from "./WorkLine.svelte";

  // gap: the space above this row in the reading column.
  // bubble: this text row's place in the bubble its message's words share (lib/bubbles.js);
  // inner: the space above it inside that bubble.
  let { row, tabId, expandedMap, onToggle, gap = 18, bubble = "", inner = 0 } = $props();

  let noteExpanded = $state(false);
  let expandedChildren = $state({});
  let thumbs = $state({});
  let editDraft = $state("");
  let editEl = $state(null);

  function toggleChild(key) {
    expandedChildren = { ...expandedChildren, [key]: !expandedChildren[key] };
  }

  let isEditing = $derived(
    row.kind === "you" &&
      !!row.entry_id &&
      orb.editingEntry?.tabId === tabId &&
      orb.editingEntry?.entryId === row.entry_id,
  );

  $effect(() => {
    if (isEditing) {
      editDraft = row.text || "";
      queueMicrotask(() => {
        editEl?.focus();
        editEl?.setSelectionRange(editDraft.length, editDraft.length);
      });
    }
  });

  function beginEdit() {
    if (!row.entry_id) return;
    orb.startEditingEntry(tabId, row.entry_id);
  }

  async function saveEdit() {
    const trimmed = editDraft.trim();
    if (!trimmed || !row.entry_id) {
      orb.stopEditingEntry();
      return;
    }
    try {
      await orb.editMessage(tabId, row.entry_id, trimmed);
    } catch (err) {
      orb.showError(err?.message || "Failed to edit message");
    }
  }

  function onEditKeydown(e) {
    if (e.key === "Escape") {
      e.preventDefault();
      orb.stopEditingEntry();
    } else if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      saveEdit();
    }
  }

  function openFileToken(rawToken, e) {
    e.stopPropagation();
    const clean = rawToken.replace(/^@/, "").replace(/^["']|["']$/g, "");
    if (!clean) return;
    const tab = orb.getTab(tabId);
    const machine = tab?.peer || "mitosis";
    let full = clean;
    if (!clean.startsWith("/") && !clean.startsWith("~") && tab?.cwd) {
      full = `${tab.cwd.replace(/\/+$/, "")}/${clean}`;
    }
    const split = e.altKey ? (e.shiftKey ? "bottom" : "right") : "";
    orb.openFile(machine, full, split);
  }

  function openDetectedFile(filePath, splitSide = "") {
    if (!filePath) return;
    const tab = orb.getTab(tabId);
    const machine = tab?.peer || "mitosis";
    let full = filePath;
    if (!filePath.startsWith("/") && !filePath.startsWith("~") && tab?.cwd) {
      const cleaned = filePath.replace(/^\.\//, "");
      full = `${tab.cwd.replace(/\/+$/, "")}/${cleaned}`;
    }
    orb.openFile(machine, full, splitSide);
  }

  function stepBranch(delta) {
    const branches = row.branches || [];
    if (branches.length < 2) return;
    const cur = branches.indexOf(row.entry_id || row.branch);
    const nextIdx = (cur + delta + branches.length) % branches.length;
    const targetId = branches[nextIdx];
    if (targetId) orb.switchBranch(tabId, targetId).catch(err => orb.showError(err?.message || "Branch switch failed"));
  }

  let mentionedMedia = $derived.by(() => {
    if (row.kind !== "md" || !row.block) return [];
    const cwd = orb.getTab(tabId)?.cwd || "";
    return extractMentionedMedia(row.block, cwd);
  });

  $effect(() => {
    const refs = [
      ...(row.images || []),
      ...mentionedMedia.filter(m => m.kind === "image" && m.ref).map(m => m.ref),
    ];
    if (!refs.length) return;
    for (const ref of refs) {
      if (thumbs[ref]) continue;
      const cached = orb.getCachedImage(ref, 384);
      if (cached) {
        thumbs = { ...thumbs, [ref]: cached };
        continue;
      }
      orb
        .getImage(tabId, ref, 384)
        .then(url => {
          if (url) thumbs = { ...thumbs, [ref]: url };
        })
        .catch(() => {});
    }
  });

</script>

{#snippet pictures()}
  {#if row.images?.length}
    <div class="pictures scroll">
      {#each row.images as ref, i (ref)}
        {#if thumbs[ref]}
          <button type="button" class="pic-btn" aria-label={`Open image ${i + 1}`} onclick={() => orb.openImageViewer(tabId, ref)}>
            <img src={thumbs[ref]} alt="" loading="lazy" />
          </button>
        {:else}
          <div class="pic-ph"></div>
        {/if}
      {/each}
    </div>
  {/if}
{/snippet}

<div class="rec" class:you={row.kind === "you"} style:padding-top="{gap}px">
{#if row.kind === "you"}
  <div class="row-you">
    {#if row.via}
      <small class="via">from a peer</small>
    {/if}
    {@render pictures()}
    {#if isEditing}
      <div class="you-edit-box">
        <textarea
          bind:this={editEl}
          bind:value={editDraft}
          class="you-edit-input"
          rows="3"
          onkeydown={onEditKeydown}
          aria-label="Edit message"
        ></textarea>
        <div class="you-edit-actions">
          <span class="you-edit-hint">Enter to branch · Shift+Enter newline · Esc cancel</span>
          <div class="you-edit-btns">
            <button type="button" class="edit-btn" onclick={() => orb.stopEditingEntry()}>Cancel</button>
            <button type="button" class="edit-btn primary" onclick={saveEdit}>Save</button>
          </div>
        </div>
      </div>
    {:else if row.text?.trim()}
      <!-- svelte-ignore a11y_click_events_have_key_events -->
      <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
      <p
        class="you-bubble"
        class:editable={!!row.entry_id}
        title={row.entry_id ? "Click to edit & branch" : ""}
        onclick={e => {
          if (e.target.closest("a, button")) return;
          if (row.entry_id) beginEdit();
        }}
        oncontextmenu={e => {
          if (!row.entry_id) return;
          e.preventDefault();
          beginEdit();
        }}
      >
        {#each tokenizeText(row.text) as seg}
          {#if seg.kind === "skill"}
            <span class="tok-skill">{seg.text}</span>
          {:else if seg.kind === "file"}
            <button type="button" class="tok-file tok-file-btn" title="Open file (⌥Click to split)" onclick={e => openFileToken(seg.text, e)}>{seg.text}</button>
          {:else if seg.kind === "ref"}
            <span class="tok-ref">{seg.text}</span>
          {:else if seg.kind === "link"}
            <a class="md-link" href={seg.href} target="_blank" rel="noreferrer">{seg.text}</a>
          {:else}
            {seg.text}
          {/if}
        {/each}
      </p>
    {/if}
    {#if row.branches?.length > 1}
      {@const bIdx = Math.max(0, row.branches.indexOf(row.entry_id || row.branch))}
      <div class="branch-pill" role="group" aria-label="Message branches">
        <button type="button" class="branch-btn" onclick={() => stepBranch(-1)} aria-label="Previous branch">‹</button>
        <span class="branch-count">{bIdx + 1} / {row.branches.length}</span>
        <button type="button" class="branch-btn" onclick={() => stepBranch(1)} aria-label="Next branch">›</button>
      </div>
    {/if}
  </div>
{:else if row.kind === "md"}
  <div class="row-said">
    {#if row.block}
      {#if bubble}
        <div class="bubble {bubble}" style:padding-top={bubble === "middle" || bubble === "last" ? `${inner}px` : undefined}>
          <MarkdownBlocks blocks={[row.block]} onOpenFile={openDetectedFile} {tabId} />
        </div>
      {:else}
        <MarkdownBlocks blocks={[row.block]} onOpenFile={openDetectedFile} {tabId} />
      {/if}
      {@const readyMedia = mentionedMedia.filter(m => m.kind !== "image" || thumbs[m.ref])}
      {#if readyMedia.length > 0}
        <div class="row-media-strip">
          {#each readyMedia as m (m.path)}
            <div class="row-media-card">
              <button
                type="button"
                class="row-media-thumb"
                title={m.path}
                onclick={e => {
                  if (e.altKey || m.kind !== "image") {
                    openDetectedFile(m.path, e.altKey ? (e.shiftKey ? "bottom" : "right") : (window.innerWidth >= 860 ? "right" : ""));
                  } else {
                    orb.openImageViewer(tabId, m.ref);
                  }
                }}
              >
                {#if m.kind === "image" && thumbs[m.ref]}
                  <img src={thumbs[m.ref]} alt={m.label} loading="lazy" />
                {:else}
                  <span class="row-media-kind">{m.kind}</span>
                {/if}
              </button>
              <div class="row-media-meta">
                <span class="row-media-name" title={m.path}>{m.label}</span>
                <button
                  type="button"
                  class="row-media-split"
                  title="Open side by side"
                  onclick={() => openDetectedFile(m.path, "right")}
                >split</button>
              </div>
            </div>
          {/each}
        </div>
      {/if}
    {/if}
  </div>
{:else if row.kind === "note"}
  {@const clean = stripAnsi(row.text)}
  <button
    type="button"
    class="row-note"
    class:alarm={row.alarm}
    class:folded={!noteExpanded}
    onclick={() => (noteExpanded = !noteExpanded)}
  >
    {clean}
  </button>
{:else if row.kind === "run"}
  <div class="row-run">
    <WorkLine {row} {tabId} {expandedMap} {onToggle} />
    {@render pictures()}
  </div>
{:else if row.kind === "peer" && row.exchange}
  {@const ex = row.exchange}
  {@const isPeer = ex.scope === "peer"}
  {@const peerHue = isPeer && ex.peer ? orb.getMachine(ex.peer)?.hue : null}
  {@const canJump = isPeer && !!(ex.session || ex.peer)}
  {@const subOpen = !!expandedMap.get(row.k)}
  {@const replyPreview = ex.reply ? ex.reply.split("\n").map(l => l.trim()).find(Boolean) || "" : ""}
  <div
    class="row-peer"
    class:is-peer={isPeer}
    class:is-failed={ex.failed}
  >
    <div class="peer-head">
      {#if isPeer}
        <i class="led round" class:live={ex.live} style={peerHue !== null && peerHue !== undefined ? `--hue: var(--hue${peerHue})` : ""}></i>
      {/if}
      {#if isPeer}
        <span class="peer-arrow" aria-hidden="true">{ex.dir === "in" ? "←" : "→"}</span>
      {:else if !ex.children?.length}
        <AgentSignal state={ex.failed ? 'failed' : ex.state} live={ex.live} />
      {/if}
      {#if canJump}
        <button
          type="button"
          class="peer-who jump"
          title="Open conversation"
          onclick={() => orb.openExchange(ex)}
        >{ex.who}</button>
      {:else}
        <span class="peer-who">{ex.who}</span>
      {/if}
      {#if ex.status}
        <span class="leader" aria-hidden="true"></span>
        <span class="peer-status" class:live={ex.live} class:failed={ex.failed}>
          {ex.status}
        </span>
      {/if}
      {#if isPeer && ex.peer && ex.session}
        <!-- Another conversation is on the other end: walk the relation either way. -->
        <button type="button" class="peer-link press" class:after={!!ex.status}
          onclick={() => orb.openEntry(`t:${ex.peer}|${ex.session}`)}
          aria-label={ex.dir === "in" ? "Open the conversation that started this one" : "Open that conversation"}
        >{ex.dir === "in" ? "starter" : "open"}<svg width="9" height="9" viewBox="0 0 10 10" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path d="M3 1.5 6.5 5 3 8.5" /></svg></button>
      {/if}
    </div>
    {#if ex.text && !(Array.isArray(ex.children) && ex.children.length > 0 && /^parallel subagent/i.test(ex.text.trim()))}
      <p class="peer-body">{ex.text}</p>
    {/if}
    {#if Array.isArray(ex.children) && ex.children.length > 0}
      <div class="peer-children">
        {#each ex.children as child, ci (child.key || child.id || ci)}
          {@const cKey = child.key || child.id || String(ci)}
          {@const cOpen = !!expandedChildren[cKey]}
          {@const cState = child.state || (child.failed ? "failed" : child.live === false ? "completed" : "running")}
          {@const cRole = child.who || child.role || ex.who || "subagent"}
          {@const cPrompt = child.text || child.prompt || child.title || ""}
          {@const cStep = child.steps || child.detail || child.status || ""}
          <div class="peer-child-wrap">
            <button
              type="button"
              class="peer-child"
              class:is-done={cState === "completed" || cState === "done"}
              class:is-failed={cState === "failed" || cState === "error"}
              aria-expanded={cOpen}
              onclick={() => toggleChild(cKey)}
            >
              <AgentSignal state={cState} />
              <span class="peer-child-role">{cRole}</span>
              {#if cPrompt}
                <span class="peer-child-prompt">{cPrompt}</span>
              {/if}
              <span class="peer-child-chev" class:open={cOpen} aria-hidden="true">›</span>
            </button>
            {#if cOpen}
              <div class="peer-child-detail">
                {#if cPrompt}
                  <div class="peer-child-detail-prompt">{cPrompt}</div>
                {/if}
                {#if cStep}
                  <pre class="peer-child-detail-step">{cStep}</pre>
                {:else}
                  <div class="peer-child-detail-state">{cState}</div>
                {/if}
              </div>
            {/if}
          </div>
        {/each}
      </div>
    {/if}
    {#if ex.scope === "subagent" && (ex.reply || ex.steps || (ex.live && !(Array.isArray(ex.children) && ex.children.length > 0)))}
      <button
        type="button"
        class="peer-reply-toggle"
        aria-expanded={subOpen}
        onclick={() => onToggle(row.k)}
      >
        <span class="peer-reply-arrow">←</span>
        <span class="peer-reply-preview">
          {subOpen
            ? (ex.live ? "hide live steps" : "hide reply")
            : (ex.live ? (ex.steps ? "live steps" : "inspect live") : (replyPreview || "view details"))}
        </span>
      </button>
      {#if subOpen}
        <div class="peer-reply-tray">
          {#if ex.steps}
            <pre class="peer-steps">{ex.steps}</pre>
          {/if}
          {#if ex.reply}
            <p class="peer-reply-full">{ex.reply}</p>
          {:else if ex.live && !ex.steps}
            <p class="peer-reply-full">{ex.status || "running…"}</p>
          {/if}
        </div>
      {/if}
    {/if}
  </div>
{/if}
</div>

<style>
  /* One centred reading column: the user's words in a bubble on the right, Orb's prose under
     its work line. */
  .rec {
    min-width: 0;
    font-size: var(--prose);
    line-height: 1.7;
  }
  .row-you {
    display: flex;
    flex-direction: column;
    align-items: flex-end;
    gap: 4px;
    min-width: 0;
    max-width: 100%;
  }
  .via {
    font-size: var(--caption);
    color: var(--meta);
  }
  .you-bubble {
    margin: 0;
    max-width: 72%;
    min-width: 0;
    padding: 10px 15px;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    word-break: break-word;
    border-radius: var(--r-bubble);
    background: var(--sunk);
    font-size: var(--message);
    line-height: 1.55;
  }
  /* The assistant's words: a tinted bubble on the left, drawn a block at a time; code, tables,
     images and diagrams sit under it at the column's full width. */
  .bubble {
    width: fit-content;
    max-width: min(620px, 86%);
    padding: 11px 15px;
    border-radius: var(--r-bubble);
    background: var(--bubble);
    /* The one tracking the apps add: the assistant's prose reads a little tighter (DESIGN, Type). */
    letter-spacing: -0.017em;
  }
  .bubble.first, .bubble.middle, .bubble.last { width: min(620px, 86%); }
  .bubble.first { padding-bottom: 0; border-radius: var(--r-bubble) var(--r-bubble) 0 0; }
  .bubble.middle { padding-bottom: 0; border-radius: 0; }
  .bubble.last { border-radius: 0 0 var(--r-bubble) var(--r-bubble); }
  /* Rows end on fractional pixels: a band of the bubble's own fill closes the seam between pieces. */
  .bubble.middle, .bubble.last { box-shadow: 0 -1px 0 0 var(--bubble); }
  .bubble :global(.md-p), .bubble :global(.md-h3), .bubble :global(.md-h4), .bubble :global(.md-li), .bubble :global(.md-quote) { margin: 0; }
  .bubble :global(.md-code), .bubble :global(.md-quote) { background: var(--bubble-code); }
  .bubble :global(.md-code) { letter-spacing: 0; }
  @media (max-width: 799px) {
    .you-bubble { max-width: 86%; }
    .bubble { max-width: 92%; }
    .bubble.first, .bubble.middle, .bubble.last { width: 92%; }
  }
  .tok-skill {
    padding: 0 5px;
    border-radius: var(--r);
    font-weight: 600;
    color: var(--fg);
    background: var(--sunk);
  }
  .tok-file {
    font-family: var(--font-mono);
    font-size: 0.92em;
    text-decoration: underline;
    text-decoration-color: var(--rule-strong);
    text-underline-offset: 3px;
    font-weight: 500;
  }
  .tok-ref {
    font-family: var(--font-mono);
    font-size: 0.92em;
    color: var(--meta);
    font-weight: 500;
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
  .row-said {
    min-width: 0;
    max-width: 100%;
    overflow-wrap: anywhere;
  }
  .row-said :global(p) { max-width: 70ch; }
  .row-run { display: flex; flex-direction: column; gap: 10px; min-width: 0; }
  .row-media-strip {
    display: flex;
    flex-wrap: wrap;
    gap: 10px;
    margin: 8px 0 4px;
  }
  .row-media-card {
    width: 210px;
    max-width: 100%;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .row-media-thumb {
    width: 100%;
    height: 128px;
    padding: 0;
    border: 0;
    background: var(--raised);
    overflow: hidden;
    display: grid;
    place-items: center;
    cursor: zoom-in;
  }
  .row-media-thumb img {
    width: 100%;
    height: 100%;
    object-fit: cover;
    display: block;
  }
  .row-media-kind {
    font-size: var(--caption);
    font-weight: 600;
    color: var(--meta);
  }
  .row-media-meta {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
  }
  .row-media-name {
    flex: 1;
    min-width: 0;
    font-size: var(--caption);
    color: var(--meta);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .row-media-split {
    border: 0;
    padding: 0 3px;
    background: transparent;
    color: var(--meta);
    font: inherit;
    font-size: var(--caption);
    font-weight: 600;
    cursor: pointer;
    flex-shrink: 0;
  }
  .row-media-split:hover { color: var(--fg); }
  .row-peer {
    padding: 10px 14px;
    border-radius: var(--r-row);
    background: var(--raised);
    display: flex;
    flex-direction: column;
    gap: 5px;
    container-type: inline-size;
    font-size: var(--ui);
    line-height: 1.55;
  }
  .peer-children {
    display: flex;
    flex-direction: column;
    gap: 2px;
    margin-top: 2px;
  }
  .peer-child-wrap {
    display: flex;
    flex-direction: column;
  }

  .peer-child {
    display: flex;
    align-items: center;
    gap: 12px;
    width: 100%;
    min-width: 0;
    padding: 8px 10px;
    background: var(--recessed) !important;
    border: 0;
    border-radius: var(--radius-sm);
    background: transparent;
    text-align: left;
    cursor: pointer;
    transition: background-color var(--t-fast) var(--ease);
  }
  .peer-child:hover { background: var(--sunk) !important; }
  .peer-child.is-done { opacity: 0.78; }
  .peer-child.is-failed { color: var(--fail-ink); }
  .peer-child-role {
    flex: none;
    width: 11ch;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 13px;
    font-weight: 600;
  }
  @container (max-width: 440px) {
    .peer-child { display: grid; grid-template-columns: 14px 1fr 10px; gap: 3px 10px; }
    .peer-child-role { width: auto; }
    .peer-child-prompt { grid-column: 2; }
    .peer-child-chev { grid-area: 1 / 3 / 3 / 4; }
  }
  .peer-child-prompt {
    flex: 1;
    min-width: 0;
    font-size: 12px;
    line-height: 1.38;
    color: var(--fg);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .peer-child-chev {
    flex-shrink: 0;
    font-size: var(--caption);
    color: var(--meta);
    transition: transform var(--t-fast) var(--ease);
  }
  .peer-child-chev.open { transform: rotate(90deg); }
  .peer-child-detail {
    margin: 2px 4px 4px 18px;
    padding: 6px 8px;
    background: var(--bg);
    border-radius: var(--radius-sm);
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .peer-child-detail-prompt {
    font-size: var(--caption);
    line-height: 1.4;
    color: var(--fg);
    white-space: pre-wrap;
    word-break: break-word;
  }
  .peer-child-detail-step {
    margin: 0;
    font-family: var(--font-mono);
    font-size: var(--caption);
    line-height: 1.4;
    color: var(--meta);
    white-space: pre-wrap;
    word-break: break-word;
  }
  .peer-child-detail-state {
    font-size: var(--caption);
    color: var(--meta);
  }
  .row-peer.is-failed .peer-who { color: var(--fail-ink); }
  .peer-head {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 12px;
    line-height: 1.3;
  }
  .peer-arrow {
    color: var(--meta);
    font-weight: 700;
    flex-shrink: 0;
  }
  .peer-who {
    font-weight: 700;
    color: var(--fg);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .peer-who.jump {
    padding: 0;
    border: 0;
    background: none;
    font: inherit;
    font-weight: 700;
    cursor: pointer;
    text-align: left;
  }
  .peer-who.jump:hover {
    text-decoration: underline;
    text-underline-offset: 2px;
  }
  .peer-status {
    margin-left: auto;
    max-width: 60%;
    overflow: hidden;
    overflow-wrap: anywhere;
    display: inline-flex;
    align-items: center;
    gap: 5px;
    font-size: var(--caption);
    color: var(--meta);
  }
  /* A quiet link at the right: `starter ›` on the incoming exchange, `open ›` on the outgoing. */
  .peer-link {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    flex-shrink: 0;
    margin-left: auto;
    padding: 0;
    border: 0;
    background: none;
    color: var(--meta);
    font: 400 12.5px var(--font-human);
    cursor: pointer;
  }
  .peer-link.after { margin-left: 12px; }
  @media (hover: hover) { .peer-link:hover { color: var(--fg); } }
  .peer-status.live { color: var(--amber); }
  .peer-status.failed { color: var(--fail-ink); }
  .peer-body {
    margin: 0;
    font-size: var(--body);
    line-height: 1.45;
    white-space: pre-wrap;
    color: var(--fg);
  }
  .peer-reply-toggle {
    display: flex;
    align-items: baseline;
    gap: 6px;
    padding: 2px 0 0;
    border: 0;
    background: none;
    font-size: 12px;
    color: var(--meta);
    cursor: pointer;
    text-align: left;
    min-width: 0;
  }
  .peer-reply-toggle:hover {
    color: var(--fg);
  }
  .peer-reply-arrow {
    flex-shrink: 0;
    opacity: 0.7;
  }
  .peer-reply-preview {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .peer-reply-tray {
    margin-top: 4px;
    padding: 8px 10px;
    background: var(--recessed);
    max-height: 260px;
    overflow: auto;
    font-size: 12px;
    line-height: 1.45;
  }
  .peer-steps {
    margin: 0 0 6px;
    padding: 0;
    font-family: var(--font-mono);
    font-size: var(--caption);
    color: var(--meta);
    white-space: pre-wrap;
  }
  .peer-reply-full {
    margin: 0;
    white-space: pre-wrap;
    color: var(--fg);
  }
  .row-note {
    display: block;
    width: 100%;
    padding: 0;
    border: 0;
    background: none;
    text-align: left;
    cursor: pointer;
    font-family: var(--font-mono);
    font-size: 13px;
    color: var(--meta);
    white-space: pre-wrap;
    transition: color var(--t-fast) var(--ease);
  }
  .row-note:hover { color: var(--mute); }
  .row-note.alarm { color: var(--fail-ink) !important; }
  .row-note.folded {
    display: -webkit-box;
    -webkit-line-clamp: 3;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .pictures {
    display: flex;
    gap: 8px;
    overflow-x: auto;
    padding: 6px 0;
  }
  .pic-btn {
    padding: 0;
    border: 0;
    border-radius: var(--r);
    overflow: hidden;
    background: var(--raised);
    cursor: zoom-in;
    flex-shrink: 0;
  }
  .pic-btn img {
    display: block;
    height: 112px;
    width: auto;
  }
  .pic-ph {
    width: 96px;
    height: 112px;
    border-radius: var(--r);
    background: var(--recessed);
    flex-shrink: 0;
  }
  .you-bubble.editable {
    cursor: pointer;
  }
  .you-bubble.editable:hover {
    background: var(--sunk);
  }
  .tok-file-btn {
    background: none;
    border: 0;
    padding: 0;
    font: inherit;
    color: inherit;
    cursor: pointer;
    text-decoration: underline dotted;
  }
  .you-edit-box {
    display: flex;
    flex-direction: column;
    gap: 6px;
    width: min(100%, 560px);
    background: var(--recessed);
    border-radius: var(--r-bubble);
    padding: 9px 14px;
  }
  .you-edit-input {
    width: 100%;
    border: 0;
    outline: 0;
    resize: vertical;
    background: transparent;
    color: var(--ink, var(--fg));
    font-family: var(--font-human);
    font-size: var(--message);
    line-height: 1.6;
  }
  .you-edit-actions {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }
  .you-edit-hint {
    font-size: var(--caption);
    color: var(--faint);
  }
  .you-edit-btns {
    display: flex;
    gap: 6px;
  }
  .edit-btn {
    font-size: var(--caption);
    height: 26px;
    padding: 0 10px;
    border: 0;
    border-radius: var(--r);
    background: var(--sunk);
    color: var(--fg);
    cursor: pointer;
  }
  .edit-btn.primary {
    background: var(--fg);
    color: var(--panel);
  }
  .branch-pill {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    margin-top: 4px;
    padding: 0 4px;
    border-radius: var(--r);
    background: var(--raised);
    font-size: var(--caption);
    color: var(--meta);
  }
  .branch-btn {
    border: 0;
    background: transparent;
    color: inherit;
    cursor: pointer;
    padding: 0 3px;
    font-size: 12px;
    line-height: 1;
  }
  .branch-btn:hover { color: var(--fg); }
  .branch-count {
    min-width: 28px;
    text-align: center;
  }
</style>
