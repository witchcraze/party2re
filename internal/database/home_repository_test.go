package database_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/id"
)

func TestHomeRepository_Database(t *testing.T) {
	db := database.OpenTestDB(t)

	ctx := context.Background()

	char1Name := id.New()[:corecharacter.MaxNameLength]
	char2Name := id.New()[:corecharacter.MaxNameLength]
	if char1Name == char2Name || len([]rune(char1Name)) > corecharacter.MaxNameLength || len([]rune(char2Name)) > corecharacter.MaxNameLength {
		t.Fatalf("fixture names must be distinct and fit without truncation: %q, %q", char1Name, char2Name)
	}
	char1, err := database.CreateTestCharacter(ctx, db, char1Name)
	if err != nil {
		t.Fatal(err)
	}
	char2, err := database.CreateTestCharacter(ctx, db, char2Name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for _, cid := range []string{char1.ID, char2.ID} {
			if _, err := db.ExecContext(cleanupCtx, "DELETE FROM character_homes WHERE character_id = ?", cid); err != nil {
				t.Errorf("cleanup character_homes for %s failed: %v", cid, err)
			}
			if _, err := db.ExecContext(cleanupCtx, "DELETE FROM character_depots WHERE character_id = ?", cid); err != nil {
				t.Errorf("cleanup character_depots for %s failed: %v", cid, err)
			}
			if _, err := db.ExecContext(cleanupCtx, "DELETE FROM characters WHERE id = ?", cid); err != nil {
				t.Errorf("cleanup characters for %s failed: %v", cid, err)
			}
		}
		for _, pid := range []string{char1.PlayerID, char2.PlayerID} {
			if pid != "" {
				if _, err := db.ExecContext(cleanupCtx, "DELETE FROM players WHERE id = ?", pid); err != nil {
					t.Errorf("cleanup players for %s failed: %v", pid, err)
				}
			}
		}
	})

	repo, err := database.NewHomeRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Home Estate Lifecycle
	t.Run("home estate lifecycle", func(t *testing.T) {
		h, err := repo.GetHome(ctx, char1.ID)
		if err != nil {
			t.Fatalf("GetHome failed: %v", err)
		}
		if h.TownID != "" || h.ExpiresAt != nil {
			t.Errorf("expected default home, got %+v", h)
		}

		now := time.Now().UTC().Truncate(time.Microsecond)
		expires := now.Add(5 * 24 * time.Hour)
		testTown := fmt.Sprintf("town_repo_%d", time.Now().UnixNano())

		h.TownID = testTown
		h.HouseStyle = "001"
		h.ExpiresAt = &expires
		err = repo.SaveHome(ctx, h)
		if err != nil {
			t.Fatalf("SaveHome failed: %v", err)
		}

		h, err = repo.GetHome(ctx, char1.ID)
		if err != nil || h.TownID != testTown || h.HouseStyle != "001" {
			t.Fatalf("unexpected home settings: %+v, err=%v", h, err)
		}

		count, err := repo.CountActiveTownHouses(ctx, testTown, now)
		if err != nil || count != 1 {
			t.Errorf("expected 1 active house in %s, got %d, err=%v", testTown, count, err)
		}

		list, err := repo.ListActiveTownHouses(ctx, testTown, now)
		if err != nil || len(list) != 1 || list[0].CharacterID != char1.ID || list[0].OwnerName != char1.Name {
			t.Errorf("ListActiveTownHouses failed: %+v, err=%v", list, err)
		}

		// The background changes alone, and also for someone who never built a house.
		for _, id := range []string{char1.ID, char2.ID} {
			before, err := repo.GetHome(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if err := repo.UpdateHomeWallpaper(ctx, id, "bg_goods"); err != nil {
				t.Fatal(err)
			}
			after, err := repo.GetHome(ctx, id)
			before.BgImg, before.UpdatedAt = "bg_goods", after.UpdatedAt
			if err != nil || !reflect.DeepEqual(after, before) {
				t.Errorf("home after a new wallpaper = %+v, want %+v, err=%v", after, before, err)
			}
		}
	})

	// 2. Letters (Mailbox)
	t.Run("letters lifecycle", func(t *testing.T) {
		letterID := fmt.Sprintf("letter_%d", time.Now().UnixNano())
		if len(letterID) > 32 {
			letterID = letterID[:32]
		}
		now := time.Now().UTC().Truncate(time.Microsecond)

		l := home.Letter{
			ID:                   letterID,
			SenderCharacterID:    char1.ID,
			SenderName:           char1.Name,
			RecipientCharacterID: char2.ID,
			RecipientName:        char2.Name,
			Content:              "Join our dungeon party!",
			Color:                "#ff0000",
			IsRead:               false,
			CreatedAt:            now,
		}

		err = repo.CreateLetter(ctx, l, home.DefaultLetterLogLimit, home.DefaultLetterWait)
		if err != nil {
			t.Fatalf("CreateLetter failed: %v", err)
		}

		count, err := repo.GetUnreadLetterCount(ctx, char2.ID)
		if err != nil || count != 1 {
			t.Errorf("expected 1 unread letter, got %d, err=%v", count, err)
		}

		inbox, total, err := repo.ListInboxLetters(ctx, char2.ID, 10, 0)
		if err != nil || total != 1 || len(inbox) != 1 {
			t.Errorf("ListInboxLetters failed: total=%d, len=%d, err=%v", total, len(inbox), err)
		}

		outbox, total, err := repo.ListOutboxLetters(ctx, char1.ID, 10, 0)
		if err != nil || total != 1 || len(outbox) != 1 {
			t.Errorf("ListOutboxLetters failed: total=%d, len=%d, err=%v", total, len(outbox), err)
		}

		// Mark read with wrong character
		err = repo.MarkLetterAsRead(ctx, l.ID, char1.ID, now)
		if !errors.Is(err, home.ErrForbidden) {
			t.Errorf("expected ErrForbidden when wrong char marks as read, got %v", err)
		}

		// Mark read with recipient
		err = repo.MarkLetterAsRead(ctx, l.ID, char2.ID, now)
		if err != nil {
			t.Fatalf("MarkLetterAsRead failed: %v", err)
		}

		count, _ = repo.GetUnreadLetterCount(ctx, char2.ID)
		if count != 0 {
			t.Errorf("expected 0 unread letters, got %d", count)
		}

		// Delete letter by recipient -> outbox for sender still has it
		err = repo.DeleteLetter(ctx, l.ID, char2.ID, home.LetterBoxInbox)
		if err != nil {
			t.Fatalf("DeleteLetter by recipient failed: %v", err)
		}

		inbox, total, err = repo.ListInboxLetters(ctx, char2.ID, 10, 0)
		if err != nil || total != 0 || len(inbox) != 0 {
			t.Errorf("expected 0 inbox letters after recipient deletion, got total=%d, len=%d", total, len(inbox))
		}

		outbox, total, err = repo.ListOutboxLetters(ctx, char1.ID, 10, 0)
		if err != nil || total != 1 || len(outbox) != 1 {
			t.Errorf("expected 1 outbox letter retained for sender, got total=%d, len=%d", total, len(outbox))
		}

		// Delete letter by sender -> outbox for sender now empty (both deleted -> purged)
		err = repo.DeleteLetter(ctx, l.ID, char1.ID, home.LetterBoxOutbox)
		if err != nil {
			t.Fatalf("DeleteLetter by sender failed: %v", err)
		}

		outbox, total, err = repo.ListOutboxLetters(ctx, char1.ID, 10, 0)
		if err != nil || total != 0 || len(outbox) != 0 {
			t.Errorf("expected 0 outbox letters after both deleted, got total=%d, len=%d", total, len(outbox))
		}

		// Letter is now fully purged
		_, err = repo.GetLetterByID(ctx, l.ID)
		if !errors.Is(err, home.ErrLetterNotFound) {
			t.Errorf("expected ErrLetterNotFound after both deleted, got %v", err)
		}

		// Sender deletes first scenario
		letterID2 := fmt.Sprintf("letter2_%d", time.Now().UnixNano())
		if len(letterID2) > 32 {
			letterID2 = letterID2[:32]
		}
		l2 := home.Letter{
			ID:                   letterID2,
			SenderCharacterID:    char1.ID,
			SenderName:           char1.Name,
			RecipientCharacterID: char2.ID,
			RecipientName:        char2.Name,
			Content:              "Sender deletes first test",
			Color:                "#00ff00",
			IsRead:               false,
			CreatedAt:            now.Add(time.Minute),
		}
		if err := repo.CreateLetter(ctx, l2, home.DefaultLetterLogLimit, home.DefaultLetterWait); err != nil {
			t.Fatalf("CreateLetter 2 failed: %v", err)
		}

		// Sender deletes
		if err := repo.DeleteLetter(ctx, l2.ID, char1.ID, home.LetterBoxOutbox); err != nil {
			t.Fatalf("DeleteLetter by sender failed: %v", err)
		}

		// Outbox is 0 for sender
		outbox, total, err = repo.ListOutboxLetters(ctx, char1.ID, 10, 0)
		if err != nil || total != 0 {
			t.Errorf("expected 0 outbox letters, got total=%d", total)
		}

		// Recipient still has unread count 1 and can view inbox
		count, err = repo.GetUnreadLetterCount(ctx, char2.ID)
		if err != nil || count != 1 {
			t.Errorf("expected 1 unread letter for recipient, got %d", count)
		}

		inbox, total, err = repo.ListInboxLetters(ctx, char2.ID, 10, 0)
		if err != nil || total != 1 {
			t.Errorf("expected 1 inbox letter for recipient, got total=%d", total)
		}

		// Recipient deletes
		if err := repo.DeleteLetter(ctx, l2.ID, char2.ID, home.LetterBoxInbox); err != nil {
			t.Fatalf("DeleteLetter by recipient failed: %v", err)
		}

		inbox, total, err = repo.ListInboxLetters(ctx, char2.ID, 10, 0)
		if err != nil || total != 0 {
			t.Errorf("expected 0 inbox letters for recipient, got total=%d", total)
		}
	})

	// 3. Companion Phrases
	t.Run("companion phrases CRUD", func(t *testing.T) {
		phraseID := fmt.Sprintf("phrase_%d", time.Now().UnixNano())
		if len(phraseID) > 32 {
			phraseID = phraseID[:32]
		}
		now := time.Now().UTC().Truncate(time.Microsecond)

		cp := home.CompanionPhrase{
			ID:          phraseID,
			CharacterID: char1.ID,
			Phrase:      "お宝みっけ！",
			CreatedAt:   now,
		}

		err = repo.AddCompanionPhrase(ctx, cp, home.DefaultCompanionPhraseLimit)
		if err != nil {
			t.Fatalf("AddCompanionPhrase failed: %v", err)
		}

		phrases, err := repo.ListCompanionPhrases(ctx, char1.ID)
		if err != nil || len(phrases) != 1 {
			t.Fatalf("expected 1 phrase, got %d, err=%v", len(phrases), err)
		}

		// Another character's phrase is indistinguishable from a missing one.
		if err := repo.DeleteCompanionPhrase(ctx, phraseID, char2.ID); !errors.Is(err, home.ErrPhraseNotFound) {
			t.Fatalf("foreign DeleteCompanionPhrase = %v, want ErrPhraseNotFound", err)
		}
		err = repo.DeleteCompanionPhrase(ctx, phraseID, char1.ID)
		if err != nil {
			t.Fatalf("DeleteCompanionPhrase failed: %v", err)
		}

		phrases, _ = repo.ListCompanionPhrases(ctx, char1.ID)
		if len(phrases) != 0 {
			t.Errorf("expected 0 phrases, got %d", len(phrases))
		}
	})

	// 4. Delivery Notices
	t.Run("delivery notices CRUD", func(t *testing.T) {
		noticeID := fmt.Sprintf("notice_%d", time.Now().UnixNano())
		if len(noticeID) > 32 {
			noticeID = noticeID[:32]
		}
		now := time.Now().UTC().Truncate(time.Microsecond)

		n := home.DeliveryNotice{
			ID:          noticeID,
			CharacterID: char1.ID,
			NoticeType:  "item_transfer",
			Message:     "500 G sent to depot",
			CreatedAt:   now,
		}

		later := n
		later.ID, later.CreatedAt = noticeID[:len(noticeID)-1]+"x", now.Add(time.Second)
		for _, notice := range []home.DeliveryNotice{n, later} {
			if err := repo.AddDeliveryNotice(ctx, notice); err != nil {
				t.Fatalf("AddDeliveryNotice failed: %v", err)
			}
		}

		notices, err := repo.ListDeliveryNotices(ctx, char1.ID)
		if err != nil || len(notices) != 2 {
			t.Fatalf("expected 2 notices, got %d, err=%v", len(notices), err)
		}

		// Another character cannot acknowledge them; the owner clears only listed IDs.
		if err := repo.ClearDeliveryNotices(ctx, char2.ID, []string{n.ID, later.ID}); err != nil {
			t.Fatalf("foreign ClearDeliveryNotices failed: %v", err)
		}
		if err := repo.ClearDeliveryNotices(ctx, char1.ID, []string{n.ID}); err != nil {
			t.Fatalf("ClearDeliveryNotices failed: %v", err)
		}

		notices, _ = repo.ListDeliveryNotices(ctx, char1.ID)
		if len(notices) != 1 || notices[0].ID != later.ID {
			t.Errorf("expected only the unacknowledged notice, got %+v", notices)
		}
	})
}

