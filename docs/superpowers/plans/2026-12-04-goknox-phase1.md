# goknox Phase 1 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `goknox new` generates a runnable Templ+HTMX+Alpine Go app with the laravel-go-example layout, plus Docker Compose and a Caddy/Hetzner deploy overlay.

**Architecture:** `templates/templ/` is a real, compiling reference app (module `app`). `make pack` writes it, together with `overlays/`, into reproducible tar.gz archives under `internal/assets/`. The archives are embedded into the `goknox` binary, which unpacks them, rewrites the module path and app name, and lays the chosen overlay files on top. The generated app uses Echo, pgx, Goose, River, scs and templ directly, with no goknox runtime package.

**Tech Stack:**
- Go 1.26 (1.27.4 installed locally)
- Echo v5 ≥5.4.7
- pgx v5 / pgxpool
- Goose v3, used as a Provider with the Postgres session locker
- River with `riverpgxv5` and `rivermigrate`
- scs v2 + pgxstore
- templ
- caarlos0/env v11 + godotenv
- Vite+ (`vite-plus`), with `laravel-vite-plugin` and `@tailwindcss/vite` (Tailwind v4)
- htmx.org 2.x, alpinejs 3.x
- Postgres 18, Docker Compose, Caddy 2

**Spec:** `docs/superpowers/specs/2026-12-04-goknox-design.md`

## Global Constraints

**Modules and Go versions**
- CLI module is `github.com/FACorreiaa/go-knox`, binary `goknox` in `cmd/goknox`.
- Reference app module is exactly `app`.
- Every `go.mod` declares `go 1.26`.
- The reference app go.mod has `ignore ./node_modules` and `tool` directives for `github.com/a-h/templ/cmd/templ` and `github.com/air-verse/air`.
- Pin Echo at `github.com/labstack/echo/v5 v5.4.7` or later (GHSA-76qj-xf66-r429).
- htmx is pinned to `^2`.

**What the generated app must not contain**
- No goknox import of any kind.
- No reflection-based or global-registry wiring. Every job, command, route, seeder and migration is listed by hand.

**Assets and generated files**
- Assets are served only under `/build/*`, never at `/`.
- `*_templ.go` is gitignored and never packed. It is produced by `go tool templ generate`.
- Archives are reproducible: entries sorted by path, every mtime equal to `time.Unix(0,0)`, uid and gid 0, mode 0644 for files and 0755 for directories, gzip header with zero ModTime and no Name.

**Phase-1 flag errors.** These flag values exit non-zero with exactly these messages:
- `--ui inertia` → `ui "inertia" arrives in phase 3`
- `--proxy nginx` → `proxy "nginx" arrives in phase 4`
- `--deploy k8s|aws|cloudflare` → `deploy "<v>" arrives in phase 4`

**Tests and the database**
- The test DB is `TEST_DATABASE_URL`, defaulting to `postgres://postgres:postgres@localhost:54329/app_test?sslmode=disable`.
- Compose publishes Postgres on host port `54329`.
- DB tests never call `t.Parallel()`. Run them with `go test -p 1 ./...`.
- **Database name and port:**
  - The dev DB is named `app` (`POSTGRES_DB=app`).
  - The host port is always `${DB_PORT:-54329}`.
  - e2e uses `DB_PORT=54339` and its own compose project.
  - Inside compose, services get an explicit `environment: DATABASE_URL: postgres://postgres:postgres@db:5432/app?sslmode=disable`, which overrides the localhost value in `.env`.
- **Test packages:** any test that uses `tests.DB` or `tests.New` lives in an external `_test` package (`package database_test`, `models_test`, `jobs_test`, `commands_test`), because `tests` imports `database` and `bootstrap`.
- **API call shapes:** the shapes written here for River, rivertest, Goose's `lock` package, `pgx/v5/stdlib`, scs/pgxstore and Echo route listing state intent. Check each against the module cache after `go get`. The test assertions are binding; the call shapes are not.
- **Go version:** after `go mod tidy`, check the `go` line in go.mod. If a dependency raises it above 1.26, raise the Dockerfile and CI Go versions to match.
- **Lockfile:** `package-lock.json` is committed, because the Dockerfile runs `npm ci`.

**Process**
- Commits are conventional and end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- Push to `origin main` after Tasks 3, 9 and 11, and only if pushing is permitted. If the push is denied, report it and continue.
- Run the Sonatype dependency check when it is back up. Today it is offline, so note this in the final report.

## Review Focus

1. **`goknox new` into an existing non-empty directory.** Expect a refusal with `target "<dir>" exists and is not empty` and no files written. Test in Task 3.
2. **`--module` with an invalid path** (`"My App"`, `""`, `"foo bar/baz"`). Expect an error before anything is written. Validate with `golang.org/x/mod/module.CheckImportPath`. Plain `CheckPath` rejects dotless paths such as `shop`. Test in Task 1.
3. **`"app/` text outside import declarations.** A string literal like `"app/readme"` or a comment must stay as it is. Only import specs and the `go.mod` module line change. Test in Task 3.
4. **`serve` with no built assets** (no `public/build/manifest.json`, no `public/hot`). The page still renders with HTTP 200, the asset tags are left out, and one warning is logged. It must not panic. Test in Task 5.
5. **Postgres unreachable at startup.** `serve`, `migrate` and `queue:work` exit non-zero within 10s with an error that contains `connect to database`. They must not hang. Test in Task 4.

---

## File Structure (goknox repo)

