package http

import (
	"context"
	"errors"
	"fmt"
	nethttp "net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/alchemy"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

const alchemySynthesizeParams = `{"recipe_id":"recipe-001"}`

type alchemyGatewayFixture struct {
	*gatewayFixture
	AlchemyService
	target string
}

func (f *alchemyGatewayFixture) Synthesize(ctx context.Context, actor, recipeID string) (alchemy.SynthesisResult, error) {
	f.target = recipeID
	if _, err := f.execute(ctx, actor, 0); err != nil {
		return alchemy.SynthesisResult{}, err
	}
	return alchemy.SynthesisResult{Recipe: alchemy.RecipeView{ID: recipeID, Ingredients: []alchemy.Ingredient{}}, State: alchemy.StateOngoing, IngredientNames: []string{"薬草", "聖水"}}, nil
}

func (f *alchemyGatewayFixture) ViewRecipes(ctx context.Context, actor string) (alchemy.RecipeListResult, error) {
	if _, err := f.execute(ctx, actor, 0); err != nil {
		return alchemy.RecipeListResult{}, err
	}
	return alchemy.RecipeListResult{Compendium: alchemy.Compendium{CompletionPercentage: 100, CompAlc: true, Entries: []alchemy.CompendiumEntry{}}, CompAlcAwarded: true}, nil
}

func (f *alchemyGatewayFixture) router(t *testing.T, timers timer.Service, options ...Option) nethttp.Handler {
	t.Helper()
	pc := playercontext.NewService(f.gatewayFixture, f.gatewayFixture, timers)
	opts := []Option{WithAlchemy(f), WithPlayerContext(pc), func(h *Handler) { h.homes = f.gatewayFixture }}
	h, err := NewHandler(f.gatewayFixture, f.gatewayFixture, &struct{ AdventureService }{}, &struct{ ShopService }{}, append(opts, options...)...)
	if err != nil {
		t.Fatal(err)
	}
	return h.Router()
}

func TestAlchemyGatewayInputs(t *testing.T) {
	for _, params := range []string{"", `null`, `[]`, `1`, `{}`, `{"character_id":"other"}`, `{"extra":null}`, `{"recipe_id":null}`, `{"recipe_id":1}`, `{"recipe_id":"x","character_id":"other"}`} {
		t.Run(params, func(t *testing.T) {
			f := &alchemyGatewayFixture{gatewayFixture: newGatewayFixture(t)}
			status, got := gatewayRequest(t, f.router(t, timertest.NewMemoryService()), "hero", "session", "application/json", saleGatewayBody("alchemy_synthesize", params), nil)
			if status != 400 || f.executions != 0 || f.queryCalls != 0 {
				t.Fatalf("invalid input executed: %d %s", status, got)
			}
			assertGatewayError(t, got, "INVALID_ACTION_PARAMS")
		})
	}
}

func TestAlchemyGatewayOutcomes(t *testing.T) {
	for _, refreshFailure := range []bool{false, true} {
		for _, rejected := range []bool{false, true} {
			t.Run(fmt.Sprintf("refresh=%t/reject=%t", refreshFailure, rejected), func(t *testing.T) {
				f := &alchemyGatewayFixture{gatewayFixture: newGatewayFixture(t)}
				f.expectedContext = context.WithValue(context.Background(), struct{}{}, "alchemy request")
				want := 200
				if rejected {
					f.executionErr, want = fmt.Errorf("wrapped: %w", alchemy.ErrSynthesisInProgress), 422
				}
				if refreshFailure {
					f.afterExecute = func() { f.profileErr = errors.New("private profile failure") }
				}
				router := f.router(t, timertest.NewMemoryService())
				status, got := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("alchemy_synthesize", alchemySynthesizeParams), f.expectedContext)
				if status != want || f.executions != 1 || f.target != "recipe-001" {
					t.Fatalf("lost outcome: %d %s", status, got)
				}
				if rejected {
					assertGatewayError(t, got, "ALCHEMY_SYNTHESIS_IN_PROGRESS")
				} else if string(got["success"]) != "true" || !strings.Contains(string(got["result"]), `"message":"薬草 と 聖水 じゃな！おお、錬金可能なようじゃ！何が出来るか楽しみじゃな！一晩たてば完成するじゃろう。完成する頃にまた来るがよい"`) {
					t.Fatalf("lost result facts: %s", got)
				}
				if refreshFailure {
					assertLoopRefreshFailure(t, got)
				} else {
					assertGatewayContext(t, got)
				}
				f.profileErr, f.expectedContext = nil, nil
				if status, _ := navigationGET(t, router); status != 200 || f.executions != 1 {
					t.Fatal("GET recovery failed or replayed command")
				}
			})
		}
	}
}

