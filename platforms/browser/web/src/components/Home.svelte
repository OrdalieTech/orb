<script>
  import { orb } from "../lib/store.svelte.js";
  import { ago, base, named, peerActivity, tidy, word } from "../lib/utils.js";
  import PromptBox from "./PromptBox.svelte";
  import field from "../../../../desktop/field.svg";

  let { tileId = "home" } = $props();
  let showHiddenPeers = $state(false);
  let onboardDismissed = $state(false);
  let aim = $derived.by(() => {
    void orb.aimVersion;
    return orb.getAim();
  });
  let showOwn = $derived(!orb.launchers().length || !!aim.machine?.self);
  let allMachines = $derived((orb.home.machines || []).filter(m => showOwn || !m.self)
    .sort((x, y) => Number(!!y.self) - Number(!!x.self)));
  let hiddenCount = $derived(allMachines.filter(m => orb.isPeerHidden(m.id)).length);
  let machines = $derived(allMachines.filter(m => showHiddenPeers || !orb.isPeerHidden(m.id)));
  let selected = $derived(machines.find(m => m.id === orb.deviceFilter));
  let scope = $derived(selected || aim.machine);
  let folder = $derived(selected && selected.id === aim.machine?.id ? aim.cwd : "");
  let folders = $derived.by(() => {
    const list = (scope?.folders || []).filter(f => f.cwd).slice(0, 8);
    if (folder && !list.some(f => f.cwd === folder)) list.push({ cwd: folder });
    return list;
  });
  let canBrowse = $derived(scope?.launch && scope.connected && !scope.self);
  let reading = $derived(machines.some(m => m.reading && (!selected || m.id === selected.id)));
  let launching = $derived(orb.state.launching || "");
  let starting = $derived(launching.startsWith("starting"));

  function clearScope() {
    if (aim.cwd) orb.aimAt(aim.machine.id);
    orb.deviceFilter = "";
  }

  function selectPeer(m) {
    if (selected === m) return clearScope();
    if (orb.isPeerHidden(m.id)) return orb.openDeviceMenu(m);
    orb.aimAt(m.id);
  }

  function selectFolder(cwd) {
    orb.aimAt(scope.id, cwd === folder ? "" : cwd);
  }

  let entries = $derived.by(() => {
    const tabs = new Map((orb.state.tabs || []).map(t => [t.id, t]));
    const peers = new Map(machines.map(m => [m.id, m]));
    const rows = [];
    for (const e of orb.home.entries || []) {
      if ((selected && e.machine !== selected.id) || (folder && e.cwd !== folder)) continue;
      const tab = tabs.get(e.tab);
      if (!tab && !e.open) {
        if (!showOwn && e.machine === orb.state.self) continue;
        if (!showHiddenPeers && orb.isPeerHidden(e.machine)) continue;
      }
      const asks = e.asks || tab?.ask;
      const live = e.live || tab?.busy;
      const unread = tab?.unread || 0;
      const rank = asks ? 0 : unread ? 1 : live ? 2 : e.open || tab ? 3 : 4;
      const status = asks ? "Needs you" : unread ? `${unread} unread` : live ? "working" : word(tab) || (e.unstored ? "open" : ago(e.modified));
      rows.push({ e, tab, m: peers.get(e.machine) || orb.getMachine(e.machine), rank, live, asks, unread, status });
    }
    return rows.sort((a, b) => a.rank - b.rank).slice(0, 200);
  });

  function openThread(event, e, tab) {
    const split = event.altKey ? (event.shiftKey ? "bottom" : "right") : "";
    if (!tab) orb.openEntry(e.key, split);
    else if (split) orb.splitActiveTile(split, tab.id);
    else orb.focus(tab.id);
  }

  function navigate(event) {
    const vertical = event.currentTarget.classList.contains("thread-open");
    if (event.altKey || event.metaKey || event.shiftKey || event.isComposing) return;
    const key = event.key;
    const next = key === (vertical ? "ArrowDown" : "ArrowRight");
    const prev = key === (vertical ? "ArrowUp" : "ArrowLeft");
    if (!next && !prev && key !== "Home" && key !== "End") return;
    const buttons = [...event.currentTarget.closest('[role="group"]').querySelectorAll('button:not(.more)')];
    const index = buttons.indexOf(event.target);
    if (index < 0) return;
    event.preventDefault();
    const to = key === "Home" ? 0 : key === "End" ? buttons.length - 1 : index + (next ? 1 : -1);
    buttons.at(to % buttons.length).focus();
  }

  let providerPeer = $derived(aim.machine?.id || orb.defaultPeer() || orb.state.self);
  let defaults = $derived(providerPeer ? orb.defaultsByPeer[providerPeer] : null);
  let hasModels = $derived(defaults?.models?.length || (orb.state.tabs || []).some(t => t.models?.length));
  let hasRemote = $derived(allMachines.some(m => !m.self));
  let hasRealEntries = $derived(entries.some(x => !x.e.unstored || x.tab || x.live || x.asks));
  let isFreshStandalone = $derived(!hasRemote && !hasRealEntries && orb.state.up);
  let showOnboarding = $derived(!onboardDismissed && orb.state.up && defaults && !hasModels);
  const REMOTE_QUICK_PROVIDERS = [
    { id: "anthropic", label: "Anthropic" },
    { id: "openai-codex", label: "OpenAI" },
    { id: "mistral", label: "Mistral" },
    { id: "google", label: "Google" },
  ];
  const LOCAL_QUICK_PROVIDERS = [
    { id: "anthropic", label: "Anthropic", placeholder: "sk-ant-…" },
    { id: "openai", label: "OpenAI", placeholder: "sk-…" },
    { id: "google", label: "Google", placeholder: "AIza…" },
    { id: "mistral", label: "Mistral", placeholder: "Mistral API key" },
    { id: "openrouter", label: "OpenRouter", placeholder: "sk-or-…" },
  ];

  let pickedProvider = $state(null);
  let localKey = $state("");
  let savingKey = $state(false);
  let keyError = $state("");
  let keyInput = $state(null);

  function pickLocalProvider(qp) {
    if (pickedProvider?.id === qp.id) {
      pickedProvider = null;
      localKey = "";
      keyError = "";
      return;
    }
    pickedProvider = qp;
    localKey = "";
    keyError = "";
    queueMicrotask(() => keyInput?.focus());
  }

  async function submitLocalKey(e) {
    e?.preventDefault();
    const key = localKey.trim();
    if (!pickedProvider || !key || savingKey) return;
    savingKey = true;
    keyError = "";
    try {
      await orb.saveLocalKey(pickedProvider.id, key);
      orb.showToast(`${pickedProvider.label} ready in this tab`);
      pickedProvider = null;
      localKey = "";
      orb.bumpFocus();
    } catch (err) {
      keyError = err?.message || String(err);
    } finally {
      savingKey = false;
    }
  }
