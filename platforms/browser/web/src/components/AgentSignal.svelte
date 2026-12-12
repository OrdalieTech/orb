<script>
  let { state, live = false } = $props();
  let mode = $derived(state === 'input' ? 'ask' : state === 'completed' || state === 'done' ? 'done'
    : state === 'error' || state === 'failed' ? 'failed' : state === 'running' || (!state && live) ? 'run' : 'idle');
</script>

<svg class="signal {mode}" width="14" height="16" viewBox="0 0 14 16" fill="none" stroke="currentColor" stroke-width="1.4"
  role="img" aria-label={mode === 'ask' ? 'Needs input' : state || (live ? 'Running' : 'Idle')}>
  {#if mode === 'done'}
    <path d="M2 8l3 3 7-7" />
  {:else if mode === 'failed'}
    <path d="M3 4l8 8m0-8-8 8" />
  {:else if mode === 'ask'}
    <path d="M7 0v7" />
    <circle cx="7" cy="10" r="4" fill="currentColor" />
  {:else}
    <circle cx="7" cy="8" r="5" />
    {#if mode === 'run'}<circle class="core" cx="7" cy="8" r="2.5" fill="currentColor" stroke="none" />{/if}
  {/if}
</svg>

<style>
  .signal { flex: none; color: var(--meta); }
  .run { color: var(--active); }
  .failed { color: var(--rupture); }
  .ask { color: var(--amber); }
  @media (prefers-reduced-motion: no-preference) {
    .core { animation: pulse 2.4s ease-in-out infinite; }
    :global([inert]) .core { animation: none; }
  }
  @keyframes pulse { 50% { opacity: .35; } }
</style>
