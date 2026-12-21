<script>
  import { age, clock, entryState, rowSaid } from "../lib/instrument.js";
  import { fadeT } from "../lib/motion.js";
  import { named } from "../lib/utils.js";
  import { orb } from "../lib/store.svelte.js";

  // entry: a row of Home. active: it is the conversation on screen. picked: the search panel's
  // pick, a sunk fill alone. focusable: false where a list's own field keeps the focus.
  // Rows carry no prefix of any kind: line one is the title and its age (the running time while
  // working, "now" when it needs you), line two names the device, then what is going on.
  let { entry, active = false, picked = false, focusable = true, onOpen, phone = false } = $props();

  let tab = $derived(entry.tab ? orb.getTab(entry.tab) : null);
  let state = $derived(entryState(entry, tab));
  let machine = $derived(orb.getMachine(entry.machine));
  let where = $derived(entry.where || (machine?.self ? machine.name || "this tab" : machine?.name || ""));
  let folder = $derived(entry.folder || "");
  let since = $derived(state === "working" ? entry.since || tab?.since || 0 : 0);
  // Answers that finished out of sight since it last showed; the view counts them, loaded or not.
  let unread = $derived(!active && (entry.unread ?? tab?.unread ?? 0) > 0);

  // After the device: the question when it needs you, the step while working, the failure; the
  // folder when nothing else is said.
  let said = $derived(rowSaid(state, entry.detail || (state === "asking" ? tab?.ask?.title || tab?.ask?.message : "")));
  let tone = $derived(said ? state : "rest");
  // At rest, a conversation another agent started names its starter instead of the folder.
  let tail = $derived(said || (entry.from?.who ? `from ${entry.from.who}` : folder));

  // Running time ticks each second; ages are re-read each half minute.
  let now = $state(Date.now());
  $effect(() => {
    const t = setInterval(() => (now = Date.now()), since ? 1000 : 30000);
    return () => clearInterval(t);
  });

  let right = $derived(state === "asking" ? "now" : since ? clock(Math.max(0, now - since)) : age(entry.modified, now));
</script>

<button
  type="button"
  class="row press {state}"
  class:on={active}
  class:picked
  class:phone
  class:strong={unread}
  role="tab"
  tabindex={focusable ? undefined : -1}
  aria-selected={active}
  data-key={entry.key}
  title={[named(entry.title), where, folder].filter(Boolean).join(" · ")}
  onclick={e => onOpen?.(e, entry)}
  oncontextmenu={e => { e.preventDefault(); orb.openThreadMenu(entry); }}
>
  <span class="t">{named(entry.title)}</span>
  {#if right}<span class="a" class:lt={!!since && state === "working"}>{right}</span>{/if}
  <!-- The subtitle cross-fades in 150 ms when it changes. -->
  <span class="p">
    {#key `${where}|${tone}|${tail}`}
      <span class="ptext" in:fadeT={{ duration: 150 }} out:fadeT={{ duration: 150 }}>{where}{#if where && tail}{" · "}{/if}{#if tail}<span class={tone}>{tail}</span>{/if}</span>
    {/key}
  </span>
</button>

<style>
  .row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    grid-template-rows: auto auto;
    column-gap: 10px;
    row-gap: 1px;
    width: 100%;
    padding: 7px 10px 8px;
    border: 0;
    border-radius: var(--r-row);
    background: transparent;
    color: var(--fg);
    text-align: left;
    cursor: pointer;
    line-height: 1.5;
  }
  @media (hover: hover) {
    .row:hover { background: var(--sunk); }
  }
  .row.on, .row.picked { background: var(--sunk); }
  .row:focus-visible { outline: 1.25px solid var(--fg); outline-offset: -1px; }
  /* A long title wraps to a second line before it ellipsizes; the row's title shows it whole. */
  .t {
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    min-width: 0;
    align-self: baseline;
    font-size: var(--nav);
    overflow: hidden;
    overflow-wrap: break-word;
  }
  .row.on .t, .row.asking .t, .row.strong .t { font-weight: 600; }
  .a {
    align-self: baseline;
    font-family: var(--font-mono);
    font-size: var(--caption);
    color: var(--faint);
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
  .a.lt { font-weight: 300; font-size: 12.5px; color: var(--amber); }
  /* Unread: the title in semibold and its age in full ink. */
  .row.strong:not(.asking) .a:not(.lt) { color: var(--fg); }
  .row.asking .a { color: var(--rupture-ink); }
  .p {
    grid-column: 1 / 3;
    display: grid;
    min-width: 0;
    font-size: var(--secondary);
    color: var(--meta);
  }
  .ptext { grid-area: 1 / 1; min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .ptext .asking { color: var(--rupture-ink); }
  .ptext .failed { color: var(--fail-ink); }
  .phone.row { padding: 10px 12px 11px; row-gap: 2px; }
</style>
