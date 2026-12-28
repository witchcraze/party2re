package rescue

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

type stubRescueRepo struct {
	records, settled []RescueRecord // still owed, and applied or lapsed
	saveErr, markErr error
}

func (r *stubRescueRepo) Save(_ context.Context, record RescueRecord) error {
	if r.saveErr != nil {
		return r.saveErr
	}
	r.records = append([]RescueRecord{record}, r.records...)
	return nil
}

func (r *stubRescueRepo) FindOwed(_ context.Context, characterID string) (RescueRecord, error) {
	for _, rec := range r.records {
		if rec.CharacterID == characterID {
			return rec, nil
		}
	}
	return RescueRecord{}, ErrNoRescueRecord
}

func (r *stubRescueRepo) Settle(_ context.Context, id string) error {
	if r.markErr != nil {
		return r.markErr
	}
	for i, rec := range r.records {
		if rec.ID == id {
			r.records = slices.Delete(slices.Clone(r.records), i, i+1)
			r.settled = append(r.settled, rec)
			return nil
		}
	}
	return nil
}

type stubCharRepo struct {
	characters map[string]corecharacter.Character
	locks      int
	updateErr  error
}

func (r *stubCharRepo) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	c, ok := r.characters[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func (r *stubCharRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	r.locks++
	return r.FindByID(ctx, id)
}

func (r *stubCharRepo) Update(_ context.Context, char corecharacter.Character) error {
	if r.updateErr != nil {
		return r.updateErr
	}
	r.characters[char.ID] = char
	return nil
}

// stubScene is the saved place of char-1; the zero value stands outside the town.
type stubScene struct {
	town   bool
	clears int
	err    error
}

func (s *stubScene) InTown(context.Context, string) (bool, error) { return s.town, nil }

func (s *stubScene) Clear(context.Context, string) error {
	s.clears++
	if s.err != nil {
		return s.err
	}
	s.town = true
	return nil
}

type stubTx struct{}

func (stubTx) RunInTx(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }

// faultyTimer injects sleep-timer read/write failures over a real in-memory timer.
type faultyTimer struct {
	timer.Service
	getErr, setErr error
}

func (t *faultyTimer) GetRemainingLock(ctx context.Context, category, id string) (time.Duration, error) {
	if t.getErr != nil {
		return 0, t.getErr
	}
	return t.Service.GetRemainingLock(ctx, category, id)
}

func (t *faultyTimer) ExtendLockUntil(ctx context.Context, category, id string, until time.Time) error {
	if t.setErr != nil {
		return t.setErr
	}
	return t.Service.ExtendLockUntil(ctx, category, id, until)
}

func newTestService(repo RescueRepository, chars CharacterRepository, scene SavedScene, timers TimerService) *Service {
	return newTestServiceTx(repo, chars, scene, timers, stubTx{})
}

func newTestServiceTx(repo RescueRepository, chars CharacterRepository, scene SavedScene, timers TimerService, tx TransactionProvider) *Service {
	svc := testutil.Must(NewService(repo, chars, scene, timers, tx))
	svc.SetActivityReader(&stubActivityReader{})
	return svc
}

func TestNewServiceRequiresDependencies(t *testing.T) {
	repo, chars, scene, timers, tx := &stubRescueRepo{}, heroRepo(), &stubScene{}, timertest.NewMemoryService(), stubTx{}
	for name, build := range map[string]func() (*Service, error){
		"rescues":      func() (*Service, error) { return NewService(nil, chars, scene, timers, tx) },
		"characters":   func() (*Service, error) { return NewService(repo, nil, scene, timers, tx) },
		"scene":        func() (*Service, error) { return NewService(repo, chars, nil, timers, tx) },
		"timer":        func() (*Service, error) { return NewService(repo, chars, scene, nil, tx) },
		"transactions": func() (*Service, error) { return NewService(repo, chars, scene, timers, nil) },
	} {
		if _, err := build(); !errors.Is(err, ErrMissingDependency) {
			t.Errorf("without %s: err = %v", name, err)
		}
	}
}

func heroRepo() *stubCharRepo {
	return &stubCharRepo{characters: map[string]corecharacter.Character{"char-1": {ID: "char-1", Name: "StuckHero"}}}
}

func assertSleep(t *testing.T, timers timer.Service, want time.Duration) {
	t.Helper()
	rem, err := timers.GetRemainingLock(context.Background(), timer.CategorySleep, "char-1")
	if err != nil || rem < want-10*time.Second || rem > want {
		t.Fatalf("sleep remaining = %v (err %v), want ~%v", rem, err, want)
	}
}

func TestEmergencyRescueSuccess(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	rescueRepo := &stubRescueRepo{}
	chars := heroRepo()
	scene := &stubScene{}
	timerSvc := timertest.NewMemoryService()
	svc := newTestService(rescueRepo, chars, scene, timerSvc)

	rec, err := svc.EmergencyRescue(ctx, "char-1", " Screen frozen ", now)
	if err != nil {
		t.Fatalf("EmergencyRescue failed: %v", err)
	}
	if rec.CharacterID != "char-1" || rec.Reason != "Screen frozen" || rec.PenaltySeconds != 600 {
		t.Fatalf("unexpected record %+v", rec)
	}
	if !scene.town {
		t.Fatal("rescue left the character outside the town")
	}
	assertSleep(t, timerSvc, 600*time.Second)
	if len(rescueRepo.records) != 0 || len(rescueRepo.settled) != 1 {
		t.Fatalf("expected one settled record, got %+v and owed %+v", rescueRepo.settled, rescueRepo.records)
	}
	if got := rescueRepo.settled[0].SleepUntil.Sub(now); got != DefaultPenalty {
		t.Fatalf("sleep_until = now+%v, want %v", got, DefaultPenalty)
	}
	if !chars.characters["char-1"].PendingWake {
		t.Fatal("expected PendingWake=true after rescue penalty")
	}
}

func TestEmergencyRescue_ConsecutiveRescuesDoNotDoublePenalty(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	rescueRepo := &stubRescueRepo{} // the first rescue was settled
	timerSvc := timertest.NewMemoryService()
	svc := newTestService(rescueRepo, heroRepo(), &stubScene{}, timerSvc)

	rec, err := svc.EmergencyRescue(ctx, "char-1", "Second stuck", now)
	if err != nil {
		t.Fatalf("EmergencyRescue failed: %v", err)
	}
	if rec.ID == "" || rec.PenaltySeconds != 600 {
		t.Fatalf("expected a new flat penalty, got %+v", rec)
	}
	assertSleep(t, timerSvc, 600*time.Second)

	// The character is in the town now: a repeated request is idle and adds nothing.
	again, err := svc.EmergencyRescue(ctx, "char-1", "Third click", now)
	if err != nil || again.ID != "" || again.PenaltySeconds != 0 || len(rescueRepo.settled) != 1 {
		t.Fatalf("repeat rescue = %+v, %v (settled %d)", again, err, len(rescueRepo.settled))
	}
	assertSleep(t, timerSvc, 600*time.Second)
}

func TestEmergencyRescue_AccumulatesSleepTimerWhenAlreadyLocked(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	timerSvc := timertest.NewMemoryService()
	if err := timerSvc.SetLock(ctx, timer.CategorySleep, "char-1", 200*time.Second); err != nil {
		t.Fatal(err)
	}
	svc := newTestService(&stubRescueRepo{}, heroRepo(), &stubScene{}, timerSvc)

	rec, err := svc.EmergencyRescue(ctx, "char-1", "Rescue during active sleep", now)
	if err != nil {
		t.Fatalf("EmergencyRescue failed: %v", err)
	}
	assertSleep(t, timerSvc, 800*time.Second)
	if owed := rec.SleepUntil.Sub(now); owed < 790*time.Second || owed > 800*time.Second {
		t.Fatalf("recorded deadline = now+%v, want ~800s", owed)
	}
}

func TestEmergencyRescue_IdleCharacterReturnsEarlyWithZeroPenalty(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC)
	rescueRepo := &stubRescueRepo{}
	chars := heroRepo()
	scene := &stubScene{town: true}
	timerSvc := &faultyTimer{Service: timertest.NewMemoryService(), getErr: errors.New("idle rescue must not read sleep")}
	svc := newTestService(rescueRepo, chars, scene, timerSvc)

	rec, err := svc.EmergencyRescue(ctx, "char-1", "Accidental click in town", now)
	if err != nil {
		t.Fatalf("EmergencyRescue failed: %v", err)
	}
	if rec.ID != "" || rec.PenaltySeconds != 0 || rec.CharacterID != "char-1" {
		t.Fatalf("expected idle result, got %+v", rec)
	}
	if len(rescueRepo.records) != 0 || scene.clears != 0 {
		t.Fatalf("idle rescue changed state: records=%v cleared=%v", rescueRepo.records, scene.clears)
	}
	if locked, err := timerSvc.IsLocked(ctx, timer.CategorySleep, "char-1"); err != nil || locked {
		t.Fatalf("expected no sleep for idle character, got locked=%v err=%v", locked, err)
	}
	if chars.characters["char-1"].PendingWake {
		t.Fatal("idle rescue must not set PendingWake")
	}
}

