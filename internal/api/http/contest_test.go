package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	apihttp "github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/contest"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/pagination"
)

type stubContestService struct {
	getOverviewFn        func(ctx context.Context) (contest.ContestOverview, error)
	captureScreenshotFn  func(ctx context.Context, characterID string, capture contest.ScreenshotCapture) (contest.Photo, error)
	listScreenshotFeedFn func(ctx context.Context, limit, offset int) (pagination.Page[contest.ScreenshotFeedEntry], error)
	listPhotosFn         func(ctx context.Context, characterID string) ([]contest.Photo, error)
	deletePhotoFn        func(ctx context.Context, characterID, photoID string) error
	enterContestFn       func(ctx context.Context, characterID, photoID, title string) (contest.ContestEntry, error)
	voteFn               func(ctx context.Context, voterCharacterID, entryID, comment string) (contest.ContestVote, error)
	getPastResultsFn     func(ctx context.Context) (*contest.ContestRound, []contest.ContestEntry, error)
	getLegendsFn         func(ctx context.Context, limit, offset int) (pagination.Page[contest.ContestLegend], error)
	settleContestFn      func(ctx context.Context, force bool) (contest.SettlementResult, error)
	reconcileFn          func(ctx context.Context) error
}

func (s *stubContestService) GetOverview(ctx context.Context) (contest.ContestOverview, error) {
	if s.getOverviewFn != nil {
		return s.getOverviewFn(ctx)
	}
	return contest.ContestOverview{}, nil
}

func (s *stubContestService) CaptureScreenshot(ctx context.Context, characterID string, capture contest.ScreenshotCapture) (contest.Photo, error) {
	if s.captureScreenshotFn != nil {
		return s.captureScreenshotFn(ctx, characterID, capture)
	}
	return contest.Photo{ID: "photo-1", CharacterID: characterID, Capture: capture}, nil
}

func (s *stubContestService) ListScreenshotFeed(ctx context.Context, limit, offset int) (pagination.Page[contest.ScreenshotFeedEntry], error) {
	if s.listScreenshotFeedFn != nil {
		return s.listScreenshotFeedFn(ctx, limit, offset)
	}
	return pagination.NewPage([]contest.ScreenshotFeedEntry{}, 0, limit, offset), nil
}

func (s *stubContestService) ListPhotos(ctx context.Context, characterID string) ([]contest.Photo, error) {
	if s.listPhotosFn != nil {
		return s.listPhotosFn(ctx, characterID)
	}
	return []contest.Photo{}, nil
}

func (s *stubContestService) DeletePhoto(ctx context.Context, characterID, photoID string) error {
	if s.deletePhotoFn != nil {
		return s.deletePhotoFn(ctx, characterID, photoID)
	}
	return nil
}

func (s *stubContestService) EnterContest(ctx context.Context, characterID, photoID, title string) (contest.ContestEntry, error) {
	if s.enterContestFn != nil {
		return s.enterContestFn(ctx, characterID, photoID, title)
	}
	return contest.ContestEntry{ID: "entry-1", CharacterID: characterID, Title: title}, nil
}

func (s *stubContestService) Vote(ctx context.Context, voterCharacterID, entryID, comment string) (contest.ContestVote, error) {
	if s.voteFn != nil {
		return s.voteFn(ctx, voterCharacterID, entryID, comment)
	}
	return contest.ContestVote{ID: "vote-1", EntryID: entryID, VoterCharacterID: voterCharacterID}, nil
}

func (s *stubContestService) GetPastResults(ctx context.Context) (*contest.ContestRound, []contest.ContestEntry, error) {
	if s.getPastResultsFn != nil {
		return s.getPastResultsFn(ctx)
	}
	return nil, []contest.ContestEntry{}, nil
}

func (s *stubContestService) GetLegends(ctx context.Context, limit, offset int) (pagination.Page[contest.ContestLegend], error) {
	if s.getLegendsFn != nil {
		return s.getLegendsFn(ctx, limit, offset)
	}
	return pagination.NewPage([]contest.ContestLegend{}, 0, limit, offset), nil
}

func (s *stubContestService) SettleContest(ctx context.Context, force bool) (contest.SettlementResult, error) {
	if s.settleContestFn != nil {
		return s.settleContestFn(ctx, force)
	}
	return contest.SettlementResult{}, nil
}

func (s *stubContestService) ReconcileSettlementSchedule(ctx context.Context) error {
	if s.reconcileFn != nil {
		return s.reconcileFn(ctx)
	}
	return nil
}

