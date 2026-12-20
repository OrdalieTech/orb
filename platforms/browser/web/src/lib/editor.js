// Pure text operations behind the file editor: names for new files, list continuation,
// indentation, task boxes and the markdown line styles. An edit is one replacement,
// { from, to, insert, start, end }, so the editor applies it as a single undo step; start and end
// are the selection afterwards (absent: the editor keeps the selection where it was).

const LIST = /^([ \t]*)(?:([-*+])|(\d{1,9})([.)]))([ \t]+)/;
const TASK = /^([ \t]*(?:[-*+]|\d{1,9}[.)])[ \t]+)\[([ xX])\]/;

function ext(name) {
  const m = /\.([^./]+)$/.exec(name || "");
  return m ? m[1].toLowerCase() : "";
}

export function joinPath(dir, name) {
  if (!dir) return name;
  return dir.endsWith("/") ? dir + name : `${dir}/${name}`;
}

export function dirOf(path) {
  const at = (path || "").lastIndexOf("/");
  return at < 0 ? "" : at === 0 ? "/" : path.slice(0, at);
}

/** Markdown and plain text edit as prose; everything else edits as code. */
export function fileMode(name) {
  return /^(md|markdown|mdx|txt|text)$/.test(ext(name)) ? "md" : "code";
}

/** A file name from a line of text: lowercase words joined by hyphens, markers and accents dropped. */
export function slug(line) {
  const s = (line || "")
    .replace(/^\s*(?:#{1,6}\s+|>\s*|[-*+]\s+(?:\[[ xX]\]\s+)?|\d+[.)]\s+)*/, "")
    .normalize("NFKD")
    .replace(/\p{M}+/gu, "")
    .toLowerCase()
    .replace(/[^\p{L}\p{N}]+/gu, "-")
    .replace(/^-+|-+$/g, "");
  if (s.length <= 48) return s;
  const cut = s.slice(0, 48);
  const at = cut.lastIndexOf("-");
  return (at > 24 ? cut.slice(0, at) : cut).replace(/-+$/, "");
}

/** The name a new file takes from its first line of text. */
export function suggestName(text) {
  const first = (text || "").split("\n").find(l => l.trim()) || "";
  return `${slug(first) || "untitled"}.md`;
}

/** `name`, or `name-2`, `name-3`... before the extension when a file of that name exists. */
export function uniqueName(name, taken = []) {
  const have = new Set([...taken].map(n => String(n).toLowerCase()));
  if (!have.has(name.toLowerCase())) return name;
  const dot = name.lastIndexOf(".");
  const [base, tail] = dot > 0 ? [name.slice(0, dot), name.slice(dot)] : [name, ""];
  for (let n = 2; ; n++) {
    const next = `${base}-${n}${tail}`;
    if (!have.has(next.toLowerCase())) return next;
  }
}

/**
 * Where a draft is written: a typed name may carry subfolders (`notes/today.md`); a name without
 * an extension is markdown; an empty name, or one ending in `/`, takes the suggestion.
 */
export function draftTarget(folder, typed, suggested = "untitled.md") {
  const parts = (typed || "").split("/").map(s => s.trim()).filter(s => s && s !== "." && s !== "..");
  let file = (typed || "").trim().endsWith("/") ? "" : parts.pop() || "";
  if (!file) file = suggested;
  else if (!/.\.[^.]+$/.test(file)) file += ".md";
  return { dir: parts.reduce(joinPath, folder || ""), file };
}

function lineAt(text, pos) {
  const start = text.lastIndexOf("\n", pos - 1) + 1;
  const end = text.indexOf("\n", pos);
  return [start, end < 0 ? text.length : end];
}

/**
 * ⏎ in markdown: continue the list item the caret is in (`- `, `1. `, `- [ ] `), or end the list
 * when the item is empty. null when the line is no list item: a plain newline.
 */
export function continueList(text, start, end = start) {
  const [ls] = lineAt(text, start);
  const le = lineAt(text, end)[1];
  const m = LIST.exec(text.slice(ls, le));
  const box = m && TASK.exec(text.slice(ls, le));
  const lead = box ? box[0].length : m?.[0].length;
  if (!m || start - ls < lead) return null;
  const rest = text.slice(ls + lead, start) + text.slice(end, le);
  if (!rest.trim()) return { from: ls, to: le, insert: "", start: ls, end: ls };
  const [, indent, bullet, num, delim, gap] = m;
  const marker = indent + (num ? String(Number(num) + 1) + delim : bullet) + gap + (box ? "[ ] " : "");
  const insert = "\n" + marker;
  return { from: start, to: end, insert, start: start + insert.length, end: start + insert.length };
}

/** ⏎ in code: keep the line's indentation, one step deeper after an opening bracket or colon. */
export function autoIndent(text, start, end = start, unit = "  ") {
  const [ls] = lineAt(text, start);
  const before = text.slice(ls, start);
  const indent = /^[ \t]*/.exec(before)[0];
  const opens = /[{[(]\s*$/.test(before) || /:\s*$/.test(before);
  const after = text.slice(end, lineAt(text, end)[1]);
  if (opens && /^\s*[}\])]/.test(after)) {
    const insert = `\n${indent}${unit}\n${indent}`;
    const caret = start + 1 + indent.length + unit.length;
    return { from: start, to: end, insert, start: caret, end: caret };
  }
  const insert = `\n${indent}${opens ? unit : ""}`;
  return { from: start, to: end, insert, start: start + insert.length, end: start + insert.length };
}

/** A closing bracket typed as the first thing on an indented line takes it one step out. */
export function closeBracket(text, start, end, ch, unit = "  ") {
  if (start !== end || !/^[}\])]$/.test(ch || "")) return null;
  const before = text.slice(lineAt(text, start)[0], start);
  if (!before || before.trim()) return null;
  const cut = before.endsWith("\t") ? 1 : Math.min(unit === "\t" ? 4 : unit.length, before.length - before.replace(/ +$/, "").length);
  if (!cut) return null;
  return { from: start - cut, to: start, insert: ch, start: start - cut + 1, end: start - cut + 1 };
}

