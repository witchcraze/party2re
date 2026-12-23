package town

import (
	"slices"
	"testing"
)

// Expected town rows come from party2/config.cgi_origin:143-146 and party2/lib/town1..4.cgi.
func TestTownsMetadata(t *testing.T) {
	want := []Town{
		{ID: "town1", Name: "メケメケ村", Price: 500, CycleDays: 5, MaxHouses: 10, HouseStyles: []string{"001", "002", "003", "004"}},
		{ID: "town2", Name: "キノコ町", Price: 1500, CycleDays: 10, MaxHouses: 10, HouseStyles: []string{"005", "006", "007", "008", "009", "010", "011", "012"}},
		{ID: "town3", Name: "スライム町", Price: 3000, CycleDays: 15, MaxHouses: 10, HouseStyles: []string{"013", "014", "015", "016", "017", "018", "019", "020"}},
		{ID: "town4", Name: "ガイア国", Price: 5000, CycleDays: 20, MaxHouses: 10, HouseStyles: []string{"021", "022", "023", "024", "025", "026", "027", "028"}},
	}
	got := AllTowns()
	if len(got) != len(want) {
		t.Fatalf("expected %d towns, got %d", len(want), len(got))
	}
	for i := range want {
		if got[i].ID != want[i].ID || got[i].Name != want[i].Name || got[i].Price != want[i].Price ||
			got[i].CycleDays != want[i].CycleDays || got[i].MaxHouses != want[i].MaxHouses ||
			!slices.Equal(got[i].HouseStyles, want[i].HouseStyles) {
			t.Errorf("town[%d] = %+v, want %+v", i, got[i], want[i])
		}
		if got[i].CycleDays <= 0 || got[i].MaxHouses <= 0 {
			t.Errorf("town %s must have positive cycle_days and max_houses: %+v", got[i].ID, got[i])
		}
	}

	// Mutating returned slices must not affect subsequent lookups.
	got[0].HouseStyles[0] = "999"
	t1, ok := GetTown(" town1 ")
	if !ok || t1.Name != "メケメケ村" || !slices.Equal(t1.HouseStyles, want[0].HouseStyles) {
		t.Errorf("unexpected town1 after clone mutation: %+v (%v)", t1, ok)
	}
	t1.HouseStyles[0] = "888"
	if !IsValidHouseStyle("town1", "001") {
		t.Errorf("GetTown mutation leaked into catalog")
	}

	if _, ok := GetTown("unknown"); ok {
		t.Errorf("expected GetTown(unknown) to return false")
	}
}

func TestIsValidHouseStyle(t *testing.T) {
	for _, tc := range []struct {
		townID, style string
		want          bool
	}{
		{"town1", "001", true},
		{"town1", "004", true},
		{"town1", "1", false},
		{"town1", "005", false},
		{"town2", "005", true},
		{"town4", "028", true},
		{"town1", " 001", false},
		{"town99", "001", false},
	} {
		if got := IsValidHouseStyle(tc.townID, tc.style); got != tc.want {
			t.Errorf("IsValidHouseStyle(%q, %q) = %v, want %v", tc.townID, tc.style, got, tc.want)
		}
	}
}

func TestLoadTownsRejectsInvalidCatalogs(t *testing.T) {
	for name, data := range map[string]string{
		"empty":               `[]`,
		"unknown field":       `[{"id": "town1", "name": "メケメケ村", "price": 500, "cycle_days": 5, "max_houses": 10, "house_styles": ["001"], "extra": 1}]`,
		"trailing content":    `[{"id": "town1", "name": "メケメケ村", "price": 500, "cycle_days": 5, "max_houses": 10, "house_styles": ["001"]}] []`,
		"missing id":          `[{"name": "メケメケ村", "price": 500, "cycle_days": 5, "max_houses": 10, "house_styles": ["001"]}]`,
		"padded id":           `[{"id": " town1 ", "name": "メケメケ村", "price": 500, "cycle_days": 5, "max_houses": 10, "house_styles": ["001"]}]`,
		"duplicate id":        `[{"id": "town1", "name": "甲", "price": 500, "cycle_days": 5, "max_houses": 10, "house_styles": ["001"]}, {"id": "town1", "name": "乙", "price": 500, "cycle_days": 5, "max_houses": 10, "house_styles": ["002"]}]`,
		"missing name":        `[{"id": "town1", "price": 500, "cycle_days": 5, "max_houses": 10, "house_styles": ["001"]}]`,
		"padded name":         `[{"id": "town1", "name": " 甲 ", "price": 500, "cycle_days": 5, "max_houses": 10, "house_styles": ["001"]}]`,
		"duplicate name":      `[{"id": "town1", "name": "甲", "price": 500, "cycle_days": 5, "max_houses": 10, "house_styles": ["001"]}, {"id": "town2", "name": "甲", "price": 500, "cycle_days": 5, "max_houses": 10, "house_styles": ["002"]}]`,
		"zero price":          `[{"id": "town1", "name": "甲", "price": 0, "cycle_days": 5, "max_houses": 10, "house_styles": ["001"]}]`,
		"negative price":      `[{"id": "town1", "name": "甲", "price": -1, "cycle_days": 5, "max_houses": 10, "house_styles": ["001"]}]`,
		"zero cycle_days":     `[{"id": "town1", "name": "甲", "price": 500, "cycle_days": 0, "max_houses": 10, "house_styles": ["001"]}]`,
		"negative cycle_days": `[{"id": "town1", "name": "甲", "price": 500, "cycle_days": -1, "max_houses": 10, "house_styles": ["001"]}]`,
		"zero max_houses":     `[{"id": "town1", "name": "甲", "price": 500, "cycle_days": 5, "max_houses": 0, "house_styles": ["001"]}]`,
		"negative max_houses": `[{"id": "town1", "name": "甲", "price": 500, "cycle_days": 5, "max_houses": -1, "house_styles": ["001"]}]`,
		"empty house_styles":  `[{"id": "town1", "name": "甲", "price": 500, "cycle_days": 5, "max_houses": 10, "house_styles": []}]`,
		"empty style entry":   `[{"id": "town1", "name": "甲", "price": 500, "cycle_days": 5, "max_houses": 10, "house_styles": [""]}]`,
		"padded style entry":  `[{"id": "town1", "name": "甲", "price": 500, "cycle_days": 5, "max_houses": 10, "house_styles": [" 001"]}]`,
		"duplicate style":     `[{"id": "town1", "name": "甲", "price": 500, "cycle_days": 5, "max_houses": 10, "house_styles": ["001", "001"]}]`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := loadTowns([]byte(data)); err == nil {
				t.Errorf("%s: invalid town catalog accepted", name)
			}
		})
	}
	valid := `[{"id": "town1", "name": "甲", "price": 1, "cycle_days": 1, "max_houses": 1, "house_styles": ["001"]}]`
	if _, _, err := loadTowns([]byte(valid)); err != nil {
		t.Errorf("valid boundary town catalog rejected: %v", err)
	}
}
