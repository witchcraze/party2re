package battle

import (
	"slices"

	"github.com/witchcraze/party2re/internal/core/random"
)

// NPCJob96Puppet is job96's あやつる: the resolved enemy joins the user's side
// as the NPC @人形<A–Z>. A player target becomes a new actor whose PuppetOf
// names the character; the run host removes that member (_skill.cgi skill_96).
var NPCJob96Puppet = CallbackDefinition{
	Validate: func(s *LifetimeState, f *CallbackContext) error {
		if f == nil || f.Damage == nil || !f.Damage.ActorNPC {
			return ErrUnsupportedEffect
		}
		if err := s.validateTargetContext(f.TargetContext, random.Default()); err != nil {
			return err
		}
		if s.RosterSequence >= 1e15 {
			return ErrInvalidParticipant
		}
		_, _, err := s.actor(f.ActorID).ConvertEnemyCategory(f.TargetContext, npcPuppetPick(f))
		return err
	},
	Execute: func(s *LifetimeState, f *CallbackContext, rng random.Generator) error {
		c := f.Damage
		defer s.ownTargetResources(&c.EffectContext)()
		r, err := s.ResolveEnemyTarget(f.TargetContext, npcPuppetPick(f), rng)
		if err != nil {
			return err
		}
		c.targetResources(r)
		// The letter is drawn even without a target; legacy then names nobody.
		letter := string(rune('A' + int(rng.Float64()*26)))
		target := ""
		if r.Resolved {
			target = r.TargetID
		}
		// Named before the move, as a member's puppet takes a new ID. The source
		// writes the line without a target too, naming nobody.
		s.Narrate(Narration{Kind: NarratePuppetMade, Actor: f.ActorID, Target: target})
		if r.Resolved {
			s.makePuppet(f, r.TargetID, "@人形"+letter)
		}
		return nil
	},
}

func npcPuppetPick(f *CallbackContext) TargetEffect {
	return controlSymbol(npcFrameTarget(f), "puppet", CategoryUntyped)
}

// makePuppet renames the target and moves it to the user's side. A helper's
// roster identity stands for its old name, so the puppet no longer answers to
// it. A player's frozen custom command becomes the puppet's NPC custom.
func (s *LifetimeState) makePuppet(f *CallbackContext, id, name string) {
	t, team := s.actor(id), s.actor(f.ActorID).TeamID
	moved, player := t.TeamID != team, !t.NPC && t.RosterIdentity == ""
	t.Name, t.TeamID, t.NPC, t.RosterIdentity = name, team, true, ""
	if player {
		// The member's consumption ledger was settled per command; the puppet has no inventory.
		t.PuppetOf, t.ID, t.ConsumedItems = t.ID, s.nextRosterID(), nil
		for _, job := range []*string{&t.Jobs.JobID, &t.Jobs.OldJobID} {
			if *job == "" {
				*job = "starter" // A player's missing job is legacy job 0, whose table NPC selection reads.
			}
		}
		if load := t.Custom; load != nil {
			t.NPCLoadout = &NPCLoadout{Source: "puppet", CustomName: load.Name, Gems: load.Gems, CustomCost: load.Cost}
			t.Custom = nil
		}
	}
	frames := []*TargetContext{&f.TargetContext}
	if f.Damage != nil {
		frames = append(frames, &f.Damage.TargetContext)
	}
	// Frames may share backing arrays, so each gets fresh ones.
	other := func(ids []string) []string {
		return slices.DeleteFunc(slices.Clone(ids), func(x string) bool { return x == id })
	}
	for _, c := range frames {
		if i := slices.Index(c.PartyIDs, id); i >= 0 && !moved {
			c.PartyIDs = slices.Clone(c.PartyIDs)
			c.PartyIDs[i] = t.ID
			continue
		}
		c.EnemyIDs, c.MemberOnlyIDs, c.PartyIDs = other(c.EnemyIDs), other(c.MemberOnlyIDs), append(other(c.PartyIDs), t.ID)
	}
}
