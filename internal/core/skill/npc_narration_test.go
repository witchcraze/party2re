package skill

import (
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
)

// npcNarrationRows lists, by the narrated kinds, the NPC-only job entries that
// write them under the NPC fixture's lowest draws (_skill.cgi skill_88–507).
// skill_88's grooming and idle claw and skill_100's grudge without kills write
// nothing.
var npcNarrationRows = map[string]string{
	"":                                     "npc-job-88-position-2 npc-job-88-position-3 npc-job-100-position-0",
	"status":                               "npc-job-88-position-0 npc-job-90-position-2 npc-job-91-position-2 npc-job-92-position-0 npc-job-92-position-2",
	"damage":                               "npc-job-88-position-1 npc-job-97-position-4 npc-job-97-position-7 npc-job-98-position-8 npc-job-98-position-10 npc-job-100-position-1 npc-job-400-position-2 npc-job-403-position-0 npc-job-404-position-1 npc-job-406-position-1 npc-job-501-position-0 npc-job-501-position-3 npc-job-501-position-4 npc-job-507-position-2 npc-job-503-position-4",
	"damage status":                        "npc-job-90-position-0 npc-job-90-position-1 npc-job-91-position-0 npc-job-91-position-1 npc-job-92-position-1 npc-job-97-position-8 npc-job-97-position-10",
	"died":                                 "npc-job-93-position-0 npc-job-93-position-1 npc-job-93-position-2",
	"stat_down":                            "npc-job-93-position-3 npc-job-97-position-9",
	"self_destruct died":                   "npc-job-94-position-0",
	"fell_asleep healed":                   "npc-job-94-position-1",
	"enemy_appeared":                       "npc-job-95-position-0 npc-job-95-position-1",
	"puppet_made":                          "npc-job-96-position-0",
	"tension_drop":                         "npc-job-96-position-1",
	"escaped":                              "npc-job-99-position-0",
	"hatched":                              "npc-job-101-position-0 npc-job-101-position-1",
	"damage damage damage":                 "npc-job-97-position-0 npc-job-97-position-1 npc-job-402-position-0 npc-job-403-position-2 npc-job-408-position-1 npc-job-504-position-4 npc-job-503-position-2 npc-job-503-position-2-wounded npc-job-505-position-3",
	"all_dispelled":                        "npc-job-97-position-2 npc-job-98-position-1",
	"stat_lowered stat_up":                 "npc-job-97-position-3 npc-job-404-position-3",
	"damage recoil":                        "npc-job-97-position-5",
	"tension tension":                      "npc-job-97-position-6 npc-job-98-position-4",
	"life_lost":                            "npc-job-98-position-0 npc-job-98-position-5",
	"ruby_light magic_walled magic_walled": "npc-job-98-position-2",
	"stat_up stat_up stat_up magic_light magic_light": "npc-job-98-position-3",
	"damage healed healed healed":                     "npc-job-98-position-6",
	"damage doused":                                   "npc-job-98-position-7",
	"damage damage damage damage defeated":            "npc-job-98-position-9",
	"damage stat_down stat_up":                        "npc-job-400-position-0",
	"damage damage tension tension":                   "npc-job-400-position-1",
	"healed black_mist":                               "npc-job-400-position-3",
	"damage status_became":                            "npc-job-400-position-4",
	"illusion_dispelled":                              "npc-job-400-position-5",
	"stat_up stat_up stat_up stat_up stat_up stat_up stat_up stat_up stat_up status": "npc-job-402-position-1",
	"damage damage status_became status_became":                                      "npc-job-402-position-2 npc-job-405-position-2",
	"damage damage":               "npc-job-402-position-3 npc-job-407-position-2 npc-job-502-position-2 npc-job-503-position-0 npc-job-503-position-0-wounded",
	"barrier_blown damage":        "npc-job-402-position-4",
	"ally_power damage stat_down": "npc-job-402-position-5",
	"stat_up fortified":           "npc-job-403-position-1",
	"maelstrom damage":            "npc-job-403-position-3",
	"vanished":                    "npc-job-404-position-0",
	"stat_lowered healed":         "npc-job-404-position-2",
	"damage healed":               "npc-job-404-position-4 npc-job-444-position-2",
	"phantom_made":                "npc-job-404-shadow-call",
	"damage status damage status damage status damage status":                                  "npc-job-405-position-0",
	"damage status damage status damage status damage status damage status":                    "npc-job-405-position-0-wounded",
	"stat_up stat_up stat_up stat_up stat_up stat_up stat_up stat_up stat_up status fortified": "npc-job-405-position-1",
	"healed healed healed soul_purified tension new_world dispel damage":                       "npc-job-405-position-3",
	"barrier_cut damage":                              "npc-job-405-position-4 npc-job-405-position-4-wounded",
	"damage stat_down":                                "npc-job-405-position-5 npc-job-405-position-5-wounded npc-job-408-position-0 npc-job-505-position-1 npc-job-506-position-0",
	"snowfall status stat_down snowman":               "npc-job-406-position-0",
	"damage status damage status damage status":       "npc-job-406-position-2",
	"ice_vanished joined_spaced joined_spaced healed": "npc-job-407-position-0 npc-job-407-position-1",
	"status stat_down stat_down stat_down":            "npc-job-407-position-3 npc-job-408-position-2",
	"damage status died":                              "npc-job-444-position-0",
	"damage soul_marked damage soul_marked tension tension status_became status_became": "npc-job-444-position-1",
	"stat_up healed fading":             "npc-job-444-position-3",
	"thoughts_collapsed stat_up damage": "npc-job-444-position-4",
	"stat_up tension":                   "npc-job-501-position-1",
	"interception braced":               "npc-job-501-position-2",
	"reckless damage":                   "npc-job-502-position-0",
	"damage damage damage damage damage damage damage damage damage damage recoil":                                  "npc-job-502-position-1",
	"damage status damage stat_down status damage stat_down status damage stat_down status damage stat_down status": "npc-job-504-position-0",
	"net_scattered stat_down status": "npc-job-504-position-1",
	"melted died":                    "npc-job-504-position-2",
	"resisted":                       "npc-job-504-position-3",
	"damage stat_down stat_up damage stat_down stat_up": "npc-job-504-position-5",
	"curse_started":                                             "npc-job-505-position-0",
	"damage damage damage damage":                               "npc-job-505-position-2",
	"damage defeated soul_extracted":                            "npc-job-505-position-4",
	"dread_stance stat_up stat_up stat_up healed healed healed": "npc-job-506-position-1",
	"damage tension recoil":                                     "npc-job-503-position-1",
	// The fallen member's raise and heal go to the caster (_check_party).
	"stat_up stat_capped stat_up healed healed healed interception interception": "npc-job-503-position-3",
	"enemy_appeared enemy_appeared":                                              "npc-job-503-position-5 npc-job-503-position-6",
	"stat_down status":                                                           "npc-job-507-position-0",
	"stat_up shield":                                                             "npc-job-507-position-1",
	"healed":                                                                     "npc-job-507-position-3",
}

