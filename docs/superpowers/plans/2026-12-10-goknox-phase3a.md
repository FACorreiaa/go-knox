# goknox phase 3a (Inertia + React UI) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `goknox new --ui inertia` generates the full phase 1–2c app with React 19 + Inertia 3 pages, built as an overlay on one shared Go core.

**Architecture:**
- First, the Templ reference app is refactored so that everything both UIs need exists once. That covers the account logic, the error-status mapping, the services wiring, the route list and the throttle keys. The UI-specific parts are left in small seam files.
- Then `overlays/ui/inertia/` replaces only those seam files, removes the Templ views, and adds the React frontend.
- The generator gains an ordered overlay application, file removal, and rewriting after the overlays.
- A materialise tool lets CI test the Inertia app exactly like the Templ one.

**Tech Stack:**
- Go side: Echo v5.4.7, gonertia/v3 v3.0.0, scs v2, templ (mail only in Inertia).
- Frontend: React 19.3, `@inertiajs/react`/`core`/`vite` 3.11, `@vitejs/plugin-react` 6.3, Tailwind v4, Vite+ 1.9, laravel-vite-plugin 3.2.

**Spec:**
- `docs/superpowers/specs/2026-12-10-goknox-phase3-design.md`. Read the sections "Shared core refactor", "Notifications payload", "Generation changes (3a)", "The Inertia app (3a)" and "gonertia gaps".
- Spike evidence: `docs/superpowers/spikes/2026-12-10-gonertia.md`. It defines G1–G11.

## Global Constraints

**Process**
- Work on branch `phase-3a`. The design commit 645eaed is already on it.
- Commits end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- Never write into `platform/infra`.

**Go and dependencies**
- The ref app go.mod stays `go 1.26.10` and the CLI go.mod stays `go 1.26.0`.
- `github.com/romsar/gonertia/v3 v3.0.0` is required **only** by the Inertia overlay's go.mod. The Templ app must never import it.
- Every module the base go.mod requires is required at the same version in the overlay go.mod.
- New npm dependencies are pinned to the spike versions:
  - react / react-dom `19.3.1`
  - `@inertiajs/react` / `@inertiajs/core` / `@inertiajs/vite` `3.11.0`
  - `@vitejs/plugin-react` `6.3.1`
  - the existing `vite-plus` 1.9.0 and vite override `npm:@voidzero-dev/vite-plus-core@8.4.0`
- The shadcn helpers are `class-variance-authority`, `clsx`, `tailwind-merge` and `lucide-react`, at their current latest versions, recorded in the report.
- All new deps are **unvetted** (Sonatype offline). Record each licence in the task report.

**Build and packaging**
- The image stays distroless static (`CGO_ENABLED=0`).
- Every task that changes `templates/templ/` or `overlays/` ends with `make pack` and commits `internal/assets/*.tar.gz`. `make pack-check` must pass.

**Tests**
- No real network, SMTP or keys.
- Postgres comes from compose: port 54329 for ref tests, 54339 for e2e. The container `goknox-ref-db-1` must never be stopped or removed.
- Use `go test -p 1` for DB packages. No `t.Parallel()` in DB tests.

**Behaviour that must not change**
- `--ui templ` keeps every feature and test it has today. It may change only through the shared changes in Tasks 1–3. The existing suite, updated only where a task says so, must stay green.
- A non-TTY run of `goknox new`, or a run with `-y`, behaves as today, apart from `--ui inertia` becoming valid.

**gonertia rules**
- Never mount gonertia as `echo.WrapMiddleware(i.Middleware)`; always use the wrapper from Task 5 (G1, G2).
- Never use `ShareProp` for per-request data (G8).
- The Inertia middleware goes only on page routes, never on `/api`, `/broadcast`, `/up` or `/build` (G5).

**Full pipeline before the branch is done:** `make pack-check test ref-test inertia-test e2e` ends with `e2e: PASS`.

## Review Focus

1. **A JSON login post** (Inertia 3 sends JSON) must be throttled per IP *and email*, the same as a form post. If it isn't, one IP shares a single 5/min bucket. Test: Task 2, `TestThrottleKeyIPEmailReadsJSON`.
2. **A logged-out or expired session doing an Inertia visit to `/dashboard`** must be redirected to `/login` and end on the login page. It must not get a JSON 401 or loop. Test: Task 6, `TestInertiaDashboardRedirectsGuest`.
3. **A stale asset version after a deploy** must get a 409 with `X-Inertia-Location` on GET, so the browser reloads. Test: Task 5, `TestInertiaStaleVersion409`.
4. **An unknown path or a CSRF failure on an Inertia request** must render the Inertia `Error` component with the real status (404/403). It must not redirect or return an empty 200 (G1, G11). Tests: Task 5, `TestInertiaErrorPages`.
5. **Validation errors** must show once, on the next page, and be gone on the one after. Test: Task 6, `TestInertiaRegisterErrorsShowOnce`.

