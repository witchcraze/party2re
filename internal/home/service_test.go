package home

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/testutil/randomtest"
	"github.com/witchcraze/party2re/internal/validation"
)

type mockCharReader struct {
	chars map[string]corecharacter.Character
}

func (m *mockCharReader) FindByID(ctx context.Context, id string) (corecharacter.Character, error) {
	c, ok := m.chars[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

type mockCharUpdater struct {
	chars map[string]corecharacter.Character
}

func (m *mockCharUpdater) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	c, ok := m.chars[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func (m *mockCharUpdater) Update(ctx context.Context, char corecharacter.Character) error {
	m.chars[char.ID] = char
	return nil
}

type mockPetReader struct {
	pets map[string][]HomePet
	err  error
}

func (m *mockPetReader) ListHomePets(ctx context.Context, characterID string) ([]HomePet, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.pets[characterID], nil
}

type mockHomeRepo struct {
	homes          map[string]CharacterHome
	letters        map[string]Letter
	phrases        map[string][]CompanionPhrase
	notices        map[string][]DeliveryNotice
	chars          map[string]corecharacter.Character
	letterLogLimit int
	letterWait     time.Duration
	getHomeErr     error
	saveHomeErr    error
	listPhrasesErr error
	phraseLimit    int
}

func newMockHomeRepo(chars ...map[string]corecharacter.Character) *mockHomeRepo {
	var c map[string]corecharacter.Character
	if len(chars) > 0 {
		c = chars[0]
	} else {
		c = make(map[string]corecharacter.Character)
	}
	return &mockHomeRepo{
		homes:   make(map[string]CharacterHome),
		letters: make(map[string]Letter),
		phrases: make(map[string][]CompanionPhrase),
		notices: make(map[string][]DeliveryNotice),
		chars:   c,
	}
}

func (m *mockHomeRepo) GetHome(ctx context.Context, characterID string) (CharacterHome, error) {
	if m.getHomeErr != nil {
		return CharacterHome{}, m.getHomeErr
	}
	h, ok := m.homes[characterID]
	if !ok {
		return CharacterHome{
			CharacterID: characterID,
			TownID:      "",
			HouseStyle:  "",
			ExpiresAt:   nil,
			UpdatedAt:   time.Now().UTC(),
		}, nil
	}
	return h, nil
}

func (m *mockHomeRepo) SaveHome(ctx context.Context, home CharacterHome) error {
	if m.saveHomeErr != nil {
		return m.saveHomeErr
	}
	m.homes[home.CharacterID] = home
	return nil
}

func (m *mockHomeRepo) UpdateHomeWallpaper(ctx context.Context, characterID, wallpaper string) error {
	h, err := m.GetHome(ctx, characterID)
	if err != nil {
		return err
	}
	h.BgImg = wallpaper
	return m.SaveHome(ctx, h)
}

func (m *mockHomeRepo) LockTownHouseCapacityForUpdate(context.Context, string) error { return nil }

func (m *mockHomeRepo) CountActiveTownHouses(ctx context.Context, townID string, now time.Time) (int, error) {
	count := 0
	for _, h := range m.homes {
		if h.TownID == townID && h.IsActive(now) {
			count++
		}
	}
	return count, nil
}

func (m *mockHomeRepo) ListActiveTownHouses(ctx context.Context, townID string, now time.Time) ([]TownHouse, error) {
	list := []TownHouse{}
	for _, h := range m.homes {
		if h.TownID == townID && h.IsActive(now) {
			list = append(list, TownHouse{CharacterID: h.CharacterID, OwnerName: m.chars[h.CharacterID].Name, TownID: h.TownID, HouseStyle: h.HouseStyle, ExpiresAt: *h.ExpiresAt})
		}
	}
	return list, nil
}

func (m *mockHomeRepo) CreateLetter(ctx context.Context, letter Letter, logLimit int, wait time.Duration) error {
	m.letterLogLimit, m.letterWait = logLimit, wait
	m.letters[letter.ID] = letter
	return nil
}

func (m *mockHomeRepo) GetLetterByID(ctx context.Context, id string) (Letter, error) {
	l, ok := m.letters[id]
	if !ok {
		return Letter{}, ErrLetterNotFound
	}
	return l, nil
}

func (m *mockHomeRepo) ListInboxLetters(ctx context.Context, recipientID string, limit, offset int) ([]Letter, int, error) {
	var list []Letter
	for _, l := range m.letters {
		if l.RecipientCharacterID == recipientID && !l.IsDeletedByRecipient {
			list = append(list, l)
		}
	}
	return list, len(list), nil
}

func (m *mockHomeRepo) ListInboxLettersByCursor(ctx context.Context, recipientID string, limit int, beforeTime time.Time, beforeID string) ([]Letter, error) {
	var list []Letter
	for _, l := range m.letters {
		if l.RecipientCharacterID == recipientID && !l.IsDeletedByRecipient {
			if beforeTime.IsZero() && beforeID == "" {
				list = append(list, l)
			} else if !beforeTime.IsZero() && beforeID != "" {
				if l.CreatedAt.Before(beforeTime) || (l.CreatedAt.Equal(beforeTime) && l.ID < beforeID) {
					list = append(list, l)
				}
			} else if !beforeTime.IsZero() {
				if l.CreatedAt.Before(beforeTime) {
					list = append(list, l)
				}
			} else {
				if l.ID < beforeID {
					list = append(list, l)
				}
			}
		}
	}
	if len(list) > limit {
		list = list[:limit]
	}
	return list, nil
}

func (m *mockHomeRepo) ListOutboxLetters(ctx context.Context, senderID string, limit, offset int) ([]Letter, int, error) {
	var list []Letter
	for _, l := range m.letters {
		if l.SenderCharacterID == senderID && !l.IsDeletedBySender {
			list = append(list, l)
		}
	}
	return list, len(list), nil
}

func (m *mockHomeRepo) ListOutboxLettersByCursor(ctx context.Context, senderID string, limit int, beforeTime time.Time, beforeID string) ([]Letter, error) {
	var list []Letter
	for _, l := range m.letters {
		if l.SenderCharacterID == senderID && !l.IsDeletedBySender {
			if beforeTime.IsZero() && beforeID == "" {
				list = append(list, l)
			} else if !beforeTime.IsZero() && beforeID != "" {
				if l.CreatedAt.Before(beforeTime) || (l.CreatedAt.Equal(beforeTime) && l.ID < beforeID) {
					list = append(list, l)
				}
			} else if !beforeTime.IsZero() {
				if l.CreatedAt.Before(beforeTime) {
					list = append(list, l)
				}
			} else {
				if l.ID < beforeID {
					list = append(list, l)
				}
			}
		}
	}
	if len(list) > limit {
		list = list[:limit]
	}
	return list, nil
}

func (m *mockHomeRepo) GetUnreadLetterCount(ctx context.Context, recipientID string) (int, error) {
	var count int
	for _, l := range m.letters {
		if l.RecipientCharacterID == recipientID && !l.IsRead && !l.IsDeletedByRecipient {
			count++
		}
	}
	return count, nil
}

func (m *mockHomeRepo) MarkLetterAsRead(ctx context.Context, id, recipientID string, readAt time.Time) error {
	l, ok := m.letters[id]
	if !ok || l.IsDeletedByRecipient {
		return ErrLetterNotFound
	}
	if l.RecipientCharacterID != recipientID {
		return ErrForbidden
	}
	l.IsRead = true
	l.ReadAt = &readAt
	m.letters[id] = l
	return nil
}

func (m *mockHomeRepo) DeleteLetter(ctx context.Context, id, characterID string, box LetterBox) error {
	l, ok := m.letters[id]
	if !ok {
		return ErrLetterNotFound
	}
	if l.RecipientCharacterID != characterID && l.SenderCharacterID != characterID {
		return ErrForbidden
	}

	switch box {
	case LetterBoxInbox:
		if l.RecipientCharacterID != characterID || l.IsDeletedByRecipient {
			return ErrLetterNotFound
		}
		l.IsDeletedByRecipient = true
	case LetterBoxOutbox:
		if l.SenderCharacterID != characterID || l.IsDeletedBySender {
			return ErrLetterNotFound
		}
		l.IsDeletedBySender = true
	default:
		return fmt.Errorf("invalid letter box: %q", box)
	}

	if l.IsDeletedBySender && l.IsDeletedByRecipient {
		delete(m.letters, id)
	} else {
		m.letters[id] = l
	}
	return nil
}

func (m *mockHomeRepo) AddCompanionPhrase(ctx context.Context, phrase CompanionPhrase, limit int) error {
	m.phraseLimit = limit
	m.phrases[phrase.CharacterID] = append(m.phrases[phrase.CharacterID], phrase)
	return nil
}

func (m *mockHomeRepo) DeleteCompanionPhrase(ctx context.Context, id, characterID string) error {
	list := m.phrases[characterID]
	var updated []CompanionPhrase
	found := false
	for _, p := range list {
		if p.ID == id {
			found = true
			continue
		}
		updated = append(updated, p)
	}
	if !found {
		return ErrPhraseNotFound
	}
	m.phrases[characterID] = updated
	return nil
}

func (m *mockHomeRepo) ListCompanionPhrases(ctx context.Context, characterID string) ([]CompanionPhrase, error) {
	if m.listPhrasesErr != nil {
		return nil, m.listPhrasesErr
	}
	return m.phrases[characterID], nil
}

func (m *mockHomeRepo) AddDeliveryNotice(ctx context.Context, notice DeliveryNotice) error {
	m.notices[notice.CharacterID] = append(m.notices[notice.CharacterID], notice)
	return nil
}

func (m *mockHomeRepo) HasDeliveryNotice(ctx context.Context, characterID, noticeType string) (bool, error) {
	for _, n := range m.notices[characterID] {
		if n.NoticeType == noticeType {
			return true, nil
		}
	}
	return false, nil
}

func (m *mockHomeRepo) ListDeliveryNotices(ctx context.Context, characterID string) ([]DeliveryNotice, error) {
	return slices.Clone(m.notices[characterID]), nil
}

func (m *mockHomeRepo) ClearDeliveryNotices(ctx context.Context, characterID string, ids []string) error {
	m.notices[characterID] = slices.DeleteFunc(m.notices[characterID], func(n DeliveryNotice) bool { return slices.Contains(ids, n.ID) })
	return nil
}

func TestHomeService(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	chars := &mockCharReader{
		chars: map[string]corecharacter.Character{
			"char-1": {ID: "char-1", PlayerID: "player-1", Name: "Hero", Money: 1000},
			"char-2": {ID: "char-2", PlayerID: "player-2", Name: "Mage", Money: 500},
		},
	}
	repo := newMockHomeRepo(chars.chars)
	fixedTime := time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC)
	rng := randomtest.NewDeterministic(42)
	charUpdater := &mockCharUpdater{chars: chars.chars}
	runner := &mockTransactionRunner{chars: chars.chars}

	petReader := &mockPetReader{
		pets: map[string][]HomePet{
			"char-1": {
				{ID: "pet-1", CustomName: "ポチ", MonsterID: "m001"},
			},
		},
	}

	service, err := newHomeTestService(
		repo,
		chars,
		WithNowFunc(func() time.Time { return fixedTime }),
		WithRNG(rng),
		WithCharacterUpdater(charUpdater),
		WithEconomy(runner),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}
	service.SetHomePetReader(petReader)

	t.Run("visit home and update companion name", func(t *testing.T) {
		// Owner visit
		view, err := service.GetHomeView(ctx, "char-1", "char-1", "player-1")
		if err != nil {
			t.Fatalf("GetHomeView failed: %v", err)
		}
		if !view.IsOwner {
			t.Errorf("expected isOwner true")
		}

		// Visitor visit
		view, err = service.GetHomeView(ctx, "char-1", "char-2", "player-2")
		if err != nil {
			t.Fatalf("GetHomeView failed: %v", err)
		}
		if view.IsOwner {
			t.Errorf("expected isOwner false")
		}
	})

	t.Run("build house estate cycle, check house, and town limits", func(t *testing.T) {
		// Town 1 (メケメケ村: 500G, 5 days, max 10 houses, styles 001-004)
		buildRes, err := service.BuildHouse(ctx, "char-1", "town1", "001")
		if err != nil {
			t.Fatalf("BuildHouse failed: %v", err)
		}
		if buildRes.TownID != "town1" || buildRes.HouseStyle != "001" {
			t.Errorf("unexpected build result: %+v", buildRes)
		}
		if chars.chars["char-1"].Money != 500 {
			t.Errorf("expected money 500 after building, got %d", chars.chars["char-1"].Money)
		}

		// Second house attempt -> ErrAlreadyOwnsHouse
		_, err = service.BuildHouse(ctx, "char-1", "town1", "002")
		if !errors.Is(err, ErrAlreadyOwnsHouse) {
			t.Errorf("expected ErrAlreadyOwnsHouse, got %v", err)
		}

		// Invalid style -> ErrInvalidHouseStyle
		_, err = service.BuildHouse(ctx, "char-2", "town1", "099")
		if !errors.Is(err, ErrInvalidHouseStyle) {
			t.Errorf("expected ErrInvalidHouseStyle, got %v", err)
		}

		// Insufficient funds (Mage has 500G, town 2 costs 1500G)
		_, err = service.BuildHouse(ctx, "char-2", "town2", "005")
		if !errors.Is(err, ErrInsufficientFunds) {
			t.Errorf("expected ErrInsufficientFunds, got %v", err)
		}

		// List town houses
		list, err := service.ListTownHouses(ctx, "town1")
		if err != nil || len(list) != 1 {
			t.Errorf("expected 1 house in town1, got len=%d, err=%v", len(list), err)
		}
	})

	t.Run("set character color", func(t *testing.T) {
		if _, err := service.SetCharacterColor(ctx, "char-1", "#123456"); err != nil {
			t.Fatalf("SetCharacterColor failed: %v", err)
		}
		if chars.chars["char-1"].Color != "#123456" {
			t.Errorf("expected color #123456, got %s", chars.chars["char-1"].Color)
		}

		if _, err := service.SetCharacterColor(ctx, "char-1", "invalid"); err == nil {
			t.Errorf("expected error for invalid color")
		}
	})

	t.Run("send and read letter", func(t *testing.T) {
		letter, err := service.SendLetter(ctx, "char-1", "char-2", "Let's party!")
		if err != nil {
			t.Fatalf("SendLetter failed: %v", err)
		}
		if letter.SenderName != "Hero" || letter.RecipientName != "Mage" || letter.Color != "#123456" {
			t.Errorf("unexpected letter: %+v", letter)
		}

		// Recipient unread count
		count, err := service.GetUnreadLetterCount(ctx, "char-2")
		if err != nil || count != 1 {
			t.Errorf("expected 1 unread letter, got count=%d, err=%v", count, err)
		}

		// Recipient marks as read
		err = service.ReadLetter(ctx, letter.ID, "char-2")
		if err != nil {
			t.Fatalf("ReadLetter failed: %v", err)
		}

		count, _ = service.GetUnreadLetterCount(ctx, "char-2")
		if count != 0 {
			t.Errorf("expected 0 unread letters, got %d", count)
		}

		// Wrong recipient marks as read
		err = service.ReadLetter(ctx, letter.ID, "char-1")
		if !errors.Is(err, ErrForbidden) {
			t.Errorf("expected ErrForbidden, got %v", err)
		}

		// Delete letter by recipient -> recipient inbox is empty, but sender outbox still has it
		err = service.DeleteLetter(ctx, letter.ID, "char-2", LetterBoxInbox)
		if err != nil {
			t.Fatalf("DeleteLetter failed: %v", err)
		}

		inbox, err := service.ListInbox(ctx, "char-2", 10, 0)
		if err != nil || inbox.Total != 0 || len(inbox.Items) != 0 {
			t.Errorf("expected empty inbox after recipient deletion, got total=%d, len=%d", inbox.Total, len(inbox.Items))
		}

		outbox, err := service.ListOutbox(ctx, "char-1", 10, 0)
		if err != nil || outbox.Total != 1 || len(outbox.Items) != 1 {
			t.Errorf("expected sender outbox still retained, got total=%d, len=%d", outbox.Total, len(outbox.Items))
		}

		// Delete letter by sender -> sender outbox now empty as well
		err = service.DeleteLetter(ctx, letter.ID, "char-1", LetterBoxOutbox)
		if err != nil {
			t.Fatalf("DeleteLetter by sender failed: %v", err)
		}

		outbox, err = service.ListOutbox(ctx, "char-1", 10, 0)
		if err != nil || outbox.Total != 0 || len(outbox.Items) != 0 {
			t.Errorf("expected empty outbox after sender deletion, got total=%d, len=%d", outbox.Total, len(outbox.Items))
		}
	})

	t.Run("sender deletes letter first without affecting recipient inbox", func(t *testing.T) {
		letter, err := service.SendLetter(ctx, "char-1", "char-2", "Secret mission!")
		if err != nil {
			t.Fatalf("SendLetter failed: %v", err)
		}

		// Sender deletes letter from outbox immediately
		err = service.DeleteLetter(ctx, letter.ID, "char-1", LetterBoxOutbox)
		if err != nil {
			t.Fatalf("DeleteLetter by sender failed: %v", err)
		}

		// Sender outbox should be 0
		outbox, err := service.ListOutbox(ctx, "char-1", 10, 0)
		if err != nil || outbox.Total != 0 {
			t.Errorf("expected 0 letters in sender outbox, got total=%d", outbox.Total)
		}

		// Recipient still has unread letter count 1 and can read inbox
		count, err := service.GetUnreadLetterCount(ctx, "char-2")
		if err != nil || count != 1 {
			t.Errorf("expected 1 unread letter for recipient, got count=%d, err=%v", count, err)
		}

		inbox, err := service.ListInbox(ctx, "char-2", 10, 0)
		if err != nil || inbox.Total != 1 || len(inbox.Items) != 1 {
			t.Fatalf("expected 1 letter in recipient inbox, got total=%d", inbox.Total)
		}

		// Recipient marks as read
		err = service.ReadLetter(ctx, letter.ID, "char-2")
		if err != nil {
			t.Fatalf("ReadLetter failed: %v", err)
		}

		// Recipient deletes letter
		err = service.DeleteLetter(ctx, letter.ID, "char-2", LetterBoxInbox)
		if err != nil {
			t.Fatalf("DeleteLetter by recipient failed: %v", err)
		}

		inbox, err = service.ListInbox(ctx, "char-2", 10, 0)
		if err != nil || inbox.Total != 0 {
			t.Errorf("expected 0 letters in recipient inbox, got total=%d", inbox.Total)
		}
	})

	t.Run("self-letter deletes independently per mailbox and rejects invalid box", func(t *testing.T) {
		letter, err := service.SendLetter(ctx, "char-1", "char-1", "Note to self")
		if err != nil {
			t.Fatalf("SendLetter failed: %v", err)
		}
		if err := service.DeleteLetter(ctx, letter.ID, "char-1", LetterBox("other")); err == nil {
			t.Fatal("expected error for invalid letter box")
		}
		if err := service.DeleteLetter(ctx, letter.ID, "char-1", LetterBoxInbox); err != nil {
			t.Fatalf("inbox delete failed: %v", err)
		}
		inbox, err := service.ListInbox(ctx, "char-1", 10, 0)
		if err != nil || inbox.Total != 0 {
			t.Fatalf("expected empty inbox, got total=%d, err=%v", inbox.Total, err)
		}
		outbox, err := service.ListOutbox(ctx, "char-1", 10, 0)
		if err != nil || outbox.Total != 1 {
			t.Fatalf("expected outbox copy retained, got total=%d, err=%v", outbox.Total, err)
		}
		if err := service.DeleteLetter(ctx, letter.ID, "char-1", LetterBoxOutbox); err != nil {
			t.Fatalf("outbox delete failed: %v", err)
		}
		outbox, err = service.ListOutbox(ctx, "char-1", 10, 0)
		if err != nil || outbox.Total != 0 {
			t.Fatalf("expected empty outbox, got total=%d, err=%v", outbox.Total, err)
		}
	})

	t.Run("send letter validation and NFC normalization", func(t *testing.T) {
		// Control character rejection
		_, err := service.SendLetter(ctx, "char-1", "char-2", "Hello\x00World")
		if !errors.Is(err, validation.ErrControlCharacter) {
			t.Errorf("expected ErrControlCharacter, got %v", err)
		}

		// Zero-width character rejection
		_, err = service.SendLetter(ctx, "char-1", "char-2", "Hello\u200BWorld")
		if !errors.Is(err, validation.ErrZeroWidth) {
			t.Errorf("expected ErrZeroWidth, got %v", err)
		}

		// Bidi override rejection
		_, err = service.SendLetter(ctx, "char-1", "char-2", "Hello\u202EWorld")
		if !errors.Is(err, validation.ErrBidiOverride) {
			t.Errorf("expected ErrBidiOverride, got %v", err)
		}

		// Zalgo rejection (outside decode_pt stripped ranges)
		_, err = service.SendLetter(ctx, "char-1", "char-2", "Hello Z\u20D0\u20D1\u20D2algo")
		if !errors.Is(err, validation.ErrZalgo) {
			t.Errorf("expected ErrZalgo, got %v", err)
		}

		// decode_pt strips U+0300-U+036F; non-stripped combining marks still NFC normalize
		letter, err := service.SendLetter(ctx, "char-1", "char-2", "Cafe\u0301 か\u3099")
		if err != nil {
			t.Fatalf("expected SendLetter to succeed, got %v", err)
		}
		expectedContent := "Cafe が"
		if letter.Content != expectedContent {
			t.Errorf("expected decode_pt/NFC normalized content %q, got %q", expectedContent, letter.Content)
		}
	})

	t.Run("companion phrases teaching and talking", func(t *testing.T) {
		// Companion talks when no phrases taught -> returns empty phrase
		talk, err := service.TalkToCompanion(ctx, "char-1", 1)
		if err != nil || talk.Phrase != "" || talk.PetName != "ポチ" {
			t.Errorf("TalkToCompanion failed: %v, talk=%+v", err, talk)
		}

		// Teach phrase
		p1, err := service.TeachCompanionPhrase(ctx, "char-1", "クエッ！", 1)
		if err != nil || p1.Resident != "ポチ" {
			t.Fatalf("TeachCompanionPhrase = %+v, %v", p1, err)
		}

		// The owner's view lists the phrases.
		view, err := service.GetHomeView(ctx, "char-1", "char-1", "player-1")
		if err != nil || len(view.Private.Phrases) != 1 {
			t.Fatalf("expected 1 phrase, got %+v (%v)", view.Private, err)
		}

		// Companion talks taught phrase
		talk, err = service.TalkToCompanion(ctx, "char-1", 1)
		if err != nil || talk.Phrase != "クエッ！" || talk.PetName != "ポチ" {
			t.Errorf("expected 'クエッ！' from 'ポチ', got %+v", talk)
		}

		// Forget phrase
		forgotten, err := service.ForgetCompanionPhrase(ctx, p1.ID, "char-1")
		if err != nil || forgotten.Phrase != "クエッ！" {
			t.Fatalf("ForgetCompanionPhrase = %+v, %v", forgotten, err)
		}
		if _, err := service.ForgetCompanionPhrase(ctx, p1.ID, "char-1"); !errors.Is(err, ErrPhraseNotFound) {
			t.Fatalf("forgetting twice: %v", err)
		}

		if view, _ = service.GetHomeView(ctx, "char-1", "char-1", "player-1"); len(view.Private.Phrases) != 0 {
			t.Errorf("expected 0 phrases after forget, got %d", len(view.Private.Phrases))
		}
	})

	t.Run("teach companion phrase validation and NFC normalization", func(t *testing.T) {
		// Tab rejection
		_, err := service.TeachCompanionPhrase(ctx, "char-1", "Hello\tWorld", 1)
		if !errors.Is(err, validation.ErrControlCharacter) {
			t.Errorf("expected ErrControlCharacter for tab, got %v", err)
		}

		// Control character rejection
		_, err = service.TeachCompanionPhrase(ctx, "char-1", "Hello\x07World", 1)
		if !errors.Is(err, validation.ErrControlCharacter) {
			t.Errorf("expected ErrControlCharacter, got %v", err)
		}

		// Zero-width character rejection
		_, err = service.TeachCompanionPhrase(ctx, "char-1", "Hello\uFEFFWorld", 1)
		if !errors.Is(err, validation.ErrZeroWidth) {
			t.Errorf("expected ErrZeroWidth, got %v", err)
		}

		// Bidi override rejection
		_, err = service.TeachCompanionPhrase(ctx, "char-1", "Hello\u2066World", 1)
		if !errors.Is(err, validation.ErrBidiOverride) {
			t.Errorf("expected ErrBidiOverride, got %v", err)
		}

		// Zalgo rejection (outside decode_pt stripped ranges)
		_, err = service.TeachCompanionPhrase(ctx, "char-1", "Z\u20D0\u20D1\u20D2algo", 1)
		if !errors.Is(err, validation.ErrZalgo) {
			t.Errorf("expected ErrZalgo, got %v", err)
		}

		// Legacy HTML-escaped 120-char boundary (21 '"' = 126 > 120; 20 '"' = 120 <= 120)
		_, err = service.TeachCompanionPhrase(ctx, "char-1", strings.Repeat(`"`, 21), 1)
		if !errors.Is(err, ErrPhraseTooLong) {
			t.Errorf("expected ErrPhraseTooLong for 21 quotes, got %v", err)
		}
		maxQuotes := strings.Repeat(`"`, 20)
		cpQuotes, err := service.TeachCompanionPhrase(ctx, "char-1", maxQuotes, 1)
		if err != nil {
			t.Fatalf("expected 20 quotes to succeed, got %v", err)
		}
		if cpQuotes.Phrase != maxQuotes {
			t.Errorf("expected stored phrase %q, got %q", maxQuotes, cpQuotes.Phrase)
		}
		if _, err := service.ForgetCompanionPhrase(ctx, cpQuotes.ID, "char-1"); err != nil {
			t.Fatalf("cleanup: %v", err)
		}

		// decode_pt strips CR/LF and U+0300-U+036F; non-stripped marks NFC normalize
		cp, err := service.TeachCompanionPhrase(ctx, "char-1", "Cafe\u0301\nか\u3099", 1)
		if err != nil {
			t.Fatalf("expected TeachCompanionPhrase to succeed, got %v", err)
		}
		expectedPhrase := "Cafeが"
		if cp.Phrase != expectedPhrase {
			t.Errorf("expected decode_pt/NFC normalized phrase %q, got %q", expectedPhrase, cp.Phrase)
		}
		if _, err := service.ForgetCompanionPhrase(ctx, cp.ID, "char-1"); err != nil {
			t.Fatalf("cleanup: %v", err)
		}
	})

	t.Run("Heaven Wish companion support in home view, talking, teaching", func(t *testing.T) {
		// Set Heaven Wish companion for char-2 (0 ranch monsters, 1 Heaven companion Ortega)
		petReader.pets["char-2"] = []HomePet{
			{ID: "m-ortega", CustomName: "オルテガ", MonsterID: "ortega_icon"},
		}

		// GetHomeView returns ResidentPets
		view, err := service.GetHomeView(ctx, "char-2", "char-2", "player-2")
		if err != nil {
			t.Fatalf("GetHomeView failed: %v", err)
		}
		if len(view.ResidentPets) != 1 || view.ResidentPets[0].CustomName != "オルテガ" {
			t.Errorf("expected resident pet オルテガ, got %+v", view.ResidentPets)
		}

		// Teach phrase to Heaven companion
		_, err = service.TeachCompanionPhrase(ctx, "char-2", "父さんは生きている！", 1)
		if err != nil {
			t.Fatalf("TeachCompanionPhrase failed: %v", err)
		}

		// Talk to Heaven companion
		talk, err := service.TalkToCompanion(ctx, "char-2", 1)
		if err != nil {
			t.Fatalf("TalkToCompanion failed: %v", err)
		}
		if talk.PetName != "オルテガ" || talk.Phrase != "父さんは生きている！" {
			t.Errorf("unexpected dialogue response: %+v", talk)
		}
	})

	t.Run("TalkToCompanion non-existent character returns ErrCharacterNotFound", func(t *testing.T) {
		_, err := service.TalkToCompanion(ctx, "non-existent-char", 1)
		if !errors.Is(err, ErrCharacterNotFound) {
			t.Errorf("expected ErrCharacterNotFound, got %v", err)
		}
	})

	t.Run("0 pets rejection with ErrNoPetsAtHome", func(t *testing.T) {
		// char-3 has 0 pets
		chars.chars["char-3"] = corecharacter.Character{ID: "char-3", Name: "Guest"}
		_, err := service.TeachCompanionPhrase(ctx, "char-3", "こんにちは", 1)
		if !errors.Is(err, ErrNoPetsAtHome) {
			t.Errorf("expected ErrNoPetsAtHome, got %v", err)
		}

		_, err = service.TalkToCompanion(ctx, "char-3", 1)
		if !errors.Is(err, ErrNoPetsAtHome) {
			t.Errorf("expected ErrNoPetsAtHome, got %v", err)
		}
	})

	t.Run("delivery notices", func(t *testing.T) {
		err := service.AddDeliveryNotice(ctx, "char-1", "money_remittance", "1,000 G has arrived from Player 2!")
		if err != nil {
			t.Fatalf("AddDeliveryNotice failed: %v", err)
		}

		notices, err := service.ListDeliveryNotices(ctx, "char-1")
		if err != nil || len(notices) != 1 {
			t.Fatalf("expected 1 notice, got %d", len(notices))
		}

		err = service.ClearDeliveryNotices(ctx, "char-1", []string{notices[0].ID})
		if err != nil {
			t.Fatalf("ClearDeliveryNotices failed: %v", err)
		}

		notices, _ = service.ListDeliveryNotices(ctx, "char-1")
		if len(notices) != 0 {
			t.Errorf("expected 0 uncleared notices, got %d", len(notices))
		}

		// A flag adds one notice until it is cleared.
		for range 2 {
			if err := service.AddDeliveryFlag(ctx, "char-1", "money_transfer", "flag"); err != nil {
				t.Fatal(err)
			}
		}
		if notices, _ = service.ListDeliveryNotices(ctx, "char-1"); len(notices) != 1 {
			t.Fatalf("flag notices = %d, want 1", len(notices))
		}
		// Acknowledging an unobserved ID clears nothing.
		if err := service.ClearDeliveryNotices(ctx, "char-1", []string{"unobserved"}); err != nil {
			t.Fatal(err)
		}
		if notices, _ = service.ListDeliveryNotices(ctx, "char-1"); len(notices) != 1 {
			t.Fatalf("unobserved acknowledgment cleared %d notices", 1-len(notices))
		}
		if err := service.ClearDeliveryNotices(ctx, "char-1", []string{notices[0].ID}); err != nil {
			t.Fatal(err)
		}
		if err := service.AddDeliveryFlag(ctx, "char-1", "money_transfer", "flag"); err != nil {
			t.Fatal(err)
		}
		if notices, _ = service.ListDeliveryNotices(ctx, "char-1"); len(notices) != 1 {
			t.Fatalf("flag after clear = %d, want 1", len(notices))
		}
	})
}

func TestTeachCompanionPhraseLimit(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		set  int
		want int
	}{
		{"default when never set", 0, DefaultCompanionPhraseLimit},
		{"positive override", 5, 5},
		{"negative is ignored", -1, DefaultCompanionPhraseLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			chars := &mockCharReader{chars: map[string]corecharacter.Character{"char-1": {ID: "char-1"}}}
			repo := newMockHomeRepo()
			petReader := &mockPetReader{pets: map[string][]HomePet{"char-1": {{ID: "pet-1"}}}}
			service, err := newHomeTestService(repo, chars)
			if err != nil {
				t.Fatal(err)
			}
			service.SetHomePetReader(petReader)
			service.SetCompanionPhraseLimit(tc.set)

			// Capacity is enforced by eviction in the repository, so teaching is never rejected.
			for range DefaultCompanionPhraseLimit + 1 {
				if _, err := service.TeachCompanionPhrase(context.Background(), "char-1", "クエッ", 1); err != nil {
					t.Fatalf("teach rejected: %v", err)
				}
			}
			if repo.phraseLimit != tc.want {
				t.Errorf("limit = %d, want %d", repo.phraseLimit, tc.want)
			}
		})
	}
}

