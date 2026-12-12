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
