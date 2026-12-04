# goknox — design and phase-1 plan

Design doc. Once approved, it is copied to `experiments/go-knox/docs/superpowers/specs/2026-12-04-goknox-design.md` and committed.

## Context

`experiments/laravel-go-example` is a starter for "Laravel for Go". It has a clear, Laravel-shaped layout:

- `routes/`, `handlers/<resource>/`, `models/`
- `database/{migrations,seeders,factories,schema}`
- `jobs/`, `events/`, `listeners/`, `commands/`, `services/`
- `resources/`, `bootstrap/app.go`, `tests/`

Every piece is registered by hand into one `laravel.Options{}`. The user likes that structure. They dislike two things:

1. **Too much magic.** `go.laravel.com` owns routing, the ORM, the schema builder, sessions, queues, workflows and Inertia.
2. **Not their libraries.** It uses its own schema builder and DB layer, and no Echo.

They want to keep the full feature set: queues, broadcasting, workflows, a big `.env`. They want to choose the frontend per project: **Inertia+React** or **Templ+HTMX+Alpine**.

Prior art is in `experiments/goforj-react` and `experiments/goforj-templ`. Despite its name, goforj-templ is a Vue single-page app, not Templ. Both are large (gorm, MySQL, ~25 internal packages), so they don't fit either.

**Outcome:** `goknox`, our own CLI. `goknox new` generates a project with the laravel-go-example layout, written as plain Go the user owns. The generated app imports Echo, pgx, Goose, River and the rest directly. There is no goknox runtime package between the app and those libraries.

## Goals / non-goals / anti-goals

**Goals**
- Generate a ready-to-run app. The user chooses the UI (`templ` | `inertia`), the proxy (`caddy` | `nginx`) and the deploy target (`hetzner` | `k8s` | `aws` | `cloudflare`).
- Keep the same folders and the same explicit-registration style as laravel-go-example: `All` slices, one `bootstrap` that wires everything.
- Keep the full feature set: jobs, schedule, events and listeners, broadcasting, durable workflows, sessions, flash, CSRF, auth, seeders, factories, tests.
- Use the stack the user named: Echo v5, pgx v5, Goose, Vite+ (`vp`), Tailwind v4, HTMX + Alpine, Postgres, Docker.

**Non-goals**
- A runtime framework library.
- Upgrading projects that were already generated. Generate once, then own the code.
- Supporting MySQL or SQLite.

**Anti-goals** (these would make it a failure even if it works)
- Generated code that hides wiring behind reflection or global registries, i.e. the same magic the user is leaving.
- Templates that don't compile.
- A k8s target that writes into `platform/infra`. Merging there deploys, so the CLI only prints or emits a snippet.

## Approaches considered

| Approach | Trade-off | Verdict |
|---|---|---|
| **A. Own CLI generating plain code** | Most work up front. Gives real per-project choice with no hidden layer. | **Chosen by user** |
| B. Two starter repos + shared `kit` library, cloned with gonew | Each starter is simple. `kit` slowly regrows into a framework, and proxy/deploy become "delete what you don't need". | Rejected |
| C. One repo with both UIs, switched by a setting | Least work. Every app carries dead code. | Rejected |

## Decisions

**The user decided:**
- Approach A.
- Name: `goknox`.
- Stack: Echo, pgx, Goose, Vite+, Tailwind, HTMX+Alpine, Postgres, Docker.
- Both UIs, all four deploy targets, both proxies.
- River for jobs and cron, plus DBOS Transact Go for durable workflows. River's own workflows are paid (River Pro).
- Phase order, below.

**My calls (correctable):**

**Inertia adapter:** `romsar/gonertia/v3`, mounted with `echo.WrapMiddleware` behind a small wrapper package in the app, so it can be swapped.
- It supports server-side rendering, shared props, flash and Vite helpers.
- It has had no commit since 2026-03.
- A spike in phase 3 must confirm it works with `@inertiajs/react` 3.11.
- Fallback: `mayahiro/go-inertia`, which has an Echo v5 adapter but no server-side rendering.

