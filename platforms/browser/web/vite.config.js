import { defineConfig } from "vite";
import { svelte } from "@sveltejs/vite-plugin-svelte";
import { readFile } from "node:fs/promises";
import { basename, join } from "node:path";

// Dev server only: `?replay=<scenario>` reads replay/<scenario>.jsonl, served from ORB_REPLAY_DIR
// (the desktop live harness's ORB_LIVE_LINES output). Never part of a build.
const replays = {
  name: "orb-replays",
  apply: "serve",
  configureServer(server) {
    server.middlewares.use("/replay/", async (req, res) => {
      const dir = process.env.ORB_REPLAY_DIR;
      const name = basename(decodeURIComponent((req.url || "").split("?")[0]));
      if (!dir || !name.endsWith(".jsonl")) {
        res.statusCode = 404;
        res.end("set ORB_REPLAY_DIR to the folder of recordings");
        return;
      }
      try {
        res.setHeader("content-type", "application/x-ndjson");
        res.end(await readFile(join(dir, name)));
      } catch {
        res.statusCode = 404;
        res.end(`no recording ${name} in ${dir}`);
      }
    });
  },
};

export default defineConfig({
  base: "./",
  plugins: [svelte(), replays],
  build: {
    target: "es2022",
    assetsDir: "",
    sourcemap: false,
    cssCodeSplit: true,
    rollupOptions: {
      output: {
        entryFileNames: "app-[hash].js",
        chunkFileNames: "chunk-[name]-[hash].js",
        assetFileNames: "asset-[name]-[hash][extname]",
      },
    },
  },
});
