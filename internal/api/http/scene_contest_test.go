package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/character"
	"github.com/witchcraze/party2re/internal/contest"
	"github.com/witchcraze/party2re/internal/pagination"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

type contestFixture struct {
	*gatewayFixture
	service     ContestService
	overview    contest.ContestOverview
	overviewErr error
	photos      []contest.Photo
	photosErr   error
	captureErr  error
	captured    []contest.ScreenshotCapture
	entryErr    error
	wait        time.Duration
}

func (f *contestFixture) GetOverview(context.Context) (contest.ContestOverview, error) {
	return f.overview, f.overviewErr
}
func (f *contestFixture) CaptureScreenshot(ctx context.Context, actor string, capture contest.ScreenshotCapture) (contest.Photo, error) {
	if _, err := f.execute(ctx, actor, 0); err != nil {
		return contest.Photo{}, err
	}
	if f.captureErr != nil {
		return contest.Photo{}, f.captureErr
	}
	f.captured = append(f.captured, capture)
	return contest.Photo{ID: "p-shot", CharacterID: actor, Capture: capture}, nil
}
func (f *contestFixture) ListScreenshotFeed(context.Context, int, int) (pagination.Page[contest.ScreenshotFeedEntry], error) {
	return pagination.NewPage([]contest.ScreenshotFeedEntry{}, 0, 20, 0), nil
}
func (f *contestFixture) ListPhotos(context.Context, string) ([]contest.Photo, error) {
	return f.photos, f.photosErr
}
func (f *contestFixture) DeletePhoto(ctx context.Context, actor, _ string) error {
	_, err := f.execute(ctx, actor, 0)
	return err
}
func (f *contestFixture) EnterContest(ctx context.Context, actor, photoID, title string) (contest.ContestEntry, error) {
	_, err := f.execute(ctx, actor, 0)
	if err != nil && !errors.Is(err, contest.ErrScheduleFailed) {
		return contest.ContestEntry{}, err
	}
	return contest.ContestEntry{ID: "e1", Round: 4, PhotoID: photoID, Title: title, Capture: contest.ScreenshotCapture{Members: []contest.ScreenshotMember{}, Logs: []contest.ScreenshotLogEntry{}}}, f.entryErr
}
func (f *contestFixture) Vote(ctx context.Context, actor, entryID, comment string) (contest.ContestVote, error) {
	_, err := f.execute(ctx, actor, 0)
	return contest.ContestVote{ID: "v1", Round: 3, EntryID: entryID, Comment: comment}, err
}
func (f *contestFixture) GetPastResults(context.Context) (*contest.ContestRound, []contest.ContestEntry, error) {
	return nil, nil, nil
}
func (f *contestFixture) GetLegends(context.Context, int, int) (pagination.Page[contest.ContestLegend], error) {
	return pagination.Page[contest.ContestLegend]{}, nil
}
func (f *contestFixture) SettleContest(context.Context, bool) (contest.SettlementResult, error) {
	return contest.SettlementResult{}, nil
}
func (f *contestFixture) ReconcileSettlementSchedule(context.Context) error { return nil }

