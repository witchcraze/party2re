package database_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/id"
)

// Runs on the shared DB: every assertion is scoped to characters this test created.
func TestCharacterMemoryRepository(t *testing.T) {
	ctx := context.Background()
	db := database.OpenTestDB(t)
	repo, err := database.NewCharacterMemoryRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	characters, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	g, leader, err := database.CreateTestGuildWithLeader(ctx, db, "Mem"+id.New()[:8], 0)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, leader)
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		if _, err := db.ExecContext(cleanupCtx, "DELETE FROM guild_members WHERE guild_id = ?", g.ID); err != nil {
			t.Errorf("cleanup guild_members %s: %v", g.ID, err)
		}
		if _, err := db.ExecContext(cleanupCtx, "DELETE FROM guilds WHERE id = ?", g.ID); err != nil {
			t.Errorf("cleanup guild %s: %v", g.ID, err)
		}
	})
	if err := repo.AppendMemory(ctx, leader.ID, corecharacter.MemoryGuildFound, "first"); err != nil {
		t.Fatal(err)
	}
	// The snapshot is taken at write time: later changes must not rewrite it.
	renamed := leader
	renamed.Level, renamed.SP = leader.Level+4, leader.SP+7
	if err := characters.Update(ctx, renamed); err != nil {
		t.Fatal(err)
	}
	if err := repo.AppendMemory(ctx, leader.ID, corecharacter.MemoryJobMaster, "second"); err != nil {
		t.Fatal(err)
	}
	// A rolled-back operation leaves no entry.
	rollback := errors.New("rollback")
	if err := database.RunInTx(ctx, db, func(txCtx context.Context) error {
		if err := repo.AppendMemory(txCtx, leader.ID, corecharacter.MemoryWish, "rolled back"); err != nil {
			return err
		}
		return rollback
	}); !errors.Is(err, rollback) {
		t.Fatal(err)
	}

	got, err := repo.ListMemories(ctx, leader.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Content != "second" || got[1].Content != "first" {
		t.Fatalf("want [second first] newest first, got %+v", got)
	}
	first, second := got[1], got[0]
	if first.Kind != corecharacter.MemoryGuildFound || first.Name != leader.Name || first.GuildName != g.Name ||
		first.Color != leader.Color || first.Level != leader.Level || first.JobID != leader.JobID ||
		first.Gender != string(leader.Gender) || first.SP != leader.SP || first.CreatedAt.IsZero() {
		t.Fatalf("first entry does not snapshot the character at write time: %+v (character %+v, guild %q)", first, leader, g.Name)
	}
	if second.Level != renamed.Level || second.SP != renamed.SP {
		t.Fatalf("second entry = %+v, want level %d sp %d", second, renamed.Level, renamed.SP)
	}
	if limited, err := repo.ListMemories(ctx, leader.ID, 1); err != nil || len(limited) != 1 || limited[0].Content != "second" {
		t.Fatalf("limit 1 = %+v, %v, want only the newest", limited, err)
	}

	if err := repo.AppendMemory(ctx, "no-such-character", corecharacter.MemoryBirth, "x"); !errors.Is(err, corecharacter.ErrNotFound) {
		t.Fatalf("unknown character err = %v, want ErrNotFound", err)
	}

	// Without a guild the snapshot has no guild name, and deletion removes the log.
	loner, err := database.CreateTestCharacter(ctx, db, "MemLoner")
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, loner)
	if err := repo.AppendMemory(ctx, loner.ID, corecharacter.MemoryBirth, "born"); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.ListMemories(ctx, loner.ID, 10); err != nil || len(got) != 1 || got[0].GuildName != "" {
		t.Fatalf("loner memories = %+v, %v", got, err)
	}
	if err := characters.Delete(ctx, loner.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.ListMemories(ctx, loner.ID, 10); err != nil || len(got) != 0 {
		t.Fatalf("memories after deletion = %+v, %v", got, err)
	}
}

