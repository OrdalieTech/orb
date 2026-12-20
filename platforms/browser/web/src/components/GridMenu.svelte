<script>
  import { orb } from "../lib/store.svelte.js";
  import { modKey } from "../lib/keys.js";
  import { menuT } from "../lib/motion.js";
  import { holdEscape } from "../lib/overlay.js";

  // The sidebar's one square grid button: it opens Overview, Usage and Settings.
  // plan: the binding usage window's share, as the composer's orbits show it.
  let { plan = null, phone = false } = $props();

  let open = $state(false);
  let root = $state(null);

  function pick(fn) {
    open = false;
    fn();
  }

  $effect(() => {
    if (!open) return;
    const away = e => {
      if (root && !root.contains(e.target)) open = false;
    };
    // Escape closes the menu first, before the app stops a turn or leaves the conversation.
    const release = holdEscape(() => (open = false));
    window.addEventListener("pointerdown", away, true);
    return () => {
      release();
      window.removeEventListener("pointerdown", away, true);
    };
  });
</script>

<div class="grid-menu" class:phone bind:this={root}>
  {#if open}
    <div class="menu" role="menu" aria-label="Overview, usage and settings" transition:menuT={{ origin: "bottom right" }}>
      <button type="button" role="menuitem" class="it press" class:on={orb.overview} onclick={() => pick(() => { if (!orb.overview) orb.toggleOverview(); })}>
        <span>Overview</span>
        {#if !phone}<span class="key">{modKey("O", true)}</span>{/if}
      </button>
      <button type="button" role="menuitem" class="it press" class:on={orb.usageOpen} onclick={() => pick(() => orb.toggleUsage(true))}>
        <span>Usage</span>
        {#if plan}<span class="pct num">{plan.pct}%</span>{/if}
      </button>
      <button type="button" role="menuitem" class="it press" onclick={() => pick(() => orb.openSettings("", orb.defaultPeer()))}>
        <span>Settings</span>
        {#if !phone}<span class="key">{modKey(",")}</span>{/if}
      </button>
    </div>
  {/if}
  <button
    type="button"
    class="sq press"
    class:on={open || orb.overview || orb.usageOpen}
    aria-haspopup="menu"
    aria-expanded={open}
    aria-label="Overview, usage and settings"
    title="Overview, usage and settings"
    onclick={() => (open = !open)}
  >
    <svg width="15" height="15" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" aria-hidden="true"><rect x="2" y="2" width="5" height="5" /><rect x="9" y="2" width="5" height="5" /><rect x="2" y="9" width="5" height="5" /><rect x="9" y="9" width="5" height="5" /></svg>
  </button>
</div>

<style>
  .grid-menu { position: relative; flex-shrink: 0; }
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
  .sq.on { color: var(--fg); background: var(--sunk); }
  .phone .sq { width: 40px; height: 40px; }
  .menu {
    position: absolute;
    right: 0;
    bottom: calc(100% + 6px);
    z-index: 20;
    display: flex;
    flex-direction: column;
    gap: 2px;
    width: 220px;
    padding: 4px;
    border-radius: var(--r-box);
    background: var(--float);
    box-shadow: var(--shadow-panel);
  }
  .it {
    display: flex;
    align-items: center;
    gap: 10px;
    height: 34px;
    padding: 0 10px;
    border: 0;
    border-radius: var(--r-row);
    background: transparent;
    color: var(--mute);
    font-size: var(--nav);
    text-align: left;
    cursor: pointer;
  }
  .it:hover, .it.on { background: var(--float-hover); color: var(--fg); }
  .it .key { margin-left: auto; background: transparent; color: var(--faint); padding: 0; }
  .pct { margin-left: auto; font-size: var(--caption); color: var(--faint); }
  .phone .it { height: 44px; }
</style>
