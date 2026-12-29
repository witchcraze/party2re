package playercontext

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/placelog"
)

type entryLog struct {
	places []placelog.Place
	rows   []placelog.Entry
	err    error
}

func (l *entryLog) Append(_ context.Context, place placelog.Place, rows ...placelog.Entry) error {
	if l.err != nil {
		return l.err
	}
	l.places, l.rows = append(l.places, place), append(l.rows, rows...)
	return nil
}

type entryFixture struct {
	*Service
	store          *navigationStore
	log            entryLog
	ready          int // completed syntheses left to deliver
	claims, opened int
	effectErr      error
}

func newEntryFixture(t *testing.T) *entryFixture {
	t.Helper()
	f := &entryFixture{store: &navigationStore{}}
	r := &queryReaders{character: character.Character{ID: "hero", PlayerID: "owner"}, ctx: context.Background()}
	f.Service = newTestService(r, r, r, WithNavigation(f.store,
		SceneDefinition{ID: "town"},
		SceneDefinition{ID: "bank", Parent: "town"},
		SceneDefinition{ID: "alchemy", Parent: "town"},
		SceneDefinition{ID: "home", Parent: "town", SubjectKind: "home", SubjectAvailable: func(context.Context, string, string) (bool, error) { return true, nil }},
		SceneDefinition{ID: "home_adventure_record", Parent: "home", InheritsSubject: true},
	), WithEntryEffects(EntryEffects{
		ClaimAlchemy: func(_ context.Context, id string) (any, error) {
			f.claims++
			if id != "hero" || f.effectErr != nil || f.ready == 0 {
				return nil, f.effectErr
			}
			f.ready--
			return "elixir", nil
		},
		OpenOwnRecord: func(_ context.Context, playerID, id string) (any, error) {
			f.opened++
			if playerID != "owner" || id != "hero" || f.effectErr != nil {
				return nil, f.effectErr
			}
			return "record", nil
		},
		Log: &f.log,
	}))
	return f
}

func (f *entryFixture) enter(playerID, destination string) (SceneEntry, error) {
	return f.EnterScene(context.Background(), playerID, "hero", destination, func(delivered any) []placelog.Entry {
		return []placelog.Entry{{Text: delivered.(string)}}
	})
}

func TestEnterSceneDeliversOnceAndLogsOnlyTheDelivery(t *testing.T) {
	f := newEntryFixture(t)
	f.ready = 1
	for i, want := range []any{"elixir", nil} {
		got, err := f.enter("owner", "alchemy")
		if err != nil || got.Delivered != want || got.Selection.Destination != "alchemy" {
			t.Fatalf("entry %d: %+v %v", i, got, err)
		}
	}
	if !reflect.DeepEqual(f.log.places, []placelog.Place{{Kind: placelog.KindFacility, ID: "alchemy"}}) || len(f.log.rows) != 1 || f.log.rows[0].Text != "elixir" {
		t.Fatalf("log: %+v %+v", f.log.places, f.log.rows)
	}
	if got, err := f.enter("owner", "bank"); err != nil || got.Delivered != nil || f.claims != 2 || f.opened != 0 {
		t.Fatalf("ordinary entry ran an effect: %+v %v", got, err)
	}
}

func TestEnterSceneRejectedSelectionHasNoEffect(t *testing.T) {
	for name, tc := range map[string]struct {
		player, destination string
		saveErr             error
	}{
		"unowned alchemy":  {player: "other", destination: "alchemy"},
		"unowned record":   {player: "other", destination: "home_adventure_record"},
		"unknown scene":    {player: "owner", destination: "invented"},
		"unsaved alchemy":  {player: "owner", destination: "alchemy", saveErr: errors.New("save")},
		"unsaved record":   {player: "owner", destination: "home_adventure_record", saveErr: errors.New("save")},
		"missing identity": {destination: "alchemy"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newEntryFixture(t)
			f.ready, f.store.saveErr = 1, tc.saveErr
			got, err := f.enter(tc.player, tc.destination)
			if err == nil || got != (SceneEntry{}) || f.claims != 0 || f.opened != 0 || f.store.writes != 0 || len(f.log.places) != 0 {
				t.Fatalf("rejected entry had an effect: %+v %v claims=%d opened=%d", got, err, f.claims, f.opened)
			}
		})
	}
}

func TestEnterSceneFailedEffectKeepsTheSelection(t *testing.T) {
	for _, destination := range []string{"alchemy", "home_adventure_record"} {
		t.Run(destination, func(t *testing.T) {
			f := newEntryFixture(t)
			f.effectErr = errors.New("feature failure")
			got, err := f.enter("owner", destination)
			if !errors.Is(err, f.effectErr) || got.Selection.Destination != destination || got.Delivered != nil ||
				f.store.selection.Destination != destination || len(f.log.places) != 0 {
				t.Fatalf("got %+v %v, saved %+v", got, err, f.store.selection)
			}
		})
	}
}

func TestEnterSceneKeepsTheDeliveryWhenTheLogFails(t *testing.T) {
	f := newEntryFixture(t)
	f.ready, f.log.err = 1, errors.New("log failure")
	if got, err := f.enter("owner", "alchemy"); err != nil || got.Delivered != "elixir" {
		t.Fatalf("lost delivery: %+v %v", got, err)
	}
}

func TestEnterSceneWithoutRowsKeepsTheDeliveryUnlogged(t *testing.T) {
	for name, claimRows := range map[string]func(any) []placelog.Entry{
		"no renderer": nil,
		"no rows":     func(any) []placelog.Entry { return nil },
	} {
		t.Run(name, func(t *testing.T) {
			f := newEntryFixture(t)
			f.ready = 1
			got, err := f.EnterScene(context.Background(), "owner", "hero", "alchemy", claimRows)
			if err != nil || got.Delivered != "elixir" || len(f.log.places) != 0 {
				t.Fatalf("got %+v %v, logged at %+v", got, err, f.log.places)
			}
		})
	}
}

func TestEnterSceneOpensOnlyTheActorsRecord(t *testing.T) {
	for owner, want := range map[string]any{"": "record", "hero": "record", "other": nil} {
		f := newEntryFixture(t)
		f.store.selection = Selection{Destination: "home"}
		if owner != "" {
			f.store.selection.Subject = Subject{Kind: "home", ID: owner}
		}
		if got, err := f.enter("owner", "home_adventure_record"); err != nil || got.Delivered != want || (f.opened == 1) != (want != nil) {
			t.Fatalf("record of %q: %+v %v opened=%d", owner, got, err, f.opened)
		}
	}
}
