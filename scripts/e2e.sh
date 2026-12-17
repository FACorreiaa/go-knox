#!/usr/bin/env bash
# End-to-end check: build goknox, then for each run generate a project and
# build, migrate, seed, test, serve and docker-build it. The runs go one after
# the other, each in its own temp dir, compose project and Postgres host port,
# so none touches a dev database on 54329:
#
#   templ         --ui templ          goknox-e2e               port 54339, serves 127.0.0.1:18089
#   inertia       --ui inertia        goknox-e2e-inertia       port 54349, serves 127.0.0.1:18099
#   templ-pwa     --ui templ --pwa    goknox-e2e-templ-pwa     port 54359, serves 127.0.0.1:18109
#   inertia-full  --ui inertia --ssr --pwa
#                                     goknox-e2e-inertia-full  port 54369, serves 127.0.0.1:18119,
#                                     SSR container on 127.0.0.1:18714
#
# A run with --ssr also builds Dockerfile.ssr, runs the SSR server and checks
# that every page component renders on the server. A run with --pwa checks the
# manifest, the head tags and the service worker; a plain run checks that none
# of them is there.
#
# Each run's database, containers and images are removed when it ends, and
# again on exit, pass or fail.
#
# E2E_RUNS limits the check to the named runs (space-separated, e.g.
# E2E_RUNS="templ inertia-full"); CI runs each in its own job. Unset or empty
# runs all four. An unknown name fails before anything starts.
set -euo pipefail

cd "$(dirname "$0")/.."

# A name that needs quoting in .env and slugging for npm.
NAME='My "Shop"'

# run name, ui, extra goknox flags (comma-separated, - for none), compose
# project, Postgres host port, serve address.
RUNS=(
	"templ templ - goknox-e2e 54339 127.0.0.1:18089"
	"inertia inertia - goknox-e2e-inertia 54349 127.0.0.1:18099"
	"templ-pwa templ --pwa goknox-e2e-templ-pwa 54359 127.0.0.1:18109"
	"inertia-full inertia --ssr,--pwa goknox-e2e-inertia-full 54369 127.0.0.1:18119"
)

if [ -n "${E2E_RUNS:-}" ]; then
	selected=()
	for want in $E2E_RUNS; do
		found=
		for r in "${RUNS[@]}"; do
			if [ "${r%% *}" = "$want" ]; then selected+=("$r"); found=1; fi
		done
		if [ -z "$found" ]; then
			echo "e2e: unknown run '$want' in E2E_RUNS (runs: templ inertia templ-pwa inertia-full)" >&2
			exit 2
		fi
	done
	RUNS=("${selected[@]}")
fi

# The SSR container's host address, for runs with --ssr.
SSR_ADDR=127.0.0.1:18714

TMP="$(mktemp -d "${TMPDIR:-/tmp}/goknox-e2e.XXXXXX")"

# teardown stops what the run started: its server, its compose project, its
# SSR container and its images. It holds no state beyond the run's directory,
# so it is safe to call twice or for a run that never started.
teardown() {
	local run=$1 project=$2
	local dir="$TMP/$run"
	if [ -f "$dir/server.pid" ]; then
		kill "$(cat "$dir/server.pid")" 2>/dev/null || true
		rm -f "$dir/server.pid"
	fi
	if [ -f "$dir/shop/compose.yaml" ]; then
		(cd "$dir/shop" && docker compose -p "$project" down -v --remove-orphans >/dev/null 2>&1) || true
	fi
	docker rm -f "$project-ssr" >/dev/null 2>&1 || true
	docker image rm "$project-shop" >/dev/null 2>&1 || true
	docker image rm "$project-ssr" >/dev/null 2>&1 || true
}

cleanup() {
	status=$?
	for r in "${RUNS[@]}"; do
		read -r run _ _ project _ _ <<<"$r"
		teardown "$run" "$project"
	done
	rm -rf -- "${TMP:?}"
	if [ "$status" -eq 0 ]; then echo "e2e: PASS"; else echo "e2e: FAIL (exit $status)" >&2; fi
	exit "$status"
}
trap cleanup EXIT

step() { printf '\n==> [%s] %s\n' "$RUN" "$*"; }

# contains fails unless body holds s; what names the body in the message.
contains() {
	local body=$1 s=$2 what=$3
	if ! grep -qF -- "$s" <<<"$body"; then
		echo "e2e: $what lacks $s" >&2
		return 1
	fi
}

# has_component fails unless body is an Inertia page for component, in the
# page JSON as Go writes it ("Auth/Login") or as the SSR server does
# ("Auth\/Login").
has_component() {
	local body=$1 name=$2 what=$3
	if ! grep -qF -- "\"component\":\"$name\"" <<<"$body" &&
		! grep -qF -- "\"component\":\"${name//\//\\/}\"" <<<"$body"; then
		echo "e2e: $what is not the page $name" >&2
		return 1
	fi
}

