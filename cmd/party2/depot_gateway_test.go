package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	apihttp "github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/character"
	"github.com/witchcraze/party2re/internal/core/item"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
	"github.com/witchcraze/party2re/internal/testutil/socialtest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
	"github.com/witchcraze/party2re/internal/testutil/tradetest"
)

type depotGatewayPlayer struct {
	apihttp.PlayerService
	owner string
}

func (p depotGatewayPlayer) Authenticate(_ context.Context, token string) (coreplayer.Player, error) {
	if token != "session" {
		return coreplayer.Player{}, coreplayer.ErrAuthentication
	}
	return coreplayer.Player{ID: p.owner}, nil
}

type depotGatewayObservation struct {
	playercontext.NavigationRepository
}

func (depotGatewayObservation) Load(context.Context, string) (playercontext.Selection, error) {
	return playercontext.Selection{Destination: "depot"}, nil
}

func (depotGatewayObservation) FindPendingByActorID(context.Context, string) ([]scheduling.ScheduledAction, error) {
	return []scheduling.ScheduledAction{}, nil
}

func (f depotEquipmentFixture) gateway(t *testing.T) http.Handler {
	t.Helper()
	observation := depotGatewayObservation{}
	townActions, _, _ := playercontext.DefaultSceneActions("town")
	depotActions, _, _ := playercontext.DefaultSceneActions("depot")
	pc := contexttest.NewService(f.core.charRepo, observation, timertest.NewMemoryService(),
		playercontext.WithNavigation(observation,
			playercontext.SceneDefinition{ID: "town", Actions: townActions},
			playercontext.SceneDefinition{ID: "depot", Parent: "town", Pageable: true, Actions: depotActions}))
	chars, err := character.NewService(f.core.charRepo, socialtest.Character(), character.WithTransactionProvider(f.core.txProvider), character.WithTransactionRunner(f.core.economy))
	if err != nil {
		t.Fatal(err)
	}
	return newStubGateway(t, depotGatewayPlayer{owner: f.sender.PlayerID}, chars, map[string]apihttp.Option{
		"depot": apihttp.WithDepot(f.econ.depot), "playerContext": apihttp.WithPlayerContext(pc),
	}).Router()
}

func (f depotEquipmentFixture) gatewayMove(router http.Handler, send bool) *httptest.ResponseRecorder {
	action, params := "depot_deposit", `{"item_id":"`+f.instance.ID+`"}`
	if send {
		action, params = "depot_send_item", `{"item_id":"`+f.instance.ID+`","recipient_name":"`+f.recipient.Name+`"}`
	}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/characters/"+f.sender.ID+"/actions", strings.NewReader(`{"action":"`+action+`","params":`+params+`}`))
	r.Header.Set("Authorization", "Bearer session")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	return w
}

func TestWireDepotGatewayMovement_Integration(t *testing.T) {
	for _, send := range []bool{false, true} {
		for _, failSave := range []bool{false, true} {
			t.Run(fmt.Sprintf("send=%t/failSave=%t", send, failSave), func(t *testing.T) {
				f := newDepotEquipmentFixture(t, item.SlotMainHand, true)
				if failSave {
					var err error
					f.econ.depot, err = depot.NewService(depotMovementStorageFailure{f.econ.depotRepo}, f.core.charRepo, f.core.invRepo, tradetest.Depot(),
						depot.WithEconomy(f.core.economy),
						depot.WithTransactionProvider(f.core.txProvider),
						depot.WithItemDefinitionProvider(f.core.itemCatalog), depot.WithEquipmentRepository(f.econ.equipRepo), depot.WithCharacterNames(f.core.charRepo))
					if err != nil {
						t.Fatal(err)
					}
				}
				before := f.state(t)
				w := f.gatewayMove(f.gateway(t), send)
				if failSave {
					if w.Code != 500 || !strings.Contains(w.Body.String(), `"EXECUTION_FAILED"`) || strings.Contains(w.Body.String(), errDepotEquipmentPersistence.Error()) {
						t.Fatalf("save failure: %d %s", w.Code, w.Body.String())
					}
					if after := f.state(t); !reflect.DeepEqual(before, after) {
						t.Fatal("failed Gateway move changed assets or equipment")
					}
					return
				}
				var response struct {
					Success bool
					Context *apihttp.PlayerContextResponse
				}
				if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
					t.Fatal(err)
				}
				if w.Code != 200 || !response.Success || response.Context == nil || response.Context.Scene.LocationID != "depot" {
					t.Fatalf("Gateway move: %d %s", w.Code, w.Body.String())
				}
				f.assertMoved(t, item.SlotMainHand, true, send)
			})
		}
	}
}

