# goknox Phase 4 (deployment left open) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Remove `--proxy` and `--deploy`; every generated app gets the Caddy files and a host-neutral `docs/deploy.md` from the base.

**Architecture:** The `overlays/proxy/caddy` and `overlays/deploy/hetzner` files move into `templates/templ/` (the base both UIs start from), so no overlay selects them. The CLI, prompts, `generate.Options` and overlay order lose proxy and deploy. The old Hetzner guide becomes `docs/deploy.md`: a host contract plus the compose-on-one-machine example.

**Tech Stack:** Go (goknox CLI, `flag`, charmbracelet/huh), bash e2e, Docker Compose, Caddy.

**Spec:** `docs/superpowers/specs/2026-12-14-goknox-phase4-design.md`

## Global Constraints

- No new Go or npm dependencies.
- Never write into `~/Work/production/platform/infra` (or `/Volumes/PortableSSD/Work/production/platform/infra`).
- Overlays replace whole files; no overlay hand-merges another's file.
- After `--proxy`/`--deploy` removal, the CLI flags are exactly `--module`, `--name`, `--ui`, `--ssr`, `--pwa`, `--yes`/`-y`. Passing `--proxy` or `--deploy` is the `flag` package's own unknown-flag error (exit 2), no shim.
- Overlay order: base → `ui/<ui>` → `ssr` → `pwa/shared` → `pwa/<ui>`.
- Moved Caddy files keep their content unchanged: `Caddyfile`, `caddy/tls.caddy`, `caddy/cloudflare.caddy`, `compose.caddy.yaml`, `deploy/certs/.gitkeep`.
- `make pack` refuses untracked files: `git add` (or `git mv`) before `make pack`. Gate commands run with `CI=true`.
- The Postgres container `goknox-ref-db-1` (port 54329) is never stopped or removed.
- Commits end with a blank line and `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.

## Review Focus

1. An old script passing `--proxy caddy` or `--deploy hetzner` must fail loudly with usage (exit 2), not silently generate — Task 1 test `TestRunRejectsRemovedFlags`.
2. The Inertia overlay's `.goknox-remove` must not strip the moved base files: an Inertia app still has `Caddyfile`, `compose.caddy.yaml`, `deploy/certs/.gitkeep`, `docs/deploy.md` — Task 1 generator test over both UIs.
3. A generated app's `compose.yaml` + `compose.caddy.yaml` must still parse together, for both UIs — Task 2 e2e step.
4. `docs/deploy.md` must name only things that exist: every backticked env var it lists appears in `.env.example` or `config/`, every compose file it names exists in a generated app — Task 2 test `TestDeployGuideNamesRealThings`.
5. A `--ssr` app's guide must tell the user about the SSR container, and a plain app's guide must not mislead them — `docs/deploy.md` phrases the SSR part conditionally ("if the project has `compose.ssr.yaml`"); covered by Task 2 test 4 (it checks `compose.ssr.yaml` is named only under that condition text).

---

### Task 1: Move Caddy and the deploy guide into the base; drop `--proxy` and `--deploy`

**Files:**
- Move (`git mv`): `overlays/proxy/caddy/{Caddyfile,compose.caddy.yaml,caddy/tls.caddy,caddy/cloudflare.caddy}` → `templates/templ/` (same relative paths); `overlays/deploy/hetzner/deploy/certs/.gitkeep` → `templates/templ/deploy/certs/.gitkeep`; `overlays/deploy/hetzner/deploy/README.md` → `templates/templ/docs/deploy.md` (content unchanged in this task; Task 2 rewrites it). Delete the emptied `overlays/proxy/` and `overlays/deploy/` trees.
- Modify: `internal/generate/options.go` (drop `Proxy`, `Deploy` fields, their defaults, `CheckProxy`, `CheckDeploy`, their calls in `Validate`), `internal/generate/generate.go:37-50` (`overlayPrefixes` returns only ui/ssr/pwa prefixes; update the comment), `internal/materialize/main.go:11` comment, `cmd/goknox/main.go` (usage line 16, flags 71-72, the `missingOptions` list at 140 and the comment at 28), `cmd/goknox/prompt.go` (remove the proxy and deploy selects 126-146 and the `proxy:`/`deploy:` summary lines 184-185).
- Modify tests: `internal/generate/options_test.go`, `internal/generate/generate_test.go`, `internal/materialize/main_test.go`, `cmd/goknox/main_test.go`, `cmd/goknox/prompt_test.go`.
- Modify: `README.md` (usage line 18, flag table rows 28-29, the phase-4 error rows 43-46, the prompt paragraph at 48), `scripts/e2e.sh` (drop `--proxy caddy --deploy hetzner` from `goknox new`).

**Interfaces:**
- Produces: `generate.Options{Dir, Module, AppName, UI string; SSR, PWA bool}` (no Proxy/Deploy). `overlayPrefixes(o Options) []string` — for `{templ}` returns `nil`/empty; `{inertia}` → `["ui/inertia/"]`; `{templ, pwa}` → `["pwa/shared/", "pwa/templ/"]`; `{inertia, ssr, pwa}` → `["ui/inertia/", "ssr/", "pwa/shared/", "pwa/inertia/"]`; `{inertia, ssr}` → `["ui/inertia/", "ssr/"]`.
- Produces for Task 2: `templates/templ/docs/deploy.md` exists (old Hetzner text).

- [ ] **Step 1: Update tests first**
  - `options_test.go`: drop `Proxy`/`Deploy` from every `want`; delete the nginx/k8s/aws/cloudflare cases and the `CheckProxy`/`CheckDeploy` rows.
  - `generate_test.go`: the `overlayPrefixes` table (≈456-462) takes the five expectations from Interfaces and builds `Options` without Proxy/Deploy. The "later overlay wins" test (≈470-490) uses `pwa/shared/README.md` (with `PWA: true`) as the last layer instead of `deploy/hetzner/README.md`, asserting README comes from pwa/shared. Fixture archives at ≈73-75, 149, 547-548 drop `proxy/`/`deploy/` entries (keep each test's intent: "other overlay not copied" becomes `ui/other/Nope` with UI x). In the real-assets test (≈263) check, for **both** UIs: `Caddyfile`, `compose.caddy.yaml`, `caddy/tls.caddy`, `deploy/certs/.gitkeep`, `docs/deploy.md` exist, and `deploy/README.md` does not.
  - `materialize/main_test.go`: fixture drops `overlays/proxy/...` and `overlays/deploy/...`, puts `Caddyfile` in the base fixture; message at 103 becomes "templ must be the base only".
  - `main_test.go`: `missing` expectations become `{"module","name","ssr","pwa"}` and `{"dir","name","ui","ssr","pwa"}`; args at 142 and 237 drop the two flags; replace the nginx test at 184-189 with:

```go
func TestRunRejectsRemovedFlags(t *testing.T) {
	for _, flagArgs := range [][]string{{"--proxy", "caddy"}, {"--deploy", "hetzner"}} {
		dir := filepath.Join(t.TempDir(), "shop")
		var errBuf bytes.Buffer
		code := run(append([]string{"new", dir, "-y"}, flagArgs...), /* same io/prompter wiring as sibling tests */)
		if code != 2 { t.Errorf("%v: exit %d, want 2", flagArgs, code) }
		if !strings.Contains(errBuf.String(), "flag provided but not defined: "+flagArgs[0][1:]) { t.Errorf("%v: stderr %q", flagArgs, errBuf.String()) }
		if _, err := os.Stat(dir); !os.IsNotExist(err) { t.Errorf("%v: %s was created", flagArgs, dir) }
	}
}
```
  (Match `run`'s real signature in `main.go`; the Go `flag` message is `flag provided but not defined: -proxy`, so assert on `"not defined: -proxy"`/`"-deploy"`.)
  - `prompt_test.go`: `defaults()` drops Proxy/Deploy; `TestHuhPrompterAll` asks `dir, module, name, ui, ssr, pwa`; the inline-rejection inputs become UI `"2"` (inertia) … then exercise an inline rejection that still exists: answer the **module** prompt first with `"not a module!"` (rejected by `generate.CheckModule`), then `""` to keep the pre-fill; assert the output contains CheckModule's message and no longer contains `Reverse proxy`, `Deploy target`, `nginx`, `phase 4`, `proxy:`, `deploy:`. Line 82's title list drops the two titles; the test at 125 that passes `[]string{"deploy"}` uses `[]string{"pwa"}`.

- [ ] **Step 2: Run, expect compile failures/fails**
  Run: `go test ./cmd/... ./internal/...`
  Expected: FAIL (unknown fields `Proxy`/`Deploy`, missing `TestRunRejectsRemovedFlags` behaviour).

- [ ] **Step 3: Move the files and remove the code** listed under Files. `git mv` so history follows.

- [ ] **Step 4: Run tests**
  Run: `git add -A && make pack && go test ./cmd/... ./internal/...` (the real-assets tests read the embedded archives, so repack first)
  Expected: PASS.

- [ ] **Step 5: README and e2e**, as listed under Files. README's prompt paragraph: "…then the UI, and SSR/PWA…"; drop "The pickers list the later-phase values…" sentence. Then `grep -rn -i 'proxy\b\|--deploy\|hetzner\|phase 4' cmd internal README.md scripts` shows nothing about the removed flags (TRUSTED_PROXIES and Caddy's own "proxy" wording are fine).

- [ ] **Step 6: Gate**
  Run: `git add -A && make pack && CI=true make pack-check test ref-test inertia-test`
  Expected: all PASS.

- [ ] **Step 7: Commit**
  `git commit -m "feat!: drop --proxy and --deploy; Caddy and the deploy guide ship in every app"` (trailer).

---

### Task 2: `docs/deploy.md` as the host contract; docs follow

**Files:**
- Rewrite: `templates/templ/docs/deploy.md`.
- Modify: `templates/templ/AGENTS.md` (one line under Layout or Commands: "Deploying: `docs/deploy.md` — what any host must provide, and a compose-on-one-machine example."), `overlays/ui/inertia/AGENTS.md` (same line, if it carries its own Layout/Commands copy), `overlays/ssr/docs/ssr.md` (replace the "Cloudflare Containers (phase 4)…" paragraph ≈line 53), `README.md` (phase list ≈106: phase 4 = "deployment left open: `--proxy`/`--deploy` removed; every app has `docs/deploy.md`"; any "deploy guide" wording in line 3 stays true), `docs/superpowers/followups/2026-12-14-phase3b-deferred.md` (Cloudflare SSR bullet → "Resolved by phase 4: deployment left open, see `docs/deploy.md`"), `scripts/e2e.sh` (compose-with-Caddy config step).
- Test: `internal/generate/generate_test.go` (new `TestDeployGuideNamesRealThings`).

**Interfaces:**
- Consumes: Task 1's base `docs/deploy.md` (old Hetzner text) and the moved Caddy files.

- [ ] **Step 1: Write the failing test** `TestDeployGuideNamesRealThings` in `internal/generate/generate_test.go`, using the real embedded assets like the existing real-assets test, for both UIs and for `inertia --ssr`:
  - `docs/deploy.md` contains each of: `queue:work`, `migrate`, `/up`, `LISTEN`, `PgBouncer`, `APP_KEY`, `APP_URL`, `DATABASE_URL`, `TRUSTED_PROXIES`, `INERTIA_SSR_URL`, `compose.caddy.yaml`, `## What any host must provide`, `## Example: one machine with compose, Caddy and Cloudflare`.
  - Every `` `UPPER_SNAKE` `` token in `docs/deploy.md` (regexp `` `([A-Z][A-Z0-9_]{2,})` ``) appears in the app's `.env.example`, or in a `.go` file under `config/`, or in `compose*.yaml` — except tokens in an allow-list declared in the test with a comment each (expect at most `DBOS__APPVERSION`, `DBOS__VMID`).
  - Every `` `compose[.a-z]*\.yaml` `` file named exists in the generated app, except `compose.ssr.yaml` and `compose.override.yaml`; `compose.ssr.yaml` is allowed only because the guide's SSR text is conditional — assert the guide contains the phrase `If the project has \`compose.ssr.yaml\``.
  - The guide does not contain `Hetzner CX`, `phase 4`, `nginx`, `k8s`, `Cloudflare Containers`.

