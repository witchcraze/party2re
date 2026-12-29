package playercontext

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

type placeFixture struct {
	*Service
	store    *navigationStore
	left     int
	leaveErr error
	admitErr error
}

func newPlaceFixture(t *testing.T, from Selection) *placeFixture {
	t.Helper()
	f := &placeFixture{store: &navigationStore{selection: from}}
	r := &queryReaders{character: character.Character{ID: "hero", PlayerID: "owner"}, ctx: context.Background()}
	available := func(context.Context, string, string) (bool, error) { return true, nil }
	f.Service = newTestService(r, r, WithNavigation(f.store,
		SceneDefinition{ID: "town"},
		SceneDefinition{ID: "bank", Parent: "town"},
		SceneDefinition{ID: "town1", Parent: "town", SubjectKind: "store", SubjectAvailable: available},
		SceneDefinition{ID: "shop_item", Parent: "town", SubjectKind: "item", Pageable: true, SubjectAvailable: available},
		SceneDefinition{ID: "home", Parent: "town", SubjectKind: "home", SubjectAvailable: available},
		SceneDefinition{ID: "home_collection", Parent: "home", InheritsSubject: true},
		SceneDefinition{ID: "quest", Parent: "town"},
		SceneDefinition{ID: "spectate", Parent: "quest", SubjectKind: "room", Confined: true, SubjectAvailable: available,
			AdmitSubject: func(_ context.Context, room, password string) error {
				if room != "r1" || password != "pw" {
					t.Fatalf("admitted %q with %q", room, password)
				}
				return f.admitErr
			}},
	), WithCharacterNames(ownerNames{"hero": "hero", "peer": "peer"}), WithPlaceDeparture(func(_ context.Context, id string) error {
		if id != "hero" {
			t.Fatalf("removed %q", id)
		}
		f.left++
		return f.leaveErr
	}))
	return f
}

// Legacy ＠いどう and ＠まち call leave_member only for another place
// (lib/system.cgi:273-280,301-308); selecting an item or paging is no move.
func TestNavigationLeavesOnlyAChangedPlace(t *testing.T) {
	enter := func(destination string) func(context.Context, *placeFixture) error {
		return func(ctx context.Context, f *placeFixture) error {
			_, err := f.EnterScene(ctx, "owner", "hero", destination, nil)
			return err
		}
	}
	home := func(target string) func(context.Context, *placeFixture) error {
		return func(ctx context.Context, f *placeFixture) error {
			_, err := f.EnterHome(ctx, "owner", "hero", target)
			return err
		}
	}
	pick := func(kind, id string) func(context.Context, *placeFixture) error {
		return func(ctx context.Context, f *placeFixture) error {
			_, err := f.Select(ctx, "owner", "hero", Subject{Kind: kind, ID: id})
			return err
		}
	}
	page := func(ctx context.Context, f *placeFixture) error {
		_, err := f.Page(ctx, "owner", "hero", PageParams{Destination: "shop_item", Limit: 5})
		return err
	}
	back := func(ctx context.Context, f *placeFixture) error {
		_, err := f.Back(ctx, "owner", "hero")
		return err
	}
	at := func(destination, kind, id string) Selection {
		return Selection{Destination: destination, Subject: Subject{Kind: kind, ID: id}}
	}
	for name, tc := range map[string]struct {
		from Selection
		move func(context.Context, *placeFixture) error
		left int
	}{
		"enter another facility": {Selection{Destination: "bank"}, enter("shop_item"), 1},
		"enter the same place":   {Selection{Destination: "bank"}, enter("bank"), 0},
		"enter a home view":      {Selection{Destination: "home"}, enter("home_collection"), 1},
		"home from a facility":   {Selection{Destination: "bank"}, home("hero"), 1},
		"home to itself":         {Selection{Destination: "home"}, home("hero"), 0},
		"visit another home":     {Selection{Destination: "home"}, home("peer"), 1},
		"visited home to own":    {at("home", "home", "peer"), home(""), 1},
		"enter a store":          {Selection{Destination: "town1"}, pick("store", "s1"), 1},
		"another store":          {at("town1", "store", "s1"), pick("store", "s2"), 1},
		"select an item":         {Selection{Destination: "shop_item"}, pick("item", "i1"), 0},
		"page":                   {Selection{Destination: "shop_item"}, page, 0},
		"back from a facility":   {Selection{Destination: "bank"}, back, 1},
		"back from a store":      {at("town1", "store", "s1"), back, 1},
		"back from an item":      {at("shop_item", "item", "i1"), back, 0},
		"back from a room":       {at("spectate", "room", "r1"), back, 1},
	} {
		t.Run(name, func(t *testing.T) {
			f := newPlaceFixture(t, tc.from)
			f.leaveErr = errors.New("cleanup failure") // never changes the outcome
			if err := tc.move(context.Background(), f); err != nil || f.left != tc.left || f.store.writes != 1 {
				t.Fatalf("err=%v left=%d want %d, writes=%d", err, f.left, tc.left, f.store.writes)
			}

			f = newPlaceFixture(t, tc.from)
			f.store.saveErr = errors.New("save failure")
			if err := tc.move(context.Background(), f); !errors.Is(err, f.store.saveErr) || f.left != 0 {
				t.Fatalf("uncommitted move: err=%v left=%d", err, f.left)
			}
		})
	}
}

