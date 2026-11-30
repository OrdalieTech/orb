<script>
  import { orb } from "../lib/store.svelte.js";
  import { busyActivity, formatTokens, named, tailPreview, word } from "../lib/utils.js";

  let tabs = $derived(orb.state.tabs || []);
  let compact = $derived(tabs.length >= 3);
  let dense = $derived(tabs.length >= 5);
  let spacious = $derived(tabs.length <= 2);
</script>

<div class="overview scroll">
  <div class="ov-head">
    <div class="hud-label">
      <span class="idx">OV</span>
      <span>live overview · {tabs.length} open</span>
    </div>
    <button type="button" class="btn plain" onclick={() => orb.toggleOverview()}>
      done <kbd>Esc</kbd>
    </button>
  </div>

  <div class="ov-grid" class:compact class:dense class:spacious>
    {#each tabs as t (t.id)}
      {@const m = orb.getMachine(t.peer)}
      {@const hue = m?.hue || 0}
      {@const rows = orb.rowsByTab[t.id] || []}
      {@const tail = tailPreview(rows, dense ? 6 : 8)}
      {@const st = t.ask
        ? `asks · ${t.ask.title || "approval"}`
        : t.busy
          ? busyActivity(t, rows)
          : word(t) || t.model?.split("/").slice(1).join("/") || ""}
      {@const tok = formatTokens(t.tokens)}
      {@const pct = t.context > 0 ? Math.min(100, Math.round(t.context * 100)) : 0}
      {@const hasFoot = t.context > 0 || !!tok || t.cost > 0}
      <div
        class="ov-card"
        class:asks={!!t.ask}
        class:busy={t.busy}
        class:asleep={t.asleep}
        style="--hue: var(--hue{hue})"
        role="button"
        tabindex="0"
        onclick={() => orb.focus(t.id)}
        onkeydown={e => { if (e.key === "Enter") orb.focus(t.id); }}
        oncontextmenu={e => { e.preventDefault(); orb.openTabMenu(t); }}
      >
        <span class="ov-accent" class:busy={t.busy && !t.ask} class:asks={!!t.ask} aria-hidden="true"></span>

        <div class="ov-body">
          <div class="ov-top">
            {#if t.busy && !t.ask}
              <span class="sig-loader" style="--hue: var(--hue{hue})" aria-hidden="true"><i></i><i></i><i></i><i></i></span>
            {:else}
              <i class="led" class:asks={!!t.ask} style="--hue: var(--hue{hue})"></i>
            {/if}
            <span class="ov-name">{named(t.title)}</span>
            {#if t.unread > 0}
              <span class="ov-unread">({t.unread})</span>
            {/if}
            <button
              type="button"
              class="ov-x"
              aria-label="Close"
              onclick={e => { e.stopPropagation(); orb.closeTab(t); }}
            >×</button>
          </div>

          <div class="ov-sub" class:alarm={!!t.ask}>
            {[t.remote ? t.where : "this tab", st].filter(Boolean).join(" · ")}
          </div>

          <div class="ov-tail">
            <pre>{tail || (t.asleep ? "asleep · a message wakes it" : t.loaded ? "ready" : "loading…")}</pre>
          </div>

          {#if hasFoot}
            <div class="ov-foot">
              {#if t.context > 0}
                <span class="ov-bar">
                  <i class:alarm={t.context > 0.8} style="width:{pct}%"></i>
                </span>
              {/if}
              {#if tok}
                <span class="ov-tok">{tok}</span>
              {/if}
              {#if t.context > 0}
                <span class="ov-pct" class:alarm={t.context > 0.8}>{pct}%</span>
              {/if}
              {#if t.cost > 0}
                <span class="ov-cost">${t.cost.toFixed(2)}</span>
              {/if}
            </div>
          {/if}
        </div>
      </div>
    {/each}

    <button type="button" class="ov-new" onclick={() => orb.focus("")}>
      <span>+ new session</span>
      <kbd>Alt+N</kbd>
    </button>
  </div>
</div>

<style>
  .overview {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 18px var(--margin) 28px;
    animation: view-in var(--t-med) var(--ease);
  }
  .ov-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    max-width: 1180px;
    margin: 0 auto 14px;
  }
  .ov-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
    gap: 10px;
    max-width: 1180px;
    margin: 0 auto;
  }
  .ov-grid.spacious {
    grid-template-columns: repeat(auto-fill, minmax(320px, 1fr));
  }
  .ov-grid.dense {
    grid-template-columns: repeat(auto-fill, minmax(232px, 1fr));
    gap: 8px;
  }
  .ov-card {
    position: relative;
    display: flex;
    flex-direction: column;
    height: 216px;
    border: 1px solid var(--rule);
    border-radius: var(--radius-md);
    background: var(--raised);
    overflow: hidden;
    cursor: pointer;
    transition: background-color var(--t-fast) var(--ease), border-color var(--t-fast) var(--ease);
  }
  .ov-grid.dense .ov-card {
    height: 192px;
  }
  .ov-card.asks {
    border-color: var(--rupture);
  }
  .ov-card.asleep {
    opacity: 0.58;
  }
  @media (hover: hover) {
    .ov-card:hover {
      background: var(--hover);
      border-color: var(--rule-focus);
    }
    .ov-card.asks:hover {
      border-color: var(--rupture);
    }
  }

  /* Top 2.5px channel-hue bar */
  .ov-accent {
    position: relative;
    display: block;
    height: 2.5px;
    width: 100%;
    flex-shrink: 0;
    background: var(--hue, var(--fg));
    overflow: hidden;
  }
  .ov-accent.asks {
    background: var(--rupture);
  }
  .ov-accent.busy {
    background: color-mix(in srgb, var(--hue, var(--fg)) 24%, transparent);
  }
  .ov-accent.busy::after {
    content: "";
    position: absolute;
    inset: 0;
    width: 42%;
    background: linear-gradient(90deg, transparent, var(--hue, var(--fg)) 50%, transparent);
    animation: rail-sweep 1.45s ease-in-out infinite;
  }

  .ov-body {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
    padding: 10px 11px 9px;
  }
  .ov-top {
    display: flex;
    align-items: center;
    gap: 7px;
    min-width: 0;
  }
  .ov-name {
    flex: 1;
    min-width: 0;
    font-size: var(--small);
    font-weight: 700;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .ov-unread {
    font-size: 11px;
    font-weight: 700;
    color: var(--hue, var(--fg));
    flex-shrink: 0;
  }
  .ov-x {
    padding: 0 3px;
    border: 0;
    background: none;
    color: var(--meta);
    font-size: 15px;
    line-height: 1;
    cursor: pointer;
    flex-shrink: 0;
    transition: color var(--t-fast) var(--ease);
  }
  .ov-x:hover {
    color: var(--fg);
  }
  .ov-sub {
    margin-top: 2px;
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--meta);
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }

  /* Recessed LCD tail preview */
  .ov-tail {
    flex: 1;
    min-height: 0;
    margin-top: 8px;
    padding: 6px 8px;
    border: 1px solid var(--rule-soft);
    border-radius: var(--radius-sm);
    background: var(--recessed);
    overflow: hidden;
    display: flex;
    flex-direction: column;
    justify-content: flex-end;
    mask-image: linear-gradient(transparent, #000 28%);
  }
  .ov-tail pre {
    margin: 0;
    font: inherit;
    font-size: 11px;
    line-height: 1.42;
    color: var(--mute);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }

  /* Telemetry footer */
  .ov-foot {
    display: flex;
    align-items: center;
    gap: 6px;
    margin-top: 8px;
    padding-top: 6px;
    border-top: 1px solid var(--rule-soft);
    font-family: var(--font-mono);
    font-variant-numeric: tabular-nums;
    font-size: 10.5px;
    font-weight: 600;
    color: var(--meta);
    white-space: nowrap;
    overflow: hidden;
  }
  .ov-bar {
    width: 44px;
    height: 4px;
    flex-shrink: 0;
    background: var(--recessed);
    border: 1px solid var(--rule);
    overflow: hidden;
  }
  .ov-bar i {
    display: block;
    height: 100%;
    background: var(--hue, var(--fg));
    transition: width 200ms var(--ease);
  }
  .ov-bar i.alarm {
    background: var(--rupture);
  }
  .ov-tok {
    color: var(--mute);
  }
  .ov-pct {
    color: var(--meta);
  }
  .ov-cost {
    margin-left: auto;
    color: var(--mute);
  }

  .ov-new {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 6px;
    min-height: 216px;
    border: 1px dashed var(--rule-focus);
    border-radius: var(--radius-md);
    background: transparent;
    color: var(--mute);
    font-size: var(--small);
    font-weight: 700;
    cursor: pointer;
    transition: background-color var(--t-fast) var(--ease), color var(--t-fast) var(--ease), border-color var(--t-fast) var(--ease);
  }
  .ov-grid.dense .ov-new {
    min-height: 192px;
  }
  @media (hover: hover) {
    .ov-new:hover {
      background: var(--fg);
      border-color: var(--fg);
      color: var(--bg);
    }
  }

  /* Mobile: crisp 2-column grid when >= 3 tabs so 4-6 tiles fit cleanly on screen */
  @media (max-width: 640px) {
    .overview {
      padding: 12px var(--margin) 22px;
    }
    .ov-grid {
      gap: 8px;
    }
    .ov-grid.compact {
      grid-template-columns: repeat(2, minmax(0, 1fr));
      gap: 7px;
    }
    .ov-grid.compact .ov-card {
      height: 162px;
    }
    .ov-grid.compact .ov-new {
      min-height: 162px;
    }
    .ov-grid.compact .ov-body {
      padding: 8px 8px 7px;
    }
    .ov-grid.compact .ov-tail {
      margin-top: 6px;
      padding: 5px 6px;
    }
    .ov-grid.compact .ov-tail pre {
      font-size: 10.5px;
      line-height: 1.35;
    }
    .ov-grid.compact .ov-foot {
      margin-top: 6px;
      padding-top: 5px;
      gap: 4px;
      font-size: 10px;
    }
    .ov-grid.compact .ov-bar {
      width: 28px;
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .ov-accent.busy::after {
      width: 100%;
      opacity: 0.6;
      transform: none;
      background: var(--hue, var(--fg));
    }
  }
</style>