- [ ] **Step 2: Run it** — `go test ./internal/generate -run TestDeployGuideNamesRealThings` → FAIL (headings missing). (Repack first if the test reads embedded archives: `git add -A && make pack`.)

- [ ] **Step 3: Rewrite `templates/templ/docs/deploy.md`** in two sections with exactly those headings:
  1. `## What any host must provide` — one short bullet each, content from the spec's "What changes → docs/deploy.md part 1": `serve` (scales; rate limits per replica), exactly one `queue:work` always running and never scaled to zero (jobs, schedule, DBOS workflows and timers; executor `worker`; ~30s stop grace; do not set `DBOS__APPVERSION`/`DBOS__VMID`), `migrate` before a new version serves traffic, direct Postgres (`LISTEN`; no PgBouncer transaction pooling; DBOS opens its own pool), HTTPS in production, env (`APP_ENV`, `APP_KEY`, `APP_URL`, `DATABASE_URL`, mail, `TRUSTED_PROXIES`, `WORKFLOW_VERSION`), health check `/up`, and SSR: "If the project has `compose.ssr.yaml`…" — a second long-running Node container from `Dockerfile.ssr`, reachable from `serve` only; without one leave `INERTIA_SSR_URL` unset. Link `docs/ssr.md` and `docs/pwa.md` conditionally the same way.
  2. `## Example: one machine with compose, Caddy and Cloudflare` — the old Hetzner steps made host-neutral ("a VPS with Docker"; Hetzner named once as an example where its cloud firewall is mentioned), keeping certs, env, start command, firewall note, the SSR compose command, and the local `https://localhost` check.
  Keep every fact the old guide had that still holds; drop "multi-worker arrives in phase 4".

- [ ] **Step 4: Run the test** — `git add -A && make pack && go test ./internal/generate -run TestDeployGuideNamesRealThings` → PASS.

- [ ] **Step 5: The other docs** listed under Files. `ssr.md` paragraph: SSR needs a second, long-running Node container; on a host that cannot run one, leave `INERTIA_SSR_URL` unset and pages render in the browser (see `docs/deploy.md`).

- [ ] **Step 6: e2e compose check** — in `scripts/e2e.sh`, after the existing "compose reads APP_NAME back" step, add a step `compose with Caddy parses` running `docker compose -p "$PROJECT" -f compose.yaml -f compose.caddy.yaml config --services | grep -x caddy` (both UIs, every run).

- [ ] **Step 7: Full gate**
  Run: `git add -A && make pack && CI=true make pack-check test ref-test inertia-test e2e`
  Expected: all PASS, ending `e2e: PASS`. If e2e fails only in River job tests ("sent 0 messages", the known DrainJobs flake from the phase 3b follow-ups), rerun once and report it.

- [ ] **Step 8: Commit**
  `git commit -m "docs: docs/deploy.md is the host contract; deployment left open"` (trailer).
