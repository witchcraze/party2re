package character

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/witchcraze/party2re/internal/id"
)

const (
	MaxNameLength = 8
	maxNameLength = MaxNameLength
)

const (
	DefaultColor = "#ffffff"
	InitialMoney = 200
	InitialLevel = 1
)

const (
	MaxMoney       = 999_999
	MaxSmallMedals = 999_999_999
)

var (
	ErrInvalidName        = errors.New("character name must be between 1 and 8 characters")
	ErrNotFound           = errors.New("character not found")
	ErrInvalidAmount      = errors.New("amount must be non-negative")
	ErrInsufficientFunds  = errors.New("insufficient money")
	ErrInsufficientMedals = errors.New("insufficient small medals")
	ErrInvalidColor       = errors.New("invalid color format, must be #RRGGBB")
	ErrInvalidStarterJob  = errors.New("starter job must be between 1 and 12 (job-01 to job-12)")
	ErrInvalidGender      = errors.New("gender must be 'm' or 'f'")
)

type Character struct {
	ID               string
	PlayerID         string
	Name             string
	JobID            string
	Gender           string
	Stats            Stats
	Money            int
	Level            int
	Experience       int
	SP               int // Skill Points: incremented on each level-up; used for SP-based skill learning.
	JobLevel         int // Number of completed job changes.
	OldJobID         string
	OldSP            int
	JobMemory        *JobMemory
	SmallMedals      int
	HelpCount        int
	HeroCount        int    // Hero count (勇者カウント hero_c): incremented when sealing a king boss.
	PvPWins          int    // PvP/GvG stronger-opponent defeat count (王者カウント kill_p): incremented per qualifying stronger-opponent defeat (_battle.cgi:231-232).
	CasinoWins       int    // Casino wins count (勝負師カウント cas_c): incremented on winning casino table games.
	MonsterKills     int    // Monster defeat count (撃退数 kill_m): incremented on winning monster battles.
	MaoCount         int    // Demon king unseal count (魔王カウント mao_c): incremented on unsealing the demon king.
	Orb              string // Orb collection status: string containing characters 's','r','b','g','y','p', or 'G' (Ramia awakened)
	Tired            int    // Fatigue percentage (疲労度 %): increases in combat, resets to 0 on sleep.
	OverLevel        bool
	OverDepot        int
	OverMonster      int
	OverFuture       int
	OverFlea         int
	OverStore        int
	Color            string // Player chat/display color (HEX format: #RRGGBB, default: #ffffff)
	Deposit          int64  // Bank gold deposit (預金): max 99,999,999,999,999 G
	Crystal          int    // Crystal currency (刻印晶 crystal): 0..999,999, used for blacksmith weapon seals.
	WeaponSeal       int    // Weapon seal ID (wea_seal): 0..12.
	WeaponCustomName string // Weapon custom name (wea_name): up to 20 runes.
	ArmorCustomName  string // Armor custom name (arm_name): up to 20 runes.
	PendingWake      bool   // Pending wake recovery flag (Issue #1118): persisted in SQL so long absence never skips recovery.
	GodVisit         string // Realm entered with reins and not yet left by a granted wish: "", GodVisitHeaven or GodVisitUnderworld.
}

// GodVisit realms (legacy $m{lib} god/u_god).
const (
	GodVisitHeaven     = "heaven"
	GodVisitUnderworld = "underworld"
)

type Stats struct {
	MaxHP   int
	MaxMP   int
	HP      int
	MP      int
	Attack  int
	Defense int
	Agility int
}

// Clamp applies the legacy status ceilings. OverLevel characters above level 99
// receive the doubled ceilings used by the celestial level-break system.
func (s *Stats) Clamp(overLevel bool, level int) {
	if s == nil {
		return
	}
	multiplier := 1
	if overLevel && level > 99 {
		multiplier = 2
	}
	limitHPMP := 999 * multiplier
	limitCombat := 255 * multiplier
	for _, value := range []*int{&s.MaxHP, &s.HP, &s.MaxMP, &s.MP} {
		if *value > limitHPMP {
			*value = limitHPMP
		}
	}
	for _, value := range []*int{&s.Attack, &s.Defense, &s.Agility} {
		if *value > limitCombat {
			*value = limitCombat
		}
	}
	s.ClampVitality()
}

