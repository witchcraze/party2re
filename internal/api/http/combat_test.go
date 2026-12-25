package http_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	apihttp "github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/challenge"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	corejob "github.com/witchcraze/party2re/internal/core/job"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/runhost"
)

type stubChallengeService struct {
	apihttp.QuestRunLister
	enterSoloFn      func(ctx context.Context, player, actor, key, name, stageID string, speed int) (runhost.Receipt, error)
	enterPartyFn     func(ctx context.Context, player, actor, partyID string) (runhost.Receipt, error)
	hallOfFameFn     func(ctx context.Context, tierID string) (*challenge.HallOfFameEntry, error)
	listHallOfFameFn func(context.Context) ([]challenge.HallOfFameEntry, error)
}

func (s *stubChallengeService) Enroll(ctx context.Context, player, key string, a runhost.Admission) (runhost.Receipt, error) {
	if s.enterSoloFn != nil {
		return s.enterSoloFn(ctx, player, a.ActorID, key, a.Name, a.StageID, a.Speed)
	}
	return runhost.Receipt{}, nil
}
func (s *stubChallengeService) EnterParty(ctx context.Context, player, actor, partyID string) (runhost.Receipt, error) {
	if s.enterPartyFn != nil {
		return s.enterPartyFn(ctx, player, actor, partyID)
	}
	return runhost.Receipt{}, nil
}
func (s *stubChallengeService) ReplayParty(context.Context, string, string, string) (*runhost.Receipt, error) {
	return nil, nil
}
func (s *stubChallengeService) ReplaySolo(context.Context, string, string, runhost.Admission) (*runhost.Receipt, error) {
	return nil, nil
}
func (s *stubChallengeService) ListTiers() []challenge.ChallengeTier {
	return []challenge.ChallengeTier{{ID: "novice", Name: "Novice"}}
}
func (s *stubChallengeService) AvailableTiers(int) []challenge.ChallengeTier {
	return s.ListTiers()
}
func (s *stubChallengeService) GetHallOfFame(ctx context.Context, tierID string) (*challenge.HallOfFameEntry, error) {
	if s.hallOfFameFn != nil {
		return s.hallOfFameFn(ctx, tierID)
	}
	return &challenge.HallOfFameEntry{TierID: tierID}, nil
}
func (s *stubChallengeService) ListHallOfFame(ctx context.Context) ([]challenge.HallOfFameEntry, error) {
	if s.listHallOfFameFn != nil {
		return s.listHallOfFameFn(ctx)
	}
	return []challenge.HallOfFameEntry{}, nil
}

// stubDungeonService is the Dungeon entry port with a fixed map list.
type stubDungeonService struct {
	apihttp.DungeonService
	enrollFn       func(ctx context.Context, player, key string, a runhost.Admission) (runhost.Receipt, error)
	enterPartyFn   func(ctx context.Context, player, actor, partyID string) (runhost.Receipt, error)
	listedJobLevel int
}

func (s *stubDungeonService) ListDungeons(_ context.Context, viewer corecharacter.Character) ([]dungeon.Dungeon, error) {
	s.listedJobLevel = viewer.JobLevel
	return []dungeon.Dungeon{{ID: "d1", Name: "Cave"}}, nil
}

func (s *stubDungeonService) Enroll(ctx context.Context, player, key string, a runhost.Admission) (runhost.Receipt, error) {
	if s.enrollFn != nil {
		return s.enrollFn(ctx, player, key, a)
	}
	return runhost.Receipt{Command: runhost.Command{RunID: "run", ID: key, ActorID: a.ActorID}, Version: 1}, nil
}

func (s *stubDungeonService) ReplaySolo(context.Context, string, string, runhost.Admission) (*runhost.Receipt, error) {
	return nil, nil
}

func (s *stubDungeonService) EnterParty(ctx context.Context, player, actor, partyID string) (runhost.Receipt, error) {
	if s.enterPartyFn != nil {
		return s.enterPartyFn(ctx, player, actor, partyID)
	}
	return runhost.Receipt{Command: runhost.Command{RunID: "run", ActorID: actor}, Version: 1}, nil
}

func (s *stubDungeonService) ReplayParty(context.Context, string, string, string) (*runhost.Receipt, error) {
	return nil, nil
}

