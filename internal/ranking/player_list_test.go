package ranking_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/ranking"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

func TestPlayerList_ReadsOnlyThePublishedSnapshot(t *testing.T) {
	ctx := context.Background()
	repo := newMockRepo()
	repo.playerList = []ranking.PlayerListEntry{{CharacterID: "a"}, {CharacterID: "b"}, {CharacterID: "c"}}
	publisher, err := ranking.NewService(repo, ranking.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	stored, err := ranking.NewService(repo, ranking.WithTransactionProvider(txtest.Passthrough{})) // has no memory of the publication, so it decodes the stored row
	if err != nil {
		t.Fatal(err)
	}

	page, err := publisher.GetPlayerList(ctx, "", false, 2, 0)
	if err != nil || page.Entries == nil || len(page.Entries) != 0 || page.Total != 0 || page.IsSnapshot {
		t.Fatalf("before publication: %+v, %v", page, err)
	}
	if err := publisher.RefreshSnapshot(ctx, ranking.RankingTypePlayerList); err != nil {
		t.Fatal(err)
	}
	repo.playerList = nil // a later live change must not show
	for name, svc := range map[string]*ranking.Service{"publisher": publisher, "stored": stored} {
		page, err := svc.GetPlayerList(ctx, "", false, 2, 2)
		if err != nil || len(page.Entries) != 1 || page.Entries[0].CharacterID != "c" || page.Total != 3 || page.Limit != 2 || page.Offset != 2 || !page.IsSnapshot {
			t.Fatalf("%s: second page: %+v, %v", name, page, err)
		}
	}
}

func TestPlayerList_SortsTheWholeListByAColumn(t *testing.T) {
	ctx := context.Background()
	early, late := time.Unix(100, 0), time.Unix(200, 0)
	repo := newMockRepo()
	repo.playerList = []ranking.PlayerListEntry{
		{CharacterID: "a", CharacterName: "bob", Gold: 5, JobID: "job-01", SP: 9, LastSavedAt: &late},
		{CharacterID: "b", CharacterName: "Cid", Gold: 10, JobID: "job-01", SP: 10},
		{CharacterID: "c", CharacterName: "Ann", Gold: 5, JobID: "job-01", SP: 9, LastSavedAt: &early},
		{CharacterID: "d", CharacterName: "dan", Gold: 5, JobID: "job-01", SP: 9, LastSavedAt: &early},
	}
	svc, err := ranking.NewService(repo, ranking.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RefreshSnapshot(ctx, ranking.RankingTypePlayerList); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		column     string
		descending bool
		want       string // ties keep the opening order in both directions
	}{
		{"gold", false, "acdb"},
		{"gold", true, "bacd"},
		{"character_name", false, "cabd"},
		{"job_name", false, "bacd"}, // the printed SP compares as text: (10) before (9)
		{"last_saved_at", false, "bcda"},
		{"last_saved_at", true, "acdb"},
		{"", false, "abcd"}, // and sorting left the published list alone
	} {
		got := ""
		for offset := 0; offset < 4; offset += 2 {
			page, err := svc.GetPlayerList(ctx, tc.column, tc.descending, 2, offset)
			if err != nil || len(page.Entries) != 2 || page.Total != 4 || !page.IsSnapshot {
				t.Fatalf("%s at %d: %+v, %v", tc.column, offset, page, err)
			}
			got += page.Entries[0].CharacterID + page.Entries[1].CharacterID
		}
		if got != tc.want {
			t.Errorf("%s descending=%t: %s, want %s", tc.column, tc.descending, got, tc.want)
		}
	}
	if _, err := svc.GetPlayerList(ctx, "character_id", false, 2, 0); !errors.Is(err, ranking.ErrInvalidPlayerListColumn) {
		t.Fatalf("unknown column: %v", err)
	}
}
