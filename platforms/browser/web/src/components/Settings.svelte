<script>
  import { onMount, untrack } from "svelte";
  import { orb } from "../lib/store.svelte.js";
  import { fadeT, reduced } from "../lib/motion.js";
  import { nameParts, pauseWords, planShare, usageOf } from "../lib/conversation.js";
  import { ICONS, modelName, SECTIONS } from "../lib/settings.js";
  import {
    allowsEmptyLoginAnswer,
    filterAccountsByQuery,
    mcpToggle,
    newerVersion,
    PLUGIN_ABOUT,
    providerHasAccount,
    providerLabel,
    resetsAt,
    SHORTCUT_GROUPS,
    shortPeer,
    tabName,
    createEdgeBack,
  } from "../lib/utils.js";

  // The Settings window (docs/DESIGN.md, "Settings (設定)"): a nav of sections with their counts
  // or states, and the chosen section's page. On phones the nav is the first screen and each
  // section pushes as its own page. Every section maps what the web already had.
  let pageName = $derived(orb.settingsPage.name);
  let page = $derived(pageName || "general");
  let section = $derived(SECTIONS.find(s => s.id === page) || SECTIONS[0]);
  let phone = $derived(!orb.wide);
  let atNav = $derived(phone && !pageName);
  let peerId = $derived(orb.settingsPage.peer || orb.defaultPeer());
  let vendorId = $derived(orb.settingsPage.vendor || "");

  let activeMachine = $derived(orb.getMachine(peerId));
  let deviceList = $derived([
    ...(orb.home.machines || []).filter(m => !m.self && m.connected),
    ...(orb.home.machines || []).filter(m => m.self),
  ]);

  // Providers state
  let providerQuery = $state("");
  let loadingProviders = $state(false);
  let loadingAccounts = $state(false);
  let selfModelCounts = $state(new Map());
  let localKeyVendor = $state("");
  let localKeyValue = $state("");
  let localKeySaving = $state(false);
  let localKeyError = $state("");
  let secretText = $state("");
  let secretVisible = $state(false);
  let manualPasteOpen = $state(false);
  let copiedCode = $state(false);
  let copiedLink = $state(false);
  let autoCopiedCode = "";
  let lastLoginDone = "";
  let lastLoginStateKey = "";

  // Plugins state
  let tabPlugins = $state({});
  let remotePlugins = $state([]);
  let pluginsPeer = $state("");
  let loadingPlugins = $state(false);

  // MCP state
  let mcpServers = $state([]);
  let mcpPeer = $state("");
  let loadingMcp = $state(false);
  let mcpFormOpen = $state(false);
  let mcpMode = $state("url"); // "url" | "stdio"
  let mcpName = $state("");
  let mcpUrl = $state("");
  let mcpCommand = $state("");
  let mcpToken = $state("");
  let mcpError = $state("");
  let mcpSaving = $state(false);

  // Mitosis state
  let syncGroup = $state(null);
  let updatingPeer = $state({});

  // Load page data reactively whenever page/peer/vendor changes.
  // untrack() prevents reads inside loadProviders/loadPlugins (e.g. providersByPeer,
  // accountsByPeer, defaultsByPeer) from re-triggering this effect in an infinite loop.
  $effect(() => {
    const p = page;
    const peer = peerId;
    const vendor = vendorId;
    if (!orb.rawTab) return;

    untrack(() => {
      if (p === "general") {
        const aim = orb.getAim();
        if (aim.machine?.id) orb.ensureDefaults(aim.machine.id);
      } else if (p === "providers") {
        loadProviders(peer, vendor);
      } else if (p === "plugins") {
        loadPlugins(peer);
      } else if (p === "mcp") {
        loadMcp(peer);
      } else if (p === "mitosis") {
        loadMitosis();
      }
    });
  });

  // The nav's counts and states come from what each section reads: read them once on opening.
  onMount(() => {
    if (!orb.rawTab) return;
    const peer = untrack(() => peerId);
    const remote = (orb.home.machines || []).find(m => !m.self && m.connected);
    if (untrack(() => page) !== "providers") orb.readMeta(peer, "accounts").catch(() => {});
    if (untrack(() => page) !== "plugins") loadPlugins(peer);
    if (untrack(() => page) !== "mcp" && remote) loadMcp(remote.id);
    requestAnimationFrame(() => (navEl?.querySelector(".ni.on") || navEl?.querySelector(".ni"))?.focus({ preventScroll: true }));
  });

  // Auto-copy device code on first appearance, reset stale inputs on state transitions,
  // and immediately reload Providers / Accounts / MCP when any sign-in completes.
  $effect(() => {
    const f = orb.state.login;
    const stateKey = f ? `${f.machine}|${f.provider}|${f.state}|${typeof f.prompt === "string" ? f.prompt : f.prompt?.message || ""}` : "";
    if (stateKey !== lastLoginStateKey) {
      lastLoginStateKey = stateKey;
      secretText = "";
      secretVisible = false;
      manualPasteOpen = false;
      copiedCode = false;
      copiedLink = false;
    }
    if (f?.state === "code" && f.code && f.code !== autoCopiedCode) {
      autoCopiedCode = f.code;
      navigator.clipboard?.writeText(f.code).then(() => {
        copiedCode = true;
        orb.showToast("code copied");
      }).catch(() => {});
    }
    if (f?.state === "done") {
      const key = `${f.machine}:${f.provider}`;
      if (key !== lastLoginDone) {
        lastLoginDone = key;
        untrack(() => {
          if (f.provider?.startsWith("mcp:")) {
            if (page === "mcp" && f.machine === peerId) loadMcp(peerId);
          } else if (f.machine) {
            orb.invalidateMeta(f.machine);
            orb.ensureDefaults(f.machine, true);
            loadProviders(f.machine, "");
          }
        });
      }
    } else if (!f) {
      lastLoginDone = "";
      autoCopiedCode = "";
      manualPasteOpen = false;
    }
  });

  // Clear transient input/visibility state whenever switching provider or machine.
  $effect(() => {
    void vendorId;
    void peerId;
    secretText = "";
    secretVisible = false;
    manualPasteOpen = false;
    copiedCode = false;
    copiedLink = false;
    localKeyVendor = vendorId || "";
    localKeyValue = "";
    localKeyError = "";
  });

  async function loadProviders(peer, vendor) {
    const m = orb.getMachine(peer);
    if (!m || m.self) {
      loadingAccounts = true;
      loadingProviders = !orb.providersByPeer[orb.state.self];
      try {
        const [rawAccounts, avail] = await Promise.all([
          orb.rawTab.accounts().catch(() => []),
          orb.rawTab.rpc("get_available_models").catch(() => ({ models: [] })),
          orb.readMeta(orb.state.self, "providers").catch(() => {}),
        ]);
        const sorted = [...(rawAccounts || [])].sort(
          (a, b) =>
            (a.provider_name || a.provider).localeCompare(b.provider_name || b.provider) ||
            Number(b.active) - Number(a.active) ||
            a.name.localeCompare(b.name),
        );
        orb.setAccounts(orb.state.self, sorted);
        const counts = new Map();
        for (const model of avail?.models || []) {
          counts.set(model.provider, (counts.get(model.provider) || 0) + 1);
        }
        selfModelCounts = counts;
        orb.ensureDefaults(orb.state.self);
      } finally {
        loadingAccounts = false;
        loadingProviders = false;
      }
      return;
    }
    if (vendor) return;
    loadingProviders = !orb.providersByPeer[peer];
    loadingAccounts = !orb.accountsByPeer[peer];
    orb.ensureDefaults(peer);
    orb.readMeta(peer, "providers").catch(err => orb.showError(err.message))
      .finally(() => { if (peer === peerId) loadingProviders = false; });
    orb.readMeta(peer, "accounts").catch(() => {})
      .finally(() => { if (peer === peerId) loadingAccounts = false; });
  }

  async function loadPlugins(peer) {
    const m = orb.getMachine(peer);
    loadingPlugins = true;
    try {
      if (!m || m.self) {
        tabPlugins = (await orb.rawTab.plugins()) || {};
        pluginsPeer = orb.state.self;
      } else {
        const list = (await orb.ask("plugins", { machine: peer })) || [];
        if (peer === peerId) {
          remotePlugins = list;
          pluginsPeer = peer;
        }
      }
    } catch (err) {
      if (peer === peerId) orb.showError(err.message);
    } finally {
      if (peer === peerId) loadingPlugins = false;
    }
  }

  async function loadMcp(peer) {
    const m = orb.getMachine(peer);
    if (!m || m.self) {
      mcpServers = [];
      loadingMcp = false;
      return;
    }
    loadingMcp = true;
    try {
      const res = await orb.ask("mcp", { machine: peer });
      // A slower device's answer must not land on the one picked since.
      if (page === "mcp" && peer !== peerId) return;
      mcpServers = Array.isArray(res) ? res : (res?.servers || []);
      mcpPeer = peer;
    } catch (err) {
      if (page === "mcp" && peer === peerId) orb.showError(err.message);
    } finally {
      loadingMcp = false;
    }
  }

  function splitCommand(raw) {
    const parts = [];
    let cur = "";
    let quote = "";
    for (let i = 0; i < raw.length; i++) {
      const ch = raw[i];
      if (quote) {
        if (ch === quote) quote = "";
        else cur += ch;
      } else if (ch === '"' || ch === "'") {
        quote = ch;
      } else if (/\s/.test(ch)) {
        if (cur) {
          parts.push(cur);
          cur = "";
        }
      } else {
        cur += ch;
      }
    }
    if (cur) parts.push(cur);
    return parts;
  }

  function mcpStatusText(s) {
    if (!s.enabled) return "disabled";
    if (s.oauth) {
      if (s.signed_in) return s.synced ? "signed in · synced" : "signed in";
      return "needs sign-in";
    }
    if (s.command) return "local";
    return s.synced ? "ready · synced" : "ready";
  }

  function mcpLedHue(s) {
    if (!s.enabled) return "var(--rule)";
    if (s.oauth && !s.signed_in) return "var(--rupture)";
    return "var(--hue1)";
  }

  async function openMcpMenu(s, e) {
    e?.preventDefault();
    const items = [];
    if (s.oauth) {
      items.push({ label: s.signed_in ? "sign out" : "sign in" });
    }
    items.push({ label: "remove" });
    const choice = await orb.pick(s.name, items);
    if (choice === "sign in") orb.startLogin(peerId, `mcp:${s.name}`, "oauth");
    else if (choice === "sign out") await logoutMcp(s);
    else if (choice === "remove") await removeMcp(s);
  }

  async function toggleMcp(s) {
    try {
      await orb.ask("mcp.toggle", mcpToggle(peerId, s));
      await loadMcp(peerId);
    } catch (err) {
      orb.showError(err.message);
    }
  }

  async function logoutMcp(s) {
    try {
      await orb.ask("mcp.logout", { machine: peerId, name: s.name });
      await loadMcp(peerId);
    } catch (err) {
      orb.showError(err.message);
    }
  }

  async function removeMcp(s) {
    try {
      await orb.ask("mcp.remove", { machine: peerId, name: s.name });
      await loadMcp(peerId);
    } catch (err) {
      orb.showError(err.message);
    }
  }

  async function addMcp(e) {
    e?.preventDefault();
    mcpError = "";
    const name = mcpName.trim();
    if (!name) {
      mcpError = "Enter a server name.";
      return;
    }
    const payload = { machine: peerId, name };
    if (mcpMode === "url") {
      const url = mcpUrl.trim();
      if (!url) {
        mcpError = "Enter a server URL (e.g. https://mcp.notion.com/mcp).";
        return;
      }
      payload.url = url;
      const tok = mcpToken.trim();
      if (tok) {
        payload.headers = { Authorization: tok.startsWith("Bearer ") ? tok : `Bearer ${tok}` };
      }
    } else {
      const parts = splitCommand(mcpCommand.trim());
      if (parts.length === 0) {
        mcpError = "Enter a local command (e.g. npx -y @modelcontextprotocol/server-filesystem /tmp).";
        return;
      }
      payload.command = parts[0];
      if (parts.length > 1) payload.args = parts.slice(1);
    }
    mcpSaving = true;
    try {
      await orb.ask("mcp.add", payload);
      mcpName = "";
      mcpUrl = "";
      mcpCommand = "";
      mcpToken = "";
      mcpFormOpen = false;
      await loadMcp(peerId);
    } catch (err) {
      mcpError = err.message || "Failed to add MCP server.";
    } finally {
      mcpSaving = false;
    }
  }

  async function loadMitosis() {
    syncGroup = await orb.rawTab.admin("sync").catch(() => null);
  }

  async function toggleTabPlugin(name, on) {
    try {
      tabPlugins = await orb.rawTab.plugins(name, on);
    } catch (err) {
      orb.showError(err.message);
    }
  }

  async function changeRemotePlugin(args) {
    try {
      await orb.ask("plugin", { machine: peerId, ...args });
      await loadPlugins(peerId);
    } catch (err) {
      orb.showError(err.message);
    }
  }

  async function syncNow() {
    try {
      syncGroup = await orb.rawTab.admin("sync");
      orb.showToast("synced");
    } catch (err) {
      orb.showError(err.message);
    }
  }

  async function updateRemoteDevice(m) {
    updatingPeer = { ...updatingPeer, [m.id]: `updating to ${orb.latestRelease || "latest"}…` };
    try {
      const res = await orb.ask("update", { machine: m.id });
      const msg = typeof res === "string" && res ? res : "updated";
      updatingPeer = { ...updatingPeer, [m.id]: msg };
      if (!msg.includes("reconnecting") && !msg.includes("restarting")) {
        setTimeout(() => {
          if (updatingPeer[m.id] === msg) {
            const copy = { ...updatingPeer };
            delete copy[m.id];
            updatingPeer = copy;
          }
        }, 4000);
      }
    } catch (err) {
      updatingPeer = { ...updatingPeer, [m.id]: err.message || "update failed" };
    }
  }

  async function forgetDevice(m) {
    if ((await orb.pick(`forget ${m.name}?`, [{ label: "keep it" }, { label: "forget" }])) !== "forget") return;
    try {
      await orb.ask("forget", { machine: m.id });
      await loadMitosis();
    } catch (err) {
      orb.showError(err.message);
    }
  }

  function startProviderLogin(machine, provider, auth) {
    if (orb.state.login && (orb.state.login.provider !== provider || orb.state.login.machine !== machine)) {
      orb.send({ do: "login.cancel" });
    }
    secretText = "";
    secretVisible = false;
    manualPasteOpen = false;
    orb.send({ do: "login", machine, provider, auth });
  }

  function cancelLoginFlow() {
    secretText = "";
    secretVisible = false;
    manualPasteOpen = false;
    copiedCode = false;
    copiedLink = false;
    orb.send({ do: "login.cancel" });
  }

  async function pasteIntoLoginInput() {
    try {
      const text = await navigator.clipboard?.readText();
      if (text) secretText = text.trim();
    } catch {
      orb.showToast("clipboard read blocked, press ⌘V or Ctrl+V");
    }
  }

  function copyLoginLink(url) {
    if (!url) return;
    navigator.clipboard?.writeText(url).then(() => {
      copiedLink = true;
      orb.showToast("link copied");
    }).catch(() => {});
  }

  function copyDeviceCode(code) {
    if (!code) return;
    navigator.clipboard?.writeText(code).then(() => {
      copiedCode = true;
      orb.showToast("code copied");
    }).catch(() => {});
  }

  function hasLocalCallback(url) {
    return /redirect_uri=[^&]*(localhost|127\.0\.0\.1)/i.test(url || "");
  }

  function sendLoginAnswer(flow) {
    const val = secretText.trim();
    if (!val && !allowsEmptyLoginAnswer(flow)) return;
    orb.send({ do: "login.answer", text: val });
    secretText = "";
    secretVisible = false;
    manualPasteOpen = false;
  }

  async function saveTabKey(providerId) {
    const key = localKeyValue.trim();
    if (!providerId || !key || localKeySaving) return;
    localKeySaving = true;
    localKeyError = "";
    try {
      await orb.saveLocalKey(providerId, key);
      localKeyValue = "";
      localKeyVendor = "";
      orb.showToast("API key saved in this browser");
      await loadProviders(orb.state.self, "");
    } catch (err) {
      localKeyError = err?.message || String(err);
    } finally {
      localKeySaving = false;
    }
  }

  async function removeTabAccount(providerId, accountId) {
    try {
      await orb.removeLocalAccount(providerId, accountId);
      orb.showToast("removed key");
      await loadProviders(orb.state.self, "");
    } catch (err) {
      orb.showError(err?.message || String(err));
    }
  }

  let remoteProviders = $derived(orb.providersByPeer[peerId] || []);
  let selfProviders = $derived(orb.providersByPeer[orb.state.self] || []);
  let remoteAccounts = $derived(orb.accountsByPeer[peerId] || []);
  let selfAccounts = $derived(orb.accountsByPeer[orb.state.self] || []);
  let filteredProviders = $derived.by(() => {
    const list = activeMachine?.self || !activeMachine ? selfProviders : remoteProviders;
    const q = providerQuery.trim().toLowerCase();
    if (!q) return list;
    return list.filter(p => `${p.name} ${p.id}`.toLowerCase().includes(q));
  });
  let filteredAccounts = $derived(
    filterAccountsByQuery(
      activeMachine?.self || !activeMachine ? selfAccounts : remoteAccounts,
      providerQuery,
    ),
  );
  let peerDefault = $derived(orb.defaultsByPeer[peerId] || null);
  let activeVendor = $derived(
    remoteProviders.find(x => x.id === vendorId) || { id: vendorId, name: vendorId, methods: [] },
  );
  let loginFlow = $derived(
    orb.state.login?.machine === peerId && orb.state.login?.provider === vendorId ? orb.state.login : null,
  );
  let mcpLoginFlow = $derived(
    orb.state.login?.machine === peerId && orb.state.login?.provider?.startsWith("mcp:") ? orb.state.login : null,
  );
  let generalDefault = $derived.by(() => {
    void orb.aimVersion;
    const m = orb.getAim().machine;
    return m ? { machine: m, def: orb.defaultsByPeer[m.id] } : null;
  });

  // The nav: a count or a state per section, in red ink when it needs you.
  let navEl = $state(null);
  let pageEl = $state(null);
  let plan = $derived(planShare(usageOf(orb, orb.getTab(orb.activeTabId()))));
  let counts = $derived.by(() => {
    const accts = orb.accountsByPeer[peerId] || [];
    const provs = orb.providersByPeer[peerId] || [];
    const on = !pluginsPeer ? "" : pluginsPeer === orb.state.self
      ? String(Object.values(tabPlugins).filter(Boolean).length)
      : String(remotePlugins.filter(p => p.on).length);
    const waiting = mcpServers.filter(s => s.enabled && s.oauth && !s.signed_in).length;
    const machines = (orb.home.machines || []).filter(m => !orb.isPeerHidden(m.id));
    return {
      providers: { text: accts.length ? String(accts.length) : provs.length ? String(provs.filter(p => p.ready).length) : "" },
      usage: { text: plan ? `${plan.pct}%` : "" },
      plugins: { text: on },
      mcp: waiting ? { text: String(waiting), red: true } : { text: mcpPeer ? String(mcpServers.length) : "" },
      mitosis: { text: plural(machines.length, "device"), red: machines.some(m => m.connected && m.outdated) },
    };
  });
  let selfMachine = $derived((orb.home.machines || []).find(m => m.self) || null);
  let footer = $derived.by(() => {
    const v = selfMachine?.version || "";
    if (!v) return "";
    const latest = orb.latestRelease;
    if (!latest) return `Orb ${v}`;
    return newerVersion(latest, v) ? `Orb ${v}, ${latest} available` : `Orb ${v}, up to date`;
  });

  function close() {
    orb.screen = "app";
  }

  // Phones: a section is pushed over the nav (in from the right, 280 ms) and goes back with its
  // chevron or a swipe from the left edge; at the nav the same swipe leaves Settings.
  const edgeBack = createEdgeBack();
  let backDx = $state(0);
  let backing = $state(false);
  let leaving = $state(false);
  let pushing = $state(false);
  let wasPage = false;
  $effect(() => {
    const onPage = phone && !!pageName;
    if (onPage && !wasPage && !reduced()) {
      pushing = true;
      setTimeout(() => (pushing = false), 280);
    }
    wasPage = onPage;
  });
  let navUnder = $derived(phone && !atNav && (backing || leaving || pushing));
  const back = () => (atNav ? close() : orb.openSettings(""));
  function edgeStart(e) {
    const t = e.touches[0];
    if (e.touches.length !== 1 || !phone) return edgeBack.cancel();
    edgeBack.start({ x: t.clientX, y: t.clientY, width: window.innerWidth || 390, now: e.timeStamp });
  }
  function edgeMove(e) {
    const t = e.touches[0];
    const m = t && edgeBack.move({ x: t.clientX, y: t.clientY, now: e.timeStamp });
    if (!m?.locked) return;
    backing = true;
    backDx = m.dx;
    if (e.cancelable) e.preventDefault();
  }
  function edgeEnd() {
    const { back: done } = edgeBack.end();
    if (!backing) return;
    backing = false;
    if (!done) {
      backDx = 0;
      return;
    }
    if (reduced()) {
      backDx = 0;
      back();
      return;
    }
    leaving = true;
    backDx = window.innerWidth;
    setTimeout(() => {
      back();
      leaving = false;
      backDx = 0;
    }, 180);
  }

  function go(id) {
    if (id === "usage") {
      orb.toggleUsage(true);
      return;
    }
    providerQuery = "";
    orb.openSettings(id, (id === "mcp" || id === "providers") && activeMachine?.self ? "" : peerId);
  }

  // ↑↓ walk the sections (the page follows on wide screens), ⏎ enters the page.
  function navKey(e, i) {
    const items = [...navEl.querySelectorAll(".ni")];
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      const j = (i + (e.key === "ArrowDown" ? 1 : -1) + items.length) % items.length;
      items[j].focus();
      if (!phone && SECTIONS[j].id !== "usage") go(SECTIONS[j].id);
    } else if (e.key === "Enter") {
      e.preventDefault();
      go(SECTIONS[i].id);
      requestAnimationFrame(() => pageEl?.querySelector("button:not(.close), input, [tabindex='0']")?.focus());
    }
  }

  const pickList = list => list.map(d => ({ label: d.self ? "this tab" : d.name, hue: d.hue || 0, value: d.id, on: d.id === peerId }));

  async function pickMachine(list = deviceList) {
    const picked = await orb.pick("machine", pickList(list));
    if (picked && picked !== peerId) {
      providerQuery = "";
      orb.openSettings(page, picked);
    }
  }

  async function pickDevice() {
    const list = [...orb.launchers(), ...(selfMachine ? [selfMachine] : [])];
    const current = generalDefault?.machine?.id;
    const picked = await orb.pick("device", list.map(d => ({ label: d.self ? "this tab" : d.name, hue: d.hue || 0, value: d.id, on: d.id === current })));
    if (picked) orb.aimAt(picked);
  }

  const where = m => (m ? (m.self ? "this tab" : m.name) : "");
  const hueOf = m => (m?.hue ? `var(--hue${m.hue})` : "var(--fg)");
  const plural = (n, w) => `${n} ${w}${n === 1 ? "" : "s"}`;
  const windowsText = a => (a.windows || []).map(w => `${w.name} ${Math.round(w.left)}% left${w.resets ? `, resets ${resetsAt(w.resets)}` : ""}`).join(" · ");
