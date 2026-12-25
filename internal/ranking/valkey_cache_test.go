package ranking_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/ranking"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
	"github.com/witchcraze/party2re/internal/valkey"
)

type mockSnapshotCache struct {
	mu      sync.Mutex
	data    map[ranking.RankingType]ranking.RankingSnapshot
	pairs   map[string]ranking.SnapshotPair
	getErr  error
	setErr  error
	nowFunc func() time.Time
	expiry  map[string]time.Time
}

func newMockSnapshotCache() *mockSnapshotCache {
	return &mockSnapshotCache{
		data:   make(map[ranking.RankingType]ranking.RankingSnapshot),
		pairs:  make(map[string]ranking.SnapshotPair),
		expiry: make(map[string]time.Time),
	}
}

func mockPairKey(leader, dependent ranking.RankingType) string {
	return string(leader) + ":" + string(dependent)
}

func mockPairFor(t ranking.RankingType) (ranking.RankingType, ranking.RankingType, bool) {
	switch t {
	case ranking.RankingTypePvPVictory, ranking.RankingTypeMonsterKills:
		return ranking.RankingTypePvPVictory, ranking.RankingTypeMonsterKills, true
	case ranking.RankingTypeMaoCount, ranking.RankingTypeHeroCount:
		return ranking.RankingTypeMaoCount, ranking.RankingTypeHeroCount, true
	default:
		return "", "", false
	}
}

func isValidSnapshotJSON(raw string) bool {
	if raw == "" {
		return false
	}
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return false
	}
	arr, ok := v.([]any)
	if !ok {
		return false
	}
	if len(arr) > 0 {
		_, ok = arr[0].(map[string]any)
		return ok
	}
	return true
}

func (m *mockSnapshotCache) isExpiredLocked(key string) bool {
	if m.nowFunc == nil {
		return false
	}
	exp, ok := m.expiry[key]
	if !ok {
		return false
	}
	return !exp.After(m.nowFunc())
}

func (m *mockSnapshotCache) setExpiryLocked(key string, ttl time.Duration) {
	if m.nowFunc != nil && ttl > 0 {
		m.expiry[key] = m.nowFunc().Add(ttl)
	}
}