**Other libraries:**
- **Sessions:** `alexedwards/scs/v2` + `scs/pgxstore`, pinned to a pseudo-version.
- **Config:** `caarlos0/env` + `joho/godotenv`.
- **Proxy:** Caddy by default.

**Vite integration:** reuse `laravel-vite-plugin`, which the example already uses.
- It writes `public/hot` in dev and `public/build/manifest.json` on build.
- A ~60-line Go helper in the generated app (`internal/vite`) reads those two files and emits the tags.
- No third-party Go Vite library.

**App CLI:** no CLI library. A `Command` interface (`Name/Description/Run`) lives in `commands/`, and `main.go` dispatches on `os.Args[1]`. Command names follow Laravel:
- `serve`, `migrate`, `migrate:fresh`, `db:seed`, `queue:work`, `make:migration`, `route:list`, `inspire`.
- No separate `schedule:run`: River's periodic jobs run inside `queue:work`, on the elected leader.

**Dependency injection without cycles:**
- `services.Services` holds config, `*pgxpool.Pool`, the River client and the session manager.
- Handlers are constructors: `func Show(s *services.Services) echo.HandlerFunc`.
- `routes.Web(e *echo.Echo, s *services.Services)`.
- `bootstrap` imports routes, services and everything else. Nothing imports `bootstrap` except `main` and `tests`.

**Pin Echo ≥ v5.4.7.** It fixes GHSA-76qj-xf66-r429, a bypass via static prefixes.

## Verified facts the design depends on (2026-12-04)

**Echo v5.4.7**
- Handlers are `func(c *echo.Context) error`.
- `e.StaticFS(prefix, echo.MustSubFS(fs, "dir"))`, `echo.WrapHandler`, `echo.WrapMiddleware`.
- Start with `echo.StartConfig{Address, GracefulTimeout}.Start(ctx, e)`. There is no `e.Shutdown`.

**River v0.51.2** (`riverpgxv5`): periodic and cron jobs are free; workflows are Pro (paid).

**DBOS Transact Go v1.10.0:** MIT, pgx v5, Postgres. Workflows, steps, durable sleep, queues, cron. Needs Go ≥ 1.26.

**templ v0.3.1118:** has an official Echo example and no official Vite guidance. HTMX attribute values must go through `templ.JSONString`.

**Vite+ 1.9.0:** MIT. Install with `curl -fsSL https://vite.plus | bash`. `vp create/dev/build/check/add/migrate/test`.

**Cloudflare Containers (GA 2026-04-13)**
- A Go server runs as a container behind a Worker and Durable Object, deployed with `wrangler deploy`.
- `linux/amd64` only. Cold starts take 1–3 s. Needs Workers Paid. No autoscaling yet.
- Postgres must be external (Neon or Supabase) and is reached directly by pgx with `enableInternet: true`. Hyperdrive is not documented for containers.
- Go compiled to Wasm on Workers is experimental and not viable here.

**Dependency vetting:** the Sonatype checker is offline (expired token), so no dependency here has been vetted. Run it once the token is fixed.

## Repo and commits

The repo already exists: `https://github.com/FACorreiaa/go-knox.git`.

**Location**
- Local folder: `experiments/go-knox/`.
- CLI module: `github.com/FACorreiaa/go-knox`.
- Binary: `goknox` (`cmd/goknox`).

**First step of the implementation, as the user asked:**
```
cd /Volumes/PortableSSD/Work/production/apps/experiments
mkdir go-knox && cd go-knox
echo "# go-knox" >> README.md
git init
git add README.md
git commit -m "first commit"
git branch -M main
git remote add origin https://github.com/FACorreiaa/go-knox.git
git push -u origin main
```

**After the first commit**
- The approved design doc is committed as `docs/superpowers/specs/2026-12-04-goknox-design.md`.
- Phase work is committed in small conventional commits ending with the `Co-Authored-By: Claude Opus 5.5` trailer.
- Push to `main` after each verified milestone: pack + CLI, reference app builds, e2e green. Each push is a step the user can review.

## goknox repo layout