```
cmd/goknox/main.go                 # flag parsing → generate.Run
internal/generate/options.go       # Options, Validate
internal/generate/generate.go      # Run: unpack, rewrite, overlay
internal/generate/rewrite.go       # RewriteGoMod, RewriteImports (go/parser-free, line-based on import specs)
internal/pack/pack.go              # Pack(srcDir, w, excludes) deterministic tar.gz
internal/pack/cmd/main.go          # go:generate entrypoint
internal/assets/assets.go          # //go:embed templ.tar.gz overlays.tar.gz ; //go:generate
templates/templ/...                # reference app (own go.mod, module app)
overlays/proxy/caddy/{Caddyfile,compose.caddy.yaml}
overlays/deploy/hetzner/deploy/README.md
Makefile  .github/workflows/ci.yml  README.md
```

---

### Task 1: CLI flags and option validation

**Files:**
- Create: `go.mod` (`module github.com/FACorreiaa/go-knox`, `go 1.26`), `cmd/goknox/main.go`, `internal/generate/options.go`
- Test: `internal/generate/options_test.go`

**Interfaces:**
- Produces:
  ```go
  type Options struct { Dir, Module, AppName, UI, Proxy, Deploy string }
  func (o *Options) Validate() error   // fills defaults: Module=filepath.Base(Dir), AppName=filepath.Base(Dir), UI="templ", Proxy="caddy", Deploy="hetzner"
  ```
- CLI: `goknox new <dir> [--module m] [--name n] [--ui templ] [--proxy caddy] [--deploy hetzner]`, built on stdlib `flag`. `goknox` with no args or `-h` prints usage and exits 2.

- [ ] **Step 1: Write the failing test.** `TestValidate` is table-driven:
  - Defaults: `{Dir:"shop"}` → Module `shop`, UI `templ`, Proxy `caddy`, Deploy `hetzner`.
  - `UI:"inertia"` → error `ui "inertia" arrives in phase 3`.
  - `Proxy:"nginx"` → error `proxy "nginx" arrives in phase 4`.
  - `Deploy:"k8s"`, `"aws"`, `"cloudflare"` → error `deploy "<v>" arrives in phase 4`.
  - `UI:"vue"` → error containing `unknown ui`.
  - `{Dir:"/tmp/goknox-smoke"}` → valid, with Module `goknox-smoke`.
  - Module `"My App"` and `"foo bar/baz"` → error containing `invalid module path`.
  - `Dir:""` → error `target directory required`.
- [ ] **Step 2:** Run `go test ./internal/generate/ -run TestValidate`. Expect FAIL (undefined: Options).
- [ ] **Step 3: Implement `Validate`.** Use `module.CheckImportPath` from `golang.org/x/mod/module` (it accepts `shop`). Write `main.go`, which calls `generate.Run(opts)` (stubbed to return `nil` until Task 3).
- [ ] **Step 4:** Run `go test ./internal/generate/`. Expect PASS. Also `go run ./cmd/goknox new x --ui inertia` must exit 1 with the phase-3 message.
- [ ] **Step 5:** Commit `feat(cli): goknox new flags and validation`.

### Task 2: Deterministic packer and embedded assets

**Files:**
- Create: `internal/pack/pack.go`, `internal/pack/cmd/main.go`, `internal/assets/assets.go`
- Test: `internal/pack/pack_test.go`

**Interfaces:**
- Produces:
  ```go
  // pack
  func Pack(srcDir string, w io.Writer, exclude func(rel string, isDir bool) bool) error
  func DefaultExclude(rel string, isDir bool) bool
  //   true for: node_modules/, tmp/, .git/, storage/framework/air*, *_templ.go, .env,
  //   public/build/* except public/build/.gitkeep, public/hot

  // assets
  //go:generate go run ../pack/cmd -src ../../templates/templ -out templ.tar.gz
  //go:generate go run ../pack/cmd -src ../../overlays -out overlays.tar.gz
  var Templ, Overlays []byte   // //go:embed
  ```

- [ ] **Step 1: Write failing tests.** Each builds a temp tree with `go.mod`, `.gitignore`, `main.go`, `x_templ.go`, `node_modules/a.js`, `public/build/.gitkeep`, `public/build/app.js` and `.env`.
  - `TestPackDeterministic`: packing twice gives `bytes.Equal` output, even after `os.Chtimes` changes every mtime between the runs.
  - `TestPackExcludes`: listing the entries gives exactly `[.gitignore go.mod main.go public/ public/build/ public/build/.gitkeep]` (directories included, sorted).
  - `TestPackHeaders`: every header has `ModTime.Unix()==0`, `Uid==0`, file mode `0644`; the gzip header has `ModTime.IsZero()` and `Name==""`.
- [ ] **Step 2:** Run `go test ./internal/pack/`. Expect FAIL.
- [ ] **Step 3: Implement `Pack`.** Walk with `filepath.WalkDir`, collect paths, `sort.Strings`, write with `tar.Writer`/`gzip.Writer` and the fixed header fields from Global Constraints. Use forward-slash paths.
- [ ] **Step 4:** Run `go test ./internal/pack/`. Expect PASS.
- [ ] **Step 5:** Create placeholder dirs `templates/templ/README.md` and `overlays/.keep`, run `go generate ./internal/assets/`, then `go build ./...`. Expect a successful build. Commit `feat(pack): reproducible template archives`.

### Task 3: Generator: unpack, rewrite, overlay

**Files:**
- Create: `internal/generate/generate.go`, `internal/generate/rewrite.go`
- Test: `internal/generate/rewrite_test.go`, `internal/generate/generate_test.go`

