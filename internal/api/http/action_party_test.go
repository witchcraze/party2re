package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/pagination"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
	"github.com/witchcraze/party2re/internal/testutil/partytest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type partyLobbyStub struct {
	calls    []string
	err      error
	leaveRes party.LeaveResult
	parties  []party.PartySummary
	created  party.PartyDetail
}

func (s *partyLobbyStub) CreateParty(_ context.Context, leader string, req party.CreatePartyRequest) (party.PartyDetail, error) {
	call := fmt.Sprintf("create/%s/%s/%s/%d/%d/%s/%s", leader, req.Name, req.StageID, req.Speed, req.MaxMembers, req.NeedJoin, req.Password)
	if req.Kind != "" {
		call += "/" + req.Kind
	}
	if req.Mode != "" {
		call += "/" + req.Mode
	}
	if !req.AllowSpectators {
		call += "/no-visitors"
	}
	s.calls = append(s.calls, call)
	if s.created.Party.ID != "" {
		return s.created, s.err
	}
	return party.PartyDetail{Party: party.Party{ID: "new"}, Members: []party.Member{}}, s.err
}

func (s *partyLobbyStub) JoinParty(_ context.Context, partyID, actor, password string) (party.PartyDetail, error) {
	s.calls = append(s.calls, "join/"+partyID+"/"+actor+"/"+password)
	for _, p := range s.parties {
		if p.ID == partyID {
			return party.PartyDetail{Party: party.Party{ID: p.ID, Name: p.Name}, Members: []party.Member{}}, s.err
		}
	}
	return party.PartyDetail{Party: party.Party{ID: partyID}, Members: []party.Member{}}, s.err
}

func (s *partyLobbyStub) GetPartySummary(_ context.Context, id string) (party.PartySummary, error) {
	for _, p := range s.parties {
		if p.ID == id {
			return p, nil
		}
	}
	return party.PartySummary{}, party.ErrNotFound
}

func (s *partyLobbyStub) ListParties(_ context.Context, status string, limit, offset int) (pagination.Page[party.PartySummary], error) {
	if status != party.StatusRecruiting {
		return pagination.Page[party.PartySummary]{}, errors.New("quest scene must list recruiting lobbies")
	}
	end := min(offset+limit, len(s.parties))
	return pagination.NewPage(s.parties[min(offset, end):end], len(s.parties), limit, offset), nil
}

func (s *partyLobbyStub) LeaveParty(_ context.Context, partyID, actor string) (party.LeaveResult, error) {
	s.calls = append(s.calls, "leave/"+partyID+"/"+actor)
	return s.leaveRes, s.err
}

func (s *partyLobbyStub) KickMember(_ context.Context, partyID, leader, target string) (party.KickResult, error) {
	s.calls = append(s.calls, "kick/"+partyID+"/"+leader+"/"+target)
	return party.KickResult{TargetName: "Ally"}, s.err
}

func (s *partyLobbyStub) RenewLobby(ctx context.Context, partyID, actor string, publish func(context.Context) error) error {
	s.calls = append(s.calls, "renew/"+partyID+"/"+actor)
	if s.err != nil {
		return s.err
	}
	return publish(ctx)
}

func (s *partyLobbyStub) GetParty(context.Context, string) (party.PartyDetail, error) {
	return party.PartyDetail{}, party.ErrNotFound
}

func TestPartyLobbyGateway(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string
		facts            []string
		err              error
		status           int
		text             string
	}{
		{"leave", `{"action":"party_leave","params":{"party_id":"p1"}}`, "leave/p1/hero", []string{"party_leave"}, nil, 200, ""},
		{"kick", `{"action":"party_kick","params":{"party_id":"p1","target_character_id":"ally"}}`, "kick/p1/hero/ally", []string{"party_leave", "party_kick"}, nil, 200, "Allyを部屋から外しました。"},
		{"kick not offered", `{"action":"party_kick","params":{"party_id":"p1","target_character_id":"ally"}}`, "", []string{"party_leave"}, nil, 409, ""},
		{"missing party", `{"action":"party_leave","params":{}}`, "", []string{"party_leave"}, nil, 400, ""},
		{"unknown param", `{"action":"party_leave","params":{"party_id":"p1","ready":true}}`, "", []string{"party_leave"}, nil, 400, ""},
		{"lobby gone", `{"action":"party_leave","params":{"party_id":"p1"}}`, "leave/p1/hero", []string{"party_leave"}, party.ErrNotFound, 404, ""},
		{"not member", `{"action":"party_leave","params":{"party_id":"p1"}}`, "leave/p1/hero", []string{"party_leave"}, party.ErrCharacterNotInParty, 422, ""},
		{"not leader", `{"action":"party_kick","params":{"party_id":"p1","target_character_id":"ally"}}`, "kick/p1/hero/ally", []string{"party_kick"}, party.ErrNotPartyLeader, 403, "Only the room leader can remove members."},
		{"kick self", `{"action":"party_kick","params":{"party_id":"p1","target_character_id":"hero"}}`, "kick/p1/hero/hero", []string{"party_kick"}, party.ErrCannotKickSelf, 422, "You cannot remove yourself from the room."},
		{"started", `{"action":"party_kick","params":{"party_id":"p1","target_character_id":"ally"}}`, "kick/p1/hero/ally", []string{"party_kick"}, runhost.ErrBusy, 409, "Cannot remove members after the activity has started."},
		{"store down", `{"action":"party_leave","params":{"party_id":"p1"}}`, "leave/p1/hero", []string{"party_leave"}, errors.New("down"), 500, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newGatewayFixture(t)
			stub := &partyLobbyStub{err: tc.err}
			pc := contexttest.NewService(f, timertest.NewMemoryService(), StandingIn("town"), playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) {
				return []playercontext.Activity{{Kind: "party", ID: "p1", Phase: party.StatusRecruiting, Role: "leader", Actions: tc.facts}}, nil
			}))
			router := f.router("rescue_request", timertest.NewMemoryService(), WithParty(stub), WithPlayerContext(pc))
			status, raw := gatewayRequest(t, router, "hero", "session", "application/json", tc.body, nil)
			if status != tc.status {
				t.Fatalf("status %d %s", status, raw)
			}
			if got := len(stub.calls); (tc.want == "" && got != 0) || (tc.want != "" && (got != 1 || stub.calls[0] != tc.want)) {
				t.Fatalf("calls %v, want %q", stub.calls, tc.want)
			}
			if tc.text != "" && !strings.Contains(string(raw["result"])+string(raw["error"]), tc.text) {
				t.Fatalf("response %s lacks %q", raw, tc.text)
			}
		})
	}
}

