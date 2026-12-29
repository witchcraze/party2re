package http_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	apihttp "github.com/witchcraze/party2re/internal/api/http"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/store"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

type noopPlaceLog struct{}

func (noopPlaceLog) Read(context.Context, placelog.Place, string) ([]placelog.Entry, error) {
	return nil, nil
}
func (noopPlaceLog) Append(context.Context, placelog.Place, ...placelog.Entry) error { return nil }

func setupFacilitySleepGuardTest(t *testing.T, sleepStatus home.SleepStatus) http.Handler {
	return setupFacilitySleepGuardTestWithError(t, sleepStatus, nil)
}

func setupFacilitySleepGuardTestWithError(t *testing.T, sleepStatus home.SleepStatus, sleepErr error) http.Handler {
	t.Helper()

	player := coreplayer.Player{ID: "player-1", Username: "hero"}
	char := corecharacter.Character{ID: "char-1", PlayerID: "player-1", Name: "Hero", Money: 5000, Deposit: 10000}

	players := &stubPlayerService{
		authenticateFn: func(ctx context.Context, sessionID string) (coreplayer.Player, error) {
			if sessionID == "valid-session" {
				return player, nil
			}
			return coreplayer.Player{}, coreplayer.ErrAuthentication
		},
	}

	chars := &stubCharacterService{
		getFn: func(ctx context.Context, id string) (corecharacter.Character, error) {
			if id == "char-1" {
				return char, nil
			}
			return corecharacter.Character{}, corecharacter.ErrNotFound
		},
	}

	mockHome := &mockHomeService{
		getSleepStatusFn: func(ctx context.Context, characterID string) (home.SleepStatus, error) {
			if sleepErr != nil {
				return home.SleepStatus{}, sleepErr
			}
			return sleepStatus, nil
		},
	}

	readers := &contextReaders{char: char}
	h, err := apihttp.NewTestHandler(
		players,
		chars,
		&stubAdventureService{},
		&stubShopService{},
		apihttp.WithHome(mockHome),
		apihttp.WithBank(&stubBankService{}),
		apihttp.WithPlayerContext(contexttest.NewService(readers, readers, timertest.NewMemoryService(), apihttp.StandingIn("town", func() []string {
			ids := make([]string, len(facilitySleepGuardCases))
			for i, tc := range facilitySleepGuardCases {
				ids[i] = tc.name
			}
			return ids
		}()...), apihttp.WithTestSleepStatus(mockHome))),
		apihttp.WithJob(&stubJobService{}),
		apihttp.WithDepot(&stubDepotService{}),
		apihttp.WithContest(&stubContestService{}),
		apihttp.WithPlaceLog(noopPlaceLog{}),
		apihttp.WithGuild(&stubGuildService{}),
		apihttp.WithBlackMarket(&stubBlackMarketService{}),
		apihttp.WithSecretShop(&stubSecretShopService{}),
		apihttp.WithBlacksmith(&stubBlacksmithService{}),
		apihttp.WithStore(noopStoreService{}),
	)
	if err != nil {
		t.Fatalf("failed to create handler: %v", err)
	}

	return h.Router()
}

