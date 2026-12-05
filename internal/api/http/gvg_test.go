package http_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	apihttp "github.com/witchcraze/party2re/internal/api/http"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/gvg"
)

type stubGvGService struct {
	apihttp.GvGService
	getRoomFn     func(ctx context.Context, roomID string) (gvg.RoomDetail, error)
	listRoomsFn   func(ctx context.Context) ([]gvg.RoomSummary, error)
	getStandingFn func(ctx context.Context, guildID string) (gvg.GvGStanding, error)
}

func (s *stubGvGService) GetRoom(ctx context.Context, roomID string) (gvg.RoomDetail, error) {
	if s.getRoomFn != nil {
		return s.getRoomFn(ctx, roomID)
	}
	if roomID != "gvg-room-1" {
		return gvg.RoomDetail{}, gvg.ErrRoomNotFound
	}
	return gvg.RoomDetail{
		Room: gvg.GvGRoom{
			ID:                roomID,
			Name:              "Test GvG Room",
			LeaderCharacterID: "c1",
			LeaderName:        "Hero",
			Status:            gvg.StatusRecruiting,
		},
	}, nil
}

func (s *stubGvGService) ListRooms(ctx context.Context) ([]gvg.RoomSummary, error) {
	if s.listRoomsFn != nil {
		return s.listRoomsFn(ctx)
	}
	return []gvg.RoomSummary{
		{
			ID:                "gvg-room-1",
			Name:              "Test GvG Room",
			LeaderCharacterID: "c1",
			LeaderName:        "Hero",
			MemberNames:       []string{"Hero"},
			CurrentMembers:    1,
			MaxMembers:        8,
			PrizePool:         2,
			Status:            gvg.StatusRecruiting,
		},
	}, nil
}

func (s *stubGvGService) GetStanding(ctx context.Context, guildID string) (gvg.GvGStanding, error) {
	if s.getStandingFn != nil {
		return s.getStandingFn(ctx, guildID)
	}
	if guildID != "g1" {
		return gvg.GvGStanding{}, gvg.ErrGuildNotFound
	}
	return gvg.GvGStanding{
		GuildID:      guildID,
		GuildName:    "Crimson",
		BronzeMedals: 2,
	}, nil
}

func TestGvGEndpoints(t *testing.T) {
	player := coreplayer.Player{ID: "p1", Username: "hero"}
	char := corecharacter.Character{ID: "c1", PlayerID: "p1", Name: "Hero", Money: 1000}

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

	stubGvG := &stubGvGService{}
	h := newTestHandler(
		t,
		pService,
		cService,
		&stubAdventureService{},
		&stubShopService{},
		apihttp.WithGvG(stubGvG),
	)
	router := h.Router()

	t.Run("GET /gvg/rooms - success", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/gvg/rooms", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("GET /gvg/rooms/{room_id} - success", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/gvg/rooms/gvg-room-1", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("batch start and advance routes are retired", func(t *testing.T) {
		for _, path := range []string{"/characters/c1/gvg/rooms/gvg-room-1/start", "/characters/c1/gvg/rooms/gvg-room-1/advance"} {
			req := jsonRequest(t, http.MethodPost, path, `{"expected_round":1}`)
			req.Header.Set("Authorization", "Bearer valid-token")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("%s: status=%d", path, rec.Code)
			}
		}
	})

	t.Run("GET /gvg/standings/{guild_id} - success", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/gvg/standings/g1", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
		}
		var standing map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &standing); err != nil {
			t.Fatal(err)
		}
		if standing["guild_id"] != "g1" || standing["bronze_medals"] != float64(2) {
			t.Fatalf("unexpected medal response: %v", standing)
		}
		for _, field := range []string{"wins", "losses", "draws", "victory_points"} {
			if _, found := standing[field]; found {
				t.Errorf("unexpected counter %q in medal response", field)
			}
		}
	})
}

type gvgHTTPStandingRepo struct{}

func (gvgHTTPStandingRepo) GetOrCreateStanding(context.Context, string) (gvg.GvGStanding, error) {
	return gvg.GvGStanding{}, nil
}

type gvgHTTPGuildRepo struct {
	guilds     map[string]guild.Guild
	charGuilds map[string]string
}

