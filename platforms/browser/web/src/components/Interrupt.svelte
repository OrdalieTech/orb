<script>
  import { onMount } from "svelte";
  import { orb } from "../lib/store.svelte.js";

  let { tab, ask } = $props();
  let dialog;
  let freeText = $state("");
  let ticked = $state([]);
  let inputEl = $state(null);
  let armedAt = 0;

  let caption = $derived(ask.owner === "permissions" ? "Approval" : ask.owner === "mitosis" ? "Pairing" : "Question");
  let titleLines = $derived((ask.title || "").split("\n"));
  let detail = $derived([...titleLines.slice(1), ask.message || ""].join("\n").trim());
  let keyedChoices = $derived(
    (ask.choices || []).map((choice, i) => {
      const own = /^([a-z]) (.+)/.exec(choice);
      const key = own?.[1] ?? ({ allow: "y", deny: "n" }[choice] || (i < 9 ? String(i + 1) : ""));
      return { key, label: own?.[2] ?? choice, value: choice };
    }),
  );

  onMount(() => {
    armedAt = Date.now() + 800;
    const panel = dialog;
    const previous = document.activeElement;
    panel.showModal();
    // Never let an Enter meant for the prompt activate the first answer.
    if (ask.free && !keyedChoices.length) inputEl.focus();
    else panel.focus();
    return () => {
      panel.close();
      if (document.activeElement === document.body && previous?.isConnected) {
        previous.focus({ preventScroll: true });
      }
    };
  });

  function sendAnswer(value, pickedList) {
    orb.send({ do: "answer", tab: tab.id, value, ticked: pickedList });
  }

  function choose(choice) {
    if (!ask.multi) {
      sendAnswer(choice);
      return;
    }
    if (ticked.includes(choice)) ticked = ticked.filter(x => x !== choice);
    else ticked = [...ticked, choice];
  }

  function submitForm() {
    const trimmed = freeText.trim();
    if (ask.multi) {
      if (ticked.length > 0 || trimmed) sendAnswer(trimmed, ticked);
    } else if (trimmed) {
      sendAnswer(trimmed);
    }
  }

  function onKeyDown(e) {
    if (e.target === inputEl || e.repeat || e.isComposing || e.ctrlKey || e.metaKey || e.altKey ||
        ask.owner === "mitosis" || Date.now() < armedAt) return;
    const hit = keyedChoices.find(c => c.key === e.key);
    if (hit) {
      e.preventDefault();
      choose(hit.value);
    }
  }
</script>

<svelte:window onkeydown={onKeyDown} />

