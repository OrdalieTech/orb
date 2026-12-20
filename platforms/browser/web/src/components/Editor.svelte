<script module>
  // plaintext-only keeps pasted and dropped formatting out; older engines fall back to true and
  // the paste and format handlers below do the same job.
  const PLAIN = typeof document !== "undefined" && (() => {
    const probe = document.createElement("div");
    try {
      probe.contentEditable = "plaintext-only";
    } catch {
      return false;
    }
    return probe.contentEditable === "plaintext-only";
  })();
</script>

<script>
  import { onMount } from "svelte";
  import { autoIndent, closeBracket, continueList, indentLines, inListItem, insertIndent, markdownLines, taskLine, toggleTask } from "../lib/editor.js";

  // The text is the model; the DOM mirrors it one <div> per line. The browser performs plain
  // typing itself (so IME, autocorrect and spellcheck work), then the line is read back and
  // restyled; Enter, Tab, paste, cut and undo go through the model. Undo is the editor's own
  // because restyling rewrites lines the browser's history points into.
  let { text = "", mode = "md", unit = "  ", caret = null, autofocus = false, placeholder = "", label = "", onchange = null, head = null } = $props();

  let scroller = $state(null);
  let root = $state(null);
  let focused = $state(false);
  let empty = $state(true);
  let kbInset = $state(0);
  let count = $state(1);
  const touch = typeof matchMedia !== "undefined" && matchMedia("(pointer: coarse)").matches;

  let model = "";
  let starts = [0];
  let composing = false;
  let before = null;
  let undos = [];
  let redos = [];
  let lastKind = "";
  let lastAt = 0;

  const describe = t => mode === "md"
    ? markdownLines(t)
    : t.split("\n").map(line => ({ cls: "", parts: line ? [{ t: line, c: "" }] : [] }));
  const cls = d => (d.cls ? `ln ${d.cls}` : "ln");

  function same(el, d) {
    if (el.nodeName !== "DIV" || el.className !== cls(d)) return false;
    const kids = el.childNodes;
    if (!d.parts.length) return kids.length === 1 && kids[0].nodeName === "BR";
    if (kids.length !== d.parts.length) return false;
    return d.parts.every((p, i) => {
      const k = kids[i];
      return p.c
        ? k.nodeName === "SPAN" && k.className === p.c && k.childNodes.length === 1 && k.firstChild.nodeType === 3 && k.firstChild.data === p.t
        : k.nodeType === 3 && k.data === p.t;
    });
  }

  function build(el, d) {
    el.className = cls(d);
    el.replaceChildren(...(d.parts.length
      ? d.parts.map(p => {
        if (!p.c) return document.createTextNode(p.t);
        const span = document.createElement("span");
        span.className = p.c;
        span.textContent = p.t;
        return span;
      })
      : [document.createElement("br")]));
  }

  // Rewrite only the lines between the unchanged head and tail; true when the DOM moved.
  function render() {
    const lines = describe(model);
    const kids = [...root.childNodes];
    let p = 0;
    while (p < lines.length && p < kids.length && same(kids[p], lines[p])) p++;
    let s = 0;
    while (s < lines.length - p && s < kids.length - p && same(kids[kids.length - 1 - s], lines[lines.length - 1 - s])) s++;
    const old = kids.slice(p, kids.length - s);
    const anchor = kids[kids.length - s] || null;
    let touched = false;
    lines.slice(p, lines.length - s).forEach((d, i) => {
      const el = old[i];
      if (el?.nodeName === "DIV") {
        if (!same(el, d)) {
          build(el, d);
          touched = true;
        }
        old[i] = null;
        return;
      }
      const line = document.createElement("div");
      build(line, d);
      root.insertBefore(line, el || anchor);
      touched = true;
    });
    for (const el of old) {
      if (el) {
        el.remove();
        touched = true;
      }
    }
    starts = [0];
    for (let i = model.indexOf("\n"); i >= 0; i = model.indexOf("\n", i + 1)) starts.push(i + 1);
    empty = !model;
    count = starts.length;
    return touched;
  }

  // The text and selection as native editing left them, whatever shape the DOM took.
  function readDom() {
    const sel = getSelection();
    const pts = sel.rangeCount && root.contains(sel.anchorNode) && root.contains(sel.focusNode)
      ? [[sel.anchorNode, sel.anchorOffset], [sel.focusNode, sel.focusOffset]] : [];
    const at = [-1, -1];
    let out = "";
    let lines = 0;
    const mark = (node, off) => pts.forEach(([n, o], i) => { if (at[i] < 0 && n === node && o === off) at[i] = out.length; });
    const textNode = c => {
      pts.forEach(([n, o], i) => { if (at[i] < 0 && n === c) at[i] = out.length + Math.min(o, c.data.length); });
      out += c.data;
    };
    const line = () => { if (lines++) out += "\n"; };
    const walk = el => {
      el.childNodes.forEach((c, i) => {
        mark(el, i);
        if (c.nodeType === 3) textNode(c);
        else if (c.nodeName === "BR") { if (c.nextSibling) line(); }
        else if (c.nodeName === "DIV" || c.nodeName === "P") { line(); walk(c); }
        else walk(c);
      });
      mark(el, el.childNodes.length);
    };
    let loose = false;
    root.childNodes.forEach((c, i) => {
      mark(root, i);
      if (c.nodeName === "DIV" || c.nodeName === "P") {
        loose = false;
        line();
        walk(c);
      } else if (c.nodeName === "BR") {
        if (!loose) line();
        loose = false;
      } else {
        if (!loose) line();
        loose = true;
        if (c.nodeType === 3) textNode(c);
        else walk(c);
      }
    });
    mark(root, root.childNodes.length);
    const [a, f] = at;
    return { text: out, start: Math.min(a, f), end: Math.max(a, f), found: a >= 0 && f >= 0 };
  }

  // DOM point to text offset, for a DOM that mirrors the text line for line.
  function offsetOf(node, off) {
    if (node === root) return off >= starts.length ? model.length : starts[off];
    let el = node;
    while (el && el.parentNode !== root) el = el.parentNode;
    if (!el) return 0;
    const i = Array.prototype.indexOf.call(root.childNodes, el);
    const range = document.createRange();
    range.setStart(el, 0);
    range.setEnd(node, off);
    const lineEnd = i + 1 < starts.length ? starts[i + 1] - 1 : model.length;
    return Math.min(starts[i] + range.toString().length, lineEnd);
  }

  function selection() {
    const sel = getSelection();
    if (!root || !sel.rangeCount || !root.contains(sel.anchorNode)) return [model.length, model.length];
    const a = offsetOf(sel.anchorNode, sel.anchorOffset);
    const f = offsetOf(sel.focusNode, sel.focusOffset);
    return a <= f ? [a, f] : [f, a];
  }

  function pointAt(pos) {
    let lo = 0;
    let hi = starts.length - 1;
    while (lo < hi) {
      const mid = (lo + hi + 1) >> 1;
      if (starts[mid] <= pos) lo = mid;
      else hi = mid - 1;
    }
    const line = root.childNodes[lo];
    if (!line) return [root, 0];
    let col = pos - starts[lo];
    const walker = document.createTreeWalker(line, NodeFilter.SHOW_TEXT);
    let last = null;
    for (let n = walker.nextNode(); n; n = walker.nextNode()) {
      if (col <= n.data.length) return [n, col];
      col -= n.data.length;
      last = n;
    }
    return last ? [last, last.data.length] : [line, 0];
  }

  function select(start, end = start) {
    const clamp = v => Math.max(0, Math.min(model.length, v));
    const [a, ao] = pointAt(clamp(start));
    const [f, fo] = pointAt(clamp(end));
    getSelection().setBaseAndExtent(a, ao, f, fo);
  }

  // Keep the caret clear of the pane's edges (and of the touch keys) after a programmatic edit.
  function reveal() {
    const sel = getSelection();
    if (!scroller || !sel.rangeCount) return;
    let el = sel.focusNode;
    while (el && el.parentNode !== root) el = el.parentNode;
    if (!el?.getBoundingClientRect) return;
    const r = el.getBoundingClientRect();
    const box = scroller.getBoundingClientRect();
    const pad = touch ? 72 : 24;
    if (r.bottom > box.bottom - pad) scroller.scrollTop += Math.min(r.bottom - box.bottom + pad, r.top - box.top - 8);
    else if (r.top < box.top + 8) scroller.scrollTop -= box.top + 8 - r.top;
  }

  const changed = () => onchange?.(model);

  function remember(kind, prev) {
    const now = Date.now();
    const typing = kind === "insertText" || kind.startsWith("delete");
    if (typing && kind === lastKind && now - lastAt < 1200) {
      lastAt = now;
      return;
    }
    undos.push(prev);
    if (undos.length > 300) undos.shift();
    redos = [];
    lastKind = kind;
    lastAt = now;
  }

  function apply(edit, kind = "edit") {
    if (!edit) return false;
    const [s, e] = selection();
    remember(kind, { text: model, start: s, end: e });
    model = model.slice(0, edit.from) + edit.insert + model.slice(edit.to);
    render();
    if (document.activeElement === root) {
      if (edit.start !== undefined) select(edit.start, edit.end);
      else select(s, e);
      reveal();
    }
    changed();
    return true;
  }

  function restore(from, to) {
    const snap = from.pop();
    if (!snap) return;
    const [s, e] = selection();
    to.push({ text: model, start: s, end: e });
    model = snap.text;
    render();
    select(snap.start, snap.end);
    reveal();
    lastKind = "";
    changed();
  }
  const undo = () => restore(undos, redos);
  const redo = () => restore(redos, undos);

  // Read back what the browser typed, restyle the lines it touched.
  function sync() {
    const prev = before;
    before = null;
    const now = readDom();
    if (now.text === model) {
      if (render() && now.found) select(now.start, now.end);
      return;
    }
    remember(prev?.kind || "edit", prev || { text: model, start: now.start, end: now.end });
    model = now.text;
    if (render() && now.found) select(now.start, now.end);
    changed();
  }

  function enter(plain) {
    const [s, e] = selection();
    const smart = plain ? null : mode === "md" ? continueList(model, s, e) : autoIndent(model, s, e, unit);
    apply(smart || { from: s, to: e, insert: "\n", start: s + 1, end: s + 1 }, "enter");
  }

  function indent(out) {
    const [s, e] = selection();
    const lines = model.slice(s, e).includes("\n");
    if (out || lines || (mode === "md" && inListItem(model, s))) return apply(indentLines(model, s, e, unit, out), "indent");
    return apply(insertIndent(s, e, unit), "indent");
  }

  function type(str) {
    const [s, e] = selection();
    apply({ from: s, to: e, insert: str, start: s + str.length, end: s + str.length }, "key");
  }

  function move(step) {
    const [s, e] = selection();
    const to = s !== e ? (step < 0 ? s : e) : s + step;
    select(to);
    reveal();
  }

  function onkeydown(e) {
    if (e.isComposing || e.keyCode === 229) return;
    const mod = (e.metaKey || e.ctrlKey) && !e.altKey;
    const key = e.key.toLowerCase();
    if (mod && key === "z") {
      e.preventDefault();
      if (e.shiftKey) redo();
      else undo();
    } else if (e.ctrlKey && !e.metaKey && !e.altKey && key === "y") {
      e.preventDefault();
      redo();
    } else if (e.key === "Tab" && !e.metaKey && !e.ctrlKey && !e.altKey) {
      e.preventDefault();
      indent(e.shiftKey);
    } else if (e.key === "Enter" && !e.metaKey && !e.ctrlKey && !e.altKey) {
      e.preventDefault();
      enter(e.shiftKey);
    }
  }

  function onbeforeinput(e) {
    const t = e.inputType;
    if (t === "historyUndo" || t === "historyRedo") {
      e.preventDefault();
      if (t === "historyUndo") undo();
      else redo();
      return;
    }
    if (t.startsWith("format")) {
      e.preventDefault();
      return;
    }
    if (composing || e.isComposing) return;
    if (t === "insertParagraph" || t === "insertLineBreak") {
      e.preventDefault();
      enter(t === "insertLineBreak");
      return;
    }
    if (t === "insertFromDrop") {
      e.preventDefault();
      const data = (e.dataTransfer?.getData("text/plain") || "").replace(/\r\n?/g, "\n");
      const target = e.getTargetRanges?.()[0];
      const at = target ? offsetOf(target.startContainer, target.startOffset) : selection()[0];
      root.focus({ preventScroll: true });
      apply({ from: at, to: at, insert: data, start: at, end: at + data.length }, "paste");
      return;
    }
    const [s, end] = selection();
    if (t === "insertText" && mode === "code") {
      const outdent = closeBracket(model, s, end, e.data, unit);
      if (outdent) {
        e.preventDefault();
        apply(outdent, "insertText");
        return;
      }
    }
    before = { text: model, start: s, end, kind: t };
  }

  function oninput(e) {
    if (composing || e.isComposing) return;
    sync();
  }

  function oncompositionstart() {
    const [s, e] = selection();
    before = { text: model, start: s, end: e, kind: "insertText" };
    composing = true;
  }

  function oncompositionend() {
    composing = false;
    sync();
  }

  // Pasted text arrives as plain text, one undo step.
  function onpaste(e) {
    e.preventDefault();
    const data = (e.clipboardData?.getData("text/plain") || "").replace(/\r\n?/g, "\n");
    const [s, end] = selection();
    apply({ from: s, to: end, insert: data, start: s + data.length, end: s + data.length }, "paste");
  }

  function oncopy(e) {
    const [s, end] = selection();
    if (s === end) return;
    e.preventDefault();
    e.clipboardData.setData("text/plain", model.slice(s, end));
  }

  function oncut(e) {
    oncopy(e);
    if (!e.defaultPrevented) return;
    const [s, end] = selection();
    apply({ from: s, to: end, insert: "", start: s, end: s }, "cut");
  }

  // A tap on a task box ticks it without moving the caret or raising the keyboard.
  function tick(e) {
    const box = e.target.closest?.(".box");
    if (!box) return false;
    e.preventDefault();
    const i = Array.prototype.indexOf.call(root.childNodes, box.parentNode);
    if (i >= 0) apply(toggleTask(model, starts[i]), "tick");
    return true;
  }

  // The pane asks for these: focus at a place, the caret to remember, and a reload from disk.
  export function focus(start = null, end = start) {
    root?.focus({ preventScroll: true });
    if (start !== null) select(start, end);
  }
  // The pane is already detached when it asks on leaving, so the caret is followed as it moves.
  let last = { start: 0, end: 0, top: 0 };
  function follow() {
    if (!root || document.activeElement !== root) return;
    const [start, end] = selection();
    last = { start, end, top: scroller?.scrollTop || 0 };
  }
  export function caretState() {
    return { ...last, top: last.top };
  }
  export function replace(next) {
    if (next === model) return;
    const [s, e] = selection();
    remember("reload", { text: model, start: s, end: e });
    model = next;
    render();
    if (document.activeElement === root) select(Math.min(s, model.length));
  }

  onMount(() => {
    model = text;
    render();
    if (caret) last = { start: caret.start ?? 0, end: caret.end ?? caret.start ?? 0, top: caret.top || 0 };
    document.addEventListener("selectionchange", follow);
    if (caret?.top) scroller.scrollTop = caret.top;
    if (autofocus) {
      // After any dialog that is closing hands focus back to where it came from.
      requestAnimationFrame(() => {
        root.focus({ preventScroll: true });
        select(caret?.start ?? 0, caret?.end ?? caret?.start ?? 0);
        if (!caret?.top) reveal();
      });
    }
    return () => document.removeEventListener("selectionchange", follow);
  });

  // The touch keys ride on top of the on-screen keyboard.
  $effect(() => {
    const vv = window.visualViewport;
    if (!touch || !vv) return;
    const place = () => (kbInset = Math.max(0, Math.round(window.innerHeight - vv.height - vv.offsetTop)));
    vv.addEventListener("resize", place);
    vv.addEventListener("scroll", place);
    place();
    return () => {
      vv.removeEventListener("resize", place);
      vv.removeEventListener("scroll", place);
    };
  });

  let digits = $derived(Math.max(2, String(count).length));
