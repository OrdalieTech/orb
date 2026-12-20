// The assistant's words sit in tinted bubbles (docs/DESIGN.md, the conversation): the text blocks
// of one message share a bubble, and any wide block (code, a table, an image, a diagram, a rule)
// ends it and sits under it at the column's full width. The log is drawn a row per block, so a
// bubble is drawn in pieces: each text row knows its place in its run.

const WORDS = new Set(["p", "h", "li", "quote"]);

const isWords = row => row?.kind === "md" && WORDS.has(row.block?.type);

// The view keys a message's blocks `<message>.<n>`.
const messageOf = row => {
  const k = String(row?.k ?? "");
  const at = k.lastIndexOf(".");
  return at > 0 ? k.slice(0, at) : k;
};

const together = (a, b) => isWords(a) && isWords(b) && messageOf(a) === messageOf(b);

/** Each row's place in a bubble: "single", "first", "middle", "last", or "" outside one. */
export function bubbleRuns(rows) {
  return (rows || []).map((row, i) => {
    if (!isWords(row)) return "";
    const prev = together(rows[i - 1], row);
    const next = together(row, rows[i + 1]);
    return prev ? (next ? "middle" : "last") : next ? "first" : "single";
  });
}

/**
 * The space above row i. Inside a bubble the space between its blocks belongs to the bubble
 * (inner, painted with it); two bubbles in a row (two messages of one answer) stack 4px apart.
 */
export function bubbleSpace(rows, runs, i, base) {
  const run = runs[i];
  if (run === "middle" || run === "last") {
    const prev = rows[i - 1]?.block?.type;
    return { gap: 0, inner: prev === "li" && rows[i].block?.type === "li" ? 2 : 8 };
  }
  const before = runs[i - 1];
  if ((run === "first" || run === "single") && (before === "last" || before === "single")) return { gap: 4, inner: 0 };
  return { gap: base, inner: 0 };
}
