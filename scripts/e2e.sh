#!/usr/bin/env bash
# End-to-end check: build goknox, generate a project, and build, migrate,
# seed, test and docker-build the result. Postgres runs as compose project
# goknox-e2e on host port 54339, so it never touches a dev database on 54329.
set -euo pipefail

cd "$(dirname "$0")/.."

export DB_PORT=54339
export DATABASE_URL="postgres://postgres:postgres@localhost:${DB_PORT}/app?sslmode=disable"
export TEST_DATABASE_URL="postgres://postgres:postgres@localhost:${DB_PORT}/app_test?sslmode=disable"
PROJECT=goknox-e2e
IMAGE=goknox-e2e-shop
# A name that needs quoting in .env and slugging for npm.
NAME='My "Shop"'
SERVE_ADDR=127.0.0.1:18089
SERVER_PID=

TMP="$(mktemp -d "${TMPDIR:-/tmp}/goknox-e2e.XXXXXX")"
SHOP="$TMP/shop"

cleanup() {
	status=$?
	if [ -n "$SERVER_PID" ]; then kill "$SERVER_PID" 2>/dev/null || true; fi
	if [ -f "$SHOP/compose.yaml" ]; then
		(cd "$SHOP" && docker compose -p "$PROJECT" down -v --remove-orphans >/dev/null 2>&1) || true
	fi
	docker image rm "$IMAGE" >/dev/null 2>&1 || true
	rm -rf -- "${TMP:?}"
	if [ "$status" -eq 0 ]; then echo "e2e: PASS"; else echo "e2e: FAIL (exit $status)" >&2; fi
	exit "$status"
}
trap cleanup EXIT

step() { printf '\n==> %s\n' "$*"; }

step "build goknox"
go build -o "$TMP/goknox" ./cmd/goknox

step "goknox new"
"$TMP/goknox" new "$SHOP" --module example.com/shop --name "$NAME" --ui templ --proxy caddy --deploy hetzner

step "no leftover \"app/ imports"
if grep -rn '"app/' "$SHOP" --include='*.go' --include='*.templ'; then
	echo 'e2e: generated project still imports "app/..."' >&2
	exit 1
fi

cd "$SHOP"
cp .env.example .env

step "compose reads APP_NAME back; no shared image tag"
docker compose -p "$PROJECT" config --format json | grep -F '"APP_NAME": "My \"Shop\""'
if docker compose -p "$PROJECT" config --images | grep -qx 'app\(:latest\)\{0,1\}'; then
	echo 'e2e: compose still uses a fixed "app" image' >&2
	exit 1
fi
grep -F '"name": "my-shop"' package.json

step "start db (project $PROJECT, port $DB_PORT)"
docker compose -p "$PROJECT" up -d --wait db

step "templ generate"
go tool templ generate

step "npm install + vp build"
npm install --no-audit --no-fund
npx vp build

step "go vet"
go vet ./...

step "go build"
go build ./...

step "migrate"
go run . migrate

step "db:seed"
go run . db:seed

step "go test"
go test -p 1 ./...

step "serve: /up and APP_NAME round trip through .env"
go build -o "$TMP/app" .
APP_ADDR="$SERVE_ADDR" "$TMP/app" serve &
SERVER_PID=$!
for _ in $(seq 1 50); do
	curl -fsS "http://$SERVE_ADDR/up" >/dev/null 2>&1 && break
	sleep 0.2
done
curl -fsS "http://$SERVE_ADDR/up"
curl -fsS "http://$SERVE_ADDR/api/version" | grep -F '"app":"My \"Shop\""'
kill "$SERVER_PID"
wait "$SERVER_PID" 2>/dev/null || true
SERVER_PID=

step "docker build"
docker build -t "$IMAGE" .
