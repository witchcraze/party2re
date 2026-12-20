package character

import (
	"context"
	"errors"
	"regexp"
	"time"

	"github.com/witchcraze/party2re/internal/validation"
)

const (
	// MaxLoginMessageLength is the login message limit in Unicode code points.
	MaxLoginMessageLength = 60
	// PresenceWindowSeconds is the sampled presence window (legacy 15-minute reference default).
	PresenceWindowSeconds = 900
	// LoginLimit is the online count at which the login form gives way to a notice
	// (legacy $max_login reference default). Independent of registration capacity.
	LoginLimit = 999
)

var (
	ErrInvalidLoginMessage = errors.New("invalid login message")
	// ErrUnsafePresenceData reports stored public presence text that fails its output checks.
	ErrUnsafePresenceData = errors.New("stored presence data failed safety checks")
)

// PresenceKind distinguishes an explicit game-entry snapshot from a sampled-save snapshot.
type PresenceKind string

const (
	PresenceEntry  PresenceKind = "entry"
	PresenceSample PresenceKind = "sample"
)

// PresenceSnapshot is an immutable public copy taken when a presence record is published.
type PresenceSnapshot struct {
	CharacterID  string `json:"id"`
	Name         string `json:"name"`
	Color        string `json:"color"`
	GuildID      string `json:"guild_id"`
	GuildName    string `json:"guild_name"`
	IconURL      string `json:"icon_url"`
	AuraEffect   int    `json:"aura_effect"`
	LoginMessage string `json:"login_message"`
}

// PresenceObservation is one list/count observation at a single instant.
type PresenceObservation struct {
	ObservedAt  time.Time          `json:"observed_at"`
	OnlineCount int                `json:"online_count"`
	LoginLimit  int                `json:"login_limit"`
	Characters  []PresenceSnapshot `json:"characters"`
}

// PresenceState is the character's current saved message and sampled-save clock,
// read independently of list snapshots. SampledAt is zero when no save was sampled.
type PresenceState struct {
	LoginMessage string
	SampledAt    time.Time
}

// Online reports whether the sampled save is within the inclusive presence window
// (now <= sampled + 900s), matching legacy shiraberu and get_login_member
// (lib/system.cgi:335,1397).
func (s PresenceState) Online(now time.Time) bool {
	return !s.SampledAt.IsZero() && !now.After(s.SampledAt.Add(PresenceWindowSeconds*time.Second))
}

// ShareCardOnline reports whether the sampled save is within the strict share-card
// window (now < sampled + 900s), matching legacy my.cgi:21 and my2.cgi:21.
func (s PresenceState) ShareCardOnline(now time.Time) bool {
	return !s.SampledAt.IsZero() && now.Before(s.SampledAt.Add(PresenceWindowSeconds*time.Second))
}

// PresenceRepository persists login messages and public snapshots. Write methods join
// the ambient transaction carried by ctx. Samples are published by the gameplay save
// itself (Activity), not through this contract.
type PresenceRepository interface {
	// LockPresenceOwner locks the character row and returns its owning player ID.
	LockPresenceOwner(ctx context.Context, characterID string) (string, error)
	SetLoginMessage(ctx context.Context, characterID, message string) error
	// PublishEntry records a gameplay save and replaces the entry snapshot unless the
	// stored one is newer.
	PublishEntry(ctx context.Context, characterID string, at int64) error
	// ObservePresence returns the public rows visible at now in display order,
	// discarding banned and entry-hidden records, in one transaction.
	ObservePresence(ctx context.Context, now, window int64) ([]PresenceSnapshot, error)
	GetPresenceState(ctx context.Context, characterID string) (PresenceState, error)
}

// PresenceService records character presence and login messages.
type PresenceService struct {
	repo PresenceRepository
	tx   TransactionProvider
	now  func() time.Time
}

// NewPresenceService builds the service; now defaults to time.Now.
func NewPresenceService(repo PresenceRepository, tx TransactionProvider, now func() time.Time) (*PresenceService, error) {
	if repo == nil || tx == nil {
		return nil, errors.New("presence repository and transaction provider are required")
	}
	if now == nil {
		now = time.Now
	}
	return &PresenceService{repo: repo, tx: tx, now: now}, nil
}

