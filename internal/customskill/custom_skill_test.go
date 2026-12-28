package customskill_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/customskill"
	"github.com/witchcraze/party2re/internal/gemstore"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

func TestNewServiceRequiresDependencies(t *testing.T) {
	repo, chars, tx, gems, box := &synthesisRepo{}, &synthesisCharacters{}, txtest.Passthrough{}, synthesisGems{}, &synthesisGemBox{}
	if _, err := customskill.NewService(repo, chars, tx, gems, box); err != nil {
		t.Fatal(err)
	}
	for name, build := range map[string]func() (*customskill.Service, error){
		"repository":   func() (*customskill.Service, error) { return customskill.NewService(nil, chars, tx, gems, box) },
		"characters":   func() (*customskill.Service, error) { return customskill.NewService(repo, nil, tx, gems, box) },
		"transactions": func() (*customskill.Service, error) { return customskill.NewService(repo, chars, nil, gems, box) },
		"gems":         func() (*customskill.Service, error) { return customskill.NewService(repo, chars, tx, nil, box) },
		"gem box":      func() (*customskill.Service, error) { return customskill.NewService(repo, chars, tx, gems, nil) },
	} {
		if _, err := build(); !errors.Is(err, customskill.ErrMissingDependency) {
			t.Errorf("without %s: err = %v, want ErrMissingDependency", name, err)
		}
	}
}

func TestSetCustomSkillAllowsCMPExceedingMaxMPWhenSlotsValid(t *testing.T) {
	repo := &synthesisRepo{}
	var items []coreitem.Instance
	for _, id := range []string{"heavy_gem", "heavy_gem"} {
		instance, err := coreitem.NewInstance(id, 1)
		if err != nil {
			t.Fatal(err)
		}
		items = append(items, instance)
	}
	boxRepo := &synthesisGemBox{
		box: gemstore.GemBox{
			CharacterID: "char-low-mp",
			Capacity:    10,
			Items:       items,
		},
	}
	// Character has MaxMP = 5, but CMP total will be 6 + 6 = 12
	chars := &synthesisCharacters{characters: map[string]corecharacter.Character{
		"char-low-mp": {ID: "char-low-mp", Stats: corecharacter.Stats{MaxMP: 5}},
	}}
	service, err := customskill.NewService(repo, chars, txtest.Passthrough{}, synthesisGems{
		"heavy_gem": {ID: "heavy_gem", SlotCost: 1, MPCost: 6},
	}, boxRepo)
	if err != nil {
		t.Fatal(err)
	}

	// In legacy specs, CMP is an independent growth stat; setting a skill whose CMP exceeds battle MaxMP is valid.
	skill, err := service.SetCustomSkill(context.Background(), "char-low-mp", "大魔法", "くらえ", [3]string{"heavy_gem", "heavy_gem", ""})
	if err != nil {
		t.Fatalf("expected synthesis to succeed even when CMP > MaxMP, got error: %v", err)
	}
	if skill.CMP != 12 {
		t.Fatalf("expected CMP 12, got %d", skill.CMP)
	}
}

func TestSetCustomSkillAllowsReturningGemsWhenBoxFullOrOverCapacity(t *testing.T) {
	repo := &synthesisRepo{}
	// Initially, previous skill has 2 gems equipped
	repo.skill = &customskill.CustomSkill{
		CharacterID: "char-cap",
		Name:        "旧スキル",
		CMP:         4,
		Gems:        [3]string{"g1", "g2", ""},
	}

	// GemBox already has 5 items and capacity is 5 (full)
	var items []coreitem.Instance
	for i := 0; i < 5; i++ {
		inst, _ := coreitem.NewInstance("dummy", 1)
		items = append(items, inst)
	}
	boxRepo := &synthesisGemBox{
		box: gemstore.GemBox{
			CharacterID: "char-cap",
			Capacity:    5,
			Items:       items,
		},
	}
	chars := &synthesisCharacters{characters: map[string]corecharacter.Character{
		"char-cap": {ID: "char-cap", JobLevel: 0}, // MinGemBoxCapacity = 5
	}}
	service, err := customskill.NewService(repo, chars, txtest.Passthrough{}, synthesisGems{
		"g1": {ID: "g1", SlotCost: 1, MPCost: 2},
		"g2": {ID: "g2", SlotCost: 1, MPCost: 2},
	}, boxRepo)
	if err != nil {
		t.Fatal(err)
	}

	// Unequipping both gems (new skill has 0 gems) returns 2 gems into a box that is already 5/5.
	// Since owned gems are equipment being unslotted rather than deposited, this must succeed.
	skill, err := service.SetCustomSkill(context.Background(), "char-cap", "空スキル", "", [3]string{"", "", ""})
	if err != nil {
		t.Fatalf("expected returning gems to succeed even when capacity exceeded, got: %v", err)
	}
	if skill.CMP != 0 {
		t.Fatalf("expected CMP 0, got %d", skill.CMP)
	}
	if len(boxRepo.box.Items) != 7 {
		t.Fatalf("expected 7 items in GemBox, got %d", len(boxRepo.box.Items))
	}
}

