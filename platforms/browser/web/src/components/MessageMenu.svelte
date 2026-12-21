<script>
  import { onMount, tick, untrack } from "svelte";
  import { menuT } from "../lib/motion.js";

  // A message's actions (docs/DESIGN.md, Message actions), styled as the app's other menus, at the
  // pointer or the finger, kept inside the window. items: [{ id, label }]. touch: opened by a long
  // press, so its rows are finger-sized.
  let { x = 0, y = 0, items = [], touch = false, onPick = () => {}, onClose = () => {} } = $props();

  let el = $state(null);
  // Placed once per opening (the transcript remounts the menu for each).
  let pos = $state(untrack(() => ({ left: x, top: y })));

  onMount(() => {
    tick().then(() => {
      if (!el) return;
      const r = el.getBoundingClientRect(), m = 8;
      pos = {
        left: Math.max(m, Math.min(x, innerWidth - r.width - m)),
        top: y + r.height + m > innerHeight ? Math.max(m, y - r.height) : y,
      };
      el.querySelector("button")?.focus({ preventScroll: true });
    });
    const away = e => { if (el && !el.contains(e.target)) onClose(); };
    const key = e => {
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        onClose();
      } else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        const list = [...el.querySelectorAll("button")];
        const at = list.indexOf(document.activeElement);
        list[(at + (e.key === "ArrowDown" ? 1 : -1) + list.length) % list.length]?.focus();
      }
    };
    const gone = () => onClose();
    window.addEventListener("pointerdown", away, true);
    window.addEventListener("keydown", key, true);
    window.addEventListener("resize", gone);
    window.addEventListener("scroll", gone, true);
    return () => {
      window.removeEventListener("pointerdown", away, true);
      window.removeEventListener("keydown", key, true);
      window.removeEventListener("resize", gone);
      window.removeEventListener("scroll", gone, true);
    };
  });
</script>

<div class="menu" class:touch role="menu" aria-label="Message actions" bind:this={el}
  style:left="{pos.left}px" style:top="{pos.top}px" transition:menuT={{ origin: "top left" }}>
  {#each items as it (it.id)}
    <button type="button" role="menuitem" class="it" onclick={() => onPick(it)}>{it.label}</button>
  {/each}
</div>

<style>
  .menu {
    position: fixed;
    z-index: 40;
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-width: 200px;
    padding: 4px;
    border-radius: var(--r-box);
    background: var(--float);
    box-shadow: var(--shadow-panel);
  }
  .it {
    display: flex;
    align-items: center;
    height: 34px;
    padding: 0 10px;
    border: 0;
    border-radius: var(--r-row);
    background: transparent;
    color: var(--mute);
    font-size: var(--nav);
    text-align: left;
    white-space: nowrap;
    cursor: pointer;
  }
  .it:hover, .it:focus-visible { background: var(--float-hover); color: var(--fg); outline: none; }
  .touch .it { height: 44px; }
</style>
