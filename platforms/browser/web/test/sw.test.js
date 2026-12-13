import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";
import vm from "node:vm";

test("only immutable release assets skip revalidation on a cache hit", async () => {
  const origin = "https://example.test";
  const handlers = {}, cache = new Map(), requests = [];
  const script = await readFile(new URL("../public/sw.js", import.meta.url), "utf8");
  vm.runInNewContext(script, {
    URL,
    self: { location: { origin }, addEventListener(name, fn) { handlers[name] = fn; } },
    caches: { open: async () => ({
      match: async req => cache.get(req.url),
      put: async (req, res) => cache.set(req.url, res),
    }) },
    fetch: async req => { requests.push(req.url); return new Response("data"); },
  });
  async function load(path) {
    const pending = [];
    handlers.fetch({
      request: new Request(origin + path),
      respondWith: p => pending.push(p),
      waitUntil: p => pending.push(p),
    });
    for (const p of pending) await p;
    assert.equal((await pending[0]).status, 200);
  }
  const wasm = "/0.34.6-384d54642428/peer.wasm.gz";
  await load(wasm);
  await load(wasm);
  assert.equal(requests.length, 1);
  await load(wasm.replace("384d54642428", "aa1122334455"));
  assert.equal(requests.length, 2);
  await load("/peer.js");
  await load("/peer.js");
  assert.equal(requests.length, 4);
  const face = "/0.34.6-384d54642428/asset-iosevka_regular-a7c31.woff2";
  await load(face);
  await load(face);
  assert.equal(requests.length, 5);
});
