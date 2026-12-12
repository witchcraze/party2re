package testutil

import (
	"testing"

	"github.com/witchcraze/party2re/internal/stagedata"
)

// MonsterNameLookup supplies native definitions to tests of consumers outside Adventure.
func MonsterNameLookup(t *testing.T) func(string) (string, bool) {
	t.Helper()
	catalog, err := stagedata.LoadSpeciesCatalog()
	if err != nil {
		t.Fatal(err)
	}
	return catalog.Name
}