---

### Task 1: Account logic out of the auth handlers (base)

The handlers keep only bind → core → respond. The core needs no views.

**Files:**
- Create: `templates/templ/internal/accounts/accounts.go`
- Create: `templates/templ/internal/accounts/accounts_test.go`
- Modify: `templates/templ/handlers/auth/register.go`, `password.go`, `session.go`, `verify.go`
- Modify: the `templates/templ/views/auth/*.templ` files that use `FormErrors`

**Interfaces (Produces):** package `accounts`:
- `type FormErrors map[string]string`. This replaces `authviews.FormErrors`; the views take `accounts.FormErrors`.
- `func ValidateEmail(email string) string` and `func ValidatePassword(password, confirmation string) string`. These are today's rules and messages, verbatim.
- `type RegisterInput struct{ Name, Email, Password, PasswordConfirmation string }`
- `func Register(ctx context.Context, s *services.Services, in RegisterInput) (*models.User, FormErrors, error)`:
  - trims the name, and trims and lowercases the email;
  - validates;
  - hashes;
  - runs today's `createAndQueue` transaction;
  - maps `models.ErrEmailTaken` to `errs["email"]`.
  - It returns a non-empty `FormErrors` (with a nil user) on a validation or domain failure, and `error` only for an infrastructure failure.
- `type ResetInput struct{ Token, Email, Password, PasswordConfirmation string }`
- `func ResetPassword(ctx context.Context, s *services.Services, in ResetInput) (FormErrors, error)`. This is today's `resetPassword` transaction; `ErrInvalidResetToken` maps to `errs["email"]`.
- `func RequestPasswordReset(ctx context.Context, s *services.Services, email string) (FormErrors, error)`. It validates, then inserts `jobs.SendPasswordResetArgs`.
- Handler split in `handlers/auth`:
  - **Shared file `actions.go`:** `Logout`, `ResendVerification`, `Verify` and `KeyUserID`, moved verbatim.
  - **UI file `pages.go`:** `ShowRegister`, `Register`, `ShowLogin`, `Login`, `ShowForgotPassword`, `ForgotPassword`, `ShowResetPassword`, `ResetPassword` and `ShowVerifyNotice`.
  - `register.go`, `password.go`, `session.go` and `verify.go` are deleted once their contents have moved.
  - `const ForgotStatus` (exported) moves to `accounts`, so both UIs flash the same text.
- Handlers read the input through one helper per form, with no JSON handling yet; Task 5 adds that.

- [ ] **Step 1: Write the failing tests** in `accounts_test.go`, against the real test DB through `tests.New`. Each case is its own `t.Run`.
  - **`TestRegister`:**
    - A valid input creates the user and queues the `UserRegistered` listener job.
    - The input `"  Ada@Example.COM "` is stored as `ada@example.com`.
    - An empty name gives `errs["name"] == "The name field is required."`.
    - A duplicate email gives `errs["email"] == "The email has already been taken."`, a nil user and a nil error.
  - **`TestResetPassword`:**
    - A bad token gives `errs["email"] == "This password reset token is invalid."`.
    - A valid token updates the password and deletes the API tokens.
  - **`TestRequestPasswordReset`:** an invalid email gives errs and no job; a valid one inserts a `SendPasswordResetArgs` job.
  - **`TestValidatePassword`:** 7 bytes, 73 bytes, a mismatch and an ok case, with today's exact messages.
- [ ] **Step 2: Run them and see them fail.** `cd templates/templ && go test -p 1 ./internal/accounts` (set TEST_DATABASE_URL as `make ref-test` does). Expected: compile failure.
- [ ] **Step 3: Implement** `accounts` and the handler split. The handlers call `accounts.*`, and the views use `accounts.FormErrors`.
- [ ] **Step 4: Run** `make ref-test` from the repo root. Expected: PASS. The existing feature tests are unchanged and green.
- [ ] **Step 5:** run `make pack`, then commit with `refactor(templ): move account logic out of the auth handlers`.

### Task 2: UI seams for services, routes, rendering and errors; JSON-aware throttle key (base)

**Files:**
- Create: `templates/templ/services/ui.go`, `templates/templ/routes/pages.go`, `templates/templ/internal/web/error_page.go`
- Modify: `templates/templ/services/services.go`, `templates/templ/routes/web.go`, `templates/templ/internal/web/errors.go`, `templates/templ/internal/web/ratelimit.go`
- Split: `handlers/dashboard/dashboard.go` into `page.go` (`Show`) and `notify.go` (`Notify`)
- Test: `templates/templ/internal/web/ratelimit_test.go`, `templates/templ/tests/feature/seams_test.go`

