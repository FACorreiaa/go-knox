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

TMP="$(mktemp -d "${TMPDIR:-/tmp}/goknox-e2e.XXXXXX")"
SHOP="$TMP/shop"

cleanup() {
	status=$?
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
"$TMP/goknox" new "$SHOP" --module example.com/shop --ui templ --proxy caddy --deploy hetzner

step "no leftover \"app/ imports"
if grep -rn '"app/' "$SHOP" --include='*.go' --include='*.templ'; then
	echo 'e2e: generated project still imports "app/..."' >&2
	exit 1
fi

cd "$SHOP"
cp .env.example .env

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

step "docker build"
docker build -t "$IMAGE" .
