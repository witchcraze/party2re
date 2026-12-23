package lottery_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/lottery"
)

type mockLotteryRepo struct {
	getRaffleTicketsFn                  func(ctx context.Context, charID string) (int, error)
	useRaffleTicketsFn                  func(ctx context.Context, charID string, count int) (int, error)
	getActiveTakarakujiRoundFn          func(ctx context.Context) (lottery.TakarakujiRound, error)
	getActiveTakarakujiRoundForUpdateFn func(ctx context.Context) (lottery.TakarakujiRound, error)
	createTakarakujiRoundFn             func(ctx context.Context, round lottery.TakarakujiRound) (lottery.TakarakujiRound, error)
	countTakarakujiTicketsFn            func(ctx context.Context, roundID int) (int, error)
	hasCharacterPurchasedTakarakujiFn   func(ctx context.Context, roundID int, characterID string) (bool, error)
	purchaseTakarakujiTicketFn          func(ctx context.Context, roundID int, characterID string, goldCost int) (lottery.TakarakujiTicket, corecharacter.Character, error)
	listRoundTakarakujiTicketsFn        func(ctx context.Context, roundID int) ([]lottery.TakarakujiTicket, error)
	settleTakarakujiRoundFn             func(ctx context.Context, roundID int, drawnAt time.Time, winningTickets []lottery.TakarakujiTicket) error
}

func (m *mockLotteryRepo) GetRaffleTickets(ctx context.Context, charID string) (int, error) {
	if m.getRaffleTicketsFn != nil {
		return m.getRaffleTicketsFn(ctx, charID)
	}
	return 0, nil
}
func (m *mockLotteryRepo) UseRaffleTickets(ctx context.Context, charID string, count int) (int, error) {
	if m.useRaffleTicketsFn != nil {
		return m.useRaffleTicketsFn(ctx, charID, count)
	}
	return 0, nil
}
func (m *mockLotteryRepo) GetActiveTakarakujiRound(ctx context.Context) (lottery.TakarakujiRound, error) {
	if m.getActiveTakarakujiRoundFn != nil {
		return m.getActiveTakarakujiRoundFn(ctx)
	}
	return lottery.TakarakujiRound{}, lottery.ErrRoundNotFound
}
func (m *mockLotteryRepo) GetActiveTakarakujiRoundForUpdate(ctx context.Context) (lottery.TakarakujiRound, error) {
	if m.getActiveTakarakujiRoundForUpdateFn != nil {
		return m.getActiveTakarakujiRoundForUpdateFn(ctx)
	}
	if m.getActiveTakarakujiRoundFn != nil {
		return m.getActiveTakarakujiRoundFn(ctx)
	}
	return lottery.TakarakujiRound{}, lottery.ErrRoundNotFound
}
func (m *mockLotteryRepo) CreateTakarakujiRound(ctx context.Context, round lottery.TakarakujiRound) (lottery.TakarakujiRound, error) {
	if m.createTakarakujiRoundFn != nil {
		return m.createTakarakujiRoundFn(ctx, round)
	}
	round.RoundID = 1
	return round, nil
}
func (m *mockLotteryRepo) CountTakarakujiTickets(ctx context.Context, roundID int) (int, error) {
	if m.countTakarakujiTicketsFn != nil {
		return m.countTakarakujiTicketsFn(ctx, roundID)
	}
	return 0, nil
}
func (m *mockLotteryRepo) HasCharacterPurchasedTakarakuji(ctx context.Context, roundID int, characterID string) (bool, error) {
	if m.hasCharacterPurchasedTakarakujiFn != nil {
		return m.hasCharacterPurchasedTakarakujiFn(ctx, roundID, characterID)
	}
	return false, nil
}
func (m *mockLotteryRepo) PurchaseTakarakujiTicket(ctx context.Context, roundID int, characterID string, goldCost int) (lottery.TakarakujiTicket, corecharacter.Character, error) {
	if m.purchaseTakarakujiTicketFn != nil {
		return m.purchaseTakarakujiTicketFn(ctx, roundID, characterID, goldCost)
	}
	return lottery.TakarakujiTicket{ID: "ticket-1", RoundID: roundID, CharacterID: characterID}, corecharacter.Character{Money: 100000 - goldCost}, nil
}
func (m *mockLotteryRepo) ListRoundTakarakujiTickets(ctx context.Context, roundID int) ([]lottery.TakarakujiTicket, error) {
	if m.listRoundTakarakujiTicketsFn != nil {
		return m.listRoundTakarakujiTicketsFn(ctx, roundID)
	}
	return nil, nil
}
func (m *mockLotteryRepo) SettleTakarakujiRound(ctx context.Context, roundID int, drawnAt time.Time, winningTickets []lottery.TakarakujiTicket) error {
	if m.settleTakarakujiRoundFn != nil {
		return m.settleTakarakujiRoundFn(ctx, roundID, drawnAt, winningTickets)
	}
	return nil
}

type mockDepotRepo struct {
	depot map[string]depot.Depot
}

func (m *mockDepotRepo) FindByCharacterID(ctx context.Context, characterID string) (depot.Depot, error) {
	d, ok := m.depot[characterID]
	if !ok {
		return depot.NewDepotWithCapacity(characterID, 10, 0, 0)
	}
	return d, nil
}

func (m *mockDepotRepo) FindByCharacterIDForUpdate(ctx context.Context, characterID string) (depot.Depot, error) {
	return m.FindByCharacterID(ctx, characterID)
}

func (m *mockDepotRepo) Save(ctx context.Context, d depot.Depot) error {
	if m.depot == nil {
		m.depot = make(map[string]depot.Depot)
	}
	m.depot[d.CharacterID] = d
	return nil
}

type mockTxProvider struct {
	called     bool
	committed  bool
	rolledBack bool
}

func (m *mockTxProvider) RunInTx(ctx context.Context, fn func(ctx context.Context) error) error {
	m.called = true
	err := fn(ctx)
	if err != nil {
		m.rolledBack = true
		return err
	}
	m.committed = true
	return nil
}

type mockItemDefProvider struct {
	names map[string]string
}

func (m *mockItemDefProvider) FindByID(id string) (coreitem.Definition, error) {
	if name, ok := m.names[id]; ok {
		return coreitem.Definition{ID: id, Name: name}, nil
	}
	return coreitem.Definition{ID: id, Name: id}, nil
}

type fixedClock struct {
	now time.Time
}

func (c fixedClock) Now() time.Time {
	return c.now
}

type mockInventoryRepo struct {
	inventories map[string]coreinventory.Inventory
}

func (m *mockInventoryRepo) FindByCharacterID(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
	if m.inventories == nil {
		m.inventories = make(map[string]coreinventory.Inventory)
	}
	inv, ok := m.inventories[characterID]
	if !ok {
		inv, _ = coreinventory.New(characterID)
		m.inventories[characterID] = inv
	}
	return inv, nil
}

func (m *mockInventoryRepo) FindByCharacterIDForUpdate(ctx context.Context, characterID string) (coreinventory.Inventory, error) {
	return m.FindByCharacterID(ctx, characterID)
}

func (m *mockInventoryRepo) Save(ctx context.Context, value coreinventory.Inventory) error {
	if m.inventories == nil {
		m.inventories = make(map[string]coreinventory.Inventory)
	}
	m.inventories[value.CharacterID] = value
	return nil
}

type mockCharacterRepo struct {
	characters map[string]corecharacter.Character
	findErr    error
}

