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
   - `DATABASE_URL` for your Postgres. The compose `db` service is fine for a small box; compose already points the app at `db:5432`, so `DATABASE_URL` in `.env` only matters if you run without that override.
   - `TRUSTED_PROXIES`: the compose network (`172.28.0.0/24`, fixed in `compose.caddy.yaml`) plus the Cloudflare ranges from https://www.cloudflare.com/ips/ (comma-separated), so real client IPs are read from `X-Forwarded-For`.
5. **Start.** `docker compose -f compose.yaml -f compose.caddy.yaml up -d --build`. Bring the stack down first if it was already running without the overlay, because the network subnet changes.
6. **Firewall.** Allow 22 (SSH) and allow 80/443 only from the Cloudflare IP ranges (Hetzner Cloud Firewall or `ufw`). Postgres (`DB_PORT`) is published on the host by `compose.yaml`: block it in the firewall, or remove the `ports:` entry for `db`.

## Local check without Cloudflare

With `caddy/tls.caddy` left as `tls internal`, `docker compose -f compose.yaml -f compose.caddy.yaml up -d --build` serves `https://localhost` with a self-signed certificate: `curl -sk https://localhost/up` prints `ok`.
