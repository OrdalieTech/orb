// What a message offers when held, right-clicked or opened from its `⋯` (docs/DESIGN.md, Message
// actions), and what each action puts on the clipboard or into the composer. Pure, so tested
// without a browser.
import { blocksToMarkdown } from "./markdownCopy.js";
import { formatQuote } from "./utils.js";

const spanText = spans => (spans || []).map(s => s.t || "").join("");

// A table's cells as tab-separated lines, so it pastes into a sheet.
export function tableText(rows) {
  return (rows || []).map(r => (r || []).map(c => spanText(c).replace(/[\t\n]+/g, " ").trim()).join("\t")).join("\n");
}

// The plain text of one block, as it reads.
export function blockText(b) {
  if (!b) return "";
  if (b.type === "code" || b.type === "art") return b.text || "";
  if (b.type === "table") return tableText(b.rows);
  return spanText(b.spans);
}

// What was held: the user's message, a code block, a table, or a paragraph of an answer (with the
// whole answer, its consecutive markdown blocks, as markdown).
export function messageTarget(rows, i) {
  const r = rows?.[i];
  if (!r) return null;
  if (r.kind === "you") return { kind: "you", key: r.k, entry: r.entry_id || "", text: r.text || "" };
  if (r.kind !== "md" || !r.block) return null;
  const b = r.block;
  if (b.type === "code" || b.type === "art") return { kind: "code", key: r.k, text: b.text || "" };
  if (b.type === "table") return { kind: "table", key: r.k, text: tableText(b.rows) };
  let from = i, to = i;
  while (from > 0 && rows[from - 1]?.kind === "md") from--;
  while (rows[to + 1]?.kind === "md") to++;
  const answer = blocksToMarkdown(rows.slice(from, to + 1).map(x => x.block).filter(Boolean));
  return { kind: "answer", key: r.k, text: blockText(b), answer };
}

// The menu for a target. `share`: the platform shares; `touch`: a long press opened it, so the
// bubble's text is not selectable until asked.
export function messageActions(target, { share = false, touch = false } = {}) {
  if (!target) return [];
  const items = {
    answer: [["copy", "Copy"], ["copy-answer", "Copy whole answer"], ["quote", "Quote in reply"]],
    you: [["copy", "Copy"], ...(target.entry ? [["edit", "Edit and branch"]] : []), ["to-composer", "Copy into the composer"]],
    code: [["copy-code", "Copy code"]],
    table: [["copy-table", "Copy table"]],
  }[target.kind] || [];
  if (share) items.push(["share", "Share…"]);
  if (touch && target.kind !== "code") items.push(["select", "Select text"]);
  return items.map(([id, label]) => ({ id, label }));
}

// What an action does: text for the clipboard, text for the composer (quoted or as is), text to
// share, or a flag the view acts on (edit, select).
export function actionEffect(id, target) {
  if (!target) return {};
  switch (id) {
    case "copy":
    case "copy-code":
    case "copy-table":
      return { clipboard: target.text };
    case "copy-answer":
      return { clipboard: target.answer || target.text };
    case "quote":
      return { composer: formatQuote(target.text) };
    case "to-composer":
      return { composer: target.text };
    case "share":
      return { share: target.kind === "answer" ? target.answer || target.text : target.text };
    case "edit":
      return { edit: target.entry };
    case "select":
      return { select: target.key };
    default:
      return {};
  }
}
