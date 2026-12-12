const CACHE_NAME = "orb-shell-v1";
const CACHE_PREFIX = "orb-shell-";

const STATIC_ASSET_RE =
  /(?:^|\/)(?:app-[^/]+\.js|chunk-[^/]+\.js|asset-[^/]+\.css|peer\.wasm\.gz|wasm_exec\.js|helpers\.js|peer\.js|ubuntu_sans_mono\.ttf|ordalie\.svg|[^/]+\.png|manifest\.webmanifest)$/;

self.addEventListener("install", () => {
  self.skipWaiting();
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) =>
        Promise.all(
          keys
            .filter((k) => k.startsWith(CACHE_PREFIX) && k !== CACHE_NAME)
            .map((k) => caches.delete(k)),
        ),
      )
      .then(() => self.clients.claim()),
  );
});

self.addEventListener("fetch", (event) => {
  const { request } = event;
  if (request.method !== "GET") return;

  const url = new URL(request.url);
  if (url.origin !== self.location.origin) return;
  if (url.protocol !== "http:" && url.protocol !== "https:") return;
  if (url.pathname.includes("/api/") || url.searchParams.has("mock")) return;

  const isNavigation =
    request.mode === "navigate" ||
    url.pathname.endsWith("/") ||
    url.pathname.endsWith("/index.html");

  if (isNavigation) {
    event.respondWith(
      fetch(request)
        .then((response) => {
          if (response && response.ok) {
            const copy = response.clone();
            caches.open(CACHE_NAME).then((cache) => cache.put(request, copy));
          }
          return response;
        })
        .catch(() =>
          caches.open(CACHE_NAME).then((cache) => cache.match(request)),
        ),
    );
    return;
  }

  if (STATIC_ASSET_RE.test(url.pathname)) {
    event.respondWith(
      caches.open(CACHE_NAME).then((cache) =>
        cache.match(request).then((cached) => {
          // browser-dist names each release directory by version and content digest.
          // In particular, never re-download peer.wasm.gz for a cache hit on the same release.
          if (cached && /\/\d+\.\d+\.\d+[^/]*-[a-f0-9]{12}\/[^/]+$/.test(url.pathname)) return cached;
          const networkFetch = fetch(request)
            .then((response) => {
              if (response && response.ok) {
                event.waitUntil(cache.put(request, response.clone()).catch(() => {}));
              }
              return response;
            })
            .catch(() => cached);

          if (cached) {
            event.waitUntil(networkFetch);
            return cached;
          }
          return networkFetch;
        }),
      ),
    );
  }
});
