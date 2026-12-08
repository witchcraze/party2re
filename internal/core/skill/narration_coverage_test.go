package skill

import (
	"errors"
	"slices"
	"strings"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// lowDraws always draws the lowest value: every chance succeeds.
type lowDraws struct{}

func (lowDraws) Float64() float64 { return 0 }
func (lowDraws) Intn(int) int     { return 0 }
func (lowDraws) IntN(int) int     { return 0 }

func narrationFixture() (corebattle.LifetimeState, corebattle.CallbackContext, BattleDefinitions) {
	s, e := recoveryGemFixture(false)
	for i := range s.Actors {
		a := &s.Actors[i]
		a.Gear, a.MaxMP, a.Agility = &corebattle.BattleGearStats{}, 200, 60
		a.Jobs.JobID, a.OriginalJobs.JobID = "job-01", "job-01"
	}
	s.Actors[3].HP, s.Actors[3].MaxHP = 900, 900
	maxHP := 1000
	damage := corebattle.DamageContext{EffectContext: e, GuaranteedHit: true, Defeat: nativeDefeatContext(e.TargetContext)}
	reset := &damage.Defeat.EquipmentResetContext
	status := &corebattle.StatusContext{EffectContext: e, Defeat: damage.Defeat}
	summoned := corebattle.LifetimeActor{Participant: corebattle.Participant{ID: "species", Name: "敵", HP: 10, MaxHP: 10, Gear: &corebattle.BattleGearStats{}}, EncounterIdentity: "species", Hit: 80, Tension: 1}
	shared := PlayerCallbackContexts{
		Roster:          &corebattle.RosterContext{DamageContext: damage, EnemyTeamID: "enemy", Death: damage.Defeat, EnemyPool: []corebattle.LifetimeActor{summoned}, AppearancePositions: []int{0}},
		Transformations: &corebattle.TransformationContext{EffectContext: e},
		Resources:       &damage, Status: status, Reset: reset,
		Revival: &corebattle.RevivalContext{TargetContext: e.TargetContext, Defeat: damage.Defeat, Deaths: status},
		Books:   &corebattle.BookContext{DamageContext: damage},
		Tools: &corebattle.OrdinaryToolContext{DamageContext: damage, EquipmentReset: reset, Death: damage.Defeat, OrdinaryToolInput: corebattle.OrdinaryToolInput{
			RequesterMaxHP: &maxHP, Inspection: map[string]corebattle.InspectionContent{"enemy": {Empty: true}},
		}},
	}
	var d BattleDefinitions
	d.RegisterPlayerCallbacks(shared, 3)
	d.RegisterGemCallbacks(shared, &damage)
	d.RegisterEquippedExtensions(&corebattle.EquippedExtensionContext{DamageContext: damage, Death: damage.Defeat})
	return s, corebattle.CallbackContext{TargetContext: e.TargetContext, Damage: &damage}, d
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
	"book-211-copy": func(s *corebattle.LifetimeState, f *corebattle.CallbackContext) {
		s.Actors[2].MaxHP, f.Arguments = 999, []string{"ally"}
	},
	"tool-214": func(s *corebattle.LifetimeState, _ *corebattle.CallbackContext) {
		s.Actors[1].HP, s.Actors[1].MaxHP = 1, 999
	},
	"gem_cover": afflict(""),
	"tool-168": func(s *corebattle.LifetimeState, f *corebattle.CallbackContext) {
		f.Arguments = []string{"job-02"}
		sp := 1
		s.Actors[0].JobHistory = map[string]*int{"job-02": &sp}
	},
}

func afflict(status corebattle.StatusEffect) func(*corebattle.LifetimeState, *corebattle.CallbackContext) {
	return func(s *corebattle.LifetimeState, f *corebattle.CallbackContext) {
		s.Actors[2].Status, f.Arguments = string(status), []string{"ally"}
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
	s, f, d := narrationFixture()
	// Enemy-targeted entries ignore a name outside their side.
	f.Arguments = []string{"fallen"}
	if n, ok := strings.CutPrefix(id, "extension-"); ok {
		s.Actors[0].ItemDefinitionIDs = []string{"item-" + n}
	}
	if setup := narrationSetups[id]; setup != nil {
		setup(&s, &f)
	}
	ops, err := d.InvocationAction(&s, &f, []string{id}, lowDraws{})
	if err == nil {
		err = s.ApplyInvocations(&f, d.Invocations, ops, lowDraws{})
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
	"revival":              "tool-6 book-173 book-196 gem_revive_sky_1 gem_revive_sky_2 gem_revive_sky_3",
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
