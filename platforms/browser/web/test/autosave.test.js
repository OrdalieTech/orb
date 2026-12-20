import test from "node:test";
import assert from "node:assert/strict";
import { createFileDoc } from "../src/lib/autosave.js";

// A host's files as fs.* sees them: mod_time moves on every write, and a write carrying a stale
// mod_time is refused with a conflict, as the native host does.
function mockFs(files = {}) {
  const disk = new Map(Object.entries(files).map(([p, content], i) => [p, { content, mod_time: 1000 + i }]));
  let clock = 5000;
  const writes = [];
  return {
    disk, writes,
    async list(dir) {
      const prefix = dir ? dir.replace(/\/$/, "") + "/" : "";
      const names = [...disk.keys()].filter(p => p.startsWith(prefix) && !p.slice(prefix.length).includes("/"));
      return { path: dir, entries: names.map(p => ({ name: p.slice(prefix.length), dir: false })) };
    },
    async read(path) {
      const f = disk.get(path);
      if (!f) throw new Error("not_found");
      return { path, content: f.content, mod_time: f.mod_time, mime: "text/markdown" };
    },
    async write(path, content, modTime) {
      writes.push({ path, content, modTime });
      const f = disk.get(path);
      if (modTime && f && f.mod_time !== modTime) throw new Error("conflict");
      disk.set(path, { content, mod_time: ++clock });
      return { path, size: content.length, mod_time: clock };
    },
    // Another device saves the file.
    touch(path, content) {
      disk.set(path, { content, mod_time: ++clock });
    },
  };
}

function fakeTimers() {
  let now = 0;
  let seq = 0;
  const pending = new Map();
  return {
    setTimeout(fn, ms) {
      pending.set(++seq, { fn, at: now + ms });
      return seq;
    },
    clearTimeout(id) {
      pending.delete(id);
    },
    advance(ms) {
      now += ms;
      for (const [id, t] of [...pending]) {
        if (t.at <= now) {
          pending.delete(id);
          t.fn();
        }
      }
    },
  };
}

function memoryKeep() {
  let value = null;
  return { get: () => value, set: v => (value = v), clear: () => (value = null), peek: () => value };
}

test("an open file is written 800 ms after typing stops, once, with the mod time it was read at", async () => {
  const fs = mockFs({ "notes/a.md": "hello" });
  const timers = fakeTimers();
  const file = createFileDoc({ fs, path: "notes/a.md", timers });
  await file.load();
  assert.equal(file.doc.content, "hello");
  const readAt = file.doc.modTime;

  file.edit("hello w");
  timers.advance(500);
  file.edit("hello wo");
  timers.advance(500);
  file.edit("hello world");
  assert.equal(file.doc.status, "saving");
  timers.advance(799);
  assert.equal(fs.writes.length, 0);
  timers.advance(1);
  await file.idle();
  assert.deepEqual(fs.writes, [{ path: "notes/a.md", content: "hello world", modTime: readAt }]);
  assert.equal(file.doc.status, "saved");
  assert.equal(fs.disk.get("notes/a.md").content, "hello world");

  // The next save carries the mod time of the last write, so it is no conflict.
  file.edit("hello world!");
  await file.flush();
  assert.equal(fs.writes.at(-1).modTime, 5001);
  assert.equal(file.doc.status, "saved");
  assert.equal(fs.writes.length, 2);
  await file.flush();
  assert.equal(fs.writes.length, 2, "nothing to write when nothing changed");
});

test("leaving writes at once; typing during a write saves again after it", async () => {
  const fs = mockFs({ "a.md": "x" });
  const timers = fakeTimers();
  const file = createFileDoc({ fs, path: "a.md", timers });
  await file.load();
  const write = fs.write;
  let release;
  const gate = new Promise(resolve => (release = resolve));
  fs.write = async (...args) => {
    await gate;
    return write(...args);
  };
  file.edit("xy");
  const leaving = file.flush();
  await new Promise(resolve => setImmediate(resolve));
  file.edit("xyz");
  release();
  await leaving;
  assert.equal(fs.disk.get("a.md").content, "xy");
  assert.equal(file.doc.status, "saving");
  timers.advance(800);
  await file.idle();
  assert.equal(fs.disk.get("a.md").content, "xyz");
  assert.equal(file.doc.status, "saved");
  assert.equal(fs.writes.length, 2);
  assert.equal(fs.writes[1].modTime, fs.disk.get("a.md").mod_time - 1, "the second write carries the first one's mod time");
});

test("a file changed on another device stops at a conflict instead of being overwritten", async () => {
  const fs = mockFs({ "a.md": "mine" });
  const timers = fakeTimers();
  const keep = memoryKeep();
  const file = createFileDoc({ fs, path: "a.md", timers, keep });
  await file.load();
  fs.touch("a.md", "theirs");
  file.edit("mine, edited");
  timers.advance(800);
  await file.idle();
  assert.equal(file.doc.status, "conflict");
  assert.equal(fs.disk.get("a.md").content, "theirs");
  assert.equal(keep.peek().content, "mine, edited", "the unwritten text is kept");

  // More typing and leaving do not write while the conflict stands.
  file.edit("mine, edited more");
  timers.advance(800);
  await file.flush();
  assert.equal(fs.disk.get("a.md").content, "theirs");
  assert.equal(fs.writes.length, 1);

  // Keep mine writes over theirs.
  await file.keepMine();
  assert.equal(fs.disk.get("a.md").content, "mine, edited more");
  assert.equal(fs.writes.at(-1).modTime, 0);
  assert.equal(file.doc.status, "saved");
  assert.equal(keep.peek(), null);
});

