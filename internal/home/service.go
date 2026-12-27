package home

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/pagination"
	"github.com/witchcraze/party2re/internal/validation"
)

type CharacterReader interface {
	FindByID(ctx context.Context, id string) (corecharacter.Character, error)
}

// LetterListResult is a type alias for standardized generic paginated letters.
type LetterListResult = pagination.Page[Letter]

type Service struct {
	repo                   Repository
	charReader             CharacterReader
	players                PlayerReader
	rngMu                  sync.Mutex
	rng                    random.Generator
	nowFunc                func() time.Time
	timer                  TimerService
	sleepPenalties         []SleepPenaltyReader
	sleepAdmission         func(context.Context, string) error
	charUpdater            CharacterUpdater
	guildPoints            GuildPointsRegistrar
	invMgr                 InventoryManager
	depotMgr               DepotManager
	catalog                ItemCatalog
	fullness               FullnessResetter
	chapel                 BlessingCleaner
	alchemy                AlchemyCompleter
	recipeLearner          RecipeLearner
	futureMemory           FutureMemorySaver
	costume                CostumeResetter
	costumeApplier         CostumeApplier
	personality            PersonalityRecorder
	jobRestorer            JobStateRestorer
	onlineCounter          OnlineCounter
	baseSleepDuration      time.Duration
	runner                 TransactionRunner
	txProvider             TransactionProvider
	petReader              HomePetReader
	wakeClaimTTL           time.Duration
	wakeClaimRenewInterval time.Duration
	phraseLimit            int
	letterLogLimit         int
	letterWait             time.Duration
	letterMaxLength        int
}

func (s *Service) SetHomePetReader(r HomePetReader) {
	s.petReader = r
}

// SetCompanionPhraseLimit overrides the phrase limit; a non-positive limit is ignored.
func (s *Service) SetCompanionPhraseLimit(limit int) {
	if limit > 0 {
		s.phraseLimit = limit
	}
}

// SetLetterLimits overrides the mailbox log and body limits and the resend wait;
// non-positive limits and waits shorter than one second are ignored.
func (s *Service) SetLetterLimits(logLimit, maxLength int, wait time.Duration) {
	if wait >= time.Second {
		s.letterWait = wait
	}
	if logLimit > 0 {
		s.letterLogLimit = logLimit
	}
	if maxLength > 0 {
		s.letterMaxLength = maxLength
	}
}

func NewService(repo Repository, charReader CharacterReader, opts ...ServiceOption) (*Service, error) {
	if repo == nil {
		return nil, errors.New("repository is required")
	}
	if charReader == nil {
		return nil, errors.New("character reader is required")
	}
	s := &Service{
		repo:              repo,
		charReader:        charReader,
		rng:               random.Default(),
		baseSleepDuration: DefaultBaseSleepDuration,
		phraseLimit:       DefaultCompanionPhraseLimit,
		letterLogLimit:    DefaultLetterLogLimit,
		letterWait:        DefaultLetterWait,
		letterMaxLength:   DefaultLetterMaxLength,
		nowFunc:           func() time.Time { return time.Now().UTC() },
	}
	for _, opt := range opts {
		opt(s)
	}
	if s.txProvider == nil {
		return nil, errors.New("transaction provider is required")
	}
	return s, nil
}

func (s *Service) requireActiveOwner(ctx context.Context, playerID string) error {
	if s.players == nil {
		return nil
	}
	player, err := s.players.FindByID(ctx, playerID)
	if errors.Is(err, coreplayer.ErrPlayerNotFound) || (err == nil && player.IsBanned()) {
		return ErrCharacterNotFound
	}
	return err
}

// HasHome reports whether ownerID has an active Home.
func (s *Service) HasHome(ctx context.Context, _, ownerID string) (bool, error) {
	owner, err := s.charReader.FindByID(ctx, ownerID)
	if err == nil {
		err = s.requireActiveOwner(ctx, owner.PlayerID)
	}
	if errors.Is(err, corecharacter.ErrNotFound) || errors.Is(err, ErrCharacterNotFound) {
		return false, nil
	}
	return err == nil, err
}

// OwnsHome reports whether actorID owns ownerID's Home.
func OwnsHome(_ context.Context, actorID, ownerID string) (bool, error) {
	return actorID != "" && actorID == ownerID, nil
}

