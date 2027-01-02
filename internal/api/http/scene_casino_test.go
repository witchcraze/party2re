package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/casino"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/testutil/casinotest"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
	vk "github.com/witchcraze/party2re/internal/valkey"
)

// casinoSceneAccounts starts every character with 1000 coins.
type casinoSceneAccounts struct {
	err          error
	coins        map[string]int64
	accountReads int
}

type casinoActivityProjection struct {
	CasinoService
	view *casino.RoomView
}

func (r *casinoActivityProjection) GetRoomView(context.Context, string, string, string) (*casino.RoomView, error) {
	return r.view, nil
}
func (r *casinoActivityProjection) GetAccount(context.Context, string) (casino.Account, error) {
	return casino.Account{}, nil
}
func (r *casinoSceneAccounts) GetAccount(_ context.Context, id string) (casino.Account, error) {
	r.accountReads++
	if r.coins == nil {
		r.coins = map[string]int64{}
	}
	if _, ok := r.coins[id]; !ok {
		r.coins[id] = 1000
	}
	return casino.Account{CharacterID: id, Coins: r.coins[id]}, r.err
}
func (r *casinoSceneAccounts) GetAccountForUpdate(ctx context.Context, id string) (casino.Account, error) {
	return r.GetAccount(ctx, id)
}
func (r *casinoSceneAccounts) AdjustCoins(ctx context.Context, id string, delta int64) (casino.Account, error) {
	if _, err := r.GetAccount(ctx, id); err != nil {
		return casino.Account{}, err
	}
	if delta < 0 && r.coins[id] < -delta {
		return casino.Account{}, casino.ErrInsufficientCoins
	}
	r.coins[id] += delta
	return casino.Account{CharacterID: id, Coins: r.coins[id]}, nil
}
func (r *casinoSceneAccounts) DeductBetAndCreditPayout(ctx context.Context, id string, bet, payout int64) (casino.Account, error) {
	return r.AdjustCoins(ctx, id, payout-bet)
}

func (r *casinoSceneAccounts) DebitCardBet(ctx context.Context, id string, bet int64) (casino.Account, error) {
	if _, err := r.GetAccount(ctx, id); err != nil {
		return casino.Account{}, err
	}
	r.coins[id] -= bet
	return casino.Account{CharacterID: id, Coins: r.coins[id]}, nil
}

type casinoSceneCharacters struct {
	casino.CharacterRepository
	f           *gatewayFixture
	err         error
	batchReads  int
	singleReads int
}

func (r *casinoSceneCharacters) displayName(id string) string {
	if id == "hero" {
		return r.f.char.Name
	}
	return "Display:" + strings.TrimPrefix(id, "peer-")
}

func (r *casinoSceneCharacters) FindByID(ctx context.Context, id string) (corecharacter.Character, error) {
	r.f.checkContext(ctx)
	if id != "hero" {
		r.singleReads++
	}
	if r.err != nil {
		return corecharacter.Character{}, r.err
	}
	if id == "hero" {
		return r.f.char, nil
	}
	return corecharacter.Character{ID: id, PlayerID: "peer-owner", Name: r.displayName(id)}, nil
}

func (r *casinoSceneCharacters) FindNamesByIDs(ctx context.Context, ids []string) (map[string]string, error) {
	r.f.checkContext(ctx)
	r.batchReads++
	if r.err != nil {
		return nil, r.err
	}
	names := make(map[string]string, len(ids))
	for _, id := range ids {
		names[id] = r.displayName(id)
	}
	return names, nil
}

func (r *casinoSceneCharacters) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return r.FindByID(ctx, id)
}
func (r *casinoSceneCharacters) Update(_ context.Context, c corecharacter.Character) error {
	if c.ID == "hero" {
		r.f.char = c
	}
	return nil
}

type casinoSceneReads struct {
	CasinoService
	f         *gatewayFixture
	err       error
	viewErr   error
	viewReads int
	mutated   func()
	mutation  int
	// missedRecoveries makes that many preflight recoveries see no claim, as when a
	// concurrent kick commits its departure just after the preflight.
	missedRecoveries int
	departures       *casino.Service
}

func (r *casinoSceneReads) RecoverCharacterDeparture(ctx context.Context, characterID string) error {
	if r.missedRecoveries > 0 {
		r.missedRecoveries--
		return nil
	}
	return r.departures.RecoverCharacterDeparture(ctx, characterID)
}

