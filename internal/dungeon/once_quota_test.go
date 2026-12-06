package dungeon_test

import (
	"context"
	"errors"
	"testing"

	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/runhost"
)

// Legacy dungeon 16 (quest.cgi:653,1224–1228): a solo opening consumes only
// the leader's once quota, tokened by the run identity; joiners are not
// checked. Map16 is not listed yet, so a quota copy of map0 stands in.
func TestOnceQuota_LeaderOnlyAndJoiners(t *testing.T) {
	ctx := context.Background()
	quotaMap := mapDef(t, dungeon.NativeMap0ID)
	quotaMap.ID, quotaMap.Once = "quota-map", true
	timers := timer.NewMemoryService()
	quota := timer.NewOnceQuota(timers)
	f := newNativeFixture(t, createTestChar("lead", 1, 100, 10, 10), func(c *dungeon.RunConfig) {
		c.Dungeons, c.Quota = []dungeon.Dungeon{quotaMap}, quota
	})
	f.chars.chars["spent"] = createTestChar("spent", 1, 100, 10, 10)
	used := func(id string) bool {
		t.Helper()
		locked, err := quota.Used(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return locked
	}

	// A joiner whose quota is consumed is accepted; only the leader consumes.
	if _, err := quota.Acquire(ctx, "spent", "earlier"); err != nil {
		t.Fatalf("lock spent: %v", err)
	}
	if err := f.openRaw(quotaMap.ID, "lead", "spent"); err != nil {
		t.Fatalf("party with consumed joiner: %v", err)
	}
	if !used("lead") {
		t.Fatal("opening did not consume the leader's quota")
	}
	// Reacquire with the run ID clears the run's token, proving the token is run.ID,
	// then a distinct token locks lead before testing rejection.
	rel, err := quota.Reacquire(ctx, "lead", f.run.ID)
	if err != nil {
		t.Fatalf("quota token is not the run ID: %v", err)
	}
	if err := rel(ctx); err != nil {
		t.Fatalf("release run ID: %v", err)
	}
	relAnother, err := quota.Acquire(ctx, "lead", "another-run")
	if err != nil {
		t.Fatalf("relock: %v", err)
	}

	// A consumed leader is rejected, keeping the earlier quota.
	if err := f.openRaw(quotaMap.ID, "lead"); !errors.Is(err, timer.ErrOnceQuotaUsed) {
		t.Fatalf("second opening err=%v", err)
	}
	if !used("lead") {
		t.Fatal("rejected opening released the earlier quota")
	}

	// A Party lobby claimed the quota at creation, so its handoff opens
	// without claiming, even for a leader whose quota is used.
	r := &dungeon.Run{State: runhost.State{ID: "party-run", Admission: runhost.Admission{Name: "room", StageID: quotaMap.ID, ActorID: "lead", PartyID: "lobby"}}}
	r.Roster, r.LeaderID = []string{"lead"}, "lead"
	r.Battle.Actors = append(r.Battle.Actors, actorOf(f.chars.chars["lead"], nil))
	if err := f.room.OpenForTest(ctx, r); err != nil {
		t.Fatalf("party handoff: %v", err)
	}
	if err := relAnother(ctx); err != nil {
		t.Fatalf("party handoff touched the lobby's quota: %v", err)
	}
	if used("lead") {
		t.Fatal("expected lead quota to be released")
	}

	// Without a configured quota the map cannot open.
	g := newNativeFixture(t, createTestChar("solo", 1, 100, 10, 10), func(c *dungeon.RunConfig) { c.Dungeons = []dungeon.Dungeon{quotaMap} })
	if err := g.openRaw(quotaMap.ID, "solo"); err == nil {
		t.Fatal("unconfigured quota admitted an opening")
	}
}
