# Action Preconditions Design

## Overview

Gateway entry eligibility uses six gates evaluated in order: dead → fatigue → sleep → cooldown → currency → location. The catalog (`internal/playercontext`) owns entry IDs, inputs and gate flags; the [Gateway contract](../architecture/client-agent-api.md#approved-navigation-and-progressive-observation-contract) owns observation, navigation and continuation. Gates are entry eligibility only: execution services recheck exact prerequisites, and continuations use membership, role and phase instead of entry gates.

**Decisions:** prayer is a free daily blessing (#986), blacksmith seals cost crystals (#987) and casino games cost coins (#988), so none of these requires wallet gold; home sleep is free, not a paid inn. Navigation (#1047, 2026-10-06) needs no living HP, gold or fatigue capacity and mutates nothing. Moves that legacy makes with `auto_reload` or `reload` start the action wait (decided 2026-12-25 in #4569, superseding #1939's navigation exemption).

## Legacy findings

- **Living HP:** only creating or joining a quest room requires HP above 0 (`lib/quest.cgi:479,902`). Town and facility actions run regardless (`lib/system.cgi:639–655`), so a dead character can still bank, trade or sleep at home to recover full HP and MP (`lib/sleep.cgi:32`).
- **Sleep:** `party.cgi:14` routes any remaining sleep to `sleep.cgi`, yet rescue is accepted during sleep and adds a penalty (`rescue.cgi:53–65`).
- **Action wait** (`$act_time`): while it runs, every registered `＠` action is rejected, navigation and continuations included (`lib/system.cgi:637–655`). The catalog's `WaitExempt` records, with legacy evidence, each action that is exempt or starts no wait; a success answered by a private `$mes` ([place log](../architecture/place-log.md#writers)) or a non-`auto_reload` navigation outcome (same-place `＠いどう`/`＠まち`, Home child plain-form returns, `monster_book`/mailbox/notices/Replay, and UI subject deselection) releases the wait, and `＄すろっと`'s tenth of `$act_time` truncates to none (`casino.cgi:552–554`, `lib/system.cgi:159`). The ScheduledAction cooldown gate is a separate mechanism ([Scheduled work lifecycle](../architecture/valkey-keyspace.md#scheduled-work-lifecycle)).
