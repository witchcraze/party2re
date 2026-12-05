package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	apihttp "github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/bank"
	"github.com/witchcraze/party2re/internal/contest"
	"github.com/witchcraze/party2re/internal/pagination"
)

func TestGameplayScenario_PlaceScreenshotContestEntryAndPublicFeed(t *testing.T) {
	t.Parallel()
	a := newIsolatedScenarioApp(t)
	_, bobName, _, bobID := a.registerAccount(true)
	_, heroName, token, heroID := a.registerAccount(true)

	// 1. Move to a facility with a place log (bank), speak publicly, whisper, and speak again.
	bankCtx := a.enter(token, heroID, a.context(token, heroID), "bank")
	if bankCtx.Scene.LocationID != "bank" {
		t.Fatalf("expected bank scene, got %q", bankCtx.Scene.LocationID)
	}
	a.offered(token, heroID, bankCtx, "place_say", map[string]any{"text": "first public"}, http.StatusOK)
	a.offered(token, heroID, bankCtx, "place_whisper", map[string]any{"recipient_name": bobName, "text": "secret whisper"}, http.StatusOK)
	a.offered(token, heroID, bankCtx, "place_say", map[string]any{"text": "second public"}, http.StatusOK)

	// 2. Capture screenshot via Gateway (wait-free $mes path, captures server title, members, and non-whisper logs).
	shotCmd := a.offered(token, heroID, a.context(token, heroID), "place_screenshot", nil, http.StatusOK)
	var shotRes apihttp.ScreenshotResult
	if err := json.Unmarshal(shotCmd.Result, &shotRes); err != nil {
		t.Fatalf("decode ScreenshotResult: %v", err)
	}
	if shotRes.Message != "スクリーンショットをとりました" || shotCmd.Context.Character.ActionWaitMS != 0 {
		t.Fatalf("unexpected screenshot result/wait: %+v wait=%d", shotRes, shotCmd.Context.Character.ActionWaitMS)
	}
	if shotRes.Photo.Capture.Title != "銀行" || len(shotRes.Photo.Capture.Members) != 2 ||
		shotRes.Photo.Capture.Members[0].Name != bank.NPCName || shotRes.Photo.Capture.Members[1].Name != heroName {
		t.Fatalf("unexpected capture header/members: %+v", shotRes.Photo.Capture)
	}
	if len(shotRes.Photo.Capture.Logs) != 2 || shotRes.Photo.Capture.Logs[0].Text != "second public" || shotRes.Photo.Capture.Logs[1].Text != "first public" {
		t.Fatalf("unexpected captured logs (whisper must be excluded): %+v", shotRes.Photo.Capture.Logs)
	}

	// 3. Return to town, enter the contest hall, submit the captured photo, and add an NG capture.
	townCtx := a.offered(token, heroID, shotCmd.Context, "scene_back", nil, http.StatusOK).Context
	a.elapseActionWait(heroID)
	contestCtx := a.enter(token, heroID, townCtx, "contest")
	a.offered(token, heroID, contestCtx, "contest_enter", map[string]any{
		"photo_id": shotRes.Photo.ID,
		"title":    "銀行の思い出",
	}, http.StatusOK)
	a.elapseActionWait(heroID)

	// Verify contest scene observation lists the captured photo and active/preparing state.
	var observedContest struct {
		Scene struct {
			Data struct {
				Photos []contest.Photo `json:"photos"`
			} `json:"data"`
		} `json:"scene"`
	}
	a.call(token, http.MethodGet, "/api/v1/characters/"+heroID+"/context", "", http.StatusOK, &observedContest)
	if len(observedContest.Scene.Data.Photos) != 1 || observedContest.Scene.Data.Photos[0].ID != shotRes.Photo.ID {
		t.Fatalf("unexpected contest scene photos: %+v", observedContest.Scene.Data.Photos)
	}

	// 4. NG capture (5 matches) stays in personal album but is excluded from the public feed.
	a.offered(token, heroID, a.context(token, heroID), "place_say", map[string]any{"text": "死殺呪しねコロス"}, http.StatusOK)
	ngCmd := a.offered(token, heroID, a.context(token, heroID), "place_screenshot", nil, http.StatusOK)
	var ngRes apihttp.ScreenshotResult
	if err := json.Unmarshal(ngCmd.Result, &ngRes); err != nil {
		t.Fatal(err)
	}
	a.call(token, http.MethodGet, "/api/v1/characters/"+heroID+"/context", "", http.StatusOK, &observedContest)
	if len(observedContest.Scene.Data.Photos) != 2 {
		t.Fatalf("expected NG photo in personal album (2 total), got %d", len(observedContest.Scene.Data.Photos))
	}

	// 5. Anonymous GET /screenshots exposes only the non-NG capture without character IDs.
	req := httptest.NewRequest(http.MethodGet, "/screenshots?limit=10&offset=0", nil)
	if a.remoteAddr != "" {
		req.RemoteAddr = a.remoteAddr
	}
	rec := httptest.NewRecorder()
	a.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /screenshots status=%d body=%s", rec.Code, rec.Body.String())
	}
	rawFeed := rec.Body.String()
	if strings.Contains(rawFeed, heroID) || strings.Contains(rawFeed, bobID) {
		t.Fatalf("public screenshot feed leaked character ID: %s", rawFeed)
	}
	var feedPage pagination.Page[contest.ScreenshotFeedEntry]
	if err := json.Unmarshal(rec.Body.Bytes(), &feedPage); err != nil {
		t.Fatal(err)
	}
	if feedPage.Total != 1 || len(feedPage.Items) != 1 || feedPage.Items[0].Capture.Title != "銀行" {
		t.Fatalf("unexpected public screenshot feed: %+v", feedPage)
	}

	// 6. Retired POST /characters/{id}/photos returns 404/405.
	retiredReq := httptest.NewRequest(http.MethodPost, "/characters/"+heroID+"/photos", strings.NewReader(`{"title":"x"}`))
	retiredReq.Header.Set("Authorization", "Bearer "+token)
	retiredReq.Header.Set("Content-Type", "application/json")
	if a.remoteAddr != "" {
		retiredReq.RemoteAddr = a.remoteAddr
	}
	retiredRec := httptest.NewRecorder()
	a.router.ServeHTTP(retiredRec, retiredReq)
	if retiredRec.Code != http.StatusNotFound && retiredRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 404/405 for retired POST /characters/{id}/photos, got %d", retiredRec.Code)
	}

	// 7. Deleting via contest_photo_delete removes from personal album while keeping contest entry and public feed intact.
	a.offered(token, heroID, a.context(token, heroID), "contest_photo_delete", map[string]any{"photo_id": ngRes.Photo.ID}, http.StatusOK)
	a.call(token, http.MethodGet, "/api/v1/characters/"+heroID+"/context", "", http.StatusOK, &observedContest)
	if len(observedContest.Scene.Data.Photos) != 1 {
		t.Fatalf("expected 1 remaining photo after delete, got %d", len(observedContest.Scene.Data.Photos))
	}
}
