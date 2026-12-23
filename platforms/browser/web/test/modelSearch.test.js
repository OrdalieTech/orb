import test from "node:test";
import assert from "node:assert/strict";
import { fuzzyFilterModels } from "../src/lib/modelSearch.js";

const CATALOG = [
  "anthropic/claude-opus-5-5",
  "anthropic/claude-sonnet-4-6",
  "anthropic/claude-haiku-4-5",
  "openai/gpt-5.4",
  "openai/gpt-5.4-mini",
  "openai-codex/gpt-6.2-sol",
  "google/gemini-4-neon",
  "google/gemini-2.5-pro",
  "deepseek/deepseek-r1",
  "deepseek/deepseek-chat-v3",
  "xai/grok-4",
].map(id => ({ id, name: id.split("/")[1] }));

const PROVIDERS = {
  anthropic: "Anthropic",
  openai: "OpenAI",
  "openai-codex": "OpenAI Codex",
  google: "Google",
  deepseek: "DeepSeek",
  xai: "xAI",
};

const getProvider = id => PROVIDERS[id] || "";
const search = (query, models = CATALOG) => fuzzyFilterModels(models, query, getProvider).map(m => m.id);

test("empty or whitespace query returns all models in original order", () => {
  assert.deepEqual(search(""), CATALOG.map(m => m.id));
  assert.deepEqual(search("   "), CATALOG.map(m => m.id));
});

test("separator-agnostic matching handles dots, hyphens, and compact numbers", () => {
  const r54 = search("54");
  assert.equal(r54[0], "openai/gpt-5.4");
  assert.ok(r54.includes("openai/gpt-5.4-mini"));

  assert.equal(search("opus 5.5")[0], "anthropic/claude-opus-5-5");
  assert.equal(search("opus55")[0], "anthropic/claude-opus-5-5");
  assert.equal(search("codex 62")[0], "openai-codex/gpt-6.2-sol");
});

test("multi-token AND matching works in any order", () => {
  const a = search("sonnet anthropic 46");
  const b = search("4.6 sonnet");
  assert.equal(a[0], "anthropic/claude-sonnet-4-6");
  assert.equal(b[0], "anthropic/claude-sonnet-4-6");

  // Non-matching extra token excludes the model
  assert.deepEqual(search("sonnet openai"), []);
});

test("ordered subsequence acronyms match expected models", () => {
  const g4n = search("g4n");
  assert.equal(g4n[0], "google/gemini-4-neon");

  const gem4n = search("gem 4 n");
  assert.equal(gem4n[0], "google/gemini-4-neon");

  const cs46 = search("cs46");
  assert.equal(cs46[0], "anthropic/claude-sonnet-4-6");
});

test("shorthand provider aliases expand properly", () => {
  const oai = search("oai 54");
  assert.equal(oai[0], "openai/gpt-5.4");

  const anth = search("anth haiku");
  assert.equal(anth[0], "anthropic/claude-haiku-4-5");

  const gem = search("gem pro");
  assert.equal(gem[0], "google/gemini-2.5-pro");

  const ds = search("ds r1");
  assert.equal(ds[0], "deepseek/deepseek-r1");
});

test("exact beats prefix, and equal matches keep the view's order, best first", () => {
  const models = ["openai/gpt-5.4-pro-preview", "openai/gpt-5.4-mini", "openai/gpt-5.4"].map(id => ({ id, name: "" }));
  assert.deepEqual(search("gpt-5.4", models), ["openai/gpt-5.4", "openai/gpt-5.4-pro-preview", "openai/gpt-5.4-mini"]);
});

test("a model is found by its name as well as its id", () => {
  const models = [{ id: "bedrock/eu.anthropic.c-46-v1", name: "Claude Sonnet 4.6" }, { id: "openai/gpt-5.4", name: "GPT-5.4" }];
  assert.deepEqual(search("sonnet 4.6", models), ["bedrock/eu.anthropic.c-46-v1"]);
  assert.deepEqual(search("bedrock", models), ["bedrock/eu.anthropic.c-46-v1"]);
});