func TestContestPublicEndpoints(t *testing.T) {
	stub := &stubContestService{
		getOverviewFn: func(ctx context.Context) (contest.ContestOverview, error) {
			return contest.ContestOverview{
				MinEntries: 5,
				ActiveRound: &contest.ContestRound{
					Round:  1,
					Status: contest.StatusActive,
				},
			}, nil
		},
		getPastResultsFn: func(ctx context.Context) (*contest.ContestRound, []contest.ContestEntry, error) {
			round := contest.ContestRound{Round: 1, Status: contest.StatusSettled}
			return &round, []contest.ContestEntry{{ID: "e1", Title: "Past Winner", Ranking: 1}}, nil
		},
		getLegendsFn: func(ctx context.Context, limit, offset int) (pagination.Page[contest.ContestLegend], error) {
			return pagination.NewPage([]contest.ContestLegend{{Round: 1, Title: "Legendary"}}, 1, limit, offset), nil
		},
	}

	pService := &stubPlayerService{}
	cService := &stubCharacterService{}
	aService := &stubAdventureService{}
	sService := &stubShopService{}

	handler, err := apihttp.NewHandler(pService, cService, aService, sService, apihttp.WithContest(stub))
	if err != nil {
		t.Fatalf("NewHandler failed: %v", err)
	}
	server := httptest.NewServer(handler.Router())
	defer server.Close()

	// 1. GET /contest/venue
	resp, err := http.Get(server.URL + "/contest/venue")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /contest/venue failed: resp=%v, err=%v", resp, err)
	}
	var venue struct {
		MinEntries  int                   `json:"min_entries"`
		ActiveRound *contest.ContestRound `json:"active_round"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&venue); err != nil {
		t.Fatalf("failed to decode GET /contest/venue response: %v", err)
	}
	if venue.MinEntries != 5 || venue.ActiveRound == nil || venue.ActiveRound.Round != 1 {
		t.Fatalf("unexpected GET /contest/venue payload: %+v", venue)
	}

	// 2. GET /contest/past
	resp, err = http.Get(server.URL + "/contest/past")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /contest/past failed: resp=%v, err=%v", resp, err)
	}

	// 3. GET /contest/legends
	resp, err = http.Get(server.URL + "/contest/legends?limit=10&offset=0")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /contest/legends failed: resp=%v, err=%v", resp, err)
	}
	var page pagination.Page[contest.ContestLegend]
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if page.Limit != 10 || page.Offset != 0 {
		t.Errorf("unexpected pagination params: %+v", page)
	}
}

// Legacy contest.cgi:97-135 lists only titles and photos while voting is open,
// and no entry while the round is postponed.
func TestContestVenueHidesAuthorsVotesAndPostponedEntries(t *testing.T) {
	for _, postponed := range []bool{false, true} {
		stub := &stubContestService{getOverviewFn: func(context.Context) (contest.ContestOverview, error) {
			return contest.ContestOverview{ActiveEntries: []contest.OpenEntry{{ID: "e1", Title: "夕焼け"}}, EntryCount: 1, IsPostponed: postponed}, nil
		}}
		handler, err := apihttp.NewHandler(&stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{}, apihttp.WithContest(stub))
		if err != nil {
			t.Fatal(err)
		}
		for path, status := range map[string]int{"/contest/venue": http.StatusOK, "/contest/current": http.StatusNotFound} {
			w := httptest.NewRecorder()
			handler.Router().ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
			if w.Code != status {
				t.Fatalf("GET %s: %d, want %d", path, w.Code, status)
			}
			if status != http.StatusOK {
				continue
			}
			var venue struct {
				EntryCount int              `json:"entry_count"`
				Entries    []map[string]any `json:"active_entries"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &venue); err != nil {
				t.Fatal(err)
			}
			if venue.EntryCount != 1 || (len(venue.Entries) == 0) != postponed {
				t.Fatalf("postponed=%t: %s", postponed, w.Body)
			}
			for _, e := range venue.Entries {
				if len(e) != 3 || e["id"] != "e1" || e["title"] != "夕焼け" || e["capture"] == nil {
					t.Fatalf("open entry exposes more than id, title and capture: %v", e)
				}
			}
		}
	}
}

