package tavern_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/tavern"
	"github.com/witchcraze/party2re/internal/testutil/taverntest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type noopInvRepo struct{}

func (noopInvRepo) FindByCharacterIDForUpdate(_ context.Context, characterID string) (coreinventory.Inventory, error) {
	return coreinventory.Inventory{CharacterID: characterID}, nil
}

func (noopInvRepo) Save(_ context.Context, _ coreinventory.Inventory) error {
	return nil
}

type mockTxProvider struct {
	runCalls int
}

func (m *mockTxProvider) RunInTx(ctx context.Context, fn func(ctx context.Context) error) error {
	m.runCalls++
	return fn(ctx)
}

type mockCharRepo struct {
	chars           map[string]corecharacter.Character
	forUpdateCalls  int
	findForUpdateFn func(ctx context.Context, id string) error
}

func (m *mockCharRepo) FindByID(ctx context.Context, id string) (corecharacter.Character, error) {
	c, ok := m.chars[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func (m *mockCharRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	m.forUpdateCalls++
	if m.findForUpdateFn != nil {
		if err := m.findForUpdateFn(ctx, id); err != nil {
			return corecharacter.Character{}, err
		}
	}
	return m.FindByID(ctx, id)
}

func (m *mockCharRepo) Update(ctx context.Context, char corecharacter.Character) error {
	m.chars[char.ID] = char
	return nil
}

type mockTavernRepo struct {
	statuses            map[string]tavern.TavernCharacterStatus
	deliveries          map[string]tavern.DeliveryReservation
	getStatusErr        error
	getDeliveryErr      error
	resetFullnessErr    error
	saveDeliveryErr     error
	upsertStatusCalls   int
	resetStatusCalls    int
	deleteDeliveryCalls int
}

func newMockTavernRepo() *mockTavernRepo {
	return &mockTavernRepo{
		statuses:   make(map[string]tavern.TavernCharacterStatus),
		deliveries: make(map[string]tavern.DeliveryReservation),
	}
}

func (m *mockTavernRepo) GetCharacterStatus(ctx context.Context, characterID string) (tavern.TavernCharacterStatus, error) {
	if m.getStatusErr != nil {
		return tavern.TavernCharacterStatus{}, m.getStatusErr
	}
	if err := ctx.Err(); err != nil {
		return tavern.TavernCharacterStatus{}, err
	}
	s, ok := m.statuses[characterID]
	if !ok {
		return tavern.TavernCharacterStatus{CharacterID: characterID, IsFull: false}, nil
	}
	return s, nil
}

func (m *mockTavernRepo) UpsertCharacterStatus(ctx context.Context, status tavern.TavernCharacterStatus) error {
	m.upsertStatusCalls++
	if err := ctx.Err(); err != nil {
		return err
	}
	m.statuses[status.CharacterID] = status
	return nil
}

func (m *mockTavernRepo) ResetFullness(ctx context.Context, characterID string) error {
	m.resetStatusCalls++
	if m.resetFullnessErr != nil {
		return m.resetFullnessErr
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s, ok := m.statuses[characterID]
	if !ok {
		s = tavern.TavernCharacterStatus{
			CharacterID: characterID,
			IsFull:      false,
		}
	} else {
		s.IsFull = false
	}
	s.UpdatedAt = time.Now().UTC()
	m.statuses[characterID] = s
	return nil
}

func (m *mockTavernRepo) GetDelivery(ctx context.Context, characterID string) (tavern.DeliveryReservation, error) {
	if m.getDeliveryErr != nil {
		return tavern.DeliveryReservation{}, m.getDeliveryErr
	}
	if err := ctx.Err(); err != nil {
		return tavern.DeliveryReservation{}, err
	}
	d, ok := m.deliveries[characterID]
	if !ok {
		return tavern.DeliveryReservation{}, tavern.ErrNoActiveDelivery
	}
	return d, nil
}

func (m *mockTavernRepo) SaveDelivery(ctx context.Context, delivery tavern.DeliveryReservation) error {
	if m.saveDeliveryErr != nil {
		return m.saveDeliveryErr
	}
	m.deliveries[delivery.CharacterID] = delivery
	return nil
}

func (m *mockTavernRepo) DeleteDelivery(ctx context.Context, characterID string) error {
	m.deleteDeliveryCalls++
	delete(m.deliveries, characterID)
	return nil
}

type mockLotteryRepo struct {
	tickets map[string]int
}

func (m *mockLotteryRepo) AddRaffleTickets(ctx context.Context, characterID string, count int) (int, error) {
	m.tickets[characterID] += count
	return m.tickets[characterID], nil
}

func (m *mockLotteryRepo) GetRaffleTickets(ctx context.Context, characterID string) (int, error) {
	return m.tickets[characterID], nil
}

type mockGuildPointAwarder struct {
	points map[string]int
}

func (m *mockGuildPointAwarder) AddGuildPoints(ctx context.Context, characterID string, points int) error {
	m.points[characterID] += points
	return nil
}

func setupTestService(t *testing.T) (*tavern.Service, *mockCharRepo, *mockTavernRepo, *mockLotteryRepo) {
	catalog, err := tavern.LoadDefaultCatalog()
	if err != nil {
		t.Fatalf("failed to load catalog: %v", err)
	}

	charRepo := &mockCharRepo{chars: make(map[string]corecharacter.Character)}
	tavernRepo := newMockTavernRepo()
	lotteryRepo := &mockLotteryRepo{tickets: make(map[string]int)}
	txProvider := &mockTxProvider{}

	svc, err := tavern.NewService(
		catalog,
		tavernRepo,
		charRepo,
		txProvider, taverntest.WithStubs(),
		tavern.WithTransactionRunner(txtest.NewEconomy(t, charRepo, noopInvRepo{}, txProvider)),
		tavern.WithLotteryRepository(lotteryRepo),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	return svc, charRepo, tavernRepo, lotteryRepo
}

func TestCatalog_LoadAndLookup(t *testing.T) {
	cat, err := tavern.LoadDefaultCatalog()
	if err != nil {
		t.Fatalf("LoadDefaultCatalog failed: %v", err)
	}

	items := cat.Items()
	if len(items) != 14 {
		t.Errorf("expected 14 menu items, got %d", len(items))
	}

	curry, found := cat.GetItem("tavern_curry")
	if !found {
		t.Fatal("expected to find tavern_curry")
	}
	if curry.Price != 400 || curry.HPHeal != 250 {
		t.Errorf("unexpected curry stats: %+v", curry)
	}

	_, found = cat.GetItem("non_existent")
	if found {
		t.Error("expected non_existent item to not be found")
	}
}

func TestTavern_GetStatus(t *testing.T) {
	svc, charRepo, tavernRepo, _ := setupTestService(t)
	ctx := context.Background()

	charID := "char-1"
	charRepo.chars[charID] = corecharacter.Character{
		ID:    charID,
		Name:  "Hero",
		Money: 1000,
		Stats: corecharacter.Stats{HP: 50, MaxHP: 100, MP: 20, MaxMP: 50},
	}

	status, err := svc.GetStatus(ctx, charID)
	if err != nil {
		t.Fatalf("GetStatus failed: %v", err)
	}
	if status.CharacterID != charID || status.IsFull || status.DeliveryReservation != nil {
		t.Errorf("unexpected status: %+v", status)
	}

	// Set full status
	now := time.Now().UTC()
	tavernRepo.statuses[charID] = tavern.TavernCharacterStatus{
		CharacterID: charID,
		IsFull:      true,
		LastEatenAt: &now,
	}

	statusFull, err := svc.GetStatus(ctx, charID)
	if err != nil {
		t.Fatalf("GetStatus failed: %v", err)
	}
	if !statusFull.IsFull {
		t.Errorf("expected character to be full")
	}
}

func TestTavern_OrderMeal_Success(t *testing.T) {
	svc, charRepo, _, lotteryRepo := setupTestService(t)
	ctx := context.Background()

	charID := "char-1"
	charRepo.chars[charID] = corecharacter.Character{
		ID:    charID,
		Name:  "Hero",
		Money: 1000,
		Stats: corecharacter.Stats{HP: 50, MaxHP: 100, MP: 10, MaxMP: 50},
	}

	// Order curry (Price: 400, HPHeal: 250, MPHeal: 0, Tickets: 5)
	res, err := svc.OrderMeal(ctx, charID, "tavern_curry")
	if err != nil {
		t.Fatalf("OrderMeal failed: %v", err)
	}

	if res.HPHealed != 50 { // capped at MaxHP - HP = 100 - 50
		t.Errorf("expected HPHealed 50, got %d", res.HPHealed)
	}
	if res.CurrentHP != 100 {
		t.Errorf("expected CurrentHP 100, got %d", res.CurrentHP)
	}
	if res.RemainingGold != 600 {
		t.Errorf("expected RemainingGold 600, got %d", res.RemainingGold)
	}
	if res.TicketsAwarded != 5 || res.TotalTickets != 5 {
		t.Errorf("expected 5 tickets, got %d total", res.TotalTickets)
	}
	if lotteryRepo.tickets[charID] != 5 {
		t.Errorf("expected lottery repo tickets 5, got %d", lotteryRepo.tickets[charID])
	}

	// Ordering again should fail because character is full
	_, err = svc.OrderMeal(ctx, charID, "tavern_water")
	if !errors.Is(err, tavern.ErrAlreadyFull) {
		t.Errorf("expected ErrAlreadyFull, got %v", err)
	}
}

func TestTavern_OrderMeal_InsufficientFunds(t *testing.T) {
	svc, charRepo, _, _ := setupTestService(t)
	ctx := context.Background()

	charID := "char-1"
	charRepo.chars[charID] = corecharacter.Character{
		ID:    charID,
		Name:  "Poor Hero",
		Money: 10,
		Stats: corecharacter.Stats{HP: 50, MaxHP: 100},
	}

	_, err := svc.OrderMeal(ctx, charID, "tavern_curry")
	if !errors.Is(err, tavern.ErrInsufficientFunds) {
		t.Errorf("expected ErrInsufficientFunds, got %v", err)
	}
}

func TestTavern_DeliveryFlow(t *testing.T) {
	svc, charRepo, tavernRepo, _ := setupTestService(t)
	ctx := context.Background()

	charID := "char-1"
	charRepo.chars[charID] = corecharacter.Character{
		ID:    charID,
		Name:  "Hero",
		Money: 2000,
		Stats: corecharacter.Stats{HP: 20, MaxHP: 100, MP: 5, MaxMP: 50},
	}

	// 1. Reserve delivery for full course (Price: 3000 -> succeeds without deducting funds)
	delivCourse, err := svc.ReserveDelivery(ctx, charID, "tavern_full_course")
	if err != nil {
		t.Fatalf("ReserveDelivery for full course failed: %v", err)
	}
	if delivCourse.ItemID != "tavern_full_course" || delivCourse.Price != 3000 {
		t.Errorf("unexpected delivery: %+v", delivCourse)
	}
	if charRepo.chars[charID].Money != 2000 {
		t.Errorf("expected Money intact (2000), got %d", charRepo.chars[charID].Money)
	}

	// 2. Reserve delivery for omelet rice (Price: 750, HPHeal: 500, MPHeal: 100, Tickets: 7)
	deliv, err := svc.ReserveDelivery(ctx, charID, "tavern_omelet_rice")
	if err != nil {
		t.Fatalf("ReserveDelivery failed: %v", err)
	}
	if deliv.ItemID != "tavern_omelet_rice" || deliv.Price != 750 {
		t.Errorf("unexpected delivery: %+v", deliv)
	}

	// 3. Get delivery
	delivFetched, err := svc.GetDelivery(ctx, charID)
	if err != nil {
		t.Fatalf("GetDelivery failed: %v", err)
	}
	if delivFetched.ItemID != deliv.ItemID {
		t.Errorf("mismatch delivery items")
	}

	// 4. Claim delivery after adventure
	res, err := svc.ClaimDelivery(ctx, charID)
	if err != nil {
		t.Fatalf("ClaimDelivery failed: %v", err)
	}
	if res.HPHealed != 80 || res.CurrentHP != 100 {
		t.Errorf("expected HP 100 (healed 80), got HP %d healed %d", res.CurrentHP, res.HPHealed)
	}
	if res.MPHealed != 45 || res.CurrentMP != 50 {
		t.Errorf("expected MP 50 (healed 45), got MP %d healed %d", res.CurrentMP, res.MPHealed)
	}
	if res.RemainingGold != 1250 {
		t.Errorf("expected RemainingGold 1250, got %d", res.RemainingGold)
	}

	if res.TicketsAwarded != 0 {
		t.Errorf("expected TicketsAwarded 0 on delivery, got %d", res.TicketsAwarded)
	}

	// 5. Delivery should STILL be active (standing order / recurring contract)
	delivAfter, err := svc.GetDelivery(ctx, charID)
	if err != nil {
		t.Fatalf("expected delivery to remain active after claim, got error: %v", err)
	}
	if delivAfter.ItemID != deliv.ItemID {
		t.Errorf("expected delivery item %s, got %s", deliv.ItemID, delivAfter.ItemID)
	}

	// 6. Character should NOT be full after delivery
	status, err := tavernRepo.GetCharacterStatus(ctx, charID)
	if err != nil {
		t.Fatalf("GetCharacterStatus failed: %v", err)
	}
	if status.IsFull {
		t.Errorf("expected character to NOT be full after delivery claim")
	}

	// 7. Subsequent ClaimDelivery succeeds again (standing order)
	char := charRepo.chars[charID]
	char.Stats.HP = 50
	charRepo.chars[charID] = char

	res2, err := svc.ClaimDelivery(ctx, charID)
	if err != nil {
		t.Fatalf("subsequent ClaimDelivery failed: %v", err)
	}
	if res2.HPHealed != 50 || res2.CurrentHP != 100 {
		t.Errorf("expected HP 100 (healed 50), got HP %d healed %d", res2.CurrentHP, res2.HPHealed)
	}
	if res2.RemainingGold != 500 { // 1250 - 750 = 500
		t.Errorf("expected RemainingGold 500, got %d", res2.RemainingGold)
	}

	// 8. Cancel delivery explicitly removes the standing order
	if err := svc.CancelDelivery(ctx, charID); err != nil {
		t.Fatalf("CancelDelivery failed: %v", err)
	}
	_, err = svc.GetDelivery(ctx, charID)
	if !errors.Is(err, tavern.ErrNoActiveDelivery) {
		t.Errorf("expected ErrNoActiveDelivery after cancel, got %v", err)
	}
	_, err = svc.ClaimDelivery(ctx, charID)
	if !errors.Is(err, tavern.ErrNoActiveDelivery) {
		t.Errorf("expected ErrNoActiveDelivery on claim after cancel, got %v", err)
	}
}

func TestTavern_CancelDelivery(t *testing.T) {
	svc, charRepo, _, _ := setupTestService(t)
	ctx := context.Background()

	charID := "char-1"
	charRepo.chars[charID] = corecharacter.Character{
		ID:    charID,
		Name:  "Hero",
		Money: 500,
	}

	// Cancel with no active delivery
	err := svc.CancelDelivery(ctx, charID)
	if !errors.Is(err, tavern.ErrNoActiveDelivery) {
		t.Errorf("expected ErrNoActiveDelivery, got %v", err)
	}

	// Reserve and then cancel
	_, err = svc.ReserveDelivery(ctx, charID, "tavern_water")
	if err != nil {
		t.Fatalf("ReserveDelivery failed: %v", err)
	}

	err = svc.CancelDelivery(ctx, charID)
	if err != nil {
		t.Fatalf("CancelDelivery failed: %v", err)
	}

	_, err = svc.GetDelivery(ctx, charID)
	if !errors.Is(err, tavern.ErrNoActiveDelivery) {
		t.Errorf("expected ErrNoActiveDelivery after cancel, got %v", err)
	}
}

func TestTavern_DeliveryReadErrors(t *testing.T) {
	storageErr := errors.New("delivery storage failure")
	tests := []struct {
		name    string
		cancel  bool
		wantErr error
	}{
		{name: "wrapped repository error", wantErr: storageErr},
		{name: "cancelled context", cancel: true, wantErr: context.Canceled},
	}
	operations := []struct {
		name string
		call func(*tavern.Service, context.Context, string) error
	}{
		{
			name: "get",
			call: func(svc *tavern.Service, ctx context.Context, characterID string) error {
				_, err := svc.GetDelivery(ctx, characterID)
				return err
			},
		},
		{
			name: "cancel",
			call: func(svc *tavern.Service, ctx context.Context, characterID string) error {
				return svc.CancelDelivery(ctx, characterID)
			},
		},
		{
			name: "claim",
			call: func(svc *tavern.Service, ctx context.Context, characterID string) error {
				_, err := svc.ClaimDelivery(ctx, characterID)
				return err
			},
		},
		{
			name: "status",
			call: func(svc *tavern.Service, ctx context.Context, characterID string) error {
				_, err := svc.GetStatus(ctx, characterID)
				return err
			},
		},
	}

	for _, operation := range operations {
		t.Run(operation.name, func(t *testing.T) {
			for _, test := range tests {
				t.Run(test.name, func(t *testing.T) {
					svc, charRepo, repo, _ := setupTestService(t)
					const characterID = "char-delivery-read-error"
					charRepo.chars[characterID] = corecharacter.Character{
						ID:    characterID,
						Name:  "DeliveryHero",
						Money: 2000,
						Stats: corecharacter.Stats{HP: 20, MaxHP: 100, MP: 5, MaxMP: 50},
					}
					if _, err := svc.ReserveDelivery(context.Background(), characterID, "tavern_omelet_rice"); err != nil {
						t.Fatalf("ReserveDelivery: %v", err)
					}
					repo.statuses[characterID] = tavern.TavernCharacterStatus{
						CharacterID:     characterID,
						TotalMealsEaten: 3,
						TotalGoldSpent:  800,
					}
					initialCharacter := charRepo.chars[characterID]
					initialDelivery := repo.deliveries[characterID]
					initialStatus := repo.statuses[characterID]

					ctx := context.Background()
					if test.cancel {
						var cancel context.CancelFunc
						ctx, cancel = context.WithCancel(ctx)
						cancel()
					} else {
						repo.getDeliveryErr = fmt.Errorf("read reservation: %w", test.wantErr)
					}

					err := operation.call(svc, ctx, characterID)
					if !errors.Is(err, test.wantErr) {
						t.Fatalf("expected error %v, got %v", test.wantErr, err)
					}
					if errors.Is(err, tavern.ErrNoActiveDelivery) {
						t.Fatalf("expected operational read error, got %v", err)
					}
					if got := charRepo.chars[characterID]; got != initialCharacter {
						t.Errorf("character changed after failed %s: got %+v, want %+v", operation.name, got, initialCharacter)
					}
					if got := repo.deliveries[characterID]; got != initialDelivery {
						t.Errorf("delivery changed after failed %s: got %+v, want %+v", operation.name, got, initialDelivery)
					}
					if got := repo.statuses[characterID]; got != initialStatus {
						t.Errorf("tavern status changed after failed %s: got %+v, want %+v", operation.name, got, initialStatus)
					}
					if operation.name == "cancel" && repo.deleteDeliveryCalls != 0 {
						t.Errorf("expected no reservation deletion after failed read, got %d calls", repo.deleteDeliveryCalls)
					}
					if operation.name == "claim" && repo.upsertStatusCalls != 0 {
						t.Errorf("expected no status update after failed read, got %d calls", repo.upsertStatusCalls)
					}
				})
			}
		})
	}
}

func TestTavern_OrderMeal_AwardsGuildPoints(t *testing.T) {
	catalog, err := tavern.LoadDefaultCatalog()
	if err != nil {
		t.Fatalf("failed to load catalog: %v", err)
	}

	charRepo := &mockCharRepo{chars: make(map[string]corecharacter.Character)}
	tavernRepo := newMockTavernRepo()
	txProvider := &mockTxProvider{}
	guildAwarder := &mockGuildPointAwarder{points: make(map[string]int)}

	svc, err := tavern.NewService(
		catalog,
		tavernRepo,
		charRepo,
		txProvider, taverntest.WithStubs(),
		tavern.WithTransactionRunner(txtest.NewEconomy(t, charRepo, noopInvRepo{}, txProvider)),
		tavern.WithGuildPointAwarder(guildAwarder),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	ctx := context.Background()
	charID := "char-guild"
	charRepo.chars[charID] = corecharacter.Character{
		ID:    charID,
		Name:  "GuildMember",
		Money: 500,
		Stats: corecharacter.Stats{
			HP:    10,
			MaxHP: 50,
			MP:    5,
			MaxMP: 20,
		},
	}

	res, err := svc.OrderMeal(ctx, charID, "tavern_curry")
	if err != nil {
		t.Fatalf("OrderMeal failed: %v", err)
	}
	if res.CharacterID != charID {
		t.Errorf("expected character ID %s, got %s", charID, res.CharacterID)
	}

	// Legacy bar.cgi:118 awards +2 GP
	if guildAwarder.points[charID] != 2 {
		t.Errorf("expected 2 guild points awarded, got %d", guildAwarder.points[charID])
	}
}

func TestService_GetMenu(t *testing.T) {
	svc, _, _, _ := setupTestService(t)
	menu := svc.GetMenu()
	if len(menu) == 0 {
		t.Fatal("expected non-empty menu from default catalog")
	}
	for _, item := range menu {
		if item.ID == "" || item.Name == "" || item.Price <= 0 {
			t.Errorf("invalid menu item: %+v", item)
		}
	}
}

func TestService_ResetFullness(t *testing.T) {
	svc, charRepo, tavernRepo, _ := setupTestService(t)
	ctx := context.Background()
	charID := "char-reset"
	charRepo.chars[charID] = corecharacter.Character{
		ID:   charID,
		Name: "ResetTester",
	}

	// 1. Invalid char ID
	if err := svc.ResetFullness(ctx, "   "); !errors.Is(err, tavern.ErrInvalidCharacterID) {
		t.Fatalf("expected ErrInvalidCharacterID, got %v", err)
	}

	// 2. Set fullness to true, then reset
	tavernRepo.statuses[charID] = tavern.TavernCharacterStatus{
		CharacterID:     charID,
		IsFull:          true,
		TotalMealsEaten: 7,
		TotalGoldSpent:  1234,
	}
	if err := svc.ResetFullness(ctx, charID); err != nil {
		t.Fatalf("ResetFullness failed: %v", err)
	}
	st, err := tavernRepo.GetCharacterStatus(ctx, charID)
	if err != nil {
		t.Fatalf("GetCharacterStatus failed: %v", err)
	}
	if st.IsFull {
		t.Errorf("expected IsFull=false, got true")
	}
	if st.TotalMealsEaten != 7 || st.TotalGoldSpent != 1234 {
		t.Errorf("expected counters preserved, got meals=%d gold=%d", st.TotalMealsEaten, st.TotalGoldSpent)
	}

	// 3. Storage error: must propagate error without mutating status or overwriting history
	sentinelErr := errors.New("sentinel storage error")
	tavernRepo.resetFullnessErr = sentinelErr
	callsBefore := tavernRepo.resetStatusCalls
	if err := svc.ResetFullness(ctx, charID); !errors.Is(err, sentinelErr) {
		t.Fatalf("expected sentinelErr, got %v", err)
	}
	if tavernRepo.resetStatusCalls != callsBefore+1 {
		t.Errorf("expected ResetFullness called once on error, got %d", tavernRepo.resetStatusCalls-callsBefore)
	}
	tavernRepo.resetFullnessErr = nil

	// Verify history remained intact
	st, err = tavernRepo.GetCharacterStatus(ctx, charID)
	if err != nil {
		t.Fatalf("GetCharacterStatus failed: %v", err)
	}
	if st.TotalMealsEaten != 7 || st.TotalGoldSpent != 1234 {
		t.Errorf("expected historical fields intact, got meals=%d gold=%d", st.TotalMealsEaten, st.TotalGoldSpent)
	}

	// 4. Canceled context: must propagate without mutating status
	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()
	callsBefore = tavernRepo.resetStatusCalls
	if err := svc.ResetFullness(canceledCtx, charID); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if tavernRepo.resetStatusCalls != callsBefore+1 {
		t.Errorf("expected ResetFullness called once on cancel, got %d", tavernRepo.resetStatusCalls-callsBefore)
	}

	// 5. Missing status default: nonexistent record initializes with IsFull=false
	missingCharID := "char-missing-status"
	if err := svc.ResetFullness(ctx, missingCharID); err != nil {
		t.Fatalf("ResetFullness for missing status failed: %v", err)
	}
	missingSt, err := tavernRepo.GetCharacterStatus(ctx, missingCharID)
	if err != nil {
		t.Fatalf("GetCharacterStatus failed: %v", err)
	}
	if missingSt.IsFull {
		t.Errorf("expected IsFull=false for newly initialized status")
	}
}

func TestTavern_GetStatus_StorageError(t *testing.T) {
	svc, charRepo, tavernRepo, _ := setupTestService(t)
	ctx := context.Background()
	charID := "char-status-err"
	charRepo.chars[charID] = corecharacter.Character{
		ID:    charID,
		Name:  "StatusHero",
		Money: 500,
	}

	sentinelErr := errors.New("read storage failure")
	tavernRepo.getStatusErr = sentinelErr

	_, err := svc.GetStatus(ctx, charID)
	if !errors.Is(err, sentinelErr) {
		t.Fatalf("expected sentinelErr, got %v", err)
	}

	// Canceled context
	tavernRepo.getStatusErr = nil
	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()
	_, err = svc.GetStatus(canceledCtx, charID)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	// Missing status: succeeds with IsFull=false
	st, err := svc.GetStatus(ctx, charID)
	if err != nil {
		t.Fatalf("GetStatus with missing status failed: %v", err)
	}
	if st.IsFull {
		t.Errorf("expected IsFull=false for missing status")
	}
}

func TestTavern_OrderMeal_StorageError(t *testing.T) {
	svc, charRepo, tavernRepo, _ := setupTestService(t)
	ctx := context.Background()
	charID := "char-order-err"
	charRepo.chars[charID] = corecharacter.Character{
		ID:    charID,
		Name:  "OrderHero",
		Money: 1000,
		Stats: corecharacter.Stats{HP: 50, MaxHP: 100},
	}
	tavernRepo.statuses[charID] = tavern.TavernCharacterStatus{
		CharacterID:     charID,
		IsFull:          false,
		TotalMealsEaten: 5,
		TotalGoldSpent:  1000,
	}

	sentinelErr := errors.New("order storage failure")
	tavernRepo.getStatusErr = sentinelErr
	callsBefore := tavernRepo.upsertStatusCalls

	_, err := svc.OrderMeal(ctx, charID, "tavern_curry")
	if !errors.Is(err, sentinelErr) {
		t.Fatalf("expected sentinelErr, got %v", err)
	}
	if tavernRepo.upsertStatusCalls != callsBefore {
		t.Errorf("expected no status upsert on error")
	}
	if charRepo.chars[charID].Money != 1000 {
		t.Errorf("expected money intact, got %d", charRepo.chars[charID].Money)
	}
	tavernRepo.getStatusErr = nil

	// Verify history preserved
	st, err := tavernRepo.GetCharacterStatus(ctx, charID)
	if err != nil {
		t.Fatalf("GetCharacterStatus failed: %v", err)
	}
	if st.TotalMealsEaten != 5 || st.TotalGoldSpent != 1000 {
		t.Errorf("expected counters preserved, got meals=%d gold=%d", st.TotalMealsEaten, st.TotalGoldSpent)
	}

	// Healthy contrast
	res, err := svc.OrderMeal(ctx, charID, "tavern_curry")
	if err != nil {
		t.Fatalf("OrderMeal failed: %v", err)
	}
	if res.RemainingGold != 600 {
		t.Errorf("expected 600 remaining gold, got %d", res.RemainingGold)
	}
	st, err = tavernRepo.GetCharacterStatus(ctx, charID)
	if err != nil {
		t.Fatalf("GetCharacterStatus failed: %v", err)
	}
	if st.TotalMealsEaten != 6 || st.TotalGoldSpent != 1400 || !st.IsFull {
		t.Errorf("unexpected updated status: %+v", st)
	}
}

func TestTavern_ClaimDelivery_StorageError(t *testing.T) {
	svc, charRepo, tavernRepo, _ := setupTestService(t)
	ctx := context.Background()
	charID := "char-claim-err"
	charRepo.chars[charID] = corecharacter.Character{
		ID:    charID,
		Name:  "ClaimHero",
		Money: 2000,
		Stats: corecharacter.Stats{HP: 20, MaxHP: 100},
	}
	tavernRepo.statuses[charID] = tavern.TavernCharacterStatus{
		CharacterID:     charID,
		IsFull:          false,
		TotalMealsEaten: 3,
		TotalGoldSpent:  800,
	}

	_, err := svc.ReserveDelivery(ctx, charID, "tavern_omelet_rice")
	if err != nil {
		t.Fatalf("ReserveDelivery failed: %v", err)
	}

	sentinelErr := errors.New("claim storage failure")
	tavernRepo.getStatusErr = sentinelErr
	callsBefore := tavernRepo.upsertStatusCalls

	_, err = svc.ClaimDelivery(ctx, charID)
	if !errors.Is(err, sentinelErr) {
		t.Fatalf("expected sentinelErr, got %v", err)
	}
	if tavernRepo.upsertStatusCalls != callsBefore {
		t.Errorf("expected no status upsert on error")
	}
	if charRepo.chars[charID].Money != 2000 {
		t.Errorf("expected money intact, got %d", charRepo.chars[charID].Money)
	}
	tavernRepo.getStatusErr = nil

	// Verify history preserved
	st, err := tavernRepo.GetCharacterStatus(ctx, charID)
	if err != nil {
		t.Fatalf("GetCharacterStatus failed: %v", err)
	}
	if st.TotalMealsEaten != 3 || st.TotalGoldSpent != 800 {
		t.Errorf("expected counters preserved, got meals=%d gold=%d", st.TotalMealsEaten, st.TotalGoldSpent)
	}

	// Healthy contrast
	res, err := svc.ClaimDelivery(ctx, charID)
	if err != nil {
		t.Fatalf("ClaimDelivery failed: %v", err)
	}
	if res.RemainingGold != 1250 {
		t.Errorf("expected 1250 remaining gold, got %d", res.RemainingGold)
	}
	st, err = tavernRepo.GetCharacterStatus(ctx, charID)
	if err != nil {
		t.Fatalf("GetCharacterStatus failed: %v", err)
	}
	if st.TotalMealsEaten != 4 || st.TotalGoldSpent != 1550 {
		t.Errorf("unexpected updated status: %+v", st)
	}
}

func TestTavern_Delivery_ZeroFundsLifecycle(t *testing.T) {
	svc, charRepo, _, _ := setupTestService(t)
	ctx := context.Background()

	charID := "zero-hero"
	charRepo.chars[charID] = corecharacter.Character{
		ID:    charID,
		Name:  "ZeroHero",
		Money: 0,
		Stats: corecharacter.Stats{HP: 20, MaxHP: 100, MP: 5, MaxMP: 50},
	}

	// 1. 0G character reserves expensive meal (3000G)
	deliv, err := svc.ReserveDelivery(ctx, charID, "tavern_full_course")
	if err != nil {
		t.Fatalf("expected 0G reservation to succeed, got %v", err)
	}
	if deliv.ItemID != "tavern_full_course" || deliv.Price != 3000 {
		t.Errorf("unexpected delivery: %+v", deliv)
	}
	if charRepo.chars[charID].Money != 0 {
		t.Errorf("expected 0G intact, got %d", charRepo.chars[charID].Money)
	}

	// 2. Overwrite / replace reservation with omelet rice (750G) while still having 0G
	delivOmelet, err := svc.ReserveDelivery(ctx, charID, "tavern_omelet_rice")
	if err != nil {
		t.Fatalf("expected overwrite reservation to succeed with 0G, got %v", err)
	}
	if delivOmelet.ItemID != "tavern_omelet_rice" || delivOmelet.Price != 750 {
		t.Errorf("unexpected delivery: %+v", delivOmelet)
	}
	if charRepo.chars[charID].Money != 0 {
		t.Errorf("expected 0G intact after overwrite, got %d", charRepo.chars[charID].Money)
	}

	fetched, err := svc.GetDelivery(ctx, charID)
	if err != nil {
		t.Fatalf("GetDelivery failed: %v", err)
	}
	if fetched.ItemID != "tavern_omelet_rice" {
		t.Errorf("expected replaced item tavern_omelet_rice, got %s", fetched.ItemID)
	}

	// 3. Claim before acquiring funds -> fails with ErrInsufficientFunds
	_, err = svc.ClaimDelivery(ctx, charID)
	if unpaid, ok := errors.AsType[tavern.UnaffordableDeliveryError](err); !ok || !errors.Is(err, tavern.ErrInsufficientFunds) || unpaid.ItemName != delivOmelet.ItemName {
		t.Fatalf("expected the unpaid meal named in ErrInsufficientFunds, got %v", err)
	}

	// Reservation retained
	fetchedAfterFailedClaim, err := svc.GetDelivery(ctx, charID)
	if err != nil {
		t.Fatalf("expected reservation retained after failed claim: %v", err)
	}
	if fetchedAfterFailedClaim.ItemID != "tavern_omelet_rice" {
		t.Errorf("expected reservation retained as tavern_omelet_rice, got %s", fetchedAfterFailedClaim.ItemID)
	}

	// Character money and stats intact
	c := charRepo.chars[charID]
	if c.Money != 0 || c.Stats.HP != 20 || c.Stats.MP != 5 {
		t.Errorf("expected state untouched after failed claim: money=%d hp=%d mp=%d", c.Money, c.Stats.HP, c.Stats.MP)
	}

	// 4. Character earns funds (e.g. 1000G from adventure)
	c.Money = 1000
	charRepo.chars[charID] = c

	// 5. Claim delivery now succeeds
	claimRes, err := svc.ClaimDelivery(ctx, charID)
	if err != nil {
		t.Fatalf("ClaimDelivery failed after earning funds: %v", err)
	}
	if claimRes.RemainingGold != 250 { // 1000 - 750 = 250
		t.Errorf("expected RemainingGold 250, got %d", claimRes.RemainingGold)
	}
	if claimRes.HPHealed != 80 || claimRes.CurrentHP != 100 {
		t.Errorf("expected HP 100 healed 80, got HP %d healed %d", claimRes.CurrentHP, claimRes.HPHealed)
	}
	if claimRes.MPHealed != 45 || claimRes.CurrentMP != 50 {
		t.Errorf("expected MP 50 healed 45, got MP %d healed %d", claimRes.CurrentMP, claimRes.MPHealed)
	}

	// Reservation still retained (standing order)
	fetchedAfterSuccess, err := svc.GetDelivery(ctx, charID)
	if err != nil {
		t.Fatalf("expected standing order retained after success: %v", err)
	}
	if fetchedAfterSuccess.ItemID != "tavern_omelet_rice" {
		t.Errorf("expected standing order tavern_omelet_rice, got %s", fetchedAfterSuccess.ItemID)
	}

	// 6. Cancel delivery succeeds without funds requirement
	if err := svc.CancelDelivery(ctx, charID); err != nil {
		t.Fatalf("CancelDelivery failed: %v", err)
	}
	_, err = svc.GetDelivery(ctx, charID)
	if !errors.Is(err, tavern.ErrNoActiveDelivery) {
		t.Errorf("expected ErrNoActiveDelivery after cancel, got %v", err)
	}
}

func TestTavern_ReserveDelivery_ValidationAndErrors(t *testing.T) {
	svc, charRepo, tavernRepo, _ := setupTestService(t)
	ctx := context.Background()

	charID := "valid-char"
	charRepo.chars[charID] = corecharacter.Character{
		ID:    charID,
		Name:  "Hero",
		Money: 0,
	}

	// Blank character ID
	_, err := svc.ReserveDelivery(ctx, "", "tavern_water")
	if !errors.Is(err, tavern.ErrInvalidCharacterID) {
		t.Errorf("expected ErrInvalidCharacterID for empty id, got %v", err)
	}

	// Non-existent character
	_, err = svc.ReserveDelivery(ctx, "nonexistent", "tavern_water")
	if !errors.Is(err, tavern.ErrCharacterNotFound) {
		t.Errorf("expected ErrCharacterNotFound for missing char, got %v", err)
	}

	// Non-existent menu item
	_, err = svc.ReserveDelivery(ctx, charID, "unknown_dish")
	if !errors.Is(err, tavern.ErrMenuItemNotFound) {
		t.Errorf("expected ErrMenuItemNotFound for unknown dish, got %v", err)
	}

	// Storage error on SaveDelivery
	storageErr := errors.New("storage failure")
	tavernRepo.saveDeliveryErr = storageErr
	_, err = svc.ReserveDelivery(ctx, charID, "tavern_water")
	if !errors.Is(err, storageErr) {
		t.Errorf("expected storageErr, got %v", err)
	}
}

func TestTavern_ClaimDelivery_RecoversZeroHPSurvivor(t *testing.T) {
	svc, charRepo, _, _ := setupTestService(t)
	ctx := context.Background()

	charID := "fallen-survivor"
	charRepo.chars[charID] = corecharacter.Character{
		ID:    charID,
		Name:  "Fallen",
		Money: 200,
		Stats: corecharacter.Stats{HP: 0, MaxHP: 100, MP: 0, MaxMP: 50},
	}

	if _, err := svc.ReserveDelivery(ctx, charID, "tavern_water"); err != nil {
		t.Fatalf("ReserveDelivery failed: %v", err)
	}
	res, err := svc.ClaimDelivery(ctx, charID)
	if err != nil {
		t.Fatalf("ClaimDelivery failed: %v", err)
	}
	if res.HPHealed != 40 || res.CurrentHP != 40 {
		t.Errorf("got HPHealed=%d CurrentHP=%d, want 40/40", res.HPHealed, res.CurrentHP)
	}
	if got := charRepo.chars[charID]; got.Stats.HP != 40 {
		t.Errorf("persisted HP = %d, want 40", got.Stats.HP)
	}
}

func TestTavern_SettleDelivery(t *testing.T) {
	ctx := context.Background()
	claimErr := errors.New("delivery storage unavailable")

	t.Run("no active delivery returns nil", func(t *testing.T) {
		svc, charRepo, _, _ := setupTestService(t)
		charRepo.chars["hero"] = corecharacter.Character{ID: "hero", Money: 500}
		got, err := svc.SettleDelivery(ctx, "hero")
		if err != nil || got != nil {
			t.Fatalf("SettleDelivery = (%+v, %v), want (nil, nil)", got, err)
		}
	})

	t.Run("affordable delivery returns paid outcome", func(t *testing.T) {
		svc, charRepo, _, _ := setupTestService(t)
		charRepo.chars["hero"] = corecharacter.Character{ID: "hero", Money: 500, Stats: corecharacter.Stats{HP: 50, MaxHP: 100}}
		res, err := svc.ReserveDelivery(ctx, "hero", "tavern_water")
		if err != nil {
			t.Fatal(err)
		}
		got, err := svc.SettleDelivery(ctx, "hero")
		if err != nil || got == nil || !got.Paid || got.ItemName != res.ItemName {
			t.Fatalf("SettleDelivery = (%+v, %v), want paid %q", got, err, res.ItemName)
		}
	})

	t.Run("unaffordable delivery returns unpaid outcome without error", func(t *testing.T) {
		svc, charRepo, _, _ := setupTestService(t)
		charRepo.chars["hero"] = corecharacter.Character{ID: "hero", Money: 0}
		res, err := svc.ReserveDelivery(ctx, "hero", "tavern_water")
		if err != nil {
			t.Fatal(err)
		}
		got, err := svc.SettleDelivery(ctx, "hero")
		if err != nil || got == nil || got.Paid || got.ItemName != res.ItemName {
			t.Fatalf("SettleDelivery = (%+v, %v), want unpaid %q", got, err, res.ItemName)
		}
	})

	t.Run("storage error propagates", func(t *testing.T) {
		svc, charRepo, tavernRepo, _ := setupTestService(t)
		charRepo.chars["hero"] = corecharacter.Character{ID: "hero", Money: 500}
		tavernRepo.getDeliveryErr = claimErr
		if _, err := svc.SettleDelivery(ctx, "hero"); !errors.Is(err, claimErr) {
			t.Fatalf("SettleDelivery error = %v, want %v", err, claimErr)
		}
	})
}

func TestTavern_SettleExit(t *testing.T) {
	ctx := context.Background()

	t.Run("resets fullness before settling delivery", func(t *testing.T) {
		svc, charRepo, tavernRepo, _ := setupTestService(t)
		charRepo.chars["hero"] = corecharacter.Character{ID: "hero", Money: 500}
		tavernRepo.statuses["hero"] = tavern.TavernCharacterStatus{CharacterID: "hero", IsFull: true}
		res, err := svc.ReserveDelivery(ctx, "hero", "tavern_water")
		if err != nil {
			t.Fatal(err)
		}
		got, err := svc.SettleExit(ctx, "hero")
		if err != nil || got == nil || !got.Paid || got.ItemName != res.ItemName {
			t.Fatalf("SettleExit = (%+v, %v), want paid %q", got, err, res.ItemName)
		}
		if tavernRepo.statuses["hero"].IsFull || tavernRepo.resetStatusCalls != 1 {
			t.Fatalf("fullness not reset: status=%+v calls=%d", tavernRepo.statuses["hero"], tavernRepo.resetStatusCalls)
		}
	})

	t.Run("reset fullness failure stops before delivery claim", func(t *testing.T) {
		svc, charRepo, tavernRepo, _ := setupTestService(t)
		charRepo.chars["hero"] = corecharacter.Character{ID: "hero", Money: 500}
		if _, err := svc.ReserveDelivery(ctx, "hero", "tavern_water"); err != nil {
			t.Fatal(err)
		}
		resetErr := errors.New("reset failed")
		tavernRepo.resetFullnessErr = resetErr
		if _, err := svc.SettleExit(ctx, "hero"); !errors.Is(err, resetErr) {
			t.Fatalf("SettleExit error = %v, want %v", err, resetErr)
		}
		if charRepo.chars["hero"].Money != 500 {
			t.Fatalf("delivery claimed despite ResetFullness failure: money=%d", charRepo.chars["hero"].Money)
		}
	})
}

func TestTavern_NewService_RequiresDependencies(t *testing.T) {
	catalog, err := tavern.LoadDefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for want, drop := range map[error]tavern.Option{
		tavern.ErrNilTxRunner:          tavern.WithTransactionRunner(nil),
		tavern.ErrNilLotteryRepository: tavern.WithLotteryRepository(nil),
		tavern.ErrNilGuildPointAwarder: tavern.WithGuildPointAwarder(nil),
	} {
		_, err = tavern.NewService(catalog, newMockTavernRepo(), &mockCharRepo{chars: map[string]corecharacter.Character{}}, &mockTxProvider{}, taverntest.WithStubs(), drop)
		if !errors.Is(err, want) {
			t.Errorf("NewService = %v, want %v", err, want)
		}
	}
	repo, chars, tx := newMockTavernRepo(), &mockCharRepo{}, &mockTxProvider{}
	for want, build := range map[error]func() (*tavern.Service, error){
		tavern.ErrNilCatalog: func() (*tavern.Service, error) {
			return tavern.NewService(nil, repo, chars, tx, taverntest.WithStubs())
		},
		tavern.ErrNilRepository: func() (*tavern.Service, error) {
			return tavern.NewService(catalog, nil, chars, tx, taverntest.WithStubs())
		},
		tavern.ErrNilCharacterRepository: func() (*tavern.Service, error) {
			return tavern.NewService(catalog, repo, nil, tx, taverntest.WithStubs())
		},
		tavern.ErrNilTxProvider: func() (*tavern.Service, error) {
			return tavern.NewService(catalog, repo, chars, nil, taverntest.WithStubs())
		},
	} {
		if _, err := build(); !errors.Is(err, want) {
			t.Errorf("NewService = %v, want %v", err, want)
		}
	}
}

func TestTavern_ExactBalanceAndOverdraft(t *testing.T) {
	ctx := context.Background()

	t.Run("OrderMeal exact balance succeeds and overdraft fails", func(t *testing.T) {
		svc, charRepo, _, _ := setupTestService(t)
		charRepo.chars["hero"] = corecharacter.Character{
			ID:    "hero",
			Money: 19,
			Stats: corecharacter.Stats{HP: 10, MaxHP: 100},
		}
		if _, err := svc.OrderMeal(ctx, "hero", "tavern_water"); !errors.Is(err, tavern.ErrInsufficientFunds) {
			t.Fatalf("overdraft OrderMeal = %v, want ErrInsufficientFunds", err)
		}
		if charRepo.chars["hero"].Money != 19 {
			t.Fatalf("money changed on overdraft: %d", charRepo.chars["hero"].Money)
		}

		c := charRepo.chars["hero"]
		c.Money = 20
		charRepo.chars["hero"] = c
		res, err := svc.OrderMeal(ctx, "hero", "tavern_water")
		if err != nil {
			t.Fatalf("exact-balance OrderMeal failed: %v", err)
		}
		if res.RemainingGold != 0 || charRepo.chars["hero"].Money != 0 {
			t.Fatalf("remaining gold = %d / persisted %d, want 0", res.RemainingGold, charRepo.chars["hero"].Money)
		}
	})

	t.Run("ClaimDelivery exact balance succeeds and overdraft fails", func(t *testing.T) {
		svc, charRepo, _, _ := setupTestService(t)
		charRepo.chars["hero"] = corecharacter.Character{
			ID:    "hero",
			Money: 19,
			Stats: corecharacter.Stats{HP: 10, MaxHP: 100},
		}
		if _, err := svc.ReserveDelivery(ctx, "hero", "tavern_water"); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.ClaimDelivery(ctx, "hero"); !errors.Is(err, tavern.ErrInsufficientFunds) {
			t.Fatalf("overdraft ClaimDelivery = %v, want ErrInsufficientFunds", err)
		}
		if charRepo.chars["hero"].Money != 19 {
			t.Fatalf("money changed on overdraft: %d", charRepo.chars["hero"].Money)
		}

		c := charRepo.chars["hero"]
		c.Money = 20
		charRepo.chars["hero"] = c
		res, err := svc.ClaimDelivery(ctx, "hero")
		if err != nil {
			t.Fatalf("exact-balance ClaimDelivery failed: %v", err)
		}
		if res.RemainingGold != 0 || charRepo.chars["hero"].Money != 0 {
			t.Fatalf("remaining gold = %d / persisted %d, want 0", res.RemainingGold, charRepo.chars["hero"].Money)
		}
	})
}

func TestTavern_DeliveryMutations_LockAndGuard(t *testing.T) {
	catalog, err := tavern.LoadDefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	t.Run("ReserveDelivery and CancelDelivery run in tx with Rank-2 character lock", func(t *testing.T) {
		charRepo := &mockCharRepo{chars: map[string]corecharacter.Character{
			"hero": {ID: "hero", Name: "Hero", Money: 100},
		}}
		tavernRepo := newMockTavernRepo()
		txProvider := &mockTxProvider{}
		svc, err := tavern.NewService(
			catalog, tavernRepo, charRepo, txProvider, taverntest.WithStubs(),
			tavern.WithTransactionRunner(txtest.NewEconomy(t, charRepo, noopInvRepo{}, txProvider)),
		)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := svc.ReserveDelivery(ctx, "hero", "tavern_water"); err != nil {
			t.Fatalf("ReserveDelivery failed: %v", err)
		}
		if txProvider.runCalls != 1 || charRepo.forUpdateCalls != 1 {
			t.Fatalf("ReserveDelivery txCalls=%d forUpdateCalls=%d, want 1/1", txProvider.runCalls, charRepo.forUpdateCalls)
		}

		if err := svc.CancelDelivery(ctx, "hero"); err != nil {
			t.Fatalf("CancelDelivery failed: %v", err)
		}
		if txProvider.runCalls != 2 || charRepo.forUpdateCalls != 2 {
			t.Fatalf("CancelDelivery txCalls=%d forUpdateCalls=%d, want 2/2", txProvider.runCalls, charRepo.forUpdateCalls)
		}
	})

	t.Run("mutation guard rejects ReserveDelivery and CancelDelivery before writing", func(t *testing.T) {
		guardErr := errors.New("character is busy in normal run")
		charRepo := &mockCharRepo{
			chars: map[string]corecharacter.Character{
				"hero": {ID: "hero", Name: "Hero", Money: 100},
			},
			findForUpdateFn: func(context.Context, string) error { return guardErr },
		}
		tavernRepo := newMockTavernRepo()
		tavernRepo.deliveries["hero"] = tavern.DeliveryReservation{CharacterID: "hero", ItemID: "tavern_water"}
		txProvider := &mockTxProvider{}
		svc, err := tavern.NewService(
			catalog, tavernRepo, charRepo, txProvider, taverntest.WithStubs(),
			tavern.WithTransactionRunner(txtest.NewEconomy(t, charRepo, noopInvRepo{}, txProvider)),
		)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := svc.ReserveDelivery(ctx, "hero", "tavern_curry"); !errors.Is(err, guardErr) {
			t.Fatalf("ReserveDelivery guard err = %v, want %v", err, guardErr)
		}
		if tavernRepo.deliveries["hero"].ItemID != "tavern_water" {
			t.Fatalf("delivery overwritten despite guard rejection: %+v", tavernRepo.deliveries["hero"])
		}

		if err := svc.CancelDelivery(ctx, "hero"); !errors.Is(err, guardErr) {
			t.Fatalf("CancelDelivery guard err = %v, want %v", err, guardErr)
		}
		if tavernRepo.deleteDeliveryCalls != 0 {
			t.Fatalf("DeleteDelivery called despite guard rejection")
		}
	})

	t.Run("CancelDelivery returns ErrCharacterNotFound for missing character", func(t *testing.T) {
		svc, _, _, _ := setupTestService(t)
		if err := svc.CancelDelivery(ctx, "missing"); !errors.Is(err, tavern.ErrCharacterNotFound) {
			t.Fatalf("CancelDelivery missing char = %v, want ErrCharacterNotFound", err)
		}
	})
}
