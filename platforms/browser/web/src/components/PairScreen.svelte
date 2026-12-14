<script>
  import { onDestroy } from "svelte";
  import { orb } from "../lib/store.svelte.js";
  import { shortPeer } from "../lib/utils.js";

  let codeText = $state("");
  let joining = $state(false);
  let copiedCmd = $state(false);
  let nowSec = $state(Math.floor(Date.now() / 1000));

  function copyCmd() {
    navigator.clipboard?.writeText("orb mitosis --browser").then(() => {
      copiedCmd = true;
      orb.showToast("command copied");
      setTimeout(() => { copiedCmd = false; }, 1800);
    }).catch(() => {});
  }

  const timer = setInterval(() => {
    nowSec = Math.floor(Date.now() / 1000);
  }, 1000);
  onDestroy(() => clearInterval(timer));

  let parsed = $derived(orb.parseInvitationCode(codeText));
  let leftSec = $derived(parsed?.expires ? Math.max(0, parsed.expires - nowSec) : 0);
  let validTime = $derived(!parsed?.expires || leftSec > 0);

  async function submitJoin() {
    if (!codeText.trim()) return;
    joining = true;
    try {
      await orb.joinInvitation(codeText, false);
    } catch (err) {
      orb.showError(err.message);
    } finally {
      joining = false;
    }
  }
</script>

