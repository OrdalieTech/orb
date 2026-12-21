<script>
  import { onMount, tick } from "svelte";
  import { orb } from "../lib/store.svelte.js";
  import { reduced } from "../lib/motion.js";
  import { named } from "../lib/utils.js";

  // The full-screen vermilion takeover: the one full-colour surface. It wipes in from the top;
  // a choice flashes its row inverted for 100 ms and the page wipes away downward; esc leaves the
  // same way without the flash and keeps the question for later.
  let { tab, ask } = $props();
  let dialog;
  let freeText = $state("");
  let typing = $state(false);
  let ticked = $state([]);
  let inputEl = $state(null);
  let flashing = $state(-1);
  let leaving = $state(false);
  let armedAt = 0;

  const CARDS = {
    permissions: { kanji: "許可", word: "Approval" },
    mitosis: { kanji: "接続", word: "Pairing" },
    questions: { kanji: "質問", word: "Question" },
  };
  let card = $derived(CARDS[ask.owner] || CARDS.questions);
  let titleLines = $derived((ask.title || "").split("\n"));
  let question = $derived(titleLines[0] || ask.message || card.word);
  let detail = $derived([...titleLines.slice(1), ask.message || ""].join("\n").trim());
  let showDetail = $derived(!!detail && detail !== question);
  let keyedChoices = $derived(
    (ask.choices || []).map((choice, i) => {
      const own = /^([a-z]) (.+)/.exec(choice);
      const key = own?.[1] ?? ({ allow: "y", deny: "n" }[choice] || (i < 9 ? String(i + 1) : ""));
      return { key, label: own?.[2] ?? choice, value: choice };
    }),
  );
  let numbered = $derived(keyedChoices.filter(c => /^[1-9]$/.test(c.key)));
  let keyRange = $derived(numbered.length > 1 ? [numbered[0].key, numbered[numbered.length - 1].key] : numbered.length ? [numbered[0].key] : []);
  let machine = $derived(orb.getMachine(tab.peer));
  let entry = $derived((orb.home.entries || []).find(e => e.tab === tab.id) || null);
  let where = $derived(entry?.where || (machine?.self ? machine.name || "this tab" : machine?.name || tab.where || ""));
  let canType = $derived(!!ask.free && ask.owner !== "mitosis");

  onMount(() => {
    armedAt = Date.now() + 500;
    const panel = dialog;
    const previous = document.activeElement;
    panel.showModal();
    // Never let an Enter meant for the prompt activate the first answer.
    if (ask.free && !keyedChoices.length) {
      typing = true;
      tick().then(() => inputEl?.focus());
    } else panel.focus();
    return () => {
      panel.close();
      if (document.activeElement === document.body && previous?.isConnected) {
        previous.focus({ preventScroll: true });
      }
    };
  });

  const wait = ms => new Promise(r => setTimeout(r, ms));

  async function leave(after, flashIndex = -1) {
    if (leaving) return;
    if (reduced()) {
      after();
      return;
    }
    if (flashIndex >= 0) {
      flashing = flashIndex;
      await wait(100);
    }
    leaving = true;
    await wait(200);
    after();
  }

  function sendAnswer(value, pickedList) {
    orb.send({ do: "answer", tab: tab.id, value, ticked: pickedList });
  }

  function choose(choice, index) {
    if (!ask.multi) {
      leave(() => sendAnswer(choice), index);
      return;
    }
    if (ticked.includes(choice)) ticked = ticked.filter(x => x !== choice);
    else ticked = [...ticked, choice];
  }

  function later() {
    if (ask.owner === "mitosis") {
      leave(() => sendAnswer(null));
      return;
    }
    leave(() => orb.deferAsk(tab.id, ask.id));
  }

  function submitForm() {
    const trimmed = freeText.trim();
    if (ask.multi) {
      if (ticked.length > 0 || trimmed) leave(() => sendAnswer(trimmed, ticked));
    } else if (trimmed) {
      leave(() => sendAnswer(trimmed));
    }
  }

  async function startTyping() {
    typing = true;
    await tick();
    inputEl?.focus();
  }

  function onKeyDown(e) {
    if (e.isComposing || leaving) return;
    if (e.key === "Escape") {
      e.preventDefault();
      if (e.target === inputEl && freeText) {
        freeText = "";
        return;
      }
      later();
      return;
    }
    if (e.target === inputEl || e.repeat || e.ctrlKey || e.metaKey || e.altKey || ask.owner === "mitosis" || Date.now() < armedAt) return;
    if (e.key === "Tab" && canType) {
      e.preventDefault();
      startTyping();
      return;
    }
    const i = keyedChoices.findIndex(c => c.key === e.key);
    if (i >= 0) {
      e.preventDefault();
      choose(keyedChoices[i].value, i);
    }
  }
