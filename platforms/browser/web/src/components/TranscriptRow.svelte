<script>
  import { orb } from "../lib/store.svelte.js";
  import { processIconName, stripAnsi, tokenizeText } from "../lib/utils.js";
  import MarkdownBlocks from "./MarkdownBlocks.svelte";
  import ActionItem from "./ActionItem.svelte";
  import Icon from "./Icon.svelte";

  let { row, tabId, expandedMap, onToggle } = $props();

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

  $effect(() => {
    const imgs = row.images;
    if (!imgs?.length) return;
    for (const ref of imgs) {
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

  function openViewer(ref) {
    orb.openImageViewer(tabId, ref);
  }
</script>

{#if row.kind === "you"}
  <div class="row-you">
    {#if row.via}
      <small class="via">from a peer</small>
    {/if}
    {#if row.images?.length}
      <div class="pictures scroll">
        {#each row.images as ref (ref)}
          {#if thumbs[ref]}
            <button type="button" class="pic-btn" onclick={() => openViewer(ref)}>
              <img src={thumbs[ref]} alt="" loading="lazy" />
            </button>
          {:else}
            <div class="pic-ph"></div>
          {/if}
        {/each}
      </div>
    {/if}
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
      <MarkdownBlocks blocks={[row.block]} onOpenFile={openDetectedFile} />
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
  {@const actions = row.actions || []}
  <div class="row-said">
    {#if actions.length === 1}
      <ActionItem action={actions[0]} {tabId} {expandedMap} {onToggle} />
    {:else if actions.length > 1}
      {@const groupOpen = !!expandedMap.get(row.k)}
      <div class="run-group">
        <button class="run-head" type="button" data-no-copy onclick={() => onToggle(row.k)} aria-expanded={groupOpen}>
          <span class="run-glyph">
            {#if row.live}
              <i class="led round live" style="--hue: var(--rupture)"></i>
            {:else}
              <span>{groupOpen ? "⌄" : "›"}</span>
            {/if}
          </span>
          <b class:live={row.live} class:open={groupOpen}>{row.live ? "working" : "worked"}</b>
          <span class="run-what">{[row.what, !groupOpen && row.now].filter(Boolean).join(" · ")}</span>
          {#if row.failed > 0}
            <em class="failed">{row.failed} failed</em>
          {/if}
        </button>
        {#if groupOpen}
          <div class="run-body">
            {#each actions as a (a.k)}
              <ActionItem action={a} {tabId} {expandedMap} {onToggle} />
            {/each}
          </div>
        {/if}
      </div>
    {/if}
    {#if row.images?.length}
      <div class="pictures scroll">
        {#each row.images as ref (ref)}
          {#if thumbs[ref]}
            <button type="button" class="pic-btn" onclick={() => openViewer(ref)}>
              <img src={thumbs[ref]} alt="" loading="lazy" />
            </button>
          {:else}
            <div class="pic-ph"></div>
          {/if}
        {/each}
      </div>
    {/if}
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
      <span class="peer-arrow" aria-hidden="true">{ex.dir === "in" ? "←" : "→"}</span>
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
        <span class="peer-status" class:live={ex.live} class:failed={ex.failed}>
          {#if ex.live && !isPeer}<i class="led round live"></i>{/if}
          {ex.status}
        </span>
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
              <span class="peer-child-status" aria-label={cState}>
                {#if cState === "completed" || cState === "done"}
                  <span class="pc-mark done" aria-hidden="true">✓</span>
                {:else if cState === "failed" || cState === "error"}
                  <span class="pc-mark failed" aria-hidden="true">!</span>
                {:else if cState === "queued" || cState === "waiting"}
                  <i class="led round dim" aria-hidden="true"></i>
                {:else}
                  <i class="led round live" aria-hidden="true"></i>
                {/if}
              </span>
              <span class="peer-child-role">
                <Icon name={processIconName("subagent", cRole)} size={11} />
                <span>{cRole}</span>
              </span>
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

<style>
  .row-you {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 4px;
    padding: 18px 0 12px 0;
    min-width: 0;
    max-width: 100%;
  }
  .via {
    font-size: 11.5px;
    font-weight: 700;
    color: var(--mute);
  }
  .you-bubble {
    margin: 0;
    width: 100%;
    max-width: 100%;
    min-width: 0;
    padding: 9px 13px;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    word-break: break-word;
    border-radius: 8px;
    border: 1px solid var(--rule-soft);
    background: var(--recessed);
    line-height: 1.5;
  }
  .you-bubble::before {
    content: "> ";
    font-weight: 700;
    color: var(--fg);
  }
  .tok-skill {
    padding: 0 5px;
    border-radius: 0;
    font-weight: 700;
    color: var(--bg);
    background: var(--fg);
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
    padding: 4px 0;
    min-width: 0;
    max-width: 100%;
    overflow-wrap: anywhere;
  }
  .row-peer {
    margin: 6px 0;
    padding: 7px 10px;
    background: var(--recessed);
    border: 1px solid var(--rule-soft);
    border-radius: var(--radius-sm);
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .peer-children {
    display: flex;
    flex-direction: column;
    gap: 3px;
    margin-top: 3px;
    padding-top: 5px;
    border-top: 1px solid var(--rule-soft);
  }
  .peer-child-wrap {
    display: flex;
    flex-direction: column;
  }
  .peer-child {
    display: flex;
    align-items: center;
    gap: 6px;
    width: 100%;
    min-width: 0;
    padding: 4px 6px;
    border: 0;
    border-radius: var(--radius-sm);
    background: transparent;
    text-align: left;
    cursor: pointer;
    transition: background-color var(--t-fast) var(--ease);
  }
  .peer-child:hover { background: var(--hover); }
  .peer-child.is-done { opacity: 0.78; }
  .peer-child.is-failed { color: var(--rupture); }
  .peer-child-status {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 12px;
    height: 16px;
    flex-shrink: 0;
  }
  .peer-child-status .led.dim { opacity: 0.35; animation: none; }
  .pc-mark { font-size: 11px; font-weight: 700; line-height: 1; }
  .pc-mark.done { color: var(--ok, #4ade80); }
  .pc-mark.failed { color: var(--rupture); }
  .peer-child-role {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 1px 6px;
    border-radius: 999px;
    border: 1px solid var(--rule-soft);
    background: var(--bg);
    color: var(--fg);
    font-size: 10.5px;
    font-weight: 600;
    line-height: 1.35;
    flex-shrink: 0;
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
    font-size: 11px;
    color: var(--meta);
    transition: transform var(--t-fast) var(--ease);
  }
  .peer-child-chev.open { transform: rotate(90deg); }
  .peer-child-detail {
    margin: 2px 4px 4px 18px;
    padding: 6px 8px;
    border-left: 1px solid var(--rule);
    background: var(--bg);
    border-radius: 0 var(--radius-sm) var(--radius-sm) 0;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .peer-child-detail-prompt {
    font-size: 11.5px;
    line-height: 1.4;
    color: var(--fg);
    white-space: pre-wrap;
    word-break: break-word;
  }
  .peer-child-detail-step {
    margin: 0;
    font-family: var(--font-mono);
    font-size: 11px;
    line-height: 1.4;
    color: var(--meta);
    white-space: pre-wrap;
    word-break: break-word;
  }
  .peer-child-detail-state {
    font-size: 11px;
    color: var(--meta);
  }
  .row-peer.is-failed {
    border-color: color-mix(in srgb, var(--rupture) 40%, var(--rule-soft));
  }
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
    flex-shrink: 0;
    display: inline-flex;
    align-items: center;
    gap: 5px;
    font-size: 11px;
    color: var(--meta);
  }
  .peer-status.live {
    color: var(--fg);
    font-weight: 600;
  }
  .peer-status.failed {
    color: var(--rupture);
    font-weight: 600;
  }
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
    font-size: 11px;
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
    padding: 5px 0;
    border: 0;
    background: none;
    text-align: left;
    cursor: pointer;
    font-family: var(--font-mono);
    font-size: 12.5px;
    color: var(--meta);
    white-space: pre-wrap;
    transition: color var(--t-fast) var(--ease);
  }
  .row-note:hover { color: var(--mute); }
  .row-note.folded {
    display: -webkit-box;
    -webkit-line-clamp: 3;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .run-head {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    padding: 4px 6px;
    margin: 0 -6px;
    border: 0;
    border-radius: 0;
    background: none;
    text-align: left;
    cursor: pointer;
    font-family: var(--font-mono);
    font-size: 12.5px;
    color: var(--mute);
    user-select: none;
    transition: background-color var(--t-fast) var(--ease);
  }
  @media (hover: hover) {
    .run-head:hover { background: var(--hover); }
  }
  .run-glyph {
    width: 14px;
    display: grid;
    place-items: center;
    flex-shrink: 0;
    color: var(--meta);
  }
  .run-head b {
    flex-shrink: 0;
    min-width: 64px;
    font-weight: 500;
    color: var(--mute);
  }
  .run-head b.live, .run-head b.open { color: var(--fg); }
  .run-what {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
    color: var(--meta);
  }
  .run-head em.failed {
    flex-shrink: 0;
    font-style: normal;
    font-size: 11.5px;
    font-weight: 500;
    color: var(--rupture);
  }
  .run-body {
    margin-left: 7px;
    padding-left: 11px;
    border-left: 1px solid var(--rule);
    animation: drop-in 140ms var(--ease);
  }
  .pictures {
    display: flex;
    gap: 8px;
    overflow-x: auto;
    padding: 6px 0;
  }
  .pic-btn {
    padding: 0;
    border: 1px solid var(--fg);
    border-radius: 0;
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
    border-radius: 0;
    background: var(--recessed);
    border: 1px solid var(--rule);
    flex-shrink: 0;
  }
  .you-bubble.editable {
    cursor: pointer;
  }
  .you-bubble.editable:hover {
    outline: 1px solid var(--line, var(--rule));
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
    width: min(540px, 100%);
    background: var(--well, var(--recessed));
    border: 1px solid var(--accent);
    border-radius: 6px;
    padding: 8px 10px;
  }
  .you-edit-input {
    width: 100%;
    border: 0;
    outline: 0;
    resize: vertical;
    background: transparent;
    color: var(--ink, var(--fg));
    font-family: var(--mono);
    font-size: 12.5px;
    line-height: 1.5;
  }
  .you-edit-actions {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }
  .you-edit-hint {
    font-family: var(--mono);
    font-size: 10px;
    color: var(--ink3, var(--meta));
  }
  .you-edit-btns {
    display: flex;
    gap: 6px;
  }
  .edit-btn {
    font-family: var(--mono);
    font-size: 10px;
    padding: 3px 8px;
    border: 1px solid var(--line, var(--rule));
    border-radius: 4px;
    background: var(--bg);
    color: var(--ink2, var(--fg));
    cursor: pointer;
  }
  .edit-btn.primary {
    border-color: var(--accent);
    background: var(--accent);
    color: #fff;
  }
  .branch-pill {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    margin-top: 4px;
    padding: 1px 6px;
    border: 1px solid var(--line, var(--rule));
    border-radius: 999px;
    background: var(--well, var(--recessed));
    font-family: var(--mono);
    font-size: 10px;
    color: var(--ink2, var(--meta));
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
  .branch-btn:hover {
    color: var(--accent);
  }
  .branch-count {
    min-width: 28px;
    text-align: center;
  }
</style>
