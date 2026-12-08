# Transient Run and Session State

The legacy CGI owns turn, timeout, reward, and penalty rules. The storage policy
is in [the database rules](../../.agents/rules/05-database-and-caching.md).

## Ephemeral lobbies and Casino rooms

Valkey owns live Party, PvP and GvG lobbies and Casino rooms; durable
`casino_accounts` stays in SQL. See the [Valkey key inventory](valkey-keyspace.md#current-key-inventory)
for keys, lifetimes, and coordination locks. AOF `everysec` narrows but does not
eliminate Valkey loss, so each owner keeps its durable effects in SQL.

PlayerContext reads these owners through public service ports and propagates
storage failures without deleting stale indexes or joining/leaving lobbies from
Navigation.

### Party waiting lobbies

Waiting-lobby idle deadlines follow the
[room activity contract](../design/adventure.md#room-activity-contract).
**Decision (#2998):** `characters.pending_wake` owns a timed-out member's
[recovery](../design/home.md#5-resting--sleeping-sleepcgi-homecgi), so it survives
cache loss and restarts. The frozen Valkey roster and its fixed sleep deadline are
the retry evidence: every sleep is published before the obligations commit, which
rules out an early Wake, and the lobby is deleted only afterwards. A lobby lost
from Valkey before that commit loses its unapplied penalties.

Manual lobby writers publish the Valkey roster inside their SQL transaction, so
a rollback or unknown Valkey reply after publication leaves the published roster.
**Decision (#2855):** that window is accepted. A departed member loses only the
round-0 にげる update and Tavern fullness reset until a later exit, retries
cannot charge twice or cause a lockout, and a rolled-back creation keeps the
leader's daily-once quota rather than adding an exit-claim table or compensating
re-adds that could resurrect a lobby.

### PvP financial publication

PvP keeps round-0 lobbies in Valkey and hands off to the
[run host](#run-host-durable-command-boundary-1325) on the first `かいし`. SQL
(`pvp_room_transitions` and `pvp_character_claims`) is the durable boundary for
lobby financial mutations, room activity (`last_activity_at`), forfeiture,
participation claims and timeout sleep obligations.

Valkey publication runs after SQL commit; room mutations recover pending
publications under the room lock without repeating financial effects or
resurrecting expired rooms. Removed claims remain reserved until room,
reverse-mapping, and timeout sleep writes succeed. Valkey connectivity failures
propagate without settling or penalizing. A published room missing before
1800 seconds settles on leave as missing-room abandonment without refunding bets
or adding sleep; when `now > last_activity_at + 1800s`, cleanup commits
forfeiture, the SQL wake obligation, and a fixed `now + 3600s` sleep deadline
before deleting Valkey keys and extending sleep locks (preserving longer sleep).
Home observes unacknowledged PvP timeout obligations so timer publication
failure cannot allow premature wake. Multi-instance room-lease guarantees remain
unresolved in [#1574](https://github.com/witchcraze/party2re/issues/1574).

### GvG lobby publication

GvG keeps round-0 lobbies in Valkey and hands off to the
[run host](#run-host-durable-command-boundary-1325) on the first `かいし`.
Unlike PvP, no SQL lobby transition exists because the prize pool has no player
buy-in: the waiting-admission transaction freezes lobby rules into the
admission, and lobby mutations reconcile committed departures in
`gvg_exit_claims` under the room lock without settling twice or resurrecting an
expired or handed-off room. Reverse mappings block new admission until departure
publication completes.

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

**Casino inactivity** belongs to the scheduled worker. Each publication records
the earliest valid Wake time under the Home Wake claim so Home enforces the
deadline even if the timed lock fails to publish (longer sleep still wins), and a
failed sweep retains the roster for retry.

## Run host: durable command boundary (#1325)

SQL is the authority for enrolled runs across every room library; Party, PvP and
GvG Valkey lobbies own waiting rosters. Legacy shares one battle/exit/reset
engine (`_battle.cgi`/`_npc_action.cgi`) keyed by `$m{lib}`, so the shared run
host owns enrolled execution while each room library supplies only its
`vs_*.cgi` rules and combat seams. Hosting other modes inside Adventure was
rejected (#2649). PvP and GvG lobbies hand off on their first `かいし` inside
the waiting-admission transaction (and PvP bet escrow moves into the run) before
lobby key cleanup. Rooms without an encounter use team-color enemy frames.
Effects whose ports remain whole-action gates are not certified by this host.
Gameplay evidence remains in
[Adventure](../design/adventure.md#resumable-normal-run-transitions) and shared
effect state in [Battle](../design/battle.md#explicit-action-resumption-requirements).

### Authority and ownership

SQL holds immutable admission identity, versioned run/effect state, ordered
roster, actor/NPC timing, unique active enrollment, recipient entitlements and
actor-owned receipts without resurrecting SQL waiting lobbies.

Party admission takes the lobby lock, then serializes roster validation and the
SQL handoff on the admission's durable run identity even when the Valkey lease
expires, freezing private battle rows, visitor/password flags and Challenge
record before round 0 without combat. Lobby cleanup runs after commit on reverse
mappings only, and no lobby lock is kept between requests or acquired from an
active-run transaction.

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

Personal exit applies outstanding and exit effects, writes recipient disposition,
removes the member from combat and room membership, promotes the next member in
roster order, and releases enrollment; sorted lock order never changes
leadership. Last exit clears active state unless a
[system-opened room](#system-opened-rooms) retains it, and receipts remain private
to their executing actor.

Room-log-equivalent activity follows the
[gameplay matrix](../design/adventure.md#room-activity-contract); GET, rejected
commands and receipt retries do not renew it. Idle cleanup is due strictly after
1800 seconds, preserves outstanding entitlements, and records a fixed one-hour
sleep deadline anchored to the committed cleanup. Pending timer projection keeps
enrollment discoverable and entry-blocking until projected, and Home enforces SQL
sleep state before Wake.

Following the legacy rule that user-owned stock outlives the deleted room, the
recipient ledger stays the authority for unpaid unconditional earnings of every
disposed timeout or Dejon removal. A later stock-releasing command claims them in
its ambient transaction without taking Rank 8 row locks before Rank 3–5 asset
settlement, then locks and re-verifies each claimed row at Rank 8 so retries
credit once without touching conditional stock or penalties.

Pre-commit failures roll back all effects; lost commit acknowledgements resolve
from the owned receipt under the run lock without rerolling. A solo start
claiming a once-quota releases only its own token on confirmed rollback.
Unsupported encodings and store errors fail closed without memory fallback, and
optional Replay publication follows the
[Replay source/copy contract](../design/replay.md#command-commit-and-publication-failure).

**Retention (decision #2891).** Disposed runs (including unadmitted lobby
coordination rows, #3346) keep their admission and receipts for 24 hours so late
acknowledgement recovery works overnight and stale lobbies past their 2-hour TTL
cannot re-admit into a retired identity; the scheduled idle sweep then retires
them in bounded batches with recipient rows holding no claimable earnings or
active penalty. Live, retained, and timer-pending runs are never retired, while
claimable recipient rows outlive their run until paid, reused by the same solo
start key, or removed by character deletion. Rejected: unbounded retention and
immediate retirement at disposal.

### System-opened rooms

A room library may open a run with no members and no character leader (as legacy
`make_vs_king` creates sealing rooms already in battle), using a unique live
slot so concurrent openings return the live run and reopening after disposal gets
a new identity. Characters join idempotently while the battle runs without
renewing room activity, and last personal exit checks whether the run survives
with its enemy state (`_battle.cgi:1331`); the idle sweep deletes surviving empty
rooms after the idle timeout and times out occupied ones normally. Banished
members (`vs_king.cgi` dejon) leave without exit settlement with retained stock,
and puppeted members keep a spectator-only enrollment until にげる, room
disposal, or timeout ends the watch without character write-back.

### Dungeon on the run host (#2121)

**Decision:** Dungeon is a run-host room library, matching Challenge (#1866)
and legacy `vs_dungeon` (`quest.cgi:655,1052`), so defeat earnings, chests and
map6 wallet changes share one command transaction with no separate publication or
recovery protocol and follow the host's 30-minute idle cleanup
(`quest.cgi#auto_delete_quest`). Rejected: Valkey authority with a mid-run SQL
boundary or re-keying Valkey by run ID (no SQL bottleneck has been measured;
local serial runs measured ~0.7 ms per Valkey `Move` and 14–20 ms per host
command).
