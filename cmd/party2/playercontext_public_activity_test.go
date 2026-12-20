package main

import (
	"context"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/casino"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/testutil/casinotest"
	"github.com/witchcraze/party2re/internal/testutil/gvgtest"
	"github.com/witchcraze/party2re/internal/testutil/pvptest"
)

func TestNewContextActivitiesPublicWiring(t *testing.T) {
	ctx := context.Background()
	chars := &casinoActivityCharStub{chars: map[string]corecharacter.Character{"hero": {ID: "hero", PlayerID: "owner"}}}
	accounts := &casinoActivityAccountStub{accounts: map[string]casino.Account{"hero": {CharacterID: "hero", Coins: 500}}}

	for _, tc := range []struct {
		name   string
		setup  func(*partyWiringRepoStub, *pvptest.MemoryRoomRepository, *pvptest.MemoryTransitionRepository, *gvgtest.MemoryRoomRepository, *casinotest.MemoryRoomRepository)
		active bool
	}{
		{"idle", func(*partyWiringRepoStub, *pvptest.MemoryRoomRepository, *pvptest.MemoryTransitionRepository, *gvgtest.MemoryRoomRepository, *casinotest.MemoryRoomRepository) {
		}, false},
		{"party lobby", func(pr *partyWiringRepoStub, _ *pvptest.MemoryRoomRepository, _ *pvptest.MemoryTransitionRepository, _ *gvgtest.MemoryRoomRepository, _ *casinotest.MemoryRoomRepository) {
			pr.lobby = party.Party{ID: "p1", Status: party.StatusRecruiting}
			pr.members = []party.Member{{PartyID: "p1", CharacterID: "hero"}}
		}, true},
		{"pvp room", func(_ *partyWiringRepoStub, pvr *pvptest.MemoryRoomRepository, _ *pvptest.MemoryTransitionRepository, _ *gvgtest.MemoryRoomRepository, _ *casinotest.MemoryRoomRepository) {
			_ = pvr.SaveRoom(ctx, pvp.ColosseumRoom{ID: "pv1", Status: pvp.StatusRecruiting, MaxMembers: 4}, []pvp.RoomMember{{RoomID: "pv1", CharacterID: "hero"}})
			_ = pvr.SetCharacterRoom(ctx, "hero", "pv1")
		}, true},
		{"pvp claim after room loss", func(_ *partyWiringRepoStub, _ *pvptest.MemoryRoomRepository, pvt *pvptest.MemoryTransitionRepository, _ *gvgtest.MemoryRoomRepository, _ *casinotest.MemoryRoomRepository) {
			_ = pvt.CommitTransition(ctx, pvp.Transition{
				Version: 1, Kind: "create", ActorID: "hero", AddedID: "hero",
				Detail: pvp.RoomDetail{Room: pvp.ColosseumRoom{ID: "pv2", Status: pvp.StatusRecruiting}},
			}, func(context.Context) error { return nil })
		}, true},
		{"gvg room", func(_ *partyWiringRepoStub, _ *pvptest.MemoryRoomRepository, _ *pvptest.MemoryTransitionRepository, gvr *gvgtest.MemoryRoomRepository, _ *casinotest.MemoryRoomRepository) {
			_ = gvr.SaveRoom(ctx, gvg.GvGRoom{ID: "gv1", Status: gvg.StatusRecruiting, MaxMembers: 8}, []gvg.GvGMember{{RoomID: "gv1", CharacterID: "hero"}})
		}, true},
		{"casino room", func(_ *partyWiringRepoStub, _ *pvptest.MemoryRoomRepository, _ *pvptest.MemoryTransitionRepository, _ *gvgtest.MemoryRoomRepository, cr *casinotest.MemoryRoomRepository) {
			_ = cr.CreateRoom(ctx, casino.Room{ID: "c1", Status: casino.RoomStatusWaiting, GameType: casino.GameTypeIndian, UpdatedAt: time.Now()}, casino.RoomMember{RoomID: "c1", CharacterID: "hero"})
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			partyRepo := &partyWiringRepoStub{}
			partySvc, err := party.NewService(partyRepo, chars, partyStageStub{name: "s"}, adventure.CalculateExitFatigue)
			if err != nil {
				t.Fatal(err)
			}
			pvpRooms := pvptest.NewMemoryRoomRepository()
			pvpTrans := pvptest.NewMemoryTransitionRepository()
			pvpSvc, err := pvp.NewService(pvpRooms, chars, pvp.WithTransitionRepository(pvpTrans))
			if err != nil {
				t.Fatal(err)
			}
			gvgRooms := gvgtest.NewMemoryRoomRepository()
			gvgSvc, err := gvg.NewService(gvgRooms, &struct{ gvg.GuildRepository }{}, chars)
			if err != nil {
				t.Fatal(err)
			}
			casinoRooms := casinotest.NewMemoryRoomRepository()
			casinoSvc, err := casino.NewService(accounts, casino.WithRoomRepository(casinoRooms), casino.WithCharacterRepository(chars))
			if err != nil {
				t.Fatal(err)
			}

			tc.setup(partyRepo, pvpRooms, pvpTrans, gvgRooms, casinoRooms)
			hub := newContextActivities(&cmbtServices{party: partySvc, pvp: pvpSvc, gvg: gvgSvc}, &miscServices{casino: casinoSvc})
			if active, err := hub.HasPublicActivity(ctx, "hero"); err != nil || active != tc.active {
				t.Fatalf("active=%v err=%v", active, err)
			}
		})
	}
}
