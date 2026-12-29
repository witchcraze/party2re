package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	apihttp "github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/casino"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/casinotest"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
	"github.com/witchcraze/party2re/internal/testutil/gvgtest"
	"github.com/witchcraze/party2re/internal/testutil/partytest"
	"github.com/witchcraze/party2re/internal/testutil/pvptest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
	vk "github.com/witchcraze/party2re/internal/valkey"
)

type partyWiringRepoStub struct {
	party.Repository
	lobby   party.Party
	members []party.Member
	err     error
}

func (r *partyWiringRepoStub) GetActivePartyByCharacter(_ context.Context, actor string) (party.Party, party.Member, error) {
	if r.err != nil {
		return party.Party{}, party.Member{}, r.err
	}
	if r.lobby.ID == "" {
		return party.Party{}, party.Member{}, party.ErrNotFound
	}
	for _, m := range r.members {
		if m.CharacterID == actor {
			return r.lobby, m, nil
		}
	}
	return party.Party{}, party.Member{}, party.ErrNotFound
}

func (r *partyWiringRepoStub) GetParty(_ context.Context, id string) (party.Party, error) {
	if r.err != nil {
		return party.Party{}, r.err
	}
	if r.lobby.ID != id {
		return party.Party{}, party.ErrNotFound
	}
	return r.lobby, nil
}

func (r *partyWiringRepoStub) GetMembers(_ context.Context, id string) ([]party.Member, error) {
	if r.err != nil {
		return nil, r.err
	}
	if r.lobby.ID != id {
		return nil, party.ErrNotFound
	}
	return r.members, nil
}

type partyStageStub struct {
	party.StageProvider
	name string
}

func (s partyStageStub) FindLobbyStage(string) (party.LobbyStage, error) {
	return party.LobbyStage{ID: "s1", Name: s.name}, nil
}

type challengeStageStub struct {
	party.ChallengeStages
	name string
}

func (s challengeStageStub) FindChallengeStage(string) (party.ChallengeStage, error) {
	return party.ChallengeStage{Name: s.name}, nil
}

type dungeonStageStub struct {
	party.DungeonStages
	name       string
	roundLimit int
}

func (s dungeonStageStub) FindDungeonStage(string) (party.DungeonStage, error) {
	return party.DungeonStage{Name: s.name, InitialFloorName: s.name, InitialRoundLimit: s.roundLimit}, nil
}

