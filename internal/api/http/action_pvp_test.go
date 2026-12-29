package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/character"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
	"github.com/witchcraze/party2re/internal/testutil/pvptest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type pvpLeaveFixture struct {
	*gatewayFixture
	PvPService
	service *pvp.Service
}

func (f *pvpLeaveFixture) FindByIDForUpdate(ctx context.Context, actor string) (corecharacter.Character, error) {
	return f.FindByID(ctx, actor)
}

func (f *pvpLeaveFixture) Update(_ context.Context, char corecharacter.Character) error {
	f.char = char
	return nil
}

func (f *pvpLeaveFixture) LeaveRoom(ctx context.Context, actor, room string) (pvp.LeaveResult, error) {
	f.executions++
	if f.executionErr != nil {
		return pvp.LeaveResult{}, f.executionErr
	}
	return f.service.LeaveRoom(ctx, actor, room)
}

func (f *pvpLeaveFixture) ListRooms(ctx context.Context) ([]pvp.RoomSummary, error) {
	return f.service.ListRooms(ctx)
}

func (f *pvpLeaveFixture) KickMember(ctx context.Context, roomID, leaderID, targetID string) (pvp.KickResult, error) {
	f.executions++
	if f.executionErr != nil {
		return pvp.KickResult{}, f.executionErr
	}
	return f.service.KickMember(ctx, roomID, leaderID, targetID)
}

func pvpDepartureRecovery(service *pvp.Service) func(*playercontext.Service) {
	return playercontext.WithDepartureRecovery(playercontext.DepartureRecovery{
		Recover: service.RecoverCharacterDeparture,
		Unfinished: func(ctx context.Context, characterID string, queryErr error) (bool, error) {
			if queryErr != nil {
				return false, nil
			}
			return service.HasPendingKickWait(ctx, characterID)
		},
	})
}

func TestPvPRecoveryGateway(t *testing.T) {
	for _, tc := range []struct {
		name, actor, token, params string
		err                        error
		status                     int
	}{
		{"recover", "hero", "session", `{"room_id":"ROOM"}`, nil, 200},
		{"other character", "other", "session", `{"room_id":"ROOM"}`, nil, 403},
		{"no session", "hero", "", `{"room_id":"ROOM"}`, nil, 401},
		{"missing room", "hero", "session", `{}`, nil, 400},
		{"wrong type", "hero", "session", `{"room_id":7}`, nil, 400},
		{"unowned room", "hero", "session", `{"room_id":"other"}`, nil, 404},
		{"foreign membership", "hero", "session", `{"room_id":"ROOM"}`, pvp.ErrCharacterNotInRoom, 403},
		{"stale version", "hero", "session", `{"room_id":"ROOM"}`, pvp.ErrTransitionConflict, 409},
		{"store down", "hero", "session", `{"room_id":"ROOM"}`, errors.New("store down"), 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			f := &pvpLeaveFixture{gatewayFixture: newGatewayFixture(t)}
			rooms := pvptest.NewMemoryRoomRepository()
			var err error
			f.service, err = pvp.NewService(rooms, f, pvptest.WithStubs(), pvp.WithTransitionRepository(pvptest.NewMemoryTransitionRepository()), pvp.WithTransactionProvider(txtest.Passthrough{}))
			if err != nil {
				t.Fatal(err)
			}
			room, err := f.service.CreateRoom(ctx, "hero", pvp.CreateRoomRequest{Name: "Lost", Bet: 10})
			if err != nil {
				t.Fatal(err)
			}
			if err := rooms.DeleteRoom(ctx, room.Room.ID); err != nil {
				t.Fatal(err)
			}
			pc := contexttest.NewService(f, f, timertest.NewMemoryService(), StandingIn("town"), playercontext.WithActivities(func(ctx context.Context, owner, actor string) ([]playercontext.Activity, error) {
				claim, err := f.service.GetCharacterClaim(ctx, actor)
				if err != nil || claim == "" {
					return nil, err
				}
				return []playercontext.Activity{{Kind: "pvp", ID: claim, Role: "member", Phase: "recovery_pending", Actions: []string{"pvp_leave"}}}, nil
			}))
			router := f.gatewayFixture.router("rescue_request", timertest.NewMemoryService(), WithPvP(f), WithPlayerContext(pc))
			status, observed := navigationGET(t, router)
			var offered bool
			for _, action := range observed.AvailableActions {
				if action.Action == "pvp_leave" && action.ParamsTemplate["room_id"] == room.Room.ID {
					offered = true
				}
			}
			if status != 200 || !offered {
				t.Fatalf("recovery not offered: %d %+v", status, observed)
			}
			f.executionErr = tc.err
			params := tc.params
			if params == `{"room_id":"ROOM"}` {
				params = `{"room_id":"` + room.Room.ID + `"}`
			}
			status, raw := gatewayRequest(t, router, tc.actor, tc.token, "application/json", `{"action":"pvp_leave","params":`+params+`}`, nil)
			if status != tc.status || f.char.Money != 90 {
				t.Fatalf("outcome: %d %s money=%d", status, raw, f.char.Money)
			}
			claim, err := f.service.GetCharacterClaim(ctx, "hero")
			if err != nil || (claim == "") != (status == 200) {
				t.Fatalf("incorrect claim release: %s %v", claim, err)
			}
			if status == 200 {
				if string(raw["success"]) != "true" || f.executions != 1 {
					t.Fatalf("confirmed recovery lost: %s", raw)
				}
				status, observed = navigationGET(t, router)
				if status != 200 || observed.Scene.Kind == "activity" || f.executions != 1 {
					t.Fatalf("activity remains or GET replayed recovery: %d %+v", status, observed)
				}
			}
		})
	}
}

type multiCharFixture struct {
	chars map[string]corecharacter.Character
}

func (m *multiCharFixture) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	c, ok := m.chars[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func (m *multiCharFixture) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return m.FindByID(ctx, id)
}

func (m *multiCharFixture) Update(_ context.Context, char corecharacter.Character) error {
	m.chars[char.ID] = char
	return nil
}

