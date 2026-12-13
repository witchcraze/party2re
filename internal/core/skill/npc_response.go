package skill

import (
	"slices"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
)

// RegisterNPCCallbacks adds the ordinary NPC-only tables to the shared job and
// gem definitions. Supply fresh shared contexts for this NPC response.
func (d *BattleDefinitions) RegisterNPCCallbacks(shared PlayerCallbackContexts, frame *corebattle.CallbackContext) {
	damage, death := *frame.Damage, frame.Defeat
	var reset *corebattle.EquipmentResetContext
	if death != nil {
		reset = &death.EquipmentResetContext
	}
	if shared.Roster != nil {
		roster := *shared.Roster
		roster.DamageContext, roster.Death = damage, death
		shared.Roster = &roster
	}
	d.RegisterPlayerCallbacks(shared, len(frame.PartyIDs))
	d.RegisterNPCJobs(shared.Roster)
	d.RegisterNPCStatus(&corebattle.NPCStatusContext{DamageContext: damage, Death: death})
	d.RegisterNPCJob97(&corebattle.NPCJob97Context{DamageContext: damage, EquipmentReset: reset})
	d.RegisterNPCJob98(&corebattle.NPCJob98Context{DamageContext: damage, EquipmentReset: reset})
	d.RegisterNPCJob402(&corebattle.NPCJob402Context{DamageContext: damage, Death: death})
	d.RegisterNPCJob405(&corebattle.NPCJob405Context{DamageContext: damage, Death: death})
	d.RegisterNPCJob407(shared.Roster)
	// Job96's クールジョーク is job8's body under the same source name.
	puppet := corebattle.NPCJobEntries(96)
	d.Invocations.JobTables[96] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{puppet}}
	d.Invocations.Entries[puppet[0].ID], d.Invocations.Entries[puppet[1].ID] = corebattle.NPCJob96Puppet, d.Invocations.Entries["job-8-entry-8"]
	for job, definition := range map[int]func(string) corebattle.CallbackDefinition{
		100: func(id string) corebattle.CallbackDefinition {
			return corebattle.NPCJob100Definition(id, shared.RequesterKills)
		},
		400: corebattle.NPCJob400Definition, 406: corebattle.NPCJob406Definition, 408: corebattle.NPCJob408Definition,
		444: corebattle.NPCJob444Definition,
		501: corebattle.NPCJob501Definition, 502: corebattle.NPCJob502Definition, 504: corebattle.NPCJob504Definition,
		505: func(id string) corebattle.CallbackDefinition {
			return corebattle.NPCJob505Definition(id, shared.Roster)
		},
		506: corebattle.NPCJob506Definition, 507: corebattle.NPCJob507Definition,
	} {
		entries := corebattle.NPCJobEntries(job)
		d.Invocations.JobTables[job] = corebattle.CallbackTable{Variants: [][]corebattle.CallbackEntry{entries}}
		for _, entry := range entries {
			d.Invocations.Entries[entry.ID] = definition(entry.ID)
		}
	}
	// Two-table jobs select their table when it is built.
	for job, table := range map[int]struct {
		variants   [2][]corebattle.CallbackEntry
		selected   func(*corebattle.LifetimeState, *corebattle.CallbackContext) int
		definition func(string, *corebattle.RosterContext) corebattle.CallbackDefinition
	}{
		404: {corebattle.NPCJob404Variants(), corebattle.NPCJob404Variant, corebattle.NPCJob404Definition},
		503: {corebattle.NPCJob503Variants(), corebattle.NPCJob503Variant, corebattle.NPCJob503Definition},
	} {
		d.Invocations.JobTables[job] = corebattle.CallbackTable{Variants: table.variants[:], Select: table.selected}
		for _, entry := range slices.Concat(table.variants[:]...) {
			d.Invocations.Entries[entry.ID] = table.definition(entry.ID, shared.Roster)
		}
	}
	d.RegisterNPCOrderedReset(&corebattle.NPCOrderedResetContext{DamageContext: damage, EquipmentReset: reset})
	d.RegisterGemCallbacks(shared, frame.Damage)
}

// RegisterGemCallbacks binds the gem bodies and non-job wrappers that custom
// slots and delegation dispatch to; player and NPC compositions share them.
func (d *BattleDefinitions) RegisterGemCallbacks(shared PlayerCallbackContexts, damage *corebattle.DamageContext) {
	d.RegisterDamageGems(damage)
	d.RegisterRecoveryStatGems(&damage.EffectContext)
	d.RegisterDefenseGems()
	d.RegisterSummonAppearanceGems(shared.Roster, shared.Transformations)
	d.RegisterNonJobInvocations()
}

// ApplyNPCOperation binds fresh definitions for the selected NPC. Use the mode
// seed for a new request and the returned seed for another response in it.
// register builds ports on the working state and frame without mutating caller
// inputs; ports that write state must write that working state.
func ApplyNPCOperation(s *corebattle.LifetimeState, op corebattle.NPCOperation, seed []corebattle.CallbackBinding, register func(*BattleDefinitions, *corebattle.LifetimeState, *corebattle.CallbackContext), rng random.Generator) (corebattle.NPCOperationResult, error) {
	if register == nil {
		return corebattle.NPCOperationResult{}, corebattle.ErrInvalidRequest
	}
	return s.ApplyNPCOperation(op, seed, func(s *corebattle.LifetimeState, frame *corebattle.CallbackContext) (corebattle.NPCActionPlan, error) {
		var d BattleDefinitions
		register(&d, s, frame)
		return d.npcChoicePool(s, frame, seed)
	}, rng)
}
