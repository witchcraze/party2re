package battle

import (
	"strings"
	"testing"
)

func TestLoadJobEntriesSplitsVariants(t *testing.T) {
	catalog, err := loadJobEntries([]byte(`{
		"1": [{ "id": "job-1-entry-0", "name": "strike", "sp": 5, "mp": 3, "extended": true }],
		"2": [
			{ "id": "npc-job-2-position-0", "name": "calm", "variant": "base" },
			{ "id": "npc-job-2-position-0-wounded", "name": "fury", "variant": "alternate" },
			{ "id": "npc-job-2-position-1", "name": "guard", "mp": 2 }
		]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := catalog.tables[1]; len(got) != 1 || got[0][0] != (CallbackEntry{ID: "job-1-entry-0", Name: "strike", RequiredSP: 5, MPCost: 3, Extended: true}) {
		t.Fatal(got)
	}
	got := catalog.tables[2]
	if len(got) != 2 || len(got[0]) != 2 || len(got[1]) != 2 || got[0][0].Name != "calm" || got[1][0].Name != "fury" || got[0][1] != got[1][1] {
		t.Fatal(got)
	}
}

func TestLoadJobEntriesRejectsInvalidRows(t *testing.T) {
	const valid = `{ "id": "job-1-entry-0", "name": "strike" }`
	for name, tc := range map[string]struct{ data, want string }{
		"unknown field":       {`{"1": [{ "id": "job-1-entry-0", "name": "strike", "power": 3 }]}`, "power"},
		"repeated job":        {`{"1": [` + valid + `], "1": [` + valid + `]}`, "duplicate"},
		"duplicate ID":        {`{"1": [` + valid + `, ` + valid + `]}`, "duplicated"},
		"blank name":          {`{"1": [{ "id": "job-1-entry-0" }]}`, "invalid name or cost"},
		"padded name":         {`{"1": [{ "id": "job-1-entry-0", "name": "strike " }]}`, "invalid name or cost"},
		"negative SP":         {`{"1": [{ "id": "job-1-entry-0", "name": "strike", "sp": -1 }]}`, "invalid name or cost"},
		"negative MP":         {`{"1": [{ "id": "job-1-entry-0", "name": "strike", "mp": -1 }]}`, "invalid name or cost"},
		"missing ID":          {`{"1": [{ "name": "strike" }]}`, "does not match"},
		"another job's ID":    {`{"2": [` + valid + `]}`, "does not match"},
		"moved position":      {`{"1": [{ "id": "job-1-entry-1", "name": "strike" }]}`, "does not match"},
		"moved with suffix":   {`{"1": [{ "id": "job-1-entry-99-foo-bar", "name": "strike" }]}`, "does not match"},
		"malformed position":  {`{"1": [{ "id": "job-1-entry-0x", "name": "strike" }]}`, "does not match"},
		"missing position":    {`{"1": [{ "id": "npc-job-1-position", "name": "strike" }]}`, "does not match"},
		"unknown variant":     {`{"1": [{ "id": "job-1-entry-0", "name": "strike", "variant": "third" }]}`, "unknown variant"},
		"one-sided variant":   {`{"1": [{ "id": "job-1-entry-0", "name": "strike", "variant": "base" }]}`, "empty table"},
		"unaligned variants":  {`{"1": [{ "id": "job-1-entry-0", "name": "strike", "variant": "base" }, { "id": "job-1-entry-1", "name": "guard" }]}`, "different positions"},
		"empty table":         {`{"1": []}`, "empty table"},
		"non-numeric job key": {`{"one": [` + valid + `]}`, "decode"},
	} {
		if _, err := loadJobEntries([]byte(tc.data)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error %v, want %q", name, err, tc.want)
		}
	}
}

func TestJobEntriesReturnsOwnedTables(t *testing.T) {
	JobEntries(77)[0].MPCost = 999
	JobEntryVariants(77)[1][0].MPCost = 999
	if got := MustJobEntry("job-77-entry-0"); JobEntries(77)[0] != got || JobEntryVariants(77)[1][0] != got {
		t.Fatal("a caller changed the catalog")
	}
}
