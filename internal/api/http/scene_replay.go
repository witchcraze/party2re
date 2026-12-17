package http

import (
	"context"
	"errors"
	"log/slog"

	"github.com/witchcraze/party2re/internal/adventure"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/replay"
	"github.com/witchcraze/party2re/internal/runhost"
)

// ReplayArchive reads a page of the owner's latest personal Replay.
type ReplayArchive interface {
	GetLatest(ctx context.Context, playerID, characterID string, offset, limit int) (replay.LatestArchive, error)
}

// LobbySceneRecorder stages pre-run Replay scenes for waiting Adventure party lobbies.
type LobbySceneRecorder interface {
	StageLobbyScene(ctx context.Context, partyID string, f runhost.SceneFacts) (bool, error)
}

// WithReplay connects the replay scene and, when supported, waiting-lobby scene staging.
func WithReplay(archive ReplayArchive) Option {
	return func(h *Handler) {
		h.replay = archive
		if rec, ok := archive.(LobbySceneRecorder); ok {
			h.lobbyScenes = rec
		}
	}
}

// recordLobbyScene stages one Replay scene for a waiting Adventure party lobby
// (party.cgi:21–26, system.cgi:1499–1521). Non-Adventure lobbies record nothing.
func (h *Handler) recordLobbyScene(ctx context.Context, current playercontext.Result, partyID string, logPlace placelog.Place) error {
	if h.lobbyScenes == nil || h.parties == nil || h.placeLog == nil {
		return nil
	}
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
	rows, err := h.placeLog.Read(ctx, logPlace, "")
	if err != nil {
		return err
	}
	logRows := make([]runhost.LogRow, len(rows))
	for i, e := range rows {
		if e.SpeakerKind == placelog.SpeakerNPC && e.Name == "＠" {
			e.Name = ""
		}
		logRows[i] = runhost.LogRow{Entry: e}
	}
	title := detail.Party.StageID
	if h.questStages != nil {
		if st, err := h.questStages.FindByID(detail.Party.StageID); err == nil && st.Name != "" {
			title = st.Name
		}
	}
	bg := detail.Party.StageID
	if detail.Party.Season != "" {
		bg += "-" + detail.Party.Season
	}
	char := current.Snapshot.Character
	color := ""
	if char.ID == detail.Party.LeaderCharacterID {
		color = char.Color
	} else if detail.Party.LeaderCharacterID != "" && h.characters != nil {
		leader, err := h.characters.Get(ctx, detail.Party.LeaderCharacterID)
		if err != nil {
			slog.WarnContext(ctx, "lobby replay leader lookup failed", slog.String("party_id", partyID), slog.String("error", err.Error()))
		} else {
			color = leader.Color
		}
	}
	team := ""
	actors := make([]corebattle.LifetimeActor, 0, len(detail.Members))
	for _, m := range detail.Members {
		if m.CharacterID == char.ID {
			team = "allies"
		}
		var a corebattle.LifetimeActor
		if m.BattleActor != nil {
			a = m.BattleActor.Clone()
			a.TeamID = "allies"
		} else {
			a = corebattle.LifetimeActor{ID: m.CharacterID, Name: m.CharacterName, TeamID: "allies", HP: m.HP, MaxHP: m.MaxHP, Tension: 1}
		}
		actors = append(actors, a)
	}
	_, err = h.lobbyScenes.StageLobbyScene(ctx, partyID, runhost.SceneFacts{
		CommandID: id.New(),
		ActorID:   char.ID,
		SceneView: runhost.SceneView{Title: title, Floor: 0, Background: bg, Color: color},
		Team:      team,
		Actors:    actors,
		Log:       logRows,
	})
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
	if h.replay == nil {
		return nil, errSceneNotConfigured
	}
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
