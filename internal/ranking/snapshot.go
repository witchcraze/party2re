package ranking

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

type preparedSnapshot struct {
	snapshot RankingSnapshot
	data     any
}

func makePreparedSnapshot(rankingType RankingType, data any, totalCount int, now time.Time) (preparedSnapshot, error) {
	rawJSON, err := json.Marshal(data)
	if err != nil {
		return preparedSnapshot{}, fmt.Errorf("marshal ranking snapshot data: %w", err)
	}
	return preparedSnapshot{
		snapshot: RankingSnapshot{
			RankingType:  rankingType,
			SnapshotData: string(rawJSON),
			TotalCount:   totalCount,
			CalculatedAt: now,
			UpdatedAt:    now,
		},
		data: data,
	}, nil
}

func (s *Service) buildPairSnapshots(ctx context.Context, pair pairedBoardDef, now time.Time) ([]preparedSnapshot, error) {
	leaders, dependent, err := s.loadPairedBoards(ctx, pair.leaderQuery, pair.dependentQuery)
	if err != nil {
		return nil, fmt.Errorf("calculate ranking snapshot pair (%s, %s): %w", pair.leaderType, pair.dependentType, err)
	}
	leaderSnap, err := makePreparedSnapshot(pair.leaderType, leaders, len(leaders), now)
	if err != nil {
		return nil, err
	}
	dependentSnap, err := makePreparedSnapshot(pair.dependentType, dependent, len(dependent), now)
	if err != nil {
		return nil, err
	}
	return []preparedSnapshot{leaderSnap, dependentSnap}, nil
}

func (s *Service) buildStandaloneSnapshot(ctx context.Context, rankingType RankingType, now time.Time) (preparedSnapshot, error) {
	switch rankingType {
	case RankingTypeJobPopularity:
		return prepareList(ctx, rankingType, now, s.repo.GetJobPopularityRanking)
	case RankingTypePlayerList:
		return prepareList(ctx, rankingType, now, s.repo.GetPlayerList)
	}
	query, ok := s.standaloneBoardQuery(rankingType)
	if !ok {
		return preparedSnapshot{}, fmt.Errorf("calculate ranking snapshot %s: %w", rankingType, ErrInvalidRankingType)
	}
	return prepareList(ctx, rankingType, now, func(ctx context.Context) ([]CharacterRankingEntry, error) {
		return query(ctx, boardSize)
	})
}

func prepareList[T any](ctx context.Context, rankingType RankingType, now time.Time, load func(context.Context) ([]T, error)) (preparedSnapshot, error) {
	entries, err := load(ctx)
	if err != nil {
		return preparedSnapshot{}, fmt.Errorf("calculate ranking snapshot %s: %w", rankingType, err)
	}
	if entries == nil {
		entries = []T{}
	}
	return makePreparedSnapshot(rankingType, entries, len(entries), now)
}

func (s *Service) refreshBatch(ctx context.Context, build func(ctx context.Context, now time.Time) ([]preparedSnapshot, error)) error {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()

	now := s.nowFunc().UTC()
	var prepared []preparedSnapshot
	if err := s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		var err error
		prepared, err = build(txCtx, now)
		if err != nil {
			return err
		}
		for _, item := range prepared {
			if err := s.repo.SaveSnapshot(txCtx, item.snapshot); err != nil {
				return fmt.Errorf("save ranking snapshot %s: %w", item.snapshot.RankingType, err)
			}
		}
		return nil
	}); err != nil {
		return err
	}

	byType := make(map[RankingType]preparedSnapshot, len(prepared))
	for _, item := range prepared {
		byType[item.snapshot.RankingType] = item
	}
	for _, pair := range exclusionPairs {
		leader, okL := byType[pair.leaderType]
		dep, okD := byType[pair.dependentType]
		if okL && okD {
			s.publishPairSnapshots(ctx, pair, leader, dep)
			delete(byType, pair.leaderType)
			delete(byType, pair.dependentType)
		}
	}
	for _, item := range prepared {
		if remaining, ok := byType[item.snapshot.RankingType]; ok {
			s.publishSingleSnapshot(ctx, remaining.snapshot, remaining.data)
		}
	}
	return nil
}

