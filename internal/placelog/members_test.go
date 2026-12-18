package placelog_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/valkeytest"
)

func TestMembersReadFailure(t *testing.T) {
	broken := placelog.NewMembers(valkeytest.NewMockClient(valkeytest.WithDoHandler(func(context.Context, valkey.Completed) valkey.ValkeyResult {
		return valkeytest.MakeErrorResult(errors.New("down"))
	})), 0)
	if _, err := broken.Read(context.Background(), placelog.Place{Kind: "facility", ID: "bank"}, time.Now()); err == nil {
		t.Fatal("store failure must not read as an empty member list")
	}
	if _, err := broken.Stored(context.Background(), placelog.Place{Kind: "facility", ID: "bank"}); err == nil {
		t.Fatal("store failure must not read as an empty stored list")
	}
}

func realMembers(t *testing.T) (*placelog.Members, valkey.Client, placelog.Place) {
	t.Helper()
	client := testutil.OpenValkey(t)
	p := placelog.Place{Kind: "test", ID: id.New()}
	t.Cleanup(func() {
		base := "party2:placemember:{test:" + p.ID + "}:"
		if err := client.Do(context.Background(), client.B().Del().Key(base+"joined", base+"expiry", base+"profile", base+"token").Build()).Error(); err != nil {
			t.Errorf("cleanup DEL %v: %v", []string{base + "joined", base + "expiry", base + "profile", base + "token"}, err)
		}
	})
	return placelog.NewMembers(client, 300*time.Second), client, p
}

func memberIDs(t *testing.T, s *placelog.Members, p placelog.Place, now time.Time) []string {
	t.Helper()
	got, err := s.Read(context.Background(), p, now)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, m := range got {
		ids = append(ids, m.CharacterID)
	}
	return ids
}

func newMember(t *testing.T, client valkey.Client, name string) placelog.Member {
	m := placelog.Member{CharacterID: id.New(), Name: name, Color: "#FFFFFF"}
	t.Cleanup(func() {
		if err := client.Do(context.Background(), client.B().Del().Key("party2:placemember:character:"+m.CharacterID).Build()).Error(); err != nil {
			t.Errorf("cleanup DEL %v: %v", []string{"party2:placemember:character:" + m.CharacterID}, err)
		}
	})
	return m
}

func TestValkeyMembersExpiryOrderAndLeave(t *testing.T) {
	s, client, p := realMembers(t)
	ctx := context.Background()
	t0 := time.Unix(1_800_000_000, 0)
	a, b := newMember(t, client, "A"), newMember(t, client, "B")

	if got := memberIDs(t, s, p, t0); len(got) != 0 {
		t.Fatalf("empty place = %v", got)
	}
	if err := s.Refresh(ctx, p, a, t0); err != nil {
		t.Fatal(err)
	}
	if err := s.Refresh(ctx, p, b, t0.Add(10*time.Second)); err != nil {
		t.Fatal(err)
	}
	// A refresh keeps the arrival position and updates the appearance.
	a.Name = "A2"
	if err := s.Refresh(ctx, p, a, t0.Add(20*time.Second)); err != nil {
		t.Fatal(err)
	}
	got, err := s.Read(ctx, p, t0.Add(20*time.Second))
	if err != nil || len(got) != 2 || got[0] != a || got[1] != b {
		t.Fatalf("members = %+v, %v; want A2 then B", got, err)
	}
	// B was last seen at t0+10: listed at exactly +300 s, gone one second later.
	if ids := memberIDs(t, s, p, t0.Add(310*time.Second)); len(ids) != 2 {
		t.Fatalf("at the boundary = %v; want both", ids)
	}
	if ids := memberIDs(t, s, p, t0.Add(311*time.Second)); len(ids) != 1 || ids[0] != a.CharacterID {
		t.Fatalf("after B expired = %v; want only A", ids)
	}
	// An expired member that returns is appended after the others.
	if err := s.Refresh(ctx, p, b, t0.Add(312*time.Second)); err != nil {
		t.Fatal(err)
	}
	if ids := memberIDs(t, s, p, t0.Add(312*time.Second)); len(ids) != 2 || ids[1] != b.CharacterID {
		t.Fatalf("returning member = %v; want B last", ids)
	}
	if err := s.Leave(ctx, a.CharacterID); err != nil {
		t.Fatal(err)
	}
	if err := s.Leave(ctx, a.CharacterID); err != nil {
		t.Fatalf("leaving twice: %v", err)
	}
	if ids := memberIDs(t, s, p, t0.Add(312*time.Second)); len(ids) != 1 || ids[0] != b.CharacterID {
		t.Fatalf("after A left = %v; want only B", ids)
	}
	ttl, err := client.Do(ctx, client.B().Ttl().Key("party2:placemember:{test:"+p.ID+"}:profile").Build()).AsInt64()
	if err != nil || ttl <= 24*3600 || ttl > 24*3600+300 {
		t.Fatalf("ttl = %d, %v; want a day past the member TTL", ttl, err)
	}
}

