package playercontext

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/core/character"
)

// A confined scene (legacy ＠けんがく) is entered only through Confine from its
// parent and left only by back while its subject stays available.
func TestConfinedSceneEntryAndExit(t *testing.T) {
	r := &queryReaders{character: character.Character{ID: "hero", PlayerID: "owner"}, ctx: context.Background()}
	store := &navigationStore{}
	live := true
	s := newTestService(r, r, r, WithNavigation(store,
		SceneDefinition{ID: "town"},
		SceneDefinition{ID: "bank", Parent: "town"},
		SceneDefinition{ID: "quest", Parent: "town"},
		SceneDefinition{ID: "spectate", Parent: "quest", SubjectKind: "room", Confined: true,
			SubjectAvailable: func(ctx context.Context, _, id string) (bool, error) { return live && id == "room-1", ctx.Err() },
			AdmitSubject:     func(ctx context.Context, _, _ string) error { return ctx.Err() }},
	))
	ctx := r.ctx
	room := Subject{Kind: "room", ID: "room-1"}
	if _, err := s.Confine(ctx, "owner", "hero", "spectate", room, "pw"); !errors.Is(err, ErrSceneAccessDenied) {
		t.Fatalf("confined outside its parent: %v", err)
	}
	if _, err := s.Enter(ctx, "owner", "hero", "quest"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Enter(ctx, "owner", "hero", "spectate"); !errors.Is(err, ErrSceneAccessDenied) {
		t.Fatalf("scene_enter reached a confined scene: %v", err)
	}
	if _, err := s.Confine(ctx, "owner", "hero", "spectate", Subject{Kind: "room", ID: "room-2"}, "pw"); !errors.Is(err, ErrSelectionNotFound) {
		t.Fatalf("confined on an unavailable subject: %v", err)
	}
	if _, err := s.Confine(ctx, "owner", "hero", "spectate", room, "pw"); err != nil {
		t.Fatal(err)
	}
	if store.selection != (Selection{Destination: "spectate", Subject: room}) {
		t.Fatalf("selection %+v", store.selection)
	}
	got, err := s.Query(ctx, "hero", "owner")
	if err != nil || got.Navigation.Unavailable {
		t.Fatalf("observe confined: %+v %v", got.Navigation, err)
	}
	if actions := s.sceneActions(got.Navigation); !slices.Equal(actions, []string{"scene_back"}) {
		t.Fatalf("confined actions %v", actions)
	}
	if _, err := s.Enter(ctx, "owner", "hero", "bank"); !errors.Is(err, ErrSceneAccessDenied) {
		t.Fatalf("left a confined scene by scene_enter: %v", err)
	}
	if _, err := s.Select(ctx, "owner", "hero", room); !errors.Is(err, ErrInvalidSelection) {
		t.Fatalf("selected inside a confined scene: %v", err)
	}
	if _, err := s.Back(ctx, "owner", "hero"); err != nil || store.selection != (Selection{Destination: "quest"}) {
		t.Fatalf("back from confined: %+v %v", store.selection, err)
	}
	// A dissolved subject frees navigation, as a deleted legacy room resets $m{lib}.
	if _, err := s.Confine(ctx, "owner", "hero", "spectate", room, "pw"); err != nil {
		t.Fatal(err)
	}
	live = false
	if got, err = s.Query(ctx, "hero", "owner"); err != nil || !got.Navigation.Unavailable {
		t.Fatalf("dissolved subject: %+v %v", got.Navigation, err)
	}
	if actions := s.sceneActions(got.Navigation); !slices.Contains(actions, "scene_enter") {
		t.Fatalf("dissolved confined scene actions %v", actions)
	}
	if _, err := s.Enter(ctx, "owner", "hero", "bank"); err != nil {
		t.Fatal(err)
	}
}
