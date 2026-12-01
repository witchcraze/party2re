# Dungeon Exploration and Maps

Dungeon behavior is defined by legacy `lib/vs_dungeon.cgi` and the selected
`map/<dungeon>/<map>.cgi`, including its event subroutines. Map symbols alone
do not describe every event. Current Go is in `internal/dungeon`. References
are relative to `party2/` at legacy revision
`ff97fc549932a146cc945d7edf71b44c868a840e`; the inspected files are unchanged at
checkout revision `3bebb8872f521410396aa090818d573173224ea1`.

## Blocking chests

**Pitfall:** the `$event ne '宝'` exception in `_susumu` never frees unopened
chests ([treasure contract](#treasure-inspection-and-delivery)). Map0 `event_2` appends
`2` to the flags and never sets `$event` to `宝` (`map/0/1.cgi:16`). With chests
present, `add_battle_action` registers only `しらべる`, so the dispatcher also
rejects movement (`vs_dungeon.cgi:37–48,77–80`; `_battle.cgi:640`). Escape stays
a separate action; letting movement abandon chests would be a departure.

## Start admission

**Decision (#1774, #1955).** Original players saw the selection menu, so its
thresholds (`quest.cgi:209,233–241`) apply rather than the looser server
formula (`quest.cgi:526–537`). Only the leader is checked; joiners are not gated
(`add_member`, `quest.cgi:928–1079`). The listing shows only maps the viewer may
start as leader, and a start the listing would hide is rejected.

## Retired synthetic catalog

**Decision (#1958).** The synthetic `dungeon-01`–`dungeon-03` catalog had no legacy counterpart and was removed, together with its per-character record table. `dungeon_expedition_history` keeps old catalog rows because it is the settlement claim; history reads never resolve `dungeon_id` against the catalog.

## Native map contract

**Decision (#1202).** It extends the existing Dungeon owner and ports, without a
script engine, legacy runtime or a second run store.

### Per-request stage loads

**Decision (#3196, 2026-12-01).** This is an approved departure from legacy that
will not be implemented. Legacy map files load one of their stage files on every
request (`map/4/1.cgi:33–34`, `map/6/_data.cgi:2–3`), including moves with no
encounter or treasure. Native draws the stage only when an encounter, boss,
treasure or treasure retry uses it. Players see no difference: each CGI request
runs in a new process with its own seed, and a request's stage serves only that
request. Draws are uniform either way.

### Native schema and transition boundary

Semantic requirements, not fixed Go types; each map adds only the facts it
needs. Command atomicity, receipts, explicit combat, personal exit and idle
cleanup belong to the [run host](../architecture/transient-run-state.md#dungeon-on-the-run-host-2121);
a map event changes the room's state and never resolves a battle.

- **Map definition.** Keep movement eligibility, visible appearance and event
  behavior separate: a displayed wall may be traversable, and `D` does not
  globally mean stairs.
- **Event state.** Typed per-map run state distinguishes one-time triggers,
  keys/doors, reversible switches, selected routes and counters, never a legacy
  flag string. Shared cross-floor events reuse one state identity. Accepted
  random choices are saved with the step, so reload and stale requests never
  redraw them.
- **Exhaustion.** Derived from the round and the selected map's limit. A
  rejected limit move changes nothing and draws no RNG; the run stays active
  with Escape and required combat/inspection continuations. Legacy never ends a
  quest because every ally fell (`_trap_d` sets HP to 0 without ending it).

A room opens at round 0. Only the leader's first `すすむ` advances it to round
1, and it dispatches nothing, so map0's limit of 20 permits only 19 moves
(`vs_dungeon.cgi:57–103`).

**Floor changes.** The selected map, round, position and flags are one saved
header (`_battle.cgi:464,521`); the next request loads the new map file with its
own `$max_round` (`vs_dungeon.cgi:23–28`). A map change resets none of them, so
the party keeps its coordinate, the round continues under the destination's
limit, and flags stay run-wide across floors. As with a warp, the landing cell
dispatches nothing until a later move enters it.

### Observation and API ownership

Map observations expose only the actor-authorized projection: visible cells,
current position/round/limit, movement availability and verified continuations.
They must not expose hidden traversability, undiscovered event identifiers,
future routes or the full private event-state map. GET/refresh performs no event
dispatch, RNG draw, reward delivery or exploration mutation. For map0, `I` is
displayed as a wall when in view, including after traversal; being the current
position displays the party marker. There is no source-backed permanent reveal
flag (`map/0/1.cgi:14–16`, `vs_dungeon.cgi:114–129`); map5's lever reveals its
`I` (`map/5/1.cgi:18–20`).

Map16 mining is the only map-owned command.

### Treasure inspection and delivery

**Decision (#1762, 2026-11-13).** Players get what the original gave them: each
member opens a chest themselves and receives its item at once, in the run host's
command transaction ([#2121](../architecture/transient-run-state.md#dungeon-on-the-run-host-2121)).

- **Finding:** unlike the [per-request stage load](#per-request-stage-loads),
  maps 11 and 12 load their stage inside the treasure event (`map/11/1.cgi:34–36`).
  Job 78's retry is a later request, so it has no table and its chests hold only
  the weekday orb (`_npc_action.cgi:543–549`).
- **Finding (allowance):** legacy keeps only the map symbol of the actor's last
  opening, reset on joining (`_npc_action.cgi#shiraberu`, `quest.cgi#get_battle_line`).
  Opening at an event with that same symbol needs item 215. This covers a second
  chest at the same event, and also a later floor's event with the same symbol
  unless the actor opened at another symbol in between, so native treasure events
  carry their legacy symbol as the allowance key. The Dungeon check precedes the
  fixed-chest check, so fixed chests (map13 EX, map16) share this allowance.
- **Gap.** Chests are attackable enemies, as in legacy, but content-revealing
  skills and event seals on chest attacks await
  [#3180](https://github.com/witchcraze/party2re/issues/3180). A map whose chest
  source is not bound yet ([shared gaps](#map-events-and-restoration-units)) has
  chests nobody may open; destroying them is the only way on.

### Defeat rewards

**Decision (#1957).** Every defeat runs the shared `defeat` routine
(`_battle.cgi:140–277`) in the run host's explicit combat, with the
[shared earnings, stock and levelling rule](adventure.md#earnings-and-inactivity-evidence).

- **Finding:** Dungeon never sets `$win`; the quest header's field stays 0
  (`quest.cgi:639`). A strong kill therefore always counts as a monster kill
  (`kill_m`), and recruitment always rolls.
- **Finding:** `is_strong` compares against `%m`, the killer's record, whose
  stats exclude equipment (`depot.cgi:87` adds the weapon separately).

### Enemy summons

**Finding:** `_add_enemy` (`_skill.cgi:9832–9861`) does nothing on stages 13 and
17. Stages 14–16 summon from their `_data.cgi`, except map16's `_1` and `__1`
(`__data.cgi`, `___data.cgi`), even where a floor's own events load another file:
map15's main floor, `_1` and `_2` and map16's `__2` use `__data.cgi`. Every other stage
summons from the Adventure stage file of its own number, not from the map's
encounter pools. Summons on map16's `__1` stay gated until its `___data.cgi` is
transcribed ([#2943](https://github.com/witchcraze/party2re/issues/2943)).

## Map events and restoration units

Each section records one map's decisions and non-obvious findings. A restored
map without a section has none beyond its code and tests; unrestored maps are
tracked by their own Issues. Numeric and letter identifiers here are evidence
pointers, not native enums.

Narration belongs to the Dungeon log ([#948](https://github.com/witchcraze/party2re/issues/948)).
Maps 15–17 lack chest contents, without which their chests cannot be opened
([treasure contract](#treasure-inspection-and-delivery);
map15 [#2451](https://github.com/witchcraze/party2re/issues/2451),
map16 [#2944](https://github.com/witchcraze/party2re/issues/2944),
map17 [#2455](https://github.com/witchcraze/party2re/issues/2455)).

### Map13 channel puzzle and routes

Decision [#1774](https://github.com/witchcraze/party2re/issues/1774). File references
are relative to `party2/map/13/` at the legacy revision above.

- **Disclosure persists for every member,** matching the shared party log. The run
  keeps the last disclosed target and whether a reroll happened since. Observation
  never shows an undisclosed target or route odds.
- **Colors become names.** Legacy marks an active channel only by coloring its
  star. The tile projection has no color, so it shows the color's name instead.
- **L counts non-digit flags at request start** (`$len`, `_1.cgi:21–25`), not
  channels: 3 + k plus every destination event already consumed.
- **The normal route's top treasure is unreachable.** Its gate k > 3 needs k = 4,
  which always routes to EX (`_1.cgi:47–87`).
- **The EX boss installs the phantom default field before its group** and the
  special boss field after it. Both last for the run (`_EX.cgi:39–46`).

### Map16 crystal mine and sealed floors

Decision [#1777](https://github.com/witchcraze/party2re/issues/1777): reproduce the
original without departures. The weekday is read in JST from the accepted
step's time, as for the treasure orb. File references are relative to `party2/map/16/` at the legacy
revision above. The `__1` site and the `__2`/`__1` events are open
([#2943](https://github.com/witchcraze/party2re/issues/2943)).

- **Mining also works on `9`.** It follows the site flag, not the position, and
  `9` is entered only from `H`, whose flag stays set (`__1.cgi:26–28,36–45`).
- **A mined treasure frees every allowance.** `_reset_event` clears each roster
  member's last-opening symbol, including the actor's own (`1.cgi:79–83`,
  `lib/system.cgi:861–867`). Every member may then open one chest of each mined
  treasure without item 215.
- **`Z` installs `sealed` before its group and the special boss field after it.**
  Both last for the run, as with map13's EX boss (`__1.cgi:29`). The `z`
  transition has already installed `sealed` (`__2.cgi:41`).
