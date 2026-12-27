package maintenance_test

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/maintenance"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/valkeytest"
)

type countingFallbackRepo struct {
	mu           sync.Mutex
	status       maintenance.Status
	getCalls     int64
	setCalls     int64
	failGetCalls bool
	failSetCalls bool
	onGet        func()
}

func (c *countingFallbackRepo) GetStatus(ctx context.Context) (maintenance.Status, error) {
	atomic.AddInt64(&c.getCalls, 1)
	c.mu.Lock()
	fail := c.failGetCalls
	st := c.status
	hook := c.onGet
	c.mu.Unlock()
	if hook != nil {
		hook()
	}
	if fail {
		return maintenance.Status{}, errors.New("db connection failure")
	}
	return st, nil
}

func (c *countingFallbackRepo) SetStatus(ctx context.Context, status maintenance.Status) error {
	atomic.AddInt64(&c.setCalls, 1)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.failSetCalls {
		return errors.New("db write failure")
	}
	c.status = status
	return nil
}

type fakeValkeyEntry struct {
	value   string
	expires time.Time
	hasTTL  bool
}

type fakeValkeyStore struct {
	mu      sync.Mutex
	now     time.Time
	entries map[string]fakeValkeyEntry
	failGet error
	failSet error
	failDel error
}

func newFakeValkeyStore(now time.Time) *fakeValkeyStore {
	return &fakeValkeyStore{
		now:     now,
		entries: make(map[string]fakeValkeyEntry),
	}
}

func (s *fakeValkeyStore) client() *valkeytest.MockClient {
	return valkeytest.NewMockClient(valkeytest.WithDoHandler(func(ctx context.Context, cmd valkey.Completed) valkey.ValkeyResult {
		if err := ctx.Err(); err != nil {
			return valkeytest.MakeErrorResult(err)
		}
		args := cmd.Commands()
		if len(args) == 0 {
			return valkeytest.MakeErrorResult(errors.New("empty command"))
		}

		s.mu.Lock()
		defer s.mu.Unlock()

		switch args[0] {
		case "GET":
			if s.failGet != nil {
				return valkeytest.MakeErrorResult(s.failGet)
			}
			entry, ok := s.entries[args[1]]
			if !ok || (entry.hasTTL && !s.now.Before(entry.expires)) {
				delete(s.entries, args[1])
				return valkeytest.MakeNilResult()
			}
			return valkeytest.MakeStringResult(entry.value)
		case "SET":
			if s.failSet != nil {
				return valkeytest.MakeErrorResult(s.failSet)
			}
			key, val := args[1], args[2]
			var nx bool
			var ttl time.Duration
			var hasTTL bool
			for i := 3; i < len(args); i++ {
				switch args[i] {
				case "NX":
					nx = true
				case "PX":
					if i+1 < len(args) {
						ms, err := strconv.ParseInt(args[i+1], 10, 64)
						if err == nil {
							ttl = time.Duration(ms) * time.Millisecond
							hasTTL = true
						}
						i++
					}
				case "EX":
					if i+1 < len(args) {
						sec, err := strconv.ParseInt(args[i+1], 10, 64)
						if err == nil {
							ttl = time.Duration(sec) * time.Second
							hasTTL = true
						}
						i++
					}
				}
			}
			if nx {
				if existing, ok := s.entries[key]; ok && (!existing.hasTTL || s.now.Before(existing.expires)) {
					return valkeytest.MakeNilResult()
				}
			}
			entry := fakeValkeyEntry{value: val, hasTTL: hasTTL}
			if hasTTL {
				entry.expires = s.now.Add(ttl)
			}
			s.entries[key] = entry
			return valkeytest.MakeOKResult()
		case "DEL":
			if s.failDel != nil {
				return valkeytest.MakeErrorResult(s.failDel)
			}
			var deleted int64
			for _, k := range args[1:] {
				if _, ok := s.entries[k]; ok {
					delete(s.entries, k)
					deleted++
				}
			}
			return valkeytest.MakeIntResult(deleted)
		default:
			return valkeytest.MakeErrorResult(errors.New("unsupported command: " + args[0]))
		}
	}))
}

