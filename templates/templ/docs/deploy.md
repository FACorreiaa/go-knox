# Deploying

goknox does not pick a host. The app is one image (`Dockerfile`) that runs as different processes depending on its argument. Any host that can provide what the first section lists can run it. The second section is a worked example: one machine with Docker Compose, Caddy and Cloudflare.

## What any host must provide

- **`serve`** (the image's default command): the web app, listening on `APP_ADDR` (`:8080` in the image). It keeps no state of its own and can run as several replicas. Rate limits (login, registration, password reset, email verification, API tokens) are counted per replica, in memory, and reset when a replica restarts.
- **Exactly one `queue:work`**, always running. It runs the River jobs, the schedule (periodic jobs) and the DBOS workflows, including their timers: onboarding sleeps `ONBOARDING_REMINDER_AFTER` (72h by default) before its reminder. A host that scales idle containers to zero or sleeps them silently stops all of that. It runs DBOS as the single executor `worker` and resumes that executor's pending workflows on start, so never run two. Do not set `DBOS__APPVERSION` or `DBOS__VMID`. Give it about 30s to stop: it drains jobs, then workflows, for up to about 25s.
- **`migrate`** before a new version serves traffic. It applies the goose migrations and River's, under a Postgres lock, so running it twice at once is safe.
- **Postgres, reached directly.** The broadcast hub in each `serve` process holds a `LISTEN` connection, which PgBouncer in transaction pooling mode breaks. DBOS opens its own pool (up to 20 connections unless `DATABASE_URL` sets `pool_max_conns`) beside the app's. Session pooling, or no pooler, works.
- **HTTPS in production.** `APP_ENV=production` makes the session cookie Secure, so the app only works over HTTPS. Behind a proxy or load balancer, set `TRUSTED_PROXIES` to the addresses it connects from, so the app reads the client IP from `X-Forwarded-For`; leave it unset when nothing sits in front.
- **Environment.** `.env.example` lists every variable. In production set at least `APP_ENV=production`, `APP_URL` (the public `https://` URL), `APP_KEY` (generate it once with `go run . key:generate` from the project, or run the image with `APP_ENV=local` and the argument `key:generate`: the image sets `APP_ENV=production`, which refuses to load config without a key; it signs email-verification links, so changing it invalidates links already sent), `DATABASE_URL`, and real mail settings (`MAIL_MAILER=smtp` and the `MAIL_*` values; never `MAIL_MAILER=log`, which logs message bodies including links). `WORKFLOW_VERSION` (default `1`) must be bumped in the same deploy that changes the steps of a workflow with runs in flight; runs of the old version, including ones still enqueued, are then left behind, not resumed.
- **Health check:** `GET /up` answers `ok` with 200.
- **SSR.** If the project has `compose.ssr.yaml`, it was generated with `--ssr` and has a second image, `Dockerfile.ssr`: a long-running Node server that renders the first HTML of each page. Run it beside `serve`, reachable from `serve` only (never publish it: its `/shutdown` endpoint stops it), and point `INERTIA_SSR_URL` at it. On a host that cannot run a second container, leave `INERTIA_SSR_URL` unset: pages then render in the browser. See `docs/ssr.md`.
- **PWA.** If the project has `docs/pwa.md`, it was generated with `--pwa`. The service worker needs HTTPS, and `/sw.js` must not be cached by a CDN or proxy in front (the app sends `Cache-Control: no-cache`). See `docs/pwa.md`.

## Example: one machine with compose, Caddy and Cloudflare

Traffic goes Cloudflare -> Caddy (TLS) -> app. `compose.yaml` runs `db`, `migrate`, `app` (`serve`) and `worker` (`queue:work`, one replica, `stop_grace_period: 30s`); `compose.caddy.yaml` adds Caddy (`Caddyfile`, `caddy/tls.caddy`, `caddy/cloudflare.caddy`) and publishes only 80/443.

1. **Server.** A VPS with Docker (https://docs.docker.com/engine/install/), e.g. Ubuntu 24.04. Clone or copy the project onto it.
2. **DNS.** Point an A record for your domain at the server, with the Cloudflare proxy on (orange cloud). Set the SSL/TLS mode to Full (strict).
3. **Origin certificate.** In Cloudflare, create an Origin CA certificate for the domain. Save it as `deploy/certs/origin.pem` and the key as `deploy/certs/origin-key.pem`. They are gitignored (`deploy/certs/*.pem`); never commit them. Then replace the contents of `caddy/tls.caddy` (default `tls internal`, a local self-signed cert) with:
   ```
   tls /certs/origin.pem /certs/origin-key.pem
   ```
4. **Environment.** `cp .env.example .env` and set:
   - `APP_ENV=production`, `APP_DOMAIN=app.example.com` (the Caddy site address) and `APP_URL=https://app.example.com`.
   - `APP_KEY`: generate it with `docker compose run --rm --no-deps -e APP_ENV=local app key:generate` and paste the output into `.env`. The command needs `APP_ENV=local` because it loads config, and `--no-deps` keeps compose from starting `db` and `migrate`.
   - Mail: the `MAIL_*` values for your SMTP provider, and `COMPOSE_MAIL_HOST` set to the same SMTP host (compose points `MAIL_HOST` at the `mailpit` service unless `COMPOSE_MAIL_HOST` is set). Mailpit is a dev tool and starts by default; keep it from starting with a `compose.override.yaml`. Compose only auto-loads that file when no `-f` is given, so pass it explicitly in every production command (step 5):
     ```yaml
     services:
       mailpit:
         profiles: ["disabled"]
     ```
   - `POSTGRES_PASSWORD`: a strong password for the compose `db` service, set **before the first start**: Postgres only reads it when the data directory is empty. On an existing volume change it with `ALTER USER postgres PASSWORD '...'` (or recreate the volume). The app's in-container `DATABASE_URL` is built from it.
   - External or managed Postgres: set `COMPOSE_DATABASE_URL` (compose overrides `DATABASE_URL` with it; see the pooling rule above). The `db` service still starts, unused, because `migrate` depends on it; to drop it, add an override file that removes `db` and resets `migrate`'s `depends_on`. The plain `DATABASE_URL` in `.env` is only for host-side tools.
   - `TRUSTED_PROXIES`: leave unset. It defaults to the compose network (`172.28.0.0/24`, fixed in `compose.caddy.yaml`), i.e. Caddy only. Caddy trusts the Cloudflare ranges in `caddy/cloudflare.caddy`, resolves the client IP from `CF-Connecting-IP`, and sends exactly that IP to the app (`header_up X-Forwarded-For {client_ip}`). Refresh `caddy/cloudflare.caddy` from https://www.cloudflare.com/ips-v4 and https://www.cloudflare.com/ips-v6 now and then.
5. **Start.** `docker compose -f compose.yaml -f compose.caddy.yaml -f compose.override.yaml up -d --build`. Bring the stack down first if it was already running without `compose.caddy.yaml`, because the network subnet changes. Never scale `worker`.
6. **Firewall.** Allow 22, and 80/443 only from the Cloudflare IP ranges, in a firewall in front of the host if your provider has one (e.g. the Hetzner Cloud Firewall). Do not rely on `ufw`: Docker-published ports bypass it (iptables DOCKER chains); host-level rules would have to go in `DOCKER-USER`. With `compose.caddy.yaml` only 80/443 are published; `compose.yaml` alone binds Postgres to 127.0.0.1.

**With `--ssr`.** If the project has `compose.ssr.yaml`, add `-f compose.ssr.yaml` to every production compose command, before the Caddy file:

```
docker compose -f compose.yaml -f compose.ssr.yaml -f compose.caddy.yaml -f compose.override.yaml up -d --build
```

It sets `INERTIA_SSR_URL` for `app` and publishes no port. If the `ssr` service is down or slow, pages still load, rendered in the browser, and the app logs `ssr rendering error`.

**Local check without Cloudflare.** With `caddy/tls.caddy` left as `tls internal`, `docker compose -f compose.yaml -f compose.caddy.yaml up -d --build` serves `https://localhost` with a self-signed certificate: `curl -sk https://localhost/up` prints `ok`.