**Interfaces:**
- Consumes: `Options` (Task 1), `assets.Templ`, `assets.Overlays` (Task 2).
- Produces:
  ```go
  func RewriteGoMod(src []byte, module string) []byte       // replaces only the `module app` line
  func RewriteImports(src []byte, module string) []byte     // .go and .templ: only import specs `"app"`/`"app/...`
  func Run(o Options) error
  func runFrom(o Options, templ, overlays []byte) error     // testable core
  ```

**What `Run` does, in order:**
1. Validate the options.
2. Refuse a non-empty target with `target "<dir>" exists and is not empty`.
3. Extract the archive to a temp dir next to the target.
4. Apply the rewrites:
   - `go.mod`: `RewriteGoMod`.
   - `*.go` and `*.templ`: `RewriteImports`.
   - `.env.example`: `APP_NAME=<AppName>`.
   - `package.json`: `"name": "<AppName>"`.
5. Copy in `overlays/proxy/<Proxy>/**` and `overlays/deploy/<Deploy>/**` at the project root, keeping their relative paths.
6. Rename the temp dir to the target, so nothing is written to the target on failure.
7. Print the next steps:
   ```
   cd <dir>
   cp .env.example .env
   docker compose up -d db
   npm install
   go tool templ generate
   go run . migrate
   npm run dev
   ```

**How `RewriteImports` works:** line-based. Rewrite a quoted path only:
- on a line that starts with `import "`, or
- inside an `import (` … `)` block, on a line whose trimmed form is `"app/…"` or `alias "app/…"`.

Lines in `.templ` files use the same Go import syntax.

- [ ] **Step 1: Write failing tests.**
  - `TestRewriteImports`, with module `example.com/shop`:
    - an import block containing `"app/routes"` and `h "app/handlers/welcome"` → both rewritten;
    - a single `import "app/models"` → rewritten;
    - `var s = "app/readme"` → unchanged;
    - `// see "app/x"` → unchanged;
    - `"application/json"` → unchanged.
  - `TestRewriteGoMod`: `module app\n\ngo 1.26\n` → `module example.com/shop\n\ngo 1.26\n`. A `require` line containing `app` is unchanged.
  - `TestRunRefusesNonEmpty`: the target holds one file; `runFrom` returns the exact error, and the target still holds only that file.
  - `TestRunGenerates`: uses fixture archives built with `pack.Pack` from a mini tree (`go.mod`, `main.go` importing `app/x`, `.env.example` with `APP_NAME=App`, `package.json`, overlay `proxy/caddy/Caddyfile`).
    - Asserts the rewritten module and import.
    - Asserts `APP_NAME=shop`.
    - Asserts the Caddyfile exists at the root.
- [ ] **Step 2:** Run `go test ./internal/generate/`. Expect FAIL.
- [ ] **Step 3:** Implement as specified above.
- [ ] **Step 4:** Run `go test ./...`. Expect PASS.
- [ ] **Step 5:** Commit `feat(generate): unpack, rewrite module, apply overlays`, then push.

### Task 4: Reference app core: config, command dispatch, database connection

All of Tasks 4–10 work in `templates/templ/` (module `app`). Run commands from that directory.

**Files:**
- Create:
  - Project files: `go.mod`, `main.go`, `.gitignore`, `.env.example`
  - `config/config.go`
  - `commands/commands.go`, `commands/inspire.go`
  - `internal/quotes/quotes.go`
  - `database/db.go`
- Test: `commands/commands_test.go`, `database/db_test.go`

**Interfaces:**
- Produces:
  ```go
  // config
  type Config struct {
    AppName  string `env:"APP_NAME" envDefault:"App"`
    AppEnv   string `env:"APP_ENV" envDefault:"local"`
    AppURL   string `env:"APP_URL" envDefault:"http://localhost:8080"`
    Addr     string `env:"APP_ADDR" envDefault:":8080"`
    DatabaseURL string `env:"DATABASE_URL" envDefault:"postgres://postgres:postgres@localhost:54329/app?sslmode=disable"`
    SessionLifetime time.Duration `env:"SESSION_LIFETIME" envDefault:"120m"`
    TrustedProxies []string `env:"TRUSTED_PROXIES" envSeparator:","`
    ViteDevURL string `env:"VITE_DEV_URL"`
  }
  func Load() (Config, error)          // godotenv.Load(".env") ignored if missing, then env.Parse
  func (c Config) IsLocal() bool

  // commands
  type Command interface { Name() string; Description() string; Run(ctx context.Context, args []string) error }
  func Dispatch(ctx context.Context, all []Command, args []string, out io.Writer) error
  //   no args → "serve"; "list" prints names+descriptions sorted; unknown → error `unknown command "x"`

  // database
  func Connect(ctx context.Context, url string) (*pgxpool.Pool, error)
  //   pgxpool.New + Ping with a 5s timeout; errors wrapped as "connect to database: %w"
  ```
- `.env.example` lists every Config key plus a commented block for the phase-2 keys (auth, broadcast, workflows), keeping the "big .env" style of laravel-go-example.
- Command shape: `inspire` prints one quote from a fixed slice. The logic lives in `func Quote(n int) string` in `internal/quotes/quotes.go`, so Task 8's job can reuse it without an import cycle.

- [ ] **Step 1: Write failing tests.**
  - `TestDispatchDefaultsToServe` uses a fake `serve` that records the call.
  - `TestDispatchUnknown` expects `unknown command "nope"`.
  - `TestDispatchList` expects the output to contain `inspire`.
  - `TestConnectUnreachable` connects to `postgres://x:y@127.0.0.1:1/db?connect_timeout=2` and expects an error containing `connect to database` in under 10s.
- [ ] **Step 2:** Run `go test ./commands/ ./database/`. Expect FAIL.
- [ ] **Step 3: Implement.** `main.go` does three things:
  1. Builds `signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)`.
  2. Calls `bootstrap.Commands(cfg)` (Task 7). Until Task 7 exists, call a local `[]commands.Command{&commands.Inspire{}}`.
  3. Calls `Dispatch`, and on error prints it to stderr and exits 1.
- [ ] **Step 4:** Run `go test ./commands/ ./database/` and `go run . inspire`. Expect PASS and one printed quote.
- [ ] **Step 5:** Commit `feat(templ): config, command dispatch, db connect`.

### Task 5: Vite asset helper

**Files:**
- Create: `internal/vite/vite.go`, `internal/vite/tags.templ`
- Test: `internal/vite/vite_test.go`

**Interfaces:**
- Produces:
  ```go
  type Vite struct{ /* hotFile path, manifest fs.FS, logger */ }
  func New(hotFile string, build fs.FS, log *slog.Logger) *Vite
  func (v *Vite) Tags(entries ...string) template.HTML
  //   if hotFile exists: <script type="module" src="{hot}/@vite/client"></script> + one <script type="module" src="{hot}/{entry}"> per entry
  //   else read manifest.json (laravel-vite-plugin format: map[entry]{file, css[]}) and emit <link rel="stylesheet" href="/build/{css}"> + <script type="module" src="/build/{file}">
  //   neither present: return "" and log one warning "vite: no manifest and no hot file" (once, sync.Once)
  templ Assets(v *Vite, entries ...string)   // @templ.Raw(v.Tags(entries...))
  ```

- [ ] **Step 1: Write failing tests.**
  - `TestTagsHot`: hot file contains `http://localhost:5173`; `Tags("resources/js/app.ts")` contains `http://localhost:5173/@vite/client` and `http://localhost:5173/resources/js/app.ts`.
  - `TestTagsManifest`: `fstest.MapFS` manifest `{"resources/js/app.ts":{"file":"assets/app-abc.js","css":["assets/app-def.css"]}}`; output contains `/build/assets/app-abc.js` and `/build/assets/app-def.css`.
  - `TestTagsMissing`: no manifest and no hot file; returns `""`, the log buffer holds the warning exactly once after two calls, and nothing panics.
