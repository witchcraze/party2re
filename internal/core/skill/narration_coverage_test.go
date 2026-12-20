package skill

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/economy"
)

// lowDraws always draws the lowest value: every chance succeeds.
type lowDraws struct{}

func (lowDraws) Float64() float64 { return 0 }
func (lowDraws) Intn(int) int     { return 0 }
func (lowDraws) IntN(int) int     { return 0 }

func narrationFixture() (corebattle.LifetimeState, corebattle.CallbackContext, BattleDefinitions) {
	return narrationFixtureFor(false)
}

// narrationFixtureFor binds the NPC-only tables too when the actor is an NPC;
// the roster carries job 407's stage pools.
func narrationFixtureFor(npc bool) (corebattle.LifetimeState, corebattle.CallbackContext, BattleDefinitions) {
	s, e := recoveryGemFixture(npc)
	for i := range s.Actors {
		a := &s.Actors[i]
		a.Gear, a.MaxMP, a.Agility = &corebattle.BattleGearStats{}, 200, 60
		a.Jobs.JobID, a.OriginalJobs.JobID = "job-01", "job-01"
	}
	s.Actors[3].HP, s.Actors[3].MaxHP = 900, 900
	maxHP := 1000
	// Form ports stand in for the host's damage, whose facts other rows cover.
	transformations := &corebattle.TransformationContext{EffectContext: e, RequesterGender: "m",
		AreaDamage: func(corebattle.TargetContext, float64, corebattle.CallbackCategory, bool, random.Generator) error {
			return nil
		}}
	transformations.Damage = func(corebattle.TargetContext, corebattle.TargetEffect, random.Generator) error { return nil }
	damage := corebattle.DamageContext{EffectContext: e, GuaranteedHit: true, Defeat: nativeDefeatContext(e.TargetContext)}
	reset := &damage.Defeat.EquipmentResetContext
	status := &corebattle.StatusContext{EffectContext: e, Defeat: damage.Defeat}
	summoned := corebattle.LifetimeActor{Participant: corebattle.Participant{ID: "species", Name: "敵", HP: 10, MaxHP: 10, Gear: &corebattle.BattleGearStats{}}, EncounterIdentity: "species", Hit: 80, Tension: 1}
	shared := PlayerCallbackContexts{
		BaseGuard:           &corebattle.BaseGuardContext{DamageContext: damage, Status: status},
		Martial:             &corebattle.MartialContext{DamageContext: damage, Status: status},
		BasicMagic:          &corebattle.BasicMagicContext{DamageContext: damage},
		Incidental:          &corebattle.IncidentalJobContext{DamageContext: damage, Status: *status},
		BeastClone:          &corebattle.BeastCloneContext{DamageContext: damage, StatusDefeat: damage.Defeat},
		Ranged:              &corebattle.RangedContext{DamageContext: damage, Status: *status},
		SongDanceDrain:      &corebattle.SongDanceDrainContext{DamageContext: damage, Status: status},
		AdvancedMagic:       &corebattle.AdvancedMagicContext{DamageContext: damage, Status: *status},
		GuardianHealing:     &corebattle.GuardianHealingContext{DamageContext: damage},
		RecoilDarkState:     &corebattle.RecoilDarkStateContext{DamageContext: damage, RawDefeat: damage.Defeat},
		WeaponWeatherStance: &corebattle.WeaponWeatherStanceContext{DamageContext: damage, StatusDefeat: damage.Defeat},
		Roster:              &corebattle.RosterContext{DamageContext: damage, EnemyTeamID: "enemy", Death: damage.Defeat, EnemyPool: []corebattle.LifetimeActor{summoned}, AppearancePositions: []int{0}},
		Transformations:     transformations,
		MachineFamiliar:     &corebattle.MachineFamiliarContext{DamageContext: damage},
		JobAssets:           &corebattle.JobAssetContext{DamageContext: damage, DefeatContext: damage.Defeat},
		// The room port has an ordinary floor whose passage and treasure moves succeed.
		JobEncounters: &corebattle.JobEncounterContext{DamageContext: damage, DefeatContext: damage.Defeat, Room: &corebattle.JobRoomContext{
			NormalStage: true, Floor: 1, TreasureIDs: []string{"box"},
			Validate: func(string) error { return nil },
			Apply:    func(string) (corebattle.TargetContext, error) { return e.TargetContext, nil },
		}},
		Resources: &damage, Status: status, Reset: reset,
		Revival:           &corebattle.RevivalContext{TargetContext: e.TargetContext, Defeat: damage.Defeat, Deaths: status},
		Books:             &corebattle.BookContext{DamageContext: damage},
		TimeMixedMagic:    &corebattle.TimeMixedMagicContext{DamageContext: damage},
		ProtectiveMagic:   &corebattle.ProtectiveMagicContext{DamageContext: damage},
		CounterReset:      &corebattle.CounterResetContext{DamageContext: damage, StatusDefeat: damage.Defeat},
		HybridBreath:      &corebattle.HybridBreathContext{DamageContext: damage},
		TreatmentChance:   &corebattle.TreatmentChanceContext{DamageContext: damage, Status: *status},
		HighPower:         &corebattle.HighPowerContext{DamageContext: damage, EquipmentReset: reset},
		TreatmentMischief: &corebattle.TreatmentMischiefContext{DamageContext: damage, Status: *status},
		ControlClimax: &corebattle.ControlClimaxContext{DamageContext: damage, MPDrain: &corebattle.ControlMPDrain{
			Validate: func(s *corebattle.LifetimeState, c *corebattle.EffectContext, e corebattle.TargetEffect) error {
				return s.ValidateStatDown(c, e, corebattle.StatMP, lowDraws{})
			},
			Apply: func(s *corebattle.LifetimeState, c *corebattle.EffectContext, e corebattle.TargetEffect, rng random.Generator) (corebattle.EffectApplication, error) {
				return s.ApplyStatDown(c, e, corebattle.StatMP, rng)
			},
		}},
		DuelCrown:      &corebattle.DuelCrownContext{DamageContext: damage},
		RitualDance:    &corebattle.RitualDanceContext{DamageContext: damage},
		DualAgility:    &corebattle.DualAgilityContext{DamageContext: damage, Status: status},
		LateBreathSong: &corebattle.LateBreathSongContext{DamageContext: damage, Death: status},
		Fields:         &corebattle.NamedFieldContext{DamageContext: damage, Death: damage.Defeat},
		Arithmetic:     &corebattle.ArithmeticContext{Defeat: damage.Defeat},
		Tools: &corebattle.OrdinaryToolContext{DamageContext: damage, EquipmentReset: reset, Death: damage.Defeat, OrdinaryToolInput: corebattle.OrdinaryToolInput{
			RequesterMaxHP: &maxHP, Inspection: map[string]corebattle.InspectionContent{"self": {Empty: true}, "fallen": {Empty: true}, "ally": {Empty: true}, "enemy": {Empty: true}},
		}},
	}
	shared.JobAssets.Roster = shared.Roster
	var d BattleDefinitions
	held, durable := "", ""
	s.Actors[0].HeldToolID = &held
	frame := corebattle.CallbackContext{TargetContext: e.TargetContext, Damage: &damage, Assets: &corebattle.JobAssets{
		RequesterID: s.Actors[0].ID, Wallet: 100, HeldToolID: &durable, HelperToolIDs: []int{}, AddWallet: economy.SafeAdd, StoredTools: []corebattle.StoredTool{},
	}}
	if npc {
		_, stage, _ := npc407Fixture()
		shared.Roster.EnemyPool, shared.Roster.EXPool, shared.Roster.EXXPool = stage.EnemyPool, stage.EXPool, stage.EXXPool
		frame.Defeat = damage.Defeat
		d.RegisterNPCCallbacks(shared, &frame)
	} else {
		d.RegisterPlayerCallbacks(shared, 3)
		d.RegisterGemCallbacks(shared, &damage)
	}
	d.RegisterEquippedExtensions(&corebattle.EquippedExtensionContext{DamageContext: damage, Death: damage.Defeat})
	return s, frame, d
}

