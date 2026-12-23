<script>
  import { untrack } from "svelte";
  import { orb } from "../lib/store.svelte.js";
  import { fadeT } from "../lib/motion.js";
  import { invitationCode } from "../lib/utils.js";
  import { qrToSvg } from "../lib/qrSvg.js";

  let mode = $state("spread"); // spread | join
  let inviteMode = $state("browser"); // browser | app
  let info = $state(null);
  let code = $state("");
  let browserCode = $state("");
  let browserUrl = $state("");
  let browserRemote = $state(true);
  let loading = $state(false);
  let loadError = $state("");

  let sshTarget = $state("");
  let sshBusy = $state(false);
  let sshStatus = $state("");
  let sshError = $state("");

  let joinCode = $state("");
  let joinBusy = $state(false);
  let joinError = $state("");

  let copiedKey = $state("");
  let copiedTimer = null;

  let sshHosts = $derived(Array.isArray(info?.ssh_hosts) ? info.ssh_hosts : []);
  let clients = $derived(
    (Array.isArray(info?.clients) ? info.clients : []).map(c =>
      typeof c === "string" ? { id: c, name: c } : { id: c.id || c.name, name: c.name || c.id },
    ),
  );

  let hasRemotePeer = $derived((orb.home.machines || []).some(m => !m.self && m.connected));

  $effect(() => {
    if (!orb.spreadModalOpen) return;
    untrack(() => {
      // "join": opened to paste a code (Settings → Mitosis).
      mode = hasRemotePeer && orb.spreadModalOpen !== "join" ? "spread" : "join";
      sshTarget = "";
      sshBusy = false;
      sshStatus = "";
      sshError = "";
      joinCode = "";
      joinBusy = false;
      joinError = "";
      loadError = "";
      copiedKey = "";
      if (hasRemotePeer) loadSpreadData();
    });
  });

  let activeCode = $derived(inviteMode === "browser" ? (browserCode || code) : code);
  let activeUrl = $derived(
    inviteMode === "browser"
      ? (browserUrl || (activeCode ? `https://orb.ordalie.com/#join=${activeCode}` : ""))
      : code,
  );
  let qrSvg = $derived(activeUrl ? qrToSvg(activeUrl, { size: 168, margin: 3 }) : "");

  async function mintInvite(forBrowser) {
    loading = true;
    loadError = "";
    try {
      const res = await orb.ask("invite", forBrowser ? { browser: true } : {});
      const inv = orb.state?.invitation || {};
      code = invitationCode(inv) || res?.code || code;
      if (forBrowser) {
        browserCode = inv.browser_code || res?.browser_code || browserCode;
        browserUrl = inv.browser_url || res?.browser_url || browserUrl;
        if (typeof inv.browser_remote === "boolean") browserRemote = inv.browser_remote;
        else if (typeof res?.browser_remote === "boolean") browserRemote = res.browser_remote;
      }
    } catch (err) {
      loadError = err?.message || String(err);
    } finally {
      loading = false;
    }
  }

  function switchInviteMode(next) {
    if (inviteMode === next) return;
    inviteMode = next;
    if (next === "browser" && !browserCode && !browserUrl) {
      mintInvite(true);
    } else if (next === "app" && !code) {
      mintInvite(false);
    }
  }

  async function loadSpreadData() {
    loading = true;
    loadError = "";
    try {
      const inv = orb.state?.invitation || {};
      const existing = invitationCode(inv);
      code = existing;
      browserCode = inv.browser_code || "";
      browserUrl = inv.browser_url || "";

      const needInvite = inviteMode === "browser" ? !browserCode && !browserUrl : !existing;
      const [infoRes, inviteRes] = await Promise.all([
        orb.ask("spread.info", {}).catch(() => null),
        needInvite
          ? orb.ask("invite", inviteMode === "browser" ? { browser: true } : {}).catch(err => ({ __err: err }))
          : null,
      ]);

      if (infoRes && typeof infoRes === "object") {
        info = infoRes;
      }
      const nextInv = orb.state?.invitation || {};
      code = invitationCode(nextInv) || inviteRes?.code || code;
      browserCode = nextInv.browser_code || inviteRes?.browser_code || browserCode;
      browserUrl = nextInv.browser_url || inviteRes?.browser_url || browserUrl;
      if (typeof nextInv.browser_remote === "boolean") browserRemote = nextInv.browser_remote;
      else if (typeof inviteRes?.browser_remote === "boolean") browserRemote = inviteRes.browser_remote;
      if (!code && !browserCode && inviteRes?.__err) {
        loadError = inviteRes.__err.message || String(inviteRes.__err);
        // Browser tabs cannot host inbound server sockets to mint invitations;
        // switch directly to Join so pairing additional machines works cleanly.
        if (mode === "spread") {
          mode = "join";
        }
      }
    } catch (err) {
      loadError = err?.message || String(err);
    } finally {
      loading = false;
    }
  }

  function close() {
    orb.spreadModalOpen = false;
    orb.bumpFocus();
  }

  function installJoinCmd() {
    return `command -v orb >/dev/null || curl -fsSL https://raw.githubusercontent.com/OrdalieTech/orb/main/scripts/install.sh | sh; orb mitosis join ${code}`;
  }

  function browserLink() {
    if (browserUrl) return browserUrl;
    const c = browserCode || code;
    return c ? `https://orb.ordalie.com/#join=${c}` : "";
  }

  function clientPrompt(clientName) {
    return `Install Orb (if not already installed) and join my Mitosis mesh using ${clientName}:\n\n${installJoinCmd()}`;
  }

  async function copyText(key, text, label) {
    if (!text) return;
    try {
      await navigator.clipboard.writeText(text);
      copiedKey = key;
      clearTimeout(copiedTimer);
      copiedTimer = setTimeout(() => {
        if (copiedKey === key) copiedKey = "";
      }, 1600);
      orb.showToast(`copied ${label}`);
    } catch {
      orb.showToast("clipboard unavailable");
    }
  }

  async function runSshSpread(e) {
    e?.preventDefault();
    const target = sshTarget.trim();
    if (!target || sshBusy) return;
    sshBusy = true;
    sshStatus = "spreading…";
    sshError = "";
    try {
      const res = await orb.ask("spread.ssh", {
        machine: info?.machine || "",
        target,
        code,
      });
      if (res?.ok === false) {
        sshStatus = "";
        sshError = res.error || res.output || "spread failed";
      } else {
        sshStatus = res?.output || "joined · Mitosis running";
        orb.showToast(`spread to ${target}`);
      }
    } catch (err) {
      sshStatus = "";
      sshError = err?.message || String(err);
    } finally {
      sshBusy = false;
    }
  }

  async function runJoin(e) {
    e?.preventDefault();
    const raw = joinCode.trim();
    if (!raw || joinBusy) return;
    joinBusy = true;
    joinError = "";
    try {
      const additional = !!localStorage.getItem("orb.tab.owner");
      await orb.joinInvitation(raw, additional);
      close();
    } catch (err) {
      joinError = err?.message || String(err);
    } finally {
      joinBusy = false;
    }
  }