<section class="pair-shell">
  {#if orb.screen === "invite"}
    <div class="pair-card">
      <div class="brand-head">
        <img class="brand-mark" src="ordalie.svg" alt="" width="16" height="16" />
        <span class="brand-name">Orb</span>
      </div>
      <h1>Your agent, on every device</h1>
      <p class="sub">Peer-to-peer and local-first. Pair this browser with a machine running Orb to bring your providers, encrypted memory, and conversations here.</p>

      <ol class="crumb" aria-label="Setup steps">
        <li><span class="c-idx">01</span><span>Run command</span></li>
        <li class="sep" aria-hidden="true">›</li>
        <li class="on"><span class="c-idx">02</span><span>Paste code</span></li>
        <li class="sep" aria-hidden="true">›</li>
        <li><span class="c-idx">03</span><span>Approve</span></li>
      </ol>

      <div class="cmd-row">
        <code class="cmd">orb mitosis --browser</code>
        <button type="button" class="btn subtle" onclick={copyCmd}>{copiedCmd ? "copied" : "copy"}</button>
      </div>
      <p class="meta">Run on your laptop or server, scan the QR code it prints, or paste the invitation below.</p>

      <textarea
        class="code-in"
        rows="3"
        bind:value={codeText}
        placeholder="orb-mitosis:v1:…"
        spellcheck="false"
      ></textarea>

      {#if parsed}
        <div class="preview">
          <span class="hud-label"><span class="idx">ID</span><span>invitation from</span></span>
          <strong>{shortPeer(parsed.peer_id)}</strong>
          <p class="meta">{parsed.peer_id}</p>
          {#if parsed.expires}
            <p class="meta" class:alarm={!validTime}>
              {validTime ? `valid ${Math.floor(leftSec / 60)}:${String(leftSec % 60).padStart(2, "0")} · single use` : "expired"}
            </p>
          {/if}
        </div>
      {/if}

      <button
        type="button"
        class="btn inverted"
        disabled={joining || !codeText.trim() || (parsed && !validTime)}
        onclick={submitJoin}
      >
        {joining ? "connecting…" : "pair this browser"}
      </button>
    </div>
  {:else if orb.screen === "approve"}
    <div class="pair-card approve-card">
      <div class="brand-head">
        <img class="brand-mark" src="ordalie.svg" alt="" width="16" height="16" />
        <span class="brand-name">Orb</span>
      </div>
      <h1>Approve on your computer</h1>
      <ol class="crumb" aria-label="Setup steps">
        <li class="done"><span class="c-idx">✓</span><span>Run command</span></li>
        <li class="sep" aria-hidden="true">›</li>
        <li class="done"><span class="c-idx">✓</span><span>Paste code</span></li>
        <li class="sep" aria-hidden="true">›</li>
        <li class="on"><span class="c-idx">03</span><span>Approve</span></li>
      </ol>
      <p class="sub">Confirm this browser on your computer (press <b>y</b> or click <b>Approve</b>). Match this fingerprint:</p>
      <div class="fp-box">
        <strong class="fp">{orb.fingerprint || "····"}</strong>
        {#if orb.me}
          <p class="meta fp-id">{orb.me}</p>
        {/if}
      </div>
      <p class="wait-row"><i class="led round live"></i><span>waiting for approval…</span></p>
      <div class="actions">
        <button type="button" class="btn subtle" onclick={() => orb.cancelApproval()}>use browser locally</button>
      </div>
    </div>
  {:else if orb.screen === "elsewhere"}
    <div class="pair-card">
      <h1>Open in another tab</h1>
      <p class="sub">{orb.elsewhereText}</p>
      <div class="actions">
        <button type="button" class="btn inverted" onclick={() => orb.takeOverTab()}>use here</button>
      </div>
    </div>
  {/if}

  {#if orb.error}
    <p class="err alarm" role="alert">{orb.error}</p>
  {/if}
</section>

<style>
  .pair-shell {
    flex: 1;
    display: flex;
    flex-direction: column;
    justify-content: center;
    width: 100%;
    max-width: 480px;
    margin: 0 auto;
    padding: var(--margin);
    animation: view-in var(--t-med) var(--ease);
  }
  .pair-card {
    padding: 24px;
    border: 1px solid var(--rule);
    border-radius: var(--radius-md);
    background: var(--raised);
  }
  .brand-head {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    margin-bottom: 6px;
  }
  .brand-mark {
    display: block;
    filter: var(--mark-filter, none);
  }
  :global([data-theme="dark"]) .brand-mark { filter: invert(1); }
  .brand-name {
    font-size: 13px;
    font-weight: 700;
    letter-spacing: -0.01em;
    color: var(--fg);
  }
  h1 {
    margin: 2px 0 6px;
    font-size: 20px;
    letter-spacing: -0.025em;
  }
  .sub { color: var(--mute); font-size: var(--small); line-height: 1.5; }
  .crumb {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
    list-style: none;
    margin: 14px 0 12px;
    padding: 8px 10px;
    border: 1px solid var(--rule);
    border-radius: var(--radius-sm);
    background: var(--bg);
    font-size: 11.5px;
    color: var(--meta);
  }
  .crumb li { display: inline-flex; align-items: center; gap: 5px; }
  .crumb li.on { color: var(--fg); font-weight: 600; }
  .crumb li.done { color: var(--mute); }
  .crumb .c-idx { font-variant-numeric: tabular-nums; font-weight: 700; color: var(--meta); }
  .crumb li.on .c-idx { color: var(--fg); }
  .crumb .sep { color: var(--rule); }
  .cmd-row {
    display: flex;
    align-items: center;
    gap: 8px;
    margin: 10px 0 8px;
  }
  .cmd {
    flex: 1;
    min-width: 0;
    padding: 7px 11px;
    border: 1px solid var(--rule);
    border-radius: var(--radius-sm);
    background: var(--recessed);
    font-size: 12.5px;
    font-weight: 600;
    user-select: all;
  }
  .code-in {
    display: block;
    width: 100%;
    margin: 14px 0 12px;
    padding: 9px 11px;
    resize: none;
    font-size: 12px;
    border: 1px solid var(--rule);
    border-radius: var(--radius-sm);
    background: var(--bg);
    transition: border-color var(--t-fast) var(--ease);
  }
  .code-in:focus-visible { outline: 0; border-color: var(--rule-focus); }
  .preview {
    margin-bottom: 14px;
    padding: 11px 13px;
    border: 1px solid var(--rule);
    border-radius: var(--radius-sm);
    background: var(--recessed);
    animation: drop-in var(--t-fast) var(--ease);
  }
  .preview strong {
    display: block;
    margin: 5px 0 2px;
    font-family: var(--font-mono);
    font-size: 22px;
    letter-spacing: 0.04em;
  }
  .fp-box {
    margin: 14px 0 4px;
    padding: 12px 14px;
    border: 1px solid var(--rule);
    border-radius: var(--radius-sm);
    background: var(--recessed);
    text-align: center;
  }
  .fp {
    display: block;
    margin: 0 0 4px;
    font-family: var(--font-mono);
    font-size: 28px;
    letter-spacing: 0.08em;
    color: var(--fg);
  }
  .fp-id {
    margin: 0;
    font-family: var(--font-mono);
    font-size: 11px;
    word-break: break-all;
  }
  .wait-row {
    display: flex;
    align-items: center;
    gap: 10px;
    margin-top: 16px;
    font-size: var(--small);
    color: var(--mute);
  }
  .actions { margin-top: 16px; }
  .err { margin-top: 12px; font-size: var(--small); }
</style>
