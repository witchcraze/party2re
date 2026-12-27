package ranking_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/witchcraze/party2re/internal/ranking"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type countingSnapshotRepo struct {
	*mockRankingRepository
	reads atomic.Int64
	gate  chan struct{}
}

func (r *countingSnapshotRepo) GetSnapshot(ctx context.Context, t ranking.RankingType) (ranking.RankingSnapshot, error) {
	r.reads.Add(1)
	if r.gate != nil {
		<-r.gate
	}
	return r.mockRankingRepository.GetSnapshot(ctx, t)
}

func TestPublishedBoard_ServedFromMemoryUntilNextPublication(t *testing.T) {
	ctx := context.Background()
	repo := &countingSnapshotRepo{mockRankingRepository: newMockRepo()}
	repo.playerList = []ranking.PlayerListEntry{{CharacterID: "first"}}
	now := time.Date(2026, 8, 28, 0, 0, 0, 0, time.UTC)
	svc, err := ranking.NewService(repo, ranking.WithNowFunc(func() time.Time { return now }), ranking.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"first", "second"} {
		repo.playerList = []ranking.PlayerListEntry{{CharacterID: want}}
		if err := svc.RefreshAllSnapshots(ctx); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			page, err := svc.GetPlayerList(ctx, "", false, 10, 0)
			if err != nil || len(page.Entries) != 1 || page.Entries[0].CharacterID != want {
				t.Fatalf("want %s, got %+v, %v", want, page, err)
			}
			now = now.Add(6 * 24 * time.Hour)
		}
	}
	if got := repo.reads.Load(); got != 0 {
		t.Fatalf("published boards were read from SQL %d times", got)
	}
}

func TestPublishedBoard_ConcurrentFirstReadsShareOneQuery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		repo := &countingSnapshotRepo{mockRankingRepository: newMockRepo(), gate: make(chan struct{})}
		repo.snapshots[ranking.RankingTypePlayerList] = ranking.RankingSnapshot{RankingType: ranking.RankingTypePlayerList, SnapshotData: `[{"character_id":"c"}]`, TotalCount: 1}
		svc, err := ranking.NewService(repo, ranking.WithTransactionProvider(txtest.Passthrough{}))
		if err != nil {
			t.Fatal(err)
		}
		errs := make([]error, 25)
		var wg sync.WaitGroup
		for i := range errs {
			wg.Go(func() {
				page, err := svc.GetPlayerList(t.Context(), "", false, 10, 0)
				if err == nil && len(page.Entries) != 1 {
					err = errors.New("short page")
				}
				errs[i] = err
			})
		}
		synctest.Wait() // every reader is now blocked, on the query or on the reader running it
		if got := repo.reads.Load(); got != 1 {
			t.Errorf("first reads issued %d queries, want 1", got)
		}
		close(repo.gate)
		wg.Wait()
		if err := errors.Join(errs...); err != nil {
			t.Fatal(err)
		}
	})
}

// lostReplyTx commits but reports an error, as when the connection drops during COMMIT.
type lostReplyTx struct{ err error }

func (l *lostReplyTx) RunInTx(ctx context.Context, fn func(context.Context) error) error {
	if err := fn(ctx); err != nil {
		return err
	}
	return l.err
}

func TestPublishedBoard_ReloadsAfterUnknownCommit(t *testing.T) {
	ctx := context.Background()
	repo := newMockRepo()
	now := time.Date(2026, 10, 10, 15, 0, 0, 0, time.UTC)
	repo.weeklyRotationDue = now
	tx := &lostReplyTx{}
	svc, err := ranking.NewService(repo, ranking.WithNowFunc(func() time.Time { return now }), ranking.WithTransactionProvider(tx))
	if err != nil {
		t.Fatal(err)
	}
	publish := func(id string) error {
		repo.helperRankings = rankedEntries(id)
		repo.weeklyJobChangeRankings = rankedEntries(id)
		_, weeklyErr := svc.RotateWeeklyJobChangeRanking(ctx)
		return errors.Join(weeklyErr, svc.RefreshSnapshot(ctx, ranking.RankingTypeHelper))
	}
	assertServed := func(want string) {
		t.Helper()
		for name, get := range map[string]func(context.Context, int, int) (ranking.RankingPage[ranking.CharacterRankingEntry], error){
			"helper": svc.GetHelperRanking, "weekly": svc.GetWeeklyJobChangeRanking,
		} {
			page, err := get(ctx, 10, 0)
			if err != nil || len(page.Entries) != 1 || page.Entries[0].CharacterID != want {
				t.Fatalf("%s: want %s, got %+v, %v", name, want, page, err)
			}
		}
	}
	if err := publish("old"); err != nil {
		t.Fatal(err)
	}
	assertServed("old")

	now = now.AddDate(0, 0, 7)
	tx.err = errors.New("connection lost during commit")
	if err := publish("new"); !errors.Is(err, tx.err) {
		t.Fatalf("got %v", err)
	}
	assertServed("new")
}
