package challenge_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	"github.com/witchcraze/party2re/internal/challenge"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil"
)

// receiptFailure fails the command's last write, rolling back its transaction.
type receiptFailure struct {
	runhost.Store[challenge.Run]
	fail bool
}

var errReceiptWrite = errors.New("receipt write failure")

func (s *receiptFailure) SaveRunReceipt(ctx context.Context, r runhost.Receipt) error {
	if s.fail {
		return errReceiptWrite
	}
	return s.Store.SaveRunReceipt(ctx, r)
}

// owned counts a definition across a character's hand and depot.
func (f *runFixture) owned(t *testing.T, i int, def string) int {
	t.Helper()
	var n int
	err := f.db.QueryRowContext(context.Background(), `SELECT
		(SELECT COALESCE(SUM(quantity),0) FROM inventory_items WHERE character_id = ? AND definition_id = ?) +
		(SELECT COALESCE(SUM(quantity),0) FROM depot_items WHERE character_id = ? AND definition_id = ?)`,
		f.actors[i].ID, def, f.actors[i].ID, def).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// shiraberu on a Challenge treasure wave (vs_challenge.cgi:20–30,64–66;
// _npc_action.cgi:6–84): one box per member, an extra one per consumed
// item 215, empty boxes yield nothing, and the taken-treasure flag stops
// later treasure for the member who advances.
func TestRunTreasureWaveIntegration(t *testing.T) {
	f := newRunFixture(t, 2)
	ctx := context.Background()
	tier := f.cfg.Tiers[f.tier]
	tier.TreasureRound, tier.TreasureItemPool = 1, []string{"item-004"}
	f.cfg.Tiers[f.tier] = tier
	store := &receiptFailure{Store: f.store}
	f.cfg.Store = store
	f.restart(t)

	runID := f.enterParty(t)
	f.send(t, runID, 0, "advance", "")
	r := f.run(t, runID)
	if r.Round != 1 || len(r.Enemies) != 0 || len(r.Boxes) != 2 {
		t.Fatalf("treasure wave: round %d enemies %v boxes %+v", r.Round, r.Enemies, r.Boxes)
	}
	f.stage(t, runID, func(r *challenge.Run) {
		r.Boxes = append(r.Boxes, runhost.TreasureBox{ID: "box-3", Name: "丸い宝箱C"})
	})
	f.clock.add(3 * time.Second)
	if _, err := f.command(t, runID, 0, "advance", ""); !errors.Is(err, challenge.ErrEnemiesRemain) {
		t.Fatal("advanced past unopened boxes", err)
	}

	opened := f.send(t, runID, 0, "chest", "box-1")
	f.restart(t)
	if receipt, err := f.svc.Command(ctx, opened); err != nil || receipt.Box == nil || receipt.Box.ItemID != "item-004" || f.owned(t, 0, "item-004") != 1 {
		t.Fatal("replayed chest", receipt, err, f.owned(t, 0, "item-004"))
	}
	f.clock.add(3 * time.Second)
	before := *f.run(t, runID)
	if _, err := f.command(t, runID, 0, "chest", "box-2"); !errors.Is(err, runhost.ErrTreasureLimitReached) {
		t.Fatal("second box without item 215", err)
	}
	if after := f.run(t, runID); !reflect.DeepEqual(before, *after) {
		t.Fatal("rejected chest changed the run")
	}

	actorID := f.actors[0].ID
	if _, err := f.db.ExecContext(ctx, `UPDATE inventory_items SET definition_id = ? WHERE character_id = ? AND definition_id = 'item-105'`, runhost.ItemTreasurePocket, actorID); err != nil {
		t.Fatal(err)
	}
	f.stage(t, runID, func(r *challenge.Run) { r.Actor(actorID).SetHeldTool(runhost.ItemTreasurePocket) })
	before = *f.run(t, runID)
	store.fail = true
	if _, err := f.command(t, runID, 0, "chest", "box-2"); !errors.Is(err, errReceiptWrite) {
		t.Fatal("expected receipt write failure", err)
	}
	if f.owned(t, 0, runhost.ItemTreasurePocket) != 1 || f.owned(t, 0, "item-004") != 1 || !reflect.DeepEqual(before, *f.run(t, runID)) {
		t.Fatal("failed chest committed")
	}
	store.fail = false
	extra, err := f.command(t, runID, 0, "chest", "box-2")
	if err != nil || f.owned(t, 0, runhost.ItemTreasurePocket) != 0 || f.owned(t, 0, "item-004") != 2 {
		t.Fatal("extra box", err, f.owned(t, 0, runhost.ItemTreasurePocket), f.owned(t, 0, "item-004"))
	}
	stats := testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(int, int) error { _, err := f.svc.Command(ctx, extra); return err })
	if stats.Failures != 0 || f.owned(t, 0, "item-004") != 2 {
		t.Fatal("replayed extra box", stats, f.owned(t, 0, "item-004"))
	}

	empty := f.send(t, runID, 1, "chest", "box-3")
	if receipt, err := f.svc.Command(ctx, empty); err != nil || receipt.Box == nil || receipt.Box.ItemID != "" || f.owned(t, 1, "item-004") != 0 {
		t.Fatal("empty box", receipt, err)
	}

	// Both members hold the flag, so the zero RNG's treasure roll is never drawn.
	f.send(t, runID, 1, "advance", "")
	if r := f.run(t, runID); r.Round != 2 || len(r.Boxes) != 0 || len(r.Enemies) != 1 {
		t.Fatalf("flagged advance: round %d boxes %+v enemies %v", r.Round, r.Boxes, r.Enemies)
	}
}

