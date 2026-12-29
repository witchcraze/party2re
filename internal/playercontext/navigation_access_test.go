package playercontext

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/core/character"
)

func TestNavigationQualificationAndSafeBack(t *testing.T) {
	r := &queryReaders{character: character.Character{ID: "hero", PlayerID: "owner", JobLevel: 6}, ctx: context.Background()}
	store := &navigationStore{}
	reads := 0
	s := newTestService(r, r, r, WithNavigation(store,
		SceneDefinition{ID: "town"},
		SceneDefinition{ID: "qualified", Parent: "town", Pageable: true, SubjectKind: "item",
			CanEnter:         ByCharacter(func(c character.Character) bool { return c.JobLevel >= 7 }),
			SubjectAvailable: func(context.Context, string, string) (bool, error) { reads++; return true, nil }},
	))
	if _, err := s.Enter(r.ctx, "owner", "hero", "qualified"); !errors.Is(err, ErrSceneAccessDenied) || store.writes != 0 {
		t.Fatalf("unqualified entry: %v writes=%d", err, store.writes)
	}
	r.character.JobLevel = 7
	if _, err := s.Enter(r.ctx, "owner", "hero", "qualified"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Select(r.ctx, "owner", "hero", Subject{Kind: "item", ID: "product"}); err != nil {
		t.Fatal(err)
	}
	r.character.JobLevel = 6
	before, beforeReads := store.selection, reads
	got, err := s.Query(r.ctx, "hero", "owner")
	if err != nil || !got.Navigation.Unavailable || store.selection != before || reads != beforeReads {
		t.Fatalf("qualification loss: %+v %v", got, err)
	}
	for _, transition := range []func() (Selection, error){
		func() (Selection, error) {
			return s.Select(r.ctx, "owner", "hero", Subject{Kind: "item", ID: "product"})
		},
		func() (Selection, error) {
			return s.Page(r.ctx, "owner", "hero", PageParams{Destination: "qualified", Limit: 1})
		},
	} {
		if _, err := transition(); !errors.Is(err, ErrSceneAccessDenied) || store.selection != before || reads != beforeReads {
			t.Fatalf("qualification bypass: %v", err)
		}
	}
	for range 2 {
		if _, err := s.Back(r.ctx, "owner", "hero"); err != nil {
			t.Fatal(err)
		}
	}
	if store.selection.Destination != "town" || store.writes != 4 {
		t.Fatalf("safe back: %+v writes=%d", store.selection, store.writes)
	}
}

func TestParentOnlySceneIsEnteredOnlyFromItsParent(t *testing.T) {
	r := &queryReaders{character: character.Character{ID: "hero", PlayerID: "owner", JobLevel: 15}, ctx: context.Background()}
	store := &navigationStore{}
	s := newTestService(r, r, r, WithNavigation(store, SceneDefinition{ID: "town"}, SceneDefinition{ID: "oracle", Parent: "town"},
		SceneDefinition{ID: "hidden", Parent: "oracle", ParentOnly: true, CanEnter: ByCharacter(func(c character.Character) bool { return c.JobLevel >= 15 })}))
	if _, err := s.Enter(r.ctx, "owner", "hero", "hidden"); !errors.Is(err, ErrSceneAccessDenied) || store.writes != 0 {
		t.Fatalf("entry from town: %v writes=%d", err, store.writes)
	}
	if _, err := s.Enter(r.ctx, "owner", "hero", "oracle"); err != nil {
		t.Fatal(err)
	}
	r.character.JobLevel = 14
	if _, err := s.Enter(r.ctx, "owner", "hero", "hidden"); !errors.Is(err, ErrSceneAccessDenied) || store.selection.Destination != "oracle" {
		t.Fatalf("unqualified entry from the parent: %v %+v", err, store.selection)
	}
	r.character.JobLevel = 15
	if _, err := s.Enter(r.ctx, "owner", "hero", "hidden"); err != nil || store.selection.Destination != "hidden" {
		t.Fatalf("entry from the parent: %v %+v", err, store.selection)
	}
	if _, err := s.Back(r.ctx, "owner", "hero"); err != nil || store.selection.Destination != "oracle" {
		t.Fatalf("back: %v %+v", err, store.selection)
	}
}

func TestOwnedParentOnlySceneIsEnteredOnlyFromTheActorsOwnParent(t *testing.T) {
	r := &queryReaders{character: character.Character{ID: "hero", PlayerID: "owner"}, ctx: context.Background()}
	store := &navigationStore{}
	s := newTestService(r, r, r, WithNavigation(store, SceneDefinition{ID: "town"},
		SceneDefinition{ID: "home", Parent: "town", SubjectKind: "home",
			SubjectAvailable: func(context.Context, string, string) (bool, error) { return true, nil },
			SubjectOwned:     func(_ context.Context, actor, target string) (bool, error) { return actor == target, nil }},
		SceneDefinition{ID: "mine", Parent: "home", OwnedParentOnly: true}))
	for _, tc := range []struct {
		name string
		from Selection
		ok   bool
	}{
		{"town", Selection{Destination: "town"}, false},
		{"visited home", Selection{Destination: "home", Subject: Subject{Kind: "home", ID: "other"}}, false},
		{"own home", Selection{Destination: "home"}, true},
		{"selected own home", Selection{Destination: "home", Subject: Subject{Kind: "home", ID: "hero"}}, true},
	} {
		store.selection = tc.from
		_, err := s.Enter(r.ctx, "owner", "hero", "mine")
		if (err == nil) != tc.ok || (!tc.ok && (!errors.Is(err, ErrSceneAccessDenied) || store.selection != tc.from)) {
			t.Fatalf("%s: %v %+v", tc.name, err, store.selection)
		}
	}
	if _, err := s.Back(r.ctx, "owner", "hero"); err != nil || store.selection.Destination != "home" {
		t.Fatalf("back: %v %+v", err, store.selection)
	}
}

func TestParentAndOwnedBoundaryCheckedBeforeQualificationRead(t *testing.T) {
	r := &queryReaders{character: character.Character{ID: "hero", PlayerID: "owner"}, ctx: context.Background()}
	store := &navigationStore{}
	var reads int
	var qualErr error
	s := newTestService(r, r, r, WithNavigation(store, SceneDefinition{ID: "town"},
		SceneDefinition{ID: "home", Parent: "town", SubjectKind: "home",
			SubjectAvailable: func(context.Context, string, string) (bool, error) { return true, nil },
			SubjectOwned:     func(_ context.Context, actor, target string) (bool, error) { return actor == target, nil }},
		SceneDefinition{ID: "mine", Parent: "home", OwnedParentOnly: true, CanEnter: func(context.Context, character.Character) (bool, error) {
			reads++
			return true, qualErr
		}}))
	qualErr = errors.New("unlock read failed")
	for _, from := range []Selection{
		{Destination: "town"},
		{Destination: "home", Subject: Subject{Kind: "home", ID: "other"}},
		{Destination: "unknown"},
	} {
		store.selection = from
		res, err := s.Query(r.ctx, "hero", "owner")
		if err != nil {
			t.Fatalf("%+v query: %v", from, err)
		}
		if err := s.Enterable(r.ctx, res, "mine"); !errors.Is(err, ErrSceneAccessDenied) || reads != 0 {
			t.Fatalf("%+v enterable: err=%v reads=%d", from, err, reads)
		}
		if _, err := s.Enter(r.ctx, "owner", "hero", "mine"); !errors.Is(err, ErrSceneAccessDenied) || reads != 0 {
			t.Fatalf("%+v enter: err=%v reads=%d", from, err, reads)
		}
	}
	for _, from := range []Selection{
		{Destination: "home"},
		{Destination: "home", Subject: Subject{Kind: "home", ID: "hero"}},
	} {
		store.selection = from
		before := reads
		if _, err := s.Enter(r.ctx, "owner", "hero", "mine"); !errors.Is(err, qualErr) || reads != before+1 {
			t.Fatalf("%+v own-home enter: err=%v reads=%d->%d", from, err, before, reads)
		}
	}
}

func TestOwnedSubjectAdmitsOwnerActionsAndPropagatesReadFailure(t *testing.T) {
	r := &queryReaders{character: character.Character{ID: "hero", PlayerID: "owner", Money: 1}, ctx: context.Background()}
	store := &navigationStore{selection: Selection{Destination: "district", Subject: Subject{Kind: "store", ID: "mine"}}}
	var ownerErr error
	s := newTestService(r, r, r, WithNavigation(store, SceneDefinition{ID: "town"},
		SceneDefinition{ID: "district", Parent: "town", SubjectKind: "store",
			SubjectAvailable:    func(context.Context, string, string) (bool, error) { return true, nil },
			SubjectOwned:        func(_ context.Context, _, target string) (bool, error) { return target == "mine", ownerErr },
			SubjectActions:      []string{"store_buy"},
			OwnedSubjectActions: []string{"store_rename"}}))
	for subject, want := range map[string]string{"mine": "store_rename", "peer": "store_buy"} {
		store.selection.Subject.ID = subject
		got, err := s.Query(r.ctx, "hero", "owner")
		if err != nil || !slices.Contains(got.AvailableActions, want) || slices.Contains(got.AvailableActions, map[string]string{"store_rename": "store_buy", "store_buy": "store_rename"}[want]) {
			t.Fatalf("%s: %v %v", subject, got.AvailableActions, err)
		}
	}
	ownerErr = errors.New("store read failed")
	if _, err := s.Query(r.ctx, "hero", "owner"); !errors.Is(err, ownerErr) {
		t.Fatalf("owner read failure was hidden: %v", err)
	}
}

func TestInheritedSubjectSceneViewsTheParentSubject(t *testing.T) {
	r := &queryReaders{character: character.Character{ID: "hero", PlayerID: "owner"}, ctx: context.Background()}
	store := &navigationStore{}
	available := func(_ context.Context, _, target string) (bool, error) {
		return target == "other" || target == "hero", nil
	}
	owned := func(_ context.Context, actor, target string) (bool, error) { return actor == target, nil }
	s := newTestService(r, r, r, WithNavigation(store, SceneDefinition{ID: "town"},
		SceneDefinition{ID: "home", Parent: "town", SubjectKind: "home", SubjectAvailable: available, SubjectOwned: owned},
		SceneDefinition{ID: "record", Parent: "home", InheritsSubject: true}), WithCharacterNames(ownerNames{"other": "other"}))
	visited := Subject{Kind: "home", ID: "other"}
	for _, step := range []func() (Selection, error){
		func() (Selection, error) { return s.EnterHome(r.ctx, "owner", "hero", "other") },
		func() (Selection, error) { return s.Enter(r.ctx, "owner", "hero", "record") },
	} {
		if _, err := step(); err != nil {
			t.Fatal(err)
		}
	}
	if store.selection != (Selection{Destination: "record", Subject: visited}) {
		t.Fatalf("entry lost the visited subject: %+v", store.selection)
	}
	got, err := s.Query(r.ctx, "hero", "owner")
	if err != nil || got.Navigation.Unavailable || got.Navigation.SubjectOwned || slices.Contains(s.sceneActions(got.Navigation), "scene_select") {
		t.Fatalf("observation: %+v %v", got.Navigation, err)
	}
	if _, err := s.Select(r.ctx, "owner", "hero", Subject{Kind: "home", ID: "hero"}); !errors.Is(err, ErrInvalidSelection) {
		t.Fatalf("inherited scene accepted its own selection: %v", err)
	}
	if _, err := s.Back(r.ctx, "owner", "hero"); err != nil || store.selection != (Selection{Destination: "home", Subject: visited}) {
		t.Fatalf("back left the visited home: %v %+v", err, store.selection)
	}
	// Entry from the unselected parent views the actor's own.
	if _, err := s.Back(r.ctx, "owner", "hero"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Enter(r.ctx, "owner", "hero", "record"); err != nil || store.selection != (Selection{Destination: "record"}) {
		t.Fatalf("unselected entry: %v %+v", err, store.selection)
	}
	got, err = s.Query(r.ctx, "hero", "owner")
	if err != nil || slices.Contains(s.sceneActions(got.Navigation), "scene_select") {
		t.Fatalf("unselected observation offered selection: %+v %v", got.Navigation, err)
	}
}

func TestInheritedSubjectRequiresASubjectParent(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("accepted an inherited scene under a parent without subjects")
		}
	}()
	r := &queryReaders{ctx: context.Background()}
	newTestService(r, r, r, WithNavigation(&navigationStore{}, SceneDefinition{ID: "town"}, SceneDefinition{ID: "record", Parent: "town", InheritsSubject: true}))
}

