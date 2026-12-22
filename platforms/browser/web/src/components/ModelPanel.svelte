<script>
  import { tick, untrack } from "svelte";
  import { orb } from "../lib/store.svelte.js";
  import { easeDrawer, easeOut, reduced } from "../lib/motion.js";
  import { modelGroups, modelName, windowUsed } from "../lib/settings.js";
  import { nameParts } from "../lib/conversation.js";

  // The model selector (docs/DESIGN.md): a small panel anchored to what opened it (the
  // composer's model chip), a short bottom sheet on phones. Typing filters at once; ↑↓ move,
  // ⏎ picks, ⇧⏎ makes the row the default, ←→ step the reasoning, esc closes. Older models wait
  // behind the list's last line, folded again at each opening.
  let query = $state("");
  let older = $state(false);
  let at = $state(0);
  let input = $state(null);
  let listEl = $state(null);
  let anchor = $state(null);

  let aim = $derived.by(() => {
    void orb.aimVersion;
    void orb.home;
    return orb.getAim();
  });
  // A conversation in hand, else the machine Settings named, else where a new one would start.
  let tab = $derived(orb.modelDeckTab || (orb.modelDeckPeer ? null : orb.getTab(orb.activeTabId())));
  let machine = $derived(tab ? orb.getMachine(tab.peer) : orb.modelDeckPeer ? orb.getMachine(orb.modelDeckPeer) : aim.machine);
  let peerId = $derived(machine?.id || "");
  let def = $derived(orb.defaultsByPeer[peerId] || null);
  let source = $derived(
    tab || (def ? { model: def.default, models: def.models || [], levels: def.levels || [], thinking: def.thinking } : { models: [], levels: [] }),
  );
  let providers = $derived(orb.providersByPeer[peerId] || []);
  let accounts = $derived(orb.accountsByPeer[peerId] || []);
  let list = $derived(modelGroups(source.models, {
    query, older, current: source.model, def: def?.default,
    providerName: id => providers.find(p => p.id === id)?.name || "",
  }));
  let flat = $derived(list.groups.flatMap(g => g.models));
  let rows = $derived(flat.length + (list.hidden ? 1 : 0));
  let best = $derived(Math.max(0, ...(source.models || []).map(m => m.score || 0)));
  let provider = $derived((source.model || "").split("/")[0]);
  let mine = $derived(accounts.filter(a => a.provider === provider));
  let account = $derived(mine.find(a => a.active) || mine[0] || null);
  let levels = $derived(source.levels || []);

  $effect(() => {
    if (!orb.modelDeckOpen) return;
    untrack(() => {
      query = "";
      older = false;
      anchor = orb.modelDeckAnchor;
      at = Math.max(0, flat.findIndex(m => m.id === source.model));
      if (peerId) orb.refreshPeerMeta(peerId);
      // On phones the keyboard would cover the sheet: a tap on the filter line starts typing.
      if (orb.wide) requestAnimationFrame(() => input?.focus({ preventScroll: true }));
    });
  });

  // Placed over the anchor and right-aligned to it, or under it when it sits high on screen,
  // 24 from the window's edges at least and scrolling inside past that.
  let place = $derived.by(() => {
    if (!orb.wide || !anchor) return "";
    const w = 300, edge = 24;
    const vw = window.innerWidth;
    const vh = window.innerHeight;
    const left = Math.max(edge, Math.min(vw - w - edge, anchor.right - w));
    if (anchor.top > vh * 0.45) return `left:${left}px; bottom:${Math.round(vh - anchor.top + 8)}px; max-height:${Math.round(Math.min(520, anchor.top - 8 - edge))}px`;
    return `left:${left}px; top:${Math.round(anchor.bottom + 6)}px; max-height:${Math.round(Math.min(520, vh - anchor.bottom - 6 - edge))}px`;
  });

  function close() {
    orb.modelDeckOpen = false;
    orb.bumpFocus();
  }

  function choose(id) {
    if (!id) return;
    if (tab) orb.send({ do: "model", tab: tab.id, name: id });
    else if (peerId) orb.setDefaultModel(peerId, id, source.thinking || "");
    close();
  }

  function makeDefault(id) {
    if (!peerId || !id) return;
    orb.setDefaultModel(peerId, id);
    orb.showToast(`default model · ${modelName(id, source.models)}`);
  }

  function level(l) {
    if (tab) orb.send({ do: "thinking", tab: tab.id, name: l });
    else if (peerId && source.model) orb.setDefaultModel(peerId, source.model, l);
  }

  async function move(i) {
    if (!rows) return;
    at = (i + rows) % rows;
    await tick();
    listEl?.querySelector(".hi")?.scrollIntoView({ block: "nearest" });
  }

  // Unfolds the older models and lands on the first of them.
  function unfold() {
    const shown = new Set(flat);
    older = true;
    move(flat.findIndex(m => !shown.has(m)));
  }

  function onKey(e) {
    if (e.isComposing) return;
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      move(at + (e.key === "ArrowDown" ? 1 : -1));
    } else if (e.key === "Enter") {
      e.preventDefault();
      if (e.shiftKey) makeDefault(flat[at]?.id);
      else if (list.hidden && at === flat.length) unfold();
      else choose(flat[at]?.id);
    } else if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      close();
    } else if (!query && (e.key === "ArrowLeft" || e.key === "ArrowRight") && levels.length > 1) {
      e.preventDefault();
      const i = Math.max(0, levels.indexOf(source.thinking));
      level(levels[(i + (e.key === "ArrowRight" ? 1 : -1) + levels.length) % levels.length]);
    }
  }

  async function switchAccount() {
    if (mine.length < 2) {
      close();
      orb.openSettings("providers", peerId);
      return;
    }
    const picked = await orb.pick(`${provider} account`, mine.map(a => ({ label: a.name, detail: a.active ? "in use" : "", value: a.id })));
    if (picked && picked !== account?.id) orb.switchAccount(peerId, provider, picked);
  }

  // From its anchor, 160 ms (scale 0.98 and fade); the phone sheet slides up with the drawer curve.
  function enter() {
    if (reduced()) return { duration: 0 };
    if (!orb.wide) return { duration: 260, easing: easeDrawer, css: t => `transform: translateY(${(1 - t) * 100}%)` };
    return { duration: 160, easing: easeOut, css: t => `opacity: ${t}; transform: scale(${0.98 + 0.02 * t})` };
  }
