# goknox — Phase 2 design

Builds on the phase 1 design (`2026-12-04-goknox-design.md`) and the shipped Templ reference app (`templates/templ/`). Everything below lands in the reference app. The CLI part lands in `cmd/goknox` and `internal/generate`.

## Intent

The user wants a Laravel-shaped Go starter they own outright. Phase 1 gave the skeleton: routes, handlers, pgx, goose, River, sessions, CSRF, Vite+, Docker, Caddy.

Phase 2 makes the starter something you can build a real product on without bolting things on first:
- accounts
- an API that mobile apps and scripts can call
- events
- live updates
- durable multi-step flows
- a friendlier `goknox new`

The bar is the same as phase 1: **plain code, explicit registration, no hidden runtime.** Every listener, channel, workflow and route is listed by hand in one obvious file.

## Goals

1. **Web auth (Breeze-level):**
   - register, login, logout, remember-me
   - email verification
   - forgot and reset password
2. **API auth:** bearer tokens in the style of Sanctum personal access tokens.
3. **Mail:** a small SMTP mailer, Mailpit for local dev, sending through River.
4. **Events and listeners:** typed, explicit, either sync or queued.
5. **Broadcasting:** SSE with stored messages and replay on reconnect, cross-instance fan-out, private-channel authorisation, htmx-sse on the client.
6. **Workflows:** DBOS Go, with one real example flow.
7. **CLI prompts:** `goknox new` asks for any missing options.
8. **Fold-ins from the phase 1 follow-ups:**
   - the scs/WrapMiddleware response bug
   - `/api` passing through sessions and CSRF
   - the trailing-`\` APP_NAME bug

## Non-goals

- OAuth or social login, 2FA, teams, roles. Policies are plain functions; a roles system is the app's job.
- Token abilities and scopes. Leave a column-free design that can add them later.
- Distributed rate limiting. The in-memory limiter is per instance; this is documented.
- WebSockets or client→server messages over the broadcast channel. SSE only.
- Inertia. Phase 3 reuses all of this, but no React code lands now.

## Anti-goals

These would make phase 2 a failure even if it works:

- Reflection-based or global registries for events, listeners, channels or workflows.
- An auth flow that leaks whether an email exists: on forgot-password, or as a timing difference on login.
- Session fixation. The session token must be renewed on login and on logout.
- Tests that need real SMTP, real network or real API keys.
- A broadcast that is silently lost across a deploy. That is why messages are stored.
- Breaking any phase 1 guarantee:
  - `make pack-check test ref-test e2e` stays green.
  - The image stays distroless and static.
  - Nothing but Caddy is published in the Caddy overlay.

## Approaches considered

**How to split the build. The user picked B.**

| | Approach | Trade-off |
|---|---|---|
| A | One plan, one branch, about 25 tasks | Fewest handoffs. Nothing is usable until the end, and auth design mistakes surface late. |
| **B** | **Three sequential plans (2a → 2b → 2c), one design doc** | **Usable auth starter after 2a. Smaller reviews. Later parts build on merged, reviewed code.** |
| C | Three parallel branches | Fails in practice: broadcasting needs auth, workflows need mail and register, and all three keep touching bootstrap, services, routes and migrations. |

Each sub-phase gets its own plan file. The sub-phase merges to `main` only with `make pack-check test ref-test e2e` green, and the archives are re-packed.

**Other choices the user made in conversation:**

- **Auth scope:** option C — register, login/logout, password reset, email verification, remember-me.
  - Rejected A (no reset, so not usable for a real app).
  - B was the original recommendation; the user went further.
- **`/api`:** option B — bearer tokens.
  - Rejected A (session-only `/api`), because the user's other apps have native clients.
- **Missed broadcasts:** option B — stored and replayed.
  - Rejected A (payload carried in NOTIFY): 8 KB limit, and anything sent while disconnected is lost.

## Sub-phase 2a — sessions fix, web auth, mail, API tokens

### 2a.0 Session middleware fix (first task, prerequisite)

**The bug.** `echo.WrapMiddleware(s.Sessions.LoadAndSave)` never restores `c.Response`. When a handler returns an error, Echo's error handler writes through the scs-wrapped writer. That commits the session a second time, so `Set-Cookie` is sent twice. On panic it can commit a half-written session.

**The fix.** Replace it with a small native Echo middleware in `internal/web/session.go`. It does the same as scs `LoadAndSave`:

1. Read the cookie.
2. `Load` the session.
3. Put the context on the request.
4. Run the handler.
5. Then `Commit` and write the cookie exactly once, **before** the response is committed. This is done through a `Response.Before` hook, or an equivalent the builder verifies in Echo v5.
6. Restore `c.Response` afterwards.

**Load and commit errors** go through `web.ErrorHandler`, so `/api` gets JSON. This fixes the "plain-text 500" follow-up.

**Remember-me.** `RememberMe` must keep working with the hand-written middleware. scs exposes the persist decision through `sm.Status`/`Deadline` and the cookie-writing helpers; the builder confirms the exact API.

**Tests:**
- An error response carries exactly one `Set-Cookie` for the session.
- A panic does not commit the session.
- A remember-me session gets `Expires`/`Max-Age`; a normal one does not.

### 2a.1 Users and auth core

**Migration:** `users` already has `email_verified_at` and `remember_token` (phase 1). A new migration adds `session_version int not null default 0` (see "Logging out other sessions on reset") and drops `remember_token` — scs handles remember-me. Note: scs v2.9.0 has `SetDeadline`, usable if `RememberMe` alone can't carry a separate remember lifetime.

The email is unique and compared lowercase, using a `citext` column or a `lower(email)` unique index. **(Builder's choice; document it.)**

**`models`:**
- `CurrentUser(ctx) (*User, bool)` and `WithUser(ctx, *User) context.Context`.
- `VerifyPassword`, `SetPassword` with bcrypt. Cost: the existing factory uses 4 for tests, the app uses `bcrypt.DefaultCost`.
- `MarkEmailVerified`.

**`internal/auth`** holds the logic, not the HTTP. My call on placement; the builder may split it.
- `Attempt(ctx, db, email, password) (*User, error)`. It runs a bcrypt compare **even when the user doesn't exist**, against a fixed dummy hash, so there is no timing oracle.
- `Login(ctx, sessions, user, remember bool)`:
  1. `RenewToken`.
  2. `Put("user_id")`.
  3. `RememberMe(remember)`.
- `Logout(ctx, sessions)`: `RenewToken`, then `Destroy` (or `Remove` + renew).

**Remember-me config:**
- `Sessions.Cookie.Persist = false`.
- `RememberMe(true)` makes the cookie persistent for `SESSION_REMEMBER_LIFETIME`, default `720h` (30 days).
- The default session stays a browser-session cookie with the existing `SESSION_LIFETIME` idle timeout.
- **(My call.)** If scs ties persistence to one lifetime, use one lifetime and document it. The builder verifies.

**Middleware in `internal/web` (or `internal/auth`):**
- `LoadUser`: resolves the session user into the context on every web request.
- `RequireAuth`:
  - Web: redirect to `/login` and remember the intended URL.
  - JSON: 401.
- `RequireGuest`: logged-in users are redirected to `/dashboard`.
- `RequireVerified`:
  - Web: redirect to `/verify-email`.
  - JSON: 403.

**Policies:** `policies/` holds plain `func(ctx context.Context, u *models.User, …) error` returning `ErrForbidden`. Ship one example that a test calls.

### 2a.2 Web auth pages and routes

The pages are templ files in `views/auth/` with Tailwind. They are plain forms with CSRF, and htmx is optional on them. Handlers live in `handlers/auth/`. Routes are listed in `routes/web.go`, grouped by guard.

| Route | Guard | Notes |
|---|---|---|
| `GET/POST /register` | guest | Name, email, password + confirm. On success: log in, dispatch `UserRegistered` (2b; in 2a call the mail directly — see 2a.3), redirect to `/dashboard`. |
| `GET/POST /login` | guest | Email, password, "remember me" checkbox. Rate limited. Generic error message. |
| `POST /logout` | auth | Redirect to `/`. |
| `GET /dashboard` | auth + verified | A placeholder page showing the user's name. |
| `GET /verify-email` | auth | "Check your email" notice plus a resend button. |
| `POST /email/verification-notification` | auth | Resend. Rate limited (e.g. 6 per minute). |
| `GET /verify-email/:id/:hash?expires=&signature=` | auth | Signed URL; see below. Redirect to `/dashboard` with a flash. |
| `GET/POST /forgot-password` | guest | Always the same response, whether or not the email exists. Rate limited. |
| `GET/POST /reset-password/:token?email=` | guest | New password + confirm. On success: invalidate all other sessions of that user (see below), log in or redirect to login. **(Builder's choice: redirect to login with a flash.)** |

**Signed URLs** (`internal/signed`):
- HMAC-SHA256 over method + path + sorted query except `signature`, keyed by a new `APP_KEY`.
- `APP_KEY` is base64, 32 bytes, required when `APP_ENV != local`, and generated by a new `key:generate` command that prints the line to paste into `.env`.
- The verification hash is `sha256(lowercase email)`, so an email change invalidates old links.
- The default expiry is 60 minutes.
- The signature is compared in constant time.

**Password reset tokens:**
- Table `password_reset_tokens(email pk, token_hash, created_at)`.
- The token is 32 random bytes, URL-safe, and only its SHA-256 is stored.
- A new request replaces the old row.
- Tokens expire after 60 minutes and are deleted on use.
- The table is pruned by a River periodic job, added to `commands/schedule.go`.

**Revoking API tokens on reset (my call, flagged for the user):** a successful reset also deletes all of that user's `personal_access_tokens` in the same transaction. Sanctum doesn't do this by default; we do because a reset usually follows a leak. Tested.

**Logging out other sessions on reset:**
- pgxstore stores opaque session blobs, so there is no index by user.
- **My call:** add `users.session_version int not null default 0`. It is stored in the session at login. `LoadUser` treats a mismatch as logged out. A reset bumps it.
- The same mechanism gives "log out other devices" for free later.

**Rate limiting:**
- Echo's `middleware.RateLimiter` with the memory store.
- Keyed per IP + lowercase email on login and forgot-password, and per IP on register and resend.
- A 429 renders the error page, or JSON for `/api`.
- Per-instance only. Documented in AGENTS.md and the deploy README.

### 2a.3 Mail

**`internal/mail`:**
- `Message{To, Subject, Text, HTML}`.
- A `Mailer` interface with `Send(ctx, Message) error`.
- `SMTPMailer`, built on `github.com/wneessen/go-mail` v0.8.2 (MIT; ≥ v0.7.2 avoids GO-2025-3988).
- `LogMailer`, which logs the message (useful with `MAIL_MAILER=log`).
- A test `FakeMailer` in `tests/` that records messages.

**Config:**
- `MAIL_MAILER` = `smtp` | `log`, default `smtp`
- `MAIL_HOST` (default `localhost`), `MAIL_PORT` (default `1025`)
- `MAIL_USERNAME`, `MAIL_PASSWORD`
- `MAIL_ENCRYPTION` = `none` | `starttls` | `tls`
- `MAIL_FROM_ADDRESS`, `MAIL_FROM_NAME`

**Templates:** in `views/mail/` (templ), rendered to HTML, with a plain-text version. **(Builder: text either from a separate templ or a hand-written string.)**

**Sending:**
- Always through River: a `jobs.SendMailArgs{Message}` job with the worker calling `Mailer.Send`.
- Handlers enqueue; they never send inline.
- `services.Services` gains `Mail mail.Mailer`, which the worker uses, and a helper `services.QueueMail(ctx, msg)`.

**Dev:**
- `compose.yaml` adds `mailpit` (`axllent/mailpit`, pin a tag).
  - SMTP on 1025 inside the network.
  - UI on `127.0.0.1:8025`.
- The Caddy overlay resets its ports like `db`.
- `.env.example` points at it.

**In 2a,** register and resend enqueue the verification mail directly. 2b moves this behind the `UserRegistered` event, and 2c moves it into the onboarding workflow. Each step keeps tests green.

### 2a.4 API tokens

**Table:**
```
personal_access_tokens(
  id bigserial,
  user_id fk on delete cascade,
  name text,
  token_hash bytea unique,
  last_used_at timestamptz null,
  expires_at timestamptz null,
  created_at timestamptz
)
```

**Token format:** `<id>|<40 random base62 chars>`, the Sanctum format. Only the SHA-256 of the random part is stored. Lookup is by id, then a constant-time hash compare.

**`/api` group:**
- Skips the session middleware and CSRF.
- The `stateless` skipper grows to cover `/api/` (including `/api/broadcast`, 2b.2).
- `RequireToken` reads `Authorization: Bearer`.
  - Missing, bad or expired → 401 JSON with `WWW-Authenticate: Bearer`.
  - On success it sets `models.WithUser` and updates `last_used_at`, throttled to at most once a minute per token so every request doesn't cause a write.

**Routes:**
- `POST /api/tokens`
  - Body: `{email, password, device_name}`.
  - Rate limited like login.
  - Returns `{token}` once.
  - Unverified users get the token (Sanctum does too); routes needing verification use `RequireVerified`.
- `DELETE /api/tokens/current`: revoke the token in use.
- `GET /api/user`: requires a token. Example payload.

**Commands:**
- `token:create <email> <name> [--expires 720h]` prints the token.
- `token:prune` deletes expired tokens. It is also scheduled daily.

`/api/version` stays public.

### 2a tests (feature)

**Every route in the table above**, including:
- wrong password
- unknown email has the same response and the same status as a wrong password
- remember-me cookie attributes
- a guest hitting an auth route → redirect with intended URL
- the verified guard
- a valid, expired and tampered signed link
- a reset token that is valid, expired, reused or wrong-email
- other sessions die after reset (via `session_version`), and the user's API tokens are revoked
- rate limit → 429
- the mail job is enqueued and the `FakeMailer` sees the right link when the job runs

**API:**
- issue, use, revoke, expired, malformed header
- an API POST without CSRF succeeds
- `/api` sets no session cookie

## Sub-phase 2b — events, listeners, broadcasting

### 2b.1 Events and listeners

`events/` holds event structs with JSON tags, e.g. `UserRegistered{UserID int64}`. Events carry IDs, not whole models, so queued listeners load fresh data.

**`internal/events`**, a small dispatcher using generics, with no reflection registry:
```go
type Dispatcher struct { ... }
func Listen[E any](d *Dispatcher, l func(ctx context.Context, e E) error)              // sync
func ListenQueued[E any](d *Dispatcher, name string, l func(ctx context.Context, e E) error) // via River
func Dispatch[E any](ctx context.Context, d *Dispatcher, e E) error
func DispatchTx[E any](ctx context.Context, d *Dispatcher, tx pgx.Tx, e E) error
```

**Sync listeners** run in order. The first error stops dispatch and is returned.

**Queued listeners:**
- Each becomes a River job `listener:<name>` carrying the JSON event.
- `DispatchTx` inserts with `InsertTx`, so a rollback drops them.
- A queued listener has a unique name. Registering the same name twice panics at startup, which is the explicit fail-fast.
- Queued listeners are registered as River workers in `jobs.All`. **The builder decides the exact bridge**, e.g. one generic `ListenerWorker` keyed by name. The constraint is that the same `events/register.go` wiring is used by `serve` (insert side) and `queue:work` (run side).

**Wiring:**
- `events/register.go`: `func Register(d *events.Dispatcher, s *services.Services)` lists every `Listen`/`ListenQueued` call by hand.
- `services.Services` gains `Events *events.Dispatcher`.

**Example:**
- Register dispatches `UserRegistered`.
- A queued listener `SendVerificationEmail` enqueues the mail. This replaces 2a's direct call.
- A sync listener logs it.

### 2b.2 Broadcasting

**Table:**
```
broadcasts(
  id bigserial pk,
  channel text,
  event text,
  data text,
  created_at timestamptz default now()
)
```
Index on `(channel, id)`.

**Publishing — `internal/broadcast`:**
- `Broadcaster.To(channels ...string).Send(ctx, event string, data string) error`.
- **Commit order = id order (builder-check finding, my call).** A sequence id taken inside a long transaction can commit after a higher id, and an `id > last` cursor would then skip it. So every publish is a **short, autocommit transaction** that first takes `pg_advisory_xact_lock(hashtext('goknox-broadcast'))`, then inserts and notifies. Publishes serialise for a few ms each, so ids commit in order.
- `SendTx(ctx, tx, …)` does **not** insert into `broadcasts` inside the caller's tx. It inserts a River `broadcast` job with `InsertTx`, so a rollback drops it. The job's worker calls `Send` after commit. Same for broadcast events dispatched with `DispatchTx`.
- Sending inserts the row, then `pg_notify('broadcasts', id)`, in the same tx.
- The payload is just the id.

**Hub:** one per process, started by `serve`.
- It holds a dedicated `pgx.Conn` doing `LISTEN broadcasts`, separate from the pool.
- On notify it loads the row and fans out to local subscribers of that channel.
- If the listen connection drops, it reconnects with backoff. After reconnecting it **replays from the last id it saw**, so no message is skipped across a blip. This is safe because ids commit in order (above).

**SSE endpoint `GET /broadcast?channels=a,b`:**
- It is under the web session middleware: auth comes from the session cookie. It is a GET, so CSRF doesn't apply.
- Each requested channel is authorised (below). Any denial → 403.
- Headers: `Content-Type: text/event-stream`, `Cache-Control: no-cache`, `X-Accel-Buffering: no`.
- Each message is written as `id: <row id>`, `event: <event>`, `data: <data>`, with multi-line data split per SSE spec, then flushed.
- A heartbeat comment `: ping` every 20 s, so Cloudflare (100 s idle cut) and Caddy keep it open.

**Replay:**
- On connect, it reads `Last-Event-ID` (header) **or** `?last_event_id=` (query) and sends rows with `id > last` for the subscribed channels, oldest first, capped at 500 rows.
- **More than 500 pending (my call):** send 500, then end the stream with `retry: 0`. The client reconnects with the new last id and gets the next page. Live delivery only starts once a replay page comes back short.
- **Cursor older than retention (my call):** if the last id is older than the oldest retained row on those channels, send one `event: reset` instead of a partial replay, then go live. The client shim reacts by reloading the page (`htmx.ajax` refresh or `location.reload()`; builder's choice).
- Then it switches to live.
- The handoff must not lose or duplicate: subscribe to the hub first, then replay, then drop live messages with id ≤ the last replayed id.
- **Why the query param:** the htmx-sse extension (`htmx-ext-sse` 2.2.4) adds its own reconnect on top of `EventSource`. Whether its re-created `EventSource` carries `Last-Event-ID` is unverified. The client therefore records the last id from the `htmx:sseMessage` event and rewrites `sse-connect` to include `last_event_id` before reconnecting.
  - The builder verifies the extension's behaviour first.
  - If native `Last-Event-ID` works, the query fallback stays but the client shim is dropped.

**Token clients (my call):** `GET /api/broadcast?channels=…` is the same handler behind `RequireToken` instead of the session, with no session or CSRF. Mobile apps and scripts can subscribe. Same channel authorisation, same tests.

**Auth during an open stream (my call):** auth is checked at connect, and again at every heartbeat. The handler stores the user id and `session_version` at connect, and at each heartbeat it re-reads `session_version` (and, for token streams, whether the token still exists and is unexpired). A mismatch closes the stream. So a password reset or a token revoke cuts off open streams within 20 s.

**Session lifetime:** the SSE handler must not keep the session "touched" or re-commit it per event. The 2a.0 middleware commits once, before the first byte.

**Pruning:** a River periodic job `broadcasts:prune` deletes rows older than `BROADCAST_RETENTION` (default `1h`), every 10 minutes.

**Channel authorisation — `routes/channels.go`:**
```go
func Channels(c *broadcast.Channels) {
    c.Public("announcements")
    c.Private("user.{id}", func(ctx context.Context, u *models.User, p broadcast.Params) bool {
        return strconv.FormatInt(u.ID, 10) == p["id"]
    })
}
```
- Patterns use `{name}` segments separated by `.`.
- Unknown channel → denied.
- A private channel with no user → denied.

**Client:**
- `htmx-ext-sse` is pinned and imported in `resources/js/app.ts`.
- The layout gets a slot for `hx-ext="sse" sse-connect="/broadcast?channels=…"`.
- The dashboard shows a live notifications list: `sse-swap="notification"` with `hx-swap="afterbegin"`.

**Example:** the `UserRegistered` sync listener, or a demo button on the dashboard, sends to `user.{id}`. The HTML is rendered from a templ component on the publisher side.

**Broadcast events:** an event can opt in by implementing `BroadcastOn() []string` and `BroadcastAs() (event string, data string, err error)`. `Dispatch` then also broadcasts it. This is an interface check on the concrete event, not reflection.

### 2b tests

- Dispatcher:
  - sync order and error
  - queued insert (`rivertest.RequireInserted`)
  - tx rollback drops queued listeners
  - duplicate name panics
- Broadcast:
  - send → subscriber receives
  - two hubs on the same DB both receive (cross-instance)
  - replay with header and with query
  - no duplicate at the handoff
  - multi-line data framing
  - heartbeat (injectable interval)
  - unauthorised private channel → 403
  - two concurrent publishers: ids arrive in commit order; a `SendTx` inside a rolled-back tx publishes nothing
  - replay over 500 pages across reconnects with nothing lost
  - too-old cursor → `reset` event
  - `/api/broadcast` with a token; no token → 401
  - reset (session_version bump) and token revoke close an open stream at the next heartbeat
  - unknown channel → 403
  - prune job
- SSE through `httptest.Server`, not `ServeHTTP`, because streaming needs a real flush.

## Sub-phase 2c — workflows, CLI prompts, fold-ins

### 2c.1 DBOS workflows

**Dependency:** `github.com/dbos-inc/dbos-transact-golang` v1.10.0 (MIT, Go ≥ 1.26).

**System tables:**
- They live in the `dbos` schema (`Config.DatabaseSchema`, default `dbos`).
- They are created by `dbos.Migrate(ctx, url, WithMigrateSchema("dbos"))`, called from the existing `database.Migrate` **inside the same advisory lock** after goose and rivermigrate.
- `Fresh` also drops `dbos`.
- Test truncation skips the `dbos` schema; DBOS state is reset per test some other way. **(Builder's choice: drop/recreate schema in the helper, or unique workflow IDs.)**

**Processes:**
- `queue:work` creates `dbos.NewContext` with `SystemDBPool` set to the app pool (or its own small pool; builder's choice, documented), registers every workflow, registers the queue(s), then `Launch`. On shutdown it calls `dbos.Shutdown(ctx, 10s)` alongside River's stop.
  - `Launch` recovers pending workflows.
  - Queued workflows return to their queue.
- `serve` and tests that only start workflows use `dbos.NewClient` with the same pool and schema, and enqueue by **name**: `dbos.Enqueue[R, P](client, queue, "workflow-name", input)`.
  - The serve process never registers or runs workflow code.
  - `services.Services` gains `Workflows dbos.Client`.

**Worker shape and versioning (user decided: one worker, pinned version):**
- Phase 2 supports exactly **one** `queue:work` process running DBOS. DBOS `ExecutorID` is fixed (`"worker"`), so recovery on `Launch` finds every pending workflow.
- `Config.ApplicationVersion` comes from `WORKFLOW_VERSION` (default `"1"`), never DBOS's binary-hash default. A deploy therefore resumes in-flight workflows on the new code.
- Rule, documented in AGENTS.md and the deploy README: changing the steps of a workflow that has in-flight runs means bumping `WORKFLOW_VERSION`, which leaves runs of the old version behind (listed via DBOS, not resumed).
- Several workers (unique executor IDs plus recovery of a dead worker's workflows) are deferred to phase 4 (k8s). The compose files keep `worker` at one replica, and the README says why.
- The recovery test must use a **new** DBOS context with the same `WORKFLOW_VERSION` (not just a restart of the same in-process context), so it proves "new binary, same version" resumes.

**Wiring:** `workflows/register.go` holds `func Register(ctx dbos.Context, s *services.Services)` and lists every `dbos.RegisterWorkflow(…, dbos.WithWorkflowName("onboarding"))` by hand. Names are constants in `workflows/names.go`, shared by register and enqueue.

**Example — `workflows/onboarding.go`:**
1. Step: enqueue the verification mail.
2. `dbos.Sleep(ctx, cfg.OnboardingReminderAfter)`, default `72h`, configurable for tests.
3. Step: load the user. If not verified, enqueue a reminder mail.
- The workflow ID is `onboarding-<userID>` (`WithEnqueueWorkflowID`), so it is idempotent.

**Takeover:** the `UserRegistered` queued listener now enqueues the onboarding workflow instead of the mail directly. The mail moves into the workflow's first step.

**Tests:**
- The workflow runs to completion with a tiny reminder delay.
- A verified user gets no reminder.
- An unverified user gets one.
- Recovery: launch, start a workflow, shut down mid-sleep, launch again, and it completes. This proves durability.
- `make ref-test` and e2e run with DBOS migrated.

**AGENTS.md** documents when to use River vs DBOS:
- **River:** single jobs, the schedule, and sending.
- **DBOS:** multi-step flows with waits, which must survive crashes.

### 2c.2 Interactive `goknox new`

**Dependencies:**
- `charm.land/huh/v2`, the current module path. `github.com/charmbracelet/huh` is deprecated. Check the license on add.
- `golang.org/x/term` for TTY detection.

**Behaviour:**
- When stdin **and** stdout are terminals and any of dir, module, name, ui, proxy or deploy is missing, prompt for the missing ones only.
  - Defaults are pre-filled. Module and name are derived from the dir as today.
  - UI, proxy and deploy are select lists. Options from later phases are shown disabled, with "(phase N)", or listed with a note if huh has no disabled state. Choosing one produces the same error message as the flag.
  - Validation reuses `Options.Validate` and its per-field checks inline.
- Not a TTY, or `--yes`/`-y` → no prompts. Today's behaviour exactly: flags + defaults, or the usage error, exit 2.
- `ACCESSIBLE=1` → huh accessible mode.
- A confirm step shows the summary before writing.

**Tests:**
- The non-TTY path is unchanged (existing tests).
- The prompt path is tested through an injectable `prompter` interface with a fake, so no real terminal is needed in CI. A `RunAccessible` smoke test with piped input is optional.

### 2c.3 Fold-ins

- `checkAppName` rejects a trailing `\`, with a test.
- The remaining phase 1 deferred minors are **not** in scope unless they touch code 2a–2c already changes. The builder notes any it fixes in passing.

## Constraints (all sub-phases)

**Stack and versions**
- Go 1.26 in go.mod.
- Echo ≥ 5.4.7. pgx v5. goose Provider. River v0.51.x.
- All new Go deps pinned in go.mod. New npm deps pinned exactly.
- The Sonatype checker is offline (token expired), so new dependencies (`go-mail`, `huh/v2`, `x/term`, `dbos`, `htmx-ext-sse`) are **unvetted**; note it in each plan.

**Build and packaging**
- The image stays distroless static: `CGO_ENABLED=0`, so no cgo deps.
- Every new table goes through goose migrations in `database/migrations`, except DBOS's own schema (2c.1).
- Archives (`internal/assets/*.tar.gz`) are re-packed and committed in each sub-phase. `make pack-check` must pass.

**Tests**
- No real network, SMTP or keys. Postgres from compose only.
- `go test -p 1` for DB packages, as today.

**Infra and process**
- Never write into `platform/infra`.
- Commits end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.

**`.env.example`** gains, with comments:
- `APP_KEY`
- `SESSION_REMEMBER_LIFETIME`
- `MAIL_*`
- `BROADCAST_RETENTION`
- `ONBOARDING_REMINDER_AFTER`
- `WORKFLOW_VERSION`

## Left to the builder

- Exact package split between `internal/auth`, `internal/web` and `models` for auth helpers.
- citext vs `lower()` index for email.
- Text-part source for mail.
- The bridge type between `ListenQueued` and River workers.
- DBOS pool: shared or separate. Test isolation for DBOS state.
- Page copy and visuals. Keep the phase 1 look: plain Tailwind, indigo accent.
- The exact rate-limit numbers. Sensible defaults: login 5/min per IP+email, forgot 3/min, register 10/hour per IP.

## Calls I made (for the user to review)

**Auth**
- Remember-me uses scs `RememberMe`, with no remember-token table (the phase 1 `remember_token` column is dropped). Default 30 days.
- Email verification uses signed URLs keyed by a new `APP_KEY`, with no table. Expiry 60 min. Generated by `key:generate`.
- Reset tokens are hashed in a table and expire after 60 min.
- A reset logs out other sessions via `users.session_version` **and revokes all the user's API tokens**.
- Rate limiting is in-memory and per instance.

**Mail**
- `wneessen/go-mail` for SMTP. Mailpit in compose for dev. All mail goes through River.

**API tokens**
- The Sanctum format `<id>|<secret>`. SHA-256 stored. `last_used_at` throttled. No scopes.

**Events**
- Events carry IDs, not models.
- Queued listeners are River jobs.
- `DispatchTx` keeps listener inserts in the same transaction.

**Broadcasting**
- Stored in a `broadcasts` table, pruned after 1 h.
- 20 s heartbeat. 500-row replay cap.
- A query-param fallback for the last event id, until the htmx-sse reconnect behaviour is verified.
- Publishes serialise on an advisory lock so ids commit in order; `SendTx` defers the publish to a River job after commit.
- Replay pages 500 at a time; a too-old cursor gets a `reset` event and the page reloads.
- `/api/broadcast` for token clients.
- Open streams re-check auth every heartbeat and close within 20 s of a reset or revoke.

**Workflows**
- DBOS runs in `queue:work`; serve enqueues through `dbos.Client` by name.
- One worker; fixed executor ID; `WORKFLOW_VERSION` pins the version (user decided A).
- Example: onboarding — verification mail, 72 h durable sleep, then a reminder.

**CLI**
- `charm.land/huh/v2` replaces the deprecated path.
- Prompts only on a TTY. `--yes` skips them.