func (r *casinoSceneReads) RenewRoom(ctx context.Context, roomID, characterID string, publish func(context.Context) error) error {
	if renewer, ok := r.CasinoService.(interface {
		RenewRoom(context.Context, string, string, func(context.Context) error) error
	}); ok {
		return renewer.RenewRoom(ctx, roomID, characterID, publish)
	}
	return nil
}

// Room mutations count executions and may fail the observations that follow.
func (r *casinoSceneReads) afterMutation(err error) error {
	r.mutation++
	if err == nil && r.mutated != nil {
		r.mutated()
	}
	return err
}
func (r *casinoSceneReads) JoinRoom(ctx context.Context, room, actor, password string) (*casino.RoomDetail, error) {
	detail, err := r.CasinoService.JoinRoom(ctx, room, actor, password)
	return detail, r.afterMutation(err)
}
func (r *casinoSceneReads) StartGame(ctx context.Context, room, actor string) (*casino.RoomDetail, error) {
	detail, err := r.CasinoService.StartGame(ctx, room, actor)
	return detail, r.afterMutation(err)
}
func (r *casinoSceneReads) LeaveRoom(ctx context.Context, room, actor string) (*casino.RoundOutcome, error) {
	outcome, err := r.CasinoService.LeaveRoom(ctx, room, actor)
	return outcome, r.afterMutation(err)
}

func (r *casinoSceneReads) ListRooms(ctx context.Context) ([]casino.RoomSummary, error) {
	r.f.checkContext(ctx)
	if r.err != nil {
		return nil, r.err
	}
	return r.CasinoService.ListRooms(ctx)
}
func (r *casinoSceneReads) ListRoomPage(ctx context.Context, offset, limit int) ([]casino.RoomSummary, bool, error) {
	r.f.checkContext(ctx)
	if r.err != nil {
		return nil, false, r.err
	}
	return r.CasinoService.ListRoomPage(ctx, offset, limit)
}
func (r *casinoSceneReads) GetRoomSummary(ctx context.Context, roomID string) (*casino.RoomSummary, error) {
	r.f.checkContext(ctx)
	if r.err != nil {
		return nil, r.err
	}
	return r.CasinoService.GetRoomSummary(ctx, roomID)
}
func (r *casinoSceneReads) GetRoomView(ctx context.Context, room, owner, actor string) (*casino.RoomView, error) {
	r.viewReads++
	r.f.checkContext(ctx)
	if owner != "owner" || actor != "hero" {
		r.f.t.Fatal("lost authenticated viewer")
	}
	if r.viewErr != nil {
		return nil, r.viewErr
	}
	return r.CasinoService.GetRoomView(ctx, room, owner, actor)
}

type casinoSceneFixture struct {
	*gatewayFixture
	rooms      *casinotest.MemoryRoomRepository
	accounts   *casinoSceneAccounts
	characters *casinoSceneCharacters
	service    *casino.Service
	reads      *casinoSceneReads
	store      *gatewayNavigationStore
	waits      *timer.Service // non-nil enables the legacy action wait
	facts      []playercontext.Activity
}

