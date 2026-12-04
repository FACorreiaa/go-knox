# goknox Phase 2a (sessions fix, web auth, mail, API tokens) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Give the Templ reference app Breeze-level web auth, a mailer, and Sanctum-style API tokens, on a session middleware that commits exactly once.

**Architecture:**
- All work is in the reference app `templates/templ/` (module `app`).
- Auth logic lives in `internal/auth`, and its HTTP middleware sits next to it.
- Mail is rendered and sent only by River workers. Job args carry IDs or emails, never links or tokens.
- `/api` drops sessions and CSRF and switches to bearer tokens.
- The last task updates docs, re-packs the archives and runs the full pipeline.

**Tech Stack:**
- Go 1.26, Echo v5.4.7, pgx v5, goose, River v0.51.2.
- scs v2.9.0 + pgxstore, templ, Tailwind v4.
- New: `github.com/wneessen/go-mail` v0.8.2, Mailpit (dev only).

**Spec:** `docs/superpowers/specs/2026-12-04-goknox-phase2-design.md` (sections "Sub-phase 2a" and "Constraints"). Phase 1 spec: `docs/superpowers/specs/2026-12-04-goknox-design.md`.

**Where to run:**
- Branch `phase-2a`, never `main`.
- Commands below run from `templates/templ/` unless they say `(repo root)`.
- DB tests need Postgres on 54329: `make ref-db` (repo root) starts it.
- Test command for the reference app (repo root): `make ref-test`. For a single package: `cd templates/templ && TEST_DATABASE_URL=postgres://postgres:postgres@localhost:54329/app_test?sslmode=disable go test -p 1 ./<pkg>/... -run <Name>`. Run `go tool templ generate` first whenever a `.templ` file changed.

## Global Constraints

**Code style**
- Plain code with explicit registration. No reflection or global registries.
- Every route is listed in `routes/*.go`, every worker in `jobs.All`, every periodic job in `commands.Schedule`, every command in `bootstrap.Commands`.

**Versions and build**
- `go 1.26` in go.mod. Echo ≥ 5.4.7.
- `CGO_ENABLED=0` must still build, so no cgo deps. The image stays distroless static.
- New Go deps are pinned in go.mod. New npm deps are pinned exactly.
- Sonatype vetting is offline (token expired); go-mail is **unvetted**. Write that in the final report.

**Database**
- Every new table or column goes in a goose migration in `database/migrations/`, named `20261204NNNNNN_<name>.sql` with NNNNNN > 000001.
- `tests.DB` already truncates every public table except `goose_db_version` and `river_migration`, so new tables need no test wiring.

**Tests**
- No real network, SMTP or keys. Loopback-only fakes are fine.
- DB tests don't call `t.Parallel()`.

**Security**
- No auth response leaks whether an email exists, by body, status or timing (see Task 4 `Attempt`).
- The session token is renewed on login and on logout.

**Process**
- Commits are conventional and end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- Never write into `platform/infra`.

**Pinned values**

| Setting | Value |
|---|---|
| `SESSION_REMEMBER_LIFETIME` default | `720h` |
| Verification link expiry | 60 min |
| Reset token expiry | 60 min |
| Reset token | 32 random bytes, URL-safe base64 |
| API token | `<id>\|<40 base62 chars>` |
| API `last_used_at` | updated at most once a minute |

## Rulings this plan makes on the spec (for the reviewer)

1. **Mail job args carry IDs, not links or messages.** The spec says `SendMailArgs{Message}`. Instead:
   - `SendVerificationEmailArgs{UserID}`: the worker signs the link.
   - `SendPasswordResetArgs{Email}`: the worker creates the reset token, stores its hash and sends the link.

   Why: the plaintext reset token and links never land in `river_job`. The forgot-password handler also does identical work whether or not the email exists, which removes a timing oracle.

   Because of this, `services.Services` does **not** get `Mail` or `QueueMail`. The mailer lives only in `jobs.Deps`.
2. **`APP_KEY` when it's empty:**
   - Required (an error at `config.Load`) when `APP_ENV != local`.
   - In `local`, an empty key falls back to a fixed dev key, derived as `sha256("goknox-local-dev:" + APP_NAME)`, and `serve` logs a warning. That way `serve` and `queue:work`, which are different processes, agree on the key.
   - Format: `base64:<std-base64 of 32 bytes>`.
3. **Mailpit host vs. container:**
   - In `.env`, `MAIL_HOST=localhost` and `MAIL_PORT=1025`, used by `npm run dev` on the host.
   - Compose overrides `MAIL_HOST` for containers with `${COMPOSE_MAIL_HOST:-mailpit}`, the same pattern as `COMPOSE_DATABASE_URL`.
4. **Email case:** handlers normalise with `strings.ToLower(strings.TrimSpace(email))`. The `UNIQUE (email)` constraint is replaced by a unique index on `lower(email)`, and lookups compare `lower(email) = lower($1)`. No citext.
5. **Remember-me:**
   - At login: `RenewToken`, then `RememberMe(true)` and `SetDeadline(now + SESSION_REMEMBER_LIFETIME)`.
   - scs `RenewToken` resets the deadline to `Lifetime`, so `SetDeadline` must come **after** it.
   - `Sessions.Cookie.Persist = false`.
6. **Logout** calls `sm.Destroy`. The cookie is expired, and no flash survives logout.
7. **Rate-limit keys:**
   - Login and forgot-password: IP + lowercase form `email`.
   - Register: IP.
   - Resend: user id.
   - `POST /api/tokens`: IP only, because the extractor can't read a JSON body without consuming it.

---

## File structure (new and changed)

