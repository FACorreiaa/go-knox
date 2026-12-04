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

.PHONY: pack pack-check test ref-db ref-test ref-down e2e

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

# Test the reference app itself (needs Postgres, see ref-db above).
ref-test: ref-db
	cd $(REF) && go tool templ generate && \
		TEST_DATABASE_URL="$${TEST_DATABASE_URL:-$(REF_TEST_DATABASE_URL)}" go test -p 1 ./...

ref-down:
	cd $(REF) && DB_PORT=$(REF_DB_PORT) docker compose -p goknox-ref down -v

# Generate a project with the built CLI and build, migrate, seed, test and
# docker-build it. Uses DB_PORT=54339 and compose project goknox-e2e.
# pack-check first, so a local run never tests stale embedded archives.
e2e: pack-check
	scripts/e2e.sh
