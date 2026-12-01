<script>
  import { orb } from "../lib/store.svelte.js";
  import { formatTokens, named, tailPreview } from "../lib/utils.js";

  let tabs = $derived(orb.state.tabs || []);
  let compact = $derived(tabs.length >= 3);
  let dense = $derived(tabs.length >= 5);
  let spacious = $derived(tabs.length <= 2);
</script>

<div class="overview scroll">
  <div class="ov-head">
    <div class="hud-label">
      <span class="idx">OV</span>
      <span>overview · {tabs.length} open</span>
    </div>
    <div class="ov-head-actions">
      <button type="button" class="btn plain" onclick={() => orb.focus("")} title="New session (Alt+N)">
        + new
      </button>
      <button type="button" class="btn plain" onclick={() => orb.toggleOverview()}>
        done <kbd>Esc</kbd>
      </button>
    </div>
  </div>

  <div class="ov-grid" class:compact class:dense class:spacious>
    {#each tabs as t (t.id)}
      {@const m = orb.getMachine(t.peer)}
      {@const hue = m?.hue || 0}
      {@const rows = orb.rowsByTab[t.id] || []}
      {@const tail = tailPreview(rows, 12)}
      {@const tok = formatTokens(t.tokens)}
      {@const pct = t.context > 0 ? Math.min(100, Math.round(t.context * 100)) : 0}
      {@const peerLabel = t.remote ? t.where : "this tab"}
      {@const metrics = [tok, t.context > 0 ? `${pct}%` : "", t.cost > 0 ? `$${t.cost.toFixed(2)}` : ""].filter(Boolean).join(" · ")}
      <div
        class="ov-card"
        class:asks={!!t.ask}
        class:busy={t.busy}
        class:asleep={t.asleep}
        role="button"
        tabindex="0"
        onclick={() => orb.focus(t.id)}
        onkeydown={e => { if (e.key === "Enter") orb.focus(t.id); }}
        oncontextmenu={e => { e.preventDefault(); orb.openTabMenu(t); }}
      >
        <div class="ov-top">
          <i class="led" class:asks={!!t.ask} style="--hue: var(--hue{hue})"></i>
          <span class="ov-name">{named(t.title)}</span>
          {#if t.ask}
            <span class="ov-ask-tag">asks</span>
          {:else if t.busy}
            <span class="sig-loader" aria-hidden="true"><i></i><i></i><i></i><i></i></span>
          {/if}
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

        <div class="ov-tail">
          <pre>{tail || (t.asleep ? "asleep · a message wakes it" : t.loaded ? "ready" : "loading…")}</pre>
        </div>

        <div class="ov-foot">
          <span class="ov-peer" class:alarm={!!t.ask}>{t.ask ? "asks" : peerLabel}</span>
          {#if metrics || t.context > 0}
            <span class="ov-metrics">
              {#if metrics}
                <span class:alarm={t.context > 0.8}>{metrics}</span>
              {/if}
              {#if t.context > 0}
                <span class="ov-bar" aria-hidden="true">
                  <i class:alarm={t.context > 0.8} style="width:{pct}%"></i>
                </span>
              {/if}
            </span>
          {/if}
        </div>
      </div>
    {/each}
  </div>
</div>

<style>
  .overview {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 14px var(--margin) 24px;
    animation: view-in var(--t-med) var(--ease);
  }
  .ov-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    max-width: 1180px;
    margin: 0 auto 12px;
  }
  .ov-head-actions {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    flex-shrink: 0;
  }
  .ov-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
    gap: 8px;
    max-width: 1180px;
    margin: 0 auto;
  }
  .ov-grid.spacious {
    grid-template-columns: repeat(auto-fill, minmax(320px, 1fr));
  }
  .ov-grid.dense {
    grid-template-columns: repeat(auto-fill, minmax(232px, 1fr));
    gap: 7px;
  }
  .ov-card {
    position: relative;
    display: flex;
    flex-direction: column;
    height: 220px;
    padding: 8px 10px 7px;
    border: 1px solid var(--rule);
    border-radius: var(--radius-md);
    background: var(--raised);
    overflow: hidden;
    cursor: pointer;
    transition: background-color var(--t-fast) var(--ease), border-color var(--t-fast) var(--ease);
  }
  .ov-grid.dense .ov-card {
    height: 196px;
  }
  .ov-card.asleep {
    opacity: 0.58;
  }
  @media (hover: hover) {
    .ov-card:hover {
      background: var(--hover);
      border-color: var(--rule-focus);
    }
  }

  /* Slim 1-line header */
  .ov-top {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
    flex-shrink: 0;
  }
  .ov-name {
    flex: 1;
    min-width: 0;
    font-size: var(--small);
    font-weight: 600;
    color: var(--fg);
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .ov-ask-tag {
    font-size: 10.5px;
    font-weight: 700;
    color: var(--rupture);
    flex-shrink: 0;
  }
  .ov-unread {
    font-size: 11px;
    font-weight: 600;
    color: var(--mute);
    flex-shrink: 0;
  }
  .ov-x {
    padding: 0 2px;
    border: 0;
    background: none;
    color: var(--meta);
    font-size: 14px;
    line-height: 1;
    cursor: pointer;
    flex-shrink: 0;
    transition: color var(--t-fast) var(--ease);
  }
  .ov-x:hover {
    color: var(--fg);
  }

  /* Edge-to-edge monospace live transcript tail (~80% of tile) */
  .ov-tail {
    flex: 1;
    min-height: 0;
    margin-top: 6px;
    overflow: hidden;
    display: flex;
    flex-direction: column;
    justify-content: flex-end;
    mask-image: linear-gradient(transparent, #000 22%);
  }
  .ov-tail pre {
    margin: 0;
    font: inherit;
    font-size: 11px;
    line-height: 1.38;
    color: var(--mute);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }

  /* Slim 1-line monochrome footer */
  .ov-foot {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    margin-top: 6px;
    padding-top: 5px;
    border-top: 1px solid var(--rule-soft);
    font-family: var(--font-mono);
    font-variant-numeric: tabular-nums;
    font-size: 10.5px;
    color: var(--meta);
    white-space: nowrap;
    overflow: hidden;
    flex-shrink: 0;
  }
  .ov-peer {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .ov-metrics {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    flex-shrink: 0;
  }
  .ov-bar {
    width: 28px;
    height: 2px;
    flex-shrink: 0;
    background: var(--rule);
    overflow: hidden;
  }
  .ov-bar i {
    display: block;
    height: 100%;
    background: var(--mute);
    transition: width 200ms var(--ease);
  }
  .ov-bar i.alarm {
    background: var(--rupture);
  }

  /* Mobile: crisp 2-column grid, 4-6 tiles fit cleanly on screen, 7+ scroll smoothly */
  @media (max-width: 640px) {
    .overview {
      padding: 10px var(--margin) 20px;
    }
    .ov-grid {
      grid-template-columns: repeat(2, minmax(0, 1fr));
      gap: 6px;
    }
    .ov-grid.spacious {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
    .ov-card {
      height: 168px;
      padding: 7px 8px 6px;
    }
    .ov-grid.dense .ov-card {
      height: 152px;
    }
    .ov-tail {
      margin-top: 5px;
    }
    .ov-tail pre {
      font-size: 10px;
      line-height: 1.32;
    }
    .ov-foot {
      margin-top: 5px;
      padding-top: 4px;
      gap: 4px;
      font-size: 10px;
    }
    .ov-bar {
      width: 20px;
    }
  }
</style>