func init() {
	phantom := present("phantom")
	for _, id := range []string{"npc-job-404-position-0", "npc-job-404-position-1", "npc-job-404-position-2", "npc-job-404-position-3", "npc-job-404-position-4"} {
		narrationSetups[id] = phantom
	}
	// The egg cracks below a tenth of its HP.
	egg := func(s *corebattle.LifetimeState, _ *corebattle.CallbackContext) {
		s.Actors[0].SpeciesID, s.Actors[0].HP = "monster-710", 50
	}
	narrationSetups["npc-job-101-position-0"], narrationSetups["npc-job-101-position-1"] = egg, egg
	// The ally is one of the stage's ice objects.
	ice := func(s *corebattle.LifetimeState, _ *corebattle.CallbackContext) {
		s.Actors[2].EncounterIdentity = "ice"
	}
	narrationSetups["npc-job-407-position-0"], narrationSetups["npc-job-407-position-1"] = ice, ice
	narrationSetups["npc-job-505-position-1"] = func(s *corebattle.LifetimeState, _ *corebattle.CallbackContext) {
		s.Actors[3].Hit = 95
	}
	narrationSetups["npc-job-505-position-4"] = func(s *corebattle.LifetimeState, _ *corebattle.CallbackContext) {
		s.Actors[3].HP = 1
	}
	narrationSetups["npc-job-504-position-2"] = func(s *corebattle.LifetimeState, _ *corebattle.CallbackContext) {
		s.Actors[3].Temporary = corebattle.TemporaryDefense
	}
}

// The branches the NPC fixture's lowest draws skip.
func TestNPCJobsNarrateTheirOtherBranches(t *testing.T) {
	guarded := func(s *corebattle.LifetimeState, _ *corebattle.CallbackContext) { s.Actors[3].MaxHP = 1000 }
	for _, row := range []struct {
		id, want string
		setup    func(*corebattle.LifetimeState, *corebattle.CallbackContext)
		high     bool
	}{
		{id: "npc-job-93-position-3", want: "resisted", setup: guarded},
		{id: "npc-job-93-position-3", want: "dodged", high: true},
		{id: "npc-job-97-position-9", want: "resisted", setup: guarded},
		{id: "npc-job-98-position-0", want: "resisted", setup: guarded},
		{id: "npc-job-404-position-3", want: "stat_lowered stat_capped", setup: func(s *corebattle.LifetimeState, f *corebattle.CallbackContext) {
			present("phantom")(s, f)
			s.Actors[2].Attack = 999
		}},
		{id: "npc-job-404-shadow-call", want: "phantom_failed", setup: present("phantom")},
		{id: "npc-job-405-position-3", want: "healed healed healed soul_purified world_cracked dispel damage", high: true, setup: func(s *corebattle.LifetimeState, _ *corebattle.CallbackContext) {
			s.Fields.Temporary, s.Fields.Turns = "snow", 20
		}},
		{id: "npc-job-406-position-0", want: "snowfall dodged", high: true},
		{id: "npc-job-444-position-1", want: "damage soul_marked damage soul_marked tension tension", high: true},
		{id: "npc-job-407-position-0", want: "goddess_descends", setup: present("statue-copy-I")},
	} {
		var rng random.Generator = lowDraws{}
		if row.high {
			rng = highDraws{}
		}
		got, err := narrateEntryWith(row.id, rng, row.setup)
		if err != nil || got != row.want {
			t.Errorf("%s: %s (%v), want %s", row.id, got, err, row.want)
		}
	}
}
