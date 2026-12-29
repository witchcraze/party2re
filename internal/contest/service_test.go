package contest_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/contest"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	core_scheduling "github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/contesttest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type injectableCharRepo struct {
	mu            sync.Mutex
	characters    map[string]corecharacter.Character
	updateFailIDs map[string]bool
	updateErr     error
	findFailIDs   map[string]bool
	findErr       error
}

func newInjectableCharRepo() *injectableCharRepo {
	return &injectableCharRepo{
		characters:    make(map[string]corecharacter.Character),
		updateFailIDs: make(map[string]bool),
		findFailIDs:   make(map[string]bool),
	}
}

func (m *injectableCharRepo) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.findFailIDs[id] && m.findErr != nil {
		return corecharacter.Character{}, m.findErr
	}
	char, ok := m.characters[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return char, nil
}

func (m *injectableCharRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return m.FindByID(ctx, id)
}

func (m *injectableCharRepo) Update(_ context.Context, char corecharacter.Character) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.updateFailIDs[char.ID] && m.updateErr != nil {
		return m.updateErr
	}
	m.characters[char.ID] = char
	return nil
}

type trackingTxProvider struct {
	rollbackCalled bool
}

func (p *trackingTxProvider) RunInTx(ctx context.Context, fn func(ctx context.Context) error) error {
	err := fn(ctx)
	if err != nil {
		p.rollbackCalled = true
		return err
	}
	return nil
}

func setupContestForSettlement(
	t *testing.T,
	charRepo *injectableCharRepo,
	contestRepo *mockContestRepo,
	now time.Time,
) {
	t.Helper()
	activeRound := contest.ContestRound{
		Round:     1,
		Status:    contest.StatusActive,
		StartTime: now.Add(-11 * 24 * time.Hour),
		EndTime:   now.Add(-1 * time.Hour),
	}
	_ = contestRepo.SaveRound(context.Background(), activeRound)

	for i := 1; i <= 5; i++ {
		charID := fmt.Sprintf("char-%d", i)
		char := corecharacter.Character{
			ID:    charID,
			Name:  fmt.Sprintf("Hero%d", i),
			Money: 1000,
		}
		_ = charRepo.Update(context.Background(), char)

		entry := contest.ContestEntry{
			ID:          fmt.Sprintf("entry-%d", i),
			Round:       1,
			CharacterID: charID,
			Title:       fmt.Sprintf("Photo %d", i),
			Votes:       10 - i, // Winner is entry-1 (9 votes)
			CreatedAt:   now.Add(-5 * 24 * time.Hour),
		}
		_ = contestRepo.SaveEntry(context.Background(), entry)
	}
}

// A failed winner gold hold or voter medal delivery rolls back the whole settlement.
func TestSettleContest_PrizeDeliveryErrorRollsBack(t *testing.T) {
	for _, failOn := range []string{"char-1", "voter-1"} {
		t.Run(failOn, func(t *testing.T) {
			charRepo := newInjectableCharRepo()
			contestRepo := newMockContestRepo()
			txProvider := &trackingTxProvider{}
			now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
			setupContestForSettlement(t, charRepo, contestRepo, now)
			_ = charRepo.Update(context.Background(), corecharacter.Character{ID: "voter-1", Name: "Voter One"})
			_ = contestRepo.SaveVote(context.Background(), contest.ContestVote{ID: "vote-1", Round: 1, EntryID: "entry-1", VoterCharacterID: "voter-1"})

			injected := errors.New("database connection reset on prize delivery")
			svc, err := contest.NewService(charRepo, contestRepo, contesttest.WithStubs(),
				contest.WithTransactionProvider(txProvider),
				contest.WithPrizeDelivery(&mockPrizes{failOn: failOn, failWith: injected}),
				contest.WithNowFunc(func() time.Time { return now }),
			)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := svc.SettleContest(context.Background(), false); !errors.Is(err, injected) {
				t.Fatalf("SettleContest error = %v, want injected", err)
			}
			if !txProvider.rollbackCalled {
				t.Error("expected transaction rollback to be triggered")
			}
			if round, _ := contestRepo.GetRoundByNumber(context.Background(), 1); round.Status == contest.StatusSettled {
				t.Errorf("round committed as settled after failure")
			}
		})
	}
}

func TestSettleContest_DeletedCharacterIsSkippedGracefully(t *testing.T) {
	charRepo := newInjectableCharRepo()
	contestRepo := newMockContestRepo()

	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	setupContestForSettlement(t, charRepo, contestRepo, now)

	// Simulate deleted 2nd-place contestant (char-2 removed from repo)
	charRepo.mu.Lock()
	delete(charRepo.characters, "char-2")
	charRepo.mu.Unlock()

	var memories []string
	prizes := &mockPrizes{}
	svc, err := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithPrizeDelivery(prizes),
		contest.WithNowFunc(func() time.Time { return now }),
		contest.WithMemoryRecorder(func(_ context.Context, id string, kind corecharacter.MemoryKind, content string) error {
			memories = append(memories, id+"|"+string(kind)+"|"+content)
			return nil
		}),
		contest.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	res, err := svc.SettleContest(context.Background(), false)
	if err != nil {
		t.Fatalf("expected settlement to succeed even if a contestant was deleted, got %v", err)
	}

	if !res.PrizesDistributed {
		t.Errorf("expected prizes to be distributed")
	}

	// The remaining winners still receive their prizes.
	want := []string{"gold|char-1|15000|1|1", "medals|char-1|9|0", "gold|char-3|3000|1|3", "medals|char-3|2|0"}
	if got := prizes.snapshot(); !slices.Equal(got, want) {
		t.Errorf("deliveries = %q, want %q", got, want)
	}

	// Each prize winner that still exists gets one trajectory entry with its rank.
	wantMemories := []string{
		"char-1|contest_prize|フォトコンテスト第1回で1位に輝きました。",
		"char-3|contest_prize|フォトコンテスト第1回で3位に輝きました。",
	}
	if !slices.Equal(memories, wantMemories) {
		t.Fatalf("memories = %q, want %q", memories, wantMemories)
	}
}

func TestCL07AuditFreshContestStartsFromPreparingEntries(t *testing.T) {
	charRepo := newMockCharRepo()
	contestRepo := newMockContestRepo()

	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	svc, err := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithNowFunc(func() time.Time { return now }),
		contest.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatalf("failed to create contest service: %v", err)
	}

	ctx := context.Background()

	// Register 5 different characters with photos and submit to contest
	for i := 1; i <= 5; i++ {
		charID := fmt.Sprintf("char-%d", i)
		charRepo.Update(ctx, corecharacter.Character{ID: charID, Name: fmt.Sprintf("Player%d", i)})

		photo, err := svc.CaptureScreenshot(ctx, charID, contest.ScreenshotCapture{Title: "town"})
		if err != nil {
			t.Fatalf("CaptureScreenshot failed for %s: %v", charID, err)
		}

		_, err = svc.EnterContest(ctx, charID, photo.ID, fmt.Sprintf("EntryTitle%d", i))
		if err != nil {
			t.Fatalf("EnterContest failed for %s: %v", charID, err)
		}
	}

	// SettleContest(force=true) on fresh contest
	res, err := svc.SettleContest(ctx, true)
	if err != nil {
		t.Fatalf("expected fresh contest with 5 preparing entries to start, got error: %v", err)
	}

	if res.Postponed {
		t.Errorf("expected contest to NOT be postponed, got %+v", res)
	}
	if res.Round != 1 {
		t.Errorf("expected round 1, got %d", res.Round)
	}
	if res.NextRound != 1 {
		t.Errorf("expected next active round to be 1, got %d", res.NextRound)
	}
	if res.PrizesDistributed {
		t.Error("expected prizes NOT to be distributed upon starting the round")
	}
	if res.EntryCount != 5 {
		t.Errorf("expected EntryCount 5 for the started round, got %d", res.EntryCount)
	}

	// Round 1 is now active, Round 2 is preparing
	r1, err := contestRepo.GetRoundByNumber(ctx, 1)
	if err != nil || r1.Status != contest.StatusActive {
		t.Errorf("expected round 1 to be active, got status %q (err: %v)", r1.Status, err)
	}
	r2, err := contestRepo.GetRoundByNumber(ctx, 2)
	if err != nil || r2.Status != contest.StatusPreparing {
		t.Errorf("expected round 2 to be preparing, got status %q (err: %v)", r2.Status, err)
	}

	// Verify entries in active round 1 are available for voting
	overview, err := svc.GetOverview(ctx)
	if err != nil || len(overview.ActiveEntries) != 5 || overview.ActiveEntries[0].ID == "" || overview.ActiveEntries[0].Title == "" {
		t.Errorf("expected 5 titled entries in active round 1, got %+v (err: %v)", overview.ActiveEntries, err)
	}
}

func TestCL07AuditEmptyActiveIgnoresPreparingEntries_Fixed(t *testing.T) {
	charRepo := newMockCharRepo()
	contestRepo := newMockContestRepo()

	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	svc, err := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithNowFunc(func() time.Time { return now }),
		contest.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatalf("failed to create contest service: %v", err)
	}

	ctx := context.Background()

	// Set up Round 1 as active with 0 entries (empty active round)
	contestRepo.SaveRound(ctx, contest.ContestRound{
		Round:     1,
		Status:    contest.StatusActive,
		StartTime: now.Add(-11 * 24 * time.Hour),
		EndTime:   now.Add(-1 * time.Hour),
	})

	// Set up Round 2 as preparing with 5 entries
	contestRepo.SaveRound(ctx, contest.ContestRound{
		Round:     2,
		Status:    contest.StatusPreparing,
		StartTime: now.Add(-1 * time.Hour),
		EndTime:   now.Add(9 * 24 * time.Hour),
	})

	for i := 1; i <= 5; i++ {
		charID := fmt.Sprintf("char-%d", i)
		charRepo.Update(ctx, corecharacter.Character{ID: charID, Name: fmt.Sprintf("Player%d", i)})
		contestRepo.SaveEntry(ctx, contest.ContestEntry{
			ID:          fmt.Sprintf("entry-r2-%d", i),
			Round:       2,
			CharacterID: charID,
			Title:       fmt.Sprintf("Title %d", i),
		})
	}

	// SettleContest should recover from empty active round and promote Round 2 to active
	res, err := svc.SettleContest(ctx, true)
	if err != nil {
		t.Fatalf("SettleContest failed: %v", err)
	}

	if res.Postponed {
		t.Errorf("expected contest not to be postponed when preparing has 5 entries, got %+v", res)
	}
	if res.NextRound != 2 {
		t.Errorf("expected NextRound to be 2, got %d", res.NextRound)
	}
	if res.Round != 1 || res.PrizesDistributed || res.EntryCount != 5 {
		t.Errorf("expected empty round 1 closed and round 2 started with 5 entries, got %+v", res)
	}

	// The empty round leaves nothing behind.
	if r1, err := contestRepo.GetRoundByNumber(ctx, 1); !errors.Is(err, contest.ErrContestNotFound) {
		t.Errorf("empty round 1 = %+v, %v, want ErrContestNotFound", r1, err)
	}

	// Round 2 should be active with its 5 entries
	r2, _ := contestRepo.GetRoundByNumber(ctx, 2)
	if r2.Status != contest.StatusActive {
		t.Errorf("expected round 2 active, got %s", r2.Status)
	}

	// Round 3 should be preparing
	r3, _ := contestRepo.GetRoundByNumber(ctx, 3)
	if r3.Status != contest.StatusPreparing {
		t.Errorf("expected round 3 preparing, got %s", r3.Status)
	}
}

