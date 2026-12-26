# King Sealing Battles Design (封印戦)

Sealing rooms (`vs_king.cgi`, `stage/king1..10.cgi`, `king99.cgi`) are a room library (`internal/boss`) on the shared run host ([system-opened rooms](../architecture/transient-run-state.md#system-opened-rooms)).

## Rules and decisions

- `king1`–`king10` admit up to 6 players and `king99` 4: the legacy boss NPC takes one extra slot (`p_join+1`, counted from 1).
- Repeated `@treasures` entries are draw weights, not a unique list. See [treasure delivery and loss](depot.md#delivery-capacity-by-caller).
- Crystals: each defeated enemy's multiplier measures the time since the unseal clock, not since the battle or room start (`_battle.cgi:145–173`). Every unseal rewrites the clock (`vs_monster.cgi:224`), so a battle already in progress sees the restarted clock; with no clock the multiplier is 1×.
- Dejon writes only `lib` and Tired to the banished player (`vs_king.cgi:80–98`), so they keep the HP/MP they joined with. Its removal from `@members` does not last: `npc_turn` restores the party it saved before the action (`_npc_action.cgi:141–151`). The fallen line stays in the NPC color, on neither side, until something rebuilds the list from both sides, usually the next NPC response. Until then it holds its place, another Dejon charges it again, and にげる while watching settles it as a member's exit.
- The king5 leader's `あやつる` (job 96) only renames and recolors its target, but member lines are keyed by name (`_battle.cgi:453–548`), so a puppeted player leaves the room's members while its puppet fights on: the player can only flee, by the spectator path that writes nothing back (`_battle.cgi:654–665,1201–1206`).
- The celebration crowd (`_win_vs_king.cgi`) and the opening of rooms after an unseal run only for the request that confirms its own commit; a lost acknowledgement or a receipt replay runs neither. [Event Plaza](eventplaza.md#sealing-crowd) owns the crowd.

## Unseal-to-Sealing-Room Lifecycle

MaoCount and the unseal clock commit with the settlement of the [Adventure unseal event](adventure.md#combat-travel-and-encounter-replacement).

- A stage never has two rooms: `make_vs_king` skips a stage whose quest directory exists (`vs_monster.cgi:168`), and an idle room is deleted only when the room list is read (`quest.cgi:86–90`). An idle but unlisted room therefore blocks its stage's reopening until a listing deletes it; natively the scheduled idle sweep stands in for the listing ([Adventure](adventure.md#earnings-and-inactivity-evidence)).
- The last exit deletes the room only when its leader boss is defeated, before or after sealing (`_battle.cgi:1331`). `＠にげる` writes the room log (`party.cgi:25`), so every exit, the last included, restarts the idle clock of a room that survives.
