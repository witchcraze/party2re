package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/contest"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/home"
)

func (a *scenarioApp) setGold(hero string, gold int) {
	a.t.Helper()
	if _, err := a.db.ExecContext(context.Background(), `UPDATE characters SET money = ? WHERE id = ?`, gold, hero); err != nil {
		a.t.Fatal(err)
	}
}

// visit leaves the current facility for town and enters another one.
func (a *scenarioApp) visit(token, hero, destination string) scenarioContext {
	a.t.Helper()
	a.elapseActionWait(hero)
	c := a.context(token, hero)
	if c.Scene.LocationID != "town" {
		c = a.offered(token, hero, c, "scene_back", nil, http.StatusOK).Context
		a.elapseActionWait(hero)
	}
	return a.enter(token, hero, c, destination)
}

// rejectedByWait replays a command under the action wait it just started.
func (a *scenarioApp) rejectedByWait(token, hero, action string, params any) scenarioContext {
	a.t.Helper()
	rejected := a.command(token, hero, action, params, http.StatusConflict)
	if rejected.Error.Code != "ACTION_WAIT" {
		a.t.Fatalf("%s during the action wait: %+v", action, rejected.Error)
	}
	return rejected.Context
}

// homeView observes the owner's home, which shows the hand and the Depot.
func (a *scenarioApp) homeView(token, hero string) home.HomeView {
	a.t.Helper()
	view := sceneData[struct {
		View home.HomeView `json:"view"`
	}](a.t, a.visit(token, hero, "home")).View
	if view.Private == nil {
		a.t.Fatalf("own home lacks private facts: %+v", view)
	}
	return view
}

// heldItems counts the observed home items as source:definition.
func heldItems(view home.HomeView) map[string]int {
	held := map[string]int{}
	for _, it := range view.Private.Items {
		held[it.Source+":"+it.DefinitionID] += it.Quantity
	}
	return held
}

func (a *scenarioApp) assertHeld(step string, view home.HomeView, want map[string]int) {
	a.t.Helper()
	if got := heldItems(view); fmt.Sprint(got) != fmt.Sprint(want) {
		a.t.Fatalf("%s: held %v; want %v", step, got, want)
	}
}

func scenarioResult[T any](t *testing.T, out scenarioOutcome) T {
	t.Helper()
	var result T
	if err := json.Unmarshal(out.Result, &result); err != nil {
		t.Fatalf("%v: %s", err, out.Result)
	}
	return result
}

// TestGameplayScenario_TavernMealAndRaffle eats for raffle coupons, spends
// them, then arranges and cancels a delivery.
func TestGameplayScenario_TavernMealAndRaffle(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	token, hero := a.register()

	type tavernData struct {
		Menu []struct {
			ID      string `json:"id"`
			Price   int    `json:"price"`
			Tickets int    `json:"tickets"`
		} `json:"menu"`
		IsFull   bool            `json:"is_full"`
		Delivery json.RawMessage `json:"delivery"`
	}
	tavern := a.visit(token, hero, "tavern")
	// The starting 200 G buys コーヒー: 3 coupons (bar.cgi:24).
	var meal string
	for _, m := range sceneData[tavernData](t, tavern).Menu {
		if m.Price == 200 && m.Tickets == 3 {
			meal = m.ID
			break
		}
	}
	if meal == "" || tavern.Character.Gold != 200 || tavern.offers("tavern_delivery_cancel") {
		t.Fatalf("tavern: %+v %s", tavern.Character, tavern.Scene.Data)
	}
	params := map[string]any{"item_id": meal}
	ate := a.offered(token, hero, tavern, "tavern_order", params, http.StatusOK).Context
	if ate.Character.Gold != 0 || !sceneData[tavernData](t, ate).IsFull {
		t.Fatalf("meal: gold %d %s", ate.Character.Gold, ate.Scene.Data)
	}
	if c := a.rejectedByWait(token, hero, "tavern_order", params); c.Character.Gold != 0 {
		t.Fatalf("rejected meal cost gold: %+v", c.Character)
	}

	// An order is only charged on delivery (bar.cgi:134-158).
	a.elapseActionWait(hero)
	reserved := a.offered(token, hero, a.context(token, hero), "tavern_delivery_reserve", params, http.StatusOK).Context
	if reserved.Character.Gold != 0 || string(sceneData[tavernData](t, reserved).Delivery) == "null" {
		t.Fatalf("delivery: gold %d %s", reserved.Character.Gold, reserved.Scene.Data)
	}
	a.elapseActionWait(hero)
	a.restart()
	canceled := a.offered(token, hero, a.context(token, hero), "tavern_delivery_cancel", nil, http.StatusOK).Context
	if d := sceneData[tavernData](t, canceled); string(d.Delivery) != "null" || !d.IsFull || canceled.offers("tavern_delivery_cancel") {
		t.Fatalf("canceled delivery: %s", canceled.Scene.Data)
	}

	type lotteryData struct {
		Tickets int `json:"tickets"`
		Cost    int `json:"cost"`
	}
	hall := a.visit(token, hero, "lottery")
	if d := sceneData[lotteryData](t, hall); d.Tickets != 3 || d.Cost != 3 {
		t.Fatalf("raffle hall: %+v", d)
	}
	drawn := a.offered(token, hero, hall, "lottery_raffle", nil, http.StatusOK)
	prize := scenarioResult[struct {
		Prize struct {
			ItemID string `json:"item_definition_id"`
		} `json:"prize"`
	}](t, drawn).Prize.ItemID
	if d := sceneData[lotteryData](t, drawn.Context); d.Tickets != 0 {
		t.Fatalf("coupons after the draw: %+v", d)
	}
	// A prize goes to the empty hand, a miss gives nothing (lot.cgi:115-143).
	want := map[string]int{}
	if prize != "" {
		want["inventory:"+prize] = 1
	}
	a.assertHeld("raffle", a.homeView(token, hero), want)
}