func TestPreparingEntriesRetainedWhenUnderQuorum(t *testing.T) {
	charRepo := newMockCharRepo()
	contestRepo := newMockContestRepo()

	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	svc, err := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithNowFunc(func() time.Time { return now }),
		contest.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatalf("failed to create contest service: %v", err)
	}

	ctx := context.Background()

	// 4 characters enter preparing Round 1 (< 5 entries)
	for i := 1; i <= 4; i++ {
		charID := fmt.Sprintf("char-%d", i)
		charRepo.Update(ctx, corecharacter.Character{ID: charID, Name: fmt.Sprintf("Player%d", i)})

		photo, _ := svc.CaptureScreenshot(ctx, charID, contest.ScreenshotCapture{Title: "town"})
		_, err := svc.EnterContest(ctx, charID, photo.ID, fmt.Sprintf("Entry%d", i))
		if err != nil {
			t.Fatalf("EnterContest failed: %v", err)
		}
	}

	// SettleContest(force=true) should postpone and retain the 4 entries
	res, err := svc.SettleContest(ctx, true)
	if err != nil {
		t.Fatalf("SettleContest failed: %v", err)
	}
	if !res.Postponed {
		t.Errorf("expected contest to be postponed under quorum (4 entries), got %+v", res)
	}

	// Verify Round 1 is still preparing and deadline is extended
	r1, _ := contestRepo.GetRoundByNumber(ctx, 1)
	if r1.Status != contest.StatusPreparing {
		t.Errorf("expected round 1 still preparing, got %s", r1.Status)
	}
	if !r1.EndTime.After(now) {
		t.Errorf("expected round 1 end time extended, got %v", r1.EndTime)
	}

	// Verify 4 entries still retained in Round 1
	entries, _ := contestRepo.ListEntriesByRound(ctx, 1)
	if len(entries) != 4 {
		t.Errorf("expected 4 entries retained, got %d", len(entries))
	}

	// 5th character enters Round 1
	char5ID := "char-5"
	charRepo.Update(ctx, corecharacter.Character{ID: char5ID, Name: "Player5"})
	photo5, _ := svc.CaptureScreenshot(ctx, char5ID, contest.ScreenshotCapture{Title: "town"})
	_, err = svc.EnterContest(ctx, char5ID, photo5.ID, "Entry5")
	if err != nil {
		t.Fatalf("EnterContest 5 failed: %v", err)
	}

	// Now SettleContest should promote Round 1 to active
	res2, err := svc.SettleContest(ctx, true)
	if err != nil {
		t.Fatalf("SettleContest after 5th entry failed: %v", err)
	}
	if res2.Postponed {
		t.Errorf("expected round 1 to start with 5 entries, got postponed: %+v", res2)
	}

	r1Updated, _ := contestRepo.GetRoundByNumber(ctx, 1)
	if r1Updated.Status != contest.StatusActive {
		t.Errorf("expected round 1 active, got %s", r1Updated.Status)
	}
}

func TestEmptyActiveRound_UnderQuorumPostpones(t *testing.T) {
	charRepo := newMockCharRepo()
	contestRepo := newMockContestRepo()

	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	svc, _ := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithNowFunc(func() time.Time { return now }),
		contest.WithTransactionProvider(txtest.Passthrough{}),
	)

	ctx := context.Background()

	// Active round with 0 entries
	contestRepo.SaveRound(ctx, contest.ContestRound{
		Round:     1,
		Status:    contest.StatusActive,
		StartTime: now.Add(-11 * 24 * time.Hour),
		EndTime:   now.Add(-1 * time.Hour),
	})

	// Preparing round with only 3 entries
	contestRepo.SaveRound(ctx, contest.ContestRound{
		Round:     2,
		Status:    contest.StatusPreparing,
		StartTime: now.Add(-1 * time.Hour),
		EndTime:   now.Add(9 * 24 * time.Hour),
	})
	for i := 1; i <= 3; i++ {
		contestRepo.SaveEntry(ctx, contest.ContestEntry{
			ID:          fmt.Sprintf("entry-%d", i),
			Round:       2,
			CharacterID: fmt.Sprintf("char-%d", i),
			Title:       fmt.Sprintf("Title %d", i),
		})
	}

	res, err := svc.SettleContest(ctx, true)
	if err != nil {
		t.Fatalf("SettleContest failed: %v", err)
	}
	if !res.Postponed {
		t.Errorf("expected postponement, got %+v", res)
	}

	// Submissions in Round 2 should be preserved
	r2Entries, _ := contestRepo.ListEntriesByRound(ctx, 2)
	if len(r2Entries) != 3 {
		t.Errorf("expected 3 entries preserved in round 2, got %d", len(r2Entries))
	}
}

func TestActiveRoundSettlement_RetainsUnderQuorumPreparingEntries(t *testing.T) {
	charRepo := newMockCharRepo()
	contestRepo := newMockContestRepo()

	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	svc, _ := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithPrizeDelivery(&mockPrizes{}),
		contest.WithNowFunc(func() time.Time { return now }),
		contest.WithTransactionProvider(txtest.Passthrough{}),
	)

	ctx := context.Background()

	// Round 1 is active with 5 entries
	contestRepo.SaveRound(ctx, contest.ContestRound{
		Round:     1,
		Status:    contest.StatusActive,
		StartTime: now.Add(-11 * 24 * time.Hour),
		EndTime:   now.Add(-1 * time.Hour),
	})
	for i := 1; i <= 5; i++ {
		charID := fmt.Sprintf("char-%d", i)
		charRepo.Update(ctx, corecharacter.Character{ID: charID, Name: fmt.Sprintf("P%d", i)})
		contestRepo.SaveEntry(ctx, contest.ContestEntry{
			ID:          fmt.Sprintf("e1-%d", i),
			Round:       1,
			CharacterID: charID,
			Title:       fmt.Sprintf("R1 Title %d", i),
			Votes:       10 - i,
		})
	}

	// Round 2 is preparing with 4 entries (< 5)
	contestRepo.SaveRound(ctx, contest.ContestRound{
		Round:     2,
		Status:    contest.StatusPreparing,
		StartTime: now.Add(-1 * time.Hour),
		EndTime:   now.Add(9 * 24 * time.Hour),
	})
	for i := 1; i <= 4; i++ {
		contestRepo.SaveEntry(ctx, contest.ContestEntry{
			ID:          fmt.Sprintf("e2-%d", i),
			Round:       2,
			CharacterID: fmt.Sprintf("char-next-%d", i),
			Title:       fmt.Sprintf("R2 Title %d", i),
		})
	}

	res, err := svc.SettleContest(ctx, true)
	if err != nil {
		t.Fatalf("SettleContest failed: %v", err)
	}
	if !res.PrizesDistributed {
		t.Error("expected Round 1 prizes to be distributed")
	}

	// Round 1 settled
	r1, _ := contestRepo.GetRoundByNumber(ctx, 1)
	if r1.Status != contest.StatusSettled {
		t.Errorf("expected round 1 settled, got %s", r1.Status)
	}

	// Round 2 stays preparing because 4 < 5
	r2, _ := contestRepo.GetRoundByNumber(ctx, 2)
	if r2.Status != contest.StatusPreparing {
		t.Errorf("expected round 2 to stay preparing (4 entries retained), got %s", r2.Status)
	}
	entriesR2, _ := contestRepo.ListEntriesByRound(ctx, 2)
	if len(entriesR2) != 4 {
		t.Errorf("expected 4 entries retained in round 2, got %d", len(entriesR2))
	}
}

func TestSchedulerRegisteredOnEnterContest(t *testing.T) {
	charRepo := newMockCharRepo()
	contestRepo := newMockContestRepo()
	sched := &mockScheduler{}

	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	svc, _ := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithServiceScheduler(sched),
		contest.WithNowFunc(func() time.Time { return now }),
		contest.WithTransactionProvider(txtest.Passthrough{}),
	)

	ctx := context.Background()

	charRepo.Update(ctx, corecharacter.Character{ID: "char-1", Name: "Player1"})
	photo, _ := svc.CaptureScreenshot(ctx, "char-1", contest.ScreenshotCapture{Title: "town"})

	_, err := svc.EnterContest(ctx, "char-1", photo.ID, "Title1")
	if err != nil {
		t.Fatalf("EnterContest failed: %v", err)
	}

	// Verify settlement check was scheduled
	if len(sched.scheduledActions) != 1 {
		t.Fatalf("expected 1 scheduled action after EnterContest, got %d", len(sched.scheduledActions))
	}
	action := sched.scheduledActions[0]
	if action.ActionType != contest.ActionTypeContestSettlement {
		t.Errorf("expected ActionType %s, got %s", contest.ActionTypeContestSettlement, action.ActionType)
	}
}

