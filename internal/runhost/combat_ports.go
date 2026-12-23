package runhost

import (
	"slices"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/core/skill"
)

// runPorts are rebuilt for every operation from the saved run and requester.
type runPorts struct {
	damage corebattle.DamageContext
	defeat *corebattle.DefeatContext
	status *corebattle.StatusContext
	// requesterID names the player whose request an NPC response answers;
	// `%m` (its held item) stays the requester's during npc_turn.
	requesterID string
	// requesterIcon is the requester's resolved appearance ($m{icon}), worn
	// costume when active or job appearance otherwise.
	requesterIcon string
}

// field is the operation's field at load; a player's kill under fortress heals
// the defeated member's side (_battle.cgi:282).
func newRunPorts(frame corebattle.TargetContext, level *int, seals *corebattle.WeaponSealTable, field string, rewards *corebattle.DefeatRewards, npc bool, rng random.Generator) runPorts {
	defeat := &corebattle.DefeatContext{
		EquipmentResetContext: corebattle.EquipmentResetContext{TargetContext: frame, RequesterLevel: level, Seals: seals},
		Rewards:               rewards,
		FieldAtLoad:           field,
		Fortress:              corebattle.FortressDefeat(rng),
	}
	effect := corebattle.EffectContext{TargetContext: frame, RequesterLevel: level, ActorNPC: npc}
	status := &corebattle.StatusContext{EffectContext: effect, Defeat: defeat}
	defeat.Deaths = status
	return runPorts{
		damage: corebattle.DamageContext{EffectContext: effect},
		defeat: defeat,
		status: status,
	}
}

func (p *runPorts) bindEffectDamage(state *corebattle.LifetimeState, damage *corebattle.DamageContext, dst *corebattle.EffectContext) {
	if dst == nil {
		return
	}
	if damage == nil {
		damage = &p.damage
	}
	dst.Damage = func(target corebattle.TargetContext, hit corebattle.TargetEffect, rng random.Generator) error {
		return p.applyEffectDamage(damage, dst, target, func(dmg *corebattle.DamageContext) error {
			_, err := state.ApplyDamage(dmg, hit, rng)
			return err
		})
	}
}

func (p *runPorts) applyEffectDamage(damage *corebattle.DamageContext, dst *corebattle.EffectContext, target corebattle.TargetContext, apply func(*corebattle.DamageContext) error) error {
	dmg := *damage
	if dmg.Defeat == nil {
		dmg.Defeat = p.defeat
	}
	var defeatCursor corebattle.TargetCursor
	if dmg.Defeat != nil {
		defeatCursor = dmg.Defeat.Cursor
	}
	dmg.EffectContext, dmg.TargetContext = *dst, target
	err := apply(&dmg)
	*dst = dmg.EffectContext
	if err == nil {
		if damage.End.DarknessDebit == nil && dmg.End.DarknessDebit != nil {
			debit := *dmg.End.DarknessDebit
			damage.End.DarknessDebit = &debit
		}
		if dmg.Cursor != (corebattle.TargetCursor{}) {
			damage.Cursor = dmg.Cursor
		}
		if dmg.Defeat != nil && dmg.Defeat.Cursor != defeatCursor && dmg.Defeat.Cursor != (corebattle.TargetCursor{}) {
			damage.Cursor = dmg.Defeat.Cursor
		}
	}
	return err
}

