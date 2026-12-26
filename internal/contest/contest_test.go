package contest_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/contest"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
	"github.com/witchcraze/party2re/internal/validation"
)

// Mock repositories

type mockCharRepo struct {
	mu         sync.Mutex
	characters map[string]corecharacter.Character
}

func newMockCharRepo() *mockCharRepo {
	return &mockCharRepo{characters: make(map[string]corecharacter.Character)}
}

func (m *mockCharRepo) FindByID(ctx context.Context, id string) (corecharacter.Character, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	char, ok := m.characters[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return char, nil
}

func (m *mockCharRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return m.FindByID(ctx, id)
}

func (m *mockCharRepo) Update(ctx context.Context, char corecharacter.Character) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.characters[char.ID] = char
	return nil
}

// mockPrizes records deliveries; failOn makes the delivery to that character fail.
type mockPrizes struct {
	mu       sync.Mutex
	calls    []string // "gold|id|amount|round|rank" or "medals|id|quantity|notified" in call order
	failOn   string
	failWith error
}

func (m *mockPrizes) HoldContestGold(_ context.Context, id string, amount, round, rank int) error {
	return m.record(id, fmt.Sprintf("gold|%s|%d|%d|%d", id, amount, round, rank))
}

func (m *mockPrizes) DeliverContestMedals(_ context.Context, c corecharacter.Character, itemID string, quantity, notified int) error {
	return m.record(c.ID, fmt.Sprintf("medals|%s|%d|%d", c.ID, quantity, notified))
}

func (m *mockPrizes) record(id, call string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id == m.failOn {
		return m.failWith
	}
	m.calls = append(m.calls, call)
	return nil
}

// gold returns the gold holds recorded for characterID.
func (m *mockPrizes) gold(characterID string) []string {
	var out []string
	for _, call := range m.snapshot() {
		if strings.HasPrefix(call, "gold|"+characterID+"|") {
			out = append(out, call)
		}
	}
	return out
}

func (m *mockPrizes) snapshot() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.calls...)
}

type mockContestRepo struct {
	mu      sync.Mutex
	photos  map[string]contest.Photo
	feed    []contest.ScreenshotFeedEntry
	rounds  map[int]contest.ContestRound
	entries map[string]contest.ContestEntry
	votes   map[string]contest.ContestVote
	legends []contest.ContestLegend

	getActiveErr                  error
	getPreparingErr               error
	getPreparingRoundForUpdateErr error
	getRoundByNumberErr           error
	listEntriesByRoundErrByRound  map[int]error
	findEntryByCharacterErr       error
	findEntryByTitleErr           error
	listVotesErr                  error
}

func newMockContestRepo() *mockContestRepo {
	return &mockContestRepo{
		photos:                       make(map[string]contest.Photo),
		rounds:                       make(map[int]contest.ContestRound),
		entries:                      make(map[string]contest.ContestEntry),
		votes:                        make(map[string]contest.ContestVote),
		listEntriesByRoundErrByRound: make(map[int]error),
	}
}

func (m *mockContestRepo) SavePhoto(ctx context.Context, photo contest.Photo) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.photos[photo.ID] = photo
	return nil
}

func (m *mockContestRepo) FindPhotoByID(ctx context.Context, id string) (contest.Photo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.photos[id]
	if !ok {
		return contest.Photo{}, contest.ErrPhotoNotFound
	}
	return p, nil
}

func (m *mockContestRepo) FindPhotoByIDForUpdate(ctx context.Context, id string) (contest.Photo, error) {
	return m.FindPhotoByID(ctx, id)
}

func (m *mockContestRepo) ListPhotosByCharacterID(ctx context.Context, charID string) ([]contest.Photo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var res []contest.Photo
	for _, p := range m.photos {
		if p.CharacterID == charID {
			res = append(res, p)
		}
	}
	return res, nil
}

func (m *mockContestRepo) CountPhotosByCharacterID(ctx context.Context, charID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	count := 0
	for _, p := range m.photos {
		if p.CharacterID == charID {
			count++
		}
	}
	return count, nil
}

func (m *mockContestRepo) DeletePhoto(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.photos, id)
	return nil
}

func (m *mockContestRepo) LockScreenshotFeedForUpdate(context.Context) error {
	return nil
}

func (m *mockContestRepo) AppendScreenshotFeed(_ context.Context, entry contest.ScreenshotFeedEntry, maxEntries int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.feed = append([]contest.ScreenshotFeedEntry{entry}, m.feed...)
	if maxEntries > 0 && len(m.feed) > maxEntries {
		m.feed = m.feed[:maxEntries]
	}
	return nil
}

func (m *mockContestRepo) ListScreenshotFeed(_ context.Context, limit, offset int) ([]contest.ScreenshotFeedEntry, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	total := len(m.feed)
	if offset >= total {
		return []contest.ScreenshotFeedEntry{}, total, nil
	}
	end := min(offset+limit, total)
	return slices.Clone(m.feed[offset:end]), total, nil
}

func (m *mockContestRepo) GetRoundByNumber(ctx context.Context, round int) (contest.ContestRound, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.getRoundByNumberErr != nil {
		return contest.ContestRound{}, m.getRoundByNumberErr
	}
	r, ok := m.rounds[round]
	if !ok {
		return contest.ContestRound{}, contest.ErrContestNotFound
	}
	return r, nil
}

func (m *mockContestRepo) GetRoundByNumberForUpdate(ctx context.Context, round int) (contest.ContestRound, error) {
	return m.GetRoundByNumber(ctx, round)
}

func (m *mockContestRepo) GetActiveRound(ctx context.Context) (contest.ContestRound, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.getActiveErr != nil {
		return contest.ContestRound{}, m.getActiveErr
	}
	for _, r := range m.rounds {
		if r.Status == contest.StatusActive {
			return r, nil
		}
	}
	return contest.ContestRound{}, contest.ErrContestNotFound
}

func (m *mockContestRepo) GetActiveRoundForUpdate(ctx context.Context) (contest.ContestRound, error) {
	return m.GetActiveRound(ctx)
}

func (m *mockContestRepo) GetPreparingRound(ctx context.Context) (contest.ContestRound, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.getPreparingErr != nil {
		return contest.ContestRound{}, m.getPreparingErr
	}
	for _, r := range m.rounds {
		if r.Status == contest.StatusPreparing {
			return r, nil
		}
	}
	return contest.ContestRound{}, contest.ErrContestNotFound
}

func (m *mockContestRepo) GetPreparingRoundForUpdate(ctx context.Context) (contest.ContestRound, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.getPreparingRoundForUpdateErr != nil {
		return contest.ContestRound{}, m.getPreparingRoundForUpdateErr
	}
	if m.getPreparingErr != nil {
		return contest.ContestRound{}, m.getPreparingErr
	}
	for _, r := range m.rounds {
		if r.Status == contest.StatusPreparing {
			return r, nil
		}
	}
	return contest.ContestRound{}, contest.ErrContestNotFound
}

func (m *mockContestRepo) GetLatestSettledRound(ctx context.Context) (contest.ContestRound, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var latest contest.ContestRound
	found := false
	for _, r := range m.rounds {
		if r.Status == contest.StatusSettled {
			if !found || r.Round > latest.Round {
				latest = r
				found = true
			}
		}
	}
	if !found {
		return contest.ContestRound{}, contest.ErrContestNotFound
	}
	return latest, nil
}

func (m *mockContestRepo) SaveRound(ctx context.Context, round contest.ContestRound) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rounds[round.Round] = round
	return nil
}

func (m *mockContestRepo) TransitionRound(ctx context.Context, round contest.ContestRound, expectedStatus string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	existing, ok := m.rounds[round.Round]
	if !ok || existing.Status != expectedStatus {
		return contest.ErrRoundTransitionConflict
	}
	m.rounds[round.Round] = round
	return nil
}

func (m *mockContestRepo) SaveEntry(ctx context.Context, entry contest.ContestEntry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries[entry.ID] = entry
	return nil
}

func (m *mockContestRepo) FindEntryByID(ctx context.Context, id string) (contest.ContestEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entries[id]
	if !ok {
		return contest.ContestEntry{}, contest.ErrEntryNotFound
	}
	return e, nil
}