func (m *mockCharacterRepo) FindByID(ctx context.Context, id string) (corecharacter.Character, error) {
	if m.findErr != nil {
		return corecharacter.Character{}, m.findErr
	}
	if m.characters == nil {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	c, ok := m.characters[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func (m *mockCharacterRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return m.FindByID(ctx, id)
}

func (m *mockCharacterRepo) Update(ctx context.Context, value corecharacter.Character) error {
	if m.characters == nil {
		m.characters = make(map[string]corecharacter.Character)
	}
	m.characters[value.ID] = value
	return nil
}

func TestTakarakujiCandidatePools(t *testing.T) {
	if len(lottery.IttoPrizeCandidates) != 5 {
		t.Errorf("expected 5 IttoPrizeCandidates, got %d", len(lottery.IttoPrizeCandidates))
	}
	ittoCount265 := 0
	for _, c := range lottery.IttoPrizeCandidates {
		if c == "item-265" {
			ittoCount265++
		}
	}
	if ittoCount265 != 2 {
		t.Errorf("expected 2x item-265 in IttoPrizeCandidates, got %d", ittoCount265)
	}

	if len(lottery.NitoPrizeCandidates) != 9 {
		t.Errorf("expected 9 NitoPrizeCandidates, got %d", len(lottery.NitoPrizeCandidates))
	}
	nitoCount264 := 0
	for _, c := range lottery.NitoPrizeCandidates {
		if c == "item-264" {
			nitoCount264++
		}
	}
	if nitoCount264 != 2 {
		t.Errorf("expected 2x item-264 in NitoPrizeCandidates, got %d", nitoCount264)
	}

	if len(lottery.SantoPrizeCandidates) != 9 {
		t.Errorf("expected 9 SantoPrizeCandidates, got %d", len(lottery.SantoPrizeCandidates))
	}
	santoCount263 := 0
	for _, c := range lottery.SantoPrizeCandidates {
		if c == "item-263" {
			santoCount263++
		}
	}
	if santoCount263 != 2 {
		t.Errorf("expected 2x item-263 in SantoPrizeCandidates, got %d", santoCount263)
	}
}

// #1249 intentionally keeps direct selection across every candidate slot.
func TestRollNewRoundPrizes_AllCandidateSlots(t *testing.T) {
	originalReader := rand.Reader
	t.Cleanup(func() { rand.Reader = originalReader })

	tests := []struct {
		name         string
		rollPosition int
		prizes       []string
	}{
		{"first", 0, []string{"item-129", "item-266", "item-265", "item-265", "item-255"}},
		{"second", 1, []string{"item-168", "item-264", "item-150", "item-173", "item-207", "item-264", "armor-40", "weapon-40", "item-265"}},
		{"third", 3, []string{"item-126", "item-244", "item-243", "item-199", "item-253", "item-254", "item-263", "item-263", "item-264"}},
	}
	for rank, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for index, want := range tt.prizes {
				for _, amounts := range [][2]byte{{0, 0}, {1, 1}, {1, 2}} {
					rolls := []byte{0, 0, amounts[0], 0, amounts[1]}
					rolls[tt.rollPosition] = byte(index)
					rand.Reader = bytes.NewReader(rolls)
					p1, a1, p2, a2, p3, a3, err := lottery.RollNewRoundPrizes()
					if err != nil {
						t.Fatal(err)
					}
					if got := []string{p1, p2, p3}[rank]; got != want {
						t.Errorf("slot %d: got %s, want %s", index, got, want)
					}
					if a1 != 1 || a2 != int(amounts[0])+1 || a3 != int(amounts[1])+2 {
						t.Errorf("amounts = %d/%d/%d, rolls = %v", a1, a2, a3, amounts)
					}
				}
			}
		})
	}
}

func TestNextDrawDateJST(t *testing.T) {
	jst := time.FixedZone("JST", 9*60*60)

	tests := []struct {
		name     string
		input    time.Time
		expected time.Time
	}{
		{
			name:     "1st of month -> 11th",
			input:    time.Date(2026, 9, 1, 12, 0, 0, 0, jst),
			expected: time.Date(2026, 9, 11, 0, 0, 0, 0, jst),
		},
		{
			name:     "10th of month -> 11th",
			input:    time.Date(2026, 9, 10, 23, 59, 0, 0, jst),
			expected: time.Date(2026, 9, 11, 0, 0, 0, 0, jst),
		},
		{
			name:     "11th of month -> 21st",
			input:    time.Date(2026, 9, 11, 0, 0, 0, 0, jst),
			expected: time.Date(2026, 9, 21, 0, 0, 0, 0, jst),
		},
		{
			name:     "20th of month -> 21st",
			input:    time.Date(2026, 9, 20, 15, 30, 0, 0, jst),
			expected: time.Date(2026, 9, 21, 0, 0, 0, 0, jst),
		},
		{
			name:     "21st of month -> 1st of next month",
			input:    time.Date(2026, 9, 21, 1, 0, 0, 0, jst),
			expected: time.Date(2026, 10, 1, 0, 0, 0, 0, jst),
		},
		{
			name:     "30th of month -> 1st of next month",
			input:    time.Date(2026, 9, 30, 23, 59, 0, 0, jst),
			expected: time.Date(2026, 10, 1, 0, 0, 0, 0, jst),
		},
		{
			name:     "December 25th -> January 1st next year",
			input:    time.Date(2026, 12, 25, 10, 0, 0, 0, jst),
			expected: time.Date(2027, 1, 1, 0, 0, 0, 0, jst),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := lottery.NextDrawDateJST(tt.input)
			if !got.Equal(tt.expected) {
				t.Errorf("NextDrawDateJST(%v) = %v; want %v", tt.input, got, tt.expected)
			}
		})
	}
}

