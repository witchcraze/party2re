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

	"github.com/witchcraze/party2re/internal/bank"
	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
	"github.com/witchcraze/party2re/internal/testutil/socialtest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type bankGatewayFixture struct {
	*gatewayFixture
	BankService
	service                     *bank.Service
	depositCalls, withdrawCalls int
	requestedAmount             int64
	repositoryErr               error
}

func newBankGatewayFixture(t *testing.T) *bankGatewayFixture {
	f := &bankGatewayFixture{gatewayFixture: newGatewayFixture(t)}
	f.char.Deposit = 1000
	service, err := bank.NewService(bankGatewayRepository{f})
	if err != nil {
		t.Fatal(err)
	}
	f.service = service
	return f
}

func (f *bankGatewayFixture) recordCall(ctx context.Context, actorID string, amount int64) {
	f.checkContext(ctx)
	if actorID != "hero" {
		f.t.Fatalf("wrong bank actor: %s", actorID)
	}
	f.executions++
	f.requestedAmount = amount
}

func (f *bankGatewayFixture) Deposit(ctx context.Context, actorID string, amount int64) (bank.DepositResult, error) {
	f.recordCall(ctx, actorID, amount)
	f.depositCalls++
	result, err := f.service.Deposit(ctx, actorID, amount)
	if f.afterExecute != nil {
		f.afterExecute()
	}
	return result, err
}

func (f *bankGatewayFixture) Withdraw(ctx context.Context, actorID string, amount int64) (bank.WithdrawResult, error) {
	f.recordCall(ctx, actorID, amount)
	f.withdrawCalls++
	result, err := f.service.Withdraw(ctx, actorID, amount)
	if f.afterExecute != nil {
		f.afterExecute()
	}
	return result, err
}

// Reuse Bank calculations as the database repository does, with the shared
// character feeding uncached observations after the real service mutation.
type bankGatewayRepository struct{ *bankGatewayFixture }