func (r gvgHTTPGuildRepo) GetGuild(_ context.Context, guildID string) (guild.Guild, []guild.Member, error) {
	g, ok := r.guilds[guildID]
	if !ok {
		return guild.Guild{}, nil, guild.ErrGuildNotFound
	}
	return g, nil, nil
}

func (r gvgHTTPGuildRepo) GetGuildByCharacter(_ context.Context, charID string) (guild.Guild, guild.Member, error) {
	gid, ok := r.charGuilds[charID]
	if !ok {
		return guild.Guild{}, guild.Member{}, guild.ErrCharacterNotInGuild
	}
	g, ok := r.guilds[gid]
	if !ok {
		return guild.Guild{}, guild.Member{}, guild.ErrGuildNotFound
	}
	return g, guild.Member{GuildID: gid, CharacterID: charID}, nil
}

type gvgHTTPCharRepo struct {
	chars map[string]corecharacter.Character
}

func (r gvgHTTPCharRepo) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	c, ok := r.chars[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func (r gvgHTTPCharRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	return r.FindByID(ctx, id)
}

func (r gvgHTTPCharRepo) Update(_ context.Context, c corecharacter.Character) error {
	r.chars[c.ID] = c
	return nil
}

func TestGvGHTTPRoomReadsHideVerifier(t *testing.T) {
	player := coreplayer.Player{ID: "p1", Username: "hero"}
	chars := map[string]corecharacter.Character{
		"c1": {ID: "c1", PlayerID: "p1", Name: "Leader", JobID: "warrior", Level: 10, Stats: corecharacter.Stats{HP: 100, MaxHP: 100}},
		"c2": {ID: "c2", PlayerID: "p1", Name: "Joiner", JobID: "mage", Level: 10, Stats: corecharacter.Stats{HP: 100, MaxHP: 100}},
	}
	pService := &stubPlayerService{authenticateFn: alwaysAuthPlayer(player)}
	cService := &stubCharacterService{
		getFn: func(_ context.Context, id string) (corecharacter.Character, error) {
			c, ok := chars[id]
			if !ok {
				return corecharacter.Character{}, corecharacter.ErrNotFound
			}
			return c, nil
		},
	}
	guildRepo := gvgHTTPGuildRepo{
		guilds: map[string]guild.Guild{
			"g1": {ID: "g1", Name: "Crimson", Color: "#FF3333"},
			"g2": {ID: "g2", Name: "Azure", Color: "#33CCFF"},
		},
		charGuilds: map[string]string{"c1": "g1", "c2": "g2"},
	}
	svc, err := gvg.NewService(
		gvg.NewMemoryRoomRepository(),
		gvgHTTPStandingRepo{},
		guildRepo,
		gvgHTTPCharRepo{chars: chars},
	)
	if err != nil {
		t.Fatal(err)
	}
	router := newTestHandler(t, pService, cService, &stubAdventureService{}, &stubShopService{}, apihttp.WithGvG(svc)).Router()

	assertNoSecret := func(label, body, hash string) {
		t.Helper()
		if strings.Contains(body, "password_hash") || strings.Contains(body, `"secret"`) || (hash != "" && strings.Contains(body, hash)) {
			t.Fatalf("%s exposed secret verifier in HTTP JSON: %s", label, body)
		}
	}

	created, err := svc.CreateRoom(context.Background(), "c1", gvg.CreateRoomRequest{Name: "SecretWar", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	gotRoom, err := svc.GetRoom(context.Background(), created.Room.ID)
	if err != nil {
		t.Fatal(err)
	}

	listRec := httptest.NewRecorder()
	router.ServeHTTP(listRec, httptest.NewRequest(http.MethodGet, "/gvg/rooms", nil))
	if listRec.Code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", listRec.Code, listRec.Body.String())
	}
	var listResp struct {
		Rooms []gvg.RoomSummary `json:"rooms"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Rooms) != 1 || !listResp.Rooms[0].HasPassword {
		t.Fatalf("expected HasPassword=true in listing, got %+v", listResp.Rooms)
	}
	assertNoSecret("list", listRec.Body.String(), gotRoom.Room.PasswordHash)

	getRec := httptest.NewRecorder()
	router.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, "/gvg/rooms/"+created.Room.ID, nil))
	if getRec.Code != http.StatusOK {
		t.Fatalf("get status=%d body=%s", getRec.Code, getRec.Body.String())
	}
	assertNoSecret("get", getRec.Body.String(), gotRoom.Room.PasswordHash)
}
