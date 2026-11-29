# Valkey Keyspace and Lifetimes

This inventory describes current storage names and lifetimes. Mandatory rules
are in [05-database-and-caching.md](../../.agents/rules/05-database-and-caching.md).
Storage choices do not define game behavior; legacy Party2 remains authoritative.

## Storage authority

- MariaDB owns durable wealth, inventory, progression, and audit records.
- Valkey owns ephemeral sessions, lobbies, run buffers, locks, and scheduled work.
- Valkey caches SQL-backed maintenance state and JSON ranking snapshots.

A TTL or explicit cleanup lifecycle must be specified. Unfinished scheduled
work deliberately has no TTL; it remains Pending/Processing until terminal
processing or cancellation. Deadlines do not imply completion. Valkey loss is
not generally harmless: active sessions/work may be lost, and financial
settlement needs its own verified idempotency and recovery boundary.

## Naming and Cluster Hash Tag

Keys use `party2:<namespace>:<entity>[:<identifier>]`; identifiers can contain
UUID punctuation and hash tags. Production namespaces are registered in
[the Valkey linter](../../internal/architecture/valkey_lint_test.go) under
`validProdNamespaces`. Tests can use `party2:test:`.
The historical `party2:boss:` namespace remains registered in the linter but
does not imply a live shared-HP boss store.

Multi-key scripts require a common Hash Tag for a clustered deployment.
Dungeon uses `{char:<id>}`; Challenge canonical hashes use `{run:<id>}`. **Current Party lobby scripts use untagged
keys**; they run against the standalone deployment and do not establish cluster
readiness. Introducing Cluster requires resolving those multi-key placements.

## Current key inventory

