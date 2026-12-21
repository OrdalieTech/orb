import test from "node:test";
import assert from "node:assert/strict";
import { createMockPeer } from "../src/lib/mock.js";

function makePeer() {
  globalThis.window ??= {};
  const frames = [];
  const peer = createMockPeer({
    emit: raw => frames.push(JSON.parse(raw)),
    rowCount: 12,
  });
  const latestState = () => frames.filter(f => f.t === "state").at(-1);
  const latestHome = () => frames.filter(f => f.t === "home").at(-1);
  const replyFor = id => frames.find(f => f.t === "reply" && f.id === id);
  return { peer, frames, latestState, latestHome, replyFor };
}

test("the mock view never closes or reorders: close and move are unknown, rename still works", () => {
  const { peer, latestState, replyFor } = makePeer();
  peer.app(JSON.stringify({ do: "hello" }));
  // The view's order: the latest activity first.
  assert.deepEqual(latestState().tabs.map(t => t.id), ["tab-live", "tab-heavy"]);

  peer.app(JSON.stringify({ do: "move", id: "mv", tab: "tab-heavy", to: 0 }));
  assert.equal(replyFor("mv").error, "unknown intent");
  peer.app(JSON.stringify({ do: "close", id: "cl", tab: "tab-live" }));
  assert.equal(replyFor("cl").error, "unknown intent");
  assert.deepEqual(latestState().tabs.map(t => t.id), ["tab-live", "tab-heavy"]);

  peer.app(JSON.stringify({ do: "rename", tab: "tab-live", name: "Renamed tab" }));
  assert.equal(latestState().tabs.find(t => t.id === "tab-live").title, "Renamed tab");
});

test("the mock view keeps a working set and open brings a conversation back as it was", () => {
  globalThis.window ??= {};
  const frames = [];
  const peer = createMockPeer({ emit: raw => frames.push(JSON.parse(raw)), rowCount: 4, tabCount: 20 });
  const state = () => frames.filter(f => f.t === "state").at(-1);
  const home = () => frames.filter(f => f.t === "home").at(-1);
  const reply = id => frames.find(f => f.t === "reply" && f.id === id);
  peer.app(JSON.stringify({ do: "hello" }));

  // Every working conversation, plus the eight seen last, in the order of the history.
  const loaded = state().tabs;
  const busy = loaded.filter(t => t.busy).map(t => t.id);
  assert.deepEqual(busy, ["tab-live", "tab-bench-8", "tab-bench-15"]);
  assert.equal(loaded.filter(t => !t.busy).length, 8 - 2);
  const order = home().entries.map(e => e.tab).filter(Boolean);
  assert.deepEqual(loaded.map(t => t.id), order);
  assert.ok(!home().entries.some(e => "open" in e));
  assert.ok(home().machines.every(m => (m.running || []).every(r => !("open" in r))));

  // An unloaded conversation keeps its entry, without a tab, and its unread count.
  const away = home().entries.find(e => e.key === "t:tab-bench-16");
  assert.equal(away.tab, "");
  assert.equal(away.unread, 1);
  assert.ok(!frames.some(f => f.t === "rows" && f.tab === "tab-bench-16"));

  // open reloads it under the same id, with the same unread count, and sends its rows.
  peer.app(JSON.stringify({ do: "open", id: "o1", key: "t:tab-bench-16" }));
  assert.equal(reply("o1").result.tab, "tab-bench-16");
  assert.equal(state().tabs.find(t => t.id === "tab-bench-16").unread, 1);
  assert.ok(frames.some(f => f.t === "rows" && f.tab === "tab-bench-16"));

  // Shown, it reads its answers; it stays loaded while shown, then as one of the eight seen last.
  peer.app(JSON.stringify({ do: "show", tabs: ["tab-bench-16"] }));
  assert.equal(home().entries.find(e => e.key === "t:tab-bench-16").unread, 0);
  for (const id of ["tab-bench-13", "tab-bench-12", "tab-bench-11", "tab-bench-10", "tab-bench-9", "tab-bench-7", "tab-bench-6", "tab-bench-5", "tab-bench-4"]) {
    peer.app(JSON.stringify({ do: "open", key: `t:${id}` }));
  }
  assert.ok(state().tabs.some(t => t.id === "tab-bench-16"), "still shown");
  peer.app(JSON.stringify({ do: "show", tabs: [] }));
  assert.ok(!state().tabs.some(t => t.id === "tab-bench-16"), "nine seen since: unloaded");
  assert.ok(state().tabs.some(t => t.id === "tab-live"), "working: always loaded");

  // A running Orb opens by its session, as the pickers do.
  peer.app(JSON.stringify({ do: "open", id: "o2", key: "i:inst-2" }));
  const tab = reply("o2").result.tab;
  assert.ok(state().tabs.some(t => t.id === tab));
  peer.app(JSON.stringify({ do: "open", id: "o3", key: "i:inst-2" }));
  assert.equal(reply("o3").result.tab, tab, "the same tab, not a second one");
  peer.app(JSON.stringify({ do: "open", id: "o4", key: "i:nothing" }));
  assert.equal(reply("o4").error, "nothing to open there");
});