Lives at `experiments/go-knox/` (see Repo and commits above).

```
go-knox/
  cmd/goknox/main.go            # `goknox new <dir> --module --ui --proxy --deploy`
  internal/generate/            # unpack template, rewrite module path + app name, apply overlays
  templates/templ/              # REAL compiling reference app (module `app`)
  templates/inertia/            # phase 3
  overlays/proxy/{caddy,nginx}/ # files only: Caddyfile + compose.caddy.yaml, etc.
  overlays/deploy/{hetzner,k8s,aws,cloudflare}/  # files only, never Go code
  internal/assets/              # go:generate output: templ.tar.gz, overlays.tar.gz (embedded)
  Makefile                      # pack, e2e
  docs/superpowers/specs/2026-12-04-goknox-design.md
```

**How generating works.** Templates are real projects, not `text/template` files. Go template delimiters would collide with templ syntax and with layout tags like `{{vite ...}}`.

1. Each reference app keeps module path `app`, the same as laravel-go-example.
2. `goknox new` copies the reference app.
3. It replaces `module app` in `go.mod`, plus the `"app/` import prefix in every `.go` **and `.templ`** file. It matches import lines only. Generated `*_templ.go` files are not in the archive, so `templ generate` would otherwise bring back `app/` imports.
4. It sets `APP_NAME` in `.env.example` and `name` in `package.json`.
5. It copies the chosen overlay files on top.

**Embedding.** `go:embed` cannot reach into a nested module (the reference app has its own `go.mod`), and it drops dotfiles unless the pattern uses `all:`.
- `make pack` (`go generate`) writes `templates/*` and `overlays/` into `internal/assets/*.tar.gz`.
  - Excluded: `node_modules`, `public/build/*`, `*_templ.go`, `tmp`.
  - Kept: `public/build/.gitkeep`. Without it, a new app fails `go build` before `vp build`. `.gitignore` uses `/public/build/*` plus `!/public/build/.gitkeep`.
- Archives are **built the same way every run**: entries sorted, file times zeroed, fixed gzip header.
- Archives are **committed**, so `go install github.com/FACorreiaa/go-knox/cmd/goknox@latest` works.
- CI re-packs and fails on `git diff`.

**Flags phase 1 doesn't support** (`--ui inertia`, `--proxy nginx`, `--deploy k8s|aws|cloudflare`) exit with a clear error naming the phase that adds them.

**Generation output.** The CLI prints the next steps and doesn't run installs.

**Go version:** `go 1.26` in all go.mod files. DBOS needs ≥1.26 and Echo ≥1.25; 1.27.4 is installed locally. Tools go in go.mod `tool` directives (`templ`, `air`, `goose`), so `go tool templ generate` works in air, Docker and CI without global installs.

## Templ reference app (`templates/templ/`): mirrors laravel-go-example

```
main.go                       # dispatch commands; default `serve`
bootstrap/app.go              # load config → pgxpool → River client → scs → Echo; register All slices
config/config.go              # typed env struct (caarlos0/env), godotenv in local
services/services.go          # Services struct (Config, DB, Queue, Sessions); New(cfg)
routes/web.go routes/api.go   # explicit routes; /up health; /build static; 404 fallback
handlers/welcome/welcome.go   # 7-verb convention documented in AGENTS.md
models/user.go                # plain struct + pgx query funcs (pgx.CollectRows / RowToStructByName)
database/migrations/*.sql     # goose SQL (users, sessions); migrations.go: //go:embed *.sql
database/seeders/seeders.go   # var All = []Seeder{{Name, Run}}
database/factories/user.go    # small typed factory funcs (no faker lib in phase 1: my call)
jobs/jobs.go jobs/example.go  # River JobArgs + Worker; All registers workers
commands/{commands,inspire,schedule,serve,migrate,seed,work,make_migration,route_list}.go
views/layouts/app.templ  views/pages/{welcome,error}.templ  views/components/flash.templ
resources/js/app.ts           # import 'htmx.org'; import Alpine from 'alpinejs'; Alpine.start(); css
resources/css/app.css         # Tailwind v4 @import "tailwindcss"; @theme
internal/vite/vite.go         # hot-file / manifest → <script>/<link> tags; templ component
internal/web/                 # Render(c, templ.Component), flash helpers, error handler (HTML vs JSON), CSRF wiring
public/embed.go  public/build/.gitkeep  public/favicon.ico   # //go:embed all:build favicon.ico
tests/tests.go  tests/feature/{welcome,api}_test.go
package.json vite.config.ts .air.toml .env.example .gitignore AGENTS.md CLAUDE.md(@AGENTS.md)
Dockerfile compose.yaml
```

