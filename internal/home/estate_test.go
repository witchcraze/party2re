package home

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/economy"
)

type mockGuildPoints struct {
	points map[string]int
	err    error
}

func (m *mockGuildPoints) AddGuildPoints(ctx context.Context, characterID string, points int) error {
	if m.err != nil {
		return m.err
	}
	if m.points == nil {
		m.points = make(map[string]int)
	}
	m.points[characterID] += points
	return nil
}

type mockTimer struct {
	locks               map[string]time.Duration
	tokens              map[string]string
	setLockErr          error
	setLockErrs         map[string]error
	onSetLock           func(ctx context.Context, category string) error
	isLockedErr         error
	getRemainingLockErr error
	releaseLockErrs     map[string]error
	tryLockErr          error
}

func (m *mockTimer) SetLock(ctx context.Context, category, targetID string, duration time.Duration) error {
	if m.onSetLock != nil {
		if err := m.onSetLock(ctx, category); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err, ok := m.setLockErrs[category]; ok && err != nil {
		return err
	}
	if m.setLockErr != nil {
		return m.setLockErr
	}
	if m.locks == nil {
		m.locks = make(map[string]time.Duration)
	}
	if m.tokens == nil {
		m.tokens = make(map[string]string)
	}
	key := category + ":" + targetID
	m.locks[key] = duration
	m.tokens[key] = "1"
	return nil
}

func (m *mockTimer) TryLock(ctx context.Context, category, targetID string, duration time.Duration) (bool, error) {
	return m.TryLockWithToken(ctx, category, targetID, "1", duration)
}

func (m *mockTimer) TryLockWithToken(ctx context.Context, category, targetID, token string, duration time.Duration) (bool, error) {
	if m.tryLockErr != nil {
		return false, m.tryLockErr
	}
	key := category + ":" + targetID
	if _, held := m.locks[key]; held {
		return false, nil
	}
	if m.locks == nil {
		m.locks = make(map[string]time.Duration)
	}
	if m.tokens == nil {
		m.tokens = make(map[string]string)
	}
	m.locks[key] = duration
	m.tokens[key] = token
	return true, nil
}

func (m *mockTimer) RenewLock(ctx context.Context, category, targetID, token string, duration time.Duration) (bool, error) {
	key := category + ":" + targetID
	if _, held := m.locks[key]; !held {
		return false, nil
	}
	if m.tokens[key] != token {
		return false, nil
	}
	m.locks[key] = duration
	return true, nil
}

func (m *mockTimer) IsLocked(ctx context.Context, category, targetID string) (bool, error) {
	if m.isLockedErr != nil {
		return false, m.isLockedErr
	}
	_, ok := m.locks[category+":"+targetID]
	return ok, nil
}

func (m *mockTimer) GetRemainingLock(ctx context.Context, category, targetID string) (time.Duration, error) {
	if m.getRemainingLockErr != nil {
		return 0, m.getRemainingLockErr
	}
	d, ok := m.locks[category+":"+targetID]
	if !ok {
		return 0, nil
	}
	return d, nil
}

func (m *mockTimer) ReleaseLock(ctx context.Context, category, targetID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err, ok := m.releaseLockErrs[category]; ok && err != nil {
		return err
	}
	key := category + ":" + targetID
	delete(m.locks, key)
	delete(m.tokens, key)
	return nil
}

func (m *mockTimer) ReleaseLockWithToken(ctx context.Context, category, targetID, token string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	key := category + ":" + targetID
	if _, held := m.locks[key]; !held {
		return false, nil
	}
	if m.tokens[key] != token {
		return false, nil
	}
	delete(m.locks, key)
	delete(m.tokens, key)
	return true, nil
}

func (m *mockTimer) ReleaseLockWithClaim(ctx context.Context, category, targetID, claimCategory, claimToken string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if err, ok := m.releaseLockErrs[category]; ok && err != nil {
		return false, err
	}
	claimKey := claimCategory + ":" + targetID
	if m.tokens[claimKey] != claimToken {
		return false, nil
	}
	key := category + ":" + targetID
	delete(m.locks, key)
	delete(m.tokens, key)
	return true, nil
}

func TestEstateService(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	chars := map[string]corecharacter.Character{
		"char-1": {ID: "char-1", PlayerID: "p1", Name: "Hero", Money: 10000},
		"char-2": {ID: "char-2", PlayerID: "p2", Name: "Mage", Money: 100},
	}
	charReader := &mockCharReader{chars: chars}
	charUpdater := &mockCharUpdater{chars: chars}
	repo := newMockHomeRepo(chars)
	guildPts := &mockGuildPoints{points: make(map[string]int)}
	tmr := &mockTimer{locks: make(map[string]time.Duration)}
	runner := &mockTransactionRunner{chars: chars}

	fixedTime := time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC)
	svc, err := newHomeTestService(
		repo,
		charReader,
		WithCharacterUpdater(charUpdater),
		WithGuildPoints(guildPts),
		WithTimer(tmr),
		WithTransactionRunner(runner),
		WithNowFunc(func() time.Time { return fixedTime }),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	t.Run("build house successfully in town1", func(t *testing.T) {
		res, err := svc.BuildHouse(ctx, "char-1", "town1", "001")
		if err != nil {
			t.Fatalf("BuildHouse failed: %v", err)
		}
		if res.TownID != "town1" || res.HouseStyle != "001" {
			t.Errorf("unexpected build result: %+v", res)
		}
		// town1 costs 500G
		if chars["char-1"].Money != 9500 {
			t.Errorf("expected 9500 money, got %d", chars["char-1"].Money)
		}
		// guild points = cycle_days (5) * 10 = 50
		if guildPts.points["char-1"] != 50 {
			t.Errorf("expected 50 guild points, got %d", guildPts.points["char-1"])
		}
		// valkey timer set for 5 days
		if tmr.locks[timer.CategoryHouse+":char-1"] != 5*24*time.Hour {
			t.Errorf("expected 5d lock in timer, got %v", tmr.locks[timer.CategoryHouse+":char-1"])
		}
	})

	t.Run("cannot build second house while owning active house", func(t *testing.T) {
		_, err := svc.BuildHouse(ctx, "char-1", "town2", "005")
		if !errors.Is(err, ErrAlreadyOwnsHouse) {
			t.Errorf("expected ErrAlreadyOwnsHouse, got %v", err)
		}
	})

	t.Run("list town houses with owner names", func(t *testing.T) {
		houses, err := svc.ListTownHouses(ctx, "town1")
		if err != nil || len(houses) != 1 || houses[0].CharacterID != "char-1" || houses[0].OwnerName != "Hero" || houses[0].HouseStyle != "001" {
			t.Fatalf("ListTownHouses = %+v, %v", houses, err)
		}
		if _, err := svc.ListTownHouses(ctx, "nowhere"); !errors.Is(err, ErrInvalidTownID) {
			t.Fatalf("unknown town err = %v", err)
		}
	})

	t.Run("town max houses limit", func(t *testing.T) {
		// Populate town1 with 10 houses
		for i := 10; i < 20; i++ {
			cid := string(rune('a' + i))
			exp := fixedTime.Add(24 * time.Hour)
			repo.homes[cid] = CharacterHome{
				CharacterID: cid,
				TownID:      "town1",
				HouseStyle:  "002",
				ExpiresAt:   &exp,
			}
		}
		// char-2 has money
		chars["char-2"] = corecharacter.Character{ID: "char-2", PlayerID: "p2", Name: "Mage", Money: 10000}
		_, err := svc.BuildHouse(ctx, "char-2", "town1", "002")
		if !errors.Is(err, ErrTownMaxHousesReached) {
			t.Errorf("expected ErrTownMaxHousesReached, got %v", err)
		}
	})

	t.Run("build house without transaction runner returns ErrTransactionRunnerRequired", func(t *testing.T) {
		svcNoRunner, err := newHomeTestService(repo, charReader)
		if err != nil {
			t.Fatalf("failed to create service: %v", err)
		}
		_, err = svcNoRunner.BuildHouse(ctx, "char-1", "town1", "001")
		if !errors.Is(err, ErrTransactionRunnerRequired) {
			t.Errorf("expected ErrTransactionRunnerRequired, got %v", err)
		}
	})
}

func TestBuildHouse_Transactional(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fixedTime := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

	t.Run("successful house construction via runner", func(t *testing.T) {
		chars := map[string]corecharacter.Character{
			"tx-char-1": {ID: "tx-char-1", PlayerID: "p1", Name: "Builder", Money: 10000},
		}
		repo := newMockHomeRepo(chars)
		gp := &mockGuildPoints{}
		tmr := &mockTimer{}
		runner := &mockTransactionRunner{chars: chars}

		svc, err := newHomeTestService(
			repo,
			&mockCharReader{chars: chars},
			WithNowFunc(func() time.Time { return fixedTime }),
			WithGuildPoints(gp),
			WithTimer(tmr),
			WithTransactionRunner(runner),
		)
		if err != nil {
			t.Fatalf("NewService failed: %v", err)
		}

		res, err := svc.BuildHouse(ctx, "tx-char-1", "town1", "001")
		if err != nil {
			t.Fatalf("BuildHouse failed: %v", err)
		}
		if res.OwnerName != "Builder" {
			t.Errorf("expected OwnerName Builder, got %s", res.OwnerName)
		}
		// town1 price is 500
		if chars["tx-char-1"].Money != 9500 {
			t.Errorf("expected 9500 gold remaining, got %d", chars["tx-char-1"].Money)
		}
		if runner.calls != 1 {
			t.Errorf("expected 1 runner call, got %d", runner.calls)
		}
		if runner.lastReq.Cost.Gold != 500 {
			t.Errorf("expected 500 gold cost, got %d", runner.lastReq.Cost.Gold)
		}
		// guild points added
		if gp.points["tx-char-1"] != 50 {
			t.Errorf("expected 50 guild points, got %d", gp.points["tx-char-1"])
		}
		// timer set
		if tmr.locks[timer.CategoryHouse+":tx-char-1"] != 5*24*time.Hour {
			t.Errorf("expected 5d lock in timer, got %v", tmr.locks[timer.CategoryHouse+":tx-char-1"])
		}
	})

	t.Run("4 towns award cycle_days * 10 guild points", func(t *testing.T) {
		townTests := []struct {
			townID     string
			style      string
			price      int
			wantPoints int
		}{
			{"town1", "001", 500, 50},
			{"town2", "005", 1500, 100},
			{"town3", "013", 3000, 150},
			{"town4", "021", 5000, 200},
		}

		for _, tt := range townTests {
			t.Run(tt.townID, func(t *testing.T) {
				charID := "tx-" + tt.townID
				chars := map[string]corecharacter.Character{
					charID: {ID: charID, PlayerID: "p-" + tt.townID, Name: "Builder", Money: 10000},
				}
				repo := newMockHomeRepo(chars)
				gp := &mockGuildPoints{}
				runner := &mockTransactionRunner{chars: chars}

				svc, err := newHomeTestService(
					repo,
					&mockCharReader{chars: chars},
					WithNowFunc(func() time.Time { return fixedTime }),
					WithGuildPoints(gp),
					WithTransactionRunner(runner),
				)
				if err != nil {
					t.Fatalf("NewService failed: %v", err)
				}

				res, err := svc.BuildHouse(ctx, charID, tt.townID, tt.style)
				if err != nil {
					t.Fatalf("BuildHouse %s failed: %v", tt.townID, err)
				}
				if res.TownID != tt.townID {
					t.Errorf("expected town %s, got %s", tt.townID, res.TownID)
				}
				if gp.points[charID] != tt.wantPoints {
					t.Errorf("expected %d guild points for %s, got %d", tt.wantPoints, tt.townID, gp.points[charID])
				}
				if chars[charID].Money != 10000-tt.price {
					t.Errorf("expected %d gold remaining, got %d", 10000-tt.price, chars[charID].Money)
				}
			})
		}
	})

	t.Run("insufficient funds aborts before save without awarding guild points", func(t *testing.T) {
		chars := map[string]corecharacter.Character{
			"tx-poor": {ID: "tx-poor", PlayerID: "p1", Name: "Poor", Money: 400},
		}
		repo := newMockHomeRepo(chars)
		gp := &mockGuildPoints{}
		runner := &mockTransactionRunner{chars: chars}

		svc, err := newHomeTestService(
			repo,
			&mockCharReader{chars: chars},
			WithNowFunc(func() time.Time { return fixedTime }),
			WithGuildPoints(gp),
			WithTransactionRunner(runner),
		)
		if err != nil {
			t.Fatalf("NewService failed: %v", err)
		}

		_, err = svc.BuildHouse(ctx, "tx-poor", "town1", "001")
		if !errors.Is(err, ErrInsufficientFunds) {
			t.Errorf("expected ErrInsufficientFunds, got %v", err)
		}
		if chars["tx-poor"].Money != 400 {
			t.Errorf("expected money to remain 400, got %d", chars["tx-poor"].Money)
		}
		if gp.points["tx-poor"] != 0 {
			t.Errorf("expected 0 guild points on failure, got %d", gp.points["tx-poor"])
		}
	})

	t.Run("retry after funding succeeds and awards guild points", func(t *testing.T) {
		chars := map[string]corecharacter.Character{
			"tx-retry": {ID: "tx-retry", PlayerID: "p1", Name: "Retrier", Money: 100},
		}
		repo := newMockHomeRepo(chars)
		gp := &mockGuildPoints{}
		runner := &mockTransactionRunner{chars: chars}

		svc, err := newHomeTestService(
			repo,
			&mockCharReader{chars: chars},
			WithNowFunc(func() time.Time { return fixedTime }),
			WithGuildPoints(gp),
			WithTransactionRunner(runner),
		)
		if err != nil {
			t.Fatalf("NewService failed: %v", err)
		}

		// First attempt fails
		_, err = svc.BuildHouse(ctx, "tx-retry", "town1", "001")
		if !errors.Is(err, ErrInsufficientFunds) {
			t.Fatalf("expected ErrInsufficientFunds, got %v", err)
		}
		if gp.points["tx-retry"] != 0 {
			t.Errorf("expected 0 guild points on initial failure, got %d", gp.points["tx-retry"])
		}

		// Provide funds and retry
		c := chars["tx-retry"]
		c.Money = 1000
		chars["tx-retry"] = c

		res, err := svc.BuildHouse(ctx, "tx-retry", "town1", "001")
		if err != nil {
			t.Fatalf("retry BuildHouse failed: %v", err)
		}
		if res.TownID != "town1" {
			t.Errorf("expected town1, got %s", res.TownID)
		}
		if gp.points["tx-retry"] != 50 {
			t.Errorf("expected 50 guild points after successful retry, got %d", gp.points["tx-retry"])
		}
		if chars["tx-retry"].Money != 500 {
			t.Errorf("expected 500 gold remaining, got %d", chars["tx-retry"].Money)
		}
	})

	t.Run("already owns house aborts and awards no additional guild points", func(t *testing.T) {
		chars := map[string]corecharacter.Character{
			"tx-owner": {ID: "tx-owner", PlayerID: "p1", Name: "Owner", Money: 10000},
		}
		repo := newMockHomeRepo(chars)
		gp := &mockGuildPoints{}
		runner := &mockTransactionRunner{chars: chars}

		svc, err := newHomeTestService(
			repo,
			&mockCharReader{chars: chars},
			WithNowFunc(func() time.Time { return fixedTime }),
			WithGuildPoints(gp),
			WithTransactionRunner(runner),
		)
		if err != nil {
			t.Fatalf("NewService failed: %v", err)
		}

		// First build succeeds
		_, err = svc.BuildHouse(ctx, "tx-owner", "town1", "001")
		if err != nil {
			t.Fatalf("first BuildHouse failed: %v", err)
		}
		if gp.points["tx-owner"] != 50 {
			t.Fatalf("expected 50 guild points, got %d", gp.points["tx-owner"])
		}

		// Second build fails
		_, err = svc.BuildHouse(ctx, "tx-owner", "town2", "005")
		if !errors.Is(err, ErrAlreadyOwnsHouse) {
			t.Errorf("expected ErrAlreadyOwnsHouse, got %v", err)
		}
		if gp.points["tx-owner"] != 50 {
			t.Errorf("expected guild points to remain 50, got %d", gp.points["tx-owner"])
		}
	})

	t.Run("town max houses aborts transaction without gold loss or guild points", func(t *testing.T) {
		chars := map[string]corecharacter.Character{
			"tx-char-2": {ID: "tx-char-2", PlayerID: "p2", Name: "Mage", Money: 10000},
		}
		repo := newMockHomeRepo(chars)
		gp := &mockGuildPoints{}
		// Populate town1 with 10 houses
		for i := 10; i < 20; i++ {
			cid := string(rune('a' + i))
			exp := fixedTime.Add(24 * time.Hour)
			repo.homes[cid] = CharacterHome{
				CharacterID: cid,
				TownID:      "town1",
				HouseStyle:  "002",
				ExpiresAt:   &exp,
			}
		}

		runner := &mockTransactionRunner{chars: chars}

		svc, err := newHomeTestService(
			repo,
			&mockCharReader{chars: chars},
			WithNowFunc(func() time.Time { return fixedTime }),
			WithGuildPoints(gp),
			WithTransactionRunner(runner),
		)
		if err != nil {
			t.Fatalf("NewService failed: %v", err)
		}

		_, err = svc.BuildHouse(ctx, "tx-char-2", "town1", "002")
		if !errors.Is(err, ErrTownMaxHousesReached) {
			t.Errorf("expected ErrTownMaxHousesReached, got %v", err)
		}
		if chars["tx-char-2"].Money != 10000 {
			t.Errorf("expected money to remain 10000, got %d", chars["tx-char-2"].Money)
		}
		if _, exists := repo.homes["tx-char-2"]; exists {
			t.Error("expected house not to be saved in repository")
		}
		if gp.points["tx-char-2"] != 0 {
			t.Errorf("expected 0 guild points, got %d", gp.points["tx-char-2"])
		}
	})

	t.Run("rejection order prioritizes funds, then town capacity, then already-owned house", func(t *testing.T) {
		chars := map[string]corecharacter.Character{
			"tx-rich-owner": {ID: "tx-rich-owner", PlayerID: "p-rich", Name: "RichOwner", Money: 10000},
			"tx-poor-owner": {ID: "tx-poor-owner", PlayerID: "p-poor", Name: "PoorOwner", Money: 100},
		}
		repo := newMockHomeRepo(chars)
		gp := &mockGuildPoints{}
		exp := fixedTime.Add(24 * time.Hour)
		// Fill town1 to its 10-house limit, including both owners.
		repo.homes["tx-rich-owner"] = CharacterHome{
			CharacterID: "tx-rich-owner",
			TownID:      "town1",
			HouseStyle:  "001",
			ExpiresAt:   &exp,
		}
		repo.homes["tx-poor-owner"] = CharacterHome{
			CharacterID: "tx-poor-owner",
			TownID:      "town1",
			HouseStyle:  "001",
			ExpiresAt:   &exp,
		}
		for i := 0; i < 8; i++ {
			cid := string(rune('a' + i))
			repo.homes[cid] = CharacterHome{
				CharacterID: cid,
				TownID:      "town1",
				HouseStyle:  "002",
				ExpiresAt:   &exp,
			}
		}

		runner := &mockTransactionRunner{chars: chars}
		svc, err := newHomeTestService(
			repo,
			&mockCharReader{chars: chars},
			WithNowFunc(func() time.Time { return fixedTime }),
			WithGuildPoints(gp),
			WithTransactionRunner(runner),
		)
		if err != nil {
			t.Fatalf("NewService failed: %v", err)
		}

		// Insufficient funds beats both town capacity and already-owned house.
		if _, err := svc.BuildHouse(ctx, "tx-poor-owner", "town1", "001"); !errors.Is(err, ErrInsufficientFunds) {
			t.Errorf("expected ErrInsufficientFunds, got %v", err)
		}

		// Town capacity beats already-owned house when funds are sufficient.
		if _, err := svc.BuildHouse(ctx, "tx-rich-owner", "town1", "001"); !errors.Is(err, ErrTownMaxHousesReached) {
			t.Errorf("expected ErrTownMaxHousesReached, got %v", err)
		}
		if chars["tx-rich-owner"].Money != 10000 {
			t.Errorf("expected money to remain 10000, got %d", chars["tx-rich-owner"].Money)
		}
		if gp.points["tx-rich-owner"] != 0 {
			t.Errorf("expected 0 guild points, got %d", gp.points["tx-rich-owner"])
		}
	})

	t.Run("guild points error aborts transaction and rolls back money and house", func(t *testing.T) {
		chars := map[string]corecharacter.Character{
			"tx-gp-fail": {ID: "tx-gp-fail", PlayerID: "p-gp", Name: "FailHero", Money: 10000},
		}
		repo := newMockHomeRepo(chars)
		gpErr := errors.New("database connection refused during guild points add")
		gp := &mockGuildPoints{err: gpErr}
		tmr := &mockTimer{}
		runner := &mockTransactionRunner{chars: chars}

		svc, err := newHomeTestService(
			repo,
			&mockCharReader{chars: chars},
			WithNowFunc(func() time.Time { return fixedTime }),
			WithGuildPoints(gp),
			WithTimer(tmr),
			WithTransactionRunner(runner),
		)
		if err != nil {
			t.Fatalf("NewService failed: %v", err)
		}

		_, err = svc.BuildHouse(ctx, "tx-gp-fail", "town1", "001")
		if err == nil {
			t.Fatal("expected error on guild points failure, got nil")
		}
		if !errors.Is(err, gpErr) {
			t.Errorf("expected error %v, got %v", gpErr, err)
		}
		if chars["tx-gp-fail"].Money != 10000 {
			t.Errorf("expected money to remain 10000, got %d", chars["tx-gp-fail"].Money)
		}
		if _, exists := repo.homes["tx-gp-fail"]; exists {
			t.Error("expected house not to be saved in repository")
		}
		if len(tmr.locks) != 0 {
			t.Errorf("expected no timer locks set on failure, got %v", tmr.locks)
		}
	})

	t.Run("save home failure aborts transaction and rolls back money", func(t *testing.T) {
		chars := map[string]corecharacter.Character{
			"tx-save-fail": {ID: "tx-save-fail", PlayerID: "p-save", Name: "SaveFailHero", Money: 10000},
		}
		repo := newMockHomeRepo(chars)
		saveErr := errors.New("disk full on home save")
		repo.saveHomeErr = saveErr
		gp := &mockGuildPoints{}
		tmr := &mockTimer{}
		runner := &mockTransactionRunner{chars: chars}

		svc, err := newHomeTestService(
			repo,
			&mockCharReader{chars: chars},
			WithNowFunc(func() time.Time { return fixedTime }),
			WithGuildPoints(gp),
			WithTimer(tmr),
			WithTransactionRunner(runner),
		)
		if err != nil {
			t.Fatalf("NewService failed: %v", err)
		}

		_, err = svc.BuildHouse(ctx, "tx-save-fail", "town1", "001")
		if err == nil {
			t.Fatal("expected error on save home failure, got nil")
		}
		if !errors.Is(err, saveErr) {
			t.Errorf("expected error %v, got %v", saveErr, err)
		}
		if chars["tx-save-fail"].Money != 10000 {
			t.Errorf("expected money to remain 10000, got %d", chars["tx-save-fail"].Money)
		}
		if len(tmr.locks) != 0 {
			t.Errorf("expected no timer locks set on failure, got %v", tmr.locks)
		}
	})

	t.Run("build house without guild points registrar succeeds", func(t *testing.T) {
		chars := map[string]corecharacter.Character{
			"tx-nogp": {ID: "tx-nogp", PlayerID: "p-nogp", Name: "NoGPHero", Money: 10000},
		}
		repo := newMockHomeRepo(chars)
		tmr := &mockTimer{}
		runner := &mockTransactionRunner{chars: chars}

		svc, err := newHomeTestService(
			repo,
			&mockCharReader{chars: chars},
			WithNowFunc(func() time.Time { return fixedTime }),
			WithTimer(tmr),
			WithTransactionRunner(runner),
		)
		if err != nil {
			t.Fatalf("NewService failed: %v", err)
		}

		res, err := svc.BuildHouse(ctx, "tx-nogp", "town1", "001")
		if err != nil {
			t.Fatalf("BuildHouse without guildPoints registrar failed: %v", err)
		}
		if res.OwnerName != "NoGPHero" {
			t.Errorf("expected OwnerName NoGPHero, got %s", res.OwnerName)
		}
		if chars["tx-nogp"].Money != 9500 {
			t.Errorf("expected 9500 gold remaining, got %d", chars["tx-nogp"].Money)
		}
		if _, exists := repo.homes["tx-nogp"]; !exists {
			t.Error("expected house to be saved in repository")
		}
	})

	t.Run("get home read failure aborts transaction without overwriting existing home or charging gold", func(t *testing.T) {
		chars := map[string]corecharacter.Character{
			"tx-read-fail": {ID: "tx-read-fail", PlayerID: "p-read", Name: "ReadFailHero", Money: 10000},
		}
		repo := newMockHomeRepo(chars)
		exp := fixedTime.Add(72 * time.Hour)
		repo.homes["tx-read-fail"] = CharacterHome{
			CharacterID: "tx-read-fail",
			TownID:      "town2",
			HouseStyle:  "005",
			ExpiresAt:   &exp,
			BgImg:       "saved-wallpaper",
			UpdatedAt:   fixedTime,
		}
		readErr := errors.New("database read error on get home")
		repo.getHomeErr = readErr
		gp := &mockGuildPoints{}
		tmr := &mockTimer{}
		runner := &mockTransactionRunner{chars: chars}

		svc, err := newHomeTestService(
			repo,
			&mockCharReader{chars: chars},
			WithNowFunc(func() time.Time { return fixedTime }),
			WithGuildPoints(gp),
			WithTimer(tmr),
			WithTransactionRunner(runner),
		)
		if err != nil {
			t.Fatalf("NewService failed: %v", err)
		}

		_, err = svc.BuildHouse(ctx, "tx-read-fail", "town1", "001")
		if !errors.Is(err, readErr) {
			t.Fatalf("expected error %v, got %v", readErr, err)
		}
		if chars["tx-read-fail"].Money != 10000 {
			t.Errorf("expected money to remain 10000, got %d", chars["tx-read-fail"].Money)
		}
		saved := repo.homes["tx-read-fail"]
		if saved.TownID != "town2" || saved.HouseStyle != "005" || saved.BgImg != "saved-wallpaper" {
			t.Errorf("existing home was overwritten: %+v", saved)
		}
		if gp.points["tx-read-fail"] != 0 {
			t.Errorf("expected 0 guild points, got %d", gp.points["tx-read-fail"])
		}
		if len(tmr.locks) != 0 {
			t.Errorf("expected no timer locks set on failure, got %v", tmr.locks)
		}
	})
}

func TestSetCharacterColorKeepsConcurrentResourceUpdates(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	// stale is the snapshot the color change read first; db holds the state
	// after a concurrent reward committed 50G.
	stale := map[string]corecharacter.Character{
		"char-1": {ID: "char-1", PlayerID: "player-1", Name: "Hero", Money: 100, Color: corecharacter.DefaultColor},
	}
	db := map[string]corecharacter.Character{
		"char-1": {ID: "char-1", PlayerID: "player-1", Name: "Hero", Money: 150, Color: corecharacter.DefaultColor},
	}
	svc, err := newHomeTestService(
		newMockHomeRepo(stale),
		&mockCharReader{chars: stale},
		WithCharacterUpdater(&mockCharUpdater{chars: db}),
		WithTransactionRunner(&mockTransactionRunner{chars: db}),
	)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	t.Run("valid color keeps concurrent gold", func(t *testing.T) {
		if applied, err := svc.SetCharacterColor(ctx, "char-1", "＠からー>#123456 "); err != nil || applied != "#123456" {
			t.Fatalf("SetCharacterColor = %q, %v", applied, err)
		}
		got := db["char-1"]
		if got.Money != 150 {
			t.Errorf("expected money 150 after color change, got %d", got.Money)
		}
		if got.Color != "#123456" {
			t.Errorf("expected color #123456, got %s", got.Color)
		}
	})

	t.Run("invalid color leaves character unchanged", func(t *testing.T) {
		before := db["char-1"]
		if _, err := svc.SetCharacterColor(ctx, "char-1", "invalid"); !errors.Is(err, corecharacter.ErrInvalidColor) {
			t.Fatalf("expected ErrInvalidColor, got %v", err)
		}
		if db["char-1"].Money != before.Money || db["char-1"].Color != before.Color {
			t.Errorf("expected character unchanged, got %+v", db["char-1"])
		}
	})
}

func TestSetCharacterColorRequiresTransactionRunner(t *testing.T) {
	t.Parallel()
	chars := map[string]corecharacter.Character{
		"char-1": {ID: "char-1", PlayerID: "player-1", Name: "Hero", Money: 100, Color: corecharacter.DefaultColor},
	}
	svc, err := newHomeTestService(
		newMockHomeRepo(chars),
		&mockCharReader{chars: chars},
		WithCharacterUpdater(&mockCharUpdater{chars: chars}),
	)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	if _, err := svc.SetCharacterColor(context.Background(), "char-1", "#123456"); !errors.Is(err, ErrTransactionRunnerRequired) {
		t.Fatalf("expected ErrTransactionRunnerRequired, got %v", err)
	}
	if chars["char-1"].Color != corecharacter.DefaultColor {
		t.Errorf("expected color unchanged, got %s", chars["char-1"].Color)
	}
}

func TestSetCharacterColorUnknownCharacter(t *testing.T) {
	t.Parallel()
	chars := map[string]corecharacter.Character{}
	svc, err := newHomeTestService(
		newMockHomeRepo(chars),
		&mockCharReader{chars: chars},
		WithCharacterUpdater(&mockCharUpdater{chars: chars}),
		WithTransactionRunner(&mockTransactionRunner{chars: chars}),
	)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	if _, err := svc.SetCharacterColor(context.Background(), "missing", "#123456"); !errors.Is(err, ErrCharacterNotFound) {
		t.Fatalf("expected ErrCharacterNotFound, got %v", err)
	}
}

// rowLockTxProvider serializes transactions, which is what SELECT ... FOR UPDATE
// does for a single character row.
type rowLockTxProvider struct {
	mu        sync.Mutex
	contended chan struct{}
}

func (p *rowLockTxProvider) RunInTx(ctx context.Context, fn func(ctx context.Context) error) error {
	if !p.mu.TryLock() {
		if p.contended != nil {
			close(p.contended)
		}
		p.mu.Lock()
	}
	defer p.mu.Unlock()
	return fn(ctx)
}

// barrierCharRepo pauses the first FindByIDForUpdate call after it has read the
// character, so the test can start a concurrent reward while the color change
// holds the row lock.
type barrierCharRepo struct {
	chars   map[string]corecharacter.Character
	locked  chan struct{}
	release chan struct{}
	paused  bool
}

func (r *barrierCharRepo) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	char, ok := r.chars[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return char, nil
}

func (r *barrierCharRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	char, err := r.FindByID(ctx, id)
	if err != nil {
		return char, err
	}
	if !r.paused {
		r.paused = true
		close(r.locked)
		<-r.release
	}
	return char, nil
}

func (r *barrierCharRepo) Update(_ context.Context, char corecharacter.Character) error {
	r.chars[char.ID] = char
	return nil
}

type barrierInvRepo struct{}

func (barrierInvRepo) FindByCharacterID(context.Context, string) (coreinventory.Inventory, error) {
	return coreinventory.Inventory{}, nil
}

func (barrierInvRepo) FindByCharacterIDForUpdate(context.Context, string) (coreinventory.Inventory, error) {
	return coreinventory.Inventory{}, nil
}

func (barrierInvRepo) Save(context.Context, coreinventory.Inventory) error {
	return nil
}

func TestSetCharacterColorBarrierSerializesWithReward(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	txProvider := &rowLockTxProvider{contended: make(chan struct{})}
	repo := &barrierCharRepo{
		chars: map[string]corecharacter.Character{
			"char-1": {ID: "char-1", PlayerID: "player-1", Name: "Hero", Money: 100, Color: corecharacter.DefaultColor},
		},
		locked:  make(chan struct{}),
		release: make(chan struct{}),
	}
	eco, err := economy.NewService(repo, barrierInvRepo{}, economy.WithTransactionProvider(txProvider))
	if err != nil {
		t.Fatalf("economy.NewService failed: %v", err)
	}
	svc, err := newHomeTestService(newMockHomeRepo(), repo, WithTransactionRunner(eco))
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	colorErr := make(chan error, 1)
	go func() {
		_, err := svc.SetCharacterColor(ctx, "char-1", "#123456")
		colorErr <- err
	}()
	select {
	case <-repo.locked:
	case <-time.After(5 * time.Second):
		t.Fatal("color change did not lock the character row")
	}

	rewardErr := make(chan error, 1)
	go func() {
		_, err := eco.ExecuteTransaction(ctx, economy.TransactionRequest{
			CharacterID: "char-1",
			Grant:       economy.ResourceGrant{Gold: 50},
		}, func(*economy.TxContext) error { return nil })
		rewardErr <- err
	}()
	select {
	case <-txProvider.contended:
	case <-time.After(5 * time.Second):
		t.Fatal("reward transaction did not contend on the character row lock")
	}
	select {
	case err := <-rewardErr:
		t.Fatalf("reward transaction completed while color change held the row lock: %v", err)
	default:
	}
	close(repo.release)

	if err := <-colorErr; err != nil {
		t.Fatalf("SetCharacterColor failed: %v", err)
	}
	if err := <-rewardErr; err != nil {
		t.Fatalf("reward transaction failed: %v", err)
	}
	got := repo.chars["char-1"]
	if got.Money != 150 {
		t.Errorf("expected money 150 after reward, got %d", got.Money)
	}
	if got.Color != "#123456" {
		t.Errorf("expected color #123456, got %s", got.Color)
	}
}

func TestNewServiceRequiresTransactionProvider(t *testing.T) {
	if _, err := NewService(newMockHomeRepo(), &mockCharReader{}); err == nil {
		t.Fatal("accepted missing transaction provider")
	}
}