test("createMockPeer host.terminal open/write/read echoes text, Enter, Backspace, and Ctrl+C", async () => {
  const { peer } = makePeer();

  const opened = JSON.parse(
    await peer.mitosisAdmin("remote", JSON.stringify({ method: "host.terminal.open", params: {} }))
  );
  assert.equal(opened.terminal_id, "term-1");

  const readFrom = async offset => {
    const res = JSON.parse(
      await peer.mitosisAdmin(
        "remote",
        JSON.stringify({ method: "host.terminal.read", params: { offset } })
      )
    );
    return { text: res.data ? atob(res.data) : "", offset: res.offset };
  };

  const writeText = async data => {
    await peer.mitosisAdmin(
      "remote",
      JSON.stringify({ method: "host.terminal.write", params: { data: btoa(data) } })
    );
  };

  // Initial prompt
  let cur = await readFrom(0);
  assert.match(cur.text, /orb@macbook/);

  // Echo text + Backspace + Enter
  await writeText("lsx\x7f\r");
  cur = await readFrom(cur.offset);
  assert.ok(cur.text.includes("lsx\b \b"));
  assert.ok(cur.text.includes("(demo shell) ls"));

  // Ctrl+C cancels current input and prints ^C + fresh prompt
  await writeText("abc\x03");
  cur = await readFrom(cur.offset);
  assert.ok(cur.text.includes("abc^C\r\n"));
  assert.match(cur.text, /orb@macbook/);
});

test("createMockPeer handles spread.info, spread.ssh, and invite", () => {
  const { peer, replyFor } = makePeer();

  peer.app(JSON.stringify({ do: "spread.info", id: "req-spread-info" }));
  const info = replyFor("req-spread-info").result;
  assert.equal(info.machine_name, "MacBook Pro");
  assert.deepEqual(info.ssh_hosts, ["ordalie-lab-3", "hetzner-01"]);
  assert.deepEqual(
    info.clients.map(c => c.id),
    ["claude", "codex", "pi"],
  );

  peer.app(JSON.stringify({ do: "invite", id: "req-invite" }));
  const inv = replyFor("req-invite").result;
  assert.match(inv.code, /^orb-mitosis:v1:/);

  peer.app(
    JSON.stringify({
      do: "spread.ssh",
      id: "req-spread-ssh",
      machine: info.machine,
      target: "ordalie-lab-3",
      code: inv.code,
    }),
  );
  const ssh = replyFor("req-spread-ssh").result;
  assert.equal(ssh.ok, true);
  assert.equal(ssh.target, "ordalie-lab-3");
  assert.equal(ssh.output, "joined · Mitosis running");
});

test("createMockPeer handles archive, threads.archived, and unarchive", () => {
  const { peer, latestHome, replyFor } = makePeer();
  peer.app(JSON.stringify({ do: "hello" }));

  const targetKey = "s:thread-0";
  assert.ok(latestHome().entries.some(e => e.key === targetKey));

  // Archive thread -> removed from active home.entries
  peer.app(JSON.stringify({ do: "archive", id: "req-arch", key: targetKey, archived: true }));
  assert.equal(replyFor("req-arch").result.ok, true);
  assert.ok(!latestHome().entries.some(e => e.key === targetKey));

  // threads.archived -> lists the archived thread
  peer.app(JSON.stringify({ do: "threads.archived", id: "req-list" }));
  const archived = replyFor("req-list").result.entries;
  assert.equal(archived.length, 1);
  assert.equal(archived[0].key, targetKey);

  // Unarchive thread -> restored to active home.entries and removed from archived list
  peer.app(JSON.stringify({ do: "archive", id: "req-unarch", key: targetKey, archived: false }));
  assert.equal(replyFor("req-unarch").result.ok, true);
  assert.ok(latestHome().entries.some(e => e.key === targetKey));

  peer.app(JSON.stringify({ do: "threads.archived", id: "req-list-2" }));
  assert.equal(replyFor("req-list-2").result.entries.length, 0);
});

