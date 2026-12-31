package eventplaza

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/testutil/valkeytest"
)

type mockSortedSetStore struct {
	mu      sync.Mutex
	members map[string]float64
	fail    string
	aborts  int
}

func newTestTracker(t *testing.T, client valkey.Client) *ValkeyPresenceTracker {
	t.Helper()
	tracker, err := NewValkeyPresenceTracker(client)
	if err != nil {
		t.Fatal(err)
	}
	return tracker
}

func newMockSortedSetStore() *mockSortedSetStore {
	return &mockSortedSetStore{members: make(map[string]float64)}
}

func (s *mockSortedSetStore) Client() valkey.Client {
	client := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(ctx context.Context, cmd valkey.Completed) valkey.ValkeyResult {
		args := cmd.Commands()
		if s.fail == args[0] {
			return valkeytest.MakeErrorResult(errors.New("store unavailable"))
		}
		if args[0] == "ZRANGE" {
			keys := make([]string, 0, len(s.members))
			for key := range s.members {
				keys = append(keys, key)
			}
			slices.Sort(keys)
			values := make([]string, 0, 2*len(keys))
			for _, key := range keys {
				values = append(values, key, strconv.FormatFloat(s.members[key], 'f', -1, 64))
			}
			return valkeytest.MakeStringSliceResult(values)
		}
		return valkeytest.MakeOKResult()
	}))
	client.DedicatedFn = func(fn func(valkey.DedicatedClient) error) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		dedicated := valkeytest.NewMockClient(valkeytest.WithDoHandler(client.DoFn), valkeytest.WithDoMultiHandler(client.DoMultiFn))
		return dedicated.Dedicated(fn)
	}
	client.DoMultiFn = func(ctx context.Context, commands ...valkey.Completed) []valkey.ValkeyResult {
		results := make([]valkey.ValkeyResult, len(commands))
		for i := range results {
			results[i] = valkeytest.MakeOKResult()
		}
		if s.aborts > 0 {
			s.aborts--
			results[len(results)-1] = valkeytest.MakeNilResult()
			return results
		}
		for _, cmd := range commands {
			args := cmd.Commands()
			if s.fail == args[0] {
				results[len(results)-1] = valkeytest.MakeErrorResult(errors.New("store unavailable"))
				return results
			}
		}
		for _, cmd := range commands {
			args := cmd.Commands()
			switch args[0] {
			case "DEL":
				clear(s.members)
			case "ZADD":
				for i := 2; i < len(args); i += 2 {
					score, err := strconv.ParseFloat(args[i], 64)
					if err != nil {
						panic(err)
					}
					s.members[args[i+1]] = score
				}
			}
		}
		results[len(results)-1] = valkeytest.MakeIntSliceResult([]int64{1})
		return results
	}
	return client
}

func noVisitors(context.Context) (int, error) { return 0, nil }

// visitPlaza runs one request's visit and returns the crowd rows before it, the
// selected tier and the rows it left.
func visitPlaza(t *testing.T, svc *Service, store *mockSortedSetStore) (stored, tier, left int) {
	t.Helper()
	stored = len(store.members)
	visitCtx, present, err := svc.Visit(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	tier, _ = visitTier(visitCtx)
	if present != (tier > 0) {
		t.Fatalf("present = %v, want %v for tier %d", present, tier > 0, tier)
	}
	return stored, tier, len(store.members)
}

func newTrackedService(t *testing.T, store *mockSortedSetStore, clock *mockClock) *Service {
	t.Helper()
	svc, err := NewService(newTestTracker(t, store.Client()), noVisitors, newMemoryCharacterRepo(), newMemoryInventoryRepo(), withStubs,
		WithClock(clock), WithTransactionProvider(noopTxProvider{}))
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func TestMerchantSnapshotBeforeCleanup(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 18, 0, 0, 0, 0, time.UTC)
	for count, want := range map[int]int{9: 0, 10: 1, 19: 1, 20: 2, 29: 2, 30: 3} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			store := newMockSortedSetStore()
			tracker := newTestTracker(t, store.Client())
			for i := 0; i < count; i++ {
				if err := tracker.AppendCrowd(ctx, []Presence{{Name: fmt.Sprint(i), Marker: now.Add(-PresenceWindow - time.Second)}}); err != nil {
					t.Fatal(err)
				}
			}
			svc := newTrackedService(t, store, &mockClock{now: now})
			merchant := min(want, 1)
			if _, tier, left := visitPlaza(t, svc, store); tier != want || left != merchant {
				t.Fatalf("first visit: tier=%d left=%d, want %d/%d", tier, left, want, merchant)
			}
			if _, tier, _ := visitPlaza(t, svc, store); tier != 0 {
				t.Fatalf("after cleanup: tier=%d", tier)
			}
		})
	}
}

