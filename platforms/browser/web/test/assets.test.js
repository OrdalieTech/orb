import test from "node:test";
import assert from "node:assert/strict";
import { collectConversationAssets, collectGalleryItems, resolveAssetPath } from "../src/lib/assets.js";

test("collectConversationAssets extracts inline markdown images, media files, and code edits newest-first", () => {
  const rows = [
    { kind: "you", text: "Render shot", images: ["ref-1"] },
    {
      kind: "run",
      actions: [
        { verb: "read", did: "read", target: "platforms/desktop/overview.go:1-40", result: "40 ln" },
        { verb: "edit", did: "edited", target: "platforms/desktop/overview.go", result: "+24 -11" },
        { verb: "write", did: "edited", target: "/tmp/out/preview.png", result: "+12 KB" },
        { verb: "write", did: "edited", target: "/tmp/out/report.pdf", result: "+80 KB" },
      ],
    },
    {
      kind: "md",
      block: { type: "image", text: "Desktop dark", src: "/tmp/out/desktop-dark.png" },
    },
  ];

  const assets = collectConversationAssets(rows, "/home/ordalie/orb-main");
  assert.equal(assets.media.length, 4);
  assert.equal(assets.media[0].label, "Desktop dark");
  assert.equal(assets.media[0].ref, "file:/tmp/out/desktop-dark.png");
  assert.ok(assets.media.some(m => m.kind === "pdf" && m.path === "/tmp/out/report.pdf"));
  assert.ok(assets.media.some(m => m.ref === "ref-1"));

  assert.equal(assets.files.length, 1);
  const ov = assets.files.find(f => f.name === "overview.go");
  assert.equal(ov.verb, "edited");
  assert.equal(ov.result, "+24 -11");
  assert.equal(ov.fullPath, "/home/ordalie/orb-main/platforms/desktop/overview.go");
  assert.equal(assets.total, assets.media.length + assets.files.length);

  const gallery = collectGalleryItems(rows, "/home/ordalie/orb-main");
  assert.deepEqual(gallery.refs, ["ref-1", "file:/tmp/out/preview.png", "file:/tmp/out/desktop-dark.png"]);
  assert.equal(gallery.labels[2], "Desktop dark");
});

test("collectConversationAssets detects local media paths mentioned in prose and ignores URLs", () => {
  const rows = [
    {
      kind: "md",
      block: {
        type: "p",
        spans: [
          { text: "Saved renders to " },
          { text: "/home/ordalie/artifacts/shot-dark.png", code: true },
          { text: " and ./out/icon.svg (not https://example.com/remote.png)." },
        ],
      },
    },
  ];
  const assets = collectConversationAssets(rows, "/work/orb");
  assert.equal(assets.media.length, 2);
  assert.deepEqual(
    assets.media.map(m => m.path).sort(),
    ["/home/ordalie/artifacts/shot-dark.png", "/work/orb/out/icon.svg"],
  );
});

test("resolveAssetPath preserves absolute paths and web URLs", () => {
  assert.equal(resolveAssetPath("./out/shot.png", "/work/app/"), "/work/app/out/shot.png");
  assert.equal(resolveAssetPath("/tmp/a.png:12", "/work/app"), "/tmp/a.png");
  assert.equal(resolveAssetPath("https://example.com/a.png", "/work/app"), "https://example.com/a.png");
});