func TestSettlement_ActiveUnderQuorumWithPreparingQuorum_AdvancesWithPrizesAndPromotesPreparing(t *testing.T) {
	charRepo := newMockCharRepo()
	contestRepo := newMockContestRepo()

	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	prizes := &mockPrizes{}
	svc, err := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithPrizeDelivery(prizes),
		contest.WithNowFunc(func() time.Time { return now }),
		contest.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatalf("failed to create contest service: %v", err)
	}

	ctx := context.Background()

	// Round 1 is active with 3 entries (< 5 entries, under quorum)
	contestRepo.SaveRound(ctx, contest.ContestRound{
		Round:     1,
		Status:    contest.StatusActive,
		StartTime: now.Add(-11 * 24 * time.Hour),
		EndTime:   now.Add(-1 * time.Hour),
	})
	for i := 1; i <= 3; i++ {
		charID := fmt.Sprintf("char-active-%d", i)
		charRepo.Update(ctx, corecharacter.Character{ID: charID, Name: fmt.Sprintf("ActivePlayer%d", i), Money: 1000})
		contestRepo.SaveEntry(ctx, contest.ContestEntry{
			ID:          fmt.Sprintf("entry-active-%d", i),
			Round:       1,
			CharacterID: charID,
			Title:       fmt.Sprintf("Active Title %d", i),
			Votes:       10 - i, // 1st place has 9 votes, 2nd has 8, 3rd has 7
		})
	}

	// Round 2 is preparing with 5 entries (>= 5 entries, reaches quorum)
	contestRepo.SaveRound(ctx, contest.ContestRound{
		Round:     2,
		Status:    contest.StatusPreparing,
		StartTime: now.Add(-1 * time.Hour),
		EndTime:   now.Add(9 * 24 * time.Hour),
	})
	for i := 1; i <= 5; i++ {
		charID := fmt.Sprintf("char-prep-%d", i)
		charRepo.Update(ctx, corecharacter.Character{ID: charID, Name: fmt.Sprintf("PrepPlayer%d", i)})
		contestRepo.SaveEntry(ctx, contest.ContestEntry{
			ID:          fmt.Sprintf("entry-prep-%d", i),
			Round:       2,
			CharacterID: charID,
			Title:       fmt.Sprintf("Prep Title %d", i),
		})
	}

	// SettleContest: because preparing has 5 entries, Round 1 concludes with prizes
	// and Round 2 advances to active, preventing infinite postponement.
	res, err := svc.SettleContest(ctx, true)
	if err != nil {
		t.Fatalf("SettleContest failed: %v", err)
	}

	if res.Postponed {
		t.Errorf("expected contest not to be postponed when preparing has quorum, got %+v", res)
	}
	if !res.PrizesDistributed {
		t.Error("expected prizes to be distributed to Round 1 entrants")
	}
	if res.NextRound != 2 {
		t.Errorf("expected NextRound 2, got %d", res.NextRound)
	}
	// Hall of Fame / Legend is omitted because active round had < 5 entries (matching legacy contest.cgi:186)
	if res.WinnerLegend != nil {
		t.Errorf("expected WinnerLegend to be nil when entries < 5, got %+v", res.WinnerLegend)
	}

	// Round 1 must be settled
	r1, _ := contestRepo.GetRoundByNumber(ctx, 1)
	if r1.Status != contest.StatusSettled {
		t.Errorf("expected round 1 settled, got %s", r1.Status)
	}

	// Entrants in Round 1 must have received their prizes
	if got := prizes.gold("char-active-1"); !slices.Equal(got, []string{"gold|char-active-1|15000|1|1"}) {
		t.Errorf("1st place gold = %q", got)
	}

	// Active round entries must be preserved (3 entries)
	r1Entries, _ := contestRepo.ListEntriesByRound(ctx, 1)
	if len(r1Entries) != 3 {
		t.Errorf("expected 3 active entries preserved, got %d", len(r1Entries))
	}

	// Round 2 must be promoted to active
	r2, _ := contestRepo.GetRoundByNumber(ctx, 2)
	if r2.Status != contest.StatusActive {
		t.Errorf("expected round 2 active, got %s", r2.Status)
	}

	// Round 3 must be created as preparing
	r3, _ := contestRepo.GetRoundByNumber(ctx, 3)
	if r3.Status != contest.StatusPreparing {
		t.Errorf("expected round 3 preparing, got %s", r3.Status)
	}

	// Preparing round entries must be preserved in Round 2 (5 entries)
	r2Entries, _ := contestRepo.ListEntriesByRound(ctx, 2)
	if len(r2Entries) != 5 {
		t.Errorf("expected 5 preparing entries preserved in round 2, got %d", len(r2Entries))
	}
}

func TestSettlement_ActiveUnderQuorumWithPreparingUnderQuorum_PostponesAndRetainsEntries(t *testing.T) {
	charRepo := newMockCharRepo()
	contestRepo := newMockContestRepo()

	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	svc, err := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithNowFunc(func() time.Time { return now }),
		contest.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatalf("failed to create contest service: %v", err)
	}

	ctx := context.Background()

	// Round 1 is active with 3 entries (< 5 entries, under quorum)
	contestRepo.SaveRound(ctx, contest.ContestRound{
		Round:     1,
		Status:    contest.StatusActive,
		StartTime: now.Add(-11 * 24 * time.Hour),
		EndTime:   now.Add(-1 * time.Hour),
	})
	for i := 1; i <= 3; i++ {
		charID := fmt.Sprintf("char-active-%d", i)
		charRepo.Update(ctx, corecharacter.Character{ID: charID, Name: fmt.Sprintf("ActivePlayer%d", i), Money: 1000})
		contestRepo.SaveEntry(ctx, contest.ContestEntry{
			ID:          fmt.Sprintf("entry-active-%d", i),
			Round:       1,
			CharacterID: charID,
			Title:       fmt.Sprintf("Active Title %d", i),
		})
	}

	// Round 2 is preparing with 4 entries (< 5 entries, under quorum)
	contestRepo.SaveRound(ctx, contest.ContestRound{
		Round:     2,
		Status:    contest.StatusPreparing,
		StartTime: now.Add(-1 * time.Hour),
		EndTime:   now.Add(9 * 24 * time.Hour),
	})
	for i := 1; i <= 4; i++ {
		charID := fmt.Sprintf("char-prep-%d", i)
		charRepo.Update(ctx, corecharacter.Character{ID: charID, Name: fmt.Sprintf("PrepPlayer%d", i)})
		contestRepo.SaveEntry(ctx, contest.ContestEntry{
			ID:          fmt.Sprintf("entry-prep-%d", i),
			Round:       2,
			CharacterID: charID,
			Title:       fmt.Sprintf("Prep Title %d", i),
		})
	}

	// SettleContest: both rounds under quorum -> postpone and retain submissions in both rounds
	res, err := svc.SettleContest(ctx, true)
	if err != nil {
		t.Fatalf("SettleContest failed: %v", err)
	}

	if !res.Postponed {
		t.Errorf("expected contest to be postponed when both active and preparing are under quorum, got %+v", res)
	}
	if res.PrizesDistributed {
		t.Error("expected prizes NOT to be distributed on postponement")
	}

	// Round 1 must remain active and extended
	r1, _ := contestRepo.GetRoundByNumber(ctx, 1)
	if r1.Status != contest.StatusActive {
		t.Errorf("expected round 1 to remain active, got %s", r1.Status)
	}
	if !r1.EndTime.After(now) {
		t.Errorf("expected round 1 end time extended, got %v", r1.EndTime)
	}

	// Round 1 entries preserved
	r1Entries, _ := contestRepo.ListEntriesByRound(ctx, 1)
	if len(r1Entries) != 3 {
		t.Errorf("expected 3 entries preserved in round 1, got %d", len(r1Entries))
	}

	// Round 2 must remain preparing and extended
	r2, _ := contestRepo.GetRoundByNumber(ctx, 2)
	if r2.Status != contest.StatusPreparing {
		t.Errorf("expected round 2 to remain preparing, got %s", r2.Status)
	}
	if !r2.EndTime.Equal(r1.EndTime) {
		t.Errorf("expected round 2 end time synced to round 1 end time, got %v, want %v", r2.EndTime, r1.EndTime)
	}

	// Round 2 entries preserved
	r2Entries, _ := contestRepo.ListEntriesByRound(ctx, 2)
	if len(r2Entries) != 4 {
		t.Errorf("expected 4 entries preserved in round 2, got %d", len(r2Entries))
	}
}

func TestSettlement_GetPreparingRoundDBError_AbortsWithoutMutationsOrPrizes(t *testing.T) {
	charRepo := newInjectableCharRepo()
	contestRepo := newMockContestRepo()
	txProvider := &trackingTxProvider{}

	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	setupContestForSettlement(t, charRepo, contestRepo, now)

	// Round 2 is preparing
	contestRepo.SaveRound(context.Background(), contest.ContestRound{
		Round:     2,
		Status:    contest.StatusPreparing,
		StartTime: now.Add(-1 * time.Hour),
		EndTime:   now.Add(9 * 24 * time.Hour),
	})

	initialRound1, _ := contestRepo.GetRoundByNumber(context.Background(), 1)
	winnerCharInitial, _ := charRepo.FindByID(context.Background(), "char-1")

	// Inject DB error on GetPreparingRoundForUpdate
	injectedErr := errors.New("database connection failed during preparing round query")
	contestRepo.getPreparingRoundForUpdateErr = injectedErr

	svc, err := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithTransactionProvider(txProvider),
		contest.WithNowFunc(func() time.Time { return now }),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	_, err = svc.SettleContest(context.Background(), false)
	if err == nil {
		t.Fatal("expected error when preparing round query fails, got nil")
	}
	if !errors.Is(err, injectedErr) && !strings.Contains(err.Error(), injectedErr.Error()) {
		t.Fatalf("expected injected error, got: %v", err)
	}

	if !txProvider.rollbackCalled {
		t.Error("expected transaction rollback to be triggered")
	}

	// Active round must remain active with unchanged EndTime
	r1, _ := contestRepo.GetRoundByNumber(context.Background(), 1)
	if r1.Status != contest.StatusActive {
		t.Errorf("expected round 1 to remain active, got %s", r1.Status)
	}
	if !r1.EndTime.Equal(initialRound1.EndTime) {
		t.Errorf("expected round 1 end time unchanged, got %v", r1.EndTime)
	}

	// Preparing round must remain preparing
	r2, _ := contestRepo.GetRoundByNumber(context.Background(), 2)
	if r2.Status != contest.StatusPreparing {
		t.Errorf("expected round 2 to remain preparing, got %s", r2.Status)
	}

	// No prizes awarded to winners
	winnerCharAfter, _ := charRepo.FindByID(context.Background(), "char-1")
	if winnerCharAfter.Money != winnerCharInitial.Money || winnerCharAfter.SmallMedals != winnerCharInitial.SmallMedals {
		t.Errorf("expected winner character not to receive prizes on failure, initial money: %d, after: %d", winnerCharInitial.Money, winnerCharAfter.Money)
	}
}

func TestSettlement_ListPreparingEntriesDBError_AbortsWithoutMutationsOrPrizes(t *testing.T) {
	charRepo := newInjectableCharRepo()
	contestRepo := newMockContestRepo()
	txProvider := &trackingTxProvider{}

	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	setupContestForSettlement(t, charRepo, contestRepo, now)

	// Round 2 is preparing
	contestRepo.SaveRound(context.Background(), contest.ContestRound{
		Round:     2,
		Status:    contest.StatusPreparing,
		StartTime: now.Add(-1 * time.Hour),
		EndTime:   now.Add(9 * 24 * time.Hour),
	})

	initialRound1, _ := contestRepo.GetRoundByNumber(context.Background(), 1)
	winnerCharInitial, _ := charRepo.FindByID(context.Background(), "char-1")

	// Inject DB error on ListEntriesByRound for round 2
	injectedErr := errors.New("disk I/O error listing preparing round entries")
	contestRepo.listEntriesByRoundErrByRound[2] = injectedErr

	svc, err := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithTransactionProvider(txProvider),
		contest.WithNowFunc(func() time.Time { return now }),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	_, err = svc.SettleContest(context.Background(), false)
	if err == nil {
		t.Fatal("expected error when preparing entries query fails, got nil")
	}
	if !errors.Is(err, injectedErr) && !strings.Contains(err.Error(), injectedErr.Error()) {
		t.Fatalf("expected injected error, got: %v", err)
	}

	if !txProvider.rollbackCalled {
		t.Error("expected transaction rollback to be triggered")
	}

	// Active round must remain active with unchanged EndTime
	r1, _ := contestRepo.GetRoundByNumber(context.Background(), 1)
	if r1.Status != contest.StatusActive {
		t.Errorf("expected round 1 to remain active, got %s", r1.Status)
	}
	if !r1.EndTime.Equal(initialRound1.EndTime) {
		t.Errorf("expected round 1 end time unchanged, got %v", r1.EndTime)
	}

	// No prizes awarded to winners
	winnerCharAfter, _ := charRepo.FindByID(context.Background(), "char-1")
	if winnerCharAfter.Money != winnerCharInitial.Money || winnerCharAfter.SmallMedals != winnerCharInitial.SmallMedals {
		t.Errorf("expected winner character not to receive prizes on failure, initial money: %d, after: %d", winnerCharInitial.Money, winnerCharAfter.Money)
	}
}

