import test from "node:test";
import assert from "node:assert/strict";
import {
  autoIndent, closeBracket, continueList, detectIndent, draftTarget, fileMode, indentLines, markdownLines,
  slug, suggestName, taskLine, toggleTask, uniqueName,
} from "../src/lib/editor.js";

// Apply an edit and mark the selection: | for a caret, [ ] around a selection.
function run(edit, text) {
  if (!edit) return null;
  const out = text.slice(0, edit.from) + edit.insert + text.slice(edit.to);
  if (edit.start === undefined) return out;
  return edit.start === edit.end
    ? out.slice(0, edit.start) + "|" + out.slice(edit.start)
    : out.slice(0, edit.start) + "[" + out.slice(edit.start, edit.end) + "]" + out.slice(edit.end);
}
// Parse a marked text into [text, start, end].
function at(marked) {
  const caret = marked.indexOf("|");
  if (caret >= 0) return [marked.replace("|", ""), caret, caret];
  const s = marked.indexOf("[");
  const e = marked.indexOf("]") - 1;
  return [marked.replace("[", "").replace("]", ""), s, e];
}
const enter = marked => { const [t, s, e] = at(marked); return run(continueList(t, s, e), t); };
const code = (marked, unit = "\t") => { const [t, s, e] = at(marked); return run(autoIndent(t, s, e, unit), t); };
const tab = (marked, unit = "  ", out = false) => { const [t, s, e] = at(marked); return run(indentLines(t, s, e, unit, out), t); };

test("a new file is named from its first line, untitled when empty", () => {
  assert.equal(suggestName("# Rate limiter notes\n\nbody"), "rate-limiter-notes.md");
  assert.equal(suggestName(""), "untitled.md");
  assert.equal(suggestName("\n\n   \n"), "untitled.md");
  assert.equal(suggestName("\n  Meeting with Zoë, 3 p.m.!"), "meeting-with-zoe-3-p-m.md");
  assert.equal(suggestName("- [ ] Buy milk"), "buy-milk.md");
  assert.equal(suggestName("1. First step"), "first-step.md");
  assert.equal(suggestName("会議メモ"), "会議メモ.md");
  assert.equal(suggestName("#!?"), "untitled.md");
  assert.equal(slug("A very long first line that keeps going well past what a file name should hold"),
    "a-very-long-first-line-that-keeps-going-well");
});

test("a taken name gets -2, then -3, ignoring case and keeping the extension", () => {
  assert.equal(uniqueName("notes.md", ["todo.md"]), "notes.md");
  assert.equal(uniqueName("notes.md", ["notes.md"]), "notes-2.md");
  assert.equal(uniqueName("notes.md", ["Notes.md", "notes-2.md"]), "notes-3.md");
  assert.equal(uniqueName("Makefile", ["Makefile"]), "Makefile-2");
});

test("a typed name with a slash goes in that subfolder; no extension means markdown", () => {
  assert.deepEqual(draftTarget("~/orb/notes", "", "ideas.md"), { dir: "~/orb/notes", file: "ideas.md" });
  assert.deepEqual(draftTarget("~/orb/notes", "plans/q1", "x.md"), { dir: "~/orb/notes/plans", file: "q1.md" });
  assert.deepEqual(draftTarget("~/orb/notes", "plans/", "x.md"), { dir: "~/orb/notes/plans", file: "x.md" });
  assert.deepEqual(draftTarget("", "a/../b/main.go", "x.md"), { dir: "a/b", file: "main.go" });
  assert.deepEqual(draftTarget("/", "todo", "x.md"), { dir: "/", file: "todo.md" });
  assert.deepEqual(draftTarget("notes", ".env", "x.md"), { dir: "notes", file: ".env.md" });
});

test("files edit as prose or as code by their extension", () => {
  assert.equal(fileMode("notes.md"), "md");
  assert.equal(fileMode("README.markdown"), "md");
  assert.equal(fileMode("log.txt"), "md");
  assert.equal(fileMode("main.go"), "code");
  assert.equal(fileMode("Makefile"), "code");
});

test("⏎ continues bullets, numbers and tasks, splitting the item at the caret", () => {
  assert.equal(enter("- milk|"), "- milk\n- |");
  assert.equal(enter("  * eggs|"), "  * eggs\n  * |");
  assert.equal(enter("1. one|"), "1. one\n2. |");
  assert.equal(enter("9) nine|"), "9) nine\n10) |");
  assert.equal(enter("- [x] done|"), "- [x] done\n- [ ] |");
  assert.equal(enter("- [ ] buy milk| and eggs"), "- [ ] buy milk\n- [ ] | and eggs");
  assert.equal(enter("- re[place]d"), "- re\n- |d");
});

