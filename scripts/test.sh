#!/bin/bash
# Runs all Go tests against a throwaway Postgres container (podman or docker).
# Extra arguments go to "go test", e.g. scripts/test.sh -run TestLogin
set -euo pipefail
cd "$(dirname "$0")/../api-service"

engine=${CONTAINER_ENGINE:-$(command -v podman || command -v docker)} || {
    echo "podman or docker is required" >&2; exit 1; }

# Random free localhost port and unique container, so parallel runs do not clash
db=$("$engine" run -d --rm -p 127.0.0.1::5432 --tmpfs /var/lib/postgresql \
    -e POSTGRES_PASSWORD=test -e POSTGRES_DB=azlo_test docker.io/library/postgres:18-alpine)
trap '"$engine" rm -fv "$db" >/dev/null 2>&1 || true' EXIT

ready=
for _ in $(seq 60); do
    # Over TCP: the temporary server used during initialisation has no TCP listener
    if "$engine" exec "$db" pg_isready -h 127.0.0.1 -q 2>/dev/null; then ready=1; break; fi
    sleep 0.5
done
[ -n "$ready" ] || { echo "Postgres did not start" >&2; "$engine" logs "$db" >&2; exit 1; }

port=$("$engine" port "$db" 5432/tcp | head -1 | sed 's/.*://')
export TEST_DATABASE_URL="postgres://postgres:test@127.0.0.1:$port/azlo_test?sslmode=disable"
go vet ./...
go test -coverpkg=./internal/... -coverprofile=coverage.out ./internal/... "$@"
go tool cover -func=coverage.out | tail -1