// narrationDelegates run another entry's body and write no text of their own.
var narrationDelegates = strings.Fields(`tool-84 tool-85 gem_metronome gem_secret_art_sky gem_call_summon
	gem_order_flee gem_order_attack gem_order_finisher gem_order_defend gem_order_special_sky`)

// narrationSetups puts the state in which an entry has an effect to report.
var narrationSetups = map[string]func(*corebattle.LifetimeState, *corebattle.CallbackContext){
	"tool-7":                   afflict(corebattle.StatusPoison),
	"tool-8":                   afflict(corebattle.StatusParalyze),
	"tool-9":                   afflict(corebattle.StatusConfusion),
	"tool-10":                  afflict(corebattle.StatusConfusion),
	"book-218":                 afflict(corebattle.StatusPoison),
	"book-219":                 afflict(corebattle.StatusParalyze),
	"book-220":                 afflict(corebattle.StatusSleep),
	"book-221":                 afflict(corebattle.StatusConfusion),
	"gem_cure_poison":          afflict(corebattle.StatusPoison),
	"gem_cure_paralysis":       afflict(corebattle.StatusParalyze),
	"gem_cure_sleep":           afflict(corebattle.StatusSleep),
	"gem_cure_confusion":       afflict(corebattle.StatusConfusion),
	"gem_cure_paralyze_action": afflict(corebattle.StatusDofuu),
	"gem_cure_atk_seal":        afflict(corebattle.StatusPhysicalSeal),
	"gem_cure_magic_seal":      afflict(corebattle.StatusMagicSeal),
	"gem_cure_all_abnormal":    afflict(corebattle.StatusConfusion),
	"extension-163": func(s *corebattle.LifetimeState, _ *corebattle.CallbackContext) {
		s.Actors[0].Temporary = corebattle.TemporaryReflectMagic
	},
	"extension-165": func(s *corebattle.LifetimeState, _ *corebattle.CallbackContext) {
		s.Actors[0].Jobs.JobID = "job-59"
		s.Actors[2].RosterIdentity = "calling-59"
	},
	"extension-201": func(s *corebattle.LifetimeState, _ *corebattle.CallbackContext) { s.Actors[0].Agility = 150 },
	"tool-72":       present("dummy"), "tool-73": present("dummy"), "tool-74": present("dummy"), "tool-216": present("guardian"),
	"book-211-copy": copyAlly, "job-36-copy": copyAlly,
	"tool-214": func(s *corebattle.LifetimeState, _ *corebattle.CallbackContext) {
		s.Actors[1].HP, s.Actors[1].MaxHP = 1, 999
	},
	"gem_cover":      afflict(""),
	"job-1-entry-2":  target("ally"),
	"job-2-entry-4":  target("ally"),
	"job-3-entry-1":  target("ally"),
	"job-17-entry-0": target("ally"),
	"job-13-entry-2": afflict(corebattle.StatusSleep),
	"job-17-entry-3": afflict(corebattle.StatusParalyze),
	"job-18-entry-2": afflict(corebattle.StatusSleep),
	"job-27-entry-4": afflict(corebattle.StatusSleep),
	"job-34-entry-0": target("ally"),
	"job-43-entry-0": afflict(corebattle.StatusDeadlyPoison),
	"job-43-entry-1": afflict(corebattle.StatusParalyze),
	"job-43-entry-2": afflict(corebattle.StatusSleep),
	"job-43-entry-4": afflict(corebattle.StatusPoison),
	"job-49-entry-0": afflict(corebattle.StatusPoison),
	"job-50-entry-6": target("ally"),
	"job-58-entry-6": func(s *corebattle.LifetimeState, _ *corebattle.CallbackContext) {
		s.Actors[0].Status = corebattle.StatusPoison
	},
	// A boss takes skill_87's own poison line instead of the status port.
	"job-87-venom": func(s *corebattle.LifetimeState, _ *corebattle.CallbackContext) {
		s.Actors[2].RosterIdentity, s.Actors[3].MaxHP = "calling-87", 1000
	},
	// Its first form molts after the special.
	"job-87-special": func(s *corebattle.LifetimeState, _ *corebattle.CallbackContext) {
		s.Actors[2].RosterIdentity, s.Actors[2].Icon = "calling-87", "assets/images/placeholders/battle/helpers.svg#calling-87-0"
	},
	// Job 73's shift gear needs the job in its slot and the amulet.
	"job-73-gear-current":  shiftGear,
	"job-73-gear-previous": shiftGear,
	// The first strike wins the duel, which crowns the actor.
	"job-74-entry-2": func(s *corebattle.LifetimeState, f *corebattle.CallbackContext) {
		s.Actors[3].HP, f.Arguments = 1, []string{"enemy"}
	},
	"job-75-entry-1": func(s *corebattle.LifetimeState, f *corebattle.CallbackContext) {
		s.Actors[3].Temporary, f.Arguments = corebattle.TemporaryDefense, []string{"enemy"}
	},
	"job-75-entry-3": afflict(corebattle.StatusSleep),
	"job-85-entry-2": func(s *corebattle.LifetimeState, f *corebattle.CallbackContext) {
		s.Actors[2].Temporary = corebattle.TemporaryReduceAttack
		afflict(corebattle.StatusSleep)(s, f)
	},
	"job-86-entry-4": func(s *corebattle.LifetimeState, _ *corebattle.CallbackContext) { s.Actors[0].SetHeldTool("") },
	// The archer fairy's special, the forms in their own job and a box to retry.
	"job-80-special": func(s *corebattle.LifetimeState, _ *corebattle.CallbackContext) {
		s.Actors[2].RosterIdentity, s.Actors[2].Icon = "calling-80", "assets/images/placeholders/battle/helpers.svg#calling-80-0"
	},
	"job-82-form":    inJob("job-82"),
	"job-300-form":   inJob("job-300"),
	"job-300-burst":  inJob("job-300"),
	"job-78-entry-6": target("box"),
	"job-50-entry-7": func(_ *corebattle.LifetimeState, f *corebattle.CallbackContext) {
		f.Assets.StoredTools, f.Assets.StoredItem, f.Assets.StoredTarget = []corebattle.StoredTool{herb("first")}, "item-001", " >self "
	},
	// Job 86 holds a book and draws another from the depot.
	"job-86-entry-0": holdBook("item-170"),
	"job-86-entry-2": holdBook(),
	"job-86-entry-3": holdBook("item-170"),
	"job-86-entry-5": holdBook("enemy", "enemy"),
	"tool-168": func(s *corebattle.LifetimeState, f *corebattle.CallbackContext) {
		f.Arguments = []string{"job-02"}
		sp := 1
		s.Actors[0].JobHistory = map[string]*int{"job-02": &sp}
	},
}

