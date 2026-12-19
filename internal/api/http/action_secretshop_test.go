package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/secretshop"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

type secretShopGatewayFixture struct {
	*shopSceneRepository
	SecretShopService
	service        *secretshop.Service
	dep            depot.Depot
	getCalls       int
	requestedItem  string
	requestContext context.Context
}

type secretShopGatewayDepot struct{ f *secretShopGatewayFixture }

func (r secretShopGatewayDepot) FindByCharacterIDForUpdate(ctx context.Context, id string) (depot.Depot, error) {
	r.f.checkContext(ctx)
	if id != "hero" {
		r.f.t.Fatal("wrong depot owner")
	}
	return r.f.dep, nil
}

func (r secretShopGatewayDepot) Save(ctx context.Context, dep depot.Depot) error {
	r.f.checkContext(ctx)
	r.f.writes++
	r.f.dep = dep
	return nil
}

type secretShopGatewayHelper struct{ *shopSceneRepository }

func (r secretShopGatewayHelper) GetActiveHelperItemIDs(ctx context.Context) ([]string, error) {
	return r.shopSceneRepository.GetActiveHelperItemIDs(ctx, time.Now())
}

func newSecretShopGatewayFixture(t *testing.T) *secretShopGatewayFixture {
	t.Helper()
	definitions, err := item.DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := secretshop.LoadDefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	r := &shopSceneRepository{gatewayFixture: newGatewayFixture(t), catalog: definitions, inv: coreinventory.Inventory{CharacterID: "hero"}}
	r.char.Name, r.char.JobLevel, r.char.Money = "テスト勇者", 7, 100000
	f := &secretShopGatewayFixture{shopSceneRepository: r, dep: depot.Depot{CharacterID: "hero", Capacity: 40}}
	f.service, err = secretshop.NewService(r, r, catalog, secretshop.WithHelperFilter(secretShopGatewayHelper{r}), secretshop.WithDepotRepository(secretShopGatewayDepot{f}), secretshop.WithItemDefinitionProvider(shopSceneDefinitions{r}))
	if err != nil {
		t.Fatal(err)
	}
	f.SecretShopService = f.service
	return f
}

func (f *secretShopGatewayFixture) Get(ctx context.Context, id string) (corecharacter.Character, error) {
	f.getCalls++
	return f.gatewayFixture.Get(ctx, id)
}

func (f *secretShopGatewayFixture) PurchaseItem(ctx context.Context, id, itemID string) (*secretshop.PurchaseResult, error) {
	f.checkContext(ctx)
	if f.requestContext != nil && ctx != f.requestContext {
		f.t.Fatal("purchase lost request context")
	}
	if id != "hero" {
		f.t.Fatal("wrong purchase actor")
	}
	f.executions++
	f.requestedItem = itemID
	var result *secretshop.PurchaseResult
	err := f.executionErr
	if err == nil {
		result, err = f.service.PurchaseItem(ctx, id, itemID)
	}
	if f.afterExecute != nil {
		f.afterExecute()
	}
	return result, err
}

func (f *secretShopGatewayFixture) router(timers playercontext.TimerReader, options ...Option) http.Handler {
	h, err := NewHandler(f.gatewayFixture, f, &struct{ AdventureService }{}, &struct{ ShopService }{},
		append([]Option{WithPlayerContext(playercontext.NewService(f.gatewayFixture, f.gatewayFixture, timers)), WithSecretShop(f), func(h *Handler) { h.homes = f.gatewayFixture }}, options...)...)
	if err != nil {
		f.t.Fatal(err)
	}
	return h.Router()
}

func (f *secretShopGatewayFixture) request(router http.Handler, params string) (int, map[string]json.RawMessage) {
	body := `{"action":"secretshop_purchase"`
	if params != "" {
		body += `,"params":` + params
	}
	return gatewayRequest(f.t, router, "hero", "session", "application/json", body+`}`, f.requestContext)
}