func TestWaitingRoomSceneShowsMembersWithoutVerifier(t *testing.T) {
	heroRow := corebattle.LifetimeActor{HP: 30, MaxHP: 40, MP: 5, MaxMP: 6}
	peerRow := corebattle.LifetimeActor{HP: 10, MaxHP: 10}
	want := apihttp.MatchRoomView{RoomName: "secretwar", TargetWins: 2, Actors: []apihttp.RunActorView{
		{ID: "hero", Name: "Hero", TeamID: "#FF3333", HP: new(30), MaxHP: new(40), HPPercent: 75},
		{ID: "peer", Name: "Peer", TeamID: "#33CCFF", HP: new(10), MaxHP: new(10), HPPercent: 100, Leader: true},
	}, SelfVitality: &apihttp.RunVitalityView{HP: 30, MaxHP: 40, MP: 5, MaxMP: 6, Gems: []string{}}, KickTargets: []casino.KickTarget{{CharacterID: "peer", Name: "Peer"}}}
	for _, kind := range []string{"party-normal", "party-challenge", "party-dungeon", "pvp", "gvg"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			chars := &casinoActivityCharStub{chars: map[string]corecharacter.Character{"hero": {ID: "hero", PlayerID: "owner", Name: "Hero", Stats: corecharacter.Stats{HP: 30, MaxHP: 40}}}}
			partyRepo := &partyWiringRepoStub{}
			partySvc, err := party.NewService(partyRepo, chars, partyStageStub{name: "はじまりの森"}, adventure.CalculateExitFatigue,
				partytest.WithStubs(chars),
				party.WithChallengeStages(challengeStageStub{name: "怒羊牧場"}),
				party.WithDungeonStages(dungeonStageStub{name: "地下迷路", roundLimit: 20}),
				party.WithTransactionProvider(txtest.Passthrough{}),
			)
			if err != nil {
				t.Fatal(err)
			}
			pvpRooms := pvptest.NewMemoryRoomRepository()
			pvpSvc, err := pvp.NewService(pvpRooms, chars, pvptest.WithStubs(), pvp.WithTransitionRepository(pvptest.NewMemoryTransitionRepository()), pvp.WithTransactionProvider(txtest.Passthrough{}))
			if err != nil {
				t.Fatal(err)
			}
			gvgRooms := gvgtest.NewMemoryRoomRepository()
			gvgSvc, err := gvg.NewService(gvgRooms, &struct{ gvg.GuildRepository }{}, chars, gvgtest.WithStubs(txtest.Passthrough{}))
			if err != nil {
				t.Fatal(err)
			}
			activities := playercontext.ActivityHub{Sources: playercontext.ActivitySources{partySvc, pvpSvc, gvgSvc}}
			pc := contexttest.NewService(chars, depotGatewayObservation{}, timertest.NewMemoryService(), playercontext.WithActivities(activities.ReadOther), inTown())
			h := newStubGateway(t, depotGatewayPlayer{owner: "owner"}, gvgGatewayChars{chars: chars}, map[string]apihttp.Option{"playerContext": apihttp.WithPlayerContext(pc)})
			observe := func() (string, string, apihttp.ActivitySceneData) {
				t.Helper()
				req := httptest.NewRequest(http.MethodGet, "/api/v1/characters/hero/context", nil)
				req.Header.Set("Authorization", "Bearer session")
				rec := httptest.NewRecorder()
				h.Router().ServeHTTP(rec, req)
				var resp struct {
					Scene struct {
						Title string                    `json:"title"`
						Data  apihttp.ActivitySceneData `json:"data"`
					} `json:"scene"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || rec.Code != http.StatusOK {
					t.Fatalf("context: %d %v %s", rec.Code, err, rec.Body)
				}
				return rec.Body.String(), resp.Scene.Title, resp.Scene.Data
			}

			if body, _, data := observe(); data.Party != nil || data.PvP != nil || data.GvG != nil || strings.Contains(body, "secretwar") {
				t.Fatalf("non-member sees a room: %s", body)
			}
			wantView := want
			wantTitle := "secretwar(2先勝) 0回戦目"
			switch kind {
			case "party-normal", "party-challenge", "party-dungeon":
				var partyKind string
				switch kind {
				case "party-normal":
					wantTitle = "はじまりの森 0階"
				case "party-challenge":
					partyKind = party.KindChallenge
					wantTitle = "怒羊牧場 Lv.0"
				case "party-dungeon":
					partyKind = party.KindDungeon
					wantTitle = "地下迷路 限界ターン 0/20"
				}
				partyRepo.lobby = party.Party{ID: "room", Name: "secretwar", Kind: partyKind, StageID: "s1", Status: party.StatusRecruiting, LeaderCharacterID: "peer", PasswordHash: "verifier"}
				partyRepo.members = []party.Member{
					{PartyID: "room", CharacterID: "hero", CharacterName: "Hero", BattleActor: heroRow},
					{PartyID: "room", CharacterID: "peer", CharacterName: "Peer", IsLeader: true, BattleActor: peerRow},
				}
				wantView = apihttp.MatchRoomView{
					RoomName: "secretwar",
					Actors: []apihttp.RunActorView{
						{ID: "hero", Name: "Hero", TeamID: "allies", HP: new(30), MaxHP: new(40), HPPercent: 75},
						{ID: "peer", Name: "Peer", TeamID: "allies", HP: new(10), MaxHP: new(10), HPPercent: 100, Leader: true},
					},
					SelfVitality: &apihttp.RunVitalityView{HP: 30, MaxHP: 40, MP: 5, MaxMP: 6, Gems: []string{}},
					KickTargets:  []casino.KickTarget{{CharacterID: "peer", Name: "Peer"}},
				}
			case "pvp":
				if err := pvpRooms.SaveRoom(ctx, pvp.ColosseumRoom{
					ID: "room", Name: "secretwar", TargetWins: 2, Status: pvp.StatusRecruiting, LeaderCharacterID: "peer", PasswordHash: "verifier", MaxMembers: 4,
				}, []pvp.RoomMember{
					{RoomID: "room", CharacterID: "hero", CharacterName: "Hero", TeamColor: "#FF3333", BattleActor: heroRow},
					{RoomID: "room", CharacterID: "peer", CharacterName: "Peer", TeamColor: "#33CCFF", BattleActor: peerRow},
				}); err != nil {
					t.Fatal(err)
				}
				if err := pvpRooms.SetCharacterRoom(ctx, "hero", "room"); err != nil {
					t.Fatal(err)
				}
			case "gvg":
				if err := gvgRooms.SaveRoom(ctx, gvg.GvGRoom{
					ID: "room", Name: "secretwar", TargetWins: 2, Status: gvg.StatusRecruiting, LeaderCharacterID: "peer", PasswordHash: "verifier", MaxMembers: 8,
				}, []gvg.GvGMember{
					{RoomID: "room", CharacterID: "hero", CharacterName: "Hero", GuildColor: "#FF3333", BattleActor: heroRow},
					{RoomID: "room", CharacterID: "peer", CharacterName: "Peer", GuildColor: "#33CCFF", BattleActor: peerRow},
				}); err != nil {
					t.Fatal(err)
				}
			}
			body, title, data := observe()
			got := data.Party
			switch kind {
			case "pvp":
				got = data.PvP
			case "gvg":
				got = data.GvG
			}
			if got == nil || !reflect.DeepEqual(*got, wantView) || title != wantTitle || strings.Contains(body, "verifier") {
				t.Fatalf("member's room: title=%q want=%q body=%s", title, wantTitle, body)
			}
		})
	}
}

type casinoActivityAccountStub struct {
	casino.Repository
	accounts map[string]casino.Account
}

func (s *casinoActivityAccountStub) GetAccount(_ context.Context, charID string) (casino.Account, error) {
	return s.accounts[charID], nil
}

func (s *casinoActivityAccountStub) DeductBetAndCreditPayout(_ context.Context, charID string, bet, payout int64) (casino.Account, error) {
	acc := s.accounts[charID]
	acc.Coins = acc.Coins - bet + payout
	s.accounts[charID] = acc
	return acc, nil
}

func (s *casinoActivityAccountStub) DebitCardBet(ctx context.Context, charID string, bet int64) (casino.Account, error) {
	return s.DeductBetAndCreditPayout(ctx, charID, bet, 0)
}

type casinoActivityCharStub struct {
	casino.CharacterRepository
	chars map[string]corecharacter.Character
}

func (s *casinoActivityCharStub) FindByID(_ context.Context, charID string) (corecharacter.Character, error) {
	c, ok := s.chars[charID]
	if !ok {
		return corecharacter.Character{}, errors.New("character not found")
	}
	return c, nil
}

func (s *casinoActivityCharStub) FindByIDForUpdate(ctx context.Context, charID string) (corecharacter.Character, error) {
	return s.FindByID(ctx, charID)
}

func (s *casinoActivityCharStub) Update(_ context.Context, ch corecharacter.Character) error {
	s.chars[ch.ID] = ch
	return nil
}

func TestCasinoActivityReaderPreservesDiscoveryAcrossRoomRenewal(t *testing.T) {
	if os.Getenv("PARTY2_VALKEY_ADDR") == "" {
		t.Skip("PARTY2_VALKEY_ADDR is not configured")
	}
	client, err := vk.NewClientWithConfig(vk.ConfigFromEnvironment())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)

	ctx := context.Background()
	prefix := "act1091-" + id.New()[:8]
	leader := prefix + "-leader"
	peer := prefix + "-peer"
	spec := prefix + "-spec"

	chars := &casinoActivityCharStub{
		chars: map[string]corecharacter.Character{
			leader: {ID: leader, Name: "Leader", PlayerID: "owner-" + leader},
			peer:   {ID: peer, Name: "Peer", PlayerID: "owner-" + peer},
			spec:   {ID: spec, Name: "Spec", PlayerID: "owner-" + spec},
		},
	}
	accounts := &casinoActivityAccountStub{
		accounts: map[string]casino.Account{
			leader: {CharacterID: leader, Coins: 500},
			peer:   {CharacterID: peer, Coins: 500},
			spec:   {CharacterID: spec, Coins: 500},
		},
	}
	roomRepo, err := casino.NewValkeyRoomRepository(client, chars)
	if err != nil {
		t.Fatal(err)
	}
	casinoSvc, err := casino.NewService(accounts, casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithDepartureRepository(casinotest.NewMemoryDepartureRepository()), casino.WithRoomRepository(roomRepo), casino.WithCharacterRepository(chars))
	if err != nil {
		t.Fatal(err)
	}

	created, err := casinoSvc.CreateRoom(ctx, leader, casino.CreateRoomRequest{
		Name: "Act-" + prefix, GameType: casino.GameTypeIndian, Speed: casino.SpeedFast, MaxPlayers: 4, Rate: 10, AllowSpectators: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	roomID := created.Room.ID
	t.Cleanup(func() {
		bg := context.Background()
		keys := []string{casino.DefaultRoomKeyPrefix + roomID}
		for _, actor := range []string{leader, peer, spec} {
			keys = append(keys, casino.DefaultCharacterKeyPrefix+actor)
		}
		if err := client.Do(bg, client.B().Zrem().Key(casino.DefaultRoomsActiveIndexKey).Member(roomID).Build()).Error(); err != nil {
			t.Errorf("cleanup ZREM %s %s: %v", casino.DefaultRoomsActiveIndexKey, roomID, err)
		}
		for _, key := range keys {
			if err := client.Do(bg, client.B().Del().Key(key).Build()).Error(); err != nil {
				t.Errorf("cleanup DEL %s: %v", key, err)
			}
		}
	})

	if _, err := casinoSvc.JoinRoom(ctx, roomID, peer, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := casinoSvc.SpectateRoom(ctx, roomID, spec, ""); err != nil {
		t.Fatal(err)
	}

	// Shorten leader and spectator mappings to 60s, then let peer drive room renewal via UpdateMember.
	for _, actor := range []string{leader, peer, spec} {
		if err := client.Do(ctx, client.B().Expire().Key(casino.DefaultCharacterKeyPrefix+actor).Seconds(60).Build()).Error(); err != nil {
			t.Fatal(err)
		}
	}
	peerMem, err := roomRepo.GetMember(ctx, roomID, peer)
	if err != nil {
		t.Fatal(err)
	}
	peerMem.UpdatedAt = time.Now().UTC()
	if err := roomRepo.UpdateMember(ctx, *peerMem); err != nil {
		t.Fatal(err)
	}

	activities := playercontext.ActivityHub{Runs: runhost.Hosts{}.ObserveRun, Sources: playercontext.ActivitySources{casinoSvc}}

	for _, actor := range []string{leader, peer, spec} {
		charKey := casino.DefaultCharacterKeyPrefix + actor
		ttl, err := client.Do(ctx, client.B().Ttl().Key(charKey).Build()).AsInt64()
		if err != nil || ttl <= 60 {
			t.Fatalf("expected renewed TTL > 60 for %s, got %d err=%v", actor, ttl, err)
		}
		if err := client.Do(ctx, client.B().Expire().Key(charKey).Seconds(ttl-61).Build()).Error(); err != nil {
			t.Fatal(err)
		}
		facts, err := activities.ReadAll(ctx, "owner-"+actor, actor)
		if err != nil || len(facts) != 1 || facts[0].Kind != "casino" || facts[0].ID != roomID {
			t.Fatalf("activity for %s across original deadline: %+v err=%v", actor, facts, err)
		}
	}

	// Kick spectator and disband by leaving remaining members -> activity returns empty.
	if err := casinoSvc.KickMember(ctx, roomID, leader, spec); err != nil {
		t.Fatal(err)
	}
	if facts, err := activities.ReadAll(ctx, "owner-"+spec, spec); err != nil || len(facts) != 0 {
		t.Fatalf("kicked spectator activity: %+v err=%v", facts, err)
	}
	if _, err := casinoSvc.LeaveRoom(ctx, roomID, peer); err != nil {
		t.Fatal(err)
	}
	if _, err := casinoSvc.LeaveRoom(ctx, roomID, leader); err != nil {
		t.Fatal(err)
	}
	for _, actor := range []string{leader, peer} {
		if facts, err := activities.ReadAll(ctx, "owner-"+actor, actor); err != nil || len(facts) != 0 {
			t.Fatalf("post-disband activity(%s): %+v err=%v", actor, facts, err)
		}
	}

	// Unreadable blank mapping must return an error, not false idle.
	if err := client.Do(ctx, client.B().Set().Key(casino.DefaultCharacterKeyPrefix+leader).Value("").Ex(timer.DefaultIdleTimeout).Build()).Error(); err != nil {
		t.Fatal(err)
	}
	if facts, err := activities.ReadAll(ctx, "owner-"+leader, leader); facts != nil || !errors.Is(err, casino.ErrInvalidRoomMapping) {
		t.Fatalf("blank mapping should error, got facts=%+v err=%v", facts, err)
	}
}

type countingRunPort struct {
	apihttp.RunService
	obs   *runhost.Observation
	calls int
	err   error
}

func (p *countingRunPort) ObserveRun(_ context.Context, owner, actor string) (*runhost.Observation, error) {
	p.calls++
	if owner != "owner" || actor != "hero" {
		return nil, runhost.ErrForbidden
	}
	return p.obs, p.err
}

func TestContextActivityReadersShareRunObservation(t *testing.T) {
	ctx := context.Background()
	chars := &casinoActivityCharStub{chars: map[string]corecharacter.Character{
		"hero": {ID: "hero", PlayerID: "owner", Name: "Hero", Stats: corecharacter.Stats{HP: 50, MaxHP: 50}},
	}}
	runs := &countingRunPort{
		obs: &runhost.Observation{
			ActorRun: runhost.ActorRun{RunID: "run-1", Version: 7, Round: 3, LeaderID: "hero", Role: playercontext.RoleLeader},
			Choices: []runhost.OperationChoice{
				{Action: "attack", Name: "attack", Kind: runhost.OperationBattle, Submittable: true},
				{Action: "exit", Name: "exit", Kind: runhost.OperationRoom, Submittable: true},
			},
		},
	}
	activities := playercontext.ActivityHub{Runs: runs.ObserveRun}

	pc := contexttest.NewService(chars, depotGatewayObservation{}, timertest.NewMemoryService(), inTown(),
		playercontext.WithRunObserver(activities.ObserveRun),
		playercontext.WithActivities(activities.ReadOther),
	)
	h := newStubGateway(t, depotGatewayPlayer{owner: "owner"}, gvgGatewayChars{chars: chars}, map[string]apihttp.Option{
		"runs": apihttp.WithRunHosts(runs), "playerContext": apihttp.WithPlayerContext(pc),
	})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/characters/hero/context", nil)
	req.Header.Set("Authorization", "Bearer session")
	rec := httptest.NewRecorder()
	h.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || runs.calls != 1 {
		t.Fatalf("GET context: status=%d calls=%d body=%s", rec.Code, runs.calls, rec.Body.String())
	}
	var resp apihttp.PlayerContextResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(resp.Scene.Data)
	if err != nil {
		t.Fatal(err)
	}
	var scene apihttp.ActivitySceneData
	if err := json.Unmarshal(raw, &scene); err != nil {
		t.Fatal(err)
	}
	if scene.Run == nil || scene.Run.Version != 7 || scene.Run.Round != 3 {
		t.Fatalf("unexpected run scene: %+v", scene.Run)
	}

	if kinds, err := activities.ActivityKinds(ctx, "owner", "hero"); err != nil || !slices.Equal(kinds, []string{"adventure"}) {
		t.Fatalf("ActivityKinds=%v err=%v", kinds, err)
	}
	runs.err = errors.New("run reader down")
	if _, err := activities.ActivityKinds(ctx, "owner", "hero"); !errors.Is(err, runs.err) {
		t.Fatalf("ActivityKinds error not propagated: %v", err)
	}
}
