# Guild versus Guild (GvG) Live Battle Design

See the [GvG lobby publication contract](../architecture/transient-run-state.md#gvg-lobby-publication) for admission, departure recovery and handoff.

## Prize pool and rewards

- Legacy permits a negative prize pool. Repeated joins and departures can reduce the final guild award (`party2/lib/_battle.cgi:1236–1240`, `party2/lib/system.cgi:1357`). [#2534](https://github.com/witchcraze/party2re/issues/2534) tracks the proposed balance change.
- Rounds follow the [PvP round rules](pvp.md#rules-and-open-gaps). An undecided match pays no pool, participant GP or medal.
- A guild that takes over a color can receive that color's rewards without a member in the match. Leaving keeps the guild's record, and the guild check records it even if the roster rejects the join (`party2/lib/quest.cgi:964–1006,1082–1096`, `party2/lib/vs_guild.cgi:157–167`).
- **Non-obvious legacy behavior:** `give_bet` adds 4 GP to the guild of every entry in `@members` (`party2/lib/vs_guild.cgi:186–189`). Allied summons are entries with their summoner's color, so each summon earns that guild another 4 GP.
