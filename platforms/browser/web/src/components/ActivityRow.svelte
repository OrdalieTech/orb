<script module>
  // The one Home row whose swiped keys show.
  let swiped = $state("");
</script>

<script>
  import { age, clock, entryState, finishedDot, rowSaid } from "../lib/instrument.js";
  import { fadeT } from "../lib/motion.js";
  import { named } from "../lib/utils.js";
  import { orb } from "../lib/store.svelte.js";
  import Icon from "./Icon.svelte";

  // entry: a row of Home. active: it is the conversation on screen. picked: the search panel's
  // pick, a sunk fill alone. focusable: false where a list's own field keeps the focus.
  // Rows carry no prefix of any kind: line one is the title and its age (the running time while
  // working, "now" when it needs you), line two names the device, then what is going on.
  // actions: archive and delete keys, under the pointer on a sidebar row, a left swipe away on a
  // phone's Home row (docs/DESIGN.md, Row actions).
  let { entry, active = false, picked = false, focusable = true, onOpen, phone = false, actions = false } = $props();

  let tab = $derived(entry.tab ? orb.getTab(entry.tab) : null);
  let state = $derived(entryState(entry, tab));
  let machine = $derived(orb.getMachine(entry.machine));
  let where = $derived(entry.where || (machine?.self ? machine.name || "this tab" : machine?.name || ""));
  let folder = $derived(entry.folder || "");
  let since = $derived(state === "working" ? entry.since || tab?.since || 0 : 0);
  // Answers that finished out of sight since it last showed; the view counts them, loaded or not.
  let unread = $derived(!active && (entry.unread ?? tab?.unread ?? 0) > 0);
  let dot = $derived(finishedDot(entry, tab, active));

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

  let canArchive = $derived(actions && !entry.unstored);
  let canDelete = $derived(actions && !!entry.deletable);
  // Delete asks in place: the subtitle turns into the question, and only `delete` sends it.
  let confirm = $state(false);
  function archive() {
    swiped = "";
    orb.archiveWithUndo(entry.key);
  }
  function askDelete() {
    swiped = "";
    confirm = true;
  }
  function remove() {
    confirm = false;
    orb.send({ do: "delete", key: entry.key });
  }

  // A left swipe reveals the keys: past half their width it stays open, short of it it closes.
  const REVEAL = 120;
  let open = $derived(swiped === entry.key);
  let dx = $state(0);
  let dragging = $state(false);
  let drag = null;
  let offset = $derived(dragging ? dx : open ? -REVEAL : 0);
  function down(e) {
    if (!phone || !(canArchive || canDelete) || confirm || e.pointerType === "mouse") return;
    drag = { x: e.clientX, y: e.clientY, from: open ? -REVEAL : 0, id: e.pointerId };
  }
  function move(e) {
    if (!drag || e.pointerId !== drag.id) return;
    const mx = e.clientX - drag.x, my = e.clientY - drag.y;
    if (!dragging) {
      if (Math.abs(my) > 8 && Math.abs(my) > Math.abs(mx)) return (drag = null);
      if (Math.abs(mx) < 8) return;
      dragging = true;
      e.currentTarget.setPointerCapture?.(e.pointerId);
    }
    dx = Math.max(-REVEAL - 24, Math.min(0, drag.from + mx));
  }
  let swallow = false;
  function up() {
    if (dragging) {
      swiped = dx < -REVEAL / 2 ? entry.key : swiped === entry.key ? "" : swiped;
      swallow = true;
      setTimeout(() => (swallow = false), 0);
    }
    drag = null;
    dragging = false;
  }
  function click(e) {
    if (swallow) return;
    if (open) return (swiped = "");
    onOpen?.(e, entry);
  }
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  class="item"
  class:acts={actions && !phone}
  class:confirm
  onpointerdown={down}
  onpointermove={move}
  onpointerup={up}
  onpointercancel={up}
  onkeydown={e => { if (confirm && e.key === "Escape") { e.stopPropagation(); confirm = false; } }}
