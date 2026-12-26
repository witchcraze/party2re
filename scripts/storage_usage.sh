#!/usr/bin/env bash
# Read-only storage totals of the Compose stack, and the change between two saved results.
# Usage: storage_usage.sh > before.tsv; storage_usage.sh compare before.tsv after.tsv
set -euo pipefail

if [ "${1:-}" = "compare" ]; then
    [ "$#" -eq 3 ] || { echo "Usage: $0 compare <before.tsv> <after.tsv>" >&2; exit 2; }
    exec awk -F '\t' '
        NR == FNR { before[$1] = $2; next }
        { after[$1] = $2; order[++n] = $1 }
        END {
            days = (after["time"] - before["time"]) / 86400
            if (days <= 0) { print "ERROR: the second file must be newer than the first" > "/dev/stderr"; exit 1 }
            printf "metric\tbefore\tafter\tchange\tper_day\n"
            for (i = 1; i <= n; i++) {
                m = order[i]
                if (m == "time") continue
                if (!(m in before)) { printf "%s\t-\t%.0f\t-\t-\n", m, after[m]; continue }
                d = after[m] - before[m]
                printf "%s\t%.0f\t%.0f\t%.0f\t%.0f\n", m, before[m], after[m], d, d / days
            }
            for (m in before) if (!(m in after)) printf "%s\t%.0f\t-\t-\t-\n", m, before[m]
            split("mariadb valkey", stores, " ")
            for (i = 1; i <= 2; i++) {
                m = "disk." stores[i] ".free"
                if (!(m in before) || !(m in after)) continue
                used = before[m] - after[m]
                if (used > 0) printf "days_until_full.%s\t-\t%.0f\t-\t-\n", stores[i], after[m] / (used / days)
                else printf "days_until_full.%s\t-\tno growth\t-\t-\n", stores[i]
            }
        }' "$2" "$3"
fi

printf 'time\t%s\n' "$(date +%s)"

# information_schema only: no table is scanned. InnoDB updates these figures in the background.
docker compose exec -T mariadb sh -c \
    'exec mariadb -h 127.0.0.1 -u "$MARIADB_USER" -p"$MARIADB_PASSWORD" -N "$MARIADB_DATABASE"' <<'SQL'
SELECT 'sql.data', SUM(data_length) FROM information_schema.tables WHERE table_schema = DATABASE()
UNION ALL SELECT 'sql.index', SUM(index_length) FROM information_schema.tables WHERE table_schema = DATABASE()
UNION ALL SELECT 'sql.reusable', SUM(data_free) FROM information_schema.tables WHERE table_schema = DATABASE();
SELECT CONCAT('table.', table_name, m.suffix),
       CASE m.suffix WHEN '.data' THEN data_length WHEN '.index' THEN index_length ELSE table_rows END
FROM information_schema.tables
JOIN (SELECT '.data' AS suffix UNION ALL SELECT '.index' UNION ALL SELECT '.rows') m
WHERE table_schema = DATABASE() AND table_type = 'BASE TABLE'
ORDER BY table_name, m.suffix;
SQL

docker compose exec -T valkey sh -c 'valkey-cli info memory; valkey-cli info persistence' | tr -d '\r' |
    awk -F : '$1 ~ /^(used_memory|used_memory_rss|used_memory_peak|aof_current_size|aof_base_size)$/ { printf "valkey.%s\t%s\n", $1, $2 }'

docker compose exec -T mariadb sh -c 'du -sk /var/lib/mysql; df -Pk /var/lib/mysql' |
    awk 'NR == 1 { printf "disk.mariadb.used\t%.0f\n", $1 * 1024 } NR == 3 { printf "disk.mariadb.free\t%.0f\n", $4 * 1024 }'
docker compose exec -T valkey sh -c 'du -sk /data; df -Pk /data; stat -c %s /data/dump.rdb 2>/dev/null || echo 0' |
    awk 'NR == 1 { printf "disk.valkey.used\t%.0f\n", $1 * 1024 } NR == 3 { printf "disk.valkey.free\t%.0f\n", $4 * 1024 } NR == 4 { printf "valkey.rdb\t%s\n", $1 }'