**Notes**

*Frontend and dev loop*
- **HTMX + CSRF:** Echo's CSRF middleware sets the token. The layout puts `hx-headers='{"X-CSRF-Token": ...}'` on `<body>` through `templ.JSONString`.
  - Echo v5's CSRF trusts `Sec-Fetch-Site`. When that header is present, the token is a placeholder and no cookie is set.
  - Test helpers send `Sec-Fetch-Site: same-origin`. One test also covers the cookie-token path.
- **Versions:** htmx pinned to 2.x.
- **Vite helper:** reads `public/hot` from disk in dev and the manifest from the embedded `public/build`.
- **Behind Caddy and Cloudflare:** client IP comes from `X-Forwarded-For` via Echo's trusted-proxy IP extractor (Caddy plus Cloudflare ranges). The session cookie is `Secure` when `APP_ENV != local`.
- **River clients:** `serve` and tests use an insert-only client. Only `queue:work` starts queues and periodic jobs.
- **`inspire`:** it is a command and also `jobs/inspire.go`, and both call one function. `commands/schedule.go` returns the River periodic-jobs list.
- **Assets:** served at `/build/*`, never at `/`, so they can't shadow routes.
- **`public/build/.gitkeep`:** keeps `go build` working before any `vp build` has run.
- **Dev:** `package.json` `dev` uses `concurrently` (same as the example) to run three processes:
  1. `air` with a `templ generate` pre-command (server).
  2. `air -build.args_bin queue:work` (worker).
  3. `vp dev`.
- **Generated templ files:** `*_templ.go` is gitignored and regenerated by air (pre-command), the Dockerfile and CI with `go tool templ generate`.

