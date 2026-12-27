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

"Idle timeout" is `PARTY2_ROOM_IDLE_SECONDS` (default 30 minutes). "Room safety
expiry" is that timeout plus 90 minutes, so a delayed sweep still finds the room.
A new Cache row must meet the [adoption criteria](../development/testing.md#71-valkey-cache-adoption).

| Key | Tier | Owner | Lifetime | Notes |
| :--- | :--- | :--- | :--- | :--- |
| `party2:playercontext:navigation:<character_id>` | Master | `internal/playercontext` | 7 days, renewed only by navigation writes | Facility, subject and page selection; a missing one means town. |
| `party2:session:<token>` | Master | `internal/player` | Fixed at login, normally 7 days | Also removed on logout, ban, account deletion, or another session's password change. |
| `party2:player:sessions:<player_id>` | Master | `internal/player` | Each field expires with its token | Finds sessions for account-wide cleanup. |
| `party2:maintenance:status` | Cache | `internal/maintenance` | 30 seconds | MariaDB's `system_maintenance` is authoritative. |
| `party2:scheduled:pending` | Master | `internal/scheduling` | None | [Scheduled work lifecycle](#scheduled-work-lifecycle). |
| `party2:scheduled:action:<id>` | Master | `internal/scheduling` | None while unfinished, then normally 24 hours | |
| `party2:scheduled:lock:<id>` | Coordination | `internal/scheduling` | 5-minute safety TTL | Removed by finalization. |
| `party2:scheduled:actor:<actor_id>` | Master | `internal/scheduling` | Membership ends at finalization | Finds unfinished work for an actor. |
| `party2:ratelimit:<key>` | Coordination | `internal/ratelimit` | The rate limit window | |
| `party2:ranking:snapshot:<category>`<br>`party2:ranking:snapshot:pair:<leader>:<dependent>` | Cache | `internal/ranking` | 5 minutes | Rebuilt from MariaDB's `ranking_snapshots`; an older snapshot never replaces a newer one. A board and the one that excludes its leaders share a key so that both come from one publication. |
| `party2:party:lobby:<party_id>` | Master | `internal/party` | Room safety expiry | [Waiting lobby lifecycle](transient-run-state.md#party-waiting-lobbies). |
| `party2:party:character:<character_id>` | Master | `internal/party` | Room safety expiry, renewed with the lobby | |
| `party2:party:replay:{<party_id>}:scenes` | Master | `internal/replay` | Room safety expiry, refreshed on append | [Pre-run Replay scenes](../design/replay.md#capture-and-display-projection), [limited by count](../design/replay.md#ordering-and-limits). |
| `party2:pvp:room:<room_id>`<br>`party2:pvp:character:<character_id>` | Master | `internal/pvp` | Idle timeout from the last room activity | Deleted when the first `かいし` hands the match to the SQL run host. SQL participation claims own financial admission. |
| `party2:gvg:room:<room_id>`<br>`party2:gvg:character:<character_id>` | Master | `internal/gvg` | Room safety expiry from the last room activity | Deleted by the same handoff. [GvG admission and departure](transient-run-state.md#gvg-lobby-publication). |
| `party2:gvg:kick:<room_id>:<character_id>` | Master | `internal/gvg` | Room safety expiry from the kick | Replayable kick outcome and the once-only claim on its log rows. |
| `party2:casino:room:<room_id>` | Master | `internal/casino` | Room safety expiry, refreshed on activity | Outlasts the idle timeout so that the sleep sweep still finds the roster. |
| `party2:casino:character:<character_id>` | Master | `internal/casino` | Idle timeout, refreshed on activity | Participants and spectators. [Casino publication](transient-run-state.md#casino-financial-and-departure-publication). |
| `party2:party:lobbies`<br>`party2:pvp:rooms:active`<br>`party2:gvg:rooms:active`<br>`party2:casino:rooms:active` | Master | The namespace's package | None; entries go with the room or by the idle sweep | [Quest discovery](transient-run-state.md#ephemeral-lobbies-and-casino-rooms) and the idle sweep. |
| `party2:party:lock:adventure:<party_id>`<br>`party2:pvp:lock:room:<room_id>`<br>`party2:gvg:lock:room:<room_id>`<br>`party2:casino:lock:room:<room_id>`<br>`party2:casino:lock:character:<character_id>` | Coordination | The namespace's package | 10-second safety TTL | Room writers and the idle sweep share the room lock. The Casino character lock serializes admission across rooms: take the destination room first, and no other room while holding it. |
| `party2:timer:<category>:<id>` | Master | `internal/core/timer` | Set by category, or explicit release | [Action wait](place-log.md#action-wait), sleep, pending Wake, house leases, the 10-second quest-name creation lock and once-dungeon quota (no TTL; cleared by Home Sleep or account deletion). MariaDB's `characters.pending_wake` owns the Wake obligation. |
| `party2:timer:waking:<character_id>` | Coordination | `internal/home` | 30-second safety TTL, renewed during Home Sleep and Wake | Serializes sleep publication and recovery per character. |
| `party2:placelog:<kind>:<id>` | Master | `internal/placelog` | `PARTY2_PLACE_LOG_TTL_HOURS` (default 7 days), refreshed on append | Newest `PARTY2_PLACE_LOG_LIMIT` rows (default 30). Display only; loss is accepted. [Place log](place-log.md). |
| `party2:placemember:{<kind>:<id>}:joined` / `:expiry` / `:profile` / `:token`<br>`party2:placemember:character:<character_id>` | Master | `internal/placelog` | `PARTY2_PLACE_MEMBER_SECONDS` + 1 day, renewed on refresh | Expired rows stay until the next refresh because the [Event Plaza](../design/eventplaza.md#merchant) counts them. Display only; loss is accepted. [Members](place-log.md#members). |
| `party2:costume:active:<character_id>` | Master | `internal/costume` | None; cleared on sleep recovery, job change or account deletion | |
| `party2:eventplaza:presence` | Master | `internal/eventplaza` | None; each plaza visit removes old entries | Sealing crowd and the merchant's row only. [Event Plaza](../design/eventplaza.md). |

## Scheduled work lifecycle

- **Discovery.** Registration indexes actor-owned work before enqueueing it.
  The actor Set supports read-only discovery of Pending and Processing work,
  including overdue actions. It skips missing or terminal records and propagates
  invalid payloads and storage errors. The separate worker lock coordinates dispatch.
- **Processing.** An unfinished payload stays discoverable by actor even when
  separated from the execution queue. Lock expiry leaves the feature outcome
  uncertain, so Processing requires owner reconciliation.
- **Terminal recovery.** Persist the outcome and restore queue discovery before
  destructive cleanup. Keep the original retention deadline across retries.
  The worker finalizes queued terminal records without redispatching the feature
  handler. Write failures stop dependent cleanup. Feature owners reconcile
  cross-store outcomes.
