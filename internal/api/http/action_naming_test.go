package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

type namingFixture struct {
	*gatewayFixture
	log       *fakePlaceLog
	members   *fakePlaceMembers
	passwords [][4]string // player, kept session, current and new password of each change
}

func (f *namingFixture) ChangePassword(ctx context.Context, playerID, keepSessionID, current, next string) error {
	if _, err := f.execute(ctx, "hero", 0); err != nil {
		return err
	}
	f.passwords = append(f.passwords, [4]string{playerID, keepSessionID, current, next})
	return nil
}

func (f *namingFixture) ChangeName(ctx context.Context, actor, name string) (corecharacter.Character, error) {
	if _, err := f.execute(ctx, actor, 0); err != nil {
		return corecharacter.Character{}, err
	}
	f.char.Name, f.char.Money = name, f.char.Money-character.NameChangeCost
	return f.char, nil
}

func (f *namingFixture) ChangeGender(ctx context.Context, actor string, gender corecharacter.Gender) (corecharacter.Character, error) {
	if _, err := f.execute(ctx, actor, 0); err != nil {
		return corecharacter.Character{}, err
	}
	f.char.Gender, f.char.Money = gender, f.char.Money-character.GenderChangeCost
	return f.char, nil
}

func newNamingFixture(t *testing.T) *namingFixture {
	f := &namingFixture{gatewayFixture: newGatewayFixture(t), log: &fakePlaceLog{}, members: &fakePlaceMembers{}}
	f.char.Name, f.char.Gender, f.char.JobID, f.char.Money = "勇者", "m", "warrior", 600000
	return f
}

func (f *namingFixture) router(t *testing.T, destination string) (*gatewayNavigationStore, http.Handler) {
	t.Helper()
	store := &gatewayNavigationStore{selection: playercontext.Selection{Destination: destination}}
	pc := contexttest.NewService(f.gatewayFixture, f.gatewayFixture, timertest.NewMemoryService(), testNavigation(store,
		playercontext.SceneDefinition{ID: "town", Pageable: true}, playercontext.SceneDefinition{ID: "naming_hall", Parent: "town"}))
	h, err := NewTestHandler(f, f, &struct{ AdventureService }{}, &struct{ ShopService }{},
		WithPlayerContext(pc), WithPlaceLog(f.log), WithPlaceMembers(f.members),
		func(h *Handler) { h.homes, h.jobs = f.gatewayFixture, &townJobs{} })
	if err != nil {
		t.Fatal(err)
	}
	return store, h.Router()
}

func TestNamingHallSceneObservesFees(t *testing.T) {
	f := newNamingFixture(t)
	store, router := f.router(t, "naming_hall")
	status, observation := navigationGET(t, router)
	data := decodeSceneData[NamingHallSceneData](t, observation)
	if status != 200 || observation.Scene.Title != "命名の館" || data != (NamingHallSceneData{Parent: "town", Gender: "m", NameChangeCost: 500000, GenderChangeCost: 10000}) {
		t.Fatalf("%d %+v", status, data)
	}
	for _, action := range []string{"name_change", "password_change", "gender_change", "npc_talk", "npc_inspect", "place_say", "scene_back"} {
		if !offered(observation, action) {
			t.Fatalf("missing %s", action)
		}
	}
	if store.writes != 0 || f.executions != 0 || f.log.writes != 0 {
		t.Fatal("GET mutated")
	}
}