- [ ] **Step 2:** Run `go test ./internal/vite/`. Expect FAIL.
- [ ] **Step 3:** Implement. Read the manifest once, lazily. Check the hot file on every call, because dev can start after `serve`.
- [ ] **Step 4:** Run `go tool templ generate && go test ./internal/vite/`. Expect PASS.
- [ ] **Step 5:** Commit `feat(templ): vite manifest/hot helper`.

### Task 6: Database layer: migrations, models, factories, seeders, test harness

**Files:**
- Create:
  - `database/migrations/migrations.go` and the SQL files `20261204000000_create_users_table.sql`, `20261204000001_create_sessions_table.sql`
  - `database/migrate.go`
  - `models/user.go`
  - `database/factories/user.go`
  - `database/seeders/seeders.go`
  - `commands/migrate.go` (`migrate`, `migrate:fresh`), `commands/make_migration.go`, `commands/seed.go` (`db:seed`)
  - `tests/tests.go`
- Test: `database/migrate_test.go`, `models/user_test.go`, `commands/make_migration_test.go`

**Interfaces:**
- Produces:
  ```go
  // migrations
  //go:embed *.sql
  var FS embed.FS

  // database
  func Migrate(ctx context.Context, pool *pgxpool.Pool) error
  //   holds ONE session advisory lock (pg_advisory_lock(hashtext('goknox-migrate')) on a dedicated pool conn) around both steps below; released in defer
  //   goose.NewProvider(goose.DialectPostgres, stdlib.OpenDBFromPool(pool), migrations.FS,
  //     goose.WithSessionLocker(lock.NewPostgresSessionLocker())) → Up;
  //   then rivermigrate.New(riverpgxv5.New(pool), nil).Migrate(ctx, rivermigrate.DirectionUp, nil)
  func Fresh(ctx context.Context, pool *pgxpool.Pool) error   // DROP SCHEMA public CASCADE; CREATE SCHEMA public; Migrate

  // models
  type User struct { ID int64 `db:"id" json:"id"`; Name string `db:"name" json:"name"`; Email string `db:"email" json:"email"`
    EmailVerifiedAt *time.Time `db:"email_verified_at" json:"email_verified_at"`; Password string `db:"password" json:"-"`
    CreatedAt time.Time `db:"created_at" json:"created_at"`; UpdatedAt time.Time `db:"updated_at" json:"updated_at"` }
  type DB interface { Query(...); QueryRow(...); Exec(...) }   // satisfied by *pgxpool.Pool and pgx.Tx
  func CreateUser(ctx context.Context, db DB, u *User) error   // INSERT … RETURNING id, created_at, updated_at
  func FindUser(ctx context.Context, db DB, id int64) (*User, error)   // pgx.CollectExactlyOneRow + RowToAddrOfStructByName; ErrNoRows → ErrNotFound
  func FindUserByEmail(ctx context.Context, db DB, email string) (*User, error)
  var ErrNotFound = errors.New("not found")

  // factories
  func User(n int, overrides ...func(*models.User)) models.User   // Name "Test User n", Email "user{n}@example.com", Password bcrypt("password", cost 4)
  func CreateUser(ctx context.Context, db models.DB, overrides ...func(*models.User)) (*models.User, error)   // atomic counter for n

  // seeders
  type Seeder struct { Name string; Run func(ctx context.Context, db *pgxpool.Pool) error }
  var All = []Seeder{{Name: "database", Run: database}}   // creates "Test User" test@example.com

  // tests
  func DB(t *testing.T) *pgxpool.Pool
  //   connects to TEST_DATABASE_URL (creating database app_test via the postgres db if missing),
  //   runs database.Migrate once per process (sync.Once), and in t.Cleanup runs
  //   TRUNCATE users, sessions, river_job RESTART IDENTITY CASCADE
  ```