```
templates/templ/
  internal/web/session.go           NEW  Sessions middleware (replaces WrapMiddleware)
  internal/web/ratelimit.go         NEW  Throttle middleware
  internal/web/render.go            MOD  NewPage sets Page.User
  internal/signed/signed.go         NEW  HMAC signed URLs
  internal/mail/{mail,smtp,log}.go  NEW  Message, Mailer, SMTPMailer, LogMailer, FromConfig
  internal/auth/auth.go             NEW  HashPassword, Attempt, Login, Logout, Intended
  internal/auth/middleware.go       NEW  LoadUser, RequireAuth, RequireGuest, RequireVerified
  internal/auth/reset.go            NEW  CreateResetToken, ConsumeResetToken
  internal/auth/tokens.go           NEW  IssueToken, FindToken, RequireToken, CurrentToken
  config/config.go                  MOD  AppKey/Key, SessionRememberLifetime, Mail*
  models/user.go                    MOD  SessionVersion, ctx helpers, MarkEmailVerified, UpdatePassword
  models/token.go                   NEW  PersonalAccessToken + queries
  database/migrations/20261204000002_auth.sql            NEW
  database/migrations/20261204000003_password_reset_tokens.sql NEW
  database/migrations/20261204000004_personal_access_tokens.sql NEW
  jobs/jobs.go                      MOD  Deps, All(Deps)
  jobs/mail.go                      NEW  SendVerificationEmail*, SendPasswordReset*
  jobs/prune.go                     NEW  PruneResetTokens*, PruneTokens*
  handlers/auth/*.go                NEW  register, login, logout, verify, password reset
  handlers/dashboard/dashboard.go   NEW
  handlers/api/tokens.go            NEW  issue, revoke, user
  views/auth/*.templ                NEW  login, register, verify-email, forgot, reset
  views/pages/dashboard.templ       NEW
  views/mail/*.templ + text.go      NEW  verify, reset (HTML + plain text)
  views/layouts/app.templ           MOD  nav: guest links or user + logout
  commands/{key_generate,token_create,token_prune}.go NEW
  commands/work.go, commands/schedule.go, bootstrap/app.go, routes/{web,api}.go, services/services.go MOD
  tests/tests.go                    MOD  Config(), FakeMailer, DrainJobs, PostJSON, Delete, LoginAs
  compose.yaml, .env.example, AGENTS.md, README.md   MOD
overlays/proxy/caddy/compose.caddy.yaml   MOD  reset mailpit ports
overlays/deploy/hetzner/deploy/README.md  MOD  real SMTP, APP_KEY
```

## Review Focus

These are the failure modes most likely to bite a user that the spec's test list doesn't cover. Each one has a test in the task named.

1. **A remembered session outlives `SESSION_LIFETIME` on the server, not just in the cookie.** A session store row with a 2h deadline behind a 30-day cookie would log users out silently. Covered by Task 4 (`TestLoginRememberMeExtendsServerDeadline`).
2. **The intended-URL redirect is local-only and keeps its query string.** Rejects `//evil.com`, `https://evil.com` and `/\evil.com`. A signed verify link must survive a login detour. Covered by Tasks 4 and 6.
3. **A password over 72 bytes** gives a 422 validation error on register and reset, not a 500 from bcrypt. Covered by Tasks 5 and 7.
4. **Mixed-case or duplicate email:**
   - `Foo@Example.com` registers, then logs in as `foo@example.com`.
   - Registering a case-variant duplicate gives a 422, not a 500 from the unique index.

   Covered by Task 5.
5. **A malformed bearer token gives 401, never 500.** Cases: no `|`, non-numeric id, id overflowing int64, empty secret, `Bearer` with no value, a lowercase `bearer` scheme. Covered by Task 8.

---

### Task 1: Session middleware that commits once

**Files:**
- Create: `internal/web/session.go`
- Modify: `bootstrap/app.go` (replace `echo.WrapMiddleware(s.Sessions.LoadAndSave)`), `services/services.go` (drop the `ErrorFunc` plain-text writer)
- Test: `tests/feature/session_test.go`

**Interfaces:**
- Produces: `func Sessions(sm *scs.SessionManager) echo.MiddlewareFunc` in package `web`.

**What it does:**
1. Adds `Vary: Cookie` once.
2. Loads the session from the cookie named `sm.Cookie.Name` and puts the context on the request.
3. Registers an `echo.Response.Before` hook, obtained via `echo.UnwrapResponse(c.Response())`, that commits and writes the cookie exactly once. The logic is the same as scs `commitAndWriteSessionCookie`: on `Modified`, call `Commit` then `WriteSessionCookie`; on `Destroyed`, call `WriteSessionCookie(ctx, w, "", time.Time{})`.
4. If `next` returns nil and nothing was written, it commits after `next`, while the headers are still mutable.
5. On panic it marks the session as not-to-commit and re-panics, so `Recover` plus the error handler cannot persist a half-written session.
6. A `Load` or `Commit` error is returned as an error (500), so `web.ErrorHandler` renders it, as JSON for `/api` or `Accept: json`.

- [ ] **Step 1: Write the failing tests**

```go
// tests/feature/session_test.go
func TestErrorResponseSetsSessionCookieOnce(t *testing.T)
// Add route GET /test/flash-then-404 that calls web.Flash(...) and returns echo.ErrNotFound.
// Assert: status 404, len(res.Header.Values("Set-Cookie") whose name is "session") == 1,
// and len(res.Header.Values("Vary")) where value == "Cookie" == 1.

func TestPanicDoesNotCommitSession(t *testing.T)
// Route puts "k"="v" in session, then panics. Assert status 500, no "session" Set-Cookie,
// and SELECT count(*) FROM sessions == 0.

func TestAnonymousGetSetsNoCookie(t *testing.T)
// GET / → no "session" Set-Cookie header.

func TestSessionLoadErrorRendersThroughErrorHandler(t *testing.T)
// tests.WithServices swaps s.Sessions.Store for a store whose Find returns an error.
// GET /test/anything with Accept: application/json → 500, AssertJSON({"status":500,"message":"Internal Server Error"}).
```

