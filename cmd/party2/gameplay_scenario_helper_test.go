package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/helperquest"
	"github.com/witchcraze/party2re/internal/id"
)

// A new server's board has one request for whoever opens it, and the same one
// after a restart.
func TestGameplayScenario_FirstHelperQuest(t *testing.T) {
	t.Parallel()
	a := newIsolatedScenarioApp(t)
	token, hero := a.register()
	type helperData struct {
		Quests []helperquest.Quest `json:"quests"`
	}
	entered := a.command(token, hero, "scene_enter", map[string]any{"destination": "helper"}, http.StatusOK).Context
	first := sceneData[helperData](t, entered).Quests
	if len(first) != 1 {
		t.Fatalf("new board: %+v", first)
	}
	a.restart()
	a.elapseActionWait(hero)
	again := a.command(token, hero, "presence_refresh", map[string]any{}, http.StatusOK).Context
	if got := sceneData[helperData](t, again).Quests; !reflect.DeepEqual(got, first) {
		t.Fatalf("board after a restart: %+v, want %+v", got, first)
	}
}

func TestGameplayScenario_HelperQuestCompletion(t *testing.T) {
	t.Parallel()
	a := newIsolatedScenarioApp(t)
	ctx := context.Background()
	token, hero := a.register()

	// The first request of an empty board is drawn at random, so seed an ordinary
	// one and its materials. helper.cgi:22-31,181-211 permits 3 herbs for item 128.
	now := time.Now().UTC().Truncate(time.Second)
	quest := helperquest.Quest{
		ID: id.New(), Title: "いざというときの備えその1", Kind: helperquest.KindItem,
		TargetID: "item-001", TargetName: "薬草", RequiredCount: 3, RewardItemID: "item-128",
		CreatedAt: now, ExpiresAt: now.Add(6 * 24 * time.Hour),
	}
	quests, err := database.NewHelperRepository(a.db)
	if err != nil {
		t.Fatal(err)
	}
	if err := quests.Save(ctx, quest); err != nil {
		t.Fatal(err)
	}
	material, err := item.NewInstance("item-001", 4)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreateTestDepot(ctx, a.db, hero, 0, []item.Instance{material}); err != nil {
		t.Fatal(err)
	}
	depots, err := database.NewDepotRepository(a.db)
	if err != nil {
		t.Fatal(err)
	}

	assertAssets := func(materials, rewards, helpCount int) {
		t.Helper()
		dep, err := depots.FindByCharacterID(ctx, hero)
		if err != nil {
			t.Fatal(err)
		}
		if dep.Quantity("item-001") != materials || dep.Quantity("item-128") != rewards || len(dep.Items) != 1+rewards {
			t.Fatalf("stored Depot: %+v; want %d herbs and %d rewards", dep, materials, rewards)
		}
		var gold, deposit, storedHelpCount int
		if err := a.db.QueryRowContext(ctx, `SELECT money, deposit, help_count FROM characters WHERE id = ?`, hero).
			Scan(&gold, &deposit, &storedHelpCount); err != nil {
			t.Fatal(err)
		}
		if gold != 200 || deposit != 0 || storedHelpCount != helpCount {
			t.Fatalf("stored character: gold=%d deposit=%d help_count=%d; want 200/0/%d", gold, deposit, storedHelpCount, helpCount)
		}
		if _, err := quests.FindByID(ctx, quest.ID); errors.Is(err, helperquest.ErrQuestNotFound) != (helpCount == 1) {
			t.Fatalf("stored request after %d completions: %v", helpCount, err)
		}
	}
	type helperData struct {
		Quests []helperquest.Quest `json:"quests"`
	}
	type depotData struct {
		Items []struct {
			DefinitionID string `json:"definition_id"`
			Quantity     int    `json:"quantity"`
		} `json:"items"`
	}
	assertBoard := func(observed scenarioContext, want []helperquest.Quest) {
		t.Helper()
		stored, err := quests.List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if observed.Scene.LocationID != "helper" || !reflect.DeepEqual(sceneData[helperData](t, observed).Quests, want) || !reflect.DeepEqual(stored, want) {
			t.Fatalf("board: observed=%+v stored=%+v; want %+v", observed.Scene, stored, want)
		}
	}

	board := a.enter(token, hero, a.context(token, hero), "helper")
	assertBoard(board, []helperquest.Quest{quest})
	assertAssets(4, 0, 0)
	params := map[string]any{"quest_id": sceneData[helperData](t, board).Quests[0].ID}
	completed := a.offered(token, hero, board, "helper_complete", params, http.StatusOK)
	var result struct {
		CompletedQuest *helperquest.Quest  `json:"completed_quest"`
		Renewed        []helperquest.Quest `json:"renewed"`
	}
	if err := json.Unmarshal(completed.Result, &result); err != nil {
		t.Fatal(err)
	}
	if result.CompletedQuest == nil || result.CompletedQuest.ID != quest.ID || len(result.Renewed) != 0 {
		t.Fatalf("completion result: %s", completed.Result)
	}
	// helper.cgi:111-120 consumes three, sends one reward and replaces the request.
	assertAssets(1, 1, 1)
	replacement := sceneData[helperData](t, completed.Context).Quests
	if len(replacement) != 1 || replacement[0].ID == "" || replacement[0].ID == quest.ID {
		t.Fatalf("request was not replaced: %+v", replacement)
	}
	assertBoard(completed.Context, replacement)

	// Explicit negative replay uses the previously observed ID. The common wait
	// must reject before feature execution and leave the board and assets intact.
	rejected := a.command(token, hero, "helper_complete", params, http.StatusConflict)
	if rejected.Error.Code != "ACTION_WAIT" {
		t.Fatalf("completion during action wait: %+v", rejected)
	}
	assertBoard(rejected.Context, replacement)
	assertAssets(1, 1, 1)
	a.elapseActionWait(hero)
	a.restart()
	for range 2 {
		assertBoard(a.context(token, hero), replacement)
		assertAssets(1, 1, 1)
	}

	town := a.offered(token, hero, a.context(token, hero), "scene_back", nil, http.StatusOK).Context
	depot := sceneData[depotData](t, a.enter(token, hero, town, "depot"))
	quantities := map[string]int{}
	for _, it := range depot.Items {
		quantities[it.DefinitionID] += it.Quantity
	}
	if !reflect.DeepEqual(quantities, map[string]int{"item-001": 1, "item-128": 1}) {
		t.Fatalf("observed Depot: %+v", depot.Items)
	}
	assertAssets(1, 1, 1)
}