func TestSecretShopGatewayPurchaseAndGETRecovery(t *testing.T) {
	{
		for _, failure := range []string{"", "query", "profile"} {
			t.Run(failure, func(t *testing.T) {
				f := newSecretShopGatewayFixture(t)
				f.requestContext = context.WithValue(context.Background(), struct{}{}, "secret shop request")
				f.afterExecute = func() {
					if failure == "query" {
						f.queryErr = errors.New("private query failure")
					}
					if failure == "profile" {
						f.profileErr = errors.New("private profile failure")
					}
				}
				router := f.router(timertest.NewMemoryService())
				status, got := f.request(router, `{"item_id":"secret_item_herbal_root"}`)
				if status != 200 || string(got["success"]) != "true" || f.executions != 1 || f.requestedItem != "secret_item_herbal_root" {
					t.Fatalf("status=%d calls=%d: %s", status, f.executions, got)
				}
				if f.getCalls != 1 {
					t.Fatalf("character reads = %d, want only the authentication read", f.getCalls)
				}
				var result secretShopPurchaseResponse
				if err := json.Unmarshal(got["result"], &result); err != nil {
					t.Fatal(err)
				}
				if result.CharacterID != "hero" || result.TotalPrice != 750 || result.RemainingGold != 100000-750 || f.char.Money != result.RemainingGold || result.TransferredToDepot || result.NPCMessage != "薬草の根っこメェ〜。持ってけメェ〜" || result.InventoryInstanceID == "" {
					t.Fatalf("lost purchase facts/dialogue: %+v", result)
				}
				invCount := 0
				for _, inst := range f.inv.Items {
					if inst.DefinitionID == "item-010" {
						invCount += inst.Quantity
					}
				}
				if invCount != 1 || f.dep.Quantity("item-010") != 0 {
					t.Fatalf("wrong delivery: inventory=%+v depot=%+v", f.inv, f.dep)
				}
				if failure == "" {
					assertGatewayContext(t, got)
				} else if string(got["context"]) != "null" || !strings.Contains(string(got["context_error"]), "CONTEXT_REFRESH_FAILED") {
					t.Fatalf("lost refresh failure: %s", got)
				}
				f.queryErr, f.profileErr, f.requestContext = nil, nil, nil
				if status, observation := navigationGET(t, router); status != 200 || observation.Character.Gold != result.RemainingGold || f.executions != 1 {
					t.Fatalf("GET recovery replayed or lost purchase: %d %+v", status, observation)
				}
			})
		}
	}
	t.Run("occupied inventory", func(t *testing.T) {
		f := newSecretShopGatewayFixture(t)
		f.inv.Items = []item.Instance{{ID: "held", DefinitionID: "item-015", Quantity: 1}}
		status, got := f.request(f.router(timertest.NewMemoryService()), `{"item_id":"secret_item_herbal_root"}`)
		if status != 200 || f.dep.Quantity("item-010") != 1 || len(f.inv.Items) != 1 || !strings.Contains(string(got["result"]), `"transferred_to_depot":true`) || !strings.Contains(string(got["result"]), "預かり所") {
			t.Fatalf("occupied delivery: %d %s", status, got)
		}
	})
}

func TestSecretShopGatewayValidationAndRejectionRecovery(t *testing.T) {
	for _, tc := range []struct {
		name, params, code string
		status             int
		setup              func(*secretShopGatewayFixture)
	}{
		{"missing item", `{"item_id":"missing"}`, "SECRETSHOP_ITEM_NOT_FOUND", 404, nil},
		{"access", `{"item_id":"secret_item_herbal_root"}`, "SECRETSHOP_ACCESS_DENIED", 403, func(f *secretShopGatewayFixture) { f.char.JobLevel = 6 }},
		{"funds", `{"item_id":"secret_item_herbal_root"}`, "SECRETSHOP_INSUFFICIENT_FUNDS", 400, func(f *secretShopGatewayFixture) { f.char.Money = 749 }},
		{"helper", `{"item_id":"secret_item_herbal_root"}`, "SECRETSHOP_ITEM_UNAVAILABLE", 409, func(f *secretShopGatewayFixture) { f.active = []string{"item-010"} }},
	} {
		for _, failRefresh := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%t", tc.name, failRefresh), func(t *testing.T) {
				f := newSecretShopGatewayFixture(t)
				if tc.setup != nil {
					tc.setup(f)
				}
				before := f.char.Money
				if failRefresh {
					f.afterExecute = func() { f.profileErr = errors.New("private profile failure") }
				}
				router := f.router(timertest.NewMemoryService())
				status, got := f.request(router, tc.params)
				if status != tc.status || f.executions != 1 || f.writes != 0 || f.char.Money != before {
					t.Fatalf("status=%d writes=%d: %s", status, f.writes, got)
				}
				assertGatewayError(t, got, tc.code)
				if failRefresh {
					if string(got["context"]) != "null" || !strings.Contains(string(got["context_error"]), "CONTEXT_REFRESH_FAILED") {
						t.Fatalf("lost rejection: %s", got)
					}
				} else {
					assertGatewayContext(t, got)
				}
				f.profileErr = nil
				if status, _ := navigationGET(t, router); status != 200 || f.executions != 1 || f.writes != 0 {
					t.Fatal("GET recovery executed purchase")
				}
			})
		}
	}
}

func TestSecretShopGatewayInvalidParamsAndOwnership(t *testing.T) {
	for _, params := range []string{"", `null`, `{}`, `[]`, `{"item_id":null}`, `{"item_id":1}`, `{"item_id":"x","quantity":1}`, `{"item_id":"x","character_id":"other"}`, `{"item_id":"x","player_id":"other"}`, `{"item_id":"x","unknown":1}`} {
		t.Run(params, func(t *testing.T) {
			f := newSecretShopGatewayFixture(t)
			status, got := f.request(f.router(timertest.NewMemoryService()), params)
			if status != 400 || f.executions != 0 || f.queryCalls != 0 || f.writes != 0 {
				t.Fatalf("status=%d: %s", status, got)
			}
			assertGatewayError(t, got, "INVALID_ACTION_PARAMS")
		})
	}
	for _, tc := range []struct {
		path, token string
		status      int
	}{{"hero", "", 401}, {"other", "session", 403}, {"missing", "session", 404}} {
		f := newSecretShopGatewayFixture(t)
		status, got := gatewayRequest(t, f.router(timertest.NewMemoryService()), tc.path, tc.token, "application/json", `{"action":"secretshop_purchase","params":{"item_id":"secret_item_herbal_root"}}`, nil)
		if status != tc.status || f.executions != 0 || f.queryCalls != 0 {
			t.Fatalf("status=%d: %s", status, got)
		}
	}
}