Add a helper to `tests/tests.go`: `func (r *Response) Cookies(name string) []*http.Cookie`. It parses `Set-Cookie` from `r.Header` and returns the ones matching `name`. Later tasks use it.

- [ ] **Step 2: Run them and check they fail.** Run: `go test -p 1 ./tests/feature -run 'Session|Panic|Anonymous'`. Expected: FAIL. The error test sees 2 Set-Cookie, and the load-error test gets a plain-text body.
- [ ] **Step 3: Implement `web.Sessions` and wire it in `bootstrap.NewServer`.** Keep the `skip(stateless, …)` wrapper and its position.
- [ ] **Step 4: Run the tests.** Same command: PASS. Then `make ref-test` (repo root): PASS.
- [ ] **Step 5: Commit.** Message: `fix(templ): commit session once via native Echo middleware`

---

### Task 2: APP_KEY, signed URLs, key:generate

**Files:**
- Modify: `config/config.go`, `tests/tests.go` (`Config()`), `bootstrap/app.go` (register the command), `commands/serve.go` (dev-key warning)
- Create: `internal/signed/signed.go`, `commands/key_generate.go`
- Test: `config/config_test.go`, `internal/signed/signed_test.go`, `commands/key_generate_test.go`

**Interfaces:**
- Produces:
  - `config.Config.AppKey string` (`env:"APP_KEY"`).
  - `config.Config.Key []byte` (`env:"-"`). Filled by `Load` per Ruling 2; `tests.Config()` sets it to 32 fixed bytes.
  - `config.Config.DevKey bool`, true when the fallback was used.
  - `func ParseKey(s string) ([]byte, error)`. Accepts only `base64:` + std base64 decoding to exactly 32 bytes.
  - `signed.New(key []byte) *Signer`.
  - `func (s *Signer) Sign(u url.URL, expires time.Time) string`. Returns `u` with `expires=<unix>` and `signature=<hex hmac>` added. The MAC covers method `GET`, the path, and the query sorted by key, excluding `signature`.
  - `func (s *Signer) Verify(u *url.URL, now time.Time) error`. Returns `signed.ErrInvalidSignature` or `signed.ErrExpired`. Compares with `hmac.Equal`.
  - Command `key:generate` (`commands.KeyGenerate{Out io.Writer}`) prints `APP_KEY=base64:…` built from 32 `crypto/rand` bytes.

- [ ] **Step 1: Write the failing tests**

```go
func TestLoadRequiresAppKeyOutsideLocal(t *testing.T)   // APP_ENV=production, APP_KEY="" → error containing "APP_KEY"
func TestLoadRejectsMalformedAppKey(t *testing.T)       // "base64:AAAA" (3 bytes) and "plain" → error
func TestLoadLocalFallsBackToDevKey(t *testing.T)       // APP_ENV=local, APP_KEY="" → len(Key)==32, DevKey==true, same Key for same APP_NAME
func TestSignVerifyRoundTrip(t *testing.T)
func TestVerifyRejectsTamperedPathQueryOrSignature(t *testing.T) // change id segment, add a param, flip one hex char → ErrInvalidSignature
func TestVerifyRejectsExpired(t *testing.T)             // now = expires+1s → ErrExpired
func TestVerifyIgnoresQueryOrder(t *testing.T)
func TestKeyGeneratePrintsParsableKey(t *testing.T)     // output matches ^APP_KEY=base64:[A-Za-z0-9+/=]{44}\n$ and ParseKey succeeds
```

Use `t.Setenv` for config tests.

- [ ] **Step 2: Run them and check they fail.** Run: `go test ./config ./internal/signed ./commands -run 'Key|Sign|Verify|AppKey'`. Expected: FAIL (undefined).
- [ ] **Step 3: Implement.**
  - `serve` logs `slog.Warn("APP_KEY is empty; using an insecure local development key")` when `DevKey` is true.
  - Add `APP_KEY=` to `.env.example`, with a comment saying to run `go run . key:generate`.
- [ ] **Step 4: Run the tests.** Same command: PASS.
- [ ] **Step 5: Commit.** Message: `feat(templ): APP_KEY, signed URLs and key:generate`

---

### Task 3: Mailer, Mailpit, job deps and test helpers

**Files:**
- Create: `internal/mail/mail.go`, `internal/mail/smtp.go`, `internal/mail/log.go`
- Modify:
  - `config/config.go` (Mail*)
  - `jobs/jobs.go` (Deps)
  - `commands/work.go` (build deps)
  - `compose.yaml`
  - `../../overlays/proxy/caddy/compose.caddy.yaml`
  - `.env.example`
  - `tests/tests.go`
  - `go.mod`
- Test: `internal/mail/mail_test.go`, `tests/tests_test.go`

**Interfaces:**
- Produces:
  - Config fields:
    - `MailMailer string` (`MAIL_MAILER`, default `smtp`)
    - `MailHost` (`localhost`)
    - `MailPort int` (`1025`)
    - `MailUsername`, `MailPassword`
    - `MailEncryption` (`none`|`starttls`|`tls`, default `none`)
    - `MailFromAddress` (`hello@example.com`)
    - `MailFromName` (default empty → use `AppName`)
  - `mail.Message{To, Subject, Text, HTML string}`.
  - `type Mailer interface { Send(ctx context.Context, m Message) error }`.
  - `mail.FromConfig(cfg config.Config, log *slog.Logger) (Mailer, error)`. Unknown `MAIL_MAILER` returns an error.
  - `mail.NewSMTP(...)` and `mail.NewLog(log)`.
  - `jobs.Deps{Config config.Config; DB *pgxpool.Pool; Mail mail.Mailer; Log *slog.Logger}`.
  - `func All(d Deps) *river.Workers`. This replaces `All(log)`. Update every caller.
  - `commands.Work` builds `jobs.Deps` from its config and pool, with `mail.FromConfig`.
  - Test helpers in `tests`:
    - `type FakeMailer`, with `Send` and `Sent() []mail.Message`, safe for concurrent use.
    - `func (c *Client) Mail() *FakeMailer`, created per `tests.New`.
    - `func (c *Client) DrainJobs()`. Starts a River client on the test pool with `jobs.All(jobs.Deps{Config: tests.Config(), DB: pool, Mail: c.Mail(), Log: log})`. Waits until `river_job` has no rows in state `available`, `running` or `retryable` with `scheduled_at <= now()`, or fails the test after 10 s. Then stops the client.
    - `func (c *Client) PostJSON(path string, v any) *Response`.
    - `func (c *Client) Delete(path string) *Response`.

