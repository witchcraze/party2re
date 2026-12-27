package ranking_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/ranking"
	"github.com/witchcraze/party2re/internal/testutil"
)

const (
	benchPlayers = 999 // default PARTY2_MAX_PLAYERS
	benchPage    = 50
)

// timedSnapshots counts the snapshot reads that reach MariaDB and their time, pool wait included.
type timedSnapshots struct {
	ranking.Repository
	calls, nanos atomic.Int64
}

func (r *timedSnapshots) GetSnapshot(ctx context.Context, t ranking.RankingType) (ranking.RankingSnapshot, error) {
	start := time.Now()
	defer func() {
		r.calls.Add(1)
		r.nanos.Add(int64(time.Since(start)))
	}()
	return r.Repository.GetSnapshot(ctx, t)
}

func syntheticPlayerList(b *testing.B) ranking.RankingSnapshot {
	b.Helper()
	saved := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	list := make([]ranking.PlayerListEntry, benchPlayers)
	for i := range list {
		list[i] = ranking.PlayerListEntry{
			CharacterID:   fmt.Sprintf("00000000-0000-4000-8000-%012d", i),
			CharacterName: fmt.Sprintf("name-%04d", i),
			Color:         "#ffffff", Icon: "job/01_m.png", Gender: "m", GuildName: fmt.Sprintf("guild-%02d", i%50),
			Level: 99, JobChanges: 10, JobID: "job-01", SP: 100, OldJobID: "job-02", OldSP: 100,
			MaxHP: 999, MaxMP: 999, Attack: 999, Defense: 999, Agility: 999, Gold: int64(i) * 1000, Coins: 9999, SmallMedals: 99,
			WeaponID: "weapon-01", ArmorID: "armor-01", ItemID: "item-01", MonsterKills: i, PlayerKills: 10,
			SealCount: 1, ReleaseCount: 1, CasinoWins: 10, LastSavedAt: &saved,
		}
	}
	data, err := json.Marshal(list)
	if err != nil {
		b.Fatal(err)
	}
	return ranking.RankingSnapshot{
		RankingType: ranking.RankingTypePlayerList, SnapshotData: string(data), TotalCount: len(list), CalculatedAt: saved, UpdatedAt: saved,
	}
}

// BenchmarkPlayerList compares the stores behind the public player list on one dataset.
// A read operation is one burst of simultaneous requests; percentiles are per request.
// docs/development/testing.md §7.1 owns the procedure and the adoption criteria.
func BenchmarkPlayerList(b *testing.B) {
	ctx := context.Background()
	db := database.CreateTestDatabase(b, "ranking_snapshots")
	sqlRepo, err := database.NewRankingRepository(db)
	if err != nil {
		b.Fatal(err)
	}
	client := testutil.OpenIsolatedValkey(b, "party2:test:ranking:bench:")
	live := ranking.NewValkeySnapshotCache(client)
	stopped := testutil.OpenValkey(b)
	stopped.Close()

	snapshot := syntheticPlayerList(b)
	saveSQL := func(b *testing.B) {
		if err := sqlRepo.SaveSnapshot(ctx, snapshot); err != nil {
			b.Fatal(err)
		}
	}
	saveValkey := func(b *testing.B) {
		if _, err := live.Set(ctx, snapshot.RankingType, snapshot, ranking.DefaultCacheTTL, ranking.CacheWriteRefresh); err != nil {
			b.Fatal(err)
		}
	}
	for _, store := range []struct {
		name string
		save func(*testing.B)
	}{{"sql", saveSQL}, {"valkey", saveValkey}} {
		store.save(b)
		b.Run("write/store="+store.name, func(b *testing.B) {
			for b.Loop() {
				store.save(b)
			}
		})
	}
	valkeyBytes, err := client.Do(ctx, client.B().Eval().Script("return redis.call('MEMORY', 'USAGE', KEYS[1])").
		Numkeys(1).Key("party2:ranking:snapshot:player_list").Build()).AsInt64()
	if err != nil {
		b.Fatal(err)
	}

	for _, path := range []struct {
		name    string
		cache   ranking.SnapshotCache
		prepare func(*testing.B, *ranking.Service)
		bytes   int64
	}{
		{name: "sql"},
		{name: "valkey-hit", cache: live, bytes: valkeyBytes, prepare: func(b *testing.B, _ *ranking.Service) { saveValkey(b) }},
		{name: "valkey-miss", cache: live, bytes: valkeyBytes, prepare: func(b *testing.B, _ *ranking.Service) {
			if err := live.Delete(ctx, snapshot.RankingType); err != nil {
				b.Fatal(err)
			}
		}},
		{name: "valkey-down", cache: ranking.NewValkeySnapshotCache(stopped)},
		{name: "memory-hit", prepare: func(b *testing.B, svc *ranking.Service) {
			if _, err := svc.GetPlayerList(ctx, "", false, benchPage, 0); err != nil {
				b.Fatal(err)
			}
		}},
	} {
		for _, clients := range []int{20, 100} {
			b.Run(fmt.Sprintf("read/path=%s/clients=%d", path.name, clients), func(b *testing.B) {
				repo := &timedSnapshots{Repository: sqlRepo}
				opts := []ranking.ServiceOption{ranking.WithTransactionProvider(database.NewTransactionProvider(db))}
				if path.cache != nil {
					opts = append(opts, ranking.WithSnapshotCache(path.cache))
				}
				var latencies []time.Duration
				var calls, nanos int64
				for range b.N {
					b.StopTimer()
					// A new service has an empty in-process cache, as after its TTL.
					svc, err := ranking.NewService(repo, opts...)
					if err != nil {
						b.Fatal(err)
					}
					if path.prepare != nil {
						path.prepare(b, svc)
					}
					repo.calls.Store(0)
					repo.nanos.Store(0)
					burst, errs := make([]time.Duration, clients), make([]error, clients)
					start := make(chan struct{})
					var wg sync.WaitGroup
					for i := range clients {
						wg.Go(func() {
							<-start
							began := time.Now()
							page, err := svc.GetPlayerList(ctx, "", false, benchPage, 0)
							burst[i] = time.Since(began)
							if err == nil && len(page.Entries) != benchPage {
								err = fmt.Errorf("got %d entries", len(page.Entries))
							}
							errs[i] = err
						})
					}
					b.StartTimer()
					close(start)
					wg.Wait()
					b.StopTimer()
					if err := errors.Join(errs...); err != nil {
						b.Fatal(err)
					}
					latencies = append(latencies, burst...)
					calls += repo.calls.Load()
					nanos += repo.nanos.Load()
					b.StartTimer()
				}
				slices.Sort(latencies)
				b.ReportMetric(float64(latencies[len(latencies)/2].Nanoseconds())/1e3, "p50-us")
				b.ReportMetric(float64(latencies[len(latencies)*95/100].Nanoseconds())/1e3, "p95-us")
				b.ReportMetric(float64(calls)/float64(b.N), "sql/op")
				b.ReportMetric(float64(nanos)/float64(b.N)/1e3, "sql-us/op")
				b.ReportMetric(float64(path.bytes), "valkey-bytes")
			})
		}
	}
}
