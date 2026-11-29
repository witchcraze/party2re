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
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/runhost"
)

type stubChallengeService struct {
	enterSoloFn      func(ctx context.Context, player, actor, key, name, stageID string, speed int) (runhost.Receipt, error)
	enterPartyFn     func(ctx context.Context, player, actor, partyID string) (runhost.Receipt, error)
	hallOfFameFn     func(ctx context.Context, tierID string) (*challenge.HallOfFameEntry, error)
	listHallOfFameFn func(context.Context) ([]challenge.HallOfFameEntry, error)
}

func (s *stubChallengeService) EnterSolo(ctx context.Context, player, actor, key, name, stageID string, speed int) (runhost.Receipt, error) {
	if s.enterSoloFn != nil {
		return s.enterSoloFn(ctx, player, actor, key, name, stageID, speed)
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

type stubDungeonService struct {
	fightFn           func(context.Context, string) (dungeon.ExpeditionStepResult, error)
	startExpeditionFn func(ctx context.Context, characterID string, dungeonID string) (*dungeon.ActiveExpedition, error)
	moveFn            func(ctx context.Context, characterID string, dir dungeon.Direction) (dungeon.ExpeditionStepResult, error)
	escapeFn          func(ctx context.Context, characterID string) (dungeon.ExpeditionStepResult, error)
	mineFn            func(ctx context.Context, characterID string) (dungeon.ExpeditionStepResult, error)

	startPartyExpeditionFn func(ctx context.Context, leaderID string, memberIDs []string, dungeonID string, partyID string) (*dungeon.ActiveExpedition, error)
	observeExpeditionFn    func(ctx context.Context, characterID string) (*dungeon.ExpeditionObservation, error)
	listedJobLevel         int
}

func (s *stubDungeonService) ListDungeons(_ context.Context, viewer corecharacter.Character) ([]dungeon.Dungeon, error) {
	s.listedJobLevel = viewer.JobLevel
	return []dungeon.Dungeon{{ID: "d1", Name: "Cave"}}, nil
}
func (s *stubDungeonService) StartExpedition(ctx context.Context, characterID string, dungeonID string) (*dungeon.ActiveExpedition, error) {
	if s.startExpeditionFn != nil {
		return s.startExpeditionFn(ctx, characterID, dungeonID)
	}
	return &dungeon.ActiveExpedition{ID: "exp-1", CharacterID: characterID, DungeonID: dungeonID, Status: dungeon.StatusExploring}, nil
}
func (s *stubDungeonService) StartPartyExpedition(ctx context.Context, leaderID string, memberIDs []string, dungeonID string, partyID string) (*dungeon.ActiveExpedition, error) {
	if s.startPartyExpeditionFn != nil {
		return s.startPartyExpeditionFn(ctx, leaderID, memberIDs, dungeonID, partyID)
	}
	return &dungeon.ActiveExpedition{ID: "exp-party-1", CharacterID: leaderID, DungeonID: dungeonID, PartyID: partyID, Status: dungeon.StatusExploring}, nil
}
func (s *stubDungeonService) Move(ctx context.Context, characterID string, dir dungeon.Direction) (dungeon.ExpeditionStepResult, error) {
	if s.moveFn != nil {
		return s.moveFn(ctx, characterID, dir)
	}
	return dungeon.ExpeditionStepResult{EventType: dungeon.EventMove, Expedition: dungeon.ActiveExpedition{Status: dungeon.StatusExploring}}, nil
}
func (s *stubDungeonService) Escape(ctx context.Context, characterID string) (dungeon.ExpeditionStepResult, error) {
	if s.escapeFn != nil {
		return s.escapeFn(ctx, characterID)
	}
	return dungeon.ExpeditionStepResult{EventType: dungeon.EventEscape, Expedition: dungeon.ActiveExpedition{Status: dungeon.StatusEscaped}}, nil
}
func (s *stubDungeonService) ObserveExpedition(ctx context.Context, characterID string) (*dungeon.ExpeditionObservation, error) {
	if s.observeExpeditionFn != nil {
		return s.observeExpeditionFn(ctx, characterID)
	}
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

	// Dungeons
	t.Run("GET /characters/{id}/dungeons", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/characters/c1/dungeons", nil)
		req.Header.Set("Authorization", "Bearer valid-token")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", rec.Code)
		}
	})

	t.Run("POST /characters/{id}/dungeons/start", func(t *testing.T) {
		req := jsonRequest(t, http.MethodPost, "/characters/c1/dungeons/start", `{"dungeon_id":"d1"}`)
		req.Header.Set("Authorization", "Bearer valid-token")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", rec.Code)
		}
	})

	t.Run("POST /characters/{id}/dungeons/move", func(t *testing.T) {
		req := jsonRequest(t, http.MethodPost, "/characters/c1/dungeons/move", `{"direction":"north"}`)
		req.Header.Set("Authorization", "Bearer valid-token")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", rec.Code)
		}
	})

	t.Run("POST /characters/{id}/dungeons/escape", func(t *testing.T) {
		req := jsonRequest(t, http.MethodPost, "/characters/c1/dungeons/escape", "")
		req.Header.Set("Authorization", "Bearer valid-token")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", rec.Code)
		}
	})

	t.Run("POST /characters/{id}/dungeons/party-start", func(t *testing.T) {
		req := jsonRequest(t, http.MethodPost, "/characters/c1/dungeons/party-start", `{"dungeon_id":"d1","member_ids":["c1","c2"],"party_id":"p1"}`)
		req.Header.Set("Authorization", "Bearer valid-token")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", rec.Code)
		}
	})

	t.Run("GET /characters/{id}/dungeons/map", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodGet, "/characters/c1/dungeons/map", nil)
		req.Header.Set("Authorization", "Bearer valid-token")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected retired route 404, got %d", rec.Code)
		}
	})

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

func (s *stubDungeonService) Mine(ctx context.Context, characterID string) (dungeon.ExpeditionStepResult, error) {
	if s.mineFn != nil {
		return s.mineFn(ctx, characterID)
	}
	return dungeon.ExpeditionStepResult{EventType: dungeon.EventMineEmpty}, nil
}

func (s *stubDungeonService) Fight(ctx context.Context, characterID string) (dungeon.ExpeditionStepResult, error) {
	if s.fightFn != nil {
		return s.fightFn(ctx, characterID)
	}
	return dungeon.ExpeditionStepResult{EventType: dungeon.EventBattle}, nil
}
