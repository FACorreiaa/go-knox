# Server-side rendering (SSR)

This app was generated with `--ssr`. A small Node server renders the first HTML of every full page load, so the page shows content before any JavaScript runs. The browser then hydrates that HTML and the app works as before. Inertia visits (clicking a link or posting a form once the app is running) return JSON and render in the browser; they never reach the SSR server.

## How it works

- `resources/js/ssr.tsx` is the server entry. It mirrors `resources/js/app.tsx` without the browser-only parts: the React refresh preamble, the CSS import and the progress bar. Keep the two in step when you change the layout or the title.
- `npx vp build --ssr` builds it into `build/ssr`: `ssr.js` plus its page chunks in `build/ssr/assets`. Every import is inlined (`ssr.noExternal` in `vite.config.ts`), so the bundle runs with plain `node build/ssr/ssr.js` and no `node_modules`. In production builds `@inertiajs/vite` wraps the `createInertiaApp` call in a server that listens on port 13714 and serves `/render` (POST a page object, get `{head, body}`), `/health` and `/shutdown` (any method).
- On a full page load the Go app (gonertia, `services/ssr.go`) posts the page object to `$INERTIA_SSR_URL/render` and puts the returned head tags and body into `views/app.html`. A server-rendered body is `<div data-server-rendered="true" id="app">…</div>`.
- The Go app image stays distroless static, without Node. The SSR server is a separate image, `Dockerfile.ssr` (built on `gcr.io/distroless/nodejs24-debian12:nonroot`).

## The fallback guarantee

SSR never breaks a page. When the SSR server is down, refuses the connection, takes longer than `INERTIA_SSR_TIMEOUT`, answers with a status of 400 or more, or sends a body that is not JSON, the app logs `ssr rendering error` at warn level and renders the page on the client, exactly as without `--ssr`, with the same status. `tests/feature/ssr_test.go` checks each of these against stub servers.

A page that throws while rendering on the server is one of those failures: it still loads, rendered on the client. Watch the log for `ssr rendering error`, and keep components server-safe: no `window`, `document` or `localStorage` while rendering, only in effects and event handlers.

## Settings

| Variable | Default | Meaning |
| --- | --- | --- |
| `INERTIA_SSR_URL` | empty | The SSR server, e.g. `http://ssr:13714`. Empty turns SSR off: every page renders on the client. Must be `http` or `https` with no path, query or fragment (a trailing `/` is fine): the app posts to the URL plus `/render`, and the SSR server answers any other path with a 200 and no page, which would render blank. |
| `INERTIA_SSR_TIMEOUT` | `2s` | How long one render may take before the page falls back to the client. Must be positive. |

The app refuses to start with an invalid value (`config/ui.go`).

## Development

`npm run dev` renders on the client only: leave `INERTIA_SSR_URL` unset in `.env`. To see server-side rendering locally, run

```sh
scripts/ssr-dev.sh
```

It builds the client and the SSR bundle and starts `node build/ssr/ssr.js` on port 13714. Set `INERTIA_SSR_URL=http://127.0.0.1:13714` in `.env` and restart the Go server. Rebuild (rerun the script) after changing a page. `build/ssr` is gitignored.

## Compose and deployment

`compose.ssr.yaml` adds the `ssr` service (built from `Dockerfile.ssr`, no published ports) and points the app at it with `INERTIA_SSR_URL=http://ssr:13714`:

```sh
docker compose -f compose.yaml -f compose.ssr.yaml up -d --build
# behind Caddy (deploy/README.md):
docker compose -f compose.yaml -f compose.ssr.yaml -f compose.caddy.yaml up -d --build
```

Never publish port 13714: anyone who reaches it can stop the server through `/shutdown`. The app reaches it over the compose network only.

Deploy the app and the SSR server from the same commit. The SSR bundle renders the pages it was built with; if they differ from the browser's, React reports a hydration mismatch and re-renders on the client.

## Known constraint

Cloudflare Containers (phase 4) runs one container per app, so this second, Node container has nowhere to run there. SSR is unsupported on Cloudflare Containers until phase 4 documents a workaround; leave `INERTIA_SSR_URL` unset there and the app renders on the client.
