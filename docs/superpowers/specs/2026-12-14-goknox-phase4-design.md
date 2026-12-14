# goknox — Phase 4 design (short)

Builds on the phase 1 design (`2026-12-04-goknox-design.md`), which planned phase 4 as four more overlays: `--proxy nginx`, `--deploy k8s`, `--deploy aws` and `--deploy cloudflare`. This design replaces that plan.

## Intent

Deployment stays open for each user. goknox stops choosing a host. Every generated app ships what runs anywhere — the image, compose for local and single-machine use, the Caddy files for that compose setup — plus one guide, `docs/deploy.md`, that says what any host must provide. Each user wires that into their own platform.

Why (user's call, 2026-12-14): per-host overlays are a promise goknox cannot keep well. Recon showed Cloudflare Containers sleep when idle, which silently stops the job queue, the schedule and workflow timers. The infra repo's shared chart runs one Deployment while the app needs two processes. Every target would be one more thing to keep correct.

## Decisions

- **Remove `--deploy` and `--proxy`** (user picked option 1, then option a). The CLI keeps `--module`, `--name`, `--ui`, `--ssr`, `--pwa`, `-y`. goknox has no other users yet, so no compatibility shim.
- **Caddy and the deploy guide move into the base.** The `overlays/proxy/caddy` and `overlays/deploy/hetzner` overlays are deleted and their files live in `templates/templ/`, so every app, both UIs, gets them.
- **More than one worker stays out of scope.** The guide says to run exactly one `queue:work`.

## Approaches considered

| Approach | Trade-off | Verdict |
|---|---|---|
| 1. Remove `--deploy`; one host-neutral `docs/deploy.md` in every app | Simplest CLI; breaks scripts using `--deploy hetzner` (none exist) | **Chosen** |
| 2. Keep `--deploy none\|hetzner`, drop the other three | Backward compatible; a flag with one real value | Rejected |
| 3. Keep all four as written guides only | Four guides to keep accurate, the burden being dropped | Rejected |

For the proxy:

| Approach | Trade-off | Verdict |
|---|---|---|
| a. Remove `--proxy`; Caddy files ship in every app as part of the compose example | ~4 unused files on hosts with their own proxy | **Chosen** |
| b. Keep `--proxy caddy\|none` | Tidier for k8s users; a flag that only toggles files | Rejected |
| c. Add nginx as planned | Two proxy configs to keep in step (Cloudflare client IP, no compression on SSE) | Rejected |

## What changes

**CLI and generator**
- `cmd/goknox`: drop the `--proxy` and `--deploy` flags, their prompts, their usage lines and their summary lines. Passing either is an unknown-flag error (the `flag` package's own message and exit code).
- `internal/generate`: drop `Options.Proxy`/`Options.Deploy`, `CheckProxy`/`CheckDeploy` and the proxy/deploy overlay prefixes. Overlay order becomes base → `ui/<ui>` → `ssr` → `pwa/shared` → `pwa/<ui>`.
- `internal/materialize`, `internal/pack` and every test that names proxy, deploy, nginx, k8s, aws, cloudflare or hetzner: updated to match.

**Base app (`templates/templ/`)**
- Gains `Caddyfile`, `caddy/tls.caddy`, `caddy/cloudflare.caddy`, `compose.caddy.yaml`, `deploy/certs/.gitkeep` (moved unchanged; `.gitignore` and `.dockerignore` already cover `deploy/certs`).
- Gains `docs/deploy.md`, which has two parts:
  1. **What any host must provide**, host-neutral, one short item each:
     - `serve`: stateless apart from in-memory rate limits; can scale (rate limits are then per replica).
     - Exactly one `queue:work`, always running, never scaled to zero (jobs, schedule, DBOS workflows and their timers; single DBOS executor `worker`; ~30s stop grace).
     - `migrate` before a new version serves traffic.
     - Postgres reached directly: the broadcast hub holds a `LISTEN` connection, which PgBouncer transaction pooling breaks; DBOS opens its own pool.
     - HTTPS in production (`APP_ENV=production` sets Secure cookies; the PWA needs it).
     - The required environment (`APP_ENV`, `APP_KEY`, `APP_URL`, `DATABASE_URL`, mail, `TRUSTED_PROXIES`) and the health check `/up`.
     - Apps generated with `--ssr`: a second, long-running Node container (`Dockerfile.ssr`), reachable from `serve` only; without it leave `INERTIA_SSR_URL` unset and pages render in the browser.
  2. **Worked example: one machine with compose, Caddy and Cloudflare.** The current Hetzner README, made host-neutral ("a VPS"; Hetzner named only as one example, e.g. for its cloud firewall), including its SSR section and the local `https://localhost` check.
- `AGENTS.md`: one line pointing at `docs/deploy.md`.

**Docs**
- `overlays/ssr/docs/ssr.md`: replace the "Cloudflare Containers (phase 4)" paragraph with the host-neutral rule (SSR needs the second container; hosts that cannot run one leave `INERTIA_SSR_URL` unset).
- goknox `README.md`: flags table and phase list updated; phase 4 described as this change.
- `docs/superpowers/followups/2026-12-14-phase3b-deferred.md`: the Cloudflare SSR item marked resolved by this design.
- `scripts/e2e.sh`: drop `--proxy caddy --deploy hetzner` from `goknox new`.

## Goals

1. `goknox new` with only `--ui`/`--ssr`/`--pwa` produces an app that has `docs/deploy.md` and the Caddy files, for both UIs.
2. `--proxy` and `--deploy` are gone from flags, prompts, usage, README and tests.
3. `docs/deploy.md` is accurate against the code: process roles, env names, compose file names, ports.

## Non-goals

- No k8s manifests, Helm values, wrangler config or AWS templates.
- No nginx config.
- No multi-worker DBOS support.

## Anti-goals

- A guide that claims a host works when the app cannot run there correctly (e.g. scale-to-zero workers).
- Anything written into `platform/infra`.

## Left to the builder

- Exact wording and order of `docs/deploy.md`, within the two parts above.
- Whether the generator test checks the new base files by list or by a few representatives.

## Verification

- Generator test: both UIs get `docs/deploy.md`, `Caddyfile`, `compose.caddy.yaml`, `deploy/certs/.gitkeep`; `--deploy` and `--proxy` fail as unknown flags.
- `make pack && CI=true make pack-check test ref-test inertia-test e2e` green.
- `docker compose -f compose.yaml -f compose.caddy.yaml config` succeeds in a generated app (e2e already checks compose config).
