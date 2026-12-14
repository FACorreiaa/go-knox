# Deploy on Hetzner behind Caddy and Cloudflare

This guide assumes the Caddy proxy overlay (`Caddyfile`, `compose.caddy.yaml`, `caddy/tls.caddy`) is in the project. Traffic goes Cloudflare -> Caddy (TLS) -> app.

1. **Server.** Create a Hetzner CX server (Ubuntu 24.04) and install Docker (https://docs.docker.com/engine/install/ubuntu/). Clone or copy the project onto it.
2. **DNS.** Point an A record for your domain at the server, with the Cloudflare proxy on (orange cloud). Set the SSL/TLS mode to Full (strict).
3. **Origin certificate.** In Cloudflare, create an Origin CA certificate for the domain. Save it as `deploy/certs/origin.pem` and the key as `deploy/certs/origin-key.pem`. They are gitignored (`deploy/certs/*.pem`); never commit them. Then replace the contents of `caddy/tls.caddy` (default `tls internal`, a local self-signed cert) with:
   ```
   tls /certs/origin.pem /certs/origin-key.pem
   ```
4. **Environment.** `cp .env.example .env` and set:
   - `APP_ENV=production` (Secure cookies; the app must then be reached over HTTPS)
   - `APP_DOMAIN=app.example.com` (the Caddy site address)
   - `APP_URL=https://app.example.com`
   - `APP_KEY`: required outside local. Generate it (before or after setting `APP_ENV=production`; the command needs `APP_ENV=local` because it loads config, and `--no-deps` keeps compose from starting db and migrate) with `docker compose run --rm --no-deps -e APP_ENV=local app key:generate` and paste the output into `.env`. It signs email-verification links only; changing it invalidates verification links already sent. Password-reset links are random tokens stored in the database and are not affected.
   - Mail: set real `MAIL_MAILER=smtp`, `MAIL_HOST`, `MAIL_PORT`, `MAIL_USERNAME`, `MAIL_PASSWORD`, `MAIL_ENCRYPTION` and `MAIL_FROM_ADDRESS`, and set `COMPOSE_MAIL_HOST` to the same SMTP host (compose points `MAIL_HOST` at the `mailpit` service unless `COMPOSE_MAIL_HOST` is set). Never use `MAIL_MAILER=log` in production: it logs message bodies including links. Mailpit is a dev tool and starts by default, so keep it from starting with a `compose.override.yaml`. A service whose profile is never activated does not start. Compose only auto-loads this file when no `-f` is given, so pass it explicitly in every production compose command (step 5):
     ```yaml
     services:
       mailpit:
         profiles: ["disabled"]
     ```
   - `POSTGRES_PASSWORD`: a strong password for the compose `db` service, set **before the first start**: Postgres only reads it when the data directory is empty. On an existing volume change it with `ALTER USER postgres PASSWORD '...'` (or recreate the volume). The app's in-container `DATABASE_URL` is built from it.
   - External or managed Postgres: set `COMPOSE_DATABASE_URL` (compose overrides `DATABASE_URL` with it). The `db` service still starts, unused, because `migrate` depends on it; to drop it, add an override file that removes `db` and resets `migrate`'s `depends_on`. The plain `DATABASE_URL` in `.env` is only for host-side tools.
   - `TRUSTED_PROXIES`: leave unset. It defaults to the compose network (`172.28.0.0/24`, fixed in `compose.caddy.yaml`), i.e. Caddy only. Caddy trusts the Cloudflare ranges in `caddy/cloudflare.caddy` resolves the client IP from `CF-Connecting-IP`, and the Caddyfile sends exactly that IP to the app (`header_up X-Forwarded-For {client_ip}`). Trusting Cloudflare ranges in the app itself would be useless. Refresh `caddy/cloudflare.caddy` from https://www.cloudflare.com/ips-v4 and https://www.cloudflare.com/ips-v6 now and then.
5. **Start.** `docker compose -f compose.yaml -f compose.caddy.yaml -f compose.override.yaml up -d --build`. Bring the stack down first if it was already running without the overlay, because the network subnet changes.
6. **Firewall.** Use the Hetzner Cloud Firewall (it filters before traffic reaches the host): allow 22 and allow 80/443 only from the Cloudflare IP ranges. Do not rely on `ufw`: Docker-published ports bypass it (iptables DOCKER chains); host-level rules would have to go in `DOCKER-USER`. The Caddy overlay publishes only 80/443; the db and app ports are not published, and `compose.yaml` alone binds Postgres to 127.0.0.1.

Run exactly one `worker` (`queue:work`) container. It runs the DBOS workflows as the executor `worker` and on start resumes that executor's pending workflows; DBOS recovery here assumes that single executor (multi-worker arrives in phase 4). Do not scale it, and do not set `DBOS__APPVERSION` or `DBOS__VMID`, which override the workflow version and executor ID. `compose.yaml` gives it 30s to stop (`stop_grace_period`), since it drains jobs and then workflows for up to about 25s.

`WORKFLOW_VERSION` (default `1`) is the workflow version. When a deploy changes the steps of a workflow that has runs in flight (onboarding sleeps `ONBOARDING_REMINDER_AFTER`, 72h by default), bump it in `.env` in the same deploy. Runs started under the old version are then left behind, not resumed: list them through DBOS (`dbos.workflow_status`). So are runs still enqueued and not yet started: a user who registered just before the deploy gets no verification mail from onboarding and must use the resend button.

Rate limits (login, registration, password reset, email verification, API tokens) are counted per app instance, in memory: they reset when the app restarts and are not shared between replicas. With more than one app container each one allows the full limit.

## SSR (apps generated with --ssr)

If the project has `compose.ssr.yaml` and `docs/ssr.md`, it was generated with `--ssr`: a Node SSR server renders the first HTML of each page. Add `-f compose.ssr.yaml` to every production compose command in step 5, before the Caddy file:

```
docker compose -f compose.yaml -f compose.ssr.yaml -f compose.caddy.yaml -f compose.override.yaml up -d --build
```

The `ssr` service publishes no port; keep it that way (its `/shutdown` endpoint stops it). If it is down or slow, pages still load, rendered in the browser, and the app logs `ssr rendering error`. See `docs/ssr.md`.

## Local check without Cloudflare

With `caddy/tls.caddy` left as `tls internal`, `docker compose -f compose.yaml -f compose.caddy.yaml up -d --build` serves `https://localhost` with a self-signed certificate: `curl -sk https://localhost/up` prints `ok`.