func TestGetEquippedGems(t *testing.T) {
	newService := func(repo *synthesisRepo, gems customskill.GemProvider) *customskill.Service {
		t.Helper()
		svc, err := customskill.NewService(repo, &synthesisCharacters{}, txtest.Passthrough{}, gems, struct{ customskill.GemBoxProvider }{})
		if err != nil {
			t.Fatal(err)
		}
		return svc
	}
	catalog := synthesisGems{
		"gem-1": {ID: "gem-1", Name: "炎の宝石"},
		"gem-3": {ID: "gem-3", Name: "氷の宝石"},
	}

	got, err := newService(&synthesisRepo{}, catalog).GetEquippedGems(t.Context(), "hero")
	if err != nil || len(got) != 0 {
		t.Fatalf("nil skill: %+v, %v", got, err)
	}

	repo := &synthesisRepo{skill: &customskill.CustomSkill{Gems: [3]string{"gem-1", "", "gem-3"}}}
	want := []customskill.ResolvedGem{{ID: "gem-1", Name: "炎の宝石"}, {ID: "gem-3", Name: "氷の宝石"}}
	got, err = newService(repo, catalog).GetEquippedGems(t.Context(), "hero")
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("sparse slots: got %+v, %v; want %+v", got, err, want)
	}

	repo = &synthesisRepo{skill: &customskill.CustomSkill{Gems: [3]string{"missing"}}}
	if _, err := newService(repo, catalog).GetEquippedGems(t.Context(), "hero"); !errors.Is(err, customskill.ErrGemNotFound) {
		t.Fatalf("unresolved gem err = %v, want ErrGemNotFound", err)
	}

	storage := errors.New("storage down")
	if _, err := newService(&synthesisRepo{err: storage}, catalog).GetEquippedGems(t.Context(), "hero"); !errors.Is(err, storage) {
		t.Fatalf("repo err = %v, want %v", err, storage)
	}
}

func TestResolveChoosableGems(t *testing.T) {
	newService := func(gems customskill.GemProvider) *customskill.Service {
		t.Helper()
		svc, err := customskill.NewService(&synthesisRepo{}, &synthesisCharacters{}, txtest.Passthrough{}, gems, struct{ customskill.GemBoxProvider }{})
		if err != nil {
			t.Fatal(err)
		}
		return svc
	}
	catalog := synthesisGems{
		"gem_atk_1":     {ID: "gem_atk_1", Name: "攻撃の宝珠Ⅰ", SlotCost: 1, MPCost: 4},
		"gem_atk_2":     {ID: "gem_atk_2", Name: "攻撃の宝珠Ⅱ", SlotCost: 1, MPCost: 10},
		"gem_sky_atk_1": {ID: "gem_sky_atk_1", Name: "攻撃の天珠Ⅰ", SlotCost: 2, MPCost: 29},
	}

	got, err := newService(catalog).ResolveChoosableGems(gemstore.GemBox{}, nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("empty box and nil skill: got %+v, %v", got, err)
	}

	box := gemstore.GemBox{Items: []coreitem.Instance{
		{ID: "g1", DefinitionID: "gem_atk_1"},
		{ID: "g2", DefinitionID: "gem_atk_1"},
		{ID: "g3", DefinitionID: "gem_atk_2"},
	}}
	set := &customskill.CustomSkill{Gems: [3]string{"gem_atk_2", "", "gem_sky_atk_1"}}
	want := []customskill.ChoosableGem{
		{DefinitionID: "gem_atk_1", Name: "攻撃の宝珠Ⅰ", Quantity: 2, SlotCost: 1, MPCost: 4},
		{DefinitionID: "gem_atk_2", Name: "攻撃の宝珠Ⅱ", Quantity: 2, SlotCost: 1, MPCost: 10},
		{DefinitionID: "gem_sky_atk_1", Name: "攻撃の天珠Ⅰ", Quantity: 1, SlotCost: 2, MPCost: 29},
	}
	got, err = newService(catalog).ResolveChoosableGems(box, set)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("aggregated choosable gems: got %+v, %v; want %+v", got, err, want)
	}

	missingBox := gemstore.GemBox{Items: []coreitem.Instance{{ID: "g1", DefinitionID: "gem_atk_1"}, {ID: "g2", DefinitionID: "missing_box_gem"}}}
	if _, err := newService(catalog).ResolveChoosableGems(missingBox, nil); !errors.Is(err, customskill.ErrGemNotFound) {
		t.Fatalf("unresolved box gem: err = %v, want ErrGemNotFound", err)
	}

	missingSet := &customskill.CustomSkill{Gems: [3]string{"missing_set_gem"}}
	if _, err := newService(catalog).ResolveChoosableGems(box, missingSet); !errors.Is(err, customskill.ErrGemNotFound) {
		t.Fatalf("unresolved set gem: err = %v, want ErrGemNotFound", err)
	}
}
