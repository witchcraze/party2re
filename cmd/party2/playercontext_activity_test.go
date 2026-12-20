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

	apihttp "github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/casino"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/casinotest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
	vk "github.com/witchcraze/party2re/internal/valkey"
)

type activityFixtures struct {
	party      party.Party
	member     party.Member
	waiting    *runhost.WaitingRoom
	waitingErr error
	casino     *casino.RoomView
	err        error
}

func (f *activityFixtures) GetActiveParty(context.Context, string) (party.Party, party.Member, error) {
	if f.err != nil {
		return party.Party{}, party.Member{}, f.err
	}
	if f.party.ID == "" {
		return party.Party{}, party.Member{}, party.ErrNotFound
	}
	return f.party, f.member, nil
}

func (f *activityFixtures) WaitingRoom(context.Context, string) (*runhost.WaitingRoom, error) {
	if f.waitingErr != nil {
		return nil, f.waitingErr
	}
	return f.waiting, nil
}
func (f *activityFixtures) GetCharacterRoomView(_ context.Context, owner, actor string) (*casino.RoomView, error) {
	if owner != "owner" || actor != "hero" {
		return nil, casino.ErrRoomViewForbidden
	}
	return f.casino, f.err
}

func (f *activityFixtures) HasCharacterRoom(context.Context, string) (bool, error) {
	return f.casino != nil, f.err
}

func (f *activityFixtures) GetAccount(_ context.Context, id string) (casino.Account, error) {
	return casino.Account{CharacterID: id, Coins: 1000}, f.err
}

type pvpActivityFixture struct {
	room     pvp.RoomDetail
	err      error
	claim    string
	claimErr error
}

func (f *pvpActivityFixture) GetCharacterClaim(context.Context, string) (string, error) {
	return f.claim, f.claimErr
}

func (f *pvpActivityFixture) GetCharacterRoom(context.Context, string) (pvp.RoomDetail, error) {
	if f.err != nil {
		return pvp.RoomDetail{}, f.err
	}
	if f.room.Room.ID == "" {
		return pvp.RoomDetail{}, pvp.ErrRoomNotFound
	}
	return f.room, nil
}

type gvgActivityFixture struct {
	room    gvg.RoomDetail
	err     error
	pending string
}

func (f *gvgActivityFixture) PendingDepartureRoom(context.Context, string) (string, error) {
	return f.pending, nil
}

func (f *gvgActivityFixture) GetCharacterRoom(context.Context, string) (gvg.RoomDetail, error) {
	if f.err != nil {
		return gvg.RoomDetail{}, f.err
	}
	if f.room.Room.ID == "" {
		return gvg.RoomDetail{}, gvg.ErrRoomNotFound
	}
	return f.room, nil
}

func TestPvPClaimWithoutLiveRoomIsNotIdle(t *testing.T) {
	f, pv, gv := &activityFixtures{}, &pvpActivityFixture{claim: "lost-room"}, &gvgActivityFixture{}
	r := contextActivityReaders{party: f, pvp: pv, gvg: gv, casino: f}
	ctx := context.Background()
	facts, err := r.read(ctx, "owner", "hero")
	if err != nil || len(facts) != 1 || facts[0].Kind != "pvp" || facts[0].ID != "lost-room" || facts[0].Phase != "recovery_pending" || !slices.Equal(facts[0].Actions, []string{"pvp_leave"}) {
		t.Fatalf("unpublished claim: %+v %v", facts, err)
	}
	if kinds, err := r.ActivityKinds(ctx, "owner", "hero"); err != nil || !slices.Equal(kinds, []string{"pvp"}) {
		t.Fatalf("rescue kinds: %v %v", kinds, err)
	}
	pv.room = pvp.RoomDetail{Room: pvp.ColosseumRoom{ID: "lost-room", Status: pvp.StatusRecruiting}, Members: []pvp.RoomMember{{CharacterID: "hero"}}}
	if facts, err := r.read(ctx, "owner", "hero"); err != nil || len(facts) != 1 || facts[0].Phase != pvp.StatusRecruiting {
		t.Fatalf("published room duplicated by claim: %+v %v", facts, err)
	}
	pv.room, pv.claimErr = pvp.RoomDetail{}, errors.New("claim store down")
	if _, err := r.read(ctx, "owner", "hero"); !errors.Is(err, pv.claimErr) {
		t.Fatalf("claim failure hidden: %v", err)
	}
	if _, err := r.ActivityKinds(ctx, "owner", "hero"); !errors.Is(err, pv.claimErr) {
		t.Fatalf("rescue claim failure hidden: %v", err)
	}
}