func (s *fakeValkeyStore) advance(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = s.now.Add(d)
}

func TestValkeyRepository_MemoryCache_AvoidsFallbackQueries(t *testing.T) {
	ctx := context.Background()
	store := newFakeValkeyStore(time.Unix(1_700_000_000, 0))
	fallback := &countingFallbackRepo{
		status: maintenance.Status{
			Enabled:   true,
			Message:   "Scheduled maintenance in progress",
			UpdatedAt: time.Now().UTC(),
		},
	}

	repo := maintenance.NewValkeyRepository(store.client(), fallback,
		maintenance.WithMemoryCacheTTL(500*time.Millisecond),
	)

	// First call queries fallback
	st1, err := repo.GetStatus(ctx)
	if err != nil {
		t.Fatalf("first GetStatus failed: %v", err)
	}
	if !st1.Enabled || st1.Message != "Scheduled maintenance in progress" {
		t.Errorf("unexpected status: %+v", st1)
	}
	if atomic.LoadInt64(&fallback.getCalls) != 1 {
		t.Errorf("expected 1 call to fallback, got %d", atomic.LoadInt64(&fallback.getCalls))
	}

	// Subsequent 10 calls within TTL do NOT query fallback
	for i := 0; i < 10; i++ {
		st, err := repo.GetStatus(ctx)
		if err != nil {
			t.Fatalf("call %d failed: %v", i, err)
		}
		if !st.Enabled {
			t.Errorf("expected enabled=true")
		}
	}

	if calls := atomic.LoadInt64(&fallback.getCalls); calls != 1 {
		t.Errorf("expected still exactly 1 call to fallback, got %d", calls)
	}

	// Once memory and Valkey hold no entry, the fallback is queried again
	repo.InvalidateMemoryCache()
	store.advance(maintenance.DefaultValkeyCacheTTL)
	_, _ = repo.GetStatus(ctx)
	if calls := atomic.LoadInt64(&fallback.getCalls); calls != 2 {
		t.Errorf("expected 2 calls to fallback after cache invalidation, got %d", calls)
	}
}

func TestValkeyRepository_SetStatus_UpdatesImmediately(t *testing.T) {
	ctx := context.Background()
	store := newFakeValkeyStore(time.Unix(1_700_000_000, 0))
	fallback := &countingFallbackRepo{
		status: maintenance.Status{
			Enabled:   false,
			Message:   "System is operating normally.",
			UpdatedAt: time.Now().UTC(),
		},
	}

	repo := maintenance.NewValkeyRepository(store.client(), fallback,
		maintenance.WithMemoryCacheTTL(10*time.Second),
	)

	// Pre-populate memory cache
	_, _ = repo.GetStatus(ctx)

	// Update status
	endTime := time.Now().Add(time.Hour).UTC()
	newStatus := maintenance.Status{
		Enabled:          true,
		Message:          "Admin emergency shutdown",
		EstimatedEndTime: &endTime,
		UpdatedAt:        time.Now().UTC(),
	}

	if err := repo.SetStatus(ctx, newStatus); err != nil {
		t.Fatalf("SetStatus failed: %v", err)
	}

	// Verify fallback received update
	if atomic.LoadInt64(&fallback.setCalls) != 1 {
		t.Errorf("expected 1 set call to fallback")
	}

	// Immediately check GetStatus: must return newStatus without waiting for TTL
	got, err := repo.GetStatus(ctx)
	if err != nil {
		t.Fatalf("GetStatus failed: %v", err)
	}
	if !got.Enabled || got.Message != "Admin emergency shutdown" {
		t.Errorf("expected immediate update, got: %+v", got)
	}
}