func TestCombatEndpoints(t *testing.T) {
	player := coreplayer.Player{ID: "p1", Username: "hero"}
	char := corecharacter.Character{ID: "c1", PlayerID: "p1", Name: "Hero"}

	pService := &stubPlayerService{
		authenticateFn: alwaysAuthPlayer(player),
	}
	cService := &stubCharacterService{
		getFn: func(_ context.Context, id string) (corecharacter.Character, error) {
			if id == "c1" {
				return char, nil
			}
			return corecharacter.Character{}, corecharacter.ErrNotFound
		},
	}

	h := newTestHandler(
		t,
		pService,
		cService,
		&stubAdventureService{},
		&stubShopService{},
		apihttp.WithChallenge(&stubChallengeService{}),
		apihttp.WithDungeon(&stubDungeonService{}),
	)
	router := h.Router()

	// Challenges
	t.Run("GET /challenges/tiers", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/challenges/tiers", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", rec.Code)
		}
		if strings.Contains(rec.Body.String(), `"description"`) {
			t.Fatalf("tier listing contains a description: %s", rec.Body.String())
		}
	})

	// Challenge combat runs on the Gateway; the replaced REST routes and the
	// invented per-character records are gone.
	for _, route := range []string{"GET /characters/c1/challenges/records", "GET /characters/c1/challenges/active", "GET /characters/c1/challenges/sess-1/commands/1",
		"POST /characters/c1/challenges/start", "POST /characters/c1/challenges/party-start", "POST /characters/c1/challenges/advance"} {
		t.Run("retired "+route, func(t *testing.T) {
			method, path, _ := strings.Cut(route, " ")
			req := jsonRequest(t, method, path, `{}`)
			req.Header.Set("Authorization", "Bearer valid-token")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
				t.Fatalf("expected retired route, got %d", rec.Code)
			}
		})
	}

	// Bosses
	t.Run("GET /characters/{id}/bosses", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/characters/c1/bosses", nil)
		req.Header.Set("Authorization", "Bearer valid-token")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected removed boss stage list route 404, got %d", rec.Code)
		}
	})

	t.Run("POST /characters/{id}/bosses/fight", func(t *testing.T) {
		req := jsonRequest(t, http.MethodPost, "/characters/c1/bosses/fight", `{"boss_id":"boss-1"}`)
		req.Header.Set("Authorization", "Bearer valid-token")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected removed solo sealing route 404, got %d", rec.Code)
		}
	})

	t.Run("POST /parties/{id}/sealing-battle", func(t *testing.T) {
		req := jsonRequest(t, http.MethodPost, "/parties/party-1/sealing-battle", `{"character_id":"c1"}`)
		req.Header.Set("Authorization", "Bearer valid-token")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected removed auto-resolving sealing route 404, got %d", rec.Code)
		}
	})

	// The Gateway's run commands replaced the step routes (#2890); the quest
	// scene's dungeon_stages replaced the map list, and home 冒険の記録 the
	// adventure history reads.
	for _, route := range []string{"GET /characters/c1/adventures", "GET /characters/c1/adventure-chronicle", "GET /characters/c1/dungeons", "POST /characters/c1/dungeons/start", "POST /characters/c1/dungeons/party-start", "POST /characters/c1/dungeons/move",
		"POST /characters/c1/dungeons/fight", "POST /characters/c1/dungeons/mine", "POST /characters/c1/dungeons/escape", "GET /characters/c1/dungeons/map"} {
		t.Run(route+" retired", func(t *testing.T) {
			method, path, _ := strings.Cut(route, " ")
			req := jsonRequest(t, method, path, "{}")
			req.Header.Set("Authorization", "Bearer valid-token")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
				t.Fatalf("expected retired route, got %d", rec.Code)
			}
		})
	}

	// The replay scene replaced the personal reads; no global replay has a publisher.
	for _, path := range []string{"/replays/recent", "/replays/rep-1", "/characters/c1/replays"} {
		for _, token := range []string{"", "Bearer valid-token"} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.Header.Set("Authorization", token)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("GET %s: expected retired route, got %d", path, rec.Code)
			}
		}
	}

	t.Run("GET /challenges/hall-of-fame", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodGet, "/challenges/hall-of-fame", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", rec.Code)
		}
	})

	t.Run("GET /challenges/hall-of-fame/{tier_id}", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodGet, "/challenges/hall-of-fame/novice", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", rec.Code)
		}
	})

	t.Run("hall of fame reads name the members' jobs", func(t *testing.T) {
		entry := func() challenge.HallOfFameEntry {
			return challenge.HallOfFameEntry{TierID: "0", Members: []challenge.HallOfFameMember{{JobID: "job-33", OldJobID: "job-01"}, {JobID: "job-01"}}}
		}
		h := newTestHandler(t, pService, cService, &stubAdventureService{}, &stubShopService{},
			apihttp.WithJob(&stubJobService{listDefinitionsFn: func() []corejob.Definition {
				return []corejob.Definition{{ID: "job-01", Name: "戦士"}, {ID: "job-33", Name: "賢者"}}
			}}),
			apihttp.WithChallenge(&stubChallengeService{
				hallOfFameFn: func(context.Context, string) (*challenge.HallOfFameEntry, error) { return new(entry()), nil },
				listHallOfFameFn: func(context.Context) ([]challenge.HallOfFameEntry, error) {
					return []challenge.HallOfFameEntry{entry()}, nil
				},
			}))
		for _, path := range []string{"/challenges/hall-of-fame", "/challenges/hall-of-fame/0"} {
			rec := httptest.NewRecorder()
			h.Router().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			body := rec.Body.String()
			if rec.Code != http.StatusOK || !strings.Contains(body, `"job_name":"賢者","old_job_id":"job-01","old_job_name":"戦士"`) || !strings.Contains(body, `"job_id":"job-01","job_name":"戦士","hp"`) {
				t.Errorf("%s: %d %s", path, rec.Code, body)
			}
		}
	})

	t.Run("GET /challenges/hall-of-fame/{tier_id} unknown stage", func(t *testing.T) {
		hErr := newTestHandler(t, pService, cService, &stubAdventureService{}, &stubShopService{},
			apihttp.WithChallenge(&stubChallengeService{hallOfFameFn: func(context.Context, string) (*challenge.HallOfFameEntry, error) {
				return nil, challenge.ErrTierNotFound
			}}))
		req, _ := http.NewRequest(http.MethodGet, "/challenges/hall-of-fame/99", nil)
		rec := httptest.NewRecorder()
		hErr.Router().ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404, got %d", rec.Code)
		}
	})
}
