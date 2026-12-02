# Guild versus Guild (GvG) Live Battle Design

The [GvG publication contract](../architecture/transient-run-state.md#gvg-reward-publication) owns reward and departure recovery. [#1868](https://github.com/witchcraze/party2re/issues/1868) tracks the gap between the current batch round engine and legacy player-command combat.

## Prize pool and round rewards

- Before the first round, joining adds 1 GP to the prize pool and leaving a surviving room subtracts 2 GP. Legacy applies the subtraction without a floor, so repeated joins and departures can make the pool negative and reduce the final guild award (`party2/lib/_battle.cgi:1236–1240`, `party2/lib/system.cgi:1357`). [#2534](https://github.com/witchcraze/party2re/issues/2534) tracks the proposed balance change.
- A match-deciding win runs the final payout without the intermediate 3 GP bonus. The round cutoff and no-survivor branches do not run the final payout, so they award no prize or medal. Earlier round GP is retained (`party2/lib/vs_guild.cgi:67–85,112–128,170–195`).
- Legacy awards `kill_p` to the surviving attacker when a stronger opponent stays defeated (`party2/lib/_battle.cgi:207–232`). GvG records those defeats in `characters.pvp_wins`.

## Standings

The current Go standings counter `victory_points` tracks cumulative GvG rewards separately from spendable guild GP. Other guild activities and point decay affect only the spendable balance. [#2752](https://github.com/witchcraze/party2re/issues/2752) tracks removal of the standings counters and leaderboard.