func (f *contestFixture) router(t *testing.T, destination string, options ...Option) (*gatewayNavigationStore, http.Handler) {
	t.Helper()
	store := &gatewayNavigationStore{selection: playercontext.Selection{Destination: destination}}
	timers := timertest.NewMemoryService()
	pc := contexttest.NewService(f.gatewayFixture, timers, playercontext.WithActionWait(timers, f.wait), testNavigation(store,
		playercontext.SceneDefinition{ID: "town", Pageable: true}, playercontext.SceneDefinition{ID: "bank", Parent: "town"},
		playercontext.SceneDefinition{ID: "contest", Parent: "town"}, playercontext.SceneDefinition{ID: "home", Parent: "town"},
		playercontext.SceneDefinition{ID: "home_inbox", Parent: "home"}))
	service := f.service
	if service == nil {
		service = f
	}
	opts := append([]Option{WithContest(service), WithPlayerContext(pc), func(h *Handler) { h.homes = f.gatewayFixture }}, options...)
	h, err := NewTestHandler(f.gatewayFixture, f.gatewayFixture, &struct{ AdventureService }{}, &struct{ ShopService }{}, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return store, h.Router()
}

func newContestFixture(t *testing.T) *contestFixture {
	return &contestFixture{gatewayFixture: newGatewayFixture(t),
		overview: contest.ContestOverview{ActiveRound: &contest.ContestRound{Round: 3, Status: contest.StatusActive}, MinEntries: 5,
			ActiveEntries: []contest.OpenEntry{{ID: "e9", Title: "夕焼け", Capture: contest.ScreenshotCapture{Members: []contest.ScreenshotMember{}, Logs: []contest.ScreenshotLogEntry{}}}}},
		photos: []contest.Photo{
			{ID: "p-new", Capture: contest.ScreenshotCapture{Title: "新", Members: []contest.ScreenshotMember{}, Logs: []contest.ScreenshotLogEntry{}}},
			{ID: "p-old", Capture: contest.ScreenshotCapture{Title: "旧", Members: []contest.ScreenshotMember{}, Logs: []contest.ScreenshotLogEntry{}}},
		},
	}
}

func TestContestSceneObservesRoundAndPhotos(t *testing.T) {
	f := newContestFixture(t)
	store, router := f.router(t, "contest", WithPlaceLog(&fakePlaceLog{}))
	status, observation := navigationGET(t, router)
	data := decodeSceneData[ContestSceneData](t, observation)
	if status != 200 || observation.Scene.Title != "フォトコン会場" || observation.Scene.Support.Observation != "details" ||
		data.Parent != "town" || data.ActiveRound == nil || data.ActiveRound.Round != 3 || len(data.Photos) != 2 {
		t.Fatalf("contest: %d %+v", status, data)
	}
	for _, action := range []string{"contest_enter", "contest_vote", "contest_photo_delete", "npc_talk", "npc_inspect", "place_say", "place_screenshot", "scene_back"} {
		if !offered(observation, action) {
			t.Fatalf("missing choice %s", action)
		}
	}
	for _, fail := range []func(){
		func() { f.overviewErr = errors.New("private round read") },
		func() { f.overviewErr, f.photosErr = nil, errors.New("private photo read") },
	} {
		fail()
		if status, observation := navigationGET(t, router); status != 500 || observation.Scene.Data != nil {
			t.Fatalf("partial observation: %d", status)
		}
	}
	if store.writes != 0 || f.executions != 0 {
		t.Fatalf("GET wrote: %d %d", store.writes, f.executions)
	}
}

func TestContestCommandReplies(t *testing.T) {
	for _, tc := range []struct {
		action, params string
		entryErr       error
		want           string
		warning        bool
	}{
		{"contest_enter", `{"photo_id":"p-old","title":"春光"}`, nil, "第4回フォトコンテストへのご応募、承りました。「春光」ですわね。", false},
		{"contest_enter", `{"photo_id":"p-old","title":"春光"}`, fmt.Errorf("%w: queue", contest.ErrScheduleFailed), "第4回フォトコンテストへのご応募、承りました。「春光」ですわね。", true},
		{"contest_vote", `{"entry_id":"e9","comment":"すてき"}`, nil, "「夕焼け」に一票を入れました。", false},
		{"contest_vote", `{"entry_id":"e9"}`, nil, "「夕焼け」に一票を入れました。", false},
		{"contest_photo_delete", `{"photo_id":"p-old"}`, nil, "アルバムから2枚目を取り除きましたわ。", false},
	} {
		t.Run(tc.action+tc.want, func(t *testing.T) {
			f := newContestFixture(t)
			f.entryErr = tc.entryErr
			log := &fakePlaceLog{}
			f.wait = time.Minute
			_, router := f.router(t, "contest", WithPlaceLog(log))
			status, raw := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody(tc.action, tc.params), nil)
			if tc.action == "contest_enter" {
				assertEcho(t, log, status, raw, echoCase{action: tc.action, actor: "＠えんとりー>2枚目＠だいめい>春光", reply: tc.want})
				if waitMS(t, raw) == 0 {
					t.Fatal("entry released wait")
				}
			} else if log.writes != 0 || waitMS(t, raw) != 0 {
				t.Fatalf("private response: rows %+v wait %d", log.rows, waitMS(t, raw))
			}
			got := tavernResult[ContestResult](t, raw)
			if status != 200 || got.Message != tc.want || (got.Warning != "") != tc.warning {
				t.Fatalf("%s: %d %+v", tc.action, status, got)
			}
		})
	}
}