</script>

{#if orb.modelDeckOpen}
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="catch" class:dim={!orb.wide} onpointerdown={e => { if (e.target === e.currentTarget) close(); }}></div>
  <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
  <div
    class="panel"
    class:sheet={!orb.wide}
    class:free={orb.wide && !anchor}
    style={place}
    role="dialog"
    aria-label="Model and reasoning"
    tabindex="-1"
    onkeydown={onKey}
    in:enter|global
  >
    <label class="filter">
      <span aria-hidden="true">›</span>
      <input
        bind:this={input}
        bind:value={query}
        oninput={() => (at = 0)}
        placeholder="filter {source.models?.length || 0} models"
        aria-label="Filter models"
        aria-controls="model-list"
        aria-activedescendant={at < rows ? `m-${at}` : undefined}
        autocomplete="off"
        autocapitalize="off"
        spellcheck="false"
      />
    </label>

    <div class="list scroll" id="model-list" role="listbox" bind:this={listEl}>
      {#each list.groups as g (g.provider)}
        {@const used = windowUsed(accounts, g.provider)}
        <div class="gh"><span>{g.provider}</span>{#if used}<span class="u" class:am={used.amber}>{used.name} {used.pct}%</span>{/if}</div>
        {#each g.models as m (m.id)}
          {@const { id } = m}
          {@const i = flat.indexOf(m)}
          {@const current = id === source.model}
          {@const isDefault = id === def?.default}
          <!-- svelte-ignore a11y_click_events_have_key_events -->
          <div
            class="it"
            class:cur={current}
            class:hi={i === at}
            id="m-{i}"
            role="option"
            tabindex="-1"
            aria-selected={current}
            onpointermove={() => (at = i)}
            onclick={() => choose(id)}
          >
            <span class="nm">{m.name}</span>
            {#if isDefault}
              <span class="note">default</span>
            {:else if peerId}
              <button type="button" class="note set" title="Make it the default (⇧⏎)" onclick={e => { e.stopPropagation(); makeDefault(id); }}>set default</button>
            {/if}
            {#if current}<i class="tick" aria-hidden="true"></i>{/if}
            {#if m.score}<span class="score">{Math.round(m.score)}<i aria-hidden="true"><b style:width="{(m.score / best) * 100}%"></b></i></span>{/if}
          </div>
        {/each}
      {/each}
      {#if !rows}
        <p class="empty">{query ? "no model matches" : machine && !def && !tab ? "reading models…" : "no models yet"}</p>
      {:else if list.hidden || best}
        <div class="end">
          {#if list.hidden}
            <!-- mousedown keeps the focus, and so the keys, on the filter. -->
            <button
              type="button"
              class="older"
              class:hi={at === flat.length}
              id="m-{flat.length}"
              role="option"
              aria-selected="false"
              tabindex="-1"
              onmousedown={e => e.preventDefault()}
              onpointermove={() => (at = flat.length)}
              onclick={unfold}
            >{list.hidden} older {list.hidden === 1 ? "model" : "models"}</button>
          {/if}
          {#if best}<span class="src">scores: Artificial Analysis</span>{/if}
        </div>
      {/if}
    </div>

    {#if levels.length > 1}
      {@const compact = levels.length > 5}
      <div class="lv" class:many={levels.length > 4} role="group" aria-label="Reasoning">
        <span class="k">reasoning</span>
        {#each levels as l (l)}
          <button type="button" class="o" class:on={l === source.thinking} class:persistent={l === "persistent"} aria-pressed={l === source.thinking} onclick={() => level(l)}>
            {compact ? l.replace("minimal", "min").replace("medium", "med").replace("persistent", "persist") : l}
          </button>
        {/each}
      </div>
    {/if}

    <div class="pf">
      {#if account}
        <button type="button" class="lnk acct" onclick={switchAccount} title={mine.length > 1 ? `${account.name}, switch account` : account.name}>{#each nameParts(account.name) as part, i}{#if i}<wbr />{/if}{part}{/each}</button>
      {:else}
        <span>{machine ? (machine.self ? "this tab" : machine.name) : ""}</span>
      {/if}
      {#if peerId}
        <button type="button" class="lnk" onclick={() => { close(); orb.openSettings("providers", peerId); }}>providers ›</button>
      {/if}
    </div>
  </div>
{/if}

<style>
  .catch { position: fixed; inset: 0; z-index: 20; }
  .catch.dim { background: var(--backdrop); animation: backdrop-in 160ms var(--ease-out); }
  .panel {
    position: fixed;
    z-index: 21;
    width: 300px;
    max-height: min(520px, 80dvh);
    display: flex;
    flex-direction: column;
    padding: 6px;
    border-radius: var(--r-box);
    background: var(--pop);
    box-shadow: var(--shadow-panel);
    color: var(--fg);
    font-size: 13.5px;
    transform-origin: bottom right;
  }
  .panel.free { left: 50%; bottom: 120px; margin-left: -150px; }
  .panel.sheet {
    left: 0;
    right: 0;
    bottom: 0;
    width: auto;
    max-width: 560px;
    max-height: 62dvh;
    margin: 0 auto;
    padding: 8px 8px calc(10px + var(--sab));
    border-radius: var(--r-win) var(--r-win) 0 0;
  }
  .filter {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 30px;
    padding: 0 8px;
    flex-shrink: 0;
    font: 12.5px var(--font-mono);
    color: var(--faint);
  }
  .filter input {
    flex: 1;
    min-width: 0;
    padding: 0;
    border: 0;
    outline: none;
    background: transparent;
    color: var(--fg);
    font: inherit;
    caret-color: var(--fg);
  }
  .filter input::placeholder { color: var(--faint); }
  .list { flex: 1; min-height: 0; overflow-y: auto; }
  .gh {
    display: flex;
    justify-content: space-between;
    align-items: baseline;
    padding: 8px 8px 2px;
    font-size: 12.5px;
    color: var(--faint);
  }
  .gh .u { font: 12px var(--font-mono); }
  .gh .u.am { color: var(--amber); }
  .it {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 28px;
    padding: 0 8px;
    border-radius: var(--r-row);
    font: 13.5px var(--font-human);
    color: var(--mute);
    cursor: pointer;
  }
  .it.cur { color: var(--fg); }
  .it.hi { background: var(--pop-hi); }
  .nm { flex: 1; min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .note { font: 12px var(--font-human); color: var(--faint); }
  .set {
    padding: 0;
    border: 0;
    background: none;
    cursor: pointer;
    display: none;
  }
  .it:hover .set, .it.hi .set { display: block; }
  .set:hover { color: var(--fg); }
  .tick {
    width: 10px;
    height: 6px;
    border-left: 1.25px solid var(--fg);
    border-bottom: 1.25px solid var(--fg);
    transform: rotate(-45deg) translateY(-2px);
    flex-shrink: 0;
  }
  .score { width: 28px; flex-shrink: 0; text-align: right; font: 12px/14px var(--font-mono); color: var(--faint); }
  .score i { display: block; height: 2px; background: var(--track); }
  .score b { display: block; height: 100%; background: var(--fg); }
  .end { display: flex; align-items: center; min-height: 28px; margin-top: 6px; font-size: 12px; color: var(--faint); }
  .older {
    height: 28px;
    padding: 0 8px;
    border: 0;
    border-radius: var(--r-row);
    background: none;
    color: var(--meta);
    font: 12.5px var(--font-human);
    cursor: pointer;
  }
  .older.hi { background: var(--pop-hi); color: var(--fg); }
  .src { margin-left: auto; padding: 0 8px; white-space: nowrap; }
  .empty { padding: 10px 8px; font-size: 12.5px; color: var(--faint); }
  .lv {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 2px;
    margin-top: 6px;
    padding: 4px 8px;
    flex-shrink: 0;
  }
  .lv .k { flex: 1; font-size: 12.5px; color: var(--faint); }
  .lv.many .k { flex: 1 0 100%; margin-bottom: 2px; }
  .o {
    padding: 2px 6px;
    border: 0;
    border-radius: var(--r-seg);
    background: transparent;
    color: var(--meta);
    font: 12px var(--font-mono);
    cursor: pointer;
  }
  .o:hover { color: var(--fg); }
  .o.on { background: var(--fg); color: var(--pop); }
  .o.persistent.on { background: #3B6CF6; color: #FFFFFF; }
  .pf {
    display: flex;
    justify-content: space-between;
    gap: 10px;
    padding: 6px 8px 2px;
    flex-shrink: 0;
    font-size: 12px;
    color: var(--faint);
  }
  .lnk {
    padding: 0;
    border: 0;
    background: none;
    color: var(--faint);
    font: inherit;
    cursor: pointer;
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .lnk:hover { color: var(--fg); }
  .pf .lnk:last-child { flex-shrink: 0; }
  /* The account wraps to a second line before it ellipsizes. */
  .lnk.acct {
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    white-space: normal;
    text-align: left;
    overflow-wrap: anywhere;
  }
  .sheet .it { height: 38px; font-size: 14px; }
  .sheet .older { height: 38px; }
  .sheet .o { padding: 5px 10px; }
</style>
