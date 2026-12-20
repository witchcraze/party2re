package chapel_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/chapel"
	"github.com/witchcraze/party2re/internal/core/timer"
)

type mockChapelRepo struct {
	blessing chapel.CharacterBlessing
	getErr   error
	nowFunc  func() time.Time
}

func (m *mockChapelRepo) now() time.Time {
	if m.nowFunc != nil {
		return m.nowFunc()
	}
	return time.Now()
}

func (m *mockChapelRepo) GetBlessing(_ context.Context, charID string) (chapel.CharacterBlessing, error) {
	if m.getErr != nil {
		return chapel.CharacterBlessing{}, m.getErr
	}
	if m.blessing.CharacterID == "" {
		return chapel.CharacterBlessing{
			CharacterID:    charID,
			ActiveBlessing: chapel.BlessingNone,
			PrayedAt:       time.Time{},
		}, nil
	}
	return m.blessing, nil
}

func (m *mockChapelRepo) SelectBlessing(_ context.Context, charID string, b chapel.BlessingType) (chapel.CharacterBlessing, error) {
	if (m.blessing.ActiveBlessing != chapel.BlessingNone && m.blessing.ActiveBlessing != "") || !m.blessing.PrayedAt.IsZero() {
		return chapel.CharacterBlessing{}, chapel.ErrAlreadyPrayed
	}
	m.blessing.CharacterID = charID
	m.blessing.ActiveBlessing = b
	m.blessing.PrayedAt = m.now().UTC()
	return m.blessing, nil
}

func (m *mockChapelRepo) ClearBlessing(_ context.Context, _ string) error {
	now := m.now().UTC()
	m.blessing.ActiveBlessing = chapel.BlessingNone
	if !m.blessing.PrayedAt.IsZero() && !chapel.IsSameJSTDay(m.blessing.PrayedAt, now) {
		m.blessing.PrayedAt = time.Time{}
		m.blessing.CharacterID = ""
	}
	return nil
}