func (r bankGatewayRepository) GetCharacter(ctx context.Context, actorID string) (corecharacter.Character, error) {
	r.checkContext(ctx)
	if actorID != r.char.ID {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return r.char, r.repositoryErr
}

func (r bankGatewayRepository) Deposit(ctx context.Context, actorID string, amount int64) (corecharacter.Character, error) {
	c, err := r.GetCharacter(ctx, actorID)
	if err != nil {
		return corecharacter.Character{}, err
	}
	money, deposit, err := bank.CalculateDeposit(c.Money, c.Deposit, amount)
	if err != nil {
		return corecharacter.Character{}, err
	}
	r.char.Money, r.char.Deposit = money, deposit
	return r.char, nil
}

func (r bankGatewayRepository) Withdraw(ctx context.Context, actorID string, amount int64) (corecharacter.Character, int, int64, error) {
	c, err := r.GetCharacter(ctx, actorID)
	if err != nil {
		return corecharacter.Character{}, 0, 0, err
	}
	money, deposit, actual, refunded, err := bank.CalculateWithdrawal(c.Money, c.Deposit, amount)
	if err != nil {
		return corecharacter.Character{}, 0, 0, err
	}
	r.char.Money, r.char.Deposit = money, deposit
	return r.char, actual, refunded, nil
}

func (f *bankGatewayFixture) router(timers playercontext.TimerReader) http.Handler {
	opts := []Option{
		WithPlayerContext(contexttest.NewService(f.gatewayFixture, f.gatewayFixture, timers, StandingIn("town", allDefaultSceneActions("bank")...), WithTestSleepStatus(f.gatewayFixture))),
		WithBank(f), func(h *Handler) { h.homes = f.gatewayFixture },
	}
	h, err := NewTestHandler(f.gatewayFixture, f.gatewayFixture, &struct{ AdventureService }{}, &struct{ ShopService }{}, opts...)
	if err != nil {
		f.t.Fatal(err)
	}
	return h.Router()
}

func (f *bankGatewayFixture) request(router http.Handler, action, params string) (int, map[string]json.RawMessage) {
	body := `{"action":"` + action + `"`
	if params != "" {
		body += `,"params":` + params
	}
	return gatewayRequest(f.t, router, "hero", "session", "application/json", body+`}`, f.expectedContext)
}

func (f *bankGatewayFixture) assertCalls(action string, amount int64) {
	f.t.Helper()
	wantDeposit, wantWithdraw := 0, 1
	if action == "bank_deposit" {
		wantDeposit, wantWithdraw = 1, 0
	}
	if f.executions != 1 || f.depositCalls != wantDeposit || f.withdrawCalls != wantWithdraw || f.requestedAmount != amount {
		f.t.Fatalf("wrong bank calls: deposit=%d withdraw=%d amount=%d", f.depositCalls, f.withdrawCalls, f.requestedAmount)
	}
}

func TestBankGatewaySuccessAndRefreshFailure(t *testing.T) {
	for _, tc := range []struct {
		name, action                           string
		money, wantMoney, actual               int
		deposit, amount, wantDeposit, refunded int64
	}{
		{"deposit", "bank_deposit", 100, 60, 0, 1000, 40, 1040, 0},
		{"deposit all wallet funds", "bank_deposit", 100, 0, 0, 1000, 100, 1100, 0},
		{"deposit limit boundary", "bank_deposit", 100, 60, 0, bank.MaxDeposit - 40, 40, bank.MaxDeposit, 0},
		{"withdraw", "bank_withdraw", 100, 140, 40, 1000, 40, 960, 0},
		{"withdraw with empty wallet", "bank_withdraw", 0, 40, 40, 1000, 40, 960, 0},
		{"overflow refund", "bank_withdraw", bank.MaxWallet - 10, bank.MaxWallet, 10, 1000, 40, 990, 30},
		{"full wallet", "bank_withdraw", bank.MaxWallet, bank.MaxWallet, 0, bank.MaxDeposit, bank.MaxDeposit, bank.MaxDeposit, bank.MaxDeposit},
	} {
		for _, failure := range []string{"", "query", "profile"} {
			t.Run(tc.name+"/"+failure, func(t *testing.T) {
				f := newBankGatewayFixture(t)
				f.char.Money, f.char.Deposit = tc.money, tc.deposit
				f.expectedContext = context.WithValue(context.Background(), struct{}{}, "bank request")
				f.afterExecute = func() {
					if failure == "query" {
						f.queryErr = errors.New("secret query store")
					}
					if failure == "profile" {
						f.profileErr = errors.New("secret profile store")
					}
				}
				status, got := f.request(f.router(timertest.NewMemoryService()), tc.action, fmt.Sprintf(`{"amount":%d}`, tc.amount))
				if status != 200 || string(got["success"]) != "true" {
					t.Fatalf("status=%d: %s", status, got)
				}
				f.assertCalls(tc.action, tc.amount)
				if f.char.Money != tc.wantMoney || f.char.Deposit != tc.wantDeposit || int64(f.char.Money)+f.char.Deposit != int64(tc.money)+tc.deposit {
					t.Fatalf("wrong or nonconserving funds: %+v", f.char)
				}
				if tc.action == "bank_deposit" {
					var result BankDepositResult
					if err := json.Unmarshal(got["result"], &result); err != nil {
						t.Fatal(err)
					}
					want := BankDepositResult{bank.DepositResult{CharacterID: "hero", Money: tc.wantMoney, Deposit: tc.wantDeposit, Amount: tc.amount}, fmt.Sprintf("%d Gを確かに承りました。", tc.amount), commandEcho{}}
					if result != want {
						t.Fatalf("lost deposit result: %+v", result)
					}
				} else {
					var result BankWithdrawResult
					if err := json.Unmarshal(got["result"], &result); err != nil {
						t.Fatal(err)
					}
					want := BankWithdrawResult{bank.WithdrawResult{CharacterID: "hero", Money: tc.wantMoney, Deposit: tc.wantDeposit, Amount: tc.amount, ActualWithdrawn: tc.actual, Refunded: tc.refunded}, fmt.Sprintf("%d Gをお渡しいたします。", tc.amount), commandEcho{}}
					if result != want {
						t.Fatalf("lost withdrawal result: %+v", result)
					}
				}
				if failure != "" {
					if string(got["context"]) != "null" || !strings.Contains(string(got["context_error"]), "CONTEXT_REFRESH_FAILED") {
						t.Fatalf("lost refresh failure: %s", got)
					}
					return
				}
				assertGatewayContext(t, got)
				var observation PlayerContextResponse
				if err := json.Unmarshal(got["context"], &observation); err != nil {
					t.Fatal(err)
				}
				if observation.Character.Gold != tc.wantMoney {
					t.Fatalf("stale wallet: %+v", observation)
				}
			})
		}
	}
}

func TestBankGatewayServiceValidation(t *testing.T) {
	for _, tc := range []struct {
		action, code string
		amount       int64
		deposit      int64
	}{
		{"bank_deposit", "BANK_INVALID_AMOUNT", 0, 1000},
		{"bank_deposit", "BANK_INVALID_AMOUNT", -1, 1000},
		{"bank_withdraw", "BANK_INVALID_AMOUNT", 0, 1000},
		{"bank_withdraw", "BANK_INVALID_AMOUNT", -1, 1000},
		{"bank_deposit", "BANK_INSUFFICIENT_FUNDS", 101, 1000},
		{"bank_withdraw", "BANK_INSUFFICIENT_BALANCE", 1001, 1000},
	} {
		for _, refreshFails := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%d/%t", tc.action, tc.amount, refreshFails), func(t *testing.T) {
				f := newBankGatewayFixture(t)
				f.char.Deposit = tc.deposit
				before := f.char
				if refreshFails {
					f.afterExecute = func() { f.queryErr = errors.New("secret store") }
				}
				status, got := f.request(f.router(timertest.NewMemoryService()), tc.action, fmt.Sprintf(`{"amount":%d}`, tc.amount))
				if status != 400 || f.char.Money != before.Money || f.char.Deposit != before.Deposit {
					t.Fatalf("status=%d funds=%+v: %s", status, f.char, got)
				}
				f.assertCalls(tc.action, tc.amount)
				assertGatewayError(t, got, tc.code)
				if refreshFails {
					if string(got["context"]) != "null" || !strings.Contains(string(got["context_error"]), "CONTEXT_REFRESH_FAILED") {
						t.Fatalf("lost rejection: %s", got)
					}
				} else {
					assertGatewayContext(t, got)
				}
			})
		}
	}
}