func TestSettlement_EmptyActiveRound_DBErrorAbortsWithoutMutations(t *testing.T) {
	charRepo := newInjectableCharRepo()
	contestRepo := newMockContestRepo()
	txProvider := &trackingTxProvider{}

	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)

	// Round 1 active with 0 entries
	contestRepo.SaveRound(context.Background(), contest.ContestRound{
		Round:     1,
		Status:    contest.StatusActive,
		StartTime: now.Add(-11 * 24 * time.Hour),
		EndTime:   now.Add(-1 * time.Hour),
	})
	initialRound1, _ := contestRepo.GetRoundByNumber(context.Background(), 1)

	injectedErr := errors.New("network timeout querying preparing round")
	contestRepo.getPreparingRoundForUpdateErr = injectedErr

	svc, err := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithTransactionProvider(txProvider),
		contest.WithNowFunc(func() time.Time { return now }),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	_, err = svc.SettleContest(context.Background(), true)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !strings.Contains(err.Error(), injectedErr.Error()) {
		t.Fatalf("expected injected error, got: %v", err)
	}
	if !txProvider.rollbackCalled {
		t.Error("expected rollback called")
	}

	r1, _ := contestRepo.GetRoundByNumber(context.Background(), 1)
	if r1.Status != contest.StatusActive {
		t.Errorf("expected active round status unchanged, got %s", r1.Status)
	}
	if !r1.EndTime.Equal(initialRound1.EndTime) {
		t.Errorf("expected active round end time unchanged, got %v", r1.EndTime)
	}
}

func TestSettlement_HappyPathAndDuplicateExecution(t *testing.T) {
	charRepo := newInjectableCharRepo()
	contestRepo := newMockContestRepo()

	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	setupContestForSettlement(t, charRepo, contestRepo, now)

	// Round 2 is preparing with 5 entries
	contestRepo.SaveRound(context.Background(), contest.ContestRound{
		Round:     2,
		Status:    contest.StatusPreparing,
		StartTime: now.Add(-1 * time.Hour),
		EndTime:   now.Add(9 * 24 * time.Hour),
	})
	for i := 1; i <= 5; i++ {
		charID := fmt.Sprintf("char-p2-%d", i)
		charRepo.Update(context.Background(), corecharacter.Character{ID: charID, Name: fmt.Sprintf("P2-%d", i)})
		contestRepo.SaveEntry(context.Background(), contest.ContestEntry{
			ID:          fmt.Sprintf("entry-p2-%d", i),
			Round:       2,
			CharacterID: charID,
			Title:       fmt.Sprintf("Photo P2 %d", i),
		})
	}

	svc, err := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithPrizeDelivery(&mockPrizes{}),
		contest.WithNowFunc(func() time.Time { return now }),
		contest.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	// 1. Happy path settlement
	res, err := svc.SettleContest(context.Background(), false)
	if err != nil {
		t.Fatalf("expected happy path settlement to succeed, got %v", err)
	}
	if !res.PrizesDistributed {
		t.Error("expected prizes to be distributed")
	}
	if res.NextRound != 2 {
		t.Errorf("expected next round 2, got %d", res.NextRound)
	}

	r1, _ := contestRepo.GetRoundByNumber(context.Background(), 1)
	if r1.Status != contest.StatusSettled {
		t.Errorf("expected round 1 settled, got %s", r1.Status)
	}

	r2, _ := contestRepo.GetRoundByNumber(context.Background(), 2)
	if r2.Status != contest.StatusActive {
		t.Errorf("expected round 2 active, got %s", r2.Status)
	}

	r3, _ := contestRepo.GetRoundByNumber(context.Background(), 3)
	if r3.Status != contest.StatusPreparing {
		t.Errorf("expected round 3 preparing, got %s", r3.Status)
	}

	// 2. Immediate duplicate execution (force = false)
	// Round 2 end time is now in the future (now + 10 days)
	_, err = svc.SettleContest(context.Background(), false)
	if !errors.Is(err, contest.ErrContestNotReadyToSettle) {
		t.Errorf("expected ErrContestNotReadyToSettle on duplicate run, got: %v", err)
	}
}

func TestSettlement_MultipleConsecutiveCyclesAdvanceWithoutStallingOrDuplicateRewards(t *testing.T) {
	charRepo := newMockCharRepo()
	contestRepo := newMockContestRepo()

	currentTime := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	prizes := &mockPrizes{}
	svc, err := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithPrizeDelivery(prizes),
		contest.WithNowFunc(func() time.Time { return currentTime }),
		contest.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatalf("failed to create contest service: %v", err)
	}

	ctx := context.Background()

	// Initial State:
	// Round 1 active with 3 entries (under quorum)
	contestRepo.SaveRound(ctx, contest.ContestRound{
		Round:     1,
		Status:    contest.StatusActive,
		StartTime: currentTime.Add(-11 * 24 * time.Hour),
		EndTime:   currentTime.Add(-1 * time.Hour),
	})
	for i := 1; i <= 3; i++ {
		charID := fmt.Sprintf("char-r1-%d", i)
		charRepo.Update(ctx, corecharacter.Character{ID: charID, Name: fmt.Sprintf("PlayerR1_%d", i), Money: 1000})
		contestRepo.SaveEntry(ctx, contest.ContestEntry{
			ID:          fmt.Sprintf("entry-r1-%d", i),
			Round:       1,
			CharacterID: charID,
			Title:       fmt.Sprintf("Title R1 %d", i),
			Votes:       10 - i,
		})
	}

	// Round 2 preparing with 5 entries (quorum met)
	contestRepo.SaveRound(ctx, contest.ContestRound{
		Round:     2,
		Status:    contest.StatusPreparing,
		StartTime: currentTime.Add(-1 * time.Hour),
		EndTime:   currentTime.Add(9 * 24 * time.Hour),
	})
	for i := 1; i <= 5; i++ {
		charID := fmt.Sprintf("char-r2-%d", i)
		charRepo.Update(ctx, corecharacter.Character{ID: charID, Name: fmt.Sprintf("PlayerR2_%d", i), Money: 2000})
		contestRepo.SaveEntry(ctx, contest.ContestEntry{
			ID:          fmt.Sprintf("entry-r2-%d", i),
			Round:       2,
			CharacterID: charID,
			Title:       fmt.Sprintf("Title R2 %d", i),
			Votes:       15 - i,
		})
	}

	// --- CYCLE 1 SETTLEMENT ---
	res1, err := svc.SettleContest(ctx, false)
	if err != nil {
		t.Fatalf("Cycle 1 settlement failed: %v", err)
	}
	if res1.Postponed {
		t.Fatal("expected cycle 1 not to be postponed")
	}
	if !res1.PrizesDistributed {
		t.Fatal("expected cycle 1 prizes to be distributed")
	}
	if res1.Round != 1 || res1.NextRound != 2 {
		t.Fatalf("expected cycle 1 settled round 1, next round 2; got round %d, next %d", res1.Round, res1.NextRound)
	}

	// Verify Round 1 winner received prize
	if got := prizes.gold("char-r1-1"); len(got) != 1 {
		t.Errorf("R1 winner gold = %q, want one hold", got)
	}

	// Verify Round 1 is settled, Round 2 is active
	r1, _ := contestRepo.GetRoundByNumber(ctx, 1)
	if r1.Status != contest.StatusSettled {
		t.Errorf("expected round 1 settled, got %s", r1.Status)
	}
	r2, _ := contestRepo.GetRoundByNumber(ctx, 2)
	if r2.Status != contest.StatusActive {
		t.Errorf("expected round 2 active, got %s", r2.Status)
	}
	r3, _ := contestRepo.GetRoundByNumber(ctx, 3)
	if r3.Status != contest.StatusPreparing {
		t.Errorf("expected round 3 preparing, got %s", r3.Status)
	}

	// --- INTERMEDIATE DUPLICATE CHECK ---
	// Calling SettleContest before Round 2 end time must return ErrContestNotReadyToSettle
	_, err = svc.SettleContest(ctx, false)
	if !errors.Is(err, contest.ErrContestNotReadyToSettle) {
		t.Fatalf("expected ErrContestNotReadyToSettle on immediate duplicate call, got %v", err)
	}

	// Add 5 entries to preparing Round 3 during the active voting of Round 2
	for i := 1; i <= 5; i++ {
		charID := fmt.Sprintf("char-r3-%d", i)
		charRepo.Update(ctx, corecharacter.Character{ID: charID, Name: fmt.Sprintf("PlayerR3_%d", i), Money: 3000})
		contestRepo.SaveEntry(ctx, contest.ContestEntry{
			ID:          fmt.Sprintf("entry-r3-%d", i),
			Round:       3,
			CharacterID: charID,
			Title:       fmt.Sprintf("Title R3 %d", i),
			Votes:       20 - i,
		})
	}

	// --- CYCLE 2 SETTLEMENT (Advance time by 10 days to Round 2 deadline) ---
	currentTime = r2.EndTime.Add(1 * time.Minute)
	res2, err := svc.SettleContest(ctx, false)
	if err != nil {
		t.Fatalf("Cycle 2 settlement failed: %v", err)
	}
	if res2.Postponed {
		t.Fatal("expected cycle 2 not to be postponed")
	}
	if !res2.PrizesDistributed {
		t.Fatal("expected cycle 2 prizes distributed")
	}
	if res2.Round != 2 || res2.NextRound != 3 {
		t.Fatalf("expected cycle 2 settled round 2, next round 3; got round %d, next %d", res2.Round, res2.NextRound)
	}

	// Round 2 winner receives its prize once; Round 1 winner gets no duplicate.
	if got := prizes.gold("char-r2-1"); !slices.Equal(got, []string{"gold|char-r2-1|15000|2|1"}) {
		t.Errorf("R2 winner gold = %q", got)
	}
	if got := prizes.gold("char-r1-1"); len(got) != 1 {
		t.Errorf("R1 winner gold after cycle 2 = %q, want one hold", got)
	}

	// Verify Round 2 winner was archived to Legend because Round 2 had 5 entries
	if res2.WinnerLegend == nil {
		t.Error("expected Round 2 winner to be archived to WinnerLegend")
	}

	// Verify Round 2 is settled, Round 3 is active, Round 4 is preparing
	r2Updated, _ := contestRepo.GetRoundByNumber(ctx, 2)
	if r2Updated.Status != contest.StatusSettled {
		t.Errorf("expected round 2 settled, got %s", r2Updated.Status)
	}
	r3Updated, _ := contestRepo.GetRoundByNumber(ctx, 3)
	if r3Updated.Status != contest.StatusActive {
		t.Errorf("expected round 3 active, got %s", r3Updated.Status)
	}
	r4, _ := contestRepo.GetRoundByNumber(ctx, 4)
	if r4.Status != contest.StatusPreparing {
		t.Errorf("expected round 4 preparing, got %s", r4.Status)
	}
}