*Database*
- **Migrations:** `migrate` runs Goose and then `rivermigrate` (River's tables).
  - Goose uses a `goose.Provider` with an embedded FS and the **Postgres session locker**, so parallel runs (test packages, two replicas) don't collide.
  - `rivermigrate` runs under the same advisory lock.

*Tests*
- Real Postgres from `compose.yaml` via `TEST_DATABASE_URL`.
- No transaction-rollback isolation. Handlers, `scs/pgxstore` and River all use the pool, so a test transaction wouldn't cover them.
- `tests.New(t)` migrates once (locked) and registers `t.Cleanup` to `TRUNCATE users, sessions, river_job RESTART IDENTITY CASCADE`.
- DB-touching tests don't call `t.Parallel()`, and the Makefile runs `go test -p 1 ./...` for DB packages.
- It returns a client built on `httptest` with `Get/PostForm/GetJSON` and `AssertOK/AssertStatus/AssertSee/AssertJSON`.
- Jobs are checked with `rivertest.RequireInserted` against the pool.

*Packaging*
- **Dockerfile:** three stages:
  1. `node`: copies `package*.json`, `vite.config.ts`, `resources/` **and `views/`** (Tailwind scans `.templ` files for classes), then `npm ci && npx vp build`.
  2. `golang`: `go tool templ generate && CGO_ENABLED=0 go build`, using `public/build` copied from stage 1.
  3. `gcr.io/distroless/static`.
  - One image runs as `serve` or as `queue:work`.
- **compose.yaml:** `db` (postgres:18), `app`, `worker`. The proxy overlay adds `compose.caddy.yaml` with the `caddy` service.

## Phases

1. **Phase 1, today.** goknox CLI (`new` with flags only, no interactive prompts) plus the Templ reference app, covering everything in the tree above: web/API routes, handlers, pgx models, Goose, seeders, factories, River job + periodic `inspire`, sessions, flash, CSRF, Vite+/Tailwind/HTMX/Alpine, tests. Also the Dockerfile, compose, the Caddy overlay, and a Hetzner deploy README (Compose + Caddy + Cloudflare DNS proxied, SSL Full (strict)).

**TLS (user decided):** a Cloudflare Origin CA certificate. The README tells you to save it to `deploy/certs/origin.pem` + `origin-key.pem` (gitignored) on the server.
- They are mounted read-only into Caddy, with `tls /certs/origin.pem /certs/origin-key.pem` in the Caddyfile.
- Locally, the Caddyfile uses `localhost` with Caddy's internal CA, selected by `{$APP_DOMAIN}` and an env flag.
- **Hetzner scope:** README only (manual VPS setup, docker compose up). No Terraform or cloud-init.
2. **Phase 2.**
   - Auth: login and logout with bcrypt, `models.CurrentUser`, policies as `func(ctx, u) error`.
   - Events and listeners: a typed in-process dispatcher with optional queued listeners via River.
   - Broadcasting: an SSE hub at `/broadcast`, private-channel auth in `routes/channels.go`, fan-out across instances via Postgres LISTEN/NOTIFY, and the htmx-sse extension.
   - Workflows: a `workflows/` folder on DBOS Go.
   - Interactive prompts when flags are missing (charmbracelet/huh).
3. **Phase 3.** Inertia+React reference app (gonertia spike first; React 19, `@inertiajs/react` 3.x, Tailwind, shadcn like the example), sharing the same Go layout.
4. **Phase 4.** The remaining overlays:
   - **nginx.**
   - **k8s:** emits a manifest/values snippet plus instructions for `platform/infra`, and never writes there.
   - **AWS:** single EC2 running the compose overlay, plus RDS. *(Builder may choose ECS; document.)*
   - **Cloudflare Containers:** `wrangler.jsonc` + Worker `src/index.ts` with the Container class (`enableInternet: true`), external Postgres URL, and an amd64 build.

## Calls made after the builder check (for the user to review)

**Packing and generation**
- Archives are built the same way every run and committed. `go install …/cmd/goknox@latest` is supported.
- `.templ` imports are rewritten too.
- `.gitkeep` survives packing.

**Database and tests**
- Tests truncate tables after each test instead of rolling back a transaction.
- Migrations run under a Postgres lock.

**Build and runtime**
- The Docker node stage copies `views/` so Tailwind sees the classes.
- Tools go in go.mod `tool` directives, with go 1.26.
- Unsupported flags fail with a clear error naming the phase that adds them.

## Left to the builder (phase 1)

- Exact helper names in `internal/web` and `tests`.
- Whether to commit `*_templ.go`.
- The factory API shape.
- Wording and visuals of the welcome page.

The welcome page should stay simple: Tailwind plus one HTMX swap and one Alpine toggle, to prove the wiring works.

## Verification (phase 1)

**`make e2e` in goknox**
1. `go generate ./...` (pack), then build the CLI.
2. `goknox new $TMP/shop --module example.com/shop --ui templ --proxy caddy --deploy hetzner`.
3. In `$TMP/shop`, in order:
   - `docker compose up -d db`
   - `templ generate`
   - `vp install && vp build`
   - `go vet ./...`
   - `go build ./...`
   - `go run . migrate`
   - `go run . db:seed`
   - `go test ./...` (with `TEST_DATABASE_URL`)
   - `docker build .`

**Unit tests in goknox:** the module rewrite (every `"app/` import rewritten, `go.mod` module line) and the overlay merge.

**Manual check:** `npm run dev`. `/` renders with Tailwind styles, the HTMX button swaps a fragment, the Alpine toggle works, and `/up` returns 200. `queue:work` logs the `inspire` periodic job. `docker compose -f compose.yaml -f compose.caddy.yaml up` serves through Caddy on `localhost`.

**Reference app CI:** `go test ./...` and `vp build` in `templates/templ/` itself, so the template always compiles.
