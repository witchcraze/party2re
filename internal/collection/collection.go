package collection

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/stagedata"
)

const (
	// DefaultTotalMonsters is the canonical completion threshold from legacy Party2 (_add_monster_book.cgi: my $complete = 180;).
	DefaultTotalMonsters = 180
	// DefaultTotalItems is the canonical completion threshold from legacy Party2 (collection.cgi: my $default_ites = 141;).
	DefaultTotalItems = 141
	// DefaultTotalWeapons is the canonical completion threshold from legacy Party2 (collection.cgi: $#weas = 71).
	DefaultTotalWeapons = 71
	// DefaultTotalArmors is the canonical completion threshold from legacy Party2 (collection.cgi: $#arms = 55).
	DefaultTotalArmors = 55
)

var (
	ErrInvalidCharacterID = errors.New("character ID cannot be empty")
	ErrInvalidMonsterID   = errors.New("monster ID cannot be empty")
	ErrInvalidItemID      = errors.New("item ID cannot be empty")
)

type MonsterBookEntry struct {
	CharacterID      string    `json:"character_id"`
	MonsterID        string    `json:"monster_id"`
	MonsterName      string    `json:"monster_name"`
	Habitat          string    `json:"habitat"`
	DefeatedCount    int       `json:"defeated_count"`
	FirstDefeatedAt  time.Time `json:"first_defeated_at"`
	LastDefeatedAt   time.Time `json:"last_defeated_at"`
	Icon             string    `json:"icon"`
	Strong           int       `json:"strong"`
	HP               int       `json:"hp"`
	MP               int       `json:"mp"`
	Attack           int       `json:"attack"`
	Defense          int       `json:"defense"`
	Agility          int       `json:"agility"`
	ExperienceReward int       `json:"exp_reward"`
	GoldReward       int       `json:"gold_reward"`
}

// DefeatedMonsterRecord contains combat and reward snapshot data for recording monster defeat.
type DefeatedMonsterRecord struct {
	MonsterID        string
	SpeciesID        string
	MonsterName      string
	Habitat          string
	Icon             string
	Strong           int
	HP               int
	MP               int
	Attack           int
	Defense          int
	Agility          int
	ExperienceReward int
	GoldReward       int
}

type ItemCollectionEntry struct {
	CharacterID  string    `json:"character_id"`
	ItemID       string    `json:"item_id"`
	ItemName     string    `json:"item_name"`
	Category     string    `json:"category"`
	DiscoveredAt time.Time `json:"discovered_at"`
}

type CompletionProgress struct {
	DiscoveredCount      int     `json:"discovered_count"`
	TotalCatalogCount    int     `json:"total_catalog_count"`
	CompletionPercentage float64 `json:"completion_percentage"`
	IsCompleted          bool    `json:"is_completed"`
}

type Repository interface {
	RecordMonsterDefeat(ctx context.Context, characterID string, record DefeatedMonsterRecord) error
	GetMonsterBook(ctx context.Context, characterID string) ([]MonsterBookEntry, error)
	GetMonsterBookCount(ctx context.Context, characterID string) (int, error)

	RecordItemDiscovered(ctx context.Context, characterID, itemID, itemName, category string) error
	GetItemCollection(ctx context.Context, characterID, category string) ([]ItemCollectionEntry, error)

	// MarkCompleted records 100% completion milestone for a collection kind (e.g. "monster_book", "item").
	// Returns true if this was the initial completion (rows affected == 1).
	MarkCompleted(ctx context.Context, characterID, kind string) (bool, error)
	IsCompleted(ctx context.Context, characterID, kind string) (bool, error)
}

type NewsPublisher interface {
	PublishNews(ctx context.Context, category, title, content, author string, publishedAt time.Time) error
}

type NewsPublisherFunc func(ctx context.Context, category, title, content, author string, publishedAt time.Time) error

func (f NewsPublisherFunc) PublishNews(ctx context.Context, category, title, content, author string, publishedAt time.Time) error {
	return f(ctx, category, title, content, author, publishedAt)
}

type CharacterRepository interface {
	FindByID(ctx context.Context, id string) (corecharacter.Character, error)
}

