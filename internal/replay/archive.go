package replay

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/validation"
)

var (
	ErrReplayNotFound = errors.New("replay not found")
	ErrInvalidReplay  = errors.New("invalid replay data")
	// ErrArchiveSourceUnavailable distinguishes missing/undecodable frozen scenes from an empty archive.
	ErrArchiveSourceUnavailable = errors.New("replay archive source unavailable")
)

// ArchiveRepository persists scene sources, frozen copy intent and per-recipient latest slots.
// Staging methods MUST join the caller's ambient transaction so rollback leaves no source or copy.
type ArchiveRepository interface {
	// AppendScene stores the encoded scene unless the run already holds commandID or its accumulated
	// encoded bytes exceed limit; it reports whether this call appended.
	AppendScene(ctx context.Context, runID, commandID, actorID, encoded string, limit int64) (bool, error)
	// StageCopy freezes the run's current scene prefix for recipientID; "" means an empty source.
	StageCopy(ctx context.Context, runID, commandID, recipientID string) (string, error)
	// PublishPending moves the slot to the newest pending copy newer than it whose frozen scenes all
	// pass DecodeStoredScene, superseding older pending copies. Newer unreadable copies stay pending
	// and are reported as ErrArchiveSourceUnavailable after the committed progress.
	PublishPending(ctx context.Context, recipientID string) error
	// FindLatest reads up to limit scenes after the first offset ones.
	FindLatest(ctx context.Context, recipientID string, offset, limit int) (StoredArchive, error)
}

type CharacterRepository interface {
	FindByID(context.Context, string) (corecharacter.Character, error)
}

// StoredArchive is the recipient's published slot; CopyID is empty when none was published.
type StoredArchive struct {
	CopyID  string
	Total   int
	Scenes  []string
	Pending bool
}

// LatestArchive is one page of the owner's personal latest replay, oldest scene first.
type LatestArchive struct {
	CopyID  string
	Total   int // scenes in the whole archive
	Scenes  []Scene
	Pending bool
}

type ArchiveService struct {
	repo       ArchiveRepository
	characters CharacterRepository
	lobby      LobbySceneStore
}

func NewArchiveService(repo ArchiveRepository, characters CharacterRepository) (*ArchiveService, error) {
	if repo == nil || characters == nil {
		return nil, errors.New("replay archive repository and characters are required")
	}
	return &ArchiveService{repo: repo, characters: characters}, nil
}

// SetLobbyScenes connects the lobby-owned store for pre-run Adventure party scenes.
func (s *ArchiveService) SetLobbyScenes(store LobbySceneStore) {
	s.lobby = store
}

// StageLobbyScene projects one waiting Adventure party lobby operation into the lobby's staging store.
func (s *ArchiveService) StageLobbyScene(ctx context.Context, partyID string, f runhost.SceneFacts) (bool, error) {
	if s.lobby == nil {
		return false, nil
	}
	if blank(partyID, f.CommandID, f.ActorID) {
		return false, ErrInvalidScene
	}
	scene, err := Project(f)
	if err != nil {
		return false, err
	}
	encoded, err := EncodeScene(scene)
	if err != nil {
		return false, err
	}
	return s.lobby.Append(ctx, partyID, LobbyScene{CommandID: f.CommandID, ActorID: f.ActorID, SceneJSON: encoded}, MaxSourceBytes)
}

// PrepareAdoptLobbyScenes reads staged pre-run scenes for partyID from the lobby store
// (Valkey I/O only, outside SQL locks) and returns a closure that copies them into the
// run's Replay source inside the caller's start transaction. Returns (nil, nil) when no
// lobby store is configured or no scenes are staged.
func (s *ArchiveService) PrepareAdoptLobbyScenes(ctx context.Context, partyID string) (func(context.Context, string) error, error) {
	if s.lobby == nil {
		return nil, nil
	}
	if blank(partyID) {
		return nil, ErrInvalidReplay
	}
	scenes, err := s.lobby.Read(ctx, partyID)
	if err != nil {
		return nil, err
	}
	if len(scenes) == 0 {
		return nil, nil
	}
	return func(txCtx context.Context, runID string) error {
		if blank(runID) {
			return ErrInvalidReplay
		}
		for _, sc := range scenes {
			if _, err := s.repo.AppendScene(txCtx, runID, sc.CommandID, sc.ActorID, sc.SceneJSON, MaxSourceBytes); err != nil {
				return err
			}
		}
		return nil
	}, nil
}

// DeleteLobbyScenes removes staged pre-run scenes on lobby disposal or post-handoff cleanup.
func (s *ArchiveService) DeleteLobbyScenes(ctx context.Context, partyID string) error {
	if s.lobby == nil || strings.TrimSpace(partyID) == "" {
		return nil
	}
	return s.lobby.Delete(ctx, partyID)
}

