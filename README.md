# go-knox

`goknox` generates Laravel-shaped Go web apps that you own outright. `goknox new` writes a complete project: routes, handlers, models, migrations, seeders, factories, queued and scheduled jobs, sessions, flash, CSRF, tests, a Dockerfile, compose and a deploy guide. The project is plain Go that imports Echo v5, pgx v5, Goose, River and templ directly. There is no goknox runtime and no goknox import in the generated code, and nothing is wired by reflection or global registries. Every route, job, command, seeder and migration is listed by hand. You generate once and then own the code; goknox does not upgrade existing projects.

Design and phase plan: [docs/superpowers/specs/2026-12-04-goknox-design.md](docs/superpowers/specs/2026-12-04-goknox-design.md).

## Install

```sh
go install github.com/FACorreiaa/go-knox/cmd/goknox@latest
```

Needs Go 1.26 or later; generated apps need Go 1.26.10 or later. The templates are embedded in the binary, so no checkout is needed.

## Usage

```sh
goknox new <dir> [--module m] [--name n] [--ui templ] [--proxy caddy] [--deploy hetzner] [-y]
```

| Flag | Default | Phase-1 values |
| --- | --- | --- |
| `--module` | the directory name | any valid Go import path, e.g. `example.com/shop` |
| `--name` | the directory name | free text; sets `APP_NAME` in `.env.example` (quoted as needed), the generated `README.md` title, and the `package.json` / `package-lock.json` name as an npm-safe slug (`My Shop` becomes `my-shop`). Control characters are rejected, as is any name ending in `\` and a name that contains `'` and ends with `"` (`.env` cannot hold them). |
| `--ui` | `templ` | `templ` |
| `--proxy` | `caddy` | `caddy` |
| `--deploy` | `hetzner` | `hetzner` |

Flags may come before or after `<dir>`. The target must not exist or must be an empty directory. Otherwise goknox exits with `target "<dir>" exists and is not empty` and writes nothing. An invalid `--module` is rejected before anything is written.

```sh
goknox new shop --module example.com/shop
```

### Phase-1 limits

Values planned for later phases exit non-zero with these messages:

| Flag value | Message |
| --- | --- |
| `--ui inertia` | `ui "inertia" arrives in phase 3` |
| `--proxy nginx` | `proxy "nginx" arrives in phase 4` |
| `--deploy k8s` | `deploy "k8s" arrives in phase 4` |
| `--deploy aws` | `deploy "aws" arrives in phase 4` |
| `--deploy cloudflare` | `deploy "cloudflare" arrives in phase 4` |

On a terminal, `goknox new` asks for any option you did not give: the directory first, then the module and name (pre-filled from the directory), then the UI, proxy and deploy target. It then shows a summary and asks for confirmation. Declining exits with `goknox: aborted`, and so does Ctrl-C in the full-screen form; either way nothing is written. The pickers list the later-phase values with their phase and reject them with the messages above. `-y`/`--yes`, or running without a terminal (stdin, stdout or stderr redirected, CI), skips the prompts, and missing options take their defaults. Set `ACCESSIBLE=1` for plain-text prompts instead of the full-screen form, e.g. for screen readers.

## What you get

```text
shop/
├── main.go                 # dispatches commands: serve, migrate, queue:work, db:seed, ...
├── bootstrap/app.go        # the one place everything is wired
├── config/                 # env-driven config (.env + environment)
├── routes/{web,api}.go     # every route, by hand
├── handlers/welcome/       # one package per resource
├── models/                 # pgx models
├── database/
│   ├── migrations/         # Goose SQL migrations (users, sessions); migrate also applies River's schema
│   ├── seeders/  factories/
├── events/  routes/channels.go  # events, listeners and broadcast channels
├── jobs/                   # River jobs and the periodic schedule (inspire)
├── commands/               # serve, migrate, migrate:fresh, make:migration, db:seed,
│                           # queue:work, route:list, inspire, list
├── views/ resources/       # templ views; Tailwind v4, htmx 2, Alpine (Vite+)
├── public/                 # favicon; Vite builds to public/build (served at /build/*)
├── tests/                  # test helpers + feature tests (real Postgres)
├── Dockerfile  compose.yaml  .env.example
├── Caddyfile  compose.caddy.yaml  caddy/     # --proxy caddy
├── deploy/README.md  deploy/certs/           # --deploy hetzner
└── AGENTS.md  README.md
```

The dashboard has a live notifications demo: a button dispatches a broadcast event and the notification appears in every open tab over SSE (htmx-ext-sse), with replay after a reconnect.

Postgres 18 runs in compose on `127.0.0.1:${DB_PORT:-54329}`, database `app`.

## Quick start (generated app)

```sh
goknox new shop --module example.com/shop
cd shop
cp .env.example .env
docker compose up -d db       # Postgres on localhost:54329
npm install
go tool templ generate
go run . migrate
npm run dev                   # server, queue worker and Vite, with reload
```

Tests use a real database: `go test -p 1 ./...` against `TEST_DATABASE_URL` (default `postgres://postgres:postgres@localhost:54329/app_test?sslmode=disable`, created if missing). Run the whole stack in Docker with `docker compose up -d --build`. The generated `README.md`, `AGENTS.md` and `deploy/README.md` cover the rest.

## Roadmap

1. **Phase 1 (this release):** `goknox new` with flags, the templ reference app, Dockerfile, compose, the Caddy overlay and the Hetzner deploy guide.
2. **Phase 2:** auth, events and listeners, broadcasting (SSE; both done), durable workflows on DBOS, and interactive prompts when flags are missing.
3. **Phase 3:** the Inertia + React UI (`--ui inertia`).
4. **Phase 4:** the remaining overlays: `--proxy nginx`, `--deploy k8s`, `--deploy aws` and `--deploy cloudflare`.

## Developing goknox

The reference app lives in `templates/templ/` (module `app`) and the overlays in `overlays/{proxy,deploy}/<name>/`. Both are packed into `internal/assets/*.tar.gz`, which are committed and embedded. Only git-tracked files are packed (with a backstop that also drops `.env`, `.env.*` other than `.env.example`, `*.pem`, `*.key`, `.DS_Store` and build output), and `make pack` refuses to run while either tree holds untracked files that git does not ignore, so `git add` new template files first. After changing either, run `make pack` and commit the archives.

| Target | What it does |
| --- | --- |
| `make pack` | Regenerates the archives. The output is reproducible for a given Go version. |
| `make pack-check` | Fails if the archives' contents (paths, modes, file hashes) differ from the sources. It compares contents rather than bytes, because gzip output depends on the Go version. CI runs this. |
| `make test` | `go test ./...` for the CLI. |
| `make ref-test` | Runs `templ generate` and `go test -p 1 ./...` in `templates/templ`. See the database rules below. |
| `make ref-down` | Stops the `goknox-ref` compose database, if `ref-test` started it. |
| `make e2e` | Runs `make pack-check`, then builds goknox, runs `goknox new` into a temp dir, then templ generate, `npm install`, `vp build`, vet, build, migrate, `db:seed`, tests and `docker build`. Its Postgres runs as compose project `goknox-e2e` on port 54339 and is removed afterwards. |

`make ref-test` picks its database in this order:

1. `TEST_DATABASE_URL`, if it is set. No container is started.
2. A Postgres already listening on `localhost:54329`, such as a dev container.
3. Otherwise it starts the template's compose `db` as project `goknox-ref` on port 54329 and waits for its healthcheck. This is what CI does.

Use `REF_DB_PORT=<port>` to move steps 2 and 3 to another port.