- Migration SQL:
  - `users`: `id bigserial pk`, `name text not null`, `email text not null unique`, `email_verified_at timestamptz`, `password text not null`, `remember_token text`, `created_at`/`updated_at timestamptz not null default now()`.
  - `sessions`: the exact pgxstore schema, `token TEXT PRIMARY KEY, data BYTEA NOT NULL, expiry TIMESTAMPTZ NOT NULL` plus an index on `expiry`.
- `make:migration <name>` writes `database/migrations/<UTC yyyymmddhhmmss>_<snake_name>.sql` with `-- +goose Up` / `-- +goose Down` stubs. It refuses names that don't match `^[a-z][a-z0-9_]*$`.
- `db:seed [name]` runs every seeder, or only the named one.

- [ ] **Step 0:** Start a DB with `docker run -d --name goknox-pg -e POSTGRES_PASSWORD=postgres -e POSTGRES_DB=app -p 54329:5432 postgres:18`, or use compose once Task 9 exists.
- [ ] **Step 1: Write failing tests.**
  - `TestMigrateIdempotent`: run `Migrate` twice; no error; `users`, `sessions` and `river_job` exist (`to_regclass`).
  - `TestMigrateConcurrent`: two goroutines call `Migrate`; both return nil.
  - `TestCreateAndFindUser`: create via the factory; `FindUser` returns the same Email; `FindUser(ctx, db, 999999)` returns `ErrNotFound`; no hard-coded IDs.
  - `TestMakeMigrationName`: rejects `Bad Name`; for a valid name, writes a file under a temp dir whose name matches `^\d{14}_add_posts\.sql$`.
- [ ] **Step 2:** Run `go test -p 1 ./database/... ./models/ ./commands/`. Expect FAIL.
- [ ] **Step 3:** Implement as specified above.
- [ ] **Step 4:** Run the same command. Expect PASS. Then `go run . migrate && go run . db:seed` succeeds against the dev DB `app`.
- [ ] **Step 5:** Commit `feat(templ): goose+river migrations, user model, factories, seeders`.

### Task 7: HTTP: services, bootstrap, routes, sessions, CSRF, views, welcome

**Files:**
- Create:
  - `services/services.go`, `bootstrap/app.go`
  - `routes/web.go`, `routes/api.go`
  - `internal/web/render.go`, `internal/web/flash.go`, `internal/web/errors.go`
  - `views/layouts/app.templ`, `views/pages/welcome.templ`, `views/pages/error.templ`, `views/components/flash.templ`
  - `handlers/welcome/welcome.go`
  - `public/embed.go`, `public/build/.gitkeep`, `public/favicon.ico` (copy from laravel-go-example)
  - `commands/serve.go`, `commands/route_list.go`
  - `tests/client.go`
- Test: `tests/feature/welcome_test.go`, `tests/feature/api_test.go`, `tests/feature/errors_test.go`

**Interfaces:**
- Consumes: `config.Config`, `database.Connect`, `vite.New` and `vite.Assets`, `tests.DB`.
- Produces:
  ```go
  // services
  type Services struct { Config config.Config; DB *pgxpool.Pool; Queue *river.Client[pgx.Tx]; Sessions *scs.SessionManager; Vite *vite.Vite; Log *slog.Logger }
  func New(cfg config.Config, db *pgxpool.Pool, queue *river.Client[pgx.Tx], log *slog.Logger) *Services   // builds scs with pgxstore, Lifetime=cfg.SessionLifetime, Cookie.Secure=!cfg.IsLocal(), SameSite Lax; Vite from "public/hot" + public.Build

  // bootstrap
  func NewServer(s *services.Services) *echo.Echo   // middleware order: Recover, RequestLogger(slog), IPExtractor(trusted), scs LoadAndSave (WrapMiddleware), CSRF, then routes.Web + routes.API; HTTPErrorHandler=web.ErrorHandler
  func Commands(cfg config.Config) []commands.Command   // the one list of all commands (Task 8 adds queue:work)

  // commands/route_list.go: name "route:list"
  type RouteList struct{ Routes func() []echo.RouteInfo }   // bootstrap passes a closure building NewServer and returning e.Router().Routes() (verify the v5 accessor in the cache); prints METHOD PATH sorted

  // routes
  func Web(e *echo.Echo, s *services.Services)   // GET / → welcome.Show; POST /welcome/ping → welcome.Ping (HTMX fragment); GET /up → 200 "ok"; StaticFS("/build/", build) ; favicon
  func API(g *echo.Group, s *services.Services)  // g = e.Group("/api"); GET /version → {"app": cfg.AppName, "go": runtime.Version()}

  // web
  func Render(c *echo.Context, status int, comp templ.Component) error
  func Flash(c *echo.Context, s *scs.SessionManager, kind, msg string)        // stores {kind,msg} under key "flash"
  func PopFlash(ctx context.Context, s *scs.SessionManager) (kind, msg string, ok bool)
  func ErrorHandler(s *services.Services) echo.HTTPErrorHandler   // JSON {"message","status"} when path starts /api/ or Accept is application/json; else pages.Error(status,msg) HTML

  // handlers/welcome
  func Show(s *services.Services) echo.HandlerFunc   // renders pages.Welcome(appName, csrfToken)
  func Ping(s *services.Services) echo.HandlerFunc   // returns components fragment `<p id="pong">pong at HH:MM:SS</p>`; sets flash "success","Pinged" for the next full page

  // tests
  type Client struct{ /* httptest.Server-less: e.ServeHTTP */ }
  func New(t *testing.T) *Client   // tests.DB(t) + services.New + bootstrap.NewServer; cookie jar
  func (c *Client) Get(path string) *Response; PostForm(path string, v url.Values) *Response; GetJSON(path string) *Response
  // requests carry Sec-Fetch-Site: same-origin by default; c.WithoutFetchMetadata() disables it
  func (r *Response) AssertOK() *Response; AssertStatus(int) *Response; AssertSee(string) *Response; AssertJSON(map[string]any) *Response
  ```