func TestCompanionResidentWeighting(t *testing.T) {
	t.Parallel()

	pets := []HomePet{
		{ID: "pet-1", CustomName: "ポチ"},
		{ID: "pet-2", CustomName: "タマ"},
	}

	t.Run("TalkToCompanion weights resident 0 by present characters", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name       string
			characters int
			wantBound  int
			wantByDraw []string
		}{
			{"two residents and one character", 1, 3, []string{"ポチ", "タマ", "ポチ"}},
			{"two residents and two characters", 2, 4, []string{"ポチ", "タマ", "ポチ", "ポチ"}},
			{"zero characters falls back to uniform", 0, 2, []string{"ポチ", "タマ"}},
			{"negative characters clamped to zero", -1, 2, []string{"ポチ", "タマ"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				for draw, want := range tc.wantByDraw {
					chars := &mockCharReader{chars: map[string]corecharacter.Character{"char-1": {ID: "char-1"}}}
					repo := newMockHomeRepo()
					repo.phrases["char-1"] = []CompanionPhrase{{ID: "p1", CharacterID: "char-1", Phrase: "こんにちは"}}
					rng := &scriptedRNG{vals: []int{draw, 0}}
					svc, err := newHomeTestService(repo, chars, WithRNG(rng))
					if err != nil {
						t.Fatal(err)
					}
					svc.SetHomePetReader(&mockPetReader{pets: map[string][]HomePet{"char-1": pets}})

					got, err := svc.TalkToCompanion(t.Context(), "char-1", tc.characters)
					if err != nil {
						t.Fatalf("draw=%d: TalkToCompanion failed: %v", draw, err)
					}
					if got.PetName != want || got.Phrase != "こんにちは" {
						t.Errorf("draw=%d: got %+v, want PetName=%q", draw, got, want)
					}
					if len(rng.bounds) < 1 || rng.bounds[0] != tc.wantBound {
						t.Errorf("draw=%d: bounds=%v, want first bound %d", draw, rng.bounds, tc.wantBound)
					}
				}
			})
		}
	})

	t.Run("TeachCompanionPhrase weights resident 0 by present characters", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name       string
			characters int
			wantBound  int
			wantByDraw []string
		}{
			{"two residents and one character", 1, 3, []string{"ポチ", "タマ", "ポチ"}},
			{"two residents and two characters", 2, 4, []string{"ポチ", "タマ", "ポチ", "ポチ"}},
			{"zero characters falls back to uniform", 0, 2, []string{"ポチ", "タマ"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				for draw, want := range tc.wantByDraw {
					chars := &mockCharReader{chars: map[string]corecharacter.Character{"char-1": {ID: "char-1"}}}
					repo := newMockHomeRepo()
					rng := &scriptedRNG{vals: []int{draw}}
					svc, err := newHomeTestService(repo, chars, WithRNG(rng))
					if err != nil {
						t.Fatal(err)
					}
					svc.SetHomePetReader(&mockPetReader{pets: map[string][]HomePet{"char-1": pets}})

					got, err := svc.TeachCompanionPhrase(t.Context(), "char-1", "クエッ", tc.characters)
					if err != nil {
						t.Fatalf("draw=%d: TeachCompanionPhrase failed: %v", draw, err)
					}
					if got.Resident != want {
						t.Errorf("draw=%d: Resident=%q, want %q", draw, got.Resident, want)
					}
					if len(rng.bounds) != 1 || rng.bounds[0] != tc.wantBound {
						t.Errorf("draw=%d: bounds=%v, want [%d]", draw, rng.bounds, tc.wantBound)
					}
				}
			})
		}
	})

	t.Run("no residents still returns ErrNoPetsAtHome even with present characters", func(t *testing.T) {
		t.Parallel()
		chars := &mockCharReader{chars: map[string]corecharacter.Character{"char-1": {ID: "char-1"}}}
		repo := newMockHomeRepo()
		svc, err := newHomeTestService(repo, chars)
		if err != nil {
			t.Fatal(err)
		}
		svc.SetHomePetReader(&mockPetReader{pets: map[string][]HomePet{}})

		if _, err := svc.TalkToCompanion(t.Context(), "char-1", 2); !errors.Is(err, ErrNoPetsAtHome) {
			t.Errorf("TalkToCompanion err=%v, want ErrNoPetsAtHome", err)
		}
		if _, err := svc.TeachCompanionPhrase(t.Context(), "char-1", "クエッ", 2); !errors.Is(err, ErrNoPetsAtHome) {
			t.Errorf("TeachCompanionPhrase err=%v, want ErrNoPetsAtHome", err)
		}
	})
}

