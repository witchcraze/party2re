# Place log, action wait and NPC interaction

> **Status:** approved on 2026-11-08 under
> [#1937](https://github.com/witchcraze/party2re/issues/1937). Sections that are
> not implemented yet name their open issue.

Legacy Party2 is a conversation screen. Every place has a short shared log. A player's
command and the NPC's reply are both written to it, and a short wait follows each
successful command. NPC `はなす`/`しらべる`, command feedback, whisper and the member list
all build on these mechanisms. This contract rebuilds them with modern storage and
transport. It keeps the legacy appearance and the timing rules.

## Legacy behaviour

References are to `party2/` in the local legacy copy. Values come from the tracked
configuration `0713fcc^:party2/config.cgi`.

| Mechanism | Legacy source | Rule |
| --- | --- | --- |
| Request flow | `party.cgi:13-28` | Load the current place and refresh its members. Run the `＠verb>target` action. Write the log unless the action set the private message `$mes`. |
| Log rows | `lib/system.cgi:660-676` | Prepend the actor's raw input line, then the NPC's `$npc_com` line when set. Cap the log at `$max_log` = 30. A row stores time, speaker name, colour, text and an optional recipient `$to_name`. |
| Visibility | `lib/system.cgi:618-633` | A row with a recipient is a whisper. Only the sender and the recipient see it. |
| Action wait | `lib/system.cgi:159,637-655` | While the wait is running, every registered `＠` action is rejected (`まだ行動することはできません`). An action that did not set `$mes` sets the wait to `$act_time` = 4 s. List and prompt views set `$act_time = 0` or use `$mes`. |
| Talk | `lib/system.cgi:240-246` | A random line from the facility's `@words` becomes `$npc_com`, so it is logged and starts the wait. A facility without words answers privately with `返事がない、ただのしかばねのようだ…`. |
| NPC inspect | `lib/system.cgi:322-328,413`, facility `shiraberu_npc` overrides | The text is returned privately through `$mes`. The default text is `しかし何も見つからなかった…`. |
| Speech / whisper | `party.cgi:20-26`, `lib/system.cgi:251-263` | Plain input is logged as speech. `ささやき` checks that the recipient exists, sets `$to_name` and sets `act_time = 0`. |
| Members | `lib/system.cgi:470-520,960-975` | Each request refreshes the place's member list. An entry expires after `$limit_member_time` = 300 s. Moving or logging out removes it. |

Logs exist per place: fixed facilities and towns, each home and store, each guild, and
each quest or casino room. Quest rooms keep their log with the run ([quest rooms](#quest-rooms)).

## Contract

### Place log

- **Storage**
  - A place is identified by kind and ID. A fixed facility uses its scene destination; an owner-scoped scene uses its place kind and observed owner ID for all log and member reads and writes, including visitors.
  - Each place has one Valkey Master list ([keyspace](valkey-keyspace.md)). An append prepends the new rows and trims the list to the cap in one atomic step.
  - The cap defaults to 30 and the idle TTL to 7 days. Both are configurable. Every append refreshes the TTL.
  - Memory therefore grows with the number of recently active places, not with the number of players.
- **Accepted departure: durability**
  - Logs are display context. They carry no gameplay, asset or progression authority.
  - Losing them on a Valkey failure or restart is accepted, and they have no MariaDB copy.
- **Row content**
  - Each row holds the time, the speaker kind (character or NPC), the speaker's name and colour as they were when the row was written, the text, and an optional private recipient.
  - Private rows count toward the shared cap, as in legacy.
- **Observation**
  - Facility scenes with a legacy log, the town hub, the four towns and the casino room activity expose `scene.place_log`, viewer-filtered and newest first. It is `[]` for other scenes. Rows carry no character IDs; `private` marks a whisper the viewer sent or received.
  - A store failure fails the observation.
  - A GET never writes.

### Writers

Each facility design lists its command echoes (the actor and NPC rows) and their departures.

- **When rows are written**
  - Only a successful, effectful command writes.
  - Observation, navigation, list and prompt views (legacy `$mes`/`act_time=0`) and rejections never write.
  - A success that legacy answers with a private `$mes`, such as Depot gold collection, writes nothing and releases its wait claim.
  - A refusal that legacy answers with a logged `$npc_com` and no change, such as missing synthesis materials, is a success without a state change: it logs and keeps the wait.
- **The actor row**
  - The actor row is rendered on the server in the legacy look, for example `＠あずける>100G`.
  - The catalog declares the legacy verb once per action.
  - The command adapter supplies the target display text from the resolved result. It uses names and amounts, never internal IDs.
  - The rendered text is stored as written and is never re-rendered.
- **The NPC row**
  - The command's NPC reply is appended together with the actor row, in one append after the command commits.
  - If the append fails, the server records the failure and the command outcome does not change. This is an accepted departure: legacy wrote the log in the same request.
- **Speech, whisper and invitation**
  - `place_say` appends the text as a public character row in any place with a log. It never checks or starts the wait.
  - `place_whisper` takes a recipient name and appends `＠ささやき>name text` as a private row. An unknown name is rejected with the legacy `nameというプレイヤーが存在しません`. Like other `＠` actions it is rejected during the wait, but it does not start one (`act_time = 0`).
  - Text uses the legacy comment checks: line breaks removed, 500 characters after HTML escaping (`$max_comment`). The recipient name is not counted, as for letters. Empty speech is rejected, as legacy wrote nothing for empty input; a whisper without text logs the bare `＠ささやき>name`, as in legacy.
  - Room invitations (`＠さそう`, `_skill.cgi:769-791`, `_casino.cgi:122-145`) write the same private row form, `＠さそう>name text`, to the lobby's log instead of the room's: `casino_room_invite` to the casino lobby; `party_invite`, `pvp_invite`, `gvg_invite` and, in any run before round 1, `run_invite` to the quest place. The room is neither renewed nor changed. Without a recipient they write nothing and list the characters present in the lobby, as legacy lists them. Legacy never checks that the recipient is in the lobby, so any existing character may be invited.
  - The row is the command's only effect, so an append failure is an unknown outcome (`500 EXECUTION_FAILED`), unlike the best-effort NPC row.

### Action wait

- **When the wait starts**
  - A successful command whose legacy counterpart keeps a non-zero `act_time` sets a per-character wait in the existing timer family.
  - The wait defaults to 4 s and is configurable.
- **What the wait blocks**
  - The [Gateway contract](client-agent-api.md#input-and-execution-boundary) describes the wait rejection and how clients observe the remaining time. See [action preconditions](../design/action-preconditions.md) for per-action rules.
  - A wait-starting command claims the wait atomically (`SET NX EX` with a token) before it runs, so concurrent commands cannot all pass; the loser gets `ACTION_WAIT`. As in legacy (`$m{wt} = $time + $act_time`, with `$time` taken at request start), the wait counts from the request start.
  - A rejected or unknown outcome releases its own claim by token, so it never keeps the wait. A failed release is logged and the claim expires with its TTL. A failed timer read or claim fails the preflight.
  - The remaining time is read in whole seconds, so `action_wait_ms` and the gate for non-starting actions may open up to about a second early. Legacy counted whole seconds too (`int($m{wt} - $time)`). Wait-starting commands are decided by the claim key itself, so they are not affected.
  - Legacy reads and writes the user file without a lock (`read_user`/`write_user`), so concurrent legacy requests could both pass. That is a legacy defect, not a rule, and the claim intentionally closes it.
  - Rescue and wake are exempt, because legacy serves them outside the `party.cgi` action path.
  - Speech is not a `＠` action and is never blocked.
- **Relation to the cooldown gate**
  - This gate is separate from the ScheduledAction cooldown gate described in [action preconditions](../design/action-preconditions.md).

### NPC interaction

- Each facility's HTTP registration, keyed by scene destination, may name its NPC with the legacy `@words` and `shiraberu_npc` text; the NPC colour is the legacy `$npc_color` `#FF69B4`. Facilities with an NPC offer both commands; the facility comes from the current scene, and the scene's qualification is rechecked.
- **Talk**: `npc_talk` logs the actor row `＠はなす` and a random word as the NPC row, and starts the wait. A facility without words would answer privately with `返事がない、ただのしかばねのようだ…`. In Home, the observed home's resident replies; a resident without a phrase leaves only the actor row, while an empty home answers privately.
- **Inspect**: `npc_inspect` returns the facility's `shiraberu_npc` text, or the default `しかし何も見つからなかった…`, to the actor only (`private: true`). It writes no row and starts no wait (`WaitPrivate`).
  Where that text is a click that types a hidden command (legacy `text_set` in the Heaven god's, the item shop's and the Oracle's `shiraberu_npc`), the reply also carries the command as `offered_action`, in the `ContextAction` shape of `available_actions` with its parameters fixed in `params_template`. No scene or list offers these commands. As in legacy, every inspecting character gets the offer, and the command's own admission decides whether it runs (decided 2026-12-04 in [#3257](https://github.com/witchcraze/party2re/issues/3257)).
  The park (town hub) is the exception: its `shiraberu_npc` swaps `@words` and calls `&hanasu` (`lib/park.cgi`), so the line is a logged `$npc_com` with the actor row `＠しらべる>@町娘`, and it starts the wait.
- Legacy word lines that embed live facts (Gem Store and Accessory item recommendations, Depot capacity) are omitted until those facts are wired.
- Facility-specific NPC acts stay facility commands in the `npc` category, such as SecretShop `secretshop_puffpuff`. It logs `＠ぱふぱふ` and its reply as rows private to the actor and starts the wait.

### Members

- **Storage**
  - Members are kept per place in Valkey Master ([keyspace](valkey-keyspace.md)), under the log's place identity. They are separate from global presence, and their loss is accepted as for the log.
  - An entry holds the character's name, colour, avatar URL and aura effect as of its latest refresh. It expires 300 s after that refresh (configurable). It is still listed at exactly 300 s, because legacy drops a row only when `now - 300 > last`.
  - A character is listed in one place at a time.
- **Refresh** (decided 2026-11-13 in [#1943](https://github.com/witchcraze/party2re/issues/1943))
  - Every owned Gateway command refreshes the actor in its current place before it runs, whether the command is then accepted or rejected. Legacy `read_member` likewise runs before the action. A refresh failure fails the preflight.
  - `presence_refresh` stands in for the legacy page reload, including auto-reload. Its only effect is this refresh. A reload is not a `＠` action, so the wait never blocks it and it starts no wait, and it stays available while sleeping, dead or in an activity. [#1804](https://github.com/witchcraze/party2re/issues/1804) adds the saved-sample effect to the same command.
  - GET never refreshes, as for global presence.
- **Leave**
  - A successful `scene_enter` or `scene_back`, or a `scene_select` that changes the resolved place, removes the actor, as legacy moves call `leave_member`. The actor appears in the new place with its next command.
  - Logout (`DELETE /sessions`) removes every character of the account, because it replaces the per-character `ろぐあうと`.
  - A failed removal is logged and the entry expires.
- **Observation**
  - The scenes with a place log expose `scene.members`: facility NPCs or the observed home's residents first, then characters in arrival order. Rows carry no character IDs.
  - A store failure fails the observation.

### Casino rooms

A casino room (`_casino.cgi:5`) is its own place, keyed by room, separate from the lobby.

- **Speech**: the room activity offers `place_say` to participants and spectators. Rooms register no `ささやき` (`_casino.cgi:10-33`), so typed `＠ささやき>name text` is public speech there and `place_whisper` is not offered.
- **Lifetime**: legacy measures room idleness by the log's mtime (`casino.cgi:124-129`), so speech renews the room's idle lifetime like a room command. The renewal is checked first: a room that ended or a speaker no longer admitted gets `404` and no row. The log becomes unreadable with the room, because only admitted members observe it.
- **Members**: rooms keep no member list (`_casino.cgi` replaces `read_member`); the roster is the room view. The activity scene's `scene.members` is `[]`, room commands refresh no member list, and room entry leaves the lobby's list, as legacy `leave_member` does.

### Quest rooms

**Decision (#2870, 2026-11-30):** every room on the [run host](transient-run-state.md#run-host-durable-command-boundary-1325) keeps its log in the run's SQL state, and rows hold presentation-neutral facts that HTTP renders. All legacy battle room modes share this log (`_battle.cgi:20`).

- **Storage (departure from the Valkey place log)**
  - The newest 30 rows, private rows included, are written in the [command transaction](transient-run-state.md#one-command-one-bounded-sql-transaction), as legacy writes the log in the same request. They live and are disposed with the run, with no TTL.
  - The log follows its room's authority, as casino rooms keep theirs in Valkey: rows land in commit order under the run lock, Replay freezes its [comment window](../design/replay.md#capture-and-display-projection) inside the same transaction, and a room comment already renews the run's activity in SQL. The run row is rewritten by every command, so this adds no insert, unlike the rejected rolling table.
  - A failed write aborts the command like any other run state write.
- **Rows** (`system.cgi:660–677`)
  - An accepted operation, one without `$mes`, writes the actor row and then, when legacy sets `$npc_com`, the NPC row, which is therefore the newest. Rejections, retries, GETs, idle cleanup and the last participant's exit write nothing; that exit points the log at the quest lobby but also sets `$mes` (`_battle.cgi:762,1330–1335`).
  - The actor row holds the speaker's name and colour as written, the time, the submitted operation and targets, the actor's narration and an optional private recipient. The NPC row holds the responding NPC's name (`_npc_action.cgi:98,143`) or the default `＠`, always in `$npc_color` `#FF69B4`, with the response narration or a room event: treasure results (`_npc_action.cgi:60–82`), leader change (`_battle.cgi:1340–1343`) and PvP round results (`vs_player.cgi:119–215`). A recipient makes both rows private.
- **Narration**
  - Facts record what the operation actually did, in execution order, during the transaction; they are never derived from post-commit state or turn logs.
  - HTTP renders the legacy look at observation. Facts carry name snapshots, so rendering shows the names as written. Legacy message text may be transcribed (rule 00 §1); operation and item names use the [display labels](https://github.com/witchcraze/party2re/issues/2792) and catalog names under rule 00 §3.
  - Results legacy writes to the room log are not actor-only: battle inspection (`_skill.cgi:1822`) and PvP round results replace their current receipt and notice stand-ins.
- **Observation**: the run scene exposes the viewer-filtered log like `scene.place_log`.
- **Gaps**: storage and the actor, NPC and room-event rows ([#3152](https://github.com/witchcraze/party2re/issues/3152)); narration of shared mechanics ([#3153](https://github.com/witchcraze/party2re/issues/3153)), job skills ([#3154](https://github.com/witchcraze/party2re/issues/3154)) and tools, books and gems ([#3155](https://github.com/witchcraze/party2re/issues/3155)). Room comments and whispers write through this log under [#948](https://github.com/witchcraze/party2re/issues/948).

## Alternatives rejected

- **MariaDB rolling table**
  - It would be durable.
  - It would add an insert and a delete to every command and contend on busy places, which is not worth it for display-only value.
- **Only NPC rows, or storing the action and parameters for clients to render**
  - Only NPC rows loses the legacy appearance.
  - Leaving rendering to clients makes every client repeat the formatting rules.
- **Per-facility talk and inspect transport**
  - About 35 facilities would each repeat the same command.
- **Quest rooms in the Valkey place log**
  - Appends after commit can land out of commit order, and Replay's comment window would depend on a store outside the command transaction.
- **Quest-room narration rendered to text in the command**
  - Domain results would carry display text (rule 03 §5), and every effect site would format strings.