func TestContestEntryNeedsPhotoNumberBeforeCommit(t *testing.T) {
	f := newContestFixture(t)
	f.photosErr = errors.New("album unavailable")
	log := &fakePlaceLog{}
	_, router := f.router(t, "contest", WithPlaceLog(log))
	status, _ := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("contest_enter", `{"photo_id":"p-new","title":"春光"}`), nil)
	if status != 500 || f.executions != 0 || log.writes != 0 {
		t.Fatalf("entry without album: %d calls %d writes %d", status, f.executions, log.writes)
	}
}

func TestContestCommandErrors(t *testing.T) {
	for _, tc := range []struct {
		action, params string
		err            error
		code, text     string
		status         int
	}{
		{"contest_enter", `{"photo_id":"p-new","title":"ignored"}`, contest.ErrTitleEmpty, "CONTEST_REFUSED", "Enter a title for this photo.", 409},
		{"contest_enter", `{"photo_id":"p-new","title":"ignored"}`, contest.ErrTitleHasWhitespace, "CONTEST_REFUSED", "Title cannot contain whitespace.", 409},
		{"contest_enter", `{"photo_id":"p-new","title":"ignored"}`, contest.ErrTitleHasFullwidthAt, "CONTEST_REFUSED", "Title cannot contain fullwidth @.", 409},
		{"contest_enter", `{"photo_id":"p-new","title":"ignored"}`, contest.ErrTitleHasForbiddenChars, "CONTEST_REFUSED", `Title cannot contain , ; " ' & < > or @.`, 409},
		{"contest_enter", `{"photo_id":"p-new","title":"ignored"}`, contest.ErrTitleTooLong, "CONTEST_REFUSED", "Title must be 40 characters or fewer.", 409},
		{"contest_enter", `{"photo_id":"p-new","title":"ignored"}`, contest.ErrInvalidTitle, "CONTEST_REFUSED", "Title contains characters that cannot be used.", 409},
		{"contest_enter", `{"photo_id":"p-new","title":"夏"}`, contest.AlreadyEnteredError{Title: "春光"}, "CONTEST_ALREADY_ENTERED", `You have already entered this contest with "春光".`, 409},
		{"contest_enter", `{"photo_id":"p-new","title":"夏"}`, contest.ErrDuplicateTitle, "CONTEST_DUPLICATE_TITLE", "An entry with that title already exists. Choose another title.", 409},
		{"contest_enter", `{"photo_id":"p-new","title":"夏"}`, contest.ErrConsecutiveEntryDisallowed, "CONTEST_CONSECUTIVE_ENTRY", "You cannot enter consecutive photo contests.", 409},
		{"contest_vote", `{"entry_id":"e9"}`, contest.ErrAlreadyVoted, "CONTEST_REFUSED", "You have already voted in photo contest round 3.", 409},
		{"contest_vote", `{"entry_id":"x"}`, contest.ErrEntryNotFound, "CONTEST_ENTRY_NOT_FOUND", "", 400},
		{"contest_photo_delete", `{"photo_id":"x"}`, contest.ErrPhotoNotFound, "CONTEST_PHOTO_NOT_FOUND", "", 400},
		{"contest_enter", `{"photo_id":"p-new","title":"夏"}`, errors.New("private storage failure"), "EXECUTION_FAILED", "", 500},
	} {
		t.Run(tc.action+tc.code+tc.params, func(t *testing.T) {
			f := newContestFixture(t)
			f.executionErr = fmt.Errorf("private wrapped: %w", tc.err)
			_, router := f.router(t, "contest")
			status, got := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody(tc.action, tc.params), nil)
			assertGatewayError(t, got, tc.code)
			var detail ErrorDetail
			if err := json.Unmarshal(got["error"], &detail); err != nil {
				t.Fatal(err)
			}
			if status != tc.status || strings.Contains(fmt.Sprint(got), "private") || !strings.Contains(detail.Message, tc.text) {
				t.Fatalf("error mapping: %d %s", status, got)
			}
		})
	}
}