func TestRandomPhraseNeedsNoResident(t *testing.T) {
	t.Parallel()
	repo, rng := newMockHomeRepo(), &scriptedRNG{vals: []int{2}}
	repo.phrases["char-1"] = []CompanionPhrase{{Phrase: "a"}, {Phrase: "b"}, {Phrase: "c"}}
	service, err := newHomeTestService(repo, &mockCharReader{}, WithRNG(rng))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := service.RandomPhrase(t.Context(), "char-1"); err != nil || got != "c" || len(rng.bounds) != 1 || rng.bounds[0] != 3 {
		t.Errorf("phrase %q, %v, bounds %v", got, err, rng.bounds)
	}
	if got, err := service.RandomPhrase(t.Context(), "untaught"); err != nil || got != "" {
		t.Errorf("untaught: %q, %v", got, err)
	}
}

func TestGetShareCardData(t *testing.T) {
	t.Parallel()
	newService := func(repo *mockHomeRepo, pets *mockPetReader) *Service {
		t.Helper()
		svc, err := newHomeTestService(repo, &mockCharReader{chars: map[string]corecharacter.Character{"owner": {ID: "owner", Name: "家主"}}})
		if err != nil {
			t.Fatal(err)
		}
		if pets != nil {
			svc.SetHomePetReader(pets)
		}
		return svc
	}

	repo := newMockHomeRepo()
	repo.phrases["owner"] = []CompanionPhrase{{Phrase: "やあ"}}
	pets := &mockPetReader{pets: map[string][]HomePet{"owner": {
		{CustomName: "スラ"},
		{MonsterID: "dragon"},
		{},
	}}}
	data, err := newService(repo, pets).GetShareCardData(t.Context(), "owner")
	if err != nil || data.Phrase != "やあ" || !slices.Equal(data.ResidentNames, []string{"スラ", "dragon", DefaultCompanionName}) {
		t.Fatalf("share card data: %+v, %v", data, err)
	}

	repo = newMockHomeRepo()
	data, err = newService(repo, nil).GetShareCardData(t.Context(), "owner")
	if err != nil || data.Phrase != "" || len(data.ResidentNames) != 0 {
		t.Fatalf("empty share card data: %+v, %v", data, err)
	}

	for _, bad := range []string{"a\nb", "a\u2066b"} {
		repo = newMockHomeRepo()
		repo.phrases["owner"] = []CompanionPhrase{{Phrase: bad}}
		if _, err := newService(repo, nil).GetShareCardData(t.Context(), "owner"); !errors.Is(err, ErrUnsafePhrase) {
			t.Fatalf("unsafe phrase %q err = %v, want ErrUnsafePhrase", bad, err)
		}
	}

	if _, err := newService(newMockHomeRepo(), nil).GetShareCardData(t.Context(), "missing"); !errors.Is(err, ErrCharacterNotFound) {
		t.Fatalf("missing char err = %v, want ErrCharacterNotFound", err)
	}

	storage := errors.New("storage down")
	for name, tc := range map[string]struct {
		repo *mockHomeRepo
		pets *mockPetReader
	}{
		"home":    {repo: &mockHomeRepo{getHomeErr: storage}},
		"pets":    {repo: newMockHomeRepo(), pets: &mockPetReader{err: storage}},
		"phrases": {repo: &mockHomeRepo{listPhrasesErr: storage}},
	} {
		if _, err := newService(tc.repo, tc.pets).GetShareCardData(t.Context(), "owner"); !errors.Is(err, storage) {
			t.Errorf("%s error = %v, want %v", name, err, storage)
		}
	}
}

