package http

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/witchcraze/party2re/internal/testutil/hometest"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/pagination"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
)

type homeSceneFixture struct {
	*homeGatewayFixture
	viewService     *home.Service
	repo            *homeSceneRepository
	names           placelog.CharacterNameLookup // letter recipients and visited owners
	living          []string                     // owner-command calls as "action actor arg"
	livingErr       error
	itemResult      *home.UseHomeItemResult             // home_item_use's result; nil means a used small medal
	talk            map[string]home.CompanionTalkResult // by home owner; absent means nobody is home
	talkCharacters  []int
	teachCharacters []int
	pets            map[string][]home.HomePet
	// Profile and adventure record sources by character; fail names the
	// character whose reads fail.
	bios              map[string]map[string]string
	chronicles        map[string]adventure.AdventureChronicle
	recordFail        string
	profileReads      []string
	profileWrites     []string
	recordEntries     int
	recordEntryResult adventure.RecordEntryResult
	recordEntryErr    error
	afterRecordEntry  func()
	imageUnlocks      character.ImageUnlocks
	imageWrites       []string
	imageUnlockErr    error
	imageUnlockReads  int
}

func (f *homeSceneFixture) FindByName(ctx context.Context, name string) (corecharacter.Character, error) {
	return f.names.FindByName(ctx, name)
}

func (f *homeSceneFixture) OpenOwnRecord(ctx context.Context, playerID, actor string) (any, error) {
	f.checkContext(ctx)
	if playerID != "owner" || actor != "hero" {
		f.t.Fatalf("record entry identity: %s %s", playerID, actor)
	}
	f.recordEntries++
	if f.afterRecordEntry != nil {
		f.afterRecordEntry()
	}
	return f.recordEntryResult, f.recordEntryErr
}

func (f *homeSceneFixture) GetProfile(ctx context.Context, id string) (character.ProfileView, error) {
	f.profileReads = append(f.profileReads, id)
	if id == f.recordFail {
		return character.ProfileView{}, errors.New("profile read failed")
	}
	view, err := f.homeGatewayFixture.GetProfile(ctx, id)
	view.Profile.BioData = f.bios[id]
	if id == "other" {
		view.Character.Name = "Other"
	}
	return view, err
}

func (f *homeSceneFixture) UpdateProfile(_ context.Context, id string, bio map[string]string) (character.Profile, error) {
	if err := character.ValidateBioData(bio); err != nil {
		return character.Profile{}, err
	}
	f.profileWrites = append(f.profileWrites, id)
	return character.Profile{CharacterID: id, BioData: bio}, nil
}

type homeSceneAdventures struct {
	AdventureService
	f *homeSceneFixture
}

func (a homeSceneAdventures) GetChronicle(_ context.Context, id string) (adventure.AdventureChronicle, error) {
	if id == a.f.recordFail {
		return adventure.AdventureChronicle{}, errors.New("record read failed")
	}
	return a.f.chronicles[id], nil
}

type homeSceneRepository struct {
	homeGatewayRepository
	readErr      error
	privateReads int
	letters      []home.Letter
	phrases      []home.CompanionPhrase
	notices      []home.DeliveryNotice
	privateErr   error
}

func (r *homeSceneRepository) GetHome(ctx context.Context, id string) (home.CharacterHome, error) {
	if r.readErr != nil {
		return home.CharacterHome{}, r.readErr
	}
	return home.CharacterHome{CharacterID: id}, nil
}
func (r *homeSceneRepository) GetUnreadLetterCount(context.Context, string) (int, error) {
	r.privateReads++
	return 1, nil
}
func (r *homeSceneRepository) ListCompanionPhrases(context.Context, string) ([]home.CompanionPhrase, error) {
	r.privateReads++
	return r.phrases, r.privateErr
}
func (r *homeSceneRepository) ListDeliveryNotices(context.Context, string) ([]home.DeliveryNotice, error) {
	r.privateReads++
	return r.notices, nil
}
func (r *homeSceneRepository) ListInboxLetters(ctx context.Context, actor string, limit, offset int) ([]home.Letter, int, error) {
	if actor != "hero" {
		r.fixture.t.Fatalf("mailbox read for target %s", actor)
	}
	limit, offset = pagination.Normalize(limit, offset)
	if offset >= len(r.letters) {
		return []home.Letter{}, len(r.letters), r.readErr
	}
	end := min(offset+limit, len(r.letters))
	return append([]home.Letter(nil), r.letters[offset:end]...), len(r.letters), r.readErr
}
func (r *homeSceneRepository) ListOutboxLetters(ctx context.Context, actor string, limit, offset int) ([]home.Letter, int, error) {
	return r.ListInboxLetters(ctx, actor, limit, offset)
}
func (r *homeSceneRepository) ListInboxLettersByCursor(ctx context.Context, actor string, limit int, before time.Time, beforeID string) ([]home.Letter, error) {
	if actor != "hero" {
		r.fixture.t.Fatalf("cursor read for target %s", actor)
	}
	start := 0
	for i, l := range r.letters {
		if l.ID == beforeID {
			start = i + 1
		}
	}
	return r.letters[start:min(start+limit, len(r.letters))], r.readErr
}
func (r *homeSceneRepository) ListOutboxLettersByCursor(ctx context.Context, actor string, limit int, before time.Time, beforeID string) ([]home.Letter, error) {
	return r.ListInboxLettersByCursor(ctx, actor, limit, before, beforeID)
}