func TestBankGatewayInvalidParamsAndOwnership(t *testing.T) {
	for _, action := range []string{"bank_deposit", "bank_withdraw"} {
		for _, params := range []string{"", `null`, `{}`, `[]`, `{"amount":null}`, `{"amount":"1"}`, `{"amount":1.5}`, `{"amount":true}`, `{"amount":[]}`, `{"amount":9223372036854775808}`, `{"amount":1,"character_id":"other"}`, `{"amount":1,"player_id":"other"}`, `{"amount":1,"actor_id":"other"}`} {
			t.Run(action+params, func(t *testing.T) {
				f := newBankGatewayFixture(t)
				status, got := f.request(f.router(timertest.NewMemoryService()), action, params)
				if status != 400 || f.executions != 0 || f.queryCalls != 0 {
					t.Fatalf("status=%d executions=%d: %s", status, f.executions, got)
				}
				assertGatewayError(t, got, "INVALID_ACTION_PARAMS")
			})
		}
		for _, tc := range []struct {
			path, token string
			status      int
		}{{"hero", "", 401}, {"other", "session", 403}} {
			f := newBankGatewayFixture(t)
			status, got := gatewayRequest(t, f.router(timertest.NewMemoryService()), tc.path, tc.token, "application/json", `{"action":"`+action+`","params":{"amount":1}}`, nil)
			if status != tc.status || f.executions != 0 || f.queryCalls != 0 {
				t.Fatalf("status=%d: %s", status, got)
			}
		}
	}
}