func TestConcurrentTalkToCompanion(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	chars := &mockCharReader{
		chars: map[string]corecharacter.Character{
			"char-1": {ID: "char-1", Name: "Hero"},
		},
	}
	repo := newMockHomeRepo()
	petReader := &mockPetReader{
		pets: map[string][]HomePet{
			"char-1": {{ID: "pet-1", CustomName: "ポチ"}},
		},
	}
	service, err := newHomeTestService(repo, chars)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}
	service.SetHomePetReader(petReader)

	for i := 0; i < 5; i++ {
		_, _ = service.TeachCompanionPhrase(ctx, "char-1", fmt.Sprintf("phrase-%d", i), 1)
	}

	const goroutines = 100
	const iterations = 50
	var wg sync.WaitGroup
	wg.Add(goroutines)

	for g := 0; g < goroutines; g++ {
		go func() {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				res, err := service.TalkToCompanion(ctx, "char-1", 1)
				if err != nil || res.Phrase == "" || res.PetName != "ポチ" {
					t.Errorf("unexpected TalkToCompanion result: %v, %+v", err, res)
				}
			}
		}()
	}

	wg.Wait()
}

func TestListInboxByCursor(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	chars := &mockCharReader{
		chars: map[string]corecharacter.Character{
			"char-1": {ID: "char-1", Name: "Hero"},
			"char-2": {ID: "char-2", Name: "Friend"},
		},
	}
	repo := newMockHomeRepo()
	service, err := newHomeTestService(repo, chars)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	for i := 1; i <= 5; i++ {
		letID := fmt.Sprintf("let-%d", i)
		repo.letters[letID] = Letter{
			ID:                   letID,
			SenderCharacterID:    "char-2",
			SenderName:           "Friend",
			RecipientCharacterID: "char-1",
			RecipientName:        "Hero",
			Content:              fmt.Sprintf("Hello %d", i),
			CreatedAt:            now.Add(time.Duration(i) * time.Minute),
		}
	}

	page1, err := service.ListInboxByCursor(ctx, "char-1", 2, "")
	if err != nil {
		t.Fatalf("page 1 failed: %v", err)
	}
	if len(page1.Items) != 2 || !page1.HasMore || page1.NextCursor == "" {
		t.Fatalf("unexpected page 1: %+v", page1)
	}
}