// トレハンのいじ (_skill.cgi:6201–6219) replaces a treasure wave's chests; the
// stage table is not loaded then, so each new chest holds an orb.
func TestRunTreasureRetryIntegration(t *testing.T) {
	f := newRunFixture(t, 2)
	tier := f.cfg.Tiers[f.tier]
	tier.TreasureRound, tier.TreasureItemPool = 1, []string{"item-004"}
	f.cfg.Tiers[f.tier] = tier
	f.restart(t)
	runID := f.enterParty(t)
	f.send(t, runID, 0, "advance", "")
	f.stage(t, runID, func(r *challenge.Run) {
		r.Boxes = r.Boxes[:1]
		for _, c := range f.actors {
			r.Actor(c.ID).Jobs = corebattle.BattleJobs{JobID: "job-78", SP: 250}
		}
	})
	f.send(t, runID, 0, "job-78-entry-6", "box-1")
	r := f.run(t, runID)
	if len(r.Boxes) != 2 || r.Round != 1 || len(r.Enemies) != 0 {
		t.Fatalf("retried chests: round %d enemies %v boxes %+v", r.Round, r.Enemies, r.Boxes)
	}
	for i, box := range r.Boxes {
		if !box.IsUnopened() || box.ItemID < "item-060" || box.ItemID > "item-065" || r.Actor(f.actors[i].ID).Jobs.SP != 100 {
			t.Fatalf("retried chest %+v, jobs %+v", box, r.Actor(f.actors[i].ID).Jobs)
		}
	}
}

// Members racing for the same box: exactly one opens it, without deadlock.
func TestRunTreasureBoxRaceIntegration(t *testing.T) {
	f := newRunFixture(t, 2)
	tier := f.cfg.Tiers[f.tier]
	tier.TreasureRound, tier.TreasureItemPool = 1, []string{"item-004"}
	f.cfg.Tiers[f.tier] = tier
	f.restart(t)
	runID := f.enterParty(t)
	f.send(t, runID, 0, "advance", "")
	f.clock.add(3 * time.Second)
	version := f.run(t, runID).Version
	open := func(i int) func() error {
		c := f.actors[i]
		cmd := runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: runID, ID: id.New(), Version: version, Action: "chest", TargetID: "box-1"}
		return func() error { _, err := f.svc.Command(context.Background(), cmd); return err }
	}
	err0, err1 := testutil.RunRace2(open(0), open(1))
	if (err0 == nil) == (err1 == nil) || f.owned(t, 0, "item-004")+f.owned(t, 1, "item-004") != 1 {
		t.Fatal("box race", err0, err1)
	}
}

type blessingProvider struct {
	value battle.Blessing
	err   error
}

func (b *blessingProvider) GetActiveBlessing(context.Context, string) (battle.Blessing, error) {
	return b.value, b.err
}

// The treasure blessing reaches set_monster's box count from runhost.Common
// (_npc_action.cgi:498–505).
func TestRunTreasureBlessingIntegration(t *testing.T) {
	f := newRunFixture(t, 2)
	tier := f.cfg.Tiers[f.tier]
	tier.TreasureRound, tier.TreasureItemPool = 1, []string{"item-004"}
	f.cfg.Tiers[f.tier] = tier
	blessing := &blessingProvider{value: battle.BlessingTreasure, err: errors.New("blessing read failure")}
	f.cfg.Blessings = blessing
	f.restart(t)
	runID := f.enterParty(t)
	f.clock.add(3 * time.Second)
	failed, err := f.command(t, runID, 0, "advance", "")
	if !errors.Is(err, blessing.err) {
		t.Fatalf("blessing failure hidden: %v", err)
	}
	if r := f.run(t, runID); r.Round != 0 || len(r.Boxes) != 0 {
		t.Fatalf("failed advance committed")
	}
	if receipt, err := f.store.FindRunReceipt(context.Background(), runID, failed.ID); err != nil || receipt != nil {
		t.Fatalf("failed advance stored a receipt: %+v %v", receipt, err)
	}
	blessing.err = nil
	f.send(t, runID, 0, "advance", "")
	// Two living members plus the blessing's bonus box under the zero RNG.
	if r := f.run(t, runID); len(r.Boxes) != 3 {
		t.Fatalf("boxes %+v", r.Boxes)
	}
}