type RandomSource interface {
	Intn(max int) (int, error)
}

type cryptoRandomSource struct{}

func (cryptoRandomSource) Intn(max int) (int, error) {
	value, err := rand.Int(rand.Reader, big.NewInt(int64(max)))
	if err != nil {
		return 0, err
	}
	return int(value.Int64()), nil
}

// New creates a new character. For tests and quick instantiation, jobID and gender can be omitted,
// defaulting to authentic starter job 'job-01' and gender 'm'.
// In production character creation, explicit starter job and gender selection are required.
func New(name string, opts ...string) (Character, error) { //lint:ignore production-deadcode tracked in #3415
	jobID := "job-01"
	gender := "m"
	if len(opts) >= 1 && opts[0] != "" {
		jobID = opts[0]
	}
	if len(opts) >= 2 && opts[1] != "" {
		gender = opts[1]
	}
	return NewWithOptions(name, jobID, gender, cryptoRandomSource{})
}

type CreationOptions struct {
	JobID               string
	Gender              string
	ReferrerCharacterID string
}

// Validate checks gender before the starter job, as in new_entry.cgi:119–128.
func (o CreationOptions) Validate() error {
	if _, err := validateGender(o.Gender); err != nil {
		return err
	}
	_, err := validateStarterJob(o.JobID)
	return err
}

func NewWithOptions(name, jobID, gender string, random RandomSource) (Character, error) {
	if !utf8.ValidString(name) {
		return Character{}, ErrInvalidName
	}
	runeCount := utf8.RuneCountInString(name)
	if runeCount < 1 || runeCount > maxNameLength {
		return Character{}, ErrInvalidName
	}
	for _, r := range name {
		if unicode.IsControl(r) || unicode.IsSpace(r) || r == '\u3000' {
			return Character{}, ErrInvalidName
		}
	}

	validJob, err := validateStarterJob(jobID)
	if err != nil {
		return Character{}, err
	}
	validGender, err := validateGender(gender)
	if err != nil {
		return Character{}, err
	}
	if random == nil {
		random = cryptoRandomSource{}
	}

	stats, err := initialStats(random)
	if err != nil {
		return Character{}, fmt.Errorf("generate initial stats: %w", err)
	}

	return Character{
		ID:     id.New(),
		Name:   name,
		JobID:  validJob,
		Gender: validGender,
		Stats:  stats,
		Money:  InitialMoney,
		Level:  InitialLevel,
		Color:  DefaultColor,
	}, nil
}

func validateStarterJob(jobID string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSpace(jobID))
	if trimmed == "" {
		return "", ErrInvalidStarterJob
	}
	if num, err := strconv.Atoi(trimmed); err == nil {
		if num >= 1 && num <= 12 {
			return fmt.Sprintf("job-%02d", num), nil
		}
		return "", ErrInvalidStarterJob
	}
	if strings.HasPrefix(trimmed, "job-") {
		numStr := strings.TrimPrefix(trimmed, "job-")
		if num, err := strconv.Atoi(numStr); err == nil && len(numStr) == 2 {
			if num >= 1 && num <= 12 {
				return trimmed, nil
			}
		}
	}
	return "", ErrInvalidStarterJob
}

func validateGender(gender string) (string, error) {
	normalized := strings.ToLower(strings.TrimSpace(gender))
	switch normalized {
	case "m", "male", "男":
		return "m", nil
	case "f", "female", "女":
		return "f", nil
	default:
		return "", ErrInvalidGender
	}
}

func initialStats(random RandomSource) (Stats, error) {
	const randomRange = 3
	next := func(base int) (int, error) {
		value, err := random.Intn(randomRange)
		if err != nil {
			return 0, err
		}
		return base + value, nil
	}

	maxHP, err := next(30)
	if err != nil {
		return Stats{}, err
	}
	maxMP, err := next(6)
	if err != nil {
		return Stats{}, err
	}
	attack, err := next(6)
	if err != nil {
		return Stats{}, err
	}
	defense, err := next(6)
	if err != nil {
		return Stats{}, err
	}
	agility, err := next(6)
	if err != nil {
		return Stats{}, err
	}
	return Stats{
		MaxHP:   maxHP,
		MaxMP:   maxMP,
		HP:      maxHP,
		MP:      maxMP,
		Attack:  attack,
		Defense: defense,
		Agility: agility,
	}, nil
}

