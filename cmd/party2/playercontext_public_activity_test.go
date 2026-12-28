package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/casino"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/casinotest"
	"github.com/witchcraze/party2re/internal/testutil/gvgtest"
	"github.com/witchcraze/party2re/internal/testutil/partytest"
	"github.com/witchcraze/party2re/internal/testutil/pvptest"
	"github.com/witchcraze/party2re/internal/testutil/runhosttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type normalPublicRunStoreStub struct {
	runhost.Store[adventure.NormalRun]
	active bool
	err    error
}

func (s *normalPublicRunStoreStub) FindActorRun(_ context.Context, actor string) (*adventure.NormalRun, error) {
	if actor != "hero" {
		return nil, errors.New("wrong public target")
	}
	if s.err != nil {
		return nil, s.err
	}
	if !s.active {
		return nil, nil
	}
	return &adventure.NormalRun{}, nil
}

func TestNewContextActivitiesPublicWiring(t *testing.T) {
	ctx := context.Background()
	chars := &casinoActivityCharStub{chars: map[string]corecharacter.Character{"hero": {ID: "hero", PlayerID: "owner"}}}
	accounts := &casinoActivityAccountStub{accounts: map[string]casino.Account{"hero": {CharacterID: "hero", Coins: 500}}}

	for _, tc := range []struct {
		name  string
		setup func(*normalPublicRunStoreStub, *partyWiringRepoStub, *pvptest.MemoryRoomRepository, *pvptest.MemoryTransitionRepository, *gvgtest.MemoryRoomRepository, *casinotest.MemoryRoomRepository)
		want  playercontext.PublicActivityKind
	}{
		{"idle", func(*normalPublicRunStoreStub, *partyWiringRepoStub, *pvptest.MemoryRoomRepository, *pvptest.MemoryTransitionRepository, *gvgtest.MemoryRoomRepository, *casinotest.MemoryRoomRepository) {
		}, playercontext.PublicActivityNone},
		{"run of any kind", func(nr *normalPublicRunStoreStub, _ *partyWiringRepoStub, _ *pvptest.MemoryRoomRepository, _ *pvptest.MemoryTransitionRepository, _ *gvgtest.MemoryRoomRepository, _ *casinotest.MemoryRoomRepository) {
			nr.active = true
		}, playercontext.PublicActivityQuest},
		{"party lobby", func(_ *normalPublicRunStoreStub, pr *partyWiringRepoStub, _ *pvptest.MemoryRoomRepository, _ *pvptest.MemoryTransitionRepository, _ *gvgtest.MemoryRoomRepository, _ *casinotest.MemoryRoomRepository) {
			pr.lobby = party.Party{ID: "p1", Status: party.StatusRecruiting}
			pr.members = []party.Member{{PartyID: "p1", CharacterID: "hero"}}
		}, playercontext.PublicActivityQuest},
		{"pvp room", func(_ *normalPublicRunStoreStub, _ *partyWiringRepoStub, pvr *pvptest.MemoryRoomRepository, _ *pvptest.MemoryTransitionRepository, _ *gvgtest.MemoryRoomRepository, _ *casinotest.MemoryRoomRepository) {
			_ = pvr.SaveRoom(ctx, pvp.ColosseumRoom{ID: "pv1", Status: pvp.StatusRecruiting, MaxMembers: 4}, []pvp.RoomMember{{RoomID: "pv1", CharacterID: "hero"}})
			_ = pvr.SetCharacterRoom(ctx, "hero", "pv1")
		}, playercontext.PublicActivityQuest},
		{"pvp claim after room loss", func(_ *normalPublicRunStoreStub, _ *partyWiringRepoStub, _ *pvptest.MemoryRoomRepository, pvt *pvptest.MemoryTransitionRepository, _ *gvgtest.MemoryRoomRepository, _ *casinotest.MemoryRoomRepository) {
			_ = pvt.CommitTransition(ctx, pvp.Transition{
				Version: 1, Kind: pvp.TransitionCreate, ActorID: "hero", AddedID: "hero",
				Detail: pvp.RoomDetail{Room: pvp.ColosseumRoom{ID: "pv2", Status: pvp.StatusRecruiting}},
			}, func(context.Context) error { return nil })
		}, playercontext.PublicActivityQuest},
		{"gvg room", func(_ *normalPublicRunStoreStub, _ *partyWiringRepoStub, _ *pvptest.MemoryRoomRepository, _ *pvptest.MemoryTransitionRepository, gvr *gvgtest.MemoryRoomRepository, _ *casinotest.MemoryRoomRepository) {
			_ = gvr.SaveRoom(ctx, gvg.GvGRoom{ID: "gv1", Status: gvg.StatusRecruiting, MaxMembers: 8}, []gvg.GvGMember{{RoomID: "gv1", CharacterID: "hero"}})
		}, playercontext.PublicActivityQuest},
		{"casino room", func(_ *normalPublicRunStoreStub, _ *partyWiringRepoStub, _ *pvptest.MemoryRoomRepository, _ *pvptest.MemoryTransitionRepository, _ *gvgtest.MemoryRoomRepository, cr *casinotest.MemoryRoomRepository) {
			_ = cr.CreateRoom(ctx, casino.Room{ID: "c1", Status: casino.RoomStatusWaiting, GameType: casino.GameTypeIndian, UpdatedAt: time.Now()}, casino.RoomMember{RoomID: "c1", CharacterID: "hero"})
		}, playercontext.PublicActivityHidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			normalStore := &normalPublicRunStoreStub{}
			normalSvc, err := adventure.NewNormalRunService(adventure.NormalRunConfig{
				Common: runhosttest.WithStubs(runhost.Common{
					Characters:  chars,
					Inventories: &struct{ runhost.Inventories }{},
					Builder:     &struct{ runhost.ActorBuilder }{},
					Settler:     &struct{ runhost.Settler }{},
					Penalty:     &struct{ runhost.Penalty }{},
					Clock:       adventure.RealClock{},
					Jobs:        struct{ job.DefinitionProvider }{},
					ExitEffects: func(context.Context, string) (*runhost.DeliveryOutcome, error) { return nil, nil },
				}),
				Store:     normalStore,
				OnceQuota: timer.NewOnceQuota(timertest.NewMemoryService()),
				History: &struct {
					adventure.Repository
					adventure.UnlockReader
				}{},
				Stages:   &adventure.StageCatalog{},
				Monsters: &adventure.MonsterCatalog{},
			})
			if err != nil {
				t.Fatal(err)
			}
			partyRepo := &partyWiringRepoStub{}
			partySvc, err := party.NewService(partyRepo, chars, partyStageStub{name: "s"}, adventure.CalculateExitFatigue, partytest.WithStubs(chars), party.WithTransactionProvider(txtest.Passthrough{}))
			if err != nil {
				t.Fatal(err)
			}
			pvpRooms := pvptest.NewMemoryRoomRepository()
			pvpTrans := pvptest.NewMemoryTransitionRepository()
			pvpSvc, err := pvp.NewService(pvpRooms, chars, pvptest.WithStubs(), pvp.WithTransitionRepository(pvpTrans), pvp.WithTransactionProvider(txtest.Passthrough{}))
			if err != nil {
				t.Fatal(err)
			}
			gvgRooms := gvgtest.NewMemoryRoomRepository()
			gvgSvc, err := gvg.NewService(gvgRooms, &struct{ gvg.GuildRepository }{}, chars, gvgtest.WithStubs(), gvg.WithTransactionProvider(txtest.Passthrough{}))
			if err != nil {
				t.Fatal(err)
			}
			casinoRooms := casinotest.NewMemoryRoomRepository()
			casinoSvc, err := casino.NewService(accounts, casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithRoomRepository(casinoRooms), casino.WithCharacterRepository(chars))
			if err != nil {
				t.Fatal(err)
			}

			tc.setup(normalStore, partyRepo, pvpRooms, pvpTrans, gvgRooms, casinoRooms)
			hub := newContextActivities(&cmbtServices{normal: normalSvc, party: partySvc, pvp: pvpSvc, gvg: gvgSvc}, &miscServices{casino: casinoSvc})
			if got, err := hub.PublicActivity(ctx, "hero"); err != nil || got != tc.want {
				t.Fatalf("got=%q want=%q err=%v", got, tc.want, err)
			}

			if tc.name == "run of any kind" {
				wantErr := errors.New("run store down")
				normalStore.err = wantErr
				if got, err := hub.PublicActivity(ctx, "hero"); got != playercontext.PublicActivityNone || !errors.Is(err, wantErr) {
					t.Fatalf("normal error: got=%q err=%v", got, err)
				}
			}
		})
	}
}
