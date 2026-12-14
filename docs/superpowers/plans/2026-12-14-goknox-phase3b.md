# goknox Phase 3b (SSR and PWA) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `goknox new` gains two opt-in flags.
- `--ssr` (Inertia only): a Node SSR server renders the first page load, and the app falls back to client rendering on any SSR failure.
- `--pwa` (both UIs): a web app manifest, icons, an offline page and a hand-written service worker. The worker precaches only the built assets and the offline page.

**Architecture:**
- Both features are overlays, applied after `ui/<ui>`: `ssr`, then `pwa/shared`, then `pwa/<ui>`.
- An overlay never edits a file another overlay owns. The base and the Inertia overlay each gain small, explicit no-op seam files, and the opt-in overlays replace only those seams.
- The SSR server is a separate image (`Dockerfile.ssr`) and compose service, so the app image stays distroless and static.

**Tech Stack:**
- Go: Echo v5, gonertia v3 (`WithSSR`, `WithSSRHTTPClient`), templ.
- JS: React 19 and `@inertiajs/vite` 3.11, whose SSR transform builds the Node server from `resources/js/ssr.tsx`.
- Build: Vite+ (`vp build --ssr`), distroless Node.

**Spec:** `docs/superpowers/specs/2026-12-10-goknox-phase3-design.md`, sections "3b — SSR", "3b — PWA", "CLI (3b)" and "Generation changes".

## Global Constraints

- **Go floors:** the ref app stays at `go 1.26.10` and the CLI at `go 1.26.0`.
- **No new dependencies in 3b,** Go or npm. SSR uses the packages the Inertia app already has (`@inertiajs/react/server`, `react-dom/server`). PWA uses none.
- **Overlay order** (later wins on a file both write): base → `ui/<ui>` → `ssr` → `pwa/shared` → `pwa/<ui>` → `proxy/<proxy>` → `deploy/<deploy>`.
- **No overlay may hand-merge a file another overlay owns.** Opt-in overlays replace only seam files.
- The **app** image stays `gcr.io/distroless/static-debian12:nonroot`, without Node.
- **SSR failure** of any kind (refused, timeout, status ≥ 400, bad JSON) means client-side rendering with a 200, never a 500 or a hang.
- **Service worker:**
  - served at `/sw.js` with `Cache-Control: no-cache`;
  - precaches only `public/build/manifest.json` assets, the offline page and icons;
  - serves navigations from the network only, falling back to the offline page when the network fails;
  - never caches anything else.
