package http_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/alchemy"
	apihttp "github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/character"
	"github.com/witchcraze/party2re/internal/collection"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	corejob "github.com/witchcraze/party2re/internal/core/job"
)

type stubCollectionService struct {
	apihttp.CollectionService
	getItemCollectionFn   func(ctx context.Context, characterID, category string) ([]collection.ItemCollectionEntry, collection.CompletionProgress, error)
	getWeaponCollectionFn func(ctx context.Context, characterID string) ([]collection.ItemCollectionEntry, collection.CompletionProgress, error)
	getArmorCollectionFn  func(ctx context.Context, characterID string) ([]collection.ItemCollectionEntry, collection.CompletionProgress, error)
	getMonsterBookFn      func(ctx context.Context, characterID string) ([]collection.MonsterBookEntry, collection.CompletionProgress, error)
}

func (s *stubCollectionService) GetMonsterBook(ctx context.Context, id string) ([]collection.MonsterBookEntry, collection.CompletionProgress, error) {
	return s.getMonsterBookFn(ctx, id)
}

func (s *stubCollectionService) GetItemCollection(ctx context.Context, id, category string) ([]collection.ItemCollectionEntry, collection.CompletionProgress, error) {
	return s.getItemCollectionFn(ctx, id, category)
}
func (s *stubCollectionService) GetWeaponCollection(ctx context.Context, id string) ([]collection.ItemCollectionEntry, collection.CompletionProgress, error) {
	return s.getWeaponCollectionFn(ctx, id)
}
func (s *stubCollectionService) GetArmorCollection(ctx context.Context, id string) ([]collection.ItemCollectionEntry, collection.CompletionProgress, error) {
	return s.getArmorCollectionFn(ctx, id)
}

type trajectoryAlchemy struct {
	apihttp.AlchemyService
	percent int
}

func (a trajectoryAlchemy) GetCompendium(context.Context, string) (alchemy.Compendium, error) {
	return alchemy.Compendium{CompletionPercentage: a.percent}, nil
}

// The trajectory is public like legacy player.cgi: no session, and the response
// is exactly the milestone log and the four whole-percent completion rates.
func TestCharacterTrajectory(t *testing.T) {
	at := time.Date(2026, 11, 14, 1, 2, 3, 0, time.UTC)
	progress := func(percent float64) ([]collection.ItemCollectionEntry, collection.CompletionProgress, error) {
		return nil, collection.CompletionProgress{CompletionPercentage: percent}, nil
	}
	characters := &stubCharacterService{
		getFn: func(_ context.Context, id string) (corecharacter.Character, error) {
			if id != "c1" {
				return corecharacter.Character{}, corecharacter.ErrNotFound
			}
			return corecharacter.Character{ID: "c1", PlayerID: "private-player", Name: "Hero", Money: 987654}, nil
		},
		trajectoryFn: func(_ context.Context, id string) ([]character.Memory, error) {
			return []character.Memory{{
				Kind: corecharacter.MemoryJobMaster, Content: "★ 戦士 Job Master! ★", Name: "Hero", GuildName: "Knights",
				Color: "#ffffff", Level: 30, JobID: "job-01", Gender: "m", SP: 80, CreatedAt: at,
			}}, nil
		},
	}
	collections := &stubCollectionService{
		getWeaponCollectionFn: func(context.Context, string) ([]collection.ItemCollectionEntry, collection.CompletionProgress, error) {
			return progress(99.9)
		},
		getArmorCollectionFn: func(context.Context, string) ([]collection.ItemCollectionEntry, collection.CompletionProgress, error) {
			return progress(0)
		},
		getItemCollectionFn: func(_ context.Context, _, category string) ([]collection.ItemCollectionEntry, collection.CompletionProgress, error) {
			if category != "item" {
				return nil, collection.CompletionProgress{}, errors.New("unexpected category " + category)
			}
			return progress(100)
		},
	}
	h, err := apihttp.NewTestHandler(&stubPlayerService{}, characters, &stubAdventureService{}, &stubShopService{},
		apihttp.WithCollection(collections, nil), apihttp.WithAlchemy(trajectoryAlchemy{percent: 120}),
		apihttp.WithJob(&stubJobService{listDefinitionsFn: func() []corejob.Definition {
			return []corejob.Definition{{ID: "job-01", Name: "戦士"}}
		}}))
	if err != nil {
		t.Fatal(err)
	}
	get := func(id string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.Router().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/characters/"+id+"/trajectory", nil))
		return rec
	}

	rec := get("c1")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"name":             "Hero",
		"completion_rates": map[string]any{"weapon": 99.0, "armor": 0.0, "item": 100.0, "alchemy": 100.0},
		"memories": []any{map[string]any{
			"kind": "job_master", "content": "★ 戦士 Job Master! ★", "name": "Hero", "guild_name": "Knights",
			"color": "#ffffff", "level": 30.0, "job_id": "job-01", "job_name": "戦士", "gender": "m", "sp": 80.0, "created_at": "2026-11-14T01:02:03Z",
		}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("response = %v, want exactly %v", got, want)
	}

	assertError := func(rec *httptest.ResponseRecorder, wantStatus int, wantCode string) {
		t.Helper()
		if rec.Code != wantStatus {
			t.Fatalf("status %d, want %d: %s", rec.Code, wantStatus, rec.Body.String())
		}
		var errBody apihttp.StructuredErrorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil {
			t.Fatalf("decode error body: %v", err)
		}
		if errBody.Error.Code != wantCode || errBody.Error.Message == "" {
			t.Fatalf("error = %+v, want code %q", errBody.Error, wantCode)
		}
	}
	assertError(get("missing"), http.StatusNotFound, "CHARACTER_NOT_FOUND")
	// Soft-banned characters fail Trajectory with ErrNotFound even after Get succeeds.
	characters.trajectoryFn = func(context.Context, string) ([]character.Memory, error) { return nil, corecharacter.ErrNotFound }
	assertError(get("c1"), http.StatusNotFound, "CHARACTER_NOT_FOUND")
	characters.trajectoryFn = func(context.Context, string) ([]character.Memory, error) { return nil, errors.New("store down") }
	assertError(get("c1"), http.StatusInternalServerError, "INTERNAL_SERVER_ERROR")
}

