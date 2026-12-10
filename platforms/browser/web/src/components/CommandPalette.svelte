<script>
  import { orb } from "../lib/store.svelte.js";
  import { fileIconName, handleListKeydown, named, SHORTCUT_GROUPS, stepGallery } from "../lib/utils.js";
  import Icon from "./Icon.svelte";

  // 1. Universal Cmd/Ctrl+K Command Palette
  let palQuery = $state("");
  let palAt = $state(0);
  let pointerUnlocked = $state(false);
  let palInput = $state(null);
  let showArchived = $state(false);
  let archivedEntries = $state([]);
  let archivedLoading = $state(false);
  let palFindMatches = $state([]);
  let palFindTimer = null;
  let palFindSeq = 0;

  async function toggleArchived() {
    showArchived = !showArchived;
    palAt = 0;
    if (showArchived) {
      archivedLoading = true;
      try {
        const res = await orb.ask("threads.archived");
        archivedEntries = res?.entries ?? [];
      } catch {
        archivedEntries = [];
      } finally {
        archivedLoading = false;
      }
    }
    requestAnimationFrame(() => palInput?.focus());
  }

  function archiveThread(entry) {
    orb.archiveEntry(entry.key, true);
  }

  function unarchiveThread(entry) {
    archivedEntries = archivedEntries.filter(x => x.key !== entry.key);
    orb.archiveEntry(entry.key, false);
  }

  let paletteItems = $derived.by(() => {
    if (!orb.paletteOpen) return [];
    const q = palQuery.trim().toLowerCase();
    if (showArchived) {
      const items = archivedEntries.map(e => ({
        group: "archived",
        label: named(e.title),
        detail: orb.getMachine(e.machine)?.name || e.cwd || "",
        hue: orb.getMachine(e.machine)?.hue || 0,
        entry: e,
        run: () => unarchiveThread(e),
      }));
      if (!q) return items.slice(0, 80);
      return items.filter(it => `${it.label} ${it.detail || ""}`.toLowerCase().includes(q)).slice(0, 80);
    }
    const items = [
      { group: "navigate", icon: "home", label: "Home", detail: "all devices & threads", kbd: "Alt+H", run: () => orb.focus("") },
      { group: "navigate", icon: "grid", label: "Overview grid", detail: "live cards of open tabs", kbd: "Ctrl+G", run: () => orb.toggleOverview() },
      { group: "navigate", icon: "split-h", label: "Toggle workspace carousel", detail: orb.carouselEnabled ? "on · centered single-pane with live peeks" : "off · full-width single-pane", kbd: "Alt+\\", run: () => orb.toggleCarousel() },
      { group: "navigate", icon: "shared", label: "Mitosis map", detail: "organic topology of devices, sessions & peer links", run: () => orb.toggleMitosisMap() },
      { group: "navigate", icon: "split-h", label: "Split right", detail: "open a pane to the right", kbd: "⌘/Alt+D", run: () => orb.splitActiveTile("right") },
      { group: "navigate", icon: "split-v", label: "Split down", detail: "open a pane below", kbd: "⌘/Alt+⇧D", run: () => orb.splitActiveTile("bottom") },
      ...(orb.isSplit
        ? [
            { group: "navigate", icon: "grid", label: orb.zoomedTileId ? "Restore split" : "Zoom tile", detail: "expand active pane to full screen", kbd: "⌘⇧↩", run: () => orb.toggleZoomTile() },
            { group: "navigate", icon: "split-h", label: "Even out tiles", detail: "equalize split pane sizes", kbd: "Alt+⇧=", run: () => orb.equalizeTiles() },
            { group: "navigate", icon: "x", label: "Close split tile", detail: "close the active pane", kbd: "Alt+⇧W", run: () => orb.closeTile() },
          ]
        : []),
      { group: "navigate", icon: "options", label: "Model & reasoning deck", detail: "switch model or effort", kbd: "Ctrl+M", run: () => orb.openModelDeck() },
      { group: "navigate", icon: "options", label: "Cycle reasoning level", detail: "step thinking effort", kbd: "Shift+Tab", run: () => orb.cycleReasoning() },
      { group: "navigate", icon: "terminal", label: "Toggle tool outputs", detail: "expand or collapse tool runs", kbd: "Ctrl+O", run: () => orb.toggleToolsExpanded() },
      { group: "navigate", icon: "settings", label: "Settings · General", detail: "theme, defaults, shortcuts", kbd: "⌘,", run: () => orb.openSettings("general", orb.defaultPeer()) },
      { group: "navigate", icon: "settings", label: "Settings · Providers", detail: "accounts, quotas, sign-in", run: () => orb.openSettings("providers", orb.defaultPeer()) },
      { group: "navigate", icon: "settings", label: "Settings · Plugins", detail: "toggle capabilities", run: () => orb.openSettings("plugins", orb.defaultPeer()) },
      { group: "navigate", icon: "terminal", label: "MCP servers", detail: "remote & local MCP tools, OAuth sign-in", run: () => orb.openSettings("mcp", "") },
      { group: "navigate", icon: "shared", label: "Settings · Mitosis", detail: "devices, sync group, updates", run: () => orb.openSettings("mitosis", orb.defaultPeer()) },
      { group: "navigate", icon: "reload", label: "Check for updates", detail: orb.latestRelease ? `latest ${orb.latestRelease}` : "release check", run: () => orb.checkForUpdates(true) },
      { group: "navigate", icon: "shared", label: "Pair / Spread Mitosis", detail: "SSH spread, invite link, code, or join", run: () => (orb.spreadModalOpen = true) },
      { group: "navigate", icon: "keyboard", label: "Keyboard shortcuts", detail: "full reference", kbd: "?", run: () => (orb.shortcutsOpen = true) },
      { group: "navigate", icon: "options", label: `Theme: ${orb.theme}`, detail: "cycle auto → light → dark", run: () => orb.applyTheme({ auto: "light", light: "dark", dark: "auto" }[orb.theme] || "auto") },
      ...(orb.state.tabs || []).map(c => ({
        group: "open",
        label: named(c.title),
        detail: c.where,
        hue: orb.getMachine(c.peer)?.hue || 0,
        run: split => (split ? orb.splitActiveTile(split, c.id) : orb.focus(c.id)),
      })),
      ...(orb.launchers() || []).map(m => ({
        group: "devices",
        label: `Browse folders on ${m.name}`,
        detail: "remote folder explorer",
        hue: m.hue,
        run: () => (orb.explorerPeer = m.id),
      })),
      ...(orb.home.entries || [])
        .filter(e => !e.open && (e.machine !== orb.state.self || orb.launchers().length === 0))
        .slice(0, 120)
        .map(e => ({
          group: "threads",
          label: named(e.title),
          detail: orb.getMachine(e.machine)?.name || "",
          hue: orb.getMachine(e.machine)?.hue || 0,
          entry: e,
          run: split => orb.openEntry(e.key, split),
        })),
    ];
    if (!q) return items.slice(0, 40);
    const baseFiltered = items
      .filter(it => `${it.label} ${it.detail || ""} ${it.group}`.toLowerCase().includes(q))
      .slice(0, 30);
    const fileItems = palFindMatches.map(m => ({
      group: "files",
      icon: fileIconName(m.name, !!m.dir),
      completeText: m.dir ? `${m.rel}/` : m.rel,
      label: m.dir ? `${m.rel}/` : m.rel,
      detail: m.machine === "mitosis" ? "mitosis shared" : m.machineName,
      run: split => {
        if (!m.dir) orb.openFile(m.machine, m.path, split);
      },
    }));
    return [...baseFiltered, ...fileItems].slice(0, 50);
  });

  $effect(() => {
    const q = palQuery.trim();
    const isOpen = orb.paletteOpen;
    const archived = showArchived;
    clearTimeout(palFindTimer);
    if (!isOpen || archived || !q) {
      palFindMatches = [];
      return;
    }
    const seq = ++palFindSeq;
    palFindTimer = setTimeout(async () => {
      const activeTab = orb.getTab(orb.activeTabId());
      const targets = [{ machine: "mitosis", name: "mitosis", root: "" }];
      if (activeTab?.peer && activeTab.peer !== orb.state.self) {
        const m = orb.getMachine(activeTab.peer);
        if (m?.connected) {
          targets.push({ machine: activeTab.peer, name: m.name || activeTab.peer, root: activeTab.cwd || "" });
        }
      }
      const results = await Promise.all(
        targets.map(t =>
          orb.fsFind(t.machine, t.root, q, 20)
            .then(r => (r?.matches || []).map(match => ({ ...match, machine: t.machine, machineName: t.name })))
            .catch(() => []),
        ),
      );
      if (seq !== palFindSeq) return;
      palFindMatches = results.flat().slice(0, 30);
    }, 110);
  });

  $effect(() => {
    if (orb.paletteOpen) {
      palQuery = "";
      palAt = 0;
      pointerUnlocked = false;
      showArchived = false;
      archivedEntries = [];
      archivedLoading = false;
      palFindMatches = [];
      requestAnimationFrame(() => palInput?.focus());
    }
  });

  let palListEl = $state(null);
  let palPtrX = -1;
  let palPtrY = -1;

  function onPalPointerMove(e) {
    if (palPtrX < 0) { palPtrX = e.clientX; palPtrY = e.clientY; return; }
    const dx = e.clientX - palPtrX;
    const dy = e.clientY - palPtrY;
    if (dx * dx + dy * dy >= 4) {
      palPtrX = e.clientX;
      palPtrY = e.clientY;
      pointerUnlocked = true;
    }
  }

  function onPalKey(e) {
    if (e.key === "Tab" && paletteItems[palAt]?.completeText) {
      e.preventDefault();
      palQuery = paletteItems[palAt].completeText;
      palAt = 0;
      pointerUnlocked = false;
      palPtrX = -1;
      return;
    }
    handleListKeydown(e, {
      count: paletteItems.length,
      index: palAt,
      ctrlNP: true,
      onClose: () => {
        orb.paletteOpen = false;
        orb.bumpFocus();
      },
      onIndex: next => {
        pointerUnlocked = false;
        palPtrX = -1;
        palAt = next;
        queueMicrotask(() => palListEl?.querySelector(".sheet-row.on")?.scrollIntoView({ block: "nearest" }));
      },
      onSelect: (idx, ev) => {
        const it = paletteItems[idx];
        if (!it) return;
        const split = ev.altKey ? (ev.shiftKey ? "bottom" : "right") : "";
        if (it.group === "archived") {
          it.run(split);
        } else {
          orb.paletteOpen = false;
          it.run(split);
        }
      },
    });
  }

  // 2. Generic Picker / Field modal (used for menus, confirmations, rename)
  let pickFilter = $state("");
  let pickAt = $state(0);
  let pickInput = $state(null);
  let pickBackdrop = $state(null);
  let shortcutsFilter = $state("");
  let shortcutsInput = $state(null);
  let shortcutGroups = $derived.by(() => {
    const actions = orb.state.actions;
    if (!Array.isArray(actions) || actions.length === 0) return SHORTCUT_GROUPS;
    const byGroup = new Map();
    for (const a of actions) {
      if (!a) continue;
      const keys = Array.isArray(a.keys_web) && a.keys_web.length > 0
        ? a.keys_web.join(" + ")
        : Array.isArray(a.keys) && a.keys.length > 0
          ? a.keys.join(" + ")
          : "";
      if (!keys) continue;
      const title = a.group || "General";
      if (!byGroup.has(title)) byGroup.set(title, []);
      byGroup.get(title).push([keys, a.label || a.title || a.id || ""]);
    }
    if (byGroup.size === 0) return SHORTCUT_GROUPS;
    return [...byGroup.entries()].map(([title, items]) => ({ title, items }));
  });

  let filteredShortcutGroups = $derived.by(() => {
    const q = shortcutsFilter.trim().toLowerCase();
    return shortcutGroups.map(g => ({
      ...g,
      items: q ? g.items.filter(([k, d]) => `${k} ${d} ${g.title}`.toLowerCase().includes(q)) : g.items,
    })).filter(g => g.items.length > 0);
  });

  $effect(() => {
    if (orb.shortcutsOpen) {
      shortcutsFilter = "";
      requestAnimationFrame(() => shortcutsInput?.focus());
    }
  });
  let imgBackdrop = $state(null);

  let pickShown = $derived.by(() => {
    const pk = orb.pickerState;
    if (!pk || pk.field) return [];
    const q = pickFilter.trim().toLowerCase();
    return (pk.options || []).filter(o => `${o.label} ${o.detail || ""}`.toLowerCase().includes(q));
  });

  $effect(() => {
    const pk = orb.pickerState;
    if (pk) {
      pickFilter = pk.field ? pk.value || "" : "";
      pickAt = Math.max(0, (pk.options || []).findIndex(o => o.on));
      requestAnimationFrame(() => (pickInput || pickBackdrop)?.focus());
    }
  });

  // 3. Zoomable Swipeable Image Gallery Viewer
  let imgZoom = $state(1);
  let viewerSrc = $state("");
  let touchStartX = 0;
  let touchStartY = 0;

  function stepViewer(delta) {
    const next = stepGallery(orb.viewerImage, delta);
    if (next !== orb.viewerImage) orb.viewerImage = next;
  }

  function onImgTouchStart(e) {
    if (imgZoom > 1 || e.touches.length !== 1) return;
    touchStartX = e.touches[0].clientX;
    touchStartY = e.touches[0].clientY;
  }

  function onImgTouchEnd(e) {
    if (imgZoom > 1 || !touchStartX || e.changedTouches.length !== 1) return;
    const dx = e.changedTouches[0].clientX - touchStartX;
    const dy = e.changedTouches[0].clientY - touchStartY;
    touchStartX = 0;
    touchStartY = 0;
    if (Math.abs(dx) > 48 && Math.abs(dx) > Math.abs(dy) * 1.2) {
      stepViewer(dx < 0 ? 1 : -1);
    }
  }

  $effect(() => {
    const v = orb.viewerImage;
    if (!v || !v.refs?.length) {
      viewerSrc = "";
      return;
    }
    imgZoom = 1;
    requestAnimationFrame(() => imgBackdrop?.focus());
    const ref = v.refs[v.index];
    if (!ref) {
      viewerSrc = "";
      return;
    }
    viewerSrc = orb.getCachedImage(ref, 2048) || "";
    let stale = false;
    orb
      .getImage(v.tabId, ref, 2048)
      .then(url => {
        if (!stale && url) viewerSrc = url;
      })
      .catch(() => {});
    if (v.index > 0) orb.getImage(v.tabId, v.refs[v.index - 1], 2048).catch(() => {});
    if (v.index + 1 < v.refs.length) orb.getImage(v.tabId, v.refs[v.index + 1], 2048).catch(() => {});
    return () => {
      stale = true;
    };
  });

  function onPickKey(e) {
    const pk = orb.pickerState;
    if (!pk) return;
    if (e.key === "Escape") {
      e.preventDefault();
      pk.resolve(null);
    } else if (!pk.field && (e.key === "ArrowDown" || e.key === "ArrowUp") && pickShown.length) {
      e.preventDefault();
      pickAt = (pickAt + (e.key === "ArrowDown" ? 1 : -1) + pickShown.length) % pickShown.length;
    } else if (e.key === "Enter") {
      e.preventDefault();
      if (pk.field) pk.resolve(pickFilter);
      else if (pickShown[pickAt]) pk.resolve(pickShown[pickAt].value ?? pickShown[pickAt].label);
    }
  }

  // (Image viewer state & effects are defined above)