func TestContestCommandsRequireTheHall(t *testing.T) {
	for _, scene := range []string{"bank", "town"} {
		f := newContestFixture(t)
		_, router := f.router(t, scene)
		if status, got := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("contest_vote", `{"entry_id":"e9"}`), nil); status != 409 || f.executions != 0 {
			t.Fatalf("vote from %s: %d %s", scene, status, got)
		}
	}
}

func TestPlaceScreenshotCapturesServerPlaceAndRejectsInvalidScenes(t *testing.T) {
	f := newContestFixture(t)
	f.char.Name = "Hero"
	f.char.Color = "#FFFFFF"
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	log := &fakePlaceLog{byPlace: map[placelog.Place][]placelog.Entry{
		{Kind: placelog.KindFacility, ID: "contest"}: {
			{OccurredAt: now, SpeakerKind: placelog.SpeakerCharacter, SpeakerCharacterID: "hero", Name: "Hero", Color: "#FFFFFF", Text: "secret", RecipientCharacterID: "bob"},
			{OccurredAt: now.Add(-time.Second), SpeakerKind: placelog.SpeakerCharacter, SpeakerCharacterID: "hero", Name: "Hero", Color: "#FFFFFF", Text: "public 1"},
			{OccurredAt: now.Add(-2 * time.Second), SpeakerKind: placelog.SpeakerNPC, Name: "@ワコール", Color: "#FF69B4", Text: "public 2"},
			{OccurredAt: now.Add(-3 * time.Second), SpeakerKind: placelog.SpeakerCharacter, SpeakerCharacterID: "bob", Name: "Bob", Color: "#33CCFF", Text: "public 3"},
			{OccurredAt: now.Add(-4 * time.Second), SpeakerKind: placelog.SpeakerCharacter, SpeakerCharacterID: "bob", Name: "Bob", Color: "#33CCFF", Text: "public 4"},
		},
	}}
	members := &fakePlaceMembers{byPlace: map[placelog.Place][]placelog.Member{
		{Kind: placelog.KindFacility, ID: "contest"}: {
			{CharacterID: "hero", Name: "Hero", Color: "#FFFFFF", IconURL: "icon.png", AuraEffect: 2},
		},
	}}
	_, router := f.router(t, "contest", WithPlaceLog(log), WithPlaceMembers(members))

	// Rejects client-supplied scene content and unsafe or overlong titles.
	for _, params := range []string{`{"logs":[]}`, `{"members":[]}`, `{"title":"a\u202eb"}`, `{"title":"` + strings.Repeat("あ", 501) + `"}`} {
		if status, got := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("place_screenshot", params), nil); status != 400 {
			t.Fatalf("%s: expected 400, got %d %s", params, status, got)
		}
	}

	// ＠すくしょ>題名 replaces only the title (lib/system.cgi:165-183); a blank one keeps the place's.
	for params, want := range map[string]string{`{"title":"思い出"}`: "思い出", `{"title":" "}`: "フォトコン会場", `{}`: "フォトコン会場"} {
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("place_screenshot", params), nil)
		if status != 200 {
			t.Fatalf("%s: %d %s", params, status, raw)
		}
		if c := tavernResult[ScreenshotResult](t, raw).Photo.Capture; c.Title != want || len(c.Members) != 2 || len(c.Logs) != 3 {
			t.Fatalf("%s: unexpected capture %+v", params, c)
		}
	}

	// Captures title, ordered members (NPC first), and last 3 non-whisper log rows.
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"place_screenshot"}`, nil)
	if status != 200 {
		t.Fatalf("place_screenshot: %d %s", status, raw)
	}
	res := tavernResult[ScreenshotResult](t, raw)
	if res.Message != "アルバムにスクリーンショットを保存しました。" || res.Photo.Capture.Title != "フォトコン会場" ||
		len(res.Photo.Capture.Members) != 2 || res.Photo.Capture.Members[0].Name != "@ワコール" || res.Photo.Capture.Members[1].Name != "Hero" ||
		len(res.Photo.Capture.Logs) != 3 || res.Photo.Capture.Logs[0].Text != "public 1" || res.Photo.Capture.Logs[2].Text != "public 3" {
		t.Fatalf("unexpected screenshot result: %+v", res)
	}

	// Rejects at 20 stored photos with recovery instruction.
	f.captureErr = contest.ErrMaxPhotosReached
	status, got := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"place_screenshot"}`, nil)
	assertGatewayError(t, got, "CONTEST_REFUSED")
	if status != 409 || !strings.Contains(string(got["error"]), "Delete a photo at the Photo Contest") {
		t.Fatalf("expected 409 cap refusal, got %d %s", status, got)
	}

	// Not offered or executable in scenes without a place log (e.g. home_inbox).
	f.captureErr = nil
	_, inboxRouter := f.router(t, "home_inbox", WithPlaceLog(log), WithPlaceMembers(members), WithHome(nil))
	if _, obs := navigationGET(t, inboxRouter); offered(obs, "place_screenshot") {
		t.Fatalf("place_screenshot should not be offered in home_inbox")
	}
	if status, _ := gatewayRequest(t, inboxRouter, "hero", "session", "application/json", `{"action":"place_screenshot"}`, nil); status != 409 {
		t.Fatalf("expected 409 in home_inbox, got %d", status)
	}
}