// GetHomeView verifies the viewer's account before fetching owner-only facts.
// An empty viewer requests the public projection, without private reads.
func (s *Service) GetHomeView(ctx context.Context, homeCharacterID, visitorCharacterID, playerID string) (HomeView, error) {
	if visitorCharacterID != "" {
		viewer, err := s.charReader.FindByID(ctx, visitorCharacterID)
		if err != nil {
			return HomeView{}, err
		}
		if playerID == "" || viewer.PlayerID != playerID || viewer.ID != visitorCharacterID {
			return HomeView{}, ErrForbidden
		}
	}
	homeChar, err := s.charReader.FindByID(ctx, homeCharacterID)
	if err != nil {
		if errors.Is(err, corecharacter.ErrNotFound) {
			return HomeView{}, ErrCharacterNotFound
		}
		return HomeView{}, err
	}
	if err := s.requireActiveOwner(ctx, homeChar.PlayerID); err != nil {
		return HomeView{}, err
	}

	isOwner := (homeCharacterID == visitorCharacterID)

	h, err := s.repo.GetHome(ctx, homeCharacterID)
	if err != nil {
		return HomeView{}, err
	}

	view := HomeView{Owner: HomeOwner{ID: homeChar.ID, Name: homeChar.Name, Color: homeChar.Color}, Home: h, IsOwner: isOwner, ResidentPets: []HomePet{}}
	if isOwner {
		unreadCount, err := s.repo.GetUnreadLetterCount(ctx, homeCharacterID)
		if err != nil {
			return HomeView{}, fmt.Errorf("getting unread letter count: %w", err)
		}
		phrases, err := s.repo.ListCompanionPhrases(ctx, homeCharacterID)
		if err != nil {
			return HomeView{}, fmt.Errorf("listing companion phrases: %w", err)
		}
		notices, err := s.repo.ListDeliveryNotices(ctx, homeCharacterID)
		if err != nil {
			return HomeView{}, fmt.Errorf("listing delivery notices: %w", err)
		}
		items, err := s.ListHomeItems(ctx, homeCharacterID)
		if err != nil {
			return HomeView{}, fmt.Errorf("listing home items: %w", err)
		}
		view.Private = &OwnedHomeDetails{UnreadLetterCount: unreadCount, Phrases: append([]CompanionPhrase{}, phrases...),
			Notices: append([]DeliveryNotice{}, notices...), Items: items}
	}

	if s.petReader != nil {
		pets, err := s.petReader.ListHomePets(ctx, homeCharacterID)
		if err != nil {
			return HomeView{}, fmt.Errorf("listing home pets: %w", err)
		}
		view.ResidentPets = append(view.ResidentPets, pets...)
	}

	return view, nil
}

// SendLetter sends a player-to-player letter in the sender's own color, as
// legacy writes $m{color} (lib/system.cgi send_letter).
func (s *Service) SendLetter(ctx context.Context, senderID, recipientID, content string) (Letter, error) {
	validContent, err := ValidateLetter(senderID, recipientID, content, s.letterMaxLength)
	if err != nil {
		return Letter{}, err
	}

	sender, err := s.charReader.FindByID(ctx, senderID)
	if err != nil {
		if errors.Is(err, corecharacter.ErrNotFound) {
			return Letter{}, ErrCharacterNotFound
		}
		return Letter{}, err
	}

	recipient, err := s.charReader.FindByID(ctx, recipientID)
	if err != nil {
		if errors.Is(err, corecharacter.ErrNotFound) {
			return Letter{}, ErrCharacterNotFound
		}
		return Letter{}, err
	}
	if err := s.requireActiveOwner(ctx, recipient.PlayerID); err != nil {
		return Letter{}, err
	}

	now := s.nowFunc().UTC()
	letter := Letter{
		ID:                   id.New(),
		SenderCharacterID:    sender.ID,
		SenderName:           sender.Name,
		RecipientCharacterID: recipient.ID,
		RecipientName:        recipient.Name,
		Content:              validContent,
		Color:                sender.Color,
		IsRead:               false,
		ReadAt:               nil,
		CreatedAt:            now,
	}

	if err := s.repo.CreateLetter(ctx, letter, s.letterLogLimit, s.letterWait); err != nil {
		return Letter{}, err
	}

	return letter, nil
}

// ReadLetter marks a letter as read for the recipient.
func (s *Service) ReadLetter(ctx context.Context, letterID, recipientID string) error {
	recipientID = strings.TrimSpace(recipientID)
	if recipientID == "" {
		return ErrInvalidRecipient
	}

	now := s.nowFunc().UTC()
	return s.repo.MarkLetterAsRead(ctx, letterID, recipientID, now)
}

