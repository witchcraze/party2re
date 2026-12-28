package player_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/socialtest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

// Deleting an identity removes only that identity's mailbox copies (#1094).
func TestIdentityDeletionPreservesSurvivingMailboxCopies(t *testing.T) {
	f := newExpiryFixture(t)
	ctx := t.Context()
	homes, err := database.NewHomeRepository(f.db)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Now().UTC().Add(-time.Hour).Truncate(time.Microsecond)
	n := 0
	send := func(t *testing.T, from, to corecharacter.Character, mutate func(*home.Letter)) home.Letter {
		t.Helper()
		n++
		l := home.Letter{
			ID: id.New(), SenderCharacterID: from.ID, SenderName: from.Name,
			RecipientCharacterID: to.ID, RecipientName: to.Name,
			Content: fmt.Sprintf("letter %d", n), Color: "#123456", CreatedAt: base.Add(time.Duration(n) * time.Minute),
		}
		if mutate != nil {
			mutate(&l)
		}
		if err := homes.CreateLetter(ctx, l, 100, home.DefaultLetterWait); err != nil {
			t.Fatal(err)
		}
		return l
	}
	readAt := base.Add(-time.Minute)
	read := func(l *home.Letter) { l.IsRead, l.ReadAt = true, &readAt }
	gone := func(t *testing.T, letterID string) {
		t.Helper()
		if _, err := homes.GetLetterByID(ctx, letterID); !errors.Is(err, home.ErrLetterNotFound) {
			t.Fatalf("letter %s should be purged, got %v", letterID, err)
		}
	}
	ids := func(ls []home.Letter) []string {
		out := make([]string, len(ls))
		for i, l := range ls {
			out[i] = l.ID
		}
		return out
	}
	assertBox := func(t *testing.T, got []home.Letter, total int, want ...home.Letter) {
		t.Helper()
		if total != len(want) || len(got) != len(want) {
			t.Fatalf("box = %v (total %d), want %v", ids(got), total, ids(want))
		}
		for i := range want { // boxes list newest first
			w, g := want[len(want)-1-i], got[i]
			if g.ID != w.ID || g.SenderName != w.SenderName || g.RecipientName != w.RecipientName ||
				g.Content != w.Content || g.Color != w.Color || g.IsRead != w.IsRead || !g.CreatedAt.Equal(w.CreatedAt) {
				t.Fatalf("box[%d] = %+v, want %+v", i, g, w)
			}
		}
	}

	run := func(t *testing.T, deleteA func(a corecharacter.Character) error) {
		a, b, c := f.idle(t, "", 40), f.idle(t, "", 1), f.idle(t, "", 1)
		toB := send(t, a, b, nil)      // unread inbox copy
		toBRead := send(t, a, b, read) // read inbox copy
		toBHiddenForB := send(t, a, b, func(l *home.Letter) { l.IsDeletedByRecipient = true })
		toBHiddenForA := send(t, a, b, func(l *home.Letter) { l.IsDeletedBySender = true })
		fromB := send(t, b, a, nil) // B's outbox copy
		fromBHiddenForB := send(t, b, a, func(l *home.Letter) { l.IsDeletedBySender = true })
		self := send(t, a, a, nil)
		unrelated := send(t, c, a, nil)

		if err := deleteA(a); err != nil {
			t.Fatal(err)
		}
		if _, err := f.chars.FindByID(ctx, a.ID); !errors.Is(err, corecharacter.ErrNotFound) {
			t.Fatalf("character A still exists: %v", err)
		}

		inbox, total, err := homes.ListInboxLetters(ctx, b.ID, 20, 0)
		if err != nil {
			t.Fatal(err)
		}
		assertBox(t, inbox, total, toB, toBRead, toBHiddenForA)
		outbox, total, err := homes.ListOutboxLetters(ctx, b.ID, 20, 0)
		if err != nil {
			t.Fatal(err)
		}
		assertBox(t, outbox, total, fromB)
		if unread, err := homes.GetUnreadLetterCount(ctx, b.ID); err != nil || unread != 2 {
			t.Fatalf("unread = %d, %v; want 2", unread, err)
		}
		cOut, total, err := homes.ListOutboxLetters(ctx, c.ID, 20, 0)
		if err != nil {
			t.Fatal(err)
		}
		assertBox(t, cOut, total, unrelated)
		for _, l := range []home.Letter{toBHiddenForB, fromBHiddenForB, self} {
			gone(t, l.ID)
		}

		// Survivors keep owner-scoped permissions; nothing opens to others.
		if err := homes.MarkLetterAsRead(ctx, toB.ID, b.ID, base); err != nil {
			t.Fatal(err)
		}
		// The recipient copy is hidden, so this reports not-found before the ownership check.
		if err := homes.MarkLetterAsRead(ctx, unrelated.ID, b.ID, base); !errors.Is(err, home.ErrForbidden) && !errors.Is(err, home.ErrLetterNotFound) {
			t.Fatalf("mark unrelated = %v, want denial", err)
		}
		if err := homes.DeleteLetter(ctx, unrelated.ID, b.ID, home.LetterBoxInbox); !errors.Is(err, home.ErrForbidden) {
			t.Fatalf("delete unrelated = %v, want forbidden", err)
		}
		if err := homes.DeleteLetter(ctx, toB.ID, b.ID, home.LetterBoxInbox); err != nil {
			t.Fatal(err)
		}
		gone(t, toB.ID)
		if err := homes.DeleteLetter(ctx, fromB.ID, b.ID, home.LetterBoxOutbox); err != nil {
			t.Fatal(err)
		}
		gone(t, fromB.ID)

		// Removing the second owner purges whatever both owners have left.
		if err := f.accounts.DeleteAccount(ctx, b.PlayerID, deletionTestPassword); err != nil {
			t.Fatal(err)
		}
		gone(t, toBRead.ID)
		gone(t, toBHiddenForA.ID)
		if err := f.accounts.DeleteAccount(ctx, c.PlayerID, deletionTestPassword); err != nil {
			t.Fatal(err)
		}
		gone(t, unrelated.ID)
	}

	t.Run("expiry", func(t *testing.T) {
		run(t, func(corecharacter.Character) error { return f.sweep() })
	})
	t.Run("account deletion", func(t *testing.T) {
		run(t, func(a corecharacter.Character) error {
			return f.accounts.DeleteAccount(ctx, a.PlayerID, deletionTestPassword)
		})
	})
}

