package runhost

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

type roomRunStore struct {
	Store[testRun]
	kind string
	runs []State
}

func (s *roomRunStore) ListRuns(_ context.Context, kind string) ([]State, error) {
	s.kind = kind
	return s.runs, nil
}

func (s *roomRunStore) FindRun(_ context.Context, runID string) (*testRun, error) {
	for _, r := range s.runs {
		if r.ID == runID {
			return &testRun{State: r}, nil
		}
	}
	return nil, nil
}

func roomActor(id, name string) corebattle.LifetimeActor {
	return corebattle.LifetimeActor{Participant: corebattle.Participant{ID: id, Name: name}}
}

func TestListQuestRoomsPublicRows(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	older := State{ID: "solo-run", Admission: Admission{Name: "Old", Speed: 18, StageID: "stage-00", MaxMembers: 1, AllowSpectators: true}, LeaderID: "a", Roster: []string{"a"}, StartedAt: t0,
		Battle: corebattle.LifetimeState{Actors: []corebattle.LifetimeActor{roomActor("a", "Ann")}}}
	pwHash, err := HashPassword("pw")
	if err != nil {
		t.Fatal(err)
	}
	// The original leader left: exit promoted Roster[0], and an enemy is not a member.
	// Its Try stock was paid, so it lists the mode now in force (_battle.cgi:1949).
	newer := State{ID: "party-run", Mode: "normal", Admission: Admission{PartyID: "lobby", PasswordHash: pwHash, Name: "New", Speed: 3, StageID: "stage-01", Mode: "try", NeedJoin: "hp_100_o", MaxMembers: 4, Bet: 500}, LeaderID: "c", Roster: []string{"c", "b"}, Round: 3, StartedAt: t0.Add(time.Minute),
		Battle: corebattle.LifetimeState{Actors: []corebattle.LifetimeActor{roomActor("b", "Bob"), roomActor("c", "Cid"), roomActor("@m", "スライム")}}}
	store := &roomRunStore{runs: []State{
		older, newer,
		{Retained: true, Roster: []string{"x"}, StartedAt: t0.Add(time.Hour)}, // a system room (vs_king) is not listed here
		{StartedAt: t0.Add(time.Hour)},                                        // no members left
	}}
	s := &Service[testRun, *testRun]{cfg: Config[testRun]{Kind: "normal", Store: store, ObserveRoom: ObserveNothing[testRun]}}
	got, err := s.ListQuestRooms(context.Background())
	want := []QuestRoom{
		{RoomID: "lobby", HasPassword: true, Name: "New", Speed: 3, StageID: "stage-01", Mode: "normal", NeedJoin: "hp_100_o", Round: 3, LeaderName: "Cid", MemberNames: []string{"Cid", "Bob"}, MaxMembers: 4, Bet: 500},
		{RoomID: "solo-run", AllowSpectators: true, Name: "Old", Speed: 18, StageID: "stage-00", LeaderName: "Ann", MemberNames: []string{"Ann"}, MaxMembers: 1},
	}
	if err != nil || store.kind != "normal" || !reflect.DeepEqual(got, want) {
		t.Fatalf("kind %q err %v\n got %+v\nwant %+v", store.kind, err, got, want)
	}
}

func TestSpectatingKeepsPlayerRoomAdmission(t *testing.T) {
	ctx := context.Background()
	pwHash, err := HashPassword("pw")
	if err != nil {
		t.Fatal(err)
	}
	store := &roomRunStore{runs: []State{
		{ID: "solo", Kind: "normal", Roster: []string{"member"}},
		{ID: "empty", Kind: "normal", Admission: Admission{AllowSpectators: true}},
	}}
	s := &Service[testRun, *testRun]{cfg: Config[testRun]{Kind: "normal", Store: store, ObserveRoom: ObserveNothing[testRun]}}
	store.runs = append(store.runs, State{
		ID: s.ID("party:lobby"), Kind: "normal", Roster: []string{"member"},
		Admission: Admission{PartyID: "lobby", AllowSpectators: true, PasswordHash: pwHash},
	})
	for _, tc := range []struct {
		room, password string
		want           error
	}{
		{"solo", "", ErrSpectatorsNotAllowed},
		{"empty", "", ErrNotFound},
		{"lobby", "wrong", ErrInvalidPassword},
		{"lobby", "pw", nil},
	} {
		if err := s.AdmitSpectator(ctx, tc.room, tc.password); !errors.Is(err, tc.want) {
			t.Errorf("admit %s: got %v, want %v", tc.room, err, tc.want)
		}
	}
	if view, err := s.SpectateRoom(ctx, "watcher", "solo"); err != nil || view != nil {
		t.Fatalf("observing a closed room: %+v, %v", view, err)
	}
	if view, err := s.SpectateRoom(ctx, "member", "lobby"); err != nil || view != nil {
		t.Fatalf("observing as a member: %+v, %v", view, err)
	}
	if view, err := s.SpectateRoom(ctx, "watcher", "lobby"); err != nil || view == nil || view.Kind != "normal" {
		t.Fatalf("observing the run kind: %+v, %v", view, err)
	}
}

func TestPublicViewsPreferCurrentStageOverAdmission(t *testing.T) {
	ctx := context.Background()
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	traveled := State{
		ID: "traveled", Kind: "normal", StageID: "stage-15", Round: 1,
		Admission: Admission{Name: "Mirror", Speed: 3, StageID: "stage-00", MaxMembers: 1, AllowSpectators: true},
		LeaderID:  "a", Roster: []string{"a"}, StartedAt: t0.Add(time.Minute),
		Battle: corebattle.LifetimeState{Actors: []corebattle.LifetimeActor{roomActor("a", "Ann")}},
	}
	untraveled := State{
		ID: "untraveled", Kind: "normal", Round: 2,
		Admission: Admission{Name: "Forest", Speed: 3, StageID: "stage-00", MaxMembers: 1, AllowSpectators: true},
		LeaderID:  "b", Roster: []string{"b"}, StartedAt: t0,
		Battle: corebattle.LifetimeState{Actors: []corebattle.LifetimeActor{roomActor("b", "Bob")}},
	}
	store := &roomRunStore{runs: []State{untraveled, traveled}}
	s := &Service[testRun, *testRun]{cfg: Config[testRun]{Kind: "normal", Store: store, ObserveRoom: ObserveNothing[testRun]}}
	rooms, err := s.ListQuestRooms(ctx)
	if err != nil || len(rooms) != 2 || rooms[0].StageID != "stage-15" || rooms[1].StageID != "stage-00" {
		t.Fatalf("quest rooms: %+v err=%v", rooms, err)
	}
	for _, tc := range []struct{ roomID, wantStage string }{
		{"traveled", "stage-15"},
		{"untraveled", "stage-00"},
	} {
		view, err := s.SpectateRoom(ctx, "watcher", tc.roomID)
		if err != nil || view == nil || view.StageID != tc.wantStage {
			t.Fatalf("spectate %s: %+v err=%v", tc.roomID, view, err)
		}
	}
	if traveled.Admission.StageID != "stage-00" {
		t.Fatalf("admission stage mutated: %q", traveled.Admission.StageID)
	}
}