func TestSettlement_Postpone_FromCheckTime(t *testing.T) {
	ctx := context.Background()

	delays := []struct {
		name  string
		delay time.Duration
	}{
		{name: "on-time", delay: 0},
		{name: "short-delay (3h)", delay: 3 * time.Hour},
		{name: "long-delay (25d)", delay: 25 * 24 * time.Hour},
	}

	for _, d := range delays {
		t.Run("NoActive_PreparingUnderQuorum_"+d.name, func(t *testing.T) {
			charRepo := newMockCharRepo()
			contestRepo := newMockContestRepo()

			initialEndTime := time.Date(2026, 9, 18, 0, 0, 0, 0, time.UTC)
			now := initialEndTime.Add(d.delay)
			expectedNewEndTime := now.Add(contest.ContestCycleDays * 24 * time.Hour)

			// Preparing round 1 exists with 2 entries
			contestRepo.SaveRound(ctx, contest.ContestRound{
				Round:     1,
				Status:    contest.StatusPreparing,
				StartTime: initialEndTime.Add(-10 * 24 * time.Hour),
				EndTime:   initialEndTime,
			})
			for i := 1; i <= 2; i++ {
				contestRepo.SaveEntry(ctx, contest.ContestEntry{
					ID:          fmt.Sprintf("e-prep-%d", i),
					Round:       1,
					CharacterID: fmt.Sprintf("char-%d", i),
					Title:       fmt.Sprintf("Title %d", i),
				})
			}

			svc, err := contest.NewService(
				charRepo,
				contestRepo, contesttest.WithStubs(),
				contest.WithNowFunc(func() time.Time { return now }),
				contest.WithTransactionProvider(txtest.Passthrough{}),
			)
			if err != nil {
				t.Fatalf("NewService failed: %v", err)
			}

			res, err := svc.SettleContest(ctx, false)
			if err != nil {
				t.Fatalf("SettleContest failed: %v", err)
			}

			if !res.Postponed {
				t.Fatalf("expected postponed result")
			}
			if !res.ExtendedUntil.Equal(expectedNewEndTime) {
				t.Errorf("res.ExtendedUntil = %v, want %v", res.ExtendedUntil, expectedNewEndTime)
			}
			if !res.NextRoundEndTime.Equal(expectedNewEndTime) {
				t.Errorf("res.NextRoundEndTime = %v, want %v", res.NextRoundEndTime, expectedNewEndTime)
			}

			// Verify DB state
			r1, err := contestRepo.GetRoundByNumber(ctx, 1)
			if err != nil {
				t.Fatalf("GetRoundByNumber failed: %v", err)
			}
			if r1.Status != contest.StatusPreparing {
				t.Errorf("r1.Status = %s, want preparing", r1.Status)
			}
			if !r1.EndTime.Equal(expectedNewEndTime) {
				t.Errorf("r1.EndTime = %v, want %v", r1.EndTime, expectedNewEndTime)
			}

			// Verify entries preserved
			entries, err := contestRepo.ListEntriesByRound(ctx, 1)
			if err != nil || len(entries) != 2 {
				t.Errorf("expected 2 entries preserved, got %d", len(entries))
			}
		})

		t.Run("EmptyActive_PreparingUnderQuorum_"+d.name, func(t *testing.T) {
			charRepo := newMockCharRepo()
			contestRepo := newMockContestRepo()

			initialEndTime := time.Date(2026, 9, 18, 0, 0, 0, 0, time.UTC)
			now := initialEndTime.Add(d.delay)
			expectedNewEndTime := now.Add(contest.ContestCycleDays * 24 * time.Hour)

			// Active round 1 has 0 entries
			contestRepo.SaveRound(ctx, contest.ContestRound{
				Round:     1,
				Status:    contest.StatusActive,
				StartTime: initialEndTime.Add(-10 * 24 * time.Hour),
				EndTime:   initialEndTime,
			})

			// Preparing round 2 has 2 entries
			contestRepo.SaveRound(ctx, contest.ContestRound{
				Round:     2,
				Status:    contest.StatusPreparing,
				StartTime: initialEndTime,
				EndTime:   initialEndTime.Add(10 * 24 * time.Hour),
			})
			for i := 1; i <= 2; i++ {
				contestRepo.SaveEntry(ctx, contest.ContestEntry{
					ID:          fmt.Sprintf("e-prep2-%d", i),
					Round:       2,
					CharacterID: fmt.Sprintf("char-%d", i),
					Title:       fmt.Sprintf("Title %d", i),
				})
			}

			svc, err := contest.NewService(
				charRepo,
				contestRepo, contesttest.WithStubs(),
				contest.WithNowFunc(func() time.Time { return now }),
				contest.WithTransactionProvider(txtest.Passthrough{}),
			)
			if err != nil {
				t.Fatalf("NewService failed: %v", err)
			}

			res, err := svc.SettleContest(ctx, false)
			if err != nil {
				t.Fatalf("SettleContest failed: %v", err)
			}

			if !res.Postponed {
				t.Fatalf("expected postponed result")
			}
			if !res.ExtendedUntil.Equal(expectedNewEndTime) {
				t.Errorf("res.ExtendedUntil = %v, want %v", res.ExtendedUntil, expectedNewEndTime)
			}
			if !res.NextRoundEndTime.Equal(expectedNewEndTime) {
				t.Errorf("res.NextRoundEndTime = %v, want %v", res.NextRoundEndTime, expectedNewEndTime)
			}

			// Verify DB state
			r1, _ := contestRepo.GetRoundByNumber(ctx, 1)
			if r1.Status != contest.StatusActive {
				t.Errorf("r1.Status = %s, want active", r1.Status)
			}
			if !r1.EndTime.Equal(expectedNewEndTime) {
				t.Errorf("r1.EndTime = %v, want %v", r1.EndTime, expectedNewEndTime)
			}

			r2, _ := contestRepo.GetRoundByNumber(ctx, 2)
			if r2.Status != contest.StatusPreparing {
				t.Errorf("r2.Status = %s, want preparing", r2.Status)
			}
			if !r2.EndTime.Equal(expectedNewEndTime) {
				t.Errorf("r2.EndTime = %v, want %v", r2.EndTime, expectedNewEndTime)
			}

			// Verify entries preserved in round 2
			entries, err := contestRepo.ListEntriesByRound(ctx, 2)
			if err != nil || len(entries) != 2 {
				t.Errorf("expected 2 entries preserved in round 2, got %d", len(entries))
			}
		})

		t.Run("ActiveUnderQuorum_PreparingUnderQuorum_"+d.name, func(t *testing.T) {
			charRepo := newMockCharRepo()
			contestRepo := newMockContestRepo()

			initialEndTime := time.Date(2026, 9, 18, 0, 0, 0, 0, time.UTC)
			now := initialEndTime.Add(d.delay)
			expectedNewEndTime := now.Add(contest.ContestCycleDays * 24 * time.Hour)

			// Active round 1 has 3 entries
			contestRepo.SaveRound(ctx, contest.ContestRound{
				Round:     1,
				Status:    contest.StatusActive,
				StartTime: initialEndTime.Add(-10 * 24 * time.Hour),
				EndTime:   initialEndTime,
			})
			for i := 1; i <= 3; i++ {
				contestRepo.SaveEntry(ctx, contest.ContestEntry{
					ID:          fmt.Sprintf("e-act-%d", i),
					Round:       1,
					CharacterID: fmt.Sprintf("char-act-%d", i),
					Title:       fmt.Sprintf("Title Act %d", i),
				})
			}

			// Preparing round 2 has 2 entries
			contestRepo.SaveRound(ctx, contest.ContestRound{
				Round:     2,
				Status:    contest.StatusPreparing,
				StartTime: initialEndTime,
				EndTime:   initialEndTime.Add(10 * 24 * time.Hour),
			})
			for i := 1; i <= 2; i++ {
				contestRepo.SaveEntry(ctx, contest.ContestEntry{
					ID:          fmt.Sprintf("e-prep2-%d", i),
					Round:       2,
					CharacterID: fmt.Sprintf("char-prep-%d", i),
					Title:       fmt.Sprintf("Title Prep %d", i),
				})
			}

			svc, err := contest.NewService(
				charRepo,
				contestRepo, contesttest.WithStubs(),
				contest.WithNowFunc(func() time.Time { return now }),
				contest.WithTransactionProvider(txtest.Passthrough{}),
			)
			if err != nil {
				t.Fatalf("NewService failed: %v", err)
			}

			res, err := svc.SettleContest(ctx, false)
			if err != nil {
				t.Fatalf("SettleContest failed: %v", err)
			}

			if !res.Postponed {
				t.Fatalf("expected postponed result")
			}
			if res.PrizesDistributed {
				t.Errorf("expected no prizes distributed")
			}
			if !res.ExtendedUntil.Equal(expectedNewEndTime) {
				t.Errorf("res.ExtendedUntil = %v, want %v", res.ExtendedUntil, expectedNewEndTime)
			}
			if !res.NextRoundEndTime.Equal(expectedNewEndTime) {
				t.Errorf("res.NextRoundEndTime = %v, want %v", res.NextRoundEndTime, expectedNewEndTime)
			}

			// Verify DB state
			r1, _ := contestRepo.GetRoundByNumber(ctx, 1)
			if r1.Status != contest.StatusActive {
				t.Errorf("r1.Status = %s, want active", r1.Status)
			}
			if !r1.EndTime.Equal(expectedNewEndTime) {
				t.Errorf("r1.EndTime = %v, want %v", r1.EndTime, expectedNewEndTime)
			}

			r2, _ := contestRepo.GetRoundByNumber(ctx, 2)
			if r2.Status != contest.StatusPreparing {
				t.Errorf("r2.Status = %s, want preparing", r2.Status)
			}
			if !r2.EndTime.Equal(expectedNewEndTime) {
				t.Errorf("r2.EndTime = %v, want %v", r2.EndTime, expectedNewEndTime)
			}

			// Verify entries preserved in both rounds
			r1Entries, _ := contestRepo.ListEntriesByRound(ctx, 1)
			if len(r1Entries) != 3 {
				t.Errorf("expected 3 entries preserved in round 1, got %d", len(r1Entries))
			}
			r2Entries, _ := contestRepo.ListEntriesByRound(ctx, 2)
			if len(r2Entries) != 2 {
				t.Errorf("expected 2 entries preserved in round 2, got %d", len(r2Entries))
			}
		})
	}
}