- [ ] **Step 1: Write the failing tests**

```go
func TestSMTPMailerSendsToLoopbackServer(t *testing.T)
// Start a minimal in-test SMTP server on 127.0.0.1:0 (net.Listen + textproto: 220, EHLO→250, MAIL/RCPT→250, DATA→354 then 250, QUIT→221).
// NewSMTP with that host/port, encryption "none". Send Message{To:"a@b.test",Subject:"Hi",Text:"plain",HTML:"<p>html</p>"}.
// Assert the captured DATA contains "Subject: Hi", "plain" and "<p>html</p>" and the RCPT was <a@b.test>.
func TestFromConfigSelectsMailer(t *testing.T)   // "smtp" → *SMTPMailer, "log" → *LogMailer, "bogus" → error
func TestDrainJobsRunsInsertedJobs(t *testing.T) // insert jobs.ExampleArgs via the client's queue, DrainJobs returns, river_job row state = completed
```

- [ ] **Step 2: Run them and check they fail.** Run: `go test -p 1 ./internal/mail ./tests -run 'SMTP|FromConfig|Drain'`. Expected: FAIL.
- [ ] **Step 3: Implement.**
  - `go get github.com/wneessen/go-mail@v0.8.2`.
  - **compose.yaml** — add a `mailpit` service:
    - `image: axllent/mailpit:v1.29` (or the newest v1 tag that exists; pin it).
    - Ports: `127.0.0.1:1025:1025` and `127.0.0.1:8025:8025`.
    - Add to the `x-app` environment: `MAIL_HOST: ${COMPOSE_MAIL_HOST:-mailpit}`.
  - **compose.caddy.yaml:** add `mailpit: { ports: !reset [] }`.
  - **.env.example:** add the `MAIL_*` block (comment: "Mailpit in dev; UI at http://localhost:8025") and replace the `# --- Phase 2 (not read yet) ---` block. Delete those stale lines.
- [ ] **Step 4: Run the tests.** Same command: PASS. Then `make ref-test` (repo root): PASS.
- [ ] **Step 5: Commit.** Message: `feat(templ): SMTP mailer, Mailpit and job deps`

---

### Task 4: Auth core: schema, models, login/logout, middleware, layout

**Files:**
- Create: `database/migrations/20261204000002_auth.sql`, `internal/auth/auth.go`, `internal/auth/middleware.go`, `policies/policies.go`
- Modify:
  - `models/user.go`
  - `config/config.go` (`SessionRememberLifetime`)
  - `services/services.go` (`Cookie.Persist = false`)
  - `internal/web/render.go` (`NewPage` sets `User`)
  - `views/layouts/app.templ` (`Page.User *models.User`, nav)
  - `bootstrap/app.go` (`auth.LoadUser` after sessions, skipped by `stateless`)
  - `tests/tests.go` (`Config()` gets `SessionRememberLifetime: 720h`)
- Test: `internal/auth/auth_test.go`, `tests/feature/auth_middleware_test.go`, `policies/policies_test.go`

**Interfaces:**
- **Migration:**
  - `ALTER TABLE users ADD COLUMN session_version int NOT NULL DEFAULT 0, DROP COLUMN remember_token`
  - `ALTER TABLE users DROP CONSTRAINT users_email_key`
  - `CREATE UNIQUE INDEX users_email_lower_key ON users (lower(email))`
  - Plus the Down migration.
- **`models`:**
  - `User.SessionVersion int` (`db:"session_version" json:"-"`), added to `userColumns`.
  - `FindUserByEmail` compares `lower(email) = lower($1)`.
  - `func WithUser(ctx context.Context, u *User) context.Context`.
  - `func CurrentUser(ctx context.Context) (*User, bool)`.
  - `func MarkEmailVerified(ctx context.Context, db DB, id int64) error`.
  - `func UpdatePassword(ctx context.Context, db DB, id int64, hash string) error`. Also does `session_version = session_version + 1` and `updated_at = now()`.
  - `var ErrEmailTaken = errors.New("email taken")`. `CreateUser` maps unique violation `23505` to it.
- **`internal/auth`:**
  - `func HashPassword(pw string) (string, error)`. Uses `bcrypt.DefaultCost`. Returns `auth.ErrPasswordTooLong` when `len(pw) > 72`.
  - `func Attempt(ctx context.Context, db models.DB, email, password string) (*models.User, error)`. Returns `auth.ErrInvalidCredentials`. On unknown email it still runs `bcrypt.CompareHashAndPassword` against a package-level dummy hash of cost `bcrypt.DefaultCost`.
  - `func Login(ctx context.Context, sm *scs.SessionManager, u *models.User, remember bool, rememberFor time.Duration) error`. Order: `RenewToken`, then `Put("user_id", u.ID)` and `Put("session_version", u.SessionVersion)`. If remember: `RememberMe(true)` and `SetDeadline(time.Now().Add(rememberFor))`.
  - `func Logout(ctx context.Context, sm *scs.SessionManager) error`. Calls `Destroy`.
  - `func SetIntended(ctx context.Context, sm *scs.SessionManager, r *http.Request)`. GET only. Stores `r.URL.RequestURI()`.
  - `func Intended(ctx context.Context, sm *scs.SessionManager, fallback string) string`. Pops the stored value. Returns it only if it starts with `/`, doesn't start with `//` or `/\`, and has no scheme or host. Otherwise returns `fallback`.
  - Middleware, all `echo.MiddlewareFunc`:
    - `LoadUser(sm *scs.SessionManager, db models.DB)`. Loads the user by `user_id`. If the user is missing or `session_version` doesn't match, it calls `sm.Remove` for both keys and continues as a guest.
    - `RequireAuth(sm *scs.SessionManager)`:
      - Guest + JSON (`Accept: application/json`) → 401.
      - Guest otherwise → `SetIntended`, then 303 to `/login`.
    - `RequireGuest()` → logged-in users get a 303 to `/dashboard`.
    - `RequireVerified()`:
      - Unverified + JSON → 403.
      - Unverified otherwise → 303 to `/verify-email`.
