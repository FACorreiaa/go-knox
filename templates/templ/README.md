# App

Go + Echo + templ + htmx/Alpine + Tailwind (Vite+) on Postgres, with River queues.

## Develop

```sh
cp .env.example .env
docker compose up -d db        # Postgres on localhost:54329
npm install
go tool templ generate         # writes the *_templ.go files
go run . migrate
npm run dev                    # server, queue worker and Vite
```

Run `go tool templ generate` after editing `.templ` files. Tests: `go test -p 1 ./...`. See `AGENTS.md` for conventions.

## Run in Docker

```sh
cp .env.example .env
docker compose up -d --build
curl localhost:8080/up         # ok
```

Services: `db` (Postgres 18), `migrate` (one-shot), `app` (`serve`) and `worker` (`queue:work`). Inside compose `DATABASE_URL` points at `db:5432`, built from `POSTGRES_PASSWORD` (or `COMPOSE_DATABASE_URL` for an external Postgres), overriding the localhost value in `.env`. Postgres is bound to 127.0.0.1 only. `POSTGRES_PASSWORD` is only read when the data volume is empty.

The image sets `APP_ENV=production`, which makes cookies Secure, so it needs HTTPS. The local compose file passes `APP_ENV` from `.env` (default `local`) so the session and CSRF cookies work over plain `http://localhost`. Set `APP_ENV=production` in `.env` when serving over HTTPS.

Tear down with `docker compose down -v` (`-v` also deletes the database volume).

## Configuration

See `.env.example`: `APP_NAME`, `APP_ENV`, `APP_URL`, `APP_ADDR`, `POSTGRES_PASSWORD`, `DATABASE_URL`, `SESSION_LIFETIME`, `SESSION_REMEMBER_LIFETIME`, `TRUSTED_PROXIES`, `DB_PORT`, `LOG_LEVEL` (`debug`, `info`, `warn` or `error`; default `info`).
