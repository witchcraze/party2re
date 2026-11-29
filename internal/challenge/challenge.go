package challenge

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/random"
)

//go:embed data/challenge_tiers.json
var challengeTiersData []byte

var (
	ErrSessionNotFound      = errors.New("ERR_SESSION_NOT_FOUND: challenge session not found")
	ErrSessionNotActive     = errors.New("ERR_SESSION_NOT_ACTIVE: challenge session is not active")
	ErrSessionIDMismatch    = errors.New("ERR_SESSION_ID_MISMATCH: challenge session id mismatch")
	ErrSessionRoundMismatch = errors.New("ERR_SESSION_ROUND_MISMATCH: challenge round already changed")
	ErrActiveSessionExists  = errors.New("active challenge session already exists")
	ErrTierNotFound         = errors.New("challenge tier not found")
	ErrJobLevelTooLow       = errors.New("character has not changed jobs enough for this tier")
	ErrCharacterNotFound    = errors.New("character not found")
	ErrForbidden            = errors.New("forbidden: character does not own this challenge session")
)

type SessionStatus string

const (
	StatusActive   SessionStatus = "active"
	StatusClaimed  SessionStatus = "claimed"
	StatusDefeated SessionStatus = "defeated"
)

// ChallengeMonster is one @monsters entry of party2/challenge/<stage>.cgi.
type ChallengeMonster struct {
	Name             string `json:"name"`
	HP               int    `json:"hp"`
	MP               int    `json:"mp"`
	Attack           int    `json:"attack"`
	Defense          int    `json:"defense"`
	Agility          int    `json:"agility"`
	ExperienceReward int    `json:"exp_reward"`
	GoldReward       int    `json:"gold_reward"`
	// RandomJob draws the job as int(rand(RandomJob)) once per stage-file load.
	RandomJob int                      `json:"random_job,omitempty"`
	Combat    corebattle.LifetimeActor `json:"combat"`
}

type ChallengeTier struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Description      string   `json:"description"`
	MaxParticipants  int      `json:"max_participants"`
	NeedJoin         string   `json:"need_join,omitempty"`
	NeedOverLv       bool     `json:"need_over_lv,omitempty"`
	TreasureRound    int      `json:"treasure_round"`
	TreasureRoundMax int      `json:"treasure_round_max,omitempty"`
	TreasureItemPool []string `json:"treasure_item_pool,omitempty"`
	// Monsters are internal spawn data, not part of the tier listing.
	Monsters []ChallengeMonster `json:"-"`
}

type ChallengeMember struct {
	CharacterID        string                    `json:"character_id"`
	CharacterName      string                    `json:"character_name"`
	Icon               string                    `json:"icon"`
	JobID              string                    `json:"job_id"`
	OldJobID           string                    `json:"old_job_id,omitempty"`
	Level              int                       `json:"level"`
	CharacterCurrentHP int                       `json:"character_current_hp"`
	CharacterCurrentMP *int                      `json:"character_current_mp,omitempty"`
	ConsumedItems      []corebattle.ConsumedItem `json:"consumed_items,omitempty"`
	AccumulatedExp     int                       `json:"accumulated_exp"`
	AccumulatedGold    int                       `json:"accumulated_gold"`
	ExitBonusExp       int                       `json:"exit_bonus_exp,omitempty"`
	ExitBonusGold      int                       `json:"exit_bonus_gold,omitempty"`
	MaxHP              int                       `json:"max_hp"`
	MaxMP              int                       `json:"max_mp"`
	Attack             int                       `json:"attack"`
	Defense            int                       `json:"defense"`
	Agility            int                       `json:"agility"`
}

type HallOfFameMember struct {
	CharacterID   string `json:"character_id"`
	CharacterName string `json:"character_name"`
	Icon          string `json:"icon"`
	JobID         string `json:"job_id"`
	JobName       string `json:"job_name,omitempty"`
	OldJobID      string `json:"old_job_id,omitempty"`
	OldJobName    string `json:"old_job_name,omitempty"`
	HP            int    `json:"hp"`
	MP            int    `json:"mp"`
	Attack        int    `json:"attack"`
	Defense       int    `json:"defense"`
	Agility       int    `json:"agility"`
}

type HallOfFameEntry struct {
	TierID       string             `json:"tier_id"`
	HighestRound int                `json:"highest_round"`
	PartyName    string             `json:"party_name"`
	PartyColor   string             `json:"party_color"`
	ClearedAt    time.Time          `json:"cleared_at"`
	Members      []HallOfFameMember `json:"members"`
}

