package boss

import (
	"reflect"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

func TestBanishFallenIncludesFallenNPCsAndHelpers(t *testing.T) {
	state := corebattle.LifetimeState{
		Actors: []corebattle.LifetimeActor{
			{Participant: corebattle.Participant{ID: "living-player", HP: 100}, NPC: false},
			{Participant: corebattle.Participant{ID: "fallen-player", HP: 0}, NPC: false},
			{Participant: corebattle.Participant{ID: "fallen-player-helper", HP: 0}, NPC: false, RosterIdentity: "calling-59"},
			{Participant: corebattle.Participant{ID: "fallen-npc-helper", HP: 0}, NPC: true, RosterIdentity: "calling-60"},
			{Participant: corebattle.Participant{ID: "fallen-enemy", HP: 0}, NPC: true},
			{Participant: corebattle.Participant{ID: "living-enemy", HP: 500}, NPC: true},
		},
	}

	if err := dejon.Execute(&state, nil, nil); err != nil {
		t.Fatalf("dejon.Execute() error = %v", err)
	}

	wantBanished := []bool{false, true, true, true, true, false}
	for i, want := range wantBanished {
		if got := state.Actors[i].Banished; got != want {
			t.Errorf("actor %q Banished = %v, want %v", state.Actors[i].ID, got, want)
		}
	}

	wantNarration := []corebattle.Narration{
		{Kind: corebattle.NarrateBanished, Target: "fallen-player"},
		{Kind: corebattle.NarrateBanished, Target: "fallen-player-helper"},
		{Kind: corebattle.NarrateBanished, Target: "fallen-npc-helper"},
		{Kind: corebattle.NarrateBanished, Target: "fallen-enemy"},
	}
	if got := state.TakeNarration(); !reflect.DeepEqual(got, wantNarration) {
		t.Fatalf("narration = %+v, want %+v", got, wantNarration)
	}
}
