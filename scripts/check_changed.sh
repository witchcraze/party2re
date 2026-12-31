#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

select_packages() {
    local base changed
    base=$(git merge-base origin/main HEAD) || return 1
    changed=$(git diff --name-only --no-renames "$base" && git ls-files --others --exclude-standard) || return 1
    printf '%s\n' "$changed" | go run ./scripts/changedpkgs
}

if ! packages=$(select_packages); then
    echo "==> [check-changed] Full suite: could not determine the changes against origin/main." >&2
    packages=./...
fi

echo "==> [check-changed] Selected packages:"
printf '    %s\n' ${packages:-"(none)"}

echo "==> [check-changed] Ensuring services are healthy and migrations are applied..."
. "${ROOT_DIR}/scripts/test_services.sh"
PARTY2_DB_DSN="party2:party2@tcp(127.0.0.1:${TEST_DB_PORT})/party2" go run ./scripts/migrate

# internal/architecture and internal/core read source across packages, which import data cannot reveal.
timeout="${TEST_TIMEOUT-30m}"
PARTY2_DB_DSN="party2:party2@tcp(127.0.0.1:${TEST_DB_PORT})/party2?parseTime=true&readTimeout=60s&innodb_lock_wait_timeout=50" \
PARTY2_TEST_DB_ADMIN_DSN="root:root@tcp(127.0.0.1:${TEST_DB_PORT})/?parseTime=true&readTimeout=60s&innodb_lock_wait_timeout=50" \
PARTY2_VALKEY_ADDR="127.0.0.1:${TEST_VALKEY_PORT}" \
go test ${timeout:+-timeout="$timeout"} -count=1 ./internal/architecture ./internal/core $packages

echo "==> [check-changed] Selected tests passed. CI runs the full suite."
