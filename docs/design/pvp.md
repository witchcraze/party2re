# Colosseum PvP (Real-time 8-Player Bet & Split Color Battles)

The Colosseum reconstructs `party2/lib/vs_player.cgi` and `party2/lib/quest.cgi:type=4`. See [PvP financial publication](../architecture/transient-run-state.md#pvp-financial-publication) and [run commands](../architecture/client-agent-api.md#normal-run-commands-and-recovery).

## Rules and Open Gaps

- **`@きっく` (`pvp_kick`) — Decision (#2586):** keep legacy forfeiture. A kicked member's bet stays in `prize_pool` (`_skill.cgi:796–837`), unlike the pre-start `@にげる` refund (`_battle.cgi:1230–1234`).
- **Inactivity (`quest.cgi:86–91,172–184`, `_battle.cgi:453–461`):**
  - **Non-obvious legacy behavior:** `quest.cgi:928–1079` (`add_member`) writes join messages to `$logdir/quest.cgi` rather than the room's `log.cgi`, so joining does not refresh the inactivity clock.
  - **Decision (#2343, #2987):** GET stays read-only, so the scheduled worker sweeps overdue rooms in place of legacy's cleanup on every quest-list view (`quest.cgi:80–91`); mutating accesses still time out a room they reach first. Each remaining member's sleep hour counts from their persisted last gameplay save (`last_gameplay_at + 3600s`, matching `sleep.cgi:19`), skipping the sleep lock—but not `pending_wake`—when already elapsed and never shortening a longer sleep.
- **Rounds on the run host (`vs_player.cgi:73–216`):**
  - **Non-obvious legacy behavior:** the `$round > 10` check (`vs_player.cgi:101`) runs before the tally and the round counter increments only at the end (`:181`). Round 11 is therefore played, but its result is never counted.
  - **Non-obvious legacy behavior:** the waits `かいし` gives other members and the starter's doubled `$act_time` (`vs_player.cgi:175–179`) only drive the client countdown. The action gate stays `$ms{$m}{time}` plus `$speed` (`_battle.cgi:641`).
  - **Non-obvious legacy behavior:** `give_bet` divides the pool by every member of the winning color in `@members` (`vs_player.cgi:190–208`), allied summons included. Only players receive a share because `send_money` skips names without a user file (`system.cgi:847`). The remainder is lost.
