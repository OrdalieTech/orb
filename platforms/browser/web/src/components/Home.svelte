<script>
  import { orb } from "../lib/store.svelte.js";
  import { ago, base, named, peerActivity, tidy, word } from "../lib/utils.js";
  import PromptBox from "./PromptBox.svelte";

  let folderFilter = $state("");
  let showHiddenPeers = $state(false);
  let onboardDismissed = $state(false);

  let aim = $derived.by(() => {
    void orb.aimVersion;
    void orb.home;
    void orb.state;
    return orb.getAim();
  });

  let showOwn = $derived(orb.launchers().length === 0 || !!aim.machine?.self);
  let allMachines = $derived(
    [...(orb.home.machines || [])]
      .filter(m => showOwn || !m.self)
      .sort((x, y) => Number(!!y.self) - Number(!!x.self)),
  );
  let hiddenCount = $derived(allMachines.filter(m => orb.isPeerHidden(m.id)).length);
  let machines = $derived(
    showHiddenPeers ? allMachines : allMachines.filter(m => !orb.isPeerHidden(m.id)),
  );
  let selectedMachine = $derived(orb.deviceFilter ? orb.getMachine(orb.deviceFilter) : null);
  let scopeMachine = $derived(selectedMachine || aim.machine);
  let scopeFolders = $derived((scopeMachine?.folders || []).filter(f => f.cwd).slice(0, 8));
  let reading = $derived(
    (orb.home.machines || []).filter(m => m.reading && (!orb.deviceFilter || m.id === orb.deviceFilter)),
  );

  let entries = $derived.by(() => {
    const filtered = (orb.home.entries || []).filter(e => {
      if (orb.deviceFilter && e.machine !== orb.deviceFilter) return false;
      if (folderFilter && e.cwd !== folderFilter) return false;
      if (!showOwn && e.machine === orb.state.self && !e.open) return false;
      return true;
    });
    const rank = e => {
      const t = e.tab ? orb.getTab(e.tab) : null;
      if (e.asks || t?.ask) return 0;
      if (e.live || t?.busy) return 1;
      if (t?.unread > 0) return 2;
      if (e.open || t) return 3;
      return 4;
    };
    return [...filtered].sort((a, b) => rank(a) - rank(b));
  });

  function selectPeer(m) {
    if (orb.deviceFilter === m.id) {
      orb.deviceFilter = "";
      folderFilter = "";
      return;
    }
    const sameAim = aim.machine?.id === m.id;
    const nextCwd = sameAim ? aim.cwd || "" : "";
    orb.deviceFilter = m.id;
    if (!sameAim) folderFilter = "";
    orb.aimAt(m.id, nextCwd);
  }

  function selectFolder(cwd) {
    if (!scopeMachine) return;
    const next = folderFilter === cwd ? "" : cwd;
    folderFilter = next;
    orb.aimAt(scopeMachine.id, next);
  }

  let launching = $derived(orb.state.launching || "");
  let starting = $derived(launching.startsWith("starting"));
  let summaryText = $derived(orb.state.summary || "");
  let summaryAsks = $derived(summaryText.startsWith("needs"));
  let showSummary = $derived(summaryAsks || !orb.state.up);
  let showBrowseBtn = $derived(
    !!(selectedMachine && !selectedMachine.self && selectedMachine.launch && selectedMachine.connected && scopeFolders.length === 0),
  );

  // Show the centered mini-onboarding card only when the target machine has loaded with zero
  // available models (i.e. no provider signed in yet) and the user hasn't dismissed it.
  let targetPeerId = $derived(aim.machine?.id || orb.defaultPeer() || orb.state.self);
  let targetDefaults = $derived(targetPeerId ? orb.defaultsByPeer[targetPeerId] : null);
  let hasModels = $derived(
    (targetDefaults?.models?.length || 0) > 0 || (orb.state.tabs || []).some(t => (t.models?.length || 0) > 0),
  );
  let hasPairedPeer = $derived((orb.home.machines || []).some(m => !m.self && m.connected));
  let providerPeer = $derived(
    (orb.home.machines || []).find(m => !m.self && m.connected)?.id || targetPeerId || orb.state.self,
  );
  let showOnboarding = $derived(
    !onboardDismissed && orb.state.up && targetDefaults !== null && targetDefaults !== undefined && !hasModels,
  );
  const QUICK_PROVIDERS = [
    { id: "anthropic", label: "Anthropic" },
    { id: "openai-codex", label: "OpenAI" },
    { id: "mistral", label: "Mistral" },
    { id: "google", label: "Google" },
  ];