</script>

<!-- Command Palette (Cmd/Ctrl+K) -->
{#if orb.paletteOpen}
  <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
  <div class="backdrop" role="dialog" aria-modal="true" aria-label="Command palette" tabindex="-1" onclick={e => { if (e.target === e.currentTarget) orb.paletteOpen = false; }} onkeydown={onPalKey}>
    <div class="sheet wide">
      <div class="sheet-head">
        <span class="hud-label"><span class="idx">GO</span><span>{showArchived ? "archived threads" : "command palette"}</span></span>
        <div class="sheet-head-actions">
          <button
            type="button"
            class="pal-toggle"
            class:on={showArchived}
            onclick={toggleArchived}
          >
            {showArchived ? "back to palette" : "show archived"}
          </button>
          <kbd>Esc</kbd>
        </div>
      </div>
      <input
        bind:this={palInput}
        class="sheet-in"
        bind:value={palQuery}
        oninput={() => { palAt = 0; pointerUnlocked = false; }}
        placeholder={showArchived ? "Filter archived threads…" : "Jump to conversation, thread, file, device, or action…"}
        autocomplete="off"
        spellcheck="false"
      />
      <!-- svelte-ignore a11y_no_static_element_interactions -->
      <div class="sheet-list scroll" class:kb-nav={!pointerUnlocked} bind:this={palListEl} onpointermove={onPalPointerMove}>
        {#if showArchived && archivedLoading}
          <p class="meta pad">loading archived threads…</p>
        {:else}
          {#each paletteItems as it, i}
            <div
              class="sheet-row"
              class:on={i === palAt}
              role="button"
              tabindex="0"
              onmouseenter={() => { if (pointerUnlocked) palAt = i; }}
              onclick={ev => {
                const split = ev.altKey ? (ev.shiftKey ? "bottom" : "right") : "";
                if (it.group === "archived") {
                  it.run(split);
                } else {
                  orb.paletteOpen = false;
                  it.run(split);
                }
              }}
              onkeydown={ev => {
                if (ev.key === "Enter" || ev.key === " ") {
                  ev.preventDefault();
                  if (it.group === "archived") {
                    it.run();
                  } else {
                    orb.paletteOpen = false;
                    it.run();
                  }
                }
              }}
              oncontextmenu={ev => {
                if (it.group === "threads" && it.entry && !it.entry.unstored) {
                  ev.preventDefault();
                  orb.paletteOpen = false;
                  orb.openThreadMenu(it.entry);
                }
              }}
            >
              {#if it.icon}
                <Icon name={it.icon} size={13} />
              {:else if it.hue !== undefined}
                <i class="led" style="--hue: var(--hue{it.hue})"></i>
              {/if}
              <span class="sr-lbl">{it.label}</span>
              {#if it.detail}<small class="sr-det">{it.detail}</small>{/if}
              {#if it.group === "threads" && it.entry && !it.entry.unstored}
                <button
                  type="button"
                  class="sr-act"
                  onclick={ev => { ev.stopPropagation(); archiveThread(it.entry); }}
                  aria-label="Archive thread"
                  title="Archive thread"
                >archive</button>
              {/if}
              {#if it.group === "archived" && it.entry}
                <button
                  type="button"
                  class="sr-act always"
                  onclick={ev => { ev.stopPropagation(); unarchiveThread(it.entry); }}
                  aria-label="Unarchive thread"
                >unarchive</button>
              {/if}
              {#if it.kbd}<kbd>{it.kbd}</kbd>{/if}
            </div>
          {/each}
          {#if paletteItems.length === 0}
            <p class="meta pad">{showArchived ? "no archived threads" : "nothing matches"}</p>
          {/if}
        {/if}
      </div>
    </div>
  </div>
{/if}

<!-- Generic Picker / Rename Sheet -->
{#if orb.pickerState}
  {@const pk = orb.pickerState}
  <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
  <div bind:this={pickBackdrop} class="backdrop" role="dialog" aria-modal="true" aria-label={pk.title} tabindex="-1" onclick={e => { if (e.target === e.currentTarget) pk.resolve(null); }} onkeydown={onPickKey}>
    <div class="sheet">
      <div class="sheet-head">
        <span class="hud-label"><span class="idx">·</span><span>{pk.title}</span></span>
        <kbd>Esc</kbd>
      </div>
      {#if pk.field || (pk.options || []).length >= 8}
        <input
          bind:this={pickInput}
          class="sheet-in"
          bind:value={pickFilter}
          oninput={() => { if (!pk.field) pickAt = 0; }}
          placeholder={pk.hint || (pk.field ? "" : "type to filter")}
          autocomplete="off"
          spellcheck="false"
        />
      {/if}
      {#if pk.field}
        <div class="field-actions">
          {#if pk.action}
            <button
              type="button"
              class="btn plain"
              style="margin-right: auto"
              onclick={() => { pk.resolve(null); pk.action.run(); }}
            >{pk.action.label}</button>
          {/if}
          <button type="button" class="btn subtle" onclick={() => pk.resolve(null)}>cancel</button>
          <button type="button" class="btn inverted" onclick={() => pk.resolve(pickFilter)}>save</button>
        </div>
      {:else}
        <div class="sheet-list scroll">
          {#each pickShown as o, i}
            <button
              type="button"
              class="sheet-row"
              class:on={i === pickAt}
              onclick={() => pk.resolve(o.value ?? o.label)}
            >
              {#if o.hue !== undefined}
                <i class="led" style="--hue: var(--hue{o.hue || 0})"></i>
              {/if}
              <span class="sr-lbl">{o.label}</span>
              {#if o.detail}<small class="sr-det">{o.detail}</small>{/if}
            </button>
          {/each}
        </div>
      {/if}
    </div>
  </div>
{/if}

<!-- Keyboard Shortcuts Reference (? / ⌘/) -->
{#if orb.shortcutsOpen}
  <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
  <div class="backdrop" role="dialog" aria-modal="true" aria-label="Keyboard shortcuts" tabindex="-1" onclick={e => { if (e.target === e.currentTarget) orb.shortcutsOpen = false; }} onkeydown={e => { if (e.key === "Escape") orb.shortcutsOpen = false; }}>
    <div class="sheet wide">
      <div class="sheet-head kbd-search-head">
        <Icon name="search" size={14} />
        <input
          bind:this={shortcutsInput}
          class="kbd-filter-in"
          bind:value={shortcutsFilter}
          placeholder="Filter shortcuts…"
          autocomplete="off"
          spellcheck="false"
        />
        <button type="button" class="btn plain" onclick={() => (orb.shortcutsOpen = false)}><kbd>Esc</kbd></button>
      </div>
      <div class="kbd-grid scroll">
        {#each filteredShortcutGroups as g}
          <div class="kbd-group">
            <div class="kbd-group-title">{g.title}</div>
            {#each g.items as [key, desc]}
              <div class="kbd-row">
                <span>{desc}</span>
                <kbd>{key}</kbd>
              </div>
            {/each}
          </div>
        {/each}
        {#if filteredShortcutGroups.length === 0}
          <p class="meta pad">No matching shortcuts</p>
        {/if}
      </div>
    </div>
  </div>
{/if}

<!-- Zoomable Image Gallery Viewer -->
{#if orb.viewerImage}
  {@const viewerCount = orb.viewerImage.refs?.length || 0}
  {@const viewerIndex = orb.viewerImage.index || 0}
  <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
  <div
    bind:this={imgBackdrop}
    class="img-backdrop"
    role="dialog"
    aria-modal="true"
    aria-label="Image viewer"
    tabindex="-1"
    onclick={e => { if (e.target === e.currentTarget) orb.viewerImage = null; }}
    onkeydown={e => {
      if (e.key === "Escape") orb.viewerImage = null;
      else if (e.key === "ArrowLeft") { e.preventDefault(); stepViewer(-1); }
      else if (e.key === "ArrowRight") { e.preventDefault(); stepViewer(1); }
      else if (e.key === "+" || e.key === "=") imgZoom = Math.min(4, imgZoom + 0.5);
      else if (e.key === "-") imgZoom = Math.max(0.5, imgZoom - 0.5);
      else if (e.key === "0") imgZoom = 1;
    }}
    onwheel={e => { e.preventDefault(); imgZoom = Math.max(0.5, Math.min(4, imgZoom + (e.deltaY < 0 ? 0.2 : -0.2))); }}
    ontouchstart={onImgTouchStart}
    ontouchend={onImgTouchEnd}
  >
    <div class="img-bar">
      {#if viewerCount > 1}
        <span class="img-count">{viewerIndex + 1} / {viewerCount}</span>
      {/if}
      <button type="button" class="btn" onclick={() => (imgZoom = Math.max(0.5, imgZoom - 0.5))}>−</button>
      <button type="button" class="btn" onclick={() => (imgZoom = 1)}>{Math.round(imgZoom * 100)}%</button>
      <button type="button" class="btn" onclick={() => (imgZoom = Math.min(4, imgZoom + 0.5))}>+</button>
      <button type="button" class="btn inverted" onclick={() => (orb.viewerImage = null)}>close</button>
    </div>
    {#if viewerCount > 1}
      <button
        type="button"
        class="img-nav prev"
        aria-label="Previous image"
        disabled={viewerIndex <= 0}
        onclick={() => stepViewer(-1)}
      >‹</button>
      <button
        type="button"
        class="img-nav next"
        aria-label="Next image"
        disabled={viewerIndex >= viewerCount - 1}
        onclick={() => stepViewer(1)}
      >›</button>
    {/if}
    {#if viewerSrc}
      <img
        src={viewerSrc}
        alt=""
        style="transform: scale({imgZoom});"
        ondblclick={() => (imgZoom = imgZoom > 1 ? 1 : 2)}
      />
    {/if}
  </div>
{/if}

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    z-index: 25;
    display: grid;
    /* One track the width of the screen: an auto track grows to the rows' unwrapped width, and
       the sheet's 100% with it, past a phone's edge. */
    grid-template-columns: minmax(0, 1fr);
    place-items: center;
    padding: var(--margin);
    background: var(--backdrop);
    animation: backdrop-in 100ms var(--ease);
  }
  .sheet {
    width: min(480px, 100%);
    max-height: min(560px, 82dvh);
    display: flex;
    flex-direction: column;
    padding: 12px;
    border: 1px solid var(--rule);
    border-radius: var(--radius-md);
    background: var(--raised);
    animation: sheet-in 120ms var(--ease);
  }
  .sheet.wide { width: min(600px, 100%); }
  .sheet-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 0 2px 10px;
  }
  .sheet-head-actions {
    display: inline-flex;
    align-items: center;
    gap: 8px;
  }
  .pal-toggle {
    padding: 2px 7px;
    border: 1px solid transparent;
    border-radius: var(--radius-sm);
    background: none;
    font-size: 11.5px;
    font-weight: 500;
    color: var(--meta);
    cursor: pointer;
    transition: background-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease), border-color var(--t-fast) var(--ease);
  }
  .pal-toggle:hover {
    background: var(--hover);
    color: var(--fg);
  }
  .pal-toggle.on {
    border-color: var(--rule);
    background: var(--recessed);
    color: var(--fg);
  }
  .sheet-in {
    width: 100%;
    margin-bottom: 8px;
    padding: 8px 10px;
    border: 1px solid var(--rule);
    border-radius: var(--radius-sm);
    background: var(--bg);
    font-size: var(--small);
    transition: border-color var(--t-fast) var(--ease);
  }
  .sheet-in:focus-visible { outline: 0; border-color: var(--rule-focus); }
  .sheet-list {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
  }
  .sheet-row {
    display: flex;
    align-items: center;
    gap: 10px;
    width: 100%;
    padding: 7px 9px;
    border: 0;
    border-bottom: 1px solid var(--rule-soft);
    border-radius: 0;
    background: none;
    text-align: left;
    font-size: var(--small);
    cursor: pointer;
    transition: background-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  .sheet-row.on { background: var(--fg); color: var(--bg); }
  .sheet-row.on .sr-det { color: color-mix(in srgb, var(--bg) 72%, transparent); }
  @media (hover: hover) { .sheet-row:hover:not(.on) { background: var(--hover); } }
  .sr-lbl {
    flex-shrink: 0;
    max-width: 65%;
    font-weight: 500;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .sr-det {
    flex: 1;
    min-width: 0;
    font-family: var(--font-mono);
    font-size: 11.5px;
    color: var(--meta);
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .sr-act {
    flex-shrink: 0;
    padding: 2px 7px;
    border: 1px solid var(--rule-soft);
    border-radius: var(--radius-sm);
    background: transparent;
    color: var(--meta);
    font-size: 11px;
    font-weight: 500;
    cursor: pointer;
    opacity: 0;
    transition: opacity var(--t-fast) var(--ease), background-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease), border-color var(--t-fast) var(--ease);
  }
  .sr-act.always {
    opacity: 1;
  }
  .sheet-row:hover .sr-act,
  .sheet-row:focus-within .sr-act,
  .sheet-row.on .sr-act {
    opacity: 1;
  }
  .sr-act:hover {
    background: var(--recessed);
    border-color: var(--rule);
    color: var(--fg);
  }
  .sheet-row.on .sr-act {
    border-color: color-mix(in srgb, var(--bg) 35%, transparent);
    color: var(--bg);
  }
  .sheet-row.on .sr-act:hover {
    background: color-mix(in srgb, var(--bg) 16%, transparent);
    border-color: color-mix(in srgb, var(--bg) 60%, transparent);
    color: var(--bg);
  }
  @media (hover: none) {
    .sr-act { opacity: 0.8; }
  }
  .field-actions {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
    margin-top: 6px;
  }
  .pad { padding: 10px 8px; }

  .kbd-search-head {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 2px 2px 10px;
    border-bottom: 1px solid var(--rule);
    margin-bottom: 10px;
    color: var(--meta);
  }
  .kbd-filter-in {
    flex: 1;
    min-width: 0;
    border: 0;
    background: transparent;
    color: var(--fg);
    font: inherit;
    font-size: var(--body);
    outline: 0;
  }
  .kbd-grid {
    overflow-y: auto;
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 18px 22px;
    padding: 4px 2px;
  }
  @media (max-width: 640px) {
    .kbd-grid { grid-template-columns: 1fr; }
  }
  .kbd-group {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .kbd-group-title {
    font-size: 12px;
    font-weight: 600;
    color: var(--fg);
    margin-bottom: 2px;
  }
  .kbd-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 5px 0;
    border-bottom: 1px solid var(--rule-soft);
    font-size: 12px;
    color: var(--mute);
  }
  .kbd-row kbd { flex-shrink: 0; }
  .kbd-row:last-child { border-bottom: 0; }

  .img-backdrop {
    position: fixed;
    inset: 0;
    z-index: 50;
    display: grid;
    place-items: center;
    background: rgba(0, 0, 0, 0.92);
    overflow: auto;
    animation: backdrop-in 110ms var(--ease);
  }
  .img-bar {
    position: fixed;
    top: 16px;
    right: 16px;
    z-index: 2;
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .img-count {
    padding: 4px 9px;
    font-family: var(--font-mono);
    font-size: 12px;
    color: #fff;
    background: rgba(255, 255, 255, 0.12);
    border: 1px solid rgba(255, 255, 255, 0.2);
    border-radius: var(--radius-sm);
    user-select: none;
  }
  .img-nav {
    position: fixed;
    top: 50%;
    transform: translateY(-50%);
    z-index: 2;
    width: 40px;
    height: 56px;
    display: grid;
    place-items: center;
    border: 1px solid rgba(255, 255, 255, 0.22);
    border-radius: var(--radius-sm);
    background: rgba(0, 0, 0, 0.55);
    color: #fff;
    font-size: 26px;
    line-height: 1;
    cursor: pointer;
    transition: background-color var(--t-fast) var(--ease), opacity var(--t-fast) var(--ease);
  }
  .img-nav.prev { left: 16px; }
  .img-nav.next { right: 16px; }
  .img-nav:hover:not(:disabled) { background: rgba(255, 255, 255, 0.18); }
  .img-nav:disabled { opacity: 0.28; cursor: default; }
  .img-backdrop img {
    max-width: 92vw;
    max-height: 88dvh;
    border: 1px solid var(--rule);
    transition: transform 120ms var(--ease);
    cursor: zoom-in;
  }
</style>
