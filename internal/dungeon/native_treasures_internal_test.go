package dungeon

import (
	"strings"
	"testing"

	coreitem "github.com/witchcraze/party2re/internal/core/item"
)

func TestLoadNativeTreasuresRejectsInvalidCatalogs(t *testing.T) {
	items, err := coreitem.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	const valid = `{"nm1-a": {"weapons": ["weapon-01"], "armors": ["armor-01"], "items": ["item-001", "item-001"]}, "nm1-b": {"items": ["item-002"]}}`
	if _, err := loadNativeTreasures([]byte(valid), items); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, old, new string }{
		{"unknown field", `"weapons"`, `"weapon"`},
		{"repeated table", `"nm1-b"`, `"nm1-a"`},
		{"empty table", `{"items": ["item-002"]}`, `{}`},
		{"unknown weapon", `"weapon-01"`, `"weapon-00"`},
		{"unknown armor", `"armor-01"`, `"armor-00"`},
		{"unknown item", `"item-002"`, `"item-000"`},
		{"empty entry", `"item-002"`, `""`},
		{"armor among weapons", `"weapon-01"`, `"armor-02"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if strings.Count(valid, tc.old) != 1 {
				t.Fatalf("%q must occur once in the fixture", tc.old)
			}
			if _, err := loadNativeTreasures([]byte(strings.Replace(valid, tc.old, tc.new, 1)), items); err == nil {
				t.Fatal("invalid catalog accepted")
			}
		})
	}
}
