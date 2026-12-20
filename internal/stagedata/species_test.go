package stagedata_test

import (
	"testing"

	"github.com/witchcraze/party2re/internal/stagedata"
)

func TestSpeciesCatalog(t *testing.T) {
	catalog, err := stagedata.LoadSpeciesCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for old, want := range map[string]string{
		"ordinary-00-monster-29":  "monster-001",
		"ordinary-09-monster-93":  "monster-001",
		"ordinary-18-monster-159": "monster-165",
		"ordinary-19-monster-39":  "ordinary-19-monster-39", // Three icons shared one encounter alias.
		"mon/002.gif":             "monster-002",
		"monster-002":             "monster-002",
		"unknown":                 "unknown",
	} {
		if got := catalog.CanonicalID(old); got != want {
			t.Errorf("species for %s = %s, want %s", old, got, want)
		}
	}
	for source, want := range map[string]string{
		"ff97fc5:stage/19.cgi:39": "monster-180",
		"ff97fc5:stage/19.cgi:54": "monster-181",
		"ff97fc5:stage/19.cgi:69": "monster-182",
	} {
		if got := catalog.SpeciesAtSource(source); got != want {
			t.Errorf("species at %s = %s, want %s", source, got, want)
		}
	}
	for id, want := range map[string]string{"monster-002": "スライム", "monster-165": "黒ドクロ"} {
		if name, ok := catalog.Name(id); !ok || name != want {
			t.Errorf("name for %s = %q, %t, want %q", id, name, ok, want)
		}
	}
	for _, id := range []string{"monster-005", "monster-579"} {
		if _, ok := catalog.Name(id); ok {
			t.Errorf("unexpected stage species for %s", id)
		}
	}

	monsters, err := stagedata.Monsters()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range monsters {
		if actor := m.NPCPayload(); m.SpeciesID == "" || actor.SpeciesID != m.SpeciesID {
			t.Errorf("missing species on %s: definition %q, actor %q", m.ID, m.SpeciesID, actor.SpeciesID)
		}
	}
}

func TestSpeciesIDFromIcon(t *testing.T) {
	for icon, want := range map[string]string{
		"mon/579.gif":            "monster-579",
		"mon/002.gif":            "monster-002",
		"mon/919_EX_Phantom.gif": "monster-919_EX_Phantom",
		"job/01.gif":             "",
		"mon/.gif":               "",
		"":                       "",
	} {
		if got := stagedata.SpeciesIDFromIcon(icon); got != want {
			t.Errorf("SpeciesIDFromIcon(%q) = %q, want %q", icon, got, want)
		}
	}
}

func TestSpeciesCatalogWith(t *testing.T) {
	base, err := stagedata.LoadSpeciesCatalog()
	if err != nil {
		t.Fatal(err)
	}
	combined := base.With(
		stagedata.SpeciesEntry{SpeciesID: "monster-579", Name: "爆弾王", Aliases: []string{"nm11-bomb-king", "king7-monster-0"}},
		stagedata.SpeciesEntry{SpeciesID: "monster-565", Name: "サイクロプスA", Aliases: []string{"nm9-cyclops-a"}},
		stagedata.SpeciesEntry{SpeciesID: "monster-002", Name: "別名スライム", Aliases: []string{"nm6-slime"}},
		stagedata.SpeciesEntry{SpeciesID: "monster-901", Name: "甲", Aliases: []string{"shared-legacy-id"}},
		stagedata.SpeciesEntry{SpeciesID: "monster-902", Name: "乙", Aliases: []string{"shared-legacy-id"}},
	)

	if _, ok := base.Name("monster-579"); ok {
		t.Fatal("With mutated cached base catalog")
	}
	if name, ok := combined.Name("monster-579"); !ok || name != "爆弾王" {
		t.Errorf("combined.Name(monster-579) = %q, %t, want 爆弾王", name, ok)
	}
	if name, ok := combined.Name("monster-565"); !ok || name != "サイクロプス" {
		t.Errorf("combined.Name(monster-565) = %q, %t, want サイクロプス", name, ok)
	}
	if name, ok := combined.Name("monster-002"); !ok || name != "スライム" {
		t.Errorf("existing stagedata name overwritten: %q, %t", name, ok)
	}
	for old, want := range map[string]string{
		"nm11-bomb-king":   "monster-579",
		"king7-monster-0":  "monster-579",
		"mon/579.gif":      "monster-579",
		"nm6-slime":        "monster-002",
		"shared-legacy-id": "shared-legacy-id",
	} {
		if got := combined.CanonicalID(old); got != want {
			t.Errorf("CanonicalID(%q) = %q, want %q", old, got, want)
		}
	}
}

func TestSpeciesCatalogWithoutAliases(t *testing.T) {
	base, err := stagedata.LoadSpeciesCatalog()
	if err != nil {
		t.Fatal(err)
	}
	excluded := base.WithoutAliases("ordinary-00-monster-38")
	if got := base.CanonicalID("ordinary-00-monster-38"); got != "monster-002" {
		t.Fatalf("WithoutAliases mutated base catalog: %q", got)
	}
	if got := excluded.CanonicalID("ordinary-00-monster-38"); got != "ordinary-00-monster-38" {
		t.Fatalf("excluded alias canonicalized to %q", got)
	}
	readded := excluded.With(stagedata.SpeciesEntry{
		SpeciesID: "monster-002",
		Name:      "スライム",
		Aliases:   []string{"ordinary-00-monster-38"},
	})
	if got := readded.CanonicalID("ordinary-00-monster-38"); got != "ordinary-00-monster-38" {
		t.Fatalf("With overrode WithoutAliases exclusion: %q", got)
	}
	if got := excluded.CanonicalID("ordinary-00-monster-29"); got != "monster-001" {
		t.Fatalf("unrelated alias affected by WithoutAliases: %q", got)
	}
}