test("createMockPeer supports demo=running preset with working and idle peers", () => {
  globalThis.window ??= {};
  const frames = [];
  const peer = createMockPeer({
    emit: raw => frames.push(JSON.parse(raw)),
    demo: "running",
  });
  peer.app(JSON.stringify({ do: "hello" }));

  const home = frames.filter(f => f.t === "home").at(-1);
  const state = frames.filter(f => f.t === "state").at(-1);

  const lab = home.machines.find(m => m.name === "ordalie-lab-3");
  const mac = home.machines.find(m => m.name === "macbook-pro");
  assert.ok(lab);
  assert.ok(mac);
  assert.equal(lab.running.filter(r => r.busy).length, 1);
  assert.equal(lab.running.filter(r => !r.busy).length, 1);
  assert.equal(mac.running.filter(r => r.busy).length, 1);
  assert.equal(mac.running.filter(r => !r.busy).length, 1);

  const runningTab = state.tabs.find(t => t.id === "tab-running");
  const bgTab = state.tabs.find(t => t.id === "tab-bg");
  const askTab = state.tabs.find(t => t.id === "tab-ask");
  assert.equal(runningTab.busy, true);
  assert.equal(bgTab.busy, true);
  assert.equal(bgTab.streaming, false);
  assert.ok(askTab?.ask?.title);
  assert.ok(home.entries.some(e => e.live));
  assert.ok(home.entries.some(e => e.asks));
  assert.ok(home.entries.some(e => !e.live && !e.tab));

  // Focus tab-running to verify live bash action + live subagent + detail reply
  peer.app(JSON.stringify({ do: "focus", tab: "tab-running" }));
  const rowsFrame = frames.filter(f => f.t === "rows" && f.tab === "tab-running").at(-1);
  assert.ok(rowsFrame.rows.some(r => r.kind === "run" && r.live));
  assert.ok(rowsFrame.rows.some(r => r.kind === "peer" && r.exchange?.scope === "subagent" && r.exchange?.live));

  peer.app(JSON.stringify({ do: "detail", id: "req-det", tab: "tab-running", key: "run-3-a3" }));
  const detReply = frames.find(f => f.t === "reply" && f.id === "req-det");
  assert.ok(detReply?.result?.args?.includes("go test -race"));
  assert.ok(detReply?.result?.output?.includes("TestMiddlewareKeyRotation"));
});

test("createMockPeer handles mcp, mcp.add, mcp.toggle, mcp.logout, and mcp.remove", () => {
  const { peer, replyFor } = makePeer();

  // Default 3 mock MCP servers
  peer.app(JSON.stringify({ do: "mcp", id: "mcp-1" }));
  const initial = replyFor("mcp-1").result;
  assert.deepEqual(
    initial.map(s => s.name),
    ["notion", "linear", "filesystem"],
  );
  assert.equal(initial[0].signed_in, true);
  assert.equal(initial[1].signed_in, false);
  assert.equal(initial[2].command, "npx");
  assert.equal(initial[2].synced, false);

  // Add a remote URL server
  peer.app(JSON.stringify({ do: "mcp.add", id: "mcp-add", name: "sentry", url: "https://mcp.sentry.dev/mcp" }));
  assert.equal(replyFor("mcp-add").result.ok, true);

  // Toggle notion off
  peer.app(JSON.stringify({ do: "mcp.toggle", id: "mcp-toggle", name: "notion", on: false }));
  assert.equal(replyFor("mcp-toggle").result.enabled, false);

  // Sign out notion
  peer.app(JSON.stringify({ do: "mcp.logout", id: "mcp-logout", name: "notion" }));
  assert.equal(replyFor("mcp-logout").result.ok, true);

  // Remove linear
  peer.app(JSON.stringify({ do: "mcp.remove", id: "mcp-remove", name: "linear" }));
  assert.equal(replyFor("mcp-remove").result.ok, true);

  // Verify updated list
  peer.app(JSON.stringify({ do: "mcp", id: "mcp-2" }));
  const after = replyFor("mcp-2").result;
  assert.deepEqual(
    after.map(s => s.name),
    ["notion", "filesystem", "sentry"],
  );
  const notion = after.find(s => s.name === "notion");
  assert.equal(notion.enabled, false);
  assert.equal(notion.signed_in, false);
  const sentry = after.find(s => s.name === "sentry");
  assert.equal(sentry.oauth, true);
  assert.equal(sentry.synced, true);
});


