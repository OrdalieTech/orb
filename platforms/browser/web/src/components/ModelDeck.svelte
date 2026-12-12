<script>
  import { untrack } from "svelte";
  import { orb } from "../lib/store.svelte.js";
  import { fuzzyFilterModels } from "../lib/modelSearch.js";
  import { handleListKeydown, providerHasAccount, providerLabel } from "../lib/utils.js";

  let query = $state("");
  let providerFilter = $state("");
  let deckAt = $state(0);
  let pointerUnlocked = $state(false);
  let filterEl = $state(null);

  let activeTab = $derived(orb.modelDeckTab || orb.getTab(orb.activeTabId()));
  let aim = $derived.by(() => {
    void orb.aimVersion;
    void orb.home;
    void orb.state;
    return orb.getAim();
  });
  let targetMachine = $derived(activeTab ? orb.getMachine(activeTab.peer) : aim.machine);
  let peerId = $derived(targetMachine?.id || "");
  let whereLabel = $derived(targetMachine ? (targetMachine.self ? "this tab" : targetMachine.name) : "");
  let def = $derived(orb.defaultsByPeer[peerId] || null);
  let source = $derived(
    activeTab ||
      (def ? { model: def.default, models: def.models || [], levels: def.levels || [], thinking: def.thinking } : { models: [] }),
  );
  let providers = $derived(orb.providersByPeer[peerId] || []);
  let places = $derived([...orb.launchers(), ...(orb.getMachine(orb.state.self) ? [orb.getMachine(orb.state.self)] : [])]);

  function providerInfo(id) {
    return providers.find(p => p.id === id);
  }

  let allAccounts = $derived(orb.accountsByPeer[peerId] || []);
  let mineProvider = $derived(source.model?.split("/")[0] || "");

  function tightestAcctWindow(acct) {
    if (!acct?.windows?.length) return null;
    return [...acct.windows].sort((x, y) => x.left - y.left)[0];
  }

  function formatReset(resets) {
    if (!resets) return "";
    const d = new Date(resets);
    if (Number.isNaN(d.getTime())) return "";
    const sameDay = d.toDateString() === new Date().toDateString();
    return sameDay
      ? d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })
      : d.toLocaleString([], { weekday: "short", hour: "2-digit", minute: "2-digit" });
  }

  let availableProviders = $derived.by(() => {
    const set = new Set((source.models || []).map(id => id.split("/")[0]).filter(Boolean));
    return [...set]
      .sort((x, y) => {
        const xm = Number(x === mineProvider), ym = Number(y === mineProvider);
        if (xm !== ym) return ym - xm;
        const xs = Number(providerHasAccount(providerInfo(x)));
        const ys = Number(providerHasAccount(providerInfo(y)));
        if (xs !== ys) return ys - xs;
        return x.localeCompare(y);
      })
      .map(id => {
        const accts = allAccounts.filter(a => a.provider === id);
        const active = accts.find(a => a.active) || accts[0] || null;
        const tight = tightestAcctWindow(active);
        return {
          id,
          label: providerLabel(providerInfo(id), id),
          badge: tight ? `${Math.round(tight.left)}%` : active?.name || "",
          alarm: !!tight && tight.left < 15,
        };
      });
  });

  let scopedModels = $derived(
    providerFilter
      ? (source.models || []).filter(id => id.split("/")[0] === providerFilter)
      : source.models || [],
  );
  let isSearching = $derived(query.trim().length > 0);
  let filteredModels = $derived(
    fuzzyFilterModels(scopedModels, query, id => providerInfo(id)?.name || ""),
  );

  let grouped = $derived.by(() => {
    if (isSearching) return [];
    const map = new Map();
    for (const id of filteredModels) {
      const p = id.split("/")[0];
      if (!map.has(p)) map.set(p, []);
      map.get(p).push(id);
    }
    const keys = [...map.keys()].sort((x, y) => {
      const xm = Number(x === mineProvider), ym = Number(y === mineProvider);
      if (xm !== ym) return ym - xm;
      const xs = Number(providerHasAccount(providerInfo(x)));
      const ys = Number(providerHasAccount(providerInfo(y)));
      if (xs !== ys) return ys - xs;
      return x.localeCompare(y);
    });
    return keys.map(p => ({ provider: p, info: providerInfo(p), models: map.get(p) }));
  });

  // Flat list of selectable model entries for keyboard ↑/↓/Enter
  let flatList = $derived(
    isSearching
      ? filteredModels.map(id => ({ id }))
      : grouped.flatMap(g => g.models.map(id => ({ id }))),
  );

  let focusedProvider = $derived(providerFilter || mineProvider);
  let providerAccounts = $derived(
    allAccounts.filter(a => a.provider === focusedProvider),
  );

  $effect(() => {
    if (orb.modelDeckOpen) {
      query = "";
      providerFilter = "";
      deckAt = 0;
      pointerUnlocked = false;
      const pid = peerId;
      if (pid) untrack(() => orb.refreshPeerMeta(pid));
      requestAnimationFrame(() => filterEl?.focus());
    }
  });

  function close() {
    orb.modelDeckOpen = false;
    orb.bumpFocus();
  }

  function chooseModel(id) {
    if (activeTab) {
      orb.send({ do: "model", tab: activeTab.id, name: id });
    } else if (peerId) {
      orb.setDefaultModel(peerId, id);
    }
    close();
  }

  function chooseLevel(level) {
    if (activeTab) {
      orb.send({ do: "thinking", tab: activeTab.id, name: level });
    } else if (peerId && source.model) {
      orb.setDefaultModel(peerId, source.model, level);
    }
  }

  let deckListEl = $state(null);
  let lastPtrX = -1;
  let lastPtrY = -1;

  function onListPointerMove(e) {
    if (lastPtrX < 0) { lastPtrX = e.clientX; lastPtrY = e.clientY; return; }
    const dx = e.clientX - lastPtrX;
    const dy = e.clientY - lastPtrY;
    if (dx * dx + dy * dy >= 4) {
      lastPtrX = e.clientX;
      lastPtrY = e.clientY;
      pointerUnlocked = true;
    }
  }

  function onKeyDown(e) {
    // A focused button owns Enter; the list select would preventDefault its click.
    if (e.key === "Enter" && e.target instanceof HTMLButtonElement) return;
    if (!query && (e.key === "ArrowLeft" || e.key === "ArrowRight") && source.levels?.length) {
      e.preventDefault();
      const idx = Math.max(0, source.levels.indexOf(source.thinking));
      const next = source.levels[(idx + (e.key === "ArrowRight" ? 1 : -1) + source.levels.length) % source.levels.length];
      if (next) chooseLevel(next);
      return;
    }
    handleListKeydown(e, {
      count: flatList.length,
      index: deckAt,
      ctrlNP: true,
      onClose: close,
      onIndex: next => {
        pointerUnlocked = false;
        lastPtrX = -1;
        deckAt = next;
        queueMicrotask(() => deckListEl?.querySelector(".mdl-row.hi")?.scrollIntoView({ block: "nearest" }));
      },
      onSelect: idx => {
        const target = flatList[idx];
        if (target) chooseModel(target.id);
      },
    });
  }