func newCasinoSceneFixture(t *testing.T, extraOpts ...casino.Option) *casinoSceneFixture {
	f := &casinoSceneFixture{gatewayFixture: newGatewayFixture(t), rooms: casinotest.NewMemoryRoomRepository(), accounts: &casinoSceneAccounts{}, store: &gatewayNavigationStore{selection: playercontext.Selection{Destination: "casino"}}}
	f.characters = &casinoSceneCharacters{f: f.gatewayFixture}
	var err error
	opts := append([]casino.Option{casino.WithTransactionProvider(txtest.Passthrough{}),
		casino.WithDepartureRepository(casinotest.NewMemoryDepartureRepository()), casino.WithRoomRepository(f.rooms), casino.WithCharacterRepository(f.characters),
	}, extraOpts...)
	f.service, err = casino.NewService(f.accounts, append([]casino.Option{casinotest.WithStubs()}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	f.reads = &casinoSceneReads{CasinoService: f.service, departures: f.service, f: f.gatewayFixture}
	return f
}

func casinoDepartureRecovery(recover func(context.Context, string) error) func(*playercontext.Service) {
	return playercontext.WithDepartureRecovery(playercontext.DepartureRecovery{Recover: recover, Unfinished: func(_ context.Context, _ string, queryErr error) (bool, error) {
		return errors.Is(queryErr, casino.ErrDepartureRecovery), nil
	}})
}

// unpaced lets one test play move after move: it grants every wait and keeps none.
type unpaced struct{ playercontext.ActionWaitWriter }

func (unpaced) TryLockWithToken(context.Context, string, string, string, time.Duration) (bool, error) {
	return true, nil
}

func (unpaced) ReleaseLockWithToken(context.Context, string, string, string) (bool, error) {
	return true, nil
}

func (f *casinoSceneFixture) router(options ...Option) http.Handler {
	scene := playercontext.SceneDefinition{ID: "casino", Parent: "town", Pageable: true, SubjectKind: "room", SubjectAvailable: func(ctx context.Context, _, id string) (bool, error) {
		rows, err := f.service.ListRooms(ctx)
		return slices.ContainsFunc(rows, func(r casino.RoomSummary) bool { return r.ID == id }), err
	}}
	var timers timer.Service = timertest.NewMemoryService()
	wait := playercontext.WithActionWait(unpaced{}, 0)
	if f.waits != nil {
		timers, wait = *f.waits, playercontext.WithActionWait(*f.waits, playercontext.DefaultActionWait)
	}
	pc := contexttest.NewService(f.gatewayFixture, timers, testNavigation(f.store, playercontext.SceneDefinition{ID: "town"}, scene), playercontext.WithActivities(f.readActivities), wait,
		casinoDepartureRecovery(f.reads.RecoverCharacterDeparture))
	opts := []Option{WithPlayerContext(pc), WithCasino(f.reads)}
	opts = append(opts, options...)
	return f.gatewayFixture.router("rescue_request", timertest.NewMemoryService(), opts...)
}

func (f *casinoSceneFixture) readActivities(ctx context.Context, owner, actor string) ([]playercontext.Activity, error) {
	if f.facts != nil {
		return f.facts, nil
	}
	return playercontext.ActivitySources{f.service}.Read(ctx, owner, actor)
}

var testCasinoSecretHash = sync.OnceValues(func() (string, error) {
	return coreplayer.HashPassword("secret")
})

func (f *casinoSceneFixture) room(id string, game casino.GameType, actor bool) {
	f.t.Helper()
	ctx := context.Background()
	leader := "peer-" + id
	if actor {
		leader = "hero"
	}
	hash, err := testCasinoSecretHash()
	if err != nil {
		f.t.Fatal(err)
	}
	r := casino.Room{ID: id, Name: id, GameType: game, Status: casino.RoomStatusWaiting, LeaderCharacterID: leader, Rate: 10, MaxPlayers: 8, Speed: casino.SpeedNormal, HasPassword: true, PasswordHash: hash, AllowSpectators: true, UpdatedAt: time.Now()}
	if err := f.rooms.CreateRoom(ctx, r, casino.RoomMember{RoomID: id, CharacterID: leader, Card: 2}); err != nil {
		f.t.Fatal(err)
	}
	if actor {
		if err := f.rooms.AddMember(ctx, casino.RoomMember{RoomID: id, CharacterID: "peer", Card: 7, Action: "high"}); err != nil {
			f.t.Fatal(err)
		}
	}
}

func TestCasinoLobbySelectionPagingAndMenus(t *testing.T) {
	f := newCasinoSceneFixture(t)
	for i := range 23 {
		f.room(fmt.Sprintf("room-%02d", i), casino.GameTypeHighLow, false)
	}
	if err := f.rooms.AddMember(context.Background(), casino.RoomMember{RoomID: "room-00", CharacterID: "peer-guest-00", Card: 5, Action: "call"}); err != nil {
		t.Fatal(err)
	}
	if err := f.rooms.AddMember(context.Background(), casino.RoomMember{RoomID: "room-00", CharacterID: "peer-spec-00", IsSpectator: true, Card: -1}); err != nil {
		t.Fatal(err)
	}
	router := f.router()
	f.characters.batchReads, f.characters.singleReads = 0, 0
	status, response := navigationGET(t, router)
	data := decodeSceneData[CasinoLobbySceneData](t, response)
	if status != 200 || response.Scene.Support.Observation != "details" || len(data.Rooms) != 20 || data.Page.Next == nil || data.WindowLimit != 100 || data.Menu.Coins != 1000 || data.Menu.GoldPerCoin != 20 || len(data.Menu.Prizes) != 18 || !reflect.DeepEqual(data.Menu.SlotBetRates, []int64{1, 10, 50, 100}) {
		t.Fatalf("lobby: %d %+v", status, data)
	}
	if f.characters.batchReads != 1 || f.characters.singleReads != 0 {
		t.Fatalf("lobby page name reads = (batch=%d, single=%d), want (1, 0)", f.characters.batchReads, f.characters.singleReads)
	}
	for i, row := range data.Rooms {
		wantID := fmt.Sprintf("room-%02d", i)
		wantLeader := "Display:" + wantID
		wantMembers := []string{wantLeader}
		if i == 0 {
			wantMembers = append(wantMembers, "Display:guest-00")
		}
		if row.ID != wantID || row.LeaderName != wantLeader || !reflect.DeepEqual(row.MemberNames, wantMembers) || row.SelectParams != (playercontext.Subject{Kind: "room", ID: row.ID}) {
			t.Fatalf("row: %+v", row)
		}
	}
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_page","params":{"destination":"casino","offset":20,"limit":20}}`, nil)
	if status != 200 {
		t.Fatalf("page: %d %s", status, raw)
	}
	_, response = navigationGET(t, router)
	data = decodeSceneData[CasinoLobbySceneData](t, response)
	if len(data.Rooms) != 3 || data.Page.Next != nil {
		t.Fatalf("last page: %+v", data)
	}
	status, raw = gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_select","params":{"target_kind":"room","target_id":"room-00"}}`, nil)
	if status != 200 || string(raw["success"]) != "true" {
		t.Fatalf("select: %d %s", status, raw)
	}
	var refreshed PlayerContextResponse
	if err := json.Unmarshal(raw["context"], &refreshed); err != nil {
		t.Fatal(err)
	}
	f.characters.batchReads, f.characters.singleReads = 0, 0
	_, response = navigationGET(t, router)
	selected := decodeSceneData[CasinoSelectedSceneData](t, response)
	if !reflect.DeepEqual(refreshed.Scene, response.Scene) || response.Scene.Kind != "subject" || selected.Room.ID != "room-00" || selected.Room.LeaderName != "Display:room-00" || !reflect.DeepEqual(selected.Room.MemberNames, []string{"Display:room-00", "Display:guest-00"}) || selected.JoinParams.RoomID != "room-00" || selected.SpectateParams == nil || f.store.writes != 2 {
		t.Fatalf("selection: %+v", response)
	}
	if f.characters.batchReads != 1 || f.characters.singleReads != 0 {
		t.Fatalf("selected room name reads = (batch=%d, single=%d), want (1, 0)", f.characters.batchReads, f.characters.singleReads)
	}
	serialized, err := json.Marshal(response.Scene.Data)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"members", "card", "pot", "leader_character_id", "peer-room-00", "peer-guest-00", "peer-spec-00", "Display:spec-00"} {
		if strings.Contains(string(serialized), secret) {
			t.Fatalf("selected summary leaked: %s", serialized)
		}
	}
	if _, err := f.service.GetRoomView(context.Background(), "room-00", "owner", "hero"); !errors.Is(err, casino.ErrRoomViewForbidden) {
		t.Fatalf("selection granted admission: %v", err)
	}
	// Another client overwrites only ordinary selection; reads do not renew it.
	if status, _ := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_back","params":{}}`, nil); status != 200 {
		t.Fatal(status)
	}
	if status, _ := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_select","params":{"target_kind":"room","target_id":"room-01"}}`, nil); status != 200 {
		t.Fatal(status)
	}
	_, response = navigationGET(t, router)
	if response.Scene.Subject.ID != "room-01" || f.store.writes != 4 {
		t.Fatal("clients did not share last selection")
	}
	f.char.JobID = "job-46"
	f.accounts.coins["hero"] = 5
	f.store.selection = playercontext.Selection{Destination: "casino", Offset: 1000000, Limit: 100}
	_, response = navigationGET(t, router)
	data = decodeSceneData[CasinoLobbySceneData](t, response)
	if data.Rooms == nil || len(data.Rooms) != 0 || len(data.Menu.SlotBetRates) != 5 || data.Menu.Coins != 5 {
		t.Fatalf("empty/menu: %+v", data)
	}
}

