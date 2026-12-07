package replay_test

import (
	"context"
	"errors"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/replay"
)

type fakeArchiveRepo struct {
	reads, publishes int
	stored           replay.StoredArchive
}

func (f *fakeArchiveRepo) AppendScene(context.Context, string, string, string, string, int64) (bool, error) {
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

func TestArchiveAuthorizationPrecedesPayloadReads(t *testing.T) {
	for _, tc := range []struct{ player, character string }{
		{"participant", "recipient"}, {"", "recipient"}, {"", "ownerless"}, {"owner", "missing"},
	} {
		repo := &fakeArchiveRepo{}
		svc, err := replay.NewArchiveService(repo, owners)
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
	svc, err := replay.NewArchiveService(repo, owners)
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
	svc, err := replay.NewArchiveService(&fakeArchiveRepo{}, owners)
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
