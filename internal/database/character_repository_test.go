package database

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

func TestNewCharacterRepositoryNilDB(t *testing.T) {
	repo, err := NewCharacterRepository(nil)
	if err == nil || repo != nil {
		t.Fatalf("NewCharacterRepository(nil) = (%v, %v), want error", repo, err)
	}
}

func TestCharacterRepositoryPersistsAndLoadsCharacter(t *testing.T) {
	db := OpenTestDB(t)

	ctx := context.Background()
	player, err := CreateTestPlayer(ctx, db)
	if err != nil {
		t.Fatal(err)
	}

	repository, err := NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	name := "R_" + player.ID[:6]
	want, err := corecharacter.NewWithOptions(name, "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	want.PlayerID = player.ID

	if _, err := repository.FindByPlayerID(ctx, player.ID); !errors.Is(err, corecharacter.ErrNotFound) {
		t.Fatalf("FindByPlayerID(missing) error = %v, want ErrNotFound", err)
	}

	if err := repository.Save(ctx, want); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	// Verify auto-initialized depot
	depotRepo, err := NewDepotRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	dep, err := depotRepo.FindByCharacterID(ctx, want.ID)
	if err != nil {
		t.Fatalf("FindByCharacterID() after Save error = %v, want auto-initialized depot", err)
	}
	if dep.Capacity < 5 || dep.CharacterID != want.ID {
		t.Fatalf("unexpected auto-initialized depot: %+v", dep)
	}

	got, err := repository.FindByID(ctx, want.ID)
	if err != nil {
		t.Fatalf("FindByID() error = %v", err)
	}
	if got != want {
		t.Fatalf("FindByID() = %#v, want %#v", got, want)
	}

	// FindByPlayerID
	byPlayer, err := repository.FindByPlayerID(ctx, player.ID)
	if err != nil {
		t.Fatalf("FindByPlayerID() error = %v", err)
	}
	if byPlayer != want {
		t.Fatalf("FindByPlayerID() = %#v, want %#v", byPlayer, want)
	}

	// Update character
	want.Level = 2
	want.Experience = 20
	want.Money = 350
	want.Stats.HP = 25
	want.SP = 1
	want.Orb = "srbgyp"
	if err := repository.Update(ctx, want); err != nil {
		t.Fatalf("Update() error = %v", err)
	}

	updated, err := repository.FindByID(ctx, want.ID)
	if err != nil {
		t.Fatalf("FindByID() after update error = %v", err)
	}
	if updated != want {
		t.Fatalf("FindByID() after update = %#v, want %#v", updated, want)
	}

	// FindByName & FindByNameForUpdate
	byName, err := repository.FindByName(ctx, want.Name)
	if err != nil || byName.ID != want.ID {
		t.Fatalf("FindByName() error = %v, got %+v", err, byName)
	}

	byNameUpdate, err := repository.FindByNameForUpdate(ctx, want.Name)
	if err != nil || byNameUpdate.ID != want.ID {
		t.Fatalf("FindByNameForUpdate() error = %v, got %+v", err, byNameUpdate)
	}

	// Profile Operations
	defaultProf, err := repository.GetProfile(ctx, want.ID)
	if err != nil || defaultProf.CharacterID != want.ID {
		t.Fatalf("GetProfile(default) error = %v, got %+v", err, defaultProf)
	}

	profToSave := defaultProf
	profToSave.AvatarURL = "https://i.imgur.com/AvATest.gif"
	profToSave.AuraEffect = 5
	profToSave.BioData = map[string]string{
		"hobby": "Coding",
	}
	if err := repository.SaveProfile(ctx, profToSave); err != nil {
		t.Fatalf("SaveProfile() error = %v", err)
	}

	loadedProf, err := repository.GetProfile(ctx, want.ID)
	if err != nil {
		t.Fatalf("GetProfile() after save error = %v", err)
	}
	if loadedProf.AvatarURL != "https://i.imgur.com/AvATest.gif" || loadedProf.AuraEffect != 5 || loadedProf.BioData["hobby"] != "Coding" {
		t.Fatalf("unexpected loaded profile: %+v", loadedProf)
	}

	// Nonexistent character errors
	nonexistent, _ := corecharacter.NewWithOptions("Nonexist", "job-01", "m", nil)
	if err := repository.Update(ctx, nonexistent); err != corecharacter.ErrNotFound {
		t.Fatalf("Update(nonexistent) error = %v, want %v", err, corecharacter.ErrNotFound)
	}
	if _, err := repository.FindByID(ctx, "nonexistent_id"); err != corecharacter.ErrNotFound {
		t.Fatalf("FindByID(nonexistent) error = %v, want %v", err, corecharacter.ErrNotFound)
	}

	// Delete character
	if err := repository.Delete(ctx, want.ID); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}

	// Ensure character is deleted
	if _, err := repository.FindByID(ctx, want.ID); err != corecharacter.ErrNotFound {
		t.Fatalf("FindByID() after Delete() = %v, want %v", err, corecharacter.ErrNotFound)
	}
}