func marshalMockRaw(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

func (m *mockSnapshotCache) GetWithRaw(ctx context.Context, rankingType ranking.RankingType) (ranking.RankingSnapshot, string, bool, error) {
	if l, d, ok := mockPairFor(rankingType); ok {
		sp, raw, found, err := m.GetPairWithRaw(ctx, l, d)
		if err != nil || !found {
			return ranking.RankingSnapshot{}, raw, false, err
		}
		if rankingType == l {
			return sp.Leader, raw, true, nil
		}
		return sp.Dependent, raw, true, nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.getErr != nil {
		return ranking.RankingSnapshot{}, "", false, m.getErr
	}
	key := string(rankingType)
	if m.isExpiredLocked(key) {
		delete(m.data, rankingType)
		delete(m.expiry, key)
		return ranking.RankingSnapshot{}, "", false, nil
	}
	snap, ok := m.data[rankingType]
	if !ok {
		return ranking.RankingSnapshot{}, "", false, nil
	}
	return snap, marshalMockRaw(snap), true, nil
}

func (m *mockSnapshotCache) Get(ctx context.Context, rankingType ranking.RankingType) (ranking.RankingSnapshot, bool, error) {
	snap, _, found, err := m.GetWithRaw(ctx, rankingType)
	return snap, found, err
}

func shouldOverwriteMock(mode ranking.CacheWriteMode, existingValid bool, existingTS, newTS time.Time) bool {
	if !existingValid {
		return true
	}
	if mode == ranking.CacheWriteBackfill {
		return newTS.After(existingTS)
	}
	return !newTS.Before(existingTS)
}

func (m *mockSnapshotCache) setSingle(ctx context.Context, rankingType ranking.RankingType, snapshot ranking.RankingSnapshot, ttl time.Duration, mode ranking.CacheWriteMode, expectedRaw string) (bool, error) {
	if _, _, ok := mockPairFor(rankingType); ok {
		return false, fmt.Errorf("paired ranking %s must be cached via SetPair", rankingType)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.setErr != nil {
		return false, m.setErr
	}
	if ttl <= 0 {
		return false, nil
	}
	key := string(rankingType)
	if m.isExpiredLocked(key) {
		delete(m.data, rankingType)
		delete(m.expiry, key)
	}
	existing, ok := m.data[rankingType]
	if ok && mode == ranking.CacheWriteBackfill && expectedRaw != "" && marshalMockRaw(existing) == expectedRaw {
		m.data[rankingType] = snapshot
		m.setExpiryLocked(key, ttl)
		return true, nil
	}
	valid := ok && isValidSnapshotJSON(existing.SnapshotData)
	if !shouldOverwriteMock(mode, valid, existing.CalculatedAt, snapshot.CalculatedAt) {
		return false, nil
	}
	m.data[rankingType] = snapshot
	m.setExpiryLocked(key, ttl)
	return true, nil
}

func (m *mockSnapshotCache) Set(ctx context.Context, rankingType ranking.RankingType, snapshot ranking.RankingSnapshot, ttl time.Duration, mode ranking.CacheWriteMode) (bool, error) {
	return m.setSingle(ctx, rankingType, snapshot, ttl, mode, "")
}

func (m *mockSnapshotCache) SetIfUnchanged(ctx context.Context, rankingType ranking.RankingType, snapshot ranking.RankingSnapshot, ttl time.Duration, expectedRaw string) (bool, error) {
	return m.setSingle(ctx, rankingType, snapshot, ttl, ranking.CacheWriteBackfill, expectedRaw)
}

func (m *mockSnapshotCache) GetPairWithRaw(ctx context.Context, leaderType, dependentType ranking.RankingType) (ranking.SnapshotPair, string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.getErr != nil {
		return ranking.SnapshotPair{}, "", false, m.getErr
	}
	pk := mockPairKey(leaderType, dependentType)
	if m.isExpiredLocked("pair:" + pk) {
		delete(m.pairs, pk)
		delete(m.expiry, "pair:"+pk)
		return ranking.SnapshotPair{}, "", false, nil
	}
	sp, ok := m.pairs[pk]
	if !ok {
		return ranking.SnapshotPair{}, "", false, nil
	}
	return sp, marshalMockRaw(sp), true, nil
}

func (m *mockSnapshotCache) GetPair(ctx context.Context, leaderType, dependentType ranking.RankingType) (ranking.SnapshotPair, bool, error) {
	sp, _, found, err := m.GetPairWithRaw(ctx, leaderType, dependentType)
	return sp, found, err
}

func (m *mockSnapshotCache) setPair(ctx context.Context, pair ranking.SnapshotPair, ttl time.Duration, mode ranking.CacheWriteMode, expectedRaw string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.setErr != nil {
		return false, m.setErr
	}
	if ttl <= 0 {
		return false, nil
	}
	pk := mockPairKey(pair.Leader.RankingType, pair.Dependent.RankingType)
	expKey := "pair:" + pk
	if m.isExpiredLocked(expKey) {
		delete(m.pairs, pk)
		delete(m.expiry, expKey)
	}
	existing, ok := m.pairs[pk]
	if ok && mode == ranking.CacheWriteBackfill && expectedRaw != "" && marshalMockRaw(existing) == expectedRaw {
		m.pairs[pk] = pair
		m.setExpiryLocked(expKey, ttl)
		return true, nil
	}
	valid := ok && isValidSnapshotJSON(existing.Leader.SnapshotData) && isValidSnapshotJSON(existing.Dependent.SnapshotData)
	existingTS := existing.Leader.CalculatedAt
	if existing.Dependent.CalculatedAt.After(existingTS) {
		existingTS = existing.Dependent.CalculatedAt
	}
	newTS := pair.Leader.CalculatedAt
	if pair.Dependent.CalculatedAt.After(newTS) {
		newTS = pair.Dependent.CalculatedAt
	}
	if !shouldOverwriteMock(mode, valid, existingTS, newTS) {
		return false, nil
	}
	m.pairs[pk] = pair
	m.setExpiryLocked(expKey, ttl)
	return true, nil
}

func (m *mockSnapshotCache) SetPair(ctx context.Context, pair ranking.SnapshotPair, ttl time.Duration, mode ranking.CacheWriteMode) (bool, error) {
	return m.setPair(ctx, pair, ttl, mode, "")
}

func (m *mockSnapshotCache) SetPairIfUnchanged(ctx context.Context, pair ranking.SnapshotPair, ttl time.Duration, expectedRaw string) (bool, error) {
	return m.setPair(ctx, pair, ttl, ranking.CacheWriteBackfill, expectedRaw)
}

func (m *mockSnapshotCache) Delete(ctx context.Context, rankingType ranking.RankingType) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if l, d, ok := mockPairFor(rankingType); ok {
		pk := mockPairKey(l, d)
		delete(m.pairs, pk)
		delete(m.expiry, "pair:"+pk)
		return nil
	}
	delete(m.data, rankingType)
	delete(m.expiry, string(rankingType))
	return nil
}

func TestService_ValkeyCache_HitAndInvalidation(t *testing.T) {
	ctx := context.Background()
	repo := newMockRepo()
	repo.pvpRankings = []ranking.CharacterRankingEntry{
		{Rank: 1, CharacterID: "char-0", CharacterName: "Leader", Score: 200},
	}
	repo.monsterKillsRankings = []ranking.CharacterRankingEntry{
		{Rank: 1, CharacterID: "char-1", CharacterName: "Alice", Score: 100},
	}

	mockCache := newMockSnapshotCache()
	fixedTime := time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC)
	svc, err := ranking.NewService(
		repo,
		ranking.WithSnapshotCache(mockCache),
		ranking.WithNowFunc(func() time.Time { return fixedTime }),
		ranking.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	// 1. Refresh snapshot -> should save to repo and mockCache
	if err := svc.RefreshSnapshot(ctx, ranking.RankingTypeMonsterKills); err != nil {
		t.Fatalf("RefreshSnapshot: %v", err)
	}

	snap, found, err := mockCache.Get(ctx, ranking.RankingTypeMonsterKills)
	if err != nil || !found {
		t.Fatalf("expected snapshot in cache, found=%v, err=%v", found, err)
	}
	if snap.TotalCount != 1 {
		t.Errorf("expected total count 1 in cached snapshot, got %d", snap.TotalCount)
	}

	// 2. Query returns published snapshot from cache
	page, err := svc.GetMonsterKillsRanking(ctx, 10, 0)
	if err != nil {
		t.Fatalf("GetMonsterKillsRanking: %v", err)
	}
	if !page.IsSnapshot {
		t.Errorf("expected IsSnapshot = true")
	}
	if len(page.Entries) != 1 || page.Entries[0].CharacterName != "Alice" {
		t.Errorf("unexpected page entries: %+v", page.Entries)
	}

	// 3. Delete from cache removes the pair entry
	_ = mockCache.Delete(ctx, ranking.RankingTypeMonsterKills)
	_, found, _ = mockCache.Get(ctx, ranking.RankingTypeMonsterKills)
	if found {
		t.Errorf("expected cache entry to be deleted")
	}
	_, foundLeader, _ := mockCache.Get(ctx, ranking.RankingTypePvPVictory)
	if foundLeader {
		t.Errorf("expected paired leader cache entry to be deleted together")
	}
}

type countingRankingRepository struct {
	mockRankingRepository
	getSnapshotCalls int64
}

func (c *countingRankingRepository) GetSnapshot(ctx context.Context, rankingType ranking.RankingType) (ranking.RankingSnapshot, error) {
	atomic.AddInt64(&c.getSnapshotCalls, 1)
	time.Sleep(10 * time.Millisecond) // simulate db query delay
	return c.mockRankingRepository.GetSnapshot(ctx, rankingType)
}

func (c *countingRankingRepository) GetAllSnapshots(ctx context.Context) (map[ranking.RankingType]ranking.RankingSnapshot, error) {
	atomic.AddInt64(&c.getSnapshotCalls, 1)
	time.Sleep(10 * time.Millisecond) // simulate db query delay
	return c.mockRankingRepository.GetAllSnapshots(ctx)
}

func TestService_Singleflight_PreventsCacheStampede(t *testing.T) {
	ctx := context.Background()
	countingRepo := &countingRankingRepository{
		mockRankingRepository: *newMockRepo(),
	}
	mockCache := newMockSnapshotCache()
	fixedTime := time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC)
	svc, err := ranking.NewService(
		countingRepo,
		ranking.WithSnapshotCache(mockCache),
		ranking.WithNowFunc(func() time.Time { return fixedTime }),
		ranking.WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}

	// Save snapshots directly in DB repo (not in cache)
	if err := countingRepo.SaveSnapshot(ctx, ranking.RankingSnapshot{
		RankingType:  ranking.RankingTypePvPVictory,
		SnapshotData: `[{"rank":1,"character_id":"char-0","character_name":"Leader","level":60,"score":200}]`,
		TotalCount:   1,
		CalculatedAt: fixedTime,
		UpdatedAt:    fixedTime,
	}); err != nil {
		t.Fatalf("SaveSnapshot leader: %v", err)
	}
	if err := countingRepo.SaveSnapshot(ctx, ranking.RankingSnapshot{
		RankingType:  ranking.RankingTypeMonsterKills,
		SnapshotData: `[{"rank":1,"character_id":"char-1","character_name":"Alice","level":50,"score":100}]`,
		TotalCount:   1,
		CalculatedAt: fixedTime,
		UpdatedAt:    fixedTime,
	}); err != nil {
		t.Fatalf("SaveSnapshot dependent: %v", err)
	}

	// Launch 25 concurrent queries across both boards of the pair on cache miss
	const concurrency = 25
	var wg sync.WaitGroup
	errCh := make(chan error, concurrency)

	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if idx%2 == 0 {
				page, err := svc.GetMonsterKillsRanking(ctx, 10, 0)
				if err != nil {
					errCh <- err
					return
				}
				if len(page.Entries) != 1 || page.Entries[0].CharacterName != "Alice" {
					errCh <- fmt.Errorf("unexpected monster_kills entry: %+v", page.Entries)
				}
				return
			}
			page, err := svc.GetPvPVictoryRanking(ctx, 10, 0)
			if err != nil {
				errCh <- err
				return
			}
			if len(page.Entries) != 1 || page.Entries[0].CharacterName != "Leader" {
				errCh <- fmt.Errorf("unexpected pvp_victory entry: %+v", page.Entries)
			}
		}(i)
	}

	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Errorf("concurrent query error: %v", err)
	}

	calls := atomic.LoadInt64(&countingRepo.getSnapshotCalls)
	if calls > 2 {
		t.Errorf("expected singleflight to coalesce DB calls (<= 2 calls), got %d calls for %d concurrent requests", calls, concurrency)
	}
}