func TestHomeRepository_ActiveTownHousesExcludeSoftBannedOwners(t *testing.T) {
	db := database.OpenTestDB(t)
	ctx := context.Background()

	activeChar, err := database.CreateTestCharacter(ctx, db, id.New()[:corecharacter.MaxNameLength])
	if err != nil {
		t.Fatal(err)
	}
	bannedChar, err := database.CreateTestCharacter(ctx, db, id.New()[:corecharacter.MaxNameLength])
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for _, cid := range []string{activeChar.ID, bannedChar.ID} {
			if _, err := db.ExecContext(cleanupCtx, "DELETE FROM character_homes WHERE character_id = ?", cid); err != nil {
				t.Errorf("cleanup character_homes for %s failed: %v", cid, err)
			}
			if _, err := db.ExecContext(cleanupCtx, "DELETE FROM character_depots WHERE character_id = ?", cid); err != nil {
				t.Errorf("cleanup character_depots for %s failed: %v", cid, err)
			}
			if _, err := db.ExecContext(cleanupCtx, "DELETE FROM characters WHERE id = ?", cid); err != nil {
				t.Errorf("cleanup characters for %s failed: %v", cid, err)
			}
		}
		for _, pid := range []string{activeChar.PlayerID, bannedChar.PlayerID} {
			if pid != "" {
				if _, err := db.ExecContext(cleanupCtx, "DELETE FROM players WHERE id = ?", pid); err != nil {
					t.Errorf("cleanup players for %s failed: %v", pid, err)
				}
			}
		}
	})

	repo, err := database.NewHomeRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	expires := now.Add(5 * 24 * time.Hour)
	testTown := fmt.Sprintf("town_ban_%d", time.Now().UnixNano())

	for _, cid := range []string{activeChar.ID, bannedChar.ID} {
		if err := repo.SaveHome(ctx, home.CharacterHome{
			CharacterID: cid,
			TownID:      testTown,
			HouseStyle:  "001",
			ExpiresAt:   &expires,
			UpdatedAt:   now,
		}); err != nil {
			t.Fatalf("SaveHome(%s): %v", cid, err)
		}
	}

	if _, err := db.ExecContext(ctx, "UPDATE players SET banned_at = ? WHERE id = ?", now, bannedChar.PlayerID); err != nil {
		t.Fatalf("soft-ban player: %v", err)
	}

	count, err := repo.CountActiveTownHouses(ctx, testTown, now)
	if err != nil || count != 1 {
		t.Fatalf("CountActiveTownHouses = (%d, %v), want (1, nil)", count, err)
	}

	list, err := repo.ListActiveTownHouses(ctx, testTown, now)
	if err != nil {
		t.Fatalf("ListActiveTownHouses: %v", err)
	}
	if len(list) != 1 || list[0].CharacterID != activeChar.ID || list[0].OwnerName != activeChar.Name {
		t.Fatalf("ListActiveTownHouses = %+v, want only active character %s (%s)", list, activeChar.ID, activeChar.Name)
	}
}