>
{#if offset < 0}
  <div class="under" style:width="{-offset}px">
    {#if canArchive}<button type="button" class="sw" tabindex="-1" aria-label="Archive" onclick={archive}><Icon name="archive" size={16} /></button>{/if}
    {#if canDelete}<button type="button" class="sw del" tabindex="-1" aria-label="Delete" onclick={askDelete}><Icon name="trash" size={16} /></button>{/if}
  </div>
{/if}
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
  class:moving={dragging}
  style:translate={offset ? `${offset}px 0` : null}
  onclick={click}
  oncontextmenu={e => { e.preventDefault(); orb.openThreadMenu(entry); }}
>
  <span class="t">{named(entry.title)}</span>
  {#if right || dot}<span class="a" class:lt={!!since && state === "working"}>{right}{#if dot}<i class="dot" aria-label="New answer"></i>{/if}</span>{/if}
  <!-- The subtitle cross-fades in 150 ms when it changes. -->
  <span class="p">
    {#if confirm}
      <span class="ptext"><span class="failed">Delete forever?</span></span>
    {:else}
      {#key `${where}|${tone}|${tail}`}
        <span class="ptext" in:fadeT={{ duration: 150 }} out:fadeT={{ duration: 150 }}>{where}{#if where && tail}{" · "}{/if}{#if tail}<span class={tone}>{tail}</span>{/if}</span>
      {/key}
    {/if}
  </span>
</button>
{#if confirm}
  <span class="keys ask">
    <button type="button" class="word del" onclick={remove}>delete</button>
    <button type="button" class="word" onclick={() => (confirm = false)}>keep</button>
  </span>
{:else if actions && !phone && (canArchive || canDelete)}
  <span class="keys">
    {#if canArchive}<button type="button" class="key" tabindex="-1" title="Archive" aria-label="Archive" onclick={archive}><Icon name="archive" size={14} /></button>{/if}
    {#if canDelete}<button type="button" class="key" tabindex="-1" title="Delete" aria-label="Delete" onclick={askDelete}><Icon name="trash" size={14} /></button>{/if}
  </span>
{/if}
</div>

<style>
  .item { position: relative; overflow: hidden; border-radius: var(--r-row); }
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
  /* The row stays lit while the pointer is on one of its keys. */
  @media (hover: hover) {
    .item:hover .row { background: var(--sunk); }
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
  /* A finished answer not seen yet: 7px in active after the age. */
  .dot { display: inline-block; width: 7px; height: 7px; margin-left: 6px; border-radius: 50%; background: var(--active); vertical-align: 1px; }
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
  .phone.row { padding: 10px 12px 11px; row-gap: 2px; touch-action: pan-y; transition: translate 180ms var(--ease-out); }
  .row.moving { transition: none; }

  /* Hover keys sit where the age was; the age keeps their room so the title never moves. The
     keyboard reaches both through the row's menu (the context menu key). */
  .acts .a { min-width: 50px; text-align: right; }
  .keys { position: absolute; top: 5px; right: 6px; display: none; gap: 2px; }
  .keys.ask { display: flex; top: auto; bottom: 5px; }
  @media (hover: hover) {
    .item:hover .keys { display: flex; }
    .acts:not(.confirm):hover .a { visibility: hidden; }
  }
  .key {
    display: grid;
    place-items: center;
    width: 24px;
    height: 24px;
    padding: 0;
    border: 0;
    border-radius: 6px;
    background: transparent;
    color: var(--faint);
    cursor: pointer;
  }
  .key:hover { color: var(--fg); }
  .word {
    height: 24px;
    padding: 0 8px;
    border: 0;
    border-radius: 6px;
    background: transparent;
    color: var(--meta);
    font-size: var(--secondary);
    cursor: pointer;
  }
  .word:hover { color: var(--fg); background: var(--sunk); }
  .word.del { color: var(--fail-ink); font-weight: 600; }

  /* The swiped keys: archive on sunk, delete in crimson, sharing what the row uncovers. */
  .under { position: absolute; top: 0; right: 0; bottom: 0; display: flex; }
  .sw { flex: 1; display: grid; place-items: center; min-width: 0; border: 0; background: var(--sunk); color: var(--fg); cursor: pointer; }
  .sw.del { background: var(--crimson); color: #FFFFFF; }
</style>