// ListInbox retrieves received letters for a recipient character.
func (s *Service) ListInbox(ctx context.Context, recipientID string, limit, offset int) (LetterListResult, error) {
	recipientID = strings.TrimSpace(recipientID)
	if recipientID == "" {
		return LetterListResult{}, ErrInvalidRecipient
	}
	limit, offset = pagination.Normalize(limit, offset)

	letters, total, err := s.repo.ListInboxLetters(ctx, recipientID, limit, offset)
	if err != nil {
		return LetterListResult{}, err
	}

	return pagination.NewPage(letters, total, limit, offset), nil
}

// ListInboxByCursor retrieves received letters for a character using keyset / cursor pagination.
func (s *Service) ListInboxByCursor(ctx context.Context, recipientID string, limit int, cursor string) (pagination.CursorPage[Letter], error) {
	recipientID = strings.TrimSpace(recipientID)
	if recipientID == "" {
		return pagination.CursorPage[Letter]{}, ErrInvalidRecipient
	}
	limit, _ = pagination.Normalize(limit, 0)
	beforeTime, beforeID := pagination.DecodeCursorParts(cursor)

	letters, err := s.repo.ListInboxLettersByCursor(ctx, recipientID, limit+1, beforeTime, beforeID)
	if err != nil {
		return pagination.CursorPage[Letter]{}, err
	}

	return pagination.BuildCursorPage(letters, limit, cursor, func(l Letter) (time.Time, string) {
		return l.CreatedAt, l.ID
	}), nil
}

// ListOutbox retrieves sent letters for a sender character.
func (s *Service) ListOutbox(ctx context.Context, senderID string, limit, offset int) (LetterListResult, error) {
	senderID = strings.TrimSpace(senderID)
	if senderID == "" {
		return LetterListResult{}, ErrInvalidSender
	}
	limit, offset = pagination.Normalize(limit, offset)

	letters, total, err := s.repo.ListOutboxLetters(ctx, senderID, limit, offset)
	if err != nil {
		return LetterListResult{}, err
	}

	return pagination.NewPage(letters, total, limit, offset), nil
}

// ListOutboxByCursor retrieves sent letters for a sender character using keyset / cursor pagination.
func (s *Service) ListOutboxByCursor(ctx context.Context, senderID string, limit int, cursor string) (pagination.CursorPage[Letter], error) {
	senderID = strings.TrimSpace(senderID)
	if senderID == "" {
		return pagination.CursorPage[Letter]{}, ErrInvalidSender
	}
	limit, _ = pagination.Normalize(limit, 0)
	beforeTime, beforeID := pagination.DecodeCursorParts(cursor)

	letters, err := s.repo.ListOutboxLettersByCursor(ctx, senderID, limit+1, beforeTime, beforeID)
	if err != nil {
		return pagination.CursorPage[Letter]{}, err
	}

	return pagination.BuildCursorPage(letters, limit, cursor, func(l Letter) (time.Time, string) {
		return l.CreatedAt, l.ID
	}), nil
}

// GetUnreadLetterCount returns the number of unread received letters.
func (s *Service) GetUnreadLetterCount(ctx context.Context, recipientID string) (int, error) {
	recipientID = strings.TrimSpace(recipientID)
	if recipientID == "" {
		return 0, ErrInvalidRecipient
	}
	return s.repo.GetUnreadLetterCount(ctx, recipientID)
}

// DeleteLetter deletes a letter from the specified mailbox belonging to characterID.
func (s *Service) DeleteLetter(ctx context.Context, letterID, characterID string, box LetterBox) error {
	characterID = strings.TrimSpace(characterID)
	if characterID == "" {
		return ErrInvalidSender
	}
	if box != LetterBoxInbox && box != LetterBoxOutbox {
		return fmt.Errorf("invalid letter box: %q", box)
	}
	return s.repo.DeleteLetter(ctx, letterID, characterID, box)
}

// TeachCompanionPhrase teaches a new greeting phrase to the home companion.
func (s *Service) TeachCompanionPhrase(ctx context.Context, characterID, phrase string, presentCharacters int) (TaughtPhrase, error) {
	normalized, err := ValidatePhrase(phrase)
	if err != nil {
		return TaughtPhrase{}, err
	}

	if s.petReader == nil {
		return TaughtPhrase{}, ErrNoPetsAtHome
	}
	pets, err := s.petReader.ListHomePets(ctx, characterID)
	if err != nil {
		return TaughtPhrase{}, err
	}
	if len(pets) == 0 {
		return TaughtPhrase{}, ErrNoPetsAtHome
	}

	now := s.nowFunc().UTC()
	cp := CompanionPhrase{
		ID:          id.New(),
		CharacterID: characterID,
		Phrase:      normalized,
		CreatedAt:   now,
	}

	if err := s.repo.AddCompanionPhrase(ctx, cp, s.phraseLimit); err != nil {
		return TaughtPhrase{}, err
	}

	// Legacy answers with a weighted resident repeating the phrase (lib/home.cgi:459–461).
	return TaughtPhrase{CompanionPhrase: cp, Resident: s.pickResident(pets, presentCharacters).DisplayName()}, nil
}

