package ranking

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

// publishedBoard is one decoded snapshot, held in this process until the next publication.
// It relies on one server process (#4837). A Valkey copy of the player list read slower than
// MariaDB, because decoding the list costs more than fetching it.
type publishedBoard struct {
	data         any
	total        int
	calculatedAt time.Time
}

// TransactionProvider defines ambient transaction runner contract.
type TransactionProvider interface {
	RunInTx(ctx context.Context, fn func(ctx context.Context) error) error
}

// Service provides high-level ranking and leaderboard operations.
type Service struct {
	repo       Repository
	sf         group
	nowFunc    func() time.Time
	refreshMu  sync.Mutex
	txProvider TransactionProvider

	mu        sync.RWMutex
	published map[RankingType]publishedBoard
	// generation changes with every publication, so a slower read cannot store what it replaced.
	generation uint64
}

// ServiceOption configures optional parameters for Service.
type ServiceOption func(*Service)

// WithTransactionProvider configures a transaction provider for atomic ranking operations.
func WithTransactionProvider(txProvider TransactionProvider) ServiceOption {
	return func(s *Service) {
		s.txProvider = txProvider
	}
}

// ErrMissingDependency rejects a service built without one of its dependencies.
var ErrMissingDependency = errors.New("ranking dependency is missing")

// NewService creates a new ranking Service instance.
func NewService(repo Repository, opts ...ServiceOption) (*Service, error) {
	s := &Service{
		repo:      repo,
		nowFunc:   func() time.Time { return time.Now().UTC() },
		published: make(map[RankingType]publishedBoard),
	}
	for _, opt := range opts {
		opt(s)
	}
	if s.repo == nil || s.txProvider == nil {
		return nil, ErrMissingDependency
	}
	return s, nil
}

// GetRankingByType retrieves the published ranking for a dynamic type string.
func (s *Service) GetRankingByType(ctx context.Context, rankingType RankingType, limit, offset int) (any, error) {
	switch NormalizeRankingType(rankingType) {
	case RankingTypePvPVictory:
		return s.GetPvPVictoryRanking(ctx, limit, offset)
	case RankingTypeJobPopularity:
		return s.GetJobPopularityRanking(ctx)
	case RankingTypeHelper:
		return s.GetHelperRanking(ctx, limit, offset)
	case RankingTypeCasinoWins:
		return s.GetCasinoWinsRanking(ctx, limit, offset)
	case RankingTypeAlchemy:
		return s.GetAlchemyRanking(ctx, limit, offset)
	case RankingTypeWeeklyJobChange:
		return s.GetWeeklyJobChangeRanking(ctx, limit, offset)
	case RankingTypeMonsterKills:
		return s.GetMonsterKillsRanking(ctx, limit, offset)
	case RankingTypeMaoCount:
		return s.GetMaoCountRanking(ctx, limit, offset)
	case RankingTypeHeroCount:
		return s.GetHeroCountRanking(ctx, limit, offset)
	default:
		return nil, ErrInvalidRankingType
	}
}

func unmarshalSnapshotData(t RankingType, raw string) (any, error) {
	switch t {
	case RankingTypeJobPopularity:
		return unmarshalList[JobPopularityEntry](raw)
	case RankingTypePlayerList:
		return unmarshalList[PlayerListEntry](raw)
	default:
		return unmarshalList[CharacterRankingEntry](raw)
	}
}

func unmarshalList[T any](raw string) (any, error) {
	var list []T
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil, err
	}
	return list, nil
}

// publish replaces the held boards after their transaction has committed.
func (s *Service) publish(items ...preparedSnapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.generation++
	for _, item := range items {
		s.published[item.snapshot.RankingType] = publishedBoard{
			data:         item.data,
			total:        item.snapshot.TotalCount,
			calculatedAt: item.snapshot.CalculatedAt,
		}
	}
}

// forgetPublished makes the next reads load from SQL. A failed publication may still have
// committed, and nothing else would replace the held boards until the next one.
func (s *Service) forgetPublished() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.generation++
	clear(s.published)
}

func (s *Service) held(t RankingType) (publishedBoard, uint64, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	board, ok := s.published[t]
	return board, s.generation, ok
}

func (s *Service) loadPublished(ctx context.Context, t RankingType) (publishedBoard, error) {
	if board, _, ok := s.held(t); ok {
		return board, nil
	}
	res, err := s.sf.Do(ctx, string(t), func(loadCtx context.Context) (any, error) {
		board, before, ok := s.held(t)
		if ok {
			return board, nil
		}
		snap, err := s.repo.GetSnapshot(loadCtx, t)
		if err != nil {
			return nil, err
		}
		data, err := unmarshalSnapshotData(t, snap.SnapshotData)
		if err != nil {
			return nil, fmt.Errorf("decode ranking snapshot %s: %w", t, err)
		}
		board = publishedBoard{data: data, total: snap.TotalCount, calculatedAt: snap.CalculatedAt}

		s.mu.Lock()
		defer s.mu.Unlock()
		if s.generation == before {
			s.published[t] = board
		} else if newer, ok := s.published[t]; ok {
			board = newer
		}
		return board, nil
	})
	if err != nil {
		return publishedBoard{}, err
	}
	board, ok := res.(publishedBoard)
	if !ok {
		return publishedBoard{}, fmt.Errorf("unexpected loaded snapshot result %T for %s", res, t)
	}
	return board, nil
}

// snapshotPage pages a published list; it is empty before the first publication.
func snapshotPage[T any](ctx context.Context, s *Service, t RankingType, limit, offset int) (RankingPage[T], error) {
	return arrangedSnapshotPage(ctx, s, t, limit, offset, paginateSlice[T])
}

// arrangedSnapshotPage returns the page arrange takes from the published list, which it must not change.
func arrangedSnapshotPage[T any](ctx context.Context, s *Service, t RankingType, limit, offset int, arrange func(list []T, limit, offset int) []T) (RankingPage[T], error) {
	limit, offset = NormalizePagination(limit, offset)
	page := RankingPage[T]{
		RankingType: t,
		Entries:     []T{},
		Limit:       limit,
		Offset:      offset,
	}
	board, err := s.loadPublished(ctx, t)
	if err != nil {
		if errors.Is(err, ErrSnapshotNotFound) {
			return page, nil
		}
		return RankingPage[T]{}, err
	}
	list, ok := board.data.([]T)
	if !ok {
		return RankingPage[T]{}, fmt.Errorf("unexpected snapshot data type %T for %s", board.data, t)
	}
	page.Entries, page.Total, page.CalculatedAt, page.IsSnapshot = arrange(list, limit, offset), board.total, board.calculatedAt, true
	return page, nil
}

func paginateSlice[T any](items []T, limit, offset int) []T {
	if offset >= len(items) {
		return []T{}
	}
	end := offset + limit
	if end > len(items) {
		end = len(items)
	}
	return items[offset:end]
}