func TestBankGatewayGuardsAndReadFailures(t *testing.T) {
	for _, action := range []string{"bank_deposit", "bank_withdraw"} {
		for _, condition := range []string{"sleep", "pending wake", "pending", "overdue pending", "overdue processing", "shared sleep", "shared wake", "character read", "scheduled read", "sleep read", "shared sleep read"} {
			t.Run(action+"/"+condition, func(t *testing.T) {
				f := newBankGatewayFixture(t)
				timers := timertest.NewMemoryService()
				reader := gatewayTimers{TimerReader: timers}
				want := 409
				switch condition {
				case "pending wake":
					f.char.PendingWake = true
				case "sleep":
					if err := timers.SetLock(context.Background(), timer.CategorySleep, "hero", time.Hour); err != nil {
						t.Fatal(err)
					}
				case "pending", "overdue pending", "overdue processing":
					a := scheduling.ScheduledAction{ID: "work", State: scheduling.StatePending, ExecuteAt: time.Now().Add(time.Hour)}
					if condition != "pending" {
						a.ExecuteAt = time.Now().Add(-time.Hour)
					}
					if condition == "overdue processing" {
						a.State = scheduling.StateProcessing
					}
					f.actions = []scheduling.ScheduledAction{a}
				case "shared sleep":
					f.sleep.Sleeping = true
				case "shared wake":
					f.sleep.CanWake = true
				case "character read":
					f.characterErr = errors.New("secret character store")
					want = 500
				case "scheduled read":
					f.queryErr = errors.New("secret scheduled store")
					want = 500
				case "sleep read":
					reader.durationErr = errors.New("secret sleep store")
					want = 500
				case "shared sleep read":
					f.sleepErr = errors.New("secret shared sleep store")
					want = 500
				}
				before := f.char
				status, got := f.request(f.router(reader), action, `{"amount":1}`)
				if status != want || f.executions != 0 || f.char.Money != before.Money || f.char.Deposit != before.Deposit {
					t.Fatalf("status=%d executions=%d: %s", status, f.executions, got)
				}
				if want == 500 {
					assertGatewayError(t, got, "ACTION_PREFLIGHT_FAILED")
				} else if condition == "shared sleep" || condition == "shared wake" {
					assertGatewayError(t, got, "ACTION_SLEEPING")
					assertGatewayContext(t, got)
				} else {
					assertGatewayError(t, got, "ACTION_UNAVAILABLE")
					assertGatewayContext(t, got)
				}
			})
		}
	}
}

func TestBankGatewayExplicitErrorMappings(t *testing.T) {
	for _, action := range []string{"bank_deposit", "bank_withdraw"} {
		for _, tc := range []struct {
			err    error
			status int
			code   string
		}{
			{bank.ErrInvalidCharacterID, 400, "BANK_INVALID_CHARACTER_ID"},
			{bank.ErrInvalidAmount, 400, "BANK_INVALID_AMOUNT"},
			{bank.ErrInsufficientFunds, 400, "BANK_INSUFFICIENT_FUNDS"},
			{bank.ErrInsufficientBalance, 400, "BANK_INSUFFICIENT_BALANCE"},
			{corecharacter.ErrNotFound, 404, "CHARACTER_NOT_FOUND"},
			{errors.New("secret ambiguous store failure"), 500, "EXECUTION_FAILED"},
		} {
			t.Run(action+"/"+tc.code, func(t *testing.T) {
				f := newBankGatewayFixture(t)
				f.repositoryErr = fmt.Errorf("wrapped: %w", tc.err)
				status, got := f.request(f.router(timertest.NewMemoryService()), action, `{"amount":1}`)
				if status != tc.status || f.char.Money != 100 || f.char.Deposit != 1000 {
					t.Fatalf("status=%d: %s", status, got)
				}
				f.assertCalls(action, 1)
				assertGatewayError(t, got, tc.code)
				if tc.status == 500 {
					if _, exists := got["context"]; exists || f.queryCalls != 1 || strings.Contains(string(got["error"]), "secret") {
						t.Fatalf("unknown outcome exposed context/error: %s", got)
					}
				} else {
					assertGatewayContext(t, got)
				}
			})
		}
	}
}

