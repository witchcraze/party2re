package battle

import "strings"

// NPCJobEntries retains source positions, including duplicate-name weights.
// The NPC selector binds names to the last eligible entry; it must not dedupe
// this list or treat it as the full NPC catalog. Evidence: _skill.cgi:7043–7212,
// 7215–7412,7802–7886,8077–8121; _npc_action.cgi:177–224,313–322.
func NPCJobEntries(job int) []CallbackEntry {
	switch job {
	case 88, 90, 91, 92, 93, 94:
		return npcStatusEntries(job)
	case 95:
		return []CallbackEntry{
			{ID: "npc-job-95-position-0", Name: "stage-summon", MPCost: 50},
			{ID: "npc-job-95-position-1", Name: "stage-summon", MPCost: 50},
		}
	case 96:
		return []CallbackEntry{
			{ID: "npc-job-96-position-0", Name: "puppet-control"},
			{ID: "npc-job-96-position-1", Name: "enemy-calm"},
		}
	case 99:
		return []CallbackEntry{{ID: "npc-job-99-position-0", Name: "escape"}}
	case 100:
		return []CallbackEntry{
			{ID: "npc-job-100-position-0", Name: "shared-grudge", MPCost: 99},
			{ID: "npc-job-100-position-1", Name: "kitchen-knife", MPCost: 99},
		}
	case 101:
		// Evidence: _skill.cgi:7424–7463; positions share job95's name.
		return []CallbackEntry{
			{ID: "npc-job-101-position-0", Name: "stage-summon", MPCost: 50},
			{ID: "npc-job-101-position-1", Name: "stage-summon", MPCost: 50},
		}
	case 97:
		return []CallbackEntry{
			{ID: "npc-job-97-position-0", Name: "scattered-strikes", MPCost: 24},
			{ID: "npc-job-97-position-1", Name: "burst-strikes", MPCost: 20},
			{ID: "npc-job-97-position-2", Name: "effect-dispel", MPCost: 30},
			{ID: "npc-job-97-position-3", Name: "defense-for-strength", MPCost: 9},
			{ID: "npc-job-97-position-4", Name: "reckless-wave", MPCost: 30},
			{ID: "npc-job-97-position-5", Name: "recoil-strike", MPCost: 40},
			{ID: "npc-job-97-position-6", Name: "vulnerable-charge", MPCost: 33},
			{ID: "npc-job-97-position-7", Name: "dark-breath-wave", MPCost: 80},
			{ID: "npc-job-97-position-8", Name: "paralyzing-magic-wave", MPCost: 70},
			{ID: "npc-job-97-position-9", Name: "poisoned-life-reduction", MPCost: 42},
			{ID: "npc-job-97-position-10", Name: "sleeping-magic-wave", MPCost: 66},
		}
	case 98:
		return []CallbackEntry{
			{ID: "npc-job-98-position-0", Name: "life-to-one", MPCost: 44},
			{ID: "npc-job-98-position-1", Name: "effect-dispel", MPCost: 30},
			{ID: "npc-job-98-position-2", Name: "party-magic-reflection", MPCost: 30},
			{ID: "npc-job-98-position-3", Name: "fortified-magic-barrier", MPCost: 23},
			{ID: "npc-job-98-position-4", Name: "vulnerable-charge", MPCost: 44},
			{ID: "npc-job-98-position-5", Name: "life-to-one", MPCost: 44},
			{ID: "npc-job-98-position-6", Name: "draining-rain", MPCost: 40},
			{ID: "npc-job-98-position-7", Name: "vulnerable-breath", MPCost: 40},
			{ID: "npc-job-98-position-8", Name: "dark-breath-wave", MPCost: 80},
			{ID: "npc-job-98-position-9", Name: "meteor-flurry", MPCost: 99},
			{ID: "npc-job-98-position-10", Name: "great-magic-wave", MPCost: 99},
		}
	case 400:
		return []CallbackEntry{
			{ID: "npc-job-400-position-0", Name: "shadow-scythe", MPCost: 42},
			{ID: "npc-job-400-position-1", Name: "bloody-cross", MPCost: 44},
			{ID: "npc-job-400-position-2", Name: "phantom-dance", MPCost: 48},
			{ID: "npc-job-400-position-3", Name: "black-mist", RequiredSP: 100, MPCost: 64},
			{ID: "npc-job-400-position-4", Name: "black-apocalypse", RequiredSP: 100, MPCost: 150},
			{ID: "npc-job-400-position-5", Name: "zero-fake", RequiredSP: 100, MPCost: 80},
		}
	case 402:
		return []CallbackEntry{
			{ID: "npc-job-402-position-0", Name: "triple-magic", MPCost: 71},
			{ID: "npc-job-402-position-1", Name: "binding-blessing", MPCost: 78},
			{ID: "npc-job-402-position-2", Name: "sealing-cross", MPCost: 64},
			{ID: "npc-job-402-position-3", Name: "swift-flurry", RequiredSP: 100, MPCost: 50},
			{ID: "npc-job-402-position-4", Name: "barrier-break", RequiredSP: 100, MPCost: 55},
			{ID: "npc-job-402-position-5", Name: "shared-mana-strike", RequiredSP: 100, MPCost: 80},
		}
	case 405:
		return NPCJob405Variants()[0]
	case 406:
		return []CallbackEntry{
			{ID: "npc-job-406-position-0", Name: "snowfall", MPCost: 22},
			{ID: "npc-job-406-position-1", Name: "roll", MPCost: 17},
			{ID: "npc-job-406-position-2", Name: "snowball-barrage", MPCost: 30},
		}
	case 407:
		// Evidence: _skill.cgi:8284–8317; positions 0/1 share one name.
		return []CallbackEntry{
			{ID: "npc-job-407-position-0", Name: "ice-consolidation", MPCost: 24},
			{ID: "npc-job-407-position-1", Name: "ice-consolidation", MPCost: 24},
			{ID: "npc-job-407-position-2", Name: "ice-storm", MPCost: 55},
			{ID: "npc-job-407-position-3", Name: "freezing-wave", MPCost: 66},
		}
	case 408:
		return []CallbackEntry{
			{ID: "npc-job-408-position-0", Name: "divine-aura", MPCost: 75},
			{ID: "npc-job-408-position-1", Name: "crystal-storm", MPCost: 89},
			{ID: "npc-job-408-position-2", Name: "freezing-wave", MPCost: 87},
		}
	case 444:
		return []CallbackEntry{
			{ID: "npc-job-444-position-0", Name: "dystopia-scythe", MPCost: 76},
			{ID: "npc-job-444-position-1", Name: "calamity-cross", MPCost: 88},
			{ID: "npc-job-444-position-2", Name: "phantom-waltz", MPCost: 94},
			{ID: "npc-job-444-position-3", Name: "vague-fear", RequiredSP: 100, MPCost: 26},
			{ID: "npc-job-444-position-4", Name: "extinction", RequiredSP: 100, MPCost: 99},
		}
	case 501:
		return []CallbackEntry{
			{ID: "npc-job-501-position-0", Name: "line-laser", RequiredSP: 10, MPCost: 33},
			{ID: "npc-job-501-position-1", Name: "energy-charge", RequiredSP: 50, MPCost: 22},
			{ID: "npc-job-501-position-2", Name: "electromagnetic-barrier", RequiredSP: 100, MPCost: 40},
			{ID: "npc-job-501-position-3", Name: "break-shock", RequiredSP: 150, MPCost: 26},
			{ID: "npc-job-501-position-4", Name: "meltdown-burst", RequiredSP: 200, MPCost: 67},
		}
	case 502:
		return []CallbackEntry{
			{ID: "npc-job-502-position-0", Name: "jet-smash", MPCost: 16},
			{ID: "npc-job-502-position-1", Name: "death-chase", RequiredSP: 50, MPCost: 24},
			{ID: "npc-job-502-position-2", Name: "napalm-rain", RequiredSP: 100, MPCost: 22},
		}
	case 504:
		return []CallbackEntry{
			{ID: "npc-job-504-position-0", Name: "poison-shower", MPCost: 50},
			{ID: "npc-job-504-position-1", Name: "scatter-net", MPCost: 26},
			{ID: "npc-job-504-position-2", Name: "virulent-fog", MPCost: 78},
			{ID: "npc-job-504-position-3", Name: "death-curse", RequiredSP: 100, MPCost: 79},
			{ID: "npc-job-504-position-4", Name: "flame-inferno", MPCost: 60},
			{ID: "npc-job-504-position-5", Name: "demon-whip", RequiredSP: 100, MPCost: 44},
		}
	case 505:
		return []CallbackEntry{
			{ID: "npc-job-505-position-0", Name: "overflowing-curse", MPCost: 40},
			{ID: "npc-job-505-position-1", Name: "sandstorm", MPCost: 43},
			{ID: "npc-job-505-position-2", Name: "palermo-meteor", MPCost: 99},
			{ID: "npc-job-505-position-3", Name: "blood-sword-arts", MPCost: 67},
			{ID: "npc-job-505-position-4", Name: "necromancy", MPCost: 30},
		}
	case 506:
		return []CallbackEntry{
			{ID: "npc-job-506-position-0", Name: "catastrophe"},
			{ID: "npc-job-506-position-1", Name: "uraeus-form"},
		}
	case 507:
		return []CallbackEntry{
			{ID: "npc-job-507-position-0", Name: "jamming-wave"},
			{ID: "npc-job-507-position-1", Name: "shock-shield"},
			{ID: "npc-job-507-position-2", Name: "purge-shot"},
			{ID: "npc-job-507-position-3", Name: "repair-device"},
		}
	case 403:
		return []CallbackEntry{
			{ID: "npc-job-403-position-0", Name: "neutral-wave", RequiredSP: 10, MPCost: 34},
			{ID: "npc-job-403-position-1", Name: "reducing-wall", RequiredSP: 40, MPCost: 27},
			{ID: "npc-job-403-position-2", Name: "three-pronged-strike", RequiredSP: 70, MPCost: 40},
			{ID: "npc-job-403-position-3", Name: "cleansing-vortex", RequiredSP: 130, MPCost: 76},
		}
	}
	return nil
}

