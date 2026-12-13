package replay_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/valkey-io/valkey-go"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/replay"
	"github.com/witchcraze/party2re/internal/runhost"
)

func TestLobbySceneStoreBehavior(t *testing.T) {
	t.Run("memory", func(t *testing.T) {
		runLobbySceneStoreContract(t, replay.NewMemoryLobbySceneStore(), "mem-lobby")
	})

	t.Run("valkey", func(t *testing.T) {
		addr := os.Getenv("PARTY2_VALKEY_ADDR")
		if addr == "" {
			t.Skip("PARTY2_VALKEY_ADDR not set")
		}
		client, err := valkey.NewClient(valkey.ClientOption{InitAddress: []string{addr}})
		if err != nil {
			t.Fatalf("valkey client: %v", err)
		}
		defer client.Close()
		store := replay.NewValkeyLobbySceneStore(client, 30*time.Second)
		partyID := "test-lobby-" + time.Now().Format("150405.000000000")
		t.Cleanup(func() { _ = store.Delete(context.Background(), partyID) })
		runLobbySceneStoreContract(t, store, partyID)
	})
}

func runLobbySceneStoreContract(t *testing.T, store replay.LobbySceneStore, partyID string) {
	t.Helper()
	ctx := t.Context()

	got, err := store.Read(ctx, partyID)
	if err != nil || len(got) != 0 {
		t.Fatalf("initial Read = (%v, %v), want empty", got, err)
	}

	s1 := replay.LobbyScene{CommandID: "c1", ActorID: "a1", SceneJSON: strings.Repeat("a", 10)}
	s2 := replay.LobbyScene{CommandID: "c2", ActorID: "a2", SceneJSON: strings.Repeat("b", 15)}
	s3 := replay.LobbyScene{CommandID: "c3", ActorID: "a3", SceneJSON: strings.Repeat("c", 5)}

	// Limit 20: s1 (total 0 <= 20 -> total 10), s2 (total 10 <= 20 -> total 25, crosses limit),
	// s3 (total 25 > 20 -> rejected, matching legacy > 2097152).
	if ok, err := store.Append(ctx, partyID, s1, 20); err != nil || !ok {
		t.Fatalf("Append s1 = (%v, %v), want (true, nil)", ok, err)
	}
	if ok, err := store.Append(ctx, partyID, s2, 20); err != nil || !ok {
		t.Fatalf("Append s2 = (%v, %v), want (true, nil)", ok, err)
	}
	if ok, err := store.Append(ctx, partyID, s3, 20); err != nil || ok {
		t.Fatalf("Append s3 = (%v, %v), want (false, nil)", ok, err)
	}

	got, err = store.Read(ctx, partyID)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(got) != 2 || got[0] != s1 || got[1] != s2 {
		t.Fatalf("Read = %+v, want [%+v, %+v]", got, s1, s2)
	}

	if err := store.Delete(ctx, partyID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	got, err = store.Read(ctx, partyID)
	if err != nil || len(got) != 0 {
		t.Fatalf("after Delete Read = (%v, %v), want empty", got, err)
	}
}

type recordingArchiveRepo struct {
	fakeArchiveRepo
	appended []string
}

func (r *recordingArchiveRepo) AppendScene(_ context.Context, runID, commandID, _, _ string, _ int64) (bool, error) {
	r.appended = append(r.appended, runID+":"+commandID)
	return true, nil
}

func TestArchiveServiceStageAndAdoptLobbyScenes(t *testing.T) {
	ctx := t.Context()
	repo := &recordingArchiveRepo{}
	svc, err := replay.NewArchiveService(repo, owners)
	if err != nil {
		t.Fatal(err)
	}
	lobby := replay.NewMemoryLobbySceneStore()
	svc.SetLobbyScenes(lobby)

	facts := runhost.SceneFacts{
		CommandID: "cmd-1",
		ActorID:   "hero",
		SceneView: runhost.SceneView{Title: "はじまりの森", Floor: 0, Background: "stage-00", Color: "#FF0000"},
		Team:      "allies",
		Actors:    []corebattle.LifetimeActor{{ID: "hero", Name: "Hero", TeamID: "allies", HP: 100, MaxHP: 100, Tension: 1}},
		Log:       []runhost.LogRow{{Entry: placelog.Entry{Name: "Hero", Text: "よろしく"}}},
	}
	ok, err := svc.StageLobbyScene(ctx, "party-1", facts)
	if err != nil || !ok {
		t.Fatalf("StageLobbyScene = (%v, %v), want (true, nil)", ok, err)
	}
	if err := svc.AdoptLobbyScenes(ctx, "party-1", "run-1"); err != nil {
		t.Fatalf("AdoptLobbyScenes: %v", err)
	}
	if len(repo.appended) != 1 || repo.appended[0] != "run-1:cmd-1" {
		t.Fatalf("adopted = %v, want [run-1:cmd-1]", repo.appended)
	}
	if err := svc.DeleteLobbyScenes(ctx, "party-1"); err != nil {
		t.Fatalf("DeleteLobbyScenes: %v", err)
	}
	left, err := lobby.Read(ctx, "party-1")
	if err != nil || len(left) != 0 {
		t.Fatalf("remaining lobby scenes = (%v, %v), want empty", left, err)
	}
}
