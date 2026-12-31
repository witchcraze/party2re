package http

import (
	"context"
	"strings"

	"github.com/witchcraze/party2re/internal/adventure"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/replay"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/stagedata"
)

// ReplayArchive reads a page of the owner's latest personal Replay.
type ReplayArchive interface {
	GetLatest(ctx context.Context, playerID, characterID string, offset, limit int) (replay.LatestArchive, error)
}

// WithReplay connects the replay scene.
func WithReplay(archive ReplayArchive) Option {
	return func(h *Handler) { h.replay = archive }
}

// ReplaySceneData is a page of the actor's latest personal Replay (replay.cgi).
type ReplaySceneData struct {
	Parent string `json:"parent"`
	// CopyID changes when an exit replaces the Replay between pages; empty without one.
	CopyID  string        `json:"copy_id"`
	Pending bool          `json:"pending"`
	Total   int           `json:"total"`
	Scenes  []ReplayScene `json:"scenes"`
	Page    ScenePage     `json:"page"`
}

type ReplayScene struct {
	Title      string               `json:"title"`
	Background string               `json:"background,omitempty"` // asset ID
	Field      string               `json:"field,omitempty"`
	Color      string               `json:"color,omitempty"`
	Members    []replay.SceneMember `json:"members"`
	Comments   []PlaceLogEntry      `json:"comments"`
}

func (h *Handler) replaySceneData(ctx context.Context, r playercontext.Result) (any, error) {
	n := r.Navigation.Selection
	limit := n.Limit
	if limit == 0 {
		limit = 20
	}
	actor := r.Snapshot.Character
	archive, err := h.replay.GetLatest(ctx, actor.PlayerID, actor.ID, n.Offset, limit)
	if err != nil {
		return nil, err
	}
	data := ReplaySceneData{Parent: "quest", CopyID: archive.CopyID, Pending: archive.Pending, Total: archive.Total,
		Scenes: make([]ReplayScene, 0, len(archive.Scenes)), Page: ScenePage{Mode: "offset", Offset: n.Offset, Limit: limit}}
	for _, s := range archive.Scenes {
		for i, m := range s.Members {
			if m.Fallen {
				s.Members[i].Icon = corebattle.FallenAppearance
			}
		}
		data.Scenes = append(data.Scenes, ReplayScene{
			Title:      runTitle(adventure.StageObservation{StageName: s.Title}, s.Floor),
			Background: replayBackground(s), Field: s.Field, Color: s.Color, Members: s.Members, Comments: runLogEntries(s.Comments),
		})
	}
	if end := n.Offset + len(archive.Scenes); end < archive.Total {
		data.Page.Next = &playercontext.PageParams{Destination: n.Destination, Offset: end, Limit: limit}
	}
	return data, nil
}

// replayBackground is the asset ID of a scene's picture, stored as a stage such
// as stage-26-winter; a field in effect replaces it.
func replayBackground(s replay.Scene) string {
	if s.Field == "" && s.Background == "" {
		return ""
	}
	stage, season := s.Background, ""
	if i := strings.LastIndexByte(stage, '-'); i > len("stage") {
		stage, season = stage[:i], stage[i+1:]
	}
	return runBackground(adventure.StageObservation{Background: stagedata.Background(stage, season)}, runhost.ObservedField{ID: s.Field})
}

var replayFacility = facility{title: "リプレイ", read: (*Handler).replaySceneData,
	present: func(_ *Handler, _ context.Context, _ playercontext.Result, data any) scenePresentation {
		return scenePresentation{next: data.(ReplaySceneData).Page.Next}
	}}
