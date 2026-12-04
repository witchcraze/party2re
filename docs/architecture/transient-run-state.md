# Transient Run and Session State

The legacy CGI owns turn, timeout, reward, and penalty rules. The storage policy
is in [the database rules](../../.agents/rules/05-database-and-caching.md).

## Candidate C: Ephemeral Turn & Session Lobby

Valkey owns live Party and PvP lobbies and GvG and Casino rooms. Durable
`casino_accounts` stays in SQL. See the [Valkey key inventory](valkey-keyspace.md#current-key-inventory)
for keys, lifetimes, and coordination locks.

PlayerContext observes these owners through public service ports. Party's actor
reader propagates lobby/member storage failures and performs no stale-index
deletion; missing live state remains absent. Casino discovers actual admission
through its character-room mapping, then uses its authorized masked projection.
Navigation has no authority over these lobbies and never joins or leaves them.

### Party waiting lobbies

Waiting-lobby idle deadlines follow the
[room activity contract](../design/adventure.md#room-activity-contract). When
due, the sweep checks the lobby under the roster and run-admission locks,
freezes the roster (excluding members mapped to another live lobby while keeping
missing lookups) with a fixed sleep deadline, extends each eligible member's
sleep without shortening longer locks, and deletes the lobby. Individual sleep
writes may become visible before completion; failures retain the frozen lobby
for retries against the recorded deadline, bounded by Valkey's
[safety TTL](valkey-keyspace.md#current-key-inventory) (#2998 tracks durable
wake recovery).

Manual lobby writers publish the Valkey roster inside their SQL transaction, so
a rollback after publication (commit failure, cancelled request or an unknown
Valkey reply) leaves the published roster. Only leave also writes SQL.
**Decision (#2855, 2026-12-04):** that window is accepted. The departed member
loses the round-0 にげる update and Tavern fullness reset, and a standing
delivery waits for a later exit. Retries cannot charge twice and no lockout
follows. An exit-claim table would need reconciliation in every roster reader
and handoff for these minor effects, and a compensating re-add could resurrect
a lobby after an unknown commit outcome. A rolled-back creation whose lobby was,
or may have been, published keeps the leader's daily-once quota.

### PvP financial publication

PvP keeps round-0 lobbies in Valkey; the first `かいし` hands the match to the
[run host](#run-host-durable-command-boundary-1325). SQL (`pvp_room_transitions` and
`pvp_character_claims`) is the durable boundary for lobby financial mutations, versioned
room-activity transitions (`last_activity_at`), forfeiture outcomes, active
participation claims and timeout sleep obligations. A unique character claim rolls back
competing admission in one transaction, `disbanded` rooms reject further
transitions, and financial versions reject stale cached snapshots.

Valkey publication runs after SQL commit. Creating or joining a room discovers
unpublished or overdue rooms through the character's SQL claim, and subsequent
room mutations retry pending publication under the room lock without repeating
financial effects or activity extension. Live publication uses
the remaining activity TTL and never resurrects an expired room. When publication
or recovery observes `now > last_activity_at + 1800s` on a non-disbanded room, it
does not acknowledge that transition as live; instead it releases any
already-departed claims and commits/publishes inactivity timeout cleanup for the
remaining roster. Removed claims remain reserved until room, reverse-mapping, and
any timeout sleep-timer writes succeed.

A pending team selection or kick returns its stored result only to the call
whose room lock recovers the publication; the handoff is retried through the
run host's admission receipt.

These SQL records have no automatic expiry. Valkey connectivity failures always
propagate without settling or penalizing. For a published room missing before
1800 seconds of inactivity, PvP leave settles as missing-room abandonment without
refunding bets or adding sleep. When `now > last_activity_at + 1800s`, the
scheduled worker sweep or a mutating PvP access commits timeout forfeiture, the SQL wake obligation, and the fixed
`now + 3600s` sleep deadline before deleting Valkey keys and extending sleep
locks (preserving longer sleep). Home's sleep reader observes unacknowledged PvP
timeout penalties so failed timer publication blocks premature wake without
extending the deadline on retry. The character context exposes `pvp_leave` as
`recovery_pending` for a claim without a live room, and rescue defers to PvP to
finish recovery. Retry after a new join/leave cycle is a new operation because
the API carries no cross-cycle request ID. Multi-instance room-lease guarantees
remain unresolved in [#1574](https://github.com/witchcraze/party2re/issues/1574).

### GvG lobby publication

GvG keeps round-0 lobbies in Valkey. Before a room mutation selects members or
checks leadership, it reconciles committed departures under the room lock
against the live roster's exact join identities in `gvg_exit_claims`, publishing
the removal, leader transfer and pre-start prize adjustment without settling the
exit or delivering a meal twice. A read or publication failure aborts the
mutation, and a missing or expired Valkey room stays gone. The reverse mapping
blocks new admission until departure publication completes; cleanup deletes it
only while it names the departed room, and character context offers `gvg_leave`
as `recovery_pending` for a mapping whose roster entry or room is gone.

The first `かいし` hands the match to the
[run host](#run-host-durable-command-boundary-1325). The prize pool is a counter
that no guild paid into, so unlike PvP no SQL lobby transition exists: the
waiting-admission transaction freezes the target wins, pool, colors and
color-to-guild map into the admission. Joins and lobby exits take the same
boundary, so a committed handoff never also admits or settles a lobby member,
even after the room lease expires; an exit commits its settlement before Valkey
publication, which takes the boundary again so a handoff committed meanwhile is
not republished. Room and mapping deletion follow the commit, through the handoff's
cleanup or the next roster write.

Until [#2754](https://github.com/witchcraze/party2re/issues/2754) cuts over, the
batch engine commits each round's rewards with its outcome in
`gvg_match_transitions` before publishing, and recovers an unpublished round
under the room lock before reusing its roster.
[Round retries](#gvg-round-retry-identity-target) return the stored outcome
while preserving later departures.

### Casino financial and departure publication

Indian Poker, HighLow and Doppel actions hold the room lock while staging the complete room/member result inside the SQL transaction: required reads, wagers, payouts and wins run before one authoritative Valkey payload `SET` publishes the result, and SQL commits only after that `SET` succeeds. Failures before payload publication roll back SQL and leave the previous room snapshot unchanged. Post-payload synchronization updates `party2:casino:rooms:active` and matching `party2:casino:character:<character_id>` pointers across all members; failures return HTTP 500 while letting SQL commit. Admission avoids overwriting a different live room mapping, renewal never resurrects absent mappings, and owned room-view reads resolve stale pointers once live roster admission is gone while unreadable or blank mappings error. Clients observe room and account state before acting rather than replaying unconfirmed commands: Indian Poker and HighLow reject duplicate turns, Doppel allows reselection before settlement without another wager, and settled rooms reject game actions. This game-action boundary handles confirmed failures without crash-proof cross-store settlement or automatic wager replay; unknown `SET` acknowledgements, SQL commit/finalization failures and lost game state still require separate settlement recovery.

**Departure recovery** commits the full departure outcome and any fatigue or
kick wait to SQL before publishing room and timer state. The latest receipt per
room is retained indefinitely. Pending roster claims survive Valkey loss,
serialize with admission on character row locks, and release after room, index,
conditional mapping and kick-wait writes succeed. Room commands and
`POST /actions` resume pending publication under the room lock. A kick's
absolute deadline supersedes a prior action-wait claim token and preserves
longer waits. Restored admission ends at the original room idle deadline.
Acknowledged receipts never republish. Idempotent retry applies to the latest
matching departure or kick until a new admission. Owned GETs leave pending
recovery to commands and surface it as `ErrDepartureRecovery`.
Multi-instance room lease fencing remains tracked in
[#1574](https://github.com/witchcraze/party2re/issues/1574).

**Casino inactivity** belongs to the scheduled worker. An idle departure
snapshot can supply a roster without restoring admission. Each publication
records the earliest valid Wake time under the Home Wake claim, so Home can
enforce the deadline even if the timed lock fails to publish. A longer sleep
still takes precedence. A failed sweep retains the roster for retry while
published penalties remain in effect.

<a id="gvg-round-retry-identity-target"></a>

#### GvG round retry identity

**Decision: `expected_round`, selected in
[#1573](https://github.com/witchcraze/party2re/issues/1573) (2026-10-22) to
preserve gameplay results.** No combat, reward, or participation rule changes.
Legacy `vs_guild.cgi:31–38,44–154` and `system.cgi:456–469` have no request ID or
`expected_round`; `expected_round` is a transport safeguard, and the Go
`StartMatch`/`AdvanceRound` split stays.

- **Contract:** Both the advance route and `gvg_advance` require an explicit
  `expected_round` (never defaulting to the current round) and enforce ownership
  and current room leadership on every call including replays (403 on mismatch).
  `RoundResolution.round` is the resulting room round, not an operation ID.
- **Outcomes (authorized live room):**

| Request vs. latest committed SQL round | Outcome |
| --- | --- |
| Exact match | 200 with stored `RoundResolution`; never rerun combat or rewards |
| Older than committed | 409; never substitute a newer result or republish an older snapshot |
| Uncommitted, `recruiting`/`completed` | 422 phase rejection |
| Uncommitted, matches current `in_progress` round | Execute once and return 200 after publication |
| Next round while preceding publication is pending | Publish preceding transition and return 409 without advancing |
| Other uncommitted number | 409 without combat, rewards or room changes |

- **Recovery & rationale:** Clients capture `room.round` before advancing and
  resend the same `expected_round` on lost responses or SQL acknowledgements; 409
  requires re-reading the room before a separate advance, and 404 ends recovery.
  Observation-only detection and historical request-ID tables were rejected as
  ambiguous or unnecessary. Missing/expired rooms return 404, storage errors
  propagate, and multi-instance lease behavior remains tracked in
  [#1574](https://github.com/witchcraze/party2re/issues/1574).

## Two-Phase Settlement

Valkey holds provisional rewards during a run. On clear, exit, cashout, or
defeat, the feature applies its legacy reward/penalty rules in a SQL transaction
and records durable history. Cleanup follows successful settlement.
The phrase Two-Phase Settlement describes this application boundary, **not a
distributed two-phase commit across MariaDB and Valkey**.

History and run/session identifiers must protect retries from duplicate grants.
Do not assert that an endpoint is exactly-once solely because it uses `RunInTx`.
Inspect the owning finalizer, durable idempotency guard, and failure tests when
changing this boundary.

### Dungeon on the run host (#2121)

**Decision (user-approved 2026-11-27).** Dungeon moves to the
[run host](#run-host-durable-command-boundary-1325) as a room library, as Challenge
did under #1866, and the Valkey engine was deleted with its cutover (#2890). Legacy runs Dungeon as the `vs_dungeon` room mode over the shared
battle routines (`quest.cgi:655,1052`), and the host already owns what Dungeon's
planned changes need: a run identity independent of the leader, personal exit with
leader handover, actor receipts, explicit combat with intervals, and kill rewards
and chest delivery committed with the command. Defeat earnings, chests and map6
wallet changes therefore share one transaction per command, and no Dungeon-specific
publication or recovery protocol is built. Rejected: Valkey authority with one
common mid-run SQL boundary, which rebuilds the host's receipts, intervals and
recovery and keeps leader keying; re-keying Valkey by run ID, which solves only
handover.

- **Cost.** A local serial measurement (Docker MariaDB and Valkey) took about
  0.7 ms per Valkey `Move` and 14–20 ms per host command. Commands are player-paced;
  no SQL bottleneck has been measured at that rate.
- **Recovery.** A failed command rolls back state, assets and receipt together, so
  no accepted command waits for settlement. Idle rooms follow the host's legacy 30-minute cleanup,
  which `quest.cgi#auto_delete_quest` applies to every quest room, instead of the
  Valkey two-hour expiry; unpaid stock stays in the recipient ledger.
- **Observation.** A lost acknowledgement is resolved through the owned receipt
  reader: a receipt means the command and all its effects committed, and none
  means it was not accepted. A rejection persists nothing and returns its error in
  the response. Receipts stay with the disposed admission, so late recovery still
  finds them; their retirement is a host-wide rule
  ([#2891](https://github.com/witchcraze/party2re/issues/2891)).

## Crash Recovery

An application restart can resume a run whose Valkey state is still present.
TTL expiry or Valkey data loss can discard unfinished buffers. AOF `everysec`
reduces persistence exposure but is not a hard maximum-loss guarantee.
The failure window between SQL commit and Valkey cleanup requires verified
durable idempotency; do not promise a reconciler or automatic refund without
an implementation and tests. Storage migration alone proves neither legacy
parity nor complete cross-store recovery.

## Run host: durable command boundary (#1325)

The user approved SQL authority and the idle-cleanup timing in #1325
on 2026-10-11. The [run host](../../internal/runhost/runhost.go) owns enrolled
runs for every room library; Party, PvP and GvG Valkey lobbies own waiting rosters. Legacy runs
every room mode on shared routines (the battle engine, treasure inspection and
creation, enemy creation, exit and reset in `_battle.cgi`/`_npc_action.cgi`) and
keys mode differences on `$m{lib}`. The host therefore owns the shared routines,
including the explicit combat executor that rebuilds every callback port per
operation. A room library supplies only its `vs_*.cgi` rules through the room
port and its `$m{lib}` combat branches through the
[combat seams](../../internal/runhost/combat_room.go); a mode without them gets
legacy's non-vs_monster branch. Hosting other modes inside Adventure was rejected
in #2649. Adventure stages are a room library
([NormalRunService](../../internal/adventure/normal_run.go)). PvP is a room
library whose round-0 lobby stays in Valkey. Its first `かいし` commits the
lobby's `host` transition inside the run's waiting-admission transaction (runs,
then `pvp_room_transitions`, then characters), moving the bet escrow into the
run. Room deletion and claim release follow the commit, as in
[PvP financial publication](#pvp-financial-publication). GvG hands off the same
way without escrow ([GvG lobby publication](#gvg-lobby-publication)). A room without an
encounter sets `Teams`, so each combat frame treats every other color as the
enemy. Neither this service nor Candidate
D's loss limitations certify combat effects whose ports remain whole-action gates.
Gameplay evidence remains in [Adventure](../design/adventure.md#resumable-normal-run-transitions)
and shared effect state in [Battle](../design/battle.md#explicit-action-resumption-requirements).

### Authority and ownership

SQL holds immutable admission identity, versioned run/effect state, ordered
roster, actor/NPC timing, unique active enrollment, recipient entitlements and
actor-owned receipts. These records do not resurrect SQL waiting lobbies or
establish a second Valkey authority.

Save the final roster after resolving the
[old-enemy response](../design/adventure.md#combat-travel-and-encounter-replacement).

Party admission takes its existing lobby lock, then serializes roster validation
and the SQL handoff on the admission's durable run identity. The immutable
admission carries private battle rows captured on create or join and the Challenge
stage record captured before lobby publication, including zero. It also freezes
the room's visitor flag and password verifier, so spectating outlives the lobby;
the verifier is no part of the enrollment command identity. These facts stay out
of public responses. Solo Challenge starts and pre-upgrade lobbies
with no saved record capture the current record at enrollment. Roster writers use
the same SQL boundary, including when the Valkey lease expires. Enrollment
freezes round 0 without combat. SQL ownership
survives lobby cleanup failure, expiry and restart; retry finds the same admission
before consulting the lobby. Cleanup removes only that lobby's reverse mappings
and occurs after commit. No lobby lock is retained between requests or acquired
from an active-run transaction.

PlayerContext consumes the public owned actor reader. Required read errors fail
closed. Active and unfinished penalty facts survive lobby loss; private Character
records and bag contents are never returned as another actor's combat projection.
Actor-owned asset transactions and live-state writers check SQL ownership after
Rank 2 character locking, allowing the already-serialized native command context.
Single-actor services reuse the guarded writer; mixed transfers and purchases
check only the initiator after all affected character locks, before asset changes.
Incoming money/items, proceeds from existing offers and committed reward delivery
keep ordinary recipient access. These checks only observe SQL ownership and never
acquire a run lock after character locks. Sleep and retained combat admission also
recheck ownership; deletion cannot orphan an enrolled actor.
Production cutover must preserve these checks rather than rely on menu eligibility.

### One command, one bounded SQL transaction

Commands verify the authenticated actor and immutable input against the retained
receipt before requiring current membership/version. Under the run lock, a command
rechecks the receipt and locks every affected character before any asset, in the
[recorded lock order](../../.arch/modules/runhost.json); adapters must not settle
one character through Rank 8 before locking the next.
Player actions and NPC responses share the requester's economy transaction
and one character update for wallet changes and action-tail growth. The ambient transaction commits run state, assets, finalized recipient
earnings, chest delivery, history and the receipt together. The receipt keeps
the command's presentation-neutral inspection facts, so a retry never redraws them. Rejected commands
change none of them or their clocks. A stored-tool selection message can still
record tool history and a receipt without spending assets or renewing activity.

The executor admits the whole action before effects and finishes ordered
external transitions within this transaction; no batch resolver is its fallback. Finalized
recipient earnings bypass reward multipliers and level growth when released
through the common settler; only an action tail grows a level.
The same settler consumes the defeat owner's capture decisions, so box
delivery and the result in the command receipt share one commit. Applied assets
and outstanding normal/Try entitlements remain distinct;
Try conversion occurs once at explicit ordinary treasure creation. Exit cannot
consume already debited items or award unopened chests.

### Individual settlement and recovery

Personal exit atomically applies outstanding effects and the room's exit effects,
writes recipient history/disposition, removes the departing participant from both
combat and room membership, selects the first remaining real participant in roster
order and releases enrollment.
Remaining actors, legitimate helpers, NPCs, resources and timestamps retain their
state and order; subsequent encounter scaling, Stage15 echoes, targeting and EX
marker checks observe only active members. Sorted lock order never changes leadership.
Last exit clears active state, unless a [system-opened room](#system-opened-rooms)
retains it, while preserving admission, recipient dispositions and receipts; another
actor cannot read those receipts.

Room-log-equivalent activity uses the [gameplay matrix](../design/adventure.md#room-activity-contract).
GET, rejected commands and receipt retries do not renew it. Cleanup, by the
scheduled sweep or a member's command, is
due strictly after 1800 seconds, preserves outstanding normal/Try entitlements,
and records timeout separately from personal exit. Remaining participants receive
a durable one-hour sleep deadline anchored to the committed cleanup; departed
participants receive no new penalty or ordinary exit effects. Pending timer work
keeps enrollment discoverable and entry-blocking. Recovery projects the same
absolute deadline, then releases ownership. Home independently reads SQL before
Wake; timer loss or an unavailable projection cannot bypass the penalty.

Recovery does not pay the retained stock. Following the legacy rule that user-owned
stock outlives the deleted room, the recipient ledger stays the only authority for
unpaid unconditional earnings of every disposed timeout or Dejon removal, not just the latest
penalty record. The actor's next stock-releasing command in a later run reads
them without taking Rank 8 row locks before Rank 3/4/5 asset settlement, adds them
to its own release in the same settler call, then locks each released row at Rank 8,
verifies its unpaid balance matches the credited amount, and moves it to Applied
in that transaction; receipt replay, rollback and retry therefore credit once.
Conditional Try stock and the committed penalty are never touched by this claim.

A failed pre-commit write rolls back all effects, including history and receipt.
A lost commit acknowledgement is resolved by reading the owned receipt under the
same serialization boundary, never by rerolling. SQL-commit-before-cleanup failure
retries only matching cleanup; mandatory penalties remain durable pending work.
Unsupported encodings and store errors fail closed, without memory fallback.
Replay/scene publication is optional, must not repeat committed effects and follows
the [Replay source/copy contract](../design/replay.md#command-commit-and-publication-failure).

### System-opened rooms

A room library may open a run with no members and no character leader, as legacy
`make_vs_king` creates each sealing room already in battle. A slot is the room's
unique live identity: a concurrent or repeated opening returns the live run, and an
opening after disposal is a new run identity that inherits no receipts or recipients.
Characters join the running battle by their own idempotent request; the room applies
its join rules and effects in that transaction, and joining is not room activity. A
failed join rolls back with no partial membership or join effects, a lost commit
acknowledgement resolves from the join receipt without repeating them, and an
unreadable receipt reports `ErrRecovery`.
At the last personal exit the room decides whether the run survives with its enemy
state (`_battle.cgi:1331`). The scheduled sweep deletes a surviving empty run after
the same idle timeout and times out a retained room with members like any other. A room NPC may also remove fallen members
(`vs_king.cgi` dejon): they leave without exit settlement or the deletion check,
their unreleased stock stays in the ledger like a disposed timeout's, and a rejoin
to the same room carries it over. A member an NPC turns into a puppet leaves the
same way but keeps its enrollment as a watcher with a spectator's choices; its
にげる, or the disposal or timeout of the room, ends the watch without writing back.