</script>

{#if orb.modelDeckOpen}
  <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
  <div class="backdrop" role="dialog" aria-modal="true" aria-label="Model and reasoning" tabindex="-1" onclick={e => { if (e.target === e.currentTarget) close(); }} onkeydown={onKeyDown}>
    <div class="deck">
      <div class="drag-handle" aria-hidden="true"></div>
      <div class="deck-head">
        <div class="head-left">
          <i class="led round" style="--hue: var(--hue{targetMachine?.hue || 0})"></i>
          <strong>{source.model?.split("/").slice(1).join("/") || "none"}</strong>
        </div>
        <div class="head-right">
          {#if activeTab && def?.default && activeTab.model && activeTab.model !== def.default}
            <button type="button" class="btn subtle" onclick={() => orb.setDefaultModel(peerId, activeTab.model, activeTab.thinking)}>
              make default
            </button>
          {/if}
          {#if peerId}
            <button
              type="button"
              class="btn plain prov-head-btn"
              onclick={() => { close(); orb.openSettings("providers", peerId); }}
            >
              providers ›
            </button>
          {/if}
        </div>
      </div>

      {#if !activeTab && places.length > 1}
        <div class="places" role="group" aria-label="Target machine">
          {#each places as d (d.id)}
            <button
              type="button"
              class="place-chip"
              class:on={d.id === peerId}
              aria-pressed={d.id === peerId}
              onclick={() => orb.aimAt(d.id)}
            >
              <i class="led round" style="--hue: var(--hue{d.hue || 0})"></i>
              <span>{d.self ? "this tab" : d.name}</span>
            </button>
          {/each}
        </div>
      {/if}

      <input
        bind:this={filterEl}
        class="deck-filter"
        bind:value={query}
        oninput={() => { deckAt = 0; pointerUnlocked = false; }}
        placeholder="Search…"
        autocomplete="off"
        spellcheck="false"
      />

      {#if availableProviders.length > 1}
        <div class="prov-pills" role="group" aria-label="Filter by provider">
          <button
            type="button"
            class="prov-pill"
            class:on={!providerFilter}
            aria-pressed={!providerFilter}
            onclick={() => { providerFilter = ""; deckAt = -1; }}
          >
            all
          </button>
          {#each availableProviders as p (p.id)}
            <button
              type="button"
              class="prov-pill"
              class:on={providerFilter === p.id}
              aria-pressed={providerFilter === p.id}
              onclick={() => { providerFilter = providerFilter === p.id ? "" : p.id; deckAt = -1; }}
            >
              <span>{p.label}</span>
              {#if p.badge}
                <small class:alarm={p.alarm}>{p.badge}</small>
              {/if}
            </button>
          {/each}
        </div>
      {/if}

      <!-- svelte-ignore a11y_no_static_element_interactions -->
      <div class="deck-list scroll" class:kb-nav={!pointerUnlocked} bind:this={deckListEl} onpointermove={onListPointerMove}>
        {#if isSearching}
          {#if filteredModels.length > 0}
            <p class="sec-lbl">matches · {filteredModels.length}</p>
            {#each filteredModels as id, idx (id)}
              {@const prov = id.split("/")[0]}
              {@const pLabel = providerInfo(prov)?.name || prov}
              <!-- svelte-ignore a11y_no_static_element_interactions -->
              <div
                class="mdl-row"
                class:on={id === source.model}
                class:hi={idx === deckAt}
                onmouseenter={() => { if (pointerUnlocked) deckAt = idx; }}
              >
                <button type="button" class="mdl-pick" onclick={() => chooseModel(id)}>
                  <span class="mdl-main">
                    <span class="mdl-short">{id.split("/").slice(1).join("/") || id}</span>
                    <small class="mdl-prov">{pLabel}</small>
                  </span>
                </button>
                {#if activeTab && peerId && id !== def?.default}
                  <button
                    type="button"
                    class="mdl-set-def"
                    onclick={e => { e.stopPropagation(); orb.setDefaultModel(peerId, id); orb.showToast("default model updated"); }}
                  >set default</button>
                {/if}
                {#if id === source.model}<span class="mdl-check" aria-hidden="true">✓</span>{/if}
              </div>
            {/each}
          {/if}
        {:else}
          {#each grouped as g (g.provider)}
            <p class="sec-lbl">{[g.info?.name || g.provider, g.info?.holds, `${g.models.length}`].filter(Boolean).join(" · ")}</p>
            {#each g.models as id (id)}
              {@const flatIdx = flatList.findIndex(f => f.id === id)}
              <!-- svelte-ignore a11y_no_static_element_interactions -->
              <div
                class="mdl-row"
                class:on={id === source.model}
                class:hi={flatIdx === deckAt}
                onmouseenter={() => { if (pointerUnlocked) deckAt = flatIdx; }}
              >
                <button type="button" class="mdl-pick" onclick={() => chooseModel(id)}>
                  <span>{id.split("/").slice(1).join("/")}</span>
                </button>
                {#if activeTab && peerId && id !== def?.default}
                  <button
                    type="button"
                    class="mdl-set-def"
                    onclick={e => { e.stopPropagation(); orb.setDefaultModel(peerId, id); orb.showToast("default model updated"); }}
                  >set default</button>
                {/if}
                {#if id === source.model}<span class="mdl-check" aria-hidden="true">✓</span>{/if}
              </div>
            {/each}
          {/each}
        {/if}

        {#if filteredModels.length === 0}
          <p class="meta empty-note">{query ? "no model matches" : targetMachine && !def && !activeTab ? "reading models…" : "no models available"}</p>
        {/if}

        {#if peerId && peerId !== orb.state.self}
          <button
            type="button"
            class="btn plain add-prov"
            onclick={() => { close(); orb.openSettings("providers", peerId); }}
          >
            + connect a provider
          </button>
        {/if}
      </div>

      {#if providerAccounts.length > 0}
        <div class="acct-sec">
          <p class="sec-lbl">account · {providerInfo(focusedProvider)?.name || focusedProvider}{whereLabel ? ` · ${whereLabel}` : ""}</p>
          {#each providerAccounts as a (a.id)}
            {@const tight = tightestAcctWindow(a)}
            {@const resetStr = tight ? formatReset(tight.resets) : ""}
            {@const pct = tight ? Math.max(0, Math.min(100, Math.round(tight.left))) : null}
            <button
              type="button"
              class="acct-row"
              class:on={a.active}
              onclick={() => orb.switchAccount(peerId, a.provider, a.id)}
            >
              <div class="acct-top">
                <i class="led round" style="--hue: {a.active ? 'var(--fg)' : 'var(--rule)'}"></i>
                <span class="acct-name">{a.name}</span>
                {#if pct !== null}
                  <small class="acct-quota" class:alarm={pct < 15}>
                    {pct}%{resetStr ? ` · ${resetStr}` : ""}
                  </small>
                {/if}
              </div>
              {#if pct !== null}
                <div class="acct-bar" aria-hidden="true">
                  <div class="acct-fill" class:alarm={pct < 15} style="width: {pct}%"></div>
                </div>
              {/if}
            </button>
          {/each}
        </div>
      {/if}

      {#if (source.levels || []).length > 0}
        <div class="levels-sec">
          <span class="sec-lbl">reasoning</span>
          <div class="lvl-seg">
            {#each source.levels as l (l)}
              <button
                type="button"
                class:on={l === source.thinking}
                onclick={() => chooseLevel(l)}
              >
                {l.replace("minimal", "min").replace("medium", "med")}
              </button>
            {/each}
          </div>
        </div>
      {/if}
    </div>
  </div>
{/if}

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    z-index: 20;
    display: grid;
    /* One screen-wide track: an auto one grows to a long model id, and the deck's 100% with it. */
    grid-template-columns: minmax(0, 1fr);
    place-items: center;
    padding: var(--margin);
    background: var(--backdrop);
    animation: backdrop-in 100ms var(--ease);
  }
  .deck {
    width: min(460px, 100%);
    max-height: min(600px, 84dvh);
    display: flex;
    flex-direction: column;
    padding: 14px;
    border: 1px solid var(--rule);
    border-radius: var(--radius-md);
    background: var(--raised);
    animation: sheet-in 120ms var(--ease);
  }
  .drag-handle {
    display: none;
    width: 32px;
    height: 3px;
    margin: -4px auto 10px;
    border-radius: 99px;
    background: var(--rule);
    flex-shrink: 0;
  }
  @keyframes sheet-up {
    from { transform: translateY(100%); }
    to { transform: translateY(0); }
  }
  @media (max-width: 640px) {
    .backdrop {
      align-items: end;
      padding: 0;
    }
    .deck {
      width: 100%;
      max-height: 82dvh;
      border-radius: 14px 14px 0 0;
      border-bottom: 0;
      padding-bottom: max(14px, env(safe-area-inset-bottom));
      animation: sheet-up 180ms var(--ease);
    }
    .drag-handle {
      display: block;
    }
  }
  .deck-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 2px 2px 10px;
  }
  .head-left {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }
  .head-left strong {
    font-size: 15px;
    font-weight: 600;
    letter-spacing: -0.02em;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .head-right {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    flex-shrink: 0;
  }
  .prov-head-btn {
    font-size: 12px;
    color: var(--mute);
  }
  .prov-head-btn:hover { color: var(--fg); }

  /* Machined segmented machine selector */
  .places {
    display: flex;
    gap: 2px;
    padding: 2px;
    margin-bottom: 8px;
    background: var(--recessed);
    border: 1px solid var(--rule);
    border-radius: 6px;
  }
  .place-chip {
    flex: 1;
    min-width: 0;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 6px;
    padding: 5px 8px;
    font-size: 11.5px;
    font-weight: 600;
    border: 1px solid transparent;
    border-radius: 4px;
    background: transparent;
    color: var(--mute);
    cursor: pointer;
    transition: background-color var(--t-fast) var(--ease), border-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  .place-chip span {
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .place-chip:hover:not(.on) { color: var(--fg); }
  .place-chip.on {
    background: var(--raised);
    border-color: transparent;
    color: var(--fg);
  }

  /* Recessed LCD search input */
  .deck-filter {
    width: 100%;
    padding: 7px 10px;
    margin-bottom: 8px;
    border: 1px solid var(--rule);
    border-radius: 5px;
    background: var(--recessed);
    font-size: var(--small);
  }
  .deck-filter:focus-visible {
    outline: 0;
  }

  .prov-pills {
    display: flex;
    flex-wrap: wrap;
    gap: 5px;
    margin-bottom: 8px;
  }
  .prov-pill {
    display: inline-flex;
    align-items: baseline;
    gap: 5px;
    padding: 3px 9px;
    border: 1px solid var(--rule-soft);
    border-radius: var(--radius-sm);
    background: var(--bg);
    color: var(--mute);
    font-size: 11.5px;
    font-weight: 600;
    cursor: pointer;
    transition: background-color var(--t-fast) var(--ease), border-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  .prov-pill small {
    font-size: 10.5px;
    font-weight: 500;
    color: var(--meta);
  }
  .prov-pill small.alarm { color: var(--rupture); font-weight: 700; }
  .prov-pill:hover:not(.on) { background: var(--hover); color: var(--fg); }
  .prov-pill.on {
    background: var(--fg);
    border-color: transparent;
    color: var(--bg);
  }
  .prov-pill.on small { color: var(--bg); opacity: 0.8; }
  .prov-pill.on small.alarm { color: var(--rupture); opacity: 1; }

  .deck-list {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding-right: 2px;
  }
  .sec-lbl {
    margin: 10px 6px 4px;
    font-size: 11px;
    font-weight: 600;
    color: var(--meta);
  }
  .mdl-row {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    padding: 0 9px 0 0;
    border: 0;
    border-bottom: 1px solid var(--rule-soft);
    border-radius: 4px;
    background: none;
    text-align: left;
    font-size: 12.5px;
    transition: background-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  .mdl-pick {
    flex: 1;
    min-width: 0;
    display: flex;
    align-items: center;
    padding: 7px 0 7px 9px;
    border: 0;
    background: none;
    color: inherit;
    font: inherit;
    text-align: left;
    cursor: pointer;
  }
  .mdl-pick > span {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .mdl-main {
    display: flex;
    align-items: baseline;
    gap: 8px;
  }
  .mdl-short {
    flex: 0 1 auto !important;
  }
  .mdl-prov {
    flex-shrink: 0;
    font-size: 11px;
    color: var(--meta);
  }
  .mdl-check {
    flex-shrink: 0;
    font-size: 12px;
    font-weight: 700;
    color: var(--fg);
  }
  .mdl-set-def {
    flex-shrink: 0;
    padding: 2px 6px;
    border: 1px solid var(--rule-soft);
    border-radius: var(--radius-sm);
    background: var(--bg);
    color: var(--meta);
    font-size: 10.5px;
    font-weight: 600;
    cursor: pointer;
    opacity: 0;
    pointer-events: none;
    transition: opacity var(--t-fast) var(--ease), color var(--t-fast) var(--ease), border-color var(--t-fast) var(--ease);
  }
  .mdl-set-def:hover {
    color: var(--fg);
    border-color: var(--rule-focus);
  }
  .mdl-row:hover .mdl-set-def,
  .mdl-row:focus-within .mdl-set-def {
    opacity: 1;
    pointer-events: auto;
  }
  @media (hover: none) {
    .mdl-set-def {
      opacity: 1;
      pointer-events: auto;
    }
  }
  .mdl-row.on { font-weight: 600; background: var(--recessed); }
  .mdl-row.hi { background: var(--hover); }
  @media (hover: hover) { .mdl-row:hover { background: var(--hover); } }

  .empty-note { padding: 12px 8px; }
  .add-prov { margin-top: 6px; }

  /* Compact account row with thin monochrome hairline bar */
  .acct-sec {
    margin-top: 8px;
    padding-top: 6px;
    border-top: 1px solid var(--rule-soft);
  }
  .acct-sec .sec-lbl {
    margin: 2px 4px 5px;
  }
  .acct-row {
    display: flex;
    flex-direction: column;
    gap: 5px;
    width: 100%;
    padding: 6px 8px;
    border: 0;
    border-radius: 4px;
    background: none;
    text-align: left;
    font-size: 12px;
    cursor: pointer;
    transition: background-color var(--t-fast) var(--ease);
  }
  .acct-row.on { background: var(--recessed); font-weight: 600; }
  @media (hover: hover) { .acct-row:hover:not(.on) { background: var(--hover); } }
  .acct-top {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    min-width: 0;
  }
  .acct-name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .acct-quota {
    flex-shrink: 0;
    font-size: 11px;
    color: var(--meta);
    font-variant-numeric: tabular-nums;
  }
  .acct-quota.alarm {
    color: var(--rupture);
    font-weight: 700;
  }
  .acct-bar {
    width: 100%;
    height: 2px;
    background: var(--rule-soft);
    border-radius: 1px;
    overflow: hidden;
  }
  .acct-fill {
    height: 100%;
    background: var(--fg);
  }
  .acct-fill.alarm {
    background: var(--rupture);
  }

  /* Machined TE Reasoning Step Track */
  .levels-sec {
    margin-top: 10px;
    padding-top: 8px;
    border-top: 1px solid var(--rule-soft);
  }
  .levels-sec .sec-lbl {
    display: block;
    margin: 0 2px 6px;
  }
  .lvl-seg {
    display: flex;
    gap: 2px;
    padding: 2px;
    background: var(--recessed);
    border: 1px solid var(--rule);
    border-radius: 6px;
  }
  .lvl-seg button {
    flex: 1;
    padding: 6px 0;
    border: 0;
    border-radius: 4px;
    background: transparent;
    font-size: 11.5px;
    font-weight: 600;
    color: var(--mute);
    cursor: pointer;
    transition: background-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  .lvl-seg button:hover:not(.on) { color: var(--fg); }
  .lvl-seg button.on {
    color: var(--bg);
    background: var(--fg);
  }
</style>