func (p *runPorts) callbacks(room RoomCombat, state *corebattle.LifetimeState, requester *corecharacter.Character, inspection map[string]corebattle.InspectionContent, damage *corebattle.DamageContext) skill.PlayerCallbackContexts {
	if damage == nil {
		damage = &p.damage
	}
	d := *damage
	actor := findActor(state.Actors, d.ActorID)
	held := ""
	// The requester's own appearance ($m{icon}), not the actor's current form.
	icon := p.requesterIcon
	if icon == "" {
		if requester != nil {
			icon = corecharacter.JobAppearance(requester.JobID, requester.Gender)
		}
		if icon == "" {
			icon = battle.DefaultActorIcon
		}
	}
	holder := actor
	if p.requesterID != "" {
		holder = findActor(state.Actors, p.requesterID)
	}
	if holder != nil && holder.HeldToolID != nil {
		held = *holder.HeldToolID
	}
	gender := ""
	if requester != nil {
		gender = string(requester.Gender)
	}
	var summons Summons
	if room.Summons != nil {
		summons = room.Summons()
	}
	enemyTeam := summons.EnemyTeamID
	for _, id := range slices.Concat(d.EnemyIDs, d.MemberOnlyIDs) {
		if a := findActor(state.Actors, id); a != nil && (actor == nil || a.TeamID != actor.TeamID) {
			enemyTeam = a.TeamID
			break
		}
	}
	prior := make(map[string]corebattle.TemporaryEffect, len(state.Actors))
	for _, a := range state.Actors {
		prior[a.ID] = a.Temporary
	}
	burn := actor != nil && requester != nil && actor.LateBreathSongBurn(state.Fields.Current(), string(requester.Gender))
	reset := &p.defeat.EquipmentResetContext
	roster := &corebattle.RosterContext{
		DamageContext: d, RequesterItemID: held, EnemyTeamID: enemyTeam,
		EnemyPool: summons.EnemyPool, AppearancePositions: summons.AppearancePositions,
		Hard: summons.Hard, Death: p.defeat, NoEnemySummon: room.Win || summons.Blocked,
		EXPool: summons.EXPool, EXXPool: summons.EXXPool, ReloadDraws: summons.ReloadDraws,
		RebuildPool: summons.RebuildPool, StageLoaded: summons.StageLoaded,
	}
	roster.Status = &corebattle.RosterStatusCallbacks{
		Validate: func(s *corebattle.LifetimeState, target corebattle.TargetContext, e corebattle.TargetEffect, chance float64) error {
			sc := corebattle.StatusContext{EffectContext: roster.EffectContext, Defeat: p.defeat}
			sc.TargetContext = target
			return s.ValidateStatus(&sc, e, chance, false, false, random.Default())
		},
		Execute: func(s *corebattle.LifetimeState, target corebattle.TargetContext, e corebattle.TargetEffect, chance float64, rng random.Generator) error {
			sc := corebattle.StatusContext{EffectContext: roster.EffectContext, Defeat: p.defeat}
			sc.TargetContext = target
			_, err := s.ApplyStatus(&sc, e, chance, false, false, rng)
			roster.EffectContext = sc.EffectContext
			return err
		},
	}
	resources := d
	// shortcut: MonsterForms stays zero-valued (monster-default.svg fallback) until the asset manifest (#654, #729) says which of mon_001–mon_108 exist; legacy shows chr_038 for the rest.
	transform := &corebattle.TransformationContext{EffectContext: d.EffectContext, RequesterIcon: icon, RequesterGender: gender}
	// The area hit continues from the transformation's bound call counts.
	transform.AreaDamage = func(target corebattle.TargetContext, power float64, category corebattle.CallbackCategory, direct bool, rng random.Generator) error {
		return p.applyEffectDamage(damage, &transform.EffectContext, target, func(area *corebattle.DamageContext) error {
			_, err := state.ApplyAreaDamage(area, power, category, direct, rng)
			return err
		})
	}
	mpDrain := &corebattle.ControlMPDrain{
		Validate: func(s *corebattle.LifetimeState, c *corebattle.EffectContext, e corebattle.TargetEffect) error {
			return s.ValidateStatDown(c, e, corebattle.StatMP, random.Default())
		},
		Apply: func(s *corebattle.LifetimeState, c *corebattle.EffectContext, e corebattle.TargetEffect, rng random.Generator) (corebattle.EffectApplication, error) {
			return s.ApplyStatDown(c, e, corebattle.StatMP, rng)
		},
	}
	cb := skill.PlayerCallbackContexts{
		// Operation discovery fills the submitted text and names (operations).
		Arithmetic:          &corebattle.ArithmeticContext{NameKey: skill.OperationNameKey, Defeat: d.Defeat},
		BaseGuard:           &corebattle.BaseGuardContext{DamageContext: d, Status: p.status},
		Martial:             &corebattle.MartialContext{DamageContext: d, Status: p.status},
		BasicMagic:          &corebattle.BasicMagicContext{DamageContext: d},
		Incidental:          &corebattle.IncidentalJobContext{DamageContext: d, Status: *p.status},
		BeastClone:          &corebattle.BeastCloneContext{DamageContext: d, RequesterItemID: held, StatusDefeat: p.defeat},
		Ranged:              &corebattle.RangedContext{DamageContext: d, Status: *p.status},
		SongDanceDrain:      &corebattle.SongDanceDrainContext{DamageContext: d, Status: p.status},
		AdvancedMagic:       &corebattle.AdvancedMagicContext{DamageContext: d, Status: *p.status},
		GuardianHealing:     &corebattle.GuardianHealingContext{DamageContext: d},
		RecoilDarkState:     &corebattle.RecoilDarkStateContext{DamageContext: d, RawDefeat: p.defeat},
		WeaponWeatherStance: &corebattle.WeaponWeatherStanceContext{DamageContext: d, StatusDefeat: p.defeat},
		TimeMixedMagic:      &corebattle.TimeMixedMagicContext{DamageContext: d},
		ProtectiveMagic:     &corebattle.ProtectiveMagicContext{DamageContext: d},
		CounterReset:        &corebattle.CounterResetContext{DamageContext: d, StatusDefeat: p.defeat},
		HybridBreath:        &corebattle.HybridBreathContext{DamageContext: d},
		TreatmentChance:     &corebattle.TreatmentChanceContext{DamageContext: d, Status: *p.status},
		HighPower:           &corebattle.HighPowerContext{DamageContext: d, EquipmentReset: reset},
		TreatmentMischief:   &corebattle.TreatmentMischiefContext{DamageContext: d, Status: *p.status},
		ControlClimax:       &corebattle.ControlClimaxContext{DamageContext: d, PriorTemporary: prior, MPDrain: mpDrain},
		Roster:              roster,
		DuelCrown:           &corebattle.DuelCrownContext{DamageContext: d},
		RitualDance:         &corebattle.RitualDanceContext{DamageContext: d},
		DualAgility:         &corebattle.DualAgilityContext{DamageContext: d, Status: p.status},
		Transformations:     transform,
		MachineFamiliar:     &corebattle.MachineFamiliarContext{DamageContext: d, RequesterGender: gender},
		LateBreathSong:      &corebattle.LateBreathSongContext{DamageContext: d, BurnStrike: burn, Death: p.status},
		Resources:           &resources,
		Revival: &corebattle.RevivalContext{
			TargetContext: d.TargetContext, Defeat: p.defeat,
			Deaths: p.status,
		},
		Status: p.status,
		Reset:  reset,
		Fields: &corebattle.NamedFieldContext{
			DamageContext: d, Death: p.defeat, Roster: roster, RequesterGender: gender, RequesterIcon: icon,
			NameKey: skill.OperationNameKey, EntryKey: func(id string) string { return skill.EntrySourceKey(id, false) },
		},
		Books: &corebattle.BookContext{DamageContext: d},
		Tools: &corebattle.OrdinaryToolContext{DamageContext: d, OrdinaryToolInput: corebattle.OrdinaryToolInput{Inspection: inspection}, EquipmentReset: reset, Death: p.defeat},
	}
	for _, dst := range []*corebattle.EffectContext{
		&damage.EffectContext,
		&cb.BaseGuard.EffectContext,
		&cb.Martial.EffectContext,
		&cb.BasicMagic.EffectContext,
		&cb.Incidental.EffectContext,
		&cb.BeastClone.EffectContext,
		&cb.Ranged.EffectContext,
		&cb.SongDanceDrain.EffectContext,
		&cb.AdvancedMagic.EffectContext,
		&cb.GuardianHealing.EffectContext,
		&cb.RecoilDarkState.EffectContext,
		&cb.WeaponWeatherStance.EffectContext,
		&cb.TimeMixedMagic.EffectContext,
		&cb.ProtectiveMagic.EffectContext,
		&cb.CounterReset.EffectContext,
		&cb.HybridBreath.EffectContext,
		&cb.TreatmentChance.EffectContext,
		&cb.HighPower.EffectContext,
		&cb.TreatmentMischief.EffectContext,
		&cb.ControlClimax.EffectContext,
		&cb.Roster.EffectContext,
		&cb.DuelCrown.EffectContext,
		&cb.RitualDance.EffectContext,
		&cb.DualAgility.EffectContext,
		&cb.Transformations.EffectContext,
		&cb.MachineFamiliar.EffectContext,
		&cb.LateBreathSong.EffectContext,
		&cb.Resources.EffectContext,
		&cb.Status.EffectContext,
		&cb.Fields.EffectContext,
		&cb.Books.EffectContext,
		&cb.Tools.EffectContext,
	} {
		p.bindEffectDamage(state, damage, dst)
	}
	return cb
}