func TestListOutboxByCursor(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	chars := &mockCharReader{
		chars: map[string]corecharacter.Character{
			"char-1": {ID: "char-1", Name: "Hero"},
			"char-2": {ID: "char-2", Name: "Friend"},
		},
	}
	repo := newMockHomeRepo()
	service, err := newHomeTestService(repo, chars)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	for i := 1; i <= 3; i++ {
		letID := fmt.Sprintf("out-%d", i)
		repo.letters[letID] = Letter{
			ID:                   letID,
			SenderCharacterID:    "char-1",
			SenderName:           "Hero",
			RecipientCharacterID: "char-2",
			RecipientName:        "Friend",
			Content:              fmt.Sprintf("Sent %d", i),
			CreatedAt:            now.Add(time.Duration(i) * time.Minute),
		}
	}

	page1, err := service.ListOutboxByCursor(ctx, "char-1", 2, "")
	if err != nil {
		t.Fatalf("page 1 failed: %v", err)
	}
	if len(page1.Items) != 2 || !page1.HasMore || page1.NextCursor == "" {
		t.Fatalf("unexpected page 1: %+v", page1)
	}
}

func TestSendLetterStoresBodyWithoutLineBreaks(t *testing.T) {
	t.Parallel()
	repo := newMockHomeRepo()
	chars := &mockCharReader{chars: map[string]corecharacter.Character{"char-1": {ID: "char-1", Name: "Hero"}}}
	service, err := newHomeTestService(repo, chars)
	if err != nil {
		t.Fatal(err)
	}
	letter, err := service.SendLetter(context.Background(), "char-1", "char-1", "1行目\r\n2行目")
	if err != nil {
		t.Fatalf("SendLetter failed: %v", err)
	}
	if letter.Content != "1行目2行目" {
		t.Fatalf("expected line breaks removed, got %q", letter.Content)
	}
}

