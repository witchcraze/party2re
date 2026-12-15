package battle

import (
	"strings"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

// NewParticipant validates and creates a new Participant.
func NewParticipant(id string, hp, attack, defense int) (Participant, error) {
	trimmedID := strings.TrimSpace(id)
	p := Participant{
		ID:      trimmedID,
		Name:    trimmedID,
		HP:      hp,
		Attack:  attack,
		Defense: defense,
	}
	if err := validateParticipant(p); err != nil {
		return Participant{}, err
	}
	return p, nil
}

// ParticipantBuilder provides a fluent builder pattern for constructing Participants.
type ParticipantBuilder struct {
	id        string
	name      string
	hp        int
	maxHP     int
	mp        int
	maxMP     int
	attack    int
	defense   int
	agility   int
	baseStats BattleBaseStats
	overLevel bool
	abilities []string
	items     []string
}

// NewParticipantBuilder initializes a new builder with an ID.
func NewParticipantBuilder(id string) *ParticipantBuilder {
	trimmedID := strings.TrimSpace(id)
	return &ParticipantBuilder{id: trimmedID, name: trimmedID}
}

// FromCharacter sets attributes based on a Character's stats.
func (b *ParticipantBuilder) FromCharacter(char corecharacter.Character) *ParticipantBuilder {
	b.id = char.ID
	b.name = char.Name
	b.hp = char.Stats.HP
	if b.hp <= 0 && char.Stats.MaxHP > 0 {
		b.hp = char.Stats.MaxHP
	}
	b.maxHP = char.Stats.MaxHP
	b.mp = char.Stats.MP
	b.maxMP = char.Stats.MaxMP
	b.attack = char.Stats.Attack
	b.defense = char.Stats.Defense
	b.agility = char.Stats.Agility
	b.baseStats = BattleBaseStats{Attack: char.Stats.Attack, Defense: char.Stats.Defense, Agility: char.Stats.Agility}
	b.overLevel = char.OverLevel
	return b
}

// WithName sets the display name.
func (b *ParticipantBuilder) WithName(name string) *ParticipantBuilder {
	b.name = strings.TrimSpace(name)
	return b
}

// WithAttack sets the Attack value.
func (b *ParticipantBuilder) WithAttack(atk int) *ParticipantBuilder {
	b.attack = atk
	return b
}

// WithDefense sets the Defense value.
func (b *ParticipantBuilder) WithDefense(def int) *ParticipantBuilder {
	b.defense = def
	return b
}

// WithAgility sets the Agility value.
func (b *ParticipantBuilder) WithAgility(ag int) *ParticipantBuilder {
	b.agility = ag
	return b
}

// WithAbilities sets passive combat abilities.
func (b *ParticipantBuilder) WithAbilities(abilities ...string) *ParticipantBuilder {
	b.abilities = append(b.abilities, abilities...)
	return b
}

// WithItems sets equipped item definition IDs used by legacy battle synergies.
func (b *ParticipantBuilder) WithItems(itemIDs ...string) *ParticipantBuilder {
	b.items = append(b.items, itemIDs...)
	return b
}

// Build validates and returns the constructed Participant.
func (b *ParticipantBuilder) Build() (Participant, error) {
	p, err := NewParticipant(b.id, b.hp, b.attack, b.defense)
	if err != nil {
		return Participant{}, err
	}
	if b.name != "" {
		p.Name = b.name
	}
	p.MaxHP = b.maxHP
	p.MP = b.mp
	p.MaxMP = b.maxMP
	p.Agility = b.agility
	p.BaseStats, p.OverLevel = b.baseStats, b.overLevel
	p.Abilities = b.abilities
	p.ItemDefinitionIDs = b.items
	return p, nil
}