func TestCharacterMonsterBook(t *testing.T) {
	entries, readErr := []collection.MonsterBookEntry{{CharacterID: "c1", MonsterID: "monster-001", MonsterName: "Slime"}}, error(nil)
	characters := &stubCharacterService{
		getFn: func(context.Context, string) (corecharacter.Character, error) { return corecharacter.Character{}, nil },
		// GetProfile answers ErrNotFound for missing, deleted and soft-banned characters alike.
		getProfileFn: func(_ context.Context, id string) (character.ProfileView, error) {
			if id != "c1" {
				return character.ProfileView{}, corecharacter.ErrNotFound
			}
			return character.ProfileView{Character: corecharacter.Character{ID: id, Name: "Hero", Money: 987654}}, nil
		},
	}
	collections := &stubCollectionService{getMonsterBookFn: func(_ context.Context, id string) ([]collection.MonsterBookEntry, collection.CompletionProgress, error) {
		if id != "c1" {
			t.Errorf("read the book of %q", id)
		}
		return entries, collection.CompletionProgress{DiscoveredCount: len(entries), TotalCatalogCount: 4, CompletionPercentage: 25}, readErr
	}}
	h, err := apihttp.NewTestHandler(&stubPlayerService{}, characters, &stubAdventureService{}, &stubShopService{}, apihttp.WithCollection(collections, nil))
	if err != nil {
		t.Fatal(err)
	}
	get := func(id string, wantStatus int) map[string]any {
		t.Helper()
		rec := httptest.NewRecorder()
		h.Router().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/characters/"+id+"/monster-book", nil))
		if rec.Code != wantStatus {
			t.Fatalf("status %d, want %d: %s", rec.Code, wantStatus, rec.Body.String())
		}
		var got map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}

	got := get("c1", http.StatusOK)
	book, _ := got["entries"].([]any)
	if len(got) != 3 || got["name"] != "Hero" || len(book) != 1 || book[0].(map[string]any)["monster_name"] != "Slime" ||
		got["progress"].(map[string]any)["completion_percentage"] != 25.0 {
		t.Fatalf("response = %v", got)
	}
	entries = nil
	if book, ok := get("c1", http.StatusOK)["entries"].([]any); !ok || len(book) != 0 {
		t.Fatal("an empty book must answer an empty list")
	}
	if code := get("missing", http.StatusNotFound)["error"].(map[string]any)["code"]; code != "CHARACTER_NOT_FOUND" {
		t.Fatalf("code = %v", code)
	}
	readErr = errors.New("store down")
	get("c1", http.StatusInternalServerError)
}