# xsrf_post posts the JSON body to path on the running server with the
# cookie jar, as the Inertia client does: the XSRF-TOKEN cookie (set by an
# earlier GET with the same jar) sent back as X-XSRF-TOKEN. It prints the
# status code and never follows the redirect.
xsrf_post() {
	local jar=$1 path=$2 body=$3 token
	token=$(awk '$6 == "XSRF-TOKEN" { print $7 }' "$jar")
	if [ -z "$token" ]; then
		echo "e2e: no XSRF-TOKEN cookie in $jar before POST $path" >&2
		return 1
	fi
	curl -sS -o /dev/null -w '%{http_code}' -c "$jar" -b "$jar" \
		-H 'Content-Type: application/json' -H "X-XSRF-TOKEN: $token" \
		-d "$body" "http://$SERVE_ADDR$path"
}

# ssr_pages fetches, for every page component in resources/js/pages, a URL
# that renders it, and requires a server-rendered body for that component.
# Guest pages use a jar with no session; Dashboard logs in as the seeded
# user, Auth/VerifyEmail registers a fresh one. A component with no URL
# below fails the step, by name.
ssr_pages() {
	local guest="$DIR/guest.jar" seeded="$DIR/seeded.jar" fresh="$DIR/fresh.jar"
	local f name path jar body code missing="" bad="" checked=0
	rm -f "$guest" "$seeded" "$fresh"

	curl -sS -o /dev/null -c "$seeded" -b "$seeded" "http://$SERVE_ADDR/login"
	code=$(xsrf_post "$seeded" /login '{"email":"test@example.com","password":"password","remember":false}')
	echo "POST /login (seeded user): $code"
	curl -sS -o /dev/null -c "$fresh" -b "$fresh" "http://$SERVE_ADDR/register"
	code=$(xsrf_post "$fresh" /register '{"name":"E2E","email":"e2e-ssr@example.com","password":"e2e-password-123","password_confirmation":"e2e-password-123"}')
	echo "POST /register (fresh user): $code"

	while IFS= read -r f; do
		checked=$((checked + 1))
		name=${f#resources/js/pages/}
		name=${name%.tsx}
		jar=$guest
		case $name in
		Welcome) path=/ ;;
		Auth/Login) path=/login ;;
		Auth/Register) path=/register ;;
		Auth/ForgotPassword) path=/forgot-password ;;
		Auth/ResetPassword) path='/reset-password/e2e-unknown-token?email=nobody%40example.com' ;;
		Error) path=/e2e-no-such-page ;;
		Dashboard) path=/dashboard jar=$seeded ;;
		Auth/VerifyEmail) path=/verify-email jar=$fresh ;;
		*)
			missing="$missing $name"
			continue
			;;
		esac
		# No -f: Error is a 404 by design. No -L: a redirect must fail the check.
		body=$(curl -sS -c "$jar" -b "$jar" "http://$SERVE_ADDR$path")
		if ! has_component "$body" "$name" "GET $path" ||
			! contains "$body" 'data-server-rendered="true"' "GET $path ($name)"; then
			bad="$bad $name"
		else
			echo "SSR ok: $name ($path)"
		fi
	done < <(find resources/js/pages -name '*.tsx' ! -name '*.test.tsx' | sort)

	if [ "$checked" -eq 0 ]; then
		echo "e2e: ssr_pages checked no page components" >&2
		return 1
	fi
	if [ -n "$missing" ]; then
		echo "e2e: no URL for page component(s):$missing; add each to ssr_pages in scripts/e2e.sh" >&2
	fi
	if [ -n "$bad" ]; then
		echo "e2e: not rendered on the server:$bad" >&2
	fi
	[ -z "$missing$bad" ]
}