func TestSendLetterLimits(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := newMockHomeRepo()
	chars := &mockCharReader{chars: map[string]corecharacter.Character{
		"char-1": {ID: "char-1", Name: "Hero"},
		"char-2": {ID: "char-2", Name: "Mage"},
	}}
	service, err := newHomeTestService(repo, chars)
	if err != nil {
		t.Fatal(err)
	}

	send := func(length int) error {
		_, err := service.SendLetter(ctx, "char-1", "char-2", strings.Repeat("あ", length))
		return err
	}
	if err := send(DefaultLetterMaxLength); err != nil {
		t.Fatalf("expected success at the default limit, got %v", err)
	}
	if repo.letterLogLimit != DefaultLetterLogLimit || repo.letterWait != DefaultLetterWait {
		t.Fatalf("expected default log limit and wait, got %d and %v", repo.letterLogLimit, repo.letterWait)
	}
	if err := send(DefaultLetterMaxLength + 1); !errors.Is(err, ErrContentTooLong) {
		t.Fatalf("expected ErrContentTooLong, got %v", err)
	}

	service.SetLetterLimits(0, -1, 0)
	if err := send(DefaultLetterMaxLength); err != nil {
		t.Fatalf("non-positive overrides must be ignored, got %v", err)
	}
	if repo.letterLogLimit != DefaultLetterLogLimit || repo.letterWait != DefaultLetterWait {
		t.Fatalf("non-positive overrides must preserve defaults, got %d and %v", repo.letterLogLimit, repo.letterWait)
	}

	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	service.SetLetterLimits(0, 0, 500*time.Millisecond)
	if err := send(DefaultLetterMaxLength); err != nil {
		t.Fatalf("sub-second wait override must be ignored, got %v", err)
	}
	if repo.letterWait != DefaultLetterWait {
		t.Fatalf("sub-second wait must preserve default %v, got %v", DefaultLetterWait, repo.letterWait)
	}
	if !IsLetterThrottled("char-1", "char-1", now, now, repo.letterWait) {
		t.Fatalf("expected consecutive letter to remain throttled with wait %v", repo.letterWait)
	}

	service.SetLetterLimits(5, 10, 7*time.Second)
	if err := send(10); err != nil {
		t.Fatalf("expected success at the override, got %v", err)
	}
	if repo.letterLogLimit != 5 || repo.letterWait != 7*time.Second {
		t.Fatalf("expected log limit 5 and wait 7s, got %d and %v", repo.letterLogLimit, repo.letterWait)
	}
	if err := send(11); !errors.Is(err, ErrContentTooLong) {
		t.Fatalf("expected ErrContentTooLong, got %v", err)
	}

	service.SetLetterLimits(0, 0, 500*time.Millisecond)
	if err := send(10); err != nil {
		t.Fatalf("sub-second wait override must be ignored after custom wait, got %v", err)
	}
	if repo.letterWait != 7*time.Second {
		t.Fatalf("sub-second wait must preserve 7s, got %v", repo.letterWait)
	}
	if !IsLetterThrottled("char-1", "char-1", now, now, repo.letterWait) {
		t.Fatalf("expected consecutive letter to remain throttled with wait %v", repo.letterWait)
	}
}

