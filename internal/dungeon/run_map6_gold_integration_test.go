package dungeon_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil"
)

// goldRNG draws f for every float and amount for int(rand(2000)); other
// indices draw 0.
type goldRNG struct {
	f      float64
	amount int
}

func (r goldRNG) Intn(n int) int {
	if n == 2000 {
		return r.amount
	}
	return 0
}
func (r goldRNG) IntN(n int) int   { return r.Intn(n) }
func (r goldRNG) Float64() float64 { return r.f }

// enterMap6 starts a two-member map6 party run led by a job level 13 leader,
// stages variant at (x, y) north of a choice cell (map6Approach) and sets
// each wallet.
func enterMap6(t *testing.T, rng goldRNG, variant, x, y int, wallets ...int) (*runFixture, string) {
	t.Helper()
	ctx := context.Background()
	f := newRunFixture(t, 2)
	d := mapDef(t, dungeon.NativeMap6ID)
	d.ID = testDungeonID
	f.cfg.Dungeons, f.cfg.RNG = []dungeon.Dungeon{d}, rng
	f.restart(t)
	for i, money := range wallets {
		c := f.character(t, i)
		c.Money = money
		if i == 0 {
			c.JobLevel = 13
		}
		if err := f.chars.Update(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	runID := f.enterParty(t)
	f.send(t, runID, 0, "advance", "")
	f.stage(t, runID, func(r *dungeon.Run) { r.MapVariant, r.PosX, r.PosY = variant, x, y })
	return f, runID
}

func (f *runFixture) wallets(t *testing.T) []int {
	t.Helper()
	return []int{f.character(t, 0).Money, f.character(t, 1).Money}
}

// Map6 lists for a job level 13 leader only (menu threshold for dungeon 6).
func TestRunMap6StartNeedsLeaderJobLevel13(t *testing.T) {
	f := newRunFixture(t, 2)
	d := mapDef(t, dungeon.NativeMap6ID)
	d.ID = testDungeonID
	f.cfg.Dungeons = []dungeon.Dungeon{d}
	f.restart(t)
	leader := f.character(t, 0)
	leader.JobLevel = 12
	if err := f.chars.Update(context.Background(), leader); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.EnterParty(context.Background(), leader.PlayerID, leader.ID, id.New()); !errors.Is(err, dungeon.ErrJobLevelRequired) {
		t.Fatal(err)
	}
	leader.JobLevel = 13
	if err := f.chars.Update(context.Background(), leader); err != nil {
		t.Fatal(err)
	}
	f.enterParty(t)
}

// Variant 1's C/D and variant 5's F take rand(k) < 1 for their first side;
// the gold side changes only the mover's wallet by int(rand(2000)), capped
// at 999999 and never floored (map/6/1.cgi:39–40, 5.cgi:44).
func TestRunMap6GoldChangesMoverWallet(t *testing.T) {
	const below = 1e-9
	for _, tc := range []struct {
		name          string
		variant, x, y int
		draw          float64
		amount, money int
		want          int
	}{
		{"v1 C trap side", 1, 0, 8, 0.5 - below, 1999, 100, 100},
		{"v1 C pickup", 1, 0, 8, 0.5, 1999, 100, 2099},
		{"v1 C pickup zero", 1, 0, 8, 0.5, 0, 100, 100},
		{"v1 C pickup caps", 1, 0, 8, 0.5, 1999, corecharacter.MaxMoney - 1000, corecharacter.MaxMoney},
		{"v1 D heal side", 1, 2, 8, 0.5 - below, 1999, 100, 100},
		{"v1 D loss below zero", 1, 2, 8, 0.5, 1999, 100, -1899},
		{"v5 F pickup", 5, 2, 13, 1.0/3 - below, 1999, 100, 2099},
		{"v5 F loss", 5, 2, 13, 1.0 / 3, 1999, 100, -1899},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The non-leader member moves; the leader's wallet must not change.
			f, runID := enterMap6(t, goldRNG{f: tc.draw, amount: tc.amount}, tc.variant, tc.x, tc.y, 500, tc.money)
			f.send(t, runID, 1, "south", "")
			if got := f.wallets(t); !reflect.DeepEqual(got, []int{500, tc.want}) {
				t.Fatalf("wallets %v, want [500 %d]", got, tc.want)
			}
		})
	}
}

// A failed commit applies nothing; the retried command applies once, and a
// replay after reload or a stale competing command never redraws or reapplies.
func TestRunMap6GoldAppliesOncePerCommand(t *testing.T) {
	ctx := context.Background()
	f, runID := enterMap6(t, goldRNG{f: 0.5, amount: 1500}, 1, 0, 8, 100, 100)
	before := *f.run(t, runID)

	f.store.armed.Store(true)
	f.clock.add(3 * time.Second)
	cmd, err := f.command(t, runID, 0, "south", "")
	f.store.armed.Store(false)
	if !errors.Is(err, errInjected) || !reflect.DeepEqual(f.wallets(t), []int{100, 100}) || !reflect.DeepEqual(before, *f.run(t, runID)) {
		t.Fatal("failed commit applied", err, f.wallets(t))
	}
	first, err := f.svc.Command(ctx, cmd)
	if err != nil || !reflect.DeepEqual(f.wallets(t), []int{1600, 100}) {
		t.Fatal("retry", err, f.wallets(t))
	}

	// A different amount on replay would show a redraw.
	f.reseed(t, goldRNG{f: 0.5, amount: 1999})
	if again, err := f.svc.Command(ctx, cmd); err != nil || !reflect.DeepEqual(again, first) || !reflect.DeepEqual(f.wallets(t), []int{1600, 100}) {
		t.Fatal("replay", again, err, f.wallets(t))
	}
	stale := runhost.Command{PlayerID: f.actors[1].PlayerID, ActorID: f.actors[1].ID, RunID: runID, ID: id.New(), Version: cmd.Version, Action: "south"}
	if _, err := f.svc.Command(ctx, stale); !errors.Is(err, runhost.ErrConflict) || !reflect.DeepEqual(f.wallets(t), []int{1600, 100}) {
		t.Fatal("stale", err, f.wallets(t))
	}
}

// Both members racing onto the pickup at one version apply exactly one
// change to exactly one wallet.
func TestRunMap6GoldRaceConservesWallets(t *testing.T) {
	f, runID := enterMap6(t, goldRNG{f: 0.5, amount: 1000}, 1, 0, 8, 100, 100)
	f.clock.add(3 * time.Second)
	version := f.run(t, runID).Version
	stats := testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(worker, op int) error {
		c := f.actors[(worker+op)%2]
		_, err := f.svc.Command(context.Background(), runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: runID, ID: "south-" + c.ID, Version: version, Action: "south"})
		if errors.Is(err, runhost.ErrConflict) {
			return nil
		}
		return err
	})
	if stats.Failures != 0 || stats.Deadlocks != 0 {
		t.Fatal(stats)
	}
	got := f.wallets(t)
	if f.run(t, runID).Version != version+1 || got[0]+got[1] != 1200 || (got[0] != 1100 && got[1] != 1100) {
		t.Fatal("race", got)
	}
}