# run_ui runs the whole flow for one run in a subshell, so its cd, exports
# and EXIT trap stay its own. Call it as a plain statement: under if, || or &&
# the shell turns errexit off inside it.
run_ui() (
	RUN=$1
	UI=$2
	FLAGS=()
	[ "$3" = - ] || IFS=, read -r -a FLAGS <<<"$3"
	PROJECT=$4
	export DB_PORT=$5
	SERVE_ADDR=$6
	SSR=0
	case ",$3," in *,--ssr,*) SSR=1 ;; esac
	PWA=0
	case ",$3," in *,--pwa,*) PWA=1 ;; esac
	export DATABASE_URL="postgres://postgres:postgres@localhost:${DB_PORT}/app?sslmode=disable"
	export TEST_DATABASE_URL="postgres://postgres:postgres@localhost:${DB_PORT}/app_test?sslmode=disable"
	DIR="$TMP/$RUN"
	SHOP="$DIR/shop"
	IMAGE="$PROJECT-shop"
	SSR_IMAGE="$PROJECT-ssr"
	mkdir -p "$DIR"
	trap 'teardown "$RUN" "$PROJECT"' EXIT

	step "goknox new ${FLAGS[*]+"${FLAGS[*]}"}"
	"$TMP/goknox" new "$SHOP" --module example.com/shop --name "$NAME" --ui "$UI" ${FLAGS[@]+"${FLAGS[@]}"}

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

	step "compose with Caddy parses"
	docker compose -p "$PROJECT" -f compose.yaml -f compose.caddy.yaml config --services | grep -x caddy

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

	step "npm install, types:check, npm test, vp build"
	npm install --no-audit --no-fund
	npm run types:check
	npm test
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

	if [ "$SSR" = 1 ]; then
		step "tsc --noEmit (ssr.tsx included)"
		npx tsc --noEmit

		step "compose with compose.ssr.yaml has an ssr service"
		docker compose -p "$PROJECT" -f compose.yaml -f compose.ssr.yaml config --services | grep -x ssr

		step "docker build Dockerfile.ssr, run the SSR server on $SSR_ADDR"
		docker build -f Dockerfile.ssr -t "$SSR_IMAGE" .
		docker rm -f "$SSR_IMAGE" >/dev/null 2>&1 || true
		docker run -d --name "$SSR_IMAGE" -p "$SSR_ADDR:13714" "$SSR_IMAGE"
		for _ in $(seq 1 50); do
			curl -fsS "http://$SSR_ADDR/health" >/dev/null 2>&1 && break
			sleep 0.2
		done
		curl -fsS "http://$SSR_ADDR/health" | grep -F '"status":"OK"'
	fi

	step "serve: /up, /login and APP_NAME round trip through .env"
	go build -o "$DIR/app" .
	SSR_URL=""
	if [ "$SSR" = 1 ]; then SSR_URL="http://$SSR_ADDR"; fi
	INERTIA_SSR_URL="$SSR_URL" APP_ADDR="$SERVE_ADDR" "$DIR/app" serve &
	echo $! >"$DIR/server.pid"
	# Up to 30 s: a freshly built binary's first start can be slow on a busy
	# machine (it once printed nothing for 10 s right after the SSR image
	# build). Stops early if the server exits.
	up=
	for _ in $(seq 1 150); do
		if curl -fsS "http://$SERVE_ADDR/up" >/dev/null 2>&1; then up=1; break; fi
		kill -0 "$(cat "$DIR/server.pid")" 2>/dev/null || break
		sleep 0.2
	done
	if [ -z "$up" ]; then
		echo "e2e: the server on $SERVE_ADDR did not answer /up (exited, or not up after 30 s)" >&2
		exit 1
	fi
	curl -fsS "http://$SERVE_ADDR/api/version" | grep -F '"app":"My \"Shop\""'
	login=$(curl -fsS "http://$SERVE_ADDR/login")
	if [ "$SSR" = 1 ]; then
		# Rendered by the SSR server: the page script, then the form, in a
		# mount point the client hydrates.
		contains "$login" '<script data-page="app"' "GET /login"
		has_component "$login" Auth/Login "GET /login"
		contains "$login" 'data-server-rendered="true"' "GET /login"
		contains "$login" '<form' "GET /login"

		step "every page component renders on the server"
		ssr_pages
	elif [ "$UI" = inertia ]; then
		# Inertia 3: the page object in a data-page script, then the mount point.
		contains "$login" '<script data-page="app"' "GET /login"
		contains "$login" '"component":"Auth/Login"' "GET /login"
		contains "$login" '<div id="app">' "GET /login"
	else
		contains "$login" 'action="/login"' "GET /login"
	fi
	if [ "$PWA" = 1 ]; then
		step "pwa: manifest, head tags, service worker"
		contains "$(curl -fsS "http://$SERVE_ADDR/manifest.webmanifest")" '"name":"My \"Shop\""' "GET /manifest.webmanifest"
		contains "$login" 'rel="manifest"' "GET /login"
		asset=$(node -p 'Object.values(require("./public/build/manifest.json"))[0].file')
		sw=$(curl -fsS "http://$SERVE_ADDR/sw.js")
		contains "$sw" "/build/$asset" "GET /sw.js"
	else
		step "no pwa: no manifest link, no service worker"
		if grep -qF 'rel="manifest"' <<<"$login"; then
			echo 'e2e: GET /login has rel="manifest" without --pwa' >&2
			exit 1
		fi
		code=$(curl -sS -o /dev/null -w '%{http_code}' "http://$SERVE_ADDR/sw.js")
		if [ "$code" != 404 ]; then
			echo "e2e: GET /sw.js is $code without --pwa, want 404" >&2
			exit 1
		fi
	fi
	kill "$(cat "$DIR/server.pid")"
	wait 2>/dev/null || true
	rm -f "$DIR/server.pid"

	step "docker build"
	docker build -t "$IMAGE" .

	step "ok"
)

RUN=goknox
step "build goknox"
go build -o "$TMP/goknox" ./cmd/goknox

for r in "${RUNS[@]}"; do
	read -r run ui flags project port addr <<<"$r"
	run_ui "$run" "$ui" "$flags" "$project" "$port" "$addr"
done
