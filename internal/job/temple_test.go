package job

import (
	"context"
	"errors"
	"slices"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
	corejob "github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

func templeService(t *testing.T, char corecharacter.Character, items ...string) (*Service, *inventoryRepoStub) {
	t.Helper()
	state, _ := corejob.NewCharacterJob(char.ID, char.JobID)
	state.RecordedJobSP = map[string]int{"job-01": 30, "job-05": 12}
	state.History = []corejob.Change{{FromJobID: "job-05", ToJobID: "job-01"}, {FromJobID: "job-01", ToJobID: "job-05"}}
	inv, _ := coreinventory.New(char.ID)
	for _, id := range items {
		instance, _ := item.NewInstance(id, 1)
		_ = inv.Add(instance)
	}
	invRepo := &inventoryRepoStub{inventory: inv}
	svc, err := NewService(&repositoryStub{value: state}, WithCharacterRepository(&charRepoStub{char: char}), WithInventoryRepository(invRepo),
		WithFutureMemoryRepository(&futureMemoryRepoStub{memories: []corecharacter.FutureMemory{{ID: "fm1", CharacterID: char.ID}}}))
	if err != nil {
		t.Fatal(err)
	}
	return svc, invRepo
}

func ids(defs []corejob.Definition) []string {
	out := make([]string, 0, len(defs))
	for _, def := range defs {
		out = append(out, def.ID)
	}
	return out
}

func TestTempleStatusListsAcceptedChoices(t *testing.T) {
	char := corecharacter.Character{ID: "c1", JobID: "job-05", OldJobID: "job-01", Level: 25, Gender: corecharacter.GenderMale}
	svc, _ := templeService(t, char, "item-168")
	status, err := svc.TempleStatus(context.Background(), char.ID)
	if err != nil {
		t.Fatal(err)
	}
	changeable := ids(status.Changeable)
	// job-33 needs item-027 and job-84 worn armor-29; neither is held.
	if !slices.Contains(changeable, "job-02") || slices.Contains(changeable, "job-33") || slices.Contains(changeable, "job-84") || slices.Contains(changeable, "starter") {
		t.Fatalf("changeable %v", changeable)
	}
	if got := ids(status.Recallable); !slices.Equal(got, []string{"job-01", "job-05"}) {
		t.Fatalf("recallable %v", got)
	}
	if got := ids(status.RecallOld); !slices.Equal(got, []string{"job-01", "job-05"}) {
		t.Fatalf("recallOld %v", got)
	}
	if status.RecallItem != "item-168" || len(status.FutureMemories) != 1 {
		t.Fatalf("item %q memories %v", status.RecallItem, status.FutureMemories)
	}
	if !status.CanRecall || status.CanRestore || !status.CanRecallFuture {
		t.Fatalf("offers = recall:%v restore:%v future:%v, want true/false/true", status.CanRecall, status.CanRestore, status.CanRecallFuture)
	}

	svc, _ = templeService(t, char, "item-027")
	if status, _ = svc.TempleStatus(context.Background(), char.ID); !slices.Contains(ids(status.Changeable), "job-33") || status.RecallItem != "" || status.CanRecall || !status.CanRecallFuture {
		t.Fatalf("held item-027: %v %q recall:%v future:%v", ids(status.Changeable), status.RecallItem, status.CanRecall, status.CanRecallFuture)
	}
}

func TestTempleStatusOfferFlags(t *testing.T) {
	baseChar := corecharacter.Character{ID: "c1", JobID: "job-05", OldJobID: "job-01", Level: 25, Gender: corecharacter.GenderMale}
	for _, tc := range []struct {
		name            string
		char            corecharacter.Character
		items           []string
		recordedJobs    int
		futureMemories  int
		canRecall       bool
		canRestore      bool
		canRecallFuture bool
	}{
		{
			name:            "eligible for recall and future recall",
			char:            baseChar,
			items:           []string{"item-168"},
			recordedJobs:    2,
			futureMemories:  1,
			canRecall:       true,
			canRestore:      false,
			canRecallFuture: true,
		},
		{
			name:            "fewer than two recallable jobs hides recall",
			char:            baseChar,
			items:           []string{"item-168"},
			recordedJobs:    1,
			futureMemories:  1,
			canRecall:       false,
			canRestore:      false,
			canRecallFuture: true,
		},
		{
			name:            "no recall item hides recall",
			char:            baseChar,
			items:           nil,
			recordedJobs:    2,
			futureMemories:  1,
			canRecall:       false,
			canRestore:      false,
			canRecallFuture: true,
		},
		{
			name:            "no future memories hides future recall",
			char:            baseChar,
			items:           []string{"item-168"},
			recordedJobs:    2,
			futureMemories:  0,
			canRecall:       true,
			canRestore:      false,
			canRecallFuture: false,
		},
		{
			name: "persistent job memory offers only restore",
			char: corecharacter.Character{
				ID: "c1", JobID: "job-05", OldJobID: "job-01", Level: 25, Gender: corecharacter.GenderMale,
				JobMemory: &corecharacter.JobMemory{Kind: corecharacter.JobMemoryKindPersistent, JobID: "job-02"},
			},
			items:           []string{"item-168"},
			recordedJobs:    2,
			futureMemories:  1,
			canRecall:       false,
			canRestore:      true,
			canRecallFuture: false,
		},
		{
			name: "persistent job memory with item-243 offers a temporary recall",
			char: corecharacter.Character{
				ID: "c1", JobID: "job-05", OldJobID: "job-01", Level: 25, Gender: corecharacter.GenderMale,
				JobMemory: &corecharacter.JobMemory{Kind: corecharacter.JobMemoryKindPersistent, JobID: "job-02"},
			},
			items:          []string{"item-243"},
			recordedJobs:   2,
			futureMemories: 1,
			canRecall:      true,
			canRestore:     false,
		},
		{
			name: "both job memories hide all memory commands",
			char: corecharacter.Character{
				ID: "c1", JobID: "job-05", OldJobID: "job-01", Level: 25, Gender: corecharacter.GenderMale,
				JobMemory: &corecharacter.JobMemory{Kind: corecharacter.JobMemoryKindTemporary, JobID: "job-01", Covered: &corecharacter.JobMemory{Kind: corecharacter.JobMemoryKindPersistent, JobID: "job-02"}},
			},
			items:          []string{"item-243"},
			recordedJobs:   2,
			futureMemories: 1,
			canRecall:      false,
			canRestore:     false,
		},
		{
			name: "temporary job memory hides all memory commands",
			char: corecharacter.Character{
				ID: "c1", JobID: "job-05", OldJobID: "job-01", Level: 25, Gender: corecharacter.GenderMale,
				JobMemory: &corecharacter.JobMemory{Kind: corecharacter.JobMemoryKindTemporary, JobID: "job-02"},
			},
			items:           []string{"item-168"},
			recordedJobs:    2,
			futureMemories:  1,
			canRecall:       false,
			canRestore:      false,
			canRecallFuture: false,
		},
		{
			name: "over-level hides recall while keeping future recall",
			char: corecharacter.Character{
				ID: "c1", JobID: "job-05", OldJobID: "job-01", Level: 25, Gender: corecharacter.GenderMale,
				OverLevel: true,
			},
			items:           []string{"item-168"},
			recordedJobs:    2,
			futureMemories:  1,
			canRecall:       false,
			canRestore:      false,
			canRecallFuture: true,
		},
		{
			name: "over-level with persistent job memory hides restore",
			char: corecharacter.Character{
				ID: "c1", JobID: "job-05", OldJobID: "job-01", Level: 25, Gender: corecharacter.GenderMale,
				OverLevel: true,
				JobMemory: &corecharacter.JobMemory{Kind: corecharacter.JobMemoryKindPersistent, JobID: "job-02"},
			},
			items:           []string{"item-168"},
			recordedJobs:    2,
			futureMemories:  1,
			canRecall:       false,
			canRestore:      false,
			canRecallFuture: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, _ := corejob.NewCharacterJob(tc.char.ID, tc.char.JobID)
			state.RecordedJobSP = map[string]int{"job-01": 30}
			state.History = []corejob.Change{{FromJobID: "job-01", ToJobID: "job-05"}}
			if tc.recordedJobs >= 2 {
				state.RecordedJobSP["job-05"] = 12
				state.History = []corejob.Change{{FromJobID: "job-05", ToJobID: "job-01"}, {FromJobID: "job-01", ToJobID: "job-05"}}
			}
			inv, _ := coreinventory.New(tc.char.ID)
			for _, id := range tc.items {
				instance, _ := item.NewInstance(id, 1)
				_ = inv.Add(instance)
			}
			var memories []corecharacter.FutureMemory
			if tc.futureMemories > 0 {
				memories = []corecharacter.FutureMemory{{ID: "fm1", CharacterID: tc.char.ID}}
			}
			svc, err := NewService(
				&repositoryStub{value: state},
				WithCharacterRepository(&charRepoStub{char: tc.char}),
				WithInventoryRepository(&inventoryRepoStub{inventory: inv}),
				WithFutureMemoryRepository(&futureMemoryRepoStub{memories: memories}),
			)
			if err != nil {
				t.Fatal(err)
			}
			status, err := svc.TempleStatus(context.Background(), tc.char.ID)
			if err != nil {
				t.Fatal(err)
			}
			if status.CanRecall != tc.canRecall || status.CanRestore != tc.canRestore || status.CanRecallFuture != tc.canRecallFuture {
				t.Fatalf("offers = recall:%v restore:%v future:%v, want %v/%v/%v",
					status.CanRecall, status.CanRestore, status.CanRecallFuture,
					tc.canRecall, tc.canRestore, tc.canRecallFuture)
			}
		})
	}
}