// Every failure point keeps existing sleep and leaves either no change or an
// unconfirmed record; the retry resumes it with exactly one penalty.
func TestEmergencyRescue_PartialFailuresResumeWithOnePenalty(t *testing.T) {
	ctx := context.Background()
	injected := errors.New("injected store failure")
	for _, tc := range []struct {
		name          string
		inject        func(*stubRescueRepo, *stubCharRepo, *stubScene, *faultyTimer)
		wantRecord    bool
		wantCleared   bool
		wantFullSleep bool // the penalty already reached the timer before the failure
	}{
		{"remaining sleep read", func(_ *stubRescueRepo, _ *stubCharRepo, _ *stubScene, tm *faultyTimer) { tm.getErr = injected }, false, false, false},
		{"record save", func(r *stubRescueRepo, _ *stubCharRepo, _ *stubScene, _ *faultyTimer) { r.saveErr = injected }, false, false, false},
		{"scene reset", func(_ *stubRescueRepo, _ *stubCharRepo, c *stubScene, _ *faultyTimer) { c.err = injected }, true, false, false},
		{"sleep timer write", func(_ *stubRescueRepo, _ *stubCharRepo, _ *stubScene, tm *faultyTimer) { tm.setErr = injected }, true, true, false},
		{"pending wake update", func(_ *stubRescueRepo, chars *stubCharRepo, _ *stubScene, _ *faultyTimer) {
			chars.updateErr = injected
		}, true, true, true},
		{"confirmation", func(r *stubRescueRepo, _ *stubCharRepo, _ *stubScene, _ *faultyTimer) { r.markErr = injected }, true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Now().UTC()
			repo := &stubRescueRepo{}
			chars := heroRepo()
			scene := &stubScene{}
			base := timertest.NewMemoryService()
			if err := base.SetLock(ctx, timer.CategorySleep, "char-1", time.Hour); err != nil {
				t.Fatal(err)
			}
			tm := &faultyTimer{Service: base}
			svc := newTestService(repo, chars, scene, tm)
			tc.inject(repo, chars, scene, tm)

			rec, err := svc.EmergencyRescue(ctx, "char-1", "stuck", now)
			if !errors.Is(err, injected) || rec.ID != "" || rec.PenaltySeconds != 0 {
				t.Fatalf("failure surfaced as %+v, %v", rec, err)
			}
			if tc.wantFullSleep {
				assertSleep(t, base, time.Hour+600*time.Second)
			} else {
				assertSleep(t, base, time.Hour)
			}
			if got := len(repo.records) == 1; got != tc.wantRecord || (!tc.wantRecord && len(repo.records) != 0) {
				t.Fatalf("records after failure: %+v", repo.records)
			}
			if scene.town != tc.wantCleared {
				t.Fatalf("scene reset = %v, want %v", scene.town, tc.wantCleared)
			}
			if tc.wantRecord && repo.records[0].SleepUntil.Sub(now) <= time.Hour {
				t.Fatalf("owed deadline not recorded: %+v", repo.records[0])
			}

			if tc.name != "confirmation" && chars.characters["char-1"].PendingWake {
				t.Fatal("PendingWake must not be set before failure recovery")
			}
			*repo = stubRescueRepo{records: repo.records}
			chars.updateErr, scene.err, tm.getErr, tm.setErr = nil, nil, nil, nil
			rec, err = svc.EmergencyRescue(ctx, "char-1", "retry", time.Now().UTC())
			if err != nil || rec.PenaltySeconds != 600 {
				t.Fatalf("retry = %+v, %v", rec, err)
			}
			if len(repo.records) != 0 || len(repo.settled) != 1 || repo.settled[0].ID != rec.ID {
				t.Fatalf("retry must settle exactly one record: %+v, owed %+v", repo.settled, repo.records)
			}
			if tc.wantRecord && rec.Reason != "stuck" {
				t.Fatalf("retry did not resume the unconfirmed record: %+v", rec)
			}
			assertSleep(t, base, time.Hour+600*time.Second)
			if !chars.characters["char-1"].PendingWake {
				t.Fatal("retry must settle PendingWake=true")
			}
		})
	}
}

