package skill

import (
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
)

// PlayerCallbackContexts supplies the existing operation owners. Rebuild these
// ports after reload; missing ports still reject through whole-action admission.
type PlayerCallbackContexts struct {
	BaseGuard           *corebattle.BaseGuardContext
	Martial             *corebattle.MartialContext
	BasicMagic          *corebattle.BasicMagicContext
	Incidental          *corebattle.IncidentalJobContext
	BeastClone          *corebattle.BeastCloneContext
	Ranged              *corebattle.RangedContext
	SongDanceDrain      *corebattle.SongDanceDrainContext
	AdvancedMagic       *corebattle.AdvancedMagicContext
	GuardianHealing     *corebattle.GuardianHealingContext
	RecoilDarkState     *corebattle.RecoilDarkStateContext
	WeaponWeatherStance *corebattle.WeaponWeatherStanceContext
	TimeMixedMagic      *corebattle.TimeMixedMagicContext
	Arithmetic          *corebattle.ArithmeticContext
	ProtectiveMagic     *corebattle.ProtectiveMagicContext
	CounterReset        *corebattle.CounterResetContext
	HybridBreath        *corebattle.HybridBreathContext
	TreatmentChance     *corebattle.TreatmentChanceContext
	HighPower           *corebattle.HighPowerContext
	TreatmentMischief   *corebattle.TreatmentMischiefContext
	ControlClimax       *corebattle.ControlClimaxContext
	Roster              *corebattle.RosterContext
	DuelCrown           *corebattle.DuelCrownContext
	RitualDance         *corebattle.RitualDanceContext
	DualAgility         *corebattle.DualAgilityContext
	Transformations     *corebattle.TransformationContext
	MachineFamiliar     *corebattle.MachineFamiliarContext
	LateBreathSong      *corebattle.LateBreathSongContext
	Resources           *corebattle.DamageContext
	EquippedExtensions  *corebattle.EquippedExtensionContext
	Revival             *corebattle.RevivalContext
	Status              *corebattle.StatusContext
	Reset               *corebattle.EquipmentResetContext
	Fields              *corebattle.NamedFieldContext
	Tools               *corebattle.OrdinaryToolContext
	Books               *corebattle.BookContext
	JobAssets           *corebattle.JobAssetContext
	JobEncounters       *corebattle.JobEncounterContext
	// RequesterKills is the requesting player's strong-monster kill count (kill_m).
	RequesterKills int
}

// RegisterPlayerCallbacks assembles all 608 source positions, retaining missing
// asset descendants as gates, plus ordinary gear and non-job entries.
// partySize is a frozen table-construction fact for76.5. This does not wire a
// service or replace the representative scalar SkillProvider.
func (d *BattleDefinitions) RegisterPlayerCallbacks(c PlayerCallbackContexts, partySize int) {
	d.RegisterBaseGuard(c.BaseGuard)
	d.RegisterMartial(c.Martial)
	d.RegisterBasicMagic(c.BasicMagic)
	for _, entry := range RepresentativeDefinitions() {
		d.Invocations.Entries[entry.ID] = frameInvocation(c.BasicMagic, entry.ID, nil, (*corebattle.LifetimeState).ApplyBasicMagic)
	}
	d.RegisterIncidentalJobs(c.Incidental)
	d.RegisterBeastClone(c.BeastClone)
	d.RegisterRanged(c.Ranged)
	d.RegisterSongDanceDrain(c.SongDanceDrain)
	d.RegisterAdvancedMagic(c.AdvancedMagic)
	d.RegisterGuardianHealing(c.GuardianHealing)
	d.RegisterRecoilDarkState(c.RecoilDarkState)
	d.RegisterWeaponWeatherStance(c.WeaponWeatherStance)
	d.RegisterTimeMixedMagic(c.TimeMixedMagic)
	d.RegisterArithmetic(c.Arithmetic)
	d.RegisterProtectiveMagic(c.ProtectiveMagic)
	d.RegisterCounterReset(c.CounterReset)
	d.RegisterHybridBreath(c.HybridBreath)
	d.RegisterTreatmentChance(c.TreatmentChance)
	d.RegisterHighPower(c.HighPower)
	d.RegisterTreatmentMischief(c.TreatmentMischief)
	d.RegisterControlClimax(c.ControlClimax)
	d.RegisterCallingJobs(c.Roster)
	d.RegisterDuelCrown(c.DuelCrown)
	d.RegisterRitualDance(c.RitualDance, partySize)
	d.RegisterDualAgility(c.DualAgility)
	d.RegisterMachineFamiliar(c.MachineFamiliar)
	d.RegisterTransformations(c.Transformations)
	d.RegisterLateBreathSong(c.LateBreathSong)
	d.RegisterResources(c.Resources)
	d.RegisterWeaponSeals(c.Resources)
	d.RegisterEquippedExtensions(c.EquippedExtensions)
	d.RegisterRevivals(c.Revival)
	d.RegisterStatuses(c.Status, c.Reset)
	d.RegisterNamedFields(c.Fields)
	d.RegisterJobAssets(c.JobAssets)
	d.RegisterJobEncounters(c.JobEncounters)
	d.RegisterOrdinaryTools(c.Tools)
	d.RegisterBooks(c.Books)
	// Roster and transformation tools/extensions reuse their owners' bodies under
	// the held/stored tool or equipped extension identity.
	for _, id := range []string{"tool-72", "tool-73", "tool-74", "tool-78", "tool-216", "extension-244"} {
		d.Invocations.Entries[id] = rosterInvocation(c.Roster, id)
	}
	for id, body := range map[string]string{"tool-168": "tool-168-memory", "tool-214": "tool-214-copy"} {
		d.Invocations.Entries[id] = transformationInvocation(c.Transformations, body)
	}
	for _, id := range []string{"job-55-entry-6", "job-56-entry-5"} {
		d.Invocations.Entries[id] = corebattle.CallbackDefinition{Invocation: corebattle.CallbackInvocation{Kind: "random"}}
	}
	d.Invocations.Entries["job-82-entry-0"] = corebattle.CallbackDefinition{Invocation: corebattle.CallbackInvocation{Kind: "job-82-generated"}}
	for _, previous := range []bool{false, true} {
		id := "job-73-gear-current"
		if previous {
			id = "job-73-gear-previous"
		}
		d.Invocations.Entries[id] = corebattle.ShiftGearCallback(previous)
	}
	d.Invocations.Entries["front"] = corebattle.FormationCallback(true)
	d.Invocations.Entries["back"] = corebattle.FormationCallback(false)
	d.Invocations.Entries["between-encounter-survival"] = corebattle.BetweenEncounterSurvivalCallback()
	d.Invocations.Entries["br"] = corebattle.CallbackDefinition{
		Validate: func(*corebattle.LifetimeState, *corebattle.CallbackContext) error { return nil },
		Execute:  func(*corebattle.LifetimeState, *corebattle.CallbackContext, random.Generator) error { return nil },
	}
}