// LegendInductor defines permanent Hall of Fame induction contract (legend.cgi).
type LegendInductor interface {
	RecordLegend(ctx context.Context, category, characterID string) error
}

type LegendInductorFunc func(ctx context.Context, category, characterID string) error

func (f LegendInductorFunc) RecordLegend(ctx context.Context, category, characterID string) error { //lint:ignore production-deadcode tracked in #3413
	return f(ctx, category, characterID)
}

type Option func(*Service)

func WithNewsPublisher(pub NewsPublisher) Option {
	return func(s *Service) {
		s.newsPub = pub
	}
}

func WithCharacterRepository(repo CharacterRepository) Option {
	return func(s *Service) {
		s.charRepo = repo
	}
}

func WithLegendInductor(inductor LegendInductor) Option { //lint:ignore production-deadcode tracked in #3413
	return func(s *Service) {
		s.legend = inductor
	}
}

// WithMemoryRecorder records collection completions in the character's trajectory.
func WithMemoryRecorder(recorder corecharacter.MemoryRecorder) Option {
	return func(s *Service) {
		s.memories = recorder
	}
}

func WithTotalWeapons(n int) Option { //lint:ignore production-deadcode tracked in #3413
	return func(s *Service) {
		s.totalWeapons = n
	}
}

func WithTotalArmors(n int) Option { //lint:ignore production-deadcode tracked in #3413
	return func(s *Service) {
		s.totalArmors = n
	}
}

// WithItemDefinitionProvider sets the item catalog used when resolving held hand items.
func WithItemDefinitionProvider(provider item.DefinitionProvider) Option {
	return func(s *Service) {
		s.itemDefs = provider
	}
}

type Service struct {
	repo          Repository
	totalMonsters int
	totalItems    int
	totalWeapons  int
	totalArmors   int
	itemDefs      item.DefinitionProvider
	newsPub       NewsPublisher
	charRepo      CharacterRepository
	legend        LegendInductor
	memories      corecharacter.MemoryRecorder
	milestoneMu   sync.Mutex
}

func NewService(repo Repository, totalMonsters, totalItems int, opts ...Option) (*Service, error) {
	if repo == nil {
		return nil, errors.New("repository is required")
	}
	if totalMonsters <= 0 {
		totalMonsters = DefaultTotalMonsters
	}
	if totalItems <= 0 {
		totalItems = DefaultTotalItems
	}
	s := &Service{
		repo:          repo,
		totalMonsters: totalMonsters,
		totalItems:    totalItems,
		totalWeapons:  DefaultTotalWeapons,
		totalArmors:   DefaultTotalArmors,
	}
	for _, opt := range opts {
		opt(s)
	}
	if s.totalWeapons <= 0 {
		s.totalWeapons = DefaultTotalWeapons
	}
	if s.totalArmors <= 0 {
		s.totalArmors = DefaultTotalArmors
	}
	return s, nil
}

func (s *Service) SetLegendInductor(inductor LegendInductor) {
	s.legend = inductor
}

func (s *Service) RecordMonsterDefeat(ctx context.Context, characterID string, record DefeatedMonsterRecord) error {
	if characterID == "" {
		return ErrInvalidCharacterID
	}
	storageID := cmp.Or(stagedata.SpeciesIDFromIcon(record.Icon), record.SpeciesID, record.MonsterID)
	if storageID == "" {
		return ErrInvalidMonsterID
	}
	record.MonsterID = storageID
	if record.Strong == 0 && (record.HP > 0 || record.Attack > 0 || record.Defense > 0 || record.Agility > 0) {
		record.Strong = CalculateStrong(record.HP, record.MP, record.Attack, record.Defense, record.Agility)
	}
	if record.Icon == "" {
		record.Icon = deriveMonsterIcon(storageID)
	}
	if err := s.repo.RecordMonsterDefeat(ctx, characterID, record); err != nil {
		return err
	}
	return s.checkMonsterBookCompletion(ctx, characterID)
}