type injectableProfileRepo struct {
	profiles      map[string]character.Profile
	getProfileErr error
	saveCalls     int
}

func (r *injectableProfileRepo) GetProfile(_ context.Context, id string) (character.Profile, error) {
	if r.getProfileErr != nil {
		return character.Profile{}, r.getProfileErr
	}
	p, ok := r.profiles[id]
	if !ok {
		return character.Profile{CharacterID: id, BioData: make(map[string]string), UpdatedAt: time.Now().UTC()}, nil
	}
	return p, nil
}

func (r *injectableProfileRepo) SaveProfile(_ context.Context, p character.Profile) error {
	r.saveCalls++
	r.profiles[p.CharacterID] = p
	return nil
}

type realCharRepoForBankTest struct {
	character.Repository
	profiles *injectableProfileRepo
	chars    map[string]corecharacter.Character
}

func (r *realCharRepoForBankTest) GetProfile(ctx context.Context, characterID string) (character.Profile, error) {
	return r.profiles.GetProfile(ctx, characterID)
}

func (r *realCharRepoForBankTest) FindPresentationsByIDs(ctx context.Context, ids []string) (map[string]character.Presentation, error) {
	rows := make(map[string]character.Presentation, len(ids))
	for _, id := range ids {
		p, err := r.profiles.GetProfile(ctx, id)
		if err != nil {
			return nil, err
		}
		rows[id] = character.Presentation{CharacterID: id, Color: r.chars[id].Color, AvatarURL: p.AvatarURL, AuraEffect: p.AuraEffect}
	}
	return rows, nil
}

func (*realCharRepoForBankTest) RecordFirstSave(context.Context, string) error { return nil }

func (r *realCharRepoForBankTest) Save(_ context.Context, c corecharacter.Character) error {
	r.chars[c.ID] = c
	return nil
}

