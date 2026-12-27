#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

# The container expands its own credentials and database name, so COMPOSE_FILE can select any stack.
run_mariadb() {
    docker compose exec -T mariadb sh -c \
        'db=${1:-${MARIADB_DATABASE:-party2}}; shift; exec mariadb -h 127.0.0.1 -u "$MARIADB_USER" -p"$MARIADB_PASSWORD" "$db" "$@"' \
        sh "${PARTY2_DB_NAME:-}" "$@"
}

echo "==> Ensuring services are healthy..."
docker compose up -d --wait mariadb valkey

# Ensure schema_migrations table exists
run_mariadb -e \
    "CREATE TABLE IF NOT EXISTS schema_migrations (version VARCHAR(255) PRIMARY KEY, applied_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP);"

echo "==> Applying database migrations..."
for file in $(ls migrations/*.sql | sort); do
    version=$(basename "$file" .sql)
    raw_applied=$(run_mariadb -N -e "SELECT COUNT(1) FROM schema_migrations WHERE version = '$version';")
    applied=$(printf '%s' "$raw_applied" | tr -d '[:space:]')
    case "$applied" in
        0)
            echo "  -> Applying $file..."
            run_mariadb < "$file"
            run_mariadb -e "INSERT IGNORE INTO schema_migrations (version) VALUES ('$version');"
            ;;
        1)
            ;;
        *)
            echo "ERROR: Unexpected migration history count for '$version': '${raw_applied}'" >&2
            exit 1
            ;;
    esac
done
echo "==> All migrations are up to date."
