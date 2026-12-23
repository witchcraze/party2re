package dungeon

import (
	_ "embed"
	jsonv2 "encoding/json/v2"
	"fmt"
	"slices"
	"strings"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

//go:embed native_monsters.json
var nativeMonsterData []byte

var nativeMonsters = mustLoadNativeMonsters()

// nativeAbilities are the passive abilities a map-owned monster may carry.
var nativeAbilities = []string{"pharaoh", "poison1", "paralysis1", "sleep1", "sealed1", "confusion1"}

// nativeMonsterCatalog holds the map-owned monsters and encounters.
type nativeMonsterCatalog struct {
	list       []DungeonMonster // source order
	monsters   map[string]DungeonMonster
	encounters map[string]EncounterPool
}

// nativeMapContent is one map's content; its encounters refer only to its monsters.
type nativeMapContent struct {
	Map        int                `json:"map"`
	Monsters   []nativeMonsterRow `json:"monsters"`
	Encounters []nativeEncounter  `json:"encounters"`
}

type nativeEncounter struct {
	ID       string   `json:"id"`
	Monsters []string `json:"monsters"`
	Appears  []int    `json:"appears"`
	Bosses   []string `json:"bosses"`
}

type nativeMonsterRow struct {
	ID string `json:"id"`
	// Key tells apart rows that share an ID; it defaults to the ID.
	Key               string                     `json:"key,omitempty"`
	Name              string                     `json:"name"`
	SpeciesID         string                     `json:"species_id"`
	HP                int                        `json:"hp"`
	MaxHP             int                        `json:"max_hp,omitzero"`
	MP                int                        `json:"mp,omitzero"`
	MaxMP             int                        `json:"max_mp,omitzero"`
	Attack            int                        `json:"attack"`
	Defense           int                        `json:"defense"`
	Agility           int                        `json:"agility"`
	CMP               int                        `json:"cmp,omitzero"`
	ExpReward         int                        `json:"exp_reward"`
	GoldReward        int                        `json:"gold_reward"`
	CrystalReward     int                        `json:"crystal_reward,omitzero"`
	JobID             string                     `json:"job_id,omitempty"`
	SP                int                        `json:"sp,omitzero"`
	OldJobID          string                     `json:"old_job_id,omitempty"`
	OldSP             int                        `json:"old_sp,omitzero"`
	Hit               int                        `json:"hit,omitzero"`
	Tension           float64                    `json:"tension,omitzero"`
	Status            corebattle.StatusEffect    `json:"status,omitempty"`
	Temporary         corebattle.TemporaryEffect `json:"temporary,omitempty"`
	Abilities         []string                   `json:"abilities,omitempty"`
	ItemDefinitionIDs []string                   `json:"item_definition_ids,omitempty"`
	NPCLoadout        *corebattle.NPCLoadout     `json:"npc_loadout,omitempty"`
}

func mustLoadNativeMonsters() nativeMonsterCatalog {
	catalog, err := loadNativeMonsters(nativeMonsterData)
	if err != nil {
		panic(fmt.Sprintf("dungeon: %v", err))
	}
	return catalog
}

func loadNativeMonsters(data []byte) (nativeMonsterCatalog, error) {
	var maps []nativeMapContent
	if err := jsonv2.Unmarshal(data, &maps, jsonv2.RejectUnknownMembers(true)); err != nil {
		return nativeMonsterCatalog{}, fmt.Errorf("decode native monsters: %w", err)
	}
	catalog := nativeMonsterCatalog{monsters: map[string]DungeonMonster{}, encounters: map[string]EncounterPool{}}
	for _, m := range maps {
		prefix := fmt.Sprintf("nm%d-", m.Map)
		for _, row := range m.Monsters {
			key := row.ID
			if row.Key != "" {
				key = row.Key
			}
			if _, dup := catalog.monsters[key]; dup || !strings.HasPrefix(row.ID, prefix) || (key != row.ID && !strings.HasPrefix(key, row.ID+"-")) {
				return nativeMonsterCatalog{}, fmt.Errorf("map %d monster %q key %q is duplicated or misnamed", m.Map, row.ID, key)
			}
			if err := row.validate(); err != nil {
				return nativeMonsterCatalog{}, fmt.Errorf("monster %s: %w", key, err)
			}
			monster := row.monster()
			catalog.monsters[key] = monster
			catalog.list = append(catalog.list, monster)
		}
		for _, e := range m.Encounters {
			if _, dup := catalog.encounters[e.ID]; dup || !strings.HasPrefix(e.ID, prefix) {
				return nativeMonsterCatalog{}, fmt.Errorf("map %d encounter %q is duplicated or misnamed", m.Map, e.ID)
			}
			pool, err := catalog.resolve(e, prefix)
			if err != nil {
				return nativeMonsterCatalog{}, fmt.Errorf("encounter %s: %w", e.ID, err)
			}
			catalog.encounters[e.ID] = pool
		}
	}
	return catalog, nil
}

func (c nativeMonsterCatalog) resolve(e nativeEncounter, prefix string) (EncounterPool, error) {
	if len(e.Monsters)+len(e.Bosses) == 0 {
		return EncounterPool{}, fmt.Errorf("has no members")
	}
	for _, i := range e.Appears {
		if i < 0 || i >= len(e.Monsters) {
			return EncounterPool{}, fmt.Errorf("appears index %d has no monster", i)
		}
	}
	pool := EncounterPool{Appears: e.Appears}
	for _, side := range []struct {
		keys []string
		out  *[]DungeonMonster
	}{{e.Monsters, &pool.Monsters}, {e.Bosses, &pool.Bosses}} {
		for _, key := range side.keys {
			m, ok := c.monsters[key]
			if !ok || !strings.HasPrefix(key, prefix) {
				return EncounterPool{}, fmt.Errorf("monster %q is not defined in its map", key)
			}
			*side.out = append(*side.out, m)
		}
	}
	return pool, nil
}

func (r nativeMonsterRow) validate() error {
	if r.Name == "" || strings.TrimSpace(r.Name) != r.Name {
		return fmt.Errorf("name %q is blank or padded", r.Name)
	}
	if !strings.HasPrefix(r.SpeciesID, "monster-") {
		return fmt.Errorf("species %q is not a monster", r.SpeciesID)
	}
	if r.HP < 1 || r.Tension < 0 || slices.Min([]int{r.MaxHP, r.MP, r.MaxMP, r.Attack, r.Defense, r.Agility, r.CMP,
		r.ExpReward, r.GoldReward, r.CrystalReward, r.SP, r.OldSP, r.Hit}) < 0 {
		return fmt.Errorf("has no HP or a negative value")
	}
	if (r.MaxHP != 0 && r.MaxHP < r.HP) || (r.MaxMP != 0 && r.MaxMP < r.MP) {
		return fmt.Errorf("starts above its maximum HP or MP")
	}
	for _, ability := range r.Abilities {
		if !slices.Contains(nativeAbilities, ability) {
			return fmt.Errorf("ability %q is not registered", ability)
		}
	}
	if load := r.NPCLoadout; load != nil {
		if load.Source == "" || load.CustomName == "" || load.Gems[0] == "" || load.CustomCost != 0 {
			return fmt.Errorf("custom command needs a source, a name and a gem, and no total cost")
		}
		for i, gem := range load.Gems {
			if (gem == "") != (load.GemCosts[i] == 0) || load.GemCosts[i] < 0 {
				return fmt.Errorf("custom command slot %d has gem %q at cost %d", i, gem, load.GemCosts[i])
			}
		}
	}
	return nil
}

func (r nativeMonsterRow) monster() DungeonMonster {
	return DungeonMonster{
		ID: r.ID, Name: r.Name, SpeciesID: r.SpeciesID, HP: r.HP, Attack: r.Attack, Defense: r.Defense, Agility: r.Agility,
		ExpReward: r.ExpReward, GoldReward: r.GoldReward,
		combat: enemyCombat(corebattle.LifetimeActor{
			Participant: corebattle.Participant{MaxHP: r.MaxHP, MP: r.MP, MaxMP: r.MaxMP, CMP: r.CMP,
				Status: r.Status, Abilities: r.Abilities, ItemDefinitionIDs: r.ItemDefinitionIDs},
			Jobs:          corebattle.BattleJobs{JobID: r.JobID, SP: r.SP, OldJobID: r.OldJobID, OldSP: r.OldSP},
			Hit:           r.Hit,
			Tension:       r.Tension,
			CrystalReward: r.CrystalReward,
			Temporary:     r.Temporary,
			NPCLoadout:    r.NPCLoadout,
		}),
	}
}

// nativeMonster returns the map-owned monster with the given key.
func nativeMonster(key string) DungeonMonster {
	m, ok := nativeMonsters.monsters[key]
	if !ok {
		panic("dungeon: unknown native monster " + key)
	}
	return m
}

// nativePool returns a map-owned encounter: a weighted pool, a boss roster or both.
func nativePool(id string) EncounterPool {
	pool, ok := nativeMonsters.encounters[id]
	if !ok {
		panic("dungeon: unknown native encounter " + id)
	}
	return pool
}
