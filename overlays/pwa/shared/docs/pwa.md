# PWA

`--pwa` makes the app installable and gives it an offline page. It adds a web
manifest, a service worker and icons. The worker is registered in production
builds only; `npm run dev` never registers one.

## What is cached

The service worker precaches exactly three things:

- the assets listed in `public/build/manifest.json` (the Vite build);
- the offline page, `/pwa/offline.html`;
- the icons in `public/pwa/`.

Those are served cache-first. Page navigations always go to the network and
fall back to the offline page only when the network fails. Nothing else is ever
cached: Inertia page fetches, API calls, `/broadcast`, forms and other POSTs,
and other origins all go to the network untouched. A dashboard visit back
online is always fresh.

## How a deploy replaces the cache

The cache name is derived from the Vite build and the PWA files, so a new
build gives a new name. `/sw.js` is served with `Cache-Control: no-cache`, so
browsers see the new worker on the next visit. It installs, takes over, and
deletes the old `goknox-pwa-*` caches. Reload twice after a deploy to see it.

## A worker that will not go away

Any production build served on localhost (`go run . serve` after `vp build`,
`scripts/ssr-dev.sh`, docker) registers a worker that stays in that browser.
A later `npm run dev` session on the same address may then show the offline
page when air restarts the server. To remove it: DevTools, Application,
Service workers, Unregister (and Clear storage), or use a fresh browser profile.

## Replacing the icons

Overwrite the files in `public/pwa/` and keep the same names and sizes:

- `icon-192.png` (192x192)
- `icon-512.png` (512x512)
- `icon-maskable-512.png` (512x512, keep the artwork inside the central safe area)
- `apple-touch-icon.png` (180x180)

## Theme colour

`theme-color` is set in two places: the head tags (`views/layouts/head_extras.templ`
for Templ, `views/head_extras.html` for Inertia) and the manifest in
`handlers/pwa`. Change both together.

## Push notifications

Push comes in a later phase. It will extend `handlers/pwa/sw.js`.