type pvpKickWaitStore struct {
	*gatewayFixture
	timer.Service
	chars   map[string]corecharacter.Character
	waits   map[string]time.Time
	failErr atomic.Bool
}

func (s *pvpKickWaitStore) FindPendingByActorID(_ context.Context, id string) ([]scheduling.ScheduledAction, error) {
	if _, ok := s.chars[id]; ok {
		return nil, nil
	}
	return s.gatewayFixture.FindPendingByActorID(context.Background(), id)
}
func (s *pvpKickWaitStore) GetProfile(ctx context.Context, id string) (character.ProfileView, error) {
	if c, ok := s.chars[id]; ok {
		return character.ProfileView{Character: c, Profile: character.Profile{AvatarURL: "avatar"}}, nil
	}
	return s.gatewayFixture.GetProfile(ctx, id)
}
func (s *pvpKickWaitStore) GetPresentations(ctx context.Context, ids []string) (map[string]character.Presentation, error) {
	out := make(map[string]character.Presentation, len(ids))
	for _, id := range ids {
		if c, ok := s.chars[id]; ok {
			out[id] = character.Presentation{CharacterID: c.ID, Color: c.Color, AvatarURL: "avatar"}
		} else {
			out[id] = character.Presentation{CharacterID: id, Color: s.gatewayFixture.char.Color, AvatarURL: "avatar"}
		}
	}
	return out, nil
}
func (s *pvpKickWaitStore) Get(_ context.Context, id string) (corecharacter.Character, error) {
	c, ok := s.chars[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}
func (s *pvpKickWaitStore) FindByID(ctx context.Context, id string) (corecharacter.Character, error) {
	return s.Get(ctx, id)
}
func (s *pvpKickWaitStore) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return s.Get(ctx, id)
}
func (s *pvpKickWaitStore) Update(_ context.Context, c corecharacter.Character) error {
	s.chars[c.ID] = c
	return nil
}
func (s *pvpKickWaitStore) IsLocked(ctx context.Context, cat, target string) (bool, error) {
	return s.Service.IsLocked(ctx, cat, target)
}
func (s *pvpKickWaitStore) GetRemainingLock(_ context.Context, cat, target string) (time.Duration, error) {
	if cat == timer.CategoryActionWait {
		if until, ok := s.waits[target]; ok && until.After(time.Now().UTC()) {
			return time.Until(until), nil
		}
	}
	return 0, nil
}
func (s *pvpKickWaitStore) TryLockWithToken(_ context.Context, cat, target, token string, ttl time.Duration) (bool, error) {
	if cat == timer.CategoryActionWait {
		if until, ok := s.waits[target]; ok && until.After(time.Now().UTC()) {
			return false, nil
		}
		s.waits[target] = time.Now().UTC().Add(ttl)
	}
	return true, nil
}
func (s *pvpKickWaitStore) ReleaseLockWithToken(context.Context, string, string, string) (bool, error) {
	return true, nil
}
func (s *pvpKickWaitStore) ImposeLockUntil(ctx context.Context, cat, target string, until time.Time) error {
	if s.failErr.Load() {
		return errors.New("wait store unavailable")
	}
	if cat == timer.CategoryActionWait {
		if until.After(s.waits[target]) {
			s.waits[target] = until
		}
		return nil
	}
	return s.Service.ImposeLockUntil(ctx, cat, target, until)
}