func npcRosterCommand(id string) string {
	switch id {
	case "npc-job-95-position-0", "npc-job-95-position-1":
		return "summon"
	case "npc-job-99-position-0":
		return "escape"
	case "npc-job-101-position-0", "npc-job-101-position-1":
		return "hatch"
	}
	return ""
}

// npc101Hatches is job101's egg branch: the sealed icon below 20% (position 0)
// or 10% (position 1) of MaxHP. The selector binds the shared name to position
// 1, so the 20% body is unreachable from NPC selection.
func (s *LifetimeState) npc101Hatches(c *RosterContext, id string) bool {
	a, limit := s.actor(c.ActorID), .1
	if id == "npc-job-101-position-0" {
		limit = .2
	}
	return a != nil && strings.Contains(a.Icon, "710") && float64(a.HP) < float64(a.MaxHP)*limit
}

// hatchNPC101 replaces the egg with the job97 dragon at full HP.
func (s *LifetimeState) hatchNPC101(c *RosterContext) RosterResult {
	s.Narrate(Narration{Kind: NarrateHatched, Actor: c.ActorID})
	a := s.actor(c.ActorID)
	a.Icon, a.SpeciesID, a.Jobs.JobID, a.HP, a.MP = "mon/712.gif", "monster-712", "job-97", a.MaxHP, int(float64(a.MaxMP)*.1)
	a.Attack, a.Defense, a.Agility = 600, 600, 600
	a.BaseStats = BattleBaseStats{Attack: 600, Defense: 600, Agility: 600}
	return RosterResult{Applied: true}
}

// NPCJob405Variants are the healthy and wounded (HP ≤ 50%) tables; positions
// 0, 4 and 5 switch body and name. Evidence: _skill.cgi:7888–8076.
func NPCJob405Variants() [2][]CallbackEntry {
	shared := func(wounded bool) []CallbackEntry {
		suffix, prefix := "", ""
		if wounded {
			suffix, prefix = "-wounded", "greater-"
		}
		return []CallbackEntry{
			{ID: "npc-job-405-position-0" + suffix, Name: prefix + "holy-barrage", MPCost: 81},
			{ID: "npc-job-405-position-1", Name: "triple-blessing", MPCost: 88},
			{ID: "npc-job-405-position-2", Name: "sealing-baptism", MPCost: 76},
			{ID: "npc-job-405-position-3", Name: "world-renewal", RequiredSP: 100, MPCost: 80},
			{ID: "npc-job-405-position-4" + suffix, Name: prefix + "barrier-slash", RequiredSP: 100, MPCost: 79},
			{ID: "npc-job-405-position-5" + suffix, Name: prefix + "triad-slash", RequiredSP: 100, MPCost: 90},
		}
	}
	return [2][]CallbackEntry{shared(false), shared(true)}
}
