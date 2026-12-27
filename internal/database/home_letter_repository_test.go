package database_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/home"
)

func TestHomeRepository_DeleteLetter_ConcurrentMutualDeletion(t *testing.T) {
	db := database.OpenTestDB(t)

	ctx := context.Background()

	char1Name := fmt.Sprintf("Sender_%d", time.Now().UnixNano()%1000000)
	char2Name := fmt.Sprintf("Recipient_%d", time.Now().UnixNano()%1000000)
	char1, err := database.CreateTestCharacter(ctx, db, char1Name)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, char1)
	char2, err := database.CreateTestCharacter(ctx, db, char2Name)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, char2)

	repo, err := database.NewHomeRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	const letterCount = 20
	letters := make([]home.Letter, letterCount)
	for i := 0; i < letterCount; i++ {
		l := home.Letter{
			ID:                   fmt.Sprintf("ltr-%d-%d", time.Now().UnixNano()%100000000, i),
			SenderCharacterID:    char1.ID,
			SenderName:           char1.Name,
			RecipientCharacterID: char2.ID,
			RecipientName:        char2.Name,
			Content:              fmt.Sprintf("Hello %d", i),
			Color:                "#000000",
			CreatedAt:            time.Now().UTC().Add(time.Duration(i-letterCount) * time.Minute),
		}
		if err := repo.CreateLetter(ctx, l, letterCount, home.DefaultLetterWait); err != nil {
			t.Fatalf("failed to create test letter: %v", err)
		}
		letters[i] = l
	}

	// Concurrently delete each letter from sender and recipient simultaneously
	var wg sync.WaitGroup
	errs := make(chan error, letterCount*2)

	for _, l := range letters {
		letterID := l.ID

		wg.Add(2)
		go func() {
			defer wg.Done()
			if err := repo.DeleteLetter(ctx, letterID, char1.ID, home.LetterBoxOutbox); err != nil {
				errs <- fmt.Errorf("sender delete failed for %s: %w", letterID, err)
			}
		}()
		go func() {
			defer wg.Done()
			if err := repo.DeleteLetter(ctx, letterID, char2.ID, home.LetterBoxInbox); err != nil {
				errs <- fmt.Errorf("recipient delete failed for %s: %w", letterID, err)
			}
		}()
	}

	wg.Wait()
	close(errs)

	for err := range errs {
		t.Errorf("concurrent DeleteLetter returned error: %v", err)
	}

	// Verify that all letters have been physically purged without lost update
	for _, l := range letters {
		found, err := repo.GetLetterByID(ctx, l.ID)
		if !errors.Is(err, home.ErrLetterNotFound) {
			t.Errorf("letter %s was not purged after concurrent mutual deletion! err=%v, found letter: sender_del=%v, recipient_del=%v",
				l.ID, err, found.IsDeletedBySender, found.IsDeletedByRecipient)
		}
	}
}