type multiPartyGatewayFixture struct {
	CharacterService
	PlayerService
	HomeService
	chars map[string]corecharacter.Character
}

func (f *multiPartyGatewayFixture) Authenticate(_ context.Context, token string) (player.Player, error) {
	if token == "" {
		return player.Player{}, player.ErrAuthentication
	}
	return player.Player{ID: token}, nil
}

func (f *multiPartyGatewayFixture) Get(_ context.Context, id string) (corecharacter.Character, error) {
	c, ok := f.chars[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func (f *multiPartyGatewayFixture) GetProfile(ctx context.Context, id string) (character.ProfileView, error) {
	c, err := f.Get(ctx, id)
	if err != nil {
		return character.ProfileView{}, err
	}
	return character.ProfileView{Character: c}, nil
}

func (f *multiPartyGatewayFixture) GetPresentations(ctx context.Context, ids []string) (map[string]character.Presentation, error) {
	out := make(map[string]character.Presentation, len(ids))
	for _, id := range ids {
		c, err := f.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		out[id] = character.Presentation{CharacterID: c.ID, Color: c.Color}
	}
	return out, nil
}

func (f *multiPartyGatewayFixture) FindByID(ctx context.Context, id string) (corecharacter.Character, error) {
	return f.Get(ctx, id)
}

func (f *multiPartyGatewayFixture) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return f.Get(ctx, id)
}

func (f *multiPartyGatewayFixture) Update(_ context.Context, c corecharacter.Character) error {
	f.chars[c.ID] = c
	return nil
}

func (f *multiPartyGatewayFixture) GetSleepStatus(context.Context, string) (home.SleepStatus, error) {
	return home.SleepStatus{}, nil
}

type partyTestStageCatalog struct{}

func (s partyTestStageCatalog) FindLobbyStage(id string) (party.LobbyStage, error) {
	stage, err := s.FindByID(id)
	return party.LobbyStage{ID: stage.ID, Name: stage.Name}, err
}
func (partyTestStageCatalog) FindByID(id string) (adventure.Stage, error) {
	return adventure.Stage{ID: id, Name: "はじまりの森"}, nil
}
func (partyTestStageCatalog) AdmitMode(_ context.Context, _, mode string) (string, error) {
	return adventure.ValidateCrawlMode(mode)
}
func (partyTestStageCatalog) CanAccessStage(corecharacter.Character, string) error { return nil }
func (partyTestStageCatalog) AvailableStages(corecharacter.Character) []adventure.Stage {
	return []adventure.Stage{{ID: "stage-00", Name: "はじまりの森"}}
}

func TestPartyKickSetsActionWaitAndQuestPlaceLog(t *testing.T) {
	ctx := context.Background()
	f := &multiPartyGatewayFixture{
		chars: map[string]corecharacter.Character{
			"hero":  {ID: "hero", PlayerID: "p-hero", Name: "Hero", Money: 100, Stats: corecharacter.Stats{HP: 50, MaxHP: 50}},
			"ally":  {ID: "ally", PlayerID: "p-ally", Name: "Ally", Money: 100, Stats: corecharacter.Stats{HP: 50, MaxHP: 50}},
			"other": {ID: "other", PlayerID: "p-other", Name: "Other", Money: 100, Stats: corecharacter.Stats{HP: 50, MaxHP: 50}},
		},
	}
	waits := timertest.NewMemoryService()
	repo := newMemoryPartyRepo()
	placeLog := &fakePlaceLog{byPlace: map[placelog.Place][]placelog.Entry{}}
	partySvc, err := party.NewService(repo, f, partyTestStageCatalog{}, adventure.CalculateExitFatigue,
		partytest.WithStubs(f),
		party.WithKickLog(kicksTo(placeLog, f)), party.WithActionWait(playercontext.NewActionWaitImposer(waits, playercontext.DefaultActionWait)), party.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	detail, err := partySvc.CreateParty(ctx, "hero", party.CreatePartyRequest{Name: "冒険の旅", StageID: "stage-00", Speed: 3, MaxMembers: 4})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := partySvc.JoinParty(ctx, detail.Party.ID, "ally", ""); err != nil {
		t.Fatal(err)
	}
	nav := &gatewayNavigationStore{selection: playercontext.Selection{Destination: "quest"}}
	pc := contexttest.NewService(f, waits,
		playercontext.WithActionWait(waits, playercontext.DefaultActionWait),
		testNavigation(nav,
			playercontext.SceneDefinition{ID: "town", Pageable: true},
			playercontext.SceneDefinition{ID: "quest", Parent: "town", SubjectKind: "party", Pageable: true,
				SubjectAvailable: func(ctx context.Context, _, target string) (bool, error) {
					_, err := partySvc.GetPartySummary(ctx, target)
					if errors.Is(err, party.ErrNotFound) {
						return false, nil
					}
					return err == nil, err
				}},
		),
		playercontext.WithActivities(func(ctx context.Context, _, actor string) ([]playercontext.Activity, error) {
			p, m, err := partySvc.GetActiveParty(ctx, actor)
			if errors.Is(err, party.ErrNotFound) {
				return nil, nil
			}
			if err != nil {
				return nil, err
			}
			actions := []string{"party_leave"}
			if m.IsLeader && p.LeaderCharacterID == actor && p.Status == party.StatusRecruiting {
				actions = append(actions, "party_start", "party_kick")
			}
			return []playercontext.Activity{{Kind: "party", ID: p.ID, Phase: p.Status, Role: "leader", Actions: actions}}, nil
		}),
	)
	h, err := NewTestHandler(f, f, &struct{ AdventureService }{}, navigationShopService{},
		WithParty(partySvc), WithQuestStages(partyTestStageCatalog{}), WithPlayerContext(pc), WithPlaceLog(placeLog))
	if err != nil {
		t.Fatal(err)
	}
	router := h.Router()

	// Rejected kick imposes no wait and writes no log row.
	if status, _ := gatewayRequest(t, router, "hero", "p-hero", "application/json",
		`{"action":"party_kick","params":{"party_id":"`+detail.Party.ID+`","target_character_id":"hero"}}`, nil); status != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 self-kick, got %d", status)
	}
	if rem, _ := waits.GetRemainingLock(ctx, timer.CategoryActionWait, "hero"); rem != 0 {
		t.Fatalf("rejected kick set wait %v", rem)
	}
	if len(placeLog.byPlace) != 0 {
		t.Fatalf("rejected kick wrote log %+v", placeLog.byPlace)
	}

	// Leader kicks ally: ally gets 60s wait, is removed from lobby, and receives the private quest place-log notice.
	status, raw := gatewayRequest(t, router, "hero", "p-hero", "application/json",
		`{"action":"party_kick","params":{"party_id":"`+detail.Party.ID+`","target_character_id":"ally"}}`, nil)
	if status != http.StatusOK {
		t.Fatalf("kick failed: %d %s", status, raw)
	}
	if _, _, err := partySvc.GetActiveParty(ctx, "ally"); !errors.Is(err, party.ErrNotFound) {
		t.Fatalf("kicked ally still active: %v", err)
	}
	if rem, _ := waits.GetRemainingLock(ctx, timer.CategoryActionWait, "ally"); rem <= 55*time.Second || rem > 60*time.Second {
		t.Fatalf("kicked ally wait = %v, want ~60s", rem)
	}
	// The leader's row goes to the lobby's own log (_skill.cgi:816).
	if rows := placeLog.byPlace[placelog.Place{Kind: placelog.KindQuestRoom, ID: detail.Party.ID}]; len(rows) != 1 ||
		rows[0].SpeakerCharacterID != "hero" || rows[0].RecipientCharacterID != "" || rows[0].Text != "＠きっく>Ally Allyを部屋から外しました。" {
		t.Fatalf("lobby log %+v", placeLog.byPlace)
	}

	// Kicked actor's context shows action_wait_ms and subsequent Gateway commands fail with 409 ACTION_WAIT.
	getCtx := func(actor, token string) PlayerContextResponse {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/characters/"+actor+"/context", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET context(%s): %d %s", actor, rec.Code, rec.Body.String())
		}
		var out PlayerContextResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	allyCtx := getCtx("ally", "p-ally")
	if allyCtx.Character.ActionWaitMS <= 50000 || allyCtx.Scene.Kind == "activity" {
		t.Fatalf("kicked ally context = wait:%d scene:%+v", allyCtx.Character.ActionWaitMS, allyCtx.Scene)
	}
	if len(allyCtx.Scene.PlaceLog) != 1 || !allyCtx.Scene.PlaceLog[0].Private ||
		allyCtx.Scene.PlaceLog[0].SpeakerKind != string(placelog.SpeakerNPC) ||
		allyCtx.Scene.PlaceLog[0].Name != "＠" ||
		allyCtx.Scene.PlaceLog[0].Color != npcColor ||
		allyCtx.Scene.PlaceLog[0].Text != "冒険の旅のリーダーHeroにより部屋から外されました。" {
		t.Fatalf("kicked ally quest place_log = %+v", allyCtx.Scene.PlaceLog)
	}
	if otherCtx := getCtx("other", "p-other"); len(otherCtx.Scene.PlaceLog) != 0 {
		t.Fatalf("kick notice leaked to other viewer: %+v", otherCtx.Scene.PlaceLog)
	}
	status, raw = gatewayRequest(t, router, "ally", "p-ally", "application/json",
		`{"action":"scene_enter","params":{"destination":"town"}}`, nil)
	if status != http.StatusConflict {
		t.Fatalf("expected 409 ACTION_WAIT for kicked ally, got %d %s", status, raw)
	}
	if actionErrorCode(t, raw) != "ACTION_WAIT" {
		t.Fatalf("expected ACTION_WAIT, got %s", raw["error"])
	}

	// Best-effort place log append failure does not fail the kick.
	if _, err := partySvc.JoinParty(ctx, detail.Party.ID, "other", ""); err != nil {
		t.Fatal(err)
	}
	placeLog.err = errors.New("valkey log write failed")
	status, raw = gatewayRequest(t, router, "hero", "p-hero", "application/json",
		`{"action":"party_kick","params":{"party_id":"`+detail.Party.ID+`","target_character_id":"other"}}`, nil)
	if status != http.StatusOK {
		t.Fatalf("kick should succeed even if place log append fails: %d %s", status, raw)
	}
}

