# Colosseum PvP (Real-time 8-Player Bet & Split Color Battles)

The Colosseum reconstructs `party2/lib/vs_player.cgi` and `party2/lib/quest.cgi:type=4`. See [PvP financial publication](../architecture/transient-run-state.md#pvp-financial-publication) and [run commands](../architecture/client-agent-api.md#normal-run-commands-and-recovery).

## Rules and Open Gaps

- **`@きっく` (`pvp_kick`) — Decision (#2586):** keep legacy forfeiture. A kicked member's bet stays in `prize_pool` (`_skill.cgi:796–837`), unlike the pre-start `@にげる` refund (`_battle.cgi:1230–1234`).
- **Inactivity (`quest.cgi:86–91,172–184`, `_battle.cgi:453–461`):**
  - **Non-obvious legacy behavior:** `quest.cgi:928–1079` (`add_member`) writes join messages to `$logdir/quest.cgi` rather than the room's `log.cgi`, so joining does not refresh the inactivity clock.
  - **Decision (#2343, #2987):** GET stays read-only, so the scheduled worker sweeps overdue rooms in place of legacy's cleanup on every quest-list view (`quest.cgi:80–91`); mutating accesses still time out a room they reach first. Each remaining member's sleep hour counts from their persisted last gameplay save (`last_gameplay_at + 3600s`, matching `sleep.cgi:19`), skipping the sleep lock—but not `pending_wake`—when already elapsed and never shortening a longer sleep.

## PvP and GvG rounds

- Offer 1–3 wins but accept 1–4 on submission. Both legacy forms stopped at 3, yet both handlers stored 4 and both matches honored it as the victory threshold (`party2/lib/quest.cgi:280–284,442,460,544,801,856`, `vs_player.cgi:132`, `vs_guild.cgi:98`).
- Round 11 is played but never counted. The limit check precedes the tally and the counter advances at the end (`vs_player.cgi:101,181`, `vs_guild.cgi:67,151`).
- The other members’ waits and the starter’s doubled wait affect only the countdown (`vs_player.cgi:175–179`, `vs_guild.cgi:145–149`). The action gate uses the member’s time plus speed (`_battle.cgi:641`).
- In PvP, allied summons dilute the winning share. They count in the divisor but cannot collect without a user file. The remainder is lost (`vs_player.cgi:190–208`, `system.cgi:847`).
