package job

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreequipment "github.com/witchcraze/party2re/internal/core/equipment"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
	corejob "github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/core/skill"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type mockNewsPublisher struct {
	published []string
	err       error
}

func (m *mockNewsPublisher) PublishNews(_ context.Context, category, line string) error {
	m.published = append(m.published, category+"|"+line)
	return m.err
}

type futureMemoryRepoStub struct {
	memories []corecharacter.FutureMemory
}

func (f *futureMemoryRepoStub) Save(_ context.Context, memory corecharacter.FutureMemory) error {
	f.memories = append(f.memories, memory)
	return nil
}

func (f *futureMemoryRepoStub) FindByCharacterID(_ context.Context, characterID string) ([]corecharacter.FutureMemory, error) {
	var results []corecharacter.FutureMemory
	for _, m := range f.memories {
		if m.CharacterID == characterID {
			results = append(results, m)
		}
	}
	return results, nil
}

func (f *futureMemoryRepoStub) Delete(_ context.Context, characterID, memoryID string) error {
	filtered := make([]corecharacter.FutureMemory, 0, len(f.memories))
	for _, m := range f.memories {
		if m.CharacterID == characterID && m.ID == memoryID {
			continue
		}
		filtered = append(filtered, m)
	}
	f.memories = filtered
	return nil
}

type repositoryStub struct{ value corejob.CharacterJob }

func (r *repositoryStub) Save(_ context.Context, value corejob.CharacterJob) error {
	r.value = value
	return nil
}
func (r *repositoryStub) FindByCharacterID(_ context.Context, _ string) (corejob.CharacterJob, error) {
	return r.value, nil
}

func TestServiceChangeJobMasteryThresholdAndIdempotency(t *testing.T) {
	ctx := context.Background()
	catalog, _ := corejob.NewCatalog([]corejob.Definition{
		{ID: "mage", Name: "Mage", CMPTier: 1, MasterySP: 5},
		{ID: "warrior", Name: "Warrior", CMPTier: 1, MasterySP: 5},
	})
	state, _ := corejob.NewCharacterJob("character-1", "mage")
	repo := &repositoryStub{value: state}
	charRepo := &charRepoStub{char: corecharacter.Character{
		ID:     "character-1",
		JobID:  "mage",
		Level:  20,
		SP:     4,
		Gender: corecharacter.GenderMale,
	}}
	var masteryMemories int
	svc, err := NewService(
		repo,
		WithCatalog(catalog),
		WithCharacterRepository(charRepo),
		WithInventoryRepository(&inventoryRepoStub{}), withTestEconomy(t),
		WithMemoryRecorder(func(_ context.Context, _ string, kind corecharacter.MemoryKind, _ string) error {
			if kind == corecharacter.MemoryJobMaster {
				masteryMemories++
			}
			return nil
		}),
	)
	if err != nil {
		t.Fatal(err)
	}

	// Below mastery SP threshold (4 < 5): departing mage does not master it.
	if _, got, err := svc.ChangeJob(ctx, "character-1", "warrior"); err != nil {
		t.Fatal(err)
	} else if got.IsMastered("mage") || masteryMemories != 0 {
		t.Fatalf("SP 4 should not master mage: mastered=%v memories=%d", got.IsMastered("mage"), masteryMemories)
	}

	// Return to mage, reach threshold SP 5, and depart again: masters mage once.
	charRepo.char.Level = 20
	if _, _, err := svc.ChangeJob(ctx, "character-1", "mage"); err != nil {
		t.Fatal(err)
	}
	charRepo.char.Level = 20
	charRepo.char.SP = 5
	if _, got, err := svc.ChangeJob(ctx, "character-1", "warrior"); err != nil {
		t.Fatal(err)
	} else if !got.IsMastered("mage") || masteryMemories != 1 {
		t.Fatalf("SP 5 should master mage once: mastered=%v memories=%d", got.IsMastered("mage"), masteryMemories)
	}

	// Departing an already-mastered job at high SP does not re-emit mastery memory.
	charRepo.char.Level = 20
	if _, _, err := svc.ChangeJob(ctx, "character-1", "mage"); err != nil {
		t.Fatal(err)
	}
	charRepo.char.Level = 20
	charRepo.char.SP = 99
	if _, got, err := svc.ChangeJob(ctx, "character-1", "warrior"); err != nil {
		t.Fatal(err)
	} else if !got.IsMastered("mage") || masteryMemories != 1 {
		t.Fatalf("already-mastered mage should not re-emit mastery: mastered=%v memories=%d", got.IsMastered("mage"), masteryMemories)
	}
}

type charRepoStub struct {
	char corecharacter.Character
}

func (c *charRepoStub) FindByID(_ context.Context, _ string) (corecharacter.Character, error) {
	return c.char, nil
}

func (c *charRepoStub) FindByIDForUpdate(_ context.Context, _ string) (corecharacter.Character, error) {
	return c.char, nil
}

func (c *charRepoStub) Update(_ context.Context, char corecharacter.Character) error {
	c.char = char
	return nil
}

type inventoryRepoStub struct {
	inventory coreinventory.Inventory
}

type skillProviderStub map[string][]skill.Definition

func (s skillProviderStub) SkillsForJob(jobID string) []skill.Definition {
	return s[jobID]
}

func (r *inventoryRepoStub) FindByCharacterID(_ context.Context, _ string) (coreinventory.Inventory, error) {
	return r.inventory, nil
}

func (r *inventoryRepoStub) FindByCharacterIDForUpdate(_ context.Context, _ string) (coreinventory.Inventory, error) {
	return r.inventory, nil
}

func (r *inventoryRepoStub) Save(_ context.Context, value coreinventory.Inventory) error {
	r.inventory = value
	return nil
}

type guildAwarderStub struct {
	points map[string]int
	err    error
}

func (g *guildAwarderStub) AddGuildPoints(_ context.Context, characterID string, points int) error {
	if g.err != nil {
		return g.err
	}
	g.points[characterID] += points
	return nil
}