// ValidateLoginMessage applies the verbatim 0–60 code point message contract.
func ValidateLoginMessage(message string) error {
	if err := validation.ValidateVerbatimLine(message, MaxLoginMessageLength); err != nil {
		return errors.Join(ErrInvalidLoginMessage, err)
	}
	return nil
}

// Enter records explicit game entry for the acting player's character. A nil
// message preserves the saved one; "" clears it.
// Transaction: RunInTx (joins an ambient transaction)
// Lock Order: characters(2) -> character_activity(9) -> character_presence_snapshots(9)
func (s *PresenceService) Enter(ctx context.Context, playerID, characterID string, message *string) error {
	if message != nil {
		if err := ValidateLoginMessage(*message); err != nil {
			return err
		}
	}
	return s.tx.RunInTx(ctx, func(ctx context.Context) error {
		if err := s.lockOwned(ctx, playerID, characterID); err != nil {
			return err
		}
		// Read the clock only after the lock so lock order and recorded time agree.
		now := s.now().Unix()
		if message != nil {
			if err := s.repo.SetLoginMessage(ctx, characterID, *message); err != nil {
				return err
			}
		}
		return s.repo.PublishEntry(ctx, characterID, now)
	})
}

// SetLoginMessage changes only the saved message inside the caller's transaction;
// it publishes no entry or sample snapshot.
// Transaction: RunInTx (joins an ambient transaction)
// Lock Order: characters(2)
func (s *PresenceService) SetLoginMessage(ctx context.Context, playerID, characterID, message string) error {
	if err := ValidateLoginMessage(message); err != nil {
		return err
	}
	return s.tx.RunInTx(ctx, func(ctx context.Context) error {
		if err := s.lockOwned(ctx, playerID, characterID); err != nil {
			return err
		}
		return s.repo.SetLoginMessage(ctx, characterID, message)
	})
}

// Observe returns the public list and count from one observation instant.
// Unsafe stored data fails the whole observation instead of returning partial rows.
func (s *PresenceService) Observe(ctx context.Context) (PresenceObservation, error) {
	now := s.now().UTC().Truncate(time.Second)
	// A command that observes (Home Sleep) must not commit its own save here.
	rows, err := s.repo.ObservePresence(withoutActivity(ctx), now.Unix(), PresenceWindowSeconds)
	if err != nil {
		return PresenceObservation{}, err
	}
	for _, row := range rows {
		if err := checkPublicSnapshot(row); err != nil {
			return PresenceObservation{}, err
		}
	}
	if rows == nil {
		rows = []PresenceSnapshot{}
	}
	return PresenceObservation{ObservedAt: now, OnlineCount: len(rows), LoginLimit: LoginLimit, Characters: rows}, nil
}

// State returns the character's current saved message and sampled-save clock.
func (s *PresenceService) State(ctx context.Context, characterID string) (PresenceState, error) {
	state, err := s.repo.GetPresenceState(ctx, characterID)
	if err != nil {
		return PresenceState{}, err
	}
	if err := ValidateLoginMessage(state.LoginMessage); err != nil {
		return PresenceState{}, errors.Join(ErrUnsafePresenceData, err)
	}
	return state, nil
}

func (s *PresenceService) lockOwned(ctx context.Context, playerID, characterID string) error {
	if playerID == "" {
		return ErrInvalidPlayer
	}
	owner, err := s.repo.LockPresenceOwner(ctx, characterID)
	if err != nil {
		return err
	}
	if owner != playerID {
		return ErrForbidden
	}
	return nil
}

var presenceColorPattern = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

// IsSafePresenceIcon accepts only the stored avatar contract (empty or canonical imgur URL).
func IsSafePresenceIcon(icon string) bool {
	return ValidateAvatarURL(icon) == nil
}

// IsSafePresenceColor accepts only the stored #RRGGBB display color.
func IsSafePresenceColor(color string) bool { return presenceColorPattern.MatchString(color) }

func checkPublicSnapshot(row PresenceSnapshot) error {
	if row.Name == "" ||
		validation.ValidateVerbatimLine(row.Name, 32) != nil ||
		validation.ValidateVerbatimLine(row.GuildName, 64) != nil ||
		ValidateLoginMessage(row.LoginMessage) != nil ||
		!IsSafePresenceColor(row.Color) ||
		ValidateAuraEffect(row.AuraEffect) != nil ||
		!IsSafePresenceIcon(row.IconURL) {
		return ErrUnsafePresenceData
	}
	return nil
}
