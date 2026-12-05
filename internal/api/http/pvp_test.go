package http_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	apihttp "github.com/witchcraze/party2re/internal/api/http"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/pvp"
)

// stubColosseumPvPService serves the PvP room reads; commands are Gateway tests.
type stubColosseumPvPService struct {
	apihttp.PvPService
}

func (s *stubColosseumPvPService) GetRoom(ctx context.Context, roomID string) (pvp.RoomDetail, error) {
	if roomID != "room-1" {
		return pvp.RoomDetail{}, pvp.ErrRoomNotFound
	}
	return pvp.RoomDetail{
		Room: pvp.ColosseumRoom{
			ID:                roomID,
			Name:              "Test Room",
			LeaderCharacterID: "c1",
			LeaderName:        "Hero",
			Status:            pvp.StatusRecruiting,
		},
	}, nil
}

func (s *stubColosseumPvPService) ListRooms(ctx context.Context) ([]pvp.RoomSummary, error) {
	return []pvp.RoomSummary{
		{
			ID:                "room-1",
			Name:              "Test Room",
			LeaderCharacterID: "c1",
			LeaderName:        "Hero",
			MemberNames:       []string{"Hero"},
			CurrentMembers:    1,
			MaxMembers:        4,
			Bet:               100,
			Status:            pvp.StatusRecruiting,
		},
	}, nil
}

func TestColosseumPvPEndpoints(t *testing.T) {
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

	stubPvP := &stubColosseumPvPService{}
	h := newTestHandler(
		t,
		pService,
		cService,
		&stubAdventureService{},
		&stubShopService{},
		apihttp.WithPvP(stubPvP),
	)
	router := h.Router()

	t.Run("GET /pvp/rooms retired", func(t *testing.T) {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/pvp/rooms", nil))
		if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("expected retired route, got %d", rec.Code)
		}
	})

	t.Run("GET /pvp/rooms/{room_id} - success", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/pvp/rooms/room-1", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", rec.Code)
		}
	})

	t.Run("GET /pvp/rooms/{room_id} - not found", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/pvp/rooms/unknown", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 NotFound, got %d", rec.Code)
		}
	})
}