func TestValkeyRepository_GetStatus_FailsWhileEitherStoreIsDown(t *testing.T) {
	ctx := context.Background()
	store := newFakeValkeyStore(time.Unix(1_700_000_000, 0))
	fallback := &countingFallbackRepo{status: maintenance.Status{Enabled: true, Message: "Maintenance"}}
	repo := maintenance.NewValkeyRepository(store.client(), fallback, maintenance.WithMemoryCacheTTL(0))
	setDown := func(valkeyErr error, dbDown bool) {
		store.mu.Lock()
		store.failGet = valkeyErr
		store.mu.Unlock()
		fallback.mu.Lock()
		fallback.failGetCalls = dbDown
		fallback.mu.Unlock()
		store.advance(maintenance.DefaultValkeyCacheTTL)
	}
	valkeyDown := errors.New("valkey connection refused")
	for _, tc := range []struct {
		name      string
		valkeyErr error
		dbDown    bool
	}{{"valkey", valkeyDown, false}, {"mariadb", nil, true}} {
		setDown(nil, false)
		if st, err := repo.GetStatus(ctx); err != nil || !st.Enabled {
			t.Fatalf("%s: before the outage: %+v, %v", tc.name, st, err)
		}
		setDown(tc.valkeyErr, tc.dbDown)
		calls := atomic.LoadInt64(&fallback.getCalls)
		if st, err := repo.GetStatus(ctx); err == nil {
			t.Fatalf("%s: outage reported a status: %+v", tc.name, st)
		} else if tc.valkeyErr != nil && (!errors.Is(err, valkeyDown) || atomic.LoadInt64(&fallback.getCalls) != calls) {
			t.Fatalf("%s: outage read the other store: %v", tc.name, err)
		}
		setDown(nil, false)
		if st, err := repo.GetStatus(ctx); err != nil || !st.Enabled {
			t.Fatalf("%s: after recovery: %+v, %v", tc.name, st, err)
		}
	}
}

func TestValkeyRepository_GetStatus_FailsWhenBackfillFails(t *testing.T) {
	store := newFakeValkeyStore(time.Unix(1_700_000_000, 0))
	store.failSet = errors.New("valkey SET failed")
	repo := maintenance.NewValkeyRepository(store.client(), &countingFallbackRepo{status: maintenance.Status{Enabled: true}})
	for range 2 { // the unsaved status must not be remembered either
		if st, err := repo.GetStatus(context.Background()); !errors.Is(err, store.failSet) || st.Enabled {
			t.Fatalf("got %+v, %v", st, err)
		}
	}
}

func TestNewValkeyRepository_RequiresBothStores(t *testing.T) {
	client := newFakeValkeyStore(time.Unix(0, 0)).client()
	for name, construct := range map[string]func(){
		"client": func() { maintenance.NewValkeyRepository(nil, &countingFallbackRepo{}) },
		"store":  func() { maintenance.NewValkeyRepository(client, nil) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("expected nil %s to be rejected", name)
				}
			}()
			construct()
		}()
	}
}

func TestValkeyRepository_SetStatus_ValkeyFailureEvictsAndPropagatesError(t *testing.T) {
	ctx := context.Background()
	store := newFakeValkeyStore(time.Unix(1_700_000_000, 0))
	fallback := &countingFallbackRepo{
		status: maintenance.Status{
			Enabled:   true,
			Message:   "Initial maintenance",
			UpdatedAt: time.Now().UTC(),
		},
	}

	writer := maintenance.NewValkeyRepository(store.client(), fallback,
		maintenance.WithMemoryCacheTTL(10*time.Second),
	)
	peer := maintenance.NewValkeyRepository(store.client(), fallback,
		maintenance.WithMemoryCacheTTL(0),
	)

	// Seed Valkey and writer memory cache with Enabled=true.
	if st, err := writer.GetStatus(ctx); err != nil || !st.Enabled {
		t.Fatalf("initial GetStatus: st=%+v err=%v", st, err)
	}

	// Simulate transient Valkey SET failure while DEL succeeds.
	valkeyErr := errors.New("valkey SET failed")
	store.mu.Lock()
	store.failSet = valkeyErr
	store.mu.Unlock()

	updated := maintenance.Status{
		Enabled:   false,
		Message:   "System is operating normally.",
		UpdatedAt: time.Now().UTC(),
	}
	if err := writer.SetStatus(ctx, updated); !errors.Is(err, valkeyErr) {
		t.Fatalf("expected SetStatus to return valkey error, got: %v", err)
	}

	// Both writer (memory cache invalidated) and peer must converge to MariaDB's updated status.
	store.mu.Lock()
	store.failSet = nil
	store.mu.Unlock()

	for name, r := range map[string]*maintenance.ValkeyRepository{"writer": writer, "peer": peer} {
		st, err := r.GetStatus(ctx)
		if err != nil {
			t.Fatalf("%s GetStatus failed: %v", name, err)
		}
		if st.Enabled || st.Message != updated.Message {
			t.Errorf("%s did not converge to fallback status: got=%+v want=%+v", name, st, updated)
		}
	}
}

