import test from "node:test";
import assert from "node:assert/strict";
import { stripAnsi, hasVisibleText, named, tidy, peerActivity, busyActivity, collectTabActivity } from "../src/lib/utils.js";

test("stripAnsi removes CSI escape sequences and bare SGR codes", () => {
  assert.equal(stripAnsi("\x1b[1;32mhello\x1b[0m world"), "hello world");
  assert.equal(stripAnsi("[38;5;240mdim[0m"), "dim");
  assert.equal(stripAnsi(""), "");
});

test("hasVisibleText ignores lone status dots/ANSI and detects real text", () => {
  assert.equal(hasVisibleText(["○"]), false);
  assert.equal(hasVisibleText(["●"]), false);
  assert.equal(hasVisibleText(["\x1b[32m●\x1b[0m   "]), false);
  assert.equal(hasVisibleText([]), false);
  assert.equal(hasVisibleText(["○ 2 tasks"]), true);
  assert.equal(hasVisibleText(["\x1b[1mready\x1b[0m"]), true);
});

test("named capitalizes first character and defaults to New session", () => {
  assert.equal(named("deploy check"), "Deploy check");
  assert.equal(named(""), "New session");
  assert.equal(named(null), "New session");
});

test("tidy replaces /Users/<name> and /home/<name> with ~", () => {
  assert.equal(tidy("/Users/alice/dev/orb"), "~/dev/orb");
  assert.equal(tidy("/home/bob/work"), "~/work");
  assert.equal(tidy("/srv/agents/buzz"), "/srv/agents/buzz");
  assert.equal(tidy(""), "");
});

test("peerActivity distinguishes working agents from idle open processes", () => {
  assert.deepEqual(peerActivity(null), { working: 0, open: 0, label: "" });
  assert.deepEqual(peerActivity({ running: [] }), { working: 0, open: 0, label: "" });
  assert.deepEqual(
    peerActivity({ running: [{ busy: true }] }),
    { working: 1, open: 0, label: "1 working" },
  );
  assert.deepEqual(
    peerActivity({ running: [{ busy: true }, { busy: true }, { busy: false }] }),
    { working: 2, open: 1, label: "2 working · 1 open" },
  );
  assert.deepEqual(
    peerActivity({ running: [{ busy: false }, { busy: false }] }),
    { working: 0, open: 2, label: "2 open" },
  );
});

test("busyActivity returns active tool verb, live run now, tab status, or working", () => {
  assert.equal(busyActivity({ busy: false }, []), "");
  assert.equal(busyActivity({ busy: true }, []), "working");
  assert.equal(busyActivity({ busy: true, status: "analyzing diff…" }, []), "analyzing diff…");
  assert.equal(
    busyActivity({ busy: true }, [
      { kind: "run", live: true, now: "bash · running", actions: [] },
    ]),
    "bash · running",
  );
  assert.equal(
    busyActivity({ busy: true }, [
      {
        kind: "run",
        live: true,
        now: "",
        actions: [
          { verb: "read", live: false },
          { verb: "bash", live: true },
        ],
      },
    ]),
    "bash · running",
  );
});

test("collectTabActivity returns empty when idle or plain thinking with no child processes", () => {
  assert.deepEqual(collectTabActivity(null, []), { input: null, processes: [], summary: "" });

  const idle = collectTabActivity(
    { id: "t1", title: "idle", busy: false, ask: null },
    [{ k: "r1", kind: "run", live: true, actions: [{ k: "a1", verb: "bash", target: "go test", live: true }] }],
  );
  assert.equal(idle.input, null);
  assert.deepEqual(idle.processes, []);
  assert.equal(idle.summary, "");

  const thinking = collectTabActivity(
    { id: "t-bg", title: "audit SQL", busy: true, streaming: true, ask: null, status: "analyzing diff…" },
    [{ k: "r1", kind: "run", live: true, actions: [{ k: "a1", verb: "read", target: "a.go", live: false }] }],
  );
  assert.equal(thinking.input, null);
  assert.deepEqual(thinking.processes, []);
  assert.equal(thinking.summary, "");
});

test("collectTabActivity collects live tools, live subagents, and pending input for a single tab", () => {
  const tab = { id: "t-run", title: "refactor auth", busy: true, ask: null, status: "" };
  const rows = [
    {
      k: "r1",
      kind: "run",
      live: true,
      actions: [
        { k: "a1", verb: "read", target: "auth.go", live: false },
        { k: "a2", verb: "bash", target: "go test -race ./internal/auth/...", live: true },
      ],
    },
    {
      k: "r2",
      kind: "peer",
      live: true,
      exchange: { scope: "subagent", who: "scout", text: "inspect locks", steps: "read auth.go", live: true },
    },
  ];

  const res = collectTabActivity(tab, rows);
  assert.equal(res.input, null);
  assert.equal(res.processes.length, 2);
  assert.equal(res.processes[0].verb, "bash");
  assert.equal(res.processes[0].target, "go test -race ./internal/auth/...");
  assert.equal(res.processes[0].kind, "action");
  assert.equal(res.processes[1].kind, "subagent");
  assert.equal(res.processes[1].verb, "scout");
  assert.equal(res.summary, "bash: go test -race ./internal/auth/... · scout");

  const askRes = collectTabActivity(
    { id: "t-ask", title: "release preflight", busy: false, ask: { title: "Approve migration lock check?" } },
    [],
  );
  assert.deepEqual(askRes.input, { prompt: "Approve migration lock check?" });
  assert.deepEqual(askRes.processes, []);
  assert.equal(askRes.summary, "input · Approve migration lock check?");
});