// TestGameplayScenario_PlantationHarvest sows, fertilizes and harvests a plot.
func TestGameplayScenario_PlantationHarvest(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	token, hero := a.register()

	type entry struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Price int    `json:"price"`
	}
	type gardenData struct {
		Plot        json.RawMessage `json:"plot"`
		Status      string          `json:"status"`
		Seeds       []entry         `json:"seeds"`
		Fertilizers []entry         `json:"fertilizers"`
	}
	find := func(entries []entry, name string) string {
		t.Helper()
		i := slices.IndexFunc(entries, func(e entry) bool { return e.Name == name })
		if i < 0 {
			t.Fatalf("%s is not offered: %+v", name, entries)
		}
		return entries[i].ID
	}

	// 赤の種 costs 50 G and あぶらかす 150 G (plantation.cgi:19,31).
	garden := a.visit(token, hero, "plantation")
	seed := map[string]any{"seed_id": find(sceneData[gardenData](t, garden).Seeds, "赤の種")}
	sown := a.offered(token, hero, garden, "plantation_sow", seed, http.StatusOK).Context
	if sown.Character.Gold != 150 || sceneData[gardenData](t, sown).Plot == nil {
		t.Fatalf("sown: gold %d %s", sown.Character.Gold, sown.Scene.Data)
	}
	if c := a.rejectedByWait(token, hero, "plantation_sow", seed); c.Character.Gold != 150 {
		t.Fatalf("rejected sowing cost gold: %+v", c.Character)
	}
	a.elapseActionWait(hero)
	fertilizer := map[string]any{"fertilizer_id": find(sceneData[gardenData](t, sown).Fertilizers, "あぶらかす")}
	fed := a.offered(token, hero, a.context(token, hero), "plantation_fertilize", fertilizer, http.StatusOK).Context
	if fed.Character.Gold != 0 {
		t.Fatalf("fertilized: gold %d", fed.Character.Gold)
	}

	// The crop waits for the next day; age it in its store.
	if _, err := a.db.ExecContext(context.Background(), `UPDATE plantation_plots SET matures_at = NOW() - INTERVAL 1 DAY WHERE character_id = ?`, hero); err != nil {
		t.Fatal(err)
	}
	a.elapseActionWait(hero)
	a.restart()
	harvested := a.offered(token, hero, a.context(token, hero), "plantation_harvest", nil, http.StatusOK)
	result := scenarioResult[struct {
		Withered bool `json:"withered"`
		Yields   []struct {
			ItemID   string `json:"item_id"`
			Quantity int    `json:"quantity"`
		} `json:"yields"`
	}](t, harvested)
	if sceneData[gardenData](t, harvested.Context).Plot != nil {
		t.Fatalf("harvest left the plot: %s", harvested.Context.Scene.Data)
	}
	// This fertilizer adds no yield, so a crop that did not wither is one item:
	// No. 16-20 or No. 2-3 (plantation.cgi:19,31,215-270).
	want := map[string]int{}
	if !result.Withered {
		crops := []string{"item-016", "item-017", "item-018", "item-019", "item-020", "item-002", "item-003"}
		if len(result.Yields) != 1 || result.Yields[0].Quantity != 1 || !slices.Contains(crops, result.Yields[0].ItemID) {
			t.Fatalf("yields: %+v", result.Yields)
		}
		want["depot:"+result.Yields[0].ItemID] = 1
	}
	a.assertHeld("harvest", a.homeView(token, hero), want)
}