func TestNamingHallCommands(t *testing.T) {
	for _, tc := range []struct {
		action, params, row string
		want                NamingResult
		left                int
	}{
		{"name_change", `{"name":"賢者"}`, "＠なまえ>賢者 勇者は改名料として500000 Gを支払いました。",
			NamingResult{Name: "賢者", Gender: "m", Gold: 100000, Message: "勇者よ、お主の新しい名は「賢者」じゃ。\nログインにも新しい名を使うんじゃぞ。一度ログアウトして確かめておくれ。"}, 1},
		{"gender_change", `{"gender":"f"}`, "＠せいてんかん>女",
			NamingResult{Name: "勇者", Gender: "f", Gold: 590000, Message: "男から女へ、か。よし、目を閉じておれ。\nさあ、勇者よ。お主はもう女じゃ。"}, 0},
	} {
		t.Run(tc.action, func(t *testing.T) {
			f := newNamingFixture(t)
			_, router := f.router(t, "naming_hall")
			status, raw := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody(tc.action, tc.params), nil)
			if got := tavernResult[NamingResult](t, raw); status != 200 || got != tc.want {
				t.Fatalf("%d %+v", status, got)
			}
			// The actor's row keeps the name held when the command was issued.
			if len(f.log.rows) != 2 || f.log.rows[1].Text != tc.row || f.log.rows[1].Name != "勇者" ||
				f.log.rows[0].Name != namingNPCName || f.log.rows[0].Text != tc.want.Message {
				t.Fatalf("place log %+v", f.log.rows)
			}
			if len(f.members.left) != tc.left {
				t.Fatalf("left %v", f.members.left)
			}
		})
	}
}

func TestNamingHallPasswordChange(t *testing.T) {
	f := newNamingFixture(t)
	_, router := f.router(t, "naming_hall")
	// Passwords pass verbatim, as at registration and login: decode_pt's U+0301,
	// a ZWJ emoji and a tab are neither stripped nor rejected as unsafe text.
	const current, next = `old-password-\u200d-123`, `new-password-\u0301\u0301\u0301\t👩\u200d💻-456`
	body := saleGatewayBody("password_change", `{"current_password":"`+current+`","new_password":"`+next+`"}`)
	if status, _ := gatewayRequest(t, router, "hero", "", "application/json", body, nil); status != 401 || len(f.passwords) != 0 {
		t.Fatalf("unauthenticated change: %d %v", status, f.passwords)
	}
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", body, nil)
	if got := tavernResult[PasswordChangeResult](t, raw); status != 200 || got.Message != passwordChangedReply {
		t.Fatalf("%d %+v", status, got)
	}
	if want := [][4]string{{"owner", "session", "old-password-\u200d-123", "new-password-\u0301\u0301\u0301\t👩\u200d💻-456"}}; fmt.Sprint(f.passwords) != fmt.Sprint(want) {
		t.Fatalf("ChangePassword calls %q, want %q", f.passwords, want)
	}
	// Both rows are whispered to the actor and carry neither password.
	if len(f.log.rows) != 2 || f.log.rows[1].Text != "＠ぱすわーど" || f.log.rows[0].Text != passwordChangedReply {
		t.Fatalf("place log %+v", f.log.rows)
	}
	for _, row := range f.log.rows {
		if row.RecipientCharacterID != "hero" || strings.Contains(row.Text, "password-") {
			t.Fatalf("row %+v is public or holds a password", row)
		}
	}
}