// PrepareLobbyExitCopy reads staged pre-run scenes for partyID from the lobby store
// (Valkey I/O only, outside SQL locks) and returns a closure that stages them into SQL
// as a pending personal Replay copy for recipientID inside the caller's ambient
// transaction. Returns (nil, nil) when no lobby store is configured or no scenes are staged.
func (s *ArchiveService) PrepareLobbyExitCopy(ctx context.Context, partyID string) (func(context.Context, string) (string, error), error) {
	if s.lobby == nil {
		return nil, nil
	}
	if blank(partyID) {
		return nil, ErrInvalidReplay
	}
	scenes, err := s.lobby.Read(ctx, partyID)
	if err != nil {
		return nil, err
	}
	if len(scenes) == 0 {
		return nil, nil
	}
	return func(txCtx context.Context, recipientID string) (string, error) {
		if blank(recipientID) {
			return "", ErrInvalidReplay
		}
		sourceID := "party-exit:" + id.New()
		for _, sc := range scenes {
			if _, err := s.repo.AppendScene(txCtx, sourceID, sc.CommandID, sc.ActorID, sc.SceneJSON, MaxSourceBytes); err != nil {
				return "", err
			}
		}
		return s.repo.StageCopy(txCtx, sourceID, id.New(), recipientID)
	}, nil
}

// StageScene projects one eligible operation inside the caller's command transaction.
func (s *ArchiveService) StageScene(ctx context.Context, f runhost.SceneFacts) (bool, error) {
	if blank(f.RunID, f.CommandID, f.ActorID) {
		return false, ErrInvalidScene
	}
	scene, err := Project(f)
	if err != nil {
		return false, err
	}
	encoded, err := EncodeScene(scene)
	if err != nil {
		return false, err
	}
	return s.repo.AppendScene(ctx, f.RunID, f.CommandID, f.ActorID, encoded, MaxSourceBytes)
}

// StageExitCopy freezes the exiting participant's prefix; call it before that exit's own scene.
func (s *ArchiveService) StageExitCopy(ctx context.Context, runID, commandID, recipientID string) (string, error) {
	if blank(runID, commandID, recipientID) {
		return "", ErrInvalidReplay
	}
	return s.repo.StageCopy(ctx, runID, commandID, recipientID)
}

// Publish materializes pending copies of an already-authorized, committed exit; it is idempotent.
func (s *ArchiveService) Publish(ctx context.Context, recipientID string) error {
	if blank(recipientID) {
		return ErrInvalidReplay
	}
	return s.repo.PublishPending(ctx, recipientID)
}

// GetLatest reads the latest slot without publishing pending work. Only the recipient
// character's owner may; anyone else gets the same result as for a missing character.
func (s *ArchiveService) GetLatest(ctx context.Context, playerID, characterID string, offset, limit int) (LatestArchive, error) {
	char, err := s.characters.FindByID(ctx, characterID)
	if errors.Is(err, corecharacter.ErrNotFound) || (err == nil && (playerID == "" || char.PlayerID != playerID)) {
		return LatestArchive{}, ErrReplayNotFound
	}
	if err != nil {
		return LatestArchive{}, err
	}
	stored, err := s.repo.FindLatest(ctx, characterID, offset, limit)
	if err != nil {
		return LatestArchive{}, err
	}
	out := LatestArchive{CopyID: stored.CopyID, Total: stored.Total, Pending: stored.Pending}
	for _, raw := range stored.Scenes {
		scene, err := DecodeStoredScene(raw)
		if err != nil {
			return LatestArchive{}, err
		}
		out.Scenes = append(out.Scenes, scene)
	}
	return out, nil
}

// LobbySceneInput carries waiting Adventure party lobby facts used to build
// one pre-run Replay scene (party.cgi:21-26, system.cgi:1499-1521).
type LobbySceneInput struct {
	PartyID     string
	ActorID     string
	ActorColor  string
	LeaderID    string
	StageID     string
	StageName   string
	Season      string
	Members     []corebattle.LifetimeActor
	Log         []placelog.Entry
	LeaderColor func(ctx context.Context, leaderID string) (string, error)
}

// BuildLobbySceneFacts projects waiting Adventure party lobby facts into a
// runhost.SceneFacts suitable for ArchiveService.StageLobbyScene.
func BuildLobbySceneFacts(ctx context.Context, in LobbySceneInput) runhost.SceneFacts {
	logRows := make([]runhost.LogRow, len(in.Log))
	for i, e := range in.Log {
		if e.SpeakerKind == placelog.SpeakerNPC && e.Name == validation.FullwidthAt {
			e.Name = ""
		}
		logRows[i] = runhost.LogRow{Entry: e}
	}
	title := in.StageID
	if in.StageName != "" {
		title = in.StageName
	}
	bg := in.StageID
	if in.Season != "" {
		bg += "-" + in.Season
	}
	color := ""
	if in.ActorID == in.LeaderID {
		color = in.ActorColor
	} else if in.LeaderID != "" && in.LeaderColor != nil {
		leaderColor, err := in.LeaderColor(ctx, in.LeaderID)
		if err != nil {
			slog.WarnContext(ctx, "lobby replay leader lookup failed", slog.String("party_id", in.PartyID), slog.String("error", err.Error()))
		} else {
			color = leaderColor
		}
	}
	team := ""
	actors := make([]corebattle.LifetimeActor, 0, len(in.Members))
	for _, a := range in.Members {
		if a.ID == in.ActorID {
			team = "allies"
		}
		a.TeamID = "allies"
		actors = append(actors, a)
	}
	return runhost.SceneFacts{
		CommandID: id.New(),
		ActorID:   in.ActorID,
		SceneView: runhost.SceneView{Title: title, Floor: 0, Background: bg, Color: color},
		Team:      team,
		Actors:    actors,
		Log:       logRows,
	}
}

func blank(values ...string) bool {
	for _, v := range values {
		if strings.TrimSpace(v) == "" {
			return true
		}
	}
	return false
}
