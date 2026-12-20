// An open file and how it reaches the disk. A file is written `delay` ms after the last edit and
// whenever it is flushed (leaving it), guarded by the modification time it was read at, so a file
// changed elsewhere stops at a conflict instead of being overwritten. A new file is a draft: it is
// written only when flushed, under the name its first line suggests unless one was typed, and an
// empty draft is never written. Unwritten text is kept in `keep` (sessionStorage in the app) so a
// reload does not lose it.

import { dirOf, draftTarget, joinPath, suggestName, uniqueName } from "./editor.js";

export const isConflict = err => /conflict/i.test(err?.message || String(err || ""));

function failure(res) {
  if (res && typeof res === "object" && res.error) throw new Error(res.error);
  return res || {};
}

export function plainError(err, dir = "") {
  const msg = err?.message || String(err || "");
  if (msg === "not_found") return "File not found";
  if (msg === "resource_exhausted") return "Too large to save";
  if (/no such file or directory/i.test(msg) && dir) return `${dir} does not exist`;
  return msg || "Could not save";
}

/**
 * fs: { list(dir), read(path), write(path, content, modTime) }, the view's fs.* replies.
 * keep: { get(), set(value), clear() } for unwritten text, or null.
 * onWrite(doc): a draft became a file (doc.path and doc.name are set).
 */
export function createFileDoc({ fs, path = "", folder = "", draft = false, name = "", delay = 800, timers = globalThis, keep = null, onWrite = null }) {
  const doc = {
    path, folder, draft,
    name, named: !!name,
    content: "", saved: "", modTime: 0,
    status: draft ? "draft" : "saved",
    error: "",
    loaded: false, failed: false, binary: false, mime: "text/plain", size: 0,
    taken: [],
    rev: 0, // bumps when the text is replaced from disk
  };
  const subs = new Set();
  let timer = null;
  let queue = Promise.resolve();

  const emit = () => subs.forEach(fn => fn(doc));
  const persist = () => {
    if (!keep) return;
    if (doc.draft ? doc.content || doc.named : doc.content !== doc.saved) {
      keep.set({ content: doc.content, modTime: doc.modTime, name: doc.name, named: doc.named });
    } else keep.clear();
  };
  const listNames = async dir => {
    try {
      return (failure(await fs.list(dir)).entries || []).map(e => e.name);
    } catch {
      return [];
    }
  };
  const suggest = () => uniqueName(suggestName(doc.content), doc.taken);
  const enqueue = job => (queue = queue.then(job, job));

  async function load() {
    const kept = keep?.get() || null;
    if (doc.draft) {
      if (kept) Object.assign(doc, { content: kept.content || "", name: kept.name || doc.name, named: !!kept.named });
      doc.taken = await listNames(doc.folder);
      if (!doc.named) doc.name = suggest();
      doc.loaded = true;
      emit();
      return;
    }
    try {
      const res = failure(await fs.read(doc.path));
      doc.binary = !!res.binary;
      doc.mime = res.mime || "text/plain";
      doc.size = res.size || 0;
      doc.saved = res.content ?? "";
      doc.modTime = res.mod_time || 0;
      doc.content = doc.saved;
      if (kept && !doc.binary && kept.content !== doc.saved) {
        doc.content = kept.content;
        if (kept.modTime && kept.modTime !== doc.modTime) doc.status = "conflict";
        else schedule();
      }
    } catch (err) {
      doc.status = "error";
      doc.error = plainError(err);
      doc.failed = true;
    }
    doc.loaded = true;
    emit();
  }

  function schedule() {
    timers.clearTimeout(timer);
    doc.status = "saving";
    timer = timers.setTimeout(() => {
      timer = null;
      enqueue(() => write(false));
    }, delay);
  }

  async function write(force) {
    if (doc.draft) return writeDraft();
    if (doc.binary) return "";
    if (doc.status === "conflict" && !force) return "conflict";
    if (doc.content === doc.saved && !force) {
      if (doc.status === "saving") {
        doc.status = "saved";
        emit();
      }
      return "saved";
    }
    const content = doc.content;
    doc.status = "saving";
    emit();
    try {
      const res = failure(await fs.write(doc.path, content, force ? 0 : doc.modTime));
      doc.saved = content;
      doc.modTime = res.mod_time || doc.modTime;
      doc.size = res.size ?? content.length;
      doc.error = "";
      if (doc.content === doc.saved) doc.status = "saved";
      else if (!timer) schedule();
    } catch (err) {
      if (isConflict(err)) doc.status = "conflict";
      else {
        doc.status = "error";
        doc.error = plainError(err);
      }
    }
    persist();
    emit();
    return doc.status;
  }

  async function writeDraft() {
    if (!doc.draft) return write(false);
    if (!doc.content.trim()) {
      keep?.clear();
      return "empty";
    }
    const { dir, file } = draftTarget(doc.folder, doc.named ? doc.name : "", suggest());
    const content = doc.content;
    try {
      const target = joinPath(dir, uniqueName(file, await listNames(dir)));
      doc.status = "saving";
      emit();
      const res = failure(await fs.write(target, content, 0));
      Object.assign(doc, {
        draft: false,
        path: res.path || target,
        name: (res.path || target).split("/").pop(),
        saved: content,
        modTime: res.mod_time || 0,
        error: "",
      });
      doc.status = doc.content === doc.saved ? "saved" : "saving";
      if (doc.content !== doc.saved) schedule();
      onWrite?.(doc);
    } catch (err) {
      doc.status = "error";
      doc.error = plainError(err, dir);
    }
    persist();
    emit();
    return doc.status;
  }

  return {
    doc,
    load,
    subscribe(fn) {
      subs.add(fn);
      return () => subs.delete(fn);
    },
    /** The text changed in the editor. */
    edit(text) {
      if (text === doc.content) return;
      doc.content = text;
      if (doc.draft) {
        if (!doc.named) doc.name = suggest();
        if (doc.status === "error") doc.status = "draft";
      } else if (doc.status !== "conflict") schedule();
      persist();
      emit();
    },
    /** A typed name for a draft; empty goes back to the suggestion. */
    rename(typed) {
      if (!doc.draft) return;
      const name = typed.trim();
      doc.named = !!name;
      doc.name = name || suggest();
      persist();
      emit();
    },
    /** Write now: leaving the file, ⌘S, the app going to the background. */
    flush() {
      timers.clearTimeout(timer);
      timer = null;
      return enqueue(() => (doc.draft ? writeDraft() : write(false)));
    },
    /** After a conflict: write this text over the other device's. */
    keepMine() {
      timers.clearTimeout(timer);
      timer = null;
      return enqueue(() => write(true));
    },
    /** After a conflict: take the file as it is on disk. */
    reload() {
      timers.clearTimeout(timer);
      timer = null;
      return enqueue(async () => {
        try {
          const res = failure(await fs.read(doc.path));
          Object.assign(doc, { content: res.content ?? "", saved: res.content ?? "", modTime: res.mod_time || 0, status: "saved", error: "" });
          doc.rev++;
        } catch (err) {
          doc.status = "error";
          doc.error = plainError(err);
        }
        persist();
        emit();
        return doc.status;
      });
    },
    idle: () => queue,
    get dir() {
      return doc.draft ? doc.folder : dirOf(doc.path);
    },
  };
}