</script>

{#snippet nm(name)}{#each nameParts(name) as part, i}{#if i}<wbr />{/if}{part}{/each}{/snippet}

{#snippet seg(options, value, pick, label)}
  <span class="seg" role="group" aria-label={label}>
    {#each options as o (o)}
      <button type="button" class:on={o === value} aria-pressed={o === value} onclick={() => pick(o)}>{o}</button>
    {/each}
  </span>
{/snippet}

{#snippet sw(on, toggle, label)}
  <button type="button" class="sw" class:on role="switch" aria-checked={on} aria-label={label} onclick={toggle}><i></i></button>
{/snippet}

{#snippet drop(value, onclick, hue)}
  <button type="button" class="sel" {onclick}>
    {#if hue}<i class="dia" style:--u={hue}></i>{/if}
    <span>{value}</span>
    <svg width="9" height="6" viewBox="0 0 9 6" aria-hidden="true"><path d="M1 1l3.5 3.5L8 1" stroke="currentColor" stroke-width="1.25" fill="none" /></svg>
  </button>
{/snippet}

{#snippet machineRow(list, caption)}
  {#if list.length > 1}
    <div class="grp">
      <div class="row">
        <span class="l">Machine{#if caption}<small>{caption}</small>{/if}</span>
        {@render drop(where(activeMachine) || "pick one", () => pickMachine(list), hueOf(activeMachine))}
      </div>
    </div>
  {/if}
{/snippet}

{#snippet loginFlowCard(flow, opts)}
  <div class="grp">
    <div class="row col">
      {#if opts.title}<span class="l">{opts.title}</span>{/if}
      {#if flow.state === "starting"}
        <small class="ex">{flow.detail || "starting…"}</small>
      {:else if flow.state === "browser"}
        <span class="l">Continue in the browser</span>
        {#if flow.url}
          <code class="url" title={flow.url}>{flow.url}</code>
          <div class="acts">
            <a class="kb primary" href={flow.url} target="_blank" rel="noopener noreferrer">open the sign-in page</a>
            <button type="button" class="kb" onclick={() => copyLoginLink(flow.url)}>{copiedLink ? "copied" : "copy link"}</button>
          </div>
        {/if}
        <small class="ex">
          {flow.instructions || flow.detail || (flow.prompt ? "Finish in the browser, then paste the code or final redirect URL below." : "Waiting for sign-in in the browser…")}
        </small>
        {#if flow.prompt && hasLocalCallback(flow.url)}
          <small class="ex">If the redirect page says localhost can't be reached, copy the full URL from your browser bar and paste it below.</small>
        {/if}
        {#if flow.prompt || manualPasteOpen}
          <div class="acts">
            <input class="field grow" type="text" bind:value={secretText} placeholder={flow.prompt?.placeholder || "paste code or redirect URL"} autocomplete="off"
              onkeydown={e => { if (e.key === "Enter") sendLoginAnswer(flow); }} />
            <button type="button" class="kb" onclick={pasteIntoLoginInput}>paste</button>
            <button type="button" class="kb primary" disabled={!secretText.trim()} onclick={() => sendLoginAnswer(flow)}>continue</button>
          </div>
        {:else}
          <small class="ex">waiting for confirmation…</small>
        {/if}
      {:else if flow.state === "code"}
        <span class="l">Enter this code on the sign-in page</span>
        <button type="button" class="code-big" onclick={() => copyDeviceCode(flow.code)} title="Copy the code">{flow.code}</button>
        <div class="acts">
          {#if flow.url}<a class="kb primary" href={flow.url} target="_blank" rel="noopener noreferrer">open the sign-in page</a>{/if}
          <button type="button" class="kb" onclick={() => copyDeviceCode(flow.code)}>{copiedCode ? "code copied" : "copy code"}</button>
          {#if flow.url}<button type="button" class="kb" onclick={() => copyLoginLink(flow.url)}>{copiedLink ? "link copied" : "copy link"}</button>{/if}
        </div>
        {#if flow.detail}<small class="ex">{flow.detail}</small>{/if}
      {:else if flow.state === "asking"}
        {#if flow.url && !flow.prompt?.options?.length}
          <code class="url" title={flow.url}>{flow.url}</code>
          <div class="acts">
            <a class="kb primary" href={flow.url} target="_blank" rel="noopener noreferrer">open the sign-in page</a>
            <button type="button" class="kb" onclick={() => copyLoginLink(flow.url)}>{copiedLink ? "copied" : "copy link"}</button>
          </div>
        {/if}
        <small class="ex">{typeof flow.prompt === "string" ? flow.prompt : (flow.prompt?.message || "")}</small>
        {#if flow.prompt?.options?.length}
          <div class="acts">
            {#each flow.prompt.options as opt, idx}
              <button type="button" class="kb" class:primary={idx === 0} onclick={() => orb.send({ do: "login.answer", text: opt.id })}>{opt.label}</button>
            {/each}
          </div>
        {:else}
          {@const isSec = !!flow.secret || flow.prompt?.kind === "secret"}
          {@const canEmpty = allowsEmptyLoginAnswer(flow)}
          <div class="acts">
            <input class="field grow" type={isSec && !secretVisible ? "password" : "text"} bind:value={secretText} placeholder={flow.prompt?.placeholder || (isSec ? "paste it here" : "")} autocomplete="off"
              onkeydown={e => { if (e.key === "Enter") sendLoginAnswer(flow); }} />
            <button type="button" class="kb" onclick={pasteIntoLoginInput}>paste</button>
            {#if isSec}<button type="button" class="kb" onclick={() => (secretVisible = !secretVisible)}>{secretVisible ? "hide" : "show"}</button>{/if}
            <button type="button" class="kb primary" disabled={!secretText.trim() && !canEmpty} onclick={() => sendLoginAnswer(flow)}>{canEmpty ? "continue" : "save"}</button>
          </div>
        {/if}
      {:else if flow.state === "done"}
        <span class="l">Signed in</span>
        <small class="ex">{opts.doneText}</small>
        <div class="acts"><button type="button" class="kb primary" onclick={opts.onDone}>done</button></div>
      {:else if opts.showFailed && flow.state === "failed"}
        <small class="ex rd">{flow.detail || "sign-in failed"}</small>
        {#if opts.onRetry}<div class="acts"><button type="button" class="kb primary" onclick={opts.onRetry}>try again</button></div>{/if}
      {/if}
      {#if flow.state !== "done"}
        <div class="acts"><button type="button" class="kb" onclick={cancelLoginFlow}>cancel</button></div>
      {/if}
    </div>
  </div>
{/snippet}

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<div class="scrim" class:phone class:pulled={atNav && (backing || leaving)} role="presentation" out:fadeT|global={{ duration: 120 }} onclick={e => { if (e.target === e.currentTarget) close(); }}>
  <div class="win" class:phone role="dialog" aria-modal="true" aria-label="Settings"
    class:moving={atNav && (backing || leaving)} class:leaving
    style:transform={atNav && backDx ? `translate3d(${backDx}px, 0, 0)` : undefined}
    ontouchstart={edgeStart} ontouchmove={edgeMove} ontouchend={edgeEnd} ontouchcancel={edgeEnd}>
    {#if !phone || atNav || navUnder}
      <nav class="nav" bind:this={navEl} aria-label="Settings sections">
        <div class="title-card nh">
          {#if phone}
            <button type="button" class="back" onclick={close} aria-label="Close settings">
              <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path d="M10 3 5 8l5 5" /></svg>
            </button>
          {/if}
          <span class="kanji">設定</span><h1>Settings</h1>
        </div>
        {#each SECTIONS as s, i (s.id)}
          {@const c = counts[s.id]}
          <button type="button" class="ni" class:on={!phone && page === s.id} aria-current={!phone && page === s.id ? "page" : undefined}
            onclick={() => go(s.id)} onkeydown={e => navKey(e, i)}>
            <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.25" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">{@html ICONS[s.id]}</svg>
            <span class="nn">{s.name}</span>
            {#if c?.text}<span class="c" class:rd={c.red}>{c.text}</span>{/if}
            {#if phone}<span class="chev" aria-hidden="true">›</span>{/if}
          </button>
        {/each}
        {#if footer}
          <button type="button" class="nf" onclick={() => go("mitosis")}>{footer}</button>
        {/if}
      </nav>
    {/if}

    {#if !atNav}
      <section class="page scroll" class:over={navUnder} class:push-in={pushing} class:leaving bind:this={pageEl} aria-label={section.name}
        style:transform={backDx ? `translate3d(${backDx}px, 0, 0)` : undefined}>
        {#if phone}
          <button type="button" class="back push" onclick={() => orb.openSettings("")} aria-label="Settings">
            <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path d="M10 3 5 8l5 5" /></svg>
            <span>Settings</span>
          </button>
        {:else}
          <button type="button" class="close key" onclick={close} title="Close (esc)">esc</button>
        {/if}
        <div class="title-card pt">
          <span class="kanji" style:margin-right="{-0.17 * section.kanji.length}em">{section.kanji}</span><h1>{section.name}</h1>
        </div>

        {#if page === "general"}
          {@const def = generalDefault?.def}
          <div class="gl">appearance</div>
          <div class="grp">
            <div class="row"><span class="l">Theme</span>{@render seg(["auto", "light", "dark"], orb.theme, m => orb.applyTheme(m), "Theme")}</div>
            <div class="row"><span class="l">Sidebar</span>{@render seg(["left", "right"], orb.sidebarSide, s => orb.setSidebarSide(s), "Sidebar")}</div>
          </div>
          <div class="gl">new conversations</div>
          <div class="grp">
            <div class="row">
              <span class="l">Model</span>
              {#if generalDefault?.machine}
                {@render drop(def?.default ? modelName(def.default, def.models) : "pick one", e => orb.openModelDeck(null, { anchor: e.currentTarget, peer: generalDefault.machine.id }))}
              {:else}
                <small class="v">no device yet</small>
              {/if}
            </div>
            {#if def?.default && (def.levels || []).length > 1}
              <div class="row"><span class="l">Reasoning</span>{@render seg(def.levels, def.thinking, l => orb.setDefaultModel(generalDefault.machine.id, def.default, l), "Reasoning")}</div>
            {/if}
            <div class="row">
              <span class="l">Device<small>Where a new conversation runs when you don't pick one.</small></span>
              {@render drop(where(generalDefault?.machine) || "pick one", pickDevice, hueOf(generalDefault?.machine))}
            </div>
          </div>

        {:else if page === "providers"}
          {#if vendorId && activeMachine && !activeMachine.self}
            <button type="button" class="crumb" onclick={() => {
              if (loginFlow && !["done", "failed"].includes(loginFlow.state)) orb.send({ do: "login.cancel" });
              orb.openSettings("providers", peerId);
            }}>‹ providers</button>
            <div class="gl">{activeVendor.name} on {activeMachine.name}</div>
            <div class="grp">
              <div class="row">
                <span class="l">{activeVendor.name}<small>{activeVendor.ready ? `ready through ${activeVendor.holds} · ${plural(activeVendor.models, "model")}` : "not signed in"}</small></span>
                {#if activeVendor.ready && (activeVendor.status === "oauth" || activeVendor.source === "stored")}
                  <button type="button" class="kb rd" onclick={() => orb.ask("logout", { machine: peerId, provider: vendorId }).then(() => loadProviders(peerId, ""), err => orb.showError(err.message))}>
                    {activeVendor.status === "oauth" ? "sign out" : "remove key"}
                  </button>
                {/if}
              </div>
              {#if activeVendor.ready && !(activeVendor.status === "oauth" || activeVendor.source === "stored")}
                <div class="row"><small class="ex">Configured outside the app ({activeVendor.source}); change it there.</small></div>
              {/if}
            </div>
            {#if loginFlow && loginFlow.state !== "failed"}
              <div class="gl">sign in</div>
              {@render loginFlowCard(loginFlow, {
                doneText: `${activeMachine.name} holds the new credential; its conversations can use the models now.`,
                onDone: () => { orb.send({ do: "login.cancel" }); orb.openSettings("providers", peerId); },
              })}
            {:else}
              {#if loginFlow?.state === "failed"}<p class="note rd">{loginFlow.detail || "sign-in failed"}</p>{/if}
              <div class="gl">ways to connect</div>
              <div class="grp">
                {#each activeVendor.methods || [] as meth}
                  <div class="row">
                    <span class="l">{meth.label}<small>{[meth.account ? "account" : "api key", meth.about].filter(Boolean).join(" · ")}</small></span>
                    <button type="button" class="kb" class:primary={!activeVendor.ready} onclick={() => startProviderLogin(peerId, vendorId, meth.auth)}>
                      {meth.account ? (activeVendor.ready ? "sign in again" : "sign in") : (activeVendor.ready ? "replace key" : "add key")}
                    </button>
                  </div>
                {/each}
              </div>
            {/if}
          {:else}
            {@render machineRow(deviceList, "")}
            {#if peerDefault?.default}
              <div class="gl">default</div>
              <div class="grp">
                <div class="row">
                  <span class="l">Model<small>For new conversations on {where(activeMachine)}.</small></span>
                  {@render drop(`${modelName(peerDefault.default, peerDefault.models)}${peerDefault.thinking ? ` · ${peerDefault.thinking}` : ""}`, e => orb.openModelDeck(null, { anchor: e.currentTarget, peer: peerId }))}
                </div>
              </div>
            {/if}
            <label class="find"><span aria-hidden="true">›</span><input bind:value={providerQuery} placeholder="filter providers" aria-label="Filter providers" autocomplete="off" spellcheck="false" /></label>

            {#if !activeMachine || activeMachine.self}
              {#if filteredAccounts.length > 0 || loadingAccounts}
                <div class="gl">accounts</div>
                <div class="grp">
                  {#each filteredAccounts as a (a.provider + "/" + a.id)}
                    {@const cnt = selfModelCounts.get(a.provider)}
                    <div class="row">
                      <span class="l">{@render nm(a.name)}<small>{[providerLabel(a), a.auth === "oauth" ? "account" : "api key", cnt ? plural(cnt, "model") : "", pauseWords(a)].filter(Boolean).join(" · ")}</small></span>
                      {#if a.active}<small class="v">in use</small>{:else}<button type="button" class="kb" onclick={() => orb.switchAccount(orb.state.self, a.provider, a.id)}>use</button>{/if}
                      {#if a.auth === "api_key"}<button type="button" class="kb" onclick={() => removeTabAccount(a.provider, a.id)}>remove</button>{/if}
                    </div>
                  {:else}
                    <div class="row"><small class="ex">reading accounts…</small></div>
                  {/each}
                </div>
              {/if}
              <div class="gl">api keys<span class="aside">kept in this browser, or synced through Mitosis</span></div>
              <div class="grp">
                {#each filteredProviders as p (p.id)}
                  {@const editing = localKeyVendor === p.id}
                  <div class="row">
                    <span class="l">{p.name}<small>{p.ready ? `ready · ${plural(p.models, "model")}` : plural(p.models, "model")}</small></span>
                    <button type="button" class="kb" class:primary={editing} onclick={() => { localKeyVendor = editing ? "" : p.id; localKeyValue = ""; localKeyError = ""; }}>
                      {editing ? "cancel" : p.ready ? "replace key" : "add key"}
                    </button>
                  </div>
                  {#if editing}
                    <div class="row">
                      <input class="field grow" type="password" bind:value={localKeyValue} placeholder="paste the {p.name} API key" aria-label="{p.name} API key" autocomplete="off" spellcheck="false" disabled={localKeySaving}
                        onkeydown={e => { if (e.key === "Enter") saveTabKey(p.id); }} />
                      <button type="button" class="kb primary" disabled={localKeySaving || !localKeyValue.trim()} onclick={() => saveTabKey(p.id)}>{localKeySaving ? "saving" : "save"}</button>
                    </div>
                    {#if localKeyError}<div class="row"><small class="ex rd">{localKeyError}</small></div>{/if}
                  {/if}
                {:else}
                  <div class="row"><small class="ex">{loadingProviders ? "reading providers…" : "no provider matches"}</small></div>
                {/each}
              </div>
            {:else}
              {#if filteredAccounts.length > 0 || loadingAccounts}
                <div class="gl">accounts</div>
                <div class="grp">
                  {#each filteredAccounts as a (a.provider + "/" + a.id)}
                    <div class="row">
                      <span class="l">{@render nm(a.name)}<small title={a.refusal || undefined}>{[providerLabel(a), a.plan, pauseWords(a)].filter(Boolean).join(" · ")}{#if a.windows?.length}<br />{windowsText(a)}{/if}</small></span>
                      {#if a.paused === "refused" && a.id !== "ambient"}<button type="button" class="kb" onclick={() => orb.openSettings("providers", peerId, a.provider)}>reconnect</button>{:else if a.active}<small class="v">in use</small>{:else}<button type="button" class="kb" onclick={() => orb.switchAccount(peerId, a.provider, a.id)}>use</button>{/if}
                    </div>
                  {:else}
                    <div class="row"><small class="ex">reading accounts and quotas…</small></div>
                  {/each}
                </div>
              {/if}
              {#each [
                ["ready", filteredProviders.filter(p => p.ready)],
                ["your subscription", filteredProviders.filter(p => !p.ready && providerHasAccount(p))],
                ["api key", filteredProviders.filter(p => !p.ready && !providerHasAccount(p))],
              ] as [title, list]}
                {#if list.length > 0}
                  <div class="gl">{title}</div>
                  <div class="grp">
                    {#each list as p (p.id)}
                      <div class="row">
                        <span class="l">{p.name}<small>{p.ready ? p.holds : (p.methods || []).map(x => (x.account ? "account" : "api key")).join(" · ")}</small></span>
                        <button type="button" class="kb" onclick={() => orb.openSettings("providers", peerId, p.id)}>
                          {p.ready ? `${plural(p.models, "model")} ›` : providerHasAccount(p) ? "sign in ›" : "add key ›"}
                        </button>
                      </div>
                    {/each}
                  </div>
                {/if}
              {/each}
              {#if loadingProviders && !filteredProviders.length}<p class="note">reading providers…</p>{/if}
            {/if}
          {/if}

        {:else if page === "plugins"}
          {@render machineRow(deviceList, "")}
          {#if loadingPlugins && !pluginsPeer}
            <p class="note">reading plugins…</p>
          {:else if !activeMachine || activeMachine.self}
            <div class="gl">plugins<span class="aside">what this tab's Orb runs, from its next conversation</span></div>
            <div class="grp">
              {#each Object.keys(tabPlugins).sort() as name (name)}
                <div class="row">
                  <span class="l">{name}{#if PLUGIN_ABOUT[name]}<small>{PLUGIN_ABOUT[name]}</small>{/if}</span>
                  {@render sw(!!tabPlugins[name], () => toggleTabPlugin(name, !tabPlugins[name]), name)}
                </div>
              {/each}
            </div>
          {:else}
            <div class="gl">plugins<span class="aside">{remotePlugins.filter(x => x.on).length} of {remotePlugins.length} on</span></div>
            <div class="grp">
              {#each remotePlugins as pl (pl.name)}
                <div class="row">
                  <span class="l">{pl.name}{#if pl.about}<small>{pl.about}</small>{/if}</span>
                  {@render sw(!!pl.on, () => changeRemotePlugin({ name: pl.name, on: !pl.on }), pl.name)}
                </div>
                {#if pl.on}
                  {#each pl.choices || [] as c}
                    <div class="row sub">
                      <span class="l">{c.key}</span>
                      {@render seg(c.values, c.value, v => v !== c.value && changeRemotePlugin({ name: pl.name, key: c.key, value: v }), c.key)}
                    </div>
                  {/each}
                {/if}
              {/each}
            </div>
            <p class="note">An Orb reads its plugins when it starts: those open here reopen with a change at their next message.</p>
          {/if}

        {:else if page === "mcp"}
          {#if !activeMachine || activeMachine.self}
            <p class="note">Browser tabs don't run MCP servers. Pick a connected device to manage its servers.</p>
            {#if deviceList.filter(d => !d.self).length > 0}
              <div class="grp">
                {#each deviceList.filter(d => !d.self) as d (d.id)}
                  <div class="row">
                    <i class="dia" style:--u={hueOf(d)}></i>
                    <span class="l">{d.name}</span>
                    <button type="button" class="kb" onclick={() => orb.openSettings("mcp", d.id)}>manage ›</button>
                  </div>
                {/each}
              </div>
            {:else}
              <p class="note">No device is connected yet.</p>
            {/if}
          {:else}
            {@render machineRow(deviceList.filter(d => !d.self), "")}
            {#if mcpLoginFlow}
              <div class="gl">sign in to {mcpLoginFlow.provider.slice(4)}</div>
              {@render loginFlowCard(mcpLoginFlow, {
                doneText: `${mcpLoginFlow.provider.slice(4)} is ready on ${activeMachine.name}.`,
                onDone: cancelLoginFlow,
                onRetry: () => startProviderLogin(peerId, mcpLoginFlow.provider, "oauth"),
                showFailed: true,
              })}
            {/if}
            <div class="gl">servers<span class="aside">{loadingMcp && mcpPeer !== peerId ? "reading…" : `${mcpServers.filter(s => s.enabled).length} of ${mcpServers.length} on`}</span></div>
            <div class="grp">
              {#each mcpPeer === peerId ? mcpServers : [] as s (s.name)}
                {@const target = s.url ? s.url.replace(/^https?:\/\//, "") : [s.command, ...(s.args || [])].filter(Boolean).join(" ")}
                {@const needsSignIn = s.enabled && s.oauth && !s.signed_in}
                <div class="row" role="group" aria-label={s.name} oncontextmenu={e => openMcpMenu(s, e)}>
                  <span class="l">{s.name}<small class="mono" title={target}>{target ? `${target} · ` : ""}<span class:rd={needsSignIn}>{mcpStatusText(s)}</span></small></span>
                  {#if needsSignIn}<button type="button" class="kb rd" onclick={() => orb.startLogin(peerId, `mcp:${s.name}`, "oauth")}>sign in</button>{/if}
                  {@render sw(!!s.enabled, () => toggleMcp(s), s.enabled ? `Turn ${s.name} off` : `Turn ${s.name} on`)}
                  <button type="button" class="kb" aria-label="More for {s.name}" onclick={e => openMcpMenu(s, e)}>···</button>
                </div>
              {:else}
                <div class="row"><small class="ex">{loadingMcp ? "reading MCP servers…" : `No MCP server on ${activeMachine.name} yet.`}</small></div>
              {/each}
            </div>
            <div class="gl">add a server</div>
            <div class="grp">
              {#if !mcpFormOpen}
                <div class="row">
                  <span class="l">New MCP server<small>A remote URL or a local command.</small></span>
                  <button type="button" class="kb primary" onclick={() => { mcpFormOpen = true; mcpError = ""; }}>add</button>
                </div>
              {:else}
                <form class="form" onsubmit={addMcp}>
                  <div class="row"><span class="l">Kind</span>{@render seg(["remote URL", "local command"], mcpMode === "url" ? "remote URL" : "local command", v => { mcpMode = v === "remote URL" ? "url" : "stdio"; mcpError = ""; }, "Kind")}</div>
                  <div class="row"><span class="l">Name</span><input class="field" type="text" bind:value={mcpName} placeholder={mcpMode === "url" ? "notion" : "filesystem"} autocomplete="off" spellcheck="false" /></div>
                  {#if mcpMode === "url"}
                    <div class="row"><span class="l">URL</span><input class="field" type="url" bind:value={mcpUrl} placeholder="https://mcp.notion.com/mcp" autocomplete="off" spellcheck="false" /></div>
                    <div class="row"><span class="l">Token<small>Optional; leave it empty for OAuth.</small></span><input class="field" type="password" bind:value={mcpToken} placeholder="bearer token or API key" autocomplete="off" /></div>
                  {:else}
                    <div class="row"><span class="l">Command</span><input class="field" type="text" bind:value={mcpCommand} placeholder="npx -y @modelcontextprotocol/server-filesystem /tmp" autocomplete="off" spellcheck="false" /></div>
                  {/if}
                  {#if mcpError}<div class="row"><small class="ex rd" role="alert">{mcpError}</small></div>{/if}
                  <div class="row end">
                    <button type="button" class="kb" onclick={() => { mcpFormOpen = false; mcpError = ""; }}>cancel</button>
                    <button type="submit" class="kb primary" disabled={mcpSaving}>{mcpSaving ? "adding" : "add"}</button>
                  </div>
                </form>
              {/if}
            </div>
            <p class="note">Public https:// servers and their OAuth sign-ins sync across your Mitosis devices.</p>
          {/if}

        {:else if page === "mitosis"}
          <div class="gl">devices<span class="aside">{(orb.home.machines || []).filter(m => !m.self && m.connected).length} connected</span></div>
          <div class="grp">
            {#each orb.home.machines || [] as m (m.id)}
              {@const up = m.self ? orb.state.up : m.connected}
              {@const canUpdate = !m.self && m.connected && (m.outdated || (orb.latestRelease && m.version && newerVersion(orb.latestRelease, m.version)))}
              <div class="row">
                <i class="dia" style:--u={m.connected || m.self ? hueOf(m) : "var(--track)"}></i>
                <button type="button" class="l lb" disabled={m.self || !(m.running?.length || (m.launch && m.connected))} onclick={() => {
                  if (m.running?.length) orb.openEntry(`i:${m.running[0].instance}`);
                  else if (m.launch && m.connected) orb.explorerPeer = m.id;
                }}>
                  {m.self ? m.name || "this tab" : m.name}
                  <small>{updatingPeer[m.id] || [m.self ? "this tab" : up ? "connected" : "offline", m.version && `orb ${m.version}`, m.self ? "" : m.launch ? "starts conversations" : m.outdated ? "update needed" : "follows only"].filter(Boolean).join(" · ")}</small>
                </button>
                {#if canUpdate && !updatingPeer[m.id]}<button type="button" class="kb primary" onclick={() => updateRemoteDevice(m)}>update</button>{/if}
                <button type="button" class="kb" onclick={() => orb.openDeviceMenu(m)} aria-label="{m.name} options" title="Colour, providers, plugins, rename, forget">···</button>
              </div>
            {/each}
          </div>
          {#if syncGroup?.group_id}
            {@const members = syncGroup.members || []}
            {@const owners = new Set(syncGroup.owners || [])}
            {@const names = syncGroup.names || {}}
            <div class="gl">sync<span class="aside">{syncGroup.in_sync ? "in sync" : "syncing"} · {plural(members.length, "member")}</span></div>
            <div class="grp">
              <!-- Devices are listed above: here only the members that are not, like other tabs. -->
              {#each members.filter(id => !orb.getMachine(id)) as id (id)}
                {@const display = id === orb.me ? (names[id] || tabName()) : (names[id] || shortPeer(id))}
                {@const tags = [id === orb.me && "this tab", owners.has(id) && "owner"].filter(Boolean)}
                <div class="row"><span class="l">{display}<small>{tags.join(" · ") || "sync member"}</small></span></div>
              {/each}
              <div class="row">
                <span class="l">Sync now<small>Reconcile with the other devices at once.</small></span>
                <button type="button" class="kb" onclick={syncNow}>sync</button>
              </div>
            </div>
          {:else}
            <p class="note">This tab is not in a sync group yet: pair a device to start one.</p>
          {/if}
          <div class="gl">pairing</div>
          <div class="grp">
            <div class="row">
              <span class="l">Invite a device<small>A link and a QR code the other device opens or scans, or SSH.</small></span>
              <button type="button" class="kb primary" onclick={() => (orb.spreadModalOpen = true)}>invite</button>
            </div>
            <div class="row">
              <span class="l">Paste a code<small>The code orb mitosis --browser prints on a laptop or server.</small></span>
              <button type="button" class="kb" onclick={() => (orb.spreadModalOpen = "join")}>paste</button>
            </div>
          </div>
          <div class="gl">shared files</div>
          <div class="grp">
            <div class="row">
              <span class="l">Shared files<small>The Mitosis pack every device in the group reads and writes.</small></span>
              <button type="button" class="kb" onclick={() => { close(); orb.launcherMode = "shared"; }}>browse</button>
            </div>
          </div>
          <div class="gl">this tab</div>
          <div class="grp">
            <div class="row">
              <span class="l">{shortPeer(orb.me)}<small class="mono">{orb.me}</small></span>
              <button type="button" class="kb" onclick={() => navigator.clipboard?.writeText(orb.me).then(() => orb.showToast("peer id copied"))}>copy</button>
            </div>
            <div class="row">
              <span class="l">Mitosis map<small>Devices and their conversations, drawn as they connect.</small></span>
              <button type="button" class="kb" onclick={() => orb.toggleMitosisMap()}>open</button>
            </div>
            <div class="row">
              <span class="l">Forget this tab<small>Leaves the sync group and wipes local storage here.</small></span>
              <button type="button" class="kb rd" onclick={() => orb.forgetTab()}>forget</button>
            </div>
          </div>

        {:else if page === "shortcuts"}
          {#each SHORTCUT_GROUPS as g}
            <div class="gl">{g.title.toLowerCase()}</div>
            <div class="grp">
              {#each g.items as [k, desc]}
                <div class="row short"><span class="l">{desc}</span><kbd>{k}</kbd></div>
              {/each}
            </div>
          {/each}
        {/if}

        {#if orb.error}
          <p class="note rd" role="alert">{orb.error}</p>
        {/if}
      </section>
    {/if}
  </div>
</div>

<style>
  .scrim {
    position: fixed;
    inset: 0;
    z-index: 16;
    display: grid;
    place-items: center;
    padding: 24px;
    /* The veil: what is behind blurs and steps back, so the window is the clearest thing on screen. */
    background: var(--veil);
    -webkit-backdrop-filter: blur(10px) saturate(0.85);
    backdrop-filter: blur(10px) saturate(0.85);
    animation: backdrop-in 160ms var(--ease-out);
  }
  .win {
    display: grid;
    grid-template-columns: 220px minmax(0, 1fr);
    width: min(880px, 100%);
    height: min(620px, calc(100dvh - 48px));
    border-radius: var(--r-win);
    background: var(--win);
    box-shadow: var(--shadow-win);
    color: var(--fg);
    overflow: hidden;
    animation: menu-in 160ms var(--ease-out);
  }

  /* Nav */
  .nav {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-height: 0;
    padding: 14px 10px;
    background: var(--nav-fill);
    overflow-y: auto;
  }
  .nh { padding: 2px 8px 12px; gap: 10px; align-items: baseline; }
  .nh .kanji { font-size: 22px; margin-right: -0.36em; }
  .nh h1 { font-size: var(--nav); font-weight: 500; }
  .ni {
    display: flex;
    align-items: center;
    gap: 10px;
    height: 34px;
    padding: 0 8px;
    border: 0;
    border-radius: var(--r-row);
    background: transparent;
    color: var(--mute);
    font-size: var(--ui);
    text-align: left;
    cursor: pointer;
  }
  .ni svg { flex: none; }
  .ni:hover { color: var(--fg); }
  .ni.on { background: var(--nav-on); color: var(--fg); }
  /* Selection follows focus here, so focus shows as the row's fill rather than an outline. */
  .ni:focus-visible { outline: none; background: var(--nav-on); color: var(--fg); }
  .nn { flex: 1; min-width: 0; }
  .c { font: 12px var(--font-mono); color: var(--faint); }
  .c.rd, .rd { color: var(--rupture-ink); }
  .chev { color: var(--faint); }
  .nf {
    margin-top: auto;
    padding: 8px;
    border: 0;
    background: none;
    color: var(--faint);
    font: 12px var(--font-mono);
    text-align: left;
    cursor: pointer;
  }
  .nf:hover { color: var(--fg); }

  /* Page */
  .page {
    position: relative;
    min-height: 0;
    padding: 26px 34px 34px;
    overflow-y: auto;
  }
  .close { position: absolute; top: 18px; right: 18px; cursor: pointer; border: 0; }
  .pt { margin-bottom: 18px; gap: 14px; }
  .pt h1 { font-size: 17px; font-weight: 500; }
  .gl {
    display: flex;
    align-items: baseline;
    gap: 10px;
    margin: 16px 0 6px 2px;
    font-size: var(--secondary);
    color: var(--faint);
  }
  .gl .aside { margin-left: auto; font-size: var(--caption); }
  .grp {
    display: flex;
    flex-direction: column;
    gap: 2px;
    border-radius: var(--r-box);
    overflow: hidden;
  }
  /* A control that leaves its label under 120 wide wraps under it rather than squeezing it. */
  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px 12px;
    min-height: 48px;
    padding: 8px 14px;
    background: var(--group);
  }
  .row.col { flex-direction: column; align-items: stretch; gap: 8px; padding: 12px 14px; }
  .row.sub { min-height: 40px; padding-left: 28px; }
  .row.short { min-height: 40px; }
  .row.end { justify-content: flex-end; }
  .l {
    flex: 1 1 120px;
    min-width: 0;
    color: var(--fg);
    font-size: 14px;
    line-height: 1.4;
    overflow-wrap: anywhere;
  }
  .l small, .ex {
    display: block;
    margin-top: 1px;
    font-size: var(--secondary);
    line-height: 1.35;
    color: var(--meta);
  }
  .mono { font-family: var(--font-mono); font-size: var(--caption); }
  .lb {
    padding: 0;
    border: 0;
    background: none;
    text-align: left;
    font: inherit;
    cursor: pointer;
  }
  .lb:disabled { opacity: 1; cursor: default; }
  .v { font: var(--secondary) var(--font-mono); color: var(--faint); white-space: nowrap; }
  .note { margin: 12px 2px 0; font-size: var(--secondary); color: var(--meta); }
  .crumb {
    margin: -6px 0 4px;
    padding: 0;
    border: 0;
    background: none;
    color: var(--meta);
    font-size: var(--secondary);
    cursor: pointer;
  }
  .crumb:hover { color: var(--fg); }

  /* Controls: segmented keys, dropdown keys, square switches, keys. No outlines, no hairlines. */
  .seg { display: inline-flex; flex-shrink: 0; gap: 2px; padding: 2px; border-radius: var(--r-row); background: var(--ctl); }
  .seg button {
    padding: 3px 10px;
    border: 0;
    border-radius: var(--r-seg);
    background: transparent;
    color: var(--meta);
    font: 12.5px var(--font-mono);
    cursor: pointer;
  }
  .seg button:hover { color: var(--fg); }
  .seg button.on { background: var(--fg); color: var(--group); }
  .sel {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    max-width: 100%;
    height: 28px;
    padding: 0 9px;
    border: 0;
    border-radius: var(--r-row);
    background: var(--ctl);
    color: var(--mute);
    font: 12.5px var(--font-mono);
    cursor: pointer;
    flex-shrink: 0;
  }
  .sel span { min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .sel:hover { color: var(--fg); }
  .sel svg { flex: none; opacity: 0.8; }
  .dia { width: 7px; height: 7px; flex: none; transform: rotate(45deg); background: var(--u, var(--fg)); }
  .sw {
    position: relative;
    width: 34px;
    height: 18px;
    flex-shrink: 0;
    padding: 0;
    border: 0;
    border-radius: var(--round);
    background: var(--ctl);
    cursor: pointer;
  }
  .sw i {
    position: absolute;
    top: 3px;
    left: 3px;
    width: 12px;
    height: 12px;
    border-radius: var(--round);
    background: var(--meta);
    transition: left 120ms var(--ease-out);
  }
  .sw.on { background: var(--fg); }
  .sw.on i { left: 19px; background: var(--group); }
  .kb {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex-shrink: 0;
    min-width: 28px;
    height: 28px;
    padding: 0 10px;
    border: 0;
    border-radius: var(--r-row);
    background: var(--ctl);
    color: var(--mute);
    font: 12.5px var(--font-mono);
    text-decoration: none;
    white-space: nowrap;
    cursor: pointer;
  }
  .kb:hover:enabled, a.kb:hover { color: var(--fg); }
  .kb.primary { background: var(--fg); color: var(--group); }
  .kb.rd { color: var(--rupture-ink); }
  .field {
    width: min(320px, 55%);
    height: 30px;
    padding: 0 10px;
    border: 0;
    border-radius: var(--r-row);
    outline: none;
    background: var(--ctl);
    color: var(--fg);
    font: 12.5px var(--font-mono);
  }
  .field.grow { flex: 1; width: auto; min-width: 0; }
  .field:focus-visible { outline: 1.25px solid var(--faint); }
  .find {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 30px;
    margin: 14px 2px -6px;
    color: var(--faint);
    font: 12.5px var(--font-mono);
  }
  .find input { flex: 1; min-width: 0; padding: 0; border: 0; outline: none; background: transparent; color: var(--fg); font: inherit; }
  .find input::placeholder { color: var(--faint); }
  .acts { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
  .url { font: var(--caption) var(--font-mono); color: var(--meta); overflow-wrap: anywhere; }
  .code-big {
    align-self: flex-start;
    padding: 6px 14px;
    border: 0;
    border-radius: var(--r-row);
    background: var(--ctl);
    color: var(--fg);
    font: 600 22px var(--font-mono);
    letter-spacing: 0.08em;
    cursor: pointer;
  }
  .form { display: contents; }
  kbd { flex-shrink: 0; }

  /* Phones: the nav is the first screen; a section pushes as its own page. */
  .scrim.phone { padding: 0; background: var(--panel); -webkit-backdrop-filter: none; backdrop-filter: none; animation: none; }
  .scrim.phone.pulled { background: transparent; }
  .win.phone { position: relative; }
  .phone .page.over { position: absolute; inset: 0; background: var(--win); }
  .phone .page.push-in { animation: push-in 280ms var(--ease-drawer); }
  .phone .page.leaving, .win.phone.leaving { transition: transform 180ms var(--ease-drawer); }
  @keyframes push-in { from { transform: translate3d(100%, 0, 0); } to { transform: none; } }
  .win.phone {
    display: flex;
    flex-direction: column;
    width: 100%;
    height: 100dvh;
    border-radius: 0;
    box-shadow: none;
    padding-top: var(--sat);
    animation: none;
  }
  .phone .nav { flex: 1; padding: 8px 12px calc(12px + var(--sab)); }
  .phone .nh { align-items: center; padding: 6px 2px 14px; }
  .phone .ni { height: 48px; font-size: var(--nav); }
  .phone .page { flex: 1; padding: 8px 16px calc(28px + var(--sab)); }
  /* Pushed pages and the nav keep a reading width on wide phones and tablets. */
  .phone .nav, .phone .page { padding-inline: max(16px, calc((100% - 680px) / 2)); }
  .back {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    height: 36px;
    padding: 0 6px 0 0;
    border: 0;
    background: none;
    color: var(--meta);
    font-size: var(--ui);
    cursor: pointer;
  }
  .back.push { margin-bottom: 6px; }
  .phone .row { padding: 8px 12px; }
  .phone .field { width: 50%; }
  @media (max-width: 799px) {
    .seg button { padding: 4px 8px; }
  }
</style>
