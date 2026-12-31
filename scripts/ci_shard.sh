#!/usr/bin/env bash
set -euo pipefail

# Deterministically partition Go packages across CI shards so heavy suites spread
# evenly while guaranteeing complete, duplicate-free coverage of `go list ./...`.
if [ "$#" -lt 2 ] || [ "$#" -gt 3 ]; then
    echo "Usage: $0 <shard-index> <shard-count> [--stdin]" >&2
    exit 2
fi

SHARD_INDEX="$1"
SHARD_COUNT="$2"
SOURCE_MODE="${3:-go-list}"

case "$SHARD_INDEX:$SHARD_COUNT" in
    *[!0-9:]*|:*)
        echo "Invalid shard arguments: index=$SHARD_INDEX count=$SHARD_COUNT" >&2
        exit 2
        ;;
esac
if [ "$SHARD_COUNT" -lt 1 ] || [ "$SHARD_INDEX" -lt 0 ] || [ "$SHARD_INDEX" -ge "$SHARD_COUNT" ]; then
    echo "Shard index out of range: index=$SHARD_INDEX count=$SHARD_COUNT" >&2
    exit 2
fi

if [ "$SOURCE_MODE" = "--stdin" ]; then
    RAW_PKGS=$(cat)
elif [ "$SOURCE_MODE" = "go-list" ]; then
    RAW_PKGS=$(go list ./...)
else
    echo "Unknown source mode: $SOURCE_MODE" >&2
    exit 2
fi

PKGS=$(printf '%s\n' "$RAW_PKGS" | awk 'NF > 0' | LC_ALL=C sort -u)
if [ -z "$PKGS" ]; then
    echo "No Go packages resolved for sharding" >&2
    exit 1
fi

# Measured CI package runtimes in seconds (descending); weighted LPT balances shards
# while remaining/new packages fall through to weight-1 assignment.
HEAVY_WEIGHTS="cmd/party2:64 internal/player:54 internal/architecture:35 internal/database:33 internal/adventure:33 internal/api/http:27 internal/guild:23 scripts:20 internal/dungeon:20 internal/gvg:19 internal/pvp:14 internal/party:13 internal/runhost:12 internal/casino:11 internal/boss:10 internal/home:10 internal/lottery:8 internal/contest:6 internal/depot:5 internal/core/player:5 internal/scheduling:4 internal/job:3 internal/core/skill:3 internal/placelog:3 internal/challenge:2"

printf '%s\n' "$PKGS" | awk -v shard="$SHARD_INDEX" -v count="$SHARD_COUNT" -v heavy="$HEAVY_WEIGHTS" '
function pick_shard(prefer_empty,    s, best) {
    best = 0
    for (s = 1; s < count; s++) {
        if (prefer_empty) {
            if ((pkg_count[s] == 0) && (pkg_count[best] > 0)) {
                best = s
                continue
            }
            if ((pkg_count[s] > 0) && (pkg_count[best] == 0)) {
                continue
            }
        }
        if (load[s] < load[best] || (load[s] == load[best] && pkg_count[s] < pkg_count[best])) {
            best = s
        }
    }
    return best
}
BEGIN {
    n = split(heavy, entries, " ")
    for (i = 1; i <= n; i++) {
        sep = index(entries[i], ":")
        h[i] = substr(entries[i], 1, sep - 1)
        w[i] = substr(entries[i], sep + 1) + 0
    }
    for (s = 0; s < count; s++) {
        load[s] = 0
        pkg_count[s] = 0
    }
}
{
    all[++total] = $0
    for (i = 1; i <= n; i++) {
        s = h[i]
        if ($0 == s || (length($0) > length(s) && substr($0, length($0) - length(s)) == "/" s)) {
            if (!($0 in is_heavy)) {
                assigned[i] = $0
                is_heavy[$0] = 1
            }
            break
        }
    }
}
END {
    for (i = 1; i <= n; i++) {
        if (i in assigned) {
            s = pick_shard(0)
            load[s] += w[i]
            pkg_count[s]++
            if (s == shard) {
                print assigned[i]
            }
        }
    }
    for (j = 1; j <= total; j++) {
        if (!(all[j] in is_heavy)) {
            s = pick_shard(1)
            load[s] += 1
            pkg_count[s]++
            if (s == shard) {
                print all[j]
            }
        }
    }
}
'