// TestGameplayScenario_ChapelPrayer prays once; the prayer stands across restarts.
func TestGameplayScenario_ChapelPrayer(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	token, hero := a.register()

	type blessing struct {
		Type string `json:"type"`
		Name string `json:"name"`
	}
	type chapelData struct {
		Blessing struct {
			Active string `json:"active_blessing"`
		} `json:"blessing"`
		Available []blessing `json:"available_blessings"`
	}
	chapel := a.visit(token, hero, "chapel")
	d := sceneData[chapelData](t, chapel)
	// chapel.cgi:17-25 lists five prayers.
	if d.Blessing.Active != "NONE" || len(d.Available) != 5 || d.Available[1].Name != "強くなりたい" {
		t.Fatalf("chapel: %+v", d)
	}
	a.offered(token, hero, chapel, "chapel_pray", map[string]any{"blessing": d.Available[1].Type}, http.StatusOK)
	other := map[string]any{"blessing": d.Available[0].Type}
	a.rejectedByWait(token, hero, "chapel_pray", other)
	a.elapseActionWait(hero)
	a.restart()
	if got := sceneData[chapelData](t, a.context(token, hero)).Blessing; got.Active != d.Available[1].Type {
		t.Fatalf("standing prayer: %+v", got)
	}
}

// TestGameplayScenario_OracleShop buys a costume and a home wallpaper.
func TestGameplayScenario_OracleShop(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	token, hero := a.register()
	a.setGold(hero, 1300)

	type wallpaper struct {
		Name  string `json:"name"`
		Price int    `json:"price"`
	}
	type oracleData struct {
		Costumes []struct {
			ItemNo int `json:"item_no"`
			Price  int `json:"price"`
		} `json:"available_costumes"`
		Wallpapers []wallpaper `json:"available_wallpapers"`
	}
	shop := a.visit(token, hero, "oracle")
	d := sceneData[oracleData](t, shop)
	if len(d.Costumes) == 0 || d.Costumes[0].Price != 300 {
		t.Fatalf("costumes: %+v", d.Costumes)
	}
	costume := map[string]any{"item_no": d.Costumes[0].ItemNo}
	bought := a.offered(token, hero, shop, "oracle_buy", costume, http.StatusOK).Context
	if bought.Character.Gold != 1000 {
		t.Fatalf("costume: gold %d", bought.Character.Gold)
	}
	if c := a.rejectedByWait(token, hero, "oracle_buy", costume); c.Character.Gold != 1000 {
		t.Fatalf("rejected purchase cost gold: %+v", c.Character)
	}
	i := slices.IndexFunc(d.Wallpapers, func(w wallpaper) bool { return w.Price == 1000 })
	if i < 0 {
		t.Fatalf("wallpapers: %+v", d.Wallpapers)
	}
	a.elapseActionWait(hero)
	papered := a.offered(token, hero, a.context(token, hero), "oracle_wallpaper", map[string]any{"wallpaper": d.Wallpapers[i].Name}, http.StatusOK).Context
	if papered.Character.Gold != 0 {
		t.Fatalf("wallpaper: gold %d", papered.Character.Gold)
	}
	a.restart()
	view := a.homeView(token, hero)
	if view.Home.BgImg != d.Wallpapers[i].Name+".gif" {
		t.Fatalf("home wallpaper: %q", view.Home.BgImg)
	}
	// The costume goes to the empty hand (goods.cgi:71-80).
	a.assertHeld("costume", view, map[string]int{fmt.Sprintf("inventory:item-%03d", d.Costumes[0].ItemNo): 1})
}

