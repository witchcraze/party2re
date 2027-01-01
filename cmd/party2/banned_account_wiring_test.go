package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/assets"
	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/item"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/costume"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/exile"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/socialtest"
	"github.com/witchcraze/party2re/internal/testutil/valkeytest"
)

type stubActiveNameChars struct {
	byName map[string]corecharacter.Character
	err    error
}

func (s stubActiveNameChars) FindByName(_ context.Context, name string) (corecharacter.Character, error) {
	if s.err != nil {
		return corecharacter.Character{}, s.err
	}
	c, ok := s.byName[name]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

type stubActiveNamePlayers struct {
	byID map[string]coreplayer.Player
	err  error
}

func (s stubActiveNamePlayers) FindByID(_ context.Context, id string) (coreplayer.Player, error) {
	if s.err != nil {
		return coreplayer.Player{}, s.err
	}
	p, ok := s.byID[id]
	if !ok {
		return coreplayer.Player{}, coreplayer.ErrPlayerNotFound
	}
	return p, nil
}

func TestActiveCharacterNames(t *testing.T) {
	ctx := context.Background()
	bannedAt := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	chars := stubActiveNameChars{byName: map[string]corecharacter.Character{
		"Active":  {ID: "c1", PlayerID: "p1", Name: "Active"},
		"Banned":  {ID: "c2", PlayerID: "p2", Name: "Banned"},
		"Orphan":  {ID: "c3", PlayerID: "p3", Name: "Orphan"},
		"Failing": {ID: "c4", PlayerID: "p4", Name: "Failing"},
	}}
	players := stubActiveNamePlayers{byID: map[string]coreplayer.Player{
		"p1": {ID: "p1"},
		"p2": {ID: "p2", BannedAt: &bannedAt},
	}}
	lookup := activeCharacterNames{characters: chars, players: players}

	got, err := lookup.FindByName(ctx, "Active")
	if err != nil || got.ID != "c1" {
		t.Fatalf("active lookup = %+v, %v", got, err)
	}
	for _, name := range []string{"Banned", "Orphan", "Unknown"} {
		if _, err := lookup.FindByName(ctx, name); !errors.Is(err, corecharacter.ErrNotFound) {
			t.Fatalf("%s lookup err = %v, want ErrNotFound", name, err)
		}
	}
	storageErr := errors.New("player db down")
	failingLookup := activeCharacterNames{characters: chars, players: stubActiveNamePlayers{err: storageErr}}
	if _, err := failingLookup.FindByName(ctx, "Failing"); !errors.Is(err, storageErr) {
		t.Fatalf("failing player lookup err = %v, want %v", err, storageErr)
	}
}

func TestSoftBannedAccounts_ProductionWiring_Integration(t *testing.T) {
	db := database.OpenTestDB(t)
	ctx := context.Background()
	valkeyClient := testutil.OpenValkey(t)
	cfg, err := ConfigFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Admin.APIKey = "test-admin-key"
	cfg.ActionWait = 0
	// Population cap is outside this test; keep registration independent of shared DB rows.
	cfg.Player.MaxPlayers = 0
	library, err := assets.Open(nil)
	if err != nil {
		t.Fatal(err)
	}
	app, err := wireApp(db, valkeyClient, library, cfg, logging.Nop())
	if err != nil {
		t.Fatal(err)
	}
	router := app.handler.Router()

	tokenRepo, err := database.NewPlayerAPITokenRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	charRepo, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	suffix := id.New()[:4]
	nameA, nameB, nameC := "BA"+suffix, "AB"+suffix, "RC"+suffix

	register := func(name, referrerID string) (playerID, charID, token string) {
		t.Helper()
		body := `{"username":"` + name + `","password":"password-1234567890","job_id":"job-01","gender":"m"`
		if referrerID != "" {
			body += `,"referrer_character_id":"` + referrerID + `"`
		}
		body += `}`
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/players", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("register %s: %d %s", name, rec.Code, rec.Body.String())
		}
		var reg struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &reg); err != nil {
			t.Fatal(err)
		}
		ch, err := charRepo.FindByPlayerID(ctx, reg.ID)
		if err != nil {
			t.Fatal(err)
		}
		tok, rawToken, err := coreplayer.NewAPIToken(reg.ID, nil, time.Now().UTC())
		if err != nil {
			t.Fatal(err)
		}
		if err := tokenRepo.Save(ctx, tok); err != nil {
			t.Fatal(err)
		}
		return reg.ID, ch.ID, rawToken
	}

	playerA, charA, _ := register(nameA, "")
	playerB, charB, tokenB := register(nameB, "")
	var playerC string

	t.Cleanup(func() {
		ids := []string{playerA, playerB}
		if playerC != "" {
			ids = append(ids, playerC)
		}
		for _, pid := range ids {
			for _, q := range []string{
				"DELETE FROM player_api_tokens WHERE player_id = ?",
				"DELETE FROM character_delivery_notices WHERE character_id IN (SELECT id FROM characters WHERE player_id = ?)",
				"DELETE FROM character_pending_remittances WHERE character_id IN (SELECT id FROM characters WHERE player_id = ?)",
				"DELETE FROM depot_items WHERE character_id IN (SELECT id FROM characters WHERE player_id = ?)",
				"DELETE FROM character_depots WHERE character_id IN (SELECT id FROM characters WHERE player_id = ?)",
				"DELETE FROM character_memories WHERE character_id IN (SELECT id FROM characters WHERE player_id = ?)",
				"DELETE FROM character_activity WHERE character_id IN (SELECT id FROM characters WHERE player_id = ?)",
				"DELETE FROM character_profiles WHERE character_id IN (SELECT id FROM characters WHERE player_id = ?)",
				"DELETE FROM exile_votes WHERE voter_id IN (SELECT id FROM characters WHERE player_id = ?)",
				"DELETE FROM exile_petitions WHERE applicant_id IN (SELECT id FROM characters WHERE player_id = ?)",
				"DELETE FROM exile_petitions WHERE target_id IN (SELECT id FROM characters WHERE player_id = ?)",
				"DELETE FROM weekly_job_changes WHERE character_id IN (SELECT id FROM characters WHERE player_id = ?)",
				"DELETE FROM character_jobs WHERE character_id IN (SELECT id FROM characters WHERE player_id = ?)",
				"DELETE FROM inventory_items WHERE character_id IN (SELECT id FROM characters WHERE player_id = ?)",
				"DELETE FROM characters WHERE player_id = ?",
				"DELETE FROM players WHERE id = ?",
			} {
				if _, err := db.ExecContext(ctx, q, pid); err != nil {
					t.Error(err)
				}
			}
		}
		for _, n := range []string{nameA, nameB, nameC} {
			if _, err := db.ExecContext(ctx, "DELETE FROM news_articles WHERE title = ?", "新しい冒険者「"+n+"」さんが旅立ちました。"); err != nil {
				t.Error(err)
			}
		}
		if _, err := db.ExecContext(ctx, "DELETE FROM news_articles WHERE category = 'exile' AND title LIKE ?", nameB+"から%に対する追放申請%"); err != nil {
			t.Error(err)
		}
	})

	// Soft-ban Player A via admin endpoint.
	banRec := httptest.NewRecorder()
	banReq := httptest.NewRequest(http.MethodPost, "/admin/players/"+playerA+"/ban", nil)
	banReq.Header.Set("X-Admin-Key", cfg.Admin.APIKey)
	router.ServeHTTP(banRec, banReq)
	if banRec.Code != http.StatusOK {
		t.Fatalf("ban A: %d %s", banRec.Code, banRec.Body.String())
	}

	// 1. GET /characters/{A}/trajectory -> 404
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/characters/"+charA+"/trajectory", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("banned trajectory status = %d, want 404: %s", rec.Code, rec.Body.String())
	}

	// 2. GET /characters/{A}/profile -> 404
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/characters/"+charA+"/profile", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("banned profile status = %d, want 404: %s", rec.Code, rec.Body.String())
	}

	for id, want := range map[string]int{charA: http.StatusNotFound, charB: http.StatusOK} {
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/characters/"+id+"/monster-book", nil))
		if rec.Code != want {
			t.Fatalf("monster book status = %d, want %d: %s", rec.Code, want, rec.Body.String())
		}
	}

	postAction := func(action, params string) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/characters/"+charB+"/actions", strings.NewReader(`{"action":"`+action+`","params":`+params+`}`))
		req.Header.Set("Authorization", "Bearer "+tokenB)
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)
		return rec
	}

	// 3. player_inspect targeting soft-banned A falls back to self (B).
	rec = postAction("player_inspect", `{"target_character_name":"`+nameA+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("player_inspect status = %d: %s", rec.Code, rec.Body.String())
	}
	var inspectResp struct {
		Result struct {
			CharacterID string `json:"character_id"`
			Self        bool   `json:"self"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &inspectResp); err != nil {
		t.Fatal(err)
	}
	if inspectResp.Result.CharacterID != charB || !inspectResp.Result.Self {
		t.Fatalf("player_inspect banned target = %+v, want self (%s)", inspectResp.Result, charB)
	}

	// 4. Registration with referrer_character_id pointing to banned A succeeds without delivering item-023.
	playerC, _, _ = register(nameC, charA)
	var depotItems, notices int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM depot_items WHERE character_id = ?", charA).Scan(&depotItems); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM character_delivery_notices WHERE character_id = ?", charA).Scan(&notices); err != nil {
		t.Fatal(err)
	}
	if depotItems != 0 || notices != 0 {
		t.Fatalf("banned referrer received referral reward: depot_items=%d notices=%d", depotItems, notices)
	}

	// 5. #4605: place_whisper addressing banned A returns RECIPIENT_NOT_FOUND.
	rec = postAction("place_whisper", `{"recipient_name":"`+nameA+`","text":"hello"}`)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"RECIPIENT_NOT_FOUND"`) {
		t.Fatalf("place_whisper to banned A: %d %s", rec.Code, rec.Body.String())
	}

	// #4605: scene_home naming banned A behaves as an unknown name (falls back to own home).
	bannedHomeRec := postAction("scene_home", `{"owner_name":"`+nameA+`"}`)
	if bannedHomeRec.Code != http.StatusOK {
		t.Fatalf("scene_home banned: %d %s", bannedHomeRec.Code, bannedHomeRec.Body.String())
	}
	var homeResp struct {
		Result struct {
			Destination string `json:"destination"`
		} `json:"result"`
		Context struct {
			Scene struct {
				Data struct {
					View struct {
						Owner struct {
							ID string `json:"id"`
						} `json:"owner"`
						IsOwner bool `json:"is_owner"`
					} `json:"view"`
				} `json:"data"`
			} `json:"scene"`
		} `json:"context"`
	}
	if err := json.Unmarshal(bannedHomeRec.Body.Bytes(), &homeResp); err != nil {
		t.Fatal(err)
	}
	if homeResp.Result.Destination != "home" || homeResp.Context.Scene.Data.View.Owner.ID != charB || !homeResp.Context.Scene.Data.View.IsOwner {
		t.Fatalf("scene_home banned = %+v, want fallback to own home (%s)", homeResp, charB)
	}

	// 6. #4605: depot_send_money and depot_send_item to banned A return RECIPIENT_NOT_FOUND with sender state unchanged.
	if _, err := db.ExecContext(ctx, "UPDATE characters SET money = 600000 WHERE id = ?", charB); err != nil {
		t.Fatal(err)
	}
	invRepo, err := database.NewInventoryRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	inv, err := invRepo.FindByCharacterID(ctx, charB)
	if err != nil {
		t.Fatal(err)
	}
	inst := item.Instance{ID: id.New(), DefinitionID: "item-001", Quantity: 1}
	if err := inv.Add(inst); err != nil {
		t.Fatal(err)
	}
	if err := invRepo.Save(ctx, inv); err != nil {
		t.Fatal(err)
	}
	if backRec := postAction("scene_enter", `{"destination":"town"}`); backRec.Code != http.StatusOK {
		t.Fatalf("return to town: %d %s", backRec.Code, backRec.Body.String())
	}
	navRec := postAction("scene_enter", `{"destination":"depot"}`)
	if navRec.Code != http.StatusOK {
		t.Fatalf("navigate depot: %d %s", navRec.Code, navRec.Body.String())
	}

	for _, tc := range []struct {
		action string
		params string
	}{
		{"depot_send_money", `{"recipient_name":"` + nameA + `","amount":1000}`},
		{"depot_send_item", `{"recipient_name":"` + nameA + `","item_id":"` + inst.ID + `"}`},
	} {
		rec = postAction(tc.action, tc.params)
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"RECIPIENT_NOT_FOUND"`) {
			t.Fatalf("%s to banned A: %d %s", tc.action, rec.Code, rec.Body.String())
		}
	}
	var moneyB int
	if err := db.QueryRowContext(ctx, "SELECT money FROM characters WHERE id = ?", charB).Scan(&moneyB); err != nil {
		t.Fatal(err)
	}
	if moneyB != 600000 {
		t.Fatalf("sender money changed to %d, want 600000", moneyB)
	}
	invAfter, err := invRepo.FindByCharacterID(ctx, charB)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := invAfter.Find(inst.ID); !ok {
		t.Fatal("sender item disappeared after refused depot_send_item")
	}
	var remittances int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM character_pending_remittances WHERE character_id = ?", charA).Scan(&remittances); err != nil {
		t.Fatal(err)
	}
	if remittances != 0 {
		t.Fatalf("banned recipient received remittance: %d", remittances)
	}

	// 7. #4605: Renaming to a banned character's name is still refused as taken.
	core, err := newCoreServices(db, valkeytest.NewMockClient())
	if err != nil {
		t.Fatal(err)
	}
	charSvc, err := character.NewService(core.charRepo, socialtest.Character(),
		character.WithTransactionProvider(core.txProvider),
		character.WithTransactionRunner(core.economy),
		character.WithPlayerReader(core.playerRepo),
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := charSvc.ChangeName(ctx, charB, nameA); !errors.Is(err, character.ErrNameAlreadyTaken) {
		t.Fatalf("ChangeName to banned name err = %v, want ErrNameAlreadyTaken", err)
	}

	// 8. #4732: GET /homes/{id} and HasHome hide soft-banned owners while serving active owners.
	for id, want := range map[string]int{charA: http.StatusNotFound, charB: http.StatusOK} {
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/homes/"+id, nil))
		if rec.Code != want {
			t.Fatalf("GET /homes/%s status = %d, want %d: %s", id, rec.Code, want, rec.Body.String())
		}
	}
	econ, err := newEconServices(db, core)
	if err != nil {
		t.Fatal(err)
	}
	soc, err := newSocServices(db, core, econ, valkeyClient, logging.Nop())
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := soc.home.HasHome(ctx, charB, charA); err != nil || ok {
		t.Fatalf("HasHome(banned) = (%t, %v), want (false, nil)", ok, err)
	}
	if ok, err := soc.home.HasHome(ctx, charB, charB); err != nil || !ok {
		t.Fatalf("HasHome(active) = (%t, %v), want (true, nil)", ok, err)
	}

	// 9. #4732: active weekly job-change ranking excludes soft-banned accounts from entries and total.
	rankingRepo, err := database.NewRankingRepository(db, costume.NewMemoryCostumeRepository())
	if err != nil {
		t.Fatal(err)
	}
	_, totalBefore, err := rankingRepo.GetActiveWeeklyJobChangeRanking(ctx, 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO weekly_job_changes (character_id, change_count) VALUES (?, 99), (?, 50)`, charA, charB); err != nil {
		t.Fatal(err)
	}
	wjcEntries, totalAfter, err := rankingRepo.GetActiveWeeklyJobChangeRanking(ctx, 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	if totalAfter != totalBefore+1 {
		t.Fatalf("weekly-job-change total = %d, want %d (banned row must not be counted)", totalAfter, totalBefore+1)
	}
	var sawA, sawB bool
	for _, e := range wjcEntries {
		if e.CharacterID == charA {
			sawA = true
		}
		if e.CharacterID == charB {
			sawB = true
		}
	}
	if sawA || !sawB {
		t.Fatalf("weekly-job-change entries sawBanned=%t sawActive=%t, want false/true", sawA, sawB)
	}

	// 10. #4732: wired exile_petition rejects soft-banned targets while accepting active targets.
	if _, err := db.ExecContext(ctx, `UPDATE characters SET job_level = ? WHERE id = ?`, exile.MinJobLevel, charB); err != nil {
		t.Fatal(err)
	}
	if backRec := postAction("scene_enter", `{"destination":"town"}`); backRec.Code != http.StatusOK {
		t.Fatalf("return to town for exile: %d %s", backRec.Code, backRec.Body.String())
	}
	if exileNav := postAction("scene_enter", `{"destination":"exile"}`); exileNav.Code != http.StatusOK {
		t.Fatalf("navigate exile: %d %s", exileNav.Code, exileNav.Body.String())
	}
	rec = postAction("exile_petition", `{"target_name":"`+nameA+`","reason":"banned target test"}`)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"EXILE_TARGET_NOT_FOUND"`) {
		t.Fatalf("exile_petition(banned) = %d %s, want 404 EXILE_TARGET_NOT_FOUND", rec.Code, rec.Body.String())
	}
	rec = postAction("exile_petition", `{"target_name":"`+nameC+`","reason":"active target test"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("exile_petition(active) = %d %s, want 200", rec.Code, rec.Body.String())
	}
}