func TestConfineAdmitsBeforeMoving(t *testing.T) {
	room := Subject{Kind: "room", ID: "r1"}
	f := newPlaceFixture(t, Selection{Destination: "quest"})
	f.admitErr = errors.New("denied")
	confine := func(player string, subject Subject) error {
		_, err := f.Confine(context.Background(), player, "hero", "spectate", subject, "pw")
		return err
	}
	if err := confine("owner", room); !errors.Is(err, f.admitErr) {
		t.Fatalf("denied spectator: %v", err)
	}
	// Neither a stranger nor a malformed ID reaches the room's password check.
	if err := confine("other", room); !errors.Is(err, ErrNavigationForbidden) {
		t.Fatalf("unowned spectator: %v", err)
	}
	if err := confine("owner", Subject{Kind: "room", ID: "../r1"}); !errors.Is(err, ErrSelectionNotFound) {
		t.Fatalf("malformed room: %v", err)
	}
	if f.left != 0 || f.store.writes != 0 {
		t.Fatalf("rejected spectator moved: left=%d writes=%d", f.left, f.store.writes)
	}
	f.admitErr, f.leaveErr = nil, errors.New("cleanup failure")
	if err := confine("owner", room); err != nil || f.left != 1 || f.store.selection.Subject != room {
		t.Fatalf("spectator: %v left=%d %+v", err, f.left, f.store.selection)
	}
}

func TestEntryEffectFailureStillLeavesTheOldPlace(t *testing.T) {
	f := newEntryFixture(t)
	left := 0
	WithPlaceDeparture(func(context.Context, string) error { left++; return nil })(f.Service)
	f.effectErr = errors.New("feature failure")
	if _, err := f.enter("owner", "alchemy"); !errors.Is(err, f.effectErr) || left != 1 {
		t.Fatalf("err=%v left=%d", err, left)
	}
}

func TestFailedGodVisitForfeitKeepsTheEntry(t *testing.T) {
	r := &queryReaders{character: character.Character{ID: "hero", PlayerID: "owner", GodVisit: character.GodVisitHeaven}, ctx: context.Background()}
	left, forfeitErr := 0, errors.New("forfeit failure")
	s := newTestService(r, r, WithNavigation(&navigationStore{}, SceneDefinition{ID: "town"}, SceneDefinition{ID: "god", Parent: "town"}),
		WithGodVisitForfeit(func(context.Context, string) error { return forfeitErr }),
		WithPlaceDeparture(func(context.Context, string) error { left++; return nil }))
	if _, err := s.Back(context.Background(), "owner", "hero"); !errors.Is(err, forfeitErr) || left != 0 {
		t.Fatalf("still visiting: err=%v left=%d", err, left)
	}
	forfeitErr = nil
	if _, err := s.Back(context.Background(), "owner", "hero"); err != nil || left != 1 {
		t.Fatalf("left the god: err=%v left=%d", err, left)
	}
}

