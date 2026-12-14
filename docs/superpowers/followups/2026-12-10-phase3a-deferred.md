# Phase 3a — rulings and deferred follow-ups

Recorded at the end of phase 3a: the shared-core refactor, the `--ui inertia` overlay (gonertia v3, React 19, Inertia 3), and e2e covering both UIs.
- Plan: `docs/superpowers/plans/2026-12-10-goknox-phase3a.md`
- Spec: `docs/superpowers/specs/2026-12-10-goknox-phase3-design.md`

## Rulings made during execution (supersede the plan where they differ)

1. **Package for the accounts tests.** They live in the external package `accounts_test`, which avoids an import cycle (`tests` → `bootstrap` → `routes` → `handlers` → `accounts`).
2. **An exported test hook in `routes`.** `routes.PageMiddlewareHook` is exported and documented. The plan's demand that it stay unexported is dropped, because `tests/feature` is another package.
3. **How Task 5's handler-error and panic test builds its routes.** It calls `web.Inertia(s.UI.Inertia)` and `web.ShareProps(s)` directly, because `pageMiddleware` is unexported.
4. **`INERTIA_SKIP_WEB=1` skips the frontend steps of `make inertia-test`.** Those steps are `npm ci`, `tsc`, `vp build` and `npm test`. Tasks 5 and 6 ran before a frontend existed.
5. **The inline-rejection tests moved from `inertia` to `--proxy nginx`,** because `inertia` became a valid value.
6. **Every auth POST handler and the throttle key read form fields from the request body only, never the URL query.**
   - The key and the handler must agree, otherwise one address can lock other users out, or dodge the per-email limit.
   - The Templ handlers switched to `PostFormValue`.
   - Task 6 later found the same query-merge in `web.Bind` (echo's `r.Form`), which made `POST /login?password=…` work. `Bind` now binds a form from the body only.
7. **Shared tests and Templ-only tests are split in the base.**
   - Helpers moved to `tests/feature/helpers_test.go`, and Templ-HTML assertions moved to `*_page_test.go`.
   - The overlay deletes only the Templ-only files and ships no copies of shared tests.
   - This goes beyond the plan's rule that only Tasks 1–3 edit the base. The spec's "one shared core" outranks it.
8. **`web.BackOr(c, s, errs, fallback)`.** Each auth failure path passes its own form URL as the fallback, and reset passes its token page. Without this, a browser that sends no Referer landed on `/`, and the form's errors were used up there.
9. **One shared `dashboard.StreamURL` in the base.** It is the production edit allowed beyond the message constants, so both dashboards build the stream URL the same way.
10. **Cheap minors were folded into fix rounds, and the final fix wave fixed these:**
    - **One copy of the stream code.** There is now a single `resources/js/sse.ts` and a UI-neutral `notifications.ts` (`parseNotification`, `prependUnique`) in the base; the Alpine part moved to `resources/js/alpine/`.
    - **The reset-page test** again covers all four refused-token cases in Templ.
    - **`/dashboard/notify`** is registered outside the page middleware.
    - **The Inertia notify** counts only a 204 as success, and a 401 sends the user to login.
    - **Air** now watches `.html` files.
    - **The `web` package doc** is accurate for both UIs.
    - **A CLI test** runs `--ui inertia` through the flag.

## Deferred (minor; the final review judged them safe to defer)

**Drift guards**
- `modparity` compares only `require` lines. It skips `go`, `toolchain`, `tool` and `replace`.
  - The overlay carries full copies of `Dockerfile`, `package.json`, `AGENTS.md` and `README.md` with no drift check.
  - Nothing has drifted yet.
  - Fix: extend `modparity`, and add a test that compares the `FROM` lines and the shared npm pins.
- e2e does not check that a real build has a non-empty Inertia asset version (`"version":"<hex>"`). A regression to `""` would silently turn off the 409 reload after a deploy.

**Inertia app**
- `internal/vite/tags.templ` is dead code in the Inertia app. The e2e templ-import allowlist exempts `internal/vite` because of it.
- `services.WithInertiaVersion` is exported from production code only for tests. It is documented in AGENTS.md.
- `reflash` also re-stores validation errors and the clear-history flag, not only the flash. Errors can then show up on the page a redirect chain ends on, and two kinds of flash can both show.
- The third G1 guarantee is untested: the wrapper returns the original error to the logger.
- The Inertia test middleware copies `routes.pageMiddleware` instead of using it.
- `internal/inertiaflash` hard-codes the `"flash"` session key and the `[]string` decoding. `TestInertiaFlash` would catch a format change.
- `TestInertiaDashboardProps` spells out the stream-URL prefix once more.
- `AGENTS.md`: note that non-page endpoints (`/dashboard/notify`) stay outside `page(...)`. `/welcome/ping` is an Inertia visit and correctly stays inside it.

**Templ app**
- After the session expires, htmx notify fails silently: it follows the 303, and `hx-swap="none"` discards the result. It never claimed success.
- In `sse.ts`, `last` tracks only the events the page handles.
- After a logout, an open tab retries `/broadcast` forever, every 30 seconds.
- Double email normalisation (helpers plus core).
- The ForgotPassword view shows only `errs["email"]`.

**Throttling, CSRF and binding**
- A body over 1 MiB binds, but the throttle key sees an empty email because there is no BodyLimit. **Resolved 2026-12-14:** bodies over 1 MiB get 413, with or without a Content-Length (`TestRequestBodyOverOneMiBRefused`).
- CSRF's `form:_csrf` lookup also accepts the token from the query string. **Resolved 2026-12-14:** `_csrf` is read from the form body only (`TestCSRFTokenNotReadFromQuery`).
- The shared throttle tests accept any status but 429 for attempts inside the limit.
- `TestPingRequiresCSRF` asserts only "not 403" for a valid token.
- The `TestForgotPasswordRateLimitedPerIP` timing flake (needs an injectable clock or a smaller limit). **Resolved 2026-12-14:** the throttles read `Services.Now`, which `tests.New` stops; a test moves it with `c.Advance`.
- Pre-existing from 2b: the `tests.DrainJobs` flake caused by clock skew between the host and the database. Resolved 2026-12-14 (see 2026-12-14-phase3b-deferred.md).

**Tests and tooling**
- `TestPageMiddlewareOnlyOnPages` samples a few routes; it could loop over `e.Routes()`. The `PageMiddlewareHook` doc should say that tests using it must not run in parallel.
- The base JS tests run in CI and by hand, but in no local `make` target. Add `npm test` to the e2e `run_ui`.
- `internal/materialize`:
  - The `build/` check is lexical, so a symlinked `build` passes it; the marker still blocks deletion.
  - The marker check only tests that the file exists.
  - A crash between the remove and the rename loses the old output.
  - The ui-segment check is duplicated.
  - The missing-overlay check only tests that the directory exists.
- `.goknox-remove`: listing a path twice, or a child after its parent, fails with "not found". This is not documented.
- e2e:
  - A SIGTERM sent only to the parent can leave compose resources behind, because teardown skips `down` once `compose.yaml` is gone.
  - There is a small window between starting the server with `&` and writing the pidfile.
  - `teardown` re-derives the image name.

**Supply chain**
- None of these have been vetted, because the Sonatype checker was offline:
  - `github.com/romsar/gonertia/v3` v3.0.0;
  - `react` and `react-dom` 19.3.1;
  - `@inertiajs/react`, `@inertiajs/vite` and `@inertiajs/core` 3.11.0;
  - `@vitejs/plugin-react` 6.3.1;
  - `clsx`;
  - `tailwind-merge`;
  - `@types/react` and `@types/react-dom`.
- All are MIT. Run the checker once its token is fixed.

## Manual browser gate (2026-12-12)

Run in Chrome against apps generated from 38d1481. Each app ran alone, because the two share the Mailpit ports.

**Inertia (`--ui inertia`): pass.**
- Register with a short password shows the field error and keeps name and email.
- A valid register redirects to verify-email with the "Welcome!" flash.
- Log out, then log in as the seeded user, reaches the dashboard.
- "Send test notification" adds a live entry, newest first, with no console errors.
- After the session is deleted server-side, the send gets a 401 and `router.reload()` lands on the login page.
- The stale-version 409 was checked with curl only, not in the browser.

**Templ (`--ui templ`): pass.** After login, the Alpine dashboard list shows each live notification, newest first, with no console errors.