func TestServiceListAndChangeJob(t *testing.T) {
	state, _ := corejob.NewCharacterJob("character-1", "starter")
	repo := &repositoryStub{value: state}
	char := corecharacter.Character{
		ID:        "character-1",
		JobID:     "starter",
		Level:     20,
		Gender:    corecharacter.GenderMale,
		OverLevel: true,
	}
	charRepo := &charRepoStub{char: char}
	svc, err := NewService(repo, WithCharacterRepository(charRepo), WithInventoryRepository(&inventoryRepoStub{}), withTestEconomy(t))
	if err != nil {
		t.Fatal(err)
	}

	defs := svc.ListDefinitions()
	if len(defs) == 0 {
		t.Fatal("expected non-empty job definitions list")
	}

	updatedChar, updatedJob, err := svc.ChangeJob(context.Background(), "character-1", "job-01")
	if err != nil {
		t.Fatal(err)
	}
	if updatedChar.JobID != "job-01" || updatedJob.CurrentJobID != "job-01" {
		t.Fatalf("expected job job-01, got char=%s, job=%s", updatedChar.JobID, updatedJob.CurrentJobID)
	}
	if len(updatedJob.History) != 1 || updatedJob.History[0] != (corejob.Change{FromJobID: "starter", ToJobID: "job-01"}) {
		t.Fatalf("expected job change history [{starter -> job-01}], got %#v", updatedJob.History)
	}
	if updatedChar.OverLevel {
		t.Fatalf("expected OverLevel to be reset to false on job change, got %v", updatedChar.OverLevel)
	}
}

func TestServiceChangeJob_SameJobPreservesOverLevel(t *testing.T) {
	ctx := context.Background()

	t.Run("same job preserves OverLevel true", func(t *testing.T) {
		state, _ := corejob.NewCharacterJob("char-same-job", "job-01")
		repo := &repositoryStub{value: state}
		char := corecharacter.Character{
			ID:        "char-same-job",
			JobID:     "job-01",
			Level:     30,
			Gender:    corecharacter.GenderMale,
			OverLevel: true,
			Stats:     corecharacter.Stats{MaxHP: 200, MaxMP: 100, HP: 50, MP: 50, Attack: 60, Defense: 40, Agility: 40},
		}
		charRepo := &charRepoStub{char: char}
		svc, err := NewService(repo, WithCharacterRepository(charRepo), WithInventoryRepository(&inventoryRepoStub{}), withTestEconomy(t))
		if err != nil {
			t.Fatal(err)
		}

		updatedChar, updatedJob, err := svc.ChangeJob(ctx, char.ID, "job-01")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if updatedChar.JobID != "job-01" || updatedJob.CurrentJobID != "job-01" {
			t.Fatalf("expected job job-01, got char=%s, job=%s", updatedChar.JobID, updatedJob.CurrentJobID)
		}
		if !updatedChar.OverLevel {
			t.Fatalf("expected OverLevel true to be preserved on same job change, got %v", updatedChar.OverLevel)
		}
		if updatedChar.Level != 1 {
			t.Fatalf("expected level 1, got %d", updatedChar.Level)
		}
		if updatedChar.Experience != 0 {
			t.Fatalf("expected exp 0, got %d", updatedChar.Experience)
		}
		if updatedChar.Stats.MaxHP != 100 {
			t.Fatalf("expected MaxHP 100, got %d", updatedChar.Stats.MaxHP)
		}
	})

	t.Run("same job preserves OverLevel false", func(t *testing.T) {
		state, _ := corejob.NewCharacterJob("char-same-job-false", "job-01")
		repo := &repositoryStub{value: state}
		char := corecharacter.Character{
			ID:        "char-same-job-false",
			JobID:     "job-01",
			Level:     30,
			Gender:    corecharacter.GenderMale,
			OverLevel: false,
		}
		charRepo := &charRepoStub{char: char}
		svc, err := NewService(repo, WithCharacterRepository(charRepo), WithInventoryRepository(&inventoryRepoStub{}), withTestEconomy(t))
		if err != nil {
			t.Fatal(err)
		}

		updatedChar, _, err := svc.ChangeJob(ctx, char.ID, "job-01")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if updatedChar.OverLevel {
			t.Fatalf("expected OverLevel false on same job change, got %v", updatedChar.OverLevel)
		}
	})
}