func TestContestCharacterEndpoints(t *testing.T) {
	player := coreplayer.Player{ID: "player-1", Username: "user1"}
	char := corecharacter.Character{ID: "char-1", PlayerID: player.ID, Name: "Hero"}

	playerSvc := &stubPlayerService{
		authenticateFn: func(ctx context.Context, sessionID string) (coreplayer.Player, error) {
			if sessionID == "valid-session" {
				return player, nil
			}
			return coreplayer.Player{}, coreplayer.ErrInvalidSession
		},
	}

	charSvc := &stubCharacterService{
		getFn: func(ctx context.Context, id string) (corecharacter.Character, error) {
			if id == char.ID {
				return char, nil
			}
			return corecharacter.Character{}, corecharacter.ErrNotFound
		},
	}

	stub := &stubContestService{
		listPhotosFn: func(ctx context.Context, characterID string) ([]contest.Photo, error) {
			return []contest.Photo{{ID: "p1", CharacterID: characterID, Capture: contest.ScreenshotCapture{Title: "Photo 1"}}}, nil
		},
		captureScreenshotFn: func(ctx context.Context, characterID string, capture contest.ScreenshotCapture) (contest.Photo, error) {
			return contest.Photo{ID: "p-new", CharacterID: characterID, Capture: capture}, nil
		},
		listScreenshotFeedFn: func(ctx context.Context, limit, offset int) (pagination.Page[contest.ScreenshotFeedEntry], error) {
			return pagination.NewPage([]contest.ScreenshotFeedEntry{{ID: "feed-1", Capture: contest.ScreenshotCapture{Title: "交流広場"}}}, 1, limit, offset), nil
		},
		deletePhotoFn: func(ctx context.Context, characterID, photoID string) error {
			if photoID == "forbidden-photo" {
				return contest.ErrForbidden
			}
			return nil
		},
		enterContestFn: func(ctx context.Context, characterID, photoID, title string) (contest.ContestEntry, error) {
			if title == "Consecutive" {
				return contest.ContestEntry{}, contest.ErrConsecutiveEntryDisallowed
			}
			if title == "QueueFailure" {
				return contest.ContestEntry{ID: "e-partial", CharacterID: characterID, Title: title}, fmt.Errorf("%w: queue unavailable", contest.ErrScheduleFailed)
			}
			return contest.ContestEntry{ID: "e-new", CharacterID: characterID, Title: title}, nil
		},

		voteFn: func(ctx context.Context, voterCharacterID, entryID, comment string) (contest.ContestVote, error) {
			if entryID == "already-voted" {
				return contest.ContestVote{}, contest.ErrAlreadyVoted
			}
			return contest.ContestVote{ID: "v-new", EntryID: entryID, VoterCharacterID: voterCharacterID}, nil
		},
	}

	handler, err := apihttp.NewHandler(playerSvc, charSvc, &stubAdventureService{}, &stubShopService{}, apihttp.WithContest(stub))
	if err != nil {
		t.Fatalf("NewHandler failed: %v", err)
	}
	server := httptest.NewServer(handler.Router())
	defer server.Close()

	client := &http.Client{}

	// Retired POST /characters/{id}/photos returns 404/405 without reaching CaptureScreenshot.
	req, _ := http.NewRequest(http.MethodPost, server.URL+"/characters/char-1/photos", bytes.NewReader([]byte(`{"title":"x"}`)))
	req.Header.Set("Authorization", "Bearer valid-session")
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil || (resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusMethodNotAllowed) {
		t.Fatalf("expected 404/405 for retired POST /characters/{id}/photos, got %d", resp.StatusCode)
	}

	// Anonymous GET /screenshots returns the public feed without character IDs.
	resp, err = client.Get(server.URL + "/screenshots?limit=5&offset=0")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK from GET /screenshots, got %d (err=%v)", resp.StatusCode, err)
	}
	var feedPage pagination.Page[contest.ScreenshotFeedEntry]
	if err := json.NewDecoder(resp.Body).Decode(&feedPage); err != nil {
		t.Fatalf("decode GET /screenshots failed: %v", err)
	}
	if feedPage.Total != 1 || len(feedPage.Items) != 1 || feedPage.Items[0].Capture.Title != "交流広場" {
		t.Fatalf("unexpected GET /screenshots payload: %+v", feedPage)
	}

	// 7. POST /contest/settle - Admin Auth Required
	settleBody, _ := json.Marshal(map[string]bool{"force": true})
	req, _ = http.NewRequest(http.MethodPost, server.URL+"/contest/settle", bytes.NewReader(settleBody))
	resp, err = client.Do(req)
	if err != nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for settle without admin key, got %d", resp.StatusCode)
	}
}