/** Whether the line the caret is in is a list item. */
export function inListItem(text, pos) {
  const [ls, le] = lineAt(text, pos);
  return LIST.test(text.slice(ls, le));
}

/** ⇥ and ⇧⇥: indent or outdent every line the selection touches by one step of `unit`. */
export function indentLines(text, start, end = start, unit = "  ", outdent = false) {
  const ls = lineAt(text, start)[0];
  const last = end > start && text[end - 1] === "\n" ? end - 1 : end;
  const le = lineAt(text, last)[1];
  const lines = text.slice(ls, le).split("\n");
  const width = unit === "\t" ? 4 : unit.length;
  const shifts = []; // [line start in the old text, chars added (+) or removed (-)]
  let at = ls;
  const out = lines.map(line => {
    let d = 0;
    if (!outdent) {
      if (line || lines.length === 1) d = unit.length;
    } else if (line[0] === "\t") d = -1;
    else d = -Math.min(width, /^ */.exec(line)[0].length);
    shifts.push([at, d]);
    at += line.length + 1;
    return d > 0 ? unit + line : line.slice(-d);
  });
  const map = pos => {
    let moved = pos;
    for (const [s, d] of shifts) {
      if (s > pos) break;
      moved += d > 0 ? d : -Math.min(-d, pos - s);
    }
    return moved;
  };
  const insert = out.join("\n");
  if (insert === lines.join("\n")) return null;
  return { from: ls, to: le, insert, start: map(start), end: map(end) };
}

/** Insert one step of indentation at the caret (code, and prose outside lists). */
export function insertIndent(start, end, unit) {
  return { from: start, to: end, insert: unit, start: start + unit.length, end: start + unit.length };
}