test("reload takes the other device's text and later saves build on it", async () => {
  const fs = mockFs({ "a.md": "v1" });
  const timers = fakeTimers();
  const file = createFileDoc({ fs, path: "a.md", timers });
  await file.load();
  fs.touch("a.md", "v2 from laptop");
  file.edit("v1 local");
  await file.flush();
  assert.equal(file.doc.status, "conflict");
  const rev = file.doc.rev;
  await file.reload();
  assert.equal(file.doc.content, "v2 from laptop");
  assert.equal(file.doc.rev, rev + 1);
  file.edit("v2 from laptop, and me");
  await file.flush();
  assert.equal(fs.disk.get("a.md").content, "v2 from laptop, and me");
  assert.equal(file.doc.status, "saved");
});

test("other write failures show why, and the next edit tries again", async () => {
  const fs = mockFs({ "a.md": "x" });
  const timers = fakeTimers();
  const file = createFileDoc({ fs, path: "a.md", timers });
  await file.load();
  const write = fs.write;
  fs.write = async () => ({ error: "resource_exhausted" });
  file.edit("big");
  await file.flush();
  assert.equal(file.doc.status, "error");
  assert.equal(file.doc.error, "Too large to save");
  fs.write = write;
  file.edit("small");
  timers.advance(800);
  await file.idle();
  assert.equal(file.doc.status, "saved");
  assert.equal(fs.disk.get("a.md").content, "small");
});

test("a draft is named live from its first line and written only on leave, under a free name", async () => {
  const fs = mockFs({ "notes/rate-limiter-notes.md": "old" });
  const timers = fakeTimers();
  const keep = memoryKeep();
  const written = [];
  const file = createFileDoc({ fs, folder: "notes", draft: true, timers, keep, onWrite: d => written.push(d.path) });
  await file.load();
  assert.equal(file.doc.name, "untitled.md");
  file.edit("# Rate limiter notes\n\n- token bucket");
  assert.equal(file.doc.name, "rate-limiter-notes-2.md");
  timers.advance(5000);
  await file.idle();
  assert.equal(fs.writes.length, 0, "a draft does not autosave");
  assert.equal(keep.peek().content, "# Rate limiter notes\n\n- token bucket");

  await file.flush();
  assert.deepEqual(fs.writes.map(w => [w.path, w.modTime]), [["notes/rate-limiter-notes-2.md", 0]]);
  assert.deepEqual(written, ["notes/rate-limiter-notes-2.md"]);
  assert.equal(file.doc.draft, false);
  assert.equal(file.doc.status, "saved");
  assert.equal(keep.peek(), null);

  // From here it is an open file: autosaved, guarded by its mod time.
  file.edit("# Rate limiter notes\n\n- token bucket\n- sliding window");
  timers.advance(800);
  await file.idle();
  assert.equal(fs.writes.length, 2);
  assert.ok(fs.writes[1].modTime > 0);
});

test("an empty draft leaves nothing behind; a typed name with a slash lands in a subfolder", async () => {
  const fs = mockFs({ "notes/todo.md": "x" });
  const keep = memoryKeep();
  const empty = createFileDoc({ fs, folder: "notes", draft: true, timers: fakeTimers(), keep });
  await empty.load();
  empty.edit("   \n");
  assert.equal(await empty.flush(), "empty");
  assert.equal(fs.writes.length, 0);
  assert.equal(keep.peek(), null);

  const named = createFileDoc({ fs, folder: "notes", draft: true, timers: fakeTimers() });
  await named.load();
  named.edit("Plans for the week");
  named.rename("weekly/plan");
  assert.equal(named.doc.name, "weekly/plan");
  named.rename("todo");
  await named.flush();
  assert.equal(fs.writes.at(-1).path, "notes/todo-2.md");
});

test("a reload restores a draft, and an unsaved edit to a file that changed meanwhile is a conflict", async () => {
  const fs = mockFs({ "a.md": "disk" });
  const keep = memoryKeep();
  keep.set({ content: "draft text", name: "", named: false });
  const draft = createFileDoc({ fs, folder: "", draft: true, timers: fakeTimers(), keep });
  await draft.load();
  assert.equal(draft.doc.content, "draft text");
  assert.equal(draft.doc.name, "draft-text.md");

  const kept = memoryKeep();
  kept.set({ content: "my edit", modTime: 999 });
  const file = createFileDoc({ fs, path: "a.md", timers: fakeTimers(), keep: kept });
  await file.load();
  assert.equal(file.doc.content, "my edit");
  assert.equal(file.doc.saved, "disk");
  assert.equal(file.doc.status, "conflict");
});
