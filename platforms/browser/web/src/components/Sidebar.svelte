<script>
  import { tick } from "svelte";
  import { orb } from "../lib/store.svelte.js";
  import { parseFileTabId } from "../lib/tiles.js";
  import { named } from "../lib/utils.js";
  import { modKey } from "../lib/keys.js";
  import { planShare, usageOf } from "../lib/conversation.js";
  import { touchFirst } from "../lib/orderHold.js";
  import ActivityList from "./ActivityList.svelte";
  import GridMenu from "./GridMenu.svelte";
  import Icon from "./Icon.svelte";

  let search = $state("");
  let searching = $state(false);
  let filterEl = $state(null);
  let resizing = $state(false);
  let pointerIn = $state(false);
  let focusIn = $state(false);
  let sideEl = $state(null);
  const touch = touchFirst();

  // One flat list, ordered by the view by latest activity, each row naming its device.
  let entries = $derived.by(() => {
    const q = search.trim().toLowerCase();
    const list = orb.activityEntries();
    if (!q) return list;
    return list.filter(e =>
      [named(e.title), e.where, e.folder, e.detail].some(x => String(x || "").toLowerCase().includes(q)),
    );
  });

  // Open files are not conversations: they sit above the list while they are open.
  let files = $derived(
    orb.openFiles.map(f => {
      const parsed = f.machine ? f : parseFileTabId(f.id);
      const m = parsed.machine === "mitosis" ? null : orb.getMachine(parsed.machine);
      const dir = f.draft ? (f.folder || "").split("/").filter(Boolean).pop() || "" : (parsed.path || "").split("/").slice(-2, -1)[0] || "";
      return {
        id: f.id,
        name: parsed.name || "file",
        where: parsed.machine === "mitosis" ? "shared" : m?.self ? m.name || "this tab" : m?.name || "",
        dir,
        dirty: !!f.dirty,
      };
    }),
  );

  let usage = $derived(usageOf(orb, orb.getTab(orb.activeTabId())));
  let plan = $derived(planShare(usage));
  let self = $derived((orb.home.machines || []).find(m => m.self) || null);
  let others = $derived((orb.home.machines || []).filter(m => !m.self && !orb.isPeerHidden(m.id)).length);

  function open(e, entry) {
    const split = e.altKey ? (e.shiftKey ? "bottom" : "right") : "";
    if (entry.tab && orb.getTab(entry.tab)) {
      if (split) orb.splitActiveTile(split, entry.tab);
      else orb.focus(entry.tab);
    } else {
      orb.openEntry(entry.key, split);
    }
  }

  function startResize(e) {
    e.preventDefault();
    resizing = true;
    const startX = e.clientX;
    const startW = orb.sidebarWidth;
    const sign = orb.sidebarSide === "right" ? -1 : 1;
    const onMove = ev => orb.setSidebarWidth(startW + (ev.clientX - startX) * sign, false);
    const onUp = () => {
      resizing = false;
      orb.setSidebarWidth(orb.sidebarWidth, true);
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
      window.removeEventListener("pointercancel", onUp);
    };
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
    window.addEventListener("pointercancel", onUp);
  }

  async function openSearch() {
    searching = true;
    await tick();
    filterEl?.focus();
  }

  function closeSearch() {
    search = "";
    searching = false;
  }

  // "/" searches from anywhere outside a text field.
  function onKey(e) {
    if (e.key !== "/" || e.ctrlKey || e.metaKey || e.altKey || orb.overview || orb.screen !== "app") return;
    const t = e.target;
    if (t && (t.tagName === "INPUT" || t.tagName === "TEXTAREA" || t.isContentEditable)) return;
    if (orb.launcherMode || orb.modelDeckOpen || orb.pickerState || orb.shortcutsOpen) return;
    e.preventDefault();
    e.stopPropagation();
    openSearch();
  }
</script>

<svelte:window onkeydown={onKey} />

