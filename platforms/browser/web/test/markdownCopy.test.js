import test from "node:test";
import assert from "node:assert/strict";
import {
  spansToMarkdown,
  tableToMarkdown,
  blocksToMarkdown,
  selectionToMarkdown,
} from "../src/lib/markdownCopy.js";

test("spansToMarkdown formats bold, italic, bold+italic, code, strike, links, and keeps whitespace outside delimiters", () => {
  assert.equal(spansToMarkdown([{ t: "bold", b: true }]), "**bold**");
  assert.equal(spansToMarkdown([{ t: "ital", i: true }]), "*ital*");
  assert.equal(spansToMarkdown([{ t: "both", b: true, i: true }]), "***both***");
  assert.equal(spansToMarkdown([{ t: "gone", s: true }]), "~~gone~~");
  assert.equal(
    spansToMarkdown([{ t: "docs", h: "https://example.com" }]),
    "[docs](https://example.com)"
  );
  assert.equal(
    spansToMarkdown([{ t: "  spaced  ", b: true }]),
    "  **spaced**  "
  );
  // Inline code with embedded backticks uses longer delimiter and pads edge backticks.
  assert.equal(spansToMarkdown([{ t: "a`b", c: true }]), "``a`b``");
  assert.equal(spansToMarkdown([{ t: "`edge`", c: true }]), "`` `edge` ``");
  assert.equal(
    spansToMarkdown([{ t: "fn()", c: true, h: "https://example.com/fn" }]),
    "[`fn()`](https://example.com/fn)"
  );
});

test("tableToMarkdown produces GFM pipes, escapes pipes, converts newlines to <br>, and pads jagged rows", () => {
  const md = tableToMarkdown([
    [[{ t: "Col A" }], [{ t: "Col | B" }]],
    [[{ t: "line1\nline2" }]],
  ]);
  assert.equal(
    md,
    [
      "| Col A | Col \\| B |",
      "| --- | --- |",
      "| line1<br>line2 |  |",
    ].join("\n")
  );
  assert.equal(tableToMarkdown([]), "");
});

test("blocksToMarkdown renders headings, nested lists, blockquotes, fenced code with nested backticks, tables, and rules", () => {
  const md = blocksToMarkdown([
    { type: "h", level: 2, spans: [{ t: "Summary" }] },
    { type: "li", depth: 0, mark: "·", spans: [{ t: "first" }] },
    { type: "li", depth: 1, mark: "-", spans: [{ t: "nested" }] },
    {
      type: "quote",
      blocks: [
        { type: "p", spans: [{ t: "quoted line" }] },
      ],
    },
    { type: "code", lang: "md", text: "```js\nconsole.log(1)\n```" },
    {
      type: "table",
      rows: [
        [[{ t: "K" }], [{ t: "V" }]],
        [[{ t: "a" }], [{ t: "1" }]],
      ],
    },
    { type: "rule" },
  ]);

  assert.equal(
    md,
    [
      "## Summary",
      "",
      "- first",
      "  - nested",
      "",
      "> quoted line",
      "",
      "````md",
      "```js",
      "console.log(1)",
      "```",
      "````",
      "",
      "| K | V |",
      "| --- | --- |",
      "| a | 1 |",
      "",
      "---",
    ].join("\n")
  );
});

function fakeEl(tag, { attrs = {}, text = "", children = [], parent = null } = {}) {
  const el = {
    nodeType: 1,
    tagName: tag.toUpperCase(),
    childNodes: children,
    parentElement: parent,
    textContent: text || children.map(c => c.nodeValue || c.textContent || "").join(""),
    hasAttribute: name => Object.prototype.hasOwnProperty.call(attrs, name),
    getAttribute: name => (Object.prototype.hasOwnProperty.call(attrs, name) ? attrs[name] : null),
    closest(selector) {
      const tags = selector.split(",").map(s => s.trim().toUpperCase());
      let cur = this;
      while (cur) {
        if (tags.includes(cur.tagName)) return cur;
        cur = cur.parentElement;
      }
      return null;
    },
  };
  for (const c of children) c.parentElement = el;
  return el;
}

function fakeText(val, parent = null) {
  return { nodeType: 3, nodeValue: val, parentElement: parent };
}

test("selectionToMarkdown copies single <pre> and single inline <code> trimmed without backticks, while multi-block keeps fences", () => {
  // 1. Inside a single <pre>
  const preEl = fakeEl("pre", { attrs: { "data-md-lang": "js" }, text: "  const x = 1;\n" });
  const preText = fakeText("  const x = 1;\n", preEl);
  const preSel = {
    isCollapsed: false,
    rangeCount: 1,
    toString: () => "  const x = 1;\n",
    getRangeAt: () => ({
      commonAncestorContainer: preText,
      toString: () => "  const x = 1;\n",
      cloneContents: () => fakeEl("div", { children: [fakeText("  const x = 1;\n")] }),
    }),
  };
  assert.equal(selectionToMarkdown(preSel), "const x = 1;");

  // 2. Inside a single inline <code>
  const codeEl = fakeEl("code", { text: " npm test " });
  const codeText = fakeText(" npm test ", codeEl);
  const codeSel = {
    isCollapsed: false,
    rangeCount: 1,
    toString: () => " npm test ",
    getRangeAt: () => ({
      commonAncestorContainer: codeText,
      toString: () => " npm test ",
      cloneContents: () => fakeEl("div", { children: [fakeText(" npm test ")] }),
    }),
  };
  assert.equal(selectionToMarkdown(codeSel), "npm test");

  // 3. Multi-block mixed prose + <pre> keeps full Markdown fences
  const rootDiv = fakeEl("div");
  const pEl = fakeEl("p", { children: [fakeText("Run this:")] });
  const preBlock = fakeEl("pre", { attrs: { "data-md-lang": "sh" }, text: "make web-test\n" });
  const mixedSel = {
    isCollapsed: false,
    rangeCount: 1,
    toString: () => "Run this:\nmake web-test\n",
    getRangeAt: () => ({
      commonAncestorContainer: rootDiv,
      toString: () => "Run this:\nmake web-test\n",
      cloneContents: () => fakeEl("div", { children: [pEl, preBlock] }),
    }),
  };
  assert.equal(selectionToMarkdown(mixedSel), "Run this:\n\n```sh\nmake web-test\n```");
});
