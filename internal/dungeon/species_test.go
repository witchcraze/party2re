package dungeon

import (
	"testing"

	"github.com/witchcraze/party2re/internal/stagedata"
)

func TestDungeonSpeciesEntries(t *testing.T) {
	base, err := stagedata.LoadSpeciesCatalog()
	if err != nil {
		t.Fatal(err)
	}
	catalog := base.With(SpeciesEntries()...)
	for id, want := range map[string]string{
		"monster-002": "スライム",
		"monster-208": "チビボム",
		"monster-238": "流銀スライムキング",
		"monster-501": "白騎士",
		"monster-565": "サイクロプス",
		"monster-579": "爆弾王",
	} {
		if name, ok := catalog.Name(id); !ok || name != want {
			t.Errorf("catalog.Name(%q) = %q, %t, want %q", id, name, ok, want)
		}
	}
	for alias, want := range map[string]string{
		"nm6-slime":             "monster-002",
		"nm9-white-knight":      "monster-501",
		"nm9-cyclops-a":         "monster-565",
		"nm10-quicksilver-king": "monster-238",
		"nm11-bomb-king":        "monster-579",
		"nm16-white-knight-A":   "monster-501",
		"nm17-pharaoh":          "monster-1811",
		"nm17-blood-hand":       "monster-064",
		"nm17-mummy":            "monster-041",
		"nm17-wraith":           "monster-072",
		"nm17-mimic":            "monster-091",
		"nm17-ooze-pharaoh":     "monster-234",
		"nm17-calamity-box":     "monster-092",
	} {
		if got := catalog.CanonicalID(alias); got != want {
			t.Errorf("catalog.CanonicalID(%q) = %q, want %q", alias, got, want)
		}
	}
	for _, id := range []string{"monster-1801", "monster-1802", "monster-1806", "monster-1807", "monster-1808", "monster-1809", "monster-1810", "monster-1811", "monster-1812", "monster-1821"} {
		if _, ok := catalog.Name(id); !ok {
			t.Errorf("missing Map 17 species %s", id)
		}
	}
}
