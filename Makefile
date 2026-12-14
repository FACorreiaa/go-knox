# goknox development targets. See README.md ("Developing goknox").
SHELL := bash
.SHELLFLAGS := -eu -o pipefail -c

REF := templates/templ
PACK := go run ./internal/pack/cmd -git

# ref-test database. If TEST_DATABASE_URL is set it is used as is and no
# container is started. Otherwise a Postgres already listening on
# localhost:$(REF_DB_PORT) is reused (e.g. a dev container), and if nothing
# listens there the template's compose db is started as project goknox-ref.
# Stop that one with `make ref-down`.
REF_DB_PORT ?= 54329
REF_TEST_DATABASE_URL = postgres://postgres:postgres@localhost:$(REF_DB_PORT)/app_test?sslmode=disable

.PHONY: pack pack-check test ref-db ref-test ref-down inertia-ref inertia-test e2e

# Regenerate the embedded archives from the git-tracked files in
# templates/templ and overlays (untracked, unignored files make it fail).
pack:
	go generate ./internal/assets/

# Fail if the committed archives' contents (names, modes, file hashes) differ
# from the git-tracked files in templates/templ and overlays. Compressed bytes
# are not compared: they depend on the Go version's compress/flate.
pack-check:
	$(PACK) -check -src $(REF) -out internal/assets/templ.tar.gz
	$(PACK) -check -src overlays -out internal/assets/overlays.tar.gz

test:
	go test ./...

ref-db:
	@if [ -n "$${TEST_DATABASE_URL:-}" ]; then \
		echo "ref-db: using TEST_DATABASE_URL"; \
	elif (exec 3<>/dev/tcp/127.0.0.1/$(REF_DB_PORT)) 2>/dev/null; then \
		echo "ref-db: reusing Postgres on localhost:$(REF_DB_PORT)"; \
	else \
		echo "ref-db: starting compose db (project goknox-ref) on localhost:$(REF_DB_PORT)"; \
		cd $(REF) && DB_PORT=$(REF_DB_PORT) docker compose -p goknox-ref up -d --wait db; \
	fi

# Test the reference app itself (needs Postgres, see ref-db above), with the
# race detector (it needs cgo, which the Go toolchain has on Linux and macOS).
ref-test: ref-db
	cd $(REF) && go tool templ generate && \
		TEST_DATABASE_URL="$${TEST_DATABASE_URL:-$(REF_TEST_DATABASE_URL)}" go test -race -p 1 ./...

# Materialise the reference app plus overlays/ui/inertia from the working tree
# (uncommitted edits included, no make pack needed) into $(INERTIA_DIR), with
# module and app name "app" like the reference app. Replaces $(INERTIA_DIR).
# Fails if overlays/ui/inertia does not exist.
INERTIA_DIR := build/inertia
# Extra materialize flags, e.g. make inertia-test INERTIA_FLAGS="-ssr -pwa".
INERTIA_FLAGS ?=

inertia-ref:
	go run ./internal/materialize -ui inertia $(INERTIA_FLAGS) -out $(INERTIA_DIR)

# Test the materialised Inertia app (needs Postgres, same rules as ref-test):
# npm ci, templ generate, vet, go mod tidy -diff, the version-parity check
# (every module templates/templ/go.mod requires is required at the same
# version), go test -race, tsc --noEmit, the JS unit tests (npm test) and vp build.
# INERTIA_SKIP_WEB=1 skips the frontend steps (npm ci, tsc, npm test,
# vp build) for a Go-only run.
inertia-test: ref-db inertia-ref
	@if [ "$${INERTIA_SKIP_WEB:-}" = 1 ]; then \
		echo "inertia-test: INERTIA_SKIP_WEB=1, skipping npm ci, tsc, npm test and vp build"; \
	else \
		cd $(INERTIA_DIR) && npm ci --no-audit --no-fund; \
	fi
	cd $(INERTIA_DIR) && go tool templ generate && go vet ./... && go mod tidy -diff
	go run ./internal/modparity $(REF)/go.mod $(INERTIA_DIR)/go.mod
	cd $(INERTIA_DIR) && \
		TEST_DATABASE_URL="$${TEST_DATABASE_URL:-$(REF_TEST_DATABASE_URL)}" go test -race -p 1 ./...
	@if [ "$${INERTIA_SKIP_WEB:-}" != 1 ]; then \
		cd $(INERTIA_DIR) && npx tsc --noEmit && npm test && npx vp build; \
	fi

ref-down:
	cd $(REF) && DB_PORT=$(REF_DB_PORT) docker compose -p goknox-ref down -v

# Generate a project with the built CLI, once per UI, and build, migrate,
# seed, test, serve and docker-build it: --ui templ as compose project
# goknox-e2e on DB_PORT=54339, then --ui inertia as goknox-e2e-inertia on
# 54349. pack-check first, so a local run never tests stale embedded archives.
e2e: pack-check
	scripts/e2e.sh