func TestValkeyRepository_SetStatus_CancelledContextStillEvictsStaleValkeyEntry(t *testing.T) {
	store := newFakeValkeyStore(time.Unix(1_700_000_000, 0))
	fallback := &countingFallbackRepo{
		status: maintenance.Status{
			Enabled:   true,
			Message:   "Initial maintenance",
			UpdatedAt: time.Now().UTC(),
		},
	}

	repo := maintenance.NewValkeyRepository(store.client(), fallback,
		maintenance.WithMemoryCacheTTL(10*time.Second),
	)

	// Seed Valkey with Enabled=true.
	if st, err := repo.GetStatus(context.Background()); err != nil || !st.Enabled {
		t.Fatalf("initial GetStatus: st=%+v err=%v", st, err)
	}

	// Cancel caller ctx before SetStatus so Valkey SET fails with context.Canceled,
	// while best-effort DEL runs on a detached bounded context and evicts the stale key.
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()

	updated := maintenance.Status{
		Enabled:   false,
		Message:   "System is operating normally.",
		UpdatedAt: time.Now().UTC(),
	}
	if err := repo.SetStatus(canceledCtx, updated); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled from SetStatus, got: %v", err)
	}

	got, err := repo.GetStatus(context.Background())
	if err != nil {
		t.Fatalf("GetStatus after cancelled SetStatus failed: %v", err)
	}
	if got.Enabled || got.Message != updated.Message {
		t.Errorf("expected stale Valkey entry to be evicted despite cancelled caller ctx: got=%+v want=%+v", got, updated)
	}
}

func TestValkeyRepository_SetStatus_ValkeySetAndDelFail_BoundedTTLConverges(t *testing.T) {
	ctx := context.Background()
	store := newFakeValkeyStore(time.Unix(1_700_000_000, 0))
	fallback := &countingFallbackRepo{
		status: maintenance.Status{
			Enabled:   true,
			Message:   "Initial maintenance",
			UpdatedAt: time.Now().UTC(),
		},
	}

	valkeyTTL := 5 * time.Second
	repo := maintenance.NewValkeyRepository(store.client(), fallback,
		maintenance.WithMemoryCacheTTL(0),
		maintenance.WithValkeyCacheTTL(valkeyTTL),
	)

	// Populate Valkey with Enabled=true and bounded TTL.
	if st, err := repo.GetStatus(ctx); err != nil || !st.Enabled {
		t.Fatalf("initial GetStatus: st=%+v err=%v", st, err)
	}

	// Simulate both SET and DEL failing so stale entry remains in Valkey until TTL expiry.
	store.mu.Lock()
	store.failSet = errors.New("valkey SET failed")
	store.failDel = errors.New("valkey DEL failed")
	store.mu.Unlock()

	updated := maintenance.Status{
		Enabled:   false,
		Message:   "System is operating normally.",
		UpdatedAt: time.Now().UTC(),
	}
	if err := repo.SetStatus(ctx, updated); err == nil {
		t.Fatalf("expected SetStatus to return error when Valkey SET fails")
	}

	// Recover Valkey writes and advance past the bounded TTL.
	store.mu.Lock()
	store.failSet = nil
	store.failDel = nil
	store.mu.Unlock()
	store.advance(valkeyTTL)

	st, err := repo.GetStatus(ctx)
	if err != nil {
		t.Fatalf("GetStatus after TTL expiry failed: %v", err)
	}
	if st.Enabled || st.Message != updated.Message {
		t.Errorf("expected convergence to MariaDB after TTL expiry, got=%+v want=%+v", st, updated)
	}
}

