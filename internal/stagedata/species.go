package stagedata

import (
	"maps"
	"strings"
	"sync"
)

const DefaultMonsterIcon = "assets/images/placeholders/character/character-default.svg"

// SpeciesEntry registers a supported encounter definition in the shared species namespace.
type SpeciesEntry struct {
	SpeciesID string
	Name      string
	Aliases   []string
}

// SpeciesIDFromIcon derives the canonical species ID from a legacy mon/<stem>.gif icon path.
func SpeciesIDFromIcon(icon string) string {
	if !strings.HasPrefix(icon, "mon/") || !strings.HasSuffix(icon, ".gif") {
		return ""
	}
	stem := strings.TrimSuffix(strings.TrimPrefix(icon, "mon/"), ".gif")
	if stem == "" {
		return ""
	}
	return "monster-" + stem
}

// SpeciesCatalog indexes the legacy icon identities recorded on supported enemies.
type SpeciesCatalog struct {
	names   map[string]string
	aliases map[string]string
	sources map[string]string
}

func (c SpeciesCatalog) clone() SpeciesCatalog {
	out := SpeciesCatalog{
		names:   maps.Clone(c.names),
		aliases: maps.Clone(c.aliases),
		sources: maps.Clone(c.sources),
	}
	if out.names == nil {
		out.names = make(map[string]string)
	}
	if out.aliases == nil {
		out.aliases = make(map[string]string)
	}
	if out.sources == nil {
		out.sources = make(map[string]string)
	}
	return out
}

func (c *SpeciesCatalog) addAliases(speciesID string, aliases []string) {
	for _, raw := range aliases {
		trimmed := strings.TrimRight(raw, "ABCDEFGH")
		for _, alias := range []string{raw, trimmed} {
			if alias == "" {
				continue
			}
			if other, ok := c.aliases[alias]; ok && other != speciesID {
				// Some old capture IDs combined encounters with different icons.
				c.aliases[alias] = ""
			} else {
				c.aliases[alias] = speciesID
			}
		}
	}
}

func (c *SpeciesCatalog) add(entry SpeciesEntry) {
	if entry.SpeciesID == "" {
		return
	}
	if _, ok := c.names[entry.SpeciesID]; !ok {
		if name := strings.TrimRight(entry.Name, "ABCDEFGH"); name != "" {
			c.names[entry.SpeciesID] = name
		}
		c.aliases["mon/"+strings.TrimPrefix(entry.SpeciesID, "monster-")+".gif"] = entry.SpeciesID
	}
	c.addAliases(entry.SpeciesID, entry.Aliases)
}

var loadSpeciesCatalog = sync.OnceValues(func() (SpeciesCatalog, error) {
	monsters, err := Monsters()
	if err != nil {
		return SpeciesCatalog{}, err
	}
	c := SpeciesCatalog{
		names: make(map[string]string), aliases: make(map[string]string), sources: make(map[string]string),
	}
	for _, m := range monsters {
		if m.SpeciesID == "" {
			continue
		}
		if m.Combat != nil && m.Combat.NPCLoadout != nil {
			c.sources[m.Combat.NPCLoadout.Source] = m.SpeciesID
		}
		c.add(SpeciesEntry{
			SpeciesID: m.SpeciesID,
			Name:      m.Name,
			Aliases:   []string{m.ID, m.EncounterIdentity},
		})
	}
	return c, nil
})

func LoadSpeciesCatalog() (SpeciesCatalog, error) {
	return loadSpeciesCatalog()
}

// With returns a copy of the catalog extended with additional supported species entries.
func (c SpeciesCatalog) With(entries ...SpeciesEntry) SpeciesCatalog {
	out := c.clone()
	for _, entry := range entries {
		out.add(entry)
	}
	return out
}

// WithAliases returns a copy of the catalog extended with historical aliases for
// species already supported by the catalog, without adding new supported species.
func (c SpeciesCatalog) WithAliases(entries ...SpeciesEntry) SpeciesCatalog {
	out := c.clone()
	for _, entry := range entries {
		if entry.SpeciesID == "" {
			continue
		}
		if _, ok := out.names[entry.SpeciesID]; !ok {
			continue
		}
		out.addAliases(entry.SpeciesID, entry.Aliases)
	}
	return out
}

func (c SpeciesCatalog) Name(id string) (string, bool) {
	name, ok := c.names[id]
	return name, ok
}

// SpeciesAtSource resolves the source stored with an NPC in older run snapshots.
func (c SpeciesCatalog) SpeciesAtSource(source string) string {
	return c.sources[source]
}

// CanonicalID resolves a historical capture ID when the catalog identifies one species.
func (c SpeciesCatalog) CanonicalID(id string) string {
	if species := c.aliases[id]; species != "" {
		return species
	}
	return id
}