func (r *realCharRepoForBankTest) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	c, ok := r.chars[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func (r *realCharRepoForBankTest) FindByPlayerID(_ context.Context, playerID string) (corecharacter.Character, error) {
	for _, c := range r.chars {
		if c.PlayerID == playerID {
			return c, nil
		}
	}
	return corecharacter.Character{}, corecharacter.ErrNotFound
}

func (r *realCharRepoForBankTest) Update(_ context.Context, c corecharacter.Character) error {
	r.chars[c.ID] = c
	return nil
}

func (r *realCharRepoForBankTest) DeleteIf(ctx context.Context, id string, confirm func(context.Context) error) error {
	if confirm != nil {
		if err := confirm(ctx); err != nil {
			return err
		}
	}
	delete(r.chars, id)
	return nil
}

func (r *realCharRepoForBankTest) DeleteSharedRows(context.Context, string) error {
	return nil
}

func (r *realCharRepoForBankTest) LockDeletionLetters(context.Context, ...string) error {
	return nil
}

type realBankRepoForBankTest struct {
	charRepo *realCharRepoForBankTest
}

func (r *realBankRepoForBankTest) GetCharacter(ctx context.Context, actorID string) (corecharacter.Character, error) {
	return r.charRepo.FindByID(ctx, actorID)
}

func (r *realBankRepoForBankTest) Deposit(ctx context.Context, actorID string, amount int64) (corecharacter.Character, error) {
	c, err := r.charRepo.FindByID(ctx, actorID)
	if err != nil {
		return corecharacter.Character{}, err
	}
	money, deposit, err := bank.CalculateDeposit(c.Money, c.Deposit, amount)
	if err != nil {
		return corecharacter.Character{}, err
	}
	c.Money, c.Deposit = money, deposit
	_ = r.charRepo.Update(ctx, c)
	return c, nil
}

func (r *realBankRepoForBankTest) Withdraw(ctx context.Context, actorID string, amount int64) (corecharacter.Character, int, int64, error) {
	c, err := r.charRepo.FindByID(ctx, actorID)
	if err != nil {
		return corecharacter.Character{}, 0, 0, err
	}
	money, deposit, actual, refunded, err := bank.CalculateWithdrawal(c.Money, c.Deposit, amount)
	if err != nil {
		return corecharacter.Character{}, 0, 0, err
	}
	c.Money, c.Deposit = money, deposit
	_ = r.charRepo.Update(ctx, c)
	return c, actual, refunded, nil
}

type emptyActionsReader struct{}

func (emptyActionsReader) FindPendingByActorID(context.Context, string) ([]scheduling.ScheduledAction, error) {
	return nil, nil
}

func TestBankGatewayRealCharacterServiceProfileReadFailure(t *testing.T) {
	charRepo := &realCharRepoForBankTest{
		chars: map[string]corecharacter.Character{
			"hero": {
				ID:       "hero",
				PlayerID: "owner",
				Name:     "Hero",
				JobID:    "job-01",
				Level:    10,
				Money:    100,
				Deposit:  1000,
				Stats:    corecharacter.Stats{HP: 50, MaxHP: 100, MP: 20, MaxMP: 20},
			},
		},
	}
	profileRepo := &injectableProfileRepo{
		profiles: map[string]character.Profile{
			"hero": {
				CharacterID: "hero",
				AvatarURL:   "https://i.imgur.com/AvBTest.gif",
				BioData:     map[string]string{"key": "saved bio"},
				UpdatedAt:   time.Now().UTC(),
			},
		},
	}
	charRepo.profiles = profileRepo

	realCharService, err := character.NewService(charRepo, socialtest.Character(), character.WithTransactionProvider(txtest.Passthrough{}), character.WithTransactionRunner(txtest.UnusedRunner{}))
	if err != nil {
		t.Fatal(err)
	}

	bankService, err := bank.NewService(&realBankRepoForBankTest{charRepo: charRepo})
	if err != nil {
		t.Fatal(err)
	}

	f := newGatewayFixture(t)
	handler, err := NewTestHandler(
		f,
		realCharService,
		&struct{ AdventureService }{},
		&struct{ ShopService }{},
		WithPlayerContext(contexttest.NewService(charRepo, emptyActionsReader{}, timertest.NewMemoryService(), StandingIn("bank"))),
		WithBank(bankService),
	)
	if err != nil {
		t.Fatal(err)
	}
	router := handler.Router()

	// 1. Inject storage failure beneath real CharacterService
	profileRepo.getProfileErr = errors.New("simulated profile storage failure")

	// Post bank_deposit amount=10
	status, got := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"bank_deposit","params":{"amount":10}}`, nil)
	if status != http.StatusOK {
		t.Fatalf("expected HTTP 200, got %d: %s", status, got)
	}
	if string(got["success"]) != "true" {
		t.Fatalf("expected success=true, got %s", got["success"])
	}

	// Result must be preserved
	var depositResult bank.DepositResult
	if err := json.Unmarshal(got["result"], &depositResult); err != nil {
		t.Fatal(err)
	}
	if depositResult.Amount != 10 || depositResult.Money != 90 || depositResult.Deposit != 1010 {
		t.Fatalf("unexpected deposit result: %+v", depositResult)
	}

	// Context must be null and context_error must be CONTEXT_REFRESH_FAILED
	if string(got["context"]) != "null" {
		t.Fatalf("expected context=null, got %s", got["context"])
	}
	if !strings.Contains(string(got["context_error"]), "CONTEXT_REFRESH_FAILED") {
		t.Fatalf("expected CONTEXT_REFRESH_FAILED in context_error, got %s", got["context_error"])
	}

	// 2. Healthy-read contrast: clear error, deposit succeeds with full context, partial update preserves fields
	profileRepo.getProfileErr = nil

	status, gotHealthy := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"bank_deposit","params":{"amount":10}}`, nil)
	if status != http.StatusOK || string(gotHealthy["success"]) != "true" {
		t.Fatalf("expected HTTP 200 success, got status=%d: %s", status, gotHealthy)
	}
	if string(gotHealthy["context"]) == "null" {
		t.Fatalf("expected non-null context on healthy read, got null")
	}
	if _, exists := gotHealthy["context_error"]; exists && string(gotHealthy["context_error"]) != "null" {
		t.Fatalf("expected null context_error, got %s", gotHealthy["context_error"])
	}
	var observation PlayerContextResponse
	if err := json.Unmarshal(gotHealthy["context"], &observation); err != nil {
		t.Fatal(err)
	}
	if observation.Character.IconURL != "https://i.imgur.com/AvBTest.gif" {
		t.Fatalf("expected icon_url to match saved avatar, got %q", observation.Character.IconURL)
	}
}

