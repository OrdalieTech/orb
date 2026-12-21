<script>
  import { tick, untrack } from "svelte";
  import { orb } from "../lib/store.svelte.js";
  import { fadeT } from "../lib/motion.js";
  import { handleListKeydown, named, LAUNCHER_SHORTCUTS, SHORTCUT_GROUPS, tidy } from "../lib/utils.js";
  import { fileRow, fileScope, fileSearch, loadResults, rootItems, searchItems, shared } from "../lib/launcher.js";
  import { modKey } from "../lib/keys.js";
  import ActivityRow from "./ActivityRow.svelte";
  import Icon from "./Icon.svelte";

  let mode = $derived(orb.launcherMode);
  let dialog, input, list, selection;
  let query = $state("");
  let selected = $state("");
  let pointerTravel = 0;
  let scope = $state.raw(shared);
  let folder = $state.raw(null);
  let archived = $state(false);
  let results = $state.raw(null);
  let older = $state.raw([]);
  let pageSize = $state(48);
  let search = $derived(mode && !folder && !archived ? fileSearch(query, scope) : null);
  // ⌘K and the sidebar's search button open "go": the search panel (docs/DESIGN.md, Search).
  // It is a window over the frosted veil, and on phones a page pushed over Home.
  let find = $derived(mode === "go");
  let searching = $derived(find && !folder && !archived && !search);
  let title = $derived(archived ? "Archived threads" : mode === "new" ? "New tab" : "Search");
  let placeholder = $derived(folder ? "Filter files…"
    : archived ? "Filter archived threads…" : mode === "new" ? "New tab, terminal, or @file…" : "Search conversations");

  function reset(text = "", directory = null, archive = false) {
    query = text;
    folder = directory;
    archived = archive;
    selected = "";
    pointerTravel = 0;
    pageSize = 48;
    list.scrollTop = 0;
    input.focus({ preventScroll: true });
  }

  $effect(() => {
    if (!mode) {
      dialog.close();
      // Chromium can restore focus to the editor but collapse its selection to zero.
      if (selection && document.activeElement === selection.field) {
        selection.field.setSelectionRange(...selection.range);
      }
      selection = null;
      return;
    }
    untrack(() => {
      scope = fileScope(orb);
      if (!dialog.open) {
        const field = document.activeElement;
        if (field?.selectionStart != null) {
          selection = { field, range: [field.selectionStart, field.selectionEnd, field.selectionDirection] };
        }
        dialog.showModal();
      }
      // "shared": Settings → Mitosis opens straight onto the shared files.
      reset("", mode === "shared" ? shared : null);
    });
  });

  $effect(() => {
    results = null;
    if (!mode) return;
    const publish = data => { results = data; };
    if (archived) return loadResults(() => orb.ask("threads.archived"), publish);
    if (folder) return loadResults(() => orb.fsList(folder.machine, folder.root), publish);
    const target = search;
    if (target?.query.length >= 2) {
      return loadResults(() => orb.fsFind(target.machine, target.root, target.query, 10), publish, 180);
    }
    // The search panel looks up files matching what is typed, under its Files label.
    const text = query.trim();
    if (searching && text.length >= 2) {
      const where = scope;
      return loadResults(() => orb.fsFind(where.machine, where.root, text, 10), publish, 180);
    }
  });

  // The view searches every conversation too, Home's older ones included (docs/DESIGN.md, Sidebar length).
  $effect(() => {
    older = [];
    const text = query.trim();
    if (!searching || !text) return;
    return loadResults(() => orb.ask("search", { text }), data => { older = Array.isArray(data) ? data : []; }, 150);
  });

  const rowKey = item => item.id || item.label;
  const join = (dir, name) => dir ? dir.replace(/\/+$/, "") + "/" + name : name;
  let items = $derived.by(() => {
    if (!mode) return [];
    // A file lookup that failed leaves the search panel's conversations and commands.
    if (searching) return searchItems(orb, query, scope, { found: results?.matches, older, newKbd: modKey("N", true) });
    if (results?.error) return [];
    const q = query.trim().toLowerCase();
    if (archived) {
      return (results?.entries || []).map(entry => ({
        id: entry.key, peer: entry.machine, label: named(entry.title), entry,
        detail: orb.getMachine(entry.machine)?.name || tidy(entry.cwd),
      })).filter(row => (row.label + " " + row.detail).toLowerCase().includes(q)).slice(0, 80);
    }
    if (folder) {
      if (!results) return [];
      const entries = results.entries || [];
      const dir = results.path ?? folder.root;
      const matches = q ? entries.filter(f => f.name.toLowerCase().includes(q)) : entries;
      const rows = matches.slice(0, pageSize)
        .map(f => fileRow(folder, { ...f, path: join(dir, f.name) }));
      if (matches.length > pageSize) rows.push({ icon: "chevron-down", label: "Show more files", more: true });
      if (q && !entries.some(f => f.name.toLowerCase() === q)) {
        rows.push({ id: "new-file", icon: "plus", label: "New file " + query.trim(), draftName: query.trim() });
      }
      return rows;
    }
    if (search) {
      if (!search.query) {
        return orb.recentFiles.filter(f => !orb.isPeerHidden(f.machine) && (query.trim() === "@" || f.machine === search.machine))
          .map(f => {
            const name = f.machine === "mitosis" ? shared.name : orb.getMachine(f.machine)?.name || f.machine;
            return fileRow({ machine: f.machine, name }, { ...f, rel: tidy(f.path) });
          });
      }
      return (results?.matches || []).slice(0, 10).map(f => fileRow(search, f));
    }
    return rootItems(orb, mode, query, scope);
  });
  // Labels (`group`) split the search panel's list; the keys and the pointer pick rows only.
  let picks = $derived(items.flatMap((row, i) => (row.group ? [] : [i])));
  let pick = $derived(Math.max(0, picks.indexOf(items.findIndex(row => rowKey(row) === selected))));
  let index = $derived(picks[pick] ?? -1);
  let current = $derived(items[index]);

  // + new in Files: an empty editor at once, in the folder on screen.
  function newHere(name = "", split = "") {
    const dir = results?.path ?? folder.root;
    orb.launcherMode = "";
    if (orb.screen === "settings") orb.screen = "app";
    orb.newFile(folder.machine, dir, split, name);
  }

  function back() {
    if (folder && (results?.parent || (folder.machine === "mitosis" && folder.root))) {
      reset("", { ...folder, root: results?.parent || "" });
    } else reset();
  }

  function archive(item) {
    if (archived) results = { entries: results.entries.filter(e => e.key !== item.entry.key) };
    orb.archiveEntry(item.entry.key, !archived);
    input.focus();
  }

  async function activate(item, e) {
    if (!item) return;
    if (item.more) {
      const first = pageSize;
      pageSize += 48;
      selected = rowKey(items[first]);
      input.focus();
      return;
    }
    if (item.nextMode) {
      orb.launcherMode = item.nextMode;
      return;
    }
    if (item.prefix) return reset(item.prefix);
    if (item.archived) return reset("", null, true);
    if (item.browse) return reset("", item.browse);
    if (archived) return archive(item);
    const split = e.altKey || e.metaKey || e.ctrlKey ? (e.shiftKey ? "bottom" : "right") : "";
    if (item.draftName) return newHere(item.draftName, split);
    orb.launcherMode = "";
    if (orb.screen === "settings") orb.screen = "app";
    if (item.run) return item.run(split);
    orb.openFile(item.machine, item.path, split);
  }

  function selectRow(next) {
    pointerTravel = 0;
    selected = rowKey(items[next]);
    input.focus();
  }

  $effect(() => {
    if (selected && pointerTravel < 2) {
      const target = index;
      tick().then(() => list?.querySelector(`#pal-${target}`)?.scrollIntoView({ block: "nearest" }));
    }
  });

  function onPalKey(e) {
    if (e.isComposing || (e.key === "Enter" && e.target instanceof HTMLButtonElement)) return;
    // ⌥N (⌘N where the browser lets it through) writes a new file here; Ctrl+N stays list navigation.
    if (folder && (e.key.toLowerCase() === "n" || e.code === "KeyN") && (e.altKey || e.metaKey) && !e.ctrlKey && !e.shiftKey) {
      e.preventDefault();
      newHere();
      return;
    }
    if (e.key === "Tab" && !e.shiftKey && current?.complete && e.target === input) {
      e.preventDefault();
      if (current.browse) reset("", current.browse);
      else if (folder) query = current.complete;
      else reset((current.machine === "mitosis" ? "@shared:" : "@") + current.complete);
      return;
    }
    if (e.key === "Tab" && !folder && (!current?.entry || current.entry.unstored || archived)) {
      e.preventDefault();
      input.focus();
      return;
    }
    if (e.key === "Backspace" && !query && (folder || archived)) {
      e.preventDefault();
      back();
      return;
    }
    if (picks.length && (e.key === "PageDown" || e.key === "PageUp")) {
      e.preventDefault();
      const row = list.querySelector("[data-index]");
      const step = Math.max(1, Math.floor(list.clientHeight / (row?.offsetHeight || 36)) - 1);
      selectRow(picks[Math.max(0, Math.min(picks.length - 1, pick + (e.key === "PageDown" ? step : -step)))]);
      return;
    }
    handleListKeydown(e, {
      count: picks.length, index: pick,
      onClose: () => (orb.launcherMode = ""),
      onIndex: p => selectRow(picks[p]),
      onSelect: (p, event) => activate(items[picks[p]], event),
    });
  }

  function onPointerMove(e) {
    if (e.pointerType === "touch" || (!e.movementX && !e.movementY)) return;
    pointerTravel += Math.hypot(e.movementX, e.movementY);
    if (pointerTravel < 2) return;
    const row = e.target.closest("[data-index]");
    if (row) selected = rowKey(items[row.dataset.index]);
  }

  // Generic Picker / Field modal (used for menus, confirmations, rename)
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
      byGroup.get(title).push(LAUNCHER_SHORTCUTS[a.id] || [keys, a.label || a.title || a.id || ""]);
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

