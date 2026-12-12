package player_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	corescheduling "github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/testutil"
)

// expiryFixture limits the sweep to its own characters, as the database is shared.
type expiryFixture struct {
	*deletionFixture
	*database.CharacterRepository
	expiry     *character.InactivityExpiry
	activity   *character.ActivityService
	failDelete string        // character whose deletion fails after its SQL cleanup ran
	deleting   chan struct{} // receives when a record deletion starts
}

func (f *expiryFixture) ListRetentionEvidence(ctx context.Context) ([]character.RetentionEvidence, error) {
	list, err := f.CharacterRepository.ListRetentionEvidence(ctx)
	return slices.DeleteFunc(list, func(e character.RetentionEvidence) bool { return !slices.Contains(f.characterIDs, e.CharacterID) }), err
}

func (f *expiryFixture) DeleteIf(ctx context.Context, id string, confirm func(context.Context) error) error {
	if f.deleting != nil {
		f.deleting <- struct{}{}
	}
	if err := f.CharacterRepository.DeleteIf(ctx, id, confirm); err != nil {
		return err
	}
	if id == f.failDelete {
		return errInjected
	}
	return nil
}

func newExpiryFixture(t *testing.T) *expiryFixture {
	t.Helper()
	f := &expiryFixture{deletionFixture: newDeletionFixture(t)}
	f.CharacterRepository = f.chars.CharacterRepository
	clock, err := database.NewActivityRepository(f.db)
	if err != nil {
		t.Fatal(err)
	}
	if f.activity, err = character.NewActivityService(clock, database.NewTransactionProvider(f.db), nil); err != nil {
		t.Fatal(err)
	}
	f.expiry, err = character.NewInactivityExpiry(f.charSvc, f, struct{ corescheduling.Scheduler }{}, 30*24*time.Hour, logging.Nop(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *expiryFixture) sweep() error {
	return f.expiry.Handle(context.Background(), corescheduling.ScheduledAction{})
}

// idle creates a character last saved days ago.
func (f *expiryFixture) idle(t *testing.T, playerID string, days int) corecharacter.Character {
	t.Helper()
	c := f.character(t, playerID)
	if _, err := f.db.ExecContext(t.Context(), `INSERT INTO character_activity (character_id, last_gameplay_at, is_baseline) VALUES (?, ?, FALSE)`,
		c.ID, time.Now().AddDate(0, 0, -days).Unix()); err != nil {
		t.Fatal(err)
	}
	return c
}

func (f *expiryFixture) exists(t *testing.T, id string) bool {
	return f.count(t, `SELECT COUNT(*) FROM characters WHERE id = ?`, id) == 1
}

// play runs a command that locks the character's item but never its characters row, and
// reports whether the item still existed.
func (f *expiryFixture) play(id string, whileLocked func()) (played bool, err error) {
	ctx := f.activity.Begin(context.Background(), id)
	err = database.RunInTx(ctx, f.db, func(ctx context.Context) error {
		res, err := database.ExecutorFromContext(ctx, f.db).ExecContext(ctx, `UPDATE inventory_items SET quantity = quantity + 1 WHERE character_id = ?`, id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		played = n == 1
		if whileLocked != nil {
			whileLocked()
		}
		return err
	})
	return played, err
}

func TestInactivityExpiryKeepsAccountAndSiblings(t *testing.T) {
	f := newExpiryFixture(t)
	ctx := t.Context()
	owner, banned := f.player(t), f.player(t)
	gone, sibling, heir := f.idle(t, owner.ID, 40), f.idle(t, owner.ID, 20), f.idle(t, "", 1)
	last := f.idle(t, banned.ID, 40)
	shared, alone := f.createGuild(t, gone, heir), f.createGuild(t, last)
	if _, err := f.db.ExecContext(ctx, `UPDATE players SET banned_at = UTC_TIMESTAMP() WHERE id = ?`, banned.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.ExecContext(ctx, `UPDATE characters SET level = 50 WHERE id = ?`, sibling.ID); err != nil {
		t.Fatal(err)
	}
	_, token, err := f.accounts.CreateAPIToken(ctx, owner.ID, "keep", nil)
	if err != nil {
		t.Fatal(err)
	}

	f.failDelete = gone.ID
	if err := f.sweep(); !errors.Is(err, errInjected) {
		t.Fatalf("sweep = %v, want injected failure", err)
	}
	f.assertIntact(t, gone, sibling, heir)
	if f.leader(t, shared.ID) != gone.ID || f.exists(t, last.ID) {
		t.Fatal("a failed deletion must roll back alone")
	}
	f.failDelete = ""
	if err := f.sweep(); err != nil {
		t.Fatal(err)
	}
	f.assertIntact(t, sibling, heir)
	if f.exists(t, gone.ID) || f.leader(t, shared.ID) != heir.ID || f.leader(t, alone.ID) != "" || f.dissolutionNews(t, alone) != 1 {
		t.Fatal("expired characters or their guild state remain")
	}
	if n := f.count(t, `SELECT COUNT(*) FROM players WHERE id IN (?, ?)`, owner.ID, banned.ID); n != 2 {
		t.Fatalf("%d accounts remain, want 2", n)
	}
	if _, err := f.accounts.Authenticate(ctx, token); err != nil {
		t.Fatalf("API token of the surviving account: %v", err)
	}
}

// A command in flight may already hold rows the deletion needs, so the deletion must not
// hold the save clock while it waits for them.
func TestInactivityExpirySparesRacingCommand(t *testing.T) {
	f := newExpiryFixture(t)
	hero := f.idle(t, "", 40)
	f.deleting = make(chan struct{}, 1)
	locked := make(chan struct{})
	errSweep, errPlay := testutil.RunRace2(
		func() error {
			<-locked
			return f.sweep()
		},
		func() error {
			_, err := f.play(hero.ID, func() {
				close(locked)
				select {
				case <-f.deleting:
					// Let the deletion reach the locked item.
					<-time.After(200 * time.Millisecond)
				case <-time.After(30 * time.Second):
				}
			})
			return err
		},
	)
	if errSweep != nil || errPlay != nil {
		t.Fatalf("sweep = %v, command = %v", errSweep, errPlay)
	}
	f.assertIntact(t, hero)
	if n := f.count(t, `SELECT quantity FROM inventory_items WHERE character_id = ?`, hero.ID); n != 2 {
		t.Fatalf("quantity = %d, want the command's change", n)
	}
}

// Whichever side wins, a character played before its deletion survives whole and any
// other expired one is gone; nothing deadlocks.
func TestInactivityExpiryRacingGameplay(t *testing.T) {
	f := newExpiryFixture(t)
	heroes := make([]corecharacter.Character, testutil.GetStressConfig().Workers)
	played := make([]bool, len(heroes))
	for i := range heroes {
		heroes[i] = f.idle(t, "", 40)
	}
	f.createGuild(t, heroes[0], heroes[1:5]...)
	fns := []func() error{f.sweep}
	for i := range heroes {
		fns = append(fns, func() (err error) {
			// Spread the commands over the sweep, so either side can be first.
			<-time.After(time.Duration(i) * 10 * time.Millisecond)
			played[i], err = f.play(heroes[i].ID, nil)
			return err
		})
	}
	for i, err := range testutil.RunRace(fns...) {
		if err != nil {
			t.Errorf("worker %d: %v", i, err)
		}
	}
	survivors := 0
	for i, hero := range heroes {
		if f.exists(t, hero.ID) != played[i] {
			t.Errorf("character %d: played = %t, exists = %t", i, played[i], !played[i])
		}
		if played[i] {
			survivors++
			f.assertIntact(t, hero)
		}
	}
	t.Logf("%d of %d characters survived", survivors, len(heroes))
}
