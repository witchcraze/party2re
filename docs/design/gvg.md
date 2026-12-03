# Guild versus Guild (GvG) Live Battle Design

The [GvG lobby publication contract](../architecture/transient-run-state.md#gvg-lobby-publication) owns lobby departure recovery and the handoff. Matches still resolve rounds on the batch engine until [#2754](https://github.com/witchcraze/party2re/issues/2754) cuts them over to the run-host room library.

## Prize pool and rewards

- Before the first round, joining adds 1 GP to the prize pool and leaving a surviving room subtracts 2 GP. Legacy applies the subtraction without a floor, so repeated joins and departures can make the pool negative and reduce the final guild award (`party2/lib/_battle.cgi:1236–1240`, `party2/lib/system.cgi:1357`). [#2534](https://github.com/witchcraze/party2re/issues/2534) tracks the proposed balance change.
- Rounds follow the [PvP round rules](pvp.md#rules-and-open-gaps): round 11 is played but never counted, so a match undecided after round 10 pays no pool, participant GP or medal.
- **Non-obvious legacy behavior:** a color pays the guild of its last create or join record, and leaving keeps the record (`party2/lib/quest.cgi:870–874,1081–1095`, `party2/lib/vs_guild.cgi:157–167`). After a guild gives up its color, a member of the guild that takes it over can join and leave, and the color's remaining members then win GP and the medal for that guild.
- **Non-obvious legacy behavior:** `give_bet` adds 4 GP to the guild of every entry in `@members` (`party2/lib/vs_guild.cgi:186–189`). Allied summons are entries with their summoner's color, so each summon earns that guild another 4 GP.

## Standings

The Go standings counters (`wins`, `losses`, `draws`, `victory_points`) have no legacy source; only the medals do. The run-host room library writes guild GP and medals only. [#2752](https://github.com/witchcraze/party2re/issues/2752) tracks removal of the counters and leaderboard.