// A resumed record whose deadline is shorter than the current sleep is confirmed without shortening it.
func TestEmergencyRescue_ResumeNeverShortensSleep(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	repo := &stubRescueRepo{records: []RescueRecord{{
		ID: "rec-0", CharacterID: "char-1", Reason: "old", PenaltySeconds: 600,
		CreatedAt: now.Add(-5 * time.Minute), SleepUntil: now.Add(5 * time.Minute),
	}}}
	timerSvc := timertest.NewMemoryService()
	if err := timerSvc.SetLock(ctx, timer.CategorySleep, "char-1", time.Hour); err != nil {
		t.Fatal(err)
	}
	svc := newTestService(repo, heroRepo(), &stubScene{town: true}, timerSvc)

	rec, err := svc.EmergencyRescue(ctx, "char-1", "retry", now)
	if err != nil || rec.ID != "rec-0" || len(repo.records) != 0 {
		t.Fatalf("resume = %+v, %v (%+v)", rec, err, repo.records)
	}
	assertSleep(t, timerSvc, time.Hour)
}

func TestService_Unstuck(t *testing.T) {
	ctx := context.Background()

	rescueRepo := &stubRescueRepo{}
	charRepo := &stubCharRepo{
		characters: map[string]corecharacter.Character{
			"char-unstuck": {ID: "char-unstuck", Name: "AdminTarget", GodVisit: corecharacter.GodVisitHeaven},
		},
	}
	scene := &stubScene{}
	timerSvc := timertest.NewMemoryService()
	svc := newTestService(rescueRepo, charRepo, scene, timerSvc)

	t.Run("success", func(t *testing.T) {
		err := svc.Unstuck(ctx, "char-unstuck")
		if err != nil {
			t.Fatalf("expected success, got %v", err)
		}

		if !scene.town || charRepo.locks != 1 || charRepo.characters["char-unstuck"].GodVisit != "" {
			t.Fatalf("unstuck: town=%v locks=%d character=%+v", scene.town, charRepo.locks, charRepo.characters["char-unstuck"])
		}

		if len(rescueRepo.records) != 0 {
			t.Errorf("expected 0 saved rescue records for Unstuck, got %d", len(rescueRepo.records))
		}
	})

	t.Run("empty_id", func(t *testing.T) {
		err := svc.Unstuck(ctx, "   ")
		if !errors.Is(err, ErrInvalidCharacterID) {
			t.Fatalf("expected ErrInvalidCharacterID, got %v", err)
		}
	})

	t.Run("not_found", func(t *testing.T) {
		err := svc.Unstuck(ctx, "char-non-existent")
		if !errors.Is(err, corecharacter.ErrNotFound) {
			t.Fatalf("expected corecharacter.ErrNotFound, got %v", err)
		}
	})
}

