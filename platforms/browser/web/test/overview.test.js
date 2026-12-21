import test from "node:test";
import assert from "node:assert/strict";
import { overviewFolder, overviewTurn } from "../src/lib/overview.js";

test("overviewTurn classifies asking, running, finished with failures, and idle", () => {
  const doneRows = [
    { kind: "you", text: "Fix billing query" },
    { kind: "run", say: [{ t: "Read 2 files, edited " }, { t: "bill.sql", c: true }, { t: ", ran 1 command" }], failed: 1 },
    { kind: "md", block: { type: "p", spans: [{ t: "Patched index and reran suite." }] } },
  ];
  const done = overviewTurn({ id: "t1", unread: 2, loaded: true }, doneRows);
  assert.equal(done.status, "done");
  assert.equal(done.finished, true);
  assert.equal(done.failed, 1);
  assert.match(done.preview, /Patched index/);

  const running = overviewTurn({ id: "t2", busy: true, processes: [{ verb: "bash", target: "go test ./..." }] }, []);
  assert.equal(running.status, "running");
  assert.equal(running.liveStep, "bash · go test ./...");

  const asking = overviewTurn({ id: "t3", ask: { title: "Deploy staging?" } }, doneRows);
  assert.equal(asking.status, "input");
  assert.equal(asking.preview, "Deploy staging?");

  const blank = overviewTurn({ id: "t4", loaded: true }, []);
  assert.equal(blank.status, "idle");
  assert.equal(blank.finished, false);
});

test("overviewFolder names the folder concisely", () => {
  assert.equal(overviewFolder("/home/ordalie/orb-main/"), "orb-main");
  assert.equal(overviewFolder("/"), "");
});
