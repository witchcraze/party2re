package dungeon

import (
	"errors"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// ActiveEncounter is a map event's spawned group or chests as the exploration
// view reports them; Run.applyStep moves them into the room.
type ActiveEncounter struct {
	Monsters  []DungeonMonster         `json:"monsters"`
	Enemies   []corebattle.Participant `json:"enemies"`
	EventType TileEventType            `json:"event_type"`
	X         int                      `json:"x"`
	Y         int                      `json:"y"`
	Chests    []TreasureChest          `json:"chests,omitempty"`
}

// TreasureChest is one chest of a treasure event.
type TreasureChest struct {
	Opened bool `json:"opened,omitempty"`
}

// ExpeditionMember is one party row of the exploration view (@partys).
type ExpeditionMember struct {
	CharacterID string   `json:"character_id"`
	Name        string   `json:"name"`
	JobID       string   `json:"job_id"`
	CurrentHP   int      `json:"current_hp"`
	MaxHP       int      `json:"max_hp"`
	CurrentMP   int      `json:"current_mp"`
	MaxMP       int      `json:"max_mp"`
	ItemIDs     []string `json:"item_ids,omitempty"`
	mpKnown     bool
	itemsKnown  bool
}

// ChannelTarget is the channel combination the altar last disclosed (map13).
type ChannelTarget struct {
	Channels      []string `json:"channels"`
	RerolledSince bool     `json:"rerolled_since"`
}

// ErrActorFallen rejects a fallen member's map command (_battle.cgi:654–663).
var ErrActorFallen = errors.New("a fallen character cannot act")

var errOnceQuotaUnavailable = errors.New("once quota is not configured")

// randomSourceAdapter lends a map event's draws to the shared battle effects.
type randomSourceAdapter struct{ src RandomSource }

func (a randomSourceAdapter) Intn(n int) int   { return a.src.Intn(n) }
func (a randomSourceAdapter) IntN(n int) int   { return a.src.Intn(n) }
func (a randomSourceAdapter) Float64() float64 { return a.src.Float64() }