</script>

{#if orb.spreadModalOpen}
  <!-- svelte-ignore a11y_click_events_have_key_events -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div out:fadeT={{ duration: 120 }} class="spread-backdrop" onclick={e => { if (e.target === e.currentTarget) close(); }}>
    <div class="spread-panel" role="dialog" aria-modal="true" aria-label="Pair a device">
      <div class="spread-head">
        <div class="title-card">
          <span class="kanji">同期</span>
          <h1>Pair a device</h1>
        </div>
        <div class="spread-tabs" role="tablist">
          <button
            type="button"
            role="tab"
            aria-selected={mode === "spread"}
            class="spread-tab"
            class:on={mode === "spread"}
            onclick={() => {
              mode = "spread";
              if (!code && !browserCode && !loading) loadSpreadData();
            }}
          >invite</button>
          <button
            type="button"
            role="tab"
            aria-selected={mode === "join"}
            class="spread-tab"
            class:on={mode === "join"}
            onclick={() => (mode = "join")}
          >join</button>
        </div>
        <button type="button" class="spread-close" onclick={close} aria-label="Close">×</button>
      </div>

      <div class="spread-body">
        {#if mode === "spread"}
          {#if loadError}
            <p class="spread-err">{loadError}</p>
          {/if}

          <!-- SSH Spread -->
          <section class="spread-sec">
            <div class="hud-label">
              <span>over SSH</span>
              {#if sshBusy}<span class="tail">running…</span>{/if}
            </div>
            <form class="ssh-row" onsubmit={runSshSpread}>
              <input
                type="text"
                class="spread-input"
                bind:value={sshTarget}
                placeholder="ssh user@host or ~/.ssh/config alias"
                disabled={sshBusy}
                autocomplete="off"
                spellcheck="false"
              />
              <button
                type="submit"
                class="btn inverted spread-go"
                disabled={sshBusy || !sshTarget.trim()}
              >
                {sshBusy ? "installing…" : "install"}
              </button>
            </form>

            {#if sshHosts.length > 0}
              <div class="chip-row" aria-label="SSH config hosts">
                {#each sshHosts as host (host)}
                  <button
                    type="button"
                    class="chip"
                    class:on={sshTarget.trim() === host}
                    onclick={() => { sshTarget = host; sshError = ""; }}
                  >{host}</button>
                {/each}
              </div>
            {/if}

            {#if sshStatus}
              <p class="spread-ok">{sshStatus}</p>
            {/if}
            {#if sshError}
              <p class="spread-err">{sshError}</p>
            {/if}
          </section>

          <!-- Any Surface Quick Copy & QR -->
          <section class="spread-sec">
            <div class="hud-label">
              <span>link or QR code</span>
              {#if loading && !activeCode}<span class="tail">minting code…</span>{/if}
              <div class="invite-mode-toggle" role="tablist" aria-label="QR target">
                <button
                  type="button"
                  role="tab"
                  aria-selected={inviteMode === "browser"}
                  class="invite-mode-btn"
                  class:on={inviteMode === "browser"}
                  onclick={() => switchInviteMode("browser")}
                >browser</button>
                <button
                  type="button"
                  role="tab"
                  aria-selected={inviteMode === "app"}
                  class="invite-mode-btn"
                  class:on={inviteMode === "app"}
                  onclick={() => switchInviteMode("app")}
                >app</button>
              </div>
            </div>

            {#if qrSvg}
              <div class="qr-card">
                <div class="qr-frame">{@html qrSvg}</div>
                <div class="qr-meta">
                  <p>
                    {inviteMode === "browser"
                      ? (browserRemote
                        ? "Scan or open link in any browser."
                        : "Local browser only · use --web-url wss://… for remote.")
                      : "Scan or paste in Orb."}
                  </p>
                  {#if inviteMode === "browser" && browserLink()}
                    <a class="qr-link" href={browserLink()} target="_blank" rel="noreferrer">{browserLink()}</a>
                  {/if}
                </div>
              </div>
            {/if}

            <div class="copy-row">
              <button
                type="button"
                class="btn subtle copy-btn"
                disabled={!code}
                onclick={() => copyText("install", installJoinCmd(), "install + join")}
              >
                {copiedKey === "install" ? "copied" : "copy install + join"}
              </button>
              <button
                type="button"
                class="btn subtle copy-btn"
                disabled={!browserLink()}
                onclick={() => copyText("link", browserLink(), "browser link")}
              >
                {copiedKey === "link" ? "copied" : "copy browser link"}
              </button>
              <button
                type="button"
                class="btn subtle copy-btn"
                disabled={!activeCode}
                onclick={() => copyText("code", activeCode, "code")}
              >
                {copiedKey === "code" ? "copied" : "copy code"}
              </button>
            </div>
          </section>

          <!-- Detected LLM Clients -->
          {#if clients.length > 0}
            <section class="spread-sec">
              <div class="hud-label">
                <span>ask an agent on this computer</span>
              </div>
              <div class="chip-row">
                {#each clients as c (c.id)}
                  <button
                    type="button"
                    class="chip"
                    disabled={!code}
                    onclick={() => copyText(`client-${c.id}`, clientPrompt(c.name), `prompt for ${c.name}`)}
                  >
                    {copiedKey === `client-${c.id}` ? `copied for ${c.name}` : `copy for ${c.name}`}
                  </button>
                {/each}
              </div>
            </section>
          {/if}
        {:else}
          <!-- Join an existing device -->
          <section class="spread-sec">
            <div class="hud-label">
              <span>join an existing device</span>
            </div>
            <p class="spread-hint">
              Run on a laptop or server, then scan the QR or paste the code below:
            </p>
            <div class="cmd-copy">
              <code>orb mitosis --browser</code>
              <button
                type="button"
                class="btn subtle cmd-copy-btn"
                onclick={() => copyText("browser-cmd", "orb mitosis --browser", "command")}
              >{copiedKey === "browser-cmd" ? "copied" : "copy"}</button>
            </div>
            <form class="ssh-row" onsubmit={runJoin}>
              <input
                type="text"
                class="spread-input"
                bind:value={joinCode}
                placeholder="orb-mitosis:v1:…"
                disabled={joinBusy}
                autocomplete="off"
                spellcheck="false"
              />
              <button
                type="submit"
                class="btn inverted spread-go"
                disabled={joinBusy || !joinCode.trim()}
              >
                {joinBusy ? "joining…" : "join"}
              </button>
            </form>
            {#if joinError}
              <p class="spread-err">{joinError}</p>
            {/if}
          </section>
        {/if}
      </div>
    </div>
  </div>
{/if}

<style>
  .spread-backdrop {
    position: fixed;
    inset: 0;
    z-index: 25;
    display: grid;
    place-items: center;
    padding: 16px;
    background: var(--veil);
    -webkit-backdrop-filter: blur(10px) saturate(0.85);
    backdrop-filter: blur(10px) saturate(0.85);
    animation: backdrop-in 160ms var(--ease-out);
  }
  .spread-panel {
    width: 100%;
    max-width: 560px;
    max-height: min(86vh, 640px);
    display: flex;
    flex-direction: column;
    background: var(--win);
    box-shadow: var(--shadow-win);
    border-radius: var(--r-win);
    overflow: hidden;
    animation: drop-in 160ms var(--ease-out);
  }
  .spread-head {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 18px 16px 10px 20px;
  }
  .spread-head .title-card { flex: 1; }
  .spread-tabs, .invite-mode-toggle {
    margin-left: auto;
    display: inline-flex;
    flex-shrink: 0;
    gap: 2px;
    padding: 2px;
    border-radius: var(--r-row);
    background: var(--ctl);
  }
  .spread-tab, .invite-mode-btn {
    padding: 3px 9px;
    border-radius: var(--r-seg);
    background: transparent;
    color: var(--meta);
    font: 400 12.5px var(--font-mono);
    cursor: pointer;
  }
  .spread-tab.on, .invite-mode-btn.on { background: var(--fg); color: var(--win); }
  .spread-close {
    padding: 2px 6px;
    border: 0;
    border-radius: var(--r-row);
    background: none;
    color: var(--meta);
    font-size: 17px;
    line-height: 1;
    cursor: pointer;
  }
  .spread-close:hover {
    background: var(--hover);
    color: var(--fg);
  }

  .spread-body {
    padding: 10px 20px 20px;
    overflow-y: auto;
    display: flex;
    flex-direction: column;
    gap: 16px;
  }
  .spread-sec {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .ssh-row {
    display: flex;
    gap: 8px;
  }
  .spread-input {
    flex: 1;
    min-width: 0;
    padding: 7px 10px;
    border-radius: var(--r-row);
    background: var(--group);
    color: var(--fg);
    font-size: 12.5px;
    font-family: var(--mono);
  }
  .spread-input:focus-visible {
    outline: 0;
  }
  .spread-go {
    flex-shrink: 0;
    padding: 6px 14px;
    font-size: 12px;
    font-weight: 600;
  }

  .chip-row {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }
  .chip {
    padding: 4px 9px;
    border-radius: var(--r-row);
    background: var(--group);
    color: var(--mute);
    font-size: var(--caption);
    font-weight: 500;
    cursor: pointer;
    transition: background-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease);
  }
  .chip:hover:not(:disabled) {
    background: var(--hover);
    color: var(--fg);
  }
  .chip.on {
    background: var(--recessed);
    color: var(--fg);
  }
  .chip:disabled {
    opacity: 0.5;
    cursor: default;
  }

  .copy-row {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }
  .copy-btn { flex: 1 1 130px; }

  .qr-card {
    display: flex;
    align-items: center;
    gap: 14px;
    padding: 10px 12px;
    border-radius: var(--r-box);
    background: var(--group);
  }
  .qr-frame {
    flex-shrink: 0;
    width: 124px;
    height: 124px;
    padding: 6px;
    border-radius: var(--r-row);
    background: #ffffff;
    display: grid;
    place-items: center;
  }
  .qr-frame :global(svg) {
    width: 100%;
    height: 100%;
    display: block;
  }
  .qr-meta {
    display: flex;
    flex-direction: column;
    gap: 5px;
    min-width: 0;
  }
  .qr-meta p {
    margin: 0;
    font-size: 12px;
    line-height: 1.45;
    color: var(--meta);
  }
  .qr-link {
    font-family: var(--mono);
    font-size: var(--caption);
    color: var(--fg);
    text-decoration: underline;
    text-decoration-color: var(--rule-strong);
    text-underline-offset: 2px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .qr-link:hover {
    text-decoration-color: var(--rupture);
  }

  .spread-hint {
    margin: 0;
    font-size: 12px;
    color: var(--meta);
    line-height: 1.45;
  }
  .cmd-copy {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 6px 8px 6px 10px;
    border-radius: var(--r-row);
    background: var(--group);
  }
  .cmd-copy code {
    font-family: var(--mono);
    font-size: 12px;
    color: var(--fg);
  }
  .cmd-copy-btn {
    flex-shrink: 0;
    padding: 4px 10px;
    font-size: var(--caption);
  }
  .spread-ok {
    margin: 0;
    font-size: 12px;
    color: var(--fg);
    font-family: var(--mono);
  }
  .spread-err {
    margin: 0;
    font-size: 12px;
    color: var(--rupture-ink);
  }
</style>