// AddMoney safely credits currency to the character, capping at MaxMoney and guarding against negative amounts.
func (c *Character) AddMoney(amount int) error {
	if amount < 0 {
		return ErrInvalidAmount
	}
	if c.Money > MaxMoney-amount || c.Money > MaxMoney {
		c.Money = MaxMoney
		return nil
	}
	c.Money += amount
	return nil
}

// AdjustMoney applies a signed change capped at MaxMoney but not floored, so a
// loss may leave the wallet negative (write_user's cap, system.cgi:71).
func (c *Character) AdjustMoney(delta int) {
	c.Money = min(c.Money+delta, MaxMoney)
}

// ConvertExperienceToMoney sets Experience to expCap and credits
// trunc((Experience-expCap)*rate) gold through AdjustMoney, returning that
// signed amount (legacy item 237, _data.cgi:1994).
func (c *Character) ConvertExperienceToMoney(expCap int, rate float64) int {
	gain := int(float64(c.Experience-expCap) * rate) // Perl int(): truncates toward zero
	c.AdjustMoney(gain)
	c.Experience = expCap
	return gain
}

// DeductMoney safely subtracts currency from the character, ensuring non-negative balance.
func (c *Character) DeductMoney(amount int) error {
	if amount < 0 {
		return ErrInvalidAmount
	}
	if c.Money < amount {
		return ErrInsufficientFunds
	}
	c.Money -= amount
	return nil
}

// HasMoney returns true if the character has at least the specified amount of money.
func (c *Character) HasMoney(amount int) bool {
	return amount >= 0 && c.Money >= amount
}

// AddSmallMedals safely credits small medals to the character, capping at MaxSmallMedals and guarding against negative amounts.
func (c *Character) AddSmallMedals(amount int) error {
	if amount < 0 {
		return ErrInvalidAmount
	}
	if c.SmallMedals > MaxSmallMedals-amount {
		c.SmallMedals = MaxSmallMedals
		return nil
	}
	c.SmallMedals += amount
	return nil
}

// DeductSmallMedals safely subtracts small medals from the character, ensuring non-negative balance.
func (c *Character) DeductSmallMedals(amount int) error {
	if amount < 0 {
		return ErrInvalidAmount
	}
	if c.SmallMedals < amount {
		return ErrInsufficientMedals
	}
	c.SmallMedals -= amount
	return nil
}

// HasSmallMedals returns true if the character has at least the specified amount of small medals.
func (c *Character) HasSmallMedals(amount int) bool {
	return amount >= 0 && c.SmallMedals >= amount
}

// AddSP safely credits skill points to the character, guarding against negative amounts.
func (c *Character) AddSP(amount int) error {
	if amount < 0 {
		return ErrInvalidAmount
	}
	c.SP += amount
	return nil
}

// ApplyJobChange applies the legacy job-change reset and resource transfer.
func (c *Character) ApplyJobChange(targetJobID string, targetSP int) error {
	if c == nil || strings.TrimSpace(c.JobID) == "" || strings.TrimSpace(targetJobID) == "" {
		return errors.New("job change requires current and target jobs")
	}
	if targetSP < 0 {
		return ErrInvalidAmount
	}
	if targetJobID != c.JobID {
		c.OldJobID = c.JobID
		c.OldSP = c.SP
		c.JobID = strings.TrimSpace(targetJobID)
		c.SP = targetSP
		c.OverLevel = false
	}
	for _, value := range []*int{&c.Stats.MaxHP, &c.Stats.MaxMP, &c.Stats.Attack, &c.Stats.Defense, &c.Stats.Agility} {
		*value /= 2
		if *value < 10 {
			*value = 10
		}
	}
	c.RecoverVitality()
	c.Level = InitialLevel
	c.Experience = 0
	c.JobLevel++
	return nil
}

var colorCode = regexp.MustCompile(`#[0-9a-fA-F]{6}`)

// SetColor updates the character's chat and display color to the first
// #RRGGBB in the input, kept as written (home.cgi color).
func (c *Character) SetColor(input string) error {
	code := colorCode.FindString(input)
	if code == "" {
		return ErrInvalidColor
	}
	c.Color = code
	return nil
}