// A calling job's commands act through its helper, here the ally.
func init() {
	for _, job := range []int{59, 60, 61, 62, 63, 64, 65, 66, 67, 68, 69, 71, 80, 87} {
		for _, e := range corebattle.RosterEntries(job) {
			if e.Name != "summon" && narrationSetups[e.ID] == nil {
				narrationSetups[e.ID] = present(fmt.Sprintf("calling-%d", job))
			}
		}
	}
}

func shiftGear(s *corebattle.LifetimeState, _ *corebattle.CallbackContext) {
	a := &s.Actors[0]
	a.Jobs = corebattle.BattleJobs{JobID: "job-73", SP: 1, OldJobID: "job-73", OldSP: 1}
	a.ItemDefinitionIDs = []string{"item-158"}
}

func inJob(job string) func(*corebattle.LifetimeState, *corebattle.CallbackContext) {
	return func(s *corebattle.LifetimeState, _ *corebattle.CallbackContext) { s.Actors[0].Jobs.JobID = job }
}

func holdBook(arguments ...string) func(*corebattle.LifetimeState, *corebattle.CallbackContext) {
	return func(s *corebattle.LifetimeState, f *corebattle.CallbackContext) {
		s.Actors[0].SetHeldTool("item-169")
		*f.Assets.HeldToolID = "item-169"
		f.Assets.StoredTools = []corebattle.StoredTool{{InstanceID: "book", DefinitionID: "item-170"}}
		f.Arguments = arguments
	}
}

// copyAlly offers a living ally within the copy's HP limit.
func copyAlly(s *corebattle.LifetimeState, f *corebattle.CallbackContext) {
	s.Actors[2].MaxHP, f.Arguments = 999, []string{"ally"}
}

// target names the member an entry acts on.
func target(id string) func(*corebattle.LifetimeState, *corebattle.CallbackContext) {
	return func(_ *corebattle.LifetimeState, f *corebattle.CallbackContext) { f.Arguments = []string{id} }
}

func afflict(status corebattle.StatusEffect) func(*corebattle.LifetimeState, *corebattle.CallbackContext) {
	return func(s *corebattle.LifetimeState, f *corebattle.CallbackContext) {
		s.Actors[2].Status, f.Arguments = corebattle.StatusEffect(status), []string{"ally"}
	}
}

// present is a helper already in the room, whom the tool then refuses.
func present(identity string) func(*corebattle.LifetimeState, *corebattle.CallbackContext) {
	return func(s *corebattle.LifetimeState, _ *corebattle.CallbackContext) {
		s.Actors[2].RosterIdentity = identity
	}
}

// narrateEntry runs one entry and returns the kinds it narrates.
func narrateEntry(id string) (string, error) {
	return narrateEntryDrawing(id, lowDraws{})
}

func narrateEntryDrawing(id string, rng random.Generator) (string, error) {
	return narrateEntryWith(id, rng, nil)
}

// narrateEntryWith runs extra after the entry's own setup.
func narrateEntryWith(id string, rng random.Generator, extra func(*corebattle.LifetimeState, *corebattle.CallbackContext)) (string, error) {
	s, f, d := narrationFixtureFor(strings.HasPrefix(id, "npc-"))
	// Enemy-targeted entries ignore a name outside their side.
	f.Arguments = []string{"fallen"}
	if n, ok := strings.CutPrefix(id, "extension-"); ok {
		s.Actors[0].ItemDefinitionIDs = []string{"item-" + n}
	}
	for _, setup := range []func(*corebattle.LifetimeState, *corebattle.CallbackContext){narrationSetups[id], extra} {
		if setup != nil {
			setup(&s, &f)
		}
	}
	ops, err := d.InvocationAction(&s, &f, []string{id}, rng)
	if err == nil {
		err = s.ApplyInvocations(&f, d.Invocations, ops, rng)
	}
	var kinds []string
	for _, fact := range s.TakeNarration() {
		kinds = append(kinds, string(fact.Kind))
	}
	return strings.Join(kinds, " "), err
}

// Every registered tool, book, gem and equipped extension narrates its body.
func TestItemNarrationCoversEveryEntry(t *testing.T) {
	seen := map[string]bool{}
	for _, id := range narrationDelegates {
		seen[id] = true
	}
	for want, ids := range narrationRows {
		for _, id := range strings.Fields(ids) {
			seen[id] = true
			if got, err := narrateEntry(id); err != nil || got != want {
				t.Errorf("%s: %s (%v), want %s", id, got, err, want)
			}
		}
	}
	_, _, d := narrationFixture()
	for id := range d.Invocations.Entries {
		kind, _, _ := strings.Cut(strings.ReplaceAll(id, "_", "-"), "-")
		if slices.Contains([]string{"tool", "book", "gem", "extension"}, kind) && !seen[id] {
			t.Error("no narration expectation for", id)
		}
	}
}

