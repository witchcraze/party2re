package battle

import (
	"testing"
)

func TestAreaDeathGemRunsEachDefeatOwnerInOrder(t *testing.T) {
	s, c := twoStrikeFixture()
	s.actor("self").Gear.AccessoryID = "item-110"
	s.actor("self").ItemDefinitionIDs = []string{"item-110"}
	c.Defeat.FieldAtLoad = "fortress"
	applyCalls := 0
	c.Defeat.Fortress = &DefeatRewards{
		Validate: func(*LifetimeState, TargetContext, string) error { return nil },
		Apply:    func(*LifetimeState, TargetContext, string) error { applyCalls++; return nil },
		Project: func(p *LifetimeState, _ TargetContext, _ string) ([]LifetimeState, error) {
			return []LifetimeState{*p}, nil
		},
	}
	c.Defeat.Rewards.Project = func(p *LifetimeState, _ TargetContext, _ string) ([]LifetimeState, error) {
		p.actor("self").HP = 1000
		return []LifetimeState{*p}, nil
	}
	c.Defeat.Rewards.Apply = func(p *LifetimeState, _ TargetContext, _ string) error {
		applyCalls++
		p.actor("self").HP = 1000
		return nil
	}
	rng := &targetRNG{t: t, draws: []float64{0, 0, 0, 0, 0, 0}}
	if _, err := s.ApplyStatusEntry(&c, nil, "gem_instant_death_sky", "", rng); err != nil || applyCalls != 4 || s.actor("self").HP != 1000 {
		t.Fatal(s, applyCalls, err)
	}
	rng.done()
}