func TestHomeRepository_DeleteLetter_SelfLetterIndependentAndConcurrent(t *testing.T) {
	db := database.OpenTestDB(t)
	ctx := context.Background()

	prefix := time.Now().UnixNano() % 1000000
	charA, err := database.CreateTestCharacter(ctx, db, fmt.Sprintf("SelfA_%d", prefix))
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, charA)
	charB, err := database.CreateTestCharacter(ctx, db, fmt.Sprintf("SelfB_%d", prefix))
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, charB)
	charC, err := database.CreateTestCharacter(ctx, db, fmt.Sprintf("SelfC_%d", prefix))
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, charC)

	repo, err := database.NewHomeRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Truncate(time.Second)

	t.Run("inbox delete preserves outbox copy until outbox delete purges", func(t *testing.T) {
		l := home.Letter{
			ID:                   fmt.Sprintf("self-in-%d", time.Now().UnixNano()%100000000),
			SenderCharacterID:    charA.ID,
			SenderName:           charA.Name,
			RecipientCharacterID: charA.ID,
			RecipientName:        charA.Name,
			Content:              "Inbox first",
			Color:                "#111111",
			CreatedAt:            now,
		}
		if err := repo.CreateLetter(ctx, l, home.DefaultLetterLogLimit, home.DefaultLetterWait); err != nil {
			t.Fatal(err)
		}

		if err := repo.DeleteLetter(ctx, l.ID, charA.ID, home.LetterBoxInbox); err != nil {
			t.Fatalf("inbox delete failed: %v", err)
		}
		// Duplicate inbox delete fails and does not touch outbox copy.
		if err := repo.DeleteLetter(ctx, l.ID, charA.ID, home.LetterBoxInbox); !errors.Is(err, home.ErrLetterNotFound) {
			t.Fatalf("duplicate inbox delete = %v, want ErrLetterNotFound", err)
		}
		stored, err := repo.GetLetterByID(ctx, l.ID)
		if err != nil {
			t.Fatalf("expected letter row to survive inbox delete, got %v", err)
		}
		if !stored.IsDeletedByRecipient || stored.IsDeletedBySender {
			t.Fatalf("flags = (sender:%v, recipient:%v), want (false, true)", stored.IsDeletedBySender, stored.IsDeletedByRecipient)
		}

		if err := repo.DeleteLetter(ctx, l.ID, charA.ID, home.LetterBoxOutbox); err != nil {
			t.Fatalf("outbox delete failed: %v", err)
		}
		if _, err := repo.GetLetterByID(ctx, l.ID); !errors.Is(err, home.ErrLetterNotFound) {
			t.Fatalf("expected purged letter, got %v", err)
		}
	})

	t.Run("outbox delete preserves inbox copy until inbox delete purges", func(t *testing.T) {
		l := home.Letter{
			ID:                   fmt.Sprintf("self-out-%d", time.Now().UnixNano()%100000000),
			SenderCharacterID:    charA.ID,
			SenderName:           charA.Name,
			RecipientCharacterID: charA.ID,
			RecipientName:        charA.Name,
			Content:              "Outbox first",
			Color:                "#222222",
			CreatedAt:            now.Add(time.Minute),
		}
		if err := repo.CreateLetter(ctx, l, home.DefaultLetterLogLimit, home.DefaultLetterWait); err != nil {
			t.Fatal(err)
		}

		if err := repo.DeleteLetter(ctx, l.ID, charA.ID, home.LetterBoxOutbox); err != nil {
			t.Fatalf("outbox delete failed: %v", err)
		}
		if err := repo.DeleteLetter(ctx, l.ID, charA.ID, home.LetterBoxOutbox); !errors.Is(err, home.ErrLetterNotFound) {
			t.Fatalf("duplicate outbox delete = %v, want ErrLetterNotFound", err)
		}
		stored, err := repo.GetLetterByID(ctx, l.ID)
		if err != nil {
			t.Fatalf("expected letter row to survive outbox delete, got %v", err)
		}
		if !stored.IsDeletedBySender || stored.IsDeletedByRecipient {
			t.Fatalf("flags = (sender:%v, recipient:%v), want (true, false)", stored.IsDeletedBySender, stored.IsDeletedByRecipient)
		}
		unread, err := repo.GetUnreadLetterCount(ctx, charA.ID)
		if err != nil || unread != 1 {
			t.Fatalf("unread = %d (%v), want 1", unread, err)
		}

		if err := repo.DeleteLetter(ctx, l.ID, charA.ID, home.LetterBoxInbox); err != nil {
			t.Fatalf("inbox delete failed: %v", err)
		}
		if _, err := repo.GetLetterByID(ctx, l.ID); !errors.Is(err, home.ErrLetterNotFound) {
			t.Fatalf("expected purged letter, got %v", err)
		}
	})

	t.Run("wrong box and unauthorized deletions are rejected without mutating", func(t *testing.T) {
		l := home.Letter{
			ID:                   fmt.Sprintf("non-self-%d", time.Now().UnixNano()%100000000),
			SenderCharacterID:    charA.ID,
			SenderName:           charA.Name,
			RecipientCharacterID: charB.ID,
			RecipientName:        charB.Name,
			Content:              "Cross-box check",
			Color:                "#333333",
			CreatedAt:            now.Add(2 * time.Minute),
		}
		if err := repo.CreateLetter(ctx, l, home.DefaultLetterLogLimit, home.DefaultLetterWait); err != nil {
			t.Fatal(err)
		}

		if err := repo.DeleteLetter(ctx, l.ID, charA.ID, home.LetterBoxInbox); !errors.Is(err, home.ErrLetterNotFound) {
			t.Fatalf("sender inbox delete = %v, want ErrLetterNotFound", err)
		}
		if err := repo.DeleteLetter(ctx, l.ID, charB.ID, home.LetterBoxOutbox); !errors.Is(err, home.ErrLetterNotFound) {
			t.Fatalf("recipient outbox delete = %v, want ErrLetterNotFound", err)
		}
		if err := repo.DeleteLetter(ctx, l.ID, charC.ID, home.LetterBoxInbox); !errors.Is(err, home.ErrForbidden) {
			t.Fatalf("unrelated inbox delete = %v, want ErrForbidden", err)
		}
		if err := repo.DeleteLetter(ctx, l.ID, charC.ID, home.LetterBoxOutbox); !errors.Is(err, home.ErrForbidden) {
			t.Fatalf("unrelated outbox delete = %v, want ErrForbidden", err)
		}
		if err := repo.DeleteLetter(ctx, l.ID, charA.ID, home.LetterBox("invalid")); err == nil {
			t.Fatal("expected error for invalid letter box")
		}

		stored, err := repo.GetLetterByID(ctx, l.ID)
		if err != nil || stored.IsDeletedBySender || stored.IsDeletedByRecipient {
			t.Fatalf("letter mutated unexpectedly: stored=%+v err=%v", stored, err)
		}
	})

	t.Run("concurrent inbox and outbox deletion of self-letters purges cleanly", func(t *testing.T) {
		const count = 10
		ids := make([]string, count)
		for i := range count {
			l := home.Letter{
				ID:                   fmt.Sprintf("self-conc-%d-%d", time.Now().UnixNano()%100000000, i),
				SenderCharacterID:    charA.ID,
				SenderName:           charA.Name,
				RecipientCharacterID: charA.ID,
				RecipientName:        charA.Name,
				Content:              fmt.Sprintf("Self %d", i),
				Color:                "#444444",
				CreatedAt:            now.Add(time.Duration(i+5) * time.Minute),
			}
			if err := repo.CreateLetter(ctx, l, count+5, home.DefaultLetterWait); err != nil {
				t.Fatal(err)
			}
			ids[i] = l.ID
		}

		var wg sync.WaitGroup
		errs := make(chan error, count*2)
		for _, letterID := range ids {
			wg.Add(2)
			go func() {
				defer wg.Done()
				if err := repo.DeleteLetter(ctx, letterID, charA.ID, home.LetterBoxInbox); err != nil {
					errs <- fmt.Errorf("inbox delete %s: %w", letterID, err)
				}
			}()
			go func() {
				defer wg.Done()
				if err := repo.DeleteLetter(ctx, letterID, charA.ID, home.LetterBoxOutbox); err != nil {
					errs <- fmt.Errorf("outbox delete %s: %w", letterID, err)
				}
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Errorf("concurrent self-letter delete error: %v", err)
		}
		for _, letterID := range ids {
			if found, err := repo.GetLetterByID(ctx, letterID); !errors.Is(err, home.ErrLetterNotFound) {
				t.Errorf("self-letter %s not purged: err=%v sender_del=%v recipient_del=%v", letterID, err, found.IsDeletedBySender, found.IsDeletedByRecipient)
			}
		}
	})
}