**Interfaces (Produces):**
- **`services/ui.go`, the UI file.**
  - `type UI struct{}` (for Templ).
  - `func newUI(s *Services) UI`. It may panic only on a static programmer error, such as an embedded template that fails to parse.
  - `services.Services` gains the field `UI UI`, set at the end of `New` as `s.UI = newUI(s)`.
- **`routes/pages.go`, the UI file.** `func pageMiddleware(s *services.Services) []echo.MiddlewareFunc`; the Templ version returns nil.
  - Every page route in `routes/web.go` gets `pageMiddleware(s)` **before** its own middleware (guest, authed, verified, throttles). Build each route's slice with a small helper in `web.go`, e.g. `page(m ...echo.MiddlewareFunc)`.
  - "Page routes" are `/`, `/welcome/ping`, `/register`, `/login`, `/forgot-password`, `/reset-password*`, `/logout`, `/dashboard*`, `/verify-email*` and `/email/verification-notification`.
  - `/broadcast`, `/up`, `/build/`, `/favicon.ico` and `routes/api.go` never get it.
- **`internal/web/errors.go`, shared.** `ErrorHandler` keeps the status mapping, the panic logging, the header cleanup, HEAD and JSON. Its HTML branch calls `renderErrorPage(c *echo.Context, s *services.Services, status int, msg string) error`, and on error falls back to `c.String(status, msg)` as today.
- **`internal/web/error_page.go`, the UI file.** It holds the Templ `renderErrorPage`, which is today's layout plus `pages.Error` rendering.
- **`internal/web/render.go`** (`Render`, `NewPage`, `CSRFToken`) is a UI file. The Inertia overlay removes it.
- **`KeyIPEmail`.**
  - For a JSON body (`Content-Type: application/json`), it reads `email` from the body and restores `c.Request().Body` so the handler can still bind.
  - It reads at most 1 MiB.
  - Otherwise it reads the form value, as today.
  - Trimming, lowercasing and hashing are unchanged.

- [ ] **Step 1: Write the failing tests.**
  - **`TestThrottleKeyIPEmailReadsJSON`** (in `internal/web/ratelimit_test.go`):
    - A JSON body `{"email":" Ada@x.io "}` and a form body `email=ada@x.io` from the same IP give the same key.
    - Two different JSON emails give different keys.
    - After the key is read, the handler can still `c.Bind` the JSON body and gets `email`.
  - **`TestPageMiddlewareOnlyOnPages`** (in `tests/feature/seams_test.go`): build the routes with a `pageMiddleware` override.
    - Expose a test hook: a package var `routes.PageMiddlewareForTest func(*services.Services) []echo.MiddlewareFunc`, or an equivalent the builder prefers. The hook must stay unexported from the generated app's public API.
    - The test middleware sets a response header `X-Page: 1`.
    - Assert that `/login` carries the header, and that `/up`, `/broadcast` (status only) and `/api/user` (401) do not.
- [ ] **Step 2: Run them and see them fail.** Run `go test -p 1 ./internal/web ./tests/feature -run 'Throttle|PageMiddleware'`.
- [ ] **Step 3: Implement** the seams and the key change.
- [ ] **Step 4: Run** `make ref-test`. Expected: PASS.
- [ ] **Step 5:** run `make pack`, then commit with `refactor(templ): ui seams for services, routes and error pages; json-aware throttle key`.

### Task 3: Shared changes — JSON notifications with an Alpine list, XSRF CSRF config, Vite tag de-duplication (base)

**Files:**
- Modify: `templates/templ/events/events.go`, `views/pages/dashboard.templ`, `views/layouts/app.templ`, `resources/js/app.ts`, `resources/js/sse.ts` (and its test), `package.json`, `bootstrap/app.go` (CSRF), `internal/vite/vite.go`, `AGENTS.md`
- Delete: `views/components/notification.templ`
- Test: `tests/feature/dashboard_stream_test.go`, `tests/feature/broadcast_test.go` (where it asserts the notification HTML), `internal/vite/vite_test.go`, the CSRF tests in `tests/feature`

**Interfaces (Produces):**
- **`events.NotificationSent.BroadcastAs()`** returns `("notification", json, nil)`, where `json` is `{"id":"<random or monotonic string>","message":"…","at":"<RFC 3339 UTC>"}`.
  - The id must be unique per notification, so a client can de-duplicate on reconnect.
  - The `"notification"` event name is unchanged.