func TestSettleContestWithAdminKey(t *testing.T) {
	adminKey := "test-admin-secret-key"
	stub := &stubContestService{
		settleContestFn: func(ctx context.Context, force bool) (contest.SettlementResult, error) {
			return contest.SettlementResult{
				Round:             1,
				PrizesDistributed: true,
				EntryCount:        5,
			}, nil
		},
	}

	handler, err := apihttp.NewHandler(&stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{},
		apihttp.WithAdminAPIKey(adminKey),
		apihttp.WithContest(stub),
	)
	if err != nil {
		t.Fatalf("NewHandler failed: %v", err)
	}
	server := httptest.NewServer(handler.Router())
	defer server.Close()

	client := &http.Client{}
	settleBody, _ := json.Marshal(map[string]bool{"force": true})

	req, _ := http.NewRequest(http.MethodPost, server.URL+"/contest/settle", bytes.NewReader(settleBody))
	req.Header.Set("X-Admin-Key", adminKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK with admin key, got %d (err: %v)", resp.StatusCode, err)
	}
}

func TestSettleContest_ComposesOutcomeMessage(t *testing.T) {
	adminKey := "test-admin-secret-key"
	for _, tc := range []struct {
		name   string
		result contest.SettlementResult
		want   string
	}{
		{"postponed", contest.SettlementResult{Round: 1, Postponed: true, NextRound: 1, EntryCount: 3}, "Contest postponed and extended due to insufficient entries"},
		{"settled", contest.SettlementResult{Round: 1, PrizesDistributed: true, NextRound: 2, EntryCount: 6}, "Contest round 1 successfully settled with 6 entries"},
		{"preparing round started", contest.SettlementResult{Round: 1, NextRound: 1, EntryCount: 5}, "Contest round 1 successfully started with 5 entries"},
		{"empty active round closed", contest.SettlementResult{Round: 1, NextRound: 2, EntryCount: 7}, "Contest round 2 successfully started from preparing entries with 7 entries"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stub := &stubContestService{
				settleContestFn: func(ctx context.Context, force bool) (contest.SettlementResult, error) {
					return tc.result, nil
				},
			}
			handler, err := apihttp.NewHandler(&stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{},
				apihttp.WithAdminAPIKey(adminKey),
				apihttp.WithContest(stub),
			)
			if err != nil {
				t.Fatalf("NewHandler failed: %v", err)
			}
			req := httptest.NewRequest(http.MethodPost, "/contest/settle", nil)
			req.Header.Set("X-Admin-Key", adminKey)
			rec := httptest.NewRecorder()
			handler.Router().ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
			}
			var payload struct {
				Message    string `json:"message"`
				EntryCount int    `json:"entry_count"`
			}
			if err := json.NewDecoder(rec.Body).Decode(&payload); err != nil {
				t.Fatalf("decode response failed: %v", err)
			}
			if payload.Message != tc.want || payload.EntryCount != tc.result.EntryCount {
				t.Errorf("message = %q entry_count = %d, want %q %d", payload.Message, payload.EntryCount, tc.want, tc.result.EntryCount)
			}
		})
	}
}