func TestPvPKickGateway(t *testing.T) {
	ctx := context.Background()
	gw := newGatewayFixture(t)
	gw.char.Money = 100
	peer, _ := corecharacter.NewWithOptions("Peer", "job-01", "m", nil)
	peer.ID = "peer"
	peer.PlayerID = gw.char.PlayerID
	peer.Money = 100
	peer.Stats.HP, peer.Stats.MaxHP = 100, 100
	store := &pvpKickWaitStore{
		gatewayFixture: gw,
		Service:        timertest.NewMemoryService(),
		chars:          map[string]corecharacter.Character{"hero": gw.char, "peer": peer},
		waits:          make(map[string]time.Time),
	}
	rooms := pvptest.NewMemoryRoomRepository()
	svc, err := pvp.NewService(rooms, store, pvptest.WithStubs(), pvp.WithTransitionRepository(pvptest.NewMemoryTransitionRepository()), pvp.WithActionWait(playercontext.NewActionWaitImposer(store, 4*time.Second)), pvp.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	pc := contexttest.NewService(store, store, store, StandingIn("town"), pvpDepartureRecovery(svc),
		playercontext.WithActionWait(store, 4*time.Second),
		playercontext.WithActivities(func(ctx context.Context, owner, actor string) ([]playercontext.Activity, error) {
			detail, err := svc.GetCharacterRoom(ctx, actor)
			if err == nil && detail.Room.Status != pvp.StatusDisbanded {
				role := "member"
				actions := []string{"pvp_leave", "pvp_team"}
				if detail.Room.LeaderCharacterID == actor {
					role = "leader"
					actions = append(actions, "pvp_start", "pvp_kick")
				}
				return []playercontext.Activity{{Kind: "pvp", ID: detail.Room.ID, Phase: detail.Room.Status, Round: detail.Room.Round, Role: role, Actions: actions}}, nil
			}
			claim, err := svc.GetCharacterClaim(ctx, actor)
			if err != nil || claim == "" {
				return nil, err
			}
			return []playercontext.Activity{{Kind: "pvp", ID: claim, Phase: "recovery_pending", Role: "member", Actions: []string{"pvp_leave"}}}, nil
		}),
	)
	f := &pvpLeaveFixture{gatewayFixture: gw, service: svc}
	h, err := NewTestHandler(store, store, &struct{ AdventureService }{}, &struct{ ShopService }{}, WithPvP(f), WithPlayerContext(pc))
	if err != nil {
		t.Fatal(err)
	}
	router := h.Router()

	room, err := svc.CreateRoom(ctx, "hero", pvp.CreateRoomRequest{Name: "Lobby", Bet: 20})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.JoinRoom(ctx, "peer", room.Room.ID, ""); err != nil {
		t.Fatal(err)
	}

	// Non-leader is not offered pvp_kick and gets 403 PVP_NOT_LEADER if sent.
	status, raw := gatewayRequest(t, router, "peer", "session", "application/json", `{"action":"pvp_kick","params":{"room_id":"`+room.Room.ID+`","target_character_id":"hero"}}`, nil)
	if status != http.StatusConflict {
		t.Fatalf("expected 409 ACTION_UNAVAILABLE for peer pvp_kick, got %d %s", status, raw)
	}

	// Interrupted wait write keeps pending recovery; peer's next Gateway command recovers and returns 409 ACTION_WAIT.
	store.failErr.Store(true)
	status, raw = gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"pvp_kick","params":{"room_id":"`+room.Room.ID+`","target_character_id":"peer"}}`, nil)
	if status != http.StatusInternalServerError {
		t.Fatalf("expected 500 on wait failure, got %d %s", status, raw)
	}
	store.failErr.Store(false)
	store.waits["hero"] = time.Time{}

	status, raw = gatewayRequest(t, router, "peer", "session", "application/json", `{"action":"pvp_leave","params":{"room_id":"`+room.Room.ID+`"}}`, nil)
	if status != http.StatusConflict || string(raw["error"]) == "" {
		t.Fatalf("expected 409 ACTION_WAIT after pending kick recovery, got %d %s", status, raw)
	}
	var errBody struct {
		Error ErrorDetail `json:"error"`
	}
	_ = json.Unmarshal(raw["error"], &errBody.Error)
	if errBody.Error.Code != "ACTION_WAIT" {
		t.Fatalf("expected ACTION_WAIT, got %s", raw["error"])
	}
	if rem, _ := store.GetRemainingLock(ctx, timer.CategoryActionWait, "peer"); rem <= 55*time.Second || rem > 60*time.Second {
		t.Fatalf("peer wait = %v, want ~60s", rem)
	}
	// PrizePool remains intact (40G = 20G + 20G).
	updated, err := rooms.GetRoom(ctx, room.Room.ID)
	if err != nil || updated.Room.PrizePool != 40 || len(updated.Members) != 1 {
		t.Fatalf("expected PrizePool 40 and 1 member, got %+v err=%v", updated, err)
	}

	// Self-kick and invalid params checks on another peer.
	if _, err := svc.JoinRoom(ctx, "peer", room.Room.ID, ""); err != nil {
		t.Fatal(err)
	}
	status, _ = gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"pvp_kick","params":{"room_id":"`+room.Room.ID+`","target_character_id":"hero"}}`, nil)
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on self-kick, got %d", status)
	}
	status, _ = gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"pvp_kick","params":{"room_id":"`+room.Room.ID+`"}}`, nil)
	if status != http.StatusBadRequest {
		t.Fatalf("expected 400 on missing target_character_id, got %d", status)
	}
}

func TestPvPPlayerInspectGateway(t *testing.T) {
	ctx := context.Background()
	f := &pvpLeaveFixture{gatewayFixture: newGatewayFixture(t)}
	peer, _ := corecharacter.NewWithOptions("Peer", "job-01", "m", nil)
	peer.ID = "peer"
	peer.PlayerID = "peer-owner"
	peer.Stats.HP, peer.Stats.MaxHP = 100, 100
	chars := &multiCharFixture{chars: map[string]corecharacter.Character{"hero": f.char, "peer": peer}}
	rooms := pvptest.NewMemoryRoomRepository()
	svc, err := pvp.NewService(rooms, chars, pvptest.WithStubs(), pvp.WithTransitionRepository(pvptest.NewMemoryTransitionRepository()), pvp.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	f.service = svc
	room, err := svc.CreateRoom(ctx, "hero", pvp.CreateRoomRequest{Name: "Inspect", Bet: 10})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.JoinRoom(ctx, "peer", room.Room.ID, ""); err != nil {
		t.Fatal(err)
	}
	pc := contexttest.NewService(f, f, timertest.NewMemoryService(), StandingIn("town"), playercontext.WithActivities(func(ctx context.Context, owner, actor string) ([]playercontext.Activity, error) {
		detail, err := svc.GetCharacterRoom(ctx, actor)
		if err != nil {
			return nil, nil
		}
		return []playercontext.Activity{{Kind: "pvp", ID: detail.Room.ID, Phase: detail.Room.Status, Round: detail.Room.Round, Role: "leader", Actions: []string{"pvp_leave", "player_inspect"}}}, nil
	}))
	inspector := &pvpInspectStub{}
	h, err := NewTestHandler(f, f, &struct{ AdventureService }{}, &struct{ ShopService }{}, WithPvP(f), WithPlayerContext(pc), WithPlayerInspect(inspector))
	if err != nil {
		t.Fatal(err)
	}
	status, raw := gatewayRequest(t, h.Router(), "hero", "session", "application/json", `{"action":"player_inspect","params":{"target_character_name":"Peer"}}`, nil)
	if status != http.StatusOK || string(raw["success"]) != "true" || !inspector.called {
		t.Fatalf("player_inspect in PvP failed: %d %s", status, raw)
	}
}

type pvpInspectStub struct{ called bool }

func (s *pvpInspectStub) InspectPlayer(_ context.Context, _, targetName string) (PlayerInspection, error) {
	s.called = true
	return PlayerInspection{InspectResult: character.InspectResult{CharacterID: "peer", Name: targetName}, Gems: []string{}, GemNames: []string{}}, nil
}

type pvpKickLogStore struct {
	*pvpKickWaitStore
}

func (s *pvpKickLogStore) Authenticate(_ context.Context, token string) (coreplayer.Player, error) {
	if token == "" {
		return coreplayer.Player{}, coreplayer.ErrAuthentication
	}
	return coreplayer.Player{ID: token}, nil
}

func TestPvPKickPlaceLog(t *testing.T) {
	ctx := context.Background()
	gw := newGatewayFixture(t)
	gw.char.Name = "Hero"
	gw.char.PlayerID = "p-hero"
	gw.char.Money = 100
	peer := corecharacter.Character{ID: "peer", PlayerID: "p-peer", Name: "Peer", Money: 100, Stats: corecharacter.Stats{HP: 100, MaxHP: 100}}
	other := corecharacter.Character{ID: "other", PlayerID: "p-other", Name: "Other", Money: 100, Stats: corecharacter.Stats{HP: 100, MaxHP: 100}}

	store := &pvpKickLogStore{
		pvpKickWaitStore: &pvpKickWaitStore{
			gatewayFixture: gw,
			Service:        timertest.NewMemoryService(),
			chars:          map[string]corecharacter.Character{"hero": gw.char, "peer": peer, "other": other},
			waits:          make(map[string]time.Time),
		},
	}
	rooms := pvptest.NewMemoryRoomRepository()
	placeLog := &fakePlaceLog{byPlace: map[placelog.Place][]placelog.Entry{}}
	svc, err := pvp.NewService(rooms, store, pvptest.WithStubs(), pvp.WithKickLog(kicksTo(placeLog, store)), pvp.WithTransitionRepository(pvptest.NewMemoryTransitionRepository()), pvp.WithActionWait(playercontext.NewActionWaitImposer(store, playercontext.DefaultActionWait)), pvp.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	nav := &gatewayNavigationStore{selection: playercontext.Selection{Destination: "quest"}}
	pc := contexttest.NewService(store, store, store, pvpDepartureRecovery(svc),
		playercontext.WithActionWait(store, playercontext.DefaultActionWait),
		testNavigation(nav, playercontext.SceneDefinition{ID: "town"}, playercontext.SceneDefinition{ID: "quest", Parent: "town"}),
		playercontext.WithActivities(func(ctx context.Context, _, actor string) ([]playercontext.Activity, error) {
			detail, err := svc.GetCharacterRoom(ctx, actor)
			if err != nil || detail.Room.Status == pvp.StatusDisbanded {
				return nil, nil
			}
			actions := []string{"pvp_leave", "pvp_team"}
			role := "member"
			if detail.Room.LeaderCharacterID == actor {
				role = "leader"
				actions = append(actions, "pvp_start", "pvp_kick")
			}
			return []playercontext.Activity{{Kind: "pvp", ID: detail.Room.ID, Phase: detail.Room.Status, Round: detail.Room.Round, Role: role, Actions: actions}}, nil
		}),
	)
	f := &pvpLeaveFixture{gatewayFixture: gw, service: svc}
	h, err := NewTestHandler(store, store, &struct{ AdventureService }{}, &struct{ ShopService }{}, WithParty(&partyLobbyStub{}), WithQuestStages(partyTestStageCatalog{}), WithPvP(f), WithPlayerContext(pc), WithPlaceLog(placeLog))
	if err != nil {
		t.Fatal(err)
	}
	router := h.Router()

	room, err := svc.CreateRoom(ctx, "hero", pvp.CreateRoomRequest{Name: "Arena", Bet: 20})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.JoinRoom(ctx, "peer", room.Room.ID, ""); err != nil {
		t.Fatal(err)
	}

	// Rejected self-kick writes no log row.
	if status, raw := gatewayRequest(t, router, "hero", "p-hero", "application/json", `{"action":"pvp_kick","params":{"room_id":"`+room.Room.ID+`","target_character_id":"hero"}}`, nil); status != http.StatusUnprocessableEntity || !strings.Contains(string(raw["error"]), "You cannot remove yourself from the room.") {
		t.Fatalf("expected 422 self-kick, got %d %s", status, raw)
	}
	if len(placeLog.byPlace) != 0 {
		t.Fatalf("rejected kick wrote log %+v", placeLog.byPlace)
	}

	// Valid kick appends private NPC notice to the quest lobby place log only.
	if status, raw := gatewayRequest(t, router, "hero", "p-hero", "application/json", `{"action":"pvp_kick","params":{"room_id":"`+room.Room.ID+`","target_character_id":"peer"}}`, nil); status != http.StatusOK || !strings.Contains(string(raw["result"]), "Peerを部屋から外しました。") {
		t.Fatalf("kick failed: %d %s", status, raw)
	}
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
	peerCtx := getCtx("peer", "p-peer")
	if len(peerCtx.Scene.PlaceLog) != 1 ||
		!peerCtx.Scene.PlaceLog[0].Private ||
		peerCtx.Scene.PlaceLog[0].SpeakerKind != string(placelog.SpeakerNPC) ||
		peerCtx.Scene.PlaceLog[0].Name != "＠" ||
		peerCtx.Scene.PlaceLog[0].Color != npcColor ||
		peerCtx.Scene.PlaceLog[0].Text != "ArenaのリーダーHeroにより部屋から外されました。" {
		t.Fatalf("kicked peer quest place_log = %+v", peerCtx.Scene.PlaceLog)
	}
	if otherCtx := getCtx("other", "p-other"); len(otherCtx.Scene.PlaceLog) != 0 {
		t.Fatalf("kick notice leaked to third-party viewer: %+v", otherCtx.Scene.PlaceLog)
	}
	questPlace := placelog.Place{Kind: placelog.KindFacility, ID: "quest"}
	roomPlace := placelog.Place{Kind: placelog.KindQuestRoom, ID: room.Room.ID}
	if rows := placeLog.byPlace[roomPlace]; len(placeLog.byPlace) != 2 || len(placeLog.byPlace[questPlace]) != 1 ||
		len(rows) != 1 || rows[0].SpeakerCharacterID != "hero" || rows[0].RecipientCharacterID != "" || rows[0].Text != "＠きっく>Peer Peerを部屋から外しました。" {
		t.Fatalf("unexpected placeLog buckets: %+v", placeLog.byPlace)
	}

	// Best-effort append failure does not fail a committed kick.
	if _, err := svc.JoinRoom(ctx, "other", room.Room.ID, ""); err != nil {
		t.Fatal(err)
	}
	store.waits["hero"] = time.Time{}
	placeLog.err = errors.New("valkey log write failed")
	if status, raw := gatewayRequest(t, router, "hero", "p-hero", "application/json", `{"action":"pvp_kick","params":{"room_id":"`+room.Room.ID+`","target_character_id":"other"}}`, nil); status != http.StatusOK {
		t.Fatalf("kick should succeed despite log append failure: %d %s", status, raw)
	}

	// Leader Gateway retry after wait-write failure recovers peer's wait and posts the notice once.
	placeLog.err = nil
	if _, err := svc.JoinRoom(ctx, "peer", room.Room.ID, ""); err != nil {
		t.Fatal(err)
	}
	store.waits["hero"] = time.Time{}
	store.waits["peer"] = time.Time{}
	store.failErr.Store(true)
	if status, _ := gatewayRequest(t, router, "hero", "p-hero", "application/json", `{"action":"pvp_kick","params":{"room_id":"`+room.Room.ID+`","target_character_id":"peer"}}`, nil); status != http.StatusInternalServerError {
		t.Fatalf("expected 500 on wait write failure, got %d", status)
	}
	if len(placeLog.byPlace[questPlace]) != 1 {
		t.Fatalf("failed kick wrote extra log: %+v", placeLog.byPlace[questPlace])
	}
	store.failErr.Store(false)
	if status, raw := gatewayRequest(t, router, "hero", "p-hero", "application/json", `{"action":"pvp_kick","params":{"room_id":"`+room.Room.ID+`","target_character_id":"peer"}}`, nil); status != http.StatusOK {
		t.Fatalf("gateway recovery retry failed: %d %s", status, raw)
	}
	if rem, _ := store.GetRemainingLock(ctx, timer.CategoryActionWait, "peer"); rem <= 55*time.Second || rem > 60*time.Second {
		t.Fatalf("peer wait after gateway retry = %v, want ~60s", rem)
	}
	if len(placeLog.byPlace[questPlace]) != 2 {
		t.Fatalf("expected notice posted once on pvp_kick gateway retry, got %+v", placeLog.byPlace[questPlace])
	}
}

// かいし rejections carry the legacy texts (vs_player.cgi:75–103,160).
func TestPvPRunRejectionTexts(t *testing.T) {
	for _, tc := range []struct {
		err           error
		status        int
		code, message string
	}{
		{pvp.UnsetColorsError{Names: []string{"A", "B"}}, 422, "PVP_TEAMS_NOT_CONFIGURED", "Team not chosen yet: A, B."},
		{pvp.RoundLimitError{Round: 11}, 422, "PVP_ROUND_LIMIT", "11 rounds passed without a winner. Use Flee to leave the room."},
		{pvp.ErrNeedAtLeastTwoTeams, 422, "PVP_NO_OPPONENT", "There is no opposing party."},
		{pvp.ErrNotRoomLeader, 403, "PVP_NOT_LEADER", "Only the room leader can start the battle."},
		{pvp.ErrMatchFinished, 422, "PVP_MATCH_FINISHED", "The arena battle has ended. Use Flee to leave the room."},
		{pvp.ErrNotDecided, 422, "PVP_NOT_DECIDED", "The arena battle has not been decided yet."},
	} {
		status, detail := runRejection(tc.err)
		if status != tc.status || detail.Code != tc.code || detail.Message != tc.message {
			t.Errorf("%v: %d %+v", tc.err, status, detail)
		}
	}
}

type pvpTeamStub struct {
	PvPService
	calls []string
	err   error
}

type repeatedPvPJoinStub struct{ PvPService }

func (repeatedPvPJoinStub) JoinRoom(_ context.Context, actor, room, _ string) (pvp.RoomDetail, error) {
	return pvp.RoomDetail{Room: pvp.ColosseumRoom{ID: room}, Members: []pvp.RoomMember{
		{RoomID: room, CharacterID: actor, CharacterName: "Hero", BattleActor: corebattle.LifetimeActor{HP: 1234, MaxHP: 2000, MP: 37, MaxMP: 42}},
	}}, nil
}

func TestPvPRepeatedJoinResultOmitsCombatVitality(t *testing.T) {
	h := &Handler{actionCommands: map[string]actionCommand{}}
	pvpJoinCommand(repeatedPvPJoinStub{})(h)
	execute, err := h.actionCommands["pvp_join"].prepare(json.RawMessage(`{"room_id":"r1"}`))
	if err != nil {
		t.Fatal(err)
	}
	result, err := execute(t.Context(), "owner", "hero", playercontext.Result{})
	if err != nil {
		t.Fatal(err)
	}
	if _, logsBet := result.(echoResult); logsBet {
		t.Fatal("a repeated join would handle a bet log or change the action wait")
	}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"character_id":"hero"`) || !strings.Contains(string(raw), `"room":{"id":"r1"`) {
		t.Fatalf("missing lobby metadata: %s", raw)
	}
	for _, field := range []string{`"hp"`, `"max_hp"`, `"mp"`, `"max_mp"`} {
		if strings.Contains(string(raw), field) {
			t.Fatalf("exposed %s: %s", field, raw)
		}
	}
}

