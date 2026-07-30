// __BUILD_ID__ is replaced with a per-build token at build time so each deploy
// activates a fresh cache and the activate handler purges older builds' caches.
const shellCache = "gitviewer-shell-__BUILD_ID__";
const shellAssets = [
  "/",
  "/manifest.webmanifest",
  "/icons/gitviewer.svg",
  "/icons/gitviewer-192.png",
  "/icons/gitviewer-512.png",
];

self.addEventListener("install", (event) => {
  event.waitUntil(
    caches
      .open(shellCache)
      .then((cache) => cache.addAll(shellAssets))
      .then(() => self.skipWaiting()),
  );
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) =>
        Promise.all(keys.filter((key) => key !== shellCache).map((key) => caches.delete(key))),
      )
      .then(() => self.clients.claim()),
  );
});

self.addEventListener("fetch", (event) => {
  const { request } = event;
  const url = new URL(request.url);
  if (request.method !== "GET" || url.origin !== self.location.origin) return;
  if (url.pathname.startsWith("/api/")) return;

  if (request.mode === "navigate") {
    event.respondWith(
      fetch(request)
        .then((response) => {
          if (response.ok) {
            const copy = response.clone();
            void caches.open(shellCache).then((cache) => cache.put("/", copy));
          }
          return response;
        })
        .catch(() => caches.match("/").then((response) => response ?? Response.error())),
    );
    return;
  }

  if (!["font", "image", "script", "style", "worker"].includes(request.destination)) return;
  event.respondWith(
    caches.match(request).then(
      (cached) =>
        cached ??
        fetch(request).then((response) => {
          if (response.ok) {
            const copy = response.clone();
            void caches.open(shellCache).then((cache) => cache.put(request, copy));
          }
          return response;
        }),
    ),
  );
});
