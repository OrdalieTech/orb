<script>
  import { orb } from "../lib/store.svelte.js";
  import { base, tidy } from "../lib/utils.js";
  import { modelOf, shortModel } from "../lib/conversation.js";
  import PromptBox from "./PromptBox.svelte";
  import ActivityList from "./ActivityList.svelte";
  import GridMenu from "./GridMenu.svelte";
  import { planShare, usageOf } from "../lib/conversation.js";
  import Icon from "./Icon.svelte";
  import { CAPTION, LANE, ORBIT, RING, hopPaths, needleAngle, routeLayout } from "../lib/route.js";

  let { tileId = "home" } = $props();
  let onboardDismissed = $state(false);

  let aim = $derived.by(() => {
    void orb.aimVersion;
    void orb.home;
    return orb.getAim();
  });
  let m = $derived.by(() => {
    void orb.aimVersion;
    void orb.defaultsByPeer;
    return modelOf(orb, null);
  });
  let launching = $derived(orb.state.launching || "");
  let starting = $derived(launching.startsWith("starting"));

  // The route: where the message goes. Each stop is a control; ⇥ walks them. The reasoning stop
  // exists only when the model has levels.
  let stop = $state(0);
  // Set once ⇥ (or keyboard focus) reaches the route, so touch and clicks never show a focused stop.
  let keyed = $state(false);
  let deviceName = $derived(aim.machine ? (aim.machine.self ? aim.machine.name || "this tab" : aim.machine.name) : "no device");
  let stops = $derived([
    { key: "device", value: deviceName, caption: "device" },
    { key: "folder", value: aim.cwd ? base(aim.cwd) : "home", caption: "folder" },
    { key: "model", value: shortModel(m.model) || (aim.machine?.self ? "add a key" : "model"), caption: "model" },
    ...(m.levels?.length ? [{ key: "reasoning", value: m.thinking || "default", caption: "reasoning" }] : []),
  ]);
  let focus = $derived(keyed ? Math.min(stop, stops.length - 1) : -1);
  // This device's dot is fg; a peer's carries its hue.
  let dotInk = $derived(!aim.machine || aim.machine.self || !aim.machine.hue ? "var(--fg)" : `var(--hue${aim.machine.hue})`);
  let needle = $derived(needleAngle(m.thinking, m.levels));

  // The first ⇥ shows the current stop; the next ones move on.
  function nextStop(d) {
    if (keyed) stop = (stop + d + stops.length) % stops.length;
    else stop = Math.min(stop, stops.length - 1);
    keyed = true;
  }

  function focusStop(e, i) {
    if (!e.currentTarget.matches(":focus-visible")) return;
    stop = i;
    keyed = true;
  }

  // Natural widths come from an unconstrained copy of each column, so fonts loading re-lay the bar.
  let routeWidth = $state(0);
  let natural = $state([]);
  let layout = $derived.by(() => {
    const n = stops.length;
    const ws = natural.slice(0, n).map(r => Math.ceil(r?.width || 0));
    if (!routeWidth || ws.length < n || ws.some(w => !w)) return [];
    return routeLayout(routeWidth, ws);
  });
  let centers = $derived(layout.map(s => Math.round(s.c)));
  let hops = $derived(hopPaths(centers, focus));

  function choose(i) {
    stop = i;
    const k = stops[i].key;
    if (k === "device") pickDevice();
    else if (k === "folder") pickFolder();
    else if (k === "model") {
      if (aim.machine?.self && !m.model) orb.openSettings("providers", aim.machine.id);
      else orb.openModelDeck(null);
    } else pickReasoning();
  }

  async function pickDevice() {
    const options = [];
    for (const d of orb.home.machines || []) {
      const hidden = orb.isPeerHidden(d.id);
      const up = d.self ? orb.state.up : d.connected;
      if (!d.self && !d.launch) continue;
      options.push({
        label: d.self ? d.name || "this tab" : d.name,
        detail: [d.self && d.name ? "this tab" : "", hidden ? "hidden" : "", !up ? "offline" : "", aim.machine?.id === d.id ? "current" : ""].filter(Boolean).join(" · "),
        hue: d.hue || 0,
        value: () => (hidden ? orb.openDeviceMenu(d) : orb.aimAt(d.id)),
      });
    }
    if (aim.machine) options.push({ label: `${deviceName} options`, detail: "colour, providers, plugins, rename", value: () => orb.openDeviceMenu(aim.machine) });
    options.push({ label: "pair a device", detail: "invite link, code or SSH", value: () => (orb.spreadModalOpen = true) });
    const picked = await orb.pick("device", options);
    picked?.();
  }

  async function pickFolder() {
    const d = aim.machine;
    if (!d) return;
    const options = [{ label: "home", detail: d.self ? "this tab's workspace" : "home folder", on: !aim.cwd, value: () => orb.aimAt(d.id) }];
    for (const f of (d.folders || []).filter(f => f.cwd && tidy(f.cwd) !== "~").slice(0, 8)) {
      options.push({
        label: base(f.cwd),
        detail: `${tidy(f.cwd)}${f.threads ? ` · ${f.threads} thread${f.threads === 1 ? "" : "s"}` : ""}`,
        on: aim.cwd === f.cwd,
        value: () => orb.aimAt(d.id, f.cwd),
      });
    }
    if (!d.self && d.launch && d.connected) {
      options.push({ label: "browse folders", detail: `on ${d.name}`, value: () => (orb.explorerPeer = d.id) });
    }
    const picked = await orb.pick("folder", options);
    picked?.();
  }

  async function pickReasoning() {
    const d = aim.machine;
    const levels = m.levels || [];
    if (!d || !m.model || levels.length < 2) return orb.openModelDeck(null);
    const picked = await orb.pick("reasoning", levels.map(l => ({ label: l, detail: l === m.thinking ? "current" : "" })));
    if (picked && picked !== m.thinking) orb.setDefaultModel(d.id, m.model, picked);
  }

  // Onboarding: no provider yet on the device a message would go to.
  let providerPeer = $derived(aim.machine?.id || orb.defaultPeer() || orb.state.self);
  let defaults = $derived(providerPeer ? orb.defaultsByPeer[providerPeer] : null);
  let hasModels = $derived(defaults?.models?.length || (orb.state.tabs || []).some(t => t.models?.length));
  let hasRemote = $derived((orb.home.machines || []).some(d => !d.self));
  let showOnboarding = $derived(!onboardDismissed && orb.state.up && defaults && !hasModels);
  const LOCAL_PROVIDERS = [
    { id: "anthropic", label: "Anthropic", placeholder: "sk-ant-…" },
    { id: "openai", label: "OpenAI", placeholder: "sk-…" },
    { id: "google", label: "Google", placeholder: "AIza…" },
    { id: "mistral", label: "Mistral", placeholder: "Mistral API key" },
    { id: "openrouter", label: "OpenRouter", placeholder: "sk-or-…" },
  ];
  const REMOTE_PROVIDERS = [
    { id: "anthropic", label: "Anthropic" },
    { id: "openai-codex", label: "OpenAI" },
    { id: "mistral", label: "Mistral" },
    { id: "google", label: "Google" },
  ];
  let picked = $state(null);
  let localKey = $state("");
  let savingKey = $state(false);
  let keyError = $state("");
  let keyInput = $state(null);
  let local = $derived(!!aim.machine?.self || !hasRemote);

  function pickLocalProvider(p) {
    if (picked?.id === p.id) {
      picked = null;
      return;
    }
    picked = p;
    localKey = "";
    keyError = "";
    queueMicrotask(() => keyInput?.focus());
  }

  async function submitLocalKey(e) {
    e?.preventDefault();
    const key = localKey.trim();
    if (!picked || !key || savingKey) return;
    savingKey = true;
    keyError = "";
    try {
      await orb.saveLocalKey(picked.id, key);
      orb.showToast(`${picked.label} ready in this tab`);
      picked = null;
      localKey = "";
      orb.bumpFocus();
    } catch (err) {
      keyError = err?.message || String(err);
    } finally {
      savingKey = false;
    }
  }

  function openEntry(e, entry) {
    if (entry.tab && orb.getTab(entry.tab)) orb.focus(entry.tab);
    else orb.openEntry(entry.key);
  }
  let entries = $derived(orb.activityEntries());
  let searching = $state(false);
  let query = $state("");
  let shownEntries = $derived.by(() => {
    const q = query.trim().toLowerCase();
    if (!q) return entries;
    return entries.filter(e => [e.title, e.where, e.folder, e.detail].some(x => String(x || "").toLowerCase().includes(q)));
  });
  let usage = $derived(usageOf(orb, null));
  let plan = $derived(planShare(usage));
  let self = $derived((orb.home.machines || []).find(m => m.self) || null);
  let others = $derived((orb.home.machines || []).filter(m => !m.self && !orb.isPeerHidden(m.id)).length);