// ownerNames resolves names to character IDs.
type ownerNames map[string]string

func (n ownerNames) FindByName(_ context.Context, name string) (character.Character, error) {
	if id, ok := n[name]; ok {
		return character.Character{ID: id, Name: name}, nil
	}
	return character.Character{}, character.ErrNotFound
}

type nameLookup func() error

func (l nameLookup) FindByName(context.Context, string) (character.Character, error) {
	return character.Character{}, l()
}

func TestEnterHomeChecksEntryBeforeTheOwnerName(t *testing.T) {
	r := &queryReaders{character: character.Character{ID: "hero", PlayerID: "owner"}, ctx: context.Background()}
	failure, lookups := errors.New("db down"), 0
	denied := true
	store := &navigationStore{selection: Selection{Destination: "town"}}
	s := newTestService(r, r, r, WithNavigation(store, SceneDefinition{ID: "town"},
		SceneDefinition{ID: "home", Parent: "town", CanEnter: func(context.Context, character.Character) (bool, error) { return !denied, nil }}),
		WithCharacterNames(nameLookup(func() error { lookups++; return failure })))
	if _, err := s.EnterHome(r.ctx, "owner", "hero", "Other"); !errors.Is(err, ErrSceneAccessDenied) || lookups != 0 {
		t.Fatalf("refused entry = %v after %d lookups", err, lookups)
	}
	denied = false
	if _, err := s.EnterHome(r.ctx, "owner", "hero", "Other"); !errors.Is(err, failure) || lookups != 1 || store.selection.Destination != "town" {
		t.Fatalf("failed lookup = %v after %d lookups, at %+v", err, lookups, store.selection)
	}
}