func TestPresenceGraceDuplicatesAndStaggeredDeparture(t *testing.T) {
	ctx := context.Background()
	clock := &mockClock{now: time.Date(2026, 10, 18, 0, 0, 0, 0, time.UTC)}
	start := clock.now
	store := newMockSortedSetStore()
	tracker := newTestTracker(t, store.Client())
	// The later duplicate must not extend the first retained guest's lifetime.
	if err := tracker.AppendCrowd(ctx, []Presence{
		{Name: "Guest", Marker: start.Add(time.Hour)}, {Name: "Guest", Marker: start.Add(7199 * time.Second)},
		{Name: "Decoration", Marker: start.Add(7199 * time.Second)},
	}); err != nil {
		t.Fatal(err)
	}
	svc := newTrackedService(t, store, clock)
	for _, step := range []struct {
		elapsed time.Duration
		active  int
	}{
		{time.Hour + PresenceWindow, 2},
		{time.Hour + PresenceWindow + time.Second, 1},
		{7199*time.Second + PresenceWindow, 1},
		{7200*time.Second + PresenceWindow, 0},
	} {
		clock.now = start.Add(step.elapsed)
		if _, _, left := visitPlaza(t, svc, store); left != step.active {
			t.Fatalf("at %v: active=%d, want %d", step.elapsed, left, step.active)
		}
	}
	if len(store.members) != 0 {
		t.Fatal("empty plaza key still contains records")
	}
}

func TestMerchantRowContributesToNextSelection(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	store := newMockSortedSetStore()
	tracker := newTestTracker(t, store.Client())
	// Ten stored rows collapse to nine guests plus the newly added merchant.
	crowd := make([]Presence, 0, 10)
	for i := 0; i < 9; i++ {
		crowd = append(crowd, Presence{Name: fmt.Sprint("guest", i), Marker: now.Add(time.Hour)})
	}
	crowd = append(crowd, crowd[0])
	if err := tracker.AppendCrowd(ctx, crowd); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		stored, err := tracker.Visit(ctx, 0, now)
		if err != nil || stored != 10 || len(store.members) != 10 {
			t.Fatalf("visit %d: stored=%d left=%d err=%v", i, stored, len(store.members), err)
		}
	}
}

func TestValkeyPresenceTrackerErrorsAndRetries(t *testing.T) {
	for _, command := range []string{"WATCH", "ZRANGE", "ZADD", "EXEC"} {
		t.Run(command, func(t *testing.T) {
			store := newMockSortedSetStore()
			store.fail = command
			tracker := newTestTracker(t, store.Client())
			if _, err := tracker.Visit(context.Background(), 10, time.Now()); err == nil {
				t.Fatal("store error suppressed")
			}
		})
	}
	store := newMockSortedSetStore()
	store.aborts = 16
	tracker := newTestTracker(t, store.Client())
	if _, err := tracker.Visit(context.Background(), 10, time.Now()); err != nil {
		t.Fatal(err)
	}
	if len(store.members) != 1 {
		t.Fatal("retry duplicated/lost presence")
	}
	tracker.retryLimit = 4
	store.aborts = 4
	if _, err := tracker.Visit(context.Background(), 0, time.Now()); err == nil {
		t.Fatal("contention limit ignored")
	}
}

func TestValkeyPresenceTrackerRejectsMalformedMembers(t *testing.T) {
	now := time.Now().UTC()
	for _, tc := range []struct {
		name   string
		member string
	}{
		{name: "unprefixed", member: "hero"},
		{name: "legacy colon format", member: "banquet:old:npc:0"},
		{name: "wrong version", member: "v2:00000000000000000000:hero"},
		{name: "missing name separator", member: "v1:00000000000000000000"},
		{name: "empty ordinal", member: "v1::hero"},
		{name: "non-numeric ordinal", member: "v1:abc:hero"},
		{name: "negative ordinal", member: "v1:-1:hero"},
		{name: "empty name", member: "v1:00000000000000000000:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := newMockSortedSetStore()
			store.members[tc.member] = float64(now.Unix())
			tracker := newTestTracker(t, store.Client())
			if _, err := tracker.Rows(context.Background()); err == nil {
				t.Fatalf("Rows accepted malformed member %q", tc.member)
			}
			if _, err := tracker.Visit(context.Background(), 0, now); err == nil {
				t.Fatalf("Visit accepted malformed member %q", tc.member)
			}
			if len(store.members) != 1 {
				t.Fatalf("malformed member mutated store: %v", store.members)
			}
			if _, ok := store.members[tc.member]; !ok {
				t.Fatalf("malformed member %q was deleted on error", tc.member)
			}
		})
	}
}

func TestValkeyPresenceTrackerClosesSocketWhenUnwatchFails(t *testing.T) {
	closed := false
	client := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(ctx context.Context, cmd valkey.Completed) valkey.ValkeyResult {
		switch cmd.Commands()[0] {
		case "ZRANGE":
			return valkeytest.MakeStringSliceResult(nil)
		case "EXEC":
			return valkeytest.MakeIntSliceResult([]int64{1})
		case "UNWATCH":
			return valkeytest.MakeErrorResult(context.Canceled)
		default:
			return valkeytest.MakeOKResult()
		}
	}))
	client.CloseFn = func() { closed = true }
	tracker := newTestTracker(t, client)
	if _, err := tracker.Visit(context.Background(), 10, time.Now()); err != nil {
		t.Fatal(err)
	}
	if !closed {
		t.Fatal("socket with uncleared WATCH was returned to the pool")
	}
}