</script>

{#snippet route()}
  <div class="route" class:sized={layout.length > 0} role="group" aria-label="Where the message goes"
    bind:clientWidth={routeWidth} style:--cap="{CAPTION}px" style:--lane="{LANE}px">
    <span class="sizer" aria-hidden="true">
      {#each stops as s, i (s.key)}
        <span class="nat" bind:contentRect={natural[i]}><span class="c">{s.caption}</span><span class="v">{s.value}</span></span>
      {/each}
    </span>
    <svg class="lane" aria-hidden="true">
      {#each hops as d, i (i)}
        {#if d}<path class="hop" {d} />{/if}
      {/each}
      {#each stops as s, i (s.key)}
        {#if layout[i]}
          <g class="mark" class:on={i === focus} transform="translate({centers[i]} {LANE / 2})">
            <ellipse class="orbit" rx={ORBIT.w / 2} ry={ORBIT.h / 2} />
            <circle class="ring" r={RING / 2 - 0.5} />
            {#if s.key === "device"}
              <circle class="dot" r="2" style:fill={i === focus ? "var(--on-amber)" : dotInk} />
            {:else if s.key === "reasoning" && needle !== null}
              <line class="needle" x2={RING / 2 - 2.5} style:transform="rotate({needle}deg)" />
            {/if}
          </g>
        {/if}
      {/each}
    </svg>
    {#each stops as s, i (s.key)}
      <button type="button" class="stop press" style:left="{layout[i]?.x ?? 0}px" style:width="{layout[i]?.w ?? 0}px"
        onclick={() => choose(i)} onfocus={e => focusStop(e, i)} title="Change the {s.caption}">
        <span class="c">{s.caption}</span>
        <span class="v">{s.value}</span>
      </button>
    {/each}
  </div>
{/snippet}

{#snippet onboarding()}
  {#if showOnboarding}
    <section class="onboard" aria-label="Get started">
      {#if local}
        <p class="ob-title">Add a provider key to talk from this tab.</p>
        <div class="ob-actions">
          {#each LOCAL_PROVIDERS as p (p.id)}
            <button type="button" class="btn" class:inverted={picked?.id === p.id} onclick={() => pickLocalProvider(p)}>{p.label}</button>
          {/each}
          <button type="button" class="btn plain" onclick={() => orb.openSettings("providers", providerPeer)}>more</button>
        </div>
        {#if picked}
          <form class="inline-key" onsubmit={submitLocalKey}>
            <input bind:this={keyInput} type="password" bind:value={localKey} placeholder={picked.placeholder}
              aria-label={`${picked.label} API key`} autocomplete="off" spellcheck="false" disabled={savingKey}
              onkeydown={e => { if (e.key === "Escape") picked = null; }} />
            <button type="submit" class="btn inverted" disabled={savingKey || !localKey.trim()}>{savingKey ? "saving" : "save"}</button>
          </form>
          <p class="note" class:alarm={!!keyError}>{keyError || "Stored in this browser."}</p>
        {/if}
      {:else}
        <p class="ob-title">Connect a provider on {deviceName} to send the first message.</p>
        <div class="ob-actions">
          {#each REMOTE_PROVIDERS as p (p.id)}
            <button type="button" class="btn" onclick={() => orb.openSettings("providers", providerPeer, p.id)}>{p.label}</button>
          {/each}
          <button type="button" class="btn plain" onclick={() => (onboardDismissed = true)}>later</button>
        </div>
      {/if}
      {#if !hasRemote}
        <button type="button" class="btn plain pair" onclick={() => (orb.spreadModalOpen = true)}>pair a device</button>
      {/if}
    </section>
  {/if}
  {#if launching && launching !== orb.dismissedLaunch}
    <button type="button" class="launch" class:down={!starting} onclick={() => { if (!starting) orb.dismissedLaunch = launching; }}>
      {launching}{#if !starting}<Icon name="x" size={10} />{/if}
    </button>
  {/if}
{/snippet}

{#if orb.wide}
  <div class="home">
    <div class="blank">
      <div class="title-card new">
        <span class="kanji">新規</span>
        <span class="word">New conversation</span>
      </div>
      {@render route()}
      {@render onboarding()}
      <div class="col">
        <PromptBox tab={null} {tileId} onTab={nextStop} onEmptyEnter={() => choose(Math.min(stop, stops.length - 1))} />
      </div>
    </div>
  </div>
{:else}
  <div class="phone">
    <header class="ph-top">
      <span class="wordmark"><b>ORB</b></span>
      <span class="sp"></span>
      {#if orb.shouldShowUpdatePill}
        <button type="button" class="ibtn upd press" onclick={() => orb.openSettings("mitosis", orb.defaultPeer())}>update <span class="num">{orb.latestRelease}</span></button>
      {/if}
      <button type="button" class="sq press" class:on={searching} onclick={() => (searching = !searching)} aria-label="Search conversations">
        <svg width="17" height="17" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" aria-hidden="true"><circle cx="7" cy="7" r="5" /><path d="M11 11l3.5 3.5" /></svg>
      </button>
      <button type="button" class="sq press" onclick={() => orb.bumpFocus()} aria-label="New conversation">
        <svg width="17" height="17" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path d="M8 3v10M3 8h10" /></svg>
      </button>
    </header>
    <div class="ph-list scroll">
      {#if searching}
        <!-- svelte-ignore a11y_autofocus -->
        <input class="ph-search" type="search" bind:value={query} placeholder="Search conversations" aria-label="Search conversations" autofocus
          onkeydown={e => { if (e.key === "Escape") { query = ""; searching = false; } }} />
      {/if}
      <ActivityList entries={shownEntries} onOpen={openEntry} phone hold={searching} />
      {#if !shownEntries.length}
        <p class="none">{query ? "Nothing matches." : orb.home.machines?.length ? "No conversations yet." : "Reading conversations…"}</p>
      {/if}
    </div>
    <div class="ph-foot">
      <button type="button" class="me press" onclick={() => orb.openSettings("mitosis", orb.state.self)} title="Devices and pairing">
        <span class="who">{self?.name || "this tab"}</span>
        <span class="count num">{others} device{others === 1 ? "" : "s"}</span>
      </button>
      <GridMenu {plan} phone />
    </div>
    <div class="ph-new">
      {@render onboarding()}
      {@render route()}
      <PromptBox tab={null} {tileId} onTab={nextStop} onEmptyEnter={() => choose(Math.min(stop, stops.length - 1))} />
    </div>
  </div>
{/if}

<style>
  .home {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
    background: var(--panel);
  }
  /* Everything centred: the title card, the route and the composer just below it. */
  .blank {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 30px;
    padding: 0 24px 60px;
  }
  .title-card.new { gap: 14px; }
  .title-card.new .kanji {
    font-size: 56px;
    transform: scaleX(0.8);
    margin-right: -0.4em;
  }
  .title-card .word { font-size: 16px; color: var(--meta); padding-bottom: 4px; }
  .col { width: 100%; max-width: 700px; }

  /* Route: the stops on one hairline that hops from ring to ring. The line and every ring share
     faint and one 1px stroke; colour is only the focused stop (amber in a tilted orbit) and the
     device dot. Columns are placed by routeLayout, the sizer measures their natural widths. */
  .route {
    position: relative;
    width: min(600px, 100%);
    height: calc(var(--cap) + var(--lane) + 12px + 18px);
  }
  .route:not(.sized) { visibility: hidden; }
  .sizer {
    position: absolute;
    top: 0;
    left: 0;
    display: flex;
    width: max-content;
    visibility: hidden;
    pointer-events: none;
  }
  .nat { display: flex; flex-direction: column; align-items: center; }
  .lane {
    position: absolute;
    top: calc(var(--cap) + 6px);
    left: 0;
    width: 100%;
    height: var(--lane);
    overflow: visible;
    pointer-events: none;
  }
  .hop { fill: none; stroke: var(--faint); stroke-width: 1; stroke-linecap: round; }
  .ring {
    fill: transparent;
    stroke: var(--faint);
    stroke-width: 1;
    transition: fill 120ms var(--ease-out), stroke 120ms var(--ease-out);
  }
  .dot { transition: fill 120ms var(--ease-out); }
  .needle {
    stroke: var(--fg);
    stroke-width: 1.25;
    stroke-linecap: round;
    transition: transform 200ms var(--ease-out), stroke 120ms var(--ease-out);
  }
  .orbit {
    fill: none;
    stroke: var(--amber);
    stroke-width: 1;
    opacity: 0;
    transform: rotate(-20deg) scale(0.8);
    transition: opacity 120ms var(--ease-out), transform 120ms var(--ease-out);
  }
  .mark.on .ring { fill: var(--amber); stroke: var(--amber); }
  .mark.on .needle { stroke: var(--on-amber); }
  .mark.on .orbit { opacity: 1; transform: rotate(-20deg) scale(1); }
  .stop {
    position: absolute;
    top: 0;
    display: flex;
    flex-direction: column;
    align-items: center;
    height: 100%;
    padding: 0;
    border: 0;
    background: transparent;
    color: var(--fg);
    cursor: pointer;
  }
  /* Keyboard focus shows as the amber ring and orbit, which focusStop moves here. */
  .stop:focus-visible { outline: none; }
  .c {
    height: var(--cap);
    font: 400 12px/var(--cap) var(--font-mono);
    color: var(--faint);
    white-space: nowrap;
  }
  .v {
    max-width: 100%;
    margin-top: calc(var(--lane) + 12px);
    font-size: 14.5px;
    line-height: 18px;
    color: var(--fg);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .nat .v { overflow: visible; }

  .onboard {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 12px;
    max-width: 560px;
    text-align: center;
  }
  .ob-title { font-size: var(--message); color: var(--mute); }
  .ob-actions { display: flex; flex-wrap: wrap; justify-content: center; gap: 2px; }
  .inline-key { display: flex; gap: 2px; width: 100%; max-width: 420px; }
  .inline-key input {
    flex: 1;
    min-width: 0;
    height: 32px;
    padding: 0 10px;
    border: 0;
    border-radius: var(--r-row);
    background: var(--raised);
    color: var(--fg);
    font-size: var(--ui);
    outline: none;
  }
  .note { font-size: var(--caption); color: var(--faint); }
  .launch {
    display: inline-flex;
    align-items: center;
    gap: 10px;
    padding: 6px 12px;
    border: 0;
    border-radius: var(--r-row);
    background: var(--raised);
    color: var(--meta);
    font-size: var(--secondary);
    cursor: pointer;
  }
  .launch.down { color: var(--fail-ink); }

  /* Phones: the nav and the activity list, then the route and the composer. */
  .phone {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
    background: var(--side);
  }
  .ph-top {
    display: flex;
    align-items: center;
    gap: 6px;
    height: 60px;
    padding: 0 10px 0 20px;
    flex-shrink: 0;
  }
  .wordmark b {
    display: inline-block;
    font: 700 19px var(--font-mono);
    letter-spacing: -0.02em;
    transform: scale(0.92, 1.4);
    transform-origin: left center;
  }
  .sp { flex: 1; }
  .ibtn {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 8px;
    min-width: 40px;
    height: 40px;
    padding: 0 10px;
    border: 0;
    border-radius: var(--r-row);
    background: transparent;
    color: var(--meta);
    font-size: var(--ui);
    cursor: pointer;
  }
  /* Search and new: square buttons one fill step up from Home. */
  .sq {
    display: grid;
    place-items: center;
    width: 40px;
    height: 40px;
    padding: 0;
    border: 0;
    border-radius: var(--r-row);
    background: var(--float);
    color: var(--mute);
    cursor: pointer;
  }
  .sq.on { background: var(--sunk); color: var(--fg); }
  .ph-foot { display: flex; align-items: center; gap: 6px; padding: 2px 10px 4px 10px; }
  .me {
    display: flex;
    flex: 1;
    min-width: 0;
    align-items: center;
    gap: 8px;
    height: 40px;
    padding: 0 12px;
    border: 0;
    border-radius: var(--r-row);
    background: transparent;
    color: var(--mute);
    font-size: var(--ui);
    cursor: pointer;
  }
  .who { min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .count { font-size: var(--secondary); color: var(--faint); white-space: nowrap; }
  .ibtn.upd { color: var(--amber); font-size: 13.5px; }
  .ph-list {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 0 10px 12px;
    -webkit-mask-image: linear-gradient(180deg, #000 calc(100% - 28px), transparent);
    mask-image: linear-gradient(180deg, #000 calc(100% - 28px), transparent);
  }
  .ph-search {
    width: 100%;
    height: 40px;
    margin: 0 0 8px;
    padding: 0 12px;
    border: 0;
    border-radius: var(--r-row);
    outline: none;
    background: var(--recessed);
    color: var(--fg);
    font-size: var(--ui);
  }
  /* iOS WebKit zooms the page into any field under 16px when it takes focus. */
  @supports (-webkit-touch-callout: none) {
    .ph-search { font-size: 16px; }
  }
  .none { padding: 14px 12px; font-size: var(--secondary); color: var(--faint); }
  .ph-new {
    display: flex;
    flex-direction: column;
    gap: 12px;
    padding: 10px 10px calc(10px + var(--sab));
    background: var(--side);
  }
  .ph-new .route { width: auto; margin: 0 6px; }
  .ph-new .v { font-size: 14px; }
  .ph-new .onboard { align-self: center; padding: 6px 0; }
</style>