func TestAlchemyGatewayErrors(t *testing.T) {
	for _, tc := range []struct {
		err    error
		code   string
		status int
	}{
		{alchemy.ErrInvalidRecipeID, "ALCHEMY_INVALID_RECIPE", 400},
		{alchemy.ErrRecipeNotFound, "ALCHEMY_RECIPE_NOT_FOUND", 404},
		{corecharacter.ErrNotFound, "CHARACTER_NOT_FOUND", 404},
		{alchemy.ErrSynthesisInProgress, "ALCHEMY_SYNTHESIS_IN_PROGRESS", 422},
		{errors.New("private storage failure"), "EXECUTION_FAILED", 500},
		{context.Canceled, "EXECUTION_FAILED", 500},
	} {
		t.Run(tc.err.Error(), func(t *testing.T) {
			f := &alchemyGatewayFixture{gatewayFixture: newGatewayFixture(t)}
			f.executionErr = fmt.Errorf("private wrapped: %w", tc.err)
			status, got := gatewayRequest(t, f.router(t, timertest.NewMemoryService()), "hero", "session", "application/json", saleGatewayBody("alchemy_synthesize", alchemySynthesizeParams), nil)
			assertGatewayError(t, got, tc.code)
			if status != tc.status || f.executions != 1 || strings.Contains(fmt.Sprint(got), "private") {
				t.Fatalf("error mapping: %d %s", status, got)
			}
			if tc.status == 500 {
				if _, exists := got["context"]; exists || f.queryCalls != 1 {
					t.Fatalf("unknown outcome refreshed: %s", got)
				}
			} else {
				assertGatewayContext(t, got)
			}
		})
	}
}

func TestAlchemyGatewayGuardsAndDiscovery(t *testing.T) {
	for _, condition := range []string{"anonymous", "foreign", "missing", "owner", "query", "sleep", "wake", "unfinished", "sleep read", "location"} {
		t.Run(condition, func(t *testing.T) {
			f := &alchemyGatewayFixture{gatewayFixture: newGatewayFixture(t)}
			timers := timertest.NewMemoryService()
			path, token, want := "hero", "session", 409
			var options []Option
			switch condition {
			case "anonymous":
				token, want = "", 401
			case "foreign":
				path, want = "other", 403
			case "missing":
				path, want = "missing", 404
			case "owner":
				f.queryOwner, want = "other", 403
			case "query":
				f.queryErr, want = errors.New("read"), 500
			case "sleep":
				if err := timers.SetLock(context.Background(), timer.CategorySleep, "hero", time.Hour); err != nil {
					t.Fatal(err)
				}
			case "wake":
				f.char.PendingWake = true
			case "unfinished":
				f.actions = []scheduling.ScheduledAction{{ID: "work", ActorID: "hero", State: scheduling.StateProcessing, ActionType: "training"}}
			case "sleep read":
				f.sleepErr, want = errors.New("read"), 500
			case "location":
				options = append(options, WithPlayerContext(playercontext.NewService(f.gatewayFixture, f.gatewayFixture, timers, playercontext.WithNavigation(&gatewayNavigationStore{selection: playercontext.Selection{Destination: "bank"}}, playercontext.SceneDefinition{ID: "town"}, playercontext.SceneDefinition{ID: "bank", Parent: "town"}))))
			}
			status, got := gatewayRequest(t, f.router(t, timers, options...), path, token, "application/json", saleGatewayBody("alchemy_synthesize", alchemySynthesizeParams), nil)
			if status != want || f.executions != 0 {
				t.Fatalf("guard bypass: %d %s", status, got)
			}
		})
	}
	f := &alchemyGatewayFixture{gatewayFixture: newGatewayFixture(t)}
	status, observation := navigationGET(t, f.router(t, timertest.NewMemoryService()))
	if status != 200 || !slices.ContainsFunc(observation.AvailableActions, func(a ContextAction) bool {
		return a.Action == "alchemy_synthesize" && a.RequiredParams != nil && len(a.ParamsSchema) > 0
	}) || f.executions != 0 {
		t.Fatalf("missing discovery: %d %+v", status, observation)
	}
	for _, option := range []Option{WithAlchemy(nil), func(*Handler) {}} {
		g := newGatewayFixture(t)
		h, err := NewHandler(g, g, &struct{ AdventureService }{}, &struct{ ShopService }{}, option, WithPlayerContext(playercontext.NewService(g, g, timertest.NewMemoryService())))
		if err != nil {
			t.Fatal(err)
		}
		status, got := gatewayRequest(t, h.Router(), "hero", "session", "application/json", saleGatewayBody("alchemy_synthesize", alchemySynthesizeParams), nil)
		if status != 501 || g.queryCalls != 0 {
			t.Fatalf("unconfigured: %d %s", status, got)
		}
	}
	if _, known := actionDefinition("alchemy_claim"); known {
		t.Fatal("delivery happens on entry; no separate claim command exists")
	}
}

