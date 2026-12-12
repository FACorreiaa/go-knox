# App

Go + Echo on the server, React 19 pages through Inertia 3 (gonertia), Tailwind (Vite+), on Postgres, with River queues. Mail templates are templ.

## Develop

```sh
cp .env.example .env
docker compose up -d db mailpit   # Postgres on localhost:54329, Mailpit UI on http://localhost:8025
npm install
go tool templ generate         # writes the *_templ.go files (mail templates)
go run . migrate
go run . db:seed               # test@example.com / password (verified)
npm run dev                    # server, queue worker and Vite
```

Pages are React components in `resources/js/pages`; a handler renders one with `web.Page`. Vite hot-reloads them while `npm run dev` runs. Run `go tool templ generate` after editing the mail `.templ` files. Tests: `go test -p 1 ./...` and `npm test`; frontend checks: `npm run check` and `npm run types:check`. See `AGENTS.md` for conventions, including how to add a page.

Mail (verification and password-reset links) goes to Mailpit in development: open http://localhost:8025. Sign in with `test@example.com` / `password`, or register and read the mail there; mail is sent by the queue worker, which `npm run dev` runs.

## Run in Docker

```sh
cp .env.example .env
docker compose up -d --build
curl localhost:8080/up         # ok
```

Services: `db` (Postgres 18), `mailpit` (dev SMTP catcher, UI on http://localhost:8025), `migrate` (one-shot), `app` (`serve`) and `worker` (`queue:work`). Inside compose `DATABASE_URL` points at `db:5432`, built from `POSTGRES_PASSWORD` (or `COMPOSE_DATABASE_URL` for an external Postgres), overriding the localhost value in `.env`. Postgres is bound to 127.0.0.1 only. `POSTGRES_PASSWORD` is only read when the data volume is empty.

The image sets `APP_ENV=production`, which makes cookies Secure, so it needs HTTPS. The local compose file passes `APP_ENV` from `.env` (default `local`) so the session and CSRF cookies work over plain `http://localhost`. Set `APP_ENV=production` in `.env` when serving over HTTPS.

Outside `APP_ENV=local` the app requires `APP_KEY`: run `docker compose run --rm --no-deps -e APP_ENV=local app key:generate` (`APP_ENV=local` is needed because the command itself loads config; `--no-deps` skips the db and migrate chain) and paste the output into `.env`.

Tear down with `docker compose down -v` (`-v` also deletes the database volume).

## Configuration

See `.env.example`: `APP_NAME`, `APP_ENV`, `APP_URL`, `APP_ADDR`, `POSTGRES_PASSWORD`, `DATABASE_URL`, `SESSION_LIFETIME`, `SESSION_REMEMBER_LIFETIME`, `TRUSTED_PROXIES`, `DB_PORT`, `APP_KEY`, `MAIL_MAILER` (`smtp` or `log`), `MAIL_HOST`, `MAIL_PORT`, `MAIL_USERNAME`, `MAIL_PASSWORD`, `MAIL_ENCRYPTION`, `MAIL_FROM_ADDRESS`, `MAIL_FROM_NAME`, `LOG_LEVEL` (`debug`, `info`, `warn` or `error`; default `info`), `BROADCAST_RETENTION` (default `1h`), `BROADCAST_HEARTBEAT` (default `20s`).

## Live notifications

Sign in and open the dashboard: "Send test notification" dispatches a `NotificationSent` event, and the notification appears in the list over a server-sent events stream (`/broadcast`, subscribed with `useEventSource`) without a reload. Open the dashboard in two tabs to watch both update. See `AGENTS.md` for events, listeners and channels.