// bindRunAction supplies Validate/Execute for parsed entries that parsing
// admitted but left unbound: the normal attack, the custom command and
// ordinary registered invocations.
func bindRunAction(action *parsedAction, frame corebattle.CallbackContext, defs skill.BattleDefinitions) {
	if action.Validate != nil {
		return
	}
	frame.Arguments = slices.Clone(action.Arguments)
	frame.Command, frame.Custom = action.EntryID, action.Custom
	switch {
	case action.Custom:
		action.Validate = func(s *corebattle.LifetimeState) error {
			work := frame
			_, _, err := defs.PlayerCustomAction(s, &work, nil, random.Default())
			return err
		}
		action.Execute = func(s *corebattle.LifetimeState, rng random.Generator) (corebattle.PlayerActionFacts, error) {
			return runFacts(frame, func(work *corebattle.CallbackContext) error {
				return defs.ApplyPlayerCustomAction(s, work, nil, rng)
			})
		}
	case action.Action == "attack":
		target := action.TargetID
		action.Validate = func(s *corebattle.LifetimeState) error {
			damage := *frame.Damage
			damage.TargetContext = frame.TargetContext
			return s.ValidateNormalAttack(&damage, target, random.Default())
		}
		action.Execute = func(s *corebattle.LifetimeState, rng random.Generator) (corebattle.PlayerActionFacts, error) {
			return runFacts(frame, func(work *corebattle.CallbackContext) error {
				work.Damage.TargetContext = work.TargetContext
				_, err := s.ApplyNormalAttack(work.Damage, target, rng)
				work.TargetContext = work.Damage.TargetContext
				return err
			})
		}
	default:
		bindOrdinaryPlayerAction(action, frame, defs.Invocations)
	}
}

