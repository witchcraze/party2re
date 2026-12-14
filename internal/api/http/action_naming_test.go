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
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

type namingFixture struct {
	*gatewayFixture
	log     *fakePlaceLog
	members *fakePlaceMembers
}

func (f *namingFixture) ChangeName(ctx context.Context, actor, name string) (corecharacter.Character, error) {
	if _, err := f.execute(ctx, actor, 0); err != nil {
		return corecharacter.Character{}, err
	}
	f.char.Name, f.char.Money = name, f.char.Money-character.NameChangeCost
	return f.char, nil
}

func (f *namingFixture) ChangeGender(ctx context.Context, actor, gender string) (corecharacter.Character, error) {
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
	pc := playercontext.NewService(f.gatewayFixture, f.gatewayFixture, timertest.NewMemoryService(), playercontext.WithNavigation(store,
		playercontext.SceneDefinition{ID: "town", Pageable: true}, playercontext.SceneDefinition{ID: "naming_hall", Parent: "town"}))
	h, err := NewHandler(f.gatewayFixture, f, &struct{ AdventureService }{}, &struct{ ShopService }{},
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
	for _, action := range []string{"name_change", "gender_change", "npc_talk", "npc_inspect", "place_say", "scene_back"} {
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
		{"name_change", `{"name":"賢者"}`, "＠なまえ>賢者 勇者は 500000 Gをささげました",
			NamingResult{Name: "賢者", Gender: "m", Gold: 100000, Message: "今から 勇者 は 賢者 と名乗るがよい\nログインするときのプレイヤー名も変わったから注意するんじゃぞ！\n念のため、一度ログアウトしてログインしたほうがよいぞ"}, 1},
		{"gender_change", `{"gender":"f"}`, "＠せいてんかん>女",
			NamingResult{Name: "勇者", Gender: "f", Gold: 590000, Message: "男をやめて女として生きていくのだな。それでは…カッ！！\n勇者は今から女としての人生の始まりじゃ"}, 0},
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

func TestNamingHallCommandErrors(t *testing.T) {
	const rename, regender = `{"name":"賢者"}`, `{"gender":"m"}`
	for _, tc := range []struct {
		action, params string
		err            error
		code, text     string
		status         int
	}{
		{"name_change", rename, character.ErrInvalidName, "NAMING_INVALID_NAME", "８文字以内", 400},
		{"name_change", rename, character.ErrNameAlreadyTaken, "NAMING_NAME_TAKEN", "すでに同じ名前", 409},
		{"name_change", rename, character.ErrSameName, "NAMING_NAME_TAKEN", "すでに同じ名前", 409},
		{"name_change", rename, character.ErrInsufficientGold, "NAMING_INSUFFICIENT_GOLD", "名前の変更には 500000 G必要じゃ", 409},
		{"name_change", rename, character.ErrInGuildDisallowed, "NAMING_IN_GUILD", "一度ギルドを脱退", 409},
		{"name_change", rename, character.ErrExileInvolvedDisallowed, "NAMING_EXILE_INVOLVED", "追放投票", 409},
		{"name_change", rename, character.ErrActiveMarketDisallowed, "NAMING_FLEAMARKET_LISTED", "フリーマーケット", 409},
		{"name_change", rename, corecharacter.ErrNotFound, "CHARACTER_NOT_FOUND", "", 404},
		{"name_change", rename, errors.New("storage"), "EXECUTION_FAILED", "", 500},
		{"gender_change", `{"gender":"male"}`, nil, "NAMING_INVALID_GENDER", "", 400},
		{"gender_change", regender, character.ErrSameGender, "NAMING_SAME_GENDER", "すでに勇者は男じゃぞ", 409},
		{"gender_change", regender, character.ErrInsufficientGold, "NAMING_INSUFFICIENT_GOLD", "男に性転換するためのお金が足りぬぞ", 409},
		{"gender_change", regender, character.ErrGenderIncompatibleWithJob, "NAMING_JOB_GENDER_FIXED", "職業が 戦士 は性転換することはできぬぞ", 409},
		{"gender_change", regender, corecharacter.ErrNotFound, "CHARACTER_NOT_FOUND", "", 404},
		{"gender_change", regender, errors.New("storage"), "EXECUTION_FAILED", "", 500},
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
	for action, params := range map[string]string{"name_change": `{"name":"賢者"}`, "gender_change": `{"gender":"f"}`} {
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
