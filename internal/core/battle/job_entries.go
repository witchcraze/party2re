package battle

import (
	_ "embed"
	jsonv2 "encoding/json/v2"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

//go:embed job_entries.json
var defaultJobEntriesData []byte

var defaultJobEntries = mustLoadDefaultJobEntries()

// jobEntryDefinition is one row of an ordered job table. Name is the native
// operation name, not the display label. Variant limits a row to one of the
// job's two tables; the job's Go selector chooses between them.
type jobEntryDefinition struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	RequiredSP int    `json:"sp"`
	MPCost     int    `json:"mp"`
	Extended   bool   `json:"extended"`
	Variant    string `json:"variant"`
}

type jobEntryCatalog struct {
	tables map[int][][]CallbackEntry
	byID   map[string]CallbackEntry
}

func mustLoadDefaultJobEntries() jobEntryCatalog {
	catalog, err := loadJobEntries(defaultJobEntriesData)
	if err != nil {
		panic(fmt.Sprintf("battle: %v", err))
	}
	return catalog
}

// Callbacks bind to IDs and some owners to positions, so a numbered ID must
// name its own job and position.
var jobEntryID = regexp.MustCompile(`^(?:npc-)?job-([0-9]+)-([a-z]+)(?:-([a-z0-9]+))?(?:-[a-z0-9]+)*$`)

func loadJobEntries(data []byte) (jobEntryCatalog, error) {
	var file map[int][]jobEntryDefinition
	if err := jsonv2.Unmarshal(data, &file, jsonv2.RejectUnknownMembers(true)); err != nil {
		return jobEntryCatalog{}, fmt.Errorf("decode job entry catalog: %w", err)
	}
	catalog := jobEntryCatalog{tables: map[int][][]CallbackEntry{}, byID: map[string]CallbackEntry{}}
	for job, rows := range file {
		base, alternate, split := []CallbackEntry{}, []CallbackEntry{}, false
		for _, row := range rows {
			entry := CallbackEntry{ID: row.ID, Name: row.Name, RequiredSP: row.RequiredSP, MPCost: row.MPCost, Extended: row.Extended}
			if _, duplicate := catalog.byID[row.ID]; duplicate {
				return jobEntryCatalog{}, fmt.Errorf("job %d entry %q is duplicated", job, row.ID)
			}
			if row.Name == "" || strings.TrimSpace(row.Name) != row.Name || row.RequiredSP < 0 || row.MPCost < 0 {
				return jobEntryCatalog{}, fmt.Errorf("job %d entry %q has an invalid name or cost", job, row.ID)
			}
			position := len(base)
			switch row.Variant {
			case "":
				if len(base) != len(alternate) {
					return jobEntryCatalog{}, fmt.Errorf("job %d entry %q has different positions in its variants", job, row.ID)
				}
				base, alternate = append(base, entry), append(alternate, entry)
			case "base":
				base, split = append(base, entry), true
			case "alternate":
				position = len(alternate)
				alternate, split = append(alternate, entry), true
			default:
				return jobEntryCatalog{}, fmt.Errorf("job %d entry %q has unknown variant %q", job, row.ID, row.Variant)
			}
			id := jobEntryID.FindStringSubmatch(row.ID)
			if id == nil || id[1] != strconv.Itoa(job) || (id[2] == "entry" || id[2] == "position") && id[3] != strconv.Itoa(position) {
				return jobEntryCatalog{}, fmt.Errorf("job %d entry %q does not match its job and position %d", job, row.ID, position)
			}
			catalog.byID[row.ID] = entry
		}
		if len(base) == 0 || len(alternate) == 0 {
			return jobEntryCatalog{}, fmt.Errorf("job %d has an empty table", job)
		}
		catalog.tables[job] = [][]CallbackEntry{base}
		if split {
			catalog.tables[job] = append(catalog.tables[job], alternate)
		}
	}
	return catalog, nil
}

// JobEntries returns a job's complete ordered table, or its base table when it
// has two. Entries may share a name: the NPC selector binds a name to the last
// eligible entry, so callers must not deduplicate. A listed entry says nothing
// about whether its callback is registered.
func JobEntries(job int) []CallbackEntry {
	if variants := defaultJobEntries.tables[job]; len(variants) > 0 {
		return slices.Clone(variants[0])
	}
	return nil
}

// JobEntryVariants returns every table of a job in selector order.
func JobEntryVariants(job int) [][]CallbackEntry {
	variants := slices.Clone(defaultJobEntries.tables[job])
	for i := range variants {
		variants[i] = slices.Clone(variants[i])
	}
	return variants
}

// MustJobEntry resolves a fixed catalog reference. A missing ID is a programming error.
func MustJobEntry(id string) CallbackEntry {
	entry, ok := defaultJobEntries.byID[id]
	if !ok {
		panic("missing job entry: " + id)
	}
	return entry
}
