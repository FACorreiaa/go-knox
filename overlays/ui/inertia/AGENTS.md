# Go + Echo + Inertia + React + Postgres app

Echo v5 routes and handlers on the server, React 19 pages in the browser, joined by Inertia (gonertia on the server, Inertia 3 in the browser): a handler names a page component and its props, and Inertia renders it, with no client-side router or JSON API. Vite (Vite+) builds the TypeScript and Tailwind CSS; Postgres via pgx, goose migrations and River for background jobs. The module path is in `go.mod`; internal imports use it as their prefix (e.g. `<module>/models`).

## Layout

- `main.go` — loads config, builds `bootstrap.Commands`, dispatches `os.Args`.
- `bootstrap/app.go` — the HTTP server (middleware, then `routes.Web` and `routes.API`) and `Commands`, the one list of CLI commands.
- `routes/` — every route, by hand (`web.go`, `api.go`), and `channels.go` (broadcast channels). `/up` is the health check.
- `handlers/<resource>/` — one package per resource.
- `views/app.html` — the Inertia root template (a Go `html/template`, embedded by `views/app.go`): the Vite tags, then the page object and the element React mounts on.
- `resources/js/` — the React app: `app.tsx` (entry, `createInertiaApp`), `pages/` (one component per page, e.g. `pages/Auth/Login.tsx` is `Auth/Login`), `layouts/AppLayout.tsx` (nav and flash, around every page), `components/ui/` (button, input, label, card), `hooks/`, `lib/` (`cn`, the dashboard's notify outcome), `types.ts` (shared props and flash types), and two UI-neutral modules the Templ UI shares: `sse.ts` (the resuming SSE client) and `notifications.ts` (the notification payload helpers). `resources/css/app.css` is Tailwind, with `source(none)` and explicit `@source` lines for `resources/js` and `views/app.html`: Tailwind scans only those, so classes used anywhere else need a new `@source` line. Vite builds them into `public/build`, which is embedded in the binary and served only under `/build/`.
- `models/`, `services/`, `config/` — models and queries, the `services.Services` container, env config.
- `events/` — event types and `register.go`, the one list of listeners. `internal/events` is the typed dispatcher.
- `jobs/` — River job args and workers; `jobs.All` lists every worker.
- `workflows/` — DBOS workflows; `register.go` is the one list; names in `names.go`.
- `commands/` — CLI commands and `commands.Schedule` (periodic jobs).
- `database/` — `migrations/` (goose SQL), `seeders/` (`seeders.All`), `factories/`.
- `internal/` — `web` (the Inertia wrapper and `web.Page`, flash, session, rate limits, error handler), `inertiaflash` (Inertia's flash and validation errors in the session), `accounts` (register, password reset and their validation, shared by every UI), `auth` (login, guards, tokens), `mail` (mailers), `signed` (signed URLs), `vite` (asset tags), `quotes`, `events` (dispatcher), `broadcast` (publish, hub, SSE).
- `policies/` — authorization rules (`policies.ErrForbidden` renders as 403).
- `views/mail/` — templ templates for outgoing mail. `*_templ.go` is generated and gitignored.
- `tests/` — helpers (`tests.New`, `tests.DB`) and `tests/feature/` HTTP tests.

## Commands

Run with `go run . <command>` or `/app <command>` in the image. No argument means `serve`.

- `serve`, `queue:work`, `migrate`, `migrate:fresh`, `db:seed`, `make:migration <name>`, `route:list`, `key:generate`, `token:create`, `token:prune`, `inspire`, `list`.
- Dev loop: `npm run dev` (server and queue under air, plus Vite). Needs Postgres and Mailpit: `docker compose up -d db mailpit` (Mailpit UI: http://localhost:8025). `db:seed` creates `test@example.com` / `password`, already verified; outside `APP_ENV=local` it refuses unless given `--force`.
- After editing any `.templ` file (the mail templates in `views/mail`, `internal/vite`) run `go tool templ generate`. Builds and tests fail on stale or missing `*_templ.go`.
- Tests: `go test -p 1 ./...`. Vet: `go vet ./...`. Frontend: `npm run check` (format and lint), `npm run types:check`, `npm test` (unit tests, `vp test`), `npm run build`.

## Conventions

- Handlers use the seven resource verbs: `Index`, `Create`, `Store`, `Show`, `Edit`, `Update`, `Destroy`. Each is a constructor returning an `echo.HandlerFunc`, e.g. `func Show(s *services.Services) echo.HandlerFunc`. An action that fits none of them becomes its own resource package, not a custom verb on an existing one.
- Nothing registers itself. Every route, job, command, seeder and migration is listed by hand in an explicit list. No reflection, no `init()` registries.
- Check sibling files first and match them. Keep functions short and names domain-oriented; comment only a non-obvious why.
- `APP_ENV` defaults to `local` (cookies not Secure). The Docker image sets `APP_ENV=production`, which needs HTTPS.
- `APP_KEY` signs URLs (email-verification links) and is required when `APP_ENV` is not `local`. Password-reset links carry random tokens stored (hashed) in the database, not signatures, so rotating `APP_KEY` invalidates outstanding verification links only. A signed link ignores query parameters added after signing (a click tracker's `utm_source`), so a handler behind one reads only its path and the parameters it names to `signed.Verify`. Generate one with `go run . key:generate` (or `docker compose run --rm --no-deps -e APP_ENV=local app key:generate`) and paste it into `.env`. The image sets `APP_ENV=production`, so any container run outside compose needs `APP_KEY`.
- `SESSION_LIFETIME` is an idle (sliding) timeout: `auth.LoadUser` extends a logged-in session to now+`SESSION_LIFETIME` once less than half is left. A "remember me" login instead lasts `SESSION_REMEMBER_LIFETIME`, absolute, from login.
- `MAIL_MAILER=log` logs full message bodies, including verification and reset links. Use it for development only.
- Request bodies are capped at 1 MiB (`maxBodyBytes` in `bootstrap/app.go`); a larger one gets 413 before sessions, CSRF or a handler read it. Raise it there before adding uploads.
- Rate limits (`web.Throttle`) are per instance and held in memory: they reset on restart and are not shared between replicas. They read time from `s.Now`; in tests (`tests.New`) that clock is stopped, so a limit never refills unless the test calls `c.Advance(d)`.
- Emails are unique case-insensitively, through a unique index on `lower(email)`.
- `/api` uses bearer tokens (`token:create`, `POST /api/tokens`), not sessions or CSRF. Browser routes use the session and CSRF.
- The CSRF cookie is `XSRF-TOKEN` and is not HttpOnly, so scripts can read it: a double-submit token sent back as `X-XSRF-TOKEN` (Inertia's HTTP client does this by itself, for the router, `useForm` and `useHttp`), `X-CSRF-Token` or the `_csrf` field of a form body. A token in the URL query is ignored: URLs end up in logs, history and the Referer header. A same-origin request also passes on its `Sec-Fetch-Site` header. A plain `fetch` should still send `X-XSRF-TOKEN`; prefer `useHttp`.
- Queued listener names become permanent River job kinds (`listener:<name>`). Renaming one strands the jobs already queued under the old name, so add a new listener and retire the old one after it drains.
- The broadcast hub holds a direct Postgres connection with `LISTEN`; it does not work through PgBouncer transaction pooling. One hub runs per `serve` process.
- `BROADCAST_RETENTION` (default `1h`) is how long broadcasts stay replayable; `broadcasts:prune` deletes older ones every 10 minutes. `BROADCAST_HEARTBEAT` (default `20s`) is the SSE keep-alive and also how often an open stream rechecks that the login or token is still valid. Both must be positive; `config.Load` rejects anything else. The `Caddyfile` skips `encode` for the stream paths.
- New pages' `<main>` use `w-full flex-1`: `AppLayout` is a flex column.
- **River vs DBOS.** River is for single jobs, the schedule, and sending (mail, broadcasts). DBOS is for multi-step flows with waits that must survive crashes. A workflow step that sends something inserts a River job.
- **Workflow versions.** Changing the steps of a workflow with runs in flight means bumping `WORKFLOW_VERSION`. Old-version runs are then left behind: listed via DBOS, not resumed. That includes runs still ENQUEUED and not yet started, e.g. an onboarding queued just before the deploy, whose user gets no mail; the resend-verification button covers it.
- Only one `queue:work` runs DBOS (executor ID `worker`); it resumes that executor's pending workflows on start. `serve` only holds a client that enqueues. Each opens its own DBOS pool (up to 20 connections unless the URL sets `pool_max_conns`), separate from the app pool, because DBOS holds a `LISTEN` connection that would otherwise pin one of the app's. `DBOS__APPVERSION` and `DBOS__VMID` override the version and executor ID; do not set them.
- CPU: the Go runtime sets GOMAXPROCS from the container's CPU limit and keeps it current. Don't call `runtime.GOMAXPROCS(n)` or add `automaxprocs`; both stop those updates. `serve` and `queue:work` log `gomaxprocs` in their first line (`boot`), and `runtime_test.go` fails if a `godebug` line in `go.mod` turns the behaviour off.
- Registering starts the `onboarding` workflow (the `start_onboarding` listener): it sends the verification mail, waits `ONBOARDING_REMINDER_AFTER`, then reminds an unverified user. Each step retries a failed insert 5 times with backoff (1s to 16s) before the run ends in ERROR, and inserts its job unique by args, so a step run again after its insert committed (a retry, or a crash before DBOS recorded the step) queues no second mail while the first job is still in `river_job` (not cancelled or discarded; completed jobs are kept 24h).

## Inertia

- **Pages.** A handler renders a page with `web.Page(c, s, "Component", gonertia.Props{...})`: the JSON page object for an Inertia visit, `views/app.html` for a full page load. The component is `resources/js/pages/<Component>.tsx`, default export, receiving the props as React props. `web.PageStatus` sets another status. The error handler renders `Error` with `{status, message}` for a page or an Inertia visit, and JSON for API clients.
- **Shared props.** Every page also gets `auth` (`{user: {id, name, email, email_verified} | null}`), `appName` and `errors`, read with `usePage().props` and typed in `resources/js/types.ts`. Add one in `sharedProps` (`internal/web/inertia.go`), then in `SharedProps`.
- **Forms and errors.** Pages submit with Inertia's `useForm` (or `<Form>`), which posts JSON. The handler reads the body with `web.Bind(c, &in)` (JSON or a form, body only, never the query; fields need `json` and `form` tags). On failure it returns `web.BackOr(c, s, errs, "/its-form")`: a 303 back to the page with `errs` as `props.errors`, which `useForm` exposes as `form.errors.<field>`; show each under its field. Never answer a failed form with a 422 or a rendered page. On success redirect with `c.Redirect(http.StatusSeeOther, ...)`.
- **Flash.** `web.Flash(c, s.Sessions, kind, msg)` before a redirect shows on the next page as `page.flash.<kind>` (`usePage().flash`, top level, not in props). `AppLayout` shows `success`, `status`, `warning` and `error` as a notice the user can dismiss.
- **Requests that are not pages.** An endpoint that answers 204 or JSON (e.g. `POST /dashboard/notify`) is called with `useHttp`, not `router.post`, which expects a page back.
- **Live updates.** `useEventSource(url, event, onMessage)` (`resources/js/hooks/use-event-source.ts`) subscribes to a `/broadcast` stream while the component is mounted; on `event: reset` it reloads the page.
- **Asset version.** Inertia's version is the MD5 of `public/build/manifest.json`. A visit with an older version gets a 409 and the browser does a full reload, so a deploy picks up new assets.
- **gonertia rules.**
  - Mount gonertia only through `web.Inertia` (in `pageMiddleware`, `routes/pages.go`), never `echo.WrapMiddleware(i.Middleware)`: that turns handler errors into redirects and panics into empty 200s, and drops `Vary: Cookie`.
  - Never use `ShareProp` (process-wide) for anything about the request or user; per-request props go through `gonertia.SetProp(ctx, ...)` (see `web.ShareProps`).
  - The Inertia middleware goes on page routes only (the `page(...)` helper in `routes.Web`), never on `/api`, `/broadcast`, `/up` or `/build`: it pops the session's flash data on every request it sees.
- **SSR**: pages render in the browser, unless the app was generated with `--ssr` (then see `docs/ssr.md`).

## How to add things

- **Route**: add the handler to `handlers/<resource>/`, then register it in `routes.Web` (pages with `page(...)` middleware) or `routes.API`. Assets stay under `/build/`; nothing is served at `/` except routes.
- **Migration**: `go run . make:migration create_posts_table` writes `database/migrations/<timestamp>_create_posts_table.sql` with `-- +goose Up` / `Down` sections. Migrations are embedded (`migrations.FS`); apply with `go run . migrate`.
- **Job**: add an args type (`Kind()`) and a worker in `jobs/`, then add `river.AddWorker(...)` in `jobs.All`. For a periodic job also add it to `commands.Schedule`. Enqueue with `s.Queue.Insert`.
- **Command**: implement `commands.Command` (`Name`, `Description`, `Run`) in `commands/`, then add it to `bootstrap.Commands`.
- **Seeder**: add a `seeders.Seeder` to `seeders.All`. Seeders must be safe to run repeatedly.
- **Guarded route**: attach guards per route in `routes.Web`: `auth.RequireAuth(s.Sessions)` for signed-in users, `auth.RequireVerified()` after it for verified emails, `auth.RequireGuest()` for login-style pages. For rate limits add `web.Throttle(s.Now, limit, per, key)`. In `routes.API` use `auth.RequireToken(s.DB)`.
- **Mail**: add a templ template in `views/mail/`, then a job in `jobs/` (args plus worker, registered in `jobs.All`) that builds a `mail.Message` and calls `Deps.Mail.Send`. Handlers only enqueue the job; mail is never sent inline in a request.
- **Policy**: add a function to `policies/` returning nil or `policies.ErrForbidden`, and call it from the handler: `if err := policies.UpdateUser(ctx, actor, target); err != nil { return err }`.
- **Event**: add a struct to `events/events.go`. Dispatch it with `ievents.Dispatch(ctx, s.Events, e)`, or `ievents.DispatchTx(ctx, s.Events, tx, e)` inside a transaction (queued listener jobs and broadcasts then exist only if it commits; sync listeners run before commit and outside the tx). `Dispatch` is not atomic: it runs sync listeners, then inserts queued listener jobs, then broadcasts, and a failure part-way returns the error but leaves the earlier effects in place. Use `DispatchTx` when that matters.
- **Sync listener**: in `events/register.go`, `ievents.Listen(d, func(ctx, e MyEvent) error {...})`. It runs inside `Dispatch`, in order; the first error stops the rest.
- **Queued listener**: `ievents.ListenQueued(d, "name", func(ctx, e MyEvent) error {...})` in `events/register.go`. Names match `^[a-z0-9][a-z0-9_]*$` and are unique. The event is stored as JSON, so it must survive a round trip. Needs no entry in `jobs.All`.
- **Broadcast event**: give the event `BroadcastOn() []string` (channels) and `BroadcastAs() (event, data string, err error)` (SSE event name and payload). Payloads are JSON for the page's script to render: `NotificationSent` sends `{"id","message","at"}`, with a random `id` so the dashboard (`resources/js/pages/Dashboard.tsx`, through `parseNotification` and `prependUnique` in `resources/js/notifications.ts`, shared with the Templ UI) skips a malformed payload and drops a notification a reconnect replays. Dispatching it publishes it after its listeners.
- **Broadcast**: `s.Broadcast.To("channel", ...).Send(ctx, event, data)` publishes immediately; `SendTx(ctx, tx, event, data)` publishes through a River `broadcast` job after the transaction commits. Declare every channel in `routes/channels.go`: `c.Public("name")` or `c.Private("user.{id}", func(ctx, u, params) bool {...})`.
- **Stream**: `GET /broadcast?channels=a,b` (1 to 20 channels) is SSE. Guests may subscribe to public channels; private ones need a login. `GET /api/broadcast` is the same handler behind a bearer token. A bad channel list or cursor is 400; a denied or unknown channel is 403. Every stream starts with `retry: 3000`. A stream whose client falls 64 messages behind on its channels (a burst) is closed rather than slowing the others; the client reconnects with its cursor and replays what it missed, so nothing is lost.
- **Replay**: send `Last-Event-ID` or `?last_event_id=`; if both are given the larger wins. A full page of 500 events ends with `retry: 0` and the stream closes, so the client reconnects for the next page. `event: reset` means messages after the cursor on one of the requested channels were pruned (`broadcasts:prune` keeps a per-channel watermark in `broadcast_prunes`), or the cursor is ahead of the database; `useEventSource` reloads the page on it. `resources/js/sse.ts` (`openStream`, which `useEventSource` uses; shared with the Templ UI) reopens a stream the browser gave up on (an HTTP error) from the last seen id, unless a status check of the stream gets 401 or 403 (the tab was logged out): then it stops. Pruning other channels never resets a cursor, so an idle tab on a quiet channel keeps replaying. The dashboard seeds the cursor with `broadcast.LastID`.
- **Workflow**: write a `dbos.Workflow[P, R]` in `workflows/`, add its name to `names.go`, and register it in `workflows.Register` (`register.go`). Start it with `dbos.Enqueue` through `s.Workflows`, by name, on `workflows.Queue` (see `workflows.StartOnboarding`). Steps are `dbos.RunAsStep`; waits are `dbos.Sleep`. A sleeping workflow occupies a queue worker slot for its whole sleep, so do not put a concurrency limit (`dbos.WithWorkerConcurrency`, `WithGlobalConcurrency`) on a queue that runs long-sleeping workflows: runs past the limit stay ENQUEUED until a sleeper finishes. Workflow names, like listener names, are stored with every run, so a rename strands runs in flight.
- **Page**: write the handler (`return web.Page(c, s, "Posts/Index", gonertia.Props{"posts": posts})`), add `resources/js/pages/Posts/Index.tsx` (default export, typed props), and register the route in `routes.Web` with `page(...)`. A form posts with `useForm` and the handler follows **Forms and errors** above. Test it with `c.Inertia(...)` and `AssertInertia` (see Testing).

## Testing

- DB tests use `tests.DB(t)` (pool on `TEST_DATABASE_URL`, default `postgres://postgres:postgres@localhost:54329/app_test?sslmode=disable`; after each test every table except `goose_db_version` and `river_migration` is truncated, and so is every table in schema `dbos` except `dbos_migrations`) and HTTP tests use `tests.New(t)` (see `tests/feature`).
- Run `go test -p 1 ./...` so packages do not share the test database concurrently.
- Never call `t.Parallel()` in a test that touches the database.
- Never hard-code IDs; create rows with `database/factories` and use the returned values.
- Tests that use `tests.DB` or `tests.New` live in an external `_test` package (`models_test`, `jobs_test`, ...), because `tests` imports `database` and `bootstrap`.
- `tests.New` sets `s.Workflows` to a client, so workflows are enqueued but not run. `c.StartWorkflows()` runs a worker for the test; `tests.WaitWorkflow[R](t, id)` waits for a result. Call `tests.DB(t)` before `StartWorkflows`: a truncation registered after it runs before the worker stops.
- Never point tests at a real service or key; use stub servers.
- Inertia: `c.Inertia(method, path, body)` sends a visit as the Inertia client does (JSON body, version, XSRF header); `res.AssertInertia("Component")` checks the component and returns the page object (`props`, `flash`, ...). Tests run before `vp build`, so build the server with `tests.WithServices(services.WithInertiaVersion("v1"))` when the version matters. A test that posts a form and expects to come back to it sets a same-host `Referer`, or relies on the handler's `BackOr` fallback.
- Frontend unit tests are `*.test.ts` next to the code, run by `npm test` (`vp test`, imports from `vite-plus/test`).
- Deploying: `docs/deploy.md` lists what any host must provide, with a worked example (compose, Caddy and Cloudflare on one machine).
- Optional features: if `docs/ssr.md` or `docs/pwa.md` exists, this app was generated with it; read that file before changing the feature.