- **Templ dashboard.**
  - An Alpine component (`x-data`) opens `new EventSource(stream)` itself, parses each `notification` event and prepends it to the list, de-duplicating by id.
  - The stream URL comes from the page, as today's `Page.Stream`.
  - Keep the reconnect resume. The server accepts `?last_event_id=` and the `Last-Event-ID` header and uses the larger. A native EventSource reconnect sends the header, so the URL's `last_event_id` must not be rewritten to anything older.
  - If `htmx-ext-sse` has no other user, remove it from `package.json`, `app.ts` and the layout's `streamAttrs`. `sse.ts` either goes or is reduced to what the component needs, with its test kept or rewritten.
- **CSRF config in `bootstrap/app.go`:**
  - `CookieName: "XSRF-TOKEN"`
  - `CookieHTTPOnly: false`
  - `TokenLookup: "header:X-XSRF-TOKEN,header:X-CSRF-Token,form:_csrf"`
  - Everything else is unchanged, including the 403 on failure.
- **`vite.Tags`** never emits the same `<link>` or `<script>` URL twice in one call.

- [ ] **Step 1: Write and update the failing tests.**
  - **`TestNotificationBroadcastIsJSON`** (in `tests/feature/dashboard_stream_test.go`): POST `/dashboard/notify`. The stream event is named `notification`, its data parses as JSON with a non-empty `id`, `message == "Test notification"`, and an `at` that parses as RFC 3339.
  - **`TestCSRFXSRFCookieFallback`:**
    - A client with no fetch metadata (`c.WithoutFetchMetadata()`) GETs `/login` and receives an `XSRF-TOKEN` cookie that is **not** HttpOnly.
    - POSTing `/login` with header `X-XSRF-TOKEN: <cookie value>` is not a 403.
    - The same POST without the header is a 403.
    - Update any existing assertion on the old cookie name.
  - **`TestTagsDeduplicates`** (in `internal/vite/vite_test.go`): a manifest where `resources/js/app.ts` imports `resources/css/app.css`, which is also passed as an entry. `Tags(js, css)` contains the CSS href exactly once.
