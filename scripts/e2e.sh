#!/usr/bin/env bash
# End-to-end check: build goknox, then for each UI generate a project and
# build, migrate, seed, test, serve and docker-build it. The UIs run one after
# the other, each in its own temp dir, compose project and Postgres host port,
# so neither touches a dev database on 54329:
#
#   --ui templ    compose project goknox-e2e          on port 54339
#   --ui inertia  compose project goknox-e2e-inertia  on port 54349
#
# Each run's database and image are removed when it ends, and again on exit,
# pass or fail.
set -euo pipefail

cd "$(dirname "$0")/.."

# A name that needs quoting in .env and slugging for npm.
NAME='My "Shop"'

# ui, compose project, Postgres host port, serve address.
RUNS=(
	"templ goknox-e2e 54339 127.0.0.1:18089"
	"inertia goknox-e2e-inertia 54349 127.0.0.1:18099"
)

TMP="$(mktemp -d "${TMPDIR:-/tmp}/goknox-e2e.XXXXXX")"

# teardown stops what the run for ui started: its server, its compose project
# and its image. It holds no state beyond the run's directory, so it is safe to
# call twice or for a run that never started.
teardown() {
	local ui=$1 project=$2
	local dir="$TMP/$ui"
	if [ -f "$dir/server.pid" ]; then
		kill "$(cat "$dir/server.pid")" 2>/dev/null || true
		rm -f "$dir/server.pid"
	fi
	if [ -f "$dir/shop/compose.yaml" ]; then
		(cd "$dir/shop" && docker compose -p "$project" down -v --remove-orphans >/dev/null 2>&1) || true
	fi
	docker image rm "$project-shop" >/dev/null 2>&1 || true
}

cleanup() {
	status=$?
	for r in "${RUNS[@]}"; do
		read -r ui project _ _ <<<"$r"
		teardown "$ui" "$project"
	done
	rm -rf -- "${TMP:?}"
	if [ "$status" -eq 0 ]; then echo "e2e: PASS"; else echo "e2e: FAIL (exit $status)" >&2; fi
	exit "$status"
}
trap cleanup EXIT

step() { printf '\n==> [%s] %s\n' "$UI" "$*"; }

# contains fails unless body holds s; what names the body in the message.
contains() {
	local body=$1 s=$2 what=$3
	if ! grep -qF -- "$s" <<<"$body"; then
		echo "e2e: $what lacks $s" >&2
		return 1
	fi
}

# run_ui runs the whole flow for one UI in a subshell, so its cd, exports and
# EXIT trap stay its own. Call it as a plain statement: under if, || or && the
# shell turns errexit off inside it.
run_ui() (
	UI=$1
	PROJECT=$2
	export DB_PORT=$3
	SERVE_ADDR=$4
	export DATABASE_URL="postgres://postgres:postgres@localhost:${DB_PORT}/app?sslmode=disable"
	export TEST_DATABASE_URL="postgres://postgres:postgres@localhost:${DB_PORT}/app_test?sslmode=disable"
	DIR="$TMP/$UI"
	SHOP="$DIR/shop"
	IMAGE="$PROJECT-shop"
	mkdir -p "$DIR"
	trap 'teardown "$UI" "$PROJECT"' EXIT

	step "goknox new"
	"$TMP/goknox" new "$SHOP" --module example.com/shop --name "$NAME" --ui "$UI" --proxy caddy --deploy hetzner

	step "no leftover \"app/ imports"
	if grep -rn '"app/' "$SHOP" --include='*.go' --include='*.templ'; then
		echo 'e2e: generated project still imports "app/..."' >&2
		exit 1
	fi

	if [ "$UI" = inertia ]; then
		step "no templ page views"
		for d in views/pages views/layouts views/components; do
			if [ -e "$SHOP/$d" ]; then
				echo "e2e: the Inertia app still has $d" >&2
				exit 1
			fi
		done
	fi

	cd "$SHOP"
	cp .env.example .env

	step "compose reads APP_NAME back; no shared image tag"
	docker compose -p "$PROJECT" config --format json | grep -F '"APP_NAME": "My \"Shop\""'
	if grep -qx 'app\(:latest\)\{0,1\}' <<<"$(docker compose -p "$PROJECT" config --images)"; then
		echo 'e2e: compose still uses a fixed "app" image' >&2
		exit 1
	fi
	grep -F '"name": "my-shop"' package.json

	step "start db (project $PROJECT, port $DB_PORT)"
	docker compose -p "$PROJECT" up -d --wait db

	step "templ generate"
	go tool templ generate

	if [ "$UI" = inertia ]; then
		# Mail templates and the Vite tags stay templ; nothing else may use it.
		step "templ only in views/mail and internal/vite"
		found=$(grep -rl --include='*.go' --exclude-dir=node_modules 'github.com/a-h/templ' . |
			grep -vE '^\./(views/mail|internal/vite)/' || true)
		if [ -n "$found" ]; then
			printf 'e2e: the Inertia app imports github.com/a-h/templ outside views/mail and internal/vite:\n%s\n' "$found" >&2
			exit 1
		fi
	fi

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

	step "serve: /up, /login and APP_NAME round trip through .env"
	go build -o "$DIR/app" .
	APP_ADDR="$SERVE_ADDR" "$DIR/app" serve &
	echo $! >"$DIR/server.pid"
	for _ in $(seq 1 50); do
		curl -fsS "http://$SERVE_ADDR/up" >/dev/null 2>&1 && break
		sleep 0.2
	done
	curl -fsS "http://$SERVE_ADDR/up"
	curl -fsS "http://$SERVE_ADDR/api/version" | grep -F '"app":"My \"Shop\""'
	login=$(curl -fsS "http://$SERVE_ADDR/login")
	if [ "$UI" = inertia ]; then
		# Inertia 3: the page object in a data-page script, then the mount point.
		contains "$login" '<script data-page="app"' "GET /login"
		contains "$login" '"component":"Auth/Login"' "GET /login"
		contains "$login" '<div id="app">' "GET /login"
	else
		contains "$login" 'action="/login"' "GET /login"
	fi
	kill "$(cat "$DIR/server.pid")"
	wait 2>/dev/null || true
	rm -f "$DIR/server.pid"

	step "docker build"
	docker build -t "$IMAGE" .

	step "ok"
)

UI=goknox
step "build goknox"
go build -o "$TMP/goknox" ./cmd/goknox

for r in "${RUNS[@]}"; do
	read -r ui project port addr <<<"$r"
	run_ui "$ui" "$project" "$port" "$addr"
done