// Each case is named after its action.
var facilitySleepGuardCases = []struct {
	name   string
	method string
	path   string
	body   string
}{
	// Bank
	{"bank_deposit", http.MethodPost, "/api/v1/characters/char-1/actions", `{"action":"bank_deposit","params":{"amount":100}}`},
	{"bank_withdraw", http.MethodPost, "/api/v1/characters/char-1/actions", `{"action":"bank_withdraw","params":{"amount":100}}`},
	// Job
	{"job_change", http.MethodPost, "/api/v1/characters/char-1/actions", `{"action":"job_change","params":{"job_id":"job-01"}}`},
	// Depot
	{"depot_deposit", http.MethodPost, "/api/v1/characters/char-1/actions", `{"action":"depot_deposit","params":{"item_id":"item-1"}}`},
	{"depot_withdraw", http.MethodPost, "/api/v1/characters/char-1/actions", `{"action":"depot_withdraw","params":{"item_id":"item-1"}}`},
	{"depot_sell", http.MethodPost, "/api/v1/characters/char-1/actions", `{"action":"depot_sell","params":{"item_id":"item-1"}}`},
	{"depot_sell_batch", http.MethodPost, "/api/v1/characters/char-1/actions", `{"action":"depot_sell_batch","params":{"item_ids":["item-1"]}}`},
	{"depot_sort", http.MethodPost, "/api/v1/characters/char-1/actions", `{"action":"depot_sort"}`},
	{"depot_expand", http.MethodPost, "/api/v1/characters/char-1/actions", `{"action":"depot_expand"}`},
	{"depot_send_money", http.MethodPost, "/api/v1/characters/char-1/actions", `{"action":"depot_send_money","params":{"recipient_name":"Bob","amount":100}}`},
	{"depot_send_item", http.MethodPost, "/api/v1/characters/char-1/actions", `{"action":"depot_send_item","params":{"recipient_name":"Bob","item_id":"item-1"}}`},
	// Contest / Screenshot
	{"place_screenshot", http.MethodPost, "/api/v1/characters/char-1/actions", `{"action":"place_screenshot"}`},
	// Guild
	{"guild_create", http.MethodPost, "/api/v1/characters/char-1/actions", `{"action":"guild_create","params":{"name":"Guild"}}`},
	// Home
	{"house_build", http.MethodPost, "/api/v1/characters/char-1/actions", `{"action":"house_build","params":{"town_id":"town1","house_style":"001"}}`},
	// Store
	{"store_build", http.MethodPost, "/api/v1/characters/char-1/actions", `{"action":"store_build","params":{"town_id":"town1","house_style":"001"}}`},
	{"store_list_gold", http.MethodPost, "/api/v1/characters/char-1/actions", `{"action":"store_list_gold","params":{"item_id":"inst-1","price":1000}}`},
	{"store_list_barter", http.MethodPost, "/api/v1/characters/char-1/actions", `{"action":"store_list_barter","params":{"item_id":"inst-1","wish_item_name":"やくそう"}}`},
	{"store_withdraw", http.MethodPost, "/api/v1/characters/char-1/actions", `{"action":"store_withdraw","params":{"sale_id":"sale-1"}}`},
	{"store_buy", http.MethodPost, "/api/v1/characters/char-1/actions", `{"action":"store_buy","params":{"store_id":"store-1","sale_id":"sale-1"}}`},
	{"store_trade", http.MethodPost, "/api/v1/characters/char-1/actions", `{"action":"store_trade","params":{"store_id":"store-1","sale_id":"sale-1"}}`},
	{"store_rename", http.MethodPost, "/api/v1/characters/char-1/actions", `{"action":"store_rename","params":{"store_name":"新看板"}}`},
	{"store_wallpaper", http.MethodPost, "/api/v1/characters/char-1/actions", `{"action":"store_wallpaper","params":{"wallpaper":"farm"}}`},
	{"store_interior_add", http.MethodPost, "/api/v1/characters/char-1/actions", `{"action":"store_interior_add","params":{"furniture_id":"001"}}`},
	{"store_interior_rename", http.MethodPost, "/api/v1/characters/char-1/actions", `{"action":"store_interior_rename","params":{"interior_id":"int-1","name":"お気に入りの机"}}`},
	{"store_interior_clean", http.MethodPost, "/api/v1/characters/char-1/actions", `{"action":"store_interior_clean"}`},
}