func TestCasinoActualRoomMaskingRolesAndConflicts(t *testing.T) {
	for _, game := range []casino.GameType{casino.GameTypeIndian, casino.GameTypeHighLow, casino.GameTypeDoppel} {
		for _, role := range []string{"leader", "member", "spectator"} {
			t.Run(string(game)+"/"+role, func(t *testing.T) {
				f := newCasinoSceneFixture(t)
				f.accounts.coins = map[string]int64{"hero": 5}
				f.room("active", game, true)
				ctx := context.Background()
				r, err := f.rooms.GetRoom(ctx, "active")
				if err != nil {
					t.Fatal(err)
				}
				r.Round, r.Status = 1, casino.RoomStatusInProgress
				if game == casino.GameTypeDoppel {
					r.StartingPlayerCount = 2
				}
				if role == "member" {
					r.LeaderCharacterID = "peer"
				}
				if err := f.rooms.UpdateRoom(ctx, *r); err != nil {
					t.Fatal(err)
				}
				if role == "spectator" {
					m, err := f.rooms.GetMember(ctx, "active", "hero")
					if err != nil {
						t.Fatal(err)
					}
					m.IsSpectator = true
					if err := f.rooms.UpdateMember(ctx, *m); err != nil {
						t.Fatal(err)
					}
				}
				actions := []string{"casino_room_leave"}
				if role != "spectator" {
					actions = append(actions, "casino_room_action")
				}
				f.facts = []playercontext.Activity{{Kind: "casino", ID: "active", Role: role, Phase: string(r.Status), Round: 1, Actions: actions}}
				f.store.loadErr = errors.New("selection must not be read")
				router := f.router()
				status, response := navigationGET(t, router)
				data := decodeSceneData[ActivitySceneData](t, response)
				view, err := f.service.GetRoomView(ctx, "active", "owner", "hero")
				if err != nil {
					t.Fatal(err)
				}
				for i := range view.Members {
					view.Members[i].Icon = "chr_098"
				}
				if status != 200 || data.Casino == nil || data.Casino.Coins != 5 || !reflect.DeepEqual(data.Casino.View, *view) || data.Casino.Controls.Role != role || f.store.writes != 0 {
					t.Fatalf("active: %d %+v", status, data)
				}
				if role == "spectator" && len(data.Casino.Controls.Actions) != 0 {
					t.Fatal("spectator can play")
				}
				status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"rescue_request","params":{"reason":"observe"}}`, nil)
				var refreshed PlayerContextResponse
				if err := json.Unmarshal(raw["context"], &refreshed); err != nil {
					t.Fatal(err)
				}
				if status != 200 || !reflect.DeepEqual(refreshed.Scene, response.Scene) {
					t.Fatalf("active GET/refresh differs: %d %s", status, raw)
				}
				var offered []string
				for _, a := range response.AvailableActions {
					if strings.HasPrefix(a.Action, "casino_") {
						if a.ParamsTemplate["room_id"] != "active" {
							t.Fatalf("room not bound: %+v", a)
						}
						offered = append(offered, a.Action)
					}
				}
				if !reflect.DeepEqual(offered, actions) {
					t.Fatalf("offered %v, want %v", offered, actions)
				}
				f.facts = append(f.facts, playercontext.Activity{Kind: "pvp", ID: "conflict", Role: "member", Phase: "recruiting", Actions: []string{}})
				status, response = navigationGET(t, router)
				data = decodeSceneData[ActivitySceneData](t, response)
				if status != 200 || response.Scene.Kind != "activity_conflict" || len(data.Activities) != 2 || data.Casino == nil || len(data.Casino.Controls.Actions) != 0 {
					t.Fatalf("conflict: %+v", response)
				}
			})
		}
	}
}

func TestCasinoObservationFailuresAndMissingSelection(t *testing.T) {
	f := newCasinoSceneFixture(t)
	f.room("room", casino.GameTypeIndian, false)
	router := f.router()
	for _, set := range []func(error){func(e error) { f.accounts.err = e }, func(e error) { f.reads.err = e }} {
		set(errors.New("required source failed"))
		if status, _ := navigationGET(t, router); status != 500 {
			t.Fatalf("partial observation: %d", status)
		}
		set(nil)
	}
	f.store.selection.Subject = playercontext.Subject{Kind: "room", ID: "missing"}
	if status, response := navigationGET(t, router); status != 200 || response.Scene.Kind != "selection_unavailable" || f.store.writes != 0 {
		t.Fatalf("missing: %d %+v", status, response)
	}
	for _, tc := range []struct {
		actor, token string
		status       int
	}{{"hero", "", 401}, {"other", "session", 403}, {"missing", "session", 404}} {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/characters/"+tc.actor+"/context", nil)
		r.Header.Set("Authorization", "Bearer "+tc.token)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("ownership: %d %s", w.Code, w.Body.String())
		}
	}
	f.store.selection = playercontext.Selection{Destination: "town"}
	f.store.afterSave = func() { f.accounts.err = errors.New("refresh failed") }
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_enter","params":{"destination":"casino"}}`, nil)
	if status != 200 || string(raw["success"]) != "true" || string(raw["context"]) != "null" || f.store.writes != 1 {
		t.Fatalf("known selection lost: %d %s", status, raw)
	}
	f.accounts.err = nil
	if status, _ := navigationGET(t, router); status != 200 || f.store.writes != 1 {
		t.Fatal("GET recovery replayed selection")
	}
}

func TestCasinoGatewayPreservesAdmissionAndEntryGatesAcrossRenewal(t *testing.T) {
	if os.Getenv("PARTY2_VALKEY_ADDR") == "" {
		t.Skip("PARTY2_VALKEY_ADDR is not configured")
	}
	client, err := vk.NewClientWithConfig(vk.ConfigFromEnvironment())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)

	ctx := context.Background()
	f := newCasinoSceneFixture(t)
	roomRepo, err := casino.NewValkeyRoomRepository(client, f.characters)
	if err != nil {
		t.Fatal(err)
	}
	f.service, err = casino.NewService(f.accounts, casinotest.WithStubs(), casino.WithTransactionProvider(txtest.Passthrough{}), casino.WithRoomRepository(roomRepo), casino.WithCharacterRepository(f.characters))
	if err != nil {
		t.Fatal(err)
	}
	f.reads = &casinoSceneReads{CasinoService: f.service, departures: f.service, f: f.gatewayFixture}
	router := f.router()

	prefix := "http1091-" + id.New()[:8]
	roomID := prefix + "-room"
	peerID := prefix + "-peer"
	for _, actor := range []string{"hero", peerID} {
		if err := client.Do(ctx, client.B().Del().Key(casino.DefaultCharacterKeyPrefix+actor).Build()).Error(); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		bg := context.Background()
		if err := client.Do(bg, client.B().Zrem().Key(casino.DefaultRoomsActiveIndexKey).Member(roomID).Build()).Error(); err != nil {
			t.Errorf("cleanup ZREM %s %s: %v", casino.DefaultRoomsActiveIndexKey, roomID, err)
		}
		for _, key := range []string{casino.DefaultRoomKeyPrefix + roomID, casino.DefaultCharacterKeyPrefix + "hero", casino.DefaultCharacterKeyPrefix + peerID} {
			if err := client.Do(bg, client.B().Del().Key(key).Build()).Error(); err != nil {
				t.Errorf("cleanup DEL %s: %v", key, err)
			}
		}
	})

	now := time.Now().UTC()
	r := casino.Room{
		ID: roomID, Name: "Gateway-" + prefix, GameType: casino.GameTypeIndian, Status: casino.RoomStatusWaiting,
		LeaderCharacterID: peerID, Rate: 10, MaxPlayers: 4, Speed: casino.SpeedFast, AllowSpectators: true, CreatedAt: now, UpdatedAt: now,
	}
	if err := roomRepo.CreateRoom(ctx, r, casino.RoomMember{RoomID: roomID, CharacterID: peerID, Action: casino.MemberWaiting, Card: 2, JoinedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := roomRepo.AddMember(ctx, casino.RoomMember{RoomID: roomID, CharacterID: "hero", Action: casino.MemberWaiting, Card: 5, JoinedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}

	// Shorten hero's mapping to 60s, then let peer's room activity renew the room.
	heroKey := casino.DefaultCharacterKeyPrefix + "hero"
	if err := client.Do(ctx, client.B().Expire().Key(heroKey).Seconds(60).Build()).Error(); err != nil {
		t.Fatal(err)
	}
	if err := roomRepo.UpdateMember(ctx, casino.RoomMember{RoomID: roomID, CharacterID: peerID, Action: casino.MemberWaiting, Card: 2, JoinedAt: now, UpdatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	ttl, err := client.Do(ctx, client.B().Ttl().Key(heroKey).Build()).AsInt64()
	if err != nil || ttl <= 60 {
		t.Fatalf("expected hero mapping TTL > 60 after peer activity, got %d err=%v", ttl, err)
	}
	// Advance past the original 60s admission deadline.
	if err := client.Do(ctx, client.B().Expire().Key(heroKey).Seconds(ttl-61).Build()).Error(); err != nil {
		t.Fatal(err)
	}

	status, response := navigationGET(t, router)
	data := decodeSceneData[ActivitySceneData](t, response)
	if status != 200 || response.Scene.LocationID != "casino" || response.Scene.Kind != "activity" || data.Casino == nil || data.Casino.View.Room.ID != roomID || len(data.Activities) != 1 {
		t.Fatalf("expected active casino scene across original admission deadline, got status=%d scene=%+v data=%+v", status, response.Scene, data)
	}
	for _, gated := range []string{"scene_enter", "casino_room_create", "casino_room_join", "casino_room_spectate"} {
		if slices.ContainsFunc(response.AvailableActions, func(a ContextAction) bool { return a.Action == gated }) {
			t.Fatalf("expected %s to be gated while admitted in live room: %+v", gated, response.AvailableActions)
		}
	}
	if gateStatus, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_enter","params":{"destination":"town"}}`, nil); gateStatus != http.StatusConflict {
		t.Fatalf("expected ordinary scene_enter gate 409 across original admission deadline, got %d %s", gateStatus, raw)
	}

	// GET must not renew TTL beyond the remaining deadline.
	if err := client.Do(ctx, client.B().Expire().Key(heroKey).Seconds(45).Build()).Error(); err != nil {
		t.Fatal(err)
	}
	if status, _ := navigationGET(t, router); status != 200 {
		t.Fatalf("GET status=%d", status)
	}
	if afterTTL, err := client.Do(ctx, client.B().Ttl().Key(heroKey).Build()).AsInt64(); err != nil || afterTTL > 45 {
		t.Fatalf("GET renewed hero mapping TTL=%d err=%v", afterTTL, err)
	}

	// Leave/removal clears admission; saved room selection never grants or repairs membership.
	f.store.selection = playercontext.Selection{Destination: "casino", Subject: playercontext.Subject{Kind: "room", ID: roomID}}
	if err := roomRepo.RemoveMember(ctx, roomID, "hero"); err != nil {
		t.Fatal(err)
	}
	status, response = navigationGET(t, router)
	if status != 200 || response.Scene.Kind != "subject" || response.Scene.LocationID != "casino" {
		t.Fatalf("expected ordinary selected room summary after removal, got status=%d scene=%+v", status, response.Scene)
	}
	if !slices.ContainsFunc(response.Scene.Support.Actions, func(a SceneActionSupport) bool { return a.Action == "casino_room_join" }) {
		t.Fatalf("expected casino_room_join support candidate restored after removal: %+v", response.Scene.Support.Actions)
	}
	if gateStatus, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_enter","params":{"destination":"town"}}`, nil); gateStatus != http.StatusOK {
		t.Fatalf("expected ordinary scene_enter gate lifted after removal, got %d %s", gateStatus, raw)
	}

	// Unreadable blank mapping must return 500, not false idle.
	if err := client.Do(ctx, client.B().Set().Key(heroKey).Value("").Ex(timer.DefaultIdleTimeout).Build()).Error(); err != nil {
		t.Fatal(err)
	}
	if status, _ := navigationGET(t, router); status != 500 {
		t.Fatalf("expected 500 on unreadable mapping, got %d", status)
	}
}

type countingCasinoRoomRepo struct {
	*casinotest.MemoryRoomRepository
	charRoomReads int
	roomReads     int
	charRoomErr   error
}

func (r *countingCasinoRoomRepo) GetCharacterRoom(ctx context.Context, characterID string) (string, error) {
	r.charRoomReads++
	if r.charRoomErr != nil {
		return "", r.charRoomErr
	}
	return r.MemoryRoomRepository.GetCharacterRoom(ctx, characterID)
}

func (r *countingCasinoRoomRepo) GetRoom(ctx context.Context, roomID string) (*casino.Room, error) {
	r.roomReads++
	return r.MemoryRoomRepository.GetRoom(ctx, roomID)
}

func TestCasinoContextSharesSingleRoomObservation(t *testing.T) {
	f := newCasinoSceneFixture(t)
	countingRooms := &countingCasinoRoomRepo{MemoryRoomRepository: f.rooms}
	var err error
	f.service, err = casino.NewService(
		f.accounts, casinotest.WithStubs(),
		casino.WithTransactionProvider(txtest.Passthrough{}),
		casino.WithDepartureRepository(casinotest.NewMemoryDepartureRepository()),
		casino.WithRoomRepository(countingRooms),
		casino.WithCharacterRepository(f.characters),
	)
	if err != nil {
		t.Fatal(err)
	}
	f.reads = &casinoSceneReads{CasinoService: f.service, departures: f.service, f: f.gatewayFixture}
	f.room("shared", casino.GameTypeIndian, true)
	router := f.router()

	// 1. GET /context reads room and account once and skips HTTP fallback GetRoomView.
	countingRooms.charRoomReads, countingRooms.roomReads, f.accounts.accountReads, f.reads.viewReads = 0, 0, 0, 0
	status, resp := navigationGET(t, router)
	if status != http.StatusOK {
		t.Fatalf("GET status=%d", status)
	}
	if countingRooms.charRoomReads != 1 || countingRooms.roomReads != 1 || f.accounts.accountReads != 1 || f.reads.viewReads != 0 {
		t.Fatalf("GET read counts: charRoom=%d room=%d account=%d fallbackView=%d; want 1,1,1,0",
			countingRooms.charRoomReads, countingRooms.roomReads, f.accounts.accountReads, f.reads.viewReads)
	}
	data := decodeSceneData[ActivitySceneData](t, resp)
	if data.Casino == nil || data.Casino.View.Room.ID != "shared" || data.Casino.Coins != 1000 || !data.Casino.Controls.CanStart {
		t.Fatalf("unexpected shared casino data: %+v", data.Casino)
	}
	activitiesJSON, err := json.Marshal(data.Activities)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(activitiesJSON), "Detail") || strings.Contains(string(activitiesJSON), "coins") {
		t.Fatalf("Activity JSON leaked Detail: %s", activitiesJSON)
	}

	// 2. Post-command refresh performs one observation for preflight and one for refresh (zero fallback GetRoomView).
	countingRooms.charRoomReads, countingRooms.roomReads, f.accounts.accountReads, f.reads.viewReads = 0, 0, 0, 0
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"casino_room_start","params":{"room_id":"shared"}}`, nil)
	if status != http.StatusOK || string(raw["success"]) != "true" {
		t.Fatalf("POST casino_room_start: %d %s", status, raw)
	}
	if f.reads.viewReads != 0 {
		t.Fatalf("POST refresh fell back to h.casino.GetRoomView %d times", f.reads.viewReads)
	}
	if countingRooms.charRoomReads != 2 {
		t.Fatalf("expected 2 character-room reads (preflight + refresh), got %d", countingRooms.charRoomReads)
	}
	var refreshed PlayerContextResponse
	if err := json.Unmarshal(raw["context"], &refreshed); err != nil {
		t.Fatal(err)
	}
	refData := decodeSceneData[ActivitySceneData](t, refreshed)
	if refData.Casino == nil || refData.Casino.View.Room.Status != casino.RoomStatusInProgress || len(refData.Casino.Controls.Actions) == 0 {
		t.Fatalf("post-start refreshed casino data: %+v", refData.Casino)
	}

	// 3. Synthetic Activity without Detail falls back to HTTP GetRoomView and enforces mismatch guard.
	f.facts = []playercontext.Activity{{
		Kind: "casino", ID: "shared", Role: playercontext.RoleLeader,
		Phase: string(casino.RoomStatusWaiting), Round: 0,
		Actions: []string{"casino_room_leave", "casino_room_start"},
	}}
	f.reads.viewReads = 0
	if status, _ := navigationGET(t, router); status != http.StatusInternalServerError || f.reads.viewReads != 1 {
		t.Fatalf("fallback mismatch: status=%d viewReads=%d; want 500, 1", status, f.reads.viewReads)
	}
	f.facts = nil

	// 4. Room-index / invalid-mapping / account read errors fail the context instead of reporting idle.
	for _, tc := range []struct {
		name string
		fail func()
		fix  func()
	}{
		{"invalid room mapping", func() { countingRooms.charRoomErr = casino.ErrInvalidRoomMapping }, func() { countingRooms.charRoomErr = nil }},
		{"account read error", func() { f.accounts.err = errors.New("account store down") }, func() { f.accounts.err = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.fail()
			defer tc.fix()
			if status, _ := navigationGET(t, router); status != http.StatusInternalServerError {
				t.Fatalf("%s: got status %d, want 500", tc.name, status)
			}
		})
	}
}