func TestPartyLeaveDeliveryNotice(t *testing.T) {
	for _, tc := range []struct {
		name       string
		delivery   *party.DeliveryOutcome
		wantNotice string
	}{
		{"no delivery", nil, ""},
		{"paid delivery", &party.DeliveryOutcome{ItemName: "癒しの湧き水", Paid: true}, "酒場から注文の癒しの湧き水が到着しました。"},
		{"unpaid delivery", &party.DeliveryOutcome{ItemName: "完熟トマトジュース", Paid: false}, "酒場から完熟トマトジュースが到着しましたが、所持金が足りず受け取れませんでした。"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newGatewayFixture(t)
			stub := &partyLobbyStub{leaveRes: party.LeaveResult{Delivery: tc.delivery}}
			pc := contexttest.NewService(f, timertest.NewMemoryService(), StandingIn("town"), playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) {
				return []playercontext.Activity{{Kind: "party", ID: "p1", Phase: party.StatusRecruiting, Role: "leader", Actions: []string{"party_leave"}}}, nil
			}))
			router := f.router("rescue_request", timertest.NewMemoryService(), WithParty(stub), WithPlayerContext(pc))
			status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"party_leave","params":{"party_id":"p1"}}`, nil)
			if status != http.StatusOK {
				t.Fatalf("status %d %s", status, raw)
			}
			var result struct {
				Message        string `json:"message"`
				DeliveryNotice string `json:"delivery_notice"`
			}
			if err := json.Unmarshal(raw["result"], &result); err != nil {
				t.Fatal(err)
			}
			if result.Message != "戦闘から離脱しました。" {
				t.Fatalf("message = %q", result.Message)
			}
			if result.DeliveryNotice != tc.wantNotice {
				t.Fatalf("delivery_notice = %q, want %q", result.DeliveryNotice, tc.wantNotice)
			}
			var resultObj map[string]any
			if err := json.Unmarshal(raw["result"], &resultObj); err != nil {
				t.Fatal(err)
			}
			if _, hasNotice := resultObj["delivery_notice"]; (tc.wantNotice != "") != hasNotice {
				t.Fatalf("delivery_notice presence mismatch: %v", resultObj)
			}
		})
	}
}

type gatewayJoinFaultRepo struct {
	party.Repository
	failReadsAfterAdd bool
	addErr            error
	addSucceeded      bool
	readErr           error
}

func (r *gatewayJoinFaultRepo) AddMember(ctx context.Context, m party.Member) error {
	if r.addErr != nil {
		return r.addErr
	}
	if err := r.Repository.AddMember(ctx, m); err != nil {
		return err
	}
	r.addSucceeded = true
	return nil
}

func (r *gatewayJoinFaultRepo) GetMembers(ctx context.Context, partyID string) ([]party.Member, error) {
	if r.failReadsAfterAdd && r.addSucceeded {
		return nil, r.readErr
	}
	return r.Repository.GetMembers(ctx, partyID)
}

func (r *gatewayJoinFaultRepo) GetActivePartyByCharacter(ctx context.Context, characterID string) (party.Party, party.Member, error) {
	if r.failReadsAfterAdd && r.addSucceeded {
		return party.Party{}, party.Member{}, r.readErr
	}
	return r.Repository.GetActivePartyByCharacter(ctx, characterID)
}

type selectionsByActor map[string]playercontext.Selection

func (s selectionsByActor) Load(_ context.Context, actor string) (playercontext.Selection, error) {
	return s[actor], nil
}

func (s selectionsByActor) Save(_ context.Context, actor string, n playercontext.Selection) error {
	s[actor] = n
	return nil
}

func TestPartyJoinPreservesAppliedMembershipWhenRosterRefreshFails(t *testing.T) {
	ctx := context.Background()
	f := &multiPartyGatewayFixture{
		chars: map[string]corecharacter.Character{
			"hero":     {ID: "hero", PlayerID: "p-hero", Name: "Hero", JobID: "job-01", Level: 10, Stats: corecharacter.Stats{HP: 50, MaxHP: 50}},
			"ally":     {ID: "ally", PlayerID: "p-ally", Name: "Ally", JobID: "job-02", Level: 10, Stats: corecharacter.Stats{HP: 50, MaxHP: 50}},
			"other":    {ID: "other", PlayerID: "p-other", Name: "Other", JobID: "job-03", Level: 10, Stats: corecharacter.Stats{HP: 50, MaxHP: 50}},
			"rejected": {ID: "rejected", PlayerID: "p-rejected", Name: "Rejected", JobID: "job-04", Level: 10, Stats: corecharacter.Stats{HP: 50, MaxHP: 50}},
		},
	}

	baseRepo := newMemoryPartyRepo()
	faultRepo := &gatewayJoinFaultRepo{Repository: baseRepo, readErr: errors.New("valkey roster read failure")}
	partySvc, err := party.NewService(faultRepo, f, partyTestStageCatalog{}, adventure.CalculateExitFatigue, partytest.WithStubs(f), party.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	created, err := partySvc.CreateParty(ctx, "hero", party.CreatePartyRequest{
		Name: "冒険の旅", StageID: "stage-00", Speed: 3, MaxMembers: 4, Password: "secret",
	})
	if err != nil {
		t.Fatal(err)
	}

	waits := timertest.NewMemoryService()
	nav := selectionsByActor{}
	for _, actor := range []string{"ally", "other", "rejected"} {
		nav[actor] = playercontext.Selection{Destination: "quest", Subject: playercontext.Subject{Kind: "party", ID: created.Party.ID}}
	}
	pc := contexttest.NewService(f, waits,
		playercontext.WithActionWait(waits, playercontext.DefaultActionWait),
		testNavigation(nav,
			playercontext.SceneDefinition{ID: "town", Pageable: true},
			playercontext.SceneDefinition{ID: "quest", Parent: "town", SubjectKind: "party", Pageable: true,
				SubjectAvailable: func(ctx context.Context, _, target string) (bool, error) {
					_, err := partySvc.GetPartySummary(ctx, target)
					if errors.Is(err, party.ErrNotFound) {
						return false, nil
					}
					return err == nil, err
				}},
		),
		playercontext.WithActivities(func(ctx context.Context, _, actor string) ([]playercontext.Activity, error) {
			p, m, err := partySvc.GetActiveParty(ctx, actor)
			if errors.Is(err, party.ErrNotFound) {
				return nil, nil
			}
			if err != nil {
				return nil, err
			}
			actions := []string{"party_leave"}
			if m.IsLeader && p.LeaderCharacterID == actor && p.Status == party.StatusRecruiting {
				actions = append(actions, "party_start", "party_kick")
			}
			return []playercontext.Activity{{Kind: "party", ID: p.ID, Phase: p.Status, Role: "member", Actions: actions}}, nil
		}),
	)
	h, err := NewTestHandler(f, f, &struct{ AdventureService }{}, navigationShopService{},
		WithParty(partySvc), WithQuestStages(partyTestStageCatalog{}), WithPlayerContext(pc))
	if err != nil {
		t.Fatal(err)
	}
	router := h.Router()

	joinBody := `{"action":"party_join","params":{"party_id":"` + created.Party.ID + `","password":"secret"}}`

	// 1. Healthy contrast case: succeeds with refreshed activity context, membership, and action wait.
	status, raw := gatewayRequest(t, router, "ally", "p-ally", "application/json", joinBody, nil)
	if status != http.StatusOK || string(raw["success"]) != "true" {
		t.Fatalf("healthy join failed: status=%d raw=%s", status, raw)
	}
	if _, hasErr := raw["context_error"]; hasErr {
		t.Fatalf("unexpected context_error on healthy join: %s", raw["context_error"])
	}
	var healthyResult party.PartyDetail
	if err := json.Unmarshal(raw["result"], &healthyResult); err != nil {
		t.Fatalf("unmarshal healthy result: %v", err)
	}
	if healthyResult.Party.ID != created.Party.ID || len(healthyResult.Members) != 2 || healthyResult.Members[1].CharacterID != "ally" {
		t.Fatalf("unexpected healthy join result: %+v", healthyResult)
	}
	for _, forbidden := range []string{`"hp"`, `"max_hp"`, `"mp"`, `"max_mp"`} {
		if strings.Contains(string(raw["result"]), forbidden) {
			t.Fatalf("party_join result exposed %s: %s", forbidden, raw["result"])
		}
	}
	var healthyCtx PlayerContextResponse
	if err := json.Unmarshal(raw["context"], &healthyCtx); err != nil {
		t.Fatalf("unmarshal healthy context: %v", err)
	}
	if healthyCtx.Scene.Kind != "activity" || healthyCtx.Scene.LocationID != "party" || healthyCtx.Character.ActionWaitMS <= 0 {
		t.Fatalf("unexpected healthy context: %+v", healthyCtx)
	}
	if rem, err := waits.GetRemainingLock(ctx, timer.CategoryActionWait, "ally"); err != nil || rem <= 0 {
		t.Fatalf("healthy join wait missing: rem=%v err=%v", rem, err)
	}

	// 2. Post-write roster read failure below party.Service: preserves 200 result, CONTEXT_REFRESH_FAILED, membership, and wait.
	faultRepo.addSucceeded = false
	faultRepo.failReadsAfterAdd = true
	status, raw = gatewayRequest(t, router, "other", "p-other", "application/json", joinBody, nil)
	if status != http.StatusOK || string(raw["success"]) != "true" {
		t.Fatalf("applied join failed on post-write read error: status=%d raw=%s", status, raw)
	}
	if string(raw["context"]) != "null" {
		t.Fatalf("expected null context on refresh failure, got %s", raw["context"])
	}
	var ctxErr ErrorDetail
	if err := json.Unmarshal(raw["context_error"], &ctxErr); err != nil || ctxErr.Code != "CONTEXT_REFRESH_FAILED" {
		t.Fatalf("expected CONTEXT_REFRESH_FAILED, got %s (err=%v)", raw["context_error"], err)
	}
	var faultResult party.PartyDetail
	if err := json.Unmarshal(raw["result"], &faultResult); err != nil {
		t.Fatalf("unmarshal result on refresh failure: %v", err)
	}
	if faultResult.Party.ID != created.Party.ID || len(faultResult.Members) != 3 || faultResult.Members[2].CharacterID != "other" {
		t.Fatalf("unexpected result on refresh failure: %+v", faultResult)
	}
	if strings.Contains(string(raw["result"]), "password_hash") {
		t.Fatalf("result leaked password_hash: %s", raw["result"])
	}
	if rem, err := waits.GetRemainingLock(ctx, timer.CategoryActionWait, "other"); err != nil || rem <= 0 {
		t.Fatalf("applied join lost action wait: rem=%v err=%v", rem, err)
	}
	members, err := baseRepo.GetMembers(ctx, created.Party.ID)
	if err != nil || len(members) != 3 || members[2].CharacterID != "other" {
		t.Fatalf("healthy roster missing joiner: %+v err=%v", members, err)
	}
	if activeParty, activeMember, err := baseRepo.GetActivePartyByCharacter(ctx, "other"); err != nil || activeParty.ID != created.Party.ID || activeMember.CharacterID != "other" {
		t.Fatalf("healthy reverse lookup mismatch: party=%+v member=%+v err=%v", activeParty, activeMember, err)
	}

	// Once read recovers, GET context observes the active party and action wait blocks subsequent commands.
	faultRepo.failReadsAfterAdd = false
	req := httptest.NewRequest(http.MethodGet, "/api/v1/characters/other/context", nil)
	req.Header.Set("Authorization", "Bearer p-other")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET context after recovery: %d %s", rec.Code, rec.Body.String())
	}
	var recoveredCtx PlayerContextResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &recoveredCtx); err != nil {
		t.Fatal(err)
	}
	if recoveredCtx.Scene.Kind != "activity" || recoveredCtx.Scene.LocationID != "party" || recoveredCtx.Character.ActionWaitMS <= 0 {
		t.Fatalf("expected party activity and wait after recovery, got %+v", recoveredCtx)
	}
	if status, waitRaw := gatewayRequest(t, router, "other", "p-other", "application/json", `{"action":"scene_back","params":{}}`, nil); status != http.StatusConflict || actionErrorCode(t, waitRaw) != "ACTION_WAIT" {
		t.Fatalf("expected 409 ACTION_WAIT after preserved join, got %d %s", status, waitRaw)
	}

	// 3. Failed AddMember write propagates 500 EXECUTION_FAILED, releases wait, and adds no membership.
	faultRepo.addErr = errors.New("valkey add_member write failed")
	status, raw = gatewayRequest(t, router, "rejected", "p-rejected", "application/json", joinBody, nil)
	if status != http.StatusInternalServerError || actionErrorCode(t, raw) != "EXECUTION_FAILED" {
		t.Fatalf("expected 500 EXECUTION_FAILED on write failure, got %d %s", status, raw)
	}
	if rem, err := waits.GetRemainingLock(ctx, timer.CategoryActionWait, "rejected"); err != nil || rem != 0 {
		t.Fatalf("failed AddMember kept action wait: rem=%v err=%v", rem, err)
	}
	members, err = baseRepo.GetMembers(ctx, created.Party.ID)
	if err != nil || len(members) != 3 {
		t.Fatalf("failed AddMember mutated roster: %+v err=%v", members, err)
	}
	if _, _, err := baseRepo.GetActivePartyByCharacter(ctx, "rejected"); !errors.Is(err, party.ErrNotFound) {
		t.Fatalf("failed AddMember left reverse lookup: %v", err)
	}

	// 4. ＠にげる leads a joiner back to the quest list, not to the party chosen there (_battle.cgi:1184–1186).
	if _, err := partySvc.LeaveParty(ctx, created.Party.ID, "ally"); err != nil {
		t.Fatal(err)
	}
	if left, err := pc.Query(ctx, "ally", "p-ally"); err != nil || left.Navigation.Selection != (playercontext.Selection{Destination: "quest"}) {
		t.Fatalf("left to %+v err=%v", left.Navigation, err)
	}
	if nav["rejected"].Subject.ID != created.Party.ID {
		t.Fatalf("a refused join dropped the chosen party: %+v", nav["rejected"])
	}
}

func TestPartyPasswordTooLongRejection(t *testing.T) {
	status, detail := partyLobbyRejection(runhost.ErrPasswordTooLong)
	if status != http.StatusBadRequest || detail.Code != "INVALID_ACTION_PARAMS" {
		t.Fatalf("partyLobbyRejection(ErrPasswordTooLong) = (%d, %+v), want (400, INVALID_ACTION_PARAMS)", status, detail)
	}
}

type memoryPartyRepo struct {
	mu      sync.RWMutex
	parties map[string]party.Party
	members map[string]map[string]party.Member
	byChar  map[string]string
}

var _ party.Repository = (*memoryPartyRepo)(nil)

func newMemoryPartyRepo() *memoryPartyRepo {
	return &memoryPartyRepo{
		parties: make(map[string]party.Party),
		members: make(map[string]map[string]party.Member),
		byChar:  make(map[string]string),
	}
}

func (r *memoryPartyRepo) SaveParty(_ context.Context, p party.Party, members ...party.Member) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.parties[p.ID]; exists {
		return nil
	}
	for _, m := range members {
		if owner := r.byChar[m.CharacterID]; owner != "" && owner != p.ID {
			return party.ErrAlreadyInParty
		}
	}
	r.parties[p.ID] = p
	r.members[p.ID] = make(map[string]party.Member, len(members))
	for _, m := range members {
		r.members[p.ID][m.CharacterID] = m
		r.byChar[m.CharacterID] = p.ID
	}
	return nil
}

func (r *memoryPartyRepo) GetParty(_ context.Context, id string) (party.Party, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.parties[id]
	if !ok {
		return party.Party{}, party.ErrNotFound
	}
	return p, nil
}

func (r *memoryPartyRepo) GetPartyForUpdate(ctx context.Context, id string) (party.Party, error) {
	return r.GetParty(ctx, id)
}

func (r *memoryPartyRepo) ListParties(_ context.Context, status string, limit, offset int) ([]party.PartySummary, int, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var list []party.PartySummary
	for id, p := range r.parties {
		if status != "" && p.Status != status {
			continue
		}
		members := make([]party.Member, 0, len(r.members[id]))
		for _, m := range r.members[id] {
			members = append(members, m)
		}
		sort.Slice(members, func(i, j int) bool { return members[i].JoinedAt.Before(members[j].JoinedAt) })
		names := make([]string, 0, len(members))
		for _, m := range members {
			names = append(names, m.CharacterName)
		}
		list = append(list, party.PartySummary{
			ID:                p.ID,
			Kind:              p.Kind,
			Name:              p.Name,
			StageID:           p.StageID,
			LeaderCharacterID: p.LeaderCharacterID,
			MemberNames:       names,
			Speed:             p.Speed,
			CurrentMembers:    len(members),
			MaxMembers:        p.MaxMembers,
			HasPassword:       p.PasswordHash != "",
			AllowSpectators:   p.AllowSpectators,
			NeedJoin:          p.NeedJoin,
			Status:            p.Status,
			CreatedAt:         p.CreatedAt,
		})
	}
	return list, len(list), nil
}

func (r *memoryPartyRepo) DeleteParty(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for charID := range r.members[id] {
		if r.byChar[charID] == id {
			delete(r.byChar, charID)
		}
	}
	delete(r.parties, id)
	delete(r.members, id)
	return nil
}

func (r *memoryPartyRepo) AddMember(_ context.Context, m party.Member) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.parties[m.PartyID]
	if !ok {
		return party.ErrNotFound
	}
	if owner := r.byChar[m.CharacterID]; owner != "" && owner != m.PartyID {
		return party.ErrAlreadyInParty
	}
	if r.members[m.PartyID] == nil {
		r.members[m.PartyID] = make(map[string]party.Member)
	}
	maxMembers := p.MaxMembers
	if maxMembers <= 0 {
		maxMembers = party.MaxPartyMembers
	}
	if _, exists := r.members[m.PartyID][m.CharacterID]; !exists && len(r.members[m.PartyID]) >= maxMembers {
		return party.ErrPartyFull
	}
	r.members[m.PartyID][m.CharacterID] = m
	r.byChar[m.CharacterID] = m.PartyID
	return nil
}

func (r *memoryPartyRepo) GetMembers(_ context.Context, partyID string) ([]party.Member, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var list []party.Member
	for _, m := range r.members[partyID] {
		list = append(list, m)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].IsLeader != list[j].IsLeader {
			return list[i].IsLeader
		}
		return list[i].JoinedAt.Before(list[j].JoinedAt)
	})
	return list, nil
}

func (r *memoryPartyRepo) GetMember(ctx context.Context, partyID, characterID string) (party.Member, error) {
	members, err := r.GetMembers(ctx, partyID)
	if err != nil {
		return party.Member{}, err
	}
	for _, m := range members {
		if m.CharacterID == characterID {
			return m, nil
		}
	}
	return party.Member{}, party.ErrCharacterNotInParty
}

func (r *memoryPartyRepo) GetActivePartyByCharacter(_ context.Context, characterID string) (party.Party, party.Member, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	partyID, ok := r.byChar[characterID]
	if !ok {
		return party.Party{}, party.Member{}, party.ErrNotFound
	}
	p, ok := r.parties[partyID]
	if !ok {
		return party.Party{}, party.Member{}, party.ErrNotFound
	}
	m, ok := r.members[partyID][characterID]
	if !ok {
		return party.Party{}, party.Member{}, party.ErrNotFound
	}
	return p, m, nil
}

func (r *memoryPartyRepo) RemoveMember(_ context.Context, partyID, characterID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.parties[partyID]; !ok {
		return party.ErrNotFound
	}
	delete(r.members[partyID], characterID)
	if r.byChar[characterID] == partyID {
		delete(r.byChar, characterID)
	}
	return nil
}

func (r *memoryPartyRepo) WithPartyAdventureLock(ctx context.Context, _ string, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

type handedOffLobbyBoundary struct {
	handedOff string
}

func (b handedOffLobbyBoundary) WithWaitingLobby(ctx context.Context, partyID string, fn func(context.Context) error) error {
	if partyID == b.handedOff {
		return runhost.ErrBusy
	}
	return fn(ctx)
}

func (b handedOffLobbyBoundary) CheckWaitingLobby(_ context.Context, partyID string) error {
	if partyID == b.handedOff {
		return runhost.ErrBusy
	}
	return nil
}

func TestPartyCreateAndJoinBusyActorVsHandedOffLobby(t *testing.T) {
	ctx := context.Background()
	f := &multiPartyGatewayFixture{
		chars: map[string]corecharacter.Character{
			"leader":  {ID: "leader", PlayerID: "p-leader", Name: "Leader", Money: 100, Stats: corecharacter.Stats{HP: 50, MaxHP: 50}},
			"leader2": {ID: "leader2", PlayerID: "p-leader2", Name: "Leader2", Money: 100, Stats: corecharacter.Stats{HP: 50, MaxHP: 50}},
			"busy":    {ID: "busy", PlayerID: "p-busy", Name: "Busy", Money: 100, Stats: corecharacter.Stats{HP: 50, MaxHP: 50}},
			"free":    {ID: "free", PlayerID: "p-free", Name: "Free", Money: 100, Stats: corecharacter.Stats{HP: 50, MaxHP: 50}},
		},
	}
	waits := timertest.NewMemoryService()
	repo := newMemoryPartyRepo()
	partySvc, err := party.NewService(repo, f, partyTestStageCatalog{}, adventure.CalculateExitFatigue,
		partytest.WithStubs(f),
		party.WithActionWait(playercontext.NewActionWaitImposer(waits, playercontext.DefaultActionWait)),
		party.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	openLobby, err := partySvc.CreateParty(ctx, "leader", party.CreatePartyRequest{Name: "募集中", StageID: "stage-00", Speed: 3, MaxMembers: 4})
	if err != nil {
		t.Fatal(err)
	}
	handedLobby := party.Party{ID: "handed-off", LeaderCharacterID: "leader2", Name: "出発済", StageID: "stage-00", Speed: 3, MaxMembers: 4, Status: party.StatusRecruiting}
	if err := repo.SaveParty(ctx, handedLobby, party.Member{PartyID: handedLobby.ID, CharacterID: "leader2", IsLeader: true}); err != nil {
		t.Fatal(err)
	}

	gate := runhost.NewAdmissionGate(runhost.BusySource{
		Kind: "run",
		Busy: func(_ context.Context, actor string) (bool, error) { return actor == "busy", nil },
	})
	partySvc.SetMemberActivityCheck(gate.Check)
	partySvc.SetLobbyBoundaries(map[string]party.LobbyBoundary{"": handedOffLobbyBoundary{handedOff: handedLobby.ID}})

	nav := &gatewayNavigationStore{selection: playercontext.Selection{Destination: "quest"}}
	pc := contexttest.NewService(f, waits,
		testNavigation(nav,
			playercontext.SceneDefinition{ID: "town", Pageable: true},
			playercontext.SceneDefinition{ID: "quest", Parent: "town", SubjectKind: "party", Pageable: true,
				SubjectAvailable: func(ctx context.Context, _, target string) (bool, error) {
					_, err := partySvc.GetPartySummary(ctx, target)
					if errors.Is(err, party.ErrNotFound) {
						return false, nil
					}
					return err == nil, err
				}},
		),
	)
	h, err := NewTestHandler(f, f, &struct{ AdventureService }{}, navigationShopService{},
		WithParty(partySvc), WithQuestStages(partyTestStageCatalog{}), WithPlayerContext(pc))
	if err != nil {
		t.Fatal(err)
	}
	router := h.Router()

	status, got := gatewayRequest(t, router, "busy", "p-busy", "application/json",
		`{"action":"party_create","params":{"name":"新規","stage_id":"stage-00","speed":3,"max_members":4}}`, nil)
	if status != http.StatusConflict {
		t.Fatalf("party_create(busy) status=%d body=%s", status, got)
	}
	assertGatewayError(t, got, "PARTY_ACTOR_BUSY")

	nav.selection.Subject = playercontext.Subject{Kind: "party", ID: openLobby.Party.ID}
	status, got = gatewayRequest(t, router, "busy", "p-busy", "application/json",
		`{"action":"party_join","params":{"party_id":"`+openLobby.Party.ID+`"}}`, nil)
	if status != http.StatusConflict {
		t.Fatalf("party_join(busy) status=%d body=%s", status, got)
	}
	assertGatewayError(t, got, "PARTY_ACTOR_BUSY")

	nav.selection.Subject = playercontext.Subject{Kind: "party", ID: handedLobby.ID}
	status, got = gatewayRequest(t, router, "free", "p-free", "application/json",
		`{"action":"party_join","params":{"party_id":"`+handedLobby.ID+`"}}`, nil)
	if status != http.StatusConflict {
		t.Fatalf("party_join(handed-off) status=%d body=%s", status, got)
	}
	assertGatewayError(t, got, "PARTY_NOT_RECRUITING")
}