func TestGetTakarakujiStatus(t *testing.T) {
	jst := time.FixedZone("JST", 9*60*60)
	fixedTime := time.Date(2026, 9, 5, 10, 0, 0, 0, jst)

	repo := &mockLotteryRepo{
		getActiveTakarakujiRoundFn: func(ctx context.Context) (lottery.TakarakujiRound, error) {
			return lottery.TakarakujiRound{
				RoundID:      1,
				DrawDate:     time.Date(2026, 9, 11, 0, 0, 0, 0, jst),
				IsDrawn:      false,
				Prize1ItemID: "item-129",
				Prize1Amount: 1,
				Prize2ItemID: "weapon-40",
				Prize2Amount: 2,
				Prize3ItemID: "item-126",
				Prize3Amount: 3,
			}, nil
		},
		countTakarakujiTicketsFn: func(ctx context.Context, roundID int) (int, error) {
			return 8, nil
		},
	}

	itemProvider := &mockItemDefProvider{
		names: map[string]string{
			"item-129":  "神の錬金レシピ",
			"weapon-40": "流銀の剣",
			"item-126":  "超魔力水",
		},
	}

	svc, err := lottery.NewService(repo,
		lottery.WithItemDefinitionProvider(itemProvider),
		lottery.WithClock(fixedClock{now: fixedTime}),
	)
	if err != nil {
		t.Fatal(err)
	}

	status, err := svc.GetTakarakujiStatus(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if status.RoundID != 1 {
		t.Errorf("RoundID = %d; want 1", status.RoundID)
	}
	if status.TicketPrice != 30000 {
		t.Errorf("TicketPrice = %d; want 30000", status.TicketPrice)
	}
	if status.MaxTickets != 20 {
		t.Errorf("MaxTickets = %d; want 20", status.MaxTickets)
	}
	if status.SoldCount != 8 {
		t.Errorf("SoldCount = %d; want 8", status.SoldCount)
	}
	if status.RemainingTickets != 12 {
		t.Errorf("RemainingTickets = %d; want 12", status.RemainingTickets)
	}
	if status.IsSoldOut {
		t.Error("IsSoldOut should be false")
	}
	if len(status.Prizes) != 3 {
		t.Fatalf("Prizes len = %d; want 3", len(status.Prizes))
	}
	if status.Prizes[0].ItemName != "神の錬金レシピ" || status.Prizes[0].WinnersCount != 1 {
		t.Errorf("Prize 1 = %+v", status.Prizes[0])
	}
	if status.Prizes[1].ItemName != "流銀の剣" || status.Prizes[1].WinnersCount != 2 {
		t.Errorf("Prize 2 = %+v", status.Prizes[1])
	}
	if status.Prizes[2].ItemName != "超魔力水" || status.Prizes[2].WinnersCount != 3 {
		t.Errorf("Prize 3 = %+v", status.Prizes[2])
	}
}

func TestBuyTakarakujiTicket(t *testing.T) {
	jst := time.FixedZone("JST", 9*60*60)
	fixedTime := time.Date(2026, 9, 5, 10, 0, 0, 0, jst)

	t.Run("Successful purchase", func(t *testing.T) {
		repo := &mockLotteryRepo{
			getActiveTakarakujiRoundFn: func(ctx context.Context) (lottery.TakarakujiRound, error) {
				return lottery.TakarakujiRound{
					RoundID:  1,
					DrawDate: time.Date(2026, 9, 11, 0, 0, 0, 0, jst),
				}, nil
			},
			purchaseTakarakujiTicketFn: func(ctx context.Context, roundID int, characterID string, goldCost int) (lottery.TakarakujiTicket, corecharacter.Character, error) {
				return lottery.TakarakujiTicket{
					ID:          "ticket-123",
					RoundID:     1,
					CharacterID: characterID,
					PurchasedAt: fixedTime,
				}, corecharacter.Character{ID: characterID, Money: 70000}, nil
			},
		}

		svc, err := lottery.NewService(repo, lottery.WithClock(fixedClock{now: fixedTime}))
		if err != nil {
			t.Fatal(err)
		}

		res, err := svc.BuyTakarakujiTicket(context.Background(), "char-1")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Ticket.ID != "ticket-123" {
			t.Errorf("ticket id = %s", res.Ticket.ID)
		}
		if res.RemainingGold != 70000 {
			t.Errorf("remaining gold = %d", res.RemainingGold)
		}
		if got := res.DrawDate.In(time.FixedZone("JST", 9*60*60)).Format("2006/01/02"); got != "2026/09/11" {
			t.Errorf("draw date = %s; want 2026/09/11", got)
		}
	})

	t.Run("Insufficient gold", func(t *testing.T) {
		repo := &mockLotteryRepo{
			getActiveTakarakujiRoundFn: func(ctx context.Context) (lottery.TakarakujiRound, error) {
				return lottery.TakarakujiRound{RoundID: 1, DrawDate: time.Now()}, nil
			},
			purchaseTakarakujiTicketFn: func(ctx context.Context, roundID int, characterID string, goldCost int) (lottery.TakarakujiTicket, corecharacter.Character, error) {
				return lottery.TakarakujiTicket{}, corecharacter.Character{}, lottery.ErrInsufficientGold
			},
		}
		svc, _ := lottery.NewService(repo)
		_, err := svc.BuyTakarakujiTicket(context.Background(), "poor-char")
		if !errors.Is(err, lottery.ErrInsufficientGold) {
			t.Errorf("expected ErrInsufficientGold, got %v", err)
		}
	})

	t.Run("Sold out (20 reached)", func(t *testing.T) {
		repo := &mockLotteryRepo{
			getActiveTakarakujiRoundFn: func(ctx context.Context) (lottery.TakarakujiRound, error) {
				return lottery.TakarakujiRound{RoundID: 1, DrawDate: time.Now()}, nil
			},
			purchaseTakarakujiTicketFn: func(ctx context.Context, roundID int, characterID string, goldCost int) (lottery.TakarakujiTicket, corecharacter.Character, error) {
				return lottery.TakarakujiTicket{}, corecharacter.Character{}, lottery.ErrSoldOut
			},
		}
		svc, _ := lottery.NewService(repo)
		_, err := svc.BuyTakarakujiTicket(context.Background(), "char-late")
		if !errors.Is(err, lottery.ErrSoldOut) {
			t.Errorf("expected ErrSoldOut, got %v", err)
		}
	})

	t.Run("Already purchased (1 per person)", func(t *testing.T) {
		repo := &mockLotteryRepo{
			getActiveTakarakujiRoundFn: func(ctx context.Context) (lottery.TakarakujiRound, error) {
				return lottery.TakarakujiRound{RoundID: 1, DrawDate: time.Now()}, nil
			},
			purchaseTakarakujiTicketFn: func(ctx context.Context, roundID int, characterID string, goldCost int) (lottery.TakarakujiTicket, corecharacter.Character, error) {
				return lottery.TakarakujiTicket{}, corecharacter.Character{}, lottery.ErrAlreadyPurchased
			},
		}
		svc, _ := lottery.NewService(repo)
		_, err := svc.BuyTakarakujiTicket(context.Background(), "char-greedy")
		if !errors.Is(err, lottery.ErrAlreadyPurchased) {
			t.Errorf("expected ErrAlreadyPurchased, got %v", err)
		}
	})
}

func TestDrawTakarakuji(t *testing.T) {
	jst := time.FixedZone("JST", 9*60*60)
	drawTime := time.Date(2026, 9, 11, 0, 0, 0, 0, jst)

	activeRound := lottery.TakarakujiRound{
		RoundID:      1,
		DrawDate:     drawTime,
		IsDrawn:      false,
		Prize1ItemID: "item-129",
		Prize1Amount: 1,
		Prize2ItemID: "weapon-40",
		Prize2Amount: 2,
		Prize3ItemID: "item-126",
		Prize3Amount: 3,
	}

	tickets := []lottery.TakarakujiTicket{
		{ID: "t-1", RoundID: 1, CharacterID: "char-1"},
		{ID: "t-2", RoundID: 1, CharacterID: "char-2"},
		{ID: "t-3", RoundID: 1, CharacterID: "char-3"},
	}

	var settledRoundID int
	var settledWinningTickets []lottery.TakarakujiTicket
	var createdRound lottery.TakarakujiRound

	repo := &mockLotteryRepo{
		getActiveTakarakujiRoundFn: func(ctx context.Context) (lottery.TakarakujiRound, error) {
			return activeRound, nil
		},
		listRoundTakarakujiTicketsFn: func(ctx context.Context, roundID int) ([]lottery.TakarakujiTicket, error) {
			return tickets, nil
		},
		settleTakarakujiRoundFn: func(ctx context.Context, roundID int, drawnAt time.Time, winningTickets []lottery.TakarakujiTicket) error {
			settledRoundID = roundID
			settledWinningTickets = winningTickets
			return nil
		},
		createTakarakujiRoundFn: func(ctx context.Context, round lottery.TakarakujiRound) (lottery.TakarakujiRound, error) {
			createdRound = round
			round.RoundID = 2
			return round, nil
		},
	}

	depotRepo := &mockDepotRepo{depot: make(map[string]depot.Depot)}

	svc, err := lottery.NewService(repo,
		lottery.WithDepotRepository(depotRepo),
	)
	if err != nil {
		t.Fatal(err)
	}

	result, err := svc.DrawTakarakuji(context.Background(), drawTime)
	if err != nil {
		t.Fatalf("DrawTakarakuji failed: %v", err)
	}

	if result.RoundID != 1 {
		t.Errorf("result.RoundID = %d", result.RoundID)
	}
	if settledRoundID != 1 {
		t.Errorf("settledRoundID = %d", settledRoundID)
	}
	_ = settledWinningTickets
	// Total winners drawn: 1 + 2 + 3 = 6 winners (some may be dummies)
	if len(result.Winners) != 6 {
		t.Fatalf("Winners count = %d; want 6", len(result.Winners))
	}
	// Without an injected provider, names come from the default catalog.
	names := map[string]string{"item-129": "神の錬金レシピ", "weapon-40": "流銀の剣", "item-126": "幸福袋"}
	for _, w := range result.Winners {
		if w.ItemName != names[w.ItemID] {
			t.Errorf("winner of %s sees %q; want %q", w.ItemID, w.ItemName, names[w.ItemID])
		}
	}
	status, err := svc.GetTakarakujiStatus(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range status.Prizes {
		if p.ItemName != names[p.ItemID] {
			t.Errorf("prize %s listed as %q; want %q", p.ItemID, p.ItemName, names[p.ItemID])
		}
	}

	// Verify next round was created with next draw date (Sept 21)
	expectedNextDate := time.Date(2026, 9, 21, 0, 0, 0, 0, jst)
	if !createdRound.DrawDate.Equal(expectedNextDate) {
		t.Errorf("createdRound.DrawDate = %v; want %v", createdRound.DrawDate, expectedNextDate)
	}

	// If any real character won, check that prize was delivered to depot
	for _, w := range result.Winners {
		if !w.IsDummy {
			dp, err := depotRepo.FindByCharacterID(context.Background(), w.CharacterID)
			if err != nil {
				t.Errorf("failed fetching depot for winner %s: %v", w.CharacterID, err)
			}
			found := false
			for _, item := range dp.Items {
				if item.DefinitionID == w.ItemID {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("expected item %s in winner %s depot", w.ItemID, w.CharacterID)
			}
		}
	}
}

func TestDrawTakarakuji_Premature(t *testing.T) {
	jst := time.FixedZone("JST", 9*60*60)
	drawTime := time.Date(2026, 9, 11, 0, 0, 0, 0, jst)

	activeRound := lottery.TakarakujiRound{
		RoundID:      1,
		DrawDate:     drawTime,
		IsDrawn:      false,
		Prize1ItemID: "item-129",
		Prize1Amount: 1,
		Prize2ItemID: "weapon-40",
		Prize2Amount: 2,
		Prize3ItemID: "item-126",
		Prize3Amount: 3,
	}

	repo := &mockLotteryRepo{
		getActiveTakarakujiRoundFn: func(ctx context.Context) (lottery.TakarakujiRound, error) {
			return activeRound, nil
		},
	}

	svc, err := lottery.NewService(repo)
	if err != nil {
		t.Fatal(err)
	}

	// Attempt draw 1 hour before scheduled time
	prematureTime := drawTime.Add(-1 * time.Hour)
	_, err = svc.DrawTakarakuji(context.Background(), prematureTime)
	if !errors.Is(err, lottery.ErrNotReadyToDraw) {
		t.Fatalf("expected ErrNotReadyToDraw, got: %v", err)
	}
}

func TestDrawTakarakuji_FullDepotStillReceivesPrize(t *testing.T) {
	jst := time.FixedZone("JST", 9*60*60)
	drawTime := time.Date(2026, 9, 11, 0, 0, 0, 0, jst)

	activeRound := lottery.TakarakujiRound{
		RoundID:      1,
		DrawDate:     drawTime,
		IsDrawn:      false,
		Prize1ItemID: "item-129",
		Prize1Amount: 1,
		Prize2ItemID: "weapon-40",
		Prize2Amount: 2,
		Prize3ItemID: "item-126",
		Prize3Amount: 3,
	}

	// 20 tickets all belonging to char-full to guarantee char-full wins
	tickets := make([]lottery.TakarakujiTicket, 20)
	for i := 0; i < 20; i++ {
		tickets[i] = lottery.TakarakujiTicket{
			ID:          "t-" + string(rune('a'+i)),
			RoundID:     1,
			CharacterID: "char-full",
		}
	}

	var settled bool
	var nextRoundCreated bool

	repo := &mockLotteryRepo{
		getActiveTakarakujiRoundFn: func(ctx context.Context) (lottery.TakarakujiRound, error) {
			return activeRound, nil
		},
		listRoundTakarakujiTicketsFn: func(ctx context.Context, roundID int) ([]lottery.TakarakujiTicket, error) {
			return tickets, nil
		},
		settleTakarakujiRoundFn: func(ctx context.Context, roundID int, drawnAt time.Time, winningTickets []lottery.TakarakujiTicket) error {
			settled = true
			return nil
		},
		createTakarakujiRoundFn: func(ctx context.Context, round lottery.TakarakujiRound) (lottery.TakarakujiRound, error) {
			nextRoundCreated = true
			return round, nil
		},
	}

	// Create depot filled to max capacity (5/5)
	fullDepot, err := depot.NewDepotWithCapacity("char-full", 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		inst, err := coreitem.NewInstance(fmt.Sprintf("weapon-%d", i+1), 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := fullDepot.AddItem(inst); err != nil {
			t.Fatal(err)
		}
	}

	depotRepo := &mockDepotRepo{
		depot: map[string]depot.Depot{
			"char-full": fullDepot,
		},
	}

	txProv := &mockTxProvider{}
	svc, err := lottery.NewService(repo,
		lottery.WithDepotRepository(depotRepo),
		lottery.WithTransactionProvider(txProv),
	)
	if err != nil {
		t.Fatal(err)
	}

	// takarakuzi.cgi:237 delivers prizes with send_item, which ignores capacity.
	if _, err = svc.DrawTakarakuji(context.Background(), drawTime); err != nil {
		t.Fatalf("draw with a full winner depot: %v", err)
	}
	if !txProv.committed || !settled || !nextRoundCreated {
		t.Errorf("draw must settle: committed=%v settled=%v next=%v", txProv.committed, settled, nextRoundCreated)
	}
	// 5 fillers + item-129 + two weapon-40 rows + one item-126 stack of 3.
	if got := depotRepo.depot["char-full"]; len(got.Items) != 9 || got.Quantity("item-126") != 3 {
		t.Errorf("winner depot = %+v, want 9 slots with 3 item-126", got.Items)
	}
}

func TestEvaluateRaffleRoll(t *testing.T) {
	t.Run("Standard Raffle - Day of Week Grand Prizes", func(t *testing.T) {
		expectedGrandPrizes := []struct {
			wday   int
			itemID string
			name   string
		}{
			{wday: 0, itemID: "item-027", name: "賢者の悟り"},
			{wday: 1, itemID: "item-035", name: "ドラゴンの心"},
			{wday: 2, itemID: "item-036", name: "闇のロザリオ"},
			{wday: 3, itemID: "item-088", name: "魔銃"},
			{wday: 4, itemID: "item-037", name: "走鳥の野菜"},
			{wday: 5, itemID: "item-038", name: "幻獣の実"},
			{wday: 6, itemID: "item-039", name: "ギャンブルハート"},
		}

		for _, tc := range expectedGrandPrizes {
			p := lottery.EvaluateRaffleRoll(lottery.RaffleStandard, 0, tc.wday)
			if p.Tier != lottery.PrizeTierGrand {
				t.Errorf("wday %d: expected Grand Prize, got %s", tc.wday, p.Tier)
			}
			if p.ItemDefinitionID != tc.itemID {
				t.Errorf("wday %d: expected item %s, got %s", tc.wday, tc.itemID, p.ItemDefinitionID)
			}
			if p.Name != tc.name {
				t.Errorf("wday %d: expected name %s, got %s", tc.wday, tc.name, p.Name)
			}
			if p.ColorName != "金" {
				t.Errorf("expected gold color, got %s", p.ColorName)
			}
		}
	})

	t.Run("Standard Raffle - All Tiers", func(t *testing.T) {
		// 1st Prize: item-030 (rolls 1, 2, 3)
		for _, r := range []int{1, 2, 3} {
			p := lottery.EvaluateRaffleRoll(lottery.RaffleStandard, r, 0)
			if p.Tier != lottery.PrizeTier1st || p.ItemDefinitionID != "item-030" || p.ColorName != "赤" {
				t.Errorf("roll %d: expected 1st prize item-030, got %+v", r, p)
			}
		}

		// 2nd Prize: item-033 (rolls 4..7)
		for _, r := range []int{4, 7} {
			p := lottery.EvaluateRaffleRoll(lottery.RaffleStandard, r, 0)
			if p.Tier != lottery.PrizeTier2nd || p.ItemDefinitionID != "item-033" || p.Name != "粘体の心" || p.ColorName != "紫" {
				t.Errorf("roll %d: expected 2nd prize item-033 (粘体の心), got %+v", r, p)
			}
		}

		// 3rd Prize: item-023 (rolls 8..13)
		for _, r := range []int{8, 13} {
			p := lottery.EvaluateRaffleRoll(lottery.RaffleStandard, r, 0)
			if p.Tier != lottery.PrizeTier3rd || p.ItemDefinitionID != "item-023" || p.ColorName != "黄" {
				t.Errorf("roll %d: expected 3rd prize item-023, got %+v", r, p)
			}
		}

		// 4th Prize - Seeds (rolls 14..44)
		seedTests := []struct {
			rolls  []int
			itemID string
			name   string
		}{
			{rolls: []int{14, 19}, itemID: "item-016", name: "命の木の実"},
			{rolls: []int{20, 24}, itemID: "item-017", name: "不思議な木の実"},
			{rolls: []int{25, 29}, itemID: "item-018", name: "力の種"},
			{rolls: []int{30, 34}, itemID: "item-019", name: "守りの種"},
			{rolls: []int{35, 39}, itemID: "item-020", name: "素早さの種"},
			{rolls: []int{40, 44}, itemID: "item-021", name: "スキルの種"},
		}
		for _, st := range seedTests {
			for _, r := range st.rolls {
				p := lottery.EvaluateRaffleRoll(lottery.RaffleStandard, r, 0)
				if p.Tier != lottery.PrizeTier4th || p.ItemDefinitionID != st.itemID || p.Name != st.name || p.ColorName != "桃" {
					t.Errorf("roll %d: expected 4th prize %s (%s), got %+v", r, st.name, st.itemID, p)
				}
			}
		}

		// 5th Prize: item-012 (rolls 45..54)
		for _, r := range []int{45, 54} {
			p := lottery.EvaluateRaffleRoll(lottery.RaffleStandard, r, 0)
			if p.Tier != lottery.PrizeTier5th || p.ItemDefinitionID != "item-012" || p.ColorName != "青" {
				t.Errorf("roll %d: expected 5th prize item-012, got %+v", r, p)
			}
		}

		// 6th Prize: item-125 (rolls 55..74)
		for _, r := range []int{55, 74} {
			p := lottery.EvaluateRaffleRoll(lottery.RaffleStandard, r, 0)
			if p.Tier != lottery.PrizeTier6th || p.ItemDefinitionID != "item-125" || p.ColorName != "緑" {
				t.Errorf("roll %d: expected 6th prize item-125, got %+v", r, p)
			}
		}

		// Miss: rolls 75..999
		for _, r := range []int{75, 500, 999} {
			p := lottery.EvaluateRaffleRoll(lottery.RaffleStandard, r, 0)
			if p.Tier != lottery.PrizeTierMiss || p.ItemDefinitionID != "" || p.ColorName != "白" {
				t.Errorf("roll %d: expected Miss, got %+v", r, p)
			}
		}
	})

	t.Run("Special Raffle - Orbs & Materials", func(t *testing.T) {
		// Grand Prize: rolls 0..2 (materials)
		p0 := lottery.EvaluateRaffleRoll(lottery.RaffleSpecial, 0, 0, 0)
		if p0.Tier != lottery.PrizeTierGrand || p0.ItemDefinitionID != "item-090" || p0.Name != "水滴のピアス" || p0.ColorName != "ゴールド" {
			t.Errorf("expected material item-090 (水滴のピアス), got %+v", p0)
		}

		p142 := lottery.EvaluateRaffleRoll(lottery.RaffleSpecial, 2, 0, 11)
		if p142.Tier != lottery.PrizeTierGrand || p142.ItemDefinitionID != "item-142" || p142.Name != "蝶の翅" {
			t.Errorf("expected material item-142, got %+v", p142)
		}

		// Orbs
		orbTests := []struct {
			rolls     []int
			tier      string
			itemID    string
			name      string
			colorName string
		}{
			{rolls: []int{3, 14}, tier: lottery.PrizeTier1st, itemID: "item-060", name: "シルバーオーブ", colorName: "シルバー"},
			{rolls: []int{15, 29}, tier: lottery.PrizeTier2nd, itemID: "item-061", name: "レッドオーブ", colorName: "レッド"},
			{rolls: []int{30, 39}, tier: lottery.PrizeTier3rd, itemID: "item-062", name: "ブルーオーブ", colorName: "ブルー"},
			{rolls: []int{40, 49}, tier: lottery.PrizeTier4th, itemID: "item-063", name: "グリーンオーブ", colorName: "グリーン"},
			{rolls: []int{50, 59}, tier: lottery.PrizeTier5th, itemID: "item-064", name: "イエローオーブ", colorName: "イエロー"},
			{rolls: []int{60, 69}, tier: lottery.PrizeTier6th, itemID: "item-065", name: "パープルオーブ", colorName: "パープル"},
		}

		for _, ot := range orbTests {
			for _, r := range ot.rolls {
				p := lottery.EvaluateRaffleRoll(lottery.RaffleSpecial, r, 0)
				if p.Tier != ot.tier || p.ItemDefinitionID != ot.itemID || p.Name != ot.name || p.ColorName != ot.colorName {
					t.Errorf("roll %d: expected %s (%s), got %+v", r, ot.name, ot.itemID, p)
				}
			}
		}

		// Miss: rolls 70..99
		for _, r := range []int{70, 90, 99} {
			p := lottery.EvaluateRaffleRoll(lottery.RaffleSpecial, r, 0)
			if p.Tier != lottery.PrizeTierMiss || p.ItemDefinitionID != "" || p.ColorName != "ホワイト" {
				t.Errorf("roll %d: expected Miss, got %+v", r, p)
			}
		}
	})
}

func TestPlayRaffle(t *testing.T) {
	ctx := context.Background()

	t.Run("Standard Raffle - Empty Hand Delivers to Inventory", func(t *testing.T) {
		repo := &mockLotteryRepo{
			getRaffleTicketsFn: func(ctx context.Context, charID string) (int, error) {
				return 10, nil
			},
			useRaffleTicketsFn: func(ctx context.Context, charID string, count int) (int, error) {
				if count != 3 {
					t.Errorf("expected count 3, got %d", count)
				}
				return 7, nil
			},
		}

		charRepo := &mockCharacterRepo{
			characters: map[string]corecharacter.Character{
				"char-1": {ID: "char-1", JobLevel: 5},
			},
		}

		invRepo := &mockInventoryRepo{}
		depotRepo := &mockDepotRepo{depot: make(map[string]depot.Depot)}

		svc, err := lottery.NewService(repo,
			lottery.WithCharacterRepository(charRepo),
			lottery.WithInventoryRepository(invRepo),
			lottery.WithDepotRepository(depotRepo),
		)
		if err != nil {
			t.Fatal(err)
		}

		res, remaining, _, err := svc.PlayRaffle(ctx, "char-1")
		if err != nil {
			t.Fatalf("PlayRaffle failed: %v", err)
		}

		if remaining != 7 {
			t.Errorf("remaining tickets = %d; want 7", remaining)
		}
		if res.TicketsUsed != 3 {
			t.Errorf("tickets used = %d; want 3", res.TicketsUsed)
		}

		// Check destination: if won an item, hand was empty so should be in inventory
		if res.Prize.ItemDefinitionID != "" {
			if res.TransferredToDepot {
				t.Errorf("expected item delivered to inventory, but transferred_to_depot is true")
			}
			inv, err := invRepo.FindByCharacterID(ctx, "char-1")
			if err != nil {
				t.Fatal(err)
			}
			if len(inv.Items) != 1 || inv.Items[0].DefinitionID != res.Prize.ItemDefinitionID {
				t.Errorf("expected %s in inventory, got %+v", res.Prize.ItemDefinitionID, inv.Items)
			}
		}
	})

	occupiedHandDelivers := func(t *testing.T, opts ...lottery.Option) {
		repo := &mockLotteryRepo{
			getRaffleTicketsFn: func(ctx context.Context, charID string) (int, error) {
				return 10, nil
			},
			useRaffleTicketsFn: func(ctx context.Context, charID string, count int) (int, error) {
				return 7, nil
			},
		}

		// Existing consumable in hand
		existingItem, _ := coreitem.NewInstance("item-001", 1)
		inv := coreinventory.Inventory{
			CharacterID: "char-1",
			Items:       []coreitem.Instance{existingItem},
		}
		invRepo := &mockInventoryRepo{
			inventories: map[string]coreinventory.Inventory{"char-1": inv},
		}
		depotRepo := &mockDepotRepo{depot: make(map[string]depot.Depot)}

		svc, err := lottery.NewService(repo, append(opts,
			lottery.WithInventoryRepository(invRepo),
			lottery.WithDepotRepository(depotRepo),
		)...)
		if err != nil {
			t.Fatal(err)
		}

		origReader := rand.Reader
		// Roll 45 (5th prize item-012, 祈りの指輪), subRoll 0, plus bytes for id.New().
		randBuf := make([]byte, 64)
		randBuf[1] = 45
		rand.Reader = bytes.NewReader(randBuf)
		defer func() { rand.Reader = origReader }()

		res, _, _, err := svc.PlayRaffle(ctx, "char-1")
		if err != nil {
			t.Fatalf("PlayRaffle failed: %v", err)
		}
		if res.Prize.ItemDefinitionID != "item-012" {
			t.Fatalf("expected prize item-012, got %+v", res.Prize)
		}
		if !res.TransferredToDepot {
			t.Fatalf("expected item delivered to depot when hand occupied, got transferred_to_depot=false")
		}
		dp, err := depotRepo.FindByCharacterID(ctx, "char-1")
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, it := range dp.Items {
			if it.DefinitionID == res.Prize.ItemDefinitionID {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected won item %s in depot, got %+v", res.Prize.ItemDefinitionID, dp.Items)
		}
	}
	t.Run("Standard Raffle - Occupied Hand Delivers to Depot", func(t *testing.T) {
		occupiedHandDelivers(t, lottery.WithCharacterRepository(&mockCharacterRepo{
			characters: map[string]corecharacter.Character{"char-1": {ID: "char-1", JobLevel: 5}},
		}))
	})
	t.Run("Occupied Hand Delivers to Depot Without Character Repository", func(t *testing.T) {
		occupiedHandDelivers(t)
	})

	t.Run("Raffle - Insufficient Tickets", func(t *testing.T) {
		repo := &mockLotteryRepo{
			getRaffleTicketsFn: func(ctx context.Context, charID string) (int, error) {
				return 2, nil
			},
			useRaffleTicketsFn: func(ctx context.Context, charID string, count int) (int, error) {
				return 0, lottery.ErrInsufficientTickets
			},
		}
		svc, _ := lottery.NewService(repo)
		_, _, _, err := svc.PlayRaffle(ctx, "char-1")
		if !errors.Is(err, lottery.ErrInsufficientTickets) {
			t.Errorf("expected ErrInsufficientTickets, got %v", err)
		}
	})

	t.Run("Boundary 299/300/301 Tickets - Automatic Mode & Consumption", func(t *testing.T) {
		cases := []struct {
			name           string
			initialTickets int
			wantType       lottery.RaffleType
			wantCost       int
			wantRemaining  int
		}{
			{
				name:           "299 tickets -> Standard Raffle (3 tickets)",
				initialTickets: 299,
				wantType:       lottery.RaffleStandard,
				wantCost:       3,
				wantRemaining:  296,
			},
			{
				name:           "300 tickets -> Special Raffle (300 tickets)",
				initialTickets: 300,
				wantType:       lottery.RaffleSpecial,
				wantCost:       300,
				wantRemaining:  0,
			},
			{
				name:           "301 tickets -> Special Raffle (300 tickets)",
				initialTickets: 301,
				wantType:       lottery.RaffleSpecial,
				wantCost:       300,
				wantRemaining:  1,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				usedCount := 0
				repo := &mockLotteryRepo{
					getRaffleTicketsFn: func(ctx context.Context, charID string) (int, error) {
						return tc.initialTickets, nil
					},
					useRaffleTicketsFn: func(ctx context.Context, charID string, count int) (int, error) {
						usedCount = count
						return tc.initialTickets - count, nil
					},
				}
				invRepo := &mockInventoryRepo{}
				charRepo := &mockCharacterRepo{
					characters: map[string]corecharacter.Character{
						"char-1": {ID: "char-1", JobLevel: 5},
					},
				}
				svc, err := lottery.NewService(repo,
					lottery.WithInventoryRepository(invRepo),
					lottery.WithCharacterRepository(charRepo),
				)
				if err != nil {
					t.Fatal(err)
				}

				res, remaining, _, err := svc.PlayRaffle(ctx, "char-1")
				if err != nil {
					t.Fatalf("PlayRaffle failed: %v", err)
				}
				if res.RaffleType != tc.wantType {
					t.Errorf("RaffleType = %s; want %s", res.RaffleType, tc.wantType)
				}
				if res.TicketsUsed != tc.wantCost {
					t.Errorf("TicketsUsed = %d; want %d", res.TicketsUsed, tc.wantCost)
				}
				if usedCount != tc.wantCost {
					t.Errorf("usedCount in repo = %d; want %d", usedCount, tc.wantCost)
				}
				if remaining != tc.wantRemaining {
					t.Errorf("remaining = %d; want %d", remaining, tc.wantRemaining)
				}
			})
		}
	})
}

func TestDrawTakarakuji_PropagatesCharacterLookupError(t *testing.T) {
	origReader := rand.Reader
	rand.Reader = bytes.NewReader(make([]byte, 1024))
	defer func() { rand.Reader = origReader }()

	jst := time.FixedZone("JST", 9*60*60)
	drawTime := time.Date(2026, 9, 11, 0, 0, 0, 0, jst)
	repo := &mockLotteryRepo{
		getActiveTakarakujiRoundFn: func(ctx context.Context) (lottery.TakarakujiRound, error) {
			return lottery.TakarakujiRound{
				RoundID:      1,
				DrawDate:     drawTime,
				Prize1ItemID: "item-129",
				Prize1Amount: 1,
			}, nil
		},
		listRoundTakarakujiTicketsFn: func(ctx context.Context, roundID int) ([]lottery.TakarakujiTicket, error) {
			return []lottery.TakarakujiTicket{{ID: "t-1", RoundID: 1, CharacterID: "char-1"}}, nil
		},
	}

	expandedDepot, err := depot.NewDepotWithCapacity("char-1", 10, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	wantCapacity := expandedDepot.Capacity
	depotRepo := &mockDepotRepo{
		depot: map[string]depot.Depot{"char-1": expandedDepot},
	}

	findErr := errors.New("character lookup failed")
	charRepo := &mockCharacterRepo{findErr: findErr}
	txProv := &mockTxProvider{}

	svc, err := lottery.NewService(repo,
		lottery.WithCharacterRepository(charRepo),
		lottery.WithDepotRepository(depotRepo),
		lottery.WithTransactionProvider(txProv),
	)
	if err != nil {
		t.Fatal(err)
	}

	_, err = svc.DrawTakarakuji(context.Background(), drawTime)
	if !errors.Is(err, findErr) {
		t.Fatalf("expected error %v, got %v", findErr, err)
	}
	if !txProv.rolledBack || txProv.committed {
		t.Fatalf("expected rollback on character lookup failure: rolledBack=%v committed=%v", txProv.rolledBack, txProv.committed)
	}
	if got := depotRepo.depot["char-1"].Capacity; got != wantCapacity {
		t.Fatalf("depot capacity = %d, want %d (must not be overwritten to 5)", got, wantCapacity)
	}
}

func TestHasPurchasedTakarakujiUsesTheCurrentRound(t *testing.T) {
	readErr := errors.New("read ticket")
	for _, tc := range []struct {
		name   string
		bought bool
		err    error
	}{{"bought", true, nil}, {"not bought", false, nil}, {"read failure", false, readErr}} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &mockLotteryRepo{
				getActiveTakarakujiRoundFn: func(context.Context) (lottery.TakarakujiRound, error) {
					return lottery.TakarakujiRound{RoundID: 4}, nil
				},
				hasCharacterPurchasedTakarakujiFn: func(_ context.Context, roundID int, characterID string) (bool, error) {
					if roundID != 4 || characterID != "hero" {
						t.Fatalf("checked round %d for %q", roundID, characterID)
					}
					return tc.bought, tc.err
				},
			}
			svc, _ := lottery.NewService(repo)
			got, err := svc.HasPurchasedTakarakuji(context.Background(), " hero ")
			if got != tc.bought || !errors.Is(err, tc.err) {
				t.Fatalf("got %v, %v", got, err)
			}
		})
	}
}

type recordedNotice struct {
	characterID string
	noticeType  string
	message     string
}

type mockDeliveryNotifier struct {
	notices []recordedNotice
	err     error
}

func (m *mockDeliveryNotifier) AddDeliveryNotice(_ context.Context, characterID, noticeType, message string) error {
	if m.err != nil {
		return m.err
	}
	m.notices = append(m.notices, recordedNotice{
		characterID: characterID,
		noticeType:  noticeType,
		message:     message,
	})
	return nil
}

func TestDrawTakarakuji_CreatesDeliveryNoticesForRealWinnersOnly(t *testing.T) {
	origReader := rand.Reader
	rand.Reader = bytes.NewReader(make([]byte, 1024))
	defer func() { rand.Reader = origReader }()

	jst := time.FixedZone("JST", 9*60*60)
	drawTime := time.Date(2026, 9, 11, 0, 0, 0, 0, jst)
	// First 3 slots in the 20-slot pool are real winners because zero-roll rand always picks index 0.
	activeRound := lottery.TakarakujiRound{
		RoundID:      1,
		DrawDate:     drawTime,
		Prize1ItemID: "item-129",
		Prize1Amount: 1,
		Prize2ItemID: "weapon-40",
		Prize2Amount: 1,
		Prize3ItemID: "item-126",
		Prize3Amount: 2, // 4th slot is <dummy_3> -> must NOT notify or deliver
	}
	tickets := []lottery.TakarakujiTicket{
		{ID: "t-1", RoundID: 1, CharacterID: "char-1"},
		{ID: "t-2", RoundID: 1, CharacterID: "char-2"},
		{ID: "t-3", RoundID: 1, CharacterID: "char-3"},
	}
	repo := &mockLotteryRepo{
		getActiveTakarakujiRoundFn: func(context.Context) (lottery.TakarakujiRound, error) {
			return activeRound, nil
		},
		listRoundTakarakujiTicketsFn: func(context.Context, int) ([]lottery.TakarakujiTicket, error) {
			return tickets, nil
		},
	}
	depotRepo := &mockDepotRepo{depot: make(map[string]depot.Depot)}
	notifier := &mockDeliveryNotifier{}
	itemDefs := &mockItemDefProvider{
		names: map[string]string{
			"item-129":  "神の錬金レシピ",
			"weapon-40": "流銀の剣",
			"item-126":  "超魔力水",
		},
	}

	svc, err := lottery.NewService(repo,
		lottery.WithDepotRepository(depotRepo),
		lottery.WithItemDefinitionProvider(itemDefs),
		lottery.WithDeliveryNotifier(notifier),
	)
	if err != nil {
		t.Fatal(err)
	}

	res, err := svc.DrawTakarakuji(context.Background(), drawTime)
	if err != nil {
		t.Fatalf("DrawTakarakuji failed: %v", err)
	}
	if len(res.Winners) != 4 {
		t.Fatalf("winners len = %d, want 4", len(res.Winners))
	}

	want := []recordedNotice{
		{characterID: "char-1", noticeType: depot.NoticeItemTransfer, message: "@クラゲからの品物「神の錬金レシピ」を預かり所で受け取れます。"},
		{characterID: "char-2", noticeType: depot.NoticeItemTransfer, message: "@クラゲからの品物「流銀の剣」を預かり所で受け取れます。"},
		{characterID: "char-3", noticeType: depot.NoticeItemTransfer, message: "@クラゲからの品物「超魔力水」を預かり所で受け取れます。"},
	}
	if len(notifier.notices) != len(want) {
		t.Fatalf("notices = %+v, want %+v", notifier.notices, want)
	}
	for i := range want {
		if notifier.notices[i] != want[i] {
			t.Errorf("notice[%d] = %+v, want %+v", i, notifier.notices[i], want[i])
		}
	}
}

func TestDrawTakarakuji_PropagatesDeliveryNoticeErrorAndRollsBack(t *testing.T) {
	origReader := rand.Reader
	rand.Reader = bytes.NewReader(make([]byte, 1024))
	defer func() { rand.Reader = origReader }()

	jst := time.FixedZone("JST", 9*60*60)
	drawTime := time.Date(2026, 9, 11, 0, 0, 0, 0, jst)
	repo := &mockLotteryRepo{
		getActiveTakarakujiRoundFn: func(context.Context) (lottery.TakarakujiRound, error) {
			return lottery.TakarakujiRound{
				RoundID:      1,
				DrawDate:     drawTime,
				Prize1ItemID: "item-129",
				Prize1Amount: 1,
			}, nil
		},
		listRoundTakarakujiTicketsFn: func(context.Context, int) ([]lottery.TakarakujiTicket, error) {
			return []lottery.TakarakujiTicket{{ID: "t-1", RoundID: 1, CharacterID: "char-1"}}, nil
		},
	}
	depotRepo := &mockDepotRepo{depot: make(map[string]depot.Depot)}
	txProv := &mockTxProvider{}
	noticeErr := errors.New("delivery notice failed")
	notifier := &mockDeliveryNotifier{err: noticeErr}
	itemDefs := &mockItemDefProvider{names: map[string]string{"item-129": "神の錬金レシピ"}}

	svc, err := lottery.NewService(repo,
		lottery.WithDepotRepository(depotRepo),
		lottery.WithItemDefinitionProvider(itemDefs),
		lottery.WithTransactionProvider(txProv),
		lottery.WithDeliveryNotifier(notifier),
	)
	if err != nil {
		t.Fatal(err)
	}

	_, err = svc.DrawTakarakuji(context.Background(), drawTime)
	if !errors.Is(err, noticeErr) {
		t.Fatalf("expected error %v, got %v", noticeErr, err)
	}
	if !txProv.rolledBack || txProv.committed {
		t.Fatalf("expected transaction rollback on notice failure: rolledBack=%v committed=%v", txProv.rolledBack, txProv.committed)
	}
}

func TestDrawTakarakuji_PropagatesSettlementConflictAndRollsBack(t *testing.T) {
	origReader := rand.Reader
	rand.Reader = bytes.NewReader(make([]byte, 1024))
	defer func() { rand.Reader = origReader }()

	jst := time.FixedZone("JST", 9*60*60)
	drawTime := time.Date(2026, 9, 11, 0, 0, 0, 0, jst)
	createCalled := false
	repo := &mockLotteryRepo{
		getActiveTakarakujiRoundFn: func(context.Context) (lottery.TakarakujiRound, error) {
			return lottery.TakarakujiRound{
				RoundID:      1,
				DrawDate:     drawTime,
				Prize1ItemID: "item-129",
				Prize1Amount: 1,
			}, nil
		},
		listRoundTakarakujiTicketsFn: func(context.Context, int) ([]lottery.TakarakujiTicket, error) {
			return []lottery.TakarakujiTicket{{ID: "t-1", RoundID: 1, CharacterID: "char-1"}}, nil
		},
		settleTakarakujiRoundFn: func(context.Context, int, time.Time, []lottery.TakarakujiTicket) error {
			return lottery.ErrAlreadyDrawn
		},
		createTakarakujiRoundFn: func(context.Context, lottery.TakarakujiRound) (lottery.TakarakujiRound, error) {
			createCalled = true
			return lottery.TakarakujiRound{RoundID: 2}, nil
		},
	}
	depotRepo := &mockDepotRepo{depot: make(map[string]depot.Depot)}
	txProv := &mockTxProvider{}
	itemDefs := &mockItemDefProvider{names: map[string]string{"item-129": "神の錬金レシピ"}}

	svc, err := lottery.NewService(repo,
		lottery.WithDepotRepository(depotRepo),
		lottery.WithItemDefinitionProvider(itemDefs),
		lottery.WithTransactionProvider(txProv),
	)
	if err != nil {
		t.Fatal(err)
	}

	_, err = svc.DrawTakarakuji(context.Background(), drawTime)
	if !errors.Is(err, lottery.ErrAlreadyDrawn) {
		t.Fatalf("expected ErrAlreadyDrawn, got %v", err)
	}
	if !txProv.rolledBack || txProv.committed {
		t.Fatalf("expected transaction rollback on settlement conflict: rolledBack=%v committed=%v", txProv.rolledBack, txProv.committed)
	}
	if createCalled {
		t.Fatal("CreateTakarakujiRound must not be called after settlement conflict")
	}
}

func TestPlayRaffle_DoesNotSendDeliveryNotice(t *testing.T) {
	origReader := rand.Reader
	rand.Reader = bytes.NewReader(make([]byte, 1024))
	defer func() { rand.Reader = origReader }()

	repo := &mockLotteryRepo{
		getRaffleTicketsFn: func(context.Context, string) (int, error) { return 3, nil },
		useRaffleTicketsFn: func(context.Context, string, int) (int, error) { return 0, nil },
	}
	charRepo := &mockCharacterRepo{
		characters: map[string]corecharacter.Character{
			"char-1": {ID: "char-1", JobLevel: 5},
		},
	}
	invRepo := &mockInventoryRepo{}
	depotRepo := &mockDepotRepo{depot: make(map[string]depot.Depot)}
	notifier := &mockDeliveryNotifier{}

	svc, err := lottery.NewService(repo,
		lottery.WithCharacterRepository(charRepo),
		lottery.WithInventoryRepository(invRepo),
		lottery.WithDepotRepository(depotRepo),
		lottery.WithDeliveryNotifier(notifier),
	)
	if err != nil {
		t.Fatal(err)
	}

	if _, _, _, err := svc.PlayRaffle(context.Background(), "char-1"); err != nil {
		t.Fatalf("PlayRaffle failed: %v", err)
	}
	if len(notifier.notices) != 0 {
		t.Fatalf("expected zero notices from raffle, got %+v", notifier.notices)
	}
}

func TestRafflePrizesMatchItemCatalog(t *testing.T) {
	catalog, err := coreitem.DefaultCatalog()
	if err != nil {
		t.Fatalf("DefaultCatalog failed: %v", err)
	}

	assertCatalogMatch := func(t *testing.T, label, itemID, shownName string) {
		t.Helper()
		def, err := catalog.FindByID(itemID)
		if err != nil {
			t.Fatalf("%s: item %q missing from catalog: %v", label, itemID, err)
		}
		if shownName != def.Name {
			t.Fatalf("%s: item %q shown name = %q, want catalog name %q", label, itemID, shownName, def.Name)
		}
	}

	seen := make(map[string]bool)
	for wday := 0; wday < 7; wday++ {
		for roll := 0; roll < 1000; roll++ {
			p := lottery.EvaluateRaffleRoll(lottery.RaffleStandard, roll, wday)
			if p.Tier == lottery.PrizeTierMiss {
				continue
			}
			seen[p.ItemDefinitionID] = true
			assertCatalogMatch(t, fmt.Sprintf("standard wday=%d roll=%d", wday, roll), p.ItemDefinitionID, p.Name)
		}
	}
	for sub := 0; sub < lottery.SpecialGrandPrizeCount(); sub++ {
		for roll := 0; roll < 100; roll++ {
			p := lottery.EvaluateRaffleRoll(lottery.RaffleSpecial, roll, 0, sub)
			if p.Tier == lottery.PrizeTierMiss {
				continue
			}
			seen[p.ItemDefinitionID] = true
			assertCatalogMatch(t, fmt.Sprintf("special sub=%d roll=%d", sub, roll), p.ItemDefinitionID, p.Name)
		}
	}
	if !seen["item-090"] || !seen["item-033"] {
		t.Fatalf("expected item-090 and item-033 in raffle prize pool, seen=%v", seen)
	}

	// Verify GetRaffleStatus prize list for all 7 JST weekdays in standard mode and in special mode.
	jst := time.FixedZone("JST", 9*60*60)
	// 2026-10-11 is Sunday (Weekday == 0).
	baseSunday := time.Date(2026, time.October, 11, 12, 0, 0, 0, jst)
	for wday := 0; wday < 7; wday++ {
		day := baseSunday.AddDate(0, 0, wday)
		repo := &mockLotteryRepo{
			getRaffleTicketsFn: func(context.Context, string) (int, error) { return 7, nil },
		}
		svc, err := lottery.NewService(repo,
			lottery.WithItemDefinitionProvider(catalog),
			lottery.WithClock(fixedClock{now: day}),
		)
		if err != nil {
			t.Fatal(err)
		}
		status, err := svc.GetRaffleStatus(context.Background(), "char-1")
		if err != nil {
			t.Fatalf("wday %d: GetRaffleStatus failed: %v", wday, err)
		}
		if status.Tickets != 7 || status.RaffleType != lottery.RaffleStandard || status.Cost != lottery.StandardRaffleCost || len(status.Prizes) != 7 {
			t.Fatalf("wday %d: unexpected standard status: %+v", wday, status)
		}
		for i, tier := range status.Prizes {
			if tier.Group == lottery.RafflePrizeGroupSeeds {
				if tier.Tier != lottery.PrizeTier4th {
					t.Fatalf("wday %d row %d: unexpected seeds tier %+v", wday, i, tier)
				}
				continue
			}
			assertCatalogMatch(t, fmt.Sprintf("status wday=%d row=%d", wday, i), tier.ItemDefinitionID, tier.Name)
		}
	}

	specialRepo := &mockLotteryRepo{
		getRaffleTicketsFn: func(context.Context, string) (int, error) { return lottery.SpecialRaffleCost, nil },
	}
	specialSvc, err := lottery.NewService(specialRepo,
		lottery.WithItemDefinitionProvider(catalog),
		lottery.WithClock(fixedClock{now: baseSunday}),
	)
	if err != nil {
		t.Fatal(err)
	}
	specialStatus, err := specialSvc.GetRaffleStatus(context.Background(), "char-1")
	if err != nil {
		t.Fatalf("special GetRaffleStatus failed: %v", err)
	}
	if specialStatus.Tickets != lottery.SpecialRaffleCost || specialStatus.RaffleType != lottery.RaffleSpecial ||
		specialStatus.Cost != lottery.SpecialRaffleCost || len(specialStatus.Prizes) != 1 ||
		specialStatus.Prizes[0].Group != lottery.RafflePrizeGroupOrbs {
		t.Fatalf("unexpected special status: %+v", specialStatus)
	}
}

func TestRaffleUsesInjectedItemDefinitionProvider(t *testing.T) {
	origReader := rand.Reader
	rand.Reader = bytes.NewReader(make([]byte, 1024))
	defer func() { rand.Reader = origReader }()

	jst := time.FixedZone("JST", 9*60*60)
	sunday := time.Date(2026, time.October, 11, 12, 0, 0, 0, jst)
	provider := &mockItemDefProvider{names: map[string]string{
		"item-027": "カスタム特賞",
		"item-033": "カスタム粘体",
	}}
	repo := &mockLotteryRepo{
		getRaffleTicketsFn: func(context.Context, string) (int, error) { return 3, nil },
		useRaffleTicketsFn: func(context.Context, string, int) (int, error) { return 0, nil },
	}
	charRepo := &mockCharacterRepo{characters: map[string]corecharacter.Character{"char-1": {ID: "char-1", JobLevel: 5}}}
	svc, err := lottery.NewService(repo,
		lottery.WithCharacterRepository(charRepo),
		lottery.WithInventoryRepository(&mockInventoryRepo{}),
		lottery.WithDepotRepository(&mockDepotRepo{depot: make(map[string]depot.Depot)}),
		lottery.WithItemDefinitionProvider(provider),
		lottery.WithClock(fixedClock{now: sunday}),
	)
	if err != nil {
		t.Fatal(err)
	}

	status, err := svc.GetRaffleStatus(context.Background(), "char-1")
	if err != nil {
		t.Fatalf("GetRaffleStatus failed: %v", err)
	}
	if status.Prizes[0].Name != "カスタム特賞" || status.Prizes[2].Name != "カスタム粘体" {
		t.Fatalf("expected custom provider names in status, got %+v", status.Prizes)
	}

	res, _, _, err := svc.PlayRaffle(context.Background(), "char-1")
	if err != nil {
		t.Fatalf("PlayRaffle failed: %v", err)
	}
	if res.Prize.ItemDefinitionID != "item-027" || res.Prize.Name != "カスタム特賞" {
		t.Fatalf("expected custom provider name in play result, got %+v", res.Prize)
	}
}