</script>

<div class="home">
  <div class="home-scroll scroll">
    <!-- Mitosis peer grid -->
    <div class="magi">
      {#each machines as m (m.id)}
        {@const up = m.self ? orb.state.up : m.connected}
        {@const ok = up && !m.outdated}
        {@const isHidden = orb.isPeerHidden(m.id)}
        {@const activity = peerActivity(m)}
        {@const isWorking = ok && activity.working > 0}
        {@const hasBot = !up || m.outdated || activity.working > 0 || activity.open > 0}
        <div
          role="button"
          tabindex="0"
          class="magi-unit"
          class:on={orb.deviceFilter === m.id}
          class:down={!ok}
          class:working={isWorking}
          class:hidden-peer={isHidden}
          onclick={() => selectPeer(m)}
          onkeydown={e => {
            if (e.key === "Enter" || e.key === " ") {
              e.preventDefault();
              selectPeer(m);
            }
          }}
          oncontextmenu={e => { e.preventDefault(); orb.openDeviceMenu(m); }}
          title="Click to filter · Right-click for options"
        >
          <span class="magi-top">
            <i class="led" style="--hue: var(--hue{m.hue || 0})"></i>
            <span class="magi-name">{m.self ? "this tab" : m.name}</span>
            {#if isWorking}
              <span class="sig-loader" aria-hidden="true"><i></i><i></i><i></i><i></i></span>
            {/if}
            <button
              type="button"
              class="magi-more"
              aria-label="Machine options"
              title="Machine options · change color"
              onclick={e => { e.stopPropagation(); orb.openDeviceMenu(m); }}
            >⋯</button>
          </span>
          {#if hasBot}
            <span class="magi-bot">
              <span>
                {#if !up}
                  offline
                {:else if m.outdated}
                  update Orb
                {:else if activity.working > 0}
                  <strong class="magi-working">{activity.working} live</strong>
                {:else if activity.open > 0}
                  {activity.open} open
                {/if}
              </span>
            </span>
          {/if}
        </div>
      {/each}
      <button
        type="button"
        class="magi-unit magi-pair"
        onclick={() => (orb.spreadModalOpen = true)}
        title="Spread or pair another device with Mitosis"
      >
        <span class="magi-pair-title">+ pair</span>
      </button>
    </div>

    {#if (showSummary && summaryText) || hiddenCount > 0 || showBrowseBtn}
      <div class="summary-bar">
        {#if showSummary && summaryText}
          <p class="summary" class:asks={summaryAsks}>
            <span>{summaryText}</span>
          </p>
        {:else}
          <span></span>
        {/if}
        <div class="summary-actions">
          {#if hiddenCount > 0}
            <button
              type="button"
              class="hidden-toggle"
              onclick={() => (showHiddenPeers = !showHiddenPeers)}
            >
              {hiddenCount} hidden · {showHiddenPeers ? "hide" : "show"}
            </button>
          {/if}
          {#if showBrowseBtn}
            <button
              type="button"
              class="btn plain browse-btn"
              onclick={() => (orb.explorerPeer = selectedMachine.id)}
            >
              folders on {selectedMachine.name} ›
            </button>
          {/if}
        </div>
      </div>
    {/if}

    {#if scopeMachine && scopeFolders.length > 0}
      <div class="folder-strip" role="group" aria-label="Folder scope">
        <button
          type="button"
          class="folder-pill"
          class:on={!folderFilter}
          onclick={() => { folderFilter = ""; orb.aimAt(scopeMachine.id, ""); }}
        >
          all
        </button>
        {#each scopeFolders as f (f.cwd)}
          <button
            type="button"
            class="folder-pill"
            class:on={folderFilter === f.cwd}
            onclick={() => selectFolder(f.cwd)}
            title={tidy(f.cwd)}
          >
            <span>{base(f.cwd) || tidy(f.cwd)}</span>
            {#if f.threads}<small>{f.threads}</small>{/if}
          </button>
        {/each}
        {#if !scopeMachine.self && scopeMachine.launch && scopeMachine.connected}
          <button
            type="button"
            class="folder-pill browse"
            onclick={() => (orb.explorerPeer = scopeMachine.id)}
          >
            browse ›
          </button>
        {/if}
      </div>
    {/if}

    {#if launching && launching !== orb.dismissedLaunch}
      <button
        type="button"
        class="launch-line"
        class:alarm={!starting}
        onclick={() => { if (!starting) orb.dismissedLaunch = launching; }}
      >
        {#if starting}
          <span class="sig-loader" aria-hidden="true"><i></i><i></i><i></i><i></i></span>
        {:else}
          <i class="led round" style="--hue: var(--rupture)"></i>
        {/if}
        <span>{launching}</span>
        {#if !starting}<span class="x">×</span>{/if}
      </button>
    {/if}

    {#if showOnboarding}
      <section class="onboard-wrap" aria-label="Get started with Orb">
        <div class="onboard-card">
          <div class="onboard-head">
            <div class="onboard-brand">
              <img class="onboard-mark" src="ordalie.svg" alt="" width="15" height="15" />
              <strong>Welcome to Orb</strong>
            </div>
            <button type="button" class="onboard-x" aria-label="Dismiss" onclick={() => (onboardDismissed = true)}>×</button>
          </div>
          <p class="onboard-sub">One peer-to-peer agent across your devices — local-first, encrypted memory, no central server.</p>

          <ol class="onboard-crumb" aria-label="Setup steps">
            <li class:on={!hasModels} class:done={hasModels}>
              <span class="ob-idx">{hasModels ? "✓" : "01"}</span>
              <span>Connect a provider</span>
            </li>
            <li class="ob-sep" aria-hidden="true">›</li>
            <li class:done={hasPairedPeer}>
              <span class="ob-idx">{hasPairedPeer ? "✓" : "02"}</span>
              <span>Pair a device</span>
            </li>
            <li class="ob-sep" aria-hidden="true">›</li>
            <li class:on={hasModels}>
              <span class="ob-idx">03</span>
              <span>Send a prompt</span>
            </li>
          </ol>

          <div class="onboard-actions">
            <button
              type="button"
              class="btn inverted"
              onclick={() => orb.openSettings("providers", providerPeer)}
            >Connect a provider</button>
            {#each QUICK_PROVIDERS as qp (qp.id)}
              <button
                type="button"
                class="btn subtle"
                onclick={() => orb.openSettings("providers", providerPeer, qp.id)}
              >{qp.label}</button>
            {/each}
            {#if !hasPairedPeer}
              <button
                type="button"
                class="btn plain"
                onclick={() => (orb.spreadOpen = true)}
              >Pair a device ›</button>
            {/if}
          </div>
        </div>
      </section>
    {/if}

    <!-- Unified threads list (open/live/asking at top, then recent stored threads) -->
    <section class="home-section">
      <div class="entries">
        {#each entries.slice(0, 200) as e (e.key)}
          {@const m = orb.getMachine(e.machine)}
          {@const followed = orb.getTab(e.tab)}
          {@const isOpen = e.open || !!followed}
          {@const isLive = e.live || !!followed?.busy}
          {@const isAsks = e.asks || !!followed?.ask}
          {@const age = followed ? word(followed) : ""}
          <div
            class="entry-row"
            class:open={isOpen}
            class:live={isLive}
            class:asks={isAsks}
            role="button"
            tabindex="0"
            onclick={ev => {
              const split = ev.altKey ? (ev.shiftKey ? "bottom" : "right") : "";
              if (followed) {
                if (split) orb.splitActiveTile(split, followed.id);
                else orb.focus(followed.id);
              } else {
                orb.openEntry(e.key, split);
              }
            }}
            onkeydown={ev => {
              if (ev.key === "Enter" || ev.key === " ") {
                ev.preventDefault();
                followed ? orb.focus(followed.id) : orb.openEntry(e.key);
              }
            }}
            oncontextmenu={ev => { ev.preventDefault(); orb.openThreadMenu(e); }}
          >
            <i class="led" class:live={isLive} class:asks={isAsks} style="--hue: var(--hue{m?.hue || 0})"></i>
            <span class="entry-title">{named(e.title)}</span>
            <small class="entry-meta" class:asks={isAsks} class:live={isLive && !isAsks}>
              {#if !orb.deviceFilter && m}
                <span class="meta-peer">{m.self ? "this tab" : m.name}</span>
                <span class="meta-sep">·</span>
              {/if}
              {#if isAsks}
                <span>asks</span>
              {:else if isLive}
                <span class="meta-live">
                  <span class="sig-loader" aria-hidden="true"><i></i><i></i><i></i><i></i></span>
                  <span>working</span>
                </span>
              {:else}
                <span>{age || (e.unstored ? "open" : ago(e.modified))}</span>
              {/if}
            </small>
            {#if !e.unstored}
              <button
                type="button"
                class="entry-act"
                onclick={ev => { ev.stopPropagation(); orb.archiveEntry(e.key, true); }}
                aria-label="Archive session"
                title="Archive session"
              >
                <svg width="13" height="13" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                  <rect x="2" y="2.5" width="12" height="3" rx="0.75" />
                  <path d="M3.5 5.5v7.25A1.25 1.25 0 0 0 4.75 14h6.5a1.25 1.25 0 0 0 1.25-1.25V5.5" />
                  <path d="M6.5 9h3" />
                </svg>
              </button>
            {/if}
            {#if followed}
              <button
                type="button"
                class="entry-x"
                onclick={ev => { ev.stopPropagation(); orb.closeTab(followed); }}
                aria-label="Close session"
                title="Close session"
              >×</button>
            {/if}
          </div>
        {/each}

        {#if (orb.home.machines || []).length === 0}
          <p class="meta reading"><span class="sig-loader" aria-hidden="true"><i></i><i></i><i></i><i></i></span> reading conversations…</p>
        {:else if reading.length > 0}
          <p class="meta reading"><span class="sig-loader" aria-hidden="true"><i></i><i></i><i></i><i></i></span> reading {reading.map(m => m.name).join(", ")}…</p>
        {:else if entries.length === 0 && !showOnboarding}
          <p class="meta empty-msg">no conversations here yet</p>
        {/if}
      </div>
    </section>
  </div>

  <PromptBox tab={null} />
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
  }

  .home-scroll {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    margin: 0 calc(-1 * var(--margin));
    padding: 14px var(--margin) 18px;
    mask-image: linear-gradient(#000 calc(100% - 14px), transparent);
  }

  .onboard-wrap {
    display: flex;
    justify-content: center;
    padding: 26px 0 12px;
  }
  .onboard-card {
    width: 100%;
    max-width: 580px;
    padding: 20px 22px;
    border: 1px solid var(--rule);
    border-radius: var(--radius-md);
    background: var(--raised);
  }
  .onboard-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
  }
  .onboard-brand {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    font-size: 16px;
    letter-spacing: -0.02em;
    color: var(--fg);
  }
  .onboard-mark { display: block; }
  :global([data-theme="dark"]) .onboard-mark { filter: invert(1); }
  .onboard-x {
    width: 24px;
    height: 24px;
    padding: 0;
    border: 0;
    border-radius: 5px;
    background: transparent;
    color: var(--meta);
    font-size: 15px;
    cursor: pointer;
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }
  .onboard-x:hover { background: var(--hover); color: var(--fg); }
  .onboard-sub {
    margin: 6px 0 14px;
    color: var(--mute);
    font-size: var(--small);
    line-height: 1.5;
  }
  .onboard-crumb {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 7px;
    list-style: none;
    margin: 0 0 16px;
    padding: 8px 11px;
    border: 1px solid var(--rule);
    border-radius: var(--radius-sm);
    background: var(--bg);
    font-size: 11.5px;
    color: var(--meta);
  }
  .onboard-crumb li { display: inline-flex; align-items: center; gap: 5px; }
  .onboard-crumb li.on { color: var(--fg); font-weight: 600; }
  .onboard-crumb li.done { color: var(--mute); }
  .ob-idx { font-variant-numeric: tabular-nums; font-weight: 700; color: var(--meta); }
  .onboard-crumb li.on .ob-idx { color: var(--fg); }
  .ob-sep { color: var(--meta); opacity: 0.45; }
  .onboard-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
  }

  /* Wrapping peer grid: compact 2-column on mobile, auto-fill on desktop */
  .magi {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(176px, 1fr));
    gap: 6px;
  }
  .magi-unit {
    position: relative;
    overflow: hidden;
    display: flex;
    flex-direction: column;
    justify-content: center;
    gap: 3px;
    min-height: 36px;
    padding: 7px 9px;
    text-align: left;
    border: 1px solid var(--rule-soft);
    border-radius: 6px;
    background: var(--raised);
    cursor: pointer;
    transition: background-color var(--t-fast) var(--ease), border-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  .magi-working {
    color: var(--fg);
    font-weight: 500;
  }
  .magi-unit.hidden-peer {
    opacity: 0.58;
    border-style: dashed;
  }
  .magi-unit.on {
    background: var(--recessed);
    color: var(--fg);
  }
  .magi-top {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
  }
  .magi-name {
    flex: 1;
    min-width: 0;
    font-size: 12.5px;
    font-weight: 700;
    color: inherit;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .magi-more {
    flex-shrink: 0;
    padding: 0 3px;
    border: 0;
    border-radius: var(--radius-sm);
    background: none;
    color: var(--meta);
    font-size: 13px;
    line-height: 1;
    cursor: pointer;
    opacity: 0.55;
    transition: opacity var(--t-fast) var(--ease), background-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  .magi-more:hover {
    opacity: 1;
    background: var(--hover);
    color: var(--fg);
  }
  .magi-bot {
    display: flex;
    align-items: center;
    font-size: 11px;
    color: var(--meta);
    min-width: 0;
  }
  .magi-bot span {
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .magi-unit.on .magi-bot { color: var(--mute); }
  .magi-unit.down .magi-bot { color: var(--rupture); }
  .magi-pair {
    justify-content: center;
    align-items: center;
    text-align: center;
    border: 1px solid var(--rule-soft);
    background: transparent;
    color: var(--mute);
  }
  .magi-pair-title {
    font-size: 12px;
    font-weight: 600;
    color: var(--mute);
  }
  @media (max-width: 640px) {
    .magi {
      grid-template-columns: repeat(2, minmax(0, 1fr));
      gap: 6px;
    }
  }
  @media (hover: hover) {
    .magi-unit:hover:not(.on) {
      background: var(--hover);
      border-color: var(--rule);
    }
    .magi-pair:hover .magi-pair-title {
      color: var(--fg);
    }
  }

  .summary-bar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 8px 0 4px;
  }
  .summary-actions {
    display: inline-flex;
    align-items: center;
    gap: 10px;
    flex-shrink: 0;
  }
  .hidden-toggle {
    padding: 2px 6px;
    border: 0;
    border-radius: var(--radius-sm);
    background: none;
    font-size: 11.5px;
    font-weight: 500;
    color: var(--meta);
    cursor: pointer;
    transition: background-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  .hidden-toggle:hover {
    background: var(--hover);
    color: var(--fg);
  }
  .summary {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    font-size: 12px;
    font-weight: 500;
    color: var(--meta);
  }
  .summary.asks { color: var(--rupture); font-weight: 700; }
  .browse-btn { font-size: 12px; color: var(--fg); }

  .folder-strip {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 5px;
    padding: 4px 0 8px;
  }
  .folder-pill {
    display: inline-flex;
    align-items: baseline;
    gap: 5px;
    max-width: 100%;
    padding: 3px 9px;
    border: 1px solid var(--rule-soft);
    border-radius: 5px;
    background: var(--raised);
    color: var(--mute);
    font-size: 11.5px;
    font-weight: 500;
    cursor: pointer;
    transition: background-color var(--t-fast) var(--ease), border-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  .folder-pill span {
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .folder-pill small {
    font-size: 10px;
    color: var(--meta);
    opacity: 0.85;
  }
  .folder-pill.on {
    background: var(--fg);
    border-color: transparent;
    color: var(--bg);
    font-weight: 600;
  }
  .folder-pill.on small { color: var(--bg); opacity: 0.72; }
  .folder-pill.browse {
    background: transparent;
    color: var(--mute);
  }
  @media (hover: hover) {
    .folder-pill:hover:not(.on) {
      background: var(--hover);
      color: var(--fg);
    }
  }

  .launch-line {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    padding: 6px 10px;
    margin-top: 4px;
    border: 1px solid var(--rule);
    border-radius: var(--radius-sm);
    background: var(--raised);
    text-align: left;
    font-size: var(--small);
    color: var(--fg);
    cursor: pointer;
    animation: drop-in var(--t-fast) var(--ease);
  }
  .launch-line .x { margin-left: auto; font-size: 15px; }

  .home-section {
    margin-top: 10px;
  }

  .entries {
    margin-top: 0;
  }
  .entry-row {
    display: flex;
    align-items: center;
    gap: 10px;
    width: 100%;
    padding: 8px 6px;
    border: 0;
    border-bottom: 1px solid var(--rule-soft);
    background: transparent;
    text-align: left;
    font-size: var(--body);
    cursor: pointer;
    transition: background-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  .entry-title {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .entry-row.open .entry-title { font-weight: 650; color: var(--fg); }
  .entry-row.live .entry-title { font-weight: 700; }
  .entry-row.asks .entry-title { font-weight: 700; color: var(--fg); }
  .entry-meta {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    flex-shrink: 0;
    font-size: 12px;
    color: var(--meta);
  }
  .entry-meta.asks { color: var(--rupture); font-weight: 700; }
  .meta-live {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    color: var(--fg);
    font-weight: 500;
  }
  .entry-act,
  .entry-x {
    flex-shrink: 0;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    padding: 2px 5px;
    border: 0;
    border-radius: var(--radius-sm);
    background: none;
    color: var(--meta);
    font-size: 15px;
    line-height: 1;
    cursor: pointer;
    opacity: 0;
    transition: opacity var(--t-fast) var(--ease), background-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  .entry-act:hover,
  .entry-x:hover {
    background: var(--recessed);
    color: var(--fg);
  }
  @media (hover: hover) {
    .entry-row:hover {
      background: var(--hover);
      color: var(--fg);
    }
    .entry-row:hover .entry-act,
    .entry-row:focus-within .entry-act,
    .entry-row:hover .entry-x,
    .entry-row:focus-within .entry-x {
      opacity: 1;
    }
  }
  @media (hover: none) {
    .entry-act,
    .entry-x { opacity: 0.7; }
  }
  .reading {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 18px 0;
  }
  .empty-msg { padding: 18px 0; }
</style>
