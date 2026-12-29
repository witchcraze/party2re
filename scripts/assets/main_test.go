package main

import (
	"bytes"
	"os"
	"testing"
)

func TestManifest(t *testing.T) {
	t.Chdir("../..")
	m, err := catalog()
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{
		"job_0_m": "person", "job_8_f": "person", "job_13_m": "person", "job_79_m_change": "person",
		"mon_190": "small", "mon_204": "medium", "mon_712": "large", "mon_919_EX_Phantom": "large",
		"chr_038": "person", "chr_098": "person", "chr_099": "person", "item_001": "item", "item_090": "item",
		"house_028": "item", "mark_000": "mark", "mark_065": "mark", "medal_gold_medal": "mark",
		"bg_farm": "background", "bg_stage26_4": "background", "bg_map17": "background", "bg_snow": "background",
		"effect_01": "aura", "effect_902": "curse", "state_waiting": "mark", "bg_black_market": "background",
	} {
		if got := m.Images[id].Display; got != want {
			t.Errorf("%s display=%q, want %q", id, got, want)
		}
	}
	if got := m.Images["mon_006"]; got.Display != "small" || got.BossDisplay != "large" {
		t.Errorf("shared boss: %+v", got)
	}
	for _, id := range []string{"chr_039", "chr_040", "mon_005", "job_13_f", "weapon_01", "item_268", "state_poison", "guild_bg_farm", "home_bg_farm"} {
		if _, found := m.Images[id]; found {
			t.Errorf("unexpected %s", id)
		}
	}
	for id, img := range m.Images {
		if img.Name == "" || img.Kind == "" || m.Displays[img.Display].Ratio == "" {
			t.Errorf("incomplete %s: %+v", id, img)
		}
	}
	data, err := m.json()
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(file, data) {
		t.Fatal("catalog drift: run go run ./scripts/assets generate")
	}
}