// A Party lobby that started or dissolved since observation leaves no roster
// to capture: the screenshot is unavailable, not a server error.
func TestPlaceScreenshotInVanishedPartyLobby(t *testing.T) {
	f := newContestFixture(t)
	pc := contexttest.NewService(f.gatewayFixture, timertest.NewMemoryService(), StandingIn("contest"),
		playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) {
			return []playercontext.Activity{{Kind: "party", ID: "lobby-1", Phase: "recruiting", Role: "member", Actions: []string{"place_say", "place_whisper", "place_screenshot"}}}, nil
		}))
	h, err := NewTestHandler(f.gatewayFixture, f.gatewayFixture, &struct{ AdventureService }{}, &struct{ ShopService }{},
		WithContest(f), WithPlayerContext(pc), WithParty(&partyLobbyStub{}), WithPlaceLog(&fakePlaceLog{}))
	if err != nil {
		t.Fatal(err)
	}
	status, raw := gatewayRequest(t, h.Router(), "hero", "session", "application/json", `{"action":"place_screenshot"}`, nil)
	if status != http.StatusConflict {
		t.Fatalf("place_screenshot: %d %s", status, raw)
	}
	assertGatewayError(t, raw, "ACTION_UNAVAILABLE")
}

type roomMembersCharStub struct {
	CharacterService
	profileCalls      int
	presentationCalls int
	lastIDs           []string
	presentations     map[string]character.Presentation
}

func (s *roomMembersCharStub) GetProfile(context.Context, string) (character.ProfileView, error) {
	s.profileCalls++
	return character.ProfileView{}, errors.New("unexpected per-actor GetProfile call")
}