func TestSettleContest_ScheduleFailure_Returns202WithWarning(t *testing.T) {
	var logBuf bytes.Buffer
	prevLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, nil)))
	t.Cleanup(func() { slog.SetDefault(prevLogger) })

	adminKey := "test-admin-secret-key"
	stub := &stubContestService{
		settleContestFn: func(ctx context.Context, force bool) (contest.SettlementResult, error) {
			return contest.SettlementResult{
				Round:             1,
				PrizesDistributed: true,
				EntryCount:        5,
			}, fmt.Errorf("%w: queue unavailable", contest.ErrScheduleFailed)
		},
	}

	handler, err := apihttp.NewHandler(&stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{},
		apihttp.WithAdminAPIKey(adminKey),
		apihttp.WithContest(stub),
	)
	if err != nil {
		t.Fatalf("NewHandler failed: %v", err)
	}
	server := httptest.NewServer(handler.Router())
	defer server.Close()

	client := &http.Client{}
	settleBody, _ := json.Marshal(map[string]bool{"force": true})

	req, _ := http.NewRequest(http.MethodPost, server.URL+"/contest/settle", bytes.NewReader(settleBody))
	req.Header.Set("X-Admin-Key", adminKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("expected 202 Accepted on schedule failure, got %d", resp.StatusCode)
	}

	var payload struct {
		Round             int    `json:"round"`
		PrizesDistributed bool   `json:"prizes_distributed"`
		Warning           string `json:"warning"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatalf("decode response failed: %v", err)
	}
	if payload.Round != 1 {
		t.Errorf("round = %d, want 1", payload.Round)
	}
	if !payload.PrizesDistributed {
		t.Errorf("expected prizes_distributed = true")
	}
	if payload.Warning != "contest settled, but settlement scheduling failed" {
		t.Errorf("warning = %q, want %q", payload.Warning, "contest settled, but settlement scheduling failed")
	}
	if strings.Contains(payload.Warning, "queue unavailable") {
		t.Errorf("warning leaked underlying error: %q", payload.Warning)
	}
	logged := logBuf.String()
	if !strings.Contains(logged, "contest settlement scheduling failed") || !strings.Contains(logged, "queue unavailable") {
		t.Errorf("expected scheduling error in server log, got %q", logged)
	}
}

func TestGetContestVenue_ReconcileFailure_Returns500(t *testing.T) {
	overviewCalls := 0
	stub := &stubContestService{
		reconcileFn: func(ctx context.Context) error {
			return fmt.Errorf("%w: queue unavailable", contest.ErrScheduleFailed)
		},
		getOverviewFn: func(ctx context.Context) (contest.ContestOverview, error) {
			overviewCalls++
			return contest.ContestOverview{}, nil
		},
	}

	handler, err := apihttp.NewHandler(&stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{},
		apihttp.WithContest(stub),
	)
	if err != nil {
		t.Fatalf("NewHandler failed: %v", err)
	}
	server := httptest.NewServer(handler.Router())
	defer server.Close()

	resp, err := http.Get(server.URL + "/contest/venue")
	if err != nil {
		t.Fatalf("GET /contest/venue failed: %v", err)
	}
	defer resp.Body.Close()

	// The public venue page self-heals the schedule before reading; a failure is not hidden.
	if resp.StatusCode != http.StatusInternalServerError || overviewCalls != 0 {
		t.Fatalf("expected 500 before reading the overview, got %d (overview calls=%d)", resp.StatusCode, overviewCalls)
	}
}

func TestSettleContest_NotReadyToSettle_ReconciliationFailure_Returns500(t *testing.T) {
	adminKey := "test-admin-secret-key"
	reconcileCalled := false
	stub := &stubContestService{
		settleContestFn: func(ctx context.Context, force bool) (contest.SettlementResult, error) {
			return contest.SettlementResult{}, contest.ErrContestNotReadyToSettle
		},
		reconcileFn: func(ctx context.Context) error {
			reconcileCalled = true
			return fmt.Errorf("%w: queue unavailable", contest.ErrScheduleFailed)
		},
	}

	handler, err := apihttp.NewHandler(&stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{},
		apihttp.WithAdminAPIKey(adminKey),
		apihttp.WithContest(stub),
	)
	if err != nil {
		t.Fatalf("NewHandler failed: %v", err)
	}
	server := httptest.NewServer(handler.Router())
	defer server.Close()

	client := &http.Client{}
	settleBody, _ := json.Marshal(map[string]bool{"force": false})

	req, _ := http.NewRequest(http.MethodPost, server.URL+"/contest/settle", bytes.NewReader(settleBody))
	req.Header.Set("X-Admin-Key", adminKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer resp.Body.Close()

	if !reconcileCalled {
		t.Fatalf("expected ReconcileSettlementSchedule to be called")
	}
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("expected 500 Internal Server Error on unready settlement reconciliation failure, got %d", resp.StatusCode)
	}
}

func TestSettleContest_NotReadyToSettle_ReconciliationSuccess_Returns400(t *testing.T) {
	adminKey := "test-admin-secret-key"
	reconcileCalled := false
	stub := &stubContestService{
		settleContestFn: func(ctx context.Context, force bool) (contest.SettlementResult, error) {
			return contest.SettlementResult{}, contest.ErrContestNotReadyToSettle
		},
		reconcileFn: func(ctx context.Context) error {
			reconcileCalled = true
			return nil
		},
	}

	handler, err := apihttp.NewHandler(&stubPlayerService{}, &stubCharacterService{}, &stubAdventureService{}, &stubShopService{},
		apihttp.WithAdminAPIKey(adminKey),
		apihttp.WithContest(stub),
	)
	if err != nil {
		t.Fatalf("NewHandler failed: %v", err)
	}
	server := httptest.NewServer(handler.Router())
	defer server.Close()

	client := &http.Client{}
	settleBody, _ := json.Marshal(map[string]bool{"force": false})

	req, _ := http.NewRequest(http.MethodPost, server.URL+"/contest/settle", bytes.NewReader(settleBody))
	req.Header.Set("X-Admin-Key", adminKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer resp.Body.Close()

	if !reconcileCalled {
		t.Fatalf("expected ReconcileSettlementSchedule to be called")
	}
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request on unready settlement when reconciliation succeeds, got %d", resp.StatusCode)
	}
}