type stubHomePlayerReader struct {
	players map[string]coreplayer.Player
	err     error
}

func (s *stubHomePlayerReader) FindByID(_ context.Context, id string) (coreplayer.Player, error) {
	if s.err != nil {
		return coreplayer.Player{}, s.err
	}
	p, ok := s.players[id]
	if !ok {
		return coreplayer.Player{}, coreplayer.ErrPlayerNotFound
	}
	return p, nil
}

func TestService_SoftBannedOwnerExcludedFromViewAndHasHome(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	bannedAt := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	chars := &mockCharReader{chars: map[string]corecharacter.Character{
		"active":  {ID: "active", PlayerID: "p-active", Name: "Active", Color: "#ffffff"},
		"banned":  {ID: "banned", PlayerID: "p-banned", Name: "Banned", Color: "#ff0000"},
		"orphan":  {ID: "orphan", PlayerID: "p-orphan", Name: "Orphan", Color: "#00ff00"},
		"visitor": {ID: "visitor", PlayerID: "p-visitor", Name: "Visitor", Color: "#0000ff"},
	}}
	players := &stubHomePlayerReader{players: map[string]coreplayer.Player{
		"p-active":  {ID: "p-active"},
		"p-banned":  {ID: "p-banned", BannedAt: &bannedAt},
		"p-visitor": {ID: "p-visitor"},
	}}
	svc, err := newHomeTestService(newMockHomeRepo(chars.chars), chars, WithPlayerReader(players))
	if err != nil {
		t.Fatal(err)
	}

	view, err := svc.GetHomeView(ctx, "active", "", "")
	if err != nil || view.Owner.ID != "active" {
		t.Fatalf("active GetHomeView = %+v, %v", view, err)
	}
	if ok, err := svc.HasHome(ctx, "visitor", "active"); err != nil || !ok {
		t.Fatalf("active HasHome = (%t, %v), want (true, nil)", ok, err)
	}

	for _, id := range []string{"banned", "orphan"} {
		if _, err := svc.GetHomeView(ctx, id, "", ""); !errors.Is(err, ErrCharacterNotFound) {
			t.Fatalf("%s anonymous GetHomeView err = %v, want ErrCharacterNotFound", id, err)
		}
		if _, err := svc.GetHomeView(ctx, id, "visitor", "p-visitor"); !errors.Is(err, ErrCharacterNotFound) {
			t.Fatalf("%s visitor GetHomeView err = %v, want ErrCharacterNotFound", id, err)
		}
		if ok, err := svc.HasHome(ctx, "visitor", id); err != nil || ok {
			t.Fatalf("%s HasHome = (%t, %v), want (false, nil)", id, ok, err)
		}
	}

	storageErr := errors.New("player db unavailable")
	players.err = storageErr
	if _, err := svc.GetHomeView(ctx, "active", "", ""); !errors.Is(err, storageErr) {
		t.Fatalf("storage failure GetHomeView err = %v, want %v", err, storageErr)
	}
	if ok, err := svc.HasHome(ctx, "visitor", "active"); ok || !errors.Is(err, storageErr) {
		t.Fatalf("storage failure HasHome = (%t, %v), want (false, %v)", ok, err, storageErr)
	}
}