<dialog bind:this={dialog} class="interrupt scroll" aria-labelledby="ask-title" oncancel={e => { e.preventDefault(); sendAnswer(null); }}>
  <div class="poster">
    <div class="request scroll">
      <div class="mast">
        <svg viewBox="0 -10 480 145" preserveAspectRatio="none" role="img" aria-label={caption}>
          <text x="-4" y="100" textLength="484" lengthAdjust="spacingAndGlyphs">{caption.toUpperCase()}</text>
        </svg>
      </div>
      <h2 id="ask-title">{titleLines[0] || ask.message || caption}</h2>
      {#if detail && detail !== (titleLines[0] || ask.message)}
        <p class="detail">{detail}</p>
      {/if}
    </div>
    <div class="answers scroll">
    {#each keyedChoices as item, i (i)}
      {@const selected = ask.multi && ticked.includes(item.value)}
      <button type="button" class="choice" class:primary={i === 0 && !ask.multi && caption === "Question"} aria-pressed={ask.multi ? selected : undefined} onclick={() => choose(item.value)}>
        {#if ask.owner !== "mitosis" && (item.key || ask.multi)}
          <kbd aria-hidden="true">{ask.multi ? (selected ? "✓" : "□") : item.key}</kbd>
        {/if}
        <span>{item.label}</span>
      </button>
    {/each}
  </div>
  {#if ask.free || ask.multi}
    <form onsubmit={e => { e.preventDefault(); submitForm(); }}>
      {#if ask.free}
        <input bind:this={inputEl} bind:value={freeText} placeholder={ask.multi ? "Optional note" : "Type an answer"}
          aria-label={ask.multi ? "Optional note" : "Answer"} autocomplete="off" enterkeyhint="send" />
      {/if}
      <button type="submit" class="btn inverted" disabled={!ticked.length && !freeText.trim()}>
        {ask.multi ? `Confirm (${ticked.length})` : "Send"}
      </button>
    </form>
  {/if}
    <footer>
      <span>{tab.where || ask.owner}</span>
      <button type="button" class="dismiss" onclick={() => sendAnswer(null)}><kbd>Esc</kbd> Dismiss</button>
    </footer>
  </div>
</dialog>

<style>
  .interrupt {
    --ink: #161614;
    --paper: #ff5028;
    --gutter: clamp(16px, 4vw, 36px);
    inset: 0;
    width: 100%; height: 100dvh;
    max-width: none; max-height: none;
    margin: 0;
    padding: var(--sat) 0 var(--sab);
    border: none;
    outline: none;
    background: var(--paper);
    color: var(--ink);
    overflow-wrap: anywhere;
  }
  .interrupt::backdrop { background: var(--paper); }
  .poster {
    display: flex;
    flex-direction: column;
    max-width: 880px;
    margin: auto;
    height: 100%;
    min-height: 270px;
  }
  .request { flex: 1; min-height: 0; overflow: auto; padding: 0 0 12px var(--gutter); }
  .mast {
    display: flex;
    gap: var(--gutter);
    height: min(36vw, 23dvh, 194px);
    margin-block: min(5dvh, 42px) min(3dvh, 28px);
    animation: sweep 300ms var(--ease) both;
  }
  .mast svg { width: 70%; height: 100%; overflow: visible; }
  .mast text { fill: currentColor; font: 700 136px var(--font-mono); letter-spacing: -7px; }
  .mast::after {
    content: '';
    flex: 1;
    margin-top: 1%;
    height: 82%;
    margin-right: var(--gutter);
    background: url('../../../../desktop/intervention.svg') center / contain no-repeat;
  }
  @keyframes sweep { from { clip-path: inset(0 100% 0 0); } to { clip-path: inset(0); } }
  h2 { margin: 0 var(--gutter) 12px 0; font-size: clamp(24px, 4vw, 36px); letter-spacing: -.035em; line-height: 1.15; }
  .detail { margin-right: var(--gutter); white-space: pre-wrap; font-size: 16px; font-weight: 500; }
  .answers { max-height: 42%; overflow: auto; flex: none; }
  .choice, .dismiss, form, footer { display: flex; align-items: center; gap: 12px; }
  .choice, .dismiss, input, form .btn, kbd {
    border: none; border-radius: 0; background: none; color: inherit; box-shadow: none;
  }
  .choice, .dismiss { cursor: pointer; min-height: 48px; font-weight: 600; }
  .choice:not(.primary):not([aria-pressed=true]) { background: #1414120d; }
  .choice + .choice { margin-top: 2px; }
  .choice {
    width: 100%; padding: 14px var(--gutter); text-align: left; font-size: 16px;
    transition: background-color 100ms, color 100ms;
  }
  .choice span { min-width: 0; }
  kbd { min-width: 24px; padding: 0; font: inherit; }
  .choice.primary, .choice[aria-pressed=true], form .btn { background: var(--ink); color: var(--paper); }
  .interrupt :focus-visible { outline: 2px solid currentColor; outline-offset: -4px; }
  form, footer { margin: 12px var(--gutter) 0; }
  input { flex: 1; min-width: 0; padding: 12px; background: #1414121c; font-size: 16px; }
  input::placeholder { color: var(--ink); opacity: .8; }
  form .btn { min-height: 46px; margin-left: auto; padding: 0 16px; }
  footer { margin-bottom: min(2dvh, 16px); justify-content: space-between; font-weight: 600; }
  footer span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .dismiss { flex: none; padding: 0; }
  @media (hover: hover) {
    .choice:not(.primary):not([aria-pressed=true]):hover, .dismiss:hover { background: #1414121c; }
  }
  @media (pointer: coarse) { .dismiss kbd { display: none; } }
  @media (max-height: 480px) {
    .mast { height: 12dvh; margin-block: 10px; max-width: 250px; }
    h2 { font-size: 19px; }
    footer, form { margin-block: 0; }
    .answers { max-height: 32%; }
  }
</style>