type stubActivityReader struct {
	kinds         []string
	err           error
	owner, target string
}

func (r *stubActivityReader) ActivityKinds(_ context.Context, ownerID, characterID string) ([]string, error) {
	r.owner, r.target = ownerID, characterID
	return r.kinds, r.err
}

func TestRescueRejectsRemainingFeatureActivity(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC)
	readFailure := errors.New("activity store down")
	for _, tc := range []struct {
		name    string
		reader  *stubActivityReader
		wantErr error
	}{
		{"remaining activity", &stubActivityReader{kinds: []string{"dungeon", "pvp"}}, ErrActivityRemaining},
		{"observation failure", &stubActivityReader{err: readFailure}, readFailure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rescueRepo := &stubRescueRepo{}
			charRepo := &stubCharRepo{characters: map[string]corecharacter.Character{"char-1": {ID: "char-1", PlayerID: "player-1"}}}
			scene := &stubScene{}
			timerSvc := timertest.NewMemoryService()
			if err := timerSvc.SetLock(ctx, timer.CategorySleep, "char-1", time.Hour); err != nil {
				t.Fatal(err)
			}
			svc := newTestService(rescueRepo, charRepo, scene, timerSvc)
			svc.SetActivityReader(tc.reader)

			if _, err := svc.EmergencyRescue(ctx, "char-1", "stuck", now); !errors.Is(err, tc.wantErr) {
				t.Fatalf("rescue error = %v, want %v", err, tc.wantErr)
			}
			if err := svc.Unstuck(ctx, "char-1"); !errors.Is(err, tc.wantErr) {
				t.Fatalf("unstuck error = %v, want %v", err, tc.wantErr)
			}
			if tc.reader.owner != "player-1" || tc.reader.target != "char-1" {
				t.Fatalf("activity read for %q/%q", tc.reader.owner, tc.reader.target)
			}
			if scene.clears != 0 || len(rescueRepo.records) != 0 {
				t.Fatalf("unrecovered rescue changed state: cleared=%v records=%v", scene.clears, rescueRepo.records)
			}
			if rem, err := timerSvc.GetRemainingLock(ctx, timer.CategorySleep, "char-1"); err != nil || rem <= 59*time.Minute || rem > time.Hour {
				t.Fatalf("sleep changed: %s %v", rem, err)
			}
		})
	}

	t.Run("no activity keeps idle rescue free", func(t *testing.T) {
		charRepo := &stubCharRepo{characters: map[string]corecharacter.Character{"char-1": {ID: "char-1"}}}
		svc := newTestService(&stubRescueRepo{}, charRepo, &stubScene{town: true}, timertest.NewMemoryService())
		svc.SetActivityReader(&stubActivityReader{kinds: []string{}})
		rec, err := svc.EmergencyRescue(ctx, "char-1", "stuck", now)
		if err != nil || rec.PenaltySeconds != 0 {
			t.Fatalf("idle rescue = %+v, %v", rec, err)
		}
	})
}

