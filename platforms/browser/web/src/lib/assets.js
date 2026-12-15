import { base } from "./utils.js";

const IMAGE_EXTS = new Set(["png", "jpg", "jpeg", "webp", "gif", "svg", "bmp", "avif"]);
const VIDEO_EXTS = new Set(["mp4", "webm", "mov", "m4v"]);
const AUDIO_EXTS = new Set(["mp3", "wav", "m4a", "ogg", "flac"]);
const PDF_EXTS = new Set(["pdf"]);

function extOf(p) {
  const clean = (p || "").split(/[?#]/)[0].replace(/:\d+(?:-\d+|:\d+)?$/, "");
  const dot = clean.lastIndexOf(".");
  if (dot < 0 || dot === clean.length - 1) return "";
  return clean.slice(dot + 1).toLowerCase();
}

export function stripLineRange(p) {
  return (p || "").trim().replace(/:\d+(?:-\d+|:\d+)?$/, "");
}

export function isImagePath(p) { return IMAGE_EXTS.has(extOf(p)); }
export function isVideoPath(p) { return VIDEO_EXTS.has(extOf(p)); }
export function isAudioPath(p) { return AUDIO_EXTS.has(extOf(p)); }
export function isPdfPath(p) { return PDF_EXTS.has(extOf(p)); }
export function isMediaPath(p) { return isImagePath(p) || isVideoPath(p) || isAudioPath(p) || isPdfPath(p); }

export function mediaKind(p) {
  if (isImagePath(p)) return "image";
  if (isVideoPath(p)) return "video";
  if (isAudioPath(p)) return "audio";
  if (isPdfPath(p)) return "pdf";
  return "";
}

export function isWebURL(src) {
  return /^https?:\/\//i.test((src || "").trim());
}

export function resolveAssetPath(raw, cwd = "") {
  const clean = stripLineRange(raw);
  if (!clean) return "";
  if (isWebURL(clean) || clean.startsWith("/") || clean.startsWith("~")) return clean;
  const rel = clean.replace(/^\.\//, "");
  return cwd ? `${cwd.replace(/\/+$/, "")}/${rel}` : rel;
}

export function fileRef(fullPath) {
  return isWebURL(fullPath) ? `url:${fullPath}` : `file:${fullPath}`;
}

export function parseFileRef(ref) {
  if (typeof ref !== "string") return null;
  if (ref.startsWith("file:")) return { kind: "file", path: ref.slice(5) };
  if (ref.startsWith("url:")) return { kind: "url", url: ref.slice(4) };
  return null;
}

function collectBlockImages(block, out) {
  if (!block) return;
  if (block.type === "image" && block.src) {
    out.push({ alt: block.text || "", src: block.src });
  }
  if (Array.isArray(block.blocks)) {
    for (const child of block.blocks) collectBlockImages(child, out);
  }
}

const MENTIONED_MEDIA_RE = /(?:~\/|\/|\.\.?\/|[a-zA-Z0-9._-]+\/)[a-zA-Z0-9._/@%+-]+\.(?:png|jpe?g|webp|gif|svg|avif|bmp|mp4|webm|mov|pdf)\b/gi;

function collectBlockText(block, parts) {
  if (!block) return;
  if (Array.isArray(block.spans)) {
    for (const s of block.spans) {
      if (s?.text) parts.push(s.text);
    }
  }
  if (Array.isArray(block.blocks)) {
    for (const child of block.blocks) collectBlockText(child, parts);
  }
  if (Array.isArray(block.rows)) {
    for (const row of block.rows) {
      for (const cell of row || []) {
        for (const s of cell || []) {
          if (s?.text) parts.push(s.text);
        }
      }
    }
  }
}

// Extract local media file paths referenced inside assistant prose/backticks (e.g.
// `/home/ordalie/artifacts/shot.png` or `out/diagram.svg`), excluding URLs and
// explicit ![...](...) images already rendered inline as figures.
export function extractMentionedMedia(block, cwd = "") {
  if (!block || block.type === "image" || block.type === "code" || block.type === "art") return [];
  const parts = [];
  collectBlockText(block, parts);
  if (!parts.length) return [];
  const joined = parts.join(" ");
  const out = [];
  const seen = new Set();
  for (const m of joined.matchAll(MENTIONED_MEDIA_RE)) {
    const raw = m[0];
    const start = m.index || 0;
    // Skip any match inside a URL token (e.g. https://example.com/a/b.png)
    let tokStart = start;
    while (tokStart > 0 && !/[\s"'()[\]<>]/.test(joined[tokStart - 1])) tokStart--;
    if (joined.slice(tokStart, start + raw.length).includes("://")) continue;
    const full = resolveAssetPath(raw, cwd);
    if (!full || seen.has(full)) continue;
    seen.add(full);
    const kind = mediaKind(full);
    if (!kind) continue;
    out.push({
      kind,
      path: full,
      ref: kind === "image" ? fileRef(full) : "",
      label: base(full) || raw,
    });
  }
  return out;
}

// Collect all images (tool attachments + inline markdown images + mentioned image paths +
// written/read image files) in chronological order for unified Lightbox gallery stepping.
export function collectGalleryItems(rows = [], cwd = "") {
  const refs = [];
  const labels = [];
  const seen = new Map();
  const push = (ref, label, explicit = false) => {
    if (!ref) return;
    if (seen.has(ref)) {
      if (explicit && label) labels[seen.get(ref)] = label;
      return;
    }
    seen.set(ref, refs.length);
    refs.push(ref);
    labels.push(label || "");
  };

  for (const r of rows || []) {
    if (!r) continue;
    if (Array.isArray(r.images)) {
      for (const ref of r.images) push(ref, "Image", false);
    }
    if (r.kind === "md" && r.block) {
      const imgs = [];
      collectBlockImages(r.block, imgs);
      for (const img of imgs) {
        const resolved = resolveAssetPath(img.src, cwd);
        push(fileRef(resolved), img.alt || base(resolved) || resolved, Boolean(img.alt));
      }
      for (const m of extractMentionedMedia(r.block, cwd)) {
        if (m.kind === "image" && m.ref) push(m.ref, m.label, false);
      }
    }
    if (r.kind === "run" && Array.isArray(r.actions)) {
      for (const a of r.actions) {
        if (!a?.target || !["write", "edit", "read"].includes(a.verb)) continue;
        const clean = stripLineRange(a.target);
        if (!isImagePath(clean)) continue;
        const full = resolveAssetPath(clean, cwd);
        push(fileRef(full), base(full) || clean, false);
      }
    }
  }
  return { refs, labels };
}

// Collect all media and touched files produced/read in a conversation (newest first, deduplicated).
export function collectConversationAssets(rows = [], cwd = "") {
  const mediaMap = new Map();
  const fileMap = new Map();
  let order = 0;

  const touchMedia = (key, item) => {
    mediaMap.set(key, { ...item, order: ++order });
  };
  const touchFile = (fullPath, item) => {
    const prev = fileMap.get(fullPath);
    // Keep "wrote" / "edited" precedence over a subsequent plain "read" if same file.
    const verb =
      prev && (prev.verb === "wrote" || prev.verb === "edited") && item.verb === "read"
        ? prev.verb
        : item.verb;
    const result = item.result || prev?.result || "";
    fileMap.set(fullPath, { ...item, verb, result, order: ++order });
  };

  for (const r of rows || []) {
    if (!r) continue;
    if (Array.isArray(r.images)) {
      for (const ref of r.images) {
        touchMedia(ref, {
          key: ref,
          kind: "image",
          ref,
          label: "Attached image",
          path: "",
        });
      }
    }
    if (r.kind === "md" && r.block) {
      const imgs = [];
      collectBlockImages(r.block, imgs);
      for (const img of imgs) {
        const resolved = resolveAssetPath(img.src, cwd);
        const ref = fileRef(resolved);
        touchMedia(ref, {
          key: ref,
          kind: "image",
          ref,
          label: img.alt || base(resolved) || resolved,
          path: isWebURL(resolved) ? "" : resolved,
        });
      }
      for (const m of extractMentionedMedia(r.block, cwd)) {
        const key = m.ref || `media:${m.path}`;
        touchMedia(key, {
          key,
          kind: m.kind,
          ref: m.ref,
          label: m.label,
          path: m.path,
        });
      }
    }
    if (r.kind === "run" && Array.isArray(r.actions)) {
      for (const a of r.actions) {
        if (!a?.target || !["write", "edit", "read"].includes(a.verb)) continue;
        const clean = stripLineRange(a.target);
        if (!clean || /\s/.test(clean)) continue;
        const full = resolveAssetPath(clean, cwd);
        const name = base(full) || clean;
        const parent = full.includes("/") ? full.slice(0, full.lastIndexOf("/")) : "";
        const verb = a.verb === "write" ? "wrote" : a.verb === "edit" ? "edited" : "read";
        const mk = mediaKind(clean);
        if (mk) {
          const ref = mk === "image" ? fileRef(full) : "";
          touchMedia(ref || `media:${full}`, {
            key: ref || `media:${full}`,
            kind: mk,
            ref,
            label: name,
            path: full,
          });
        } else {
          touchFile(full, {
            path: clean,
            fullPath: full,
            name,
            dir: parent ? base(parent) : "",
            verb,
            result: a.result || "",
            mediaKind: "",
          });
        }
      }
    }
  }

  const media = [...mediaMap.values()].sort((a, b) => b.order - a.order);
  const files = [...fileMap.values()].sort((a, b) => b.order - a.order);
  return { media, files, total: media.length + files.length };
}
