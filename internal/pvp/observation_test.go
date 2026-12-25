package pvp_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/testutil/pvptest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type pvpObservationCharStub struct{ pvp.CharacterRepository }

type pvpObservationRepoStub struct {
	*pvptest.MemoryRoomRepository
	charRoomErr error
}

func (r *pvpObservationRepoStub) GetCharacterRoom(ctx context.Context, characterID string) (string, error) {
	if r.charRoomErr != nil {
		return "", r.charRoomErr
	}
	return r.MemoryRoomRepository.GetCharacterRoom(ctx, characterID)
}

type pvpObservationTransitionStub struct {
	*pvptest.MemoryTransitionRepository
	claimErr error
}

func (r *pvpObservationTransitionStub) FindCharacterClaim(ctx context.Context, characterID string) (string, error) {
	if r.claimErr != nil {
		return "", r.claimErr
	}
	return r.MemoryTransitionRepository.FindCharacterClaim(ctx, characterID)
}

func TestLiveCharacterRoomAndActivityRules(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	rooms := &pvpObservationRepoStub{MemoryRoomRepository: pvptest.NewMemoryRoomRepository()}
	transitions := &pvpObservationTransitionStub{MemoryTransitionRepository: pvptest.NewMemoryTransitionRepository()}
	svc, err := pvp.NewService(rooms, pvpObservationCharStub{}, pvptest.WithStubs(), pvp.WithTransitionRepository(transitions), pvp.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}

	// Absent character has no live room, activity or public activity.
	if live, err := svc.LiveCharacterRoom(ctx, "hero"); err != nil || live != nil {
		t.Fatalf("absent live room: %+v %v", live, err)
	}
	if act, err := svc.ReadActivity(ctx, "owner", "hero"); err != nil || act != nil {
		t.Fatalf("absent activity: %+v %v", act, err)
	}
	if active, err := svc.HasPublicActivity(ctx, "hero"); err != nil || active {
		t.Fatalf("absent public activity: %v %v", active, err)
	}

	// Recruiting leader and member get expected roles, MatchRoom and actions.
	for _, tc := range []struct {
		name      string
		leaderID  string
		wantRole  string
		wantActs  []string
		status    string
		wantMatch bool
	}{
		{"recruiting leader", "hero", playercontext.RoleLeader, []string{"pvp_leave", "pvp_team", "player_inspect", "pvp_invite", "pvp_start", "place_say", "place_whisper", "place_screenshot", "pvp_kick"}, pvp.StatusRecruiting, true},
		{"recruiting member", "peer", playercontext.RoleMember, []string{"pvp_leave", "pvp_team", "player_inspect", "pvp_invite", "pvp_start", "place_say", "place_whisper", "place_screenshot"}, pvp.StatusRecruiting, true},
		{"in progress member", "peer", playercontext.RoleMember, []string{"pvp_leave"}, "in_progress", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := pvptest.NewMemoryRoomRepository()
			tr := pvptest.NewMemoryTransitionRepository()
			s, err := pvp.NewService(r, pvpObservationCharStub{}, pvptest.WithStubs(), pvp.WithTransitionRepository(tr), pvp.WithTransactionProvider(txtest.Passthrough{}))
			if err != nil {
				t.Fatal(err)
			}
			if err := r.SaveRoom(ctx, pvp.ColosseumRoom{
				ID: "pvp-1", Name: "Arena", TargetWins: 2, Status: tc.status, LeaderCharacterID: tc.leaderID, MaxMembers: 4,
			}, []pvp.RoomMember{
				{RoomID: "pvp-1", CharacterID: "hero", CharacterName: "Hero", TeamColor: "#FF3333"},
				{RoomID: "pvp-1", CharacterID: "peer", CharacterName: "Peer", TeamColor: "#33CCFF"},
			}); err != nil {
				t.Fatal(err)
			}
			if err := r.SetCharacterRoom(ctx, "hero", "pvp-1"); err != nil {
				t.Fatal(err)
			}
			live, err := s.LiveCharacterRoom(ctx, "hero")
			if err != nil || live == nil || live.Room.ID != "pvp-1" {
				t.Fatalf("LiveCharacterRoom = %+v %v", live, err)
			}
			if busy, err := s.HasLiveRoom(ctx, "hero"); err != nil || !busy {
				t.Fatalf("HasLiveRoom = (%v, %v), want (true, nil)", busy, err)
			}
			act, err := s.ReadActivity(ctx, "owner", "hero")
			if err != nil || act == nil {
				t.Fatalf("ReadActivity = %+v %v", act, err)
			}
			if act.Kind != "pvp" || act.ID != "pvp-1" || act.Role != tc.wantRole || act.Phase != tc.status || !slices.Equal(act.Actions, tc.wantActs) {
				t.Fatalf("got=%+v wantRole=%s wantActs=%v", act, tc.wantRole, tc.wantActs)
			}
			if tc.wantMatch && (act.MatchRoom == nil || act.MatchRoom.Name != "Arena" || act.MatchRoom.TargetWins != 2) {
				t.Fatalf("missing MatchRoom: %+v", act.MatchRoom)
			}
			if !tc.wantMatch && act.MatchRoom != nil {
				t.Fatalf("unexpected MatchRoom: %+v", act.MatchRoom)
			}
			if active, err := s.HasPublicActivity(ctx, "hero"); err != nil || !active {
				t.Fatalf("HasPublicActivity = %v %v", active, err)
			}
		})
	}

	// Disbanded room is not live; SQL claim without live room produces recovery_pending + BlocksWake.
	if err := rooms.SaveRoom(ctx, pvp.ColosseumRoom{
		ID: "lost", Status: pvp.StatusDisbanded, MaxMembers: 4,
	}, []pvp.RoomMember{{RoomID: "lost", CharacterID: "hero"}}); err != nil {
		t.Fatal(err)
	}
	if err := rooms.SetCharacterRoom(ctx, "hero", "lost"); err != nil {
		t.Fatal(err)
	}
	if live, err := svc.LiveCharacterRoom(ctx, "hero"); err != nil || live != nil {
		t.Fatalf("disbanded room counted as live: %+v %v", live, err)
	}
	if busy, err := svc.HasLiveRoom(ctx, "hero"); err != nil || busy {
		t.Fatalf("disbanded HasLiveRoom = (%v, %v), want (false, nil)", busy, err)
	}
	if err := transitions.CommitTransition(ctx, pvp.Transition{
		Version: 1,
		Kind:    pvp.TransitionCreate,
		ActorID: "hero",
		AddedID: "hero",
		Detail:  pvp.RoomDetail{Room: pvp.ColosseumRoom{ID: "lost", Status: pvp.StatusRecruiting}},
	}, func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := transitions.CommitTransition(ctx, pvp.Transition{
		Version:      2,
		Kind:         pvp.TransitionTimeout,
		ActorID:      "hero",
		Detail:       pvp.RoomDetail{Room: pvp.ColosseumRoom{ID: "lost", Status: pvp.StatusDisbanded}},
		RemovedIDs:   []string{"hero"},
		PenaltyUntil: time.Now().UTC().Add(time.Minute),
		Pending:      true,
	}, func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	act, err := svc.ReadActivity(ctx, "owner", "hero")
	if err != nil || act == nil || act.ID != "lost" || act.Phase != playercontext.PhaseRecoveryPending || act.Role != playercontext.RoleMember || !act.BlocksWake || !slices.Equal(act.Actions, []string{"pvp_leave"}) {
		t.Fatalf("recovery activity = %+v %v", act, err)
	}
	if active, err := svc.HasPublicActivity(ctx, "hero"); err != nil || !active {
		t.Fatalf("claim public activity = %v %v", active, err)
	}
	if busy, err := svc.HasLiveRoom(ctx, "hero"); err != nil || busy {
		t.Fatalf("claim-only HasLiveRoom = (%v, %v), want (false, nil)", busy, err)
	}

	// Errors propagate from both room and claim reads.
	claimErr := errors.New("claim store down")
	transitions.claimErr = claimErr
	if act, err := svc.ReadActivity(ctx, "owner", "hero"); act != nil || !errors.Is(err, claimErr) {
		t.Fatalf("claim error hidden: %+v %v", act, err)
	}
	if active, err := svc.HasPublicActivity(ctx, "hero"); active || !errors.Is(err, claimErr) {
		t.Fatalf("public claim error hidden: %v %v", active, err)
	}

	roomErr := errors.New("room store down")
	rooms.charRoomErr = roomErr
	if live, err := svc.LiveCharacterRoom(ctx, "hero"); live != nil || !errors.Is(err, roomErr) {
		t.Fatalf("live room error hidden: %+v %v", live, err)
	}
	if busy, err := svc.HasLiveRoom(ctx, "hero"); busy || !errors.Is(err, roomErr) {
		t.Fatalf("HasLiveRoom error hidden: %v %v", busy, err)
	}
	if act, err := svc.ReadActivity(ctx, "owner", "hero"); act != nil || !errors.Is(err, roomErr) {
		t.Fatalf("room error hidden: %+v %v", act, err)
	}
	if active, err := svc.HasPublicActivity(ctx, "hero"); active || !errors.Is(err, roomErr) {
		t.Fatalf("public room error hidden: %v %v", active, err)
	}
}