</script>

<svelte:window onkeydown={onKeyDown} />

<dialog
  bind:this={dialog}
  class="ask"
  class:leaving
  class:still={reduced()}
  aria-labelledby="ask-q"
  oncancel={e => e.preventDefault()}
>
  <div class="page scroll">
    <div class="in">
      <div class="card">
        <span class="kanji">{card.kanji}</span>
        <span class="word">{card.word}</span>
      </div>
      <span class="src">
        <span class="dev"></span>
        <span>{[where, named(tab.title)].filter(Boolean).join(" · ")}</span>
      </span>
      <h2 id="ask-q">{question}</h2>
      {#if showDetail}
        <pre class="detail">{detail}</pre>
      {/if}
      {#if keyedChoices.length}
        <div class="choices">
          {#each keyedChoices as item, i (i)}
            {@const picked = ask.multi && ticked.includes(item.value)}
            <button
              type="button"
              class="choice"
              class:suggested={i === 0 && !ask.multi && ask.owner !== "mitosis"}
              class:picked
              class:flash={flashing === i}
              aria-pressed={ask.multi ? picked : undefined}
              onclick={() => choose(item.value, i)}
            >
              {#if ask.owner !== "mitosis" && (item.key || ask.multi)}
                <span class="key" aria-hidden="true">{ask.multi ? (picked ? "✓" : item.key || "") : item.key}</span>
              {/if}
              <span class="label">{item.label}</span>
            </button>
          {/each}
        </div>
      {/if}
      {#if typing || ask.multi}
        <form class="reply" onsubmit={e => { e.preventDefault(); submitForm(); }}>
          {#if ask.free}
            <input bind:this={inputEl} bind:value={freeText} placeholder={ask.multi ? "Add a note" : "Type a reply"}
              aria-label={ask.multi ? "Note" : "Reply"} autocomplete="off" enterkeyhint="send" />
          {/if}
          <button type="submit" class="go" disabled={!ticked.length && !freeText.trim()}>
            {ask.multi ? `Confirm ${ticked.length}` : "Send"}
          </button>
        </form>
      {/if}
    </div>
  </div>
  <footer class="keys">
    {#if keyRange.length && ask.owner !== "mitosis"}
      <span><span class="key">{keyRange[0]}</span>{#if keyRange[1]}–<span class="key">{keyRange[1]}</span>{/if}answer</span>
    {/if}
    {#if canType && !typing}
      <button type="button" class="kb" onclick={startTyping}><span class="key">tab</span>type a reply</button>
    {/if}
    <button type="button" class="kb" onclick={later}><span class="key">esc</span>{ask.owner === "mitosis" ? "dismiss" : "later"}</button>
  </footer>
</dialog>

<style>
  .ask {
    position: fixed;
    inset: 0;
    width: 100%;
    height: 100dvh;
    max-width: none;
    max-height: none;
    margin: 0;
    padding: var(--sat) 0 var(--sab);
    border: none;
    outline: none;
    background: var(--rupture);
    color: #FFFFFF;
    display: grid;
    grid-template-rows: minmax(0, 1fr) auto;
    overflow-wrap: anywhere;
    /* Enters as a vermilion wipe from the top over 260 ms with the drawer curve. */
    animation: wipe-in 260ms var(--ease-drawer) both;
  }
  .ask::backdrop { background: transparent; }
  .ask.leaving { animation: wipe-out 200ms var(--ease-in) forwards; }
  @keyframes wipe-in { from { clip-path: inset(0 0 100% 0); } to { clip-path: inset(0); } }
  @keyframes wipe-out { from { clip-path: inset(0); } to { clip-path: inset(100% 0 0 0); } }
  /* Content fades in over the last 120 ms of the wipe. */
  .in { animation: fade-in 120ms var(--ease-out) 140ms both; }
  .still, .still .in { animation: none; }
  .page { min-height: 0; overflow-y: auto; }
  .in {
    width: min(620px, calc(100% - 40px));
    margin: 0 auto;
    padding: max(64px, 10dvh) 0 32px;
    display: flex;
    flex-direction: column;
    gap: 22px;
  }
  .card { display: flex; align-items: flex-end; gap: 16px; }
  .card .kanji {
    display: inline-block;
    font-size: 76px;
    line-height: 0.9;
    transform: scaleX(0.8);
    transform-origin: left bottom;
    margin-right: -0.4em;
  }
  .card .word { font-size: 17px; padding-bottom: 7px; color: rgba(255, 255, 255, 0.92); }
  .src { display: inline-flex; align-items: center; gap: 9px; font-size: 14px; color: rgba(255, 255, 255, 0.9); }
  .src .dev { --u: #FFFFFF; align-self: flex-start; margin-top: 6px; }
  h2 { font-size: 26px; font-weight: 600; line-height: 1.3; }
  .detail {
    margin: 0;
    padding: 12px 14px;
    border-radius: var(--r-row);
    background: color-mix(in srgb, #000000 18%, var(--rupture));
    font: 13.5px/1.6 var(--font-mono);
    white-space: pre-wrap;
    word-break: break-word;
  }
  .choices { display: flex; flex-direction: column; gap: 4px; }
  .choice {
    display: flex;
    align-items: center;
    gap: 14px;
    width: 100%;
    min-height: 52px;
    padding: 0 14px;
    border: 0;
    border-radius: var(--r-bubble);
    background: color-mix(in srgb, #FFFFFF 13%, var(--rupture));
    color: #FFFFFF;
    font-size: 16px;
    text-align: left;
    cursor: pointer;
    transition: background-color var(--t-fast) var(--ease-out), transform 100ms var(--ease-out);
  }
  .choice:active { transform: scale(0.97); }
  .choice .label { min-width: 0; }
  .choice .key { background: rgba(0, 0, 0, 0.2); color: #FFFFFF; }
  .choice.suggested, .choice.picked { background: #FFFFFF; color: var(--rupture); font-weight: 600; }
  .choice.suggested .key, .choice.picked .key { background: var(--rupture); color: #FFFFFF; }
  /* Choosing flashes the row inverted for 100 ms. */
  .choice.flash { background: #111111 !important; color: #FFFFFF !important; }
  @media (hover: hover) {
    .choice:not(.suggested):not(.picked):hover { background: color-mix(in srgb, #FFFFFF 22%, var(--rupture)); }
  }
  .reply { display: flex; gap: 4px; }
  .reply input {
    flex: 1;
    min-width: 0;
    height: 48px;
    padding: 0 14px;
    border: 0;
    border-radius: var(--r-bubble);
    outline: none;
    background: color-mix(in srgb, #000000 18%, var(--rupture));
    color: #FFFFFF;
    font-size: 16px;
  }
  .reply input::placeholder { color: rgba(255, 255, 255, 0.78); }
  .go {
    height: 48px;
    padding: 0 18px;
    border: 0;
    border-radius: var(--r-bubble);
    background: #FFFFFF;
    color: var(--rupture);
    font-size: 15px;
    font-weight: 600;
    cursor: pointer;
  }
  .keys {
    display: flex;
    justify-content: flex-end;
    flex-wrap: wrap;
    gap: 18px;
    padding: 0 28px 22px;
    font-size: var(--secondary);
    color: rgba(255, 255, 255, 0.88);
  }
  .keys > span, .kb { display: inline-flex; align-items: center; gap: 7px; }
  .kb { padding: 0; border: 0; background: none; color: inherit; cursor: pointer; }
  .kb:hover { color: #FFFFFF; }
  .keys .key { background: rgba(0, 0, 0, 0.2); color: #FFFFFF; }
  .ask :focus-visible { outline: 2px solid #FFFFFF; outline-offset: 2px; }
  @media (max-width: 799px) {
    .in { padding-top: 40px; gap: 18px; }
    .card .kanji { font-size: 64px; }
    h2 { font-size: 24px; }
    .keys { justify-content: flex-start; padding: 0 20px 18px; }
  }
  /* Short windows (a phone on its side): less air above, so the choices show without a scroll. */
  @media (max-height: 560px) {
    .in { padding-top: 24px; gap: 14px; }
    .card .kanji { font-size: 52px; }
    h2 { font-size: 22px; }
  }
  /* Touch has no keys: the hints go, the buttons stay. */
  @media (pointer: coarse) {
    .keys > span, .keys .key { display: none; }
    .kb { min-height: 44px; padding: 0 16px; border-radius: var(--r-bubble); background: rgba(0, 0, 0, 0.16); font-size: 15px; }
    .keys { gap: 4px; }
  }
</style>