func (f *homeSceneFixture) GetHomeView(ctx context.Context, target, viewer, player string) (home.HomeView, error) {
	return f.viewService.GetHomeView(ctx, target, viewer, player)
}
func (f *homeSceneFixture) ListInbox(ctx context.Context, actor string, limit, offset int) (home.LetterListResult, error) {
	return f.viewService.ListInbox(ctx, actor, limit, offset)
}
func (f *homeSceneFixture) ListOutbox(ctx context.Context, actor string, limit, offset int) (home.LetterListResult, error) {
	return f.viewService.ListOutbox(ctx, actor, limit, offset)
}
func (f *homeSceneFixture) ListInboxByCursor(ctx context.Context, actor string, limit int, cursor string) (pagination.CursorPage[home.Letter], error) {
	return f.viewService.ListInboxByCursor(ctx, actor, limit, cursor)
}
func (f *homeSceneFixture) ListOutboxByCursor(ctx context.Context, actor string, limit int, cursor string) (pagination.CursorPage[home.Letter], error) {
	return f.viewService.ListOutboxByCursor(ctx, actor, limit, cursor)
}

func (f *homeSceneFixture) ListHomePets(_ context.Context, owner string) ([]home.HomePet, error) {
	return f.pets[owner], nil
}

func homeSceneRouter(t *testing.T, options ...Option) (*homeSceneFixture, *gatewayNavigationStore, http.Handler) {
	return homeSceneRouterWith(t, false, options...)
}

// homeSceneRouterWith also enforces the legacy action wait when wait is set.
func homeSceneRouterWith(t *testing.T, wait bool, options ...Option) (*homeSceneFixture, *gatewayNavigationStore, http.Handler) {
	f := &homeSceneFixture{homeGatewayFixture: newHomeGatewayFixture(t), names: fakeCharacterNames{"Hero": "hero", "Other": "other"}}
	f.expectedContext = nil
	f.repo = &homeSceneRepository{homeGatewayRepository: homeGatewayRepository{fixture: f.homeGatewayFixture}, letters: []home.Letter{
		{ID: "letter-2", Content: "private letter", CreatedAt: time.Unix(2, 0)}, {ID: "letter-1", Content: "older letter", CreatedAt: time.Unix(1, 0)},
	}}
	var err error
	f.viewService, err = home.NewService(f.repo, f.homeGatewayFixture, hometest.WithStubs())
	if err != nil {
		t.Fatal(err)
	}
	f.viewService.SetHomePetReader(f)
	store := &gatewayNavigationStore{selection: playercontext.Selection{Destination: "home"}}
	contextOptions := []func(*playercontext.Service){testNavigation(store,
		playercontext.SceneDefinition{ID: "town"},
		playercontext.SceneDefinition{ID: "home", Parent: "town", SubjectKind: "home", SubjectAvailable: func(ctx context.Context, _, target string) (bool, error) {
			_, err := f.homeGatewayFixture.FindByID(ctx, target)
			if errors.Is(err, corecharacter.ErrNotFound) {
				return false, nil
			}
			return err == nil, err
		}, SubjectOwned: func(_ context.Context, actorID, target string) (bool, error) { return actorID == target, nil }},
		playercontext.SceneDefinition{ID: "home_inbox", Parent: "home", OwnedParentOnly: true, Pageable: true, CursorPageable: true},
		playercontext.SceneDefinition{ID: "home_outbox", Parent: "home", OwnedParentOnly: true, Pageable: true, CursorPageable: true},
		playercontext.SceneDefinition{ID: "home_notices", Parent: "home", OwnedParentOnly: true, Pageable: true, CursorPageable: true},
		playercontext.SceneDefinition{ID: "home_collection", Parent: "home", InheritsSubject: true},
		playercontext.SceneDefinition{ID: "home_monster_book", Parent: "home", InheritsSubject: true},
		playercontext.SceneDefinition{ID: "home_job_master", Parent: "home", InheritsSubject: true},
		playercontext.SceneDefinition{ID: "home_profile", Parent: "home", InheritsSubject: true},
		playercontext.SceneDefinition{ID: "home_adventure_record", Parent: "home", InheritsSubject: true},
		playercontext.SceneDefinition{ID: "home_custom_skill", Parent: "home", OwnedParentOnly: true},
		playercontext.SceneDefinition{ID: "home_image", Parent: "home", OwnedParentOnly: true, CanEnter: func(context.Context, corecharacter.Character) (bool, error) {
			f.imageUnlockReads++
			return f.imageUnlocks.Image, f.imageUnlockErr
		}},
	)}
	if wait {
		contextOptions = append(contextOptions, playercontext.WithActionWait(f.timers, playercontext.DefaultActionWait))
	}
	contextOptions = append(contextOptions, playercontext.WithEntryEffects(playercontext.EntryEffects{OpenOwnRecord: f.OpenOwnRecord}), playercontext.WithCharacterNames(f))
	service := contexttest.NewService(f.homeGatewayFixture, f.gatewayFixture, f.timers, contextOptions...)
	h, err := NewTestHandler(f.gatewayFixture, f, homeSceneAdventures{f: f}, &struct{ ShopService }{}, append([]Option{WithHome(f), WithPlayerContext(service)}, options...)...)
	if err != nil {
		t.Fatal(err)
	}
	return f, store, h.Router()
}