// A letter delivered while its recipient is being deleted must not outlive both owners' copies.
func TestCharacterDeletionRacingLetterDelivery(t *testing.T) {
	db := database.CreateTestDatabase(t, allTestTables(t)...)
	ctx := context.Background()
	charRepo, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	homes, err := database.NewHomeRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	chars, err := character.NewService(charRepo, socialtest.Character(), character.WithTransactionProvider(database.NewTransactionProvider(db)), character.WithTransactionRunner(txtest.UnusedRunner{}))
	if err != nil {
		t.Fatal(err)
	}
	newChar := func() corecharacter.Character {
		c, err := database.CreateTestCharacter(ctx, db, "Race")
		if err != nil {
			t.Fatal(err)
		}
		return c
	}

	const rounds, senders = 3, 4
	for round := 0; round < rounds; round++ {
		target := newChar()
		from := make([]corecharacter.Character, senders)
		for i := range from {
			from[i] = newChar()
		}
		fns := []func() error{func() error { _, err := chars.DeleteByPlayerID(ctx, target.PlayerID, nil); return err }}
		for _, s := range from {
			fns = append(fns, func() error {
				err := homes.CreateLetter(ctx, home.Letter{
					ID: id.New(), SenderCharacterID: s.ID, SenderName: s.Name,
					RecipientCharacterID: target.ID, RecipientName: target.Name,
					Content: "race", Color: "#000000", CreatedAt: time.Now().UTC(),
				}, 30, home.DefaultLetterWait)
				if errors.Is(err, home.ErrCharacterNotFound) {
					return nil
				}
				return err
			})
		}
		for i, err := range testutil.RunRace(fns...) {
			if err != nil {
				t.Fatalf("round %d fn %d: %v", round, i, err)
			}
		}
		var leaked int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM character_letters WHERE recipient_character_id = ? AND is_deleted_by_recipient = FALSE`, target.ID).Scan(&leaked); err != nil {
			t.Fatal(err)
		}
		if leaked != 0 {
			t.Fatalf("round %d: %d letters keep a copy for the deleted recipient", round, leaked)
		}
		for _, s := range from {
			if _, err := chars.DeleteByPlayerID(ctx, s.PlayerID, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
}