// After the scene was reset but sleep failed, a newly started activity must not hide the owed sleep.
func TestEmergencyRescue_ResumeAppliesOwedSleepDuringNewActivity(t *testing.T) {
	ctx := context.Background()
	repo := &stubRescueRepo{}
	chars := heroRepo()
	scene := &stubScene{}
	base := timertest.NewMemoryService()
	tm := &faultyTimer{Service: base, setErr: errors.New("sleep write failed")}
	svc := newTestService(repo, chars, scene, tm)

	if _, err := svc.EmergencyRescue(ctx, "char-1", "stuck", time.Now().UTC()); err == nil {
		t.Fatal("expected the sleep write failure")
	}
	tm.setErr = nil
	scene.town = false // the activity's facility
	svc.SetActivityReader(&stubActivityReader{kinds: []string{"dungeon"}})

	rec, err := svc.EmergencyRescue(ctx, "char-1", "retry", time.Now().UTC())
	if err != nil || rec.Reason != "stuck" || len(repo.records) != 0 {
		t.Fatalf("resume during activity = %+v, %v (%+v)", rec, err, repo.records)
	}
	assertSleep(t, base, 600*time.Second)
	if scene.town || scene.clears != 1 {
		t.Fatalf("resume during activity must leave the scene: %+v", scene)
	}
	if !chars.characters["char-1"].PendingWake {
		t.Fatal("resume during activity must set PendingWake")
	}
}

// A record whose deadline passed before it was applied is retired without effect;
// the current rescue is then judged on its own (#4580).
func TestEmergencyRescue_LapsedRecordIsRetired(t *testing.T) {
	ctx := context.Background()
	for _, town := range []bool{true, false} {
		t.Run(map[bool]string{true: "in the town", false: "outside the town"}[town], func(t *testing.T) {
			now := time.Now().UTC()
			repo := &stubRescueRepo{records: []RescueRecord{{
				ID: "lapsed", CharacterID: "char-1", Reason: "old", PenaltySeconds: 600,
				CreatedAt: now.Add(-10 * time.Minute), SleepUntil: now,
			}}}
			chars := heroRepo()
			scene := &stubScene{town: town}
			timers := timertest.NewMemoryService()

			rec, err := newTestService(repo, chars, scene, timers).EmergencyRescue(ctx, "char-1", "new", now)
			if err != nil || len(repo.records) != 0 || repo.settled[0].ID != "lapsed" {
				t.Fatalf("rescue = %+v, %v (%+v)", rec, err, repo.records)
			}
			if town {
				if rec.ID != "" || rec.PenaltySeconds != 0 || scene.clears != 0 || len(repo.settled) != 1 || chars.characters["char-1"].PendingWake {
					t.Fatalf("lapsed record changed an idle character: %+v scene=%+v records=%+v", rec, scene, repo.records)
				}
				assertSleep(t, timers, 0)
				return
			}
			if rec.ID == "lapsed" || rec.Reason != "new" || rec.PenaltySeconds != 600 || !scene.town || len(repo.settled) != 2 {
				t.Fatalf("new rescue not charged in full: %+v scene=%+v records=%+v", rec, scene, repo.records)
			}
			assertSleep(t, timers, 600*time.Second)
		})
	}
}