func TestEnterContest_SchedulingFailure_CommittedEntryReturnedWithErrScheduleFailed(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	contestRepo := newMockContestRepo()
	sched := &mockScheduler{
		scheduleErr: errors.New("queue unavailable"),
	}

	now := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	svc, err := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithServiceScheduler(sched),
		contest.WithNowFunc(func() time.Time { return now }),
		contest.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	charRepo.Update(ctx, corecharacter.Character{ID: "char-fail-1", Name: "PlayerFail"})
	photo, pErr := svc.CaptureScreenshot(ctx, "char-fail-1", contest.ScreenshotCapture{Title: "town"})
	if pErr != nil {
		t.Fatalf("CaptureScreenshot failed: %v", pErr)
	}

	entry, err := svc.EnterContest(ctx, "char-fail-1", photo.ID, "TitleFail")
	if err == nil {
		t.Fatal("expected error from EnterContest when scheduler fails, got nil")
	}
	if !errors.Is(err, contest.ErrScheduleFailed) {
		t.Fatalf("expected ErrScheduleFailed, got %v", err)
	}
	if entry.ID == "" {
		t.Fatal("expected entry to be non-empty and committed to SQL, got empty entry")
	}

	// Verify the entry row actually exists in SQL repository
	savedEntry, findErr := contestRepo.FindEntryByRoundAndCharacter(ctx, entry.Round, "char-fail-1")
	if findErr != nil {
		t.Fatalf("expected entry to be found in SQL, got: %v", findErr)
	}
	if savedEntry.ID != entry.ID {
		t.Errorf("saved entry ID = %q, want %q", savedEntry.ID, entry.ID)
	}

	// Verify retry indicates entry is already registered in SQL (no double entry possible)
	_, retryErr := svc.EnterContest(ctx, "char-fail-1", photo.ID, "AnotherTitle")
	if !errors.Is(retryErr, contest.ErrAlreadyEntered) {
		t.Fatalf("expected ErrAlreadyEntered on retry, got: %v", retryErr)
	}

	// Recover scheduler and verify ReconcileSettlementSchedule repairs the missing schedule
	sched.scheduleErr = nil
	if err := svc.ReconcileSettlementSchedule(ctx); err != nil {
		t.Fatalf("ReconcileSettlementSchedule failed: %v", err)
	}
	if len(sched.scheduledActions) != 1 {
		t.Fatalf("expected 1 scheduled action after reconciliation, got %d", len(sched.scheduledActions))
	}
	expectedID := contest.SettlementActionID(entry.Round, contestRepo.rounds[entry.Round].EndTime)
	if !strings.HasPrefix(sched.scheduledActions[0].ID, expectedID) {
		t.Errorf("scheduled action ID = %q, want prefix %q", sched.scheduledActions[0].ID, expectedID)
	}
}

func TestReconcileSettlementSchedule_StorageErrorsPropagated(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	sched := &mockScheduler{}

	// Case 1: GetActiveRound returns storage error
	dbErr := errors.New("database connection refused")
	contestRepo1 := newMockContestRepo()
	contestRepo1.getActiveErr = dbErr

	svc1, _ := contest.NewService(charRepo, contestRepo1, contesttest.WithStubs(), contest.WithServiceScheduler(sched), contest.WithTransactionProvider(txtest.Passthrough{}))
	err1 := svc1.ReconcileSettlementSchedule(ctx)
	if err1 == nil {
		t.Fatal("expected storage error from ReconcileSettlementSchedule, got nil")
	}
	if !strings.Contains(err1.Error(), dbErr.Error()) {
		t.Fatalf("expected dbErr in output, got: %v", err1)
	}

	// Case 2: Active round is ErrContestNotFound, but EnsurePreparingRound hits storage error
	contestRepo2 := newMockContestRepo()
	contestRepo2.getPreparingErr = dbErr
	svc2, _ := contest.NewService(charRepo, contestRepo2, contesttest.WithStubs(), contest.WithServiceScheduler(sched), contest.WithTransactionProvider(txtest.Passthrough{}))
	err2 := svc2.ReconcileSettlementSchedule(ctx)
	if err2 == nil {
		t.Fatal("expected storage error when preparing round read fails, got nil")
	}
	if !strings.Contains(err2.Error(), dbErr.Error()) {
		t.Fatalf("expected dbErr in output, got: %v", err2)
	}
}

func TestReconcileSettlementSchedule_Success_ActiveRound(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	contestRepo := newMockContestRepo()
	sched := &mockScheduler{}

	now := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	activeEnd := now.Add(5 * 24 * time.Hour)
	contestRepo.rounds[2] = contest.ContestRound{
		Round:     2,
		Status:    contest.StatusActive,
		StartTime: now.Add(-5 * 24 * time.Hour),
		EndTime:   activeEnd,
	}

	svc, _ := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithServiceScheduler(sched),
		contest.WithNowFunc(func() time.Time { return now }),
		contest.WithTransactionProvider(txtest.Passthrough{}),
	)

	if err := svc.ReconcileSettlementSchedule(ctx); err != nil {
		t.Fatalf("ReconcileSettlementSchedule failed: %v", err)
	}
	if len(sched.scheduledActions) != 1 {
		t.Fatalf("expected 1 scheduled action, got %d", len(sched.scheduledActions))
	}
	action := sched.scheduledActions[0]
	if !strings.HasPrefix(action.ID, contest.SettlementActionID(2, activeEnd)) {
		t.Errorf("scheduled ID = %q, want prefix %q", action.ID, contest.SettlementActionID(2, activeEnd))
	}
	if action.ActorID != contest.ContestSettlementActorID {
		t.Errorf("actor ID = %q, want %q", action.ActorID, contest.ContestSettlementActorID)
	}
}

func TestReconcileSettlementSchedule_Success_PreparingRound(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	contestRepo := newMockContestRepo()
	sched := &mockScheduler{}

	now := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	prepEnd := now.Add(10 * 24 * time.Hour)
	contestRepo.rounds[1] = contest.ContestRound{
		Round:     1,
		Status:    contest.StatusPreparing,
		StartTime: now,
		EndTime:   prepEnd,
	}

	svc, _ := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithServiceScheduler(sched),
		contest.WithNowFunc(func() time.Time { return now }),
		contest.WithTransactionProvider(txtest.Passthrough{}),
	)

	if err := svc.ReconcileSettlementSchedule(ctx); err != nil {
		t.Fatalf("ReconcileSettlementSchedule failed: %v", err)
	}
	if len(sched.scheduledActions) != 1 {
		t.Fatalf("expected 1 scheduled action, got %d", len(sched.scheduledActions))
	}
	action := sched.scheduledActions[0]
	if !strings.HasPrefix(action.ID, contest.SettlementActionID(1, prepEnd)) {
		t.Errorf("scheduled ID = %q, want prefix %q", action.ID, contest.SettlementActionID(1, prepEnd))
	}
	if action.ActorID != contest.ContestSettlementActorID {
		t.Errorf("actor ID = %q, want %q", action.ActorID, contest.ContestSettlementActorID)
	}
}

func TestEnterContest_ContextCanceledAfterCommit_ReturnsEntryWithErrScheduleFailed(t *testing.T) {
	charRepo := newMockCharRepo()
	contestRepo := newMockContestRepo()

	now := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	prepEnd := now.Add(10 * 24 * time.Hour)
	contestRepo.rounds[1] = contest.ContestRound{
		Round:     1,
		Status:    contest.StatusPreparing,
		StartTime: now,
		EndTime:   prepEnd,
	}

	charRepo.characters["char-cancel"] = corecharacter.Character{
		ID:   "char-cancel",
		Name: "CancelHero",
	}

	photo := contest.Photo{
		ID:          "photo-cancel",
		CharacterID: "char-cancel",
		Capture:     contest.ScreenshotCapture{Title: "ValidTitle"},
		CreatedAt:   now,
	}
	contestRepo.photos[photo.ID] = photo

	// Scheduler that cancels context before scheduling, simulating post-commit client disconnect
	ctx, cancel := context.WithCancel(context.Background())
	sched := &mockScheduler{
		scheduleErr: context.Canceled,
	}
	cancel() // cancel immediately

	svc, _ := contest.NewService(
		charRepo,
		contestRepo, contesttest.WithStubs(),
		contest.WithServiceScheduler(sched),
		contest.WithNowFunc(func() time.Time { return now }),
		contest.WithTransactionProvider(txtest.Passthrough{}),
	)

	entry, err := svc.EnterContest(ctx, "char-cancel", photo.ID, "CanceledEntry")
	if err == nil {
		t.Fatal("expected ErrScheduleFailed when context is canceled, got nil")
	}
	if !errors.Is(err, contest.ErrScheduleFailed) {
		t.Fatalf("expected ErrScheduleFailed, got %v", err)
	}
	if entry.ID == "" {
		t.Fatal("expected committed entry to be returned, got empty entry")
	}

	// Verify entry actually committed to repository
	saved, findErr := contestRepo.FindEntryByRoundAndCharacter(context.Background(), entry.Round, "char-cancel")
	if findErr != nil {
		t.Fatalf("entry was not committed to SQL: %v", findErr)
	}
	if saved.ID != entry.ID {
		t.Errorf("saved entry ID = %q, want %q", saved.ID, entry.ID)
	}
}