- [ ] **Step 2: Run them and see them fail.** Run `go test -p 1 ./tests/feature ./internal/vite -run 'Notification|CSRF|Dedup'`.
- [ ] **Step 3: Implement.** Also add one AGENTS.md line on the CSRF cookie (`XSRF-TOKEN`, readable by JS, double-submit) and update the broadcasting section to say notifications are JSON.
- [ ] **Step 4: Run** `make ref-test`, and `cd templates/templ && npm run build && npx vp test` (or the project's existing JS test command). Expected: PASS.
- [ ] **Manual check (before Task 8's gate):** in `npm run dev`, "Send test notification" shows up live on the dashboard.
- [ ] **Step 5:** run `make pack`, then commit with `feat(templ): json notifications, xsrf csrf cookie, deduplicated vite tags`.

### Task 4: Generator — overlay order, file removal, rewriting after overlays, materialise tool

**Files:**
- Modify: `internal/generate/generate.go`, `internal/generate/options.go`
- Create: `internal/generate/remove.go`, `internal/materialize/main.go` (a dev tool, `go run ./internal/materialize`)
- Modify: `Makefile`, `.gitignore` (the materialise output dir)
- Test: `internal/generate/generate_test.go`

**Interfaces (Produces):**
- **Overlay order in `runFrom`:**
  1. extract the base;
  2. apply each overlay prefix in `overlayPrefixes(o Options) []string`, which returns `["ui/<ui>/"]` (only when `o.UI != "templ"`), then `"proxy/<p>/"`, then `"deploy/<d>/"`;
  3. then `rewriteTree`.

  3b adds `ssr/` and `pwa/<ui>/` between ui and proxy, so the helper is the one place order lives.
- **The remove manifest.**
  - A file named `.goknox-remove` at the root of any overlay prefix lists repo-relative paths (files or directories), one per line. `#` starts a comment, and blank lines are ignored.
  - It is applied **before** that overlay's files are extracted.
  - The manifest is never copied into the project.
  - A listed path that does not exist fails generation with `overlay <name>: remove <path>: not found`.
  - Paths must pass `safeRel`.
- **Rewriting** (`rewriteTree`) runs once, after every overlay. It also rewrites `"app/` imports in `.go`/`.templ` files that came from overlays.
- **The materialise tool.**
  - `go run ./internal/materialize -ui inertia -out <dir>` packs `templates/templ` and `overlays` **from the working tree** with `pack.Pack` and `pack.DefaultExclude`, without git filtering, so uncommitted overlay edits are included.
  - It calls the generator with `Module: "app"`, `AppName: "app"`, the given UI, and the default proxy and deploy.
  - It replaces `<dir>` if it exists.
  - It needs an exported entry point, e.g. `generate.RunArchives(opts, templ, overlays []byte, out io.Writer) error`, wrapping `runFrom`.
- **Make targets:**
  - `inertia-ref` materialises into `build/inertia` (git-ignored).
  - `inertia-test` depends on `ref-db` and `inertia-ref`, and runs in `build/inertia`:
    1. `npm ci`
    2. `go tool templ generate`
    3. `go vet ./...`
    4. `go mod tidy -diff`
    5. the version-parity check: every require in `templates/templ/go.mod` appears in `build/inertia/go.mod` at the same version. This can be a small Go or shell step; it fails listing the differing modules.
    6. `TEST_DATABASE_URL=… go test -p 1 ./...`
    7. `npx tsc --noEmit`
    8. `npx vp build`
  - Until Task 5 creates the overlay, `inertia-test` is not runnable; it is first run in Task 5.
- **`CheckUI`** still rejects `inertia` in this task. Task 8 flips it. The materialise tool bypasses `Validate`'s UI check through an internal option, or by calling the post-validate path. That choice is the builder's, and must be documented in code.

- [ ] **Step 1: Write the failing tests** in `generate_test.go`, using in-memory archives built with `pack.Pack` from `t.TempDir()` fixtures.
  - **`TestOverlayOrderLaterWins`:** base, `ui/x` and `deploy/hetzner` all write `README.md`; the result has deploy's content. `ui/x` replaces `a.go`.
  - **`TestOverlayRemoveManifest`:**
    - `ui/x/.goknox-remove` lists `views/pages` and `old.go`; both are gone.
    - `.goknox-remove` is not in the output.
    - A missing listed path fails with `remove views/nope: not found`.
    - `../x` is rejected.
  - **`TestRewriteAfterOverlays`:** an overlay `.go` file importing `"app/services"` ends up importing `"example.com/shop/services"`.
  - **`TestOverlayPrefixes`:** templ gives `[proxy/caddy/ deploy/hetzner/]`; inertia gives `[ui/inertia/ proxy/caddy/ deploy/hetzner/]`.
- [ ] **Step 2: Run them and see them fail.** Run `go test ./internal/generate`.
- [ ] **Step 3: Implement** the four items, plus the Make targets and the `.gitignore` entry.
- [ ] **Step 4: Run** `make test pack-check e2e`. Expected: PASS. The Templ output is unchanged, and e2e still passes.
- [ ] **Step 5: Commit** with `feat(generate): ordered overlays, remove manifests, materialise tool`.

### Task 5: Inertia overlay — Go core (wrapper, rendering, flash, shared props, error page, seams)

**Files:** everything lives under `overlays/ui/inertia/`. Paths below are relative to the generated app root.
- Create:
  - `go.mod` and `go.sum` (the base plus `github.com/romsar/gonertia/v3 v3.0.0`)
  - `services/ui.go`
  - `views/app.html` (the root template, embedded)
  - `views/app.go` (`//go:embed app.html`)
  - `internal/web/inertia.go`
  - `internal/web/inertia_flash.go`
  - `internal/web/error_page.go`
  - `routes/pages.go`
- Create: `.goknox-remove`, listing at least:
  - `internal/web/render.go`
  - `views/layouts`, `views/pages`, `views/auth`, `views/components`
  - `handlers/auth/pages.go`, `handlers/dashboard/page.go`, `handlers/welcome`
  - `resources/js/app.ts`, `resources/js/sse.ts` and its test (if it still exists after Task 3)
  - the Templ-only page tests (which `tests/feature` files is the builder's call, recorded in the report)
- Test: `tests/feature/inertia_test.go` (in the overlay)

**Interfaces (Produces):**
- **`services/ui.go`** (Inertia):
  - `type UI struct{ Inertia *gonertia.Inertia }`.
  - `newUI(s)` builds `gonertia.New(views.AppHTML, gonertia.WithFlashProvider(web.NewInertiaFlash(s.Sessions)), gonertia.WithLogger(...), <version>)`.
  - **Version:** the MD5 of `public.Build`'s `manifest.json` when it exists, else `""`. Tests run before `vp build`.
  - It registers `s.Vite.Tags` as the template func `vite`.
  - **Import cycle:** if `services` → `internal/web` → `services` would cycle, put the FlashProvider in its own small package, e.g. `internal/inertiaflash`. That is the builder's call.
- **The root template** `views/app.html`:
  - `{{ vite "resources/js/app.tsx" }}` and `{{ .inertiaHead }}` in `<head>`;
  - `{{ .inertia }}` in `<body>`.
- **`web.Inertia(i *gonertia.Inertia) echo.MiddlewareFunc`** is the G1/G2 wrapper. It:
  1. runs `c.Echo().HTTPErrorHandler(c, err)` inside gonertia's handler on error;
  2. restores `c.Response()` in a defer;
  3. returns the original error;
  4. ensures `Vary` contains both `X-Inertia` and `Cookie`.
- **`web.ShareProps(s *services.Services) echo.MiddlewareFunc`** sets, through `gonertia.SetProp`:
  - `auth`, as `{"user": {"id","name","email","email_verified": bool}}` or `{"user": null}`;
  - `appName`.
- **Rendering:**
  - `func Page(c *echo.Context, s *services.Services, component string, props gonertia.Props) error`, with status 200.
  - `func PageStatus(c *echo.Context, s *services.Services, status int, component string, props gonertia.Props) error` renders into a buffer, then writes the real status (G3).
- **`func Back(c *echo.Context, s *services.Services, errs map[string]string) error`** sets the validation errors (when non-empty) and redirects back with `i.Back` (303 on Inertia requests).
- **`func Bind(c *echo.Context, dst any) error`** binds JSON or form bodies through `c.Bind` (Inertia 3 posts JSON). It is used by every Inertia form handler.
- **`NewInertiaFlash(sm *scs.SessionManager)`** implements gonertia's FlashProvider. It stores JSON strings under `inertia.errors`, `inertia.flash` and `inertia.clear_history`, and the getters pop.
  - `web.Flash` (shared, in `flash.go`) must also land in `page.flash` as `{"<kind>": "<message>"}`. The builder picks the mechanism: the provider reads the existing flash key, or `Flash` writes both. The result is that `web.Flash(c, sm, "success", "Welcome!")` produces `page.flash.success == "Welcome!"` on the next page.
- **`renderErrorPage`** (Inertia):
  - For Inertia requests and full page loads alike, it renders component `Error` with props `{status, message}`, plus the shared props computed in place (G11: an unmatched route never ran `ShareProps`).
  - It goes through `PageStatus`.
- **`routes/pages.go`:** `pageMiddleware(s)` returns `[web.Inertia(s.UI.Inertia), web.ShareProps(s)]`.

- [ ] **Step 1: Write the failing tests** in the overlay's `tests/feature/inertia_test.go`. Add a test helper `(*tests.Client).Inertia(method, path string, body any) *Response`, which sets `X-Inertia: true`, `X-Inertia-Version: <current>` and `Sec-Fetch-Site: same-origin`. Add `(*Response).AssertInertia(component string) map[string]any`, which returns the props. Both go in the overlay's `tests/inertia.go`.
  - **`TestInertiaStaleVersion409`:** `X-Inertia-Version: stale` on GET `/login` gives 409 with `X-Inertia-Location` ending in `/login`. On POST it gives no 409. Force a non-empty version in the test, e.g. through a `services.WithInertiaVersion` option or a test-only setter (builder's choice).
  - **`TestInertiaErrorPages`:**
    - An Inertia GET to `/nope` returns 404, `X-Inertia: true`, component `Error` and `props.status == 404`, with `props.auth` present.
    - An Inertia POST to `/login` from a no-fetch-metadata client without a token returns 403 with component `Error`.
    - A full-page GET to `/nope` returns 404 HTML containing `data-page`.
  - **`TestInertiaHandlerErrorAndPanic`:** register two throwaway routes in the test through `c.Echo()` with `pageMiddleware`. One returns `echo.NewHTTPError(418, "teapot")`, the other panics.
    - The Inertia requests get 418 with component `Error`, and 500 with component `Error`.
    - Neither gets a redirect or an empty 200, and each body is a single JSON object.
  - **`TestInertiaVaryCookie`:** the `Vary` header on an Inertia page response includes both `X-Inertia` and `Cookie`.
- [ ] **Step 2: Run** `make inertia-test` (Task 4's target). Expected: FAIL, because the overlay has no handlers yet. Task 6 adds those. If the overlay does not compile without the Task 6 handlers, temporarily keep the Templ `pages.go` files out of `.goknox-remove`, or stub the page handlers to `web.Page(c, s, "<Name>", nil)`, and note it for Task 6.
- [ ] **Step 3: Implement.** Generate `go.sum` by running `go mod tidy` in `build/inertia` and copying `go.mod`/`go.sum` back into the overlay.
- [ ] **Step 4: Run** `make inertia-test` (the Go steps; the frontend steps may be skipped with a documented Make variable until Task 7), then `make test pack-check`. Expected: PASS.
- [ ] **Step 5:** run `make pack`, then commit with `feat(inertia): gonertia core with echo wrapper, flash, shared props and error page`.

### Task 6: Inertia overlay — page handlers and feature tests

**Files** (overlay):
- Create: `handlers/auth/pages.go`, `handlers/dashboard/page.go`, `handlers/welcome/welcome.go`
- Create: the Inertia versions of the page tests removed in Task 5. Name them so they do not collide with shared test files.

**Interfaces:**
- **Consumes:** Task 1's `accounts.*` and `ForgotStatus`; Task 5's `web.Page`/`PageStatus`/`Back`/`Bind`/`Flash`.
- **Components and props** (exact names; Task 7's pages must match):

  | Handler | Component | Props |
  |---|---|---|
  | welcome `Show` | `Welcome` | `{}` |
  | `ShowRegister` | `Auth/Register` | `{}` |
  | `ShowLogin` | `Auth/Login` | `{}` |
  | `ShowForgotPassword` | `Auth/ForgotPassword` | `{}` |
  | `ShowResetPassword` | `Auth/ResetPassword` | `{token, email}` |
  | `ShowVerifyNotice` | `Auth/VerifyEmail` | `{}` |
  | dashboard `Show` | `Dashboard` | `{stream: "<same URL as the Templ page>"}` |
  | (error page) | `Error` | `{status, message}` |

- **Failures** use `web.Back(c, s, errs)`, giving 303 back with `errors`.
  - A login failure gives `errs["email"] = "These credentials do not match our records."`.
  - A forgot-password validation error gives `errs["email"]`.
- **Success redirects** use the same targets and flashes as the Templ handlers.
  - Login uses `auth.Intended`, and `remember` is read as a bool (`true`/`"on"`).
- **Welcome `Ping`**, on POST `/welcome/ping`:
  - It queues the example job and flashes `success: "Pinged"`.
  - It returns `web.Back` with no errors. The React page shows the flash; there is no HTML fragment.

- [ ] **Step 1: Write the failing tests**, all through `c.Inertia(...)`.
  - **`TestInertiaRegister`:** a valid JSON post gives 303 to `/dashboard`, the user exists, and the next `/dashboard` visit has `flash.success == "Welcome!"`.
  - **`TestInertiaRegisterErrorsShowOnce`:** an invalid post gives 303 back. The next GET `/register` has `props.errors.email` and `props.errors.password`. The GET after that has empty `errors`.
  - **`TestInertiaLogin`:**
    - Bad credentials give errors with the exact message.
    - Good credentials give 303 to `/dashboard`.
    - `remember: true` gives a persistent cookie, as the Templ test checks.
  - **`TestInertiaDashboardRedirectsGuest`:** an Inertia GET `/dashboard` with no session gives a redirect to `/login`. Following it gives component `Auth/Login`.
  - **`TestInertiaDashboardProps`:** for a verified user, `props.stream` starts with `/broadcast?channels=user.<id>&last_event_id=`, and `props.auth.user.email` matches.
  - **`TestInertiaForgotAndReset`:**
    - Forgot gives flash `status == accounts.ForgotStatus`, and a job is queued.
    - Reset with a bad token gives `errors.email`.
    - A good reset gives 303 to `/login` with flash `status`.
  - **`TestInertiaVerifyNotice`:** an unverified user gets `Auth/VerifyEmail`; a verified user is redirected to `/dashboard`.
  - **`TestInertiaPing`:** gives 303, the example job is queued, and the next page has `flash.success == "Pinged"`.
- [ ] **Step 2: Run** `make inertia-test` (the Go steps). Expected: FAIL.
- [ ] **Step 3: Implement** the handlers, and finalise `.goknox-remove` so the Templ page tests and views are all removed.
- [ ] **Step 4: Run** `make inertia-test` (the Go steps) and `make ref-test`. Expected: both PASS.
- [ ] **Step 5:** run `make pack`, then commit with `feat(inertia): page handlers and inertia feature tests`.

### Task 7: Inertia overlay — React frontend, Dockerfile, docs

**Files** (overlay):
- Create:
  - `package.json`, `package-lock.json`
  - `vite.config.ts`, `tsconfig.json`
  - `resources/js/app.tsx`, `resources/js/types.ts`
  - `resources/js/layouts/AppLayout.tsx`
  - `resources/js/hooks/use-event-source.ts`
  - `resources/js/lib/utils.ts` (`cn`)
  - `resources/js/components/ui/*` (only what the pages use)
  - `resources/js/pages/{Welcome,Dashboard,Error}.tsx`
  - `resources/js/pages/Auth/{Login,Register,ForgotPassword,ResetPassword,VerifyEmail}.tsx`
  - `resources/css/app.css`, if it must differ (Tailwind `@source` for `resources/js`)
- Replace: `Dockerfile` (the node stage copies `resources/` and builds; it no longer copies `views/` for Tailwind except `views/mail` if the CSS needs it), `AGENTS.md`, `README.md` if the base README is UI-specific
- `.goknox-remove` gains anything Templ-only in `resources/`

**Interfaces:**
- **Consumes:** Task 6's component names and props table, the shared props (`auth`, `appName`) and `page.flash`.
- **`app.tsx`:** the first line is `import "@vitejs/plugin-react/preamble"`. It calls `createInertiaApp`, with page resolution through `@inertiajs/vite`.
- **`vite.config.ts`:** `laravel({ input: ["resources/js/app.tsx"], refresh: true })`, `inertia()`, `react()` and `tailwindcss()`.
- **`useEventSource(url: string | null, event: string, onMessage: (data: string) => void)`:**
  - It opens a native `EventSource` and closes it on unmount or URL change.
  - The Dashboard parses Task 3's JSON `{id, message, at}`, prepends each notification to the list, and de-duplicates by `id`.
- **Forms** use Inertia's `useForm` or `<Form>`, and show `errors.<field>` under each field.
- **`AppLayout`:**
  - The nav shows Log in and Register for guests, and the user's name with Log out (`router.post("/logout")`) when signed in.
  - It shows `page.flash` (`success`/`status`) as a dismissible notice.
- **Welcome** proves the wiring: a "Ping" button doing `router.post("/welcome/ping")` (the flash appears), and a client-side toggle replacing the Alpine one.
- **Visuals** stay as plain as the Templ pages.
- **`AGENTS.md`** (overlay):
  - It describes the Inertia layout: where pages live, how to add a page (handler → `web.Page`, component in `resources/js/pages`, route in `routes/web.go`), forms and errors, flash, and shared props.
  - It describes the gonertia rules from Global Constraints.
  - The rest stays as in the base. The builder may copy the base AGENTS.md and edit the UI sections.

- [ ] **Step 1:** create the files, then run `npm install` in `build/inertia` (after `make inertia-ref`) and copy `package-lock.json` back. Run `npm ls --depth=0` and record every version and licence in the report.
- [ ] **Step 2: Run** the full `make inertia-test` (all steps, including `tsc --noEmit` and `vp build`). Expected: PASS.
- [ ] **Step 3: Docker build.** In `build/inertia`: `docker build -t goknox-inertia-check .`, then remove the image. Expected: success, and the final image is distroless static.
- [ ] **Step 4:** run `make pack` and `make test pack-check`.
- [ ] **Step 5: Commit** with `feat(inertia): react 19 + inertia 3 frontend, dockerfile and docs`.

### Task 8: Turn on `--ui inertia`; CI; e2e for both UIs; README

**Files:**
- Modify: `internal/generate/options.go` (`CheckUI`), `cmd/goknox/prompt.go` (the label `inertia`, without "(phase 3)")
- Modify: `cmd/goknox/*_test.go`, `internal/generate/options_test.go`
- Modify: `scripts/e2e.sh`, `.github/workflows/ci.yml`, root `README.md`, `Makefile` (the `e2e` prerequisites, if needed)

**Interfaces:**
- **`CheckUI("inertia")`** returns nil. `CheckUI("vue")` keeps today's error.
- **e2e** runs its existing flow for `--ui templ`, then for `--ui inertia` (its own temp dir and compose project, sequentially, or a loop over UIs). Each run does:
  - generate
  - the no-`"app/` check
  - build and vet
  - migrate and seed
  - `go test`
  - `vp build`
  - docker build
  - the serve smoke test against `/up` and `/login`. For Inertia, `/login` returns HTML containing `data-page` and `Auth/Login`.
  - The Inertia run also asserts that the generated tree has no `views/pages` and does not import `github.com/a-h/templ` outside `views/mail` (grep).
- **CI** adds a step `Inertia app tests: make inertia-test` after `Reference app tests`.

- [ ] **Step 1: Write the failing tests.**
  - `TestFieldChecks` / `TestValidate`: `inertia` is accepted.
  - The prompt test expects the label `inertia`.
  - `TestRunPromptedValueValidated` switches to another still-rejected value, e.g. `--proxy nginx`, so the inline-rejection path stays covered.
- [ ] **Step 2: Run** `go test ./...`. Expected: FAIL.
- [ ] **Step 3: Implement**, then extend e2e and CI, and update the README:
  - the `--ui` flag;
  - one paragraph on the Inertia UI;
  - in "Developing goknox": editing the overlay with `make inertia-ref`/`inertia-test`, and that `build/inertia` is disposable.
- [ ] **Step 4: Run** `make pack-check test ref-test inertia-test e2e`. Expected: ends with `e2e: PASS`, having run both UIs.
- [ ] **Manual browser gate.** Record the result in the report. With `npm run dev` in a generated Inertia app:
  - register shows field errors, and then succeeds;
  - flash appears;
  - the dashboard "Send test notification" shows live;
  - log out and back in;
  - a rebuild with the page open triggers a full reload (409).
- [ ] **Step 5: Commit** with `feat(cli): enable --ui inertia; e2e covers both uis`.