func TestFeatureActivityComposition(t *testing.T) {
	f, pv, gv := &activityFixtures{}, &pvpActivityFixture{}, &gvgActivityFixture{}
	r := contextActivityReaders{party: f, pvp: pv, gvg: gv, casino: f}
	ctx := context.Background()
	if facts, err := r.read(ctx, "owner", "hero"); err != nil || facts == nil || len(facts) != 0 {
		t.Fatalf("empty: %v %v", facts, err)
	}
	f.party, f.member = party.Party{ID: "party", Status: party.StatusRecruiting, LeaderCharacterID: "hero"}, party.Member{PartyID: "party", CharacterID: "hero", IsLeader: true}
	pv.room = pvp.RoomDetail{Room: pvp.ColosseumRoom{ID: "pvp", Status: pvp.StatusRecruiting, LeaderCharacterID: "hero"}, Members: []pvp.RoomMember{{CharacterID: "hero"}}}
	gv.room = gvg.RoomDetail{Room: gvg.GvGRoom{ID: "gvg", Status: gvg.StatusRecruiting, LeaderCharacterID: "hero"}, Members: []gvg.GvGMember{{CharacterID: "hero"}}}
	f.casino = &casino.RoomView{Room: casino.RoomObservation{RoomSummary: casino.RoomSummary{ID: "casino", Status: casino.RoomStatusInProgress, GameType: casino.GameTypeIndian}, Round: 6}, Members: []casino.MemberObservation{{CharacterID: "hero", IsSpectator: true}}}
	facts, err := r.read(ctx, "owner", "hero")
	if err != nil || len(facts) != 4 {
		t.Fatalf("all facts: %+v %v", facts, err)
	}
	for i, want := range [][]string{{"party_leave", "party_invite", "place_say", "place_whisper", "place_screenshot", "party_start", "party_kick"}, {"pvp_leave", "pvp_team", "player_inspect", "pvp_invite", "pvp_start", "place_say", "place_whisper", "place_screenshot", "pvp_kick"}, {"gvg_leave", "player_inspect", "gvg_invite", "gvg_start", "place_say", "place_whisper", "place_screenshot", "gvg_kick"}, {"casino_room_leave", "place_say", "place_screenshot"}} {
		if !slices.Equal(facts[i].Actions, want) {
			t.Fatalf("%s actions=%v want=%v", facts[i].Kind, facts[i].Actions, want)
		}
	}
	before := *f.casino
	for _, tc := range []struct {
		spectator bool
		action    casino.MemberAction
		game      casino.GameType
		want      bool
	}{
		{true, "", casino.GameTypeIndian, false}, {false, "", casino.GameTypeIndian, true}, {false, "call", casino.GameTypeIndian, false}, {false, "high", casino.GameTypeHighLow, false}, {false, "", casino.GameTypeHighLow, true}, {false, "★", casino.GameTypeDoppel, true},
	} {
		f.casino.Members = []casino.MemberObservation{{CharacterID: "hero", IsSpectator: tc.spectator, Action: tc.action}}
		f.casino.Room.GameType = tc.game
		if tc.game == casino.GameTypeDoppel {
			f.casino.Room.StartingPlayerCount = 2
		} else {
			f.casino.Room.StartingPlayerCount = 0
		}
		got, err := r.read(ctx, "owner", "hero")
		if err != nil || slices.Contains(got[3].Actions, "casino_room_action") != tc.want {
			t.Fatalf("turn %+v: %+v %v", tc, got, err)
		}
	}
	*f.casino = before
	for _, stage := range []string{"party", "party-waiting", "pvp", "gvg", "casino"} {
		t.Run(stage+" failure", func(t *testing.T) {
			f2, pv2, gv2 := &activityFixtures{}, &pvpActivityFixture{}, &gvgActivityFixture{}
			r2 := contextActivityReaders{party: f2, pvp: pv2, gvg: gv2, casino: f2}
			failure := errors.New(stage + " failure")
			switch stage {
			case "party":
				f2.err = failure
			case "party-waiting":
				f2.party, f2.member = party.Party{ID: "party", Status: party.StatusRecruiting}, party.Member{PartyID: "party", CharacterID: "hero"}
				f2.waitingErr = failure
			case "pvp":
				pv2.err = failure
			case "gvg":
				gv2.err = failure
			case "casino":
				r2.casino = &activityFixtures{err: failure}
			}
			if got, err := r2.read(ctx, "owner", "hero"); got != nil || !errors.Is(err, failure) {
				t.Fatalf("partial/hidden failure: %+v %v", got, err)
			}
		})
	}
	for _, stage := range []string{"party", "pvp", "gvg", "casino"} {
		t.Run(stage+" identity", func(t *testing.T) {
			f2, pv2, gv2 := &activityFixtures{}, &pvpActivityFixture{}, &gvgActivityFixture{}
			r2 := contextActivityReaders{party: f2, pvp: pv2, gvg: gv2, casino: f2}
			switch stage {
			case "party":
				f2.party = party.Party{ID: "party"}
				f2.member = party.Member{CharacterID: "other"}
			case "pvp":
				pv2.room.Room.ID = "pvp"
			case "gvg":
				gv2.room.Room.ID = "gvg"
			case "casino":
				f2.casino = &casino.RoomView{}
			}
			if got, err := r2.read(ctx, "owner", "hero"); got != nil || err == nil {
				t.Fatalf("unowned source: %+v %v", got, err)
			}
		})
	}
}