type ChallengeSession struct {
	ID                 string            `json:"id"`
	Revision           int               `json:"revision"`
	RecoveryPending    bool              `json:"recovery_pending,omitempty"`
	TreasureAwards     []TreasureAward   `json:"treasure_awards,omitempty"`
	CharacterID        string            `json:"character_id"`
	PartyID            string            `json:"party_id,omitempty"`
	PartyName          string            `json:"party_name,omitempty"`
	PartyColor         string            `json:"party_color,omitempty"`
	Members            []ChallengeMember `json:"members,omitempty"`
	TierID             string            `json:"tier_id"`
	CurrentRound       int               `json:"current_round"`
	CharacterCurrentHP int               `json:"character_current_hp"`
	AccumulatedExp     int               `json:"accumulated_exp"`
	AccumulatedGold    int               `json:"accumulated_gold"`
	AccumulatedItems   []string          `json:"accumulated_items"`
	Status             SessionStatus     `json:"status"`
	CreatedAt          time.Time         `json:"created_at"`
	UpdatedAt          time.Time         `json:"updated_at"`
}

type CharacterChallengeRecord struct {
	CharacterID    string    `json:"character_id"`
	TierID         string    `json:"tier_id"`
	HighestRound   int       `json:"highest_round"`
	TotalAttempts  int       `json:"total_attempts"`
	TotalVictories int       `json:"total_victories"`
	BestClearedAt  time.Time `json:"best_cleared_at"`
}

type LeaderboardEntry struct {
	CharacterID   string    `json:"character_id"`
	CharacterName string    `json:"character_name"`
	Level         int       `json:"level"`
	JobID         string    `json:"job_id"`
	HighestRound  int       `json:"highest_round"`
	BestClearedAt time.Time `json:"best_cleared_at"`
}

type RoundResult struct {
	Round              int               `json:"round"`
	MonsterName        string            `json:"monster_name"`
	BattleResult       corebattle.Result `json:"battle_result"`
	Won                bool              `json:"won"`
	RecoveredHP        int               `json:"recovered_hp"`
	CharacterCurrentHP int               `json:"character_current_hp"`
	RoundExp           int               `json:"round_exp"`
	RoundGold          int               `json:"round_gold"`
	AwardedItem        string            `json:"awarded_item,omitempty"`
	SessionEnded       bool              `json:"session_ended"`
	SessionStatus      SessionStatus     `json:"session_status"`
}

// AdvanceRoundParams applies one computed victory only to its expected session/round.
// Members is the complete post-combat roster snapshot; party identity remains unchanged.
type AdvanceRoundParams struct {
	ExpectedSessionID string
	ExpectedRound     int
	Members           []ChallengeMember
	SurvivingHP       int
	ExpDelta          int
	GoldDelta         int
	RewardItemID      string
	Now               time.Time
}

// AdvanceRoundOutcome represents the result of executing an atomic round advancement against the active session store.
type AdvanceRoundOutcome struct {
	Session ChallengeSession
	Status  SessionStatus
}

// ActiveSessionStore defines the storage contract for transient in-flight challenge sessions (Candidate D).
type ActiveSessionStore interface {
	RunStore
	GetActiveSession(ctx context.Context, characterID string) (*ChallengeSession, error)
	SaveActiveSession(ctx context.Context, session ChallengeSession) error
	DeleteActiveSession(ctx context.Context, characterID string) error
	DiscardActiveSession(ctx context.Context, session ChallengeSession) error
	AdvanceRound(ctx context.Context, characterID string, params AdvanceRoundParams) (AdvanceRoundOutcome, error)
}

type CharacterRepository interface {
	FindByID(ctx context.Context, id string) (corecharacter.Character, error)
}

type SessionRepository interface {
	SaveSession(ctx context.Context, session ChallengeSession) error
	FindSessionByID(ctx context.Context, id string) (*ChallengeSession, error)
	FindActiveSessionByCharacter(ctx context.Context, characterID string) (*ChallengeSession, error)
	UpdateSession(ctx context.Context, session ChallengeSession) error
	// FinalizeSession atomically claims the existing active SQL row and applies
	// rewards/records. Only claimed or defeated snapshots are accepted; retries
	// return ErrSessionNotActive without applying effects again.
	FinalizeSession(ctx context.Context, session ChallengeSession, expReward int, goldReward int, items []string, newStreak int) error
}

type RecordRepository interface {
	SaveRecord(ctx context.Context, record CharacterChallengeRecord) error
	FindRecord(ctx context.Context, characterID string, tierID string) (*CharacterChallengeRecord, error)
	FindRecordsByCharacter(ctx context.Context, characterID string) ([]CharacterChallengeRecord, error)
	GetLeaderboard(ctx context.Context, tierID string, limit int) ([]LeaderboardEntry, error)
}

type HallOfFameRepository interface {
	RaiseHallOfFame(ctx context.Context, entry HallOfFameEntry) (bool, error)
	GetHallOfFame(ctx context.Context, tierID string) (*HallOfFameEntry, error)
	ListHallOfFame(ctx context.Context) ([]HallOfFameEntry, error)
}

type Repository interface {
	SessionRepository
	RecordRepository
	HallOfFameRepository
}