func TestBankCommandsEchoIntoThePlaceLog(t *testing.T) {
	for _, tc := range []struct {
		name, action, params string
		deposit              int64
		actor, reply         string
		wantDeposit          int64
	}{
		{"deposit", "bank_deposit", `{"amount":40}`, 1000, "＠あずける>40G", "40 Gを確かに承りました。", 1040},
		{"withdraw", "bank_withdraw", `{"amount":40}`, 1000, "＠ひきだす>40G", "40 Gをお渡しいたします。", 960},
		// bank.cgi:51-53 answers the limit before the wallet check, logged and unchanged.
		{"deposit limit", "bank_deposit", `{"amount":500}`, bank.MaxDeposit - 39, "＠あずける>500G", "お預かり上限に達しているため、今回はお受けできません。", bank.MaxDeposit - 39},
	} {
		t.Run(tc.name, func(t *testing.T) {
			log := &fakePlaceLog{}
			f, _, _, router := bankSceneRouter(t, WithPlaceLog(log))
			f.char.Name, f.char.Color, f.char.Deposit = "Hero", "#00ff00", tc.deposit
			status, raw := gatewayRequest(t, router, "hero", "session", "application/json", fmt.Sprintf(`{"action":%q,"params":%s}`, tc.action, tc.params), nil)
			if status != 200 || f.char.Deposit != tc.wantDeposit {
				t.Fatalf("%s: %d deposit %d %s", tc.action, status, f.char.Deposit, raw["error"])
			}
			want := []placelog.Entry{
				{SpeakerKind: placelog.SpeakerNPC, Name: bank.NPCName, Color: npcColor, Text: tc.reply},
				{SpeakerKind: placelog.SpeakerCharacter, SpeakerCharacterID: "hero", Name: "Hero", Color: "#00ff00", Text: tc.actor},
			}
			if log.writes != 1 || len(log.rows) != 2 {
				t.Fatalf("rows: %+v", log.rows)
			}
			for i := range want {
				got := log.rows[i]
				got.OccurredAt = time.Time{}
				if got != want[i] {
					t.Fatalf("row %d = %+v, want %+v", i, got, want[i])
				}
			}
			var result struct{ Message string }
			if err := json.Unmarshal(raw["result"], &result); err != nil || result.Message != tc.reply {
				t.Fatalf("result: %s %v", raw["result"], err)
			}
		})
	}
}

func TestBankRejectionWritesNoLogAndAppendFailureKeepsTheOutcome(t *testing.T) {
	log := &fakePlaceLog{}
	f, _, _, router := bankSceneRouter(t, WithPlaceLog(log))
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"bank_deposit","params":{"amount":101}}`, nil); status != 400 || log.writes != 0 {
		t.Fatalf("rejection: %d writes %d %s", status, log.writes, raw["error"])
	}
	log.err = errors.New("valkey down")
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"bank_withdraw","params":{"amount":40}}`, nil); status != 200 || f.char.Deposit != 960 {
		t.Fatalf("append failure changed the outcome: %d %s", status, raw["error"])
	}
}

func TestEchoCommandRequiresALegacyVerb(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("registered an echoed command without a legacy verb")
		}
	}()
	withEchoCommand[struct{}, BankDepositResult]("place_say", nil, nil)
}
