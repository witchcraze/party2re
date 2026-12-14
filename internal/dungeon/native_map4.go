package dungeon

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

// NativeMap4ID is the attrition maze (legacy map/4, seven initial variants).
const NativeMap4ID = "native-map-4"

// nativeMap4Grids transcribe map/4/1.cgi–7.cgi with their legacy symbols.
var nativeMap4Grids = [][]string{
	{"SM000010bB2", "11011010134", "00010010111", "01110110100", "00010H10001", "11011111101", "00000000100", "01101010001", "01101011111", "0000100000H"},
	{"SM000010Bb2", "11011010113", "00010010014", "01110111011", "00010001000", "11011101101", "00001000100", "01101010001", "01101011111", "0000100000H"},
	{"SM000010Bb2", "11011010113", "00010010014", "01110111011", "00010001000", "11011101110", "00001000110", "01101010010", "01101011110", "00H01000000"},
	{"SM000010bB2", "11011010134", "00010010111", "01110110100", "00010H10001", "11011111100", "00000000101", "0111111H100", "01100011110", "00001000000"},
	{"SM00001432B", "1101101111b", "00010010H10", "01110110110", "00010H10000", "11011111110", "00000000100", "0110111H101", "01111011101", "00000000000"},
	{"SM000010Bb2", "11011010113", "00010010014", "01110111011", "00010001000", "11011101101", "00000001000", "01111111011", "0100000101H", "00010100000"},
	{"SM000010Bb2", "11011010113", "00010010014", "01110111011", "00010001000", "11011101110", "00000001H10", "01111111010", "01000001010", "00010100000"},
}

// Passages charge the mover instead of spawning (1.cgi:24), and every H shares one flag.
var nativeMap4Events = map[byte]mapEvent{
	'0': {action: attritionEvent{}},
	'M': {action: narrated{NarrateMazeWarning, keyEvent{}}, perSymbol: true},
	'H': {action: narrated{NarrateDeadEndGift, recoveryEvent{}}, perSymbol: true},
	'b': {action: announcedBoss},
	'2': {action: treasureEvent{pools: stageTreasures(4, 8)}, perSymbol: true},
	'3': {action: treasureEvent{pools: stageTreasures(4, 8)}, perSymbol: true},
	'4': {action: treasureEvent{pools: stageTreasures(4, 8)}, perSymbol: true},
}

// nativeMap4 has round limit 70 and the menu threshold for dungeon 4 (job level 9).
// Each event loads one of stages 4–8 (int(rand(5) + 4)).
func nativeMap4() Dungeon {
	pools := stagePools(4, 8)
	marks := map[byte]string{'B': "◎", 'b': "◎", '2': "宝", '3': "宝", '4': "宝"}
	variants := variantFloors(Floor{Pools: pools, Marks: marks, events: nativeMap4Events}, nativeMap4Grids)
	return Dungeon{
		ID:             NativeMap4ID,
		Name:           "命削りの大迷路",
		RoundLimit:     70,
		LeaderJobLevel: 9,
		Variants:       variants,
		SummonPool:     stagePool(4),
	}
}

// randomSourceAdapter lends a map event's draws to the shared battle effects.
type randomSourceAdapter struct{ src RandomSource }

func (a randomSourceAdapter) Intn(n int) int   { return a.src.Intn(n) }
func (a randomSourceAdapter) IntN(n int) int   { return a.src.Intn(n) }
func (a randomSourceAdapter) Float64() float64 { return a.src.Float64() }

// attritionLoss is int(MaxHP × 0.02 + 0.5), exact in integers.
func attritionLoss(r *Run, actor *corecharacter.Character) int {
	maxHP := actor.Stats.MaxHP
	if a := r.Actor(actor.ID); a != nil {
		maxHP = a.MaxHP
	}
	return (2*maxHP + 50) / 100
}