// CalculateStrong calculates combat strength metric matching legacy Perl CGI (party2/lib/_battle.cgi:1380-1383):
// int(mhp + mmp + at + df * 0.5 + ag)
func CalculateStrong(hp, mp, at, df, ag int) int {
	return int(float64(hp) + float64(mp) + float64(at) + float64(df)*0.5 + float64(ag))
}

func deriveMonsterIcon(monsterID string) string {
	if strings.HasPrefix(monsterID, "monster-") {
		return stagedata.DefaultMonsterIcon
	}
	if strings.HasPrefix(monsterID, "mon_") {
		return "mon/" + strings.TrimPrefix(monsterID, "mon_") + ".gif"
	}
	return monsterID
}

func (s *Service) GetMonsterBook(ctx context.Context, characterID string) ([]MonsterBookEntry, CompletionProgress, error) {
	if characterID == "" {
		return nil, CompletionProgress{}, ErrInvalidCharacterID
	}
	entries, err := s.repo.GetMonsterBook(ctx, characterID)
	if err != nil {
		return nil, CompletionProgress{}, err
	}
	discovered := len(entries)
	percentage := 0.0
	if s.totalMonsters > 0 {
		percentage = (float64(discovered) / float64(s.totalMonsters)) * 100.0
		if percentage > 100.0 {
			percentage = 100.0
		}
	}

	progress := CompletionProgress{
		DiscoveredCount:      discovered,
		TotalCatalogCount:    s.totalMonsters,
		CompletionPercentage: percentage,
		IsCompleted:          s.totalMonsters > 0 && discovered >= s.totalMonsters,
	}
	return entries, progress, nil
}

func normalizeCategory(cat string) string {
	switch strings.ToLower(strings.TrimSpace(cat)) {
	case "weapon", "main-hand":
		return "weapon"
	case "armor", "shield", "body":
		return "armor"
	default:
		return "item"
	}
}

func (s *Service) RecordItemDiscovered(ctx context.Context, characterID, itemID, itemName, category string) error {
	if characterID == "" {
		return ErrInvalidCharacterID
	}
	if itemID == "" {
		return ErrInvalidItemID
	}
	normCat := normalizeCategory(category)
	if err := s.repo.RecordItemDiscovered(ctx, characterID, itemID, itemName, normCat); err != nil {
		return err
	}
	switch normCat {
	case "weapon":
		return s.checkWeaponCollectionCompletion(ctx, characterID)
	case "armor":
		return s.checkArmorCollectionCompletion(ctx, characterID)
	default:
		return s.checkItemCollectionCompletion(ctx, characterID)
	}
}

func parseItemNumber(itemID string) (int, bool) {
	s := strings.ToLower(strings.TrimSpace(itemID))
	var numStr string
	switch {
	case strings.HasPrefix(s, "item-"):
		numStr = strings.TrimPrefix(s, "item-")
	case strings.HasPrefix(s, "ite-"):
		numStr = strings.TrimPrefix(s, "ite-")
	case strings.HasPrefix(s, "item_"):
		numStr = strings.TrimPrefix(s, "item_")
	case strings.HasPrefix(s, "i") && len(s) > 1 && s[1] >= '0' && s[1] <= '9':
		numStr = strings.TrimPrefix(s, "i")
	default:
		numStr = s
	}
	n, err := strconv.Atoi(numStr)
	if err != nil {
		return 0, false
	}
	return n, true
}

// IsBasicItem reports whether itemID belongs to the basic catalog (1..maxBasicItemNo).
// In legacy Party2 (lib/collection.cgi:45–49, 81–87), items up to No. 141 (DefaultTotalItems)
// count towards completion progress, completion marker, and Hall of Fame induction.
// Additional items (No. > 141) are viewable in the collection list, but do not count towards completion.
func IsBasicItem(itemID string, maxBasicItemNo int) bool {
	if maxBasicItemNo <= 0 {
		maxBasicItemNo = DefaultTotalItems
	}
	n, ok := parseItemNumber(itemID)
	if !ok {
		return true
	}
	return n >= 1 && n <= maxBasicItemNo
}

