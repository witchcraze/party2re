package party

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

type mockAdmissionTimer struct {
	timer.Service
	tryLockErr error
}

func (m *mockAdmissionTimer) TryLock(ctx context.Context, category, targetID string, duration time.Duration) (bool, error) {
	if m.tryLockErr != nil {
		return false, m.tryLockErr
	}
	return m.Service.TryLock(ctx, category, targetID, duration)
}

func (m *mockAdmissionTimer) TryLockWithToken(ctx context.Context, category, targetID, token string, duration time.Duration) (bool, error) {
	if m.tryLockErr != nil {
		return false, m.tryLockErr
	}
	return m.Service.TryLockWithToken(ctx, category, targetID, token, duration)
}

func createReadyPartyWithStage(
	ctx context.Context,
	t *testing.T,
	svc *Service,
	charRepo *mockCharacterRepository,
	stageID string,
	leader corecharacter.Character,
	members ...corecharacter.Character,
) string {
	t.Helper()

	charRepo.chars[leader.ID] = leader
	for _, m := range members {
		charRepo.chars[m.ID] = m
	}

	pDetail, err := svc.CreateParty(ctx, leader.ID, CreatePartyRequest{
		Speed:      18,
		Name:       "TestParty_" + id.New()[:8],
		StageID:    stageID,
		MaxMembers: 1 + len(members),
	})
	if err != nil {
		t.Fatalf("CreateParty failed: %v", err)
	}

	for _, m := range members {
		_, err := svc.JoinParty(ctx, pDetail.Party.ID, m.ID, "")
		if err != nil {
			t.Fatalf("JoinParty failed for %s: %v", m.ID, err)
		}
	}

	return pDetail.Party.ID
}

