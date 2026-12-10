<script>
  import { orb } from "../lib/store.svelte.js";
  import { fileIconName, handleListKeydown, named, tidy } from "../lib/utils.js";
  import Icon from "./Icon.svelte";

  let query = $state("");
  let selected = $state(0);
  let pointerUnlocked = $state(false);
  let inputEl = $state(null);

  // Inline fs.list browser state: null = root launcher, { machine, name, path, parent, entries, loading, error }
  let browser = $state(null);
  // Live fuzzy fs.find results across mitosis + active tab machine
  let findMatches = $state([]);
  let findTimer = null;
  let findSeq = 0;

  $effect(() => {
    if (orb.launcherOpen) {
      query = "";
      selected = 0;
      pointerUnlocked = false;
      browser = null;
      findMatches = [];
      queueMicrotask(() => inputEl?.focus());
    }
  });

  $effect(() => {
    const q = query.trim();
    const isOpen = orb.launcherOpen;
    const inBrowser = !!browser;
    clearTimeout(findTimer);
    if (!isOpen || inBrowser || !q) {
      findMatches = [];
      return;
    }
    const seq = ++findSeq;
    findTimer = setTimeout(async () => {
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
          orb.fsFind(t.machine, t.root, q, 25)
            .then(r => (r?.matches || []).map(match => ({ ...match, machine: t.machine, machineName: t.name })))
            .catch(() => []),
        ),
      );
      if (seq !== findSeq) return;
      findMatches = results.flat().slice(0, 40);
    }, 110);
  });

  async function openBrowser(machine, name, path = "") {
    query = "";
    selected = 0;
    pointerUnlocked = false;
    browser = { machine, name, path, parent: "", entries: [], loading: true, error: "" };
    try {
      const res = await orb.fsList(machine, path);
      if (res?.error) {
        browser = { ...browser, loading: false, error: res.error };
      } else {
        browser = {
          machine,
          name,
          path: res.path ?? path,
          parent: res.parent ?? "",
          entries: res.entries || [],
          loading: false,
          error: "",
        };
      }
    } catch (err) {
      browser = { ...browser, loading: false, error: err?.message || "Failed to list files" };
    }
    queueMicrotask(() => inputEl?.focus());
  }

  function rootItems() {
    const out = [];
    const machines = (orb.home.machines || []).filter(m => !orb.isPeerHidden(m.id));
    for (const m of machines) {
      out.push({
        id: `new:${m.id}`,
        group: "New conversation",
        icon: "chat",
        label: `New chat on ${m.name}`,
        meta: m.self ? "this browser" : m.connected ? "online" : "offline",
        hue: m.hue || 0,
        run: split => {
          orb.aimAt(m.id, "");
          if (split) orb.splitActiveTile(split, "");
          else orb.focus("");
          orb.launcherOpen = false;
        },
      });
    }
    out.push({
      id: "browse:mitosis",
      group: "Files",
      icon: "shared",
      label: "Shared files (Mitosis pack)",
      meta: "synced across peers",
      badge: "mitosis",
      run: () => openBrowser("mitosis", "Mitosis shared", ""),
    });
    for (const m of machines) {
      if (!m.self && m.connected) {
        out.push({
          id: `browse:${m.id}`,
          group: "Files",
          icon: "folder",
          label: `Open file on ${m.name}`,
          meta: "browse filesystem",
          hue: m.hue || 0,
          run: () => openBrowser(m.id, m.name, ""),
        });
      }
    }
    for (const m of machines) {
      if (!m.self && m.connected) {
        const tabOnPeer = (orb.state.tabs || []).find(t => t.peer === m.id);
        if (tabOnPeer) {
          out.push({
            id: `term:${m.id}`,
            group: "Terminal",
            icon: "terminal",
            label: `Terminal on ${m.name}`,
            meta: tidy(tabOnPeer.cwd || ""),
            hue: m.hue || 0,
            run: () => {
              orb.terminalTab = tabOnPeer.id;
              orb.launcherOpen = false;
            },
          });
        }
      }
    }
    for (const f of orb.recentFiles || []) {
      out.push({
        id: `file:${f.machine}|${f.path}`,
        group: "Recent files",
        icon: fileIconName(f.name, false),
        label: f.name,
        meta: `${f.machine === "mitosis" ? "mitosis" : (orb.getMachine(f.machine)?.name || f.machine)} · ${tidy(f.path)}`,
        badge: f.machine === "mitosis" ? "mitosis" : "",
        run: split => {
          orb.openFile(f.machine, f.path, split);
          orb.launcherOpen = false;
        },
      });
    }
    for (const e of (orb.home.entries || []).slice(0, 8)) {
      out.push({
        id: `thread:${e.key}`,
        group: "Recent threads",
        icon: "chat",
        label: named(e.title),
        meta: tidy(e.cwd || ""),
        run: split => {
          orb.openEntry(e, split);
          orb.launcherOpen = false;
        },
      });
    }
    return out;
  }

  let filteredItems = $derived.by(() => {
    const q = query.trim().toLowerCase();
    if (browser) {
      const list = (browser.entries || [])
        .filter(e => !q || e.name.toLowerCase().includes(q))
        .map(e => {
          const fullPath = browser.path ? `${browser.path.replace(/\/+$/, "")}/${e.name}` : e.name;
          return {
            id: `fs:${fullPath}`,
            dir: !!e.dir,
            machine: browser.machine,
            machineName: browser.name,
            fullPath,
            completeText: e.dir ? `${e.name}/` : e.name,
            icon: fileIconName(e.name, !!e.dir),
            label: e.dir ? `${e.name}/` : e.name,
            meta: e.dir ? "folder" : `${e.size || 0} B`,
            run: split => {
              if (e.dir) openBrowser(browser.machine, browser.name, fullPath);
              else {
                orb.openFile(browser.machine, fullPath, split);
                orb.launcherOpen = false;
              }
            },
          };
        });
      if (browser.machine === "mitosis" && q && !list.some(x => x.label.toLowerCase() === q)) {
        const newPath = browser.path ? `${browser.path.replace(/\/+$/, "")}/${query.trim()}` : query.trim();
        list.push({
          id: `create:${newPath}`,
          dir: false,
          icon: "plus",
          label: `Create "${newPath}"`,
          meta: "new shared file",
          run: async split => {
            await orb.fsWrite("mitosis", newPath, "");
            orb.openFile("mitosis", newPath, split);
            orb.launcherOpen = false;
          },
        });
      }
      return list;
    }
    const all = rootItems();
    if (!q) return all;
    const baseFiltered = all.filter(it =>
      it.label.toLowerCase().includes(q) ||
      (it.meta || "").toLowerCase().includes(q) ||
      (it.group || "").toLowerCase().includes(q),
    );
    const seenIds = new Set(baseFiltered.map(x => x.id));
    const fsItems = [];
    for (const m of findMatches) {
      const id = `find:${m.machine}|${m.path}`;
      if (seenIds.has(id) || seenIds.has(`file:${m.machine}|${m.path}`)) continue;
      seenIds.add(id);
      fsItems.push({
        id,
        dir: !!m.dir,
        machine: m.machine,
        machineName: m.machineName,
        fullPath: m.path,
        completeText: m.dir ? `${m.rel}/` : m.rel,
        icon: fileIconName(m.name, !!m.dir),
        badge: m.machine === "mitosis" ? "mitosis" : "",
        label: m.dir ? `${m.rel}/` : m.rel,
        meta: m.machine === "mitosis" ? "shared" : m.machineName,
        run: split => {
          if (m.dir) openBrowser(m.machine, m.machineName, m.path);
          else {
            orb.openFile(m.machine, m.path, split);
            orb.launcherOpen = false;
          }
        },
      });
    }
    return [...baseFiltered, ...fsItems];
  });

  $effect(() => {
    if (selected >= filteredItems.length) selected = Math.max(0, filteredItems.length - 1);
  });

  function activate(item, e) {
    if (!item) return;
    const split = e?.altKey ? (e.shiftKey ? "bottom" : "right") : "";
    item.run(split);
  }

  let launcherListEl = $state(null);
  let ptrX = -1;
  let ptrY = -1;

  function onLauncherPointerMove(e) {
    if (ptrX < 0) { ptrX = e.clientX; ptrY = e.clientY; return; }
    const dx = e.clientX - ptrX;
    const dy = e.clientY - ptrY;
    if (dx * dx + dy * dy >= 4) {
      ptrX = e.clientX;
      ptrY = e.clientY;
      pointerUnlocked = true;
    }
  }

  function onKeydown(e) {
    if (e.key === "Tab") {
      const cur = filteredItems[selected];
      if (cur) {
        e.preventDefault();
        if (cur.dir && cur.machine && cur.fullPath !== undefined) {
          openBrowser(cur.machine, cur.machineName || cur.machine, cur.fullPath);
        } else if (cur.completeText) {
          query = cur.completeText;
          selected = 0;
          pointerUnlocked = false;
        }
      }
      return;
    }
    if (e.key === "Backspace" && browser && !query) {
      e.preventDefault();
      if (browser.path) openBrowser(browser.machine, browser.name, browser.parent || "");
      else browser = null;
      return;
    }
    handleListKeydown(e, {
      count: filteredItems.length,
      index: selected,
      ctrlNP: true,
      onClose: () => {
        if (browser) {
          browser = null;
          query = "";
          selected = 0;
        } else {
          orb.launcherOpen = false;
        }
      },
      onIndex: next => {
        pointerUnlocked = false;
        ptrX = -1;
        selected = next;
        queueMicrotask(() => launcherListEl?.querySelector(".launcher-row.on")?.scrollIntoView({ block: "nearest" }));
      },
      onSelect: (idx, ev) => activate(filteredItems[idx], ev),
    });
  }