func TestEnterHomeVisitsKnownAndFallsBackToOwn(t *testing.T) {
	r := &queryReaders{character: character.Character{ID: "hero", PlayerID: "owner"}, ctx: context.Background()}
	store := &navigationStore{selection: Selection{Destination: "town"}}
	var readErr error
	s := newTestService(r, r, r, WithNavigation(store, SceneDefinition{ID: "town"},
		SceneDefinition{ID: "home", Parent: "town", SubjectKind: "home",
			SubjectAvailable: func(_ context.Context, _, target string) (bool, error) {
				return target == "other" || target == "hero", readErr
			},
			SubjectOwned: func(_ context.Context, actor, target string) (bool, error) { return actor == target, nil }}),
		WithCharacterNames(ownerNames{"Hero": "hero", "Other": "other", "Banned": "banned"}))
	// scene_select is no longer offered or admitted for home.
	got, err := s.Query(r.ctx, "hero", "owner")
	if err != nil || !slices.Contains(s.sceneActions(got.Navigation), "scene_home") {
		t.Fatalf("town should offer scene_home: %v %v", got.Navigation, err)
	}
	if _, err := s.EnterHome(r.ctx, "owner", "hero", "Other"); err != nil || store.selection != (Selection{Destination: "home", Subject: Subject{Kind: "home", ID: "other"}}) {
		t.Fatalf("known target: %v %+v", err, store.selection)
	}
	if _, err := s.EnterHome(r.ctx, "owner", "hero", "Hero"); err != nil || store.selection != (Selection{Destination: "home"}) {
		t.Fatalf("own target: %v %+v", err, store.selection)
	}
	for _, name := range []string{"Nobody", "bad name!", ""} {
		store.selection = Selection{Destination: "town"}
		if _, err := s.EnterHome(r.ctx, "owner", "hero", name); err != nil || store.selection != (Selection{Destination: "home"}) {
			t.Fatalf("unknown owner %q: %v %+v", name, err, store.selection)
		}
	}
	if _, err := s.EnterHome(r.ctx, "owner", "hero", "Banned"); err != nil || store.selection != (Selection{Destination: "home"}) {
		t.Fatalf("unavailable home: %v %+v", err, store.selection)
	}
	if _, err := s.Select(r.ctx, "owner", "hero", Subject{Kind: "home", ID: "other"}); !errors.Is(err, ErrInvalidSelection) {
		t.Fatalf("Select must reject home: %v", err)
	}
	got, err = s.Query(r.ctx, "hero", "owner")
	if err != nil || slices.Contains(s.sceneActions(got.Navigation), "scene_select") || !slices.Contains(s.sceneActions(got.Navigation), "scene_home") {
		t.Fatalf("home actions: %v %v", s.sceneActions(got.Navigation), err)
	}
	readErr = errors.New("db down")
	if _, err := s.EnterHome(r.ctx, "owner", "hero", "Other"); !errors.Is(err, readErr) {
		t.Fatalf("subject error hidden: %v", err)
	}
}