<aside
  bind:this={sideEl}
  onpointerenter={e => { if (e.pointerType === "mouse") pointerIn = true; }}
  onpointerleave={() => (pointerIn = false)}
  onfocusin={() => (focusIn = true)}
  onfocusout={e => { if (!sideEl?.contains(e.relatedTarget)) focusIn = false; }}
  class="side"
  class:right={orb.sidebarSide === "right"}
  class:resizing
  style:width="{orb.sidebarWidth}px"
  aria-label="Conversations"
>
  <!-- Only conversations: the wordmark, search and new, then the one list. -->
  <header class="top">
    <button type="button" class="wordmark" onclick={() => orb.focus("")} aria-label="Orb, new conversation"><b>ORB</b></button>
    <button type="button" class="sq press" class:on={searching} onclick={() => (searching ? closeSearch() : openSearch())} aria-label="Search conversations" title="Search (/)">
      <svg width="15" height="15" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" aria-hidden="true"><circle cx="7" cy="7" r="5" /><path d="M11 11l3.5 3.5" /></svg>
    </button>
    <button type="button" class="sq press" class:on={orb.isHome && !orb.overview && !orb.usageOpen && !orb.mitosisMap} onclick={() => orb.focus("")} aria-label="New conversation" title="New conversation ({modKey("N", true)})">
      <svg width="15" height="15" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path d="M8 3v10M3 8h10" /></svg>
    </button>
  </header>

  {#if searching}
    <label class="search">
      <input
        bind:this={filterEl}
        type="search"
        bind:value={search}
        placeholder="Search conversations"
        aria-label="Search conversations"
        spellcheck="false"
        onblur={() => { if (!search) searching = false; }}
        onkeydown={e => {
          if (e.key === "Escape") {
            e.stopPropagation();
            closeSearch();
            e.currentTarget.blur();
          } else if (e.key === "Enter" && entries[0]) {
            open(e, entries[0]);
            e.currentTarget.blur();
          }
        }}
      />
    </label>
  {/if}


  <div class="reg scroll">
    {#if files.length}
      <div class="files">
        {#each files as f (f.id)}
          {@const on = orb.shown === f.id}
          <div class="file press" class:on role="tab" tabindex="0" aria-selected={on}
            onclick={() => orb.focus(f.id)}
            onkeydown={e => { if (e.key === "Enter") orb.focus(f.id); }}
            onauxclick={e => { if (e.button === 1) orb.closeFileTab(f.id); }}
            title={f.name}
          >
            <span class="t">{f.name}{#if f.dirty}<i class="dirty" aria-label="Unsaved"></i>{/if}</span>
            <button type="button" class="fx" aria-label="Close {f.name}" onclick={e => { e.stopPropagation(); orb.closeFileTab(f.id); }}><Icon name="x" size={10} /></button>
            <span class="d">{[f.where, f.dir].filter(Boolean).join(" · ")}</span>
          </div>
        {/each}
      </div>
    {/if}
    <!-- A tapped row keeps focus on touch, so there only a search holds the order from here. -->
    <ActivityList {entries} onOpen={open} hold={pointerIn || (focusIn && !touch) || searching} />
    {#if !entries.length}
      <p class="none">{search ? "Nothing matches." : orb.home.machines?.length ? "No conversations yet." : "Reading conversations…"}</p>
    {/if}
  </div>

  <footer class="foot">
    {#if orb.shouldShowUpdatePill}
      <button type="button" class="upd press" onclick={() => orb.openSettings("mitosis", orb.defaultPeer())} title="Orb {orb.latestRelease} is available">
        <span>Update to</span><span class="num">{orb.latestRelease}</span>
      </button>
    {/if}
    <div class="foot-row">
      <button type="button" class="me press" onclick={() => orb.openSettings("mitosis", orb.state.self)} title="Devices and pairing">
        <span class="who">{self?.name || "this tab"}</span>
        <span class="count num">{others} device{others === 1 ? "" : "s"}</span>
      </button>
      <GridMenu {plan} />
    </div>
  </footer>

  <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
  <div class="edge" role="separator" aria-orientation="vertical" aria-label="Resize the sidebar" onpointerdown={startResize}></div>
</aside>

<style>
  .side {
    position: relative;
    display: flex;
    flex-direction: column;
    flex-shrink: 0;
    height: 100%;
    padding: 0 10px;
    background: var(--side);
    user-select: none;
    z-index: 6;
  }
  .top {
    display: flex;
    align-items: center;
    gap: 6px;
    height: 60px;
    flex-shrink: 0;
    padding: 0 2px 0 8px;
  }
  .wordmark {
    margin-right: auto;
    padding: 0;
    border: 0;
    background: none;
    color: var(--fg);
    cursor: pointer;
  }
  .wordmark b {
    display: inline-block;
    font: 700 18px var(--font-mono);
    letter-spacing: -0.02em;
    transform: scale(0.92, 1.4);
    transform-origin: left center;
  }
  /* Square icon buttons, one fill step up from the sidebar. */
  .sq {
    display: grid;
    place-items: center;
    width: 32px;
    height: 32px;
    padding: 0;
    border: 0;
    border-radius: var(--r-row);
    background: var(--float);
    color: var(--mute);
    cursor: pointer;
  }
  .sq:hover { color: var(--fg); }
  .sq.on { background: var(--sunk); color: var(--fg); }
  .search { display: flex; margin: 0 0 8px; }
  .search input {
    flex: 1;
    min-width: 0;
    height: 32px;
    padding: 0 10px;
    border: 0;
    border-radius: var(--r-row);
    outline: none;
    background: var(--recessed);
    color: var(--fg);
    font-size: var(--nav);
    animation: menu-in 160ms var(--ease-out);
  }
  .search input::placeholder { color: var(--faint); }
  .search input::-webkit-search-cancel-button { display: none; }
  .reg {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    margin: 0 -4px;
    padding: 0 4px 8px;
  }
  .files { display: flex; flex-direction: column; gap: 2px; margin-bottom: 10px; }
  .file {
    position: relative;
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    column-gap: 10px;
    padding: 7px 10px 8px;
    border-radius: var(--r-row);
    cursor: pointer;
    font-size: var(--nav);
  }
  .file:hover, .file.on { background: var(--sunk); }
  .file.on .t { font-weight: 600; }
  .file .t { min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .dirty { display: inline-block; width: 6px; height: 6px; margin-left: 6px; vertical-align: middle; border-radius: 1px; background: var(--amber); }
  .fx {
    display: grid;
    place-items: center;
    width: 20px;
    height: 20px;
    padding: 0;
    border: 0;
    border-radius: var(--r);
    background: transparent;
    color: var(--meta);
    opacity: 0;
    cursor: pointer;
  }
  .file:hover .fx, .fx:focus-visible { opacity: 1; }
  .file .d {
    grid-column: 1 / 3;
    font-size: var(--secondary);
    color: var(--meta);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .none { padding: 12px 8px; font-size: var(--secondary); color: var(--faint); }
  .foot { flex-shrink: 0; display: flex; flex-direction: column; gap: 2px; padding: 6px 0 8px; }
  .upd {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 32px;
    padding: 0 8px;
    border: 0;
    border-radius: var(--r-row);
    background: transparent;
    color: var(--amber);
    font-size: var(--ui);
    cursor: pointer;
  }
  .upd .num { font-size: 12.5px; }
  .upd:hover { background: var(--sunk); }
  .foot-row { display: flex; align-items: center; gap: 6px; padding-right: 2px; }
  .me {
    display: flex;
    flex: 1;
    min-width: 0;
    align-items: center;
    gap: 8px;
    height: 40px;
    padding: 0 8px;
    border: 0;
    border-radius: var(--r-row);
    background: transparent;
    color: var(--mute);
    font-size: var(--ui);
    cursor: pointer;
  }
  .me:hover { background: var(--sunk); color: var(--fg); }
  .who { min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .count { font-size: var(--secondary); color: var(--faint); white-space: nowrap; }
  /* The sidebar's edge resizes it; nothing is drawn there. */
  .edge {
    position: absolute;
    top: 0;
    bottom: 0;
    right: -3px;
    width: 6px;
    cursor: col-resize;
    z-index: 8;
  }
  .side.right .edge { right: auto; left: -3px; }
</style>
