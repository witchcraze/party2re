package http

import (
	"context"
	"errors"

	"github.com/witchcraze/party2re/internal/adventure"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/replay"
	"github.com/witchcraze/party2re/internal/runhost"
)

// ReplayArchive reads a page of the owner's latest personal Replay and stages
// pre-run scenes for waiting Adventure party lobbies.
type ReplayArchive interface {
	GetLatest(ctx context.Context, playerID, characterID string, offset, limit int) (replay.LatestArchive, error)
	StageLobbyScene(ctx context.Context, partyID string, f runhost.SceneFacts) (bool, error)
}

// WithReplay connects the replay scene and waiting-lobby scene staging.
func WithReplay(archive ReplayArchive) Option {
	return func(h *Handler) { h.replay = archive }
}

// recordLobbyScene stages one Replay scene for a waiting Adventure party lobby
// (party.cgi:21–26, system.cgi:1499–1521). Non-Adventure lobbies record nothing.
func (h *Handler) recordLobbyScene(ctx context.Context, current playercontext.Result, partyID string, logPlace placelog.Place) error {
	return h.recordLobbySceneWith(ctx, current.Snapshot.Character, partyID, func(ctx context.Context) ([]placelog.Entry, error) {
		return h.placeLog.Read(ctx, logPlace, "")
	})
}

func (h *Handler) recordLobbySceneWith(ctx context.Context, char corecharacter.Character, partyID string, readLog func(context.Context) ([]placelog.Entry, error)) error {
	detail, err := h.parties.GetParty(ctx, partyID)
	if errors.Is(err, party.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if detail.Party.Kind != "" {
		return nil
	}
	rows, err := readLog(ctx)
	if err != nil {
		return err
	}
	stageName := ""
	if st, err := h.questStages.FindByID(detail.Party.StageID); err == nil {
		stageName = st.Name
	}
	members := make([]corebattle.LifetimeActor, 0, len(detail.Members))
	for _, m := range detail.Members {
		members = append(members, m.BattleActor)
	}
	facts := replay.BuildLobbySceneFacts(ctx, replay.LobbySceneInput{
		PartyID:    partyID,
		ActorID:    char.ID,
		ActorColor: char.Color,
		LeaderID:   detail.Party.LeaderCharacterID,
		StageID:    detail.Party.StageID,
		StageName:  stageName,
		Season:     detail.Party.Season,
		Members:    members,
		Log:        rows,
		LeaderColor: func(ctx context.Context, leaderID string) (string, error) {
			leader, err := h.characters.Get(ctx, leaderID)
			return leader.Color, err
		},
	})
	_, err = h.replay.StageLobbyScene(ctx, partyID, facts)
	return err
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
	Background string               `json:"background,omitempty"`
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
		data.Scenes = append(data.Scenes, ReplayScene{
			Title:      runTitle(adventure.StageObservation{StageName: s.Title}, s.Floor),
			Background: s.Background, Field: s.Field, Color: s.Color, Members: s.Members, Comments: runLogEntries(s.Comments),
		})
	}
	if end := n.Offset + len(archive.Scenes); end < archive.Total {
		data.Page.Next = &playercontext.PageParams{Destination: n.Destination, Offset: end, Limit: limit}
	}
	return data, nil
}

var replayFacility = facility{title: "リプレイ", read: (*Handler).replaySceneData,
	present: func(_ *Handler, _ context.Context, _ playercontext.Result, data any) scenePresentation {
		return scenePresentation{next: data.(ReplaySceneData).Page.Next}
	}}
