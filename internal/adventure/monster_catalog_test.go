package adventure_test

import (
	"testing"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/core/item"
)

func TestMonsterCatalogValidation(t *testing.T) {
	tests := []struct {
		name    string
		monster adventure.Monster
	}{
		{name: "empty id", monster: adventure.Monster{ID: "", Name: "Slime", HP: 10, Attack: 1, Defense: 1, Agility: 1}},
		{name: "empty name", monster: adventure.Monster{ID: "m-1", Name: "", HP: 10, Attack: 1, Defense: 1, Agility: 1}},
		{name: "zero hp", monster: adventure.Monster{ID: "m-1", Name: "Slime", HP: 0, Attack: 1, Defense: 1, Agility: 1}},
		{name: "negative hp", monster: adventure.Monster{ID: "m-1", Name: "Slime", HP: -5, Attack: 1, Defense: 1, Agility: 1}},
		{name: "negative attack", monster: adventure.Monster{ID: "m-1", Name: "Slime", HP: 10, Attack: -1, Defense: 1, Agility: 1}},
		{name: "negative defense", monster: adventure.Monster{ID: "m-1", Name: "Slime", HP: 10, Attack: 1, Defense: -1, Agility: 1}},
		{name: "negative agility", monster: adventure.Monster{ID: "m-1", Name: "Slime", HP: 10, Attack: 1, Defense: 1, Agility: -1}},
		{name: "negative exp", monster: adventure.Monster{ID: "m-1", Name: "Slime", HP: 10, Attack: 1, Defense: 1, Agility: 1, ExperienceReward: -1}},
		{name: "negative gold", monster: adventure.Monster{ID: "m-1", Name: "Slime", HP: 10, Attack: 1, Defense: 1, Agility: 1, GoldReward: -1}},
		{name: "negative cmp", monster: adventure.Monster{ID: "m-1", Name: "Slime", HP: 10, Attack: 1, Defense: 1, Agility: 1, CMP: -1}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := adventure.NewMonsterCatalog([]adventure.Monster{tt.monster}); err == nil {
				t.Errorf("NewMonsterCatalog(%s) expected error, got nil", tt.name)
			}
		})
	}
}

func TestMonsterCatalogOperations(t *testing.T) {
	m1 := adventure.Monster{ID: "m-1", Name: "Slime", HP: 10, MP: 5, Attack: 6, Defense: 2, Agility: 4, ExperienceReward: 5, GoldReward: 4}
	m2 := adventure.Monster{ID: "m-2", Name: "Goblin", HP: 20, Attack: 12, Defense: 5, Agility: 6, ExperienceReward: 12, GoldReward: 10}

	cat, err := adventure.NewMonsterCatalog([]adventure.Monster{m1, m2})
	if err != nil {
		t.Fatalf("NewMonsterCatalog() error = %v", err)
	}

	found, err := cat.FindByID("m-1")
	if err != nil {
		t.Fatalf("FindByID(m-1) error = %v", err)
	}
	if found.Name != "Slime" {
		t.Errorf("FindByID(m-1).Name = %s, want Slime", found.Name)
	}

	if _, err := cat.FindByID("nonexistent"); err == nil {
		t.Error("FindByID(nonexistent) expected error, got nil")
	}

	monsters := cat.Monsters()
	if len(monsters) != 2 {
		t.Errorf("Monsters() count = %d, want 2", len(monsters))
	}
}

func TestInitialMonsterCatalogValid(t *testing.T) {
	cat, err := adventure.InitialMonsterCatalog()
	if err != nil {
		t.Fatalf("InitialMonsterCatalog() error = %v", err)
	}

	monsters := cat.Monsters()
	if len(monsters) == 0 {
		t.Fatal("InitialMonsterCatalog() returned empty list")
	}

	itemCat, err := item.InitialCatalog()
	if err != nil {
		t.Fatalf("item.InitialCatalog() error = %v", err)
	}

	seenIDs := make(map[string]bool)
	for _, m := range monsters {
		if seenIDs[m.ID] {
			t.Errorf("duplicate monster ID: %s", m.ID)
		}
		seenIDs[m.ID] = true

		if m.ID == "" {
			t.Errorf("monster has empty ID")
		}
		if m.Name == "" {
			t.Errorf("monster %s has empty Name", m.ID)
		}
		if m.HP <= 0 {
			t.Errorf("monster %s has non-positive HP: %d", m.ID, m.HP)
		}
		if m.Attack < 0 || m.Defense < 0 || m.Agility < 0 || m.ExperienceReward < 0 || m.GoldReward < 0 {
			t.Errorf("monster %s has negative stats/rewards: %#v", m.ID, m)
		}

		for _, dropID := range m.DropItemIDs {
			if _, err := itemCat.FindByID(dropID); err != nil {
				t.Errorf("monster %s references unknown drop item %s: %v", m.ID, dropID, err)
			}
		}
	}
}
