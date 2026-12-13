package battle

import "errors"

var (
	ErrInvalidRequest     = errors.New("battle request is invalid")
	ErrInvalidParticipant = errors.New("battle participant is invalid")
	ErrUnsupportedEffect  = errors.New("battle effect is unsupported")
)

type Participant struct {
	ID                string
	Name              string
	TeamID            string
	HP                int
	MaxHP             int
	MP                int
	MaxMP             int
	CMP               int
	MaxCMP            int
	Attack            int
	Defense           int
	Agility           int
	BaseStats         BattleBaseStats
	Gear              *BattleGearStats
	OverLevel         bool
	Abilities         []string
	Defending         bool
	Status            string
	ItemDefinitionIDs []string
	Icon              string
	ExperienceReward  int
	GoldReward        int
}

// BattleBaseStats are the equipment-free stat baselines, never current buffs.
type BattleBaseStats struct {
	Attack, Defense, Agility int
}

// BattleGearStats retains the already evaluated table values. Armor defense is
// a separate term from current DF; weights are used by extension201's reset.
type BattleGearStats struct {
	ArmorDefense, WeaponWeight, ArmorWeight int
	WeaponID, ArmorID, AccessoryID          string
	// WeaponAttack is the evaluated table value before any reset/revision.
	// nil with an equipped weapon is an unrepresented load context.
	WeaponAttack *int
}

type Outcome string

const (
	OutcomeWin    Outcome = "win"
	OutcomeDefeat Outcome = "defeat"
	OutcomeDraw   Outcome = "draw"
)

type Result struct {
	Outcome  Outcome
	WinnerID string
	LoserID  string
	Turns    int
	Reward   Reward
}

type Reward struct {
	Experience  int
	Currency    int
	SmallMedals int
	Crystals    int
}

type Effect struct {
	Kind  string
	Power int
}

// ConsumedItem records an item consumed during combat.
type ConsumedItem struct {
	ID         string `json:"id"`
	InstanceID string `json:"instance_id,omitempty"`
	Quantity   int    `json:"quantity"`
}

type PartyBattleResult struct {
	Outcome         Outcome                   `json:"outcome"`
	TotalReward     Reward                    `json:"total_reward"`
	RemainingHP     map[string]int            `json:"remaining_hp"`
	RemainingMP     map[string]int            `json:"remaining_mp,omitempty"`
	RemainingStatus map[string]string         `json:"remaining_status,omitempty"`
	ConsumedItems   map[string][]ConsumedItem `json:"consumed_items,omitempty"`
	BanishedIDs     map[string]bool           `json:"banished_ids,omitempty"`
}

func validateParticipant(value Participant) error {
	if value.ID == "" || value.HP <= 0 || value.Attack < 0 || value.Defense < 0 {
		return ErrInvalidParticipant
	}
	return nil
}

func hasAbility(abilities []string, wanted string) bool {
	for _, ability := range abilities {
		if ability == wanted {
			return true
		}
	}
	return false
}

func hasItem(items []string, wanted string) bool {
	for _, item := range items {
		if item == wanted {
			return true
		}
	}
	return false
}