/** The file's own indentation: tabs, or the most common step of spaces, else the language's habit. */
export function detectIndent(text, name = "") {
  let tabs = 0;
  let spaced = 0;
  let prev = 0;
  const steps = new Map();
  for (const line of (text || "").split("\n", 4000)) {
    if (!line.trim()) continue;
    if (line[0] === "\t") {
      tabs++;
      continue;
    }
    const w = /^ */.exec(line)[0].length;
    if (w) spaced++;
    const d = Math.abs(w - prev);
    if (d >= 2 && d <= 8) steps.set(d, (steps.get(d) || 0) + 1);
    prev = w;
  }
  if (tabs > spaced) return "\t";
  if (steps.size) {
    const [best] = [...steps].sort((a, b) => b[1] - a[1] || a[0] - b[0])[0];
    return " ".repeat(best);
  }
  const e = ext(name);
  if (e === "go" || e === "mk" || /(^|\/)makefile$/i.test(name)) return "\t";
  if (/^(py|rs|java|kt|kts|c|h|cc|cpp|hpp|cs|swift|php|scala)$/.test(e)) return "    ";
  return "  ";
}

/** A tap on a task box: `[ ]` becomes `[x]` and back. null when the line has no box. */
export function toggleTask(text, pos) {
  const [ls, le] = lineAt(text, pos);
  const m = TASK.exec(text.slice(ls, le));
  if (!m) return null;
  const at = ls + m[1].length + 1;
  return { from: at, to: at + 1, insert: m[2] === " " ? "x" : " " };
}

/** The `[ ]` key: tick a task, give a list item a box, or make the line a task. */
export function taskLine(text, start, end = start) {
  const tick = toggleTask(text, start);
  if (tick) return tick;
  const [ls, le] = lineAt(text, start);
  const m = LIST.exec(text.slice(ls, le));
  const at = m ? ls + m[0].length : ls + /^[ \t]*/.exec(text.slice(ls, le))[0].length;
  const insert = m ? "[ ] " : "- [ ] ";
  const shift = pos => (pos >= at ? pos + insert.length : pos);
  return { from: at, to: at, insert, start: shift(start), end: shift(end) };
}

function inline(s) {
  const parts = [];
  let at = 0;
  for (const m of s.matchAll(/`([^`]+)`/g)) {
    if (m.index > at) parts.push({ t: s.slice(at, m.index), c: "" });
    parts.push({ t: "`", c: "tick" }, { t: m[1], c: "code" }, { t: "`", c: "tick" });
    at = m.index + m[0].length;
  }
  if (at < s.length) parts.push({ t: s.slice(at), c: "" });
  return parts;
}

/**
 * The light live styling of markdown, line by line: headings at their sizes with faint marks,
 * faint list markers, task boxes, code spans and fenced blocks in Term Curly. Each line is a class
 * and runs of text, `c` naming a run's style ("" for plain text).
 */
export function markdownLines(text) {
  let fence = "";
  return (text || "").split("\n").map(line => {
    const f = /^\s*(`{3,}|~{3,})/.exec(line);
    if (fence || f) {
      if (f && (!fence || (f[1][0] === fence[0] && f[1].length >= fence.length))) {
        fence = fence ? "" : f[1];
        return { cls: "fence", parts: [{ t: line, c: "mk" }] };
      }
      return { cls: "cb", parts: line ? [{ t: line, c: "" }] : [] };
    }
    const h = /^(#{1,6})([ \t]+)/.exec(line);
    if (h) return { cls: `h${h[1].length}`, parts: [{ t: h[0], c: "mk" }, ...inline(line.slice(h[0].length))] };
    const task = TASK.exec(line);
    if (task) {
      const done = task[2] !== " ";
      return {
        cls: done ? "done" : "",
        parts: [{ t: task[1], c: "mk" }, { t: `[${task[2]}]`, c: done ? "box on" : "box" }, ...inline(line.slice(task[0].length))],
      };
    }
    const item = LIST.exec(line);
    if (item) return { cls: "", parts: [{ t: item[0], c: "mk" }, ...inline(line.slice(item[0].length))] };
    return { cls: "", parts: inline(line) };
  });
}