- **`policies`:**
  - `var ErrForbidden = errors.New("forbidden")`.
  - Example: `func UpdateUser(ctx context.Context, actor, target *models.User) error` returns nil iff `actor.ID == target.ID`, else `ErrForbidden`.
  - `web.ErrorHandler` (`internal/web/errors.go`) maps `errors.Is(err, policies.ErrForbidden)` to 403.

- [ ] **Step 1: Write the failing tests**

```go
// internal/auth/auth_test.go (package auth_test, uses tests.DB)
func TestHashPasswordRejectsOver72Bytes(t *testing.T)          // strings.Repeat("a",73) → ErrPasswordTooLong
func TestAttemptMixedCaseEmail(t *testing.T)                   // user "foo@example.com"; Attempt("FOO@Example.com","password") ok
func TestAttemptUnknownEmailAndWrongPasswordSameError(t *testing.T) // both errors.Is ErrInvalidCredentials
func TestIntendedRejectsOffsiteTargets(t *testing.T)
// table: "/dashboard?x=1"→kept; "//evil.com"→fallback; "/\\evil.com"→fallback; "https://evil.com"→fallback; ""→fallback

// tests/feature/auth_middleware_test.go — register test routes on c.Echo() behind the middlewares
func TestRequireAuthRedirectsGuestAndRemembersQuery(t *testing.T)
// GET /test/private?a=1 → 303 Location "/login"; after tests.LoginAs(c, u, false), a GET to /test/intended (handler returns auth.Intended(...,"/x")) → "/test/private?a=1"
func TestRequireAuthJSONGives401(t *testing.T)
func TestRequireGuestRedirectsUser(t *testing.T)
func TestRequireVerifiedRedirectsUnverified(t *testing.T)       // → 303 /verify-email
func TestSessionVersionMismatchLogsOut(t *testing.T)            // LoginAs, bump session_version in DB, GET /test/private → 303 /login
func TestLoginRememberMeExtendsServerDeadline(t *testing.T)
// LoginAs(c, u, remember=true): session cookie has MaxAge > 29 days AND sessions.expiry > now()+29 days.
// LoginAs(..., false): cookie has no Expires/MaxAge AND sessions.expiry <= now()+SESSION_LIFETIME+1m.
func TestLogoutExpiresCookieAndDeletesSession(t *testing.T)
func TestUpdateUserPolicy(t *testing.T)                        // policies_test.go: self → nil; other → ErrForbidden
func TestForbiddenPolicyErrorRenders403(t *testing.T)          // test route returns policies.ErrForbidden → 403
```

`tests.LoginAs(c *Client, u *models.User, remember bool)` is a test helper (add it to `tests/tests.go`). It registers, once per client, a test-only route `POST /test/login-as/:id` on `c.Echo()` that calls `auth.Login`, and posts to it. Task 5 tests use the real `/login`.

- [ ] **Step 2: Run them and check they fail.** Run: `go tool templ generate && go test -p 1 ./internal/auth ./tests/feature -run 'Hash|Attempt|Intended|Require|SessionVersion|RememberMe|Logout'`. Expected: FAIL.
- [ ] **Step 3: Implement.** The layout nav shows:
  - Guest: "Log in" and "Register" links.
  - User: name + a `POST /logout` form with `_csrf`.
- [ ] **Step 4: Run the tests.** Same command: PASS. Then `make ref-test` (repo root): PASS.
- [ ] **Step 5: Commit.** Message: `feat(templ): auth core, session_version and guards`

---

### Task 5: Register, login, logout, dashboard + rate limiting

**Files:**
- Create:
  - `handlers/auth/register.go`, `handlers/auth/session.go` (login/logout)
  - `handlers/dashboard/dashboard.go`
  - `views/auth/register.templ`, `views/auth/login.templ`
  - `views/pages/dashboard.templ`
  - `internal/web/ratelimit.go`
- Modify: `routes/web.go`, `views/pages/welcome.templ` (links)
- Test: `tests/feature/register_test.go`, `tests/feature/login_test.go`

**Interfaces:**
- Consumes: Task 4 (`auth.*`, `models.*`).
- Produces: `func Throttle(limit int, per time.Duration, key func(c *echo.Context) string) echo.MiddlewareFunc` in `web`.
  - Built on `middleware.RateLimiterWithConfig` with a `NewRateLimiterMemoryStoreWithConfig` store: `Rate = limit/per.Seconds()`, `Burst = limit`, `ExpiresIn = per`.
  - Denial → `echo.NewHTTPError(429, "Too many attempts. Please try again later.")`.
  - Also produces `web.KeyIPEmail` and `web.KeyIP` key funcs.
- **Routes** (in `routes/web.go`, grouped):
  - **guest:**
    - `GET/POST /register`. Throttle 10/hour on IP.
    - `GET/POST /login`. Throttle 5/min on IP+email for POST only.
  - **auth:** `POST /logout`.
  - **auth + verified:** `GET /dashboard`. RequireVerified is added in Task 6; in this task dashboard is auth-only.