// RefreshSnapshot calculates and persists a snapshot for the specified ranking type.
// Refreshing either board of a paired leaderboard publishes the whole pair atomically.
func (s *Service) RefreshSnapshot(ctx context.Context, rankingType RankingType) error {
	rankingType = NormalizeRankingType(rankingType)
	if rankingType == RankingTypeWeeklyJobChange {
		return nil // Weekly rotation is the only writer of the finalized weekly snapshot.
	}
	if !IsValidRankingType(rankingType) {
		return fmt.Errorf("calculate ranking snapshot %s: %w", rankingType, ErrInvalidRankingType)
	}

	if pair, ok := s.pairedBoardFor(rankingType); ok {
		return s.refreshBatch(ctx, func(txCtx context.Context, now time.Time) ([]preparedSnapshot, error) {
			return s.buildPairSnapshots(txCtx, pair, now)
		})
	}
	return s.refreshBatch(ctx, func(txCtx context.Context, now time.Time) ([]preparedSnapshot, error) {
		item, err := s.buildStandaloneSnapshot(txCtx, rankingType, now)
		if err != nil {
			return nil, err
		}
		return []preparedSnapshot{item}, nil
	})
}

var dailyRefreshTypes = []RankingType{
	RankingTypePvPVictory,
	RankingTypeJobPopularity,
	RankingTypeHelper,
	RankingTypeCasinoWins,
	RankingTypeAlchemy,
	RankingTypeMonsterKills,
	RankingTypeMaoCount,
	RankingTypeHeroCount,
	RankingTypePlayerList,
}

var standaloneDailyRefreshTypes = []RankingType{
	RankingTypeJobPopularity,
	RankingTypeHelper,
	RankingTypeCasinoWins,
	RankingTypeAlchemy,
	RankingTypePlayerList,
}

// RefreshAllSnapshots recalculates and updates snapshots for all daily-published ranking types.
func (s *Service) RefreshAllSnapshots(ctx context.Context) error {
	return s.refreshBatch(ctx, func(txCtx context.Context, now time.Time) ([]preparedSnapshot, error) {
		prepared := make([]preparedSnapshot, 0, len(dailyRefreshTypes))
		for _, pair := range s.pairedBoardDefs() {
			items, err := s.buildPairSnapshots(txCtx, pair, now)
			if err != nil {
				return nil, err
			}
			prepared = append(prepared, items...)
		}
		for _, t := range standaloneDailyRefreshTypes {
			item, err := s.buildStandaloneSnapshot(txCtx, t, now)
			if err != nil {
				return nil, err
			}
			prepared = append(prepared, item)
		}
		return prepared, nil
	})
}

// GetSnapshot retrieves the raw persistent snapshot from the database repository.
func (s *Service) GetSnapshot(ctx context.Context, rankingType RankingType) (RankingSnapshot, error) {
	if !IsValidRankingType(rankingType) {
		return RankingSnapshot{}, ErrInvalidRankingType
	}
	return s.repo.GetSnapshot(ctx, rankingType)
}

// GetAllSnapshots retrieves all raw persistent snapshots from the database repository.
func (s *Service) GetAllSnapshots(ctx context.Context) (map[RankingType]RankingSnapshot, error) {
	return s.repo.GetAllSnapshots(ctx)
}

type loadedSnapshot struct {
	data         any
	total        int
	calculatedAt time.Time
}

