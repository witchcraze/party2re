package wishingwell_test

import (
	"context"
	"errors"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
	"github.com/witchcraze/party2re/internal/wishingwell"
)

type mockCharacterRepo struct {
	chars     map[string]corecharacter.Character
	updateErr error
}

func newMockCharacterRepo() *mockCharacterRepo {
	return &mockCharacterRepo{
		chars: make(map[string]corecharacter.Character),
	}
}

func (m *mockCharacterRepo) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	c, ok := m.chars[id]
	if !ok {
		return corecharacter.Character{}, errors.New("character not found")
	}
	return c, nil
}

func (m *mockCharacterRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return m.FindByID(ctx, id)
}

func (m *mockCharacterRepo) Update(_ context.Context, value corecharacter.Character) error {
	if m.updateErr != nil {
		return m.updateErr
	}
	m.chars[value.ID] = value
	return nil
}

func TestNewServiceRequiresTransactionProvider(t *testing.T) {
	if _, err := wishingwell.NewService(newMockCharacterRepo()); err == nil {
		t.Fatal("expected NewService without TransactionProvider to fail")
	}
}

func TestWishingWell_StatusOf(t *testing.T) {
	char, _ := corecharacter.NewWithOptions("Warrior", "job-01", "m", nil)
	if !wishingwell.StatusOf(char).CanExchange {
		t.Errorf("expected CanExchange to be true")
	}

	char.JobMemory = &corecharacter.JobMemory{Kind: corecharacter.JobMemoryKindPersistent, JobID: "job-02", SP: 5}
	if s := wishingwell.StatusOf(char); s.CanExchange || !s.JobMemoryActive {
		t.Errorf("expected exchange blocked by persistent JobMemory, got %+v", s)
	}

	// A temporary memory does not block (sp_change.cgi:74 checks only job_memory.cgi).
	char.JobMemory = &corecharacter.JobMemory{Kind: corecharacter.JobMemoryKindTemporary, JobID: "job-02", SP: 5}
	if !wishingwell.StatusOf(char).CanExchange {
		t.Errorf("expected CanExchange to be true when temporary JobMemory is active")
	}

	// A persistent memory blocks even while a temporary one covers it.
	char.JobMemory = &corecharacter.JobMemory{Kind: corecharacter.JobMemoryKindTemporary, JobID: "job-02",
		Covered: &corecharacter.JobMemory{Kind: corecharacter.JobMemoryKindPersistent, JobID: "job-01"}}
	if s := wishingwell.StatusOf(char); s.CanExchange || !s.JobMemoryActive {
		t.Errorf("expected exchange blocked with both memories active, got %+v", s)
	}

	char.JobMemory = nil
	char.OverLevel = true
	if s := wishingwell.StatusOf(char); s.CanExchange || !s.OverLevel {
		t.Errorf("expected exchange blocked by OverLevel, got %+v", s)
	}
}