- **Validation errors:** re-render the form with status 422, field errors, and the old input. Passwords are never echoed back. Rules:
  - name: required.
  - email: required, contains `@`, ≤ 255.
  - password: 8..72 bytes, confirmation equal.
  - duplicate email: "has already been taken".
- **Login failure:** 422 with the exact copy `These credentials do not match our records.`, the same for an unknown email and a wrong password.
- **Successful login:**
  - `auth.Login` with `remember = form remember == "on"`.
  - 303 to `auth.Intended(..., "/dashboard")`.
- **Successful register:**
  - `HashPassword`, `CreateUser` with the normalised email, `auth.Login(remember=false)`.
  - Flash `success` "Welcome!".
  - 303 to `/dashboard`.

- [ ] **Step 1: Write the failing tests**

```go
func TestRegisterCreatesUserAndLogsIn(t *testing.T)            // POST /register → 303 /dashboard; GET /dashboard AssertSee(name); DB email lowercased
func TestRegisterValidation(t *testing.T)                      // table: missing name, bad email, short pw, mismatch, 73-byte pw → 422 + message; password never in body
func TestRegisterDuplicateEmailAnyCase(t *testing.T)           // existing foo@example.com; register "Foo@Example.COM" → 422 "has already been taken"
func TestLoginSuccessRedirectsToIntended(t *testing.T)         // GET /dashboard → 303 /login; POST /login → 303 /dashboard
func TestLoginMixedCaseEmail(t *testing.T)
func TestLoginFailureSameForUnknownAndWrong(t *testing.T)      // both 422, identical body after stripping the CSRF token value
func TestLoginRenewsSessionToken(t *testing.T)                 // session cookie value before POST /login != after
func TestLoginRateLimited(t *testing.T)                        // 5 bad posts → 422 each; 6th → 429
func TestLogout(t *testing.T)                                  // POST /logout → 303 /; GET /dashboard → 303 /login
func TestGuestPagesRedirectUsers(t *testing.T)                 // logged in: GET /login → 303 /dashboard
```

- [ ] **Step 2: Run them and check they fail.** Run: `go tool templ generate && go test -p 1 ./tests/feature -run 'Register|Login|Logout|Guest'`. Expected: FAIL (404s).
- [ ] **Step 3: Implement.** Pages use plain Tailwind forms with the indigo accent, matching the phase 1 welcome page. The welcome page links to Log in / Register.
- [ ] **Step 4: Run the tests.** Same command: PASS. Then `make ref-test` (repo root): PASS.
- [ ] **Step 5: Commit.** Message: `feat(templ): register, login, logout and dashboard`

---

### Task 6: Email verification

**Files:**
- Create:
  - `jobs/mail.go` (verification half)
  - `views/mail/verify.templ`, `views/mail/text.go`
  - `handlers/auth/verify.go`
  - `views/auth/verify_email.templ`
- Modify: `jobs/jobs.go` (register worker), `routes/web.go`, `handlers/auth/register.go` (enqueue)
- Test: `tests/feature/verify_test.go`, `jobs/mail_test.go`

**Interfaces:**
- Consumes: `signed.Signer` (Task 2), `jobs.Deps` and `tests` helpers (Task 3), `auth.*` (Task 4).
- Produces:
  - `jobs.SendVerificationEmailArgs{UserID int64}`, kind `send_verification_email`.
  - Its worker:
    1. Loads the user. A missing user → `river.JobCancel`. Already verified → return nil.
    2. Builds `AppURL + /verify-email/{id}/{hex(sha256(lower(email)))}`.
    3. Signs it with expiry now+60 min.
    4. Renders `mail.VerifyEmail(appName, url)` to HTML, plus text from `mail.VerifyEmailText(appName, url) string`.
    5. Sends with subject `Verify your email address`.
- **Routes:**
  - `GET /verify-email` (auth): notice page plus a resend form.
  - `POST /email/verification-notification` (auth):
    - Throttle 6/min keyed on user id.
    - Enqueues the job, flashes `status` "A new verification link has been sent.", and 303s back.
    - Already verified → 303 `/dashboard`.
  - `GET /verify-email/:id/:hash` (auth):
    1. `id != current user` → 403.
    2. Hash mismatch → 403.
    3. `Signer.Verify` fails → 403 "Invalid or expired verification link."
    4. Otherwise `MarkEmailVerified` and 303 `/dashboard` with flash "Email verified.".
    5. An already-verified user → 303 `/dashboard`.
- `/dashboard` now also requires `RequireVerified`.
- Register enqueues `SendVerificationEmailArgs{UserID}` in the same transaction as `CreateUser`, using `s.Queue.InsertTx`.

- [ ] **Step 1: Write the failing tests**

```go
func TestRegisterSendsVerificationMail(t *testing.T)
// register, c.DrainJobs(); c.Mail().Sent() has 1 message to the address, subject "Verify your email address", Text and HTML contain a /verify-email/ link
func TestVerifyLinkMarksVerified(t *testing.T)                 // follow the link from the mail (path+query) → 303 /dashboard; DB email_verified_at not null
func TestVerifyLinkSurvivesLoginDetour(t *testing.T)           // log out, GET link → 303 /login; log in → 303 back to the exact link; → verified
func TestVerifyLinkRejects(t *testing.T)
// table → 403: tampered signature; expired (sign with past expiry via signed.New(tests.Config().Key)); other user's id; email changed after signing (update DB email)
func TestDashboardRequiresVerified(t *testing.T)               // unverified → 303 /verify-email
func TestResendEnqueuesAndThrottles(t *testing.T)              // POST resend → job inserted (rivertest.RequireInserted); 7th within a minute → 429
func TestVerificationWorkerSkipsVerifiedUser(t *testing.T)     // jobs/mail_test.go via rivertest.NewWorker: verified user → no mail sent
```

- [ ] **Step 2: Run them and check they fail.** Run: `go tool templ generate && go test -p 1 ./tests/feature ./jobs -run 'Verif|Resend|Dashboard'`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run the tests.** Same command: PASS. Then `make ref-test` (repo root): PASS.
- [ ] **Step 5: Commit.** Message: `feat(templ): email verification with signed links`

