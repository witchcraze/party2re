# Place log, action wait and NPC interaction

> **Status:** approved on 2026-11-08 under
> [#1937](https://github.com/witchcraze/party2re/issues/1937).

This contract governs per-place shared logs, the action wait, NPC `はなす`/`しらべる` and per-place member lists across fixed facilities, towns, homes, stores, guilds, casino rooms and [quest rooms](#quest-rooms). Legacy references are to `party2/`; legacy values come from `0713fcc^:party2/config.cgi`.

## Contract

### Place log

- **Storage**
  - A place is identified by kind and ID. Fixed facilities use their scene destination; owner-scoped scenes use place kind and the observed owner's ID (a store's lasting store ID) for all reads and writes, including visitors.
  - Each place has one Valkey Master list ([keyspace](valkey-keyspace.md)), atomically prepended and trimmed to the configured cap with idle TTL refreshed on every append ([settings](../development/environment-variables.md)). Private rows count toward the cap.
- **Accepted departure: durability**
  - Logs are display context with no gameplay, asset or progression authority; losing them on a Valkey failure or restart is accepted, with no MariaDB copy.
- **Row content & observation**
  - Rows snapshot speaker name, colour and rendered text at write time and are never re-rendered; private rows are visible only to their sender and recipient (`lib/system.cgi:618-633,660-676`).
  - Facility scenes with a legacy log, the town hub, the four towns, casino room activities, waiting quest rooms, run activities and spectated rooms expose `scene.place_log` newest first, viewer-filtered, without character IDs (`[]` elsewhere). A store failure fails observation; GET never writes.

### Writers

- **When rows are written**
  - Legacy writes the log after the action unless it set private `$mes` (`party.cgi:13-28`).
  - Observation (GET), list/prompt views (legacy `$mes`/`act_time=0`), rejections and ordinary navigation never write. **Exception:** entering Alchemy (`scene_enter`) when a completed synthesis is delivered appends the fixed claim row (`＠れんきんでかんせいしたものをうけとる`) and NPC reply without starting an action wait (`lib/alchemy.cgi:17,183–202`, [Alchemy](../design/alchemy.md#gateway-and-observation)).
  - Private `$mes` confirmations write no row. Private facility replies release their wait claim. Quest spectating keeps the transition wait set by `reload` (`lib/quest.cgi:1151–1152`, `lib/system.cgi:438–451`).
  - A refusal answered with a logged `$npc_com` and no state change (such as missing synthesis materials) logs and keeps the wait.
- **Command echoes**
  - After commit, the server appends the actor row and any NPC reply together to the place that issued the command. Quest room entry echoes go to the quest lobby. Public echoes use resolved display names and amounts and omit room passwords.
  - **Accepted departure:** an append failure is logged without changing the committed command outcome (legacy wrote in the same request).
- **Speech, whisper and invitation** (`party.cgi:20-26`, `lib/system.cgi:251-263`)
  - `place_say` appends a public character row in any place with a log. `place_whisper` appends `＠ささやき>name text` as a private row and rejects an unknown recipient with the legacy message. Wait rules live in [action preconditions](../design/action-preconditions.md).
  - Comment validation removes line breaks and enforces 500 characters after HTML escaping (`$max_comment`, recipient excluded); empty speech is rejected, while a whisper without text logs bare `＠ささやき>name`.
  - Room invitations (`＠さそう`, `_skill.cgi:769-791`, `_casino.cgi:122-145`) from Casino, Party, PvP, GvG and pre-round-1 runs write `＠さそう>name text` privately to the lobby's log (casino lobby or quest place) without changing or renewing the room. Without a recipient they write nothing and list present lobby characters; legacy does not require lobby presence, so any existing character may be invited.
  - Because the log row is the command's only effect, an append failure returns `500 EXECUTION_FAILED`, unlike best-effort command echoes.

### Action wait

- Wait rejection, `action_wait_ms` observation, per-action exemptions (including rescue, wake, speech and reload) and separation from the ScheduledAction cooldown gate live in the [Gateway contract](client-agent-api.md#input-and-execution-boundary), [action preconditions](../design/action-preconditions.md) and [environment variables](../development/environment-variables.md).
- A wait-starting command claims the wait atomically (`SET NX EX` with a token) before running, counting from request start (`lib/system.cgi:159,637-655`), intentionally closing legacy's unlocked `read_user`/`write_user` concurrency race; concurrent losers get `ACTION_WAIT`.
- Rejected, unknown or private-`$mes` outcomes release their own token claim (failed release is logged and expires with TTL); a failed timer read or claim fails preflight.
- Remaining time is read in whole seconds (matching legacy `int($m{wt} - $time)`), so `action_wait_ms` and non-starting gates may open up to ~1 s early; wait-starting commands are serialized by the claim key.

### NPC interaction

- Facilities with an NPC offer shared `npc_talk` and `npc_inspect`, resolved from the actor's current scene with qualification rechecked.
- **Talk** (`lib/system.cgi:240-246`): logs `＠はなす` and a random line from the facility's `@words` (including live-fact lines) as the NPC row and starts the wait. Private `$mes` talk paths (no words, empty home, guild room) write nothing and release the wait. In Home, an observed home's resident without taught phrases leaves only the actor row.
- **Inspect** (`lib/system.cgi:322-328,413`): returns the facility's `shiraberu_npc` text (or legacy default) privately (`private: true`) without logging or starting a wait. Where legacy `text_set` hints at a hidden command (Heaven god, item shop, Oracle), the reply carries `offered_action` (`ContextAction` with fixed `params_template`), offered to every inspecting character with admission checked on execution (decided 2026-12-04 in [#3257](https://github.com/witchcraze/party2re/issues/3257)). **Exception:** the park (town hub) swaps `@words` and calls `&hanasu` (`lib/park.cgi`), logging `＠しらべる>@町娘` + reply and starting the wait.
- Facility-specific NPC acts stay facility commands in the `npc` category.

### Members

- **Storage**
  - Lists use the log's place identity, separate from global presence ([keyspace](valkey-keyspace.md), [settings](../development/environment-variables.md)).
  - A character is listed in one place at a time and stays listed at exact `$limit_member_time` expiry because legacy drops a row only when `now - limit > last` (`lib/system.cgi:470-520,960-975`).
- **Refresh** (decided 2026-11-13 in [#1943](https://github.com/witchcraze/party2re/issues/1943))
  - Every owned Gateway command refreshes the actor in its current place before running, even if rejected (matching legacy `read_member`); refresh failure fails preflight.
  - `presence_refresh` stands in for the legacy page reload; GET never refreshes.
- **Leave & observation**
  - Successful `scene_enter`, `scene_back`, place-changing `scene_select` and logout remove the actor. Account deletion, inactivity expiry and bans remove visitors after commit. Failed removals are logged and entries expire.
  - Scenes with a place log expose `scene.members` (facility NPCs or observed home residents first, then characters in arrival order, without character IDs); store failure fails observation.

### Casino rooms

A casino room (`_casino.cgi:5`) is its own place, keyed by room, separate from the lobby.

- **Speech**: offers `place_say` to participants and spectators; rooms register no `ささやき` (`_casino.cgi:10-33`), so typed `＠ささやき>name text` is public speech and `place_whisper` is not offered.
- **Lifetime**: speech checks admission first (`404` and no row if ended or unadmitted), appends the log row, and then renews the room's idle lifetime (`casino.cgi:124-129`); a failed append leaves the idle deadline unchanged, a committed append whose renewal fails finishes with a bounded outcome after one retry so callers need not blindly resubmit, and only admitted members observe the log.
- **Members**: rooms keep no member list (`_casino.cgi` replaces `read_member`); `scene.members` is `[]`, room commands do not refresh members, and room entry leaves the lobby's list.

### Waiting quest rooms

A round-0 room is already its battle room with its own log (`_battle.cgi:20`). A waiting Party, PvP or GvG room is its own place, keyed by room ID, until its start.

- **Talk**: members, and spectators the room admits, get `place_say`, `place_whisper` and `place_screenshot` (`_skill.cgi:157–159`). Comments and whispers check admission first, append the log row, and then renew the room under the [room activity contract](../design/adventure.md#room-activity-contract); a failed append leaves the idle deadline unchanged, a committed append whose renewal or acknowledgement fails finishes with a bounded outcome after one retry so callers need not blindly resubmit, and screenshots never renew.
- **Decision (#3485, 2026-12-10): one log.** The start copies every row, private ones included, into the run's log before its first row, as legacy keeps one file, merging any recovered pre-start GvG kicks that finished without a waiting-room echo in waiting-room order before the first `かいし`. A row written to the waiting room while the start commits may be lost (display-only).

### Quest rooms

**Decision (#2870, 2026-11-30):** every room on the [run host](transient-run-state.md#run-host-durable-command-boundary-1325) keeps its log in the run's SQL state, and rows hold presentation-neutral facts that HTTP renders. All legacy battle room modes share this log (`_battle.cgi:20`).

- **Storage (departure from the Valkey place log)**
  - The newest rows up to the configured cap ([settings](../development/environment-variables.md), private rows included) are written in the [command transaction](transient-run-state.md#one-command-one-bounded-sql-transaction) with no TTL and disposed with the run; rows land in commit order under the run lock, Replay freezes its [comment window](../design/replay.md#capture-and-display-projection) in the same transaction, and write failure aborts the command.
  - Speech and whispers lock the run the same way but keep its version, so anyone talking in the room never invalidates a command a member has prepared.
- **Rows** (`system.cgi:660–677`)
  - Accepted non-`$mes` operations write the actor row and then, when legacy sets `$npc_com`, the NPC row (newest). Rejections, retries, GETs, idle cleanup and the last participant's exit write nothing; that exit points at the quest lobby but sets `$mes` (`_battle.cgi:762,1330–1335`). A recipient makes both rows private.
- **Narration**
  - Facts record what the operation actually did, in execution order, during the transaction; never derived from post-commit state or turn logs. Shared battle effects record them where they run; admission and a rejected or restored operation record none.
  - The actor row's operation line is followed by its narration; the responding NPC's row carries its operation line and narration (`_npc_action.cgi:89–155`).
  - HTTP renders the legacy look from snapshotted names (rule 00 §1 for text; [display labels and catalog names](content-data.md#display-names) under rule 00 §3).

## Alternatives rejected

- **MariaDB rolling table**: durable, but adds an insert and delete to every command and contends on busy places for display-only data.
- **Only NPC rows or client-side rendering**: dropping actor rows loses the legacy look; client formatting duplicates server rules.
- **Per-facility talk and inspect transport**: ~35 facilities would repeat the same command.
- **Quest rooms in the Valkey place log**: post-commit appends can land out of commit order and Replay's comment window would span two stores.
- **Quest-room narration rendered in the command**: domain results would carry display text (rule 03 §5) and duplicate string formatting at every effect site.