func TestNamingHallCommandErrors(t *testing.T) {
	const rename, regender = `{"name":"賢者"}`, `{"gender":"m"}`
	const repassword = `{"current_password":"old-password-123","new_password":"new-password-456"}`
	for _, tc := range []struct {
		action, params string
		err            error
		code, text     string
		status         int
	}{
		{"name_change", rename, character.ErrInvalidName, "NAMING_INVALID_NAME", "1 to 8 characters", 400},
		{"name_change", rename, character.ErrNameAlreadyTaken, "NAMING_NAME_TAKEN", "already exists", 409},
		{"name_change", rename, character.ErrSameName, "NAMING_NAME_TAKEN", "already exists", 409},
		{"name_change", rename, character.ErrInsufficientGold, "NAMING_INSUFFICIENT_GOLD", "Not enough gold (500000 G required to change name).", 409},
		{"name_change", rename, character.ErrInGuildDisallowed, "NAMING_IN_GUILD", "Leave your guild", 409},
		{"name_change", rename, character.ErrExileInvolvedDisallowed, "NAMING_EXILE_INVOLVED", "exile petition", 409},
		{"name_change", rename, character.ErrActiveMarketDisallowed, "NAMING_FLEAMARKET_LISTED", "Flea Market", 409},
		{"name_change", rename, corecharacter.ErrNotFound, "CHARACTER_NOT_FOUND", "", 404},
		{"name_change", rename, errors.New("storage"), "EXECUTION_FAILED", "", 500},
		{"gender_change", `{"gender":"male"}`, nil, "NAMING_INVALID_GENDER", "", 400},
		{"gender_change", regender, character.ErrSameGender, "NAMING_SAME_GENDER", "勇者 is already male.", 409},
		{"gender_change", regender, character.ErrInsufficientGold, "NAMING_INSUFFICIENT_GOLD", "Not enough gold to change gender to male (10000 G required).", 409},
		{"gender_change", regender, character.ErrGenderIncompatibleWithJob, "NAMING_JOB_GENDER_FIXED", "Cannot change gender while job is 戦士.", 409},
		{"gender_change", regender, corecharacter.ErrNotFound, "CHARACTER_NOT_FOUND", "", 404},
		{"gender_change", regender, errors.New("storage"), "EXECUTION_FAILED", "", 500},
		{"password_change", repassword, coreplayer.ErrAuthentication, "NAMING_WRONG_PASSWORD", "The current password is incorrect.", 403},
		// A rejection whose text contains the caller's token ("session") keeps its status.
		{"password_change", repassword, fmt.Errorf("session %w", coreplayer.ErrAuthentication), "NAMING_WRONG_PASSWORD", "The current password is incorrect.", 403},
		{"password_change", repassword, coreplayer.ErrInvalidPassword, "NAMING_INVALID_PASSWORD", "15 characters", 400},
		{"password_change", repassword, coreplayer.ErrPasswordTooLong, "NAMING_INVALID_PASSWORD", "72 bytes", 400},
		{"password_change", repassword, errors.New("storage"), "EXECUTION_FAILED", "", 500},
		{"password_change", `{"current_password":"old-password-123"}`, nil, "INVALID_ACTION_PARAMS", "", 400},
	} {
		t.Run(tc.action+tc.code, func(t *testing.T) {
			f := newNamingFixture(t)
			if tc.err != nil {
				f.executionErr = fmt.Errorf("private wrapped: %w", tc.err)
			}
			_, router := f.router(t, "naming_hall")
			status, got := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody(tc.action, tc.params), nil)
			assertGatewayError(t, got, tc.code)
			if status != tc.status || strings.Contains(fmt.Sprint(got), "private") || !strings.Contains(string(got["error"]), tc.text) {
				t.Fatalf("%d %s", status, got)
			}
			if f.log.writes != 0 || len(f.members.left) != 0 {
				t.Fatal("a rejected command wrote the log or left the place")
			}
		})
	}
}

func TestNamingHallCommandsNeedTheScene(t *testing.T) {
	f := newNamingFixture(t)
	_, router := f.router(t, "town")
	for action, params := range map[string]string{"name_change": `{"name":"賢者"}`, "gender_change": `{"gender":"f"}`,
		"password_change": `{"current_password":"old-password-123","new_password":"new-password-456"}`} {
		status, got := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody(action, params), nil)
		assertGatewayError(t, got, "ACTION_UNAVAILABLE")
		if status != 409 || f.executions != 0 {
			t.Fatalf("%s ran outside the hall: %d", action, status)
		}
	}
}

func TestNamingHallRetiredRoutes(t *testing.T) {
	f := newNamingFixture(t)
	_, router := f.router(t, "naming_hall")
	for _, route := range []struct{ method, path string }{
		{http.MethodPost, "/characters/hero/name"}, {http.MethodPost, "/characters/hero/gender"}, {http.MethodGet, "/naming-hall/dialogue"},
	} {
		req := httptest.NewRequest(route.method, route.path, strings.NewReader(`{"name":"賢者","gender":"f"}`))
		req.Header.Set("Authorization", "Bearer session")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound || f.executions != 0 {
			t.Fatalf("%s %s: %d", route.method, route.path, rec.Code)
		}
	}
}
