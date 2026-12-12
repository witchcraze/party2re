package stagedata

import (
	"strings"
	"sync"
)

const DefaultMonsterIcon = "assets/images/placeholders/character/character-default.svg"

// SpeciesCatalog indexes the legacy icon identities recorded on stage enemies.
type SpeciesCatalog struct {
	names   map[string]string
	aliases map[string]string
	sources map[string]string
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
		if _, ok := c.names[m.SpeciesID]; !ok {
			c.names[m.SpeciesID] = m.Name
			c.aliases["mon/"+strings.TrimPrefix(m.SpeciesID, "monster-")+".gif"] = m.SpeciesID
		}
		if m.Combat != nil && m.Combat.NPCLoadout != nil {
			c.sources[m.Combat.NPCLoadout.Source] = m.SpeciesID
		}
		for _, alias := range []string{m.ID, strings.TrimRight(m.EncounterIdentity, "ABCDEFGH")} {
			if alias == "" {
				continue
			}
			if other, ok := c.aliases[alias]; ok && other != m.SpeciesID {
				// Some old capture IDs combined encounters with different icons.
				c.aliases[alias] = ""
			} else {
				c.aliases[alias] = m.SpeciesID
			}
		}
	}
	return c, nil
})

func LoadSpeciesCatalog() (SpeciesCatalog, error) {
	return loadSpeciesCatalog()
}

func (c SpeciesCatalog) Name(id string) (string, bool) {
	name, ok := c.names[id]
	return name, ok
}

// SpeciesAtSource resolves the source stored with an NPC in older run snapshots.
func (c SpeciesCatalog) SpeciesAtSource(source string) string {
	return c.sources[source]
}

// CanonicalID resolves a historical capture ID when the stage data identifies one species.
func (c SpeciesCatalog) CanonicalID(id string) string {
	if species := c.aliases[id]; species != "" {
		return species
	}
	return id
}