// narrationRows lists, by the narrated kinds, the entries that write them.
var narrationRows = map[string]string{
	"healed": `tool-1 tool-2 tool-3 tool-11 tool-12 tool-13 tool-101 book-169 book-170 book-172 gem_heal_1
		gem_heal_sky_1 gem_heal_sky_2 gem_mp_heal_sky_1 gem_mp_heal_sky_2`,
	"healed healed healed": "tool-4 tool-5 book-171 book-250 gem_all_heal_1 gem_all_heal_sky",
	"revival":              "book-173 book-196 gem_revive_sky_1 gem_revive_sky_2",
	"revival_spaced":       "tool-6 gem_revive_sky_3",
	"status_cured": `tool-7 tool-8 tool-9 tool-10 book-218 book-219 book-220 book-221 gem_cure_all_abnormal
		gem_cure_atk_seal gem_cure_confusion gem_cure_magic_seal gem_cure_paralysis
		gem_cure_paralyze_action gem_cure_poison gem_cure_sleep`,
	"golem_guard": "tool-14",
	"magic_wall":  "tool-15 book-174 gem_counter_magic_1 gem_counter_magic_2",
	"damage": `tool-41 tool-42 book-222 book-223 book-224 book-225 book-226 book-227 extension-165
		extension-248 gem_all_atk_1 gem_all_atk_2 gem_all_atk_sky gem_all_breath_1 gem_all_magic_1
		gem_all_magic_sky gem_atk_1 gem_atk_2 gem_burst_sky gem_cmp_burst gem_crisis_strike
		gem_magic_atk_1 gem_magic_atk_2 gem_magic_atk_sky gem_mp_burst gem_sky_atk_2`,
	"helper_vanish": "tool-72 tool-73 tool-74 tool-216",
	"calmed":        "tool-75",
	"stat_up": `tool-76 book-175 book-177 book-179 gem_buff_atk_1 gem_buff_atk_2 gem_buff_def_1 gem_buff_def_2
		gem_buff_spd_1 gem_buff_spd_2`,
	"tension":                  "tool-77 tool-86 gem_inspire_sky",
	"enemy_appeared":           "tool-78 gem_summon_sky",
	"stat_up mystic_wind":      "tool-79",
	"magic_light":              "tool-80",
	"mystic_light":             "tool-81 gem_magic_absorb_sky",
	"weakened":                 "tool-82",
	"wing_thrown erased":       "tool-83",
	"time_rewound":             "tool-87",
	"gentle_light":             "tool-102 gem_regen_1",
	"revival_herb":             "tool-103",
	"regret":                   "tool-130",
	"inspect_scent":            "tool-151",
	"job_memory":               "tool-168",
	"netted":                   "tool-213",
	"scroll_image transformed": "tool-214",
	"hurled damage":            "tool-248",
	"stat_up stat_up stat_up":  "book-176 book-178",
	"transformed":              "book-211-copy",
	"status": `book-228 book-229 book-230 gem_inflict_confusion gem_inflict_paralysis gem_inflict_poison
		gem_inflict_seal_act gem_inflict_seal_atk gem_inflict_seal_magic gem_inflict_sleep
		gem_status_cmp_10 gem_status_cmp_3`,
	"healed gentle_light":               "extension-146",
	"mirror_share healed healed healed": "extension-163",
	"war_god":                           "extension-200",
	"damage agility_reset":              "extension-201",
	"interception":                      "extension-212",
	"incense":                           "extension-247",
	"back_to_life cursed":               "extension-261",
	"angel_guard":                       "gem_auto_revive_sky",
	"awakened":                          "gem_awakening_1 gem_awakening_sky",
	"guard_stance":                      "gem_big_guard_sky",
	"tension_reset":                     "gem_calm_orb",
	"tension_drop":                      "gem_calm_sky",
	"damage damage damage":              "gem_combo_1",
	"damage damage":                     "gem_combo_burst_sky gem_dance_combo",
	"damage damage damage damage damage damage damage": "gem_combo_sky",
	"tailwind tailwind":         "gem_counter_breath",
	"magic_walled magic_walled": "gem_counter_magic_sky",
	"counter_stance":            "gem_counter_phys_1 gem_counter_phys_sky",
	"covering":                  "gem_cover",
	"stat_down":                 "gem_debuff_atk gem_debuff_def gem_debuff_mp gem_debuff_spd",
	"stat_floored":              "gem_debuff_hit",
	"tension tension":           "gem_divine_tension_sky",
	"damage healed":             "gem_drain_hp_sky",
	"stat_down healed":          "gem_drain_mp_sky",
	"braced":                    "gem_guard_1 gem_guard_2",
	"braced braced":             "gem_guard_sky",
	"died":                      "gem_instant_death_1 gem_instant_death_sky",
	"self_destruct damage":      "gem_kamikaze_sky",
	"hit_restored":              "gem_mind_eye",
	"mystic_wind mystic_wind":   "gem_mitigate_breath",
	"magic_light magic_light":   "gem_mitigate_magic",
	"fortified fortified":       "gem_mitigate_phys",
	"magic_proof":               "gem_nullify_magic_1",
	"magic_proof magic_proof":   "gem_nullify_magic_2",
	"light":                     "gem_nullify_phys",
	"life_offered back_to_life full_recovery": "gem_sacrifice_soul",
	"damage recoil": "gem_sky_atk_1",
	"monster_form":  "gem-100-appearance",
}