// TestGameplayScenario_AltarOfRebirth offers six orbs, wakes the phoenix and
// takes its gift.
func TestGameplayScenario_AltarOfRebirth(t *testing.T) {
	t.Parallel()
	// The phoenix's presence is server-wide.
	a := newIsolatedScenarioApp(t)
	ctx := context.Background()
	token, hero := a.register()

	// Orbs No. 60-65 drop from play; each is offered by using it at home.
	var orbs []item.Instance
	for no := 60; no <= 65; no++ {
		orb, err := item.NewInstance(fmt.Sprintf("item-%03d", no), 1)
		if err != nil {
			t.Fatal(err)
		}
		orbs = append(orbs, orb)
	}
	if _, err := database.CreateTestDepot(ctx, a.db, hero, 1, orbs); err != nil {
		t.Fatal(err)
	}
	view := a.homeView(token, hero)
	if len(view.Private.Items) != 6 {
		t.Fatalf("orbs at home: %+v", view.Private.Items)
	}
	for _, it := range view.Private.Items {
		a.elapseActionWait(hero)
		a.offered(token, hero, a.context(token, hero), "home_item_use", map[string]any{"instance_id": it.InstanceID, "source": it.Source}, http.StatusOK)
	}

	type altarData struct {
		OrbCount  int  `json:"orb_count"`
		Awakened  bool `json:"ramia_awakened"`
		Available []struct {
			ID string `json:"id"`
		} `json:"available_items"`
	}
	altar := a.visit(token, hero, "altar")
	if d := sceneData[altarData](t, altar); d.OrbCount != 6 || d.Awakened {
		t.Fatalf("altar with six orbs: %+v", d)
	}
	woken := a.offered(token, hero, altar, "altar_pray", nil, http.StatusOK).Context
	d := sceneData[altarData](t, woken)
	// The gifts are items No. 66-69 (reborn.cgi:19).
	if !d.Awakened || len(d.Available) != 4 || d.Available[0].ID != "item-066" {
		t.Fatalf("awakened altar: %+v", d)
	}
	wish := map[string]any{"item_id": d.Available[0].ID}
	if c := a.rejectedByWait(token, hero, "altar_wish", wish); !sceneData[altarData](t, c).Awakened {
		t.Fatalf("rejected wish spent the awakening: %s", c.Scene.Data)
	}
	a.elapseActionWait(hero)
	a.restart()
	granted := a.offered(token, hero, a.context(token, hero), "altar_wish", wish, http.StatusOK).Context
	// One gift clears the orbs (reborn.cgi:103-114).
	if d := sceneData[altarData](t, granted); d.OrbCount != 0 || d.Awakened {
		t.Fatalf("altar after the wish: %+v", d)
	}
	a.assertHeld("gift", a.homeView(token, hero), map[string]int{"inventory:item-066": 1})
}

// TestGameplayScenario_WishingWell exchanges SP for maximum HP.
func TestGameplayScenario_WishingWell(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	token, hero := a.register()
	// SP comes from level-ups.
	if _, err := a.db.ExecContext(context.Background(), `UPDATE characters SET sp = 5 WHERE id = ?`, hero); err != nil {
		t.Fatal(err)
	}
	well := a.visit(token, hero, "wishingwell")
	params := map[string]any{"stat": "mhp", "sp": 3}
	a.offered(token, hero, well, "wishingwell_exchange", params, http.StatusOK)
	a.rejectedByWait(token, hero, "wishingwell_exchange", params)
	a.elapseActionWait(hero)
	a.restart()
	// Each SP gives 2 maximum HP (sp_change.cgi:58,83-85).
	if c := a.context(token, hero); c.Character.MaxHP != well.Character.MaxHP+6 {
		t.Fatalf("maximum HP %d -> %d", well.Character.MaxHP, c.Character.MaxHP)
	}
	a.assertRowCount(`SELECT COUNT(*) FROM characters WHERE id = ? AND sp = 2`, hero, 1)
}