func TestTempleStatusOffersNoChangeOrRecallDuringMemoryOrBelowLevel(t *testing.T) {
	for _, char := range []corecharacter.Character{
		{ID: "c1", JobID: "job-05", OldJobID: "job-01", Level: 25, JobMemory: &corecharacter.JobMemory{JobID: "job-02"}},
		{ID: "c1", JobID: "job-05", OldJobID: "job-01", Level: 25, OverLevel: true},
	} {
		svc, _ := templeService(t, char, "item-168")
		status, err := svc.TempleStatus(context.Background(), char.ID)
		if err != nil || len(status.Recallable) != 0 || len(status.RecallOld) != 0 || (char.JobMemory != nil && len(status.Changeable) != 0) {
			t.Fatalf("%+v: %v %v %v", char, err, ids(status.Changeable), ids(status.Recallable))
		}
	}
	svc, _ := templeService(t, corecharacter.Character{ID: "c1", JobID: "job-05", Level: 19})
	if status, err := svc.TempleStatus(context.Background(), "c1"); err != nil || len(status.Changeable) != 0 {
		t.Fatalf("below level 20: %v %v", err, ids(status.Changeable))
	}
}

func TestTempleStatusFailsOnRequiredRead(t *testing.T) {
	sentinel := errors.New("inventory down")
	svc, _ := templeService(t, corecharacter.Character{ID: "c1", JobID: "job-05", Level: 25})
	svc.inventories = &errInventoryRepoStub{findErr: sentinel}
	if _, err := svc.TempleStatus(context.Background(), "c1"); !errors.Is(err, sentinel) {
		t.Fatalf("err %v", err)
	}
}

