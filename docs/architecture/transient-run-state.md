# Transient Run and Session State

The legacy CGI owns turn, timeout, reward, and penalty rules. The storage policy
is in [the database rules](../../.agents/rules/05-database-and-caching.md).

## Ephemeral lobbies and Casino rooms

Valkey owns live Party, PvP and GvG lobbies and Casino rooms; durable
`casino_accounts` stays in SQL. See the [Valkey key inventory](valkey-keyspace.md#current-key-inventory)
for keys, lifetimes, and coordination locks. AOF `everysec` narrows but does not
eliminate Valkey loss, so each owner keeps its durable effects in SQL.

Quest skips missing Party, PvP and GvG lobbies and fails the scene read when
a lobby body is unreadable. An absent body never removes an index entry, which a
concurrent publication may have just written; each owner's idle sweep removes
stale entries.

### Quest names

**Decision (#4640):** a live quest of any kind holds its name by existing; no
store records a claim, because every exit, sweep and lost lobby would then have
to release or renew it. A creation takes a short Valkey lock on the name and
looks for it in the waiting lobbies, then in SQL. A handoff commits the run
before deleting its lobby, so that order never misses the quest. Casino rooms
have their own names.

### Party waiting lobbies

Waiting-lobby idle deadlines follow the
[room activity contract](../design/adventure.md#room-activity-contract).
**Decision (#2998):** `characters.pending_wake` owns a timed-out member's
[recovery](../design/home.md#5-resting--sleeping-sleepcgi-homecgi), so it survives
cache loss and restarts. Valkey freezes the roster and each deadline for retries.
Publishing unexpired sleep locks before SQL commit prevents early Wake.
The commit also starts run retention for the timeout marker, so it outlives
the lobby and retries only delete the Valkey copy. Losing that copy before
commit loses unapplied penalties.

Manual lobby writers publish the Valkey roster inside their SQL transaction, so
a rollback or unknown Valkey reply after publication leaves the published roster.
**Decision (#2855):** that window is accepted. A departed member loses only the
round-0 にげる update and Tavern fullness reset until a later exit, retries
cannot charge twice or cause a lockout, and a rolled-back creation keeps the
leader's daily-once quota rather than adding an exit-claim table or compensating
re-adds that could resurrect a lobby.

### PvP financial publication

SQL (`pvp_room_transitions` and `pvp_character_claims`) is the durable boundary
for lobby financial mutations, room activity, forfeiture, participation claims
and timeout sleep obligations.

Valkey publication runs after SQL commit; room mutations recover pending
publications under the room lock without repeating financial effects or
resurrecting expired rooms. Removed claims remain reserved until room,
reverse-mapping, and timeout sleep writes succeed. Valkey connectivity failures
propagate without settling or penalizing. A published room missing before
the idle timeout settles on leave as missing-room abandonment without refunding bets
or adding sleep; when `now` is past `last_activity_at` plus the timeout, cleanup commits
forfeiture, the SQL wake obligation, and each member's fixed sleep deadline from `last_gameplay_at`
before deleting Valkey keys and extending unexpired sleep locks (preserving longer sleep).
Home observes unacknowledged PvP timeout obligations so timer publication
failure cannot allow premature wake. Multi-instance room-lease guarantees remain
unresolved in [#1574](https://github.com/witchcraze/party2re/issues/1574).

### GvG lobby publication

GvG keeps waiting rosters in Valkey because its prize pool has no player buy-in.
Admission commits the roster, prize pool and exclusive character mapping together.
A rejected join can update the reward recipient without renewing the lobby.
The room and its mappings share one expiry. A mapping that names another room
wins over a stale roster, which drops that member without exit effects.

Roster writers reconcile committed exits and finish kicks before handoff. A
kick removes the member with its wait deadline; the mapping blocks readmission
until the wait is published.

Idle lobbies follow the [Party](#party-waiting-lobbies) deadline, retry evidence
and publication order. The sweep closes the room to other writers before applying
penalties. Each member's exit claim commits with the wake obligation, so a retry
cannot penalize a member who has already woken.

### Casino financial and departure publication

Indian Poker, HighLow and Doppel hold the room lock while staging SQL state and
publishing the Valkey payload `SET` before SQL commits; failures before payload
publication roll back SQL, while post-payload index/pointer sync failures let SQL
commit and return HTTP 500. This boundary handles confirmed failures without
crash-proof cross-store settlement or automatic wager replay; unknown `SET`
acknowledgements, commit/finalization failures and lost game state still require
separate settlement recovery.

**Departure recovery** commits the departure outcome and any fatigue or kick
wait to SQL before publishing room and timer state. Pending roster claims survive
Valkey loss, serialize with admission on character locks, and resume publication
under the room lock on commands and `POST /actions`; owned GETs leave pending
recovery to commands (`ErrDepartureRecovery`). Multi-instance room lease fencing
remains tracked in [#1574](https://github.com/witchcraze/party2re/issues/1574).

**Casino inactivity** belongs to the scheduled worker. Before deleting an idle
room, the sweep computes each non-spectator participant's sleep deadline from
`character_activity.last_gameplay_at`, matching quest/match rooms
(falling back to room action/join time when no gameplay save exists), locks them in
ascending character ID order inside a SQL transaction, records
`characters.pending_wake = true` (including participants whose sleep
has already elapsed), publishes any unexpired `CategorySleep` timer via
`ExtendLockUntil` while holding the row locks so a longer sleep wins and early
Wake stays blocked, and commits before removing the room. Failures before commit roll back `pending_wake` and retain the roster for
retry; if Valkey `DeleteRoom` fails after the SQL commit, a retry may re-set
`pending_wake` for an already-elapsed participant who woke in between (Casino
rooms have no SQL coordination row or exit-claim table).

## Run host: durable command boundary (#1325)

Legacy shares one battle/exit/reset engine (`_battle.cgi`/`_npc_action.cgi`)
keyed by `$m{lib}`, so the shared run
host owns enrolled execution while each room library supplies only its
`vs_*.cgi` rules and combat seams. Hosting other modes inside Adventure was
rejected (#2649).
Gameplay evidence remains in
[Adventure](../design/adventure.md#resumable-normal-run-transitions) and shared
effect state in [Battle](../design/battle.md#explicit-action-resumption-requirements).

### Authority and ownership

SQL holds immutable admission identity, versioned run/effect state, ordered
roster, actor/NPC timing, unique active enrollment, recipient entitlements and
actor-owned receipts without resurrecting SQL waiting lobbies.

Waiting lobbies keep private battle rows as members create or join. PvP's
durable publication carries them alongside the roster. The first PvP or GvG
`かいし` uses these rows with the current lobby colors and the usual round
reset. Party hands off before round 0 with its visitor and password settings
and any Challenge record.

The lobby lock and durable run identity serialize roster changes with the SQL
handoff even if the Valkey lease expires. PvP bet escrow moves in the same
transaction. After commit, retries use the saved run and finish lobby cleanup.
Active-run commands acquire no lobby lock.

PlayerContext reads SQL ownership through the public reader and fails closed on
read errors; private records never leak to another actor's combat projection.
Asset and live-state writers recheck SQL ownership after Rank 2 character locks
without acquiring a run lock after character locks, allowing only the already-serialized
run command and ordinary recipient inflows; character deletion cannot orphan an
enrolled actor.

### One command, one bounded SQL transaction

Under the run lock, a command verifies the actor and immutable input against any
retained receipt before checking current membership or version, then locks the
affected characters in sorted order before any asset writes (`05-database-and-caching.md`).
One ambient transaction commits run state, wallet/inventory/depot changes,
action-tail growth, finalized recipient earnings, chest delivery, history and
the presentation-neutral receipt together. Rejected commands change no durable
state or clocks; finalized recipient stock bypasses action-tail growth on
release, and exit never spends already-debited items or awards unopened chests.

### Individual settlement and recovery

Personal exit settles the departing member and releases enrollment. Leadership
follows roster order. Last exit clears active state unless a
[system-opened room](#system-opened-rooms) retains it, and receipts remain private
to their executing actor.

Room-log-equivalent activity follows the
[gameplay matrix](../design/adventure.md#room-activity-contract); GET, rejected
commands and receipt retries do not renew it. Idle cleanup is due strictly after
the idle timeout, preserves outstanding entitlements, and records each member's fixed
sleep deadline anchored to their persisted last gameplay save (`last_gameplay_at`, skipping timer projection when already elapsed and preserving longer sleep). Pending timer projection keeps
enrollment discoverable and entry-blocking until projected, and Home enforces SQL
sleep state before Wake.

The recipient ledger owns unpaid unconditional earnings after a disposed timeout
or a [room removal](#system-opened-rooms). A stock-releasing command settles
assets before locking and rechecking ledger rows in the same transaction so
retries credit each balance once.

Pre-commit failures roll back all effects; lost commit acknowledgements resolve
from the owned receipt under the run lock without rerolling. A solo start
claiming a once-quota releases only its own token on confirmed rollback.
Unsupported encodings and store errors fail closed.

**Retention (decision #2891).** Disposed runs and unadmitted lobby rows keep
admission and receipts for 24 hours for overnight acknowledgement recovery and
to outlast the lobby TTL. The idle sweep retires them in bounded batches, leaving
live, retained and timer-pending runs alone. Recipient rows carrying unpaid
earnings or active penalties survive retirement. Solo starts deduplicate by
start key during retention. Fresh run identities after retirement avoid both
collisions with retired commands or Replay sources and a client-visible
generation token (decision #3385).

Replay scenes do not follow that period (decision #4645). They stay while the run
is live or a pending copy or current personal slot needs them, and the sweep
reclaims the rest as soon as the run ends, including scenes after the longest
copy still needed.
Character deletion removes its personal slot and copies. Pending publication
recovers independently of receipt expiry under the
[Replay publication contract](../design/replay.md#command-commit-and-publication-failure).

### System-opened rooms

A room library may open a run with no members and no character leader (as legacy
`make_vs_king` creates sealing rooms already in battle), using a unique live
slot so concurrent openings return the live run and reopening after disposal gets
a new identity. Characters join idempotently while the battle runs without
renewing room activity, and last personal exit checks whether the run survives
with its enemy state (`_battle.cgi:1331`); the idle sweep deletes surviving empty
rooms after the idle timeout and times out occupied ones normally. Banishment
releases enrollment without exit settlement, but the saved battle line
[holds its place](../design/boss.md#rules-and-decisions). Puppeted members keep a
spectator-only enrollment until にげる, disposal, or timeout ends the watch
without character write-back.

### Dungeon on the run host (#2121)

**Decision:** Dungeon is a run-host room library, matching Challenge (#1866)
and legacy `vs_dungeon` (`quest.cgi:655,1052`), so defeat earnings, chests and
map6 wallet changes share one command transaction with no separate publication or
recovery protocol and follow the host's idle cleanup
(`quest.cgi#auto_delete_quest`). Rejected: Valkey authority with a mid-run SQL
boundary or re-keying Valkey by run ID (no SQL bottleneck has been measured;
local serial runs measured ~0.7 ms per Valkey `Move` and 14–20 ms per host
command).