</script>

<div class="home">
  <div class="home-scroll scroll" class:empty-scroll={isFreshStandalone}>
    {#if isFreshStandalone}
      <section class="standalone-empty" aria-label="Local browser workspace">
        <img class="field" src={field} alt="" width="480" height="180" />
        {#if defaults && !hasModels}
          <strong class="empty-title">Running in this tab</strong>
          <p class="empty-sub">Local to your browser. Add an API key to chat, or pair a device via Mitosis.</p>
          <div class="onboard-actions">
            {#each LOCAL_QUICK_PROVIDERS as qp (qp.id)}
              <button
                type="button"
                class="btn"
                class:inverted={pickedProvider?.id === qp.id}
                class:subtle={pickedProvider?.id !== qp.id}
                onclick={() => pickLocalProvider(qp)}
              >{qp.label}</button>
            {/each}
            <button type="button" class="btn plain" onclick={() => orb.openSettings("providers", providerPeer)}>More ›</button>
          </div>
          {#if pickedProvider}
            <form class="inline-key" onsubmit={submitLocalKey}>
              <input
                bind:this={keyInput}
                type="password"
                bind:value={localKey}
                placeholder={pickedProvider.placeholder}
                aria-label={`${pickedProvider.label} API key`}
                autocomplete="off"
                spellcheck="false"
                disabled={savingKey}
                onkeydown={e => { if (e.key === "Escape") { pickedProvider = null; keyError = ""; } }}
              />
              <button type="submit" class="btn inverted" disabled={savingKey || !localKey.trim()}>
                {savingKey ? "saving…" : "Save"}
              </button>
            </form>
            {#if keyError}
              <p class="key-note alarm" role="alert">{keyError}</p>
            {:else}
              <p class="key-note">Stored locally in this browser. Sent only to {pickedProvider.label}.</p>
            {/if}
          {:else}
            <p class="empty-pair">
              Have Orb on another machine?
              <button type="button" class="inline-link" onclick={() => (orb.spreadModalOpen = true)}>Pair a device ›</button>
            </p>
          {/if}
        {:else if hasModels}
          <strong class="empty-title">Ready in this tab</strong>
          <p class="empty-sub">
            Running locally in your browser.
            <button type="button" class="inline-link" onclick={() => (orb.spreadModalOpen = true)}>Pair a device ›</button>
          </p>
        {/if}
      </section>
    {:else}
      <div class="toolbar">
        {#if selected}
          <button type="button" class="clear-scope" onclick={clearScope} title="Clear device and folder">‹ All devices</button>
        {:else}
          <strong>All devices</strong>
        {/if}
        {#if hiddenCount}
          <button type="button" onclick={() => (showHiddenPeers = !showHiddenPeers)} aria-pressed={showHiddenPeers}>
            {showHiddenPeers ? "Hide again" : `${hiddenCount} hidden`}
          </button>
        {/if}
        <button type="button" class="magi-pair" onclick={() => (orb.spreadModalOpen = true)}>+ Pair a device</button>
      </div>
      <div class="magi" role="group" aria-label="Devices">
        {#each machines as m (m.id)}
          {@const up = m.self ? orb.state.up : m.connected}
          {@const activity = peerActivity(m)}
          {@const name = m.self ? "this tab" : m.name}
          {@const status = !up ? "offline" : m.outdated ? "update Orb" : m.reading ? "refreshing…" : m.stale ? "refresh failed" : activity.working ? `${activity.working} live` : activity.open ? `${activity.open} open` : ""}
          <div class="magi-unit" class:on={selected === m} class:hidden-peer={orb.isPeerHidden(m.id)}>
            <button type="button" class="peer-select" aria-pressed={selected === m} onkeydown={navigate}
              title={name + (status ? " · " + status : "")} onclick={() => selectPeer(m)}
              oncontextmenu={ev => { ev.preventDefault(); orb.openDeviceMenu(m); }}>
              <i class="led" class:live={up && activity.working > 0} style="--hue: var(--hue{m.hue || 0})"></i>
              <span class="magi-name">{name}</span>
              {#if status}<small class:down={!up || m.stale || m.outdated}>{status}</small>{/if}
            </button>
            <button type="button" class="more" aria-label={`Options for ${name}`} onclick={() => orb.openDeviceMenu(m)}>⋯</button>
          </div>
        {/each}
      </div>
      {#if !orb.state.up && orb.state.summary}<p class="meta">{orb.state.summary}</p>{/if}
      {#if folders.length || canBrowse}
        <div class="folder-strip" role="group" aria-label="Folder scope">
          {#if folders.length}
            <button type="button" class="folder-pill" onkeydown={navigate} aria-pressed={!folder} onclick={() => { if (folder) selectFolder(""); }}>all</button>
            {#each folders as f (f.cwd)}
              <button type="button" class="folder-pill" onkeydown={navigate} aria-pressed={folder === f.cwd} onclick={() => selectFolder(f.cwd)} title={tidy(f.cwd)}>
                <span>{base(f.cwd) || tidy(f.cwd)}</span>
                {#if f.threads}<small>{f.threads}</small>{/if}
              </button>
            {/each}
          {/if}
          {#if canBrowse}
            <button type="button" class="folder-pill browse" onkeydown={navigate} title={`Browse folders on ${scope.name}`} onclick={() => (orb.explorerPeer = scope.id)}>browse ›</button>
          {/if}
        </div>
      {/if}

      {#if launching && launching !== orb.dismissedLaunch}
        <button type="button" class="launch-line" class:down={!starting} onclick={() => { if (!starting) orb.dismissedLaunch = launching; }}>
          {#if starting}<span class="sig-loader" aria-hidden="true"><i></i><i></i><i></i><i></i></span>{/if}
          <span>{launching}</span>
          {#if !starting}<span>×</span>{/if}
        </button>
      {/if}

      {#if showOnboarding}
        <section class="onboard-card" aria-label="Get started with Orb">
          <img class="field" src={field} alt="" width="480" height="180" />
          <div class="onboard-head">
            <strong>Welcome to Orb</strong>
            <button type="button" class="more" aria-label="Dismiss" onclick={() => (onboardDismissed = true)}>×</button>
          </div>
          <p>Choose a provider to send your first message. You can pair another device later.</p>
          <div class="onboard-actions">
            <button type="button" class="btn inverted" onclick={() => orb.openSettings("providers", providerPeer)}>Connect a provider</button>
            {#each REMOTE_QUICK_PROVIDERS as qp (qp.id)}
              <button type="button" class="btn subtle" onclick={() => orb.openSettings("providers", providerPeer, qp.id)}>{qp.label}</button>
            {/each}
            {#if !allMachines.some(m => !m.self && m.connected)}
              <button type="button" class="btn plain" onclick={() => (orb.spreadModalOpen = true)}>Pair a device ›</button>
            {/if}
          </div>
        </section>
      {/if}

      {#if entries.length || !showOnboarding}
        <div class="toolbar threads">
          <strong>Conversations</strong>
          <button type="button" onclick={() => (orb.launcherMode = "go")} aria-label="Search all threads">All threads <kbd>⌘K</kbd></button>
        </div>
        <div class="entries" role="group" aria-label="Conversations">
          {#each entries as { e, tab, m, asks, live, unread, status } (e.key)}
            {@const question = tab?.ask?.title || tab?.ask?.message}
            <div class="entry-row" class:open={e.open || !!tab} class:asks={!!asks}>
              <button type="button" class="thread-open" onkeydown={navigate} onclick={ev => openThread(ev, e, tab)}
                oncontextmenu={ev => { ev.preventDefault(); orb.openThreadMenu(e); }}>
                <i class="led" class:live={!!live} class:asks={!!asks} style="--hue: var(--hue{m?.hue || 0})"></i>
                <span class="entry-copy">
                  <span class="entry-title">{named(e.title)}</span>
                  {#if question}<small class="question">{question}</small>{/if}
                </span>
                <span class="entry-meta">
                  {#if !selected && m}<span class="meta-peer">{m.self ? "this tab" : m.name}</span>{/if}
                  <span class="status" class:working={!!live} class:unread={!!unread}>{status}</span>
                </span>
              </button>
              <button type="button" class="more" aria-label={`Options for ${named(e.title)}`} onclick={() => orb.openThreadMenu(e)}>⋯</button>
            </div>
          {/each}
          {#if !orb.home.machines?.length || reading && !entries.length}
            <p class="meta reading" role="status">Reading conversations…</p>
          {:else if !entries.length}
            <p class="meta">No conversations here yet.</p>
          {/if}
        </div>
      {/if}
    {/if}
  </div>
  <PromptBox tab={null} {tileId} />
</div>

<style>
  .home {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
    width: 100%;
    max-width: calc(780px + 2 * var(--margin));
    margin: 0 auto;
    padding: 0 var(--margin);
    animation: view-in var(--t-med) var(--ease);
    container-type: inline-size;
  }
  .home-scroll {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    margin: 0 calc(-1 * var(--margin));
    padding: 14px var(--margin) 18px;
    mask-image: linear-gradient(#000 calc(100% - 14px), transparent);
  }
  button:not(.btn) {
    background: transparent;
    border: 0;
    padding: 0;
    color: inherit;
    font: inherit;
    cursor: pointer;
    border-radius: var(--radius-md);
  }
  .toolbar, .magi-unit, .peer-select, .folder-strip, .folder-pill, .entry-row, .thread-open, .entry-meta, .launch-line, .onboard-head {
    display: flex;
    align-items: center;
  }
  .toolbar { min-height: 32px; gap: 12px; font-size: var(--small); margin-bottom: 6px; }
  .toolbar > :first-child { margin-right: auto; }
  .toolbar button:not(.btn) { color: var(--mute); min-height: 32px; font-size: 12px; }
  .toolbar .clear-scope:not(.btn) { color: var(--fg); font-weight: 600; }
  .toolbar button:not(.btn):hover { color: var(--fg); }
  .toolbar.threads { margin-top: 20px; }
  .toolbar kbd { margin-left: 4px; }
  .magi {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 210px), 1fr));
    gap: 6px;
  }
  .magi-unit, .entry-row {
    border-radius: var(--radius-md);
    transition: background-color var(--t-fast) var(--ease);
  }
  .magi-unit { background: var(--raised); min-width: 0; }
  .magi-unit.hidden-peer { opacity: 0.62; }
  .magi-unit.on { background: color-mix(in srgb, var(--fg) 14%, var(--bg)); }
  .peer-select:not(.btn) { flex: 1; min-width: 0; gap: 8px; padding: 0 0 0 10px; height: 40px; text-align: left; }
  .magi-name, .peer-select small, .folder-pill span, .entry-title, .question, .meta-peer {
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .magi-name { flex: 1; font-size: 13px; font-weight: 650; }
  .peer-select small { font-size: 11.5px; max-width: 44%; color: var(--meta); }
  .peer-select .down, .launch-line.down { color: var(--rupture); }
  .more:not(.btn) { flex-shrink: 0; width: 32px; height: 32px; color: var(--meta); font-size: 15px; }
  .folder-strip { flex-wrap: wrap; gap: 4px; margin-top: 8px; }
  .folder-pill:not(.btn) { gap: 6px; padding: 0 9px; min-height: 30px; max-width: 100%; font-size: 12px; color: var(--mute); }
  .folder-pill small { font-size: 11px; opacity: 0.86; }
  .folder-strip [aria-pressed=true]:not(.btn) { background: var(--fg); color: var(--bg); }
  .folder-strip [aria-pressed=true]:first-child:not(.btn) { background: var(--recessed); color: var(--fg); }
  .launch-line:not(.btn) { gap: 10px; padding: 10px 0; font-size: var(--small); }
  .entries { margin-inline: -10px; }
  .entry-row.asks { background: color-mix(in srgb, var(--amber) 9%, transparent); }
  .thread-open:not(.btn) { flex: 1; min-width: 0; text-align: left; gap: 10px; padding: 10px 6px 10px 10px; font-size: var(--body); }
  .entry-copy { flex: 1; min-width: 0; }
  .entry-title, .question { display: block; }
  .open .entry-title, .asks .entry-title { font-weight: 650; }
  .question { margin-top: 2px; font-size: var(--small); color: var(--amber); }
  .entry-meta { min-width: 0; max-width: 42%; gap: 12px; color: var(--meta); font-size: 12px; }
  .status { flex-shrink: 0; width: 80px; text-align: right; }
  .status.working { color: var(--active); }
  .status.unread { color: var(--fg); font-weight: 600; }
  .asks .status { color: var(--amber); font-weight: 600; }
  .meta { padding: 10px 0; }
  @media (hover: hover) {
    .entry-row .more { opacity: 0; }
    .entry-row:hover .more, .entry-row:focus-within .more { opacity: 1; }
    .entry-row:hover, .magi-unit:not(.on):hover, .folder-pill:hover:not([aria-pressed=true]), .more:hover:not(.btn) { background: var(--hover); }
  }
  .onboard-card { max-width: 580px; margin: 26px auto 12px; padding: 20px 22px; }
  .empty-scroll { display: flex; flex-direction: column; justify-content: center; }
  .standalone-empty { width: 100%; max-width: 560px; margin: auto; padding: 12px 4px 20px; }
  .empty-title { display: block; font-size: 20px; font-weight: 650; }
  .empty-sub { margin: 6px 0 16px; color: var(--mute); font-size: var(--small); line-height: 1.5; }
  .empty-pair { margin: 14px 0 0; color: var(--meta); font-size: 12px; }
  .inline-link { color: var(--fg); font-weight: 600; margin-left: 6px; padding: 2px 4px; }
  .inline-link:hover { background: var(--hover); }
  .inline-key { display: flex; gap: 6px; margin-top: 12px; }
  .inline-key input {
    flex: 1;
    min-width: 0;
    padding: 8px 10px;
    border: 1px solid var(--rule);
    border-radius: var(--radius-md);
    background: var(--raised);
    color: var(--fg);
    font-family: var(--font-mono);
    font-size: var(--small);
  }
  .inline-key input:focus-visible { outline: none; border-color: var(--fg); }
  .key-note { margin: 8px 0 0; font-size: 12px; color: var(--meta); }
  .field { display: block; width: min(100%, 360px); height: auto; margin: 0 auto 24px; }
  .onboard-head { justify-content: space-between; font-size: 20px; }
  .onboard-card p { margin: 6px 0 14px; color: var(--mute); font-size: var(--small); line-height: 1.5; }
  .onboard-actions { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
  .onboard-actions .btn.inverted { border: none; }
  @container (max-width: 590px) {
    .magi { grid-template-columns: repeat(2, minmax(0, 1fr)); }
    .peer-select:not(.btn) { display: grid; grid-template-columns: 6px minmax(0, 1fr); gap: 1px 7px; padding: 7px 0 7px 9px; height: 54px; align-content: center; }
    .peer-select small { grid-column: 2; max-width: none; }
    .magi-name { font-size: 12px; }
    .more:not(.btn) { width: 36px; height: 40px; }
    .folder-pill:not(.btn) { min-height: 36px; padding: 0 7px; }
    .toolbar { gap: 8px; }
    .toolbar kbd { display: none; }
    .toolbar.threads { margin-top: 12px; }
    .entries { margin-inline: -6px; }
    .thread-open:not(.btn) { display: grid; grid-template-columns: 6px minmax(0, 1fr); gap: 3px 10px; padding: 10px 0 10px 8px; }
    .thread-open .led { align-self: start; margin-top: 7px; }
    .entry-meta { grid-column: 2; max-width: 100%; gap: 8px; }
    .status { width: auto; }
    .meta-peer + .status::before { content: "·"; color: var(--meta); margin-right: 8px; }
    .onboard-card { padding: 14px; }
    .onboard-actions { display: grid; grid-template-columns: repeat(2, 1fr); }
    .onboard-actions .btn { min-height: 44px; }
    .onboard-card .onboard-actions .inverted, .onboard-card .onboard-actions .plain { grid-column: 1 / -1; }
  }
</style>