func decodePairSnapshot(pair boardPairSpec, sp SnapshotPair) (pairCacheData, time.Time, error) {
	if sp.Leader.SnapshotData == "" {
		return pairCacheData{}, time.Time{}, fmt.Errorf("decode ranking snapshot %s: empty snapshot_data", pair.leaderType)
	}
	if sp.Dependent.SnapshotData == "" {
		return pairCacheData{}, time.Time{}, fmt.Errorf("decode ranking snapshot %s: empty snapshot_data", pair.dependentType)
	}
	leaderRaw, err := unmarshalSnapshotData(pair.leaderType, sp.Leader.SnapshotData)
	if err != nil {
		return pairCacheData{}, time.Time{}, fmt.Errorf("decode ranking snapshot %s: %w", pair.leaderType, err)
	}
	depRaw, err := unmarshalSnapshotData(pair.dependentType, sp.Dependent.SnapshotData)
	if err != nil {
		return pairCacheData{}, time.Time{}, fmt.Errorf("decode ranking snapshot %s: %w", pair.dependentType, err)
	}
	leaderList, ok := leaderRaw.([]CharacterRankingEntry)
	if !ok {
		return pairCacheData{}, time.Time{}, fmt.Errorf("unexpected snapshot data type %T for %s", leaderRaw, pair.leaderType)
	}
	depList, ok := depRaw.([]CharacterRankingEntry)
	if !ok {
		return pairCacheData{}, time.Time{}, fmt.Errorf("unexpected snapshot data type %T for %s", depRaw, pair.dependentType)
	}
	return pairCacheData{
		leader:         leaderList,
		leaderTotal:    sp.Leader.TotalCount,
		leaderCalc:     sp.Leader.CalculatedAt,
		dependent:      depList,
		dependentTotal: sp.Dependent.TotalCount,
		dependentCalc:  sp.Dependent.CalculatedAt,
	}, laterTime(sp.Leader.CalculatedAt, sp.Dependent.CalculatedAt), nil
}

func extractPairBoard(data pairCacheData, pair boardPairSpec, t RankingType) (any, int, time.Time) {
	if t == pair.leaderType {
		return data.leader, data.leaderTotal, data.leaderCalc
	}
	return data.dependent, data.dependentTotal, data.dependentCalc
}

func (s *Service) getPairFromCache(ctx context.Context, leaderType, dependentType RankingType) (SnapshotPair, string, bool, error) {
	if rc, ok := s.valkeyCache.(SnapshotRepairCache); ok {
		return rc.GetPairWithRaw(ctx, leaderType, dependentType)
	}
	sp, found, err := s.valkeyCache.GetPair(ctx, leaderType, dependentType)
	return sp, "", found, err
}

func (s *Service) backfillPairToCache(ctx context.Context, pair SnapshotPair, failedRaw string) (bool, error) {
	if failedRaw != "" {
		if rc, ok := s.valkeyCache.(SnapshotRepairCache); ok {
			return rc.SetPairIfUnchanged(ctx, pair, s.cacheTTL, failedRaw)
		}
	}
	return s.valkeyCache.SetPair(ctx, pair, s.cacheTTL, CacheWriteBackfill)
}

func (s *Service) getSingleFromCache(ctx context.Context, rankingType RankingType) (RankingSnapshot, string, bool, error) {
	if rc, ok := s.valkeyCache.(SnapshotRepairCache); ok {
		return rc.GetWithRaw(ctx, rankingType)
	}
	snap, found, err := s.valkeyCache.Get(ctx, rankingType)
	return snap, "", found, err
}

func (s *Service) backfillSingleToCache(ctx context.Context, rankingType RankingType, snap RankingSnapshot, failedRaw string) (bool, error) {
	if failedRaw != "" {
		if rc, ok := s.valkeyCache.(SnapshotRepairCache); ok {
			return rc.SetIfUnchanged(ctx, rankingType, snap, s.cacheTTL, failedRaw)
		}
	}
	return s.valkeyCache.Set(ctx, rankingType, snap, s.cacheTTL, CacheWriteBackfill)
}
