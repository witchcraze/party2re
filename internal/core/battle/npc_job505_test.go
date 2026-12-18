package battle

import (
	"testing"

	"github.com/witchcraze/party2re/internal/testutil/randomtest"
)

func TestSpecterPayloadCopiesSpeciesID(t *testing.T) {
	src := &LifetimeActor{
		Participant: Participant{
			ID:        "target",
			MaxMP:     40,
			BaseStats: BattleBaseStats{Attack: 20, Defense: 15, Agility: 10},
			Icon:      "mon/042.gif",
		},
		SpeciesID: "monster-042",
	}

	got := specterPayload(src)
	if got.Icon != "mon/042.gif" || got.SpeciesID != "monster-042" {
		t.Fatalf("specterPayload: Icon=%q SpeciesID=%q, want mon/042.gif and monster-042", got.Icon, got.SpeciesID)
	}
}

func TestNPCJob505NecromancyPreservesSpeciesID(t *testing.T) {
	s, roster := rosterFixture()
	admitRosterDamage(&s, &roster)
	enemy := s.actor("enemy")
	enemy.HP = 1
	enemy.Icon = "mon/042.gif"
	enemy.SpeciesID = "monster-042"

	frame := CallbackContext{
		TargetContext: roster.TargetContext,
		Damage:        &roster.DamageContext,
		Defeat:        roster.Defeat,
	}
	def := NPCJob505Definition("npc-job-505-position-4", &roster)
	if err := def.Execute(&s, &frame, randomtest.NewDeterministic(1)); err != nil {
		t.Fatalf("necromancy Execute error: %v", err)
	}
	if len(frame.Damage.PartyIDs) != 2 {
		t.Fatalf("PartyIDs = %v, want summoner + specter", frame.Damage.PartyIDs)
	}
	specter := s.actor(frame.Damage.PartyIDs[1])
	if specter == nil || specter.Icon != "mon/042.gif" || specter.SpeciesID != "monster-042" {
		t.Fatalf("specter = %+v, want Icon=mon/042.gif and SpeciesID=monster-042", specter)
	}
}
