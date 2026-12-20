import test from "node:test";
import assert from "node:assert/strict";
import { ICONS, modelGroups, modelName, SECTIONS, windowUsed } from "../src/lib/settings.js";

test("the Settings nav lists its eight sections, each with a kanji and a 16px icon", () => {
  assert.deepEqual(SECTIONS.map(s => s.id), ["general", "providers", "usage", "machines", "plugins", "mcp", "mitosis", "shortcuts"]);
  assert.deepEqual(SECTIONS.map(s => s.kanji), ["一般", "接続", "活動限界", "端末", "拡張", "連携", "同期", "鍵盤"]);
  for (const s of SECTIONS) assert.ok(ICONS[s.id], s.id);
});

test("a provider's 5-hour window used comes from its account in use, amber from 50%", () => {
  const accounts = [
    { provider: "anthropic", active: false, windows: [{ name: "5h", left: 10 }] },
    { provider: "anthropic", active: true, windows: [{ name: "7d", left: 59 }, { name: "5h", left: 58 }] },
    { provider: "openai-codex", active: true, windows: [{ name: "5h", left: 33 }] },
    { provider: "google", active: true },
  ];
  assert.deepEqual(windowUsed(accounts, "anthropic"), { name: "5h", pct: 42, amber: false });
  assert.deepEqual(windowUsed(accounts, "openai-codex"), { name: "5h", pct: 67, amber: true });
  assert.equal(windowUsed(accounts, "google"), null);
  assert.equal(windowUsed(accounts, "mistral"), null);
  assert.equal(windowUsed([{ provider: "x", windows: [{ name: "5h", left: 50 }] }], "x").amber, true);
});

test("the model panel groups by provider, the current one first, and typing filters at once", () => {
  const models = ["openai/gpt-6-mini", "anthropic/claude-opus-5-5", "anthropic/claude-sonnet-4-6", "google/gemini-3-pro", "openai/gpt-6.3-astra"];
  const all = modelGroups(models, "", "anthropic/claude-opus-5-5");
  assert.deepEqual(all.map(g => g.provider), ["anthropic", "openai", "google"]);
  assert.deepEqual(all[1].models, ["openai/gpt-6-mini", "openai/gpt-6.3-astra"]);
  const typed = modelGroups(models, "sonnet", "openai/gpt-6-mini");
  assert.deepEqual(typed, [{ provider: "anthropic", models: ["anthropic/claude-sonnet-4-6"] }]);
  assert.deepEqual(modelGroups(models, "zzz"), []);
  assert.equal(modelName("anthropic/claude-opus-5-5"), "claude-opus-5-5");
  assert.equal(modelName("openrouter/anthropic/claude"), "anthropic/claude");
});
