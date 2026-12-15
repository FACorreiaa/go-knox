// Service worker, rendered by the server (handlers/pwa). The server fills in
// CACHE, PRECACHE, OFFLINE_URL and CACHE_PREFIX below as JSON. CACHE changes whenever the Vite build or
// a PWA file changes, so a new deploy installs a new worker and drops the old
// cache.
//
// What it does, and all it does:
//   - precaches the built Vite assets, the offline page and the icons;
//   - serves navigations from the network, with the offline page as the
//     fallback when the network fails;
//   - serves precached files cache-first.
// Everything else (pages fetched by Inertia, API calls, /broadcast, POSTs,
// other origins) goes to the network untouched and is never cached.

const CACHE = {{.Cache}};
const PRECACHE = {{.Precache}};
const OFFLINE_URL = {{.Offline}};
const CACHE_PREFIX = {{.Prefix}};

// install: fill the cache, then take over without waiting for old tabs.
self.addEventListener("install", (event) => {
  event.waitUntil(
    caches
      .open(CACHE)
      .then((cache) => cache.addAll(PRECACHE))
      .then(() => self.skipWaiting()),
  );
});

// activate: delete the caches of earlier versions, then control open tabs.
self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) =>
        Promise.all(
          keys
            .filter((key) => key.startsWith(CACHE_PREFIX) && key !== CACHE)
            .map((key) => caches.delete(key)),
        ),
      )
      .then(() => self.clients.claim()),
  );
});

// cached looks request up in this version's cache only. caches.match would
// search every cache, including another version's.
const cached = (request) =>
  caches.open(CACHE).then((cache) => cache.match(request));

// fetch: see the list at the top of this file.
self.addEventListener("fetch", (event) => {
  const request = event.request;
  if (request.method !== "GET") return;

  const url = new URL(request.url);
  if (url.origin !== self.location.origin) return;

  if (request.mode === "navigate") {
    event.respondWith(fetch(request).catch(() => cached(OFFLINE_URL)));
    return;
  }

  if (PRECACHE.includes(url.pathname)) {
    event.respondWith(
      cached(request).then((hit) => hit || fetch(request)),
    );
  }
  // Anything else: not handled, so the browser goes to the network.
});