func TestValkeyMembersRetentionBoundary(t *testing.T) {
	client := testutil.OpenValkey(t)

	newPlace := func() placelog.Place {
		p := placelog.Place{Kind: "test", ID: id.New()}
		t.Cleanup(func() {
			base := "party2:placemember:{test:" + p.ID + "}:"
			if err := client.Do(context.Background(), client.B().Del().Key(base+"joined", base+"expiry", base+"profile", base+"token").Build()).Error(); err != nil {
				t.Errorf("cleanup DEL %v: %v", []string{base + "joined", base + "expiry", base + "profile", base + "token"}, err)
			}
		})
		return p
	}

	ctx := context.Background()
	s := placelog.NewMembers(client, time.Second)

	// 1. Single member in an idle place stays visible at the inclusive boundary
	// and hides beyond it, while its row stays counted and its keys expire later.
	p1 := newPlace()
	a := newMember(t, client, "A")
	t0 := time.Now()
	if err := s.Refresh(ctx, p1, a, t0); err != nil {
		t.Fatal(err)
	}
	if ids := memberIDs(t, s, p1, t0); !slices.Equal(ids, []string{a.CharacterID}) {
		t.Fatalf("immediate read = %v; want [%s]", ids, a.CharacterID)
	}

	time.Sleep(1100 * time.Millisecond)

	if ids := memberIDs(t, s, p1, t0.Add(time.Second)); !slices.Equal(ids, []string{a.CharacterID}) {
		t.Fatalf("inclusive TTL boundary lost member: %v", ids)
	}
	if ids := memberIDs(t, s, p1, t0.Add(2*time.Second)); len(ids) != 0 {
		t.Fatalf("beyond boundary = %v; want empty", ids)
	}
	if n, err := s.Count(ctx, p1); err != nil || n != 1 {
		t.Fatalf("expired but uncleaned rows = %d, %v; want 1", n, err)
	}
	base1 := "party2:placemember:{test:" + p1.ID + "}:"
	for _, k := range []string{
		base1 + "joined",
		base1 + "expiry",
		base1 + "profile",
		base1 + "token",
		"party2:placemember:character:" + a.CharacterID,
	} {
		ttl, err := client.Do(ctx, client.B().Ttl().Key(k).Build()).AsInt64()
		if err != nil || ttl <= 0 || ttl > 24*3600+1 {
			t.Fatalf("key %s ttl = %d, %v; want a bounded one", k, ttl, err)
		}
	}
	// The next visit cleans the expired row up.
	other := newMember(t, client, "Other")
	if err := s.Refresh(ctx, p1, other, t0.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Count(ctx, p1); err != nil || n != 1 {
		t.Fatalf("rows after the visit = %d, %v; want only the visitor", n, err)
	}

	// 2. Character pointer remains valid at the boundary for Leave and movement.
	p2 := newPlace()
	p3 := newPlace()
	p4 := newPlace()
	b := newMember(t, client, "B")
	c := newMember(t, client, "C")
	t1 := time.Now()
	if err := s.Refresh(ctx, p2, b, t1); err != nil {
		t.Fatal(err)
	}
	if err := s.Refresh(ctx, p3, c, t1); err != nil {
		t.Fatal(err)
	}

	time.Sleep(1100 * time.Millisecond)

	if err := s.Leave(ctx, b.CharacterID); err != nil {
		t.Fatal(err)
	}
	if pointer := readPointerPlace(t, ctx, client, b.CharacterID); pointer != "" {
		t.Fatalf("pointer after boundary Leave = %q; want empty", pointer)
	}
	assertPlaceMembershipState(t, ctx, client, s, p2, t1.Add(time.Second), b.CharacterID, false)

	if err := s.Refresh(ctx, p4, c, t1.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if pointer := readPointerPlace(t, ctx, client, c.CharacterID); pointer != p4.Kind+":"+p4.ID {
		t.Fatalf("pointer after boundary move = %q; want %s:%s", pointer, p4.Kind, p4.ID)
	}
	assertPlaceMembershipState(t, ctx, client, s, p3, t1.Add(time.Second), c.CharacterID, false)
	assertPlaceMembershipState(t, ctx, client, s, p4, t1.Add(time.Second), c.CharacterID, true)
}

func TestValkeyMembersOnePlaceAtATime(t *testing.T) {
	s, client, p := realMembers(t)
	_, _, q := realMembers(t)
	ctx := context.Background()
	now := time.Unix(1_800_000_000, 0)
	a := newMember(t, client, "A")
	if err := s.Refresh(ctx, p, a, now); err != nil {
		t.Fatal(err)
	}
	if err := s.Refresh(ctx, q, a, now); err != nil {
		t.Fatal(err)
	}
	if ids := memberIDs(t, s, p, now); len(ids) != 0 {
		t.Fatalf("old place still lists %v", ids)
	}
	if ids := memberIDs(t, s, q, now); len(ids) != 1 {
		t.Fatalf("new place = %v; want A", ids)
	}
}

func TestValkeyMembersCorruptProfileFailsRead(t *testing.T) {
	s, client, p := realMembers(t)
	ctx := context.Background()
	now := time.Unix(1_800_000_000, 0)
	a := newMember(t, client, "A")
	if err := s.Refresh(ctx, p, a, now); err != nil {
		t.Fatal(err)
	}
	if err := client.Do(ctx, client.B().Hset().Key("party2:placemember:{test:"+p.ID+"}:profile").FieldValue().FieldValue(a.CharacterID, "{bad").Build()).Error(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Read(ctx, p, now); err == nil {
		t.Fatal("corrupt profile must fail the read")
	}
}

func TestValkeyMembersConcurrentRefreshNoDuplicates(t *testing.T) {
	s, client, p := realMembers(t)
	ctx := context.Background()
	now := time.Unix(1_800_000_000, 0)
	members := []placelog.Member{newMember(t, client, "A"), newMember(t, client, "B"), newMember(t, client, "C")}
	res := testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(w, op int) error {
		m := members[(w+op)%len(members)]
		m.Name = fmt.Sprintf("%s-%d", m.Name, op)
		return s.Refresh(ctx, p, m, now)
	})
	if res.Failures != 0 {
		t.Fatalf("refresh failures: %d", res.Failures)
	}
	if ids := memberIDs(t, s, p, now); len(ids) != len(members) {
		t.Fatalf("members = %v; want each character once", ids)
	}
}

func TestValkeyMembersSameSecondArrivalOrder(t *testing.T) {
	s, client, p := realMembers(t)
	ctx := context.Background()
	now := time.Unix(1_800_000_000, 0)
	// IDs sort opposite to arrival, so a tie broken by member ID would reverse them.
	late, early := newMember(t, client, "Z"), newMember(t, client, "A")
	late.CharacterID, early.CharacterID = "z"+late.CharacterID, "a"+early.CharacterID
	t.Cleanup(func() {
		if err := client.Do(context.Background(), client.B().Del().Key("party2:placemember:character:"+late.CharacterID, "party2:placemember:character:"+early.CharacterID).Build()).Error(); err != nil {
			t.Errorf("cleanup DEL %v: %v", []string{"party2:placemember:character:" + late.CharacterID, "party2:placemember:character:" + early.CharacterID}, err)
		}
	})
	for _, m := range []placelog.Member{late, early, late} {
		if err := s.Refresh(ctx, p, m, now); err != nil {
			t.Fatal(err)
		}
	}
	if ids := memberIDs(t, s, p, now); len(ids) != 2 || ids[0] != late.CharacterID || ids[1] != early.CharacterID {
		t.Fatalf("same-second order = %v; want arrival order %s, %s", ids, late.CharacterID, early.CharacterID)
	}
}

// Concurrent refreshes and leaves for one character always converge to matching
// place lists and pointer with no duplicates, unreachable rows, or mixed state.
func TestValkeyMembersConcurrentRefreshAndLeave(t *testing.T) {
	s, client, p := realMembers(t)
	_, _, q := realMembers(t)
	ctx := context.Background()
	now := time.Unix(1_800_000_000, 0)
	a := newMember(t, client, "A")
	res := testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(w, op int) error {
		switch (w + op) % 3 {
		case 0:
			return s.Refresh(ctx, p, a, now)
		case 1:
			return s.Refresh(ctx, q, a, now)
		default:
			return s.Leave(ctx, a.CharacterID)
		}
	})
	if res.Failures != 0 {
		t.Fatalf("failures: %d", res.Failures)
	}
	pointerPlace := readPointerPlace(t, ctx, client, a.CharacterID)
	for _, place := range []placelog.Place{p, q} {
		wantPresent := pointerPlace == place.Kind+":"+place.ID
		assertPlaceMembershipState(t, ctx, client, s, place, now, a.CharacterID, wantPresent)
	}
	if err := s.Leave(ctx, a.CharacterID); err != nil {
		t.Fatal(err)
	}
	if pointerPlace := readPointerPlace(t, ctx, client, a.CharacterID); pointerPlace != "" {
		t.Fatalf("pointer after final leave = %q; want empty", pointerPlace)
	}
	for _, place := range []placelog.Place{p, q} {
		assertPlaceMembershipState(t, ctx, client, s, place, now, a.CharacterID, false)
	}
}

type cleanupGateClient struct {
	valkey.Client
	targetJoinedKey string
	once            sync.Once
	arrived         chan struct{}
	release         chan struct{}
}

func newCleanupGateClient(base valkey.Client, target placelog.Place) *cleanupGateClient {
	return &cleanupGateClient{
		Client:          base,
		targetJoinedKey: "party2:placemember:{" + target.Kind + ":" + target.ID + "}:joined",
		arrived:         make(chan struct{}),
		release:         make(chan struct{}),
	}
}

func (c *cleanupGateClient) gateIfCleanup(cmds ...valkey.Completed) {
	for _, cmd := range cmds {
		args := cmd.Commands()
		if len(args) == 0 {
			continue
		}
		isOldCleanup := args[0] == "ZREM" && len(args) >= 2 && args[1] == c.targetJoinedKey
		// remove_member.lua passes 4 KEYS + 2 ARGV (9 tokens total), while refresh_member.lua passes 6 ARGV (13 tokens).
		isLuaCleanup := (args[0] == "EVALSHA" || args[0] == "EVAL") && len(args) == 9 && args[2] == "4" && args[3] == c.targetJoinedKey
		if isOldCleanup || isLuaCleanup {
			c.once.Do(func() {
				close(c.arrived)
				<-c.release
			})
			return
		}
	}
}

func (c *cleanupGateClient) Do(ctx context.Context, cmd valkey.Completed) valkey.ValkeyResult {
	c.gateIfCleanup(cmd)
	return c.Client.Do(ctx, cmd)
}

func (c *cleanupGateClient) DoMulti(ctx context.Context, multi ...valkey.Completed) []valkey.ValkeyResult {
	c.gateIfCleanup(multi...)
	return c.Client.DoMulti(ctx, multi...)
}

func readPointerPlace(t *testing.T, ctx context.Context, client valkey.Client, characterID string) string {
	t.Helper()
	raw, err := client.Do(ctx, client.B().Get().Key("party2:placemember:character:"+characterID).Build()).ToString()
	if errors.Is(err, valkey.Nil) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	if i := strings.LastIndexByte(raw, '|'); i >= 0 {
		return raw[:i]
	}
	return raw
}

func assertPlaceMembershipState(t *testing.T, ctx context.Context, client valkey.Client, s *placelog.Members, place placelog.Place, now time.Time, characterID string, wantPresent bool) {
	t.Helper()
	ids := memberIDs(t, s, place, now)
	wantCount := int64(0)
	if wantPresent {
		wantCount = 1
		if !slices.Equal(ids, []string{characterID}) {
			t.Fatalf("%s lists %v; want [%s]", place.ID, ids, characterID)
		}
	} else if len(ids) != 0 {
		t.Fatalf("%s lists %v; want empty", place.ID, ids)
	}
	base := "party2:placemember:{" + place.Kind + ":" + place.ID + "}:"
	joined, err := client.Do(ctx, client.B().Zcard().Key(base+"joined").Build()).AsInt64()
	if err != nil {
		t.Fatal(err)
	}
	expiry, err := client.Do(ctx, client.B().Zcard().Key(base+"expiry").Build()).AsInt64()
	if err != nil {
		t.Fatal(err)
	}
	profile, err := client.Do(ctx, client.B().Hlen().Key(base+"profile").Build()).AsInt64()
	if err != nil {
		t.Fatal(err)
	}
	token, err := client.Do(ctx, client.B().Hlen().Key(base+"token").Build()).AsInt64()
	if err != nil {
		t.Fatal(err)
	}
	if joined != wantCount || expiry != wantCount || profile != wantCount || token != wantCount {
		t.Fatalf("%s mixed state: joined=%d expiry=%d profile=%d token=%d (want %d)", place.ID, joined, expiry, profile, token, wantCount)
	}
}

func TestValkeyMembersStaleRefreshCleanupPreservesNewerMembership(t *testing.T) {
	_, client, p := realMembers(t)
	_, _, q := realMembers(t)
	ctx := context.Background()
	t0 := time.Unix(1_800_000_000, 0)
	a := newMember(t, client, "A")

	gated := newCleanupGateClient(client, p)
	s := placelog.NewMembers(gated, 300*time.Second)

	if err := s.Refresh(ctx, p, a, t0); err != nil {
		t.Fatal(err)
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- s.Refresh(ctx, q, a, t0.Add(time.Second))
	}()

	select {
	case <-gated.arrived:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for worker A to reach cleanup boundary")
	}

	if err := s.Refresh(ctx, p, a, t0.Add(2*time.Second)); err != nil {
		close(gated.release)
		t.Fatal(err)
	}

	close(gated.release)
	if err := <-errCh; err != nil {
		t.Fatalf("worker A refresh failed: %v", err)
	}

	if pointer := readPointerPlace(t, ctx, client, a.CharacterID); pointer != p.Kind+":"+p.ID {
		t.Fatalf("pointer = %q; want %s:%s", pointer, p.Kind, p.ID)
	}
	assertPlaceMembershipState(t, ctx, client, s, p, t0.Add(2*time.Second), a.CharacterID, true)
	assertPlaceMembershipState(t, ctx, client, s, q, t0.Add(2*time.Second), a.CharacterID, false)
}

func TestValkeyMembersStaleLeaveCleanupPreservesNewerRefresh(t *testing.T) {
	_, client, p := realMembers(t)
	ctx := context.Background()
	t0 := time.Unix(1_800_000_000, 0)
	a := newMember(t, client, "A")

	gated := newCleanupGateClient(client, p)
	s := placelog.NewMembers(gated, 300*time.Second)

	if err := s.Refresh(ctx, p, a, t0); err != nil {
		t.Fatal(err)
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- s.Leave(ctx, a.CharacterID)
	}()

	select {
	case <-gated.arrived:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for Leave to reach cleanup boundary")
	}

	if err := s.Refresh(ctx, p, a, t0.Add(time.Second)); err != nil {
		close(gated.release)
		t.Fatal(err)
	}

	close(gated.release)
	if err := <-errCh; err != nil {
		t.Fatalf("Leave failed: %v", err)
	}

	if pointer := readPointerPlace(t, ctx, client, a.CharacterID); pointer != p.Kind+":"+p.ID {
		t.Fatalf("pointer = %q; want %s:%s", pointer, p.Kind, p.ID)
	}
	assertPlaceMembershipState(t, ctx, client, s, p, t0.Add(time.Second), a.CharacterID, true)
}

func TestValkeyMembersStaleMoveCleanupAfterLeavePreservesReturnToOrigin(t *testing.T) {
	_, client, p := realMembers(t)
	_, _, q := realMembers(t)
	ctx := context.Background()
	t0 := time.Unix(1_800_000_000, 0)
	a := newMember(t, client, "A")

	gated := newCleanupGateClient(client, p)
	s := placelog.NewMembers(gated, 300*time.Second)

	if err := s.Refresh(ctx, p, a, t0); err != nil {
		t.Fatal(err)
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- s.Refresh(ctx, q, a, t0.Add(time.Second))
	}()

	select {
	case <-gated.arrived:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for move refresh to reach cleanup boundary")
	}

	if err := s.Leave(ctx, a.CharacterID); err != nil {
		close(gated.release)
		t.Fatal(err)
	}
	if err := s.Refresh(ctx, p, a, t0.Add(2*time.Second)); err != nil {
		close(gated.release)
		t.Fatal(err)
	}

	close(gated.release)
	if err := <-errCh; err != nil {
		t.Fatalf("move refresh failed: %v", err)
	}

	if pointer := readPointerPlace(t, ctx, client, a.CharacterID); pointer != p.Kind+":"+p.ID {
		t.Fatalf("pointer = %q; want %s:%s", pointer, p.Kind, p.ID)
	}
	assertPlaceMembershipState(t, ctx, client, s, p, t0.Add(2*time.Second), a.CharacterID, true)
	assertPlaceMembershipState(t, ctx, client, s, q, t0.Add(2*time.Second), a.CharacterID, false)
}

func TestMembersCleanupFailurePropagates(t *testing.T) {
	errBoom := errors.New("cleanup boom")
	failOnRefreshCleanup := func(prevPlace string) valkey.Client {
		return valkeytest.NewMockClient(
			valkeytest.WithDoHandler(func(_ context.Context, cmd valkey.Completed) valkey.ValkeyResult {
				args := cmd.Commands()
				switch args[0] {
				case "SET":
					return valkeytest.MakeStringResult(prevPlace)
				case "EVALSHA", "EVAL":
					// remove_member.lua has 4 KEYS + 2 ARGV (len 9); refresh_member.lua has 6 ARGV (len 13).
					if len(args) == 9 {
						return valkeytest.MakeErrorResult(errBoom)
					}
					return valkeytest.MakeIntResult(1)
				default:
					return valkeytest.MakeIntResult(1)
				}
			}),
			valkeytest.WithDoMultiHandler(func(_ context.Context, multi ...valkey.Completed) []valkey.ValkeyResult {
				res := make([]valkey.ValkeyResult, len(multi))
				for i := range res {
					res[i] = valkeytest.MakeErrorResult(errBoom)
				}
				return res
			}),
		)
	}

	sRefresh := placelog.NewMembers(failOnRefreshCleanup("facility:park|tok"), 300*time.Second)
	err := sRefresh.Refresh(context.Background(), placelog.Place{Kind: placelog.KindFacility, ID: "bank"}, placelog.Member{CharacterID: "c1", Name: "A"}, time.Unix(1_800_000_000, 0))
	if !errors.Is(err, errBoom) {
		t.Fatalf("Refresh cleanup error = %v; want %v", err, errBoom)
	}

	newStatefulLeaveClient := func(pointer string, failRemoveOnce, failClearOnce bool) (valkey.Client, *string, *bool, *int, *int) {
		ptr := pointer
		present := true
		removeCalls := 0
		clearCalls := 0
		client := valkeytest.NewMockClient(
			valkeytest.WithDoHandler(func(_ context.Context, cmd valkey.Completed) valkey.ValkeyResult {
				args := cmd.Commands()
				switch args[0] {
				case "GET":
					if ptr == "" {
						return valkeytest.MakeNilResult()
					}
					return valkeytest.MakeStringResult(ptr)
				case "EVALSHA", "EVAL":
					switch {
					case len(args) == 9 && args[2] == "4":
						removeCalls++
						if failRemoveOnce {
							failRemoveOnce = false
							return valkeytest.MakeErrorResult(errBoom)
						}
						present = false
						return valkeytest.MakeIntResult(1)
					case len(args) == 5 && args[2] == "1":
						clearCalls++
						if failClearOnce {
							failClearOnce = false
							return valkeytest.MakeErrorResult(errBoom)
						}
						if ptr == args[4] {
							ptr = ""
							return valkeytest.MakeIntResult(1)
						}
						return valkeytest.MakeIntResult(0)
					}
				}
				return valkeytest.MakeErrorResult(fmt.Errorf("unexpected command %v", args))
			}),
		)
		return client, &ptr, &present, &removeCalls, &clearCalls
	}

	t.Run("leave remove failure preserves pointer for retry", func(t *testing.T) {
		client, ptr, present, removeCalls, clearCalls := newStatefulLeaveClient("home:owner|tok", true, false)
		s := placelog.NewMembers(client, 300*time.Second)

		if err := s.Leave(context.Background(), "c1"); !errors.Is(err, errBoom) {
			t.Fatalf("first Leave error = %v; want %v", err, errBoom)
		}
		if *ptr != "home:owner|tok" || !*present || *clearCalls != 0 {
			t.Fatalf("after failed remove: ptr=%q present=%v clearCalls=%d; want pointer and row preserved", *ptr, *present, *clearCalls)
		}
		if err := s.Leave(context.Background(), "c1"); err != nil {
			t.Fatalf("retry Leave error = %v; want nil", err)
		}
		if *ptr != "" || *present || *removeCalls != 2 || *clearCalls != 1 {
			t.Fatalf("after retry: ptr=%q present=%v removeCalls=%d clearCalls=%d", *ptr, *present, *removeCalls, *clearCalls)
		}
		if err := s.Leave(context.Background(), "c1"); err != nil {
			t.Fatalf("repeated Leave error = %v; want nil", err)
		}
		if *removeCalls != 2 || *clearCalls != 1 {
			t.Fatalf("repeated Leave triggered extra cleanup: removeCalls=%d clearCalls=%d", *removeCalls, *clearCalls)
		}
	})

	t.Run("leave clear-pointer failure remains retryable", func(t *testing.T) {
		client, ptr, present, removeCalls, clearCalls := newStatefulLeaveClient("home:owner|tok", false, true)
		s := placelog.NewMembers(client, 300*time.Second)

		if err := s.Leave(context.Background(), "c1"); !errors.Is(err, errBoom) {
			t.Fatalf("first Leave error = %v; want %v", err, errBoom)
		}
		if *ptr != "home:owner|tok" || *present {
			t.Fatalf("after failed clear: ptr=%q present=%v; want row removed and pointer retained", *ptr, *present)
		}
		if err := s.Leave(context.Background(), "c1"); err != nil {
			t.Fatalf("retry Leave error = %v; want nil", err)
		}
		if *ptr != "" || *removeCalls != 2 || *clearCalls != 2 {
			t.Fatalf("after retry: ptr=%q removeCalls=%d clearCalls=%d", *ptr, *removeCalls, *clearCalls)
		}
	})
}

func TestValkeyMembersBoundedExpiryCleanupAndReturningOrder(t *testing.T) {
	s, client, p := realMembers(t)
	ctx := context.Background()
	t0 := time.Unix(1_800_000_000, 0)
	base := "party2:placemember:{test:" + p.ID + "}:"

	const expiredCount = 100
	joinedCmd := client.B().Zadd().Key(base + "joined").ScoreMember()
	expiryCmd := client.B().Zadd().Key(base + "expiry").ScoreMember()
	profileCmd := client.B().Hset().Key(base + "profile").FieldValue()
	for i := 0; i < expiredCount; i++ {
		cid := fmt.Sprintf("exp-%03d-%s", i, id.New())
		joinedCmd = joinedCmd.ScoreMember(float64(i+1), cid)
		expiryCmd = expiryCmd.ScoreMember(float64(t0.Add(300*time.Second).Unix()), cid)
		profileCmd = profileCmd.FieldValue(cid, fmt.Sprintf(`{"character_id":%q,"name":"E","color":"#FFFFFF"}`, cid))
	}
	for _, r := range client.DoMulti(ctx, joinedCmd.Build(), expiryCmd.Build(), profileCmd.Build()) {
		if err := r.Error(); err != nil {
			t.Fatal(err)
		}
	}

	returning := newMember(t, client, "Returning")
	live := newMember(t, client, "Live")
	// returning expires at t0+310s (after the 100 entries at t0+300s, so outside the first batch).
	if err := s.Refresh(ctx, p, returning, t0.Add(10*time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := s.Refresh(ctx, p, live, t0.Add(200*time.Second)); err != nil {
		t.Fatal(err)
	}

	now := t0.Add(400 * time.Second)
	// GET-only read hides all expired entries without mutating stored cardinality.
	if ids := memberIDs(t, s, p, now); len(ids) != 1 || ids[0] != live.CharacterID {
		t.Fatalf("before refresh = %v; want only live %s", ids, live.CharacterID)
	}
	card := func(key string) int64 {
		n, err := client.Do(ctx, client.B().Zcard().Key(key).Build()).AsInt64()
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	hlen := func(key string) int64 {
		n, err := client.Do(ctx, client.B().Hlen().Key(key).Build()).AsInt64()
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if got := card(base + "expiry"); got != expiredCount+2 {
		t.Fatalf("read mutated expiry cardinality to %d, want %d", got, expiredCount+2)
	}

	// Returning expired actor refreshes while its old row is outside the bounded purge batch.
	if err := s.Refresh(ctx, p, returning, now); err != nil {
		t.Fatal(err)
	}
	afterOne := card(base + "expiry")
	if afterOne <= 2 || afterOne >= expiredCount+2 {
		t.Fatalf("after 1 refresh expiry ZCARD = %d; want bounded partial cleanup (between 2 and %d)", afterOne, expiredCount+2)
	}
	if card(base+"joined") != afterOne || hlen(base+"profile") != afterOne {
		t.Fatalf("inconsistent sizes joined=%d expiry=%d profile=%d", card(base+"joined"), afterOne, hlen(base+"profile"))
	}
	if ids := memberIDs(t, s, p, now); len(ids) != 2 || ids[0] != live.CharacterID || ids[1] != returning.CharacterID {
		t.Fatalf("after returning refresh = %v; want [%s, %s]", ids, live.CharacterID, returning.CharacterID)
	}

	// Repeated refreshes eventually reclaim all leftover expired entries.
	steps := 0
	for card(base+"expiry") > 2 && steps < 20 {
		steps++
		if err := s.Refresh(ctx, p, live, now); err != nil {
			t.Fatal(err)
		}
	}
	if steps < 2 || card(base+"expiry") != 2 || card(base+"joined") != 2 || hlen(base+"profile") != 2 {
		t.Fatalf("reclaim did not converge cleanly in %d steps: joined=%d expiry=%d profile=%d",
			steps, card(base+"joined"), card(base+"expiry"), hlen(base+"profile"))
	}
	if ids := memberIDs(t, s, p, now); len(ids) != 2 || ids[0] != live.CharacterID || ids[1] != returning.CharacterID {
		t.Fatalf("after full reclaim = %v; want [%s, %s]", ids, live.CharacterID, returning.CharacterID)
	}
	for _, suffix := range []string{"joined", "expiry", "profile", "token"} {
		ttl, err := client.Do(ctx, client.B().Ttl().Key(base+suffix).Build()).AsInt64()
		if err != nil || ttl <= 24*3600 || ttl > 24*3600+300 {
			t.Fatalf("%s ttl = %d, %v; want a day past the member TTL", suffix, ttl, err)
		}
	}
}

func BenchmarkValkeyMembersRefreshExpiredCohort(b *testing.B) {
	client := testutil.OpenValkey(b)

	ctx := context.Background()
	t0 := time.Unix(1_800_000_000, 0)
	now := t0.Add(400 * time.Second)

	for _, cohort := range []int{0, 100, 1000, 5000} {
		b.Run(fmt.Sprintf("expired=%d", cohort), func(b *testing.B) {
			p := placelog.Place{Kind: "bench", ID: id.New()}
			base := "party2:placemember:{bench:" + p.ID + "}:"
			actor := placelog.Member{CharacterID: "actor-" + id.New(), Name: "Actor", Color: "#FFFFFF"}
			b.Cleanup(func() {
				if err := client.Do(context.Background(), client.B().Del().Key(base+"joined", base+"expiry", base+"profile", base+"token", "party2:placemember:character:"+actor.CharacterID).Build()).Error(); err != nil {
					b.Errorf("cleanup DEL %v: %v", []string{base + "joined", base + "expiry", base + "profile", base + "token", "party2:placemember:character:" + actor.CharacterID}, err)
				}
			})

			s := placelog.NewMembers(client, 300*time.Second)
			if cohort > 0 {
				const chunkSize = 500
				for start := 0; start < cohort; start += chunkSize {
					end := start + chunkSize
					if end > cohort {
						end = cohort
					}
					joinedCmd := client.B().Zadd().Key(base + "joined").ScoreMember()
					expiryCmd := client.B().Zadd().Key(base + "expiry").ScoreMember()
					profileCmd := client.B().Hset().Key(base + "profile").FieldValue()
					for i := start; i < end; i++ {
						cid := fmt.Sprintf("exp-%05d", i)
						score := float64(t0.Add(301 * time.Second).Unix())
						if i < 32 {
							score = float64(t0.Add(300 * time.Second).Unix())
						}
						joinedCmd = joinedCmd.ScoreMember(float64(i+1), cid)
						expiryCmd = expiryCmd.ScoreMember(score, cid)
						profileCmd = profileCmd.FieldValue(cid, `{"character_id":"`+cid+`","name":"E","color":"#FFFFFF"}`)
					}
					for _, r := range client.DoMulti(ctx, joinedCmd.Build(), expiryCmd.Build(), profileCmd.Build()) {
						if err := r.Error(); err != nil {
							b.Fatal(err)
						}
					}
				}
			}
			if err := s.Refresh(ctx, p, actor, now); err != nil {
				b.Fatal(err)
			}

			replenish := func() {
				if cohort == 0 {
					return
				}
				j := client.B().Zadd().Key(base + "joined").ScoreMember()
				e := client.B().Zadd().Key(base + "expiry").ScoreMember()
				pr := client.B().Hset().Key(base + "profile").FieldValue()
				n := min(cohort, 32)
				for i := 0; i < n; i++ {
					cid := fmt.Sprintf("exp-%05d", i)
					j = j.ScoreMember(float64(i+1), cid)
					e = e.ScoreMember(float64(t0.Add(300*time.Second).Unix()), cid)
					pr = pr.FieldValue(cid, `{"character_id":"`+cid+`","name":"E","color":"#FFFFFF"}`)
				}
				for _, r := range client.DoMulti(ctx, j.Build(), e.Build(), pr.Build()) {
					if err := r.Error(); err != nil {
						b.Fatal(err)
					}
				}
			}
			replenish()

			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := s.Refresh(ctx, p, actor, now); err != nil {
					b.Fatal(err)
				}
				if cohort > 0 {
					b.StopTimer()
					replenish()
					b.StartTimer()
				}
			}
		})
	}
}

// my2.cgi prints the file as the last Home request left it, so a timed-out row stays
// until the next refresh purges it, and reading purges nothing.
func TestValkeyMembersStoredKeepsExpiredUntilRefresh(t *testing.T) {
	s, client, p := realMembers(t)
	ctx, t0 := context.Background(), time.Unix(1_800_000_000, 0)
	a, b := newMember(t, client, "A"), newMember(t, client, "B")
	stored := func() []string {
		t.Helper()
		rows, err := s.Stored(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		names := []string{}
		for _, m := range rows {
			names = append(names, m.Name)
		}
		return names
	}
	if err := s.Refresh(ctx, p, a, t0); err != nil {
		t.Fatal(err)
	}
	late := t0.Add(400 * time.Second)
	if got := memberIDs(t, s, p, late); len(got) != 0 {
		t.Fatalf("live rows = %v", got)
	}
	for range 2 {
		if got := stored(); !slices.Equal(got, []string{"A"}) {
			t.Fatalf("stored rows = %v", got)
		}
	}
	if err := s.Refresh(ctx, p, b, late); err != nil {
		t.Fatal(err)
	}
	if got := stored(); !slices.Equal(got, []string{"B"}) {
		t.Fatalf("stored rows after a visit = %v", got)
	}
}

type leaveScriptInterceptor struct {
	valkey.Client
	mu            sync.Mutex
	failRemoveErr error
	failClearErr  error
	gateClearKey  string
	clearGateOnce sync.Once
	clearArrived  chan struct{}
	clearRelease  chan struct{}
}

func (c *leaveScriptInterceptor) Do(ctx context.Context, cmd valkey.Completed) valkey.ValkeyResult {
	args := cmd.Commands()
	if len(args) > 0 && (args[0] == "EVALSHA" || args[0] == "EVAL") {
		if len(args) == 9 && args[2] == "4" {
			c.mu.Lock()
			err := c.failRemoveErr
			c.failRemoveErr = nil
			c.mu.Unlock()
			if err != nil {
				return valkeytest.MakeErrorResult(err)
			}
		}
		if len(args) == 5 && args[2] == "1" {
			if c.gateClearKey != "" && args[3] == c.gateClearKey {
				c.clearGateOnce.Do(func() {
					close(c.clearArrived)
					<-c.clearRelease
				})
			}
			c.mu.Lock()
			err := c.failClearErr
			c.failClearErr = nil
			c.mu.Unlock()
			if err != nil {
				return valkeytest.MakeErrorResult(err)
			}
		}
	}
	return c.Client.Do(ctx, cmd)
}

func TestValkeyMembersLeaveRetryAndStalePointerCleanup(t *testing.T) {
	_, client, p := realMembers(t)
	_, _, q := realMembers(t)
	ctx := context.Background()
	t0 := time.Unix(1_800_000_000, 0)
	errBoom := errors.New("transient valkey error")

	t.Run("retry clears original row after remove failure", func(t *testing.T) {
		a := newMember(t, client, "Visitor")
		intercept := &leaveScriptInterceptor{Client: client, failRemoveErr: errBoom}
		s := placelog.NewMembers(intercept, 300*time.Second)

		if err := s.Refresh(ctx, p, a, t0); err != nil {
			t.Fatal(err)
		}
		if err := s.Leave(ctx, a.CharacterID); !errors.Is(err, errBoom) {
			t.Fatalf("Leave error = %v; want %v", err, errBoom)
		}
		if rows, err := s.Stored(ctx, p); err != nil || len(rows) != 1 || rows[0].CharacterID != a.CharacterID {
			t.Fatalf("Stored after failed Leave = %+v, %v; want visitor still present", rows, err)
		}
		if ptr := readPointerPlace(t, ctx, client, a.CharacterID); ptr != p.Kind+":"+p.ID {
			t.Fatalf("pointer after failed Leave = %q; want %s:%s", ptr, p.Kind, p.ID)
		}

		if err := s.Leave(ctx, a.CharacterID); err != nil {
			t.Fatalf("retry Leave failed: %v", err)
		}
		if rows, err := s.Stored(ctx, p); err != nil || len(rows) != 0 {
			t.Fatalf("Stored after retry Leave = %+v, %v; want empty", rows, err)
		}
		if ptr := readPointerPlace(t, ctx, client, a.CharacterID); ptr != "" {
			t.Fatalf("pointer after retry Leave = %q; want empty", ptr)
		}
		assertPlaceMembershipState(t, ctx, client, s, p, t0, a.CharacterID, false)

		if err := s.Leave(ctx, a.CharacterID); err != nil {
			t.Fatalf("repeated Leave failed: %v", err)
		}
	})

	t.Run("retry clears pointer after clear-pointer failure", func(t *testing.T) {
		a := newMember(t, client, "Visitor")
		intercept := &leaveScriptInterceptor{Client: client, failClearErr: errBoom}
		s := placelog.NewMembers(intercept, 300*time.Second)

		if err := s.Refresh(ctx, p, a, t0); err != nil {
			t.Fatal(err)
		}
		if err := s.Leave(ctx, a.CharacterID); !errors.Is(err, errBoom) {
			t.Fatalf("Leave error = %v; want %v", err, errBoom)
		}
		if ptr := readPointerPlace(t, ctx, client, a.CharacterID); ptr != p.Kind+":"+p.ID {
			t.Fatalf("pointer after failed clear = %q; want %s:%s", ptr, p.Kind, p.ID)
		}
		assertPlaceMembershipState(t, ctx, client, s, p, t0, a.CharacterID, false)

		if err := s.Leave(ctx, a.CharacterID); err != nil {
			t.Fatalf("retry Leave failed: %v", err)
		}
		if ptr := readPointerPlace(t, ctx, client, a.CharacterID); ptr != "" {
			t.Fatalf("pointer after retry = %q; want empty", ptr)
		}
		assertPlaceMembershipState(t, ctx, client, s, p, t0, a.CharacterID, false)
	})

	t.Run("stale clear-pointer preserves return to same place", func(t *testing.T) {
		a := newMember(t, client, "Visitor")
		intercept := &leaveScriptInterceptor{
			Client:       client,
			gateClearKey: "party2:placemember:character:" + a.CharacterID,
			clearArrived: make(chan struct{}),
			clearRelease: make(chan struct{}),
		}
		s := placelog.NewMembers(intercept, 300*time.Second)

		if err := s.Refresh(ctx, p, a, t0); err != nil {
			t.Fatal(err)
		}
		errCh := make(chan error, 1)
		go func() {
			errCh <- s.Leave(ctx, a.CharacterID)
		}()
		select {
		case <-intercept.clearArrived:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for Leave to reach clear-pointer boundary")
		}

		if err := s.Refresh(ctx, q, a, t0.Add(time.Second)); err != nil {
			close(intercept.clearRelease)
			t.Fatal(err)
		}
		if err := s.Refresh(ctx, p, a, t0.Add(2*time.Second)); err != nil {
			close(intercept.clearRelease)
			t.Fatal(err)
		}
		close(intercept.clearRelease)
		if err := <-errCh; err != nil {
			t.Fatalf("Leave failed: %v", err)
		}

		if ptr := readPointerPlace(t, ctx, client, a.CharacterID); ptr != p.Kind+":"+p.ID {
			t.Fatalf("pointer after stale clear = %q; want %s:%s", ptr, p.Kind, p.ID)
		}
		assertPlaceMembershipState(t, ctx, client, s, p, t0.Add(2*time.Second), a.CharacterID, true)
		assertPlaceMembershipState(t, ctx, client, s, q, t0.Add(2*time.Second), a.CharacterID, false)
	})
}
