package adventure

import (
	"errors"
	"sort"
	"strings"

	"github.com/witchcraze/party2re/internal/stagedata"
)

var (
	ErrInvalidMonster  = errors.New("monster definition is invalid")
	ErrMonsterNotFound = errors.New("monster definition not found")
)

type Monster = stagedata.Monster

type MonsterCatalog struct {
	monsters map[string]Monster
}

func NewMonsterCatalog(monsters []Monster) (*MonsterCatalog, error) {
	catalog := &MonsterCatalog{monsters: make(map[string]Monster, len(monsters))}
	for _, m := range monsters {
		m.ID = strings.TrimSpace(m.ID)
		m.Name = strings.TrimSpace(m.Name)
		if m.EncounterIdentity == "" {
			m.EncounterIdentity = m.ID
		}
		if m.ID == "" || m.Name == "" || m.HP <= 0 || m.MP < 0 || m.Attack < 0 || m.Defense < 0 || m.Agility < 0 || m.CMP < 0 || m.ExperienceReward < 0 || m.GoldReward < 0 {
			return nil, ErrInvalidMonster
		}
		if _, exists := catalog.monsters[m.ID]; exists {
			return nil, ErrInvalidMonster
		}
		catalog.monsters[m.ID] = m
	}
	return catalog, nil
}

func (c *MonsterCatalog) FindByID(id string) (Monster, error) {
	if c == nil {
		return Monster{}, ErrMonsterNotFound
	}
	m, ok := c.monsters[id]
	if !ok {
		return Monster{}, ErrMonsterNotFound
	}
	return m, nil
}

func (c *MonsterCatalog) Monsters() []Monster {
	if c == nil {
		return nil
	}
	values := make([]Monster, 0, len(c.monsters))
	for _, m := range c.monsters {
		values = append(values, m)
	}
	sort.Slice(values, func(i, j int) bool {
		return values[i].ID < values[j].ID
	})
	return values
}

func InitialMonsterCatalog() (*MonsterCatalog, error) {
	monsters, err := stagedata.Monsters()
	if err != nil {
		return nil, err
	}
	return NewMonsterCatalog(monsters)
}