**View rules**
- **Layout:** `<body hx-headers={ templ.JSONString(map[string]string{"X-CSRF-Token": token}) }>`, plus `@vite.Assets(v, "resources/js/app.ts")` in `<head>`.
- **Welcome page:** Tailwind classes, a button with `hx-post="/welcome/ping" hx-target="#pong" hx-swap="outerHTML"`, and an Alpine `x-data="{ open: false }"` toggle that shows or hides a panel.
- **Echo CSRF config:** `TokenLookup: "header:X-CSRF-Token,form:_csrf"`, `CookieSecure: !cfg.IsLocal()`, `CookieSameSite: http.SameSiteLaxMode`.

- [ ] **Step 1: Write failing tests.**
  - `TestWelcomeRenders`: `Get("/")` → 200 and AssertSee for the app name and `hx-post="/welcome/ping"`.
  - `TestWelcomeRendersWithoutAssets`: no manifest present → still 200 (Review Focus 4).
  - `TestUp`: `Get("/up")` → 200, body `ok`.
  - `TestAPIVersion`: `GetJSON("/api/version")` → 200 and contains key `app`.
  - `TestNotFoundHTMLvsJSON`: `/nope` → 404 HTML containing `404`; `/api/nope` → 404 JSON `{"status":404}`.
  - `TestPingRequiresCSRF`: `WithoutFetchMetadata().PostForm("/welcome/ping", nil)` → 403. A request that has the token from the cookie and header (`_csrf` cookie value sent as `X-CSRF-Token`) → 200 and contains `id="pong"`.
  - `TestFlashRoundTrip`: POST ping, then `Get("/")` shows `Pinged` once; a second `Get("/")` doesn't show it.
  - `TestRouteListIncludesUp`: run `RouteList` with output to a buffer; it contains `GET` and `/up`.
  - `TestBuildNotShadowing`: `Get("/build/../up")` is not served from the FS; `/` route still works.
- [ ] **Step 2:** Run `go tool templ generate && go test -p 1 ./tests/...`. Expect FAIL.
- [ ] **Step 3: Implement as specified.** `serve` does three things:
  1. Runs `database.Connect`.
  2. Builds an insert-only River client: `river.NewClient(riverpgxv5.New(pool), &river.Config{})` with no Queues.
  3. Calls `services.New`, then `bootstrap.NewServer`, then `echo.StartConfig{Address: cfg.Addr, GracefulTimeout: 10*time.Second}.Start(ctx, e)`.
- [ ] **Step 4:** Run the same test command. Expect PASS. Then `go run . serve` and `curl -s localhost:8080/up` prints `ok`.
- [ ] **Step 5:** Commit `feat(templ): echo server, sessions, csrf, templ views, welcome`.

### Task 8: Jobs and schedule (River)

**Files:**
- Create: `jobs/jobs.go`, `jobs/example.go`, `jobs/inspire.go`, `commands/schedule.go`, `commands/work.go`
- Modify: `bootstrap/app.go` (add `queue:work` to `Commands`), `handlers/welcome/welcome.go` (Ping enqueues `jobs.ExampleArgs`)
- Test: `jobs/jobs_test.go`, `tests/feature/welcome_test.go` (extend)

**Interfaces:**
- Produces:
  ```go
  // jobs
  type ExampleArgs struct{ Message string `json:"message"` }; func (ExampleArgs) Kind() string { return "example" }
  type ExampleWorker struct{ river.WorkerDefaults[ExampleArgs]; Log *slog.Logger }   // Work logs Message
  type InspireArgs struct{}; func (InspireArgs) Kind() string { return "inspire" }
  type InspireWorker struct{ river.WorkerDefaults[InspireArgs]; Log *slog.Logger }   // logs quotes.Quote(rand.IntN(n))
  func All(log *slog.Logger) *river.Workers   // AddWorker for each — the explicit list

  // commands/schedule.go
  func Schedule() []*river.PeriodicJob   // NewPeriodicJob(PeriodicInterval(time.Hour), func() (river.JobArgs,*river.InsertOpts){ return jobs.InspireArgs{}, nil }, &river.PeriodicJobOpts{RunOnStart: true})

  // commands/work.go: name "queue:work"
  //   river.NewClient with Queues{river.QueueDefault: {MaxWorkers: 10}}, Workers: jobs.All, PeriodicJobs: Schedule(); Start; <-ctx.Done(); Stop with 10s timeout
  ```
- Both `commands/inspire.go` and `jobs/inspire.go` call `quotes.Quote` (Task 4). `jobs` never imports `commands`.