func TestCharacterRepositoryFindNamesByIDs(t *testing.T) {
	db := OpenTestDB(t)
	ctx := context.Background()
	repo, err := NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	empty, err := repo.FindNamesByIDs(ctx, []string{"", ""})
	if err != nil || len(empty) != 0 {
		t.Fatalf("FindNamesByIDs(empty) = (%v, %v), want empty map", empty, err)
	}

	p1, err := CreateTestPlayer(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := CreateTestPlayer(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	c1, err := corecharacter.NewWithOptions("A_"+p1.ID[:6], "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	c1.PlayerID = p1.ID
	c2, err := corecharacter.NewWithOptions("B_"+p2.ID[:6], "job-01", "f", nil)
	if err != nil {
		t.Fatal(err)
	}
	c2.PlayerID = p2.ID
	if err := repo.Save(ctx, c1); err != nil {
		t.Fatal(err)
	}
	if err := repo.Save(ctx, c2); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = repo.Delete(context.Background(), c1.ID)
		_ = repo.Delete(context.Background(), c2.ID)
	})

	got, err := repo.FindNamesByIDs(ctx, []string{c1.ID, c2.ID, c1.ID, "", "missing-id"})
	if err != nil {
		t.Fatalf("FindNamesByIDs() error = %v", err)
	}
	if len(got) != 2 || got[c1.ID] != c1.Name || got[c2.ID] != c2.Name {
		t.Fatalf("FindNamesByIDs() = %v, want {%s:%s, %s:%s}", got, c1.ID, c1.Name, c2.ID, c2.Name)
	}
}

func TestCharacterRepositoryFindPresentationsByIDs(t *testing.T) {
	db := OpenTestDB(t)
	ctx := context.Background()
	repo, err := NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	for _, ids := range [][]string{nil, {}, {"", ""}} {
		empty, err := repo.FindPresentationsByIDs(ctx, ids)
		if err != nil || len(empty) != 0 {
			t.Fatalf("FindPresentationsByIDs(%v) = (%v, %v), want empty map", ids, empty, err)
		}
	}

	p1, err := CreateTestPlayer(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := CreateTestPlayer(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	c1, err := corecharacter.NewWithOptions("P_"+p1.ID[:5], "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	c1.PlayerID = p1.ID
	c1.Color = "#112233"
	c2, err := corecharacter.NewWithOptions("Q_"+p2.ID[:5], "job-01", "f", nil)
	if err != nil {
		t.Fatal(err)
	}
	c2.PlayerID = p2.ID
	c2.Color = "#445566"
	if err := repo.Save(ctx, c1); err != nil {
		t.Fatal(err)
	}
	if err := repo.Save(ctx, c2); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = repo.Delete(context.Background(), c1.ID)
		_ = repo.Delete(context.Background(), c2.ID)
	})

	if err := repo.SaveProfile(ctx, character.Profile{
		CharacterID: c1.ID,
		AvatarURL:   "https://i.imgur.com/AbCdE.gif",
		AuraEffect:  4,
		UpdatedAt:   time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}

	got, err := repo.FindPresentationsByIDs(ctx, []string{c1.ID, c2.ID, c1.ID, "", "missing-id"})
	if err != nil {
		t.Fatalf("FindPresentationsByIDs() error = %v", err)
	}
	wantC1 := character.Presentation{CharacterID: c1.ID, Color: "#112233", AvatarURL: "https://i.imgur.com/AbCdE.gif", AuraEffect: 4}
	wantC2 := character.Presentation{CharacterID: c2.ID, Color: "#445566", AvatarURL: "", AuraEffect: 0}
	if len(got) != 2 || got[c1.ID] != wantC1 || got[c2.ID] != wantC2 {
		t.Fatalf("FindPresentationsByIDs() = %+v, want {%s:%+v, %s:%+v}", got, c1.ID, wantC1, c2.ID, wantC2)
	}
}