func TestActivityRoleAndPhaseControls(t *testing.T) {
	for _, tc := range []struct {
		kind, phase, role string
		round             int
		want              []string
	}{
		{"party", party.StatusRecruiting, "leader", 0, []string{"party_leave", "party_invite", "place_say", "place_whisper", "place_screenshot", "party_start", "party_kick"}},
		{"party", party.StatusRecruiting, "member", 0, []string{"party_leave", "party_invite", "place_say", "place_whisper", "place_screenshot"}},
		{"challenge-room", party.StatusRecruiting, "leader", 0, []string{"party_leave", "party_invite", "place_say", "place_whisper", "place_screenshot", "challenge_party_start", "party_kick"}},
		{"dungeon-room", party.StatusRecruiting, "leader", 0, []string{"party_leave", "party_invite", "place_say", "place_whisper", "place_screenshot", "dungeon_party_start", "party_kick"}},
		{"dungeon-room", party.StatusRecruiting, "member", 0, []string{"party_leave", "party_invite", "place_say", "place_whisper", "place_screenshot"}},
		{"party", "in_progress", "member", 0, []string{"party_leave"}},
		{"pvp", pvp.StatusRecruiting, "leader", 0, []string{"pvp_leave", "pvp_team", "player_inspect", "pvp_invite", "pvp_start", "place_say", "place_whisper", "place_screenshot", "pvp_kick"}},
		{"pvp", pvp.StatusRecruiting, "member", 0, []string{"pvp_leave", "pvp_team", "player_inspect", "pvp_invite", "pvp_start", "place_say", "place_whisper", "place_screenshot"}},
		{"gvg", gvg.StatusRecruiting, "leader", 0, []string{"gvg_leave", "player_inspect", "gvg_invite", "gvg_start", "place_say", "place_whisper", "place_screenshot", "gvg_kick"}},
		{"gvg", gvg.StatusRecruiting, "member", 0, []string{"gvg_leave", "player_inspect", "gvg_invite", "gvg_start", "place_say", "place_whisper", "place_screenshot"}},
		{"casino", string(casino.RoomStatusWaiting), "leader", 0, []string{"casino_room_leave", "place_say", "place_screenshot", "casino_room_start", "casino_room_kick", "casino_room_invite"}},
		{"casino", string(casino.RoomStatusWaiting), "member", 0, []string{"casino_room_leave", "place_say", "place_screenshot", "casino_room_invite"}},
		{"casino", string(casino.RoomStatusWaiting), "spectator", 0, []string{"casino_room_leave", "place_say", "place_screenshot"}},
		{"casino", string(casino.RoomStatusInProgress), "member", 1, []string{"casino_room_leave", "place_say", "place_screenshot", "casino_room_action"}},
	} {
		t.Run(tc.kind+"/"+tc.phase+"/"+tc.role, func(t *testing.T) {
			f, pv, gv := &activityFixtures{}, &pvpActivityFixture{}, &gvgActivityFixture{}
			r := contextActivityReaders{party: f, pvp: pv, gvg: gv, casino: f}
			leader := "other"
			if tc.role == "leader" {
				leader = "hero"
			}
			switch tc.kind {
			case "party", "challenge-room", "dungeon-room":
				f.party = party.Party{ID: "party", Status: tc.phase, LeaderCharacterID: leader}
				switch tc.kind {
				case "challenge-room":
					f.party.Kind = party.KindChallenge
				case "dungeon-room":
					f.party.Kind = party.KindDungeon
				}
				f.member = party.Member{PartyID: "party", CharacterID: "hero", IsLeader: tc.role == "leader"}
			case "pvp":
				pv.room = pvp.RoomDetail{Room: pvp.ColosseumRoom{ID: "pvp", Status: tc.phase, Round: tc.round, LeaderCharacterID: leader}, Members: []pvp.RoomMember{{CharacterID: "hero"}}}
			case "gvg":
				gv.room = gvg.RoomDetail{Room: gvg.GvGRoom{ID: "gvg", Status: tc.phase, Round: tc.round, LeaderCharacterID: leader}, Members: []gvg.GvGMember{{CharacterID: "hero"}}}
			case "casino":
				f.casino = &casino.RoomView{Room: casino.RoomObservation{RoomSummary: casino.RoomSummary{ID: "casino", Status: casino.RoomStatus(tc.phase), GameType: casino.GameTypeIndian}, Round: tc.round, LeaderCharacterID: leader}, Members: []casino.MemberObservation{{CharacterID: "hero", IsSpectator: tc.role == "spectator"}}}
			}
			got, err := r.read(context.Background(), "owner", "hero")
			if err != nil || len(got) != 1 || got[0].Role != tc.role || !slices.Equal(got[0].Actions, tc.want) {
				t.Fatalf("role/phase: %+v %v want=%v", got, err, tc.want)
			}
		})
	}
}