// Legacy calls leave_member from every room creation, ＠さんか and ＠けんがく
// (quest.cgi:617,670,769,833,891,1077; casino.cgi:376,469,513) and from ＠なまえ
// (name_change.cgi:141). run_spectate leaves through Confine.
func TestLeavesPlaceCommands(t *testing.T) {
	want := []string{"adventure_start", "party_create", "challenge_create", "party_join", "sealing_join", "challenge_start",
		"dungeon_create", "dungeon_start", "pvp_create", "pvp_join", "gvg_create", "gvg_join", "name_change",
		"casino_room_create", "casino_room_join", "casino_room_spectate"}
	var got []string
	for _, def := range DefaultCatalog {
		if def.LeavesPlace {
			got = append(got, def.ID)
		}
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestCompleteLeavesThePlaceOnlyOnSuccess(t *testing.T) {
	for _, tc := range []struct {
		action  string
		outcome CommandOutcome
		left    int
	}{
		{"party_create", CommandOutcome{Succeeded: true}, 1},
		{"casino_room_spectate", CommandOutcome{Succeeded: true, PrivateReply: true}, 1},
		{"party_create", CommandOutcome{}, 0},
		{"bank_deposit", CommandOutcome{Succeeded: true}, 0},
	} {
		timers, left := timertest.NewMemoryService(), 0
		s := newTestService(waitChars{}, timers, inTown(), WithActionWait(timers, DefaultActionWait),
			WithPlaceDeparture(func(_ context.Context, id string) error {
				if id != "c" {
					t.Fatalf("removed %q", id)
				}
				left++
				return errors.New("cleanup failure")
			}))
		admission, err := s.AdmitCommand(context.Background(), CommandAdmissionRequest{Action: tc.action,
			Current: Result{Snapshot: Snapshot{Character: character.Character{ID: "c"}}, AvailableActions: []string{tc.action}}})
		if err != nil {
			t.Fatal(err)
		}
		if err := admission.Complete(context.Background(), tc.outcome); err != nil || left != tc.left {
			t.Fatalf("%s %+v: err=%v left=%d, want %d", tc.action, tc.outcome, err, left, tc.left)
		}
	}
}

func TestCompleteReturnsTheSelectionToItsListOnlyOnEntry(t *testing.T) {
	chosen := Selection{Destination: "casino", Subject: Subject{Kind: "room", ID: "r1"}}
	list := Selection{Destination: "casino"}
	for name, tc := range map[string]struct {
		action  string
		outcome CommandOutcome
		saveErr error
		want    Selection
	}{
		"joined":        {"casino_room_join", CommandOutcome{Succeeded: true}, nil, list},
		"watched":       {"casino_room_spectate", CommandOutcome{Succeeded: true, PrivateReply: true}, nil, list},
		"refused":       {"casino_room_join", CommandOutcome{}, nil, chosen},
		"stayed":        {"place_say", CommandOutcome{Succeeded: true}, nil, chosen},
		"store failure": {"casino_room_join", CommandOutcome{Succeeded: true}, errors.New("save failure"), chosen},
	} {
		t.Run(name, func(t *testing.T) {
			timers, store := timertest.NewMemoryService(), &navigationStore{selection: chosen, saveErr: tc.saveErr}
			s := newTestService(waitChars{}, timers, WithNavigation(store, SceneDefinition{ID: LocationTown}), WithActionWait(timers, DefaultActionWait))
			admission, err := s.AdmitCommand(context.Background(), CommandAdmissionRequest{Action: tc.action, Current: Result{
				Snapshot: Snapshot{Character: character.Character{ID: "c"}}, AvailableActions: []string{tc.action}, Navigation: &NavigationObservation{Selection: chosen}},
				Params: map[string]any{"room_id": "r1"}})
			if err != nil {
				t.Fatal(err)
			}
			if err := admission.Complete(context.Background(), tc.outcome); err != nil || store.selection != tc.want {
				t.Fatalf("err=%v selection=%+v, want %+v", err, store.selection, tc.want)
			}
		})
	}
}

func TestSelectionPlace(t *testing.T) {
	for _, tc := range []struct {
		n    Selection
		want placelog.Place
	}{
		{Selection{Destination: "bank"}, placelog.Place{Kind: placelog.KindFacility, ID: "bank"}},
		{Selection{Destination: "home"}, placelog.Place{Kind: "home", ID: "hero"}},
		{Selection{Destination: "home", Subject: Subject{Kind: "home", ID: "peer"}}, placelog.Place{Kind: "home", ID: "peer"}},
		{Selection{Destination: "town1", Subject: Subject{Kind: "store", ID: "s1"}}, placelog.Place{Kind: "store", ID: "s1"}},
		{Selection{Destination: "town1"}, placelog.Place{Kind: placelog.KindFacility, ID: "town1"}},
	} {
		if got := SelectionPlace("hero", tc.n); got != tc.want {
			t.Fatalf("%+v: %+v, want %+v", tc.n, got, tc.want)
		}
	}
}