func sortByCatalogNumber(entries []ItemCollectionEntry) {
	slices.SortStableFunc(entries, func(a, b ItemCollectionEntry) int {
		_, aNumber, aErr := (item.Definition{ID: a.ItemID}).LegacyStorageKey()
		_, bNumber, bErr := (item.Definition{ID: b.ItemID}).LegacyStorageKey()
		if aErr != nil && bErr == nil {
			return 1
		}
		if aErr == nil && bErr != nil {
			return -1
		}
		return cmp.Compare(aNumber, bNumber)
	})
}

func (s *Service) GetItemCollection(ctx context.Context, characterID, category string) ([]ItemCollectionEntry, CompletionProgress, error) {
	if characterID == "" {
		return nil, CompletionProgress{}, ErrInvalidCharacterID
	}
	if strings.TrimSpace(category) == "" {
		category = "item"
	}
	entries, err := s.repo.GetItemCollection(ctx, characterID, category)
	if err != nil {
		return nil, CompletionProgress{}, err
	}

	seen := make(map[string]struct{}, len(entries))
	discoveredCount := 0
	for _, e := range entries {
		if _, exists := seen[e.ItemID]; exists {
			continue
		}
		seen[e.ItemID] = struct{}{}
		if strings.EqualFold(e.Category, "item") {
			if IsBasicItem(e.ItemID, DefaultTotalItems) {
				discoveredCount++
			}
		} else {
			discoveredCount++
		}
	}

	percentage := 0.0
	if s.totalItems > 0 {
		percentage = (float64(discoveredCount) / float64(s.totalItems)) * 100.0
		if percentage > 100.0 {
			percentage = 100.0
		}
	}

	progress := CompletionProgress{
		DiscoveredCount:      discoveredCount,
		TotalCatalogCount:    s.totalItems,
		CompletionPercentage: percentage,
		IsCompleted:          s.totalItems > 0 && discoveredCount >= s.totalItems,
	}
	sortByCatalogNumber(entries)
	return entries, progress, nil
}

func (s *Service) GetWeaponCollection(ctx context.Context, characterID string) ([]ItemCollectionEntry, CompletionProgress, error) {
	if characterID == "" {
		return nil, CompletionProgress{}, ErrInvalidCharacterID
	}
	entries, err := s.repo.GetItemCollection(ctx, characterID, "weapon")
	if err != nil {
		return nil, CompletionProgress{}, err
	}
	discovered := len(entries)
	percentage := 0.0
	if s.totalWeapons > 0 {
		percentage = (float64(discovered) / float64(s.totalWeapons)) * 100.0
		if percentage > 100.0 {
			percentage = 100.0
		}
	}

	progress := CompletionProgress{
		DiscoveredCount:      discovered,
		TotalCatalogCount:    s.totalWeapons,
		CompletionPercentage: percentage,
		IsCompleted:          s.totalWeapons > 0 && discovered >= s.totalWeapons,
	}
	sortByCatalogNumber(entries)
	return entries, progress, nil
}

func (s *Service) GetArmorCollection(ctx context.Context, characterID string) ([]ItemCollectionEntry, CompletionProgress, error) {
	if characterID == "" {
		return nil, CompletionProgress{}, ErrInvalidCharacterID
	}
	entries, err := s.repo.GetItemCollection(ctx, characterID, "armor")
	if err != nil {
		return nil, CompletionProgress{}, err
	}
	discovered := len(entries)
	percentage := 0.0
	if s.totalArmors > 0 {
		percentage = (float64(discovered) / float64(s.totalArmors)) * 100.0
		if percentage > 100.0 {
			percentage = 100.0
		}
	}

	progress := CompletionProgress{
		DiscoveredCount:      discovered,
		TotalCatalogCount:    s.totalArmors,
		CompletionPercentage: percentage,
		IsCompleted:          s.totalArmors > 0 && discovered >= s.totalArmors,
	}
	sortByCatalogNumber(entries)
	return entries, progress, nil
}

func (s *Service) resolveCharacterName(ctx context.Context, characterID string) string {
	if s.charRepo != nil {
		if c, err := s.charRepo.FindByID(ctx, characterID); err == nil && c.Name != "" {
			return c.Name
		}
	}
	return characterID
}
