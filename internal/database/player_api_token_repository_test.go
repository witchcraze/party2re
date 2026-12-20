package database

import (
	"errors"
	"testing"
	"time"

	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/testutil"
)

func TestNewPlayerAPITokenRepositoryNilDB(t *testing.T) {
	repo, err := NewPlayerAPITokenRepository(nil)
	if err == nil || repo != nil {
		t.Fatalf("NewPlayerAPITokenRepository(nil) = (%v, %v), want error", repo, err)
	}
}

func TestPlayerAPITokenRepositoryHoldsOneTokenPerPlayer(t *testing.T) {
	db := CreateTestDatabase(t, "players", "player_api_tokens")
	tokens, err := NewPlayerAPITokenRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx, now := t.Context(), time.Now().UTC().Truncate(time.Second)
	for _, id := range []string{"p1", "p2"} {
		if _, err := db.ExecContext(ctx, `INSERT INTO players (id, password_hash, created_at) VALUES (?, 'hash', UTC_TIMESTAMP(6))`, id); err != nil {
			t.Fatal(err)
		}
	}
	issue := func(playerID string, expires *time.Time) (coreplayer.APIToken, error) {
		token, _, err := coreplayer.NewAPIToken(playerID, expires, now)
		if err != nil {
			return token, err
		}
		return token, tokens.Save(ctx, token)
	}
	if _, err := tokens.FindByPlayerID(ctx, "p1"); !errors.Is(err, coreplayer.ErrAPITokenNotFound) {
		t.Fatalf("no token: %v", err)
	}
	expires, used := now.Add(48*time.Hour), now.Add(time.Hour)
	first, err := issue("p1", &expires)
	if err != nil {
		t.Fatal(err)
	}
	peer, err := issue("p2", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := tokens.TouchLastUsed(ctx, first.TokenHash, used); err != nil {
		t.Fatal(err)
	}
	got, err := tokens.FindByTokenHash(ctx, first.TokenHash)
	if err != nil || got.PlayerID != "p1" || got.ExpiresAt == nil || !got.ExpiresAt.Equal(expires) || got.LastUsedAt == nil || !got.LastUsedAt.Equal(used) {
		t.Fatalf("stored token = %+v, %v", got, err)
	}

	// A replacement starts unused, and a late use of the old secret does not mark it.
	second, err := issue("p1", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := tokens.TouchLastUsed(ctx, first.TokenHash, used); err != nil {
		t.Fatal(err)
	}
	if _, err := tokens.FindByTokenHash(ctx, first.TokenHash); !errors.Is(err, coreplayer.ErrAPITokenNotFound) {
		t.Fatalf("replaced token: %v", err)
	}
	if got, err := tokens.FindByPlayerID(ctx, "p1"); err != nil || got.TokenHash != second.TokenHash || got.LastUsedAt != nil || got.ExpiresAt != nil {
		t.Fatalf("replacement = %+v, %v", got, err)
	}

	res := testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(int, int) error {
		_, err := issue("p1", nil)
		return err
	})
	if res.Failures != 0 || res.Deadlocks != 0 {
		t.Fatalf("stress outcome: %+v", res)
	}
	var held int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM player_api_tokens WHERE player_id = 'p1'`).Scan(&held); err != nil || held != 1 {
		t.Fatalf("%d tokens after concurrent issues: %v", held, err)
	}

	if err := tokens.DeleteByPlayerID(ctx, "p1"); err != nil {
		t.Fatal(err)
	}
	if _, err := tokens.FindByPlayerID(ctx, "p1"); !errors.Is(err, coreplayer.ErrAPITokenNotFound) {
		t.Fatalf("revoked token: %v", err)
	}
	if _, err := tokens.FindByTokenHash(ctx, peer.TokenHash); err != nil {
		t.Fatalf("another player's token: %v", err)
	}
}