func (s *pvpTeamStub) SelectTeam(_ context.Context, actor, room, color string) (pvp.RoomDetail, error) {
	s.calls = append(s.calls, actor+"/"+room+"/"+color)
	return pvp.RoomDetail{Room: pvp.ColosseumRoom{ID: room}}, s.err
}

// ＠ぱーてぃー picks a team before the first round (vs_player.cgi:48–68).
func TestPvPTeamGateway(t *testing.T) {
	for _, tc := range []struct {
		name, params string
		err          error
		status       int
		text         string
	}{
		{"choose", `{"room_id":"r1","team_color":"#FF3333"}`, nil, 200, ""},
		{"unknown color", `{"room_id":"r1","team_color":"red"}`, pvp.ErrInvalidTeamColor, 400, ""},
		{"started", `{"room_id":"r1","team_color":"#FF3333"}`, pvp.ErrMatchAlreadyStarted, 422, "Cannot change teams after the arena battle has started."},
		{"not member", `{"room_id":"r1","team_color":"#FF3333"}`, pvp.ErrCharacterNotInRoom, 403, ""},
		{"missing color", `{"room_id":"r1"}`, nil, 400, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newGatewayFixture(t)
			stub := &pvpTeamStub{err: tc.err}
			pc := contexttest.NewService(f, f, timertest.NewMemoryService(), StandingIn("town"), playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) {
				return []playercontext.Activity{{Kind: "pvp", ID: "r1", Phase: pvp.StatusRecruiting, Role: "member", Actions: []string{"pvp_leave", "pvp_team"}}}, nil
			}))
			log := &fakePlaceLog{}
			router := f.router("rescue_request", timertest.NewMemoryService(), WithPvP(stub), WithPlayerContext(pc), WithPlaceLog(log))
			status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"pvp_team","params":`+tc.params+`}`, nil)
			if status != tc.status || !strings.Contains(string(raw["error"]), tc.text) {
				t.Fatalf("%d %s", status, raw)
			}
			if tc.status != 200 {
				if len(log.rows) != 0 {
					t.Fatalf("refusal logged %+v", log.rows)
				}
				return
			}
			if len(stub.calls) != 1 || stub.calls[0] != "hero/r1/#FF3333" {
				t.Fatalf("calls %v", stub.calls)
			}
			// The choice is logged in the waiting room (vs_player.cgi:57–61).
			if len(log.rows) != 1 || log.places[0] != (placelog.Place{Kind: placelog.KindQuestRoom, ID: "r1"}) ||
				log.rows[0].SpeakerCharacterID != "hero" || log.rows[0].Text != "＠ぱーてぃー>レッド レッドパーティーに加わりました。" {
				t.Fatalf("team log %+v at %+v", log.rows, log.places)
			}
			if !strings.Contains(string(raw["result"]), `"room":{"id":"r1"`) {
				t.Fatalf("result %s", raw["result"])
			}
		})
	}
}

// PvP create and join rejections (quest.cgi:474–566,928–1015).
func TestPvPEntryRejectionTexts(t *testing.T) {
	for _, tc := range []struct {
		err           error
		status        int
		code, message string
	}{
		{pvp.ErrRoomNotFound, 404, "PVP_ROOM_NOT_FOUND", "That arena room has already disbanded. Reload the list."},
		{pvp.ErrInvalidPassword, 403, "PVP_PASSWORD_MISMATCH", "The room password is incorrect."},
		{pvp.ErrRoomNotRecruiting, 409, "PVP_NOT_RECRUITING", "You cannot join an arena battle already in progress."},
		{pvp.ErrRoomFull, 409, "PVP_ROOM_FULL", "The arena room is full."},
		{pvp.ErrInsufficientBetFunds, 422, "PVP_INSUFFICIENT_BET", "You do not have enough gold for this arena's bet."},
		{pvp.ErrInvalidBet, 422, "PVP_INVALID_BET", "Bet must be at least 10 G."},
		{pvp.ErrInvalidMaxMembers, 422, "PVP_INVALID_MEMBERS", "Invalid number of participants."},
		{pvp.ErrInvalidTargetWins, 422, "PVP_INVALID_TARGET_WINS", "Invalid target win count."},
		{pvp.ErrInvalidStage, 422, "PVP_INVALID_STAGE", "Invalid arena."},
		{pvp.ErrNeedJoinNotMet, 422, "PVP_JOIN_CONDITION", "You do not meet the join condition."},
		{pvp.ErrInvalidRoomName, 400, "INVALID_ACTION_PARAMS", "Invalid action parameters."},
	} {
		if status, detail := pvpEntryRejection(tc.err); status != tc.status || detail.Code != tc.code || detail.Message != tc.message {
			t.Errorf("%v: %d %+v", tc.err, status, detail)
		}
	}
}

type failingSavePvPRoomRepo struct {
	pvp.RoomRepository
	failSave atomic.Bool
}

func (r *failingSavePvPRoomRepo) SaveRoom(ctx context.Context, room pvp.ColosseumRoom, members []pvp.RoomMember) error {
	if r.failSave.Load() {
		return errors.New("injected valkey save failure")
	}
	return r.RoomRepository.SaveRoom(ctx, room, members)
}

func TestPvPLeaveRecoveryPlaceLog(t *testing.T) {
	for _, tc := range []struct {
		name         string
		recoverByOwn bool
	}{
		{name: "recovered by own retry", recoverByOwn: true},
		{name: "recovered by another command", recoverByOwn: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			gw := newGatewayFixture(t)
			gw.char.Name, gw.char.PlayerID, gw.char.Color, gw.char.Money = "Hero", "p-hero", "#FF3333", 100
			peer := corecharacter.Character{ID: "peer", PlayerID: "p-peer", Name: "Peer", Color: "#33CCFF", Money: 100, Stats: corecharacter.Stats{HP: 100, MaxHP: 100}}

			store := &pvpKickLogStore{
				pvpKickWaitStore: &pvpKickWaitStore{
					gatewayFixture: gw,
					Service:        timertest.NewMemoryService(),
					chars:          map[string]corecharacter.Character{"hero": gw.char, "peer": peer},
					waits:          make(map[string]time.Time),
				},
			}
			rooms := &failingSavePvPRoomRepo{RoomRepository: pvptest.NewMemoryRoomRepository()}
			placeLog := &fakePlaceLog{byPlace: map[placelog.Place][]placelog.Entry{}}
			svc, err := pvp.NewService(rooms, store, pvptest.WithStubs(), pvp.WithLeaveLog(leavesTo(placeLog)), pvp.WithTransitionRepository(pvptest.NewMemoryTransitionRepository()), pvp.WithTransactionProvider(txtest.Passthrough{}))
			if err != nil {
				t.Fatal(err)
			}
			nav := &gatewayNavigationStore{selection: playercontext.Selection{Destination: "quest"}}
			pc := contexttest.NewService(store, store, store, pvpDepartureRecovery(svc),
				playercontext.WithActionWait(store, playercontext.DefaultActionWait),
				testNavigation(nav, playercontext.SceneDefinition{ID: "town"}, playercontext.SceneDefinition{ID: "quest", Parent: "town"}),
				playercontext.WithActivities(func(ctx context.Context, _, actor string) ([]playercontext.Activity, error) {
					detail, err := svc.GetCharacterRoom(ctx, actor)
					if err != nil || detail.Room.Status == pvp.StatusDisbanded {
						return nil, nil
					}
					return []playercontext.Activity{{Kind: "pvp", ID: detail.Room.ID, Phase: detail.Room.Status, Round: detail.Room.Round, Role: "member", Actions: []string{"pvp_leave", "pvp_team"}}}, nil
				}),
			)
			h, err := NewTestHandler(store, store, &struct{ AdventureService }{}, &struct{ ShopService }{}, WithPvP(svc), WithPlayerContext(pc), WithPlaceLog(placeLog))
			if err != nil {
				t.Fatal(err)
			}
			router := h.Router()

			room, err := svc.CreateRoom(ctx, "hero", pvp.CreateRoomRequest{Name: "Arena", Bet: 20})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := svc.JoinRoom(ctx, "peer", room.Room.ID, ""); err != nil {
				t.Fatal(err)
			}

			rooms.failSave.Store(true)
			if status, _ := gatewayRequest(t, router, "hero", "p-hero", "application/json", `{"action":"pvp_leave","params":{"room_id":"`+room.Room.ID+`"}}`, nil); status != http.StatusInternalServerError {
				t.Fatalf("expected 500 on SaveRoom failure, got %d", status)
			}
			rooms.failSave.Store(false)
			if len(placeLog.byPlace) != 0 {
				t.Fatalf("failed pvp_leave logged prematurely: %+v", placeLog.byPlace)
			}

			if tc.recoverByOwn {
				if status, raw := gatewayRequest(t, router, "hero", "p-hero", "application/json", `{"action":"pvp_leave","params":{"room_id":"`+room.Room.ID+`"}}`, nil); status != http.StatusOK {
					t.Fatalf("pvp_leave retry failed: %d %s", status, raw)
				}
			} else {
				if status, raw := gatewayRequest(t, router, "peer", "p-peer", "application/json", `{"action":"pvp_team","params":{"room_id":"`+room.Room.ID+`","team_color":"#FF3333"}}`, nil); status != http.StatusOK {
					t.Fatalf("pvp_team recovery failed: %d %s", status, raw)
				}
			}

			req := httptest.NewRequest(http.MethodGet, "/api/v1/characters/peer/context", nil)
			req.Header.Set("Authorization", "Bearer p-peer")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("GET context(peer): %d %s", rec.Code, rec.Body.String())
			}
			var out PlayerContextResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			got := out.Scene.PlaceLog
			for i := range got {
				got[i].OccurredAt = time.Time{}
			}
			want := []PlaceLogEntry{
				{SpeakerKind: "npc", Name: "＠", Color: npcColor, Text: "ArenaのリーダーはPeerに引き継がれました。"},
				{SpeakerKind: "character", Name: "Hero", Color: "#FF3333", Text: "＠にげる"},
			}
			if !tc.recoverByOwn {
				want = append([]PlaceLogEntry{{SpeakerKind: "character", Name: "Peer", Color: "#33CCFF", Text: "＠ぱーてぃー>レッド レッドパーティーに加わりました。"}}, want...)
			}
			if !slices.Equal(got, want) {
				t.Fatalf("scene.place_log = %+v, want %+v", got, want)
			}
			// Further retries add nothing.
			writesBefore := placeLog.writes
			res, err := svc.LeaveRoom(ctx, "hero", room.Room.ID)
			wantErr := error(nil)
			if !tc.recoverByOwn {
				wantErr = pvp.ErrCharacterNotInRoom
			}
			if !errors.Is(err, wantErr) || res != (pvp.LeaveResult{}) {
				t.Fatalf("repeated pvp LeaveRoom = %+v, %v; want %v", res, err, wantErr)
			}
			if placeLog.writes != writesBefore {
				t.Fatalf("repeated retry wrote extra place_log rows: %d -> %d", writesBefore, placeLog.writes)
			}
		})
	}
}

func TestPvPKickRecoveryPlaceLog(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name     string
		recovery string // "own", "team", "departure"
	}{
		{name: "leader retry logs both rows once", recovery: "own"},
		{name: "other room command logs both rows once", recovery: "team"},
		{name: "RecoverCharacterDeparture logs both rows once", recovery: "departure"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gw := newGatewayFixture(t)
			gw.char.Name = "Hero"
			gw.char.Color = "#FF3333"
			gw.char.PlayerID = "p-hero"
			gw.char.Money = 100
			peer := corecharacter.Character{ID: "peer", PlayerID: "p-peer", Name: "Peer", Color: "#33CCFF", Money: 100, Stats: corecharacter.Stats{HP: 100, MaxHP: 100}}
			other := corecharacter.Character{ID: "other", PlayerID: "p-other", Name: "Other", Color: "#33FF33", Money: 100, Stats: corecharacter.Stats{HP: 100, MaxHP: 100}}

			store := &pvpKickLogStore{
				pvpKickWaitStore: &pvpKickWaitStore{
					gatewayFixture: gw,
					Service:        timertest.NewMemoryService(),
					chars:          map[string]corecharacter.Character{"hero": gw.char, "peer": peer, "other": other},
					waits:          make(map[string]time.Time),
				},
			}
			rooms := pvptest.NewMemoryRoomRepository()
			placeLog := &fakePlaceLog{byPlace: map[placelog.Place][]placelog.Entry{}}
			svc, err := pvp.NewService(rooms, store, pvptest.WithStubs(), pvp.WithKickLog(kicksTo(placeLog, store)), pvp.WithTransitionRepository(pvptest.NewMemoryTransitionRepository()), pvp.WithActionWait(playercontext.NewActionWaitImposer(store, playercontext.DefaultActionWait)), pvp.WithTransactionProvider(txtest.Passthrough{}))
			if err != nil {
				t.Fatal(err)
			}
			nav := &gatewayNavigationStore{selection: playercontext.Selection{Destination: "quest"}}
			pc := contexttest.NewService(store, store, store, pvpDepartureRecovery(svc),
				playercontext.WithActionWait(store, playercontext.DefaultActionWait),
				testNavigation(nav, playercontext.SceneDefinition{ID: "town"}, playercontext.SceneDefinition{ID: "quest", Parent: "town"}),
				playercontext.WithActivities(func(ctx context.Context, _, actor string) ([]playercontext.Activity, error) {
					detail, err := svc.GetCharacterRoom(ctx, actor)
					if err != nil || detail.Room.Status == pvp.StatusDisbanded {
						return nil, nil
					}
					actions := []string{"pvp_leave", "pvp_team"}
					role := "member"
					if detail.Room.LeaderCharacterID == actor {
						role = "leader"
						actions = append(actions, "pvp_start", "pvp_kick")
					}
					return []playercontext.Activity{{Kind: "pvp", ID: detail.Room.ID, Phase: detail.Room.Status, Round: detail.Room.Round, Role: role, Actions: actions}}, nil
				}),
			)

			h, err := NewTestHandler(store, store, &struct{ AdventureService }{}, &struct{ ShopService }{}, WithParty(&partyLobbyStub{}), WithQuestStages(partyTestStageCatalog{}), WithPvP(svc), WithPlayerContext(pc), WithPlaceLog(placeLog))
			if err != nil {
				t.Fatal(err)
			}
			router := h.Router()

			room, err := svc.CreateRoom(ctx, "hero", pvp.CreateRoomRequest{Name: "Arena", Bet: 20})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := svc.JoinRoom(ctx, "peer", room.Room.ID, ""); err != nil {
				t.Fatal(err)
			}
			if _, err := svc.JoinRoom(ctx, "other", room.Room.ID, ""); err != nil {
				t.Fatal(err)
			}

			store.failErr.Store(true)
			if status, _ := gatewayRequest(t, router, "hero", "p-hero", "application/json", `{"action":"pvp_kick","params":{"room_id":"`+room.Room.ID+`","target_character_id":"peer"}}`, nil); status != http.StatusInternalServerError {
				t.Fatalf("expected 500 on wait write failure, got %d", status)
			}
			store.failErr.Store(false)
			if len(placeLog.byPlace) != 0 {
				t.Fatalf("failed pvp_kick logged prematurely: %+v", placeLog.byPlace)
			}

			switch tc.recovery {
			case "own":
				store.waits["hero"] = time.Time{}
				if status, raw := gatewayRequest(t, router, "hero", "p-hero", "application/json", `{"action":"pvp_kick","params":{"room_id":"`+room.Room.ID+`","target_character_id":"peer"}}`, nil); status != http.StatusOK {
					t.Fatalf("pvp_kick retry failed: %d %s", status, raw)
				}
			case "team":
				if status, raw := gatewayRequest(t, router, "other", "p-other", "application/json", `{"action":"pvp_team","params":{"room_id":"`+room.Room.ID+`","team_color":"#FF3333"}}`, nil); status != http.StatusOK {
					t.Fatalf("pvp_team recovery failed: %d %s", status, raw)
				}
			case "departure":
				if err := svc.RecoverCharacterDeparture(ctx, "peer"); err != nil {
					t.Fatalf("RecoverCharacterDeparture: %v", err)
				}
			}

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

			peerCtx := getCtx("peer", "p-peer")
			if len(peerCtx.Scene.PlaceLog) != 1 ||
				!peerCtx.Scene.PlaceLog[0].Private ||
				peerCtx.Scene.PlaceLog[0].SpeakerKind != string(placelog.SpeakerNPC) ||
				peerCtx.Scene.PlaceLog[0].Name != "＠" ||
				peerCtx.Scene.PlaceLog[0].Color != npcColor ||
				peerCtx.Scene.PlaceLog[0].Text != "ArenaのリーダーHeroにより部屋から外されました。" {
				t.Fatalf("kicked peer quest place_log = %+v", peerCtx.Scene.PlaceLog)
			}

			otherCtx := getCtx("other", "p-other")
			gotRoom := otherCtx.Scene.PlaceLog
			for i := range gotRoom {
				gotRoom[i].OccurredAt = time.Time{}
			}
			wantRoom := []PlaceLogEntry{
				{SpeakerKind: "character", Name: "Hero", Color: "#FF3333", Text: "＠きっく>Peer Peerを部屋から外しました。"},
			}
			if tc.recovery == "team" {
				wantRoom = append([]PlaceLogEntry{{SpeakerKind: "character", Name: "Other", Color: "#33FF33", Text: "＠ぱーてぃー>レッド レッドパーティーに加わりました。"}}, wantRoom...)
			}
			if !slices.Equal(gotRoom, wantRoom) {
				t.Fatalf("waiting room place_log = %+v, want %+v", gotRoom, wantRoom)
			}

			// Further leader retry returns 422 PVP_NOT_IN_ROOM and writes nothing.
			writesBefore := placeLog.writes
			store.waits["hero"] = time.Time{}
			if status, raw := gatewayRequest(t, router, "hero", "p-hero", "application/json", `{"action":"pvp_kick","params":{"room_id":"`+room.Room.ID+`","target_character_id":"peer"}}`, nil); status != http.StatusUnprocessableEntity || !strings.Contains(string(raw["error"]), "PVP_NOT_IN_ROOM") {
				t.Fatalf("subsequent pvp_kick retry = %d %s; want 422 PVP_NOT_IN_ROOM", status, raw)
			}
			if placeLog.writes != writesBefore {
				t.Fatalf("subsequent retry wrote extra place_log rows: %d -> %d", writesBefore, placeLog.writes)
			}
		})
	}
}
