# Working on goknox

The reference app lives in `templates/templ/` (module `app`) and the overlays in `overlays/` (`ui/<name>`, `ssr`, `pwa/shared`, `pwa/<ui>`). A ui overlay (`overlays/ui/inertia`) replaces files of the reference app and lists the ones it deletes in `.goknox-remove`. Both are packed into `internal/assets/*.tar.gz`, which are committed and embedded. Only git-tracked files are packed (with a backstop that also drops `.env`, `.env.*` other than `.env.example`, `*.pem`, `*.key`, `.DS_Store` and build output), and `make pack` refuses to run while either tree holds untracked files that git does not ignore, so `git add` new template files first. After changing either, run `make pack` and commit the archives.

| Target | What it does |
| --- | --- |
| `make pack` | Regenerates the archives. The output is reproducible for a given Go version. |
| `make pack-check` | Fails if the archives' contents (paths, modes, file hashes) differ from the sources. It compares contents rather than bytes, because gzip output depends on the Go version. CI runs this. |
| `make test` | `go test ./...` for the CLI. |
| `make ref-test` | Runs `templ generate` and `go test -race -p 1 ./...` in `templates/templ`. See the database rules below. |
| `make ref-down` | Stops the `goknox-ref` compose database, if `ref-test` started it. |
| `make inertia-ref` | Generates the reference app plus `overlays/ui/inertia` from the working tree (uncommitted edits included, no `make pack` needed) into `build/inertia`, with module and app name `app`. |
| `make inertia-test` | `make inertia-ref`, then in `build/inertia`: `npm ci`, templ generate, vet, `go mod tidy -diff`, a check that its `go.mod` requires every module of `templates/templ/go.mod` at the same version, `go test -race -p 1 ./...` (same database rules as `ref-test`), `tsc --noEmit`, `npm test` and `vp build`. `INERTIA_SKIP_WEB=1` skips the frontend steps. |
| `make e2e` | Runs `make pack-check`, then builds goknox and, for four runs (`--ui templ`, `--ui inertia`, `--ui templ --pwa`, and `--ui inertia --ssr --pwa`), runs `goknox new` into a temp dir, then templ generate, `npm install`, `vp build`, vet, build, migrate, `db:seed`, tests, a served `/up` and `/login`, and `docker build`. The Inertia run also checks that no templ page views or templ imports outside `views/mail` and `internal/vite` are left. The `--ssr` run also builds and runs the SSR server and checks that every page renders on the server. The `--pwa` runs check the manifest, the head tags and `/sw.js`; the plain runs check that none is there. Postgres runs as compose project `goknox-e2e` (port 54339, Templ), `goknox-e2e-inertia` (54349, Inertia), `goknox-e2e-templ-pwa` (54359, Templ with PWA) and `goknox-e2e-inertia-full` (54369, Inertia with SSR and PWA); all are removed afterwards. `E2E_RUNS` limits it to the named runs (`templ`, `inertia`, `templ-pwa`, `inertia-full`, space-separated); CI runs each in its own job, in parallel with the other test jobs. |

`make ref-test` picks its database in this order:

1. `TEST_DATABASE_URL`, if it is set. No container is started.
2. A Postgres already listening on `localhost:54329`, such as a dev container.
3. Otherwise it starts the template's compose `db` as project `goknox-ref` on port 54329 and waits for its healthcheck. This is what CI does.

Use `REF_DB_PORT=<port>` to move steps 2 and 3 to another port.

To work on the Inertia UI, edit `overlays/ui/inertia/` (or the reference app, which it builds on), then run `make inertia-ref` and work in `build/inertia` like any generated app (`npm install`, `npm run dev`), or run `make inertia-test`. To include the opt-in overlays pass materialize flags: `make inertia-test INERTIA_FLAGS="-ssr -pwa"`. `build/inertia` is disposable: every `make inertia-ref` replaces it, and edits made there are lost, so copy them back into the overlay. Then `make pack` and commit the archives, as for the reference app.
