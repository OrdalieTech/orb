import test from "node:test";
import assert from "node:assert/strict";
import { ICONS, modelGroups, modelName, SECTIONS, windowUsed } from "../src/lib/settings.js";

test("the Settings nav lists its seven sections, each with a kanji and a 16px icon", () => {
  assert.deepEqual(SECTIONS.map(s => s.id), ["general", "providers", "usage", "mitosis", "plugins", "mcp", "shortcuts"]);
  assert.deepEqual(SECTIONS.map(s => s.kanji), ["一般", "接続", "活動限界", "同期", "拡張", "連携", "鍵盤"]);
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

const MODELS = [
  { id: "openai/gpt-6.3-astra", name: "GPT-6.3 Astra", score: 53 },
  { id: "openai/gpt-5.4", name: "GPT-5.4", score: 48, older: true },
  { id: "anthropic/claude-opus-5-6", name: "Claude Opus 5.6", score: 55 },
  { id: "anthropic/claude-opus-4-8", name: "Claude Opus 4.8", score: 47, older: true },
  { id: "google/gemini-3-pro", name: "Gemini 3 Pro", score: 40, older: true },
];
const ids = list => list.groups.map(g => [g.provider, ...g.models.map(m => m.id.split("/")[1])]);

test("the model panel lists current models, the conversation's provider first, and counts the older ones", () => {
  const list = modelGroups(MODELS, { current: "anthropic/claude-opus-5-6" });
  assert.deepEqual(ids(list), [["anthropic", "claude-opus-5-6"], ["openai", "gpt-6.3-astra"]]);
  assert.equal(list.hidden, 3);
});

test("the current and the default model stay listed when older", () => {
  const list = modelGroups(MODELS, { current: "anthropic/claude-opus-4-8", def: "openai/gpt-5.4" });
  assert.deepEqual(ids(list), [["anthropic", "claude-opus-5-6", "claude-opus-4-8"], ["openai", "gpt-6.3-astra", "gpt-5.4"]]);
  assert.equal(list.hidden, 1);
});

test("unfolding puts the older models in their provider's group", () => {
  const list = modelGroups(MODELS, { older: true });
  assert.deepEqual(ids(list), [["openai", "gpt-6.3-astra", "gpt-5.4"], ["anthropic", "claude-opus-5-6", "claude-opus-4-8"], ["google", "gemini-3-pro"]]);
  assert.equal(list.hidden, 0);
});

test("typing searches the older models too", () => {
  const list = modelGroups(MODELS, { query: "opus 4.8" });
  assert.deepEqual(ids(list), [["anthropic", "claude-opus-4-8"]]);
  assert.equal(list.hidden, 0);
  assert.deepEqual(modelGroups(MODELS, { query: "zzz" }).groups, []);
});

test("a model is written by its name, or its id without the provider when unknown", () => {
  assert.equal(modelName("anthropic/claude-opus-5-6", MODELS), "Claude Opus 5.6");
  assert.equal(modelName("anthropic/claude-opus-5-5", MODELS), "claude-opus-5-5");
  assert.equal(modelName("openrouter/anthropic/claude"), "anthropic/claude");
  assert.equal(modelName("gpt-5.4"), "gpt-5.4");
  assert.equal(modelName(""), "");
});