func TestValkeyRepository_GetStatus_BackfillRaceDoesNotOverwriteNewerSetStatus(t *testing.T) {
	ctx := context.Background()
	store := newFakeValkeyStore(time.Unix(1_700_000_000, 0))

	readEntered := make(chan struct{})
	allowBackfill := make(chan struct{})
	var hooked atomic.Bool

	fallback := &countingFallbackRepo{
		status: maintenance.Status{
			Enabled:   false,
			Message:   "Old status",
			UpdatedAt: time.Now().UTC(),
		},
		onGet: func() {
			if hooked.CompareAndSwap(false, true) {
				close(readEntered)
				<-allowBackfill
			}
		},
	}

	reader := maintenance.NewValkeyRepository(store.client(), fallback,
		maintenance.WithMemoryCacheTTL(0),
	)
	writer := maintenance.NewValkeyRepository(store.client(), fallback,
		maintenance.WithMemoryCacheTTL(0),
	)

	// 1. Reader misses Valkey and reads the old status from MariaDB, then pauses before backfilling.
	readDone := make(chan maintenance.Status, 1)
	go func() {
		st, err := reader.GetStatus(ctx)
		if err != nil {
			t.Errorf("reader GetStatus failed: %v", err)
		}
		readDone <- st
	}()

	<-readEntered

	// 2. Writer updates both MariaDB and Valkey to the new status while reader is paused.
	newer := maintenance.Status{
		Enabled:   true,
		Message:   "New maintenance",
		UpdatedAt: time.Now().UTC(),
	}
	if err := writer.SetStatus(ctx, newer); err != nil {
		t.Fatalf("writer SetStatus failed: %v", err)
	}

	// 3. Let reader finish its Valkey backfill (SET NX).
	close(allowBackfill)
	<-readDone

	// 4. Subsequent GetStatus must see the newer status, not the stale backfill.
	got, err := reader.GetStatus(ctx)
	if err != nil {
		t.Fatalf("post-race GetStatus failed: %v", err)
	}
	if !got.Enabled || got.Message != newer.Message {
		t.Errorf("stale backfill overwrote newer status: got=%+v want=%+v", got, newer)
	}
}

