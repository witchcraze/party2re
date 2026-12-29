package replay_test

import (
	"context"
	"errors"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/replay"
	"github.com/witchcraze/party2re/internal/validation"
)

type fakeArchiveRepo struct {
	reads, publishes int
	stored           replay.StoredArchive
}

func (f *fakeArchiveRepo) AppendScene(context.Context, string, string, string, string, int) (bool, error) {
	return true, nil
}
func (f *fakeArchiveRepo) StageCopy(context.Context, string, string, string) (string, error) {
	return "copy", nil
}
func (f *fakeArchiveRepo) PublishPending(context.Context, string) error { f.publishes++; return nil }
func (f *fakeArchiveRepo) FindLatest(context.Context, string, int, int) (replay.StoredArchive, error) {
	f.reads++
	return f.stored, nil
}

type replayOwners map[string]string

func (o replayOwners) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	owner, ok := o[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return corecharacter.Character{ID: id, PlayerID: owner}, nil
}

var owners = replayOwners{"recipient": "owner", "ownerless": ""}

func TestNewArchiveServiceRejectsAMissingDependency(t *testing.T) {
	repo, lobby := &fakeArchiveRepo{}, replay.NewMemoryLobbySceneStore()
	for name, build := range map[string]func() (*replay.ArchiveService, error){
		"repository":   func() (*replay.ArchiveService, error) { return replay.NewArchiveService(nil, owners, lobby) },
		"characters":   func() (*replay.ArchiveService, error) { return replay.NewArchiveService(repo, nil, lobby) },
		"lobby scenes": func() (*replay.ArchiveService, error) { return replay.NewArchiveService(repo, owners, nil) },
	} {
		if svc, err := build(); err == nil || svc != nil {
			t.Errorf("without %s: %v, %v", name, svc, err)
		}
	}
}

func TestArchiveAuthorizationPrecedesPayloadReads(t *testing.T) {
	for _, tc := range []struct{ player, character string }{
		{"participant", "recipient"}, {"", "recipient"}, {"", "ownerless"}, {"owner", "missing"},
	} {
		repo := &fakeArchiveRepo{}
		svc, err := replay.NewArchiveService(repo, owners, replay.NewMemoryLobbySceneStore())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.GetLatest(t.Context(), tc.player, tc.character, 0, 20); !errors.Is(err, replay.ErrReplayNotFound) {
			t.Fatalf("%+v GetLatest err = %v", tc, err)
		}
		if repo.reads != 0 || repo.publishes != 0 {
			t.Fatalf("%+v reached storage: %+v", tc, repo)
		}
	}
}

func TestArchiveGetLatestDoesNotPublishAndRejectsUndecodableScenes(t *testing.T) {
	ctx := context.Background()
	repo := &fakeArchiveRepo{stored: replay.StoredArchive{CopyID: "c", Total: 7, Scenes: []string{`{"v":1,"title":"t","members":[],"comments":[]}`}, Pending: true}}
	svc, err := replay.NewArchiveService(repo, owners, replay.NewMemoryLobbySceneStore())
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.GetLatest(ctx, "owner", "recipient", 0, 20)
	if err != nil || got.CopyID != "c" || got.Total != 7 || len(got.Scenes) != 1 || got.Scenes[0].Title != "t" || !got.Pending || repo.publishes != 0 {
		t.Fatalf("got %+v, %v, publishes=%d", got, err, repo.publishes)
	}
	for _, raw := range []string{`{`, `{"v":2,"title":"t"}`} {
		repo.stored.Scenes = []string{raw}
		if _, err := svc.GetLatest(ctx, "owner", "recipient", 0, 20); !errors.Is(err, replay.ErrArchiveSourceUnavailable) {
			t.Fatalf("%s err = %v", raw, err)
		}
	}
}

func TestArchiveStagingRejectsMissingIdentities(t *testing.T) {
	svc, err := replay.NewArchiveService(&fakeArchiveRepo{}, owners, replay.NewMemoryLobbySceneStore())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	f := baseFacts()
	f.CommandID = ""
	if _, err := svc.StageScene(ctx, f); !errors.Is(err, replay.ErrInvalidScene) {
		t.Fatalf("scene err = %v", err)
	}
	if _, err := svc.StageExitCopy(ctx, "run", "cmd", " "); !errors.Is(err, replay.ErrInvalidReplay) {
		t.Fatalf("copy err = %v", err)
	}
	if err := svc.Publish(ctx, ""); !errors.Is(err, replay.ErrInvalidReplay) {
		t.Fatalf("publish err = %v", err)
	}
}

func TestBuildLobbySceneFacts(t *testing.T) {
	ctx := t.Context()
	members := []corebattle.LifetimeActor{
		{ID: "leader", Name: "Leader", HP: 100, MaxHP: 100},
		{ID: "ally", Name: "Ally", HP: 80, MaxHP: 80},
	}
	rows := []placelog.Entry{
		{SpeakerKind: placelog.SpeakerNPC, Name: validation.FullwidthAt, Text: "system"},
		{SpeakerKind: placelog.SpeakerCharacter, Name: "Leader", Text: "hello"},
	}

	// Leader uses ActorColor directly without calling LeaderColor.
	leaderLookups := 0
	leaderFacts := replay.BuildLobbySceneFacts(ctx, replay.LobbySceneInput{
		PartyID: "p1", ActorID: "leader", ActorColor: "#112233", LeaderID: "leader",
		StageID: "stage-00", StageName: "Forest", Season: "spring", Members: members, Log: rows,
		LeaderColor: func(context.Context, string) (string, error) { leaderLookups++; return "#999999", nil },
	})
	if leaderLookups != 0 || leaderFacts.Title != "Forest" || leaderFacts.Background != "stage-00-spring" ||
		leaderFacts.Color != "#112233" || leaderFacts.Team != "allies" || len(leaderFacts.Actors) != 2 ||
		leaderFacts.Actors[0].TeamID != "allies" || leaderFacts.Log[0].Name != "" || leaderFacts.Log[1].Name != "Leader" {
		t.Fatalf("leader facts = %+v (lookups=%d)", leaderFacts, leaderLookups)
	}

	// Spectator gets empty team, falls back to StageID when StageName is empty, and looks up leader color.
	specFacts := replay.BuildLobbySceneFacts(ctx, replay.LobbySceneInput{
		PartyID: "p1", ActorID: "watcher", ActorColor: "#000000", LeaderID: "leader",
		StageID: "stage-00", Members: members, Log: rows,
		LeaderColor: func(context.Context, string) (string, error) { return "#cc5500", nil },
	})
	if specFacts.Title != "stage-00" || specFacts.Background != "stage-00" || specFacts.Team != "" || specFacts.Color != "#cc5500" {
		t.Fatalf("spectator facts = %+v", specFacts)
	}

	// LeaderColor lookup failure leaves Color empty without failing.
	failFacts := replay.BuildLobbySceneFacts(ctx, replay.LobbySceneInput{
		PartyID: "p1", ActorID: "watcher", LeaderID: "leader", StageID: "stage-00", Members: members,
		LeaderColor: func(context.Context, string) (string, error) { return "", errors.New("db down") },
	})
	if failFacts.Color != "" || failFacts.Team != "" {
		t.Fatalf("leader lookup failure facts = %+v", failFacts)
	}
}