func TestExchangeJobRequiresAHeldRecallItem(t *testing.T) {
	char := corecharacter.Character{ID: "c1", JobID: "job-05", OldJobID: "job-01", Level: 25}
	svc, invRepo := templeService(t, char)
	runner := txtest.NewEconomy(t, &charRepoStub{char: char}, invRepo, txtest.Passthrough{})
	svc.economy = runner
	if _, _, err := svc.ExchangeJob(context.Background(), char.ID, "job-01", "job-05"); !errors.Is(err, ErrRequiredItem) {
		t.Fatalf("empty hand: %v", err)
	}
	sentinel := errors.New("inventory down")
	svc.inventories = &errInventoryRepoStub{findErr: sentinel}
	if _, _, err := svc.ExchangeJob(context.Background(), char.ID, "job-01", "job-05"); !errors.Is(err, sentinel) {
		t.Fatalf("read error: %v", err)
	}
}

func TestTempleStatusRecallGenderListsAndCanRecall(t *testing.T) {
	cases := []struct {
		name           string
		recorded       map[string]int
		wantRecallable []string
		wantRecallOld  []string
		wantCanRecall  bool
	}{
		{
			name:           "one matching and one opposite-gender recorded job allows recall",
			recorded:       map[string]int{"job-02": 30, "job-14": 100},
			wantRecallable: []string{"job-02"},
			wantRecallOld:  []string{"job-02", "job-14"},
			wantCanRecall:  true,
		},
		{
			name:           "only opposite-gender recorded jobs hides recall",
			recorded:       map[string]int{"job-14": 100, "job-16": 140},
			wantRecallable: []string{},
			wantRecallOld:  []string{"job-14", "job-16"},
			wantCanRecall:  false,
		},
		{
			name:           "single matching recorded job hides recall",
			recorded:       map[string]int{"job-02": 30},
			wantRecallable: []string{"job-02"},
			wantRecallOld:  []string{"job-02"},
			wantCanRecall:  false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			char := corecharacter.Character{ID: "c1", JobID: "job-01", Level: 25, Gender: corecharacter.GenderMale}
			state, _ := corejob.NewCharacterJob(char.ID, char.JobID)
			state.RecordedJobSP = tc.recorded
			for jobID := range tc.recorded {
				state.History = append(state.History, corejob.Change{FromJobID: jobID, ToJobID: "job-01"})
			}
			inv, _ := coreinventory.New(char.ID)
			crystal, _ := item.NewInstance("item-168", 1)
			_ = inv.Add(crystal)

			svc, err := NewService(
				&repositoryStub{value: state},
				WithCharacterRepository(&charRepoStub{char: char}),
				WithInventoryRepository(&inventoryRepoStub{inventory: inv}),
				WithFutureMemoryRepository(&futureMemoryRepoStub{}),
			)
			if err != nil {
				t.Fatal(err)
			}
			status, err := svc.TempleStatus(context.Background(), char.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got := ids(status.Recallable); !slices.Equal(got, tc.wantRecallable) {
				t.Fatalf("Recallable = %v, want %v", got, tc.wantRecallable)
			}
			if got := ids(status.RecallOld); !slices.Equal(got, tc.wantRecallOld) {
				t.Fatalf("RecallOld = %v, want %v", got, tc.wantRecallOld)
			}
			if status.CanRecall != tc.wantCanRecall {
				t.Fatalf("CanRecall = %v, want %v", status.CanRecall, tc.wantCanRecall)
			}
		})
	}
}