- [ ] **Step 1: Write failing tests.**
  - `TestExampleWorker`: `rivertest.NewWorker(t, riverpgxv5.New(pool), &river.Config{}, &jobs.ExampleWorker{Log: …}).Work(ctx, t, tx, jobs.ExampleArgs{Message: "hi"}, nil)` → `EventKind == river.EventKindJobCompleted`; log contains `hi`.
  - Extend `TestPingEnqueues`: after POST ping, `rivertest.RequireInserted(ctx, t, riverpgxv5.New(pool), &jobs.ExampleArgs{}, nil)`.
  - `TestScheduleHasInspire`: `len(Schedule()) == 1`.
- [ ] **Step 2:** Run `go test -p 1 ./jobs/ ./commands/ ./tests/...`. Expect FAIL.
- [ ] **Step 3:** Implement as specified above. Verify the exact River and rivertest signatures in the module cache after `go get github.com/riverqueue/river@v0.51.2`, and adapt the call shapes without changing behaviour.
- [ ] **Step 4:** Run the same tests. Expect PASS. Then `go run . queue:work` logs one inspire quote at start (`RunOnStart`), and Ctrl-C exits within 10s.
- [ ] **Step 5:** Commit `feat(templ): river jobs, periodic inspire, queue:work`.

### Task 9: Frontend toolchain and dev loop

**Files:**
- Create: `package.json`, `vite.config.ts`, `resources/js/app.ts`, `resources/css/app.css`, `.air.toml`, `tsconfig.json`

**Decisions:**
- **`package.json`**
  - `private: true`, `type: "module"`.
  - Dependencies: `htmx.org@^2`, `alpinejs@^3`, `tailwindcss@^4`, `@tailwindcss/vite@^4`, `laravel-vite-plugin`, `vite-plus`, `vite` overridden to `@voidzero-dev/vite-plus-core`, `concurrently`, `typescript`. Copy the override pattern from `experiments/laravel-go-example/package.json`.
  - Scripts:
    - `dev`: `concurrently --kill-others --names server,queue,vite "npm run dev:server" "npm run dev:queue" "npm run dev:vite"`
    - `dev:server`: `go tool air`
    - `dev:queue`: `go tool air -tmp_dir tmp/air-queue -build.args_bin queue:work`
    - `dev:vite`: `vp dev`
    - `build`: `vp build`
    - `check`: `vp check`
- **`vite.config.ts`:** `defineConfig` from `vite-plus` with `laravel({ input: ['resources/css/app.css','resources/js/app.ts'], refresh: ['views/**/*.templ'] })` and `tailwindcss()`. Build output goes to `public/build` with a manifest; the laravel plugin's defaults do this, so confirm.
- **`app.css`:** `@import "tailwindcss"; @source "../../views";` (Tailwind v4 source scanning for `.templ` files), plus a small `@theme`.
- **`app.ts`:** `import 'htmx.org'; import Alpine from 'alpinejs'; window.Alpine = Alpine; Alpine.start();`.
- **`.air.toml`:**
  - `tmp_dir = "tmp/air"`
  - `pre_cmd = ["go tool templ generate"]`
  - `include_ext = ["go","templ"]`
  - `exclude_regex = ["_templ\\.go$"]`
  - `exclude_dir = ["node_modules","public","tmp"]`
  - `send_interrupt = true`
  - `args_bin = ["serve"]`

- [ ] **Step 1:** `npm install && npx vp build`. Expect `public/build/manifest.json` with keys `resources/js/app.ts` and `resources/css/app.css`.
- [ ] **Step 2:** Check that the CSS contains a utility class used only in `welcome.templ`, e.g. `grep -c 'bg-indigo-600' public/build/assets/*.css` ≥ 1.
- [ ] **Step 3:** `go test -p 1 ./...` still passes. With the manifest present, `TestWelcomeRenders` also sees `/build/assets/`, so add that assertion behind `if _, err := os.Stat("../../public/build/manifest.json"); err == nil`.
- [ ] **Step 4: Manual check.**
  1. Run `npm run dev` and open `localhost:8080`.
  2. Styles apply.
  3. Ping swaps in `#pong`.
  4. The Alpine toggle works.
  5. Editing a `.templ` file rebuilds.
  6. The queue process logs an inspire quote.
- [ ] **Step 5:** Commit `feat(templ): vite+ tailwind htmx alpine dev loop`, then push.

### Task 10: Docker, compose, Caddy overlay, Hetzner README, AGENTS.md

**Files:**
- Create (reference app): `Dockerfile`, `.dockerignore`, `compose.yaml`, `AGENTS.md`, `CLAUDE.md` (`@AGENTS.md`), `README.md`
- Create (goknox): `overlays/proxy/caddy/Caddyfile`, `overlays/proxy/caddy/compose.caddy.yaml`, `overlays/deploy/hetzner/deploy/README.md`, `overlays/deploy/hetzner/deploy/certs/.gitkeep`

**Decisions:**

**`Dockerfile`**
- Stage `assets` (`node:24-alpine`): copy `package*.json vite.config.ts tsconfig.json resources/ views/`, then `npm ci && npx vp build`.
- Stage `build` (`golang:1.26-alpine`): copy the source plus `--from=assets /src/public/build public/build`, then `go tool templ generate && CGO_ENABLED=0 go build -o /out/app .`.
- Stage `run` (`gcr.io/distroless/static-debian12:nonroot`): `ENTRYPOINT ["/app"]`, `CMD ["serve"]`, `EXPOSE 8080`.