func (m *mockContestRepo) FindEntryByIDForUpdate(ctx context.Context, id string) (contest.ContestEntry, error) {
	return m.FindEntryByID(ctx, id)
}

func (m *mockContestRepo) FindEntryByRoundAndCharacter(ctx context.Context, round int, charID string) (contest.ContestEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.findEntryByCharacterErr != nil {
		return contest.ContestEntry{}, m.findEntryByCharacterErr
	}
	for _, e := range m.entries {
		if e.Round == round && e.CharacterID == charID {
			return e, nil
		}
	}
	return contest.ContestEntry{}, contest.ErrEntryNotFound
}

func (m *mockContestRepo) FindEntryByRoundAndTitle(ctx context.Context, round int, title string) (contest.ContestEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.findEntryByTitleErr != nil {
		return contest.ContestEntry{}, m.findEntryByTitleErr
	}
	for _, e := range m.entries {
		if e.Round == round && e.Title == title {
			return e, nil
		}
	}
	return contest.ContestEntry{}, contest.ErrEntryNotFound
}

func (m *mockContestRepo) ListEntriesByRound(ctx context.Context, round int) ([]contest.ContestEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.listEntriesByRoundErrByRound != nil {
		if err, ok := m.listEntriesByRoundErrByRound[round]; ok && err != nil {
			return nil, err
		}
	}
	var res []contest.ContestEntry
	for _, e := range m.entries {
		if e.Round == round {
			res = append(res, e)
		}
	}
	return res, nil
}

func (m *mockContestRepo) CountEntriesByRound(ctx context.Context, round int) (int, error) {
	entries, err := m.ListEntriesByRound(ctx, round)
	return len(entries), err
}

func (m *mockContestRepo) SaveVote(ctx context.Context, vote contest.ContestVote) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.votes[vote.ID] = vote
	return nil
}

func (m *mockContestRepo) HasVotedInRound(ctx context.Context, round int, voterCharID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, v := range m.votes {
		if v.Round == round && v.VoterCharacterID == voterCharID {
			return true, nil
		}
	}
	return false, nil
}

func (m *mockContestRepo) ListVotesByRound(ctx context.Context, round int) ([]contest.ContestVote, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var res []contest.ContestVote
	for _, v := range m.votes {
		if v.Round == round {
			res = append(res, v)
		}
	}
	return res, nil
}

func (m *mockContestRepo) ListVotesByEntryID(ctx context.Context, entryID string) ([]contest.ContestVote, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var res []contest.ContestVote
	for _, v := range m.votes {
		if v.EntryID == entryID {
			res = append(res, v)
		}
	}
	return res, m.listVotesErr
}

func (m *mockContestRepo) IncrementEntryVotes(ctx context.Context, entryID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entries[entryID]
	if !ok {
		return contest.ErrEntryNotFound
	}
	e.Votes++
	m.entries[entryID] = e
	return nil
}

func (m *mockContestRepo) SaveLegend(ctx context.Context, legend contest.ContestLegend) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.legends = append(m.legends, legend)
	return nil
}

func (m *mockContestRepo) ListLegends(ctx context.Context, limit, offset int) ([]contest.ContestLegend, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	total := len(m.legends)
	if offset >= len(m.legends) {
		return nil, total, nil
	}
	end := offset + limit
	if end > len(m.legends) {
		end = len(m.legends)
	}
	return m.legends[offset:end], total, nil
}

type mockGuildService struct {
	mu         sync.Mutex
	charGuilds map[string]contest.GuildRef
	points     map[string]int64
	disbanded  map[string]bool
}

func newMockGuildService() *mockGuildService {
	return &mockGuildService{
		charGuilds: make(map[string]contest.GuildRef),
		points:     make(map[string]int64),
		disbanded:  make(map[string]bool),
	}
}

func (m *mockGuildService) GuildOf(ctx context.Context, characterID string) (contest.GuildRef, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ref, ok := m.charGuilds[characterID]
	return ref, ok, nil
}

func (m *mockGuildService) AddPoints(ctx context.Context, guildID string, points int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.disbanded[guildID] {
		return nil
	}
	m.points[guildID] += points
	return nil
}

type mockNewsPublisher struct {
	mu   sync.Mutex
	news []string
	err  error
}

func newMockNewsPublisher() *mockNewsPublisher {
	return &mockNewsPublisher{}
}

func (m *mockNewsPublisher) PublishNews(_ context.Context, _, line string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.news = append(m.news, line)
	return m.err
}

// Tests