test("createMockPeer answers as the view does: per-tab answer, invitation in state, mcp.toggle `on`, sign-in, nav, start", () => {
  globalThis.window ??= {};
  const frames = [];
  const peer = createMockPeer({ emit: raw => frames.push(JSON.parse(raw)), demo: "running" });
  const state = () => frames.filter(f => f.t === "state").at(-1);
  const reply = id => frames.find(f => f.t === "reply" && f.id === id);
  peer.app(JSON.stringify({ do: "hello" }));

  // The answer clears the ask of the tab it names, not the first tab's.
  assert.deepEqual(state().tabs.find(t => t.id === "tab-ask").ask.choices, ["Approve dry-run", "Skip"]);
  peer.app(JSON.stringify({ do: "answer", tab: "tab-ask", value: "Skip" }));
  assert.equal(state().tabs.find(t => t.id === "tab-ask").ask, null);

  // invite keeps {code, expires} in the state, before its reply.
  peer.app(JSON.stringify({ do: "invite", id: "inv" }));
  const at = frames.findIndex(f => f.t === "reply" && f.id === "inv");
  const inv = frames.slice(0, at).filter(f => f.t === "state").at(-1).invitation;
  assert.match(inv.code, /^orb-mitosis:v1:/);
  assert.ok(inv.expires > Date.now() / 1000);

  // mcp.toggle takes the wanted state in `on` and refuses without it, as the view does.
  peer.app(JSON.stringify({ do: "mcp.toggle", id: "t1", name: "notion", enabled: false }));
  assert.match(reply("t1").error, /enabled state/);
  peer.app(JSON.stringify({ do: "mcp.toggle", id: "t2", name: "notion", on: false }));
  assert.equal(reply("t2").result.enabled, false);

  // An MCP sign-in runs through the state's login and leaves the server signed in.
  peer.app(JSON.stringify({ do: "login", machine: "m", provider: "mcp:linear", auth: "oauth" }));
  assert.equal(state().login.state, "starting");
  peer.app(JSON.stringify({ do: "login.answer", text: "code-123" }));
  assert.equal(state().login.state, "done");
  peer.app(JSON.stringify({ do: "mcp", id: "l" }));
  assert.equal(reply("l").result.find(s => s.name === "linear").signed_in, true);
  peer.app(JSON.stringify({ do: "login.cancel" }));
  assert.equal(state().login, undefined);

  // Commands that open a screen answer {nav}; start opens a tab with the first message.
  peer.app(JSON.stringify({ do: "send", id: "n", text: "/mcp" }));
  assert.equal(reply("n").result.nav, "mcp");
  peer.app(JSON.stringify({ do: "start", id: "s", machine: "orb:ed25519:ORDLAB0300000000000000000000000000000000004", text: "hello there" }));
  const id = reply("s").result.tab;
  assert.equal(state().tabs.find(t => t.id === id).where, "ordalie-lab-3");
});

test("createMockPeer handles fs.list, fs.read, fs.write with conflict, and fs.delete", () => {
  const { peer, replyFor } = makePeer();

  peer.app(JSON.stringify({ do: "fs.list", id: "fl1", machine: "mitosis", path: "" }));
  const root = replyFor("fl1").result;
  assert.equal(root.entries.some(e => e.name === "notes" && e.dir), true);

  peer.app(JSON.stringify({ do: "fs.read", id: "fr1", machine: "mitosis", path: "notes/todo.md" }));
  const read1 = replyFor("fr1").result;
  assert.equal(read1.name, "todo.md");
  assert.equal(read1.mime, "text/markdown");
  assert.ok(read1.content.includes("Mitosis Shared Notes"));

  // Stale mod_time triggers conflict
  peer.app(JSON.stringify({ do: "fs.write", id: "fw-conflict", machine: "mitosis", path: "notes/todo.md", content: "stale", mod_time: read1.mod_time - 1 }));
  assert.equal(replyFor("fw-conflict").result.error, "conflict");

  // Matching mod_time succeeds
  peer.app(JSON.stringify({ do: "fs.write", id: "fw-ok", machine: "mitosis", path: "notes/todo.md", content: "# Updated\n", mod_time: read1.mod_time }));
  assert.equal(replyFor("fw-ok").result.path, "notes/todo.md");

  peer.app(JSON.stringify({ do: "fs.delete", id: "fd1", machine: "mitosis", path: "notes/todo.md" }));
  assert.equal(replyFor("fd1").result.ok, true);

  peer.app(JSON.stringify({ do: "fs.read", id: "fr2", machine: "mitosis", path: "notes/todo.md" }));
  assert.equal(replyFor("fr2").result.error, "not_found");
});

