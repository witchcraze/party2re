package database

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/id"
)

// Factory players share one hash, which must still authenticate like a real player's.
func TestTestPlayerTemplateReusesValidHash(t *testing.T) {
	a, err := testPlayerTemplate()
	if err != nil {
		t.Fatal(err)
	}
	b, err := testPlayerTemplate()
	if err != nil {
		t.Fatal(err)
	}
	if a.PasswordHash != b.PasswordHash {
		t.Fatal("password hash recomputed")
	}
	if !a.Authenticate(testPlayerPassword) {
		t.Fatal("factory password rejected")
	}
	if a.Authenticate("wrong-password") {
		t.Fatal("wrong password accepted")
	}
}

// Reusing the label of a deleted character must not leave uniqueness locks on
// uq_characters_name that deadlock with a neighboring label.
func TestCreateTestCharacterReusedLabelsDoNotDeadlock(t *testing.T) {
	db := OpenTestDB(t)
	chars, err := NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	players, err := NewPlayerRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	prefix := id.New()[:7]
	res := RunConcurrentStressTest(t, ConcurrencyStressConfig{Workers: 8, OpsPerWorker: 25}, func(worker, _ int) error {
		c, err := CreateTestCharacter(ctx, db, fmt.Sprintf("%s%d", prefix, worker))
		if err != nil {
			return err
		}
		if err := chars.Delete(ctx, c.ID); err != nil {
			return err
		}
		return players.Delete(ctx, c.PlayerID)
	})
	if res.Failures != 0 {
		t.Fatalf("%d of %d fixtures failed", res.Failures, res.TotalOps)
	}
}