test("⏎ on an empty item ends the list; outside a list it is a plain newline", () => {
  assert.equal(enter("- milk\n- |"), "- milk\n|");
  assert.equal(enter("- milk\n- [ ] |"), "- milk\n|");
  assert.equal(enter("1. a\n2. |\nnext"), "1. a\n|\nnext");
  assert.equal(enter("plain text|"), null);
  assert.equal(enter("|- item"), null);
  assert.equal(enter("-|- item"), null);
  assert.equal(continueList("- [ ] item", 3), null, "a caret inside the box is a plain newline");
  assert.equal(enter("-not a list|"), null);
});

test("⏎ in code keeps the indentation and opens a step after a bracket", () => {
  assert.equal(code("\tif ok {|"), "\tif ok {\n\t\t|");
  assert.equal(code("\treturn x|"), "\treturn x\n\t|");
  assert.equal(code("func f() {|}"), "func f() {\n\t|\n}");
  assert.equal(code("def f():|", "    "), "def f():\n    |");
  assert.equal(code("  items = [|]", "  "), "  items = [\n    |\n  ]");
});

test("a closing bracket on an indented blank line steps out once", () => {
  const close = (marked, ch, unit = "\t") => { const [t, s, e] = at(marked); return run(closeBracket(t, s, e, ch, unit), t); };
  assert.equal(close("if x {\n\t\t|", "}"), "if x {\n\t}|");
  assert.equal(close("  items = [\n    |", "]", "  "), "  items = [\n  ]|");
  assert.equal(close("\tx = f(|", ")"), null);
  assert.equal(close("|", "}"), null);
  assert.equal(close("\t\t|", "a"), null);
});

test("⇥ and ⇧⇥ indent and outdent every selected line, keeping the selection", () => {
  assert.equal(tab("- a\n- b|"), "- a\n  - b|");
  assert.equal(tab("[- a\n- b]"), "  [- a\n  - b]");
  assert.equal(tab("  - a|", "  ", true), "- a|");
  assert.equal(tab("    - a\n  - |b", "  ", true), "    - a\n- |b");
  assert.equal(tab("- [a\n\n- b]"), "  - [a\n\n  - b]");
  assert.equal(tab("\tx|", "\t", true), "x|");
  assert.equal(tab(" |x", "    ", true), "|x");
  assert.equal(tab("x|", "  ", true), null);
});

test("the file's own indentation decides what ⇥ inserts", () => {
  assert.equal(detectIndent("func main() {\n\tfmt.Println()\n}\n", "main.go"), "\t");
  assert.equal(detectIndent("a:\n    b:\n        c: 1\n", "x.yaml"), "    ");
  assert.equal(detectIndent("{\n  \"a\": {\n    \"b\": 1\n  }\n}", "x.json"), "  ");
  assert.equal(detectIndent("", "new.go"), "\t");
  assert.equal(detectIndent("", "new.py"), "    ");
  assert.equal(detectIndent("", "notes.md"), "  ");
});

test("a task box ticks and unticks; the [ ] key makes any line a task", () => {
  assert.equal(run(toggleTask("- [ ] milk", 3), "- [ ] milk"), "- [x] milk");
  assert.equal(run(toggleTask("x\n  1. [X] done", 4), "x\n  1. [X] done"), "x\n  1. [ ] done");
  assert.equal(toggleTask("- milk", 2), null);
  assert.equal(run(taskLine(...at("- milk|")), "- milk"), "- [ ] milk|");
  assert.equal(run(taskLine(...at("  buy |milk")), "  buy milk"), "  - [ ] buy |milk");
  assert.equal(run(taskLine(...at("|")), ""), "- [ ] |");
});

test("markdown lines carry heading sizes, faint marks, task boxes and code spans", () => {
  const lines = markdownLines("# Title\nuse `go test` now\n- [x] done\n```go\nx := 1\n```\n1. one");
  assert.deepEqual(lines.map(l => l.cls), ["h1", "", "done", "fence", "cb", "fence", ""]);
  assert.deepEqual(lines[0].parts, [{ t: "# ", c: "mk" }, { t: "Title", c: "" }]);
  assert.deepEqual(lines[1].parts.map(p => p.c), ["", "tick", "code", "tick", ""]);
  assert.deepEqual(lines[2].parts.slice(0, 2), [{ t: "- ", c: "mk" }, { t: "[x]", c: "box on" }]);
  assert.deepEqual(lines[4].parts, [{ t: "x := 1", c: "" }]);
  assert.deepEqual(lines[6].parts[0], { t: "1. ", c: "mk" });
  assert.deepEqual(markdownLines("#hashtag")[0].cls, "");
  assert.deepEqual(markdownLines("")[0].parts, []);
  for (const l of markdownLines("# a `b` c\n- [ ] `x`")) assert.ok(l.parts.every(p => p.t));
});