func TestOverview(t *testing.T) {
	charRepo := newMockCharRepo()
	contestRepo := newMockContestRepo()

	svc, err := contest.NewService(charRepo, contestRepo, contest.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	ctx := context.Background()
	overview, err := svc.GetOverview(ctx)
	if err != nil {
		t.Fatalf("GetOverview error: %v", err)
	}
	if overview.MinEntries != contest.MinEntriesForContest {
		t.Errorf("expected MinEntries %d, got %d", contest.MinEntriesForContest, overview.MinEntries)
	}
}

func TestSaveAndListPhotos(t *testing.T) {
	charRepo := newMockCharRepo()
	contestRepo := newMockContestRepo()

	char := corecharacter.Character{ID: "char-1", Name: "Hero", Money: 1000}
	charRepo.Update(context.Background(), char)

	svc, err := contest.NewService(charRepo, contestRepo, contest.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	ctx := context.Background()

	capture := contest.ScreenshotCapture{
		Title: "Forest Stage",
		Members: []contest.ScreenshotMember{
			{Kind: "npc", Name: "@妖精", Color: "#FF69B4"},
			{Kind: "character", Name: char.Name, Color: "#FFFFFF", IconURL: "avatar.png", AuraEffect: 1},
		},
		Logs: []contest.ScreenshotLogEntry{
			{OccurredAt: time.Now().UTC(), SpeakerKind: "character", Name: char.Name, Color: "#FFFFFF", Text: "Sun going down"},
			{OccurredAt: time.Now().UTC(), SpeakerKind: "character", Name: "Mate", Color: "#33FF33", Text: "Line 2"},
			{OccurredAt: time.Now().UTC(), SpeakerKind: "npc", Name: "@妖精", Color: "#FF69B4", Text: "Line 3"},
			{OccurredAt: time.Now().UTC(), SpeakerKind: "character", Name: char.Name, Color: "#FFFFFF", Text: "Line 4 truncated"},
		},
	}

	// Successful capture keeps structured data and caps logs at 3
	photo, err := svc.CaptureScreenshot(ctx, char.ID, capture)
	if err != nil {
		t.Fatalf("CaptureScreenshot failed: %v", err)
	}
	if photo.ID == "" || photo.CharacterID != char.ID || photo.Capture.Title != "Forest Stage" ||
		len(photo.Capture.Members) != 2 || len(photo.Capture.Logs) != 3 || photo.Capture.Logs[0].Text != "Sun going down" {
		t.Errorf("unexpected photo: %+v", photo)
	}

	// List photos
	photos, err := svc.ListPhotos(ctx, char.ID)
	if err != nil {
		t.Fatalf("ListPhotos failed: %v", err)
	}
	if len(photos) != 1 || photos[0].ID != photo.ID {
		t.Errorf("unexpected photos: %+v", photos)
	}

	// Public feed includes non-NG capture
	feedPage, err := svc.ListScreenshotFeed(ctx, 20, 0)
	if err != nil || feedPage.Total != 1 || len(feedPage.Items) != 1 || feedPage.Items[0].Capture.Title != "Forest Stage" {
		t.Fatalf("unexpected public feed: %+v, err=%v", feedPage, err)
	}

	// Capacity limit (max 20)
	for i := 2; i <= contest.MaxPhotosPerCharacter; i++ {
		_, err := svc.CaptureScreenshot(ctx, char.ID, contest.ScreenshotCapture{Title: fmt.Sprintf("Place %d", i)})
		if err != nil {
			t.Fatalf("failed to capture photo %d: %v", i, err)
		}
	}

	// 21st photo should fail without adding to album or feed
	_, err = svc.CaptureScreenshot(ctx, char.ID, contest.ScreenshotCapture{Title: "Place 21"})
	if !errors.Is(err, contest.ErrMaxPhotosReached) {
		t.Errorf("expected ErrMaxPhotosReached, got %v", err)
	}

	// Delete photo frees a slot
	err = svc.DeletePhoto(ctx, char.ID, photo.ID)
	if err != nil {
		t.Fatalf("DeletePhoto failed: %v", err)
	}
	if _, err := svc.CaptureScreenshot(ctx, char.ID, contest.ScreenshotCapture{Title: "Place 21 After Delete"}); err != nil {
		t.Fatalf("expected CaptureScreenshot to succeed after DeletePhoto: %v", err)
	}

	// Non-owner delete
	err = svc.DeletePhoto(ctx, "char-other", "non-existent")
	if !errors.Is(err, contest.ErrPhotoNotFound) {
		t.Errorf("expected ErrPhotoNotFound, got %v", err)
	}
}

func TestCaptureScreenshot_NGThresholdAndFeedCap(t *testing.T) {
	charRepo := newMockCharRepo()
	contestRepo := newMockContestRepo()
	char := corecharacter.Character{ID: "char-ng", Name: "死殺呪しねシネ"}
	_ = charRepo.Update(context.Background(), char)

	svc, err := contest.NewService(charRepo, contestRepo, contest.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	// NG words inside title, members, and speaker names are excluded from NG count;
	// 4 matches in log texts are allowed onto the public feed.
	capture4 := contest.ScreenshotCapture{
		Title:   "死殺呪しねシネ",
		Members: []contest.ScreenshotMember{{Kind: "character", Name: "死殺呪しねシネ"}},
		Logs: []contest.ScreenshotLogEntry{
			{SpeakerKind: "character", Name: "死殺呪しねシネ", Text: "死殺呪しね"},
		},
	}
	if _, err := svc.CaptureScreenshot(ctx, char.ID, capture4); err != nil {
		t.Fatalf("capture4 failed: %v", err)
	}
	feed, err := svc.ListScreenshotFeed(ctx, 20, 0)
	if err != nil || feed.Total != 1 {
		t.Fatalf("expected 4 NG matches to publish to feed, got total=%d err=%v", feed.Total, err)
	}

	// 5 matches across log texts reject from the public feed while keeping the personal album entry.
	capture5 := contest.ScreenshotCapture{
		Title: "交流広場",
		Logs: []contest.ScreenshotLogEntry{
			{SpeakerKind: "character", Name: "Hero", Text: "死殺呪しね"},
			{SpeakerKind: "character", Name: "Hero", Text: "コロス"},
		},
	}
	p5, err := svc.CaptureScreenshot(ctx, char.ID, capture5)
	if err != nil {
		t.Fatalf("capture5 failed: %v", err)
	}
	photos, err := svc.ListPhotos(ctx, char.ID)
	if err != nil || len(photos) != 2 || !slices.ContainsFunc(photos, func(p contest.Photo) bool { return p.ID == p5.ID }) {
		t.Fatalf("expected personal album to retain NG photo, got %+v err=%v", photos, err)
	}
	feed, err = svc.ListScreenshotFeed(ctx, 20, 0)
	if err != nil || feed.Total != 1 {
		t.Fatalf("expected 5 NG matches to be excluded from public feed, got total=%d err=%v", feed.Total, err)
	}

	// Feed is capped at 999 entries (newest kept).
	for i := 0; i < contest.MaxScreenshotFeedEntries+5; i++ {
		otherID := fmt.Sprintf("c-%d", i)
		_ = charRepo.Update(ctx, corecharacter.Character{ID: otherID, Name: "Other"})
		if _, err := svc.CaptureScreenshot(ctx, otherID, contest.ScreenshotCapture{Title: fmt.Sprintf("Place %d", i)}); err != nil {
			t.Fatalf("capture %d failed: %v", i, err)
		}
	}
	feed, err = svc.ListScreenshotFeed(ctx, 10, 0)
	if err != nil || feed.Total != contest.MaxScreenshotFeedEntries || feed.Items[0].Capture.Title != "Place 1003" {
		t.Fatalf("expected feed capped at 999 newest first, got total=%d first=%+v err=%v", feed.Total, feed.Items[0], err)
	}
}

func TestContestEntryAndConsecutiveRules(t *testing.T) {
	charRepo := newMockCharRepo()
	contestRepo := newMockContestRepo()

	char1 := corecharacter.Character{ID: "char-1", Name: "Hero", Money: 1000}
	char2 := corecharacter.Character{ID: "char-2", Name: "Mage", Money: 1000}
	charRepo.Update(context.Background(), char1)
	charRepo.Update(context.Background(), char2)

	svc, err := contest.NewService(charRepo, contestRepo, contest.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	ctx := context.Background()

	photo1, _ := svc.CaptureScreenshot(ctx, char1.ID, contest.ScreenshotCapture{Title: "Town"})
	photo2, _ := svc.CaptureScreenshot(ctx, char2.ID, contest.ScreenshotCapture{Title: "Town"})

	// 1. Submit entry for char1 into Round 1 (auto-created preparing round)
	entry1, err := svc.EnterContest(ctx, char1.ID, photo1.ID, "MyFirstContestEntry")
	if err != nil {
		t.Fatalf("EnterContest failed: %v", err)
	}
	if entry1.Round != 1 || entry1.CharacterID != char1.ID || entry1.Title != "MyFirstContestEntry" {
		t.Errorf("unexpected entry1: %+v", entry1)
	}

	// 2. Duplicate entry by char1 in same preparing round rejected
	_, err = svc.EnterContest(ctx, char1.ID, photo1.ID, "AnotherTitle")
	if !errors.Is(err, contest.ErrAlreadyEntered) {
		t.Errorf("expected ErrAlreadyEntered, got %v", err)
	}

	// 3. Duplicate title by char2 in same preparing round rejected
	_, err = svc.EnterContest(ctx, char2.ID, photo2.ID, "MyFirstContestEntry")
	if !errors.Is(err, contest.ErrDuplicateTitle) {
		t.Errorf("expected ErrDuplicateTitle, got %v", err)
	}

	// 4. Submit unique entry for char2
	entry2, err := svc.EnterContest(ctx, char2.ID, photo2.ID, "MySecondContestEntry")
	if err != nil {
		t.Fatalf("EnterContest for char2 failed: %v", err)
	}
	if entry2.CharacterID != char2.ID {
		t.Errorf("unexpected entry2: %+v", entry2)
	}

	// 5. Activate Round 1 and prepare Round 2 to test consecutive entry restriction
	round1, _ := contestRepo.GetRoundByNumber(ctx, 1)
	round1.Status = contest.StatusActive
	contestRepo.SaveRound(ctx, round1)

	round2 := contest.ContestRound{
		Round:     2,
		Status:    contest.StatusPreparing,
		StartTime: round1.EndTime,
		EndTime:   round1.EndTime.Add(contest.ContestCycleDays * 24 * time.Hour),
	}
	contestRepo.SaveRound(ctx, round2)

	// char1 has an entry in active Round 1 -> attempting to enter Round 2 (preparing) should fail!
	photo1b, _ := svc.CaptureScreenshot(ctx, char1.ID, contest.ScreenshotCapture{Title: "Town"})
	_, err = svc.EnterContest(ctx, char1.ID, photo1b.ID, "ConsecutiveAttempt")
	if !errors.Is(err, contest.ErrConsecutiveEntryDisallowed) {
		t.Errorf("expected ErrConsecutiveEntryDisallowed, got %v", err)
	}
}

func TestVotingRules(t *testing.T) {
	charRepo := newMockCharRepo()
	contestRepo := newMockContestRepo()

	author := corecharacter.Character{ID: "author", Name: "Author", Money: 1000}
	voter1 := corecharacter.Character{ID: "voter1", Name: "Voter One", Money: 1000}
	voter2 := corecharacter.Character{ID: "voter2", Name: "Voter Two", Money: 1000}
	charRepo.Update(context.Background(), author)
	charRepo.Update(context.Background(), voter1)
	charRepo.Update(context.Background(), voter2)

	svc, err := contest.NewService(charRepo, contestRepo, contest.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	ctx := context.Background()

	photo, _ := svc.CaptureScreenshot(ctx, author.ID, contest.ScreenshotCapture{Title: "Cave"})
	entry, _ := svc.EnterContest(ctx, author.ID, photo.ID, "EpicBattleScene")

	// 1. Voting when contest is preparing (not active) should fail
	_, err = svc.Vote(ctx, voter1.ID, entry.ID, "Great photo!")
	if !errors.Is(err, contest.ErrContestNotActive) {
		t.Errorf("expected ErrContestNotActive, got %v", err)
	}

	// 2. Activate contest
	round, _ := contestRepo.GetRoundByNumber(ctx, 1)
	round.Status = contest.StatusActive
	contestRepo.SaveRound(ctx, round)

	// 3. Self-voting allowed for author on first attempt
	voteAuthor, err := svc.Vote(ctx, author.ID, entry.ID, "I vote for me")
	if err != nil {
		t.Fatalf("Author self-vote failed: %v", err)
	}
	if voteAuthor.VoterCharacterID != author.ID || voteAuthor.EntryID != entry.ID {
		t.Errorf("unexpected author vote: %+v", voteAuthor)
	}

	// 3b. Author cannot vote again in same round
	_, err = svc.Vote(ctx, author.ID, entry.ID, "Vote again")
	if !errors.Is(err, contest.ErrAlreadyVoted) {
		t.Errorf("expected ErrAlreadyVoted on duplicate author vote, got %v", err)
	}

	// 4. Voter 1 votes successfully
	vote1, err := svc.Vote(ctx, voter1.ID, entry.ID, "Amazing composition!")
	if err != nil {
		t.Fatalf("Vote failed: %v", err)
	}
	if vote1.VoterCharacterID != voter1.ID || vote1.EntryID != entry.ID {
		t.Errorf("unexpected vote: %+v", vote1)
	}

	// 5. Voter 1 cannot vote again in same round
	_, err = svc.Vote(ctx, voter1.ID, entry.ID, "Vote again")
	if !errors.Is(err, contest.ErrAlreadyVoted) {
		t.Errorf("expected ErrAlreadyVoted, got %v", err)
	}

	// 6. Voter 2 votes successfully
	vote2, err := svc.Vote(ctx, voter2.ID, entry.ID, "Nice color!")
	if err != nil {
		t.Fatalf("Vote 2 failed: %v", err)
	}
	if vote2.VoterCharacterID != voter2.ID {
		t.Errorf("unexpected vote2: %+v", vote2)
	}

	// Check entry votes counter (author + voter1 + voter2 = 3)
	updatedEntry, _ := contestRepo.FindEntryByID(ctx, entry.ID)
	if updatedEntry.Votes != 3 {
		t.Errorf("expected 3 votes, got %d", updatedEntry.Votes)
	}
}

func TestVoting_AuthorVotingPermitted(t *testing.T) {
	charRepo := newMockCharRepo()
	contestRepo := newMockContestRepo()

	author1 := corecharacter.Character{ID: "author-1", Name: "Author One", Money: 1000}
	author2 := corecharacter.Character{ID: "author-2", Name: "Author Two", Money: 1000}
	charRepo.Update(context.Background(), author1)
	charRepo.Update(context.Background(), author2)

	svc, err := contest.NewService(charRepo, contestRepo, contest.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	ctx := context.Background()

	p1, _ := svc.CaptureScreenshot(ctx, author1.ID, contest.ScreenshotCapture{Title: "Forest"})
	e1, _ := svc.EnterContest(ctx, author1.ID, p1.ID, "ForestShot")

	p2, _ := svc.CaptureScreenshot(ctx, author2.ID, contest.ScreenshotCapture{Title: "Cave"})
	e2, _ := svc.EnterContest(ctx, author2.ID, p2.ID, "CaveShot")

	// Activate contest
	round, _ := contestRepo.GetRoundByNumber(ctx, 1)
	round.Status = contest.StatusActive
	contestRepo.SaveRound(ctx, round)

	// 1. Author 1 casts self-vote for entry 1 (saved as 1 vote)
	vote1, err := svc.Vote(ctx, author1.ID, e1.ID, "My own entry")
	if err != nil {
		t.Fatalf("Author 1 self-vote failed: %v", err)
	}
	if vote1.VoterCharacterID != author1.ID || vote1.EntryID != e1.ID {
		t.Errorf("unexpected vote1: %+v", vote1)
	}

	// 2. Author 1 cannot vote a second time in same round (neither for e1 nor e2)
	_, err = svc.Vote(ctx, author1.ID, e1.ID, "Self vote again")
	if !errors.Is(err, contest.ErrAlreadyVoted) {
		t.Errorf("expected ErrAlreadyVoted on duplicate self-vote, got %v", err)
	}
	_, err = svc.Vote(ctx, author1.ID, e2.ID, "Vote for e2 after self-vote")
	if !errors.Is(err, contest.ErrAlreadyVoted) {
		t.Errorf("expected ErrAlreadyVoted on second vote, got %v", err)
	}

	// 3. Author 2 votes for entry 1 (cross-entrant vote)
	vote2, err := svc.Vote(ctx, author2.ID, e1.ID, "Nice forest shot")
	if err != nil {
		t.Fatalf("Author 2 cross-vote failed: %v", err)
	}
	if vote2.VoterCharacterID != author2.ID || vote2.EntryID != e1.ID {
		t.Errorf("unexpected vote2: %+v", vote2)
	}

	// 4. Author 2 cannot vote a second time for their own entry e2
	_, err = svc.Vote(ctx, author2.ID, e2.ID, "Self vote after voting for e1")
	if !errors.Is(err, contest.ErrAlreadyVoted) {
		t.Errorf("expected ErrAlreadyVoted for author 2 second vote, got %v", err)
	}

	// 5. Verify final vote counts: e1 has 2 votes, e2 has 0 votes
	updatedE1, _ := contestRepo.FindEntryByID(ctx, e1.ID)
	if updatedE1.Votes != 2 {
		t.Errorf("expected 2 votes for e1, got %d", updatedE1.Votes)
	}
	updatedE2, _ := contestRepo.FindEntryByID(ctx, e2.ID)
	if updatedE2.Votes != 0 {
		t.Errorf("expected 0 votes for e2, got %d", updatedE2.Votes)
	}
}

func TestSettlementPostponementWhenUnderMinEntries(t *testing.T) {
	charRepo := newMockCharRepo()
	contestRepo := newMockContestRepo()

	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	svc, _ := contest.NewService(charRepo, contestRepo, contest.WithNowFunc(func() time.Time { return now }), contest.WithTransactionProvider(txtest.Passthrough{}))

	ctx := context.Background()

	// Create active round with only 2 entries (< 5)
	activeRound := contest.ContestRound{
		Round:     1,
		Status:    contest.StatusActive,
		StartTime: now.Add(-11 * 24 * time.Hour),
		EndTime:   now.Add(-1 * time.Hour), // Expired
	}
	contestRepo.SaveRound(ctx, activeRound)

	for i := 1; i <= 2; i++ {
		char := corecharacter.Character{ID: fmt.Sprintf("char-%d", i), Name: fmt.Sprintf("Hero%d", i)}
		charRepo.Update(ctx, char)
		entry := contest.ContestEntry{
			ID:          fmt.Sprintf("entry-%d", i),
			Round:       1,
			CharacterID: char.ID,
			Title:       fmt.Sprintf("Title %d", i),
		}
		contestRepo.SaveEntry(ctx, entry)
	}

	res, err := svc.SettleContest(ctx, false)
	if err != nil {
		t.Fatalf("SettleContest failed: %v", err)
	}
	if !res.Postponed {
		t.Errorf("expected contest to be postponed, got %+v", res)
	}
	if res.PrizesDistributed {
		t.Error("expected prizes NOT to be distributed on postponement")
	}
	if res.EntryCount != 2 {
		t.Errorf("expected EntryCount 2 for the postponed round, got %d", res.EntryCount)
	}

	// Verify round end time was extended
	updatedRound, _ := contestRepo.GetRoundByNumber(ctx, 1)
	if !updatedRound.EndTime.After(now) {
		t.Errorf("expected updated round end time in future, got %v", updatedRound.EndTime)
	}
}

func TestSettlementAndPrizeDistribution(t *testing.T) {
	charRepo := newMockCharRepo()
	contestRepo := newMockContestRepo()
	guildSvc := newMockGuildService()
	newsPub := newMockNewsPublisher()
	prizes := &mockPrizes{}

	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	svc, _ := contest.NewService(
		charRepo,
		contestRepo,
		contest.WithGuildService(guildSvc),
		contest.WithNewsPublisher(newsPub.PublishNews),
		contest.WithPrizeDelivery(prizes),
		contest.WithNowFunc(func() time.Time { return now }),
		contest.WithTransactionProvider(txtest.Passthrough{}),
	)

	ctx := context.Background()

	// Setup 5 characters and entries
	activeRound := contest.ContestRound{
		Round:     1,
		Status:    contest.StatusActive,
		StartTime: now.Add(-11 * 24 * time.Hour),
		EndTime:   now.Add(-1 * time.Hour),
	}
	contestRepo.SaveRound(ctx, activeRound)

	prepRound := contest.ContestRound{
		Round:     2,
		Status:    contest.StatusPreparing,
		StartTime: activeRound.EndTime,
		EndTime:   activeRound.EndTime.Add(contest.ContestCycleDays * 24 * time.Hour),
	}
	contestRepo.SaveRound(ctx, prepRound)

	for i := 1; i <= 5; i++ {
		entryR2 := contest.ContestEntry{
			ID:          fmt.Sprintf("entry-r2-%d", i),
			Round:       2,
			CharacterID: fmt.Sprintf("char-r2-%d", i),
			Title:       fmt.Sprintf("Next Photo %d", i),
		}
		contestRepo.SaveEntry(ctx, entryR2)
	}

	chars := make([]corecharacter.Character, 5)
	entries := make([]contest.ContestEntry, 5)
	voteCounts := []int{25, 18, 12, 5, 2} // 1st, 2nd, 3rd, 4th, 5th

	for i := 0; i < 5; i++ {
		chars[i] = corecharacter.Character{
			ID:          fmt.Sprintf("char-%d", i+1),
			Name:        fmt.Sprintf("Player%d", i+1),
			Money:       1000,
			SmallMedals: 5,
		}
		charRepo.Update(ctx, chars[i])

		entries[i] = contest.ContestEntry{
			ID:            fmt.Sprintf("entry-%d", i+1),
			Round:         1,
			CharacterID:   chars[i].ID,
			CharacterName: chars[i].Name,
			GuildID:       fmt.Sprintf("guild-%d", i+1),
			GuildName:     fmt.Sprintf("Guild%d", i+1),
			Title:         fmt.Sprintf("Masterpiece %d", i+1),
			Votes:         voteCounts[i],
			CreatedAt:     now.Add(time.Duration(-i) * time.Hour),
		}
		contestRepo.SaveEntry(ctx, entries[i])
	}

	// 3 outside voters, the self-voting champion and 2nd place vote for entry-1;
	// 4th place votes for 2nd place and gets nothing.
	voterIDs := []string{"voter-1", "voter-2", "voter-3", chars[0].ID, chars[1].ID}
	for i, voterID := range voterIDs {
		if i < 3 {
			charRepo.Update(ctx, corecharacter.Character{ID: voterID, Name: fmt.Sprintf("Voter%d", i+1)})
		}
		contestRepo.SaveVote(ctx, contest.ContestVote{
			ID: fmt.Sprintf("vote-%d", i+1), Round: 1, EntryID: entries[0].ID, VoterCharacterID: voterID,
		})
	}
	contestRepo.SaveVote(ctx, contest.ContestVote{ID: "vote-other", Round: 1, EntryID: entries[1].ID, VoterCharacterID: chars[3].ID})

	res, err := svc.SettleContest(ctx, false)
	if err != nil {
		t.Fatalf("SettleContest failed: %v", err)
	}
	if res.Postponed || !res.PrizesDistributed || res.VotersRewarded != 5 || res.EntryCount != 5 {
		t.Errorf("unexpected settlement result: %+v", res)
	}

	// Recipients in ID order: gold is held and medals go to the Depot (9/5/2 plus
	// one noticed medal per champion vote); only the champion voter medal is noticed.
	want := []string{
		"gold|char-1|15000|1|1", "medals|char-1|10|1",
		"gold|char-2|7000|1|2", "medals|char-2|6|1",
		"gold|char-3|3000|1|3", "medals|char-3|2|0",
		"medals|voter-1|1|1", "medals|voter-2|1|1", "medals|voter-3|1|1",
	}
	if got := prizes.snapshot(); !slices.Equal(got, want) {
		t.Errorf("deliveries = %q, want %q", got, want)
	}
	// Wallets and medal counters are untouched at settlement.
	for _, c := range append(chars, corecharacter.Character{ID: "voter-1"}) {
		after, _ := charRepo.FindByID(ctx, c.ID)
		if after.Money != c.Money || after.SmallMedals != c.SmallMedals {
			t.Errorf("%s wallet/medals changed: %d/%d", c.ID, after.Money, after.SmallMedals)
		}
	}
	for guildID, points := range map[string]int64{"guild-1": 700, "guild-2": 300, "guild-3": 100, "guild-4": 0} {
		if guildSvc.points[guildID] != points {
			t.Errorf("%s points = %d, want %d", guildID, guildSvc.points[guildID], points)
		}
	}

	// Verify Hall of Fame legend recorded with GuildName
	legends, err := svc.GetLegends(ctx, 10, 0)
	if err != nil || len(legends.Items) != 1 || legends.Total != 1 {
		t.Fatalf("expected 1 legend, got %d (err: %v)", len(legends.Items), err)
	}
	if legends.Items[0].Round != 1 || legends.Items[0].Title != entries[0].Title || legends.Items[0].GuildName != "Guild1" {
		t.Errorf("unexpected legend: %+v", legends.Items[0])
	}

	// Verify Round 1 is settled, Round 2 is now active, Round 3 is preparing
	r1, _ := contestRepo.GetRoundByNumber(ctx, 1)
	if r1.Status != contest.StatusSettled {
		t.Errorf("expected Round 1 settled, got %s", r1.Status)
	}

	r2, _ := contestRepo.GetRoundByNumber(ctx, 2)
	if r2.Status != contest.StatusActive {
		t.Errorf("expected Round 2 active, got %s", r2.Status)
	}

	r3, _ := contestRepo.GetRoundByNumber(ctx, 3)
	if r3.Status != contest.StatusPreparing {
		t.Errorf("expected Round 3 preparing, got %s", r3.Status)
	}

	if want := fmt.Sprintf("第1回フォトコンテストの1位は「%s」さんです。", entries[0].CharacterName); len(newsPub.news) != 3 || newsPub.news[0] != want {
		t.Errorf("news = %q, want 3 lines from %q", newsPub.news, want)
	}
}

func TestSettlementFailsWhenNewsFails(t *testing.T) {
	ctx := context.Background()
	charRepo, contestRepo, newsPub := newMockCharRepo(), newMockContestRepo(), newMockNewsPublisher()
	newsPub.err = errors.New("news unavailable")
	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	svc, _ := contest.NewService(charRepo, contestRepo,
		contest.WithGuildService(newMockGuildService()),
		contest.WithNewsPublisher(newsPub.PublishNews),
		contest.WithPrizeDelivery(&mockPrizes{}),
		contest.WithNowFunc(func() time.Time { return now }),
		contest.WithTransactionProvider(txtest.Passthrough{}),
	)
	contestRepo.SaveRound(ctx, contest.ContestRound{Round: 1, Status: contest.StatusActive, StartTime: now.Add(-11 * 24 * time.Hour), EndTime: now.Add(-time.Hour)})
	for i := range 5 {
		c := corecharacter.Character{ID: fmt.Sprintf("char-%d", i), Name: fmt.Sprintf("Player%d", i)}
		charRepo.Update(ctx, c)
		contestRepo.SaveEntry(ctx, contest.ContestEntry{ID: fmt.Sprintf("entry-%d", i), Round: 1, CharacterID: c.ID, CharacterName: c.Name, Votes: 5 - i, CreatedAt: now})
	}
	if _, err := svc.SettleContest(ctx, false); !errors.Is(err, newsPub.err) {
		t.Fatalf("err = %v, want %v", err, newsPub.err)
	}
}

func TestMockContestRepository_AdditionalMethods(t *testing.T) {
	ctx := context.Background()
	repo := newMockContestRepo()

	// Photo ForUpdate
	p := contest.Photo{ID: "p1", Capture: contest.ScreenshotCapture{Title: "Photo 1"}}
	_ = repo.SavePhoto(ctx, p)
	foundP, err := repo.FindPhotoByIDForUpdate(ctx, "p1")
	if err != nil || foundP.Capture.Title != "Photo 1" {
		t.Fatalf("FindPhotoByIDForUpdate failed: %v", err)
	}

	// Round ForUpdate
	r := contest.ContestRound{Round: 10, Status: contest.StatusActive}
	_ = repo.SaveRound(ctx, r)
	foundR, err := repo.GetRoundByNumberForUpdate(ctx, 10)
	if err != nil || foundR.Round != 10 {
		t.Fatalf("GetRoundByNumberForUpdate failed: %v", err)
	}

	// CountEntriesByRound
	e := contest.ContestEntry{ID: "e1", Round: 10, Title: "Entry 1"}
	_ = repo.SaveEntry(ctx, e)
	count, err := repo.CountEntriesByRound(ctx, 10)
	if err != nil || count != 1 {
		t.Fatalf("CountEntriesByRound failed: %v, count=%d", err, count)
	}

	// ListVotesByRound
	v := contest.ContestVote{ID: "v1", Round: 10, EntryID: "e1"}
	_ = repo.SaveVote(ctx, v)
	votes, err := repo.ListVotesByRound(ctx, 10)
	if err != nil || len(votes) != 1 {
		t.Fatalf("ListVotesByRound failed: %v, len=%d", err, len(votes))
	}
}

func TestContestEntry_CapturesGuildSnapshot(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	contestRepo := newMockContestRepo()
	guildSvc := newMockGuildService()

	charAffiliated := corecharacter.Character{ID: "char-aff", Name: "AffiliatedHero"}
	charUnaffiliated := corecharacter.Character{ID: "char-unaff", Name: "LoneHero"}
	_ = charRepo.Update(ctx, charAffiliated)
	_ = charRepo.Update(ctx, charUnaffiliated)

	guildSvc.charGuilds[charAffiliated.ID] = contest.GuildRef{
		ID:   "guild-alpha",
		Name: "AlphaKnights",
	}

	svc, err := contest.NewService(
		charRepo,
		contestRepo,
		contest.WithGuildService(guildSvc),
		contest.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	photo1, _ := svc.CaptureScreenshot(ctx, charAffiliated.ID, contest.ScreenshotCapture{Title: "Town"})
	photo2, _ := svc.CaptureScreenshot(ctx, charUnaffiliated.ID, contest.ScreenshotCapture{Title: "Town"})

	// 1. Entry by affiliated character captures guild ID and name
	entryAff, err := svc.EnterContest(ctx, charAffiliated.ID, photo1.ID, "AffiliatedEntry")
	if err != nil {
		t.Fatalf("EnterContest failed: %v", err)
	}
	if entryAff.GuildID != "guild-alpha" {
		t.Errorf("expected GuildID guild-alpha, got %q", entryAff.GuildID)
	}
	if entryAff.GuildName != "AlphaKnights" {
		t.Errorf("expected GuildName AlphaKnights, got %q", entryAff.GuildName)
	}

	// 2. Entry by unaffiliated character has empty guild ID and name
	entryUnaff, err := svc.EnterContest(ctx, charUnaffiliated.ID, photo2.ID, "LoneEntry")
	if err != nil {
		t.Fatalf("EnterContest failed: %v", err)
	}
	if entryUnaff.GuildID != "" {
		t.Errorf("expected empty GuildID for unaffiliated character, got %q", entryUnaff.GuildID)
	}
	if entryUnaff.GuildName != "" {
		t.Errorf("expected empty GuildName for unaffiliated character, got %q", entryUnaff.GuildName)
	}
}

func TestSettlement_GuildPointAttribution_TransferredMember(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	contestRepo := newMockContestRepo()
	guildSvc := newMockGuildService()

	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	svc, _ := contest.NewService(
		charRepo,
		contestRepo,
		contest.WithPrizeDelivery(&mockPrizes{}),
		contest.WithGuildService(guildSvc),
		contest.WithNowFunc(func() time.Time { return now }),
		contest.WithTransactionProvider(txtest.Passthrough{}),
	)

	// Round 1 active and expired
	activeRound := contest.ContestRound{
		Round:     1,
		Status:    contest.StatusActive,
		StartTime: now.Add(-11 * 24 * time.Hour),
		EndTime:   now.Add(-1 * time.Hour),
	}
	_ = contestRepo.SaveRound(ctx, activeRound)

	// Entrant character was in Guild A when entering
	winner := corecharacter.Character{ID: "char-transferred", Name: "TransferredHero", Money: 1000}
	_ = charRepo.Update(ctx, winner)

	entries := make([]contest.ContestEntry, 5)
	entries[0] = contest.ContestEntry{
		ID:            "entry-winner",
		Round:         1,
		CharacterID:   winner.ID,
		CharacterName: winner.Name,
		GuildID:       "guild-A",
		GuildName:     "Guild A",
		Title:         "Winning Piece",
		Votes:         100,
		CreatedAt:     now.Add(-10 * time.Hour),
	}
	_ = contestRepo.SaveEntry(ctx, entries[0])

	for i := 1; i < 5; i++ {
		c := corecharacter.Character{ID: fmt.Sprintf("filler-%d", i), Name: fmt.Sprintf("Filler%d", i)}
		_ = charRepo.Update(ctx, c)
		entries[i] = contest.ContestEntry{
			ID:            fmt.Sprintf("entry-filler-%d", i),
			Round:         1,
			CharacterID:   c.ID,
			CharacterName: c.Name,
			GuildID:       fmt.Sprintf("guild-filler-%d", i),
			GuildName:     fmt.Sprintf("FillerGuild%d", i),
			Title:         fmt.Sprintf("Filler %d", i),
			Votes:         10 - i,
			CreatedAt:     now.Add(time.Duration(-i) * time.Hour),
		}
		_ = contestRepo.SaveEntry(ctx, entries[i])
	}

	// Between entry and settlement, character transferred to Guild B!
	guildSvc.charGuilds[winner.ID] = contest.GuildRef{
		ID:   "guild-B",
		Name: "Guild B",
	}

	res, err := svc.SettleContest(ctx, false)
	if err != nil {
		t.Fatalf("SettleContest failed: %v", err)
	}
	if !res.PrizesDistributed {
		t.Fatalf("expected prizes distributed")
	}

	// Acceptance Criterion: 応募時A→決済時BでAが受賞GPを得る
	if guildSvc.points["guild-A"] != 700 {
		t.Errorf("expected 700 GP awarded to guild-A (entry-time affiliation), got %d", guildSvc.points["guild-A"])
	}
	if guildSvc.points["guild-B"] != 0 {
		t.Errorf("expected 0 GP awarded to guild-B (post-transfer affiliation), got %d", guildSvc.points["guild-B"])
	}

	// Acceptance Criterion: 結果・殿堂に応募時ギルド名を表示する
	if res.WinnerLegend == nil || res.WinnerLegend.GuildName != "Guild A" {
		t.Errorf("expected legend GuildName to be entry-time 'Guild A', got %+v", res.WinnerLegend)
	}
}

func TestSettlement_GuildPointAttribution_UnaffiliatedMemberJoinedLater(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	contestRepo := newMockContestRepo()
	guildSvc := newMockGuildService()

	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	svc, _ := contest.NewService(
		charRepo,
		contestRepo,
		contest.WithPrizeDelivery(&mockPrizes{}),
		contest.WithGuildService(guildSvc),
		contest.WithNowFunc(func() time.Time { return now }),
		contest.WithTransactionProvider(txtest.Passthrough{}),
	)

	activeRound := contest.ContestRound{
		Round:     1,
		Status:    contest.StatusActive,
		StartTime: now.Add(-11 * 24 * time.Hour),
		EndTime:   now.Add(-1 * time.Hour),
	}
	_ = contestRepo.SaveRound(ctx, activeRound)

	// Entrant character was unaffiliated when entering
	winner := corecharacter.Character{ID: "char-lone", Name: "LoneHero", Money: 1000}
	_ = charRepo.Update(ctx, winner)

	entries := make([]contest.ContestEntry, 5)
	entries[0] = contest.ContestEntry{
		ID:            "entry-lone-winner",
		Round:         1,
		CharacterID:   winner.ID,
		CharacterName: winner.Name,
		GuildID:       "", // Unaffiliated at entry
		GuildName:     "",
		Title:         "Lone Masterpiece",
		Votes:         100,
		CreatedAt:     now.Add(-10 * time.Hour),
	}
	_ = contestRepo.SaveEntry(ctx, entries[0])

	for i := 1; i < 5; i++ {
		c := corecharacter.Character{ID: fmt.Sprintf("filler-unaff-%d", i), Name: fmt.Sprintf("Filler%d", i)}
		_ = charRepo.Update(ctx, c)
		entries[i] = contest.ContestEntry{
			ID:            fmt.Sprintf("entry-filler-unaff-%d", i),
			Round:         1,
			CharacterID:   c.ID,
			CharacterName: c.Name,
			Title:         fmt.Sprintf("Filler %d", i),
			Votes:         10 - i,
			CreatedAt:     now.Add(time.Duration(-i) * time.Hour),
		}
		_ = contestRepo.SaveEntry(ctx, entries[i])
	}

	// Between entry and settlement, character joined Guild C!
	guildSvc.charGuilds[winner.ID] = contest.GuildRef{
		ID:   "guild-C",
		Name: "Guild C",
	}

	res, err := svc.SettleContest(ctx, false)
	if err != nil {
		t.Fatalf("SettleContest failed: %v", err)
	}
	if !res.PrizesDistributed {
		t.Fatalf("expected prizes distributed")
	}

	// Acceptance Criterion: 応募時無所属→決済時加入でGPを誤付与しない
	if guildSvc.points["guild-C"] != 0 {
		t.Errorf("expected 0 GP awarded to guild-C, got %d", guildSvc.points["guild-C"])
	}
	if res.WinnerLegend == nil || res.WinnerLegend.GuildName != "" {
		t.Errorf("expected empty GuildName in legend for unaffiliated entrant, got %+v", res.WinnerLegend)
	}
}

func TestSettlement_GuildPointAttribution_DisbandedGuildNotMisdelivered(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	contestRepo := newMockContestRepo()
	guildSvc := newMockGuildService()

	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	svc, _ := contest.NewService(
		charRepo,
		contestRepo,
		contest.WithPrizeDelivery(&mockPrizes{}),
		contest.WithGuildService(guildSvc),
		contest.WithNowFunc(func() time.Time { return now }),
		contest.WithTransactionProvider(txtest.Passthrough{}),
	)

	activeRound := contest.ContestRound{
		Round:     1,
		Status:    contest.StatusActive,
		StartTime: now.Add(-11 * 24 * time.Hour),
		EndTime:   now.Add(-1 * time.Hour),
	}
	_ = contestRepo.SaveRound(ctx, activeRound)

	winner := corecharacter.Character{ID: "char-disbanded", Name: "DisbandedHero", Money: 1000}
	_ = charRepo.Update(ctx, winner)

	entries := make([]contest.ContestEntry, 5)
	entries[0] = contest.ContestEntry{
		ID:            "entry-disbanded-winner",
		Round:         1,
		CharacterID:   winner.ID,
		CharacterName: winner.Name,
		GuildID:       "guild-old-1",
		GuildName:     "Phoenix",
		Title:         "Phoenix Reborn",
		Votes:         100,
		CreatedAt:     now.Add(-10 * time.Hour),
	}
	_ = contestRepo.SaveEntry(ctx, entries[0])

	for i := 1; i < 5; i++ {
		c := corecharacter.Character{ID: fmt.Sprintf("filler-dis-%d", i), Name: fmt.Sprintf("Filler%d", i)}
		_ = charRepo.Update(ctx, c)
		entries[i] = contest.ContestEntry{
			ID:            fmt.Sprintf("entry-filler-dis-%d", i),
			Round:         1,
			CharacterID:   c.ID,
			CharacterName: c.Name,
			Title:         fmt.Sprintf("Filler %d", i),
			Votes:         10 - i,
			CreatedAt:     now.Add(time.Duration(-i) * time.Hour),
		}
		_ = contestRepo.SaveEntry(ctx, entries[i])
	}

	// Guild old-1 is disbanded before settlement
	guildSvc.disbanded["guild-old-1"] = true

	// Later, another guild with the SAME NAME ("Phoenix") is created under a new ID "guild-new-2"
	// (guildSvc tracks points by ID)

	res, err := svc.SettleContest(ctx, false)
	if err != nil {
		t.Fatalf("SettleContest failed: %v", err)
	}
	if !res.PrizesDistributed {
		t.Fatalf("expected prizes distributed")
	}

	// Acceptance Criterion: 削除済み対象を別の同名ギルドへ誤配送しない
	if guildSvc.points["guild-old-1"] != 0 {
		t.Errorf("expected 0 points recorded for disbanded guild-old-1, got %d", guildSvc.points["guild-old-1"])
	}
	if guildSvc.points["guild-new-2"] != 0 {
		t.Errorf("expected 0 points misdelivered to new guild-new-2, got %d", guildSvc.points["guild-new-2"])
	}
	// Result still retains entry-time GuildName
	if res.WinnerLegend == nil || res.WinnerLegend.GuildName != "Phoenix" {
		t.Errorf("expected legend GuildName to remain 'Phoenix', got %+v", res.WinnerLegend)
	}
}

func TestEnterContestMatchesLegacyEntryChecks(t *testing.T) {
	ctx := context.Background()
	setup := func(t *testing.T) (*contest.Service, *mockContestRepo, contest.Photo) {
		charRepo := newMockCharRepo()
		charRepo.Update(ctx, corecharacter.Character{ID: "char-1", Name: "Hero"})
		repo := newMockContestRepo()
		svc, err := contest.NewService(charRepo, repo, contest.WithTransactionProvider(txtest.Passthrough{}))
		if err != nil {
			t.Fatal(err)
		}
		photo, err := svc.CaptureScreenshot(ctx, "char-1", contest.ScreenshotCapture{Title: "Town"})
		if err != nil {
			t.Fatal(err)
		}
		return svc, repo, photo
	}
	for _, title := range []string{"春 の 光", "春　光", "春\u00a0光", "春\u2003光", " 春光", "春光 ", "　春光", "春\x00光", "春\u200B光", "春\u202E光", "春\u20D0\u20D1\u20D2光"} {
		svc, repo, photo := setup(t)
		if _, err := svc.EnterContest(ctx, "char-1", photo.ID, title); !errors.Is(err, contest.ErrInvalidTitle) || len(repo.entries) != 0 {
			t.Errorf("title %q: %v, entries %d", title, err, len(repo.entries))
		}
	}

	svcStrip, _, photoStrip := setup(t)
	if entry, err := svcStrip.EnterContest(ctx, "char-1", photoStrip.ID, "Ka\u0301\r\n春光"); err != nil || entry.Title != "Ka春光" {
		t.Fatalf("EnterContest stripped = %+v, err=%v; want Title=Ka春光", entry, err)
	}

	svc, _, photo := setup(t)
	if _, err := svc.EnterContest(ctx, "char-1", photo.ID, "春光"); err != nil {
		t.Fatal(err)
	}
	var entered contest.AlreadyEnteredError
	if _, err := svc.EnterContest(ctx, "char-1", photo.ID, "夏光"); !errors.As(err, &entered) || entered.Title != "春光" || !errors.Is(err, contest.ErrAlreadyEntered) {
		t.Fatalf("already entered: %v", err)
	}

	storage := errors.New("storage down")
	for name, inject := range map[string]func(*mockContestRepo){
		"active round": func(r *mockContestRepo) { r.getActiveErr = storage },
		"own entry":    func(r *mockContestRepo) { r.findEntryByCharacterErr = storage },
		"title lookup": func(r *mockContestRepo) { r.findEntryByTitleErr = storage },
	} {
		svc, repo, photo := setup(t)
		inject(repo)
		if _, err := svc.EnterContest(ctx, "char-1", photo.ID, "春光"); !errors.Is(err, storage) || len(repo.entries) != 0 {
			t.Errorf("%s: %v, entries %d", name, err, len(repo.entries))
		}
	}
}

func TestValidateTitleAndComment(t *testing.T) {
	for _, bad := range []string{
		"", "\r\n", "春 光", "春　光", "春\u00A0光", "春\u2003光",
		" 春光", "春光 ", "\u00A0春光", "春光\u2003",
		"春\x00光", "春\u200B光", "春\u202E光", "春\u20D0\u20D1\u20D2光",
	} {
		if err := contest.ValidateTitle(bad); !errors.Is(err, contest.ErrInvalidTitle) {
			t.Errorf("ValidateTitle(%q) = %v, want ErrInvalidTitle", bad, err)
		}
	}
	for _, ok := range []string{"春\r\n光", "Ka\u0301光"} {
		if err := contest.ValidateTitle(ok); err != nil {
			t.Errorf("ValidateTitle(%q) = %v, want nil", ok, err)
		}
	}

	if err := contest.ValidateComment("すてき\r\nKa\u0301"); err != nil {
		t.Errorf("ValidateComment stripped = %v, want nil", err)
	}
	for _, ok := range []string{
		"",
		"   ",
		strings.Repeat("あ", 500),
		strings.Repeat(`"`, 83) + "ab", // 83 * len("&quot;") + 2 = 500
	} {
		if err := contest.ValidateComment(ok); err != nil {
			t.Errorf("ValidateComment(len=%d) = %v, want nil", len(ok), err)
		}
	}
	for _, tooLong := range []string{
		strings.Repeat("あ", 501),
		strings.Repeat(`"`, 83) + "abc", // 83 * 6 + 3 = 501
	} {
		if err := contest.ValidateComment(tooLong); !errors.Is(err, contest.ErrCommentTooLong) {
			t.Errorf("ValidateComment(len=%d) = %v, want ErrCommentTooLong", len(tooLong), err)
		}
	}
	for bad, wantErr := range map[string]error{
		"bad\x00":             validation.ErrControlCharacter,
		"\t良い写真":              validation.ErrControlCharacter,
		"良い写真\t":              validation.ErrControlCharacter,
		"\v良い写真":              validation.ErrControlCharacter,
		"\f良い写真":              validation.ErrControlCharacter,
		"\u0085良い写真":          validation.ErrControlCharacter,
		"bad\u200B":           validation.ErrZeroWidth,
		"bad\u202E":           validation.ErrBidiOverride,
		"Z\u20D0\u20D1\u20D2": validation.ErrZalgo,
	} {
		if err := contest.ValidateComment(bad); !errors.Is(err, wantErr) {
			t.Errorf("ValidateComment(%q) = %v, want %v", bad, err, wantErr)
		}
	}

	ctx := context.Background()
	charRepo := newMockCharRepo()
	_ = charRepo.Update(ctx, corecharacter.Character{ID: "author", Name: "Author"})
	_ = charRepo.Update(ctx, corecharacter.Character{ID: "voter", Name: "Voter"})
	repo := newMockContestRepo()
	svc, err := contest.NewService(charRepo, repo, contest.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	photo, err := svc.CaptureScreenshot(ctx, "author", contest.ScreenshotCapture{Title: "Town"})
	if err != nil {
		t.Fatal(err)
	}
	entry, err := svc.EnterContest(ctx, "author", photo.ID, "春光")
	if err != nil {
		t.Fatal(err)
	}
	round, _ := repo.GetRoundByNumber(ctx, 1)
	round.Status = contest.StatusActive
	_ = repo.SaveRound(ctx, round)

	for _, bad := range []string{"bad\x00", "\t良い写真", "良い写真\t", "\v良い写真", "\f良い写真", "\u0085良い写真", "bad\u200B", "bad\u202E", "Z\u20D0\u20D1\u20D2"} {
		if _, err := svc.Vote(ctx, "voter", entry.ID, bad); !errors.Is(err, validation.ErrControlCharacter) && bad != "bad\u200B" && bad != "bad\u202E" && bad != "Z\u20D0\u20D1\u20D2" {
			t.Errorf("Vote(%q) = %v, want ErrControlCharacter", bad, err)
		} else if err == nil {
			t.Errorf("Vote(%q) succeeded, want error", bad)
		}
	}
	vote, err := svc.Vote(ctx, "voter", entry.ID, "  いい\r\nKa\u0301写真  ")
	if err != nil {
		t.Fatalf("Vote stripped failed: %v", err)
	}
	if vote.Comment != "いいKa写真" {
		t.Errorf("vote.Comment = %q, want いいKa写真", vote.Comment)
	}
}

func TestEnterContest_SpecificTitleErrors(t *testing.T) {
	ctx := context.Background()
	charRepo := newMockCharRepo()
	_ = charRepo.Update(ctx, corecharacter.Character{ID: "char-1", Name: "Hero"})
	repo := newMockContestRepo()
	svc, err := contest.NewService(charRepo, repo, contest.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	photo, err := svc.CaptureScreenshot(ctx, "char-1", contest.ScreenshotCapture{Title: "Town"})
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name    string
		title   string
		wantErr error
	}{
		{"empty", "", contest.ErrTitleEmpty},
		{"empty after legacy strip", "\r\n", contest.ErrTitleEmpty},
		{"too long", strings.Repeat("あ", contest.MaxTitleLength+1), contest.ErrTitleTooLong},
		{"too long outranks fullwidth at and whitespace", strings.Repeat("＠", contest.MaxTitleLength+1) + " ", contest.ErrTitleTooLong},
		{"fullwidth at", "春＠光", contest.ErrTitleHasFullwidthAt},
		{"fullwidth at outranks forbidden chars and whitespace", "a<＠ b", contest.ErrTitleHasFullwidthAt},
		{"forbidden char", "a<b", contest.ErrTitleHasForbiddenChars},
		{"forbidden char outranks whitespace", "a< b", contest.ErrTitleHasForbiddenChars},
		{"ascii space", "春 光", contest.ErrTitleHasWhitespace},
		{"fullwidth space", "春　光", contest.ErrTitleHasWhitespace},
		{"unicode nbsp", "春\u00A0光", contest.ErrTitleHasWhitespace},
		{"unicode em space", "春\u2003光", contest.ErrTitleHasWhitespace},
		{"leading space", " 春光", contest.ErrTitleHasWhitespace},
		{"control char", "春\x00光", contest.ErrInvalidTitle},
		{"invisible char", "春\u200B光", contest.ErrInvalidTitle},
		{"bidi override", "春\u202E光", contest.ErrInvalidTitle},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.EnterContest(ctx, "char-1", photo.ID, tc.title); !errors.Is(err, tc.wantErr) {
				t.Errorf("EnterContest(%q) = %v, want %v", tc.title, err, tc.wantErr)
			}
		})
	}
}

func TestCaptureScreenshot_Cooldown(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	charRepo := newMockCharRepo()
	_ = charRepo.Update(ctx, corecharacter.Character{ID: "char-1", Name: "Hero"})
	repo := newMockContestRepo()
	svc, err := contest.NewService(charRepo, repo, contest.WithNowFunc(func() time.Time { return now }), contest.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := svc.CaptureScreenshot(ctx, "char-1", contest.ScreenshotCapture{
		Title:   "Battle",
		ReadyAt: now.Add(time.Second),
	}); !errors.Is(err, contest.ErrScreenshotCooldown) {
		t.Fatalf("CaptureScreenshot before ReadyAt = %v, want ErrScreenshotCooldown", err)
	}
	if len(repo.photos) != 0 {
		t.Fatalf("expected 0 saved photos during cooldown, got %d", len(repo.photos))
	}

	photo, err := svc.CaptureScreenshot(ctx, "char-1", contest.ScreenshotCapture{
		Title:   "Battle",
		ReadyAt: now,
	})
	if err != nil {
		t.Fatalf("CaptureScreenshot at ReadyAt failed: %v", err)
	}
	if photo.ID == "" || len(repo.photos) != 1 {
		t.Fatalf("expected saved photo at ReadyAt, got id=%q count=%d", photo.ID, len(repo.photos))
	}
}

func TestNewService_RequiresTransactionProvider(t *testing.T) {
	if _, err := contest.NewService(newMockCharRepo(), newMockContestRepo()); err == nil {
		t.Fatal("expected error when transaction provider is omitted")
	}
}
