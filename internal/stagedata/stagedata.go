// Package stagedata embeds the legacy stage transcription (party2/stage/<n>.cgi)
// shared by every feature that draws stage enemies or treasure.
package stagedata

import (
	_ "embed"
	"encoding/json"
	"fmt"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// Stage is one stage file's source-position tables.
type Stage struct {
	BossRosters [][]string `json:"boss_rosters"`
	MonsterIDs  []string   `json:"monster_ids"`
	Appears     []int      `json:"appears"`
	PartyCopy   bool       `json:"party_copy,omitempty"`
	// EXRoster is the floor-12 table; summons keep using MonsterIDs/Appears.
	EXRoster []string `json:"ex_roster,omitempty"`
	// EXXRoster (@exx_bosses) is reached only by job407's roster transform.
	EXXRoster []string `json:"exx_roster,omitempty"`
	EXField   string   `json:"ex_field,omitempty"`
}

// Monster is one stage entry: base stats, rewards and the legacy battle payload.
type Monster struct {
	ID                string                    `json:"id"`
	Name              string                    `json:"name"`
	EncounterIdentity string                    `json:"encounter_identity,omitempty"`
	HP                int                       `json:"hp"`
	MP                int                       `json:"mp"`
	Attack            int                       `json:"attack"`
	Defense           int                       `json:"defense"`
	Agility           int                       `json:"agility"`
	CMP               int                       `json:"cmp,omitempty"`
	ExperienceReward  int                       `json:"exp_reward"`
	GoldReward        int                       `json:"gold_reward"`
	DropItemIDs       []string                  `json:"drop_item_ids,omitempty"`
	Combat            *corebattle.LifetimeActor `json:"combat,omitempty"`
}

// NPCPayload supplies an isolated source template for encounter rolls and summons.
func (m Monster) NPCPayload() corebattle.LifetimeActor {
	a := corebattle.LifetimeActor{Jobs: corebattle.BattleJobs{JobID: "starter", OldJobID: "starter"}}
	if m.Combat != nil {
		a = m.Combat.Clone()
	}
	if a.Jobs.JobID == "" {
		a.Jobs.JobID = "starter"
	}
	if a.Jobs.OldJobID == "" {
		a.Jobs.OldJobID = "starter"
	}
	a.ID, a.Name, a.HP, a.MP, a.CMP = m.ID, m.Name, m.HP, m.MP, m.CMP
	a.EncounterIdentity = m.EncounterIdentity
	if a.EncounterIdentity == "" {
		a.EncounterIdentity = m.ID
	}
	a.Attack, a.Defense, a.Agility = m.Attack, m.Defense, m.Agility
	a.ExperienceReward, a.GoldReward = m.ExperienceReward, m.GoldReward
	a.NPC = true
	if a.Hit == 0 {
		a.Hit = 95
	}
	if a.Tension == 0 {
		a.Tension = 1
	}
	if a.Gear == nil {
		a.Gear = &corebattle.BattleGearStats{}
	}
	if a.Icon == "" {
		a.Icon = "assets/images/placeholders/character/character-default.svg"
	}
	if a.NPCLoadout != nil {
		a.NPCLoadout.CustomCost = corebattle.CustomGemCost(a.NPCLoadout.Gems, a.NPCLoadout.GemCosts)
	}
	a.OriginalJobs = a.Jobs
	return a
}

//go:embed monsters.json
var monsterData []byte

//go:embed stages.json
var stageData []byte

//go:embed treasures.json
var treasureData []byte

// Treasure is a stage file's @treasures weapon, armor and tool tables; an
// empty entry ("") is an empty chest.
type Treasure struct {
	Weapons []string `json:"weapons,omitempty"`
	Armors  []string `json:"armors,omitempty"`
	Items   []string `json:"items,omitempty"`
}

// Treasures decodes a fresh copy of every @treasures table, keyed like Stages.
func Treasures() (map[string]Treasure, error) {
	var t map[string]Treasure
	if err := json.Unmarshal(treasureData, &t); err != nil {
		return nil, fmt.Errorf("decode stage treasures: %w", err)
	}
	return t, nil
}

// Monsters decodes a fresh copy of every stage entry.
func Monsters() ([]Monster, error) {
	var list []Monster
	if err := json.Unmarshal(monsterData, &list); err != nil {
		return nil, fmt.Errorf("decode stage monsters: %w", err)
	}
	return list, nil
}

// Stages decodes a fresh copy of every stage table, keyed like "stage-05" or
// "stage-26-summer".
func Stages() (map[string]Stage, error) {
	var stages map[string]Stage
	if err := json.Unmarshal(stageData, &stages); err != nil {
		return nil, fmt.Errorf("decode stage tables: %w", err)
	}
	return stages, nil
}