func TestWireDepotGatewayMovementConcurrency_Integration(t *testing.T) {
	f := newDepotEquipmentFixture(t, item.SlotMainHand, true)
	router := f.gateway(t)
	var deposits, sends atomic.Int64
	result := testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(worker, op int) error {
		send := (worker+op)%2 == 0
		w := f.gatewayMove(router, send)
		if w.Code == 404 && strings.Contains(w.Body.String(), `"DEPOT_ITEM_NOT_FOUND"`) {
			return nil
		}
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"success":true`) {
			return fmt.Errorf("Gateway movement: %d %s", w.Code, w.Body.String())
		}
		if send {
			sends.Add(1)
		} else {
			deposits.Add(1)
		}
		return nil
	})
	if result.Failures != 0 || deposits.Load()+sends.Load() != 1 {
		t.Fatalf("result=%+v deposits=%d sends=%d", result, deposits.Load(), sends.Load())
	}
	f.assertMoved(t, item.SlotMainHand, true, sends.Load() == 1)
}

func (f depotEquipmentFixture) gatewaySendMoney(router http.Handler, amount int) *httptest.ResponseRecorder {
	body := fmt.Sprintf(`{"action":"depot_send_money","params":{"amount":%d,"recipient_name":"%s"}}`, amount, f.recipient.Name)
	r := httptest.NewRequest(http.MethodPost, "/api/v1/characters/"+f.sender.ID+"/actions", strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer session")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	return w
}

// Concurrent Gateway remittances conserve gold and never overdraw the sender.
func TestWireDepotGatewaySendMoneyConcurrency_Integration(t *testing.T) {
	f := newDepotEquipmentFixture(t, item.SlotMainHand, false)
	router := f.gateway(t)
	if w := f.gatewaySendMoney(router, 1001); w.Code != 400 || !strings.Contains(w.Body.String(), `"DEPOT_INSUFFICIENT_FUNDS"`) {
		t.Fatalf("overdraft: %d %s", w.Code, w.Body.String())
	}
	var sent atomic.Int64
	result := testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(_, _ int) error {
		w := f.gatewaySendMoney(router, 300)
		if w.Code == 400 && strings.Contains(w.Body.String(), `"DEPOT_INSUFFICIENT_FUNDS"`) {
			return nil
		}
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"success":true`) {
			return fmt.Errorf("Gateway remittance: %d %s", w.Code, w.Body.String())
		}
		sent.Add(1)
		return nil
	})
	after := f.state(t)
	if held := heldGold(t, f.econ.depot, f.recipient.ID); result.Failures != 0 || sent.Load() != 3 || after.sender.Money != 100 || after.recipient.Money != 2000 || held != 900 {
		t.Fatalf("result=%+v sent=%d sender=%d recipient=%d held=%d", result, sent.Load(), after.sender.Money, after.recipient.Money, held)
	}
}

func heldGold(t *testing.T, svc *depot.Service, characterID string) int {
	t.Helper()
	values, err := svc.PendingRemittances(context.Background(), characterID)
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, v := range values {
		total += v.Amount
	}
	return total
}

// Concurrent sends and collections neither lose nor duplicate held gold.
func TestWireDepotRemittanceSendAndCollectConcurrency_Integration(t *testing.T) {
	f := newDepotEquipmentFixture(t, item.SlotMainHand, false)
	ctx := context.Background()
	before := f.state(t)
	var collected atomic.Int64
	result := testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(worker, op int) error {
		if (worker+op)%2 == 0 {
			_, err := f.econ.depot.SendMoney(ctx, f.sender.ID, f.recipient.Name, 1)
			return err
		}
		_, got, err := f.econ.depot.WithdrawItem(ctx, f.recipient.ID, "")
		if errors.Is(err, depot.ErrInvalidItemInstanceID) {
			return nil // Nothing was held yet.
		}
		for _, r := range got {
			collected.Add(int64(r.Amount))
		}
		return err
	})
	after := f.state(t)
	held := heldGold(t, f.econ.depot, f.recipient.ID)
	sent := before.sender.Money - after.sender.Money
	if result.Failures != 0 || sent != int(result.TotalOps+1)/2 || after.recipient.Money-before.recipient.Money != int(collected.Load()) || int(collected.Load())+held != sent {
		t.Fatalf("result=%+v sent=%d collected=%d held=%d", result, sent, collected.Load(), held)
	}
}