---

### Task 7: Forgot and reset password

**Files:**
- Create:
  - `database/migrations/20261204000003_password_reset_tokens.sql`
  - `internal/auth/reset.go`
  - `jobs/prune.go` (reset half)
  - `views/mail/reset.templ`
  - `handlers/auth/password.go`
  - `views/auth/forgot_password.templ`, `views/auth/reset_password.templ`
- Modify: `jobs/mail.go` (reset half), `jobs/jobs.go`, `commands/schedule.go`, `routes/web.go`, `views/mail/text.go`
- Test: `tests/feature/password_reset_test.go`, `internal/auth/reset_test.go`

**Interfaces:**
- **Table:** `password_reset_tokens(email text PRIMARY KEY, token_hash bytea NOT NULL, created_at timestamptz NOT NULL DEFAULT now())`. `email` is stored lowercased.
- **`internal/auth`:**
  - `func CreateResetToken(ctx context.Context, db models.DB, email string) (string, error)`. 32 `crypto/rand` bytes, `base64.RawURLEncoding`. Upserts the sha256 of the token.
  - `func ConsumeResetToken(ctx context.Context, tx pgx.Tx, email, token string) error`. Looks up the row by lower(email). Returns `auth.ErrInvalidResetToken` if there's no row, `created_at < now()-60m`, or the hash mismatches (`subtle.ConstantTimeCompare`). On success it deletes the row.
- **Jobs:**
  - `jobs.SendPasswordResetArgs{Email string}`, kind `send_password_reset`. The worker:
    - Unknown email → return nil, logging at debug.
    - Known email → `CreateResetToken`, link `AppURL + /reset-password/{token}?email={url.QueryEscape(email)}`, subject `Reset your password`.
  - `jobs.PruneResetTokensArgs{}`, kind `prune_reset_tokens`. Deletes rows older than 60 min. Scheduled hourly in `commands.Schedule()`.
- **Routes** (guest group):
  - `GET/POST /forgot-password`:
    - Throttle 3/min on IP+email.
    - POST always enqueues `SendPasswordResetArgs{normalised email}` and always returns the same 303 back with flash `status` "If that email is registered, we have sent a password reset link."
    - Invalid email format → 422.
  - `GET /reset-password/:token?email=`: form.
  - `POST /reset-password`: fields `token`, `email`, `password`, `password_confirmation`. Same validation as register (8..72, confirmation). In one tx:
    1. `ConsumeResetToken`
    2. `HashPassword`
    3. `UpdatePassword`, which bumps `session_version`
    4. commit

    Success → 303 `/login`, flash "Your password has been reset." Invalid token → 422 "This password reset token is invalid."

- [ ] **Step 1: Write the failing tests**

```go
func TestForgotPasswordSameResponseForUnknownEmail(t *testing.T) // known vs unknown: same status, same Location, same flash; after DrainJobs, mail only for known
func TestResetPasswordFlow(t *testing.T)                        // forgot → DrainJobs → extract link → GET form → POST new pw → 303 /login; Attempt with new pw ok, old fails
func TestResetLogsOutOtherSessions(t *testing.T)                // client A LoginAs; client B resets; A GET /dashboard → 303 /login
func TestResetTokenRejects(t *testing.T)
// table → 422: reused token; wrong email; expired (UPDATE created_at = now()-61m); garbage token
func TestResetPasswordTooLong(t *testing.T)                     // 73 bytes → 422, token still valid afterwards (tx rolled back)
func TestForgotPasswordThrottled(t *testing.T)                  // 4th POST for the same email within a minute → 429
func TestPruneResetTokens(t *testing.T)                         // old row deleted, fresh row kept
func TestResetTokenNotInJobArgs(t *testing.T)                   // after forgot: SELECT args FROM river_job → contains the email, no "token"
```

- [ ] **Step 2: Run them and check they fail.** Run: `go tool templ generate && go test -p 1 ./tests/feature ./internal/auth -run 'Forgot|Reset|Prune'`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run the tests.** Same command: PASS. Then `make ref-test` (repo root): PASS.
- [ ] **Step 5: Commit.** Message: `feat(templ): forgot and reset password`

---

### Task 8: API tokens, stateless /api, revoke on reset

**Files:**
- Create:
  - `database/migrations/20261204000004_personal_access_tokens.sql`
  - `models/token.go`
  - `internal/auth/tokens.go`
  - `handlers/api/tokens.go`
  - `commands/token_create.go`, `commands/token_prune.go`
- Modify:
  - `bootstrap/app.go` (`stateless` covers `/api/`, plus the commands)
  - `routes/api.go`
  - `jobs/prune.go`, `jobs/jobs.go`, `commands/schedule.go`
  - `handlers/auth/password.go` (revoke in the reset tx)
- Test: `tests/feature/api_tokens_test.go`, `commands/token_test.go`, `tests/feature/password_reset_test.go`

**Interfaces:**
- **Table:** `personal_access_tokens(id bigserial PRIMARY KEY, user_id bigint NOT NULL REFERENCES users ON DELETE CASCADE, name text NOT NULL, token_hash bytea NOT NULL UNIQUE, last_used_at timestamptz, expires_at timestamptz, created_at timestamptz NOT NULL DEFAULT now())`.
- **`models`:**
  - `PersonalAccessToken{ID, UserID int64; Name string; TokenHash []byte; LastUsedAt, ExpiresAt *time.Time; CreatedAt time.Time}`.
  - `func DeleteUserTokens(ctx context.Context, db DB, userID int64) error`.