// recoverOne is map4 event_H. Its call forwards the direction name as the
// target, which _check_party treats as unspecified: a uniform roster member,
// fallen ones redirected to the actor (vs_dungeon.cgi:75,101;
// _skill.cgi:9635–9638). Half the time HP, otherwise MP, base 40.
func recoverOne(r *Run, actor *corecharacter.Character, rng RandomSource) error {
	healHP := rng.Float64() < .5
	return rosterHeal(r, actor, func(state *corebattle.LifetimeState, c *corebattle.EffectContext, g randomSourceAdapter) error {
		effect := corebattle.TargetEffect{Payload: corebattle.CallbackPayload{Number: 40}}
		apply := state.ApplyMPHealing
		if healHP {
			apply = state.ApplyHealing
		}
		_, err := apply(c, effect, g)
		return err
	}, rng)
}

// partyHeal is _heals(base, '無'): every living member through the shared
// party-heal routine with the actor's modifiers (map6).
func partyHeal(r *Run, actor *corecharacter.Character, base float64, rng RandomSource) error {
	return rosterHeal(r, actor, func(state *corebattle.LifetimeState, c *corebattle.EffectContext, g randomSourceAdapter) error {
		_, err := state.ApplyPartyHealing(c, base, corebattle.CategoryUntyped, g)
		return err
	}, rng)
}

// partyMPHeal is _mp_hs(base, '無'): _mp_h on every roster member in order.
func partyMPHeal(r *Run, actor *corecharacter.Character, base float64, rng RandomSource) error {
	return rosterHeal(r, actor, func(state *corebattle.LifetimeState, c *corebattle.EffectContext, g randomSourceAdapter) error {
		for _, id := range c.PartyIDs {
			effect := corebattle.TargetEffect{TargetID: id, Category: corebattle.CategoryUntyped, Payload: corebattle.CallbackPayload{Number: base}}
			if _, err := state.ApplyMPHealing(c, effect, g); err != nil {
				return err
			}
		}
		return nil
	}, rng)
}

// rosterState builds a LifetimeState and ordered member IDs from the saved roster.
func rosterState(r *Run) (corebattle.LifetimeState, []string, []*corebattle.LifetimeActor) {
	var actors []corebattle.LifetimeActor
	var ids []string
	var refs []*corebattle.LifetimeActor
	r.eachAlly(func(a *corebattle.LifetimeActor) {
		ids = append(ids, a.ID)
		refs = append(refs, a)
		p := corebattle.Participant{ID: a.ID, Name: a.Name, TeamID: "allies", HP: a.HP, MaxHP: a.MaxHP, MP: a.MP, MaxMP: a.MaxMP, ItemDefinitionIDs: a.ItemDefinitionIDs}
		actors = append(actors, corebattle.LifetimeActor{Participant: p, Tension: 1, Hit: 95})
	})
	return corebattle.LifetimeState{Actors: actors}, ids, refs
}

// rosterHeal runs one healing effect on the saved roster and saves the
// per-member HP and MP changes and their narration back to r.
func rosterHeal(r *Run, actor *corecharacter.Character, heal func(*corebattle.LifetimeState, *corebattle.EffectContext, randomSourceAdapter) error, rng RandomSource) error {
	state, ids, refs := rosterState(r)
	c := &corebattle.EffectContext{TargetContext: corebattle.TargetContext{ActorID: actor.ID, PartyIDs: ids}}
	if err := heal(&state, c, randomSourceAdapter{rng}); err != nil {
		return err
	}
	r.Battle.Narrate(state.TakeNarration()...)
	for i, a := range refs {
		if d := state.Actors[i].HP - a.HP; d != 0 {
			a.HP = min(max(a.HP+d, 0), max(a.MaxHP, a.HP))
		}
		if d := state.Actors[i].MP - a.MP; d != 0 {
			a.MP = min(max(a.MP+d, 0), max(a.MaxMP, a.MP))
		}
	}
	return nil
}