// alchemy_recipes is legacy れしぴ: a list view that may award comp_alc and
// never starts the action wait.
func TestAlchemyRecipesCommand(t *testing.T) {
	f := &alchemyGatewayFixture{gatewayFixture: newGatewayFixture(t)}
	status, got := gatewayRequest(t, f.router(t, timertest.NewMemoryService()), "hero", "session", "application/json", saleGatewayBody("alchemy_recipes", `{}`), nil)
	if status != 200 || f.executions != 1 || !strings.Contains(string(got["result"]), `"comp_alc_awarded":true`) {
		t.Fatalf("recipes command: %d %s", status, got)
	}
	def, ok := actionDefinition("alchemy_recipes")
	if !ok || def.WaitExempt != playercontext.WaitNavigation || len(def.RequiredParams) != 0 {
		t.Fatalf("recipes definition: %+v", def)
	}
	f.executionErr = fmt.Errorf("private wrapped: %w", corecharacter.ErrNotFound)
	if status, got := gatewayRequest(t, f.router(t, timertest.NewMemoryService()), "hero", "session", "application/json", saleGatewayBody("alchemy_recipes", `{}`), nil); status != 404 {
		t.Fatalf("recipes error mapping: %d %s", status, got)
	}
}

func TestAlchemyRetiredRoutesAreUnreachable(t *testing.T) {
	f := &alchemyGatewayFixture{gatewayFixture: newGatewayFixture(t)}
	router := f.router(t, timertest.NewMemoryService())
	for _, route := range []struct{ method, path string }{
		{nethttp.MethodGet, "/characters/hero/alchemy"},
		{nethttp.MethodPost, "/characters/hero/alchemy/synthesize"},
		{nethttp.MethodPost, "/characters/hero/alchemy/claim"},
		{nethttp.MethodPost, "/characters/hero/alchemy/learn"},
	} {
		req := httptest.NewRequest(route.method, route.path, strings.NewReader(alchemySynthesizeParams))
		req.Header.Set("Authorization", "Bearer session")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != nethttp.StatusNotFound && rec.Code != nethttp.StatusMethodNotAllowed {
			t.Errorf("%s %s still reachable: %d", route.method, route.path, rec.Code)
		}
	}
	if f.executions != 0 {
		t.Fatal("retired route executed")
	}
}

// Legacy answers both refusals with a logged reply that changes nothing (alchemy.cgi:126,140).
func TestAlchemyRefusalsAreLoggedReplies(t *testing.T) {
	for _, tc := range []struct {
		err          error
		actor, reply string
	}{
		{&alchemy.RefusalError{Err: alchemy.ErrInsufficientMaterials, IngredientNames: []string{"薬草", "薬草"}}, "＠れんきん>薬草＠そざい>薬草", "残念ながら 薬草 と 薬草 の材料が預り所にないようじゃ"},
		// An unlearned recipe is not named, so the row discloses nothing.
		{alchemy.ErrRecipeNotLearned, "＠れんきん", "錬金レシピで習得したものしか錬金することはできんぞ"},
	} {
		t.Run(tc.err.Error(), func(t *testing.T) {
			log := &fakePlaceLog{}
			f := &alchemyGatewayFixture{gatewayFixture: newGatewayFixture(t)}
			f.executionErr = tc.err
			status, got := gatewayRequest(t, f.router(t, timertest.NewMemoryService(), WithPlaceLog(log)), "hero", "session", "application/json", saleGatewayBody("alchemy_synthesize", alchemySynthesizeParams), nil)
			if status != 200 || len(log.rows) != 2 || log.rows[0].Text != tc.reply || log.rows[1].Text != tc.actor {
				t.Fatalf("%d %s rows %+v", status, got["error"], log.rows)
			}
		})
	}
}

func TestAlchemySynthesisEchoes(t *testing.T) {
	log := &fakePlaceLog{}
	f := &alchemyGatewayFixture{gatewayFixture: newGatewayFixture(t)}
	status, got := gatewayRequest(t, f.router(t, timertest.NewMemoryService(), WithPlaceLog(log)), "hero", "session", "application/json", saleGatewayBody("alchemy_synthesize", alchemySynthesizeParams), nil)
	if status != 200 || len(log.rows) != 2 || log.rows[1].Text != "＠れんきん>薬草＠そざい>聖水" ||
		log.rows[0].Text != "薬草 と 聖水 じゃな！おお、錬金可能なようじゃ！何が出来るか楽しみじゃな！一晩たてば完成するじゃろう。完成する頃にまた来るがよい" {
		t.Fatalf("%d %s rows %+v", status, got["error"], log.rows)
	}
}