func TestHomeScenesPublicOwnedTargetsAndRecovery(t *testing.T) {
	f, store, router := homeSceneRouter(t)
	status, response := navigationGET(t, router)
	data := decodeSceneData[HomeSceneData](t, response)
	if status != 200 || !data.View.IsOwner || data.View.Private == nil || len(data.Destinations) != 9 || response.Scene.Support.Observation != "details" {
		t.Fatalf("owned: %d %+v", status, response)
	}
	before := f.repo.privateReads
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_home","params":{"owner_name":"Other"}}`, nil)
	if status != 200 {
		t.Fatalf("select: %d %s", status, raw)
	}
	refreshed := homeObservation(t, raw)
	status, response = navigationGET(t, router)
	data = decodeSceneData[HomeSceneData](t, response)
	if status != 200 || !reflect.DeepEqual(refreshed.Scene, response.Scene) || response.Character.ID != "hero" || data.View.Owner.ID != "other" || data.View.IsOwner || data.View.Private != nil || len(data.Destinations) != 5 || f.repo.privateReads != before {
		t.Fatalf("public: %+v", response)
	}
	for _, a := range response.AvailableActions {
		if a.Action == "home_sleep" && a.ParamsTemplate["target_home_id"] != "other" {
			t.Fatal("target became actor")
		}
	}
	// A saved target remains explicit when it disappears; GET does not fallback.
	store.selection.Subject.ID = "missing"
	status, response = navigationGET(t, router)
	if status != 200 || response.Scene.Kind != "selection_unavailable" || hasHomeAction(response, "home_sleep") {
		t.Fatalf("missing: %+v", response)
	}
	store.selection = playercontext.Selection{}
	status, response = navigationGET(t, router)
	if status != 200 || response.Scene.Kind != "town" {
		t.Fatal("expired selection did not return town")
	}
	store.afterSave = func() { f.repo.readErr = errors.New("required home read") }
	status, raw = gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_enter","params":{"destination":"home"}}`, nil)
	if status != 200 || string(raw["success"]) != "true" || string(raw["context"]) != "null" {
		t.Fatalf("known outcome: %d %s", status, raw)
	}
	writes := store.writes
	if status, _ := navigationGET(t, router); status != 500 {
		t.Fatal("hidden enrichment failure")
	}
	f.repo.readErr = nil
	if status, _ := navigationGET(t, router); status != 200 || store.writes != writes || f.executions != 0 || f.updates != 0 {
		t.Fatal("GET recovery mutated/replayed")
	}
}

