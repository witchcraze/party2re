package http_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	apihttp "github.com/witchcraze/party2re/internal/api/http"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/runhost"
)

type stubGvGService struct {
	createRoomFn  func(ctx context.Context, creatorCharID string, req gvg.CreateRoomRequest) (gvg.RoomDetail, error)
	getRoomFn     func(ctx context.Context, roomID string) (gvg.RoomDetail, error)
	listRoomsFn   func(ctx context.Context) ([]gvg.RoomSummary, error)
	joinRoomFn    func(ctx context.Context, charID string, roomID string, password string) (gvg.RoomDetail, error)
	getStandingFn func(ctx context.Context, guildID string) (gvg.GvGStanding, error)
}

func (s *stubGvGService) CreateRoom(ctx context.Context, creatorCharID string, req gvg.CreateRoomRequest) (gvg.RoomDetail, error) {
	if s.createRoomFn != nil {
		return s.createRoomFn(ctx, creatorCharID, req)
	}
	return gvg.RoomDetail{
		Room: gvg.GvGRoom{
			ID:                "gvg-room-1",
			Name:              req.Name,
			LeaderCharacterID: creatorCharID,
			LeaderName:        "Hero",
			PrizePool:         gvg.InitialPrizeGP,
			MaxMembers:        req.MaxMembers,
			TargetWins:        req.TargetWins,
			Status:            gvg.StatusRecruiting,
			CreatedAt:         time.Now(),
		},
		Members: []gvg.GvGMember{
			{RoomID: "gvg-room-1", CharacterID: creatorCharID, CharacterName: "Hero", GuildID: "g1", GuildColor: "#FF3333", IsLeader: true},
		},
	}, nil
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

func (s *stubGvGService) JoinRoom(ctx context.Context, charID string, roomID string, password string) (gvg.RoomDetail, error) {
	if s.joinRoomFn != nil {
		return s.joinRoomFn(ctx, charID, roomID, password)
	}
	if roomID != "gvg-room-1" {
		return gvg.RoomDetail{}, gvg.ErrRoomNotFound
	}
	return gvg.RoomDetail{
		Room: gvg.GvGRoom{ID: roomID, Status: gvg.StatusRecruiting, PrizePool: 3},
		Members: []gvg.GvGMember{
			{RoomID: roomID, CharacterID: "c1", IsLeader: true},
			{RoomID: roomID, CharacterID: charID, IsLeader: false},
		},
	}, nil
}

func (s *stubGvGService) LeaveRoom(ctx context.Context, charID string, roomID string) (gvg.LeaveResult, error) {
	if roomID != "gvg-room-1" {
		return gvg.LeaveResult{}, gvg.ErrRoomNotFound
	}
	return gvg.LeaveResult{}, nil
}

func (s *stubGvGService) KickMember(context.Context, string, string, string) (gvg.KickResult, error) {
	return gvg.KickResult{}, nil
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

	t.Run("POST /characters/{id}/gvg/rooms - success", func(t *testing.T) {
		req := jsonRequest(t, http.MethodPost, "/characters/c1/gvg/rooms", `{"name":"Clan War","max_members":8,"target_wins":2}`)
		req.Header.Set("Authorization", "Bearer valid-token")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusCreated {
			t.Fatalf("expected 201 Created, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("POST /characters/{id}/gvg/rooms - invalid room name or speed bad request", func(t *testing.T) {
		defer func() { stubGvG.createRoomFn = nil }()
		for _, invalid := range []error{gvg.ErrInvalidRoomName, gvg.ErrInvalidSpeed} {
			stubGvG.createRoomFn = func(_ context.Context, _ string, _ gvg.CreateRoomRequest) (gvg.RoomDetail, error) {
				return gvg.RoomDetail{}, invalid
			}
			req := jsonRequest(t, http.MethodPost, "/characters/c1/gvg/rooms", `{"name":"bad room"}`)
			req.Header.Set("Authorization", "Bearer valid-token")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("%v: expected 400 BadRequest, got %d: %s", invalid, rec.Code, rec.Body.String())
			}
		}
	})

	t.Run("POST /characters/{id}/gvg/rooms - password too long 400", func(t *testing.T) {
		stubGvG.createRoomFn = func(_ context.Context, _ string, _ gvg.CreateRoomRequest) (gvg.RoomDetail, error) {
			return gvg.RoomDetail{}, coreplayer.ErrPasswordTooLong
		}
		defer func() { stubGvG.createRoomFn = nil }()

		req := jsonRequest(t, http.MethodPost, "/characters/c1/gvg/rooms", `{"name":"ClanWar","password":"long"}`)
		req.Header.Set("Authorization", "Bearer valid-token")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 BadRequest, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("POST /characters/{id}/gvg/rooms - friendly guild rejected", func(t *testing.T) {
		stubGvG.createRoomFn = func(_ context.Context, _ string, _ gvg.CreateRoomRequest) (gvg.RoomDetail, error) {
			return gvg.RoomDetail{}, gvg.ErrFriendlyGuildCannotBattle
		}
		defer func() { stubGvG.createRoomFn = nil }()

		req := jsonRequest(t, http.MethodPost, "/characters/c1/gvg/rooms", `{"name":"Clan War"}`)
		req.Header.Set("Authorization", "Bearer valid-token")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 Unprocessable Entity, got %d: %s", rec.Code, rec.Body.String())
		}
	})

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

	t.Run("POST /characters/{id}/gvg/rooms/{room_id}/join - success", func(t *testing.T) {
		req := jsonRequest(t, http.MethodPost, "/characters/c1/gvg/rooms/gvg-room-1/join", `{}`)
		req.Header.Set("Authorization", "Bearer valid-token")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("POST /characters/{id}/gvg/rooms/{room_id}/join - guild member limit exceeded", func(t *testing.T) {
		stubGvG.joinRoomFn = func(_ context.Context, _ string, _ string, _ string) (gvg.RoomDetail, error) {
			return gvg.RoomDetail{}, gvg.ErrGuildMemberLimitExceeded
		}
		defer func() { stubGvG.joinRoomFn = nil }()

		req := jsonRequest(t, http.MethodPost, "/characters/c1/gvg/rooms/gvg-room-1/join", `{}`)
		req.Header.Set("Authorization", "Bearer valid-token")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 Unprocessable Entity, got %d: %s", rec.Code, rec.Body.String())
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
	lookupErr  error
}

func (r gvgHTTPGuildRepo) GetGuild(_ context.Context, guildID string) (guild.Guild, []guild.Member, error) {
	g, ok := r.guilds[guildID]
	if !ok {
		return guild.Guild{}, nil, guild.ErrGuildNotFound
	}
	return g, nil, nil
}

func (r gvgHTTPGuildRepo) GetGuildByCharacter(_ context.Context, charID string) (guild.Guild, guild.Member, error) {
	if r.lookupErr != nil {
		return guild.Guild{}, guild.Member{}, r.lookupErr
	}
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

func TestGvGHTTPAdmissionLookupErrors(t *testing.T) {
	player := coreplayer.Player{ID: "p1", Username: "hero"}
	char := corecharacter.Character{ID: "c1", PlayerID: player.ID, Stats: corecharacter.Stats{HP: 100}}
	players := &stubPlayerService{authenticateFn: alwaysAuthPlayer(player)}
	characters := &stubCharacterService{getFn: func(context.Context, string) (corecharacter.Character, error) { return char, nil }}
	storageErr := errors.New("admission lookup unavailable")
	for _, tc := range []struct {
		name             string
		guildErr, runErr error
		status           int
	}{
		{name: "no membership", guildErr: guild.ErrCharacterNotInGuild, status: http.StatusUnprocessableEntity},
		{name: "membership lookup failure", guildErr: storageErr, status: http.StatusInternalServerError},
		{name: "active run", runErr: runhost.ErrBusy, status: http.StatusUnprocessableEntity},
		{name: "run lookup failure", runErr: storageErr, status: http.StatusInternalServerError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, err := gvg.NewService(gvg.NewMemoryRoomRepository(), gvgHTTPStandingRepo{},
				gvgHTTPGuildRepo{lookupErr: tc.guildErr}, gvgHTTPCharRepo{chars: map[string]corecharacter.Character{char.ID: char}})
			if err != nil {
				t.Fatal(err)
			}
			svc.SetEntryCheck(func(context.Context, string) error { return tc.runErr })
			router := newTestHandler(t, players, characters, &stubAdventureService{}, &stubShopService{}, apihttp.WithGvG(svc)).Router()
			for _, op := range []struct{ name, path, body string }{
				{"create", "/characters/c1/gvg/rooms", `{"name":"ClanWar"}`},
				{"join", "/characters/c1/gvg/rooms/room/join", `{}`},
			} {
				t.Run(op.name, func(t *testing.T) {
					req := jsonRequest(t, http.MethodPost, op.path, op.body)
					req.Header.Set("Authorization", "Bearer valid-token")
					rec := httptest.NewRecorder()
					router.ServeHTTP(rec, req)
					if rec.Code != tc.status {
						t.Fatalf("status = %d, want %d, body = %s", rec.Code, tc.status, rec.Body)
					}
					if rec.Code == http.StatusInternalServerError && strings.TrimSpace(rec.Body.String()) != `{"error":"internal server error"}` {
						t.Fatalf("unexpected error response: %s", rec.Body)
					}
				})
			}
		})
	}
}

func TestGvGHTTPPasswordPolicyAndNoVerifierLeak(t *testing.T) {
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

	createReq := jsonRequest(t, http.MethodPost, "/characters/c1/gvg/rooms", `{"name":"SecretWar","password":"secret"}`)
	createReq.Header.Set("Authorization", "Bearer valid-token")
	createRec := httptest.NewRecorder()
	router.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", createRec.Code, createRec.Body.String())
	}
	var created gvg.RoomDetail
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	gotRoom, err := svc.GetRoom(context.Background(), created.Room.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertNoSecret("create", createRec.Body.String(), gotRoom.Room.PasswordHash)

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

	wrongReq := jsonRequest(t, http.MethodPost, "/characters/c2/gvg/rooms/"+created.Room.ID+"/join", `{"password":"wrong"}`)
	wrongReq.Header.Set("Authorization", "Bearer valid-token")
	wrongRec := httptest.NewRecorder()
	router.ServeHTTP(wrongRec, wrongReq)
	if wrongRec.Code != http.StatusForbidden {
		t.Fatalf("wrong password status=%d body=%s", wrongRec.Code, wrongRec.Body.String())
	}

	okReq := jsonRequest(t, http.MethodPost, "/characters/c2/gvg/rooms/"+created.Room.ID+"/join", `{"password":"secret"}`)
	okReq.Header.Set("Authorization", "Bearer valid-token")
	okRec := httptest.NewRecorder()
	router.ServeHTTP(okRec, okReq)
	if okRec.Code != http.StatusOK {
		t.Fatalf("valid password status=%d body=%s", okRec.Code, okRec.Body.String())
	}
	assertNoSecret("join", okRec.Body.String(), gotRoom.Room.PasswordHash)
}
