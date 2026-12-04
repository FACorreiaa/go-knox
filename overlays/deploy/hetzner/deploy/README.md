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
   - `POSTGRES_PASSWORD`: a strong password for the compose `db` service. The app's in-container `DATABASE_URL` is built from it. To use an external or managed Postgres instead, set `COMPOSE_DATABASE_URL` (compose overrides `DATABASE_URL` with it) and drop the `db` service. The plain `DATABASE_URL` in `.env` is only for host-side tools.
   - `TRUSTED_PROXIES`: leave unset. It defaults to the compose network (`172.28.0.0/24`, fixed in `compose.caddy.yaml`), i.e. Caddy only. Caddy trusts the Cloudflare ranges in `caddy/cloudflare.caddy` and reads the client IP from `CF-Connecting-IP`, then sends it to the app in `X-Forwarded-For`. Trusting Cloudflare ranges in the app itself would be useless. Refresh `caddy/cloudflare.caddy` from https://www.cloudflare.com/ips-v4 and https://www.cloudflare.com/ips-v6 now and then.
5. **Start.** `docker compose -f compose.yaml -f compose.caddy.yaml up -d --build`. Bring the stack down first if it was already running without the overlay, because the network subnet changes.
6. **Firewall.** Use the Hetzner Cloud Firewall (it filters before traffic reaches the host): allow 22 and allow 80/443 only from the Cloudflare IP ranges. Do not rely on `ufw`: Docker-published ports bypass it (iptables DOCKER chains); host-level rules would have to go in `DOCKER-USER`. The Caddy overlay publishes only 80/443; the db and app ports are not published, and `compose.yaml` alone binds Postgres to 127.0.0.1.

## Local check without Cloudflare

With `caddy/tls.caddy` left as `tls internal`, `docker compose -f compose.yaml -f compose.caddy.yaml up -d --build` serves `https://localhost` with a self-signed certificate: `curl -sk https://localhost/up` prints `ok`.
