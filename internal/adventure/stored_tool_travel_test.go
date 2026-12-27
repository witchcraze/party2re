package adventure

import (
	"context"
	"errors"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/core/skill"
)

// Job50 reaches travel only through this port; the stored row is consumed by
// the outcome, never by the travel transition.
func TestStoredToolTravelThroughJob50(t *testing.T) {
	for _, tc := range []struct {
		name, mode, stage string
		result            corebattle.StoredToolResult
	}{
		{"applied", "try", "stage-15", corebattle.StoredToolConsumed},
		{"wrong mode", "challenge", "stage-00", corebattle.StoredToolRetained},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, r, _, _ := travelFixture(t)
			r.Mode = tc.mode
			r.Admission.StageID = "stage-00"
			for i := range r.Battle.Actors {
				r.Battle.Actors[i].TeamID = "party"
			}
			travel, transition := s.prepareStoredToolTravel(context.Background(), r, "a", nil)
			frame := corebattle.TargetContext{ActorID: "a", PartyIDs: []string{"a", "b"}}
			held := ""
			f := corebattle.CallbackContext{TargetContext: frame, Assets: &corebattle.JobAssets{
				RequesterID: "a", HeldToolID: &held, StoredItem: "item-066",
				StoredTools: []corebattle.StoredTool{{InstanceID: "wing", DefinitionID: "item-066", Category: item.UsageCategoryCombatOnly}},
			}}
			var d skill.BattleDefinitions
			d.RegisterPlayerCallbacks(skill.PlayerCallbackContexts{JobAssets: &corebattle.JobAssetContext{DamageContext: corebattle.DamageContext{EffectContext: corebattle.EffectContext{TargetContext: frame}}, Travel: travel}}, 2)
			ops, err := d.InvocationAction(&r.Battle, &f, []string{"job-50-entry-7"}, s.cfg.RNG)
			if err != nil {
				t.Fatal(err)
			}
			if err := r.Battle.ApplyInvocations(&f, d.Invocations, ops, s.cfg.RNG); err != nil {
				t.Fatal(err)
			}
			if r.Stage.ID != tc.stage || r.QuestRoom().StageID != tc.stage || r.Admission.StageID != "stage-00" || f.Assets.StoredOutcomes[0].Result != tc.result || transition.Consume || !r.Battle.StoredToolHistory["party"]["item-066"] {
				t.Fatal(r.Stage.ID, r.QuestRoom().StageID, r.Admission.StageID, f.Assets.StoredOutcomes, transition, r.Battle.StoredToolHistory)
			}
		})
	}
	s, r, _, _ := travelFixture(t)
	travel, _ := s.prepareStoredToolTravel(context.Background(), r, "a", nil)
	if ok, err := travel.Validate("item-168", ""); ok || err != nil {
		t.Fatalf("non-travel tool admitted: ok=%v err=%v", ok, err)
	}
}

func TestStoredToolTravelPropagatesMissingCatalogsAsInternal(t *testing.T) {
	for _, tc := range []struct {
		name      string
		tool      string
		target    string
		drop      func(*NormalRunService)
		wantCause error
	}{
		{
			name:      "nil Stages catalog",
			tool:      "item-066",
			drop:      func(s *NormalRunService) { s.cfg.Stages = nil },
			wantCause: ErrStageNotFound,
		},
		{
			name:      "nil Monsters catalog",
			tool:      "item-150",
			target:    "1",
			drop:      func(s *NormalRunService) { s.cfg.Monsters = nil },
			wantCause: ErrMonsterNotFound,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, r, _, reset := travelFixture(t)
			for i := range r.Battle.Actors {
				r.Battle.Actors[i].TeamID = "party"
			}
			tc.drop(s)
			travel, _ := s.prepareStoredToolTravel(context.Background(), r, "a", &reset)
			frame := corebattle.TargetContext{ActorID: "a", PartyIDs: []string{"a", "b"}}
			held := ""
			f := corebattle.CallbackContext{TargetContext: frame, Assets: &corebattle.JobAssets{
				RequesterID: "a", HeldToolID: &held, StoredItem: tc.tool, StoredTarget: tc.target,
				StoredTools: []corebattle.StoredTool{{InstanceID: "inst", DefinitionID: tc.tool, Category: item.UsageCategoryCombatOnly}},
			}}
			var d skill.BattleDefinitions
			d.RegisterPlayerCallbacks(skill.PlayerCallbackContexts{JobAssets: &corebattle.JobAssetContext{DamageContext: corebattle.DamageContext{EffectContext: corebattle.EffectContext{TargetContext: frame}}, Travel: travel}}, 2)
			if _, err := d.InvocationAction(&r.Battle, &f, []string{"job-50-entry-7"}, s.cfg.RNG); !errors.Is(err, corebattle.ErrInternal) || !errors.Is(err, tc.wantCause) {
				t.Fatalf("InvocationAction err = %v, want ErrInternal wrapping %v", err, tc.wantCause)
			}
			if f.Assets.SelectionError {
				t.Fatal("missing catalog reported as selection error")
			}
			if err := r.Battle.ApplyInvocations(&f, d.Invocations, []corebattle.CallbackInvocation{{Kind: "entry", EntryID: "job-50-entry-7"}}, s.cfg.RNG); !errors.Is(err, corebattle.ErrInternal) || !errors.Is(err, tc.wantCause) {
				t.Fatalf("ApplyInvocations err = %v, want ErrInternal wrapping %v", err, tc.wantCause)
			}
			if f.Assets.SelectionError {
				t.Fatal("missing catalog reported as selection error on apply")
			}
		})
	}

	t.Run("travelInputs item-184 with nil Stages catalog", func(t *testing.T) {
		s, r, _, reset := travelFixture(t)
		s.cfg.Stages = nil
		if _, err := s.travelInputs(r, "a", "item-184", &reset); !errors.Is(err, corebattle.ErrInternal) || !errors.Is(err, ErrStageNotFound) {
			t.Fatalf("travelInputs err = %v, want ErrInternal wrapping ErrStageNotFound", err)
		}
	})
}