- The service worker is registered in production builds only. Dev never registers one.
- `--ssr` with `--ui templ` fails with a clear error, both inline in the prompt and in `Validate`.
- **CLI behaviour:** a non-TTY run or `-y` behaves as today, with `ssr` and `pwa` both off.
- **Tests:** no real network, keys or SMTP. Use Postgres 54329 for ref tests, and 54339/54349 for e2e. Never stop or remove `goknox-ref-db-1`.
- **Overlays:** every change under `templates/templ/` or `overlays/` ends with `make pack`, and `make pack-check` stays green.
- **Run every gate command with `CI=true`,** as GitHub Actions does. PR #3 went red on exactly that difference (laravel-vite-plugin refuses to start a dev server when CI is set).
- **Commits** end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`. Never write into `platform/infra`.
- **Branch:** `phase-3b`, from `main` (7cefd0a).

## Review Focus

1. **A hung SSR server.** A page must still render client-side within the SSR timeout plus a small margin. gonertia's default client has no timeout, so Task 3 sets one and tests it with a stub that never answers.
2. **An SSR server that errors.** A 500 or a malformed JSON body must give a client-rendered 200. Task 3 tests both.
3. **`--ssr` with the Templ UI.** Through flags, the prompt's UI select, or `RunArchives`, it must fail with a clear message and never silently generate. Task 1.
4. **Dev or tests registering a service worker.** It would cache dev assets. Task 5 has a vitest test that `registerServiceWorker` does nothing unless `import.meta.env.PROD`.
5. **A deploy that leaves old files cached.** The cache name must change whenever the build manifest or any precached `public/pwa` file (the offline page, the icons) changes, and `activate` must delete every other `goknox-pwa-` cache. Task 4 has Go tests on the rendered `/sw.js`; the browser behaviour is the manual gate.
6. **A page that throws during the server render.** It would silently fall back to client rendering and pass every stub test. Task 3's e2e step renders every page component through the real SSR server.

## Calls made in this plan (beyond the spec)

1. **Config seam.** A config seam `config/ui.go` lives in the base, as an empty `UI` struct with a no-op `validate`, so that `INERTIA_SSR_URL` is read by the config package. The SSR overlay replaces that file, so the Templ app carries no SSR setting.
2. **Separate Dockerfile.** The SSR image is a separate `Dockerfile.ssr`, not a target in `Dockerfile`. The Inertia overlay owns `Dockerfile`, and a target there would need a hand-merge.
3. **Dev SSR script.** Dev SSR runs through a script the SSR overlay ships, `scripts/ssr-dev.sh`, rather than an npm script. The Inertia overlay owns `package.json`.
4. **SSR output.** The bundle is written to `build/ssr/ssr.js`. `bootstrap/` is a Go package in this app, so Laravel's `bootstrap/ssr` default is avoided. The base `.gitignore` and `.dockerignore` gain `build/ssr`.
5. **SSR timeout.** `INERTIA_SSR_TIMEOUT` defaults to `2s`. `Load` rejects a non-positive value, and an `INERTIA_SSR_URL` that is not absolute `http(s)`.
6. **`/sw.js` asset list.** `/sw.js` is rendered by a Go handler from the embedded `public/build/manifest.json`:
   - the cache name is `goknox-pwa-` plus the first 16 hex characters of a SHA-256 over the manifest bytes and every file in `public/pwa` (path and bytes, in sorted order);
   - without a manifest (dev) it is `goknox-pwa-dev-` plus the same hash of `public/pwa` alone;
   - a malformed manifest makes `/sw.js` answer 500, and startup does not fail.
7. **Docs.** Each opt-in overlay ships its own doc, `docs/ssr.md` and `docs/pwa.md`. Both AGENTS.md files get one line pointing at them "if present".
8. **e2e runs four apps:** plain templ, plain inertia, templ + pwa, and inertia + ssr + pwa. The default apps stay covered by the real CLI and a docker build, at the cost of roughly twice the e2e time in CI.

**Departures from the approved spec (for the user to confirm):**
- The SSR image is a separate `Dockerfile.ssr`, not an `ssr` target in `Dockerfile` (call 2).
- Dev SSR runs through `scripts/ssr-dev.sh`, not a `make` or npm script (call 3).

---

### Task 1: CLI and generator — `--ssr`, `--pwa`, overlay order

**Files:**
- Modify: `internal/generate/options.go` (fields, `CheckSSR`, `Validate`)
- Modify: `internal/generate/generate.go` (`overlayPrefixes`)
- Modify: `cmd/goknox/main.go` (flags, usage, `missingOptions`)
- Modify: `cmd/goknox/prompt.go` (the confirms and the summary)
- Modify: `internal/materialize/main.go` (`-ssr`, `-pwa`)
- Modify: `Makefile` (`INERTIA_FLAGS`)
- Modify: `README.md` (flags; "Developing goknox")
- Test: `internal/generate/options_test.go`, `internal/generate/generate_test.go`, `cmd/goknox/main_test.go`, `cmd/goknox/prompt_test.go`, `internal/materialize/main_test.go`

**Interfaces:**
- Produces:
  - `generate.Options` fields `SSR, PWA bool`.
  - `func CheckSSR(ui string, ssr bool) error`.
  - `overlayPrefixes` order, as in Global Constraints.
  - The materialize flags `-ssr` and `-pwa`.
  - The make variable `INERTIA_FLAGS`, passed to materialize.

- [ ] **Step 1: Write failing tests**
  - `TestCheckSSR`:
    - `("inertia", true)` returns nil;
    - `("templ", false)` returns nil;
    - `("templ", true)` returns an error whose text contains `--ssr needs --ui inertia`.
  - `TestValidate`: add a case `{UI: "templ", SSR: true}` that must fail with that text.
  - `TestOverlayPrefixes`: add these rows.

    | Options | Prefixes |
    |---|---|
    | templ + pwa | `pwa/shared/`, `pwa/templ/`, `proxy/caddy/`, `deploy/hetzner/` |
    | inertia + ssr + pwa | `ui/inertia/`, `ssr/`, `pwa/shared/`, `pwa/inertia/`, `proxy/caddy/`, `deploy/hetzner/` |
    | inertia + ssr | `ui/inertia/`, `ssr/`, `proxy/caddy/`, `deploy/hetzner/` |
  - `TestRunSSRWithTemplFails` (main_test):
    - `run(["new", dir, "--ui", "templ", "--ssr", "-y"])` exits 1;
    - stderr contains `--ssr needs --ui inertia`;
    - `dir` does not exist.
  - `TestRunPromptsOnlyMissing`: with no flags, `missing` ends with `"ssr", "pwa"`. With `--ssr --pwa` given, neither is listed.
  - `TestHuhPrompterSSROnlyForInertia` (accessible mode, scripted input):
    - with `ui` answered `templ`, the output has no SSR question and `opts.SSR` stays false;
    - with `inertia`, the SSR confirm is asked, and answering `y` sets `opts.SSR`.
  - `TestHuhPrompterSummaryListsSSRAndPWA`: the summary contains `ssr: yes` and `pwa: no` for the corresponding answers.
  - `TestHuhPrompterUISelectChecksSSR`: when `opts.SSR` is already true (from the flag), choosing `templ` in the select shows the CheckSSR error inline.
  - `TestMaterializePassesSSRAndPWA`: uses fixture overlays `ssr/` and `pwa/shared/`, each with a marker file, and both markers exist in the output. `-ssr` with `-ui templ` fails.

- [ ] **Step 2: Run them and confirm they fail**

  Run: `go test ./internal/generate/ ./cmd/goknox/ ./internal/materialize/`

  Expected: compile errors or FAIL on the new tests.

- [ ] **Step 3: Implement**
  - **`Validate`** calls `CheckSSR(o.UI, o.SSR)` after the UI check. It does so in the `devUI` path too: `RunArchives` bypasses only `CheckUI`.
  - **`overlayPrefixes`** adds `ssr/` when SSR is set, and `pwa/shared/` plus `pwa/<ui>/` when PWA is set, in the order above.
  - **Flags:** `--ssr` ("server-side rendering, Inertia only") and `--pwa` ("installable app: manifest, offline page, service worker"). Add both to the `usage` string.
  - **Prompts:** after the existing fields form, a second form holds:
    - an SSR confirm, only if `asks("ssr") && opts.UI == "inertia"`;
    - a PWA confirm, if `asks("pwa")`.

    The UI select's `Validate` becomes `CheckUI`, then `CheckSSR(v, opts.SSR)`. The summary gains `ssr: yes|no` and `pwa: yes|no`.
  - **materialize** gets bool flags `-ssr` and `-pwa`. It checks that `overlays/ssr`, `overlays/pwa/shared` and `overlays/pwa/<ui>` exist when they are requested, as it does today for `overlays/ui/<ui>`.
  - **Makefile:** `INERTIA_FLAGS ?=`, and `inertia-ref` runs `go run ./internal/materialize -ui inertia $(INERTIA_FLAGS) -out $(INERTIA_DIR)`.
  - **README:** document both flags. "Developing goknox" gains `make inertia-test INERTIA_FLAGS="-ssr -pwa"`.

- [ ] **Step 4: Run and pass**

  Run: `go test ./internal/generate/ ./cmd/goknox/ ./internal/materialize/`

  Expected: PASS.

- [ ] **Step 5: Commit** `feat(cli): --ssr and --pwa flags, prompts and overlay order`

---

### Task 2: Seams in the base and the Inertia overlay (no behaviour change)

**Files:**
- Base (`templates/templ/`):
  - Create:
    - `config/ui.go`;
    - `routes/pwa.go`;
    - `views/layouts/head_extras.templ`;
    - `resources/js/pwa.ts`.
  - Modify:
    - `config/config.go` (the `UI UI` field, and `Load` calls `c.UI.validate()` before returning);
    - `routes/web.go` (call `pwaRoutes(e, s)` in the non-page section, before the static routes);
    - `views/layouts/app.templ` (`@headExtras()` after the favicon link);
    - `resources/js/app.ts` (`import { registerServiceWorker } from "./pwa";`, then call it);
    - `.gitignore` (`/build/ssr/`);
    - `.dockerignore` (`build/ssr`);
    - `AGENTS.md` (one line: "Optional features: if `docs/ssr.md` or `docs/pwa.md` exists, this app was generated with it; read that file before changing the feature.").
- Inertia overlay (`overlays/ui/inertia/`):
  - Create:
    - `services/ssr.go`;
    - `views/head_extras.html`;
    - `resources/js/lib/title.ts`.
  - Modify:
    - `services/ui.go` (append `ssrOptions(s)...` to opts; parse the head-extras template);
    - `views/app.go` (embed `head_extras.html` as `HeadExtrasHTML`);
    - `views/app.html` (`{{ template "head_extras" . }}` after the favicon link);
    - `resources/js/app.tsx` (import `title` from `./lib/title`; import and call `registerServiceWorker` from `./pwa`);
    - `vite.config.ts`;
    - `AGENTS.md` (the same one line).
  - Test: the existing suites, plus `templates/templ/config/config_test.go`, which gains `TestLoadCallsUIValidate` (with the base seam, a normal Load still succeeds). This file is shared with every overlay, so it must not assert the `UI` field's value: the SSR overlay's `UI` has defaults.

**Interfaces:**
- Produces (the seams later overlays replace; each base version is a no-op):
  - `config`: `type UI struct{}` and `func (UI) validate() error` (returns nil). `config.Config.UI UI` is parsed by `env.Parse` as a nested struct.
  - `routes`: `func pwaRoutes(e *echo.Echo, s *services.Services)` (empty).
  - `views/layouts`: `templ headExtras()` (renders nothing).
  - `resources/js/pwa.ts`: `export function registerServiceWorker(): void` (empty body).
  - Inertia `services`: `func ssrOptions(s *Services) []gonertia.Option` (returns nil).
  - Inertia `views`: `HeadExtrasHTML string`, the template named `head_extras`. Its file is only `{{/* PWA head tags; --pwa replaces views/head_extras.html */}}`.
  - Inertia `resources/js/lib/title.ts`: `export function title(title: string, page: Page): string`, the current inline title logic moved out unchanged. `ssr.tsx` reuses it in Task 3.
  - Inertia `vite.config.ts`: `laravel({ input: ["resources/js/app.tsx"], ssr: "resources/js/ssr.tsx", ssrOutputDirectory: "build/ssr", refresh: true })` (keep the `VITEST` guard), plus a top-level `ssr: { noExternal: true }`, so the SSR bundle runs without `node_modules`.

- [ ] **Step 1: Write the config test**

  `TestLoadCallsUIValidate` sets the minimum env, then `config.Load()` returns no error. Assert nothing about `c.UI`.

- [ ] **Step 2: Add the seams as listed.** Each seam file starts with a comment that names the overlay replacing it (`--ssr` or `--pwa`).

- [ ] **Step 3: Verify that nothing changed**

  Run: `make pack && CI=true make pack-check test ref-test inertia-test`

  Expected: everything PASSes. The existing Templ and Inertia feature tests prove the rendered pages are unchanged. GET `/login` in each UI still has the favicon link and no `rel="manifest"` (add that assertion to one existing page test per UI).

- [ ] **Step 4: Check that the SSR build does nothing in a non-SSR app**

  In `build/inertia`, `npx vp build` still writes `public/build/manifest.json`. `ssr.tsx` does not exist, and `vp build --ssr` is not run here.

- [ ] **Step 5: Commit** `refactor: seams for the ssr and pwa overlays`

---

### Task 3: SSR overlay (`overlays/ssr`)

**Files (all new, under `overlays/ssr/`):**
- `config/ui.go` (replaces the base seam);
- `config/ui_test.go`;
- `services/ssr.go` (replaces the Inertia seam);
- `resources/js/ssr.tsx`;
- `Dockerfile.ssr`;
- `compose.ssr.yaml`;
- `scripts/ssr-dev.sh` (mode 0755);
- `docs/ssr.md`;
- `tests/feature/ssr_test.go`.

Also modify:
- `overlays/deploy/hetzner/deploy/README.md` (section "SSR (apps generated with --ssr)");
- `internal/generate/generate_test.go` (`TestRunRealAssetsSSR`);
- `scripts/e2e.sh`.

**Interfaces:**
- Consumes: the Task 2 seams, and `services.buildUI(s, versionSource []byte) UI` (Inertia `services/ui.go`).
- Produces:
  - `config.UI{SSRURL string \`env:"INERTIA_SSR_URL"\`; SSRTimeout time.Duration \`env:"INERTIA_SSR_TIMEOUT" envDefault:"2s"\`}`. Its `validate()` rejects a timeout ≤ 0, and a non-empty URL that is not absolute `http`/`https`.
  - `services.ssrOptions(s)`: when `s.Config.UI.SSRURL != ""`, returns `gonertia.WithSSR(url)` and `gonertia.WithSSRHTTPClient(&http.Client{Timeout: s.Config.UI.SSRTimeout})`; otherwise nil.
  - `services.WithSSR(url string, timeout time.Duration) func(*Services)`: a test helper. It sets both config fields and rebuilds `s.UI = buildUI(s, nil)`.
  - The SSR server listens on 13714 (Inertia's default). The bundle is `build/ssr/ssr.js`.

- [ ] **Step 1: Write the failing tests**
  - `config/ui_test.go`:
    - `TestUIValidateRejectsBadTimeout` (`0s`, `-1s`);
    - `TestUIValidateRejectsBadURL` (`"localhost:13714"`, `"ftp://x"`);
    - `TestLoadReadsSSR` (env `INERTIA_SSR_URL=http://ssr:13714` and `INERTIA_SSR_TIMEOUT=500ms` give those values; unset gives `""` and `2s`).
  - `tests/feature/ssr_test.go`, each against a GET `/login` full page load:
    - `TestSSRRendersFromServer`: an `httptest` stub that, on `POST /render`, answers `{"head":["<meta name=\"ssr\" content=\"1\">"],"body":"<div data-server-rendered=\"true\" id=\"app\">SSR</div>"}`. The status is 200, and the body contains both strings.
    - `TestSSRDownFallsBackToClient`: the URL of a closed `httptest` server. The status is 200, and the body contains `<script data-page="app"` and `<div id="app"></div>`.
    - `TestSSRErrorFallsBackToClient`: one stub answering 500 and one answering `not json`. Each gives 200 with the client container.
    - `TestSSRHungFallsBackWithinTimeout`: the stub blocks until the test ends, and the timeout is 200ms. The request completes in under 2s with 200 and the client container.
    - `TestSSRNotUsedForInertiaVisits`: a GET with `X-Inertia: true` never calls the stub (an atomic counter stays 0).

- [ ] **Step 2: Run them and confirm they fail**

  Run: `make inertia-test INERTIA_FLAGS=-ssr INERTIA_SKIP_WEB=1`

  Expected: FAIL. The overlay doesn't exist yet: materialize errors on the missing `overlays/ssr`, then on the missing files.

- [ ] **Step 3: Implement**
  - **`resources/js/ssr.tsx`:** `createInertiaApp({ pages: "./pages", layout: () => AppLayout, title })`. It has no preamble, no CSS import and no `progress`. `@inertiajs/vite` wraps it in `createServer` (production only).
  - **`Dockerfile.ssr`:**
    1. A `node:24-alpine` stage runs `npm ci`, copies `vite.config.ts tsconfig.json resources/`, then `npx vp build --ssr`.
    2. The runtime is `gcr.io/distroless/nodejs24-debian12:nonroot`, falling back to `node:24-alpine` with `USER node` only if that tag does not exist; record which was used. It copies `build/ssr` to `/ssr`, `EXPOSE 13714`, and `CMD ["/ssr/ssr.js"]`.
  - **`compose.ssr.yaml`:**
    - service `ssr` with `build: {context: ., dockerfile: Dockerfile.ssr}`, `restart: unless-stopped` and no published ports;
    - `app` gets `environment: INERTIA_SSR_URL: http://ssr:13714` and `depends_on: ssr: {condition: service_started}`.

    The header comment shows `docker compose -f compose.yaml -f compose.ssr.yaml [-f compose.caddy.yaml] up -d --build`.
  - **`scripts/ssr-dev.sh`:** `npx vp build && npx vp build --ssr && node build/ssr/ssr.js`. Its header says to set `INERTIA_SSR_URL=http://127.0.0.1:13714` in `.env` and restart the server.
  - **`docs/ssr.md`:** what SSR does, the fallback guarantee, both env vars, dev (client-side by default, and the script), compose, and a known constraint: Cloudflare Containers (phase 4) runs one container, so SSR is unsupported there until phase 4 documents a workaround.
  - **Hetzner README:** add the `-f compose.ssr.yaml` line, for apps generated with `--ssr`.

- [ ] **Step 4: Run and pass**

  Run: `make pack && CI=true make inertia-test INERTIA_FLAGS=-ssr`

  Expected: PASS. Then, in `build/inertia`:
  1. `npx vp build --ssr` writes `build/ssr/ssr.js`.
  2. `cp build/ssr/ssr.js "$(mktemp -d)"/` and run it there with `node`, outside `node_modules`.
  3. `curl -s localhost:13714/health` returns `{"status":"OK"…`.
  4. Posting a page JSON to `/render` returns a body containing `data-server-rendered="true"`.

- [ ] **Step 5: Generator test.** `TestRunRealAssetsSSR`, using the embedded archives with `--ui inertia --ssr`:
  - `resources/js/ssr.tsx`, `Dockerfile.ssr`, `compose.ssr.yaml` and `docs/ssr.md` exist;
  - `config/ui.go` contains `INERTIA_SSR_URL`;
  - `scripts/ssr-dev.sh` is executable.

  For `--ui inertia` without `--ssr`, `config/ui.go` has no `INERTIA_SSR_URL` and `Dockerfile.ssr` is absent.

- [ ] **Step 6: e2e.** Add a run `inertia-full` (`--ui inertia --ssr`; Task 5 adds `--pwa`) as compose project `goknox-e2e-inertia-full` on port 54369, serving on `127.0.0.1:18119`. The plain templ and inertia runs stay unchanged. Key the run's temp dir and teardown by run name, not by UI. For runs with `--ssr`, before the serve step:
  1. `npx tsc --noEmit`.
  2. `docker compose -p "$PROJECT" -f compose.yaml -f compose.ssr.yaml config --services` contains `ssr`.
  3. `docker build -f Dockerfile.ssr -t "$PROJECT-ssr" .`, then `docker run -d --name "$PROJECT-ssr" -p 127.0.0.1:18714:13714 "$PROJECT-ssr"`, then wait for `/health`.
  4. Serve with `INERTIA_SSR_URL=http://127.0.0.1:18714`. `/login` contains `data-server-rendered="true"` and `<form`.
  5. **Every page component renders on the server.** For each file under `resources/js/pages`, fetch a real URL that renders it, and require `data-server-rendered="true"` in the body:
     - `/`, `/login`, `/register`, `/forgot-password`;
     - a reset link, if `ShowResetPassword` renders for an unknown token; if it redirects instead, use a token from a forgot-password request;
     - an unknown path, for `Error`.

     Then log in with curl as the seeded `test@example.com` / `password`:
     1. GET `/login` with a cookie jar.
     2. POST JSON to `/login` with the `XSRF-TOKEN` cookie value as `X-XSRF-TOKEN`.
     3. GET `/dashboard`.

     Register a fresh user the same way, then GET `/verify-email`. A component left without a URL fails the step, listing its name.

  Teardown removes the container and the image. The header comment lists the new port.

- [ ] **Step 7: Run e2e, then commit**

  Run: `CI=true make e2e` (expected: `e2e: PASS`).

  Commit: `feat: --ssr overlay (Node SSR server with client fallback)`

---

### Task 4: PWA server side (`overlays/pwa/shared`)

**Files (new, under `overlays/pwa/shared/`):**
- `handlers/pwa/pwa.go`;
- `handlers/pwa/sw.js` (embedded `text/template`);
- `handlers/pwa/pwa_test.go`;
- `public/pwa.go`;
- `public/pwa/offline.html`;
- the icons `public/pwa/icon-192.png`, `icon-512.png`, `icon-maskable-512.png` and `apple-touch-icon.png` (180×180);
- `routes/pwa.go` (replaces the base seam);
- `tests/feature/pwa_routes_test.go`.

**Interfaces:**
- Consumes: the `pwaRoutes` seam; `public.Build`; `s.Config.AppName`.
- Produces:
  - `public.PWA embed.FS`, holding the `pwa` directory.
  - `pwa.Manifest(appName string) echo.HandlerFunc`.
  - `pwa.ServiceWorker(build, assets fs.FS) echo.HandlerFunc`: `build` is rooted where `manifest.json` lives, and `assets` is rooted at the `pwa` directory (the offline page and icons). Both feed the cache name.
  - `pwa.OfflineURL = "/pwa/offline.html"`.
  - Routes `GET /manifest.webmanifest`, `GET /sw.js` and `GET /pwa/*` (static, from `public.PWA`). All are outside the page middleware.

- [ ] **Step 1: Write the failing unit tests** (`handlers/pwa`, `fstest.MapFS`, no database)
  - `TestManifest`:
    - Content-Type `application/manifest+json`;
    - `Cache-Control: no-cache`;
    - JSON `name` and `short_name` equal the given app name;
    - `start_url`, `scope` = `/`;
    - `display` = `standalone`;
    - three icons, `/pwa/icon-192.png`, `/pwa/icon-512.png` and `/pwa/icon-maskable-512.png` (the last with `"purpose":"maskable"`).
  - `TestServiceWorkerListsBuiltAssets`: given
    ```json
    {"resources/js/app.tsx":{"file":"assets/app-a.js","css":["assets/app-b.css"],"imports":["_v.js"]},
     "_v.js":{"file":"assets/v-c.js"},
     "resources/js/pages/Dashboard.tsx":{"file":"assets/Dashboard-d.js","isDynamicEntry":true,"assets":["assets/f-e.woff2"]}}
    ```
    the body contains each of `/build/assets/app-a.js`, `/build/assets/app-b.css`, `/build/assets/v-c.js`, `/build/assets/Dashboard-d.js` and `/build/assets/f-e.woff2` exactly once, plus `/pwa/offline.html` and the four icon URLs. Content-Type is `text/javascript; charset=utf-8` and `Cache-Control` is `no-cache`.
  - `TestServiceWorkerCacheNameFollowsManifest`:
    - two different manifests give different `goknox-pwa-<16 hex>` names;
    - the same bytes give the same name.
  - `TestServiceWorkerCacheNameFollowsPWAFiles`: the same manifest with a changed `offline.html` (or icon) gives a different cache name.
  - `TestServiceWorkerWithoutBuild`: an empty build FS gives 200, a cache name starting `goknox-pwa-dev-`, and only the offline page and icons.
  - `TestServiceWorkerBadManifest`: `manifest.json` = `{` gives a 500 (the error is returned to Echo).
  - `TestServiceWorkerDeletesOtherCaches`: the body contains the activate cleanup that deletes keys starting with `goknox-pwa-` other than the current one. Assert the presence of `caches.delete` and the current cache name.

- [ ] **Step 2: Run them and confirm they fail**

  Run: `go run ./internal/materialize -ui templ -pwa -out build/templ-pwa && cd build/templ-pwa && go test ./handlers/pwa/`

  Expected: FAIL, because the package is missing.

- [ ] **Step 3: Implement**
  - **`sw.js`** (hand-written and commented; the template fills `CACHE` and `PRECACHE` as JSON):
    - **`install`:** `caches.open(CACHE).addAll(PRECACHE)`, then `skipWaiting()`.
    - **`activate`:** delete every cache whose name starts with `goknox-pwa-` and is not `CACHE`, then `clients.claim()`.
    - **`fetch`:**
      - ignore non-GET and cross-origin requests;
      - for `request.mode === "navigate"`, call `fetch(request)`, with `.catch(() => caches.match(OFFLINE_URL))`;
      - for a pathname in `PRECACHE`, take the cache, then the network;
      - everything else is not handled (network only), including `/broadcast`, `/api`, Inertia visits and POSTs.

    Keep it a plain file that a later push phase can extend.
  - **`ServiceWorker`** parses the manifest once, at construction. It sorts the URLs and de-duplicates them. The constructor keeps any parse error, and the handler returns it.
  - **`offline.html`:** self-contained (inline CSS, no external assets), the text "You're offline", and a reload link.
  - **Icons:** plain placeholder PNGs (solid `#4f46e5` with a white square mark), generated once with a throwaway Go program. Commit only the PNGs.

- [ ] **Step 4: Feature test** (`tests/feature/pwa_routes_test.go`, both UIs):
  - `GET /manifest.webmanifest` gives 200, with `name` equal to `tests.AppName`;
  - `GET /sw.js` gives 200;
  - `GET /pwa/offline.html` and `GET /pwa/icon-192.png` give 200;
  - **Inertia only** (`overlays/pwa/inertia/tests/feature/pwa_inertia_test.go`, created in this task): GET `/sw.js` does not consume a pending flash, which proves it is outside the page middleware. POST `/welcome/ping` without following, then GET `/sw.js`, then GET `/` with `X-Inertia`, and the page's `flash` still holds the ping message. This file also replaces that directory's `.gitkeep` (Step 5).

- [ ] **Step 5: Run and pass in both UIs**

  Run: `make pack && CI=true make inertia-test INERTIA_FLAGS=-pwa INERTIA_SKIP_WEB=1`. Then materialize templ with `-pwa` and run `go tool templ generate && TEST_DATABASE_URL=… go test -p 1 ./...` in it.

  Expected: PASS. The `pwa/<ui>` overlays get their files in Task 5, so this task creates empty `overlays/pwa/templ/.gitkeep` and `overlays/pwa/inertia/.gitkeep`, which satisfy the materialize existence check (Task 1).

- [ ] **Step 6: Commit** `feat: --pwa server side (manifest, service worker, offline page, icons)`

---

### Task 5: PWA client side, docs and e2e

**Files:**
- Create:
  - `overlays/pwa/shared/resources/js/pwa.ts` (replaces the base seam);
  - `overlays/pwa/shared/resources/js/pwa.test.ts`;
  - `overlays/pwa/shared/docs/pwa.md`;
  - `overlays/pwa/shared/tests/feature/pwa_head_test.go`;
  - `overlays/pwa/templ/views/layouts/head_extras.templ`;
  - `overlays/pwa/inertia/views/head_extras.html`.
- Remove: the `.gitkeep` files from Task 4 that are still there.
- Modify: `internal/generate/generate_test.go` (`TestRunRealAssetsPWA`), `scripts/e2e.sh`, `README.md`.

**Interfaces:**
- Consumes: the seams `headExtras` / `head_extras` and `registerServiceWorker`; the routes from Task 4.
- Produces: the head tags, identical in both UIs:
  - `<link rel="manifest" href="/manifest.webmanifest">`
  - `<meta name="theme-color" content="#4f46e5">`
  - `<link rel="apple-touch-icon" href="/pwa/apple-touch-icon.png">`

- [ ] **Step 1: Write the failing tests**
  - `pwa.test.ts` (vitest, with `vi.stubEnv` and `vi.stubGlobal` for `window` and `navigator.serviceWorker.register`):
    - `PROD=false` never calls `register`;
    - `PROD=true` calls `register("/sw.js")` once, on `load`;
    - with no `serviceWorker` in `navigator`, nothing throws.
  - `pwa_head_test.go`: in both UIs, the `GET /login` body contains `rel="manifest" href="/manifest.webmanifest"` and `name="theme-color"`.

- [ ] **Step 2: Run them and confirm they fail**

  Materialize with `-pwa`, then run `npm test` and the feature test.

  Expected: FAIL.

- [ ] **Step 3: Implement**
  - **`pwa.ts`:** `if (!import.meta.env.PROD || !("serviceWorker" in navigator)) return;`, then `window.addEventListener("load", () => { void navigator.serviceWorker.register("/sw.js"); })`.
  - **The two `head_extras` files:** the three tags above. The Inertia one is `{{ define … }}`-free plain template text, because `ui.go` parses it under the name `head_extras`.
  - **`docs/pwa.md`:**
    - what is cached and what never is;
    - how a deploy replaces the cache;
    - how to replace the icons (same file names and sizes);
    - that `theme-color` lives in `head_extras` and in the manifest handler;
    - that push notifications come in a later phase and extend `handlers/pwa/sw.js`.

- [ ] **Step 4: Generator test.** `TestRunRealAssetsPWA`:
  - For **templ + pwa**, `views/layouts/head_extras.templ` contains `rel="manifest"`, `routes/pwa.go` contains `/sw.js`, and there is no `views/head_extras.html`.
  - For **inertia + pwa**, `views/head_extras.html` contains `rel="manifest"`, and `views/layouts` is absent.
  - **Without pwa**, `routes/pwa.go` does not contain `/sw.js`.

- [ ] **Step 5: e2e.** Add a run `templ-pwa` (`--ui templ --pwa`) as compose project `goknox-e2e-templ-pwa` on port 54359, serving on `127.0.0.1:18109`. `inertia-full` gains `--pwa`. The two plain runs stay unchanged. For runs with `--pwa`, after serve:
  - `/manifest.webmanifest` contains `"name":"My \"Shop\""`;
  - `/login` contains `rel="manifest"`;
  - `/sw.js` contains `/build/` plus the `file` of the first manifest entry, read with `node -p 'Object.values(require("./public/build/manifest.json"))[0].file'`.

  For the plain runs, `/login` must not contain `rel="manifest"`, and `/sw.js` is 404. Update the script header and README with the four runs.

- [ ] **Step 6: Full gate**

  Run: `make pack && CI=true make pack-check test ref-test inertia-test e2e`, and `CI=true make inertia-test INERTIA_FLAGS="-ssr -pwa"`.

  Expected: all PASS, ending in `e2e: PASS`.

- [ ] **Step 7: Commit** `feat: --pwa client side (head tags, registration) and e2e for ssr and pwa`

---

## Manual browser gate (controller, before merge)

Run against generated apps (`npm run build`, then the server without Vite):

- **SSR** (inertia + ssr, with the SSR server running):
  - view-source of `/login` shows the rendered form;
  - the page hydrates with no React hydration warnings in the console;
  - the nav, forms and flash work as in 3a.
- **SSR fallback:** stop the SSR server and reload. The page still renders, and the server logs `ssr rendering error`.
- **PWA, in both UIs:**
  - DevTools → Application shows the manifest as installable, and the service worker is activated.
  - Offline mode, then a navigation, shows the offline page. A dashboard visit back online is fresh.
  - Rebuild the assets and restart, then reload twice. A new cache name appears and the old one is gone.
  - `npm run dev` registers no worker.