// A name that recalls no job rejects the tool's use, which keeps the tool.
func TestJobMemoryToolRejectsAnUnknownJob(t *testing.T) {
	s, f, d := narrationFixture()
	f.Arguments = []string{"job-99"}
	ops, err := d.InvocationAction(&s, &f, []string{"tool-168"}, lowDraws{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyInvocations(&f, d.Invocations, ops, lowDraws{}); !errors.Is(err, corebattle.ErrUnsupportedEffect) {
		t.Fatal(err)
	}
}

// Alone in the room the scroll has nobody to show, which keeps the tool; a
// member it fails to copy still uses it up.
func TestFormScrollRejectsOnlyWhenAlone(t *testing.T) {
	for _, alone := range []bool{true, false} {
		s, f, d := narrationFixture()
		s.Actors = s.Actors[:2] // The other member has fallen, so the copy fails.
		f.PartyIDs, f.EnemyIDs = []string{"self", "fallen"}, nil
		if alone {
			s.Actors, f.PartyIDs = s.Actors[:1], []string{"self"}
		}
		ops, err := d.InvocationAction(&s, &f, []string{"tool-214"}, lowDraws{})
		if err != nil {
			t.Fatal(alone, err)
		}
		if err := s.ApplyInvocations(&f, d.Invocations, ops, lowDraws{}); errors.Is(err, corebattle.ErrUnsupportedEffect) != alone || !alone && err != nil {
			t.Fatal(alone, err)
		}
	}
}

// jobNarrationDelegates run a random entry's body, which writes their text;
// the lowest draws would redraw an extended entry forever (_yubiwofuru).
var jobNarrationDelegates = strings.Fields("job-55-entry-6 job-56-entry-5")

// Every registered job entry narrates its body or delegates to one that does.
func TestJobNarrationCoversEveryEntry(t *testing.T) {
	seen := map[string]bool{}
	for _, id := range jobNarrationDelegates {
		seen[id] = true
	}
	for _, rows := range []map[string]string{jobNarrationRows, npcNarrationRows} {
		for want, ids := range rows {
			for _, id := range strings.Fields(ids) {
				seen[id] = true
				if got, err := narrateEntry(id); err != nil || got != want {
					t.Errorf("%s: %s (%v), want %s", id, got, err, want)
				}
			}
		}
	}
	_, _, d := narrationFixtureFor(true)
	for id := range d.Invocations.Entries {
		if _, err := fmt.Sscanf(strings.TrimPrefix(id, "npc-"), "job-%d-", new(int)); err == nil && !seen[id] {
			t.Error("no narration expectation for", id)
		}
	}
}

// jobNarrationRows lists, by the narrated kinds, the job entries that write
// them under the fixture's lowest draws.
var jobNarrationRows = map[string]string{
	// skill_8's and skill_55's taunts skip every member on the lowest draw.
	"": "job-8-entry-5 job-55-entry-3 job-74-entry-0 job-300-strike",
	"damage": `job-1-entry-0 job-1-entry-4 job-1-entry-5 job-1-entry-6 job-2-entry-0 job-2-entry-1 job-2-entry-5
		job-2-entry-7 job-2-entry-8 job-3-entry-0 job-3-entry-7 job-4-entry-0 job-4-entry-3 job-4-entry-6
		job-5-entry-0 job-5-entry-4 job-5-entry-6 job-5-entry-9 job-6-entry-0 job-6-entry-1 job-6-entry-3
		job-6-entry-5 job-6-entry-7 job-6-entry-8 job-6-entry-9 job-9-entry-0 job-11-entry-0 job-11-entry-3
		job-11-entry-5 job-12-entry-1 job-12-entry-3 job-12-entry-6 job-14-entry-3 job-15-entry-1
		job-15-entry-6 job-15-entry-7 job-16-entry-7 job-17-entry-5 job-19-entry-5 job-22-entry-3
		job-23-entry-0 job-23-entry-4 job-24-entry-0 job-24-entry-1 job-24-entry-3 job-24-entry-4
		job-25-entry-0 job-25-entry-5 job-26-entry-0 job-27-entry-1 job-27-entry-3 job-27-entry-6
		job-30-entry-1 job-30-entry-3 job-31-entry-2 job-33-entry-1 job-33-entry-5 job-34-entry-1
		job-34-entry-3 job-35-entry-3 job-39-entry-0 job-39-entry-6 job-39-entry-7 job-40-entry-0
		job-40-entry-1 job-40-entry-2 job-41-entry-0 job-41-entry-1 job-41-entry-2 job-41-entry-4
		job-41-entry-5 job-42-entry-7 job-44-entry-0 job-44-entry-3 job-44-entry-5 job-45-entry-6
		job-47-entry-0 job-47-entry-3 job-48-entry-2 job-48-entry-4 job-49-entry-2 job-51-entry-4
		job-52-entry-0 job-52-entry-4 job-54-entry-1 job-54-entry-4 job-55-entry-4 job-56-entry-0
		job-56-entry-2 job-56-entry-4 job-57-entry-1 job-59-ride job-66-fallen-power job-67-double-tail job-70-entry-2 job-74-entry-3 job-77-entry-1 job-83-entry-5 job-84-entry-1 job-84-entry-2 job-85-entry-4 job-86-entry-4 job-28-entry-3 job-79-entry-1 job-7-entry-0 job-81-entry-0 job-81-entry-3 job-82-entry-5 job-8-entry-0`,
	"damage damage": `job-2-entry-6 job-10-entry-8 job-12-entry-7 job-14-entry-5 job-23-entry-3 job-29-entry-2
		job-30-entry-7 job-70-entry-4 job-77-entry-2 job-77-entry-3`,
	"damage damage damage damage": "job-29-entry-6 job-47-entry-4",
	"damage healed": `job-9-entry-9 job-15-entry-5 job-20-entry-1 job-20-entry-6 job-23-entry-2 job-38-entry-0
		job-38-entry-5 job-51-entry-7 job-76-entry-2`,
	"damage recoil": `job-7-entry-5 job-10-entry-0 job-10-entry-3 job-12-entry-0 job-21-entry-0 job-21-entry-4
		job-22-entry-0 job-22-entry-4 job-44-entry-2 job-47-entry-1`,
	"damage stat_down": "job-1-entry-1 job-47-entry-2",
	"damage status": `job-9-entry-7 job-11-entry-6 job-12-entry-4 job-15-entry-0 job-35-entry-6 job-42-entry-3
		job-42-entry-4 job-48-entry-0 job-48-entry-1 job-54-entry-3 job-57-entry-3`,
	"healed": `job-5-entry-3 job-5-entry-5 job-5-entry-8 job-10-entry-4 job-16-entry-0 job-16-entry-3
		job-17-entry-1 job-25-entry-1 job-30-entry-0 job-30-entry-5 job-34-entry-2 job-35-entry-4
		job-37-entry-6 job-39-entry-2 job-43-entry-5 job-44-entry-4 job-50-entry-0 job-50-entry-4
		job-50-entry-5 job-57-entry-0 job-57-entry-2 job-70-entry-0 job-82-entry-2`,
	"healed healed healed": `job-13-entry-1 job-14-entry-6 job-18-entry-5 job-27-entry-8 job-31-entry-5 job-33-entry-3
		job-34-entry-5 job-51-entry-2 job-68-party-heal`,
	"stat_up": `job-1-entry-3 job-3-entry-2 job-4-entry-2 job-5-entry-1 job-7-entry-1 job-9-entry-2 job-10-entry-2
		job-14-entry-0 job-24-entry-2 job-26-entry-6 job-29-entry-1 job-33-entry-4 job-42-entry-2
		job-44-entry-1 job-52-entry-1 job-73-gear-current job-73-gear-previous job-79-speed job-82-entry-3`,
	"stat_up stat_up stat_up": `job-3-entry-5 job-13-entry-3 job-13-entry-5 job-26-entry-4 job-29-entry-4 job-39-entry-1
		job-57-entry-6`,
	"stat_down": `job-6-entry-2 job-9-entry-1 job-13-entry-0 job-14-entry-1 job-19-entry-0 job-27-entry-2
		job-29-entry-0 job-29-entry-3 job-29-entry-5 job-39-entry-3 job-42-entry-5 job-58-entry-3`,
	"stat_down healed": `job-11-entry-4 job-15-entry-4 job-19-entry-6 job-38-entry-1 job-45-entry-3 job-55-entry-1
		job-57-entry-5 job-79-entry-0`,
	"stat_floored": "job-6-entry-4 job-7-entry-3 job-26-entry-2 job-27-entry-0 job-51-entry-0 job-76-entry-0",
	"status": `job-2-entry-2 job-4-entry-4 job-6-entry-6 job-7-entry-7 job-9-entry-3 job-9-entry-5 job-10-entry-5
		job-11-entry-1 job-12-entry-2 job-12-entry-5 job-13-entry-4 job-15-entry-2 job-16-entry-2
		job-18-entry-1 job-19-entry-2 job-19-entry-4 job-20-entry-0 job-20-entry-3 job-20-entry-4
		job-21-entry-2 job-22-entry-2 job-26-entry-1 job-26-entry-3 job-28-entry-1 job-28-entry-5
		job-37-entry-0 job-37-entry-2 job-37-entry-5 job-38-entry-4 job-39-entry-4 job-41-entry-3
		job-42-entry-0 job-42-entry-1 job-45-entry-1 job-51-entry-3 job-53-entry-0 job-53-entry-1
		job-53-entry-2 job-53-entry-4 job-54-entry-0 job-58-entry-2 job-75-entry-0 job-76-entry-1`,
	"status_cured": `job-13-entry-2 job-17-entry-3 job-18-entry-2 job-27-entry-4 job-43-entry-0 job-43-entry-1
		job-43-entry-2 job-43-entry-4 job-49-entry-0`,
	"died": `job-4-entry-5 job-19-entry-3 job-19-entry-7 job-19-entry-8 job-20-entry-5 job-26-entry-5
		job-28-entry-6 job-35-entry-2 job-46-entry-1 job-46-entry-5 job-50-entry-2 job-51-entry-6 job-83-entry-2 job-85-entry-1`,
	"revival": `job-5-entry-7 job-16-entry-6 job-17-entry-6 job-18-entry-6 job-33-entry-6 job-39-entry-5
		job-43-entry-6 job-57-entry-4 job-66-revive job-75-entry-5`,
	"revival_spaced":             "job-18-entry-4 job-51-entry-5 job-70-entry-3",
	"rebirth_flame back_to_life": "job-32-entry-4",
	"life_offered full_recovery": "job-50-entry-6",
	"tension tension":            "job-52-entry-3 job-58-entry-4",
	"tension":                    "job-0-entry-3 job-8-entry-6 job-55-entry-5 job-84-entry-3",
	"tension healed tension healed tension healed": "job-45-entry-7",
	"magic_light":                "job-16-entry-5 job-30-entry-2",
	"magic_light magic_light":    "job-17-entry-2 job-20-entry-2 job-33-entry-0 job-37-entry-3",
	"magic_wall":                 "job-15-entry-3 job-18-entry-3 job-19-entry-1 job-30-entry-4 job-37-entry-4",
	"angel_guard":                "job-16-entry-4 job-30-entry-6 job-82-entry-0",
	"light healed healed healed": "job-16-entry-8 job-30-entry-8",
	"self_destruct damage":       "job-31-entry-0",
	"death_roulette died":        "job-31-entry-1 job-46-entry-3",
	"stat_up stat_up stat_up magic_light magic_light": "job-31-entry-3",
	"cosmic healed time_flowed":                       "job-29-entry-7",
	"fat_bird damage":                                 "job-32-entry-0",
	"healing_wind healed healed healed":               "job-32-entry-1",
	"guard_wall golem_guard golem_guard":              "job-32-entry-2",
	"ruby_light magic_walled magic_walled":            "job-32-entry-3",
	"mega_flare damage":                               "job-32-entry-5",
	"mystic_wind mystic_wind":                         "job-33-entry-2",
	"enlightened":                                     "job-33-entry-7",
	"covering":                                        "job-1-entry-2 job-2-entry-4 job-3-entry-1 job-17-entry-0 job-34-entry-0",
	"magic_proof":                                     "job-34-entry-4 job-35-entry-5 job-38-entry-2",
	"ally_power damage":                               "job-34-entry-6 job-69-share-mp",
	"deflect_stance":                                  "job-21-entry-1 job-35-entry-0",
	"all_dispelled":                                   "job-35-entry-1",
	"mimic":                                           "job-36-entry-0 job-36-entry-1 job-36-entry-2 job-36-entry-3",
	"mystic_light":                                    "job-10-entry-6 job-37-entry-1 job-56-entry-1",
	"gear_sealed":                                     "job-37-entry-7",
	"gentle_light":                                    "job-43-entry-3 job-45-entry-5",
	"hit_recovered":                                   "job-45-entry-0 job-50-entry-1 job-75-entry-2",
	"stat_up magic_light":                             "job-10-entry-7 job-45-entry-2",
	"stat_down stat_down frog":                        "job-45-entry-4",
	"slot healed healed healed":                       "job-46-entry-0",
	"dice damage recoil":                              "job-46-entry-2",
	"dice damage":                                     "job-46-entry-4",
	"weapon_shine":                                    "job-47-entry-5",
	"life_lost":                                       "job-48-entry-3",
	"revival_spaced all_dispelled mystic_light":       "job-48-entry-5",
	"stat_up fortified":                               "job-49-entry-1",
	"stat_up mystic_wind":                             "job-50-entry-3",
	"hit_restored":                                    "job-51-entry-1 job-83-entry-1",
	"armor_sealed stat_down":                          "job-9-entry-8 job-26-entry-7 job-52-entry-2",
	"special_thread":                                  "job-53-entry-3",
	"puppet critical damage":                          "job-53-entry-5",
	"antlion status":                                  "job-53-entry-6",
	"blindfold":                                       "job-55-entry-0",
	"gag":                                             "job-55-entry-2",
	"rainbow stat_up stat_capped stat_up":             "job-55-entry-7",
	"dodged":                                          "job-58-entry-0 job-58-entry-5",
	"stat_up stat_up trance":                          "job-58-entry-1",
	"arrow_light status damage":                       "job-58-entry-6",
	"critical damage":                                 "job-0-entry-0 job-0-entry-1 job-0-entry-2 job-83-entry-0 job-82-entry-1",
	"braced":                                          "job-0-entry-4",
	"fell_asleep healed":                              "job-8-entry-1 job-10-entry-1",
	"composed":                                        "job-4-entry-1 job-11-entry-2 job-28-entry-0 job-54-entry-2 job-84-entry-0",
	"damage damage damage":                            "job-4-entry-7 job-11-entry-7 job-54-entry-5 job-65-barrage job-77-entry-4 job-83-entry-3 job-82-entry-4",
	"bow_drawn tension":                               "job-11-entry-8",
	"parry_stance":                                    "job-2-entry-3 job-14-entry-2 job-28-entry-2",
	"life_dance back_to_life full_recovery exhausted": "job-14-entry-4 job-76-entry-3",
	"inspect_stats": "job-9-entry-6 job-16-entry-1",
	"life_offered back_to_life full_recovery": "job-3-entry-6 job-17-entry-4",
	"no_effect": "job-5-entry-2 job-18-entry-0",
	"healed revival_spaced healed healed damage": "job-18-entry-7",
	"reckless damage":          "job-3-entry-3 job-21-entry-3 job-25-entry-2",
	"damage felled":            "job-21-entry-5",
	"tension tension frenzied": "job-21-entry-6",
	"stat_lowered stat_up":     "job-22-entry-1 job-38-entry-3",
	"darkness stat_up":         "job-22-entry-5",
	"stat_up stat_up":          "job-23-entry-1 job-70-entry-1 job-300-tune",
	"magic_sword":              "job-24-entry-5",
	"counter_stance":           "job-25-entry-3",
	"guard_stance":             "job-3-entry-4 job-25-entry-4 job-28-entry-4",
	"stand_guard":              "job-25-entry-6",
	"death_aura":               "job-25-entry-7",
	"clone_made":               "job-26-entry-8",
	"tailwind tailwind":        "job-27-entry-5",
	"weapon_sealed stat_down":  "job-27-entry-7",
	"stat_up stat_up spirited": "job-4-entry-8",
	"damage died":              "job-42-entry-6",
	"inspect_scent":            "job-7-entry-4 job-9-entry-4 job-81-entry-1",
	"mp_given healed":          "job-7-entry-6",
	"self_destruct died":       "job-7-entry-8",
	"blown_kiss":               "job-8-entry-2",
	"lured":                    "job-8-entry-3",
	"dangerous_play":           "job-8-entry-4",
	"joke":                     "job-8-entry-7",
	"tension_drop":             "job-8-entry-8",
	// Calling and familiar job skills, job 87 included; arithmetic fails its chant without a divisor.
	"died died died":                         "job-31-death",
	"hp_quartered hp_quartered hp_quartered": "job-31-gravity",
	"nothing":                                "job-31-reverse",
	"transformed":                            "job-36-copy",
	"order critical damage": `job-59-attack job-60-attack job-61-attack job-62-attack job-63-attack job-64-attack
		job-65-attack job-66-attack job-67-attack job-68-attack job-69-attack job-71-attack job-80-attack`,
	"order helper_braced": `job-59-defend job-60-defend job-61-defend job-62-defend job-63-defend job-64-defend
		job-65-defend job-66-defend job-67-defend job-68-defend job-69-defend job-71-defend job-80-defend`,
	"helper_fled": `job-59-dismiss job-60-dismiss job-61-dismiss job-62-dismiss job-63-dismiss job-64-dismiss
		job-65-dismiss job-66-dismiss job-67-dismiss job-68-dismiss job-69-dismiss job-71-dismiss
		job-87-dismiss job-80-dismiss`,
	"merged":              "job-59-merge job-60-merge job-63-merge job-64-merge job-71-merge",
	"order damage":        "job-59-special job-60-special job-65-special job-68-special job-69-special job-71-special job-80-special",
	"order damage molted": "job-87-special",
	"helper_joined": `job-59-summon job-60-summon job-61-summon job-62-summon job-63-summon job-64-summon
		job-65-summon job-66-summon job-67-summon job-68-summon job-69-summon job-71-summon
		job-87-summon job-80-summon`,
	"back_to_life":                           "job-61-revive-party",
	"order died":                             "job-61-special job-66-special",
	"damage healed damage healed":            "job-62-drain-barrage",
	"damage healed healed healed":            "job-62-rain",
	"order damage healed":                    "job-62-special",
	"multiplied healed healed healed healed": "job-63-duplicate",
	"order status":                           "job-63-special",
	"ghost_flood haunted critical damage critical damage status": "job-64-grave",
	"order order critical damage":                                "job-64-special",
	"order damage status":                                        "job-67-special",
	"helper_joined helper_joined helper_joined":                  "job-69-small",
	"order critical damage molted":                               "job-87-attack",
	"order helper_braced molted":                                 "job-87-defend",
	"damage status molted":                                       "job-87-venom",
	"chant_failed": `job-72-damage job-72-death job-72-divisor-3 job-72-divisor-4 job-72-divisor-5 job-72-heal
		job-72-reflect job-72-revive`,
	// Extended combat job skills; skill_74's taunt skips every member on the lowest draw.
	"fortified": "job-74-entry-1",
	"duel duel_strike critical damage defeated duel_won stat_up crowned": "job-74-entry-2",
	"thumb angel_guard": "job-74-entry-4",
	"damage recoil damage recoil damage recoil damage recoil damage recoil damage recoil": "job-74-entry-5",
	"pierced damage":                            "job-75-entry-1",
	"curse_returned":                            "job-75-entry-3",
	"hp_offered healed":                         "job-75-entry-4 job-85-entry-0",
	"status_became weakened":                    "job-75-entry-6",
	"lotus_leaf":                                "job-76-entry-4",
	"sharp_dance damage sharp_dance damage":     "job-76-entry-5",
	"critical damage critical damage":           "job-77-entry-0",
	"damage damage damage damage damage damage": "job-77-entry-4-temporary",
	"fired_up":                                  "job-83-entry-4",
	"burn_all damage damage tension":            "job-84-entry-4",
	"status_cured effect_released":              "job-85-entry-2",
	"status_became":                             "job-85-entry-3",
	"library":                                   "job-86-entry-1",
	"status form_reverted":                      "job-300-burst",
	"form_shifted":                              "job-300-form job-82-form",
	"tool_used healed":                          "job-50-entry-7",
	"all_temporary":                             "job-56-entry-3",
	"tool_bought":                               "job-78-entry-0",
	"inspect_character":                         "job-78-entry-1",
	"passage_found":                             "job-78-entry-2",
	"stat_lowered healed":                       "job-78-entry-3",
	"misfired":                                  "job-78-entry-4",
	"damage stat_up picked_up":                  "job-78-entry-5",
	"treasure_scented":                          "job-78-entry-6",
	"dragon_form":                               "job-79-breath",
	"fell_asleep time_moves time_flowed":        "job-79-entry-2",
	"damage tension":                            "job-79-entry-4",
	"damage gold_gained":                        "job-7-entry-2",
	"attack_spread stat_up stat_up stat_up stat_up stat_up stat_up stat_up stat_up stat_up healed healed healed": "job-80-distribution",
	"damage healed gold_gained":                     "job-81-entry-2",
	"stat_up stat_up healed stat_up stat_up healed": "job-81-entry-4",
	"tool_drawn":                  "job-86-entry-0",
	"healed book_returned":        "job-86-entry-2",
	"tool_drawn recoil":           "job-86-entry-3",
	"healed healed book_returned": "job-86-entry-5",
}

// highDraws always draws the highest value: every chance fails.
type highDraws struct{}

func (highDraws) Float64() float64 { return .999 }
func (highDraws) Intn(n int) int   { return n - 1 }
func (highDraws) IntN(n int) int   { return n - 1 }

// The branches the lowest draws skip: the thumb points down, the curse and the
// binding song miss, and the group dance is plain.
func TestExtendedCombatJobsNarrateTheirFailedDraws(t *testing.T) {
	for id, want := range map[string]string{
		"job-74-entry-4": "thumb status",
		"job-75-entry-6": "dodged",
		"job-85-entry-3": "dodged",
		"job-76-entry-5": "dance damage dance damage",
	} {
		if got, err := narrateEntryDrawing(id, highDraws{}); err != nil || got != want {
			t.Errorf("%s: %s (%v), want %s", id, got, err, want)
		}
	}
}

// An operation rejected at execution keeps none of its earlier entries' facts.
func TestRejectedJobOperationRecordsNoNarration(t *testing.T) {
	s, f, d := narrationFixture()
	ops, err := d.InvocationAction(&s, &f, []string{"job-32-entry-2"}, lowDraws{})
	if err != nil {
		t.Fatal(err)
	}
	// An unregistered descendant rejects the later slot.
	ops = append(ops, corebattle.CallbackInvocation{Kind: "entry", EntryID: "missing-descendant"})
	if err := s.ApplyInvocations(&f, d.Invocations, ops, lowDraws{}); !errors.Is(err, corebattle.ErrUnsupportedEffect) {
		t.Fatal(err)
	}
	if n := s.TakeNarration(); n != nil {
		t.Fatal(n)
	}
}

// skill_70's halo, led by agility, stops the target or reports its dodge.
func TestThreefoldHaloNarratesItsAgilityBranch(t *testing.T) {
	for draw, want := range map[float64]corebattle.Narration{
		0:  {Kind: corebattle.NarrateStatusBecame, Target: "enemy", Status: corebattle.StatusDofuu},
		.5: {Kind: corebattle.NarrateDodged, Target: "enemy"},
	} {
		s, c, d := controlFixture()
		s.Actors[0].Agility = 300
		executeControl(t, &s, c, d, "job-70-entry-4", []string{"enemy"}, 0, draw)
		if n := s.TakeNarration(); n[len(n)-1] != want {
			t.Fatal(draw, n)
		}
	}
}

// drawSequence draws its values in order, then the lowest.
type drawSequence struct{ draws []float64 }

func (r *drawSequence) Float64() float64 {
	if len(r.draws) == 0 {
		return 0
	}
	v := r.draws[0]
	r.draws = r.draws[1:]
	return v
}
func (r *drawSequence) Intn(n int) int { return int(r.Float64() * float64(n)) }
func (r *drawSequence) IntN(n int) int { return r.Intn(n) }

// The branches of skill_7, 56, 78–82 and 300 that the lowest draws skip
// (_skill.cgi:5996–6240,6278–6292,6593–6610,7520–7532,9721–9767,10196–10308).
func TestTreasureMachineJobsNarrateTheirOtherBranches(t *testing.T) {
	hold := func(tool string) func(*corebattle.LifetimeState, *corebattle.CallbackContext) {
		return func(s *corebattle.LifetimeState, f *corebattle.CallbackContext) {
			s.Actors[0].SetHeldTool(tool)
			*f.Assets.HeldToolID = tool
		}
	}
	for _, tc := range []struct {
		id    string
		draws []float64
		extra func(*corebattle.LifetimeState, *corebattle.CallbackContext)
		want  string
	}{
		{"job-78-entry-2", []float64{.999}, nil, "passage_missing"},
		{"job-78-entry-6", []float64{.999, .999}, nil, "no_treasure"},
		{"job-78-entry-4", []float64{.999}, nil, "damage blown_away"},
		{"job-78-entry-5", []float64{.999, .999, .999, .999, .999}, nil, "damage stat_up"},
		{"job-79-entry-2", []float64{.999}, nil, "time_moves time_flowed"},
		{"job-82-form", nil, inJob("job-01"), "nothing_at_all"},
		{"job-56-entry-3", []float64{.9, .9, .9, .9, .9}, nil, "nothing_at_all"},
		{"job-56-entry-3", []float64{.9, 0, 0}, nil, "all_status"},
		// Full recovery skips a maximum above 999, the fallen one's here.
		{"job-56-entry-3", []float64{.9, .9, 0}, nil, "all_healed"},
		{"job-56-entry-3", []float64{.9, .9, 0}, func(s *corebattle.LifetimeState, _ *corebattle.CallbackContext) { s.Actors[1].MaxHP = 999 }, "revived_plain all_healed"},
		{"job-56-entry-3", []float64{.9, .9, .9, 0}, nil, "all_heavy"},
		{"job-56-entry-3", []float64{.9, .9, .9, .9, 0}, nil, "all_dying"},
		{"job-78-entry-0", nil, func(_ *corebattle.LifetimeState, f *corebattle.CallbackContext) { f.Assets.Wallet = 0 }, "tool_unaffordable"},
		{"job-78-entry-0", nil, hold("item-001"), "tool_used healed"},
		{"job-78-entry-0", nil, hold("item-007"), "no_reaction"},
		{"job-78-entry-0", nil, hold("item-087"), "tool_used effects_erased time_flowed"},
	} {
		got, err := narrateEntryWith(tc.id, &drawSequence{tc.draws}, tc.extra)
		if err != nil || got != tc.want {
			t.Errorf("%s %v: %s (%v), want %s", tc.id, tc.draws, got, err, tc.want)
		}
	}
}
