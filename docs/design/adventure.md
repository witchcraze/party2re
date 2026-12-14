# Adventure System Design

## Overview

The Adventure system reconstructs the operation-driven stage adventure of legacy Party2 (`quest.cgi`, `vs_monster.cgi`, `_battle.cgi`). Evidence paths are under `party2/` at revision `ff97fc549932a146cc945d7edf71b44c868a840e`. Gateway run commands are defined in [client-agent-api.md](../architecture/client-agent-api.md#normal-run-commands-and-recovery); Grid dungeons and endurance challenges are separate modes ([Dungeon](dungeon.md), [Challenge](challenge.md)).

## Resumable normal-run transitions

**Decision (#1325, 2026-10-11):** SQL is the run authority ([run host boundary](../architecture/transient-run-state.md#run-host-durable-command-boundary-1325)), with the idle-cleanup timing below. Leader handoff on exit selects the first remaining real participant in roster order (not lock order), and a room is disposed only after the last real participant exits and settles because NPCs never keep an empty room alive.

### Normal-run operation discovery

**Decision (#1327, 2026-10-12):** normal-run discovery follows original behavior. The [Battle design](battle.md#explicit-action-resumption-requirements) owns shared admission, targeting, and effect boundaries; `run_operation`'s additional submission covers the legacy free-text second command.

**Decision ([#2528](https://github.com/witchcraze/party2re/pull/2528), 2026-11-21):** although original `lib/_battle.cgi:28–275` passes defeated chests into `defeat`, intentionally suppress chest defeat rewards, monster capture, and monster-book registration; defeating a box makes it fallen and removes it from the next request's opposing pool without opening it or granting defeat drops (approved departure from the `get_exp`/`get_money` field-overload side effect).

### Earnings and inactivity evidence

**Cooperative credit decision.** Adventure keeps its approved party bonus on EXP and gold. The original stage 26 side-count adjustment instead persists in the fallen row's EXP before payout (`_battle.cgi:90,1793–1802`; [#793](https://github.com/witchcraze/party2re/issues/793), [#1490](https://github.com/witchcraze/party2re/pull/1490)).

**Decision (#2347).** Direct earnings settle via the recipient ledger in the same command, preserving `_battle.cgi:209–228,912,927` timing while committing ledger, progression and receipt together. A crystal drop is decided once per encounter identity, including a failed roll, whereas `_battle.cgi:145–150` remembers successful drops only.

**Try-mode pitfall (`_battle.cgi:1915–1949`).** Exiting while Try mode is still active clears pending stock without crediting it; only after treasure-floor conversion does stock release once on a later action or exit.

**Idle cleanup Decisions (#1325, 2026-10-11; #2987; #2985).** Keep the strict >1800-second idle threshold and preserve pending earnings without timeout bonuses or stock release at cleanup (`quest.cgi:80–91,172–183`). Apply a recoverable 1-hour sleep penalty to remaining real participants anchored to `character_activity.last_gameplay_at` + 3600s, skipping the sleep lock—but not `pending_wake`—when already elapsed and never shortening a longer sleep (`system.cgi:861–883` + `sleep.cgi:19`). Persist each member's deadline before any timer projection so a failed timer write cannot extend the hour on retry. The scheduled worker replaces legacy's cleanup on quest-list views. No exit fatigue or recovery is inferred for timeout.

### Room activity contract

Room activity and actor battle eligibility are separate clocks. `party.cgi:21–27` writes a submitted comment only when `$mes` is unset; `system.cgi:660–676` rewrites the room log (`_battle.cgi:19–20`), whose modification time `quest.cgi:80–91` uses. So the rule is accepted **room-log-equivalent submission**, not successful damage or any POST.

| Operation / result | Renews room activity? | Evidence |
| --- | --- | --- |
| Accepted battle and room commands, including incapacitation or a no-effect callback | Yes | `_battle.cgi:686–728,761–762,1174–1178`; a callback `$mes` skips the room log |
| Stock-level processing | Yes | `party.cgi:21–27` |
| Accepted exit with the room remaining | Yes | `_battle.cgi:1330–1345`: last-participant disposal sets `$mes`, so it writes no log |
| Plain comment, unknown legacy text, public or private whisper | Yes, including permitted spectator/fallen submissions | Unknown action returns before the interval check (`640`); whisper checks interval then returns before the combat tail (`641–649`). Plain comments do not inherit combat cooldown |
| Banned skill silently ignored | Yes, as a comment; no actor combat timestamp | `_battle.cgi:667–675` returns without `$mes` |
| Quest-list join or dispatch writing to another log | No | `さんか` (`quest.cgi:11–12,1047–1077`); `sasou` (`_skill.cgi:772–776`) |
| Screenshot, even successful | No | `system.cgi:175–191` sets `$mes` |

### Combat travel and encounter replacement

Native travel takes an explicit floor or stage argument in place of Perl's implicit actor default and unanchored digit match (`_skill.cgi:150–151,758–764`).

- **Coordinate assignment preserves the encounter.** Old enemies can respond under new coordinates and unopened boxes still block advance (`_battle.cgi:761–1178`; `_npc_action.cgi:89–155`). A responding enemy summons from the destination's table (`_skill.cgi:9860–9871`). Explicit `すすむ` increments the assigned floor, so stage travel advances to floor **2** and tool107 can lead to treasure without a boss fight (`vs_monster.cgi:37–82`).
- **Reload returns to the action.** Tool150 writes the warp notice before reload; `set_monster()` replaces `@members` (overwriting colliding `%ms` entries by name) while `@enemys` keeps the pre-replacement array through field expiry and item-206 before the notice skips the late combat block (`_data.cgi:1625–1630`; `system.cgi:456–470`; `_battle.cgi:912–938`; `vs_monster.cgi:89–155`). An NPC's own job78.2 rebuilds the member list after its callback, so the floor advance and all-member reset survive while the generated encounter is discarded (`_skill.cgi:6116–6133`; `_npc_action.cgi:141–151`).
- **Job79 ordering.** Job79's time callback removes the enemy head from the current enemy pool while member-based helpers can still reach it; it returns last when the next request rebuilds sides (`_battle.cgi:453–493`).
- **Room facts survive travel.** Member persistence keeps `$r_stage`, records, earnings, `$is_clear` and EX markers across coordinate assignment (`_battle.cgi:464–468,496–554`; `quest.cgi:1287–1296`). Clear credit and floor-10 EX unlock follow the destination (`vs_monster.cgi:52–80,91–110,227–249`).
- **Unseal trigger.** Each creation or recreation of ordinary stage19 floor-11 treasure unseals ([Boss lifecycle](boss.md#unseal-to-sealing-room-lifecycle)); assignment, inspection and exit emit no unseal event (`vs_monster.cgi:91–110`).

### Treasure creation and inspection

- **Pitfall (`_npc_action.cgi:498–505`):** `my $count = shift || $#partys;` treats a computed chest count of 0 as falsy and falls back to `$#partys` before applying the chapel blessing and dead-member penalty.

### EX unlock and continuation

**Decision (#1191, 2026-11-03).** EX eligibility is a durable **room-wide marker**, separate from stage clear, the special boss stat cap and named fields. Moving stages never clears it; all five EX stages (22–26) read the same `ex.cgi` marker rather than per-stage achievements.

- **Boss cap HP/MP preservation.** Stages 24 and 25 lower HP/MP maxima after ally restoration, leaving current HP/MP above the lowered maxima (`_npc_action.cgi:717–721`; `_battle.cgi:1485–1530`).
- **Pitfall (fixed chests).** `shiraberu` marks a fixed chest (`over_lv`) in `$ms{$m}{is_get_fixed}`, which is omitted from `@battle_datas` (`config.cgi_origin:102–104`), so it resets each request, never consumes item215 and leaves the ordinary chest allowance untouched (`_npc_action.cgi:42–54`). The reconstruction reproduces this rather than repairing it.

## Stage admission

- **Stage admission (#1194, #2840).** Where the legacy creation form (`quest.cgi` `tsukuru` / `get_limited_stages`) and `check_create_quest` / `exclude_job_lv_stage` diverged, party2re applies the form's rules to both listing and admission (no character-level gate; stages 15–21 are never created and are reached only by [combat travel](#combat-travel-and-encounter-replacement)). Gates apply only to the room creator (`vs_monster.cgi:56–82`).
- **Once-daily lock** (stage26, dungeon16; `quest.cgi:594–599`). Consumed at party creation or solo start for the creator/leader only, never restored on leave or start failure, and cleared only on waking at Home.

## Records

The legacy owner view unlocks record rewards while displaying them; the reconstruction moves that unlock to the owner's entry command so record GETs stay read-only under the [Gateway contract](../architecture/client-agent-api.md). **Open gap ([#3771](https://github.com/witchcraze/party2re/issues/3771)):** `vs_monster.cgi:107–123,148` credits the current `$stage` (and season only for stage 26) on floor-11 entry while resetting `$is_clear = 0`, whereas Go currently records `Admission.StageID` at exit/timeout and marks `StageCleared` on floor-10 defeat.
