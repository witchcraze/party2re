package replay

import (
	"bytes"
	"encoding/json"
	"errors"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/runhost"
)

// SceneVersion identifies the persisted scene encoding; old scenes are never re-encoded.
const SceneVersion = 1

// MaxSourceBytes is the accumulated encoded size above which capture stops (docs/design/replay.md).
const MaxSourceBytes int64 = 2097152

const (
	hiddenNumberAbove = 999
	sceneComments     = 3
)

var ErrInvalidScene = errors.New("invalid replay scene")

// Scene is the versioned display projection persisted and returned to the archive owner. Like the
// room log, it holds facts that HTTP renders.
type Scene struct {
	Version    int           `json:"v"`
	Title      string        `json:"title"`
	Floor      int           `json:"floor,omitempty"`
	Background string        `json:"background,omitempty"`
	Field      string        `json:"field,omitempty"`
	Color      string        `json:"color,omitempty"` // the party's; NPCs have $npc_color
	Members    []SceneMember `json:"members"`
	// Comments are the newest public room-log rows, newest first, without character IDs.
	Comments []runhost.LogRow `json:"comments"`
}

type SceneMember struct {
	Name          string                     `json:"name"`
	NPC           bool                       `json:"npc,omitempty"`
	Team          string                     `json:"team"`
	Icon          string                     `json:"icon,omitempty"` // absent when fallen
	Fallen        bool                       `json:"fallen,omitempty"`
	HP            *int                       `json:"hp,omitempty"`     // absent when displayed as hidden
	MaxHP         *int                       `json:"max_hp,omitempty"` // absent when displayed as hidden
	HPPercent     int                        `json:"hp_percent"`
	Status        string                     `json:"status,omitempty"`
	Temporary     corebattle.TemporaryEffect `json:"temporary,omitempty"`
	Extended      corebattle.ExtendedEffect  `json:"extended,omitempty"`
	ExtendedTurns int                        `json:"extended_turns,omitempty"`
	Tension       float64                    `json:"tension,omitempty"` // absent at rest or behind a state
}

// Project keeps what member_html and _sukusho_mes show the acting character (_battle.cgi:409–445,
// system.cgi:194–208); everything else in the facts is dropped.
func Project(f runhost.SceneFacts) (Scene, error) {
	s := Scene{Version: SceneVersion, Title: f.Title, Floor: f.Floor, Background: f.Background, Field: f.Field, Color: f.Color,
		Members: []SceneMember{}, Comments: []runhost.LogRow{}}
	for _, a := range f.Actors {
		if a.MaxHP <= 0 || a.Name == "" {
			return Scene{}, ErrInvalidScene
		}
		fallen := a.HP <= 0
		if fallen && (a.TeamID != f.Team || a.NPC) {
			continue // defeated opponents and substitutes leave the actor's view
		}
		m := SceneMember{Name: a.Name, NPC: a.NPC, Team: a.TeamID, Fallen: fallen, HP: shown(a.HP), MaxHP: shown(a.MaxHP), HPPercent: a.HP * 100 / a.MaxHP}
		if !fallen {
			m.Icon = a.Icon
		}
		if a.Status != "" || a.Temporary != "" || a.Extended != "" {
			m.Status, m.Temporary, m.Extended, m.ExtendedTurns = a.Status, a.Temporary, a.Extended, a.ExtendedTurns
		} else if a.Tension != 1 {
			m.Tension = a.Tension
		}
		s.Members = append(s.Members, m)
	}
	for _, row := range f.Log {
		if len(s.Comments) == sceneComments {
			break
		}
		if row.RecipientCharacterID != "" {
			continue
		}
		row.SpeakerCharacterID = ""
		s.Comments = append(s.Comments, row)
	}
	return s, nil
}

// EncodeScene returns the stable persisted UTF-8 encoding whose length counts toward MaxSourceBytes.
func EncodeScene(s Scene) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		return "", err
	}
	return string(bytes.TrimSuffix(buf.Bytes(), []byte("\n"))), nil
}

// DecodeStoredScene is the single read/publish check for a persisted scene: corrupt or
// unsupported encodings are source failures, never an empty or partial archive.
func DecodeStoredScene(raw string) (Scene, error) {
	var s Scene
	if err := json.Unmarshal([]byte(raw), &s); err != nil || s.Version != SceneVersion {
		return Scene{}, ErrArchiveSourceUnavailable
	}
	return s, nil
}

func shown(n int) *int {
	if n > hiddenNumberAbove {
		return nil
	}
	return &n
}