</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<dialog
  bind:this={dialog}
  class="backdrop launcher"
  class:find
  class:page={find && !orb.wide}
  aria-label={title}
  oncancel={e => { e.preventDefault(); orb.launcherMode = ""; }}
  onclick={e => { if (e.target === dialog) orb.launcherMode = ""; }}
  onkeydown={onPalKey}
>
  <div class="sheet" class:wide={!!mode}>
    <div class="search">
      {#if folder || archived}
        <button type="button" class="back" onclick={back} aria-label="Back">
          <Icon name="chevron-left" />
          <span>{folder ? folder.name + " " + tidy(results?.path ?? folder.root) : title}</span>
        </button>
      {:else if find && !orb.wide}
        <button type="button" class="pop press" onclick={() => (orb.launcherMode = "")} aria-label="Back">
          <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path d="M10 3 5 8l5 5" /></svg>
        </button>
      {:else if !find}
        <Icon name={mode === "new" ? "plus" : "search"} />
      {/if}
      <input
        bind:this={input}
        bind:value={query}
        oninput={() => { selected = ""; pointerTravel = 0; pageSize = 48; list.scrollTop = 0; }}
        role="combobox"
        aria-expanded="true"
        aria-label={title}
        aria-haspopup="grid"
        aria-controls="pal-list"
        aria-autocomplete="list"
        aria-activedescendant={current ? "pal-" + index : undefined}
        {placeholder}
        autocomplete="off"
        spellcheck="false"
      />
      {#if search}<small>{search.name}</small>{/if}
      {#if folder}
        <button type="button" class="new-file press" onclick={() => newHere()} title="New file ({modKey("N", true)})">+ new</button>
      {/if}
      {#if find && orb.wide && !folder}<span class="esc" aria-hidden="true">esc</span>{/if}
    </div>
    <div id="pal-list" role="grid" tabindex="-1" aria-label="Results" class="sheet-list scroll kb-nav" bind:this={list} onpointermove={onPointerMove}
      oncontextmenu={e => { if (e.target.closest?.(".conv")) orb.launcherMode = ""; }}>
      <!-- A conversation's menu opens over the page, so the panel leaves for it. -->
      {#each items as item, i (rowKey(item))}
        {#if item.group}
          <div class="group" role="presentation">{item.group}</div>
        {:else if searching && item.entry}
          <!-- The sidebar's two-line row. -->
          <div class="conv" id={"pal-" + i} role="row" data-index={i} aria-selected={i === index}>
            <ActivityRow entry={item.entry} picked={i === index} focusable={false} phone={!orb.wide} onOpen={e => activate(item, e)} />
          </div>
        {:else}
        <div class="sheet-row" class:on={i === index} class:bare={searching && !item.icon} id={"pal-" + i} role="row" data-index={i} aria-selected={i === index}>
          <div role="gridcell" class="result">
            <button type="button" class="result-main" tabindex="-1" onclick={e => activate(item, e)}
              oncontextmenu={e => {
                if (!archived && item.entry && !item.entry.unstored) {
                  e.preventDefault();
                  orb.launcherMode = "";
                  orb.openThreadMenu(item.entry);
                }
              }}
            >
              <!-- A conversation row starts with its title: its slot stays blank so labels align. -->
              {#if item.icon}
                <Icon name={item.icon} size={14} />
              {:else if item.hue !== undefined}
                <i class="led" aria-hidden="true" style="--hue: var(--hue{item.hue || 0})"></i>
              {:else if !searching}
                <span class="slot" aria-hidden="true"></span>
              {/if}
              <span class="sr-lbl">{item.label}</span>
              {#if item.detail}<small class="sr-det">{item.detail}</small>{/if}
              {#if item.kbd}<kbd>{item.kbd}</kbd>{/if}
              {#if archived}<span>Unarchive</span>{/if}
            </button>
          </div>
          {#if !archived && item.entry && !item.entry.unstored}
            <div role="gridcell">
              <button type="button" class="sr-act" tabindex={i === index ? 0 : -1}
                onclick={() => archive(item)} aria-label="Archive thread" title="Archive thread">archive</button>
            </div>
          {/if}
        </div>
        {/if}
      {:else}
        <p class="meta pad" role="status">{results?.error || (search && search.query.length < 2 ? "Type at least two characters to find files"
          : (folder || archived || search) && !results ? "Loading…" : "No matches")}</p>
      {/each}
    </div>
  </div>
</dialog>

<!-- Generic Picker / Rename Sheet -->
{#if orb.pickerState}
  {@const pk = orb.pickerState}
  <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
  <div out:fadeT={{ duration: 120 }} bind:this={pickBackdrop} class="backdrop" role="dialog" aria-modal="true" aria-label={pk.title} tabindex="-1" onclick={e => { if (e.target === e.currentTarget) pk.resolve(null); }} onkeydown={onPickKey}>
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
  <div out:fadeT={{ duration: 120 }} class="backdrop" role="dialog" aria-modal="true" aria-label="Keyboard shortcuts" tabindex="-1" onclick={e => { if (e.target === e.currentTarget) orb.shortcutsOpen = false; }} onkeydown={e => { if (e.key === "Escape") orb.shortcutsOpen = false; }}>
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
    animation: backdrop-in 160ms var(--ease-out);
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
    box-shadow: var(--shadow-panel);
    animation: sheet-in 160ms var(--ease-out);
  }
  .sheet.wide { width: min(600px, 100%); }
  .sheet-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 0 2px 10px;
  }
  .launcher {
    width: 100%;
    height: 100%;
    max-width: none;
    max-height: none;
    margin: 0;
    border: 0;
    color: var(--fg);
    align-items: start;
    padding-top: max(var(--sat), 12dvh);
    animation: none;
  }
  .launcher:not([open]) { display: none; }
  .launcher::backdrop { background: transparent; }
  .launcher .sheet {
    max-height: min(390px, 72dvh);
    padding: 6px;
    animation: none;
  }
  /* The search panel: a window over the frosted veil, as Settings, 640 wide and at most 560 high,
     a fifth down the window. */
  .launcher.find {
    padding-top: 20dvh;
    background: var(--veil);
    -webkit-backdrop-filter: blur(10px) saturate(0.85);
    backdrop-filter: blur(10px) saturate(0.85);
    animation: backdrop-in 160ms var(--ease-out);
  }
  .launcher.find .sheet {
    width: min(640px, 100%);
    max-height: min(560px, calc(80dvh - var(--margin)));
    padding: 0 8px 8px;
    border: 0;
    border-radius: var(--r-box);
    background: var(--win);
    box-shadow: var(--shadow-win);
    animation: menu-in 160ms var(--ease-out);
  }
  /* The field has no box: Orb Sans 15, `esc` at the right. */
  .find .search { gap: 12px; margin: 0; padding: 14px 10px 10px; }
  .find .search input { height: 28px; font: 400 15px var(--font-human); }
  .find .search input::placeholder { color: var(--faint); }
  .find .esc { flex-shrink: 0; font: 400 12px var(--font-mono); color: var(--faint); }
  /* Date labels, then Commands and Files: caption size, faint, 14 above each but the first. */
  .find .group { padding: 14px 10px 4px; font-size: var(--caption); color: var(--faint); }
  .find .group:first-child { padding-top: 4px; }
  .find .conv + .conv, .find .conv + .sheet-row, .find .sheet-row + .conv { margin-top: 2px; }
  .find .conv :global(.row:hover:not(.picked)) { background: transparent; }
  .find #pal-list .sheet-row { height: 36px; border-radius: var(--r-row); }
  .find #pal-list .sheet-row.on { background: var(--sunk); }
  .find #pal-list .sheet-row.on .sr-det { color: var(--meta); }
  .find .sheet-row.bare .result-main { padding-left: 10px; }
  .find .sr-lbl { font-size: var(--nav); font-weight: 400; }
  /* Phones: the same list pushed as a page over Home, in from the right on the drawer curve. */
  .launcher.find.page {
    grid-template-rows: minmax(0, 1fr);
    padding: 0;
    background: var(--panel);
    -webkit-backdrop-filter: none;
    backdrop-filter: none;
    animation: none;
  }
  .launcher.find.page .sheet {
    width: 100%;
    height: 100%;
    max-height: none;
    padding: var(--sat) 6px 0;
    border-radius: 0;
    box-shadow: none;
    background: var(--panel);
    animation: push-in 280ms var(--ease-drawer);
  }
  .find.page .search { padding: 8px 10px 10px 0; gap: 4px; }
  .pop {
    display: grid;
    place-items: center;
    flex-shrink: 0;
    width: 36px;
    height: 40px;
    padding: 0;
    border: 0;
    background: transparent;
    color: var(--fg);
    cursor: pointer;
  }
  /* iOS WebKit zooms the page into any field under 16px when it takes focus. */
  @supports (-webkit-touch-callout: none) {
    .find.page .search input { font-size: 16px; }
  }
  @keyframes push-in { from { transform: translateX(100%); } to { transform: none; } }
  .search, .back {
    display: flex;
    align-items: center;
    gap: 10px;
    color: var(--meta);
  }
  .search {
    padding: 5px 9px 10px;
    margin-bottom: 5px;
  }
  .search input, .back {
    padding: 0;
    background: transparent;
    border: none;
    min-width: 0;
  }
  .search input {
    flex: 1;
    color: var(--fg);
    outline: none;
    height: 26px;
  }
  .back { cursor: pointer; font-size: var(--small); }
  .new-file {
    flex-shrink: 0;
    height: 26px;
    padding: 0 8px;
    border: 0;
    border-radius: var(--r-row);
    background: transparent;
    color: var(--meta);
    font-size: var(--ui);
    white-space: nowrap;
    cursor: pointer;
  }
  .new-file:hover { background: var(--recessed); color: var(--fg); }
  .back:hover { color: var(--fg); }
  .search small { max-width: 42%; }
  /* The folder crumb keeps what it can and the filter keeps room for its placeholder. */
  .back { flex: 0 1 auto; }
  .search .back + input { flex: 1 0 96px; }
  .back span, .search small {
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .launcher .sheet-row {
    height: 36px;
    border-radius: var(--radius-sm);
    transition: none;
  }
  .launcher .sr-lbl { flex-shrink: 1; max-width: none; }
  .launcher .sr-det { flex: 0 1 auto; max-width: 42%; margin-left: auto; }
  .result-main .led { margin: 0 4px; }
  .result-main .slot { width: 14px; flex-shrink: 0; }
  #pal-list .sheet-row.on { background: color-mix(in srgb, var(--fg) 16%, var(--raised)); color: var(--fg); }
  #pal-list .sheet-row.on .sr-det { color: var(--mute); }
  .result-main :global(svg), .back :global(svg) { flex-shrink: 0; }
  .result-main kbd { margin-left: auto; }
  .result-main small + kbd { margin-left: 0; }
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
  .sheet-in:focus-visible { outline: 0; }
  .result { flex: 1; min-width: 0; }
  .result-main {
    display: flex;
    width: 100%;
    align-items: center;
    gap: 10px;
    padding: 8px 9px;
    background: none;
    border: 0;
    color: inherit;
    text-align: left;
    cursor: pointer;
  }
  #pal-list .sheet-row { padding: 0 8px 0 0; border: 0; }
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
  .sheet-row.on { background: var(--sunk); color: var(--fg); }
  .sheet-row.on .sr-det { color: color-mix(in srgb, var(--bg) 72%, transparent); }
  @media (hover: hover) { .sheet-list:not(.kb-nav) .sheet-row:hover:not(.on) { background: var(--hover); } }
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
    font-size: var(--caption);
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
    font-size: var(--caption);
    font-weight: 500;
    cursor: pointer;
    opacity: 0;
    transition: opacity var(--t-fast) var(--ease), background-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease), border-color var(--t-fast) var(--ease);
  }
  .sheet-row:focus-within .sr-act,
  .sheet-row.on .sr-act {
    opacity: 1;
  }
  .sr-act:hover {
    background: var(--recessed);
    color: var(--fg);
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

</style>