// TestGameplayScenario_CasinoSlotAndPrize spins the slot and trades coins for a prize.
func TestGameplayScenario_CasinoSlotAndPrize(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	token, hero := a.register()
	a.setGold(hero, 101*20)

	coins := func(c scenarioContext) int64 { return sceneData[casinoSceneData](t, c).Menu.Coins }
	floor := a.visit(token, hero, "casino")
	bought := a.offered(token, hero, floor, "casino_exchange", map[string]any{"coins": 101}, http.StatusOK).Context
	if bought.Character.Gold != 0 || coins(bought) != 101 {
		t.Fatalf("exchange: gold %d coins %d", bought.Character.Gold, coins(bought))
	}
	a.elapseActionWait(hero)
	spun := a.offered(token, hero, a.context(token, hero), "casino_slot", map[string]any{"bet": 1}, http.StatusOK)
	payout := scenarioResult[struct {
		Payout int64 `json:"payout_coins"`
	}](t, spun).Payout
	if coins(spun.Context) != 100+payout {
		t.Fatalf("spin: coins %d, payout %d", coins(spun.Context), payout)
	}

	// 100 coins buy item No. 4, which goes to the Depot (casino.cgi:45).
	prize := map[string]any{"cost_coins": 100, "count": 1}
	traded := a.offered(token, hero, spun.Context, "casino_prize_exchange", prize, http.StatusOK).Context
	if coins(traded) != payout {
		t.Fatalf("prize: coins %d, want %d", coins(traded), payout)
	}
	if c := a.rejectedByWait(token, hero, "casino_prize_exchange", prize); coins(c) != payout {
		t.Fatalf("rejected exchange spent coins: %d", coins(c))
	}
	a.restart()
	a.assertHeld("prize", a.homeView(token, hero), map[string]int{"depot:item-004": 1})
}

// TestGameplayScenario_ContestVote fills a contest round to its quorum and votes in it.
func TestGameplayScenario_ContestVote(t *testing.T) {
	t.Parallel()
	// Contest rounds are server-wide.
	a := newIsolatedScenarioApp(t)
	a.adminKey = "scenario-admin-contest"
	a.restart()

	var token, hero string
	for i := range contest.MinEntriesForContest {
		token, hero = a.register()
		hall := a.visit(token, hero, "contest")
		// ＠すくしょ>題名 titles the capture (lib/system.cgi:165-183).
		shot := a.offered(token, hero, hall, "place_screenshot", map[string]any{"title": "思い出"}, http.StatusOK)
		photo := scenarioResult[struct {
			Photo contest.Photo `json:"photo"`
		}](t, shot).Photo
		if photo.Capture.Title != "思い出" {
			t.Fatalf("capture: %+v", photo.Capture)
		}
		a.elapseActionWait(hero)
		a.offered(token, hero, shot.Context, "contest_enter", map[string]any{"photo_id": photo.ID, "title": fmt.Sprintf("作品%d", i)}, http.StatusOK)
	}
	a.callWithHeaders("", http.MethodPost, "/contest/settle", `{"force":true}`, map[string]string{"X-Admin-Key": a.adminKey}, http.StatusOK, nil)

	a.elapseActionWait(hero)
	open := a.context(token, hero)
	entries := sceneData[struct {
		Entries []contest.ContestEntry `json:"active_entries"`
	}](t, open).Entries
	if len(entries) != contest.MinEntriesForContest {
		t.Fatalf("entries open for voting: %+v", entries)
	}
	params := map[string]any{"entry_id": entries[0].ID, "comment": "すてき"}
	a.offered(token, hero, open, "contest_vote", params, http.StatusOK)
	if deadline := a.actionWaitDeadline(hero); deadline != -2 {
		t.Fatalf("private vote retained wait: %d", deadline)
	}
	a.restart()
	a.context(token, hero)
	a.assertRowCount(`SELECT COALESCE(SUM(votes), 0) FROM contest_entries WHERE id = ?`, entries[0].ID, 1)
	a.assertRowCount(`SELECT COUNT(*) FROM contest_votes WHERE voter_character_id = ?`, hero, 1)
}