func TestSecretShopGatewayGuards(t *testing.T) {
	for _, condition := range []string{"sleep", "wake", "shared sleep", "shared wake", "work", "overdue work", "processing", "query error", "sleep read error", "wake read error", "shared read error"} {
		t.Run(condition, func(t *testing.T) {
			f := newSecretShopGatewayFixture(t)
			timers := timertest.NewMemoryService()
			reader := gatewayTimers{TimerReader: timers}
			want, code := 409, "ACTION_UNAVAILABLE"
			switch condition {
			case "sleep", "wake":
				category := timer.CategorySleep
				if condition == "wake" {
					category = timer.CategoryAsleep
				}
				if err := timers.SetLock(context.Background(), category, "hero", time.Hour); err != nil {
					t.Fatal(err)
				}
			case "shared sleep":
				f.sleep.Sleeping = true
			case "shared wake":
				f.sleep.CanWake = true
			case "work", "overdue work", "processing":
				a := scheduling.ScheduledAction{ID: "work", State: scheduling.StatePending, ExecuteAt: time.Now().Add(time.Hour)}
				if condition != "work" {
					a.ExecuteAt = time.Now().Add(-time.Hour)
				}
				if condition == "processing" {
					a.State = scheduling.StateProcessing
				}
				f.actions = []scheduling.ScheduledAction{a}
			case "query error":
				f.queryErr = errors.New("private query failure")
			case "sleep read error":
				reader.durationErr = errors.New("private timer failure")
			case "wake read error":
				reader.asleepErr = errors.New("private timer failure")
			case "shared read error":
				f.sleepErr = errors.New("private sleep failure")
			}
			if strings.Contains(condition, "error") {
				want, code = 500, "ACTION_PREFLIGHT_FAILED"
			} else if condition == "shared sleep" || condition == "shared wake" {
				code = "ACTION_SLEEPING"
			}
			status, got := f.request(f.router(reader), `{"item_id":"secret_item_herbal_root"}`)
			if status != want || f.executions != 0 || f.writes != 0 || f.char.Money != 100000 {
				t.Fatalf("status=%d executions=%d: %s", status, f.executions, got)
			}
			assertGatewayError(t, got, code)
		})
	}
}

func TestSecretShopGatewayDependencyErrors(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{secretshop.ErrCharacterNotFound, 404, "SECRETSHOP_CHARACTER_NOT_FOUND"},
		{secretshop.ErrPriceOverflow, 400, "SECRETSHOP_PRICE_OVERFLOW"},
		{secretshop.ErrDepotNotConfigured, 500, "EXECUTION_FAILED"},
		{errors.New("private unknown dependency"), 500, "EXECUTION_FAILED"},
	} {
		t.Run(tc.code+tc.err.Error(), func(t *testing.T) {
			f := newSecretShopGatewayFixture(t)
			f.executionErr = fmt.Errorf("wrapped: %w", tc.err)
			status, got := f.request(f.router(timertest.NewMemoryService()), `{"item_id":"secret_item_herbal_root"}`)
			if status != tc.status || f.writes != 0 || f.executions != 1 {
				t.Fatalf("status=%d: %s", status, got)
			}
			assertGatewayError(t, got, tc.code)
			if tc.status == 500 {
				if _, exists := got["context"]; exists || strings.Contains(string(got["error"]), "private") {
					t.Fatalf("unknown outcome leaked: %s", got)
				}
			}
		})
	}
	t.Run("required helper read", func(t *testing.T) {
		f := newSecretShopGatewayFixture(t)
		f.helperErr = errors.New("private helper database")
		status, got := f.request(f.router(timertest.NewMemoryService()), `{"item_id":"secret_item_herbal_root"}`)
		if status != 500 || f.writes != 0 || f.char.Money != 100000 {
			t.Fatalf("helper failed open: %d %s", status, got)
		}
		assertGatewayError(t, got, "EXECUTION_FAILED")
	})
}

func TestSecretShopGatewayUnconfigured(t *testing.T) {
	f := newGatewayFixture(t)
	h, err := NewHandler(f, f, &struct{ AdventureService }{}, &struct{ ShopService }{}, WithPlayerContext(playercontext.NewService(f, f, timertest.NewMemoryService())), WithSecretShop(nil))
	if err != nil {
		t.Fatal(err)
	}
	status, got := gatewayRequest(t, h.Router(), "hero", "session", "application/json", `{"action":"secretshop_purchase","params":{"item_id":"x"}}`, nil)
	if status != 501 || f.queryCalls != 0 {
		t.Fatalf("status=%d: %s", status, got)
	}
	assertGatewayError(t, got, "ACTION_NOT_IMPLEMENTED")
}