// ParticipantBuilder reconstructs a participant from its buffered resources and consumptions.
type ParticipantBuilder interface {
	BuildParticipantWithState(ctx context.Context, characterID string, hp int, mp *int, consumed []corebattle.ConsumedItem) (corebattle.Participant, error)
	BuildBattleMaxima(ctx context.Context, char corecharacter.Character) (hp, mp int, err error)
}

type Service struct {
	transitions        TransitionRepository
	runStore           RunStore
	fullness           FullnessResetter
	admission          Admission
	repo               Repository
	charRepo           CharacterRepository
	battleEngine       corebattle.Resolver
	activeStore        ActiveSessionStore
	tiers              map[string]ChallengeTier
	participantBuilder ParticipantBuilder
	rng                random.Generator
}

// Option configures optional parameters on Service.
type Option func(*Service)

// WithParticipantBuilder configures the ParticipantBuilder.
func WithParticipantBuilder(builder ParticipantBuilder) Option {
	return func(s *Service) {
		s.participantBuilder = builder
	}
}

// WithRNG configures the random generator used for encounter and treasure rolls.
func WithRNG(rng random.Generator) Option {
	return func(s *Service) {
		s.rng = rng
	}
}

// WithActiveSessionStore configures the transient active challenge session store (e.g. ValkeySessionRepository).
func WithActiveSessionStore(store ActiveSessionStore) Option {
	return func(s *Service) {
		s.activeStore = store
	}
}

// WithCustomTiers overrides the default challenge tiers catalog.
func WithCustomTiers(tiers map[string]ChallengeTier) Option {
	return func(s *Service) {
		s.tiers = tiers
	}
}

func NewService(
	repo Repository,
	charRepo CharacterRepository,
	battleEngine corebattle.Resolver,
	opts ...Option,
) (*Service, error) {
	if repo == nil {
		return nil, errors.New("challenge repository is required")
	}
	if charRepo == nil {
		return nil, errors.New("character repository is required")
	}
	if battleEngine == nil {
		battleEngine = corebattle.Engine{}
	}

	tiers, err := LoadTiers()
	if err != nil {
		return nil, fmt.Errorf("load challenge tiers catalog: %w", err)
	}

	s := &Service{
		repo:         repo,
		charRepo:     charRepo,
		battleEngine: battleEngine,
		tiers:        tiers,
	}

	for _, opt := range opts {
		opt(s)
	}

	if s.activeStore == nil {
		s.activeStore = NewMemorySessionRepository()
	}
	if s.rng == nil {
		s.rng = random.Default()
	}
	if s.transitions == nil {
		if durable, ok := repo.(TransitionRepository); ok {
			s.transitions = durable
		} else {
			return nil, errors.New("challenge transition repository is required")
		}
	}
	s.runStore = s.activeStore

	return s, nil
}

// LoadTiers decodes the shipped stage catalog (challenge/*.cgi).
func LoadTiers() (map[string]ChallengeTier, error) {
	var list []struct {
		ChallengeTier
		Monsters []ChallengeMonster `json:"monsters"`
	}
	if err := json.Unmarshal(challengeTiersData, &list); err != nil {
		return nil, fmt.Errorf("decode challenge tiers JSON: %w", err)
	}
	tiers := make(map[string]ChallengeTier, len(list))
	for _, t := range list {
		if t.ID == "" || len(t.Monsters) == 0 {
			return nil, fmt.Errorf("challenge tier %q has no id or monsters", t.ID)
		}
		t.ChallengeTier.Monsters = t.Monsters
		tiers[t.ID] = t.ChallengeTier
	}
	return tiers, nil
}

func (s *Service) ListTiers() []ChallengeTier {
	order := []string{"0", "1", "2", "3", "4", "5", "6", "7", "8"}
	var list []ChallengeTier
	for _, id := range order {
		if t, ok := s.tiers[id]; ok {
			list = append(list, t)
		}
	}
	return list
}

func (s *Service) GetTier(tierID string) (*ChallengeTier, error) {
	t, ok := s.tiers[tierID]
	if !ok {
		return nil, ErrTierNotFound
	}
	return &t, nil
}

func (s *Service) GetCharacterRecords(ctx context.Context, characterID string) ([]CharacterChallengeRecord, error) {
	if strings.TrimSpace(characterID) == "" {
		return nil, errors.New("character id is required")
	}
	return s.repo.FindRecordsByCharacter(ctx, characterID)
}

func (s *Service) GetLeaderboard(ctx context.Context, tierID string, limit int) ([]LeaderboardEntry, error) {
	if limit <= 0 {
		limit = 20
	}
	return s.repo.GetLeaderboard(ctx, tierID, limit)
}

func EncodeJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func DecodeJSON[T any](data string) (T, error) {
	var target T
	err := json.Unmarshal([]byte(data), &target)
	return target, err
}