</script>

{#if orb.launcherOpen}
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="launcher-backdrop" onclick={() => (orb.launcherOpen = false)} onkeydown={onKeydown}>
    <!-- svelte-ignore a11y_click_events_have_key_events -->
    <div class="launcher-modal" role="dialog" tabindex="-1" aria-label="New tab launcher" onclick={e => e.stopPropagation()}>
      <div class="launcher-head">
        {#if browser}
          <button type="button" class="back-btn" onclick={() => (browser.path ? openBrowser(browser.machine, browser.name, browser.parent || "") : (browser = null))}>
            ← {browser.name}
          </button>
          <span class="crumb">{tidy(browser.path) || "/"}</span>
        {/if}
        <input
          bind:this={inputEl}
          bind:value={query}
          oninput={() => { selected = 0; pointerUnlocked = false; }}
          class="launcher-input"
          placeholder={browser ? (browser.machine === "mitosis" ? "Filter or type new file path…" : "Filter files…") : "New chat, open file, shared pack, terminal…"}
          aria-label="Search launcher"
        />
      </div>

      <div class="launcher-list scroll" class:kb-nav={!pointerUnlocked} bind:this={launcherListEl} role="listbox" tabindex="-1" onpointermove={onLauncherPointerMove}>
        {#if browser?.loading}
          <div class="launcher-empty">Loading…</div>
        {:else if browser?.error}
          <div class="launcher-empty err">{browser.error}</div>
        {:else if !filteredItems.length}
          <div class="launcher-empty">No matches</div>
        {:else}
          {#each filteredItems as item, i (item.id)}
            <button
              type="button"
              class="launcher-row"
              class:on={i === selected}
              role="option"
              aria-selected={i === selected}
              onmouseenter={() => { if (pointerUnlocked) selected = i; }}
              onclick={e => activate(item, e)}
            >
              <span class="row-left">
                {#if item.icon}
                  <Icon name={item.icon} size={13} class="row-ico" />
                {/if}
                {#if item.badge}
                  <span class="badge">{item.badge}</span>
                {:else if item.hue !== undefined}
                  <i class="led" style="--hue: var(--hue{item.hue})"></i>
                {/if}
                <span class="row-label">{item.label}</span>
              </span>
              <span class="row-meta">{item.meta || ""}</span>
            </button>
          {/each}
        {/if}
      </div>

      <footer class="launcher-foot">
        <span><kbd>↑</kbd><kbd>↓</kbd> navigate</span>
        <span><kbd>Tab</kbd> complete</span>
        <span><kbd>↵</kbd> open</span>
        <span><kbd>⌥↵</kbd> split right</span>
        <span><kbd>⌥⇧↵</kbd> split bottom</span>
        {#if browser}<span><kbd>⌫</kbd> up</span>{/if}
        <span><kbd>Esc</kbd> {browser ? "back" : "close"}</span>
      </footer>
    </div>
  </div>
{/if}

<style>
  .launcher-backdrop {
    position: fixed;
    inset: 0;
    z-index: 60;
    background: rgba(0, 0, 0, 0.36);
    display: flex;
    align-items: flex-start;
    justify-content: center;
    padding-top: 12vh;
  }
  .launcher-modal {
    width: min(560px, 92vw);
    max-height: 70vh;
    display: flex;
    flex-direction: column;
    background: var(--bg);
    border: 1px solid var(--line);
    border-radius: 10px;
    box-shadow: 0 20px 50px rgba(0, 0, 0, 0.28);
    overflow: hidden;
  }
  .launcher-head {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 10px 14px;
    border-bottom: 1px solid var(--hair);
    background: var(--well);
  }
  .back-btn {
    font-family: var(--mono);
    font-size: 11px;
    padding: 3px 7px;
    border: 1px solid var(--line);
    border-radius: 4px;
    background: var(--bg);
    color: var(--ink2);
    cursor: pointer;
    flex-shrink: 0;
  }
  .crumb {
    font-family: var(--mono);
    font-size: 11px;
    color: var(--ink3);
    max-width: 160px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .launcher-input {
    flex: 1;
    border: 0;
    outline: 0;
    background: transparent;
    color: var(--ink);
    font-family: var(--mono);
    font-size: 13px;
  }
  .launcher-list {
    flex: 1;
    overflow: auto;
    padding: 6px;
  }
  .launcher-row {
    width: 100%;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 8px 10px;
    border: 0;
    border-radius: 6px;
    background: transparent;
    color: var(--ink);
    cursor: pointer;
    text-align: left;
    font-family: var(--mono);
    font-size: 12px;
  }
  .launcher-row.on {
    background: var(--well);
    outline: 1px solid var(--line);
  }
  .row-left {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }
  .row-label {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .row-meta {
    font-size: 11px;
    color: var(--ink3);
    flex-shrink: 0;
    max-width: 200px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .led {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--hue, var(--accent));
    flex-shrink: 0;
  }
  .badge {
    font-size: 10px;
    padding: 1px 5px;
    border-radius: 4px;
    border: 1px solid var(--line);
    color: var(--accent);
  }
  .launcher-empty {
    padding: 20px;
    text-align: center;
    font-family: var(--mono);
    font-size: 12px;
    color: var(--ink3);
  }
  .launcher-empty.err {
    color: var(--err, #d93829);
  }
  .launcher-foot {
    display: flex;
    flex-wrap: wrap;
    gap: 12px;
    padding: 8px 14px;
    border-top: 1px solid var(--hair);
    background: var(--well);
    font-family: var(--mono);
    font-size: 10px;
    color: var(--ink3);
  }
  .launcher-foot kbd {
    padding: 1px 4px;
    border: 1px solid var(--line);
    border-radius: 3px;
    background: var(--bg);
    color: var(--ink2);
    margin-right: 3px;
  }
</style>
