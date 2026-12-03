package dungeon_test

import (
	"context"
	"errors"
	"testing"

	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/dungeon"
)

// Legacy dungeon 16 (quest.cgi:654,1224–1228): opening consumes only the
// leader's once quota, tokened by the run identity; joiners are not checked.
// Map16 is not listed yet, so a quota copy of map0 stands in.
func TestOnceQuota_LeaderOnlyAndJoiners(t *testing.T) {
	ctx := context.Background()
	quotaMap := mapDef(t, dungeon.NativeMap0ID)
	quotaMap.ID, quotaMap.Once = "quota-map", true
	quota := timer.NewMemoryService()
	f := newNativeFixture(t, createTestChar("lead", 1, 100, 10, 10), func(c *dungeon.RunConfig) {
		c.Dungeons, c.Quota = []dungeon.Dungeon{quotaMap}, quota
	})
	f.chars.chars["spent"] = createTestChar("spent", 1, 100, 10, 10)
	used := func(id string) bool {
		t.Helper()
		locked, err := quota.IsLocked(ctx, timer.CategoryDungeonOnce, id)
		if err != nil {
			t.Fatal(err)
		}
		return locked
	}

	// A joiner whose quota is consumed is accepted; only the leader consumes.
	if ok, err := quota.TryLockWithToken(ctx, timer.CategoryDungeonOnce, "spent", "earlier", 0); err != nil || !ok {
		t.Fatalf("lock spent: %v %v", ok, err)
	}
	if err := f.openRaw(quotaMap.ID, "lead", "spent"); err != nil {
		t.Fatalf("party with consumed joiner: %v", err)
	}
	if !used("lead") {
		t.Fatal("opening did not consume the leader's quota")
	}
	if ok, err := quota.ReleaseLockWithToken(ctx, timer.CategoryDungeonOnce, "lead", f.run.ID); err != nil || !ok {
		t.Fatalf("quota token is not the run ID: %v %v", ok, err)
	}
	if ok, err := quota.TryLockWithToken(ctx, timer.CategoryDungeonOnce, "lead", "another-run", 0); err != nil || !ok {
		t.Fatalf("relock: %v %v", ok, err)
	}

	// A consumed leader is rejected, keeping the earlier quota.
	if err := f.openRaw(quotaMap.ID, "lead"); !errors.Is(err, dungeon.ErrOnceQuotaUsed) {
		t.Fatalf("second opening err=%v", err)
	}
	if !used("lead") {
		t.Fatal("rejected opening released the earlier quota")
	}

	// Without a configured quota the map cannot open.
	g := newNativeFixture(t, createTestChar("solo", 1, 100, 10, 10), func(c *dungeon.RunConfig) { c.Dungeons = []dungeon.Dungeon{quotaMap} })
	if err := g.openRaw(quotaMap.ID, "solo"); err == nil {
		t.Fatal("unconfigured quota admitted an opening")
	}
}