func TestValkeySnapshotCache_RealOrNop(t *testing.T) {
	// This probe also runs without an address and skips unreachable servers.
	client, err := valkey.NewClientWithConfig(valkey.ConfigFromEnvironment())
	if err != nil {
		t.Skip("Valkey is not reachable")
	}
	defer client.Close()

	ctx := context.Background()
	cache := ranking.NewValkeySnapshotCache(client)
	_ = cache.Delete(ctx, ranking.RankingTypeHelper)
	_ = cache.Delete(ctx, ranking.RankingTypePvPVictory)
	defer func() {
		_ = cache.Delete(ctx, ranking.RankingTypeHelper)
		_ = cache.Delete(ctx, ranking.RankingTypePvPVictory)
	}()

	t1 := time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Minute)

	// 1. Standalone Set / Get / Backfill / Delete
	singleV1 := ranking.RankingSnapshot{
		RankingType:  ranking.RankingTypeHelper,
		SnapshotData: `[{"rank":1,"character_id":"char-1","character_name":"Alice","level":50}]`,
		TotalCount:   1,
		CalculatedAt: t1,
		UpdatedAt:    t1,
	}
	singleV2 := ranking.RankingSnapshot{
		RankingType:  ranking.RankingTypeHelper,
		SnapshotData: `[{"rank":1,"character_id":"char-2","character_name":"Bob","level":60}]`,
		TotalCount:   1,
		CalculatedAt: t2,
		UpdatedAt:    t2,
	}

	if written, err := cache.Set(ctx, ranking.RankingTypeHelper, singleV2, 5*time.Second, ranking.CacheWriteRefresh); err != nil || !written {
		t.Fatalf("Set singleV2: written=%v err=%v", written, err)
	}
	// Stale backfill must not overwrite newer entry.
	if written, err := cache.Set(ctx, ranking.RankingTypeHelper, singleV1, 5*time.Second, ranking.CacheWriteBackfill); err != nil || written {
		t.Fatalf("expected stale single backfill to be rejected, written=%v err=%v", written, err)
	}
	// Equal-timestamp backfill must not overwrite existing valid entry.
	if written, err := cache.Set(ctx, ranking.RankingTypeHelper, singleV2, 5*time.Second, ranking.CacheWriteBackfill); err != nil || written {
		t.Fatalf("expected equal-ts single backfill to be rejected, written=%v err=%v", written, err)
	}

	got, found, err := cache.Get(ctx, ranking.RankingTypeHelper)
	if err != nil || !found || got.SnapshotData != singleV2.SnapshotData {
		t.Fatalf("Get single failed: found=%v err=%v got=%+v", found, err, got)
	}
	if err := cache.Delete(ctx, ranking.RankingTypeHelper); err != nil {
		t.Fatalf("Delete single: %v", err)
	}

	// 2. Paired SetPair / GetPair / Backfill / Corrupt repair / Delete
	pairV1 := ranking.SnapshotPair{
		Leader: ranking.RankingSnapshot{
			RankingType:  ranking.RankingTypePvPVictory,
			SnapshotData: `[{"rank":1,"character_id":"a","score":10}]`,
			TotalCount:   1,
			CalculatedAt: t1,
			UpdatedAt:    t1,
		},
		Dependent: ranking.RankingSnapshot{
			RankingType:  ranking.RankingTypeMonsterKills,
			SnapshotData: `[{"rank":1,"character_id":"b","score":5}]`,
			TotalCount:   1,
			CalculatedAt: t1,
			UpdatedAt:    t1,
		},
	}
	pairV2 := ranking.SnapshotPair{
		Leader: ranking.RankingSnapshot{
			RankingType:  ranking.RankingTypePvPVictory,
			SnapshotData: `[{"rank":1,"character_id":"b","score":20}]`,
			TotalCount:   1,
			CalculatedAt: t2,
			UpdatedAt:    t2,
		},
		Dependent: ranking.RankingSnapshot{
			RankingType:  ranking.RankingTypeMonsterKills,
			SnapshotData: `[{"rank":1,"character_id":"a","score":15}]`,
			TotalCount:   1,
			CalculatedAt: t2,
			UpdatedAt:    t2,
		},
	}

	if written, err := cache.SetPair(ctx, pairV2, 5*time.Second, ranking.CacheWriteRefresh); err != nil || !written {
		t.Fatalf("SetPair V2: written=%v err=%v", written, err)
	}
	if written, err := cache.SetPair(ctx, pairV1, 5*time.Second, ranking.CacheWriteBackfill); err != nil || written {
		t.Fatalf("expected stale pair backfill to be rejected, written=%v err=%v", written, err)
	}
	if written, err := cache.SetPair(ctx, pairV2, 5*time.Second, ranking.CacheWriteBackfill); err != nil || written {
		t.Fatalf("expected equal-ts pair backfill to be rejected, written=%v err=%v", written, err)
	}
	// Stale refresh must not overwrite newer refresh.
	if written, err := cache.SetPair(ctx, pairV1, 5*time.Second, ranking.CacheWriteRefresh); err != nil || written {
		t.Fatalf("expected stale pair refresh to be rejected, written=%v err=%v", written, err)
	}
	// Same-timestamp refresh must overwrite (supports fixed clocks under refreshMu).
	if written, err := cache.SetPair(ctx, pairV2, 5*time.Second, ranking.CacheWriteRefresh); err != nil || !written {
		t.Fatalf("expected same-ts pair refresh to succeed, written=%v err=%v", written, err)
	}

	gotPair, found, err := cache.GetPair(ctx, ranking.RankingTypePvPVictory, ranking.RankingTypeMonsterKills)
	if err != nil || !found || gotPair.Leader.SnapshotData != pairV2.Leader.SnapshotData || gotPair.Dependent.SnapshotData != pairV2.Dependent.SnapshotData {
		t.Fatalf("GetPair failed: found=%v err=%v pair=%+v", found, err, gotPair)
	}

	// Corrupt JSON or non-array JSON ("{}") stored under cache keys must be repaired by same-timestamp backfill.
	if err := client.Do(ctx, client.B().Set().Key("party2:ranking:snapshot:helper").Value(fmt.Sprintf(`{"ts":%q,"snapshot":{"ranking_type":"helper","snapshot_data":"{}","total_count":0}}`, t2.UTC().Format("2006-01-02T15:04:05.000000000Z"))).Ex(5*time.Second).Build()).Error(); err != nil {
		t.Fatalf("seed object-json single value: %v", err)
	}
	if written, err := cache.Set(ctx, ranking.RankingTypeHelper, singleV2, 5*time.Second, ranking.CacheWriteBackfill); err != nil || !written {
		t.Fatalf("expected backfill to repair object-json single value, written=%v err=%v", written, err)
	}

	if err := client.Do(ctx, client.B().Set().Key("party2:ranking:snapshot:pair:pvp_victory:monster_kills").Value("{corrupt").Ex(5*time.Second).Build()).Error(); err != nil {
		t.Fatalf("seed corrupt valkey value: %v", err)
	}
	if written, err := cache.SetPair(ctx, pairV2, 5*time.Second, ranking.CacheWriteBackfill); err != nil || !written {
		t.Fatalf("expected backfill to repair corrupt pair value, written=%v err=%v", written, err)
	}
	if err := client.Do(ctx, client.B().Set().Key("party2:ranking:snapshot:pair:pvp_victory:monster_kills").Value(fmt.Sprintf(`{"ts":%q,"pair":{"leader":{"ranking_type":"pvp_victory","snapshot_data":"{}"},"dependent":{"ranking_type":"monster_kills","snapshot_data":"[]"}}}`, t2.UTC().Format("2006-01-02T15:04:05.000000000Z"))).Ex(5*time.Second).Build()).Error(); err != nil {
		t.Fatalf("seed object-json pair value: %v", err)
	}
	if written, err := cache.SetPair(ctx, pairV2, 5*time.Second, ranking.CacheWriteBackfill); err != nil || !written {
		t.Fatalf("expected backfill to repair object-json pair value, written=%v err=%v", written, err)
	}

	if err := cache.Delete(ctx, ranking.RankingTypePvPVictory); err != nil {
		t.Fatalf("Delete pair: %v", err)
	}
	_, found, err = cache.GetPair(ctx, ranking.RankingTypePvPVictory, ranking.RankingTypeMonsterKills)
	if err != nil || found {
		t.Fatalf("expected pair not found after delete, found=%v err=%v", found, err)
	}
}