func TestPartyCreation_DailyOnceLock_Lifecycle(t *testing.T) {
	ctx := context.Background()
	timerSvc := timertest.NewMemoryService()
	quota := timer.NewOnceQuota(timerSvc)
	svc, _, charRepo := setupPartyAdventureTestService(t, WithOnceQuota(quota))

	leader, err := corecharacter.NewWithOptions("LeadChar", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	leader.Level = 99
	leader.Stats.HP = 500
	leader.Stats.MaxHP = 500

	member, err := corecharacter.NewWithOptions("MembChar", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	member.Level = 99
	member.Stats.HP = 500
	member.Stats.MaxHP = 500

	// 1. 初回作成成功: Leader creates party for stage-26
	// Lock MUST be consumed immediately upon creation (parity with lib/quest.cgi:596-600 $m{once}=1)
	partyID := createReadyPartyWithStage(ctx, t, svc, charRepo, "stage-26", leader, member)

	leaderLocked, err := timerSvc.IsLocked(ctx, timer.CategoryDungeonOnce, leader.ID)
	if err != nil || !leaderLocked {
		t.Fatalf("expected leader to be locked immediately after CreateParty, locked=%v, err=%v", leaderLocked, err)
	}

	// 2. 参加者のみの場合: Non-leader member must NOT be locked
	memberLocked, err := timerSvc.IsLocked(ctx, timer.CategoryDungeonOnce, member.ID)
	if err != nil || memberLocked {
		t.Fatalf("expected member NOT to be locked, locked=%v, err=%v", memberLocked, err)
	}

	// 3. 離脱後の再作成拒否: Leaving before starting does NOT reset once quota
	for _, c := range []corecharacter.Character{leader, member} {
		if _, err := svc.LeaveParty(ctx, partyID, c.ID); err != nil {
			t.Fatalf("LeaveParty failed: %v", err)
		}
	}

	_, err = svc.CreateParty(ctx, leader.ID, CreatePartyRequest{
		Speed:   18,
		Name:    "RetryParty",
		StageID: "stage-26",
	})
	if !errors.Is(err, timer.ErrOnceQuotaUsed) || err != timer.ErrOnceQuotaUsed {
		t.Fatalf("expected plain timer.ErrOnceQuotaUsed on re-create by leader after disband, got: %v", err)
	}

	// Member CAN create a party for stage-26
	memberPartyID := createReadyPartyWithStage(ctx, t, svc, charRepo, "stage-26", member)
	if memberPartyID == "" {
		t.Fatal("expected member party creation on stage-26 to succeed")
	}

	// 4. 起床後許可: Simulating wake reset at Home (ReleaseLockWithClaim)
	if err := timerSvc.ReleaseLock(ctx, timer.CategoryDungeonOnce, leader.ID); err != nil {
		t.Fatal(err)
	}

	// Leader can now create party for stage-26 again
	_, _ = svc.LeaveParty(ctx, memberPartyID, member.ID)
	if newPartyID := createReadyPartyWithStage(ctx, t, svc, charRepo, "stage-26", leader); newPartyID == "" {
		t.Fatal("expected leader party creation to succeed after lock release")
	}

}

func TestPartyCreation_DailyOnceLock_CreationFailureCompensated(t *testing.T) {
	ctx := context.Background()
	timerSvc := timertest.NewMemoryService()
	svc, partyRepo, charRepo := setupPartyAdventureTestService(t, WithOnceQuota(timer.NewOnceQuota(timerSvc)))

	leader, err := corecharacter.NewWithOptions("FailChar", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	leader.Level = 99
	leader.Stats.HP = 500
	leader.Stats.MaxHP = 500
	charRepo.chars[leader.ID] = leader

	// Inject database failure into SaveParty
	injectedErr := errors.New("db save party connection reset")
	partyRepo.savePartyErr = injectedErr

	_, err = svc.CreateParty(ctx, leader.ID, CreatePartyRequest{
		Speed:   18,
		Name:    "FailParty",
		StageID: "stage-26",
	})
	if !errors.Is(err, injectedErr) {
		t.Fatalf("expected injected db error %v, got: %v", injectedErr, err)
	}

	// Lock MUST be compensated (released) on creation failure
	locked, err := timerSvc.IsLocked(ctx, timer.CategoryDungeonOnce, leader.ID)
	if err != nil {
		t.Fatal(err)
	}
	if locked {
		t.Fatal("expected leader lock to be compensated after DB transaction failure, but remained locked")
	}

	// Now clear the error: leader can successfully create party
	partyRepo.savePartyErr = nil
	pDetail, err := svc.CreateParty(ctx, leader.ID, CreatePartyRequest{
		Speed:   18,
		Name:    "RecoverParty",
		StageID: "stage-26",
	})
	if err != nil {
		t.Fatalf("expected party creation to succeed after DB recovered: %v", err)
	}
	_, _ = svc.LeaveParty(ctx, pDetail.Party.ID, leader.ID)
}

func TestPartyCreation_DailyOnceLock_StorageFailurePropagates(t *testing.T) {
	ctx := context.Background()
	injectedErr := errors.New("valkey admission storage unavailable")
	mockTimer := &mockAdmissionTimer{
		Service:    timertest.NewMemoryService(),
		tryLockErr: injectedErr,
	}

	svc, _, charRepo := setupPartyAdventureTestService(t, WithOnceQuota(timer.NewOnceQuota(mockTimer)))

	leader, err := corecharacter.NewWithOptions("StorLead", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	leader.Level = 99
	leader.Stats.HP = 500
	leader.Stats.MaxHP = 500
	charRepo.chars[leader.ID] = leader

	_, err = svc.CreateParty(ctx, leader.ID, CreatePartyRequest{
		Speed:   18,
		Name:    "StorageFail",
		StageID: "stage-26",
	})
	if !errors.Is(err, injectedErr) {
		t.Fatalf("expected injected timer error %v, got: %v", injectedErr, err)
	}
}

func TestPartyAdmission_ConcurrentSoloCrawlAndPartyCreation(t *testing.T) {
	ctx := context.Background()
	timerSvc := timertest.NewMemoryService()
	quota := timer.NewOnceQuota(timerSvc)
	partySvc, _, partyCharRepo := setupPartyAdventureTestService(t, WithOnceQuota(quota))

	char, err := corecharacter.NewWithOptions("Racer", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	char.Level = 99
	char.Stats.HP = 500
	char.Stats.MaxHP = 500
	partyCharRepo.chars[char.ID] = char

	const attempts = 10
	var successCount atomic.Int32
	var rejectedCount atomic.Int32
	var otherCount atomic.Int32
	var wg sync.WaitGroup
	startBarrier := make(chan struct{})

	// 5 attempts of CreateParty
	for i := 0; i < attempts/2; i++ {
		wg.Add(1)
		partyName := "RaceParty_" + id.New()[:6]
		go func() {
			defer wg.Done()
			<-startBarrier
			_, err := partySvc.CreateParty(ctx, char.ID, CreatePartyRequest{
				Speed:   18,
				Name:    partyName,
				StageID: "stage-26",
			})
			if err == nil {
				successCount.Add(1)
			} else if errors.Is(err, timer.ErrOnceQuotaUsed) || errors.Is(err, ErrAlreadyInParty) {
				rejectedCount.Add(1)
			} else {
				otherCount.Add(1)
			}
		}()
	}

	// 5 attempts of concurrent solo-start lock acquisition
	for i := 0; i < attempts/2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-startBarrier
			var release func(context.Context) error
			var committed bool
			defer func() {
				if !committed && release != nil {
					_ = release(ctx)
				}
			}()
			rel, err := quota.Acquire(ctx, char.ID, id.New())
			if err == nil {
				release = rel
				committed = true // simulated successful crawl completion
				successCount.Add(1)
			} else if errors.Is(err, timer.ErrOnceQuotaUsed) {
				rejectedCount.Add(1)
			} else {
				otherCount.Add(1)
			}
		}()
	}

	close(startBarrier)
	wg.Wait()

	if successCount.Load() != 1 {
		t.Fatalf("expected exactly 1 success across solo and party, got %d (rejected=%d, other=%d)",
			successCount.Load(), rejectedCount.Load(), otherCount.Load())
	}
	if rejectedCount.Load() != attempts-1 {
		t.Fatalf("expected %d rejections, got %d", attempts-1, rejectedCount.Load())
	}

	// Character must remain locked
	locked, err := timerSvc.IsLocked(ctx, timer.CategoryDungeonOnce, char.ID)
	if err != nil || !locked {
		t.Fatalf("expected character to remain locked, got %v", locked)
	}
}

func TestPartyAdmission_TokenMismatchPreventsUnownedLockRelease(t *testing.T) {
	ctx := context.Background()
	timerSvc := timertest.NewMemoryService()
	quota := timer.NewOnceQuota(timerSvc)

	charID := "char-owner-test"
	tokenA := "token-owner-A"
	tokenB := "token-owner-B"

	// Process A acquires lock
	releaseA, err := quota.Acquire(ctx, charID, tokenA)
	if err != nil {
		t.Fatalf("failed to acquire lock with tokenA: %v", err)
	}

	// Process B fails to acquire and cannot release tokenA
	if _, err := quota.Acquire(ctx, charID, tokenB); !errors.Is(err, timer.ErrOnceQuotaUsed) {
		t.Fatalf("expected ErrOnceQuotaUsed for tokenB, got: %v", err)
	}
	if _, err := quota.Reacquire(ctx, charID, tokenB); !errors.Is(err, timer.ErrOnceQuotaUsed) {
		t.Fatalf("Reacquire with mismatched tokenB err = %v, want ErrOnceQuotaUsed", err)
	}

	// Lock MUST still be held by tokenA
	used, err := quota.Used(ctx, charID)
	if err != nil || !used {
		t.Fatalf("lock was erroneously released by mismatched token, used=%v err=%v", used, err)
	}

	// Process A releases with its callback -> successfully released
	if err := releaseA(ctx); err != nil {
		t.Fatalf("releaseA failed: %v", err)
	}

	used, err = quota.Used(ctx, charID)
	if err != nil || used {
		t.Fatalf("expected lock to be released after tokenA release, used=%v err=%v", used, err)
	}
}

func TestPartyAdmission_WakeRaceTokenProtection(t *testing.T) {
	ctx := context.Background()
	timerSvc := timertest.NewMemoryService()
	quota := timer.NewOnceQuota(timerSvc)

	charID := "char-wake-race"

	// 1. Run 1 acquires lock
	release1, err := quota.Acquire(ctx, charID, "token-run-1")
	if err != nil {
		t.Fatalf("failed to acquire lock for run 1: %v", err)
	}

	// 2. Player sleeps and wakes at Home, resetting the lock
	if err := timerSvc.ReleaseLock(ctx, timer.CategoryDungeonOnce, charID); err != nil {
		t.Fatal(err)
	}

	// 3. Run 2 acquires new lock with token2
	if _, err := quota.Acquire(ctx, charID, "token-run-2"); err != nil {
		t.Fatalf("failed to acquire lock for run 2: %v", err)
	}

	// 4. Delayed compensation from Run 1 runs with token1
	if err := release1(ctx); err != nil {
		t.Fatal(err)
	}

	// 5. Run 2's lock is completely intact
	used, err := quota.Used(ctx, charID)
	if err != nil || !used {
		t.Fatalf("expected Run 2's lock to remain active, used=%v err=%v", used, err)
	}
}

func TestPartyCreation_DailyOnceLock_RollbackAfterPublicationKeepsQuota(t *testing.T) {
	ctx := context.Background()
	timerSvc := timertest.NewMemoryService()
	commitErr := errors.New("commit failed")
	svc, partyRepo, charRepo := setupPartyAdventureTestService(t,
		WithOnceQuota(timer.NewOnceQuota(timerSvc)), WithTransactionProvider(&mockTransactionProvider{commitErr: commitErr}))

	leader, err := corecharacter.NewWithOptions("RollChar", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	leader.Level = 99
	leader.Stats.HP = 500
	leader.Stats.MaxHP = 500
	charRepo.chars[leader.ID] = leader

	_, err = svc.CreateParty(ctx, leader.ID, CreatePartyRequest{Speed: 18, Name: "PublishedParty", StageID: "stage-26"})
	if !errors.Is(err, commitErr) {
		t.Fatalf("expected commit error, got: %v", err)
	}
	if _, _, err := partyRepo.GetActivePartyByCharacter(ctx, leader.ID); err != nil {
		t.Fatalf("expected the published lobby to remain, got: %v", err)
	}
	locked, err := timerSvc.IsLocked(ctx, timer.CategoryDungeonOnce, leader.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !locked {
		t.Fatal("expected the published lobby to keep the leader's daily-once quota")
	}
}

func TestPartyCreation_DailyOnceLock_PublishedLobbyRemovedBeforeCleanupKeepsQuota(t *testing.T) {
	ctx := context.Background()
	timerSvc := timertest.NewMemoryService()
	commitErr := errors.New("commit failed")
	tx := &mockTransactionProvider{commitErr: commitErr}
	svc, partyRepo, charRepo := setupPartyAdventureTestService(t, WithOnceQuota(timer.NewOnceQuota(timerSvc)), WithTransactionProvider(tx))

	leader, err := corecharacter.NewWithOptions("GoneChar", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	leader.Level = 99
	leader.Stats.HP = 500
	leader.Stats.MaxHP = 500
	charRepo.chars[leader.ID] = leader

	// Another request (leave, run start or idle sweep) removes the published
	// lobby between the rollback and the deferred cleanup.
	tx.afterCommitErr = func() {
		p, _, err := partyRepo.GetActivePartyByCharacter(ctx, leader.ID)
		if err != nil {
			t.Fatalf("expected the published lobby before removal, got: %v", err)
		}
		if err := partyRepo.DeleteParty(ctx, p.ID); err != nil {
			t.Fatal(err)
		}
	}

	_, err = svc.CreateParty(ctx, leader.ID, CreatePartyRequest{Speed: 18, Name: "GoneParty", StageID: "stage-26"})
	if !errors.Is(err, commitErr) {
		t.Fatalf("expected commit error, got: %v", err)
	}
	locked, err := timerSvc.IsLocked(ctx, timer.CategoryDungeonOnce, leader.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !locked {
		t.Fatal("expected a published lobby to keep the daily-once quota after it was removed")
	}
}

func TestPartyCreation_DailyOnceLock_FailsClosedWithoutOnceQuota(t *testing.T) {
	ctx := context.Background()
	svc, partyRepo, charRepo := setupPartyAdventureTestService(t)

	leader, err := corecharacter.NewWithOptions("NoQuota", "job-01", "m", nil)
	if err != nil {
		t.Fatal(err)
	}
	leader.Level = 99
	leader.Stats.HP = 500
	leader.Stats.MaxHP = 500
	charRepo.chars[leader.ID] = leader

	if _, err := svc.CreateParty(ctx, leader.ID, CreatePartyRequest{
		Speed:   18,
		Name:    "BlockedOnceParty",
		StageID: "stage-26",
	}); !errors.Is(err, errOnceQuotaUnavailable) {
		t.Fatalf("expected errOnceQuotaUnavailable for stage-26 without OnceQuota, got: %v", err)
	}
	if _, _, err := partyRepo.GetActivePartyByCharacter(ctx, leader.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected no party persisted on fail-closed once creation, got: %v", err)
	}

	if detail, err := svc.CreateParty(ctx, leader.ID, CreatePartyRequest{
		Speed:   18,
		Name:    "OrdinaryParty",
		StageID: "stage-00",
	}); err != nil || detail.Party.ID == "" {
		t.Fatalf("expected ordinary stage creation without OnceQuota to succeed, detail=%+v err=%v", detail, err)
	}
}
