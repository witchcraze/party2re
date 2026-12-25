package gvg_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/testutil/gvgtest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type gvgObservationRepoStub struct {
	*gvgtest.MemoryRoomRepository
	charRoomErr error
}

func (r *gvgObservationRepoStub) GetCharacterRoom(ctx context.Context, characterID string) (string, error) {
	if r.charRoomErr != nil {
		return "", r.charRoomErr
	}
	return r.MemoryRoomRepository.GetCharacterRoom(ctx, characterID)
}

func TestLiveCharacterRoomAndActivityRules(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	rooms := &gvgObservationRepoStub{MemoryRoomRepository: gvgtest.NewMemoryRoomRepository()}
	svc, err := gvg.NewService(rooms, &struct{ gvg.GuildRepository }{}, &struct{ gvg.CharacterRepository }{}, gvgtest.WithStubs(), gvg.WithTransactionProvider(txtest.Passthrough{}))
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

	for _, tc := range []struct {
		name      string
		leaderID  string
		wantRole  string
		wantActs  []string
		status    string
		wantMatch bool
	}{
		{"recruiting leader", "hero", playercontext.RoleLeader, []string{"gvg_leave", "player_inspect", "gvg_invite", "gvg_start", "place_say", "place_whisper", "place_screenshot", "gvg_kick"}, gvg.StatusRecruiting, true},
		{"recruiting member", "peer", playercontext.RoleMember, []string{"gvg_leave", "player_inspect", "gvg_invite", "gvg_start", "place_say", "place_whisper", "place_screenshot"}, gvg.StatusRecruiting, true},
		{"in progress member", "peer", playercontext.RoleMember, []string{"gvg_leave"}, "in_progress", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := gvgtest.NewMemoryRoomRepository()
			s, err := gvg.NewService(r, &struct{ gvg.GuildRepository }{}, &struct{ gvg.CharacterRepository }{}, gvgtest.WithStubs(), gvg.WithTransactionProvider(txtest.Passthrough{}))
			if err != nil {
				t.Fatal(err)
			}
			if err := r.SaveRoom(ctx, gvg.GvGRoom{
				ID: "gvg-1", Name: "GuildWar", TargetWins: 3, Status: tc.status, LeaderCharacterID: tc.leaderID, MaxMembers: 8,
			}, []gvg.GvGMember{
				{RoomID: "gvg-1", CharacterID: "hero", CharacterName: "Hero", GuildColor: "#FF3333"},
				{RoomID: "gvg-1", CharacterID: "peer", CharacterName: "Peer", GuildColor: "#33CCFF"},
			}); err != nil {
				t.Fatal(err)
			}
			live, err := s.LiveCharacterRoom(ctx, "hero")
			if err != nil || live == nil || live.Room.ID != "gvg-1" {
				t.Fatalf("LiveCharacterRoom = %+v %v", live, err)
			}
			if busy, err := s.HasLiveRoom(ctx, "hero"); err != nil || !busy {
				t.Fatalf("HasLiveRoom = (%v, %v), want (true, nil)", busy, err)
			}
			act, err := s.ReadActivity(ctx, "owner", "hero")
			if err != nil || act == nil {
				t.Fatalf("ReadActivity = %+v %v", act, err)
			}
			if act.Kind != "gvg" || act.ID != "gvg-1" || act.Role != tc.wantRole || act.Phase != tc.status || !slices.Equal(act.Actions, tc.wantActs) {
				t.Fatalf("got=%+v wantRole=%s wantActs=%v", act, tc.wantRole, tc.wantActs)
			}
			if tc.wantMatch && (act.MatchRoom == nil || act.MatchRoom.Name != "GuildWar" || act.MatchRoom.TargetWins != 3) {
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

	// Disbanded room is not live and not publicly active.
	if err := rooms.SaveRoom(ctx, gvg.GvGRoom{
		ID: "gone", Status: gvg.StatusDisbanded, MaxMembers: 8,
	}, []gvg.GvGMember{{RoomID: "gone", CharacterID: "hero"}}); err != nil {
		t.Fatal(err)
	}
	if live, err := svc.LiveCharacterRoom(ctx, "hero"); err != nil || live != nil {
		t.Fatalf("disbanded room counted as live: %+v %v", live, err)
	}
	if busy, err := svc.HasLiveRoom(ctx, "hero"); err != nil || busy {
		t.Fatalf("disbanded HasLiveRoom = (%v, %v), want (false, nil)", busy, err)
	}
	if active, err := svc.HasPublicActivity(ctx, "hero"); err != nil || active {
		t.Fatalf("disbanded public activity: %v %v", active, err)
	}
	if err := rooms.DeleteCharacterRoom(ctx, "hero", "gone"); err != nil {
		t.Fatal(err)
	}

	// Stale reverse mapping without membership exposes recovery_pending without counting as public activity.
	if err := rooms.SaveRoom(ctx, gvg.GvGRoom{
		ID: "stale", Status: gvg.StatusRecruiting, MaxMembers: 8,
	}, []gvg.GvGMember{{RoomID: "stale", CharacterID: "hero"}}); err != nil {
		t.Fatal(err)
	}
	if err := rooms.DeleteRoom(ctx, "stale"); err != nil {
		t.Fatal(err)
	}
	act, err := svc.ReadActivity(ctx, "owner", "hero")
	if err != nil || act == nil || act.ID != "stale" || act.Phase != playercontext.PhaseRecoveryPending || act.Role != playercontext.RoleMember || !slices.Equal(act.Actions, []string{"gvg_leave"}) {
		t.Fatalf("pending departure activity = %+v %v", act, err)
	}
	if active, err := svc.HasPublicActivity(ctx, "hero"); err != nil || active {
		t.Fatalf("pending departure public activity = %v %v", active, err)
	}
	if busy, err := svc.HasLiveRoom(ctx, "hero"); err != nil || busy {
		t.Fatalf("pending departure HasLiveRoom = (%v, %v), want (false, nil)", busy, err)
	}

	// Room read errors propagate everywhere.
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