func TestService_SendLetterExcludesSoftBannedRecipient(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	bannedAt := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	chars := &mockCharReader{chars: map[string]corecharacter.Character{
		"sender": {ID: "sender", PlayerID: "p-sender", Name: "Sender", Color: "#0000ff"},
		"active": {ID: "active", PlayerID: "p-active", Name: "Active", Color: "#ffffff"},
		"banned": {ID: "banned", PlayerID: "p-banned", Name: "Banned", Color: "#ff0000"},
		"orphan": {ID: "orphan", PlayerID: "p-orphan", Name: "Orphan", Color: "#00ff00"},
	}}
	players := &stubHomePlayerReader{players: map[string]coreplayer.Player{
		"p-sender": {ID: "p-sender"},
		"p-active": {ID: "p-active"},
		"p-banned": {ID: "p-banned", BannedAt: &bannedAt},
	}}
	repo := newMockHomeRepo(chars.chars)
	svc, err := newHomeTestService(repo, chars, WithPlayerReader(players))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := svc.SendLetter(ctx, "sender", "active", "hello"); err != nil {
		t.Fatalf("active SendLetter err = %v, want nil", err)
	}
	if len(repo.letters) != 1 {
		t.Fatalf("letters count after active send = %d, want 1", len(repo.letters))
	}

	for _, id := range []string{"banned", "orphan"} {
		if _, err := svc.SendLetter(ctx, "sender", id, "hello"); !errors.Is(err, ErrCharacterNotFound) {
			t.Fatalf("%s SendLetter err = %v, want ErrCharacterNotFound", id, err)
		}
	}
	if len(repo.letters) != 1 {
		t.Fatalf("letters count after rejected sends = %d, want 1", len(repo.letters))
	}

	storageErr := errors.New("player db unavailable")
	players.err = storageErr
	if _, err := svc.SendLetter(ctx, "sender", "active", "hello"); !errors.Is(err, storageErr) {
		t.Fatalf("storage failure SendLetter err = %v, want %v", err, storageErr)
	}
}

func TestService_TalkToCompanionExcludesSoftBannedOwner(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	bannedAt := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	chars := &mockCharReader{chars: map[string]corecharacter.Character{
		"active": {ID: "active", PlayerID: "p-active", Name: "Active"},
		"banned": {ID: "banned", PlayerID: "p-banned", Name: "Banned"},
		"orphan": {ID: "orphan", PlayerID: "p-orphan", Name: "Orphan"},
	}}
	players := &stubHomePlayerReader{players: map[string]coreplayer.Player{
		"p-active": {ID: "p-active"},
		"p-banned": {ID: "p-banned", BannedAt: &bannedAt},
	}}
	repo := newMockHomeRepo(chars.chars)
	repo.phrases["active"] = []CompanionPhrase{{ID: "ph-1", CharacterID: "active", Phrase: "hi"}}
	svc, err := newHomeTestService(repo, chars, WithPlayerReader(players))
	if err != nil {
		t.Fatal(err)
	}
	svc.SetHomePetReader(&mockPetReader{pets: map[string][]HomePet{
		"active": {{ID: "pet-1", CustomName: "Slime"}},
		"banned": {{ID: "pet-2", CustomName: "Goblin"}},
		"orphan": {{ID: "pet-3", CustomName: "Bat"}},
	}})

	res, err := svc.TalkToCompanion(ctx, "active", 1)
	if err != nil || res.PetName != "Slime" || res.Phrase != "hi" {
		t.Fatalf("active TalkToCompanion = (%+v, %v), want (Slime/hi, nil)", res, err)
	}

	for _, id := range []string{"banned", "orphan"} {
		if _, err := svc.TalkToCompanion(ctx, id, 1); !errors.Is(err, ErrCharacterNotFound) {
			t.Fatalf("%s TalkToCompanion err = %v, want ErrCharacterNotFound", id, err)
		}
	}

	storageErr := errors.New("player db unavailable")
	players.err = storageErr
	if _, err := svc.TalkToCompanion(ctx, "active", 1); !errors.Is(err, storageErr) {
		t.Fatalf("storage failure TalkToCompanion err = %v, want %v", err, storageErr)
	}
}
