package skill

import (
	"slices"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// RepresentativeDefinitions binds the basic magic entries to their effects.
func RepresentativeDefinitions() []Definition {
	define := func(job string, entry corebattle.CallbackEntry, effect corebattle.Effect) Definition {
		return Definition{
			ID: entry.ID, Name: entry.Name, RequiredJobIDs: []string{job},
			RequiredSP: entry.RequiredSP, MPCost: entry.MPCost, Effect: effect,
		}
	}
	heals, attacks := corebattle.BasicMagicEntries(5), corebattle.BasicMagicEntries(6)
	return []Definition{
		define("job-05", corebattle.MustJobEntry(heals, "job-5-entry-3"), corebattle.Effect{Kind: corebattle.ActionKindHeal, Power: 30}),
		define("job-06", corebattle.MustJobEntry(attacks, "job-6-entry-1"), corebattle.Effect{Kind: corebattle.ActionKindAttack, Power: 20}),
		define("job-06", corebattle.MustJobEntry(attacks, "job-6-entry-3"), corebattle.Effect{Kind: corebattle.ActionKindAttack, Power: 25}),
	}
}

// Catalog holds registered skill definitions and provides lookup by canonical job ID.
type Catalog struct {
	definitions []Definition
}

// NewCatalog constructs a Catalog with the given definitions.
func NewCatalog(definitions []Definition) *Catalog {
	return &Catalog{
		definitions: append([]Definition(nil), definitions...),
	}
}

// InitialCatalog returns the default production skill catalog populated with representative definitions.
func InitialCatalog() *Catalog {
	return NewCatalog(RepresentativeDefinitions())
}

// SkillsForJob returns all skill definitions unlocked for the given canonical job ID.
func (c *Catalog) SkillsForJob(jobID string) []Definition {
	if c == nil {
		return nil
	}
	var res []Definition
	for _, def := range c.definitions {
		if slices.Contains(def.RequiredJobIDs, jobID) {
			res = append(res, def)
		}
	}
	return res
}

// FindByID returns the definition matching the given ID.
func (c *Catalog) FindByID(id string) (Definition, error) {
	if c == nil {
		return Definition{}, ErrDefinitionNotFound
	}
	for _, def := range c.definitions {
		if def.ID == id {
			return def, nil
		}
	}
	return Definition{}, ErrDefinitionNotFound
}

// Definitions returns a shallow copy of all registered definitions.
func (c *Catalog) Definitions() []Definition {
	if c == nil {
		return nil
	}
	return append([]Definition(nil), c.definitions...)
}