func TestTownFacilitiesGuardSleepingCharacter(t *testing.T) {
	t.Run("sleeping character is rejected with 409 Conflict across all facility endpoints", func(t *testing.T) {
		router := setupFacilitySleepGuardTest(t, home.SleepStatus{
			Sleeping:         true,
			RemainingSeconds: 300,
		})

		for _, tc := range facilitySleepGuardCases {
			t.Run(tc.name, func(t *testing.T) {
				var req *http.Request
				if tc.body != "" {
					req = httptest.NewRequest(tc.method, tc.path, bytes.NewReader([]byte(tc.body)))
					req.Header.Set("Content-Type", "application/json")
				} else {
					req = httptest.NewRequest(tc.method, tc.path, nil)
				}
				req.Header.Set("Authorization", "Bearer valid-session")

				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)

				if rec.Code != http.StatusConflict {
					t.Errorf("expected 409 Conflict for %s (%s %s), got %d: %s",
						tc.name, tc.method, tc.path, rec.Code, rec.Body.String())
				}
			})
		}
	})

	t.Run("can_wake character is rejected with 409 Conflict across all facility endpoints", func(t *testing.T) {
		router := setupFacilitySleepGuardTest(t, home.SleepStatus{
			Sleeping:         false,
			CanWake:          true,
			RemainingSeconds: 0,
		})

		for _, tc := range facilitySleepGuardCases {
			t.Run(tc.name, func(t *testing.T) {
				var req *http.Request
				if tc.body != "" {
					req = httptest.NewRequest(tc.method, tc.path, bytes.NewReader([]byte(tc.body)))
					req.Header.Set("Content-Type", "application/json")
				} else {
					req = httptest.NewRequest(tc.method, tc.path, nil)
				}
				req.Header.Set("Authorization", "Bearer valid-session")

				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)

				if rec.Code != http.StatusConflict {
					t.Errorf("expected 409 Conflict when can_wake for %s (%s %s), got %d: %s",
						tc.name, tc.method, tc.path, rec.Code, rec.Body.String())
				}
			})
		}
	})

	t.Run("awake character is not blocked with 409 Conflict", func(t *testing.T) {
		router := setupFacilitySleepGuardTest(t, home.SleepStatus{
			Sleeping: false,
			CanWake:  false,
		})

		for _, tc := range facilitySleepGuardCases {
			t.Run(tc.name, func(t *testing.T) {
				var req *http.Request
				if tc.body != "" {
					req = httptest.NewRequest(tc.method, tc.path, bytes.NewReader([]byte(tc.body)))
					req.Header.Set("Content-Type", "application/json")
				} else {
					req = httptest.NewRequest(tc.method, tc.path, nil)
				}
				req.Header.Set("Authorization", "Bearer valid-session")

				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)

				if rec.Code == http.StatusConflict {
					t.Errorf("expected awake character not to be blocked by 409 Conflict for %s (%s %s), got %d: %s",
						tc.name, tc.method, tc.path, rec.Code, rec.Body.String())
				}
			})
		}
	})

	t.Run("sleep status lookup failure returns 500 across all facility endpoints", func(t *testing.T) {
		router := setupFacilitySleepGuardTestWithError(t, home.SleepStatus{}, errors.New("timer service error"))

		for _, tc := range facilitySleepGuardCases {
			t.Run(tc.name, func(t *testing.T) {
				var req *http.Request
				if tc.body != "" {
					req = httptest.NewRequest(tc.method, tc.path, bytes.NewReader([]byte(tc.body)))
					req.Header.Set("Content-Type", "application/json")
				} else {
					req = httptest.NewRequest(tc.method, tc.path, nil)
				}
				req.Header.Set("Authorization", "Bearer valid-session")

				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)

				if rec.Code != http.StatusInternalServerError {
					t.Errorf("expected 500 Internal Server Error when sleep lookup fails for %s (%s %s), got %d: %s",
						tc.name, tc.method, tc.path, rec.Code, rec.Body.String())
				}
			})
		}
	})

	t.Run("explicit wake recovery command is exempt from action guard when sleeping or can_wake", func(t *testing.T) {
		for _, status := range []home.SleepStatus{
			{Sleeping: true, RemainingSeconds: 300},
			{Sleeping: false, CanWake: true, RemainingSeconds: 0},
		} {
			router := setupFacilitySleepGuardTest(t, status)
			req := httptest.NewRequest(http.MethodPost, "/characters/char-1/home/wake", nil)
			req.Header.Set("Authorization", "Bearer valid-session")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code == http.StatusConflict {
				t.Errorf("expected explicit wake command not to be blocked by 409 action guard, got %d: %s",
					rec.Code, rec.Body.String())
			}
		}
	})

}

// noopStoreService accepts every store command so awake cases reach execution.
type noopStoreService struct{ apihttp.StoreService }

func (noopStoreService) BuildStore(context.Context, string, string, string) (*store.StoreCheckResult, error) {
	return &store.StoreCheckResult{}, nil
}
func (noopStoreService) ListGoldItem(context.Context, string, string, int) (*store.Sale, error) {
	return &store.Sale{}, nil
}
func (noopStoreService) ListBarterItem(context.Context, string, string, string) (*store.Sale, error) {
	return &store.Sale{}, nil
}
func (noopStoreService) WithdrawListing(context.Context, string, string) (*store.Sale, error) {
	return &store.Sale{}, nil
}
func (noopStoreService) BuyItem(context.Context, string, string, string) (*store.Sale, error) {
	return &store.Sale{}, nil
}
func (noopStoreService) TradeItem(context.Context, string, string, string) (*store.Sale, error) {
	return &store.Sale{}, nil
}
func (noopStoreService) ChangeStoreName(context.Context, string, string) error { return nil }
func (noopStoreService) ChangeWallpaper(context.Context, string, string) error { return nil }
func (noopStoreService) RenameInterior(context.Context, string, string, string) (string, error) {
	return "", nil
}
func (noopStoreService) CleanInteriors(context.Context, string) error { return nil }
func (noopStoreService) AddInterior(context.Context, string, string) (*store.Interior, error) {
	return &store.Interior{}, nil
}