func TestValkeyRepository_RealValkeyIntegration(t *testing.T) {
	client := testutil.OpenValkey(t)

	ctx := context.Background()
	testKey := "party2:test:maintenance:status:" + id.New()
	t.Cleanup(func() {
		if err := client.Do(ctx, client.B().Del().Key(testKey).Build()).Error(); err != nil {
			t.Errorf("cleanup DEL %s: %v", testKey, err)
		}
	})

	fallback := &countingFallbackRepo{
		status: maintenance.Status{
			Enabled:   true,
			Message:   "Initial DB maintenance status",
			UpdatedAt: time.Now().UTC(),
		},
	}

	repo := maintenance.NewValkeyRepository(client, fallback,
		maintenance.WithKey(testKey),
		maintenance.WithMemoryCacheTTL(0), // test direct Valkey reads
	)

	// 1. Initial read: Valkey is empty -> should read fallback and backfill Valkey with bounded TTL
	st, err := repo.GetStatus(ctx)
	if err != nil {
		t.Fatalf("GetStatus: %v", err)
	}
	if !st.Enabled || st.Message != "Initial DB maintenance status" {
		t.Errorf("unexpected status from fallback: %+v", st)
	}
	if atomic.LoadInt64(&fallback.getCalls) != 1 {
		t.Errorf("expected 1 call to fallback, got %d", atomic.LoadInt64(&fallback.getCalls))
	}

	// Verify key and bounded TTL in Valkey
	rawJSON, err := client.Do(ctx, client.B().Get().Key(testKey).Build()).ToString()
	if err != nil {
		t.Fatalf("expected testKey in Valkey: %v", err)
	}
	pttl, err := client.Do(ctx, client.B().Pttl().Key(testKey).Build()).AsInt64()
	if err != nil {
		t.Fatalf("PTTL %s: %v", testKey, err)
	}
	if pttl <= 0 || time.Duration(pttl)*time.Millisecond > maintenance.DefaultValkeyCacheTTL {
		t.Errorf("expected bounded PTTL in (0, %v], got %dms", maintenance.DefaultValkeyCacheTTL, pttl)
	}
	var stored maintenance.Status
	if err := json.Unmarshal([]byte(rawJSON), &stored); err != nil {
		t.Fatalf("unmarshal Valkey JSON: %v", err)
	}
	if !stored.Enabled || stored.Message != "Initial DB maintenance status" {
		t.Errorf("unexpected stored JSON: %+v", stored)
	}

	// 2. Second read: should read directly from Valkey, fallback count remains 1
	st2, err := repo.GetStatus(ctx)
	if err != nil {
		t.Fatalf("second GetStatus: %v", err)
	}
	if !st2.Enabled || st2.Message != "Initial DB maintenance status" {
		t.Errorf("unexpected status from Valkey: %+v", st2)
	}
	if calls := atomic.LoadInt64(&fallback.getCalls); calls != 1 {
		t.Errorf("expected fallback calls to remain 1 (zero SQL on repeated reads), got %d", calls)
	}

	// 3. SetStatus: updates both fallback and Valkey with bounded TTL
	updatedStatus := maintenance.Status{
		Enabled:   false,
		Message:   "System is operating normally.",
		UpdatedAt: time.Now().UTC(),
	}
	if err := repo.SetStatus(ctx, updatedStatus); err != nil {
		t.Fatalf("SetStatus: %v", err)
	}
	pttlAfterSet, err := client.Do(ctx, client.B().Pttl().Key(testKey).Build()).AsInt64()
	if err != nil {
		t.Fatalf("PTTL after SetStatus: %v", err)
	}
	if pttlAfterSet <= 0 || time.Duration(pttlAfterSet)*time.Millisecond > maintenance.DefaultValkeyCacheTTL {
		t.Errorf("expected bounded PTTL after SetStatus in (0, %v], got %dms", maintenance.DefaultValkeyCacheTTL, pttlAfterSet)
	}

	st3, err := repo.GetStatus(ctx)
	if err != nil {
		t.Fatalf("GetStatus after update: %v", err)
	}
	if st3.Enabled {
		t.Errorf("expected enabled=false after update")
	}
	if calls := atomic.LoadInt64(&fallback.getCalls); calls != 1 {
		t.Errorf("expected fallback get calls to still be 1, got %d", calls)
	}

	// 4. Short TTL real expiry converges to fallback when Valkey has a stale value
	shortKey := "party2:test:maintenance:status:" + id.New()
	t.Cleanup(func() {
		_ = client.Do(ctx, client.B().Del().Key(shortKey).Build()).Error()
	})
	shortRepo := maintenance.NewValkeyRepository(client, fallback,
		maintenance.WithKey(shortKey),
		maintenance.WithMemoryCacheTTL(0),
		maintenance.WithValkeyCacheTTL(150*time.Millisecond),
	)
	if err := shortRepo.SetStatus(ctx, maintenance.Status{
		Enabled:   true,
		Message:   "Stale maintenance",
		UpdatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("shortRepo SetStatus: %v", err)
	}
	// Simulate MariaDB updated without Valkey update
	fallback.mu.Lock()
	fallback.status = updatedStatus
	fallback.mu.Unlock()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		got, err := shortRepo.GetStatus(ctx)
		if err != nil {
			t.Fatalf("shortRepo GetStatus: %v", err)
		}
		if !got.Enabled && got.Message == updatedStatus.Message {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("shortRepo did not converge to fallback after Valkey TTL expiry")
}