func TestService_ValkeyPairConsistency_RealOrNop(t *testing.T) {
	client, err := valkey.NewClientWithConfig(valkey.ConfigFromEnvironment())
	if err != nil {
		t.Skip("Valkey is not reachable")
	}
	defer client.Close()

	ctx := context.Background()
	cache := ranking.NewValkeySnapshotCache(client)
	for _, rt := range []ranking.RankingType{ranking.RankingTypePvPVictory, ranking.RankingTypeMaoCount} {
		_ = cache.Delete(ctx, rt)
		defer func(tType ranking.RankingType) {
			_ = cache.Delete(ctx, tType)
		}(rt)
	}

	repo := newMockRepo()
	repo.pvpRankings = []ranking.CharacterRankingEntry{{Rank: 1, CharacterID: "a", Score: 10}}
	repo.monsterKillsRankings = []ranking.CharacterRankingEntry{
		{Rank: 1, CharacterID: "a", Score: 20},
		{Rank: 2, CharacterID: "b", Score: 15},
	}
	repo.maoCountRankings = []ranking.CharacterRankingEntry{{Rank: 1, CharacterID: "a", Score: 10}}
	repo.heroCountRankings = []ranking.CharacterRankingEntry{
		{Rank: 1, CharacterID: "a", Score: 20},
		{Rank: 2, CharacterID: "b", Score: 15},
	}

	now := time.Date(2026, 11, 28, 4, 0, 0, 0, time.UTC)
	nowFn := func() time.Time { return now }

	writerSvc, err := ranking.NewService(repo, ranking.WithSnapshotCache(cache), ranking.WithNowFunc(nowFn), ranking.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	if err := writerSvc.RefreshAllSnapshots(ctx); err != nil {
		t.Fatalf("initial RefreshAllSnapshots: %v", err)
	}

	// Capture Gen 1 snapshots before Gen 2 refresh.
	gen1All, err := repo.GetAllSnapshots(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// Publish Gen 2 ("b" moves to leader, "a" moves to dependent).
	now = now.Add(time.Minute)
	repo.pvpRankings = []ranking.CharacterRankingEntry{{Rank: 1, CharacterID: "b", Score: 30}}
	repo.maoCountRankings = []ranking.CharacterRankingEntry{{Rank: 1, CharacterID: "b", Score: 30}}
	if err := writerSvc.RefreshAllSnapshots(ctx); err != nil {
		t.Fatalf("Gen 2 RefreshAllSnapshots: %v", err)
	}

	// Simulate a delayed Gen 1 backfill hitting real Valkey Lua set_snapshot.lua.
	for _, pair := range []struct {
		leader, dependent ranking.RankingType
	}{
		{ranking.RankingTypePvPVictory, ranking.RankingTypeMonsterKills},
		{ranking.RankingTypeMaoCount, ranking.RankingTypeHeroCount},
	} {
		written, err := cache.SetPair(ctx, ranking.SnapshotPair{
			Leader:    gen1All[pair.leader],
			Dependent: gen1All[pair.dependent],
		}, 5*time.Minute, ranking.CacheWriteBackfill)
		if err != nil || written {
			t.Fatalf("expected real Valkey to reject delayed Gen 1 backfill for (%s, %s), written=%v err=%v", pair.leader, pair.dependent, written, err)
		}
	}

	// Fresh service must still read Gen 2 consistently from real Valkey.
	readerSvc, err := ranking.NewService(repo, ranking.WithSnapshotCache(cache), ranking.WithNowFunc(nowFn), ranking.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	pvpPage, err := readerSvc.GetPvPVictoryRanking(ctx, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	mkPage, err := readerSvc.GetMonsterKillsRanking(ctx, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(pvpPage.Entries) != 1 || pvpPage.Entries[0].CharacterID != "b" || len(mkPage.Entries) != 1 || mkPage.Entries[0].CharacterID != "a" {
		t.Fatalf("unexpected pvp/monster pair after delayed backfill: pvp=%+v mk=%+v", pvpPage.Entries, mkPage.Entries)
	}
	maoPage, err := readerSvc.GetMaoCountRanking(ctx, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	heroPage, err := readerSvc.GetHeroCountRanking(ctx, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(maoPage.Entries) != 1 || maoPage.Entries[0].CharacterID != "b" || len(heroPage.Entries) != 1 || heroPage.Entries[0].CharacterID != "a" {
		t.Fatalf("unexpected mao/hero pair after delayed backfill: mao=%+v hero=%+v", maoPage.Entries, heroPage.Entries)
	}
}

func TestService_SnapshotFallbackOnMissingOrUnusableValkey(t *testing.T) {
	ctx := context.Background()
	fixedTime := time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC)

	sqlLeader := ranking.RankingSnapshot{
		RankingType:  ranking.RankingTypePvPVictory,
		SnapshotData: `[{"rank":1,"character_id":"p1","character_name":"Leader","score":200}]`,
		TotalCount:   1,
		CalculatedAt: fixedTime,
		UpdatedAt:    fixedTime,
	}
	sqlBoard := ranking.RankingSnapshot{
		RankingType:  ranking.RankingTypeMonsterKills,
		SnapshotData: `[{"rank":1,"character_id":"c1","character_name":"Alice","score":100}]`,
		TotalCount:   1,
		CalculatedAt: fixedTime,
		UpdatedAt:    fixedTime,
	}
	sqlPop := ranking.RankingSnapshot{
		RankingType:  ranking.RankingTypeJobPopularity,
		SnapshotData: `[{"rank":1,"job_id":"warrior","total_count":10,"percentage":100}]`,
		TotalCount:   1,
		CalculatedAt: fixedTime,
		UpdatedAt:    fixedTime,
	}

	cases := []struct {
		name  string
		setup func(c *mockSnapshotCache)
	}{
		{
			name:  "cache miss",
			setup: func(c *mockSnapshotCache) {},
		},
		{
			name: "valkey read error",
			setup: func(c *mockSnapshotCache) {
				c.getErr = errors.New("valkey unavailable")
			},
		},
		{
			name: "empty snapshot_data in valkey",
			setup: func(c *mockSnapshotCache) {
				c.pairs[mockPairKey(ranking.RankingTypePvPVictory, ranking.RankingTypeMonsterKills)] = ranking.SnapshotPair{
					Leader:    ranking.RankingSnapshot{RankingType: ranking.RankingTypePvPVictory, SnapshotData: ""},
					Dependent: ranking.RankingSnapshot{RankingType: ranking.RankingTypeMonsterKills, SnapshotData: ""},
				}
				c.data[ranking.RankingTypeJobPopularity] = ranking.RankingSnapshot{RankingType: ranking.RankingTypeJobPopularity, SnapshotData: ""}
			},
		},
		{
			name: "corrupt json in valkey",
			setup: func(c *mockSnapshotCache) {
				c.pairs[mockPairKey(ranking.RankingTypePvPVictory, ranking.RankingTypeMonsterKills)] = ranking.SnapshotPair{
					Leader:    ranking.RankingSnapshot{RankingType: ranking.RankingTypePvPVictory, SnapshotData: "{corrupt"},
					Dependent: ranking.RankingSnapshot{RankingType: ranking.RankingTypeMonsterKills, SnapshotData: "{corrupt"},
				}
				c.data[ranking.RankingTypeJobPopularity] = ranking.RankingSnapshot{RankingType: ranking.RankingTypeJobPopularity, SnapshotData: "{corrupt"}
			},
		},
		{
			name: "typed corruption in valkey at same timestamp",
			setup: func(c *mockSnapshotCache) {
				c.pairs[mockPairKey(ranking.RankingTypePvPVictory, ranking.RankingTypeMonsterKills)] = ranking.SnapshotPair{
					Leader:    ranking.RankingSnapshot{RankingType: ranking.RankingTypePvPVictory, SnapshotData: sqlLeader.SnapshotData, TotalCount: 1, CalculatedAt: fixedTime, UpdatedAt: fixedTime},
					Dependent: ranking.RankingSnapshot{RankingType: ranking.RankingTypeMonsterKills, SnapshotData: `[{"score":"not-a-number"}]`, TotalCount: 1, CalculatedAt: fixedTime, UpdatedAt: fixedTime},
				}
				c.data[ranking.RankingTypeJobPopularity] = ranking.RankingSnapshot{
					RankingType:  ranking.RankingTypeJobPopularity,
					SnapshotData: `[{"percentage":"not-a-number"}]`,
					TotalCount:   1,
					CalculatedAt: fixedTime,
					UpdatedAt:    fixedTime,
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := newMockRepo()
			repo.snapshots[ranking.RankingTypePvPVictory] = sqlLeader
			repo.snapshots[ranking.RankingTypeMonsterKills] = sqlBoard
			repo.snapshots[ranking.RankingTypeJobPopularity] = sqlPop
			cache := newMockSnapshotCache()
			tc.setup(cache)

			svc, err := ranking.NewService(
				repo,
				ranking.WithSnapshotCache(cache),
				ranking.WithNowFunc(func() time.Time { return fixedTime }),
				ranking.WithTransactionProvider(txtest.Passthrough{}),
			)
			if err != nil {
				t.Fatalf("NewService: %v", err)
			}

			boardPage, err := svc.GetMonsterKillsRanking(ctx, 10, 0)
			if err != nil {
				t.Fatalf("GetMonsterKillsRanking failed: %v", err)
			}
			if !boardPage.IsSnapshot || boardPage.Total != 1 || len(boardPage.Entries) != 1 || boardPage.Entries[0].CharacterName != "Alice" {
				t.Fatalf("unexpected board fallback page: %+v", boardPage)
			}

			popPage, err := svc.GetJobPopularityRanking(ctx)
			if err != nil {
				t.Fatalf("GetJobPopularityRanking failed: %v", err)
			}
			if !popPage.IsSnapshot || popPage.Total != 1 || len(popPage.Entries) != 1 || popPage.Entries[0].JobID != "warrior" {
				t.Fatalf("unexpected popularity fallback page: %+v", popPage)
			}

			// Repaired cache entries serve subsequent reads after error is cleared.
			cache.getErr = nil
			repairedPair, found, err := cache.GetPair(ctx, ranking.RankingTypePvPVictory, ranking.RankingTypeMonsterKills)
			if err != nil || !found || repairedPair.Dependent.SnapshotData != sqlBoard.SnapshotData || repairedPair.Leader.SnapshotData != sqlLeader.SnapshotData {
				t.Fatalf("expected Valkey pair cache to be repaired from SQL, got found=%v err=%v pair=%+v", found, err, repairedPair)
			}
		})
	}
}

type hookRepairValkeyCache struct {
	*ranking.ValkeySnapshotCache
	mu                 sync.Mutex
	onBackfill         func(rankingType ranking.RankingType)
	onBackfillPair     func(pair ranking.SnapshotPair)
	backfillErr        error
	backfillPairErr    error
	afterBackfillWrite func(written bool)
}

func (h *hookRepairValkeyCache) SetIfUnchanged(ctx context.Context, rankingType ranking.RankingType, snapshot ranking.RankingSnapshot, ttl time.Duration, expectedRaw string) (bool, error) {
	h.mu.Lock()
	hook := h.onBackfill
	injectErr := h.backfillErr
	after := h.afterBackfillWrite
	h.mu.Unlock()
	if hook != nil {
		hook(rankingType)
	}
	if injectErr != nil {
		return false, injectErr
	}
	written, err := h.ValkeySnapshotCache.SetIfUnchanged(ctx, rankingType, snapshot, ttl, expectedRaw)
	if after != nil {
		after(written)
	}
	return written, err
}

func (h *hookRepairValkeyCache) SetPairIfUnchanged(ctx context.Context, pair ranking.SnapshotPair, ttl time.Duration, expectedRaw string) (bool, error) {
	h.mu.Lock()
	hook := h.onBackfillPair
	injectErr := h.backfillPairErr
	after := h.afterBackfillWrite
	h.mu.Unlock()
	if hook != nil {
		hook(pair)
	}
	if injectErr != nil {
		return false, injectErr
	}
	written, err := h.ValkeySnapshotCache.SetPairIfUnchanged(ctx, pair, ttl, expectedRaw)
	if after != nil {
		after(written)
	}
	return written, err
}

func TestService_ValkeyRepair_RealOrNop(t *testing.T) {
	client, err := valkey.NewClientWithConfig(valkey.ConfigFromEnvironment())
	if err != nil {
		t.Skip("Valkey is not reachable")
	}
	defer client.Close()

	ctx := context.Background()
	cache := ranking.NewValkeySnapshotCache(client)
	cleanup := func() {
		for _, rt := range []ranking.RankingType{
			ranking.RankingTypePvPVictory,
			ranking.RankingTypeMaoCount,
			ranking.RankingTypeHelper,
			ranking.RankingTypeJobPopularity,
		} {
			_ = cache.Delete(ctx, rt)
		}
	}
	cleanup()
	defer cleanup()

	fixedTime := time.Date(2026, 11, 29, 4, 0, 0, 0, time.UTC)
	tsStr := fixedTime.UTC().Format("2006-01-02T15:04:05.000000000Z")

	t.Run("repairs typed corruption in paired and standalone boards at same timestamp", func(t *testing.T) {
		cleanup()
		repo := &countingRankingRepository{mockRankingRepository: *newMockRepo()}
		healthyLeader := ranking.RankingSnapshot{
			RankingType:  ranking.RankingTypePvPVictory,
			SnapshotData: `[{"rank":1,"character_id":"p1","character_name":"Leader","level":60,"score":200}]`,
			TotalCount:   1,
			CalculatedAt: fixedTime,
			UpdatedAt:    fixedTime,
		}
		healthyDep := ranking.RankingSnapshot{
			RankingType:  ranking.RankingTypeMonsterKills,
			SnapshotData: `[{"rank":1,"character_id":"c1","character_name":"Alice","level":50,"score":100}]`,
			TotalCount:   1,
			CalculatedAt: fixedTime,
			UpdatedAt:    fixedTime,
		}
		healthyHelper := ranking.RankingSnapshot{
			RankingType:  ranking.RankingTypeHelper,
			SnapshotData: `[{"rank":1,"character_id":"h1","character_name":"Helper","level":40,"score":50}]`,
			TotalCount:   1,
			CalculatedAt: fixedTime,
			UpdatedAt:    fixedTime,
		}
		healthyJobPop := ranking.RankingSnapshot{
			RankingType:  ranking.RankingTypeJobPopularity,
			SnapshotData: `[{"rank":1,"job_id":"warrior","total_count":10,"male_count":6,"female_count":4,"percentage":100}]`,
			TotalCount:   1,
			CalculatedAt: fixedTime,
			UpdatedAt:    fixedTime,
		}
		repo.snapshots[ranking.RankingTypePvPVictory] = healthyLeader
		repo.snapshots[ranking.RankingTypeMonsterKills] = healthyDep
		repo.snapshots[ranking.RankingTypeHelper] = healthyHelper
		repo.snapshots[ranking.RankingTypeJobPopularity] = healthyJobPop

		corruptPairPayload := fmt.Sprintf(
			`{"ts":%q,"pair":{"leader":{"ranking_type":"pvp_victory","snapshot_data":%q,"total_count":1,"calculated_at":%q,"updated_at":%q},"dependent":{"ranking_type":"monster_kills","snapshot_data":"[{\"score\":\"not-a-number\"}]","total_count":1,"calculated_at":%q,"updated_at":%q}}}`,
			tsStr, healthyLeader.SnapshotData, tsStr, tsStr, tsStr, tsStr,
		)
		if err := client.Do(ctx, client.B().Set().Key("party2:ranking:snapshot:pair:pvp_victory:monster_kills").Value(corruptPairPayload).Ex(30*time.Second).Build()).Error(); err != nil {
			t.Fatalf("seed typed-corrupt pair: %v", err)
		}
		corruptHelperPayload := fmt.Sprintf(
			`{"ts":%q,"snapshot":{"ranking_type":"helper","snapshot_data":"[{\"score\":\"not-a-number\"}]","total_count":1,"calculated_at":%q,"updated_at":%q}}`,
			tsStr, tsStr, tsStr,
		)
		if err := client.Do(ctx, client.B().Set().Key("party2:ranking:snapshot:helper").Value(corruptHelperPayload).Ex(30*time.Second).Build()).Error(); err != nil {
			t.Fatalf("seed typed-corrupt helper: %v", err)
		}
		corruptJobPopPayload := fmt.Sprintf(
			`{"ts":%q,"snapshot":{"ranking_type":"job_popularity","snapshot_data":"[{\"percentage\":\"not-a-number\"}]","total_count":1,"calculated_at":%q,"updated_at":%q}}`,
			tsStr, tsStr, tsStr,
		)
		if err := client.Do(ctx, client.B().Set().Key("party2:ranking:snapshot:job_popularity").Value(corruptJobPopPayload).Ex(30*time.Second).Build()).Error(); err != nil {
			t.Fatalf("seed typed-corrupt job_popularity: %v", err)
		}

		// Also seed an outer cachedEntry type corruption for mao_count/hero_count.
		healthyMao := ranking.RankingSnapshot{
			RankingType:  ranking.RankingTypeMaoCount,
			SnapshotData: `[{"rank":1,"character_id":"m1","character_name":"Mao","level":70,"score":9}]`,
			TotalCount:   1,
			CalculatedAt: fixedTime,
			UpdatedAt:    fixedTime,
		}
		healthyHero := ranking.RankingSnapshot{
			RankingType:  ranking.RankingTypeHeroCount,
			SnapshotData: `[{"rank":1,"character_id":"r1","character_name":"Hero","level":70,"score":8}]`,
			TotalCount:   1,
			CalculatedAt: fixedTime,
			UpdatedAt:    fixedTime,
		}
		repo.snapshots[ranking.RankingTypeMaoCount] = healthyMao
		repo.snapshots[ranking.RankingTypeHeroCount] = healthyHero
		corruptOuterPair := fmt.Sprintf(
			`{"ts":%q,"pair":{"leader":{"ranking_type":"mao_count","snapshot_data":%q,"total_count":"bad-int"},"dependent":{"ranking_type":"hero_count","snapshot_data":%q,"total_count":1}}}`,
			tsStr, healthyMao.SnapshotData, healthyHero.SnapshotData,
		)
		if err := client.Do(ctx, client.B().Set().Key("party2:ranking:snapshot:pair:mao_count:hero_count").Value(corruptOuterPair).Ex(30*time.Second).Build()).Error(); err != nil {
			t.Fatalf("seed outer-corrupt pair: %v", err)
		}

		svc1, err := ranking.NewService(repo, ranking.WithSnapshotCache(cache), ranking.WithNowFunc(func() time.Time { return fixedTime }), ranking.WithTransactionProvider(txtest.Passthrough{}))
		if err != nil {
			t.Fatal(err)
		}

		mkPage, err := svc1.GetMonsterKillsRanking(ctx, 10, 0)
		if err != nil {
			t.Fatalf("GetMonsterKillsRanking: %v", err)
		}
		if !mkPage.IsSnapshot || len(mkPage.Entries) != 1 || mkPage.Entries[0].CharacterID != "c1" {
			t.Fatalf("unexpected monster_kills page: %+v", mkPage)
		}

		heroPage, err := svc1.GetHeroCountRanking(ctx, 10, 0)
		if err != nil {
			t.Fatalf("GetHeroCountRanking: %v", err)
		}
		if !heroPage.IsSnapshot || len(heroPage.Entries) != 1 || heroPage.Entries[0].CharacterID != "r1" {
			t.Fatalf("unexpected hero_count page: %+v", heroPage)
		}

		helperPage, err := svc1.GetHelperRanking(ctx, 10, 0)
		if err != nil {
			t.Fatalf("GetHelperRanking: %v", err)
		}
		if !helperPage.IsSnapshot || len(helperPage.Entries) != 1 || helperPage.Entries[0].CharacterID != "h1" {
			t.Fatalf("unexpected helper page: %+v", helperPage)
		}

		jobPopPage, err := svc1.GetJobPopularityRanking(ctx)
		if err != nil {
			t.Fatalf("GetJobPopularityRanking: %v", err)
		}
		if !jobPopPage.IsSnapshot || len(jobPopPage.Entries) != 1 || jobPopPage.Entries[0].JobID != "warrior" {
			t.Fatalf("unexpected job_popularity page: %+v", jobPopPage)
		}

		// Verify persisted Valkey payloads were repaired.
		storedPair, found, err := cache.GetPair(ctx, ranking.RankingTypePvPVictory, ranking.RankingTypeMonsterKills)
		if err != nil || !found || storedPair.Leader.SnapshotData != healthyLeader.SnapshotData || storedPair.Dependent.SnapshotData != healthyDep.SnapshotData {
			t.Fatalf("expected repaired pvp/monster pair in Valkey, got found=%v err=%v pair=%+v", found, err, storedPair)
		}
		storedMaoHero, found, err := cache.GetPair(ctx, ranking.RankingTypeMaoCount, ranking.RankingTypeHeroCount)
		if err != nil || !found || storedMaoHero.Leader.SnapshotData != healthyMao.SnapshotData || storedMaoHero.Dependent.SnapshotData != healthyHero.SnapshotData {
			t.Fatalf("expected repaired mao/hero pair in Valkey, got found=%v err=%v pair=%+v", found, err, storedMaoHero)
		}
		storedHelper, found, err := cache.Get(ctx, ranking.RankingTypeHelper)
		if err != nil || !found || storedHelper.SnapshotData != healthyHelper.SnapshotData {
			t.Fatalf("expected repaired helper in Valkey, got found=%v err=%v snap=%+v", found, err, storedHelper)
		}
		storedJobPop, found, err := cache.Get(ctx, ranking.RankingTypeJobPopularity)
		if err != nil || !found || storedJobPop.SnapshotData != healthyJobPop.SnapshotData {
			t.Fatalf("expected repaired job_popularity in Valkey, got found=%v err=%v snap=%+v", found, err, storedJobPop)
		}

		// Fresh service must hit repaired Valkey entries without calling SQL.
		callsBefore := atomic.LoadInt64(&repo.getSnapshotCalls)
		svc2, err := ranking.NewService(repo, ranking.WithSnapshotCache(cache), ranking.WithNowFunc(func() time.Time { return fixedTime }), ranking.WithTransactionProvider(txtest.Passthrough{}))
		if err != nil {
			t.Fatal(err)
		}
		if p, err := svc2.GetPvPVictoryRanking(ctx, 10, 0); err != nil || len(p.Entries) != 1 || p.Entries[0].CharacterID != "p1" {
			t.Fatalf("svc2 GetPvPVictoryRanking failed: page=%+v err=%v", p, err)
		}
		if p, err := svc2.GetMonsterKillsRanking(ctx, 10, 0); err != nil || len(p.Entries) != 1 || p.Entries[0].CharacterID != "c1" {
			t.Fatalf("svc2 GetMonsterKillsRanking failed: page=%+v err=%v", p, err)
		}
		if p, err := svc2.GetHelperRanking(ctx, 10, 0); err != nil || len(p.Entries) != 1 || p.Entries[0].CharacterID != "h1" {
			t.Fatalf("svc2 GetHelperRanking failed: page=%+v err=%v", p, err)
		}
		if p, err := svc2.GetJobPopularityRanking(ctx); err != nil || len(p.Entries) != 1 || p.Entries[0].JobID != "warrior" {
			t.Fatalf("svc2 GetJobPopularityRanking failed: page=%+v err=%v", p, err)
		}
		if got := atomic.LoadInt64(&repo.getSnapshotCalls); got != callsBefore {
			t.Fatalf("expected second fresh service to serve repaired Valkey entries without SQL fallback, got %d new SQL calls", got-callsBefore)
		}
	})

	t.Run("preserves concurrent valid replacement at same timestamp during repair", func(t *testing.T) {
		cleanup()
		repo := newMockRepo()
		// Gen 1 SQL state: leader=[a], dependent=[b] (from candidates [a, b]).
		repo.pvpRankings = []ranking.CharacterRankingEntry{{Rank: 1, CharacterID: "a", Score: 10}}
		repo.monsterKillsRankings = []ranking.CharacterRankingEntry{
			{Rank: 1, CharacterID: "a", Score: 20},
			{Rank: 2, CharacterID: "b", Score: 15},
		}
		repo.helperRankings = []ranking.CharacterRankingEntry{{Rank: 1, CharacterID: "h1", Score: 10}}

		writerSvc, err := ranking.NewService(repo, ranking.WithSnapshotCache(cache), ranking.WithNowFunc(func() time.Time { return fixedTime }), ranking.WithTransactionProvider(txtest.Passthrough{}))
		if err != nil {
			t.Fatal(err)
		}
		if err := writerSvc.RefreshAllSnapshots(ctx); err != nil {
			t.Fatalf("Gen 1 RefreshAllSnapshots: %v", err)
		}

		// Corrupt Valkey pair and standalone helper at the same timestamp.
		corruptPair := fmt.Sprintf(
			`{"ts":%q,"pair":{"leader":{"ranking_type":"pvp_victory","snapshot_data":"[{\"rank\":1,\"character_id\":\"a\",\"score\":10}]","total_count":1,"calculated_at":%q,"updated_at":%q},"dependent":{"ranking_type":"monster_kills","snapshot_data":"[{\"score\":\"not-a-number\"}]","total_count":1,"calculated_at":%q,"updated_at":%q}}}`,
			tsStr, tsStr, tsStr, tsStr, tsStr,
		)
		if err := client.Do(ctx, client.B().Set().Key("party2:ranking:snapshot:pair:pvp_victory:monster_kills").Value(corruptPair).Ex(30*time.Second).Build()).Error(); err != nil {
			t.Fatalf("seed corrupt pair: %v", err)
		}
		corruptHelper := fmt.Sprintf(
			`{"ts":%q,"snapshot":{"ranking_type":"helper","snapshot_data":"[{\"score\":\"not-a-number\"}]","total_count":1,"calculated_at":%q,"updated_at":%q}}`,
			tsStr, tsStr, tsStr,
		)
		if err := client.Do(ctx, client.B().Set().Key("party2:ranking:snapshot:helper").Value(corruptHelper).Ex(30*time.Second).Build()).Error(); err != nil {
			t.Fatalf("seed corrupt helper: %v", err)
		}

		// Pause reader repair right before writing to Valkey, then publish Gen 2 at the SAME timestamp.
		pairEntered := make(chan struct{})
		pairRelease := make(chan struct{})
		singleEntered := make(chan struct{})
		singleRelease := make(chan struct{})
		var pairPaused, singlePaused atomic.Bool
		var pairWritten, singleWritten atomic.Bool

		hookCache := &hookRepairValkeyCache{
			ValkeySnapshotCache: cache,
			onBackfillPair: func(_ ranking.SnapshotPair) {
				if pairPaused.CompareAndSwap(false, true) {
					close(pairEntered)
					<-pairRelease
				}
			},
			onBackfill: func(_ ranking.RankingType) {
				if singlePaused.CompareAndSwap(false, true) {
					close(singleEntered)
					<-singleRelease
				}
			},
			afterBackfillWrite: func(written bool) {
				if pairPaused.Load() && !singlePaused.Load() {
					pairWritten.Store(written)
				} else if singlePaused.Load() {
					singleWritten.Store(written)
				}
			},
		}

		readerSvc, err := ranking.NewService(repo, ranking.WithSnapshotCache(hookCache), ranking.WithNowFunc(func() time.Time { return fixedTime }), ranking.WithTransactionProvider(txtest.Passthrough{}))
		if err != nil {
			t.Fatal(err)
		}

		pairPageCh := make(chan ranking.RankingPage[ranking.CharacterRankingEntry], 1)
		pairErrCh := make(chan error, 1)
		go func() {
			p, err := readerSvc.GetMonsterKillsRanking(ctx, 10, 0)
			pairPageCh <- p
			pairErrCh <- err
		}()
		<-pairEntered

		// Publish Gen 2 at the same timestamp: "b" moves to leader, "a" moves to dependent.
		repo.pvpRankings = []ranking.CharacterRankingEntry{{Rank: 1, CharacterID: "b", Score: 30}}
		if err := writerSvc.RefreshSnapshot(ctx, ranking.RankingTypePvPVictory); err != nil {
			t.Fatalf("Gen 2 RefreshSnapshot pair: %v", err)
		}
		close(pairRelease)
		if err := <-pairErrCh; err != nil {
			t.Fatalf("reader GetMonsterKillsRanking: %v", err)
		}
		pairPage := <-pairPageCh
		if pairWritten.Load() {
			t.Fatalf("expected stale Gen 1 repair write to lose to same-timestamp concurrent replacement")
		}
		if len(pairPage.Entries) != 1 || pairPage.Entries[0].CharacterID != "a" {
			t.Fatalf("expected reader to reload Gen 2 dependent [a], got %+v", pairPage.Entries)
		}

		storedPair, found, err := cache.GetPair(ctx, ranking.RankingTypePvPVictory, ranking.RankingTypeMonsterKills)
		if err != nil || !found {
			t.Fatalf("GetPair after concurrent replacement: found=%v err=%v", found, err)
		}
		var storedLeaders, storedDeps []ranking.CharacterRankingEntry
		if err := json.Unmarshal([]byte(storedPair.Leader.SnapshotData), &storedLeaders); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(storedPair.Dependent.SnapshotData), &storedDeps); err != nil {
			t.Fatal(err)
		}
		if len(storedLeaders) != 1 || storedLeaders[0].CharacterID != "b" || len(storedDeps) != 1 || storedDeps[0].CharacterID != "a" {
			t.Fatalf("expected Valkey pair to preserve Gen 2 ([b] / [a]), got leader=%+v dep=%+v", storedLeaders, storedDeps)
		}

		// Same test for standalone helper board.
		singlePageCh := make(chan ranking.RankingPage[ranking.CharacterRankingEntry], 1)
		singleErrCh := make(chan error, 1)
		go func() {
			p, err := readerSvc.GetHelperRanking(ctx, 10, 0)
			singlePageCh <- p
			singleErrCh <- err
		}()
		<-singleEntered

		repo.helperRankings = []ranking.CharacterRankingEntry{{Rank: 1, CharacterID: "h2", Score: 20}}
		if err := writerSvc.RefreshSnapshot(ctx, ranking.RankingTypeHelper); err != nil {
			t.Fatalf("Gen 2 RefreshSnapshot helper: %v", err)
		}
		close(singleRelease)
		if err := <-singleErrCh; err != nil {
			t.Fatalf("reader GetHelperRanking: %v", err)
		}
		singlePage := <-singlePageCh
		if singleWritten.Load() {
			t.Fatalf("expected stale Gen 1 standalone repair write to lose to same-timestamp concurrent replacement")
		}
		if len(singlePage.Entries) != 1 || singlePage.Entries[0].CharacterID != "h2" {
			t.Fatalf("expected reader to reload Gen 2 helper [h2], got %+v", singlePage.Entries)
		}
		storedHelper, found, err := cache.Get(ctx, ranking.RankingTypeHelper)
		if err != nil || !found {
			t.Fatalf("Get helper after concurrent replacement: found=%v err=%v", found, err)
		}
		var storedHelpers []ranking.CharacterRankingEntry
		if err := json.Unmarshal([]byte(storedHelper.SnapshotData), &storedHelpers); err != nil {
			t.Fatal(err)
		}
		if len(storedHelpers) != 1 || storedHelpers[0].CharacterID != "h2" {
			t.Fatalf("expected Valkey helper to preserve Gen 2 [h2], got %+v", storedHelpers)
		}
	})

	t.Run("keeps usable SQL fallback when repair write fails", func(t *testing.T) {
		cleanup()
		repo := newMockRepo()
		repo.snapshots[ranking.RankingTypePvPVictory] = ranking.RankingSnapshot{
			RankingType:  ranking.RankingTypePvPVictory,
			SnapshotData: `[{"rank":1,"character_id":"p1","character_name":"Leader","score":200}]`,
			TotalCount:   1,
			CalculatedAt: fixedTime,
			UpdatedAt:    fixedTime,
		}
		repo.snapshots[ranking.RankingTypeMonsterKills] = ranking.RankingSnapshot{
			RankingType:  ranking.RankingTypeMonsterKills,
			SnapshotData: `[{"rank":1,"character_id":"c1","character_name":"Alice","score":100}]`,
			TotalCount:   1,
			CalculatedAt: fixedTime,
			UpdatedAt:    fixedTime,
		}
		repo.snapshots[ranking.RankingTypeHelper] = ranking.RankingSnapshot{
			RankingType:  ranking.RankingTypeHelper,
			SnapshotData: `[{"rank":1,"character_id":"h1","character_name":"Helper","score":50}]`,
			TotalCount:   1,
			CalculatedAt: fixedTime,
			UpdatedAt:    fixedTime,
		}

		corruptPair := fmt.Sprintf(
			`{"ts":%q,"pair":{"leader":{"ranking_type":"pvp_victory","snapshot_data":"[]","total_count":0,"calculated_at":%q,"updated_at":%q},"dependent":{"ranking_type":"monster_kills","snapshot_data":"[{\"score\":\"not-a-number\"}]","total_count":1,"calculated_at":%q,"updated_at":%q}}}`,
			tsStr, tsStr, tsStr, tsStr, tsStr,
		)
		if err := client.Do(ctx, client.B().Set().Key("party2:ranking:snapshot:pair:pvp_victory:monster_kills").Value(corruptPair).Ex(30*time.Second).Build()).Error(); err != nil {
			t.Fatalf("seed corrupt pair: %v", err)
		}
		corruptHelper := fmt.Sprintf(
			`{"ts":%q,"snapshot":{"ranking_type":"helper","snapshot_data":"[{\"score\":\"not-a-number\"}]","total_count":1,"calculated_at":%q,"updated_at":%q}}`,
			tsStr, tsStr, tsStr,
		)
		if err := client.Do(ctx, client.B().Set().Key("party2:ranking:snapshot:helper").Value(corruptHelper).Ex(30*time.Second).Build()).Error(); err != nil {
			t.Fatalf("seed corrupt helper: %v", err)
		}

		failingCache := &hookRepairValkeyCache{
			ValkeySnapshotCache: cache,
			backfillErr:         errors.New("valkey write failed"),
			backfillPairErr:     errors.New("valkey pair write failed"),
		}
		svc, err := ranking.NewService(repo, ranking.WithSnapshotCache(failingCache), ranking.WithNowFunc(func() time.Time { return fixedTime }), ranking.WithTransactionProvider(txtest.Passthrough{}))
		if err != nil {
			t.Fatal(err)
		}

		mkPage, err := svc.GetMonsterKillsRanking(ctx, 10, 0)
		if err != nil || !mkPage.IsSnapshot || len(mkPage.Entries) != 1 || mkPage.Entries[0].CharacterID != "c1" {
			t.Fatalf("expected usable SQL fallback page on pair write failure, got page=%+v err=%v", mkPage, err)
		}
		helperPage, err := svc.GetHelperRanking(ctx, 10, 0)
		if err != nil || !helperPage.IsSnapshot || len(helperPage.Entries) != 1 || helperPage.Entries[0].CharacterID != "h1" {
			t.Fatalf("expected usable SQL fallback page on standalone write failure, got page=%+v err=%v", helperPage, err)
		}
	})
}