// ForgetCompanionPhrase removes a taught phrase and returns it.
func (s *Service) ForgetCompanionPhrase(ctx context.Context, phraseID, characterID string) (CompanionPhrase, error) {
	phrases, err := s.repo.ListCompanionPhrases(ctx, characterID)
	if err != nil {
		return CompanionPhrase{}, err
	}
	i := slices.IndexFunc(phrases, func(p CompanionPhrase) bool { return p.ID == phraseID })
	if i < 0 {
		return CompanionPhrase{}, ErrPhraseNotFound
	}
	if err := s.repo.DeleteCompanionPhrase(ctx, phraseID, characterID); err != nil {
		return CompanionPhrase{}, err
	}
	return phrases[i], nil
}

func (s *Service) randomInt(max int) int {
	if max <= 0 {
		return 0
	}
	s.rngMu.Lock()
	defer s.rngMu.Unlock()
	return s.rng.Intn(max)
}

func (s *Service) randomFloat() float64 {
	s.rngMu.Lock()
	defer s.rngMu.Unlock()
	return s.rng.Float64()
}

// RandomPhrase picks one taught phrase uniformly, or "" when none is taught.
func (s *Service) RandomPhrase(ctx context.Context, characterID string) (string, error) {
	phrases, err := s.repo.ListCompanionPhrases(ctx, characterID)
	if err != nil || len(phrases) == 0 {
		return "", err
	}
	return phrases[s.randomInt(len(phrases))].Phrase, nil
}

// GetShareCardData returns the resident display names and one validated phrase
// for the public Home share card (my2.cgi).
func (s *Service) GetShareCardData(ctx context.Context, characterID string) (ShareCardData, error) {
	view, err := s.GetHomeView(ctx, characterID, "", "")
	if err != nil {
		return ShareCardData{}, err
	}
	phrase, err := s.RandomPhrase(ctx, characterID)
	if err != nil {
		return ShareCardData{}, err
	}
	if phrase != "" {
		if err := validation.ValidateVerbatimLine(phrase, MaxPhraseLength); err != nil {
			return ShareCardData{}, errors.Join(ErrUnsafePhrase, err)
		}
	}
	residents := make([]string, 0, len(view.ResidentPets))
	for _, pet := range view.ResidentPets {
		residents = append(residents, pet.DisplayName())
	}
	return ShareCardData{ResidentNames: residents, Phrase: phrase}, nil
}

// pickResident draws from residents plus present characters and falls back to
// resident 0 when the draw lands on a character, matching legacy's draw over
// @members (lib/home.cgi:435-436, 459-460).
func (s *Service) pickResident(pets []HomePet, presentCharacters int) HomePet {
	r := s.randomInt(len(pets) + max(presentCharacters, 0))
	if r >= len(pets) {
		r = 0
	}
	return pets[r]
}

// TalkToCompanion returns a greeting phrase spoken by the companion.
func (s *Service) TalkToCompanion(ctx context.Context, characterID string, presentCharacters int) (CompanionTalkResult, error) {
	owner, err := s.charReader.FindByID(ctx, characterID)
	if err == nil {
		err = s.requireActiveOwner(ctx, owner.PlayerID)
	}
	if err != nil {
		if errors.Is(err, corecharacter.ErrNotFound) {
			return CompanionTalkResult{}, ErrCharacterNotFound
		}
		return CompanionTalkResult{}, err
	}

	if s.petReader == nil {
		return CompanionTalkResult{}, ErrNoPetsAtHome
	}
	pets, err := s.petReader.ListHomePets(ctx, characterID)
	if err != nil {
		return CompanionTalkResult{}, err
	}
	if len(pets) == 0 {
		return CompanionTalkResult{}, ErrNoPetsAtHome
	}

	petName := s.pickResident(pets, presentCharacters).DisplayName()

	phrase, err := s.RandomPhrase(ctx, characterID)
	if err != nil {
		return CompanionTalkResult{}, err
	}

	return CompanionTalkResult{
		PetName: petName,
		Phrase:  phrase,
	}, nil
}