func TestHomeRESTAlwaysReturnsPublicView(t *testing.T) {
	f, _, router := homeSceneRouter(t)
	var publicBody string
	for _, tc := range []struct {
		path, token string
	}{
		{"/homes/hero", ""},
		{"/homes/hero", "session"},
		{"/homes/hero?visitor_id=hero", ""},
		{"/homes/hero?visitor_id=hero", "session"},
		{"/homes/hero?visitor_id=other", "session"},
	} {
		r := httptest.NewRequest("GET", tc.path, nil)
		if tc.token != "" {
			r.Header.Set("Authorization", "Bearer "+tc.token)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Errorf("%s (authenticated=%t): %d %s", tc.path, tc.token != "", w.Code, w.Body.String())
			continue
		}
		body := w.Body.String()
		if publicBody == "" {
			publicBody = body
		}
		if body != publicBody || strings.Contains(body, `"private"`) || strings.Contains(body, `"player_id"`) || !strings.Contains(body, `"is_owner":false`) {
			t.Errorf("%s (authenticated=%t): expected the anonymous Home view, got %s", tc.path, tc.token != "", body)
		}
	}
	if f.repo.privateReads != 0 {
		t.Errorf("public Home read made %d private reads", f.repo.privateReads)
	}
	r := httptest.NewRequest("GET", "/homes/missing", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("missing home: %d %s", w.Code, w.Body.String())
	}
}

func TestHomeMailboxRejectsSpoofedPaging(t *testing.T) {
	_, store, router := homeSceneRouter(t)
	store.selection.Destination = "home_inbox"
	for _, params := range []string{
		`{"destination":"home_inbox","offset":0,"cursor":""}`,
		`{"destination":"home_inbox","cursor":null}`,
		`{"destination":"home_inbox","cursor":"` + strings.Repeat("a", 513) + `"}`,
		`{"destination":"home_inbox","cursor":"invalid cursor"}`,
		`{"destination":"home_inbox","offset":0,"visitor_id":"other"}`,
		`{"destination":"home_inbox","offset":0,"character_id":"other"}`,
	} {
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_page","params":`+params+`}`, nil)
		if status != 400 || store.writes != 0 {
			t.Fatalf("spoof: %d %s", status, raw)
		}
	}
	status, raw := gatewayRequest(t, router, "other", "session", "application/json", `{"action":"scene_enter","params":{"destination":"home_inbox"}}`, nil)
	if status != 403 || store.writes != 0 {
		t.Fatalf("owner: %d %s", status, raw)
	}
}

func TestHomeMailboxPagingUsesActorAndNeverReadsLetters(t *testing.T) {
	for _, destination := range []string{"home_inbox", "home_outbox"} {
		for _, mode := range []string{"offset", "cursor"} {
			t.Run(destination+mode, func(t *testing.T) {
				f, store, router := homeSceneRouter(t)
				store.selection = playercontext.Selection{Destination: destination, Limit: 1}
				if mode == "cursor" {
					status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_page","params":{"destination":"`+destination+`","cursor":"","limit":1}}`, nil)
					if status != 200 || store.selection.Cursor == nil {
						t.Fatalf("cursor entry: %d %s", status, raw)
					}
				}
				status, response := navigationGET(t, router)
				data := decodeSceneData[HomeMailboxSceneData](t, response)
				if status != 200 || len(data.Letters) != 1 || data.Page.Mode != mode || data.Page.Next == nil || data.Letters[0].IsRead {
					t.Fatalf("first: %+v", data)
				}
				body, err := json.Marshal(map[string]any{"action": "scene_page", "params": data.Page.Next})
				if err != nil {
					t.Fatal(err)
				}
				status, raw := gatewayRequest(t, router, "hero", "session", "application/json", string(body), nil)
				if status != 200 {
					t.Fatalf("next: %d %s", status, raw)
				}
				refreshed := homeObservation(t, raw)
				status, response = navigationGET(t, router)
				data = decodeSceneData[HomeMailboxSceneData](t, response)
				wantWrites := 1
				if mode == "cursor" {
					wantWrites = 2
				}
				if status != 200 || !reflect.DeepEqual(response.Scene, refreshed.Scene) || len(data.Letters) != 1 || data.Letters[0].ID != "letter-1" || data.Page.Next != nil || store.writes != wantWrites {
					t.Fatalf("second: %+v", data)
				}
				f.repo.letters = nil
				status, response = navigationGET(t, router)
				data = decodeSceneData[HomeMailboxSceneData](t, response)
				if status != 200 || data.Letters == nil || len(data.Letters) != 0 || f.executions != 0 || f.updates != 0 {
					t.Fatal("empty/mutation")
				}
				f.repo.readErr = errors.New("mailbox failure")
				if status, _ := navigationGET(t, router); status != 500 {
					t.Fatal("hidden mailbox failure")
				}
			})
		}
	}
}