| Key Pattern / Template | Storage Tier | Data Type | Expiration Policy (TTL) | Value / Serialization Format | Owner Module | Mutating Operations & Invalidation Hooks |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| `party2:playercontext:navigation:<character_id>` | Valkey Master | `String` | 7 days (`604800s`), renewed only by successful navigation writes | JSON (`Selection`: registered destination, typed subject, bounded offset/limit or Home mailbox cursor); no actor override or feature activity | `internal/playercontext` | `Load` (GET only), `Save` (one atomic SET EX 604800). Missing/expired selection defaults to town without writing. |
| `party2:session:<token>` | Valkey Master | `String` | 7 days (`604800s`), sliding or fixed | JSON (`PlayerSession`: `token`, `player_id`, `created_at`, `expires_at`) | `internal/player` | `CreateSession` (SET EX), `GetSession` (GET), `DeleteSession` (DEL), `DeleteSessionsByPlayerID` (bulk DEL). |
| `party2:player:sessions:<player_id>` | Valkey Master | `Sorted Set (ZSet)` | 7 days (`604800s`), refreshed on login | Member: session token, Score: `ExpiresAt.Unix()` (`float64`) | `internal/player` | `Save` (ZADD + EXPIRE + lazy ZREMRANGEBYSCORE), `FindByID` (lazy ZREMRANGEBYSCORE), `Revoke` (ZREM + lazy ZREMRANGEBYSCORE), `DeleteByPlayerID` (ZRANGE -> DEL tokens + DEL key). Automatic expiration score tracking eliminates stale token accumulation. |
| `party2:maintenance:status` | SQL-backed projection | `String` | None (Persistent / Admin managed) | JSON (`Status`: `enabled`, `message`, `estimated_end_time`, `updated_at`) | `internal/maintenance` | `SetStatus` (SET without TTL), `GetStatus` (GET with in-memory sync), admin endpoints (`POST/PUT /admin/maintenance`). Backed by `system_maintenance` MariaDB table. |
| `party2:scheduled:pending` | Valkey Master | Sorted set | No TTL | Action IDs scored by execution time | `internal/scheduling` | [Scheduled work lifecycle](#scheduled-work-lifecycle). |
| `party2:scheduled:action:<id>` | Valkey Master | String | No TTL while unfinished. Normally retained 24 hours after completion or failure. Cancellation deletes it. | Scheduled action payload | `internal/scheduling` | |
| `party2:scheduled:lock:<id>` | Distributed coordination | String | 5-minute safety TTL | Worker lock flag | `internal/scheduling` | Removed by finalization or cancellation. |
| `party2:scheduled:actor:<actor_id>` | Valkey Master | Set | Membership removed at finalization. Cancellation deletes the index. | Scheduled action IDs | `internal/scheduling` | Discovers unfinished work for an actor. |
| `party2:ratelimit:<key>` | Distributed Coordination | `String` (Atomic Int) | Window duration (e.g. 60s or 900s) | Integer counter | `internal/ratelimit` | `Allow` (`INCR` + conditional `EXPIRE` on count == 1). |
| `party2:ranking:snapshot:<category>` (standalone)<br>`party2:ranking:snapshot:pair:<leader>:<dependent>` (exclusion pairs: `pvp_victory:monster_kills`, `mao_count:hero_count`) | Valkey Cache | `String` | 5 minutes (`300s`) | JSON (`cachedEntry`: UTC timestamp + `RankingSnapshot` or `SnapshotPair`) | `internal/ranking` | `Set` / `SetPair` (`lua/set_snapshot.lua`: refresh overwrites same/newer or invalid entries; SQL-fallback backfill writes only when absent, invalid or strictly older), `Get` / `GetPair`, `Delete`. Rebuilt on miss from MariaDB `ranking_snapshots` (`GetAllSnapshots` for pairs). |
| `party2:party:lobby:<party_id>` | Valkey Master | String | 2-hour safety TTL | Lobby, roster and timeout state | `internal/party` | [Waiting lobby lifecycle](transient-run-state.md#party-waiting-lobbies). |
| `party2:party:lobbies` | Valkey Master | Sorted set | Removed with the lobby or by the sweep after safety expiry | Lobby ID scored by next sweep eligibility | `internal/party` | Index for the sweep and recruiting list. |
| `party2:party:character:<character_id>` | Valkey Master | String | 2-hour safety TTL | Party ID | `internal/party` | Lobby writes renew safety TTLs together. Cleanup preserves mappings to other lobbies. |
| `party2:party:lock:adventure:<party_id>` | Valkey Master | String | 10-second safety TTL | Lock token | `internal/party` | Lobby writers and the sweep share this lock. |
| `party2:timer:<category>:<id>` | Valkey Master | `String` | Dynamic (e.g. 60s–180s for sleep, 5d–20d for house estate lease, 365d for asleep cache; persistent without TTL when duration <= 0) | Flag (`"1"`) | `internal/core/timer` | `SetLock` (SET EX, SET without TTL when duration <= 0, or conditional `set_with_claim.lua` when `WithClaim` is present on context), `SetLockUntil` (SET PXAT), `ExtendLockUntil` (SET NX PXAT, PEXPIREAT GT), `ImposeLockUntil` (`impose_lock_until.lua`), `IsLocked` (EXISTS), `GetRemainingLock` (TTL), `ReleaseLock` (DEL), `ReleaseLockWithClaim` (`release_with_claim.lua`). Legacy action wait (`action_wait`, `PARTY2_ACTION_WAIT_SECONDS`, [place log](place-log.md#action-wait)), sleep locks, asleep cache (durable recovery backed by MariaDB `characters.pending_wake`, Issue #1118), and house estate lease cache. |
| `party2:placelog:<kind>:<id>` | Valkey Master | `List` | Idle TTL (`PARTY2_PLACE_LOG_TTL_HOURS`, default 7 days), refreshed on every append | JSON rows, newest first, capped (`PARTY2_PLACE_LOG_LIMIT`, default 30) | `internal/placelog` | `Append` (`lua/append.lua`: LPUSH + LTRIM + EXPIRE), `Read` (LRANGE, viewer-filtered). Display-only place log; loss on Valkey failure is accepted. Contract: [place log](place-log.md). |
| `party2:placemember:{<kind>:<id>}:joined` / `:expiry` / `:profile` / `:token`; `party2:placemember:character:<character_id>` | Valkey Master | `ZSet` (arrival) / `ZSet` (expiry) / `Hash` (appearance JSON) / `Hash` (ownership token); `String` (current place + token) | Member TTL + 1 s (`PARTY2_PLACE_MEMBER_SECONDS` + 1 s, default 301 s so keys survive the inclusive 300 s boundary), refreshed on every refresh | Per-place member list | `internal/placelog` | `Refresh` (`lua/refresh_member.lua` purges a bounded expired batch before listing), `Leave`, `Read` (never writes). Cleanup (`lua/remove_member.lua`) verifies the superseded token before deleting so delayed removals never erase a newer refresh. Display-only; loss is accepted. Contract: [members](place-log.md#members). |
| `party2:timer:waking:<character_id>` | Distributed Coordination | `String` | 30 seconds (`30s`) safety TTL, actively renewed | Lock token (`id.New()`) | `internal/home` | Distributed exclusive lock serializing concurrent Sleep and Wake cycle transitions per character and protecting against double-recovery and successor cycle corruption (Issue #1118, Issue #1228, Issue #1450). Acquired via `TryLockWithToken` (`SET NX EX 30`), kept alive during both `Sleep` and `Wake` via periodic background heartbeat (`RenewLock` Lua script verifying token match and persisting lock when duration <= 0), and released via atomic `ReleaseLockWithToken` Lua script ensuring only the owning token can renew or release it. Conditional timer/quota write and cleanup operations (`SetLock` with `WithClaim` via `set_with_claim.lua`, `ResetDungeonOnceWithClaim`, `ReleaseLockWithClaim` via `release_with_claim.lua`) atomically verify the waking token before writing or deleting target locks and quotas, eliminating TOCTOU races across both forward paths and `Sleep` rollback. If claim ownership is lost, execution and stale rollback abort without modifying successor claims, quotas, locks, or SQL `pending_wake`. |
| `party2:daily:<action>:<id>` | Valkey Master | `String` | Until next midnight JST (`EXAT` / seconds) | Date string or flag (`"1"`) | `internal/core/timer` | `ConsumeDailyQuota` (SET NX EX), `HasUsedDailyQuota` (EXISTS), `ResetDailyQuota` (DEL). Daily action and prayer quotas. |
| `party2:daily:costume:<character_id>` | Valkey Master | `String` | None (cleared on sleep recovery or job change; `daily` prefix retained from former TTL) | JSON (`ActiveCostume`) | `internal/costume` | `SaveActiveCostume` (SET), `GetActiveCostume` (GET), `ClearActiveCostume` / `ClearActiveCostumeWithClaim` (`DEL` / claim-checked Lua), `RestoreActiveCostume` (Lua: restore previous or `DEL` while stored value matches the undone write or reset). Active costume state cleared on sleep recovery or job change; Home item writes and Job / Celestial Wish resets run under the transaction's character lock and undo on root-transaction rollback before lock release. |
| `party2:pvp:room:<room_id>` | Valkey Master | `String` | 30 minutes (`1800s`) from `last_activity_at` (joins/retries use remaining TTL, minimum `1s` through the inclusive `1800s` boundary) | JSON (`RoomDetail` plus private persistence fields) | `internal/pvp` | `SaveRoom` (SET PX), `GetRoom`, `DeleteRoom`. Round-0 Colosseum lobby; the first `かいし` hands the match to the SQL run host and deletes it. |
| `party2:pvp:character:<character_id>` | Valkey Master | `String` | 30 minutes (`1800s`) from `last_activity_at`, refreshed alongside room-log activity (minimum `1s` through inclusive `1800s`) | Room ID (`string`) | `internal/pvp` | `SetCharacterRoom` (SET PX), `GetCharacterRoom`, `DeleteCharacterRoom` (room-ID-checked Lua DEL). SQL participation claims own financial admission; this is the live reverse mapping. |
| `party2:pvp:rooms:active` | Valkey Master | `Sorted Set (ZSet)` | None (Dynamic index) | Member: `room_id`, Score: `LastActivityAt.Unix()` (fallback `UpdatedAt.Unix()`) | `internal/pvp` | `SaveRoom` (ZADD), `DeleteRoom` (ZREM), `ListRooms` (ZREVRANGE + lazy strict `<` ZREMRANGEBYSCORE). Active Colosseum rooms list. |
| `party2:pvp:lock:room:<room_id>` | Valkey Master | `String` | 10 seconds (`10s`) safety TTL | Lock token (`id.New()`) | `internal/pvp` | Distributed lock for atomic Colosseum lobby mutations and the first `かいし` handoff (Issue #652). Acquired via `SET NX EX 10` with retry; released via atomic Lua script. |
| `party2:gvg:room:<room_id>` | Valkey Master | `String` | 30 minutes (`1800s`), refreshed on activity | JSON (`RoomDetail` plus private password hash) | `internal/gvg` | `SaveRoom` (SET EX), `GetRoom` (GET), `DeleteRoom` (DEL). |
| `party2:gvg:character:<character_id>` | Valkey Master | `String` | 30 minutes (`1800s`), refreshed on activity | Room ID (`string`) | `internal/gvg` | `SetCharacterRoom` (SET EX), `GetCharacterRoom` (GET), `DeleteCharacterRoom` (room-ID-checked Lua DEL). Single active GvG room check. |
| `party2:gvg:rooms:active` | Valkey Master | `Sorted Set (ZSet)` | None (Dynamic index) | Member: `room_id`, Score: `UpdatedAt.Unix()` | `internal/gvg` | `SaveRoom` (ZADD before room SET), `DeleteRoom` (ZREM), `ListRooms` (ZREVRANGE + lazy ZREMRANGEBYSCORE). Candidate index; missing room bodies are skipped without immediate ZREM to preserve concurrent publication. See [GvG publication](transient-run-state.md#gvg-reward-publication). |
| `party2:gvg:lock:room:<room_id>` | Valkey Master | `String` | 10 seconds (`10s`) safety TTL | Lock token (`id.New()`) | `internal/gvg` | Distributed lock for atomic GvG room member mutations and match round execution. Acquired via `SET NX EX 10` with retry; released via atomic Lua script. |
| `party2:eventplaza:presence` | Valkey Master | `Sorted Set (ZSet)` | None; removal on plaza observation, empty set deletes key | Member: versioned insertion ordinal + display identity; Score: presence/future marker Unix seconds | `internal/eventplaza` | `RecordPresence` updates a real visitor by display name, `AppendCrowd` appends duplicate-capable guest/prop records. `Observe` snapshots stored count, adds merchant when selected, then removes expired rows and later same-name rows (inclusive 300s grace). WATCH/MULTI/EXEC serializes read/modify/write; Go sorts/processes O(N log N) records, no Lua iteration. Rewriting removes the old sliding TTL; expired records must remain until the next snapshot, so heartbeats never shorten crowd retention. Old unique ZSet members migrate on access; ID-only members retain synthetic identities until cleanup because the previous format did not store names. See [Event Plaza](../design/eventplaza.md). |
| `party2:casino:room:<room_id>` | Valkey Master | `String` | 30 minutes (`1800s`), refreshed on activity | JSON (`CasinoRoomState`: room config, members, deck, turn, pot, status) | `internal/casino` | Candidate C standard pattern. Payload SET EX precedes active index update; partial progress survives index failure without rollback. |
| `party2:casino:character:<character_id>` | Valkey Master | `String` | 30 minutes (`1800s`), refreshed on activity | Room ID (`string`) | `internal/casino` | Reverse discovery mapping for admitted participants and spectators. Admission holds the destination room lock, then the character admission lock, from the membership check through publication, mapping claim and any roster rollback; a stale mapping cannot authorize two concurrent admissions even when its room ID is reused. Renewal/deletion conditionally affect only mappings still targeting the mutating room, and renewal never recreates an absent mapping. Unreadable/blank values fail rather than reporting absence; owned GET observations do not repair mappings. |
| `party2:casino:rooms:active` | Valkey Master | `Sorted Set (ZSet)` | None (Dynamic index) | Member: `room_id`, Score: `UpdatedAt.Unix()` | `internal/casino` | Active casino rooms list for indexed discovery and lazy TTL pruning. Renewal write errors propagate; stale index is pruned by ListActiveRooms while room payload is preserved by locked expiry recheck. |
| `party2:casino:lock:room:<room_id>` | Valkey Master | `String` | 10 seconds (`10s`) safety TTL | Lock token (`id.New()`) | `internal/casino` | Distributed lock for atomic multiplayer turn serialization and room member mutations. Acquired via `SET NX EX 10` with 5s bounded acquisition budget; released via token-verified Lua script. Reentrant within locked contexts to prevent redundant lock re-acquisition for snapshot observation. |
| `party2:casino:lock:character:<character_id>` | Valkey Master | `String` | 10 seconds (`10s`) safety TTL | Lock token (`id.New()`) | `internal/casino` | Serializes create/join/spectate admission for one character across rooms using the room lock's bounded acquisition and token-verified release policy. Lock order is destination room then character; admission never acquires another room lock. Released on success, failure or cancellation, with TTL as crash cleanup. |

Dungeon and Challenge additionally use the hash-tagged state/reward keys in
[transient-run-state.md](transient-run-state.md), with 7200s sliding lifetimes.
`party2:ranking:refresh` is a scheduled **action type**, not a separately stored
Valkey key. The withdrawn Candidate E `party2:boss:` keys and `boss_damage`
script are documented only in [the historical note](transient-boss-hp.md).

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
  handler. Write failures stop dependent cleanup. Publication and cleanup use
  separate writes, so feature owners still need their own cross-store recovery.
- **Cancellation.** A partial cancellation preserves the actor index for retry.
  Rescue coordinates receipt revalidation through confirmation under the character
  lock to protect successor work. Its [committed deadline](../design/rescue-and-helper.md#emergency-rescue)
  governs recovery. Publishing that deadline preserves any longer or persistent sleep lock.

Lottery restores missing reservations from the current SQL round without replaying
committed prizes or notices.

## Approved navigation storage boundary

The [progressive observation/navigation contract](client-agent-api.md#approved-navigation-and-progressive-observation-contract)
approved in #1047 uses the existing Valkey deployment for ordinary facility,
subject and page selection. The repository is composed with the production
Valkey client and registered in the key inventory above. Saved identifiers are
at most 128 ASCII letters/digits/underscore/hyphen; the fixed record has one
subject and one page, with offset at most 1,000,000 and limit at most 100.
Home mailbox pages alternatively store a URL-safe base64 cursor (at most 512
characters, including the empty first-page token). No mailbox contents are stored.
The reader rejects malformed/unknown fields and records exceeding 2 KiB.

Use `party2:playercontext:navigation:<character_id>` as one bounded String record,
owned through the `playercontext` navigation repository. Its TTL is seven days
(`604800s`), renewed on successful navigation/selection writes, without renewal
or creation on GET. Selection is ephemeral primary interaction state, not a
SQL-backed cache; loss/expiry supplies the default town selection. Concurrent
navigation uses the last successful write. No new SQL table, arbitrary form
storage, history stack or distributed game-state revision is needed.

Room membership, active run buffers and sleep remain in their existing owning
keys. Observe these authoritative facts to compose active scenes; never duplicate
them in navigation or end/settle an activity because its selection key is absent.
Using a separate key separates ownership and lifetime within the same deployment;
it does not introduce another infrastructure service or cross-store transaction.

## Index lifetimes: TTL-Scored Sorted Set with Lazy Purging

Session tokens have independent expiry; their index scores are `ExpiresAt` and
reads/writes purge expired members with `ZREMRANGEBYSCORE`. Room indices can
instead score last activity and purge entries older than the owner's TTL.
Do not confuse these expiration indices with `party2:scheduled:pending`, whose
score is **execution time**, or with the unfinished-action actor Set. Purging
overdue scheduled work as if it expired would lose pending actions.

`WRONGTYPE` migration handling is owner-specific: the session adapter can
replace a legacy Set index and revoke its indexed tokens. This is not permission
to blindly delete arbitrary financial/session state on any type error.

Casino room persistence, secondary-sync boundaries (`party2:casino:rooms:active`
and `party2:casino:character:<character_id>`) and SQL-first departure recovery
belong to [transient run state](transient-run-state.md#casino-financial-and-departure-publication).

## Candidate D: In-Progress Run Buffers

Dungeon and Challenge provisional rewards use Valkey Hashes (including JSON item
arrays) with a 7200-second sliding lifetime; see
[transient run state](transient-run-state.md#candidate-d-in-progress-run-buffers)
for start, settlement and recovery boundaries. Matchmaking/invitation patterns
need an actual feature requirement before adding keys.

Dungeon additionally owns `party2:dungeon:{char:<member_id>}:member` (String, JSON
leader/run pair, **no TTL** so a follower reference does not expire while only
the leader's buffer is renewed; natural expiry or a failed start can leave at
most one inert reference).

### Challenge run identity target

Challenge live state uses `party2:challenge:{run:<session_id>}:session` and
`party2:challenge:{run:<session_id>}:rewards` (Hashes sharing `{run:<session_id>}`,
7200s sliding lifetime) plus per-actor `party2:challenge:{char:<character_id>}:member`
(String immutable session ID, **no TTL**). Terminal publication removes the live
body and ledger and retains only a revision fingerprint until the recorded deadline.
Admission claims, transition ordering and legacy migration belong to
[transient run state](transient-run-state.md#challenge-participant-exit-target).

## Mechanical verification

Run the Valkey lints in `internal/architecture` after editing the keyspace.
Key lifetimes, cluster colocation, crash recovery, and Lua execution cost need
their own verification. See the [project testing procedure](../development/testing.md).
