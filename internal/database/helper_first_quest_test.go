package database_test

import (
	"context"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/helperquest"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/socialtest"
)

// seconds draws the second of every choice: an ordinary armor request.
type seconds struct{}

func (seconds) Intn(n int) (int, error) { return min(1, n-1), nil }

// The original's board had a file that its administrator supplied and that is
// lost. One request on an empty board stands in for it: the exchange is one for
// one, so a board that starts empty would stay empty for good (#5095).
func TestEmptyHelperBoardStartsWithOneQuest(t *testing.T) {
	db := database.CreateTestDatabase(t, "players", "characters", "character_depots", "depot_items", "helper_quests", "helper_board_lock")
	ctx := context.Background()
	quests, err := database.NewHelperRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	chars, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	depots, err := database.NewDepotRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	service := socialtest.NewHelperQuest(t, quests, chars, socialtest.Guilds{}, database.NewTransactionProvider(db), helperquest.WithMonsterLookup(testutil.MonsterNameLookup(t)), helperquest.WithDepotRepository(depots))
	service.SetRandomSource(seconds{})
	now := time.Now().UTC().Truncate(time.Second)
	only := func() helperquest.Quest {
		t.Helper()
		board, err := service.ListQuests(ctx, now)
		if err != nil || len(board) != 1 {
			t.Fatalf("board: %+v, %v; want one request", board, err)
		}
		return board[0]
	}

	for range 2 { // the second time it is there already
		if err := service.EnsureQuest(ctx, now); err != nil {
			t.Fatal(err)
		}
	}
	first := only()
	if !first.ExpiresAt.Equal(now.Add(6 * 24 * time.Hour)) {
		t.Fatalf("first request ends at %v", first.ExpiresAt)
	}

	char, err := database.CreateTestCharacter(ctx, db, "FirstHelper")
	if err != nil {
		t.Fatal(err)
	}
	var materials []item.Instance
	for range first.RequiredCount {
		it, err := item.NewInstance(first.TargetID, 1)
		if err != nil {
			t.Fatal(err)
		}
		materials = append(materials, it)
	}
	if _, err := database.CreateTestDepot(ctx, db, char.ID, 10, materials); err != nil {
		t.Fatal(err)
	}
	if _, err := service.CompleteQuest(ctx, char.ID, first.ID, now); err != nil {
		t.Fatal(err)
	}
	next := only()
	if next.ID == first.ID {
		t.Fatal("the first request was not exchanged for the next one")
	}
	if err := service.EnsureQuest(ctx, now); err != nil || only().ID != next.ID {
		t.Fatalf("the next request was touched: %v", err)
	}
}

// Visitors who arrive at once, on one server or several, create one request.
func TestConcurrentVisitorsStartOneHelperQuest(t *testing.T) {
	db := database.CreateTestDatabase(t, "helper_quests", "helper_board_lock")
	quests, err := database.NewHelperRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for range 5 {
		if _, err := db.ExecContext(ctx, "DELETE FROM helper_quests"); err != nil {
			t.Fatal(err)
		}
		res := testutil.RunConcurrentStressTest(t, testutil.ConcurrencyStressConfig{Workers: 8, OpsPerWorker: 2}, func(int, int) error {
			// A service of its own stands for another server.
			service := socialtest.NewHelperQuest(t, quests, socialtest.Characters{}, socialtest.Guilds{}, database.NewTransactionProvider(db), helperquest.WithMonsterLookup(testutil.MonsterNameLookup(t)))
			return service.EnsureQuest(ctx, time.Now().UTC())
		})
		board, err := quests.List(ctx)
		if err != nil || len(board) != 1 || res.Failures != 0 {
			t.Fatalf("board: %d requests, %d failures, %v", len(board), res.Failures, err)
		}
	}
}
