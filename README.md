# goknox

```text
 _   _   _   _   _
| |_| |_| |_| |_| |
|                 |
|     goknox      |
|      .---.      |
|______|   |______|
```

A small tool that writes a whole Go web app for you, then gets out of the way.

Run `goknox new shop` and you get a project laid out the way Laravel lays things out: routes, handlers, models, migrations, jobs, mail, tests. It's written in plain Go and imports Echo, pgx, River and templ directly. There is no goknox package inside it and nothing to upgrade later. The code is yours from the first commit.

## Install

```sh
go install github.com/FACorreiaa/go-knox/cmd/goknox@latest
```

You need Go 1.26 or newer. The templates are packed inside the binary, so there's nothing else to download. The apps it makes also want Node, for the frontend build, and Docker, for Postgres.

## Make an app

```sh
goknox new shop --module example.com/shop
cd shop
cp .env.example .env
docker compose up -d db mailpit
npm install
go tool templ generate
go run . migrate
npm run dev
```

`npm run dev` starts the server, a queue worker and Vite, and reloads them when you save. The app is on http://localhost:8080, and the mail it sends lands in Mailpit at http://localhost:8025. `go run . db:seed` adds a user, `test@example.com` with the password `password`.

In a terminal, leave the flags off and goknox asks for them one at a time, then shows a summary before it writes anything.

## Options

| Flag | What it does |
| --- | --- |
| `--module` | The Go module path. Defaults to the directory name. |
| `--name` | The app's name, for `.env.example`, the README and `package.json`. Defaults to the directory name. |
| `--ui templ` | Pages rendered on the server with templ, plus htmx and Alpine. This is the default. |
| `--ui inertia` | The same Go code, with every page a React 19 component through Inertia. |
| `--ssr` | Server-side rendering for the Inertia UI. |
| `--pwa` | A manifest, a service worker and an offline page. Works with either UI. |
| `-y` | Skip the questions and use the defaults. |

The target directory has to be new or empty. If it isn't, goknox stops and writes nothing.

## What's in the box

- Accounts: register, log in, verify an email, reset a password, stay signed in, and API tokens.
- Background jobs and a schedule on River.
- Durable workflows on DBOS, for anything that waits days and must survive a restart.
- Events with listeners that run at once or later on the queue.
- Live updates over server-sent events, which catch up after a dropped connection. The dashboard has a button to try it.
- Mail over SMTP, caught by Mailpit while you develop.
- Migrations with goose, plus seeders and factories.
- Tests that run against a real Postgres.
- A Dockerfile, compose, a Caddy setup and a deploy guide.

Nothing registers itself. Every route, job, command, seeder and migration sits in a plain list, so if something exists you can find the line that added it.

```text
shop/
├── main.go             commands: serve, migrate, queue:work, db:seed, ...
├── bootstrap/app.go    where everything is wired together
├── routes/             every route, by hand
├── handlers/           one package per resource
├── models/             queries with pgx
├── database/           migrations, seeders, factories
├── jobs/  workflows/   River jobs, DBOS workflows
├── events/             events and their listeners
├── views/  resources/  templ views, CSS and JS
├── tests/              helpers and feature tests
├── docs/deploy.md      what a host has to provide
└── AGENTS.md           notes for whoever works on it next, human or not
```

## Deploying

goknox doesn't choose a host. Each app has `docs/deploy.md`, which lists what any host must provide: one queue worker that is always running, migrations before new code takes traffic, a direct Postgres connection, and HTTPS. After that it walks through one way to do it: compose and Caddy on a single machine, behind Cloudflare.

## Status

The four planned phases are done. On every push, CI generates four apps (templ, Inertia, templ with PWA, and Inertia with SSR and PWA). For each one it runs the app's tests against Postgres, serves it, and builds its Docker image.

It's still young. Known rough edges are written down in [docs/superpowers/followups](docs/superpowers/followups/), and the dependencies haven't been through a supply-chain check yet.

goknox makes new apps. It won't update one you made earlier, and that's deliberate.

## Working on goknox

See [docs/developing.md](docs/developing.md). The design that started it is in [docs/superpowers/specs/2026-12-04-goknox-design.md](docs/superpowers/specs/2026-12-04-goknox-design.md).

## License

goknox itself is MIT. See [LICENSE](LICENSE).

The code `goknox new` writes into your project is yours to use on any terms you choose: change it, sell it, relicense it. You don't need to keep goknox's copyright notice or credit goknox.