// reportFieldSuppression returns the ports' `$npc_turn_skip` (cosmic first
// use, job86.3 withdrawal, job encounters) as the submission's fact; the ports
// themselves are not the tail input.
func reportFieldSuppression(action *corebattle.PlayerAction, field *corebattle.NamedFieldContext, rooms *roomPorts) {
	execute := action.Execute
	if execute == nil {
		return
	}
	action.Execute = func(s *corebattle.LifetimeState, rng random.Generator) (corebattle.PlayerActionFacts, error) {
		facts, err := execute(s, rng)
		facts.Suppressed = facts.Suppressed || field.ResponseSuppressed || rooms.suppressed()
		return facts, err
	}
}

// runFacts executes against the frame's shared DamageContext (restoring it on
// return) so EffectContext.Damage and ApplyDamage share first-hit DarknessDebit
// and Cursor state, then reports the final counters and any rebuilt side arrays.
func runFacts(frame corebattle.CallbackContext, apply func(*corebattle.CallbackContext) error) (corebattle.PlayerActionFacts, error) {
	work := frame
	var base corebattle.DamageContext
	if frame.Damage != nil {
		base = *frame.Damage
		if base.End.DarknessDebit != nil {
			debit := *base.End.DarknessDebit
			base.End.DarknessDebit = &debit
		}
		defer func() {
			*frame.Damage = base
		}()
	} else {
		damage := base
		work.Damage = &damage
	}
	if err := apply(&work); err != nil {
		return corebattle.PlayerActionFacts{}, err
	}
	damage := work.Damage
	cursor := damage.Cursor
	if work.Defeat != nil && work.Defeat.Cursor != (corebattle.TargetCursor{}) {
		cursor = work.Defeat.Cursor
	}
	facts := corebattle.PlayerActionFacts{
		DamageCalls: damage.DamageCalls - base.DamageCalls,
		HealCalls:   damage.HealCalls - base.HealCalls,
		End:         damage.End,
		// Execute-time divisor only; nested callbacks already wrote it back.
		ArithmeticDivisor: work.ArithmeticDivisor,
		GuaranteedHit:     damage.GuaranteedHit,
		Cursor:            cursor,
	}
	if !slices.Equal(work.EnemyIDs, frame.EnemyIDs) || !slices.Equal(work.PartyIDs, frame.PartyIDs) || !slices.Equal(work.MemberOnlyIDs, frame.MemberOnlyIDs) {
		facts.Target = work.TargetContext
	}
	return facts, nil
}
