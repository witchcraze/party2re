package dungeon

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

var (
	ErrDungeonNotFound   = errors.New("dungeon not found")
	ErrCombatActive      = errors.New("cannot advance until all enemies are defeated")
	ErrInvalidDirection  = errors.New("invalid move direction")
	ErrMovementExhausted = errors.New("movement limit reached; escape to leave the dungeon")
	ErrNoMiningSite      = errors.New("there is no mining site here")
	ErrJobLevelRequired  = errors.New("leader job level is too low for this dungeon")
	// ErrActorFallen rejects a fallen member's map command (_battle.cgi:654–663).
	ErrActorFallen = errors.New("a fallen character cannot act")
)

type Direction string

const (
	DirectionNorth Direction = "north"
	DirectionSouth Direction = "south"
	DirectionEast  Direction = "east"
	DirectionWest  Direction = "west"
)

type DungeonMonster struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	SpeciesID  string `json:"species_id,omitempty"`
	HP         int    `json:"hp"`
	Attack     int    `json:"attack"`
	Defense    int    `json:"defense"`
	Agility    int    `json:"agility"`
	ExpReward  int    `json:"exp_reward"`
	GoldReward int    `json:"gold_reward"`
	combat     *corebattle.LifetimeActor
}

type Floor struct {
	FloorNumber int `json:"-"`
	// Name overrides the dungeon's display name on this floor (legacy $d_name).
	Name   string   `json:"-"`
	Width  int      `json:"width"`
	Height int      `json:"height"`
	StartX int      `json:"start_x"`
	StartY int      `json:"start_y"`
	Grid   []string `json:"grid"`
	// Warps send a party entering the keyed cell to (x, y) without dispatching the landing cell.
	Warps map[byte][2]int `json:"-"`
	// Pools are the floor's content: each event draws one, as legacy maps load one stage file per request.
	Pools []EncounterPool `json:"-"`
	// SummonPool overrides Dungeon.SummonPool on this floor when non-empty.
	SummonPool EncounterPool `json:"-"`
	// RoundLimit overrides the dungeon's limit on this floor (legacy $max_round per map file).
	RoundLimit int `json:"-"`
	// Exits switch floors: entering the keyed cell picks a uniform candidate variant.
	Exits map[byte]FloorExit `json:"-"`
	// Bosses are map-owned once boss rosters with fixed content, keyed by cell.
	Bosses map[byte][]DungeonMonster `json:"-"`
	// Marks show a cell's symbol in the map view until its once event is consumed, unless the event keeps it.
	Marks map[byte]string `json:"-"`
	// events bind this floor's symbols; see map_events.go.
	events map[byte]mapEvent
	// mine is the floor's mining (map16 さいくつ), nil where nothing is mined.
	mine nativeEvent
	// background replaces the dungeon's picture on this floor; nil or an empty ID keeps it.
	background func(*Run) (string, error)
}

// FloorExit is a route or pitfall: the round carries over and the position is
// kept; Trap is the party damage base (_trap_d), 0 for none. say is a route's line.
type FloorExit struct {
	Variants []int
	Trap     int
	say      corebattle.NarrationKind
}

// EncounterPool is one stage's content; Appears weights monster indices (empty:
// uniform) and Bosses is the roster add_boss spawns whole.
type EncounterPool struct {
	Monsters []DungeonMonster
	Appears  []int
	Bosses   []DungeonMonster
}

type Dungeon struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	RoundLimit int    `json:"round_limit"`
	// LeaderJobLevel is the leader's minimum job level to start; joiners are not gated.
	LeaderJobLevel int `json:"-"`
	// Once consumes the leader's once quota at start and hides the map while
	// it is consumed (legacy dungeon 16); joiners are not checked.
	Once bool `json:"-"`
	// Variants stay private because their grids disclose hidden passages.
	Variants []Floor `json:"-"`
	// SummonPool is the map's default _add_enemy pool; Floor.SummonPool overrides it.
	SummonPool EncounterPool `json:"-"`
	// NoSummons blocks enemy summons on every floor of this map (stages 13 and 17).
	NoSummons bool `json:"-"`
	// Initial counts the leading variants a run may start on; 0 means all.
	Initial int `json:"-"`
	// newState draws the map's run state in the accepted start (map14 points).
	newState func(RandomSource) json.RawMessage
	// disclosure projects the map's disclosed puzzle target (map13 altar).
	disclosure func(*Run) (*ChannelTarget, error)
}

func (f Floor) floorNumber() int {
	if f.FloorNumber > 0 {
		return f.FloorNumber
	}
	return 1
}

func (d Dungeon) limitOf(f Floor) int {
	if f.RoundLimit > 0 {
		return f.RoundLimit
	}
	return d.RoundLimit
}

func (d Dungeon) floorName(f Floor) string {
	if f.Name != "" {
		return f.Name
	}
	return d.Name
}

// Background is the asset ID of the picture behind the map's floors (vs_dungeon.cgi:25).
func (d Dungeon) Background() string {
	return fmt.Sprintf("bg_map%s", strings.TrimPrefix(d.ID, "native-map-"))
}

// InitialFloorHeader returns the round-0 floor display name and turn limit
// (vs_dungeon.cgi:24–27). Every initial variant of a dungeon shares them.
func (d Dungeon) InitialFloorHeader() (floorName string, roundLimit int) {
	if len(d.Variants) > 0 {
		return d.floorName(d.Variants[0]), d.limitOf(d.Variants[0])
	}
	return d.Name, d.RoundLimit
}

// decodeMapState decodes a map-owned JSON state, returning the zero value when raw is empty.
func decodeMapState[T any](raw json.RawMessage, name string) (T, error) {
	var st T
	if len(raw) == 0 {
		return st, nil
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		var zero T
		return zero, fmt.Errorf("dungeon: %s state: %w", name, err)
	}
	return st, nil
}

// encodeMapState marshals a map-owned state struct whose fields are JSON-safe.
func encodeMapState(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err) // map state structs contain only JSON-safe fields
	}
	return raw
}

type RandomSource interface {
	Intn(n int) int
	Float64() float64
}