func TestServiceChangeJobAwardsGuildPoints(t *testing.T) {
	state, _ := corejob.NewCharacterJob("character-1", "starter")
	repo := &repositoryStub{value: state}
	char := corecharacter.Character{
		ID:        "character-1",
		JobID:     "starter",
		Level:     20,
		Gender:    corecharacter.GenderMale,
		OverLevel: false,
	}
	charRepo := &charRepoStub{char: char}
	guildAwarder := &guildAwarderStub{points: make(map[string]int)}

	svc, err := NewService(
		repo,
		WithCharacterRepository(charRepo),
		WithInventoryRepository(&inventoryRepoStub{}), withTestEconomy(t),
		WithGuildPointAwarder(guildAwarder),
	)
	if err != nil {
		t.Fatal(err)
	}

	_, _, err = svc.ChangeJob(context.Background(), "character-1", "job-01")
	if err != nil {
		t.Fatal(err)
	}

	// Legacy job_change.cgi:195 awards +50 GP
	if guildAwarder.points["character-1"] != 50 {
		t.Fatalf("expected 50 guild points, got %d", guildAwarder.points["character-1"])
	}

	// A GP failure fails the job change inside its transaction (#2087).
	failing := &guildAwarderStub{err: errors.New("guild points unavailable")}
	svc, err = NewService(
		&repositoryStub{value: state},
		WithCharacterRepository(&charRepoStub{char: char}),
		WithInventoryRepository(&inventoryRepoStub{}), withTestEconomy(t),
		WithGuildPointAwarder(failing),
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.ChangeJob(context.Background(), "character-1", "job-01"); !errors.Is(err, failing.err) {
		t.Fatalf("expected guild points error, got %v", err)
	}
}

func TestServiceChangeJobUsesSPMasteryAndConsumesRequiredItem(t *testing.T) {
	char := corecharacter.Character{
		ID: "character-1", JobID: "job-old", Gender: corecharacter.GenderMale, Level: 20, SP: 10,
		Stats: corecharacter.Stats{MaxHP: 40, MaxMP: 20, HP: 10, MP: 5, Attack: 20, Defense: 20, Agility: 20},
	}
	state, _ := corejob.NewCharacterJob(char.ID, char.JobID)
	repo := &repositoryStub{value: state}
	charRepo := &charRepoStub{char: char}
	inventory, _ := coreinventory.New(char.ID)
	itemInstance, _ := item.NewInstance("job-token", 1)
	_ = inventory.Add(itemInstance)
	invRepo := &inventoryRepoStub{inventory: inventory}
	catalog, _ := corejob.NewCatalog([]corejob.Definition{
		{ID: "job-old", Name: "Old", CMPTier: 1, MasterySP: 10},
		{ID: "job-new", Name: "New", CMPTier: 1, RequiredItemID: "job-token"},
	})
	svc, err := NewService(repo, WithCatalog(catalog), WithCharacterRepository(charRepo), WithInventoryRepository(invRepo), withTestEconomy(t))
	if err != nil {
		t.Fatal(err)
	}

	updated, updatedState, err := svc.ChangeJob(context.Background(), char.ID, "job-new")
	if err != nil {
		t.Fatal(err)
	}
	if updated.Level != 1 || updated.Experience != 0 || updated.JobLevel != 1 ||
		updated.Stats.MaxHP != 20 || updated.Stats.HP != 20 || updated.Stats.MP != 10 ||
		updated.SP != 0 || updated.OldJobID != "job-old" || updated.OldSP != 10 {
		t.Fatalf("updated character = %#v", updated)
	}
	if !updatedState.IsMastered("job-old") {
		t.Fatalf("old job was not mastered: %#v", updatedState)
	}
	if invRepo.inventory.Quantity("job-token") != 0 {
		t.Fatal("required item was not consumed")
	}
}

func TestServiceChangeJobRejectsLowLevelAndMissingItem(t *testing.T) {
	char := corecharacter.Character{ID: "character-1", JobID: "job-old", Level: 19, Gender: corecharacter.GenderMale}
	state, _ := corejob.NewCharacterJob(char.ID, char.JobID)
	repo := &repositoryStub{value: state}
	charRepo := &charRepoStub{char: char}
	catalog, _ := corejob.NewCatalog([]corejob.Definition{
		{ID: "job-old", Name: "Old", CMPTier: 1},
		{ID: "job-new", Name: "New", CMPTier: 1, RequiredItemID: "token"},
	})
	svc, _ := NewService(repo, WithCatalog(catalog), WithCharacterRepository(charRepo), WithInventoryRepository(&inventoryRepoStub{}), withTestEconomy(t))
	if _, _, err := svc.ChangeJob(context.Background(), char.ID, "job-new"); !errors.Is(err, corejob.ErrJobUnavailable) {
		t.Fatalf("low-level error = %v", err)
	}

	char.Level = 20
	charRepo.char = char
	if _, _, err := svc.ChangeJob(context.Background(), char.ID, "job-new"); !errors.Is(err, ErrRequiredItem) {
		t.Fatalf("missing item error = %v", err)
	}
}

func TestServiceExchangeJobRestoresRememberedPair(t *testing.T) {
	char := corecharacter.Character{
		ID: "character-1", JobID: "job-01", SP: 2, OldJobID: "job-02", OldSP: 1,
	}
	state, _ := corejob.NewCharacterJob(char.ID, char.JobID)
	state.Master("job-03")
	state.Master("job-04")
	state.MasteredJobSP["job-03"] = 20
	state.MasteredJobSP["job-04"] = 30
	repo := &repositoryStub{value: state}
	charRepo := &charRepoStub{char: char}
	inventory, _ := coreinventory.New(char.ID)
	token, _ := item.NewInstance("item-168", 1)
	_ = inventory.Add(token)
	invRepo := &inventoryRepoStub{inventory: inventory}
	svc, _ := NewService(repo, WithCharacterRepository(charRepo), WithInventoryRepository(invRepo), withTestEconomy(t))

	updated, updatedState, err := svc.ExchangeJob(context.Background(), char.ID, "job-03", "job-04")
	if err != nil {
		t.Fatal(err)
	}
	if updated.JobID != "job-03" || updated.SP != 20 || updated.OldJobID != "job-04" ||
		updated.OldSP != 30 || updated.JobMemory == nil {
		t.Fatalf("exchanged character = %#v", updated)
	}
	if updatedState.CurrentJobID != "job-03" || repo.value.CurrentJobID != "job-03" {
		t.Fatalf("expected state CurrentJobID to be job-03, got updatedState=%s, repo=%s", updatedState.CurrentJobID, repo.value.CurrentJobID)
	}

	restored, restoredState, err := svc.RestoreJobMemory(context.Background(), char.ID)
	if err != nil {
		t.Fatal(err)
	}
	if restored.JobID != "job-01" || restored.SP != 2 || restored.OldJobID != "job-02" ||
		restored.OldSP != 1 || restored.JobMemory != nil {
		t.Fatalf("restored character = %#v", restored)
	}
	if restoredState.CurrentJobID != "job-01" || repo.value.CurrentJobID != "job-01" {
		t.Fatalf("expected state CurrentJobID to be restored to job-01, got restoredState=%s, repo=%s", restoredState.CurrentJobID, repo.value.CurrentJobID)
	}
}

func TestExchangeJobAndRestore_ResetsCostume(t *testing.T) {
	ctx := context.Background()
	catalog, _ := corejob.NewCatalog([]corejob.Definition{
		{ID: "job-01", Name: "Job 1", CMPTier: 1},
		{ID: "job-02", Name: "Job 2", CMPTier: 1},
		{ID: "job-03", Name: "Job 3", CMPTier: 1},
		{ID: "job-04", Name: "Job 4", CMPTier: 1},
	})
	setup := func(itemID string) (*Service, *charRepoStub, *repositoryStub, *failingCostumeResetter) {
		char := corecharacter.Character{
			ID: "char-ex-costume", JobID: "job-01", SP: 2, OldJobID: "job-02", OldSP: 1,
		}
		state, _ := corejob.NewCharacterJob(char.ID, char.JobID)
		state.RecordMastery("job-03", 20, 20)
		state.RecordMastery("job-04", 30, 30)
		repo := &repositoryStub{value: state}
		charRepo := &charRepoStub{char: char}
		inv, _ := coreinventory.New(char.ID)
		token, _ := item.NewInstance(itemID, 1)
		_ = inv.Add(token)
		invRepo := &inventoryRepoStub{inventory: inv}
		resetter := &failingCostumeResetter{}
		svc, err := NewService(repo, WithCatalog(catalog), WithCharacterRepository(charRepo), WithInventoryRepository(invRepo), withTestEconomy(t), WithCostumeResetter(resetter))
		if err != nil {
			t.Fatal(err)
		}
		return svc, charRepo, repo, resetter
	}

	for _, itemID := range []string{"item-168", "item-243"} {
		t.Run("ExchangeJob_"+itemID, func(t *testing.T) {
			svc, _, _, resetter := setup(itemID)
			if _, _, err := svc.ExchangeJob(ctx, "char-ex-costume", "job-03", "job-04"); err != nil {
				t.Fatalf("ExchangeJob(%s) failed: %v", itemID, err)
			}
			if resetter.calledFor != "char-ex-costume" {
				t.Fatalf("expected ResetCostume called for char-ex-costume, got %q", resetter.calledFor)
			}
			if itemID == "item-168" {
				resetter.calledFor = ""
				if _, _, err := svc.RestoreJobMemory(ctx, "char-ex-costume"); err != nil {
					t.Fatalf("RestoreJobMemory failed: %v", err)
				}
				if resetter.calledFor != "char-ex-costume" {
					t.Fatalf("expected RestoreJobMemory to call ResetCostume, got %q", resetter.calledFor)
				}
			}
		})
	}

	t.Run("ExchangeJob_ResetErrorAbortsSave", func(t *testing.T) {
		svc, charRepo, repo, resetter := setup("item-168")
		sentinel := errors.New("costume reset failed")
		resetter.err = sentinel
		if _, _, err := svc.ExchangeJob(ctx, "char-ex-costume", "job-03", "job-04"); !errors.Is(err, sentinel) {
			t.Fatalf("expected sentinel error, got %v", err)
		}
		if charRepo.char.JobID != "job-01" || charRepo.char.JobMemory != nil || repo.value.CurrentJobID != "job-01" {
			t.Fatalf("expected state unchanged on reset failure: char=%+v job=%+v", charRepo.char, repo.value)
		}
	})

	t.Run("RestoreJobMemory_ResetErrorAbortsSave", func(t *testing.T) {
		svc, charRepo, repo, resetter := setup("item-168")
		if _, _, err := svc.ExchangeJob(ctx, "char-ex-costume", "job-03", "job-04"); err != nil {
			t.Fatal(err)
		}
		sentinel := errors.New("costume reset failed")
		resetter.err = sentinel
		if _, _, err := svc.RestoreJobMemory(ctx, "char-ex-costume"); !errors.Is(err, sentinel) {
			t.Fatalf("expected sentinel error, got %v", err)
		}
		if charRepo.char.JobID != "job-03" || charRepo.char.JobMemory == nil || repo.value.CurrentJobID != "job-03" {
			t.Fatalf("expected recalled memory kept on reset failure: char=%+v job=%+v", charRepo.char, repo.value)
		}
	})
}

func TestServiceRestoreActiveJob(t *testing.T) {
	ctx := context.Background()
	state, _ := corejob.NewCharacterJob("character-1", "job-01")
	repo := &repositoryStub{value: state}
	svc, _ := NewService(repo)

	// 1. Success case
	err := svc.RestoreActiveJob(ctx, "character-1", "job-05")
	if err != nil {
		t.Fatal(err)
	}
	if repo.value.CurrentJobID != "job-05" {
		t.Fatalf("expected repo.value.CurrentJobID to be job-05, got %s", repo.value.CurrentJobID)
	}

	// 2. Repository FindByCharacterID unexpected error is NOT swallowed as NotFound
	dbErr := errors.New("db connection failure")
	errRepo := &errRepoStub{findErr: dbErr}
	svcErr, _ := NewService(errRepo)
	err = svcErr.RestoreActiveJob(ctx, "character-1", "job-05")
	if !errors.Is(err, dbErr) {
		t.Fatalf("expected dbErr, got %v", err)
	}

	// 3. Repository Save error is propagated
	saveErr := errors.New("save failure")
	errSaveRepo := &errRepoStub{value: state, saveErr: saveErr}
	svcSaveErr, _ := NewService(errSaveRepo)
	err = svcSaveErr.RestoreActiveJob(ctx, "character-1", "job-05")
	if !errors.Is(err, saveErr) {
		t.Fatalf("expected saveErr, got %v", err)
	}
}

func TestServiceMasteryUsesFinalSkillSPInsteadOfLevel(t *testing.T) {
	ctx := context.Background()
	char := corecharacter.Character{ID: "character-1", JobID: "mage", Level: 20, SP: 6, Gender: corecharacter.GenderMale}
	state, _ := corejob.NewCharacterJob(char.ID, char.JobID)
	repo := &repositoryStub{value: state}
	charRepo := &charRepoStub{char: char}
	catalog, _ := corejob.NewCatalog([]corejob.Definition{
		{ID: "mage", Name: "Mage", CMPTier: 1, MasterySP: 80},
		{ID: "warrior", Name: "Warrior", CMPTier: 1, MasterySP: 80},
	})
	skills := skillProviderStub{"mage": {
		{ID: "first", RequiredSP: 2, Effect: corebattle.Effect{Kind: "damage"}},
		{ID: "final", RequiredSP: 7, Effect: corebattle.Effect{Kind: "damage"}},
	}}
	svc, _ := NewService(repo, WithCatalog(catalog), WithCharacterRepository(charRepo), WithInventoryRepository(&inventoryRepoStub{}), withTestEconomy(t), WithSkillProvider(skills))

	// Level 20 >= 7, but SP 6 < final skill RequiredSP 7 -> must not master mage.
	if _, got, err := svc.ChangeJob(ctx, char.ID, "warrior"); err != nil || got.IsMastered("mage") {
		t.Fatalf("SP 6 should not master mage: err=%v, state=%#v", err, got)
	}

	// Return to mage and depart with SP 7 (< MasterySP 80, == final skill RequiredSP 7) -> masters mage.
	charRepo.char.Level = 20
	if _, _, err := svc.ChangeJob(ctx, char.ID, "mage"); err != nil {
		t.Fatal(err)
	}
	charRepo.char.Level = 20
	charRepo.char.SP = 7
	if _, got, err := svc.ChangeJob(ctx, char.ID, "warrior"); err != nil || !got.IsMastered("mage") {
		t.Fatalf("SP 7 should master mage via final skill SP: err=%v, state=%#v", err, got)
	}
}

func TestServiceAllJobsCompletionNotification(t *testing.T) {
	ctx := context.Background()
	char := corecharacter.Character{
		ID:     "char-1",
		Name:   "Hero",
		JobID:  "job-72",
		Level:  25,
		SP:     500,
		Gender: corecharacter.GenderMale,
	}
	state, _ := corejob.NewCharacterJob(char.ID, char.JobID)
	// Master 71 completion jobs
	for i := 1; i <= 71; i++ {
		state.Master(fmt.Sprintf("job-%02d", i))
	}
	_ = state.RecordJobSP("job-72", 0)
	repo := &repositoryStub{value: state}
	charRepo := &charRepoStub{char: char}
	newsPub := &mockNewsPublisher{}
	var completionMemories int

	svc, err := NewService(
		repo,
		WithCharacterRepository(charRepo),
		WithInventoryRepository(&inventoryRepoStub{}), withTestEconomy(t),
		WithNewsPublisher(newsPub.PublishNews),
		WithMemoryRecorder(func(_ context.Context, _ string, kind corecharacter.MemoryKind, _ string) error {
			if kind == corecharacter.MemoryCompletion {
				completionMemories++
			}
			return nil
		}),
	)
	if err != nil {
		t.Fatal(err)
	}

	newsPub.err = errors.New("news unavailable")
	if _, _, err := svc.ChangeJob(ctx, char.ID, "job-01"); !errors.Is(err, newsPub.err) || repo.value.AllJobsMastered {
		t.Fatalf("news failure must fail the change without completion, got %v", err)
	}
	newsPub.err, newsPub.published, completionMemories = nil, nil, 0

	// Departing the already recorded 72nd completion job with sufficient SP completes all jobs.
	_, _, err = svc.ChangeJob(ctx, char.ID, "job-01")
	if err != nil {
		t.Fatal(err)
	}

	if !repo.value.AllJobsMastered {
		t.Fatal("expected AllJobsMastered to be true after 72nd job mastery")
	}
	if len(newsPub.published) != 1 {
		t.Fatalf("expected 1 news article, got %d", len(newsPub.published))
	}
	if newsPub.published[0] != "job|Heroがすべての職を極めました。" {
		t.Fatalf("unexpected news article: %s", newsPub.published[0])
	}
	if completionMemories != 1 {
		t.Fatalf("expected 1 completion memory, got %d", completionMemories)
	}

	// Another job change does not re-publish or re-record completion.
	charRepo.char.Level = 25
	charRepo.char.SP = 500
	_, _, err = svc.ChangeJob(ctx, char.ID, "job-02")
	if err != nil {
		t.Fatal(err)
	}
	if len(newsPub.published) != 1 || completionMemories != 1 {
		t.Fatalf("expected completion notifications to remain 1, got news=%d memories=%d", len(newsPub.published), completionMemories)
	}
}

// The 72nd job mastered on its first departure completes at the next change
// (job_change.cgi:256-301), which also unlocks job-73.
func TestServiceAllJobsCompletionWaitsAfterFirstDeparture(t *testing.T) {
	ctx := context.Background()
	char := corecharacter.Character{ID: "char-1", Name: "Hero", JobID: "job-72", Level: 25, SP: 500, Gender: corecharacter.GenderMale}
	state, _ := corejob.NewCharacterJob(char.ID, char.JobID)
	for i := 1; i <= 71; i++ {
		state.Master(fmt.Sprintf("job-%02d", i))
	}
	repo := &repositoryStub{value: state}
	charRepo := &charRepoStub{char: char}
	news := &mockNewsPublisher{}
	svc, err := NewService(repo, WithCharacterRepository(charRepo), WithInventoryRepository(&inventoryRepoStub{}),
		withTestEconomy(t), WithNewsPublisher(news.PublishNews))
	if err != nil {
		t.Fatal(err)
	}
	offersSuppin := func() bool {
		t.Helper()
		charRepo.char.Level = 25
		status, err := svc.TempleStatus(ctx, char.ID)
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(status.Changeable, func(d corejob.Definition) bool { return d.ID == corejob.SuppinJobID })
	}

	_, first, err := svc.ChangeJob(ctx, char.ID, "job-01")
	if err != nil || first.MasteredJobID != "job-72" || first.CompletedAll || first.AllJobsMastered || len(news.published) != 0 {
		t.Fatalf("first departure: %+v news=%v err=%v", first, news.published, err)
	}
	if offersSuppin() {
		t.Fatal("job-73 offered before completion")
	}
	if _, _, err := svc.ChangeJob(ctx, char.ID, corejob.SuppinJobID); !errors.Is(err, corejob.ErrJobUnavailable) {
		t.Fatalf("job-73 before completion: %v", err)
	}
	_, second, err := svc.ChangeJob(ctx, char.ID, "job-02")
	if err != nil || !second.CompletedAll || len(news.published) != 1 {
		t.Fatalf("next change: %+v news=%v err=%v", second, news.published, err)
	}
	if !offersSuppin() {
		t.Fatal("job-73 not offered after completion")
	}
	if _, third, err := svc.ChangeJob(ctx, char.ID, corejob.SuppinJobID); err != nil || third.CompletedAll || len(news.published) != 1 {
		t.Fatalf("job-73: %+v news=%v err=%v", third, news.published, err)
	}
}

func TestServiceFutureMemorySaveAndRecall(t *testing.T) {
	char := corecharacter.Character{
		ID:         "char-1",
		Name:       "Hero",
		JobID:      "job-05",
		OldJobID:   "job-01",
		Level:      50,
		Experience: 12000,
		SP:         80,
		OldSP:      40,
		Gender:     corecharacter.GenderFemale,
		OverLevel:  true,
		OverFuture: 0, // max 1 slot
		Stats: corecharacter.Stats{
			MaxHP:   600,
			MaxMP:   300,
			HP:      200,
			MP:      100,
			Attack:  150,
			Defense: 110,
			Agility: 90,
		},
	}
	state, _ := corejob.NewCharacterJob(char.ID, char.JobID)
	state.RecordedJobSP = map[string]int{"job-05": 0, "job-01": 0}
	state.History = []corejob.Change{{FromJobID: "job-05", ToJobID: "job-01"}, {FromJobID: "job-01", ToJobID: "job-05"}}
	repo := &repositoryStub{value: state}
	charRepo := &charRepoStub{char: char}
	futureRepo := &futureMemoryRepoStub{}

	inventory, _ := coreinventory.New(char.ID)
	frag, _ := item.NewInstance("item-207", 2)
	_ = inventory.Add(frag)
	invRepo := &inventoryRepoStub{inventory: inventory}

	svc, err := NewService(
		repo,
		WithCharacterRepository(charRepo),
		WithInventoryRepository(invRepo), withTestEconomy(t),
		WithFutureMemoryRepository(futureRepo),
	)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Save future memory
	snapshot, err := svc.SaveFutureMemorySnapshot(context.Background(), charRepo.char)
	if err != nil {
		t.Fatalf("save failed: %v", err)
	}
	if snapshot.JobID != "job-05" || snapshot.Level != 50 || snapshot.MaxHP != 600 {
		t.Fatalf("unexpected saved snapshot: %#v", snapshot)
	}
	// SP saved to state
	if repo.value.RecordedJobSP["job-05"] != 80 || repo.value.RecordedJobSP["job-01"] != 40 {
		t.Fatalf("expected SP recorded in state: %#v", repo.value.RecordedJobSP)
	}

	// 2. Capacity limit check: OverFuture=0 allows only 1 slot (0 <= 0 is ok, next count 1 <= 0 is false)
	_, err = svc.SaveFutureMemorySnapshot(context.Background(), charRepo.char)
	if err == nil || err.Error() != "future memory slot limit reached" {
		t.Fatalf("expected slot limit reached error, got %v", err)
	}

	// 3. Mutate character state
	charRepo.char.JobID = "job-02"
	charRepo.char.OldJobID = "job-05"
	charRepo.char.Level = 1
	charRepo.char.Experience = 0
	charRepo.char.Stats = corecharacter.Stats{MaxHP: 30, MaxMP: 10, HP: 30, MP: 10, Attack: 10, Defense: 10, Agility: 10}
	charRepo.char.SP = 0
	charRepo.char.OldSP = 80
	charRepo.char.OverLevel = false

	// 4. Recall future memory
	restoredChar, restoredState, err := svc.RecallFutureMemory(context.Background(), char.ID, snapshot.ID)
	if err != nil {
		t.Fatalf("RecallFutureMemory failed: %v", err)
	}

	if restoredChar.JobID != "job-05" || restoredChar.OldJobID != "job-01" || restoredChar.Level != 50 ||
		restoredChar.Experience != 12000 || !restoredChar.OverLevel {
		t.Fatalf("unexpected restored char: %#v", restoredChar)
	}
	if restoredChar.Stats.MaxHP != 600 || restoredChar.Stats.HP != 600 || restoredChar.Stats.MaxMP != 300 || restoredChar.Stats.MP != 300 {
		t.Fatalf("unexpected restored stats: %#v", restoredChar.Stats)
	}
	if restoredChar.SP != 80 || restoredChar.OldSP != 40 {
		t.Fatalf("unexpected restored SP: SP=%d, OldSP=%d", restoredChar.SP, restoredChar.OldSP)
	}
	if restoredState.CurrentJobID != "job-05" {
		t.Fatalf("expected CurrentJobID to be restored to job-05, got %s", restoredState.CurrentJobID)
	}

	// Memory slot should be consumed / removed
	memories, err := svc.ListFutureMemories(context.Background(), char.ID)
	if err != nil || len(memories) != 0 {
		t.Fatalf("expected memories to be empty, got %v (err: %v)", memories, err)
	}
}

type mockJobCostumeResetter struct {
	calledFor string
}

func (m *mockJobCostumeResetter) ResetCostume(_ context.Context, characterID string) error {
	m.calledFor = characterID
	return nil
}

func TestChangeJob_ResetsCostume(t *testing.T) {
	char := corecharacter.Character{
		ID:    "char-1",
		Name:  "Hero",
		JobID: "job-01",
		Level: 20,
		SP:    10,
	}
	state, _ := corejob.NewCharacterJob(char.ID, char.JobID)
	repo := &repositoryStub{value: state}
	charRepo := &charRepoStub{char: char}
	costumeResetter := &mockJobCostumeResetter{}

	catalog, _ := corejob.NewCatalog([]corejob.Definition{
		{ID: "job-01", Name: "Job 1", CMPTier: 1},
		{ID: "job-02", Name: "Job 2", CMPTier: 2},
	})

	svc, err := NewService(
		repo,
		WithCatalog(catalog),
		WithCharacterRepository(charRepo),
		WithInventoryRepository(&inventoryRepoStub{}), withTestEconomy(t),
		WithCostumeResetter(costumeResetter),
	)
	if err != nil {
		t.Fatal(err)
	}

	_, _, err = svc.ChangeJob(context.Background(), char.ID, "job-02")
	if err != nil {
		t.Fatalf("ChangeJob failed: %v", err)
	}

	if costumeResetter.calledFor != "char-1" {
		t.Errorf("expected costume resetter called for char-1, got %q", costumeResetter.calledFor)
	}
}

func TestChangeJob_SameJobPreservesCostume(t *testing.T) {
	char := corecharacter.Character{
		ID:       "char-same-costume",
		Name:     "Hero",
		JobID:    "job-01",
		Level:    20,
		JobLevel: 2,
		SP:       10,
	}
	state, _ := corejob.NewCharacterJob(char.ID, char.JobID)
	repo := &repositoryStub{value: state}
	charRepo := &charRepoStub{char: char}
	costumeResetter := &mockJobCostumeResetter{}

	catalog, _ := corejob.NewCatalog([]corejob.Definition{
		{ID: "job-01", Name: "Job 1", CMPTier: 1},
	})

	svc, err := NewService(
		repo,
		WithCatalog(catalog),
		WithCharacterRepository(charRepo),
		WithInventoryRepository(&inventoryRepoStub{}), withTestEconomy(t),
		WithCostumeResetter(costumeResetter),
	)
	if err != nil {
		t.Fatal(err)
	}

	updatedChar, _, err := svc.ChangeJob(context.Background(), char.ID, "job-01")
	if err != nil {
		t.Fatalf("ChangeJob failed: %v", err)
	}
	if updatedChar.JobID != "job-01" || updatedChar.Level != 1 || updatedChar.JobLevel != 3 {
		t.Fatalf("unexpected character state after same-job change: %+v", updatedChar)
	}
	if costumeResetter.calledFor != "" {
		t.Errorf("expected costume resetter not to be called on same-job change, got %q", costumeResetter.calledFor)
	}
}

type jobTrackerStub struct {
	calledFor, jobID string
	err              error
}

func (s *jobTrackerStub) RecordJobChange(ctx context.Context, characterID, jobID string) error {
	s.calledFor, s.jobID = characterID, jobID
	return s.err
}

func TestServiceChangeJobRecordsWeeklyJobChange(t *testing.T) {
	state, _ := corejob.NewCharacterJob("character-1", "starter")
	repo := &repositoryStub{value: state}
	char := corecharacter.Character{
		ID:        "character-1",
		JobID:     "starter",
		Level:     20,
		Gender:    corecharacter.GenderMale,
		OverLevel: false,
	}
	charRepo := &charRepoStub{char: char}
	tracker := &jobTrackerStub{}

	svc, err := NewService(
		repo,
		WithCharacterRepository(charRepo),
		WithInventoryRepository(&inventoryRepoStub{}), withTestEconomy(t),
		WithJobChangeTracker(tracker),
	)
	if err != nil {
		t.Fatal(err)
	}

	_, _, err = svc.ChangeJob(context.Background(), "character-1", "job-01")
	if err != nil {
		t.Fatal(err)
	}

	if tracker.calledFor != "character-1" || tracker.jobID != "job-01" {
		t.Fatalf("expected job tracker called for character-1 changing to job-01, got %q %q", tracker.calledFor, tracker.jobID)
	}
}

func TestServiceChangeJob_JobTrackerErrorPropagates(t *testing.T) {
	state, _ := corejob.NewCharacterJob("character-1", "starter")
	repo := &repositoryStub{value: state}
	char := corecharacter.Character{
		ID:        "character-1",
		JobID:     "starter",
		Level:     20,
		Gender:    corecharacter.GenderMale,
		OverLevel: false,
	}
	charRepo := &charRepoStub{char: char}
	tracker := &jobTrackerStub{err: errors.New("tracking failed")}

	svc, err := NewService(
		repo,
		WithCharacterRepository(charRepo),
		WithInventoryRepository(&inventoryRepoStub{}), withTestEconomy(t),
		WithJobChangeTracker(tracker),
	)
	if err != nil {
		t.Fatal(err)
	}

	_, _, err = svc.ChangeJob(context.Background(), "character-1", "job-01")
	if err == nil {
		t.Fatal("expected ChangeJob to fail when job tracker returns error, got nil")
	}
}

type jobPopularityRecord struct {
	jobID  string
	gender corecharacter.Gender
	points int
}

type jobPopularityStub struct {
	records []jobPopularityRecord
	err     error
}

func (s *jobPopularityStub) RecordJobPopularity(ctx context.Context, jobID string, gender corecharacter.Gender, points int) error {
	if s.err != nil {
		return s.err
	}
	s.records = append(s.records, jobPopularityRecord{
		jobID:  jobID,
		gender: gender,
		points: points,
	})
	return nil
}

func TestServiceChangeJobRecordsJobPopularityPoints(t *testing.T) {
	state, _ := corejob.NewCharacterJob("character-1", "starter")
	repo := &repositoryStub{value: state}
	char := corecharacter.Character{
		ID:        "character-1",
		JobID:     "starter",
		Level:     20,
		Gender:    "m",
		OverLevel: false,
	}
	charRepo := &charRepoStub{char: char}
	tracker := &jobPopularityStub{}

	svc, err := NewService(
		repo,
		WithCharacterRepository(charRepo),
		WithInventoryRepository(&inventoryRepoStub{}), withTestEconomy(t),
		WithJobPopularityTracker(tracker),
	)
	if err != nil {
		t.Fatal(err)
	}

	_, _, err = svc.ChangeJob(context.Background(), "character-1", "job-01")
	if err != nil {
		t.Fatal(err)
	}

	if len(tracker.records) != 1 {
		t.Fatalf("expected 1 popularity record, got %d", len(tracker.records))
	}
	rec := tracker.records[0]
	if rec.jobID != "starter" {
		t.Errorf("expected old job starter, got %s", rec.jobID)
	}
	if rec.gender != "m" {
		t.Errorf("expected gender male, got %s", rec.gender)
	}
	if rec.points != 10 {
		t.Errorf("expected 10 points (floor(20/2)), got %d", rec.points)
	}
}

func TestServiceChangeJob_JobPopularityOddLevelFloorHalving(t *testing.T) {
	tests := []struct {
		level int
		want  int
	}{
		{level: 21, want: 10},
		{level: 25, want: 12},
		{level: 51, want: 25},
	}

	for _, tt := range tests {
		state, _ := corejob.NewCharacterJob("character-1", "starter")
		repo := &repositoryStub{value: state}
		char := corecharacter.Character{
			ID:        "character-1",
			JobID:     "starter",
			Level:     tt.level,
			Gender:    "f",
			OverLevel: false,
		}
		charRepo := &charRepoStub{char: char}
		tracker := &jobPopularityStub{}

		svc, err := NewService(
			repo,
			WithCharacterRepository(charRepo),
			WithInventoryRepository(&inventoryRepoStub{}), withTestEconomy(t),
			WithJobPopularityTracker(tracker),
		)
		if err != nil {
			t.Fatal(err)
		}

		_, _, err = svc.ChangeJob(context.Background(), "character-1", "job-01")
		if err != nil {
			t.Fatal(err)
		}

		if len(tracker.records) != 1 {
			t.Fatalf("expected 1 popularity record, got %d", len(tracker.records))
		}
		if tracker.records[0].points != tt.want {
			t.Errorf("level %d: expected %d points, got %d", tt.level, tt.want, tracker.records[0].points)
		}
	}
}

func TestServiceChangeJob_JobPopularityErrorPropagates(t *testing.T) {
	state, _ := corejob.NewCharacterJob("character-1", "starter")
	repo := &repositoryStub{value: state}
	char := corecharacter.Character{
		ID:        "character-1",
		JobID:     "starter",
		Level:     20,
		Gender:    corecharacter.GenderMale,
		OverLevel: false,
	}
	charRepo := &charRepoStub{char: char}
	tracker := &jobPopularityStub{err: errors.New("popularity tracking failed")}

	svc, err := NewService(
		repo,
		WithCharacterRepository(charRepo),
		WithInventoryRepository(&inventoryRepoStub{}), withTestEconomy(t),
		WithJobPopularityTracker(tracker),
	)
	if err != nil {
		t.Fatal(err)
	}

	_, _, err = svc.ChangeJob(context.Background(), "character-1", "job-01")
	if err == nil {
		t.Fatal("expected ChangeJob to fail when job popularity tracker returns error, got nil")
	}
}

func TestServiceChangeJob_SameJobRecordsPoints(t *testing.T) {
	state, _ := corejob.NewCharacterJob("character-1", "job-01")
	repo := &repositoryStub{value: state}
	char := corecharacter.Character{
		ID:        "character-1",
		JobID:     "job-01",
		Level:     40,
		Gender:    corecharacter.GenderMale,
		OverLevel: false,
	}
	charRepo := &charRepoStub{char: char}
	tracker := &jobPopularityStub{}

	svc, err := NewService(
		repo,
		WithCharacterRepository(charRepo),
		WithInventoryRepository(&inventoryRepoStub{}), withTestEconomy(t),
		WithJobPopularityTracker(tracker),
	)
	if err != nil {
		t.Fatal(err)
	}

	_, _, err = svc.ChangeJob(context.Background(), "character-1", "job-01")
	if err != nil {
		t.Fatal(err)
	}

	if len(tracker.records) != 1 {
		t.Fatalf("expected 1 record on same job change, got %d", len(tracker.records))
	}
	if tracker.records[0].jobID != "job-01" || tracker.records[0].points != 20 {
		t.Errorf("expected job-01 with 20 points, got %v", tracker.records[0])
	}
}

func TestChangeJob_FireFighter_RequiresEquippedArmor_PreValidation(t *testing.T) {
	ctx := context.Background()

	char := corecharacter.Character{
		ID:        "char-1",
		JobID:     "job-01",
		OldJobID:  "job-04",
		Level:     50,
		Gender:    corecharacter.GenderMale,
		OverLevel: true,
	}
	state, _ := corejob.NewCharacterJob(char.ID, char.JobID)
	repo := &repositoryStub{value: state}
	charRepo := &charRepoStub{char: char}
	inv, _ := coreinventory.New(char.ID)
	invRepo := &inventoryRepoStub{inventory: inv}
	equip, _ := coreequipment.New(char.ID)
	equipRepo := &equipmentRepoStub{equipment: equip}

	svc, err := NewService(
		repo,
		WithCharacterRepository(charRepo),
		WithInventoryRepository(invRepo), withTestEconomy(t),
		WithEquipmentRepository(equipRepo),
	)
	if err != nil {
		t.Fatal(err)
	}

	_, _, err = svc.ChangeJob(ctx, char.ID, "job-84")
	if !errors.Is(err, ErrRequiredArmor) {
		t.Fatalf("expected ErrRequiredArmor, got %v", err)
	}
	if charRepo.char.JobID != "job-01" {
		t.Fatalf("expected JobID to remain job-01, got %s", charRepo.char.JobID)
	}
	if repo.value.CurrentJobID != "job-01" {
		t.Fatalf("expected state CurrentJobID to remain job-01, got %s", repo.value.CurrentJobID)
	}
}

func TestChangeJob_Gambler_FromPlayboy_RequiresItemOwnership_PreValidation(t *testing.T) {
	ctx := context.Background()

	char := corecharacter.Character{
		ID:         "char-1",
		JobID:      "job-08",
		Level:      50,
		Gender:     corecharacter.GenderMale,
		CasinoWins: 10,
		OverLevel:  true,
	}
	state, _ := corejob.NewCharacterJob(char.ID, char.JobID)
	repo := &repositoryStub{value: state}
	charRepo := &charRepoStub{char: char}
	inv, _ := coreinventory.New(char.ID)
	invRepo := &inventoryRepoStub{inventory: inv}

	svc, err := NewService(
		repo,
		WithCharacterRepository(charRepo),
		WithInventoryRepository(invRepo), withTestEconomy(t),
	)
	if err != nil {
		t.Fatal(err)
	}

	// Missing item-039 -> ErrRequiredItem
	_, _, err = svc.ChangeJob(ctx, char.ID, "job-46")
	if !errors.Is(err, ErrRequiredItem) {
		t.Fatalf("expected ErrRequiredItem when playboy lacks item-039, got %v", err)
	}
	if charRepo.char.JobID != "job-08" {
		t.Fatalf("expected JobID to remain job-08, got %s", charRepo.char.JobID)
	}

	// With item-039 -> succeeds and item is NOT consumed
	dice, _ := item.NewInstance("item-039", 1)
	_ = invRepo.inventory.Add(dice)

	updatedChar, _, err := svc.ChangeJob(ctx, char.ID, "job-46")
	if err != nil {
		t.Fatalf("expected success with item-039, got %v", err)
	}
	if updatedChar.JobID != "job-46" {
		t.Fatalf("expected job-46, got %s", updatedChar.JobID)
	}
	if invRepo.inventory.Quantity("item-039") != 1 {
		t.Fatalf("expected item-039 preserved (not consumed), got %d", invRepo.inventory.Quantity("item-039"))
	}
}

func withTestEconomy(t testing.TB) Option {
	return func(s *Service) {
		s.economy = txtest.NewEconomy(t, s.characters, s.inventories, txtest.Passthrough{})
	}
}