func TestWishingWell_Exchange_Success(t *testing.T) {
	repo := newMockCharacterRepo()
	char, _ := corecharacter.NewWithOptions("Hero", "job-01", "m", nil)
	char.ID = "char-hero"
	char.SP = 25
	repo.chars[char.ID] = char

	svc, err := wishingwell.NewService(repo, wishingwell.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	// Exchange 5 SP for MaxHP (+10 HP)
	initialMaxHP := char.Stats.MaxHP
	res, err := svc.Exchange(context.Background(), wishingwell.ExchangeRequest{
		CharacterID: char.ID,
		Stat:        "mhp",
		SP:          5,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if res.Stat != corecharacter.SPExchangeMaxHP {
		t.Errorf("got stat %s, want %s", res.Stat, corecharacter.SPExchangeMaxHP)
	}
	if res.SPConsumed != 5 {
		t.Errorf("got sp consumed %d, want 5", res.SPConsumed)
	}
	if res.StatIncrease != 10 {
		t.Errorf("got stat increase %d, want 10", res.StatIncrease)
	}
	if res.RemainingSP != 20 {
		t.Errorf("got remaining sp %d, want 20", res.RemainingSP)
	}
	if res.Character.Stats.MaxHP != initialMaxHP+10 {
		t.Errorf("got max HP %d, want %d", res.Character.Stats.MaxHP, initialMaxHP+10)
	}

	// Exchange 3 SP for Attack (+3 AT)
	initialAT := res.Character.Stats.Attack
	resAT, err := svc.Exchange(context.Background(), wishingwell.ExchangeRequest{
		CharacterID: char.ID,
		Stat:        corecharacter.SPExchangeAttack,
		SP:          3,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resAT.StatIncrease != 3 {
		t.Errorf("got attack increase %d, want 3", resAT.StatIncrease)
	}
	if resAT.RemainingSP != 17 {
		t.Errorf("got remaining sp %d, want 17", resAT.RemainingSP)
	}
	if resAT.Character.Stats.Attack != initialAT+3 {
		t.Errorf("got attack %d, want %d", resAT.Character.Stats.Attack, initialAT+3)
	}
}

func TestWishingWell_Exchange_Errors(t *testing.T) {
	repo := newMockCharacterRepo()
	char, _ := corecharacter.NewWithOptions("Hero", "job-01", "m", nil)
	char.ID = "char-hero"
	char.SP = 10
	repo.chars[char.ID] = char

	svc, err := wishingwell.NewService(repo, wishingwell.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	// 1. SP < 1
	_, err = svc.Exchange(context.Background(), wishingwell.ExchangeRequest{
		CharacterID: char.ID,
		Stat:        "mhp",
		SP:          0,
	})
	if !errors.Is(err, wishingwell.ErrInvalidSPAmount) {
		t.Errorf("expected ErrInvalidSPAmount, got %v", err)
	}

	// 2. SP > char.SP
	_, err = svc.Exchange(context.Background(), wishingwell.ExchangeRequest{
		CharacterID: char.ID,
		Stat:        "mhp",
		SP:          11,
	})
	if !errors.Is(err, wishingwell.ErrInsufficientSP) {
		t.Errorf("expected ErrInsufficientSP, got %v", err)
	}

	// 3. JobMemory persistent active
	charMemory := char
	charMemory.ID = "char-mem"
	charMemory.JobMemory = &corecharacter.JobMemory{Kind: corecharacter.JobMemoryKindPersistent, JobID: "job-01", SP: 10}
	repo.chars[charMemory.ID] = charMemory
	_, err = svc.Exchange(context.Background(), wishingwell.ExchangeRequest{
		CharacterID: charMemory.ID,
		Stat:        "mhp",
		SP:          2,
	})
	if !errors.Is(err, wishingwell.ErrJobMemoryActive) {
		t.Errorf("expected ErrJobMemoryActive, got %v", err)
	}

	// 3b. JobMemory temporary active allows exchange
	charTempMem := char
	charTempMem.ID = "char-temp-mem"
	charTempMem.JobMemory = &corecharacter.JobMemory{
		Kind:  corecharacter.JobMemoryKindTemporary,
		JobID: "job-01",
		SP:    10,
	}
	repo.chars[charTempMem.ID] = charTempMem
	res, err := svc.Exchange(context.Background(), wishingwell.ExchangeRequest{
		CharacterID: charTempMem.ID,
		Stat:        "mhp",
		SP:          2,
	})
	if err != nil {
		t.Errorf("expected temporary JobMemory to allow exchange, got %v", err)
	}
	if res.SPConsumed != 2 {
		t.Errorf("expected 2 SP consumed, got %d", res.SPConsumed)
	}

	// 4. OverLevel active
	charOver := char
	charOver.ID = "char-over"
	charOver.OverLevel = true
	repo.chars[charOver.ID] = charOver
	_, err = svc.Exchange(context.Background(), wishingwell.ExchangeRequest{
		CharacterID: charOver.ID,
		Stat:        "mhp",
		SP:          2,
	})
	if !errors.Is(err, wishingwell.ErrOverLevelRestricted) {
		t.Errorf("expected ErrOverLevelRestricted, got %v", err)
	}

	// 5. Invalid stat
	_, err = svc.Exchange(context.Background(), wishingwell.ExchangeRequest{
		CharacterID: char.ID,
		Stat:        "magic_power",
		SP:          2,
	})
	if !errors.Is(err, wishingwell.ErrInvalidTargetStat) {
		t.Errorf("expected ErrInvalidTargetStat, got %v", err)
	}

	// 6. Character not found
	_, err = svc.Exchange(context.Background(), wishingwell.ExchangeRequest{
		CharacterID: "nonexistent",
		Stat:        "mhp",
		SP:          1,
	})
	if err == nil {
		t.Errorf("expected error for nonexistent character, got nil")
	}
}