- **`internal/auth`:**
  - `func IssueToken(ctx context.Context, db models.DB, userID int64, name string, expiresAt *time.Time) (string, error)`. Inserts the row, then returns `fmt.Sprintf("%d|%s", id, secret)`. The secret is 40 base62 chars from `crypto/rand`; the hash is sha256(secret).
  - `func FindToken(ctx context.Context, db models.DB, plain string) (*models.PersonalAccessToken, error)`. Splits on the first `|`. Returns `auth.ErrInvalidToken` for:
    - any parse failure
    - a missing row
    - a hash mismatch (constant time)
    - an expiry in the past
  - `func RequireToken(db models.DB) echo.MiddlewareFunc`. The scheme is matched case-insensitively. Failure → `echo.NewHTTPError(401, "Unauthenticated.")` with `WWW-Authenticate: Bearer`. On success it sets `models.WithUser`, sets `auth.WithToken`, and runs `UPDATE … SET last_used_at = now() WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < now() - interval '1 minute')`.
  - `func CurrentToken(ctx context.Context) (*models.PersonalAccessToken, bool)`.
- **Routes** (`routes/api.go`):
  - `GET /api/version` stays public.
  - `POST /api/tokens`:
    - Throttle 5/min on IP.
    - JSON body `{email, password, device_name}`. A missing field → 422.
    - Uses `auth.Attempt`. Failure → 422 `{"message":"The provided credentials are incorrect.","status":422}`.
    - Success → 201 `{"token":"<plain>"}`.
  - `DELETE /api/tokens/current` (token) → 204.
  - `GET /api/user` (token) → 200 with the `models.User` JSON.
- **Commands:**
  - `token:create <email> <name> [--expires 720h]` prints the plain token on one line.
  - `token:prune` deletes rows with `expires_at < now()`.
  - `jobs.PruneTokensArgs{}`, kind `prune_tokens`, scheduled daily.
- **Reset:** inside the Task 7 transaction, after `UpdatePassword`, call `models.DeleteUserTokens`.

- [ ] **Step 1: Write the failing tests**

```go
func TestIssueUseRevokeToken(t *testing.T)            // POST /api/tokens → 201; GET /api/user with Bearer → 200 email; DELETE current → 204; GET again → 401
func TestIssueTokenBadCredentials(t *testing.T)       // 422 + message; unknown email gives the same body
func TestAPIRejectsMalformedBearer(t *testing.T)
// table, each → 401 with WWW-Authenticate: Bearer and JSON body: "" (no header); "Bearer"; "Bearer nopipe"; "Bearer abc|secret";
// "Bearer 99999999999999999999|x"; "Bearer 1|"; "Basic dXNlcjpwYXNz"; valid id with wrong secret. Never 500.
func TestBearerSchemeCaseInsensitive(t *testing.T)    // "bearer <token>" → 200
func TestExpiredTokenRejected(t *testing.T)
func TestAPIPostWithoutCSRFAndNoSessionCookie(t *testing.T) // POST /api/tokens with WithoutFetchMetadata → 201; no "session" Set-Cookie on any /api response
func TestLastUsedAtThrottled(t *testing.T)            // two calls: last_used_at set once; set back 2 min → updated again
func TestTokenCreateAndPruneCommands(t *testing.T)    // token:create prints "<id>|..." usable via FindToken; prune deletes only expired
func TestResetRevokesAPITokens(t *testing.T)          // in password_reset_test.go: token works, reset password, token → 401
func TestIssueTokenThrottled(t *testing.T)            // 6th POST /api/tokens in a minute → 429 JSON
```

- [ ] **Step 2: Run them and check they fail.** Run: `go test -p 1 ./tests/feature ./commands -run 'Token|Bearer|API|LastUsed|Revokes'`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run the tests.** Same command: PASS. Then `make ref-test` (repo root): PASS.
- [ ] **Step 5: Commit.** Message: `feat(templ): API personal access tokens`

---

### Task 9: Seeder, docs, repack, full pipeline

**Files:**
- Modify:
  - `database/seeders/seeders.go`: the test user is created verified (`EmailVerifiedAt: now`).
  - `AGENTS.md`: new folders; how to add a guarded route, a mail, a policy; the per-instance rate-limit caveat; `key:generate`; Mailpit.
  - `README.md`: dev loop mentions Mailpit at http://localhost:8025, and `test@example.com` / `password`.
  - `../../overlays/deploy/hetzner/deploy/README.md`: set `APP_KEY` (run `docker compose run --rm app key:generate`), real `MAIL_*`, `COMPOSE_MAIL_HOST`, and drop Mailpit in production. Mailpit is dev-only; the README shows the `mailpit: { profiles: ["dev"] }` alternative or tells you to set `COMPOSE_MAIL_HOST`. Pick one and document it.
  - `internal/assets/*.tar.gz` (repo root, via `make pack`).
  - `scripts/e2e.sh` (repo root), if it needs `APP_KEY` or mail env. It doesn't if local fallback holds; verify.
- Test: the pipeline itself.

- [ ] **Step 1: Make the doc and seeder changes, then commit them** (`docs(templ): auth, mail and API token docs`). Packing reads **tracked** files only.
- [ ] **Step 2: Re-pack.** Run (repo root): `make pack && git add internal/assets && git commit -m "chore: repack templates for phase 2a"`.
- [ ] **Step 3: Full verification.** Run (repo root): `make pack-check test ref-test e2e`. Expected: every target passes and the output ends with `e2e: PASS`.
- [ ] **Step 4: Manual smoke** (record the output in the report):
  1. `cd templates/templ && docker compose up -d db mailpit && go run . migrate && go run . serve`
  2. Register at http://localhost:8080/register.
  3. Run `go run . queue:work` briefly.
  4. Confirm the mail shows up at http://localhost:8025 and the link verifies.
  5. `curl -X POST localhost:8080/api/tokens -H 'Content-Type: application/json' -d '{"email":"…","password":"…","device_name":"cli"}'` returns 201.
- [ ] **Step 5: Commit any fixes and push the branch** (`git push -u origin phase-2a`). Merging to `main` is the user's call.