// lapsingTx lets the newest unconfirmed record lapse after each of the first commits,
// as a long wait for the character lock would.
type lapsingTx struct {
	repo  *stubRescueRepo
	times int
}

func (tx *lapsingTx) RunInTx(ctx context.Context, fn func(context.Context) error) error {
	err := fn(ctx)
	if tx.times > 0 && len(tx.repo.records) > 0 {
		tx.times--
		tx.repo.records[0].SleepUntil = time.Now().Add(-time.Second)
	}
	return err
}

// A record that lapses between its commit and its application is retired without effect,
// and the same rescue charges a new one in full.
func TestEmergencyRescue_RecordLapsingBeforeApplicationIsReplaced(t *testing.T) {
	ctx := context.Background()
	for _, resumed := range []bool{false, true} {
		t.Run(map[bool]string{false: "new record", true: "resumed record"}[resumed], func(t *testing.T) {
			now := time.Now().UTC()
			repo := &stubRescueRepo{}
			if resumed {
				repo.records = []RescueRecord{{ID: "old", CharacterID: "char-1", Reason: "old", PenaltySeconds: 600, CreatedAt: now.Add(-9 * time.Minute), SleepUntil: now.Add(time.Minute)}}
			}
			chars, scene, timers := heroRepo(), &stubScene{}, timertest.NewMemoryService()
			svc := newTestServiceTx(repo, chars, scene, timers, &lapsingTx{repo: repo, times: 1})

			rec, err := svc.EmergencyRescue(ctx, "char-1", "stuck", now)
			if err != nil || rec.Reason != "stuck" || rec.PenaltySeconds != 600 {
				t.Fatalf("rescue = %+v, %v", rec, err)
			}
			if len(repo.records) != 0 || len(repo.settled) != 2 || repo.settled[1].ID != rec.ID {
				t.Fatalf("settled = %+v, owed %+v", repo.settled, repo.records)
			}
			if scene.clears != 1 || !chars.characters["char-1"].PendingWake {
				t.Fatalf("scene=%+v character=%+v", scene, chars.characters["char-1"])
			}
			assertSleep(t, timers, 600*time.Second)
		})
	}

	t.Run("repeated lapse changes nothing", func(t *testing.T) {
		repo := &stubRescueRepo{}
		chars, scene, timers := heroRepo(), &stubScene{}, timertest.NewMemoryService()
		svc := newTestServiceTx(repo, chars, scene, timers, &lapsingTx{repo: repo, times: 2})
		if rec, err := svc.EmergencyRescue(ctx, "char-1", "stuck", time.Now().UTC()); !errors.Is(err, errPenaltyLapsed) || rec.ID != "" {
			t.Fatalf("rescue = %+v, %v", rec, err)
		}
		if scene.clears != 0 || chars.characters["char-1"].PendingWake || len(repo.records) != 0 || len(repo.settled) != 2 {
			t.Fatalf("scene=%+v character=%+v records=%+v", scene, chars.characters["char-1"], repo.records)
		}
		assertSleep(t, timers, 0)
	})
}

// A god visit stands outside the town whatever the saved scene is, and rescue ends it.
func TestEmergencyRescue_EndsGodVisitWithConfiguredPenalty(t *testing.T) {
	chars := heroRepo()
	c := chars.characters["char-1"]
	c.GodVisit, c.PendingWake = corecharacter.GodVisitUnderworld, true
	chars.characters["char-1"] = c
	timers := timertest.NewMemoryService()
	svc := newTestService(&stubRescueRepo{}, chars, &stubScene{town: true}, timers)
	svc.SetPenalty(90 * time.Second)
	svc.SetPenalty(0) // an unset Config must not remove the penalty

	rec, err := svc.EmergencyRescue(context.Background(), "char-1", "stuck", time.Now().UTC())
	if err != nil || rec.PenaltySeconds != 90 {
		t.Fatalf("rescue = %+v, %v", rec, err)
	}
	if got := chars.characters["char-1"].GodVisit; got != "" {
		t.Fatalf("god visit survived rescue: %q", got)
	}
	assertSleep(t, timers, 90*time.Second)
}
