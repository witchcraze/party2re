# Valkey Keyspace and Lifetimes

This inventory describes current storage names and lifetimes. Mandatory rules
are in [05-database-and-caching.md](../../.agents/rules/05-database-and-caching.md).
Storage choices do not define game behavior; legacy Party2 remains authoritative.

## Naming and Cluster Hash Tag

Keys use `party2:<namespace>:<entity>[:<identifier>]`; identifiers can contain
UUID punctuation and hash tags. Production namespaces are registered in
[the Valkey linter](../../internal/architecture/valkey_lint_test.go) under
`validProdNamespaces`. Tests can use `party2:test:`.

Multi-key scripts require a common Hash Tag for a clustered deployment.
Existing Party lobby and Home Wake claim scripts use untagged keys in the
standalone deployment and would require co-location for Cluster.

## Current key inventory

| Key Pattern / Template | Storage Tier | Data Type | Expiration Policy (TTL) | Value / Serialization Format | Owner Module | Mutating Operations & Invalidation Hooks |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| `party2:playercontext:navigation:<character_id>` | Valkey Master | `String` | 7 days (`604800s`), renewed only by navigation writes | JSON (ephemeral navigation selection) | `internal/playercontext` | Ephemeral primary interaction state (no SQL table); missing or expired selection defaults to town without writing, last write wins, and authoritative room/run/sleep keys stay separate. |
| `party2:session:<token>` | Valkey Master | String | Fixed at login, normally 7 days | Session JSON | `internal/player` | Removed on logout, ban, or account deletion. |
| `party2:player:sessions:<player_id>` | Valkey Master | Sorted set | Retained through the longest indexed token lifetime | Tokens scored by expiry | `internal/player` | Discovers sessions for account-wide cleanup. |
| `party2:maintenance:status` | SQL-backed projection | `String` | None (Persistent / Admin managed) | JSON | `internal/maintenance` | Backed by `system_maintenance` in MariaDB. |
| `party2:scheduled:pending` | Valkey Master | Sorted set | No TTL | Action IDs scored by execution time | `internal/scheduling` | [Scheduled work lifecycle](#scheduled-work-lifecycle). |
| `party2:scheduled:action:<id>` | Valkey Master | String | No TTL while unfinished. Normally retained 24 hours after completion or failure. Cancellation deletes it. | Scheduled action payload | `internal/scheduling` | |
| `party2:scheduled:lock:<id>` | Distributed coordination | String | 5-minute safety TTL | Worker lock flag | `internal/scheduling` | Removed by finalization or cancellation. |
| `party2:scheduled:actor:<actor_id>` | Valkey Master | Set | Membership removed at finalization. Cancellation deletes the index. | Scheduled action IDs | `internal/scheduling` | Discovers unfinished work for an actor. |
| `party2:ratelimit:<key>` | Distributed Coordination | `String` (Atomic Int) | Window duration (e.g. 60s or 900s) | Integer counter | `internal/ratelimit` | Windowed counter; expires at the end of the window. |
| `party2:ranking:snapshot:<category>` (standalone)<br>`party2:ranking:snapshot:pair:<leader>:<dependent>` (exclusion pairs: `pvp_victory:monster_kills`, `mao_count:hero_count`) | Valkey Cache | `String` | 5 minutes (`300s`) | JSON (UTC timestamp + snapshot or exclusion pair) | `internal/ranking` | Refresh overwrites same/newer or invalid entries; SQL-fallback backfill writes only when absent, strictly older, invalid, or matching the observed rejected payload. Rebuilt from MariaDB `ranking_snapshots` (full pair together). |
| `party2:party:lobby:<party_id>` | Valkey Master | String | 2-hour safety TTL | Lobby, roster and timeout state | `internal/party` | [Waiting lobby lifecycle](transient-run-state.md#party-waiting-lobbies). |
| `party2:party:lobbies` | Valkey Master | Sorted set | Removed with the lobby or by the sweep after safety expiry | Lobby ID scored by next sweep eligibility | `internal/party` | Index for the sweep and recruiting list. |
| `party2:party:character:<character_id>` | Valkey Master | String | 2-hour safety TTL | Party ID | `internal/party` | Lobby writes renew safety TTLs together. Cleanup preserves mappings to other lobbies. |
| `party2:party:lock:adventure:<party_id>` | Valkey Master | String | 10-second safety TTL | Lock token | `internal/party` | Lobby writers and the sweep share this lock. |
| `party2:party:replay:{<party_id>}:scenes` / `:bytes` | Valkey Master | `List` / `String` (Int) | 2-hour safety TTL, refreshed on append | Staged pre-run scene JSON rows (oldest first) and accumulated UTF-8 byte counter (2,097,152-byte budget) | `internal/replay` | Waiting Adventure party lobby pre-run Replay scenes; adopted into SQL at run start, copied on waiting-lobby leave, and deleted on handoff or lobby disposal. |
| `party2:timer:<category>:<id>` | Valkey Master | String | Category-specific TTL (365 days for `asleep`) or explicit release | Flag or lock token | `internal/core/timer` | [Action wait](place-log.md#action-wait), sleep, pending Wake, house leases and once-dungeon quota. Home sleep and room timeouts record `characters.pending_wake` in MariaDB. |
| `party2:placelog:<kind>:<id>` | Valkey Master | `List` | Idle TTL (`PARTY2_PLACE_LOG_TTL_HOURS`, default 7 days), refreshed on append | JSON rows, newest first, capped (`PARTY2_PLACE_LOG_LIMIT`, default 30) | `internal/placelog` | Display-only place log; loss on Valkey failure is accepted. Contract: [place log](place-log.md). |
| `party2:placemember:{<kind>:<id>}:joined` / `:expiry` / `:profile` / `:token`; `party2:placemember:character:<character_id>` | Valkey Master | `ZSet` (arrival) / `ZSet` (expiry) / `Hash` (appearance JSON) / `Hash` (ownership token); `String` (current place + token) | `PARTY2_PLACE_MEMBER_SECONDS` + 1 day, renewed on refresh; expired rows stay until the next refresh because the [Event Plaza](../design/eventplaza.md#merchant) counts them | Per-place member list | `internal/placelog` | Token-checked cleanup preserves newer refreshes; display-only, loss accepted. Contract: [members](place-log.md#members). |
| `party2:timer:waking:<character_id>` | Distributed coordination | String | 30-second safety TTL, renewed during Home Sleep and Wake | Lock token | `internal/home` | Serializes per-character sleep publication and recovery. Claim-bound writes and cleanup verify the owner token before changing state. |
| `party2:costume:active:<character_id>` | Valkey Master | `String` | None (cleared on sleep recovery or job change) | JSON | `internal/costume` | Cleared on sleep recovery or job change; Home, Job, and Celestial Wish resets undo on root-transaction rollback under the character lock. |
| `party2:pvp:room:<room_id>` | Valkey Master | `String` | 30 minutes (`1800s`) from `last_activity_at` (joins/retries use remaining TTL, minimum `1s` through the inclusive `1800s` boundary) | JSON | `internal/pvp` | Round-0 Colosseum lobby; the first `かいし` hands the match to the SQL run host and deletes it. |
| `party2:pvp:character:<character_id>` | Valkey Master | `String` | 30 minutes (`1800s`) from `last_activity_at`, refreshed alongside room-log activity (minimum `1s` through inclusive `1800s`) | Room ID (`string`) | `internal/pvp` | Live reverse mapping (room-ID-checked cleanup); SQL participation claims own financial admission. |
| `party2:pvp:rooms:active` | Valkey Master | `Sorted Set (ZSet)` | None (Dynamic index) | Member: `room_id`, Score: `LastActivityAt.Unix()` (fallback `UpdatedAt.Unix()`) | `internal/pvp` | [Quest discovery and pruning](transient-run-state.md#ephemeral-lobbies-and-casino-rooms). |
| `party2:pvp:lock:room:<room_id>` | Valkey Master | `String` | 10 seconds (`10s`) safety TTL | Lock token | `internal/pvp` | Distributed lock for Colosseum lobby mutations, the first `かいし` handoff, and idle sweeps (skips occupied locks). |
| `party2:gvg:room:<room_id>` | Valkey Master | `String` | 2 hours from the last room activity (safety expiry; the idle sweep removes it after 30 minutes) | JSON | `internal/gvg` | Round-0 guild battle lobby; the first `かいし` hands the match to the SQL run host and deletes it. |
| `party2:gvg:character:<character_id>` | Valkey Master | `String` | Same expiry as the room | Room ID | `internal/gvg` | [GvG admission and departure](transient-run-state.md#gvg-lobby-publication). |
| `party2:gvg:kick:<room_id>:<character_id>` | Valkey Master | `String` | 30 minutes from the original kick | JSON | `internal/gvg` | Leader's replayable kick outcome. See [GvG publication](transient-run-state.md#gvg-lobby-publication). |
| `party2:gvg:rooms:active` | Valkey Master | `Sorted Set (ZSet)` | None (Dynamic index) | Member: `room_id`, Score: `UpdatedAt.Unix()` | `internal/gvg` | [Quest discovery](transient-run-state.md#ephemeral-lobbies-and-casino-rooms) and the idle sweep. |
| `party2:gvg:lock:room:<room_id>` | Valkey Master | `String` | 10-second safety TTL | Lock token | `internal/gvg` | Token-checked lock serializing lobby mutations and the first `かいし` handoff. |
| `party2:eventplaza:presence` | Valkey Master | `Sorted Set (ZSet)` | None; cleaned up by each plaza visit, empty set deletes key | Member: `v1:<ordinal>:<name>`; Score: marker Unix seconds | `internal/eventplaza` | Sealing crowd and the merchant's row only; rewritten on visit and crowd append. See [Event Plaza](../design/eventplaza.md). |
| `party2:casino:room:<room_id>` | Valkey Master | `String` | 90-minute roster safety TTL, refreshed on activity | JSON (room, roster and turn state) | `internal/casino` | The room stops accepting actions after 30 idle minutes. The roster remains available to the sleep sweep. |
| `party2:casino:character:<character_id>` | Valkey Master | `String` | 30 minutes (`1800s`), refreshed on activity | Room ID (`string`) | `internal/casino` | Reverse discovery mapping for admitted participants and spectators; renewal never resurrects absent mappings and owned GETs do not repair them. See [Casino publication](transient-run-state.md#casino-financial-and-departure-publication). |
| `party2:casino:rooms:active` | Valkey Master | `Sorted Set (ZSet)` | None (Dynamic index) | Member: `room_id`, Score: `UpdatedAt.Unix()` | `internal/casino` | Read-only lobby discovery and scheduled expiry. The sweep rechecks the roster under the room lock and removes stale entries. |
| `party2:casino:lock:room:<room_id>` | Valkey Master | `String` | 10-second safety TTL | Lock token | `internal/casino` | Serializes turns and room member mutations. Acquisition uses the caller's deadline or a 5-second fallback. Reentrant within locked contexts. Release requires the owning token. |
| `party2:casino:lock:character:<character_id>` | Valkey Master | `String` | 10 seconds (`10s`) safety TTL | Lock token | `internal/casino` | Serializes create/join/spectate admission for one character across rooms (lock order: destination room then character; never acquires another room lock). Released on completion or cancellation, with TTL as crash cleanup. |

`party2:ranking:refresh` is a scheduled **action type**, not a separately stored
Valkey key.

## Scheduled work lifecycle

- **Discovery.** Registration indexes actor-owned work before enqueueing it.
  The actor Set supports read-only discovery of Pending and Processing work,
  including overdue actions. It skips missing or terminal records and propagates
  invalid payloads and storage errors. The separate worker lock coordinates dispatch.
- **Processing.** An unfinished payload stays discoverable by actor even when
  separated from the execution queue. Lock expiry leaves the feature outcome
  uncertain, so Processing requires owner reconciliation or explicit cancellation.
- **Terminal recovery.** Persist the outcome and restore queue discovery before
  destructive cleanup. Keep the original retention deadline across retries.
  The worker finalizes queued terminal records without redispatching the feature
  handler. Write failures stop dependent cleanup. Feature owners reconcile
  cross-store outcomes. Guild decay commits its
  [daily outcome](../design/guild.md#inactivity-and-point-decay) in MariaDB
  independently of delivery metadata.
- **Cancellation.** A partial cancellation preserves the actor index for retry.
  Rescue coordinates receipt revalidation through confirmation under the character
  lock to protect successor work. Its [committed deadline](../design/rescue-and-helper.md#emergency-rescue)
  governs recovery. Publishing that deadline preserves any longer or persistent sleep lock.

## Index lifetimes: TTL-Scored Sorted Set with Lazy Purging

Session tokens have independent expiry; their index scores are `ExpiresAt` and
reads/writes purge expired members with `ZREMRANGEBYSCORE`. Room indices can
instead score last activity and purge entries older than the owner's TTL.
Do not confuse these expiration indices with `party2:scheduled:pending`, whose
score is **execution time**, or with the unfinished-action actor Set. Purging
overdue scheduled work as if it expired would lose pending actions.
