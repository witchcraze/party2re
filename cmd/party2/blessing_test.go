package main

import (
	"testing"

	"github.com/witchcraze/party2re/internal/battle"
	"github.com/witchcraze/party2re/internal/chapel"
)

func TestCombatBlessing(t *testing.T) {
	for stored, want := range map[chapel.BlessingType]battle.Blessing{
		chapel.BlessingNone:    battle.BlessingNone,
		chapel.BlessingGold:    battle.BlessingGold,
		chapel.BlessingExp:     battle.BlessingExp,
		chapel.BlessingMonster: battle.BlessingMonster,
		chapel.BlessingDrop:    battle.BlessingTreasure,
		chapel.BlessingCasino:  battle.BlessingNone,
		"unknown":              battle.BlessingNone,
	} {
		if got := combatBlessing(stored); got != want {
			t.Errorf("combatBlessing(%q) = %v, want %v", stored, got, want)
		}
	}
}