func (s *roomMembersCharStub) GetPresentations(_ context.Context, ids []string) (map[string]character.Presentation, error) {
	s.presentationCalls++
	s.lastIDs = append([]string(nil), ids...)
	out := make(map[string]character.Presentation, len(ids))
	for _, id := range ids {
		if p, ok := s.presentations[id]; ok {
			out[id] = p
		}
	}
	return out, nil
}

func TestRoomMembersBatchesPresentationReads(t *testing.T) {
	stub := &roomMembersCharStub{
		presentations: map[string]character.Presentation{
			"p1": {CharacterID: "p1", Color: "#112233", AvatarURL: "https://i.imgur.com/AbCdE.gif", AuraEffect: 5},
			"p2": {CharacterID: "p2", Color: "#445566", AvatarURL: "", AuraEffect: 0},
		},
	}
	h := &Handler{characters: stub}

	actors := []RunActorView{
		{ID: "p1", Name: "Alice", Icon: "job_1_f"},
		{ID: "npc-1", Name: "Slime", NPC: true, Icon: "mon_002", Boss: true},
		{ID: "p2", Name: "Bob", TeamID: "#ff0000", Icon: "chr_012"},
		{ID: "p1", Name: "Fallen", Icon: "chr_099"},
	}
	boxes := []RunBoxView{
		{Name: "宝箱", Icon: "mon_900"},
		{Name: "開いた箱", OpenedBy: "Alice"},
	}

	got, err := h.roomMembers(context.Background(), actors, boxes...)
	if err != nil {
		t.Fatalf("roomMembers: %v", err)
	}
	if stub.profileCalls != 0 || stub.presentationCalls != 1 || !slices.Equal(stub.lastIDs, []string{"p1", "p2", "p1"}) {
		t.Fatalf("calls: profile=%d presentation=%d ids=%v", stub.profileCalls, stub.presentationCalls, stub.lastIDs)
	}
	want := []PlaceMember{
		{Kind: "character", Name: "Alice", Color: "#112233", Icon: "job_1_f", IconURL: "https://i.imgur.com/AbCdE.gif", AuraEffect: 5},
		{Kind: "npc", Name: "@Slime", Color: npcColor, Icon: "mon_002", Boss: true},
		{Kind: "character", Name: "Bob", Color: "#ff0000", Icon: "chr_012"},
		{Kind: "character", Name: "Fallen", Color: "#112233", Icon: "chr_099", AuraEffect: 5}, // a grave has no avatar
		{Kind: "npc", Name: "@宝箱", Color: npcColor, Icon: "mon_900"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("members = %+v, want %+v", got, want)
	}

	// NPCs and boxes only: zero character queries.
	stub.presentationCalls = 0
	npcOnly, err := h.roomMembers(context.Background(), []RunActorView{{ID: "npc-1", Name: "@Goblin", NPC: true}}, RunBoxView{Name: "木箱"})
	if err != nil || stub.presentationCalls != 0 || stub.profileCalls != 0 {
		t.Fatalf("npcOnly: err=%v presentationCalls=%d profileCalls=%d", err, stub.presentationCalls, stub.profileCalls)
	}
	wantNPC := []PlaceMember{
		{Kind: "npc", Name: "@Goblin", Color: npcColor},
		{Kind: "npc", Name: "@木箱", Color: npcColor},
	}
	if !slices.Equal(npcOnly, wantNPC) {
		t.Fatalf("npcOnly = %+v, want %+v", npcOnly, wantNPC)
	}

	// A deleted player still in the room is shown as the room shows it.
	ghost, err := h.roomMembers(context.Background(), []RunActorView{{ID: "missing", Name: "Ghost", Icon: "job_1_m"}})
	if err != nil || !slices.Equal(ghost, []PlaceMember{{Kind: "character", Name: "Ghost", Icon: "job_1_m"}}) {
		t.Fatalf("missing player: %+v, %v", ghost, err)
	}
}
