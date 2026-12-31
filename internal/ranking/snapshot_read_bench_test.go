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

	"github.com/witchcraze/party2re/internal/costume"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/ranking"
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

// BenchmarkPublishedBoards compares reading a published board from SQL and from memory.
// A read operation is one burst of simultaneous requests; percentiles are per request.
// Use it to judge a cache in Valkey: add its paths beside these, run 5 trials of 200 bursts of 20 and 100
// requests, and decline when SQL takes under half of the median time, when p95 improves by less than 30%,
// or when a query, an index or a copy in this process does the same.
func BenchmarkPublishedBoards(b *testing.B) {
	ctx := context.Background()
	db := database.CreateTestDatabase(b, "ranking_snapshots")
	sqlRepo, err := database.NewRankingRepository(db, costume.NewMemoryCostumeRepository())
	if err != nil {
		b.Fatal(err)
	}
	board, err := json.Marshal(rankedEntries(seqIDs("character-", 10)...))
	if err != nil {
		b.Fatal(err)
	}
	for _, snapshot := range []ranking.RankingSnapshot{
		syntheticPlayerList(b),
		{RankingType: ranking.RankingTypeHelper, SnapshotData: string(board), TotalCount: 10, CalculatedAt: time.Unix(0, 0).UTC(), UpdatedAt: time.Unix(0, 0).UTC()},
	} {
		if err := sqlRepo.SaveSnapshot(ctx, snapshot); err != nil {
			b.Fatal(err)
		}
	}
	playerList := func(column string) func(*ranking.Service) (int, error) {
		return func(svc *ranking.Service) (int, error) {
			page, err := svc.GetPlayerList(ctx, column, false, benchPage, 0)
			return len(page.Entries), err
		}
	}
	helper := func(svc *ranking.Service) (int, error) {
		page, err := svc.GetHelperRanking(ctx, benchPage, 0)
		return len(page.Entries), err
	}

	for _, path := range []struct {
		name string
		read func(*ranking.Service) (int, error)
		want int
		warm bool
	}{
		{"players/sql", playerList(""), benchPage, false},
		{"players/memory", playerList(""), benchPage, true},
		{"players-sorted/memory", playerList("character_name"), benchPage, true},
		{"helper/sql", helper, 10, false},
		{"helper/memory", helper, 10, true},
	} {
		for _, clients := range []int{20, 100} {
			b.Run(fmt.Sprintf("%s/clients=%d", path.name, clients), func(b *testing.B) {
				repo := &timedSnapshots{Repository: sqlRepo}
				b.ReportAllocs()
				var latencies []time.Duration
				var calls, nanos int64
				b.ResetTimer()
				b.StopTimer()
				for range b.N {
					// A new service holds no board yet, as after a restart.
					svc, err := ranking.NewService(repo, ranking.WithTransactionProvider(database.NewTransactionProvider(db)))
					if err != nil {
						b.Fatal(err)
					}
					if path.warm {
						if _, err := path.read(svc); err != nil {
							b.Fatal(err)
						}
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
							got, err := path.read(svc)
							burst[i] = time.Since(began)
							if err == nil && got != path.want {
								err = fmt.Errorf("got %d entries", got)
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
				}
				slices.Sort(latencies)
				b.ReportMetric(float64(latencies[len(latencies)/2].Nanoseconds())/1e3, "p50-us")
				b.ReportMetric(float64(latencies[len(latencies)*95/100].Nanoseconds())/1e3, "p95-us")
				b.ReportMetric(float64(calls)/float64(b.N), "sql/op")
				b.ReportMetric(float64(nanos)/float64(b.N)/1e3, "sql-us/op")
			})
		}
	}
}