// A settled round's leftover action can only share the current end time after a forced
// settlement within the same second. Its delivery leaves the current round to the next tick.
func TestReconcileSettlementSchedule_SettledRoundActionSharingEndTime(t *testing.T) {
	ctx := context.Background()
	end := time.Date(2026, 10, 11, 12, 0, 0, 0, time.UTC)
	repo := newMockContestRepo()
	repo.rounds[1] = contest.ContestRound{Round: 1, Status: contest.StatusSettled, EndTime: end}
	repo.rounds[2] = contest.ContestRound{Round: 2, Status: contest.StatusPreparing, EndTime: end}
	stale := core_scheduling.ScheduledAction{
		ID:         contest.SettlementActionID(1, end) + ":stale",
		ActionType: contest.ActionTypeContestSettlement,
		ActorID:    contest.ContestSettlementActorID,
		ExecuteAt:  end,
		State:      core_scheduling.StateProcessing,
	}
	sched := &mockScheduler{pendingActions: []core_scheduling.ScheduledAction{stale}}
	svc, err := contest.NewService(newMockCharRepo(), repo, contesttest.WithStubs(), contest.WithServiceScheduler(sched), contest.WithNowFunc(func() time.Time { return end }), contest.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	handler := testutil.Must(contest.NewContestSettlementHandler(svc))

	if err := handler.Handle(ctx, stale); err != nil {
		t.Fatal(err)
	}
	if got := repo.rounds[2]; got.Status != contest.StatusPreparing || !got.EndTime.Equal(end) || len(sched.scheduledActions) != 0 {
		t.Fatalf("stale delivery changed round 2 or scheduled: %+v %+v", got, sched.scheduledActions)
	}
	if err := handler.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	extended := repo.rounds[2].EndTime
	if !extended.After(end) {
		t.Fatalf("round 2 ended without a settlement: %+v", repo.rounds[2])
	}
	if len(sched.scheduledActions) != 1 || !strings.HasPrefix(sched.scheduledActions[0].ID, contest.SettlementActionID(2, extended)+":") {
		t.Fatalf("round 2 was not reserved: %+v", sched.scheduledActions)
	}
}

func TestGetOverviewReadsWithoutWritingAndPropagatesReadErrors(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	newSvc := func(t *testing.T, repo *mockContestRepo, sched *mockScheduler) *contest.Service {
		svc, err := contest.NewService(newMockCharRepo(), repo, contesttest.WithStubs(), contest.WithServiceScheduler(sched),
			contest.WithNowFunc(func() time.Time { return now }), contest.WithTransactionProvider(txtest.Passthrough{}))
		if err != nil {
			t.Fatal(err)
		}
		return svc
	}

	// No rounds at all: the overview is empty and nothing is created or scheduled.
	repo, sched := newMockContestRepo(), &mockScheduler{}
	overview, err := newSvc(t, repo, sched).GetOverview(ctx)
	if err != nil || overview.ActiveRound != nil || overview.PreparingRound != nil || len(repo.rounds) != 0 || len(sched.scheduledActions) != 0 {
		t.Fatalf("read wrote or failed: %+v %v rounds=%d scheduled=%d", overview, err, len(repo.rounds), len(sched.scheduledActions))
	}

	storage := errors.New("storage down")
	for name, inject := range map[string]func(*mockContestRepo){
		"active round":    func(r *mockContestRepo) { r.getActiveErr = storage },
		"active entries":  func(r *mockContestRepo) { r.listEntriesByRoundErrByRound = map[int]error{1: storage} },
		"preparing round": func(r *mockContestRepo) { r.getPreparingErr = storage },
	} {
		repo := newMockContestRepo()
		repo.rounds[1] = contest.ContestRound{Round: 1, Status: contest.StatusActive, EndTime: now.Add(time.Hour)}
		inject(repo)
		if _, err := newSvc(t, repo, &mockScheduler{}).GetOverview(ctx); !errors.Is(err, storage) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestPastResultsCarryCommentsOrFail(t *testing.T) {
	ctx, repo := context.Background(), newMockContestRepo()
	svc, err := contest.NewService(newMockCharRepo(), repo, contesttest.WithStubs(), contest.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	repo.rounds[1] = contest.ContestRound{Round: 1, Status: contest.StatusSettled}
	repo.entries["e1"] = contest.ContestEntry{ID: "e1", Round: 1}
	repo.votes["v1"] = contest.ContestVote{ID: "v1", Round: 1, EntryID: "e1", VoterCharacterName: "勇者", Comment: "すてき"}
	repo.votes["v2"] = contest.ContestVote{ID: "v2", Round: 1, EntryID: "e1", VoterCharacterName: "賢者"}

	_, entries, err := svc.GetPastResults(ctx)
	if err != nil || len(entries) != 1 || len(entries[0].Comments) != 1 || entries[0].Comments[0] != "勇者: すてき" {
		t.Fatalf("past results: %+v, %v", entries, err)
	}
	repo.listVotesErr = errors.New("votes unavailable")
	if _, _, err := svc.GetPastResults(ctx); !errors.Is(err, repo.listVotesErr) {
		t.Fatalf("hidden vote read failure: %v", err)
	}
}

type recordedRoundTransition struct {
	round          int
	expectedStatus string
	newStatus      string
}

type recordingTransitionContestRepo struct {
	*mockContestRepo
	transitions []recordedRoundTransition
	savedRounds []int
}

func (r *recordingTransitionContestRepo) SaveRound(ctx context.Context, round contest.ContestRound) error {
	r.savedRounds = append(r.savedRounds, round.Round)
	return r.mockContestRepo.SaveRound(ctx, round)
}

func (r *recordingTransitionContestRepo) TransitionRound(ctx context.Context, round contest.ContestRound, expectedStatus string) error {
	r.transitions = append(r.transitions, recordedRoundTransition{
		round:          round.Round,
		expectedStatus: expectedStatus,
		newStatus:      round.Status,
	})
	return r.mockContestRepo.TransitionRound(ctx, round, expectedStatus)
}

func TestSettleContest_UsesExpectedStatusForExistingRoundTransitions(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)

	addEntries := func(repo *mockContestRepo, charRepo *mockCharRepo, round, count int) {
		for i := 0; i < count; i++ {
			cid := fmt.Sprintf("char-r%d-%d", round, i)
			charRepo.characters[cid] = corecharacter.Character{ID: cid, Name: cid}
			repo.entries[fmt.Sprintf("entry-r%d-%d", round, i)] = contest.ContestEntry{
				ID:            fmt.Sprintf("entry-r%d-%d", round, i),
				Round:         round,
				CharacterID:   cid,
				CharacterName: cid,
				Title:         fmt.Sprintf("title-%d-%d", round, i),
				Votes:         count - i,
				CreatedAt:     now.Add(time.Duration(i) * time.Minute),
			}
		}
	}

	t.Run("settle active and promote preparing", func(t *testing.T) {
		base := newMockContestRepo()
		charRepo := newMockCharRepo()
		base.rounds[1] = contest.ContestRound{Round: 1, Status: contest.StatusActive, StartTime: now.Add(-10 * 24 * time.Hour), EndTime: now.Add(-time.Hour)}
		base.rounds[2] = contest.ContestRound{Round: 2, Status: contest.StatusPreparing, StartTime: now.Add(-time.Hour), EndTime: now.Add(9 * 24 * time.Hour)}
		addEntries(base, charRepo, 1, contest.MinEntriesForContest)
		addEntries(base, charRepo, 2, contest.MinEntriesForContest)

		rec := &recordingTransitionContestRepo{mockContestRepo: base}
		svc, err := contest.NewService(
			charRepo,
			rec, contesttest.WithStubs(),
			contest.WithPrizeDelivery(&mockPrizes{}),
			contest.WithNowFunc(func() time.Time { return now }),
			contest.WithTransactionProvider(txtest.Passthrough{}),
		)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := svc.SettleContest(ctx, false); err != nil {
			t.Fatalf("SettleContest failed: %v", err)
		}

		want := []recordedRoundTransition{
			{round: 1, expectedStatus: contest.StatusActive, newStatus: contest.StatusSettled},
			{round: 2, expectedStatus: contest.StatusPreparing, newStatus: contest.StatusActive},
		}
		if len(rec.transitions) != len(want) {
			t.Fatalf("transitions = %+v, want %+v", rec.transitions, want)
		}
		for i := range want {
			if rec.transitions[i] != want[i] {
				t.Fatalf("transition[%d] = %+v, want %+v", i, rec.transitions[i], want[i])
			}
		}
		if len(rec.savedRounds) != 1 || rec.savedRounds[0] != 3 {
			t.Fatalf("savedRounds = %v, want [3] (only newly created preparing round)", rec.savedRounds)
		}
	})

	t.Run("postpone active and preparing keeps originally read statuses", func(t *testing.T) {
		base := newMockContestRepo()
		charRepo := newMockCharRepo()
		base.rounds[1] = contest.ContestRound{Round: 1, Status: contest.StatusActive, StartTime: now.Add(-10 * 24 * time.Hour), EndTime: now.Add(-time.Hour)}
		base.rounds[2] = contest.ContestRound{Round: 2, Status: contest.StatusPreparing, StartTime: now.Add(-time.Hour), EndTime: now.Add(9 * 24 * time.Hour)}
		addEntries(base, charRepo, 1, 2)
		addEntries(base, charRepo, 2, 1)

		rec := &recordingTransitionContestRepo{mockContestRepo: base}
		svc, err := contest.NewService(
			charRepo,
			rec, contesttest.WithStubs(),
			contest.WithNowFunc(func() time.Time { return now }),
			contest.WithTransactionProvider(txtest.Passthrough{}),
		)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := svc.SettleContest(ctx, false); err != nil {
			t.Fatalf("SettleContest failed: %v", err)
		}

		want := []recordedRoundTransition{
			{round: 1, expectedStatus: contest.StatusActive, newStatus: contest.StatusActive},
			{round: 2, expectedStatus: contest.StatusPreparing, newStatus: contest.StatusPreparing},
		}
		if len(rec.transitions) != len(want) {
			t.Fatalf("transitions = %+v, want %+v", rec.transitions, want)
		}
		for i := range want {
			if rec.transitions[i] != want[i] {
				t.Fatalf("transition[%d] = %+v, want %+v", i, rec.transitions[i], want[i])
			}
		}
		if len(rec.savedRounds) != 0 {
			t.Fatalf("savedRounds = %v, want empty for postponement", rec.savedRounds)
		}
	})
}

func TestReconcileSettlementSchedule_CachedMissingReservationReloadsSQL(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	end1 := now.Add(time.Hour)
	end2 := now.Add(2 * time.Hour)

	baseRepo := newMockContestRepo()
	baseRepo.rounds[1] = contest.ContestRound{
		Round:     1,
		Status:    contest.StatusActive,
		StartTime: now.Add(-time.Hour),
		EndTime:   end1,
	}
	repo := &countingContestRepo{mockContestRepo: baseRepo}
	sched := &mockScheduler{}

	svc, err := contest.NewService(
		newMockCharRepo(),
		repo, contesttest.WithStubs(),
		contest.WithServiceScheduler(sched),
		contest.WithNowFunc(func() time.Time { return now }),
		contest.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatal(err)
	}
	handler := testutil.Must(contest.NewContestSettlementHandler(svc))

	// Warm the cache for round 1 (ending at end1).
	if err := handler.Reconcile(ctx); err != nil {
		t.Fatalf("initial Reconcile failed: %v", err)
	}
	if got := repo.sqlReadCalls.Load(); got != 1 {
		t.Fatalf("initial sqlReadCalls = %d, want 1", got)
	}
	if len(sched.scheduledActions) != 1 || !strings.HasPrefix(sched.scheduledActions[0].ID, contest.SettlementActionID(1, end1)+":") {
		t.Fatalf("initial scheduled actions = %+v, want round 1", sched.scheduledActions)
	}

	// A matching StateProcessing reservation also keeps SQL skipped without requeuing.
	sched.scheduledActions = nil
	sched.pendingActions = []core_scheduling.ScheduledAction{{
		ID:         contest.SettlementActionID(1, end1) + ":processing",
		ActionType: contest.ActionTypeContestSettlement,
		ActorID:    contest.ContestSettlementActorID,
		ExecuteAt:  end1,
		State:      core_scheduling.StateProcessing,
	}}
	if err := handler.Reconcile(ctx); err != nil {
		t.Fatalf("processing steady-state Reconcile failed: %v", err)
	}
	if got := repo.sqlReadCalls.Load(); got != 1 {
		t.Fatalf("processing steady-state hit SQL: sqlReadCalls = %d, want 1", got)
	}
	if len(sched.scheduledActions) != 0 || len(sched.requeued) != 0 {
		t.Fatalf("processing steady-state mutated queue: scheduled=%+v requeued=%+v", sched.scheduledActions, sched.requeued)
	}

	// Simulate an external peer settling round 1 early and advancing SQL to round 2
	// while round 1's Valkey reservation is finalized/removed before end1 passes.
	baseRepo.rounds[1] = contest.ContestRound{
		Round:     1,
		Status:    contest.StatusSettled,
		StartTime: now.Add(-time.Hour),
		EndTime:   end1,
	}
	baseRepo.rounds[2] = contest.ContestRound{
		Round:     2,
		Status:    contest.StatusActive,
		StartTime: now,
		EndTime:   end2,
	}
	sched.pendingActions = nil

	if err := handler.Reconcile(ctx); err != nil {
		t.Fatalf("reload Reconcile failed: %v", err)
	}
	if got := repo.sqlReadCalls.Load(); got != 2 {
		t.Fatalf("reload sqlReadCalls = %d, want 2", got)
	}
	if len(sched.scheduledActions) != 1 {
		t.Fatalf("expected 1 scheduled action after reload, got %+v", sched.scheduledActions)
	}
	if got := sched.scheduledActions[0]; !strings.HasPrefix(got.ID, contest.SettlementActionID(2, end2)+":") || !got.ExecuteAt.Equal(end2) {
		t.Fatalf("scheduled action = %+v, want round 2 ending at %v", got, end2)
	}

	// Subsequent steady-state tick uses the refreshed round 2 cache without hitting SQL.
	if err := handler.Reconcile(ctx); err != nil {
		t.Fatalf("post-reload steady-state Reconcile failed: %v", err)
	}
	if got := repo.sqlReadCalls.Load(); got != 2 {
		t.Fatalf("post-reload steady-state hit SQL: sqlReadCalls = %d, want 2", got)
	}
}

func TestReconcileSettlementSchedule_CachedFastPathRequeuesOverdueAndDefersCacheOnError(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	end1 := now.Add(time.Hour)
	overdueTime := now.Add(-10 * time.Minute)

	baseRepo := newMockContestRepo()
	baseRepo.rounds[1] = contest.ContestRound{
		Round:     1,
		Status:    contest.StatusActive,
		StartTime: now.Add(-time.Hour),
		EndTime:   end1,
	}
	repo := &countingContestRepo{mockContestRepo: baseRepo}
	sched := &mockScheduler{scheduleErr: errors.New("valkey write failed")}

	svc, err := contest.NewService(
		newMockCharRepo(),
		repo, contesttest.WithStubs(),
		contest.WithServiceScheduler(sched),
		contest.WithNowFunc(func() time.Time { return now }),
		contest.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatal(err)
	}
	handler := testutil.Must(contest.NewContestSettlementHandler(svc))

	// Failed Reserve must not populate the cache.
	if err := handler.Reconcile(ctx); !errors.Is(err, contest.ErrScheduleFailed) {
		t.Fatalf("expected ErrScheduleFailed, got %v", err)
	}
	sched.scheduleErr = nil
	if err := handler.Reconcile(ctx); err != nil {
		t.Fatalf("retry Reconcile failed: %v", err)
	}
	if got := repo.sqlReadCalls.Load(); got != 2 {
		t.Fatalf("retry sqlReadCalls = %d, want 2 (cache must not be set on failed Reserve)", got)
	}

	// Steady-state fast path requeues overdue Pending settlement actions while skipping SQL.
	overdue := core_scheduling.ScheduledAction{
		ID:         contest.SettlementActionID(1, overdueTime) + ":overdue",
		ActionType: contest.ActionTypeContestSettlement,
		ActorID:    contest.ContestSettlementActorID,
		ExecuteAt:  overdueTime,
		State:      core_scheduling.StatePending,
	}
	current := core_scheduling.ScheduledAction{
		ID:         contest.SettlementActionID(1, end1) + ":processing",
		ActionType: contest.ActionTypeContestSettlement,
		ActorID:    contest.ContestSettlementActorID,
		ExecuteAt:  end1,
		State:      core_scheduling.StateProcessing,
	}
	sched.scheduledActions = nil
	sched.requeued = nil
	sched.pendingActions = []core_scheduling.ScheduledAction{current, overdue}

	if err := handler.Reconcile(ctx); err != nil {
		t.Fatalf("steady-state Reconcile with overdue action failed: %v", err)
	}
	if got := repo.sqlReadCalls.Load(); got != 2 {
		t.Fatalf("steady-state hit SQL: sqlReadCalls = %d, want 2", got)
	}
	if len(sched.requeued) != 1 || sched.requeued[0].ID != overdue.ID {
		t.Fatalf("requeued = %+v, want [%s]", sched.requeued, overdue.ID)
	}
}

func TestSettleContest_NotReadyReconcilesSchedule(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	activeEnd := now.Add(5 * 24 * time.Hour)

	t.Run("reconciles missing reservation and returns ErrContestNotReadyToSettle", func(t *testing.T) {
		charRepo := newMockCharRepo()
		contestRepo := newMockContestRepo()
		contestRepo.rounds[2] = contest.ContestRound{
			Round:     2,
			Status:    contest.StatusActive,
			StartTime: now.Add(-5 * 24 * time.Hour),
			EndTime:   activeEnd,
		}
		sched := &mockScheduler{}
		svc, _ := contest.NewService(
			charRepo,
			contestRepo, contesttest.WithStubs(),
			contest.WithServiceScheduler(sched),
			contest.WithNowFunc(func() time.Time { return now }),
			contest.WithTransactionProvider(txtest.Passthrough{}),
		)

		result, err := svc.SettleContest(ctx, false)
		if !errors.Is(err, contest.ErrContestNotReadyToSettle) {
			t.Fatalf("SettleContest = %v, want ErrContestNotReadyToSettle", err)
		}
		if result.Round != 0 {
			t.Errorf("result.Round = %d, want 0", result.Round)
		}
		if len(sched.scheduledActions) != 1 {
			t.Fatalf("expected 1 reconciled schedule action, got %d", len(sched.scheduledActions))
		}
	})

	t.Run("propagates reconciliation failure", func(t *testing.T) {
		charRepo := newMockCharRepo()
		contestRepo := newMockContestRepo()
		contestRepo.rounds[2] = contest.ContestRound{
			Round:     2,
			Status:    contest.StatusActive,
			StartTime: now.Add(-5 * 24 * time.Hour),
			EndTime:   activeEnd,
		}
		sched := &mockScheduler{scheduleErr: errors.New("queue unavailable")}
		svc, _ := contest.NewService(
			charRepo,
			contestRepo, contesttest.WithStubs(),
			contest.WithServiceScheduler(sched),
			contest.WithNowFunc(func() time.Time { return now }),
			contest.WithTransactionProvider(txtest.Passthrough{}),
		)

		result, err := svc.SettleContest(ctx, false)
		if !errors.Is(err, contest.ErrScheduleFailed) {
			t.Fatalf("SettleContest = %v, want ErrScheduleFailed", err)
		}
		if result.Round != 0 {
			t.Errorf("result.Round = %d, want 0", result.Round)
		}
	})
}

type lockOrderContestRepo struct {
	*mockContestRepo
	mu    sync.Mutex
	locks []string
}

func (r *lockOrderContestRepo) recordLock(name string) {
	r.mu.Lock()
	r.locks = append(r.locks, name)
	r.mu.Unlock()
}

func (r *lockOrderContestRepo) GetActiveRoundForUpdate(ctx context.Context) (contest.ContestRound, error) {
	r.recordLock("active")
	return r.mockContestRepo.GetActiveRoundForUpdate(ctx)
}

func (r *lockOrderContestRepo) GetPreparingRoundForUpdate(ctx context.Context) (contest.ContestRound, error) {
	r.recordLock("preparing")
	return r.mockContestRepo.GetPreparingRoundForUpdate(ctx)
}

func (r *lockOrderContestRepo) FindEntryByIDForUpdate(ctx context.Context, id string) (contest.ContestEntry, error) {
	r.recordLock("entry")
	return r.mockContestRepo.FindEntryByIDForUpdate(ctx, id)
}

func TestContest_LockOrder(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)

	t.Run("EnterContest locks active round before preparing round", func(t *testing.T) {
		charRepo := newMockCharRepo()
		charRepo.characters["c1"] = corecharacter.Character{ID: "c1", Name: "Alice"}
		base := newMockContestRepo()
		base.rounds[1] = contest.ContestRound{Round: 1, Status: contest.StatusActive, StartTime: now.Add(-time.Hour), EndTime: now.Add(time.Hour)}
		base.rounds[2] = contest.ContestRound{Round: 2, Status: contest.StatusPreparing, StartTime: now.Add(time.Hour), EndTime: now.Add(2 * time.Hour)}
		base.photos["p1"] = contest.Photo{ID: "p1", CharacterID: "c1", Capture: contest.ScreenshotCapture{Title: "Snap"}}
		spy := &lockOrderContestRepo{mockContestRepo: base}

		svc, err := contest.NewService(charRepo, spy, contesttest.WithStubs(), contest.WithTransactionProvider(txtest.Passthrough{}), contest.WithNowFunc(func() time.Time { return now }))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.EnterContest(ctx, "c1", "p1", "Sunset"); err != nil {
			t.Fatalf("EnterContest failed: %v", err)
		}
		want := []string{"active", "preparing"}
		if !slices.Equal(spy.locks, want) {
			t.Fatalf("EnterContest lock order = %v, want %v", spy.locks, want)
		}
	})

	t.Run("Vote locks active round before entry", func(t *testing.T) {
		charRepo := newMockCharRepo()
		charRepo.characters["v1"] = corecharacter.Character{ID: "v1", Name: "Bob"}
		base := newMockContestRepo()
		base.rounds[1] = contest.ContestRound{Round: 1, Status: contest.StatusActive, StartTime: now.Add(-time.Hour), EndTime: now.Add(time.Hour)}
		base.entries["e1"] = contest.ContestEntry{ID: "e1", Round: 1, CharacterID: "c1", CharacterName: "Alice", Title: "Sunset"}
		spy := &lockOrderContestRepo{mockContestRepo: base}

		svc, err := contest.NewService(charRepo, spy, contesttest.WithStubs(), contest.WithTransactionProvider(txtest.Passthrough{}), contest.WithNowFunc(func() time.Time { return now }))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Vote(ctx, "v1", "e1", "Nice"); err != nil {
			t.Fatalf("Vote failed: %v", err)
		}
		want := []string{"active", "entry"}
		if !slices.Equal(spy.locks, want) {
			t.Fatalf("Vote lock order = %v, want %v", spy.locks, want)
		}
	})
}