func TestParseBlessingType(t *testing.T) {
	cases := []struct {
		input   string
		want    chapel.BlessingType
		wantErr bool
	}{
		{"GOLD", chapel.BlessingGold, false},
		{"gold", chapel.BlessingGold, false},
		{"お金がほしい", chapel.BlessingGold, false},
		{"1", chapel.BlessingGold, false},
		{"EXP", chapel.BlessingExp, false},
		{"強くなりたい", chapel.BlessingExp, false},
		{"2", chapel.BlessingExp, false},
		{"MONSTER", chapel.BlessingMonster, false},
		{"モンスターと仲良くしたい", chapel.BlessingMonster, false},
		{"3", chapel.BlessingMonster, false},
		{"DROP", chapel.BlessingDrop, false},
		{"宝箱がほしい", chapel.BlessingDrop, false},
		{"4", chapel.BlessingDrop, false},
		{"CASINO", chapel.BlessingCasino, false},
		{"コインがほしい", chapel.BlessingCasino, false},
		{"5", chapel.BlessingCasino, false},
		{"NONE", chapel.BlessingNone, false},
		{"invalid", "", true},
		{"999", "", true},
	}

	for _, tc := range cases {
		got, err := chapel.ParseBlessingType(tc.input)
		if tc.wantErr && err == nil {
			t.Errorf("ParseBlessingType(%q) expected error, got nil", tc.input)
		}
		if !tc.wantErr && err != nil {
			t.Errorf("ParseBlessingType(%q) unexpected error: %v", tc.input, err)
		}
		if !tc.wantErr && got != tc.want {
			t.Errorf("ParseBlessingType(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestChapelService(t *testing.T) {
	ctx := context.Background()
	repo := &mockChapelRepo{}
	svc, err := chapel.NewService(repo)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	// 1. Initial state
	initial, err := svc.GetBlessing(ctx, "char1")
	if err != nil {
		t.Fatalf("GetBlessing failed: %v", err)
	}
	if initial.ActiveBlessing != chapel.BlessingNone {
		t.Errorf("expected no active blessing initially")
	}

	// 2. Select Monster Blessing
	b, err := svc.SelectBlessing(ctx, "char1", chapel.BlessingMonster)
	if err != nil {
		t.Fatalf("SelectBlessing failed: %v", err)
	}
	if b.ActiveBlessing != chapel.BlessingMonster {
		t.Errorf("active blessing = %v, want MONSTER", b.ActiveBlessing)
	}

	// 3. Single active wish constraint: second prayer must be rejected with ErrAlreadyPrayed
	_, err = svc.SelectBlessing(ctx, "char1", chapel.BlessingExp)
	if !errors.Is(err, chapel.ErrAlreadyPrayed) {
		t.Fatalf("expected ErrAlreadyPrayed, got %v", err)
	}

	// 4. The rejected prayer leaves the first one standing
	if got, err := svc.GetBlessing(ctx, "char1"); err != nil || got.ActiveBlessing != chapel.BlessingMonster {
		t.Errorf("active blessing = %+v, %v; want MONSTER", got, err)
	}

	// 5. Validation errors
	if _, err := svc.SelectBlessing(ctx, "", chapel.BlessingExp); !errors.Is(err, chapel.ErrInvalidCharacterID) {
		t.Errorf("expected ErrInvalidCharacterID, got %v", err)
	}
	if _, err := svc.SelectBlessing(ctx, "char2", "INVALID"); !errors.Is(err, chapel.ErrInvalidBlessing) {
		t.Errorf("expected ErrInvalidBlessing, got %v", err)
	}
	if _, err := svc.SelectBlessing(ctx, "char2", chapel.BlessingNone); !errors.Is(err, chapel.ErrInvalidBlessing) {
		t.Errorf("expected ErrInvalidBlessing for BlessingNone, got %v", err)
	}
}

func TestService_SameDaySleep_RejectsRePrayer(t *testing.T) {
	ctx := context.Background()
	currentTime := time.Date(2026, 10, 9, 10, 0, 0, 0, timer.JST)
	nowFunc := func() time.Time { return currentTime }

	repo := &mockChapelRepo{nowFunc: nowFunc}
	svc, err := chapel.NewService(repo)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	// 1. Pray at 10:00 JST
	b, err := svc.SelectBlessing(ctx, "char1", chapel.BlessingGold)
	if err != nil {
		t.Fatalf("SelectBlessing failed: %v", err)
	}
	if b.ActiveBlessing != chapel.BlessingGold {
		t.Fatalf("expected BlessingGold, got %v", b.ActiveBlessing)
	}

	// 2. Sleep at 14:00 JST (same day)
	currentTime = time.Date(2026, 10, 9, 14, 0, 0, 0, timer.JST)
	if err := svc.ClearBlessing(ctx, "char1"); err != nil {
		t.Fatalf("ClearBlessing failed: %v", err)
	}

	// Active blessing must be cleared (NONE), but prayer quota record remains
	status, err := svc.GetBlessing(ctx, "char1")
	if err != nil {
		t.Fatalf("GetBlessing failed: %v", err)
	}
	if status.ActiveBlessing != chapel.BlessingNone {
		t.Errorf("expected no active blessing after sleep, got true")
	}
	if status.PrayedAt.IsZero() {
		t.Errorf("expected PrayedAt to be retained after same-day sleep")
	}

	// 3. Attempt re-prayer at 15:00 JST (same day) -> must be REJECTED
	currentTime = time.Date(2026, 10, 9, 15, 0, 0, 0, timer.JST)
	_, err = svc.SelectBlessing(ctx, "char1", chapel.BlessingExp)
	if !errors.Is(err, chapel.ErrAlreadyPrayed) {
		t.Fatalf("expected ErrAlreadyPrayed on same-day re-prayer after sleep, got %v", err)
	}
}

func TestService_MidnightRolloverWithoutSleep_PreservesBlessingAndBlocksRePrayer(t *testing.T) {
	ctx := context.Background()
	// Day 1 20:00 JST
	currentTime := time.Date(2026, 10, 9, 20, 0, 0, 0, timer.JST)
	nowFunc := func() time.Time { return currentTime }

	repo := &mockChapelRepo{nowFunc: nowFunc}
	svc, err := chapel.NewService(repo)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	// 1. Pray on Day 1
	b, err := svc.SelectBlessing(ctx, "char1", chapel.BlessingExp)
	if err != nil {
		t.Fatalf("SelectBlessing failed: %v", err)
	}
	if b.ActiveBlessing != chapel.BlessingExp {
		t.Fatalf("expected BlessingExp, got %v", b.ActiveBlessing)
	}

	// 2. Midnight passes to Day 2 01:00 JST without sleep
	currentTime = time.Date(2026, 10, 10, 1, 0, 0, 0, timer.JST)

	// Blessing must REMAIN active! Date rollover does not wipe active blessing without sleep.
	status, err := svc.GetBlessing(ctx, "char1")
	if err != nil {
		t.Fatalf("GetBlessing failed: %v", err)
	}
	if status.ActiveBlessing != chapel.BlessingExp {
		t.Errorf("expected blessing to remain active across midnight, got %+v", status)
	}

	// Cannot re-pray without having slept
	_, err = svc.SelectBlessing(ctx, "char1", chapel.BlessingGold)
	if !errors.Is(err, chapel.ErrAlreadyPrayed) {
		t.Fatalf("expected ErrAlreadyPrayed without sleep on next day, got %v", err)
	}
}

func TestService_MidnightRolloverWithSleep_ClearsBlessingAndAllowsRePrayer(t *testing.T) {
	ctx := context.Background()
	// Day 1 20:00 JST
	currentTime := time.Date(2026, 10, 9, 20, 0, 0, 0, timer.JST)
	nowFunc := func() time.Time { return currentTime }

	repo := &mockChapelRepo{nowFunc: nowFunc}
	svc, err := chapel.NewService(repo)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	// 1. Pray on Day 1
	_, err = svc.SelectBlessing(ctx, "char1", chapel.BlessingDrop)
	if err != nil {
		t.Fatalf("SelectBlessing failed: %v", err)
	}

	// 2. Midnight passes to Day 2 08:00 JST, then sleeps
	currentTime = time.Date(2026, 10, 10, 8, 0, 0, 0, timer.JST)
	if err := svc.ClearBlessing(ctx, "char1"); err != nil {
		t.Fatalf("ClearBlessing failed: %v", err)
	}

	// Both active blessing and quota record must be cleared
	status, err := svc.GetBlessing(ctx, "char1")
	if err != nil {
		t.Fatalf("GetBlessing failed: %v", err)
	}
	if status.ActiveBlessing != chapel.BlessingNone {
		t.Errorf("expected no active blessing after next-day sleep")
	}
	if !status.PrayedAt.IsZero() {
		t.Errorf("expected PrayedAt to be cleared after next-day sleep, got %v", status.PrayedAt)
	}

	// 3. Re-prayer at 09:00 JST on Day 2 succeeds!
	currentTime = time.Date(2026, 10, 10, 9, 0, 0, 0, timer.JST)
	b, err := svc.SelectBlessing(ctx, "char1", chapel.BlessingCasino)
	if err != nil {
		t.Fatalf("SelectBlessing on Day 2 after sleep failed: %v", err)
	}
	if b.ActiveBlessing != chapel.BlessingCasino {
		t.Errorf("expected BlessingCasino on Day 2, got %v", b.ActiveBlessing)
	}
}

func TestService_NeverPrayed_CanPray(t *testing.T) {
	ctx := context.Background()
	repo := &mockChapelRepo{}
	svc, err := chapel.NewService(repo)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	status, err := svc.GetBlessing(ctx, "char-new")
	if err != nil {
		t.Fatalf("GetBlessing failed: %v", err)
	}
	if status.ActiveBlessing != chapel.BlessingNone {
		t.Errorf("expected no active blessing for unprayed character")
	}
	if !status.PrayedAt.IsZero() {
		t.Errorf("expected no prayer record for unprayed character, got %v", status.PrayedAt)
	}

	b, err := svc.SelectBlessing(ctx, "char-new", chapel.BlessingExp)
	if err != nil {
		t.Fatalf("SelectBlessing failed for new character: %v", err)
	}
	if b.ActiveBlessing != chapel.BlessingExp {
		t.Errorf("expected BlessingExp, got %v", b.ActiveBlessing)
	}
}

func TestIsSameJSTDay(t *testing.T) {
	jst := timer.JST
	t1 := time.Date(2026, 10, 9, 23, 59, 59, 0, jst)
	t2 := time.Date(2026, 10, 9, 0, 0, 1, 0, jst)
	t3 := time.Date(2026, 10, 10, 0, 0, 1, 0, jst)

	if !chapel.IsSameJSTDay(t1, t2) {
		t.Errorf("expected t1 and t2 to be same JST day")
	}
	if chapel.IsSameJSTDay(t1, t3) {
		t.Errorf("expected t1 and t3 to NOT be same JST day")
	}
	if chapel.IsSameJSTDay(time.Time{}, t1) {
		t.Errorf("expected zero time to return false")
	}
}

func TestService_HasCasinoBlessing(t *testing.T) {
	ctx := context.Background()
	repoErr := errors.New("chapel repo failure")

	for _, tc := range []struct {
		name     string
		charID   string
		blessing chapel.BlessingType
		repoErr  error
		want     bool
		wantErr  error
	}{
		{"casino blessing active", "char1", chapel.BlessingCasino, nil, true, nil},
		{"gold blessing inactive for casino", "char1", chapel.BlessingGold, nil, false, nil},
		{"none blessing inactive", "char1", chapel.BlessingNone, nil, false, nil},
		{"empty character ID", "", chapel.BlessingCasino, nil, false, chapel.ErrInvalidCharacterID},
		{"repository error propagated", "char1", chapel.BlessingNone, repoErr, false, repoErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &mockChapelRepo{
				blessing: chapel.CharacterBlessing{CharacterID: tc.charID, ActiveBlessing: tc.blessing},
				getErr:   tc.repoErr,
			}
			svc, err := chapel.NewService(repo)
			if err != nil {
				t.Fatalf("NewService failed: %v", err)
			}
			got, err := svc.HasCasinoBlessing(ctx, tc.charID)
			if !errors.Is(err, tc.wantErr) || got != tc.want {
				t.Fatalf("HasCasinoBlessing(%q) = (%v, %v), want (%v, %v)", tc.charID, got, err, tc.want, tc.wantErr)
			}
		})
	}
}