// Runs on the shared DB: every assertion is scoped to characters this test created.
func TestCharacterMemoryRepositoryKeepsNewestEntries(t *testing.T) {
	ctx := t.Context()
	db := database.OpenTestDB(t)
	repo, err := database.NewCharacterMemoryRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := database.CreateTestCharacter(ctx, db, "MemCap")
	if err != nil {
		t.Fatal(err)
	}
	other, err := database.CreateTestCharacter(ctx, db, "MemCapOther")
	if err != nil {
		t.Fatal(err)
	}
	characters, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, c := range []corecharacter.Character{owner, other} {
			if err := characters.Delete(context.Background(), c.ID); err != nil {
				t.Error(err)
			}
			if _, err := db.ExecContext(context.Background(), `DELETE FROM players WHERE id = ?`, c.PlayerID); err != nil {
				t.Error(err)
			}
		}
	})
	// All rows share one time: only the write order decides which are newest.
	for characterID, rows := range map[string]int{owner.ID: character.MaxMemories - 1, other.ID: character.MaxMemories + 5} {
		if _, err := db.ExecContext(ctx, `
			INSERT INTO character_memories (character_id, kind, content, name, level, job_id, gender, sp, created_at)
			SELECT ?, 'wish', CONCAT('seed-', LPAD(seq, 4, '0')), 'x', 1, 'x', 'm', 0, '2026-01-01' FROM seq_1_to_9999 WHERE seq <= ? ORDER BY seq
		`, characterID, rows); err != nil {
			t.Fatal(err)
		}
	}
	check := func(characterID string, want int, newest, oldest string) {
		t.Helper()
		got, err := repo.ListMemories(ctx, characterID, 2*character.MaxMemories)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != want || got[0].Content != newest || got[len(got)-1].Content != oldest {
			t.Fatalf("%d entries, newest %q, oldest %q; want %d, %q, %q", len(got), got[0].Content, got[len(got)-1].Content, want, newest, oldest)
		}
	}
	add := func(ctx context.Context, content string) error {
		return repo.AppendMemory(ctx, owner.ID, corecharacter.MemoryWish, content)
	}

	if err := add(ctx, "at cap"); err != nil {
		t.Fatal(err)
	}
	check(owner.ID, character.MaxMemories, "at cap", "seed-0001")
	if err := add(ctx, "over cap"); err != nil {
		t.Fatal(err)
	}
	check(owner.ID, character.MaxMemories, "over cap", "seed-0002")

	// An action that fails brings its dropped entry back.
	rollback := errors.New("rollback")
	if err := database.RunInTx(ctx, db, func(txCtx context.Context) error {
		return errors.Join(add(txCtx, "undone"), rollback)
	}); !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	check(owner.ID, character.MaxMemories, "over cap", "seed-0002")

	// Actions on one character serialize on its row, so the cap holds under concurrency.
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Go(func() {
			errs[i] = database.RunInTx(ctx, db, func(txCtx context.Context) error {
				var locked string
				if err := database.ExecutorFromContext(txCtx, db).QueryRowContext(txCtx, `SELECT id FROM characters WHERE id = ? FOR UPDATE`, owner.ID).Scan(&locked); err != nil {
					return err
				}
				return add(txCtx, "concurrent")
			})
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	check(owner.ID, character.MaxMemories, "concurrent", "seed-0010")

	// Another character's rows stay until its own next entry, which clears all of its excess.
	check(other.ID, character.MaxMemories+5, "seed-1004", "seed-0001")
	if err := repo.AppendMemory(ctx, other.ID, corecharacter.MemoryWish, "next"); err != nil {
		t.Fatal(err)
	}
	check(other.ID, character.MaxMemories, "next", "seed-0007")

	// Dropping entries waits for no other character, whose action may be waiting for this one.
	if err := database.RunInTx(ctx, db, func(txCtx context.Context) error {
		if err := repo.AppendMemory(txCtx, other.ID, corecharacter.MemoryWish, "unfinished"); err != nil {
			return err
		}
		hang, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		return add(hang, "meanwhile")
	}); err != nil {
		t.Fatal(err)
	}
	check(owner.ID, character.MaxMemories, "meanwhile", "seed-0011")
}
