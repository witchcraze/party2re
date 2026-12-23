package battle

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
	return a != nil && a.SpeciesID == "monster-710" && float64(a.HP) < float64(a.MaxHP)*limit
}

// hatchNPC101 replaces the egg with the job97 dragon at full HP.
func (s *LifetimeState) hatchNPC101(c *RosterContext) RosterResult {
	s.Narrate(Narration{Kind: NarrateHatched, Actor: c.ActorID})
	a := s.actor(c.ActorID)
	a.Icon, a.SpeciesID, a.Jobs.JobID, a.HP, a.MP = "mon_712", "monster-712", "job-97", a.MaxHP, int(float64(a.MaxMP)*.1)
	a.Attack, a.Defense, a.Agility = 600, 600, 600
	a.BaseStats = BattleBaseStats{Attack: 600, Defense: 600, Agility: 600}
	return RosterResult{Applied: true}
}