func TestWaitingRoomSceneShowsMembersWithoutVerifier(t *testing.T) {
	mp, maxMP := 5, 6
	want := apihttp.MatchRoomView{RoomName: "secretwar", TargetWins: 2, Actors: []apihttp.RunActorView{
		{ID: "hero", Name: "Hero", TeamID: "#FF3333", HP: new(30), MaxHP: new(40), HPPercent: 75},
		{ID: "peer", Name: "Peer", TeamID: "#33CCFF", HP: new(10), MaxHP: new(10), HPPercent: 100, Leader: true},
	}, SelfVitality: &apihttp.RunVitalityView{HP: 30, MaxHP: 40, MP: &mp, MaxMP: &maxMP}, KickTargets: []casino.KickTarget{{CharacterID: "peer", Name: "Peer"}}}
	for _, kind := range []string{"party-normal", "party-challenge", "party-dungeon", "pvp", "gvg"} {
		t.Run(kind, func(t *testing.T) {
			f, pv, gv := &activityFixtures{}, &pvpActivityFixture{}, &gvgActivityFixture{}
			readers := contextActivityReaders{party: f, pvp: pv, gvg: gv, casino: f}
			chars := &casinoActivityCharStub{chars: map[string]corecharacter.Character{"hero": {ID: "hero", PlayerID: "owner", Name: "Hero", Stats: corecharacter.Stats{HP: 30, MaxHP: 40}}}}
			pc := playercontext.NewService(chars, depotGatewayObservation{}, timertest.NewMemoryService(), playercontext.WithActivities(readers.readOther))
			h, err := apihttp.NewHandler(depotGatewayPlayer{owner: "owner"}, gvgGatewayChars{chars: chars}, &struct{ apihttp.AdventureService }{}, &struct{ apihttp.ShopService }{}, apihttp.WithPlayerContext(pc))
			if err != nil {
				t.Fatal(err)
			}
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
				var header party.WaitingRoomHeader
				switch kind {
				case "party-normal":
					header = party.WaitingRoomHeader{Kind: "normal", StageName: "はじまりの森"}
					wantTitle = "はじまりの森 0階"
				case "party-challenge":
					partyKind = party.KindChallenge
					header = party.WaitingRoomHeader{Kind: party.KindChallenge, StageName: "怒羊牧場"}
					wantTitle = "怒羊牧場 Lv.0"
				case "party-dungeon":
					partyKind = party.KindDungeon
					header = party.WaitingRoomHeader{Kind: party.KindDungeon, StageName: "地下迷路", RoundLimit: 20}
					wantTitle = "地下迷路 限界ターン 0/20"
				}
				f.party = party.Party{ID: "room", Name: "secretwar", Kind: partyKind, Status: party.StatusRecruiting, LeaderCharacterID: "peer", PasswordHash: "verifier"}
				f.member = party.Member{PartyID: "room", CharacterID: "hero"}
				f.waiting = &runhost.WaitingRoom{
					Spectation: runhost.Spectation{
						Name: "secretwar",
						Actors: []runhost.ObservedActor{
							{ID: "hero", Name: "Hero", TeamID: "allies", HP: 30, MaxHP: 40, MP: &mp, MaxMP: &maxMP},
							{ID: "peer", Name: "Peer", TeamID: "allies", HP: 10, MaxHP: 10, Leader: true},
						},
						Room: header,
					},
					PasswordHash: "verifier",
				}
				wantView = apihttp.MatchRoomView{
					RoomName: "secretwar",
					Actors: []apihttp.RunActorView{
						{ID: "hero", Name: "Hero", TeamID: "allies", HP: new(30), MaxHP: new(40), HPPercent: 75},
						{ID: "peer", Name: "Peer", TeamID: "allies", HP: new(10), MaxHP: new(10), HPPercent: 100, Leader: true},
					},
					SelfVitality: &apihttp.RunVitalityView{HP: 30, MaxHP: 40, MP: &mp, MaxMP: &maxMP},
					KickTargets:  []casino.KickTarget{{CharacterID: "peer", Name: "Peer"}},
				}
			case "pvp":
				pv.room = pvp.RoomDetail{
					Room: pvp.ColosseumRoom{ID: "room", Name: "secretwar", TargetWins: 2, Status: pvp.StatusRecruiting, LeaderCharacterID: "peer", PasswordHash: "verifier"},
					Members: []pvp.RoomMember{
						{CharacterID: "hero", CharacterName: "Hero", TeamColor: "#FF3333", HP: 30, MaxHP: 40, MP: &mp, MaxMP: &maxMP},
						{CharacterID: "peer", CharacterName: "Peer", TeamColor: "#33CCFF", HP: 10, MaxHP: 10},
					},
				}
			case "gvg":
				gv.room = gvg.RoomDetail{
					Room: gvg.GvGRoom{ID: "room", Name: "secretwar", TargetWins: 2, Status: gvg.StatusRecruiting, LeaderCharacterID: "peer", PasswordHash: "verifier"},
					Members: []gvg.GvGMember{
						{CharacterID: "hero", CharacterName: "Hero", GuildColor: "#FF3333", HP: 30, MaxHP: 40, MP: &mp, MaxMP: &maxMP},
						{CharacterID: "peer", CharacterName: "Peer", GuildColor: "#33CCFF", HP: 10, MaxHP: 10},
					},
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
	roomRepo, err := casino.NewValkeyRoomRepository(client, casino.WithValkeyCharacterRepository(chars))
	if err != nil {
		t.Fatal(err)
	}
	casinoSvc, err := casino.NewService(accounts, casino.WithDepartureRepository(casinotest.NewMemoryDepartureRepository()), casino.WithRoomRepository(roomRepo), casino.WithCharacterRepository(chars))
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

	f, pv, gv := &activityFixtures{}, &pvpActivityFixture{}, &gvgActivityFixture{}
	readers := contextActivityReaders{party: f, pvp: pv, gvg: gv, casino: casinoSvc}

	for _, actor := range []string{leader, peer, spec} {
		charKey := casino.DefaultCharacterKeyPrefix + actor
		ttl, err := client.Do(ctx, client.B().Ttl().Key(charKey).Build()).AsInt64()
		if err != nil || ttl <= 60 {
			t.Fatalf("expected renewed TTL > 60 for %s, got %d err=%v", actor, ttl, err)
		}
		if err := client.Do(ctx, client.B().Expire().Key(charKey).Seconds(ttl-61).Build()).Error(); err != nil {
			t.Fatal(err)
		}
		facts, err := readers.read(ctx, "owner-"+actor, actor)
		if err != nil || len(facts) != 1 || facts[0].Kind != "casino" || facts[0].ID != roomID {
			t.Fatalf("activity for %s across original deadline: %+v err=%v", actor, facts, err)
		}
	}

	// Kick spectator and disband by leaving remaining members -> activity returns empty.
	if _, err := casinoSvc.KickMember(ctx, roomID, leader, spec); err != nil {
		t.Fatal(err)
	}
	if facts, err := readers.read(ctx, "owner-"+spec, spec); err != nil || len(facts) != 0 {
		t.Fatalf("kicked spectator activity: %+v err=%v", facts, err)
	}
	if _, err := casinoSvc.LeaveRoom(ctx, roomID, peer); err != nil {
		t.Fatal(err)
	}
	if _, err := casinoSvc.LeaveRoom(ctx, roomID, leader); err != nil {
		t.Fatal(err)
	}
	for _, actor := range []string{leader, peer} {
		if facts, err := readers.read(ctx, "owner-"+actor, actor); err != nil || len(facts) != 0 {
			t.Fatalf("post-disband activity(%s): %+v err=%v", actor, facts, err)
		}
	}

	// Unreadable blank mapping must return an error, not false idle.
	if err := client.Do(ctx, client.B().Set().Key(casino.DefaultCharacterKeyPrefix+leader).Value("").Ex(casino.DefaultLobbyTTL).Build()).Error(); err != nil {
		t.Fatal(err)
	}
	if facts, err := readers.read(ctx, "owner-"+leader, leader); facts != nil || !errors.Is(err, casino.ErrInvalidRoomMapping) {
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
			ActorRun: runhost.ActorRun{RunID: "run-1", Version: 7, Round: 3, LeaderID: "hero", Role: "leader"},
			Choices: []runhost.OperationChoice{
				{Action: "attack", Name: "attack", Kind: runhost.OperationBattle, Submittable: true},
				{Action: "exit", Name: "exit", Kind: runhost.OperationRoom, Submittable: true},
			},
		},
	}
	f, pv, gv := &activityFixtures{}, &pvpActivityFixture{}, &gvgActivityFixture{}
	readers := contextActivityReaders{runs: runs, party: f, pvp: pv, gvg: gv, casino: f}

	pc := playercontext.NewService(chars, depotGatewayObservation{}, timertest.NewMemoryService(),
		playercontext.WithRunObserver(readers.observeRun),
		playercontext.WithActivities(readers.readOther),
	)
	h, err := apihttp.NewHandler(depotGatewayPlayer{owner: "owner"}, gvgGatewayChars{chars: chars},
		&struct{ apihttp.AdventureService }{}, &struct{ apihttp.ShopService }{},
		apihttp.WithRunHosts(runs), apihttp.WithPlayerContext(pc),
	)
	if err != nil {
		t.Fatal(err)
	}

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

	if kinds, err := readers.ActivityKinds(ctx, "owner", "hero"); err != nil || !slices.Equal(kinds, []string{"adventure"}) {
		t.Fatalf("ActivityKinds=%v err=%v", kinds, err)
	}
	runs.err = errors.New("run reader down")
	if _, err := readers.ActivityKinds(ctx, "owner", "hero"); !errors.Is(err, runs.err) {
		t.Fatalf("ActivityKinds error not propagated: %v", err)
	}
}
