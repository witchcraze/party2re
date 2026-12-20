package ranking_test

import (
	"context"
	"testing"

	"github.com/witchcraze/party2re/internal/ranking"
)

func TestPlayerList_ReadsOnlyThePublishedSnapshot(t *testing.T) {
	ctx := context.Background()
	repo := newMockRepo()
	repo.playerList = []ranking.PlayerListEntry{{CharacterID: "a"}, {CharacterID: "b"}, {CharacterID: "c"}}
	publisher, err := ranking.NewService(repo)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := ranking.NewService(repo) // has no memory of the publication, so it decodes the stored row
	if err != nil {
		t.Fatal(err)
	}

	page, err := publisher.GetPlayerList(ctx, 2, 0)
	if err != nil || page.Entries == nil || len(page.Entries) != 0 || page.Total != 0 || page.IsSnapshot {
		t.Fatalf("before publication: %+v, %v", page, err)
	}
	if err := publisher.RefreshSnapshot(ctx, ranking.RankingTypePlayerList); err != nil {
		t.Fatal(err)
	}
	repo.playerList = nil // a later live change must not show
	for name, svc := range map[string]*ranking.Service{"publisher": publisher, "stored": stored} {
		page, err := svc.GetPlayerList(ctx, 2, 2)
		if err != nil || len(page.Entries) != 1 || page.Entries[0].CharacterID != "c" || page.Total != 3 || page.Limit != 2 || page.Offset != 2 || !page.IsSnapshot {
			t.Fatalf("%s: second page: %+v, %v", name, page, err)
		}
	}
}