test("createMockPeer handles edit and branch rotation on user messages", () => {
  const { peer, frames, replyFor } = makePeer();
  peer.app(JSON.stringify({ do: "send", id: "s1", tab: "tab-heavy", text: "original prompt" }));
  const sentFrame = [...frames].reverse().find(f => f.t === "rows" && f.tab === "tab-heavy");
  const entryId = sentFrame.rows.at(-1).entry_id;
  assert.ok(entryId);

  peer.app(JSON.stringify({ do: "edit", id: "e1", tab: "tab-heavy", entry_id: entryId, text: "edited prompt" }));
  const editRes = replyFor("e1").result;
  assert.equal(editRes.ok, true);
  assert.notEqual(editRes.entry_id, entryId);

  const editedFrame = [...frames].reverse().find(f => f.t === "rows" && f.tab === "tab-heavy");
  const editedRow = editedFrame.rows.at(-1);
  assert.equal(editedRow.text, "edited prompt");
  assert.deepEqual(editedRow.branches, [entryId, editRes.entry_id]);

  peer.app(JSON.stringify({ do: "branch", id: "b1", tab: "tab-heavy", entry_id: entryId }));
  assert.equal(replyFor("b1").result.ok, true);
  const switchedFrame = [...frames].reverse().find(f => f.t === "rows" && f.tab === "tab-heavy");
  assert.equal(switchedFrame.rows.at(-1).text, "original prompt");
});

test("createMockPeer handles fs.find with fuzzy matching across shared and peer files", () => {
  const { peer, replyFor } = makePeer();
  peer.app(JSON.stringify({ do: "fs.find", id: "ff1", machine: "mitosis", path: "", query: "todo", limit: 20 }));
  const res1 = replyFor("ff1").result;
  assert.equal(res1.root, "");
  assert.ok(Array.isArray(res1.matches));
  assert.ok(res1.matches.some(m => m.path === "notes/todo.md" && m.name === "todo.md" && !m.dir));

  peer.app(JSON.stringify({ do: "fs.find", id: "ff2", machine: "mitosis", path: "", query: "notes", limit: 20 }));
  const res2 = replyFor("ff2").result;
  assert.ok(res2.matches.some(m => m.rel === "notes" && m.dir === true));
});

test("createMockPeer invite with browser: true returns orb.ordalie.com/#join= URL", () => {
  const { peer, replyFor, frames } = makePeer();
  peer.app(JSON.stringify({ do: "invite", id: "inv-b1", browser: true }));
  const res = replyFor("inv-b1").result;
  assert.equal(res.browser_remote, true);
  assert.ok(res.browser_code.startsWith("orb-mitosis:v1:"));
  assert.equal(res.browser_url, `https://orb.ordalie.com/#join=${res.browser_code}`);
  const st = [...frames].reverse().find(f => f.t === "state");
  assert.equal(st.invitation.browser_url, res.browser_url);
});

test("createMockPeer supports demo=subagents preset with 3 stacked parallel subagents", () => {
  const frames = [];
  const peer = createMockPeer({ emit: s => frames.push(JSON.parse(s)), rowCount: 10, demo: "subagents" });
  peer.app(JSON.stringify({ do: "hello", budget: 6 }));
  const st = [...frames].reverse().find(f => f.t === "state");
  assert.equal(st.tabs.length, 1);
  assert.equal(st.tabs[0].processes.length, 3);
  assert.deepEqual(
    st.tabs[0].processes.map(p => [p.verb, p.state]),
    [
      ["scout", "completed"],
      ["worker", "running"],
      ["reviewer", "running"],
    ],
  );
  const rowsFrame = frames.find(f => f.t === "rows" && f.tab === "tab-subagents");
  const peerRow = rowsFrame?.rows?.find(r => r.kind === "peer");
  assert.ok(peerRow?.exchange?.children?.length === 3);
  assert.equal(peerRow.exchange.text, undefined);
});

test("createMockPeer supports standalone browser mode with local API keys", async () => {
  const frames = [];
  const peer = createMockPeer({ emit: s => frames.push(JSON.parse(s)), demo: "standalone" });
  peer.app(JSON.stringify({ do: "hello", budget: 6 }));
  const home = [...frames].reverse().find(f => f.t === "home");
  assert.equal(home.machines.length, 1);
  assert.equal(home.machines[0].self, true);
  assert.deepEqual(JSON.parse(await peer.models()).models, []);

  const saved = JSON.parse(await peer.setKey("anthropic", "sk-ant-test"));
  assert.ok(saved.models.some(m => m.id.startsWith("anthropic/") && m.name));
  assert.equal(JSON.parse(await peer.accounts()).length, 1);

  const cleared = JSON.parse(await peer.removeAccount("anthropic", "default"));
  assert.deepEqual(cleared.models, []);
});