**`compose.yaml`**
- `db` (postgres:18, `POSTGRES_DB=app`, `${DB_PORT:-54329}:5432`, volume, healthcheck `pg_isready`). Stop the Task 6 `goknox-pg` container first, because both use 54329.
- `migrate` (image `app`, `command: ["migrate"]`, depends on db healthy).
- `app` (`command: ["serve"]`, depends on migrate completed, `8080:8080`).
- `worker` (`command: ["queue:work"]`).
- All read `env_file: .env` and set `environment: DATABASE_URL` to `db:5432` (see Global Constraints).

**Caddy overlay**
- `Caddyfile`: `{$APP_DOMAIN:localhost} { encode zstd gzip; reverse_proxy app:8080; import /etc/caddy/tls.caddy }`.
- `tls.caddy` is written by the operator: either `tls /certs/origin.pem /certs/origin-key.pem` (Cloudflare Origin CA, in prod) or `tls internal` (local).
- The README explains both. *(Simpler alternative the builder may pick: two Caddyfile site blocks chosen by `CADDY_TLS` env. Document whichever you choose.)*
- `compose.caddy.yaml`: service `caddy:2` with ports `80`/`443`, mounting `./Caddyfile`, `./deploy/certs:/certs:ro` and caddy data volumes.
- The app sets `TRUSTED_PROXIES` to the compose network CIDR plus Cloudflare ranges. The README lists them and links `https://www.cloudflare.com/ips/`.

**Hetzner `deploy/README.md`**
1. Create a CX server (Ubuntu 24.04) and install Docker.
2. Point the DNS A record at it, with the Cloudflare proxy on and SSL mode Full (strict).
3. Create a Cloudflare Origin CA certificate and save it as `deploy/certs/origin.pem` + `origin-key.pem`.
4. `cp .env.example .env` and set `APP_ENV=production`, `APP_DOMAIN` and `DATABASE_URL`.
5. Run `docker compose -f compose.yaml -f compose.caddy.yaml up -d --build`.
6. Firewall: allow 80 and 443 only from Cloudflare IPs, and 22.

**`AGENTS.md`**
- The folder conventions from the spec: the 7-verb handlers, explicit `All` lists, how to add a migration/job/command/route, the test rules (`-p 1`, no `t.Parallel` in DB tests, no hard-coded IDs).
- A reminder to run `go tool templ generate` after editing `.templ` files.

**`.gitignore`** (reference app) adds `deploy/certs/*.pem`.

- [ ] **Step 1:** In `templates/templ`, `docker build -t goknox-templ-check .`. Expect success, with an image under 40MB (`docker image inspect -f '{{.Size}}'`).
- [ ] **Step 2:** `cp .env.example .env && docker compose up -d --build`, then `curl -s localhost:8080/up` prints `ok`, and `docker compose logs worker` shows an inspire quote.
- [ ] **Step 3:** Copy the overlay files in, run `docker compose -f compose.yaml -f compose.caddy.yaml up -d` with `tls internal`, and `curl -sk https://localhost/up` prints `ok`. Then tear down with `docker compose down -v`.
- [ ] **Step 4:** Commit `feat: dockerfile, compose, caddy overlay, hetzner guide`.

### Task 11: Pack, end-to-end, CI, README

**Files:**
- Create: `Makefile`, `.github/workflows/ci.yml`, `scripts/e2e.sh`
- Modify: `README.md` (goknox: install, usage, flags, phases)
- Regenerate: `internal/assets/*.tar.gz`

**Decisions:**
- **Makefile targets:** `pack` (`go generate ./internal/assets/`), `test` (`go test ./...`), `ref-test` (`cd templates/templ && go tool templ generate && go test -p 1 ./...`), `e2e` (`scripts/e2e.sh`).
- **`scripts/e2e.sh`** (`set -euo pipefail`):
  1. Build `goknox` into `$TMP`.
  2. `goknox new $TMP/shop --module example.com/shop --ui templ --proxy caddy --deploy hetzner`.
  3. `grep -r '"app/' $TMP/shop --include='*.go' --include='*.templ'` must find nothing.
  4. `DB_PORT=54339 docker compose -p goknox-e2e up -d db` (in `$TMP/shop`). Later steps export `DATABASE_URL` and `TEST_DATABASE_URL` on port 54339.
  5. `go tool templ generate`
  6. `npm install && npx vp build`
  7. `go vet ./...`
  8. `go build ./...`
  9. `go run . migrate`
  10. `go run . db:seed`
  11. `TEST_DATABASE_URL=… go test -p 1 ./...`
  12. `docker build .`
  13. Teardown in a `trap` (`docker compose -p goknox-e2e down -v`).
- **CI** (`ubuntu-latest`, with no postgres service (e2e and ref-test bring up their own via compose on separate ports; ref-test uses `DB_PORT=54329`) and `setup-go` 1.26 + `setup-node` 24): `make test`, `make ref-test`, `make pack && git diff --exit-code internal/assets`, `make e2e`.

- [ ] **Step 1:** Run `make pack && git status --short internal/assets`. Expect the archives updated. Run `make pack` again and `git diff --stat` shows no change (reproducible).
- [ ] **Step 2:** Run `make test ref-test`. Expect PASS.
- [ ] **Step 3:** Run `make e2e`. Expect it to exit 0. If it fails, fix the cause in the template or the generator, then re-pack.
- [ ] **Step 4:** Run `go install ./cmd/goknox && goknox new /tmp/goknox-smoke` from a different directory. It works with the embedded archives only, and `rm -rf /tmp/goknox-smoke` afterwards.
- [ ] **Step 5:** Commit `chore: pack archives, e2e script, ci, readme`, then push. The final report lists:
  - the Sonatype gap;
  - push status;
  - any River, templ or pgxstore API deviations from this plan.