</script>

<div class="scroller scroll" class:keys-up={touch && focused} bind:this={scroller} onscroll={() => (last.top = scroller.scrollTop)}>
  <div class="col" class:code={mode === "code"}>
    {@render head?.()}
    <div class="body">
      {#if empty && placeholder}<div class="ph" aria-hidden="true">{placeholder}</div>{/if}
      <!-- svelte-ignore a11y_no_static_element_interactions -->
      <div
        bind:this={root}
        class="file-ed {mode}"
        style:--gw="{digits + 1}ch"
        contenteditable={PLAIN ? "plaintext-only" : "true"}
        role="textbox"
        tabindex="0"
        aria-multiline="true"
        aria-label={label}
        spellcheck={mode === "md"}
        autocapitalize={mode === "md" ? "sentences" : "off"}
        autocorrect={mode === "md" ? "on" : "off"}
        translate="no"
        {onkeydown}
        {onbeforeinput}
        {oninput}
        {oncompositionstart}
        {oncompositionend}
        {onpaste}
        {oncopy}
        {oncut}
        onfocus={() => (focused = true)}
        onblur={() => (focused = false)}
        onmousedown={e => { if (e.target.closest?.(".box")) e.preventDefault(); }}
        onclick={tick}
        ontouchend={tick}
        ondragover={e => e.dataTransfer && (e.dataTransfer.dropEffect = "copy")}
      ></div>
    </div>
  </div>
</div>

{#if touch && focused}
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="keys" role="toolbar" tabindex="-1" aria-label="Editing keys" style:bottom="{kbInset}px"
    onpointerdown={e => e.preventDefault()} onmousedown={e => e.preventDefault()}>
    <button type="button" class="key-btn" onclick={() => indent(false)} aria-label="Indent">⇥</button>
    <button type="button" class="key-btn" onclick={() => indent(true)} aria-label="Outdent">⇧⇥</button>
    <button type="button" class="key-btn" onclick={() => type("#")}>#</button>
    <button type="button" class="key-btn" onclick={() => type("-")}>-</button>
    <button type="button" class="key-btn" onclick={() => type("`")}>`</button>
    <button type="button" class="key-btn" onclick={() => { const [s, e] = selection(); apply(taskLine(model, s, e), "task"); }} aria-label="Task">[ ]</button>
    <button type="button" class="key-btn" onclick={() => move(-1)} aria-label="Left">←</button>
    <button type="button" class="key-btn" onclick={() => move(1)} aria-label="Right">→</button>
    <button type="button" class="key-btn done" onclick={() => root.blur()}>done</button>
  </div>
{/if}

<style>
  .scroller {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    overscroll-behavior: contain;
  }
  .scroller.keys-up { padding-bottom: 56px; }
  .col {
    width: min(var(--col), 100%);
    margin: 0 auto;
    padding: 28px 24px 40vh;
  }
  .col.code { width: 100%; padding: 16px 20px 40vh 12px; }
  .body { position: relative; }
  .file-ed {
    min-height: 60vh;
    outline: none;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    caret-color: var(--fg);
    color: var(--fg);
  }
  .ph {
    position: absolute;
    top: 0;
    left: 0;
    color: var(--faint);
    font: 400 var(--message)/1.65 var(--font-human);
    pointer-events: none;
  }

  /* Markdown: Orb Sans with light live styling. */
  .file-ed.md { font: 400 var(--message)/1.65 var(--font-human); }
  .file-ed.md :global(.h1) { font-size: 24px; font-weight: 600; line-height: 1.35; padding: 6px 0 4px; }
  .file-ed.md :global(.h2) { font-size: 19px; font-weight: 600; line-height: 1.4; padding: 6px 0 2px; }
  .file-ed.md :global(.h3) { font-size: 16.5px; font-weight: 600; line-height: 1.45; padding: 4px 0 0; }
  .file-ed.md :global(.h4), .file-ed.md :global(.h5), .file-ed.md :global(.h6) { font-weight: 600; }
  .file-ed.md :global(.mk) { color: var(--faint); font-weight: 400; }
  .file-ed.md :global(.ln:not(.h1, .h2, .h3, .h4, .h5, .h6, .fence) > .mk) { font: 400 13px/1 var(--font-mono); }
  .file-ed.md :global(.code), .file-ed.md :global(.tick) {
    font-family: var(--font-mono);
    font-size: 0.88em;
    background: var(--recessed);
  }
  .file-ed.md :global(.tick) { color: var(--faint); }
  .file-ed.md :global(.code + .tick) { border-radius: 0 var(--r) var(--r) 0; padding-right: 2px; }
  .file-ed.md :global(.tick:has(+ .code)) { border-radius: var(--r) 0 0 var(--r); padding-left: 2px; }
  .file-ed.md :global(.box) {
    font: 600 13px/1 var(--font-mono);
    color: var(--meta);
    cursor: pointer;
  }
  .file-ed.md :global(.box.on) { color: var(--fg); }
  .file-ed.md :global(.done) { color: var(--meta); }
  .file-ed.md :global(.fence), .file-ed.md :global(.cb) { font: 400 13.5px/1.6 var(--font-mono); }
  .file-ed.md :global(.cb) { color: var(--mute); }

  /* Code: Term Curly 13 with line numbers in faint. */
  .file-ed.code {
    font: 400 13px/1.6 var(--font-mono);
    tab-size: 4;
    counter-reset: ln;
  }
  .file-ed.code :global(.ln) {
    position: relative;
    padding-left: calc(var(--gw) + 16px);
    counter-increment: ln;
  }
  .file-ed.code :global(.ln)::before {
    content: counter(ln);
    position: absolute;
    left: 0;
    width: var(--gw);
    text-align: right;
    color: var(--faint);
    font-variant-numeric: tabular-nums;
    user-select: none;
    pointer-events: none;
  }

  /* One row of keys above the on-screen keyboard. */
  .keys {
    position: fixed;
    left: 0;
    right: 0;
    z-index: 30;
    display: flex;
    gap: 5px;
    padding: 6px 6px calc(6px + var(--sab));
    background: var(--float);
  }
  .key-btn {
    flex: 1 1 0;
    min-width: 0;
    height: 36px;
    padding: 0;
    border: 0;
    border-radius: var(--r);
    background: var(--recessed);
    color: var(--mute);
    font: 600 14px/1 var(--font-mono);
    cursor: pointer;
  }
  .key-btn.done { flex-grow: 1.6; font: 500 var(--ui)/1 var(--font-human); color: var(--fg); }
  @media (max-width: 799px) {
    .col { padding: 18px 16px 40vh; }
    .col.code { padding: 12px 12px 40vh 4px; }
  }
</style>
