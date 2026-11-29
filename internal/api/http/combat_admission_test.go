package http_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	apihttp "github.com/witchcraze/party2re/internal/api/http"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/party"
)

func TestPartyCombatAdmissionHTTP(t *testing.T) {
	for _, domain := range []string{"dungeons"} {
		for _, tc := range []struct {
			name   string
			err    error
			status int
		}{
			{"saved roster", nil, 200},
			{"fake party", party.ErrNotFound, 400},
			{"unrelated member", party.ErrCharacterNotInParty, 400},
			{"nonleader", party.ErrNotPartyLeader, 403},
			{"not recruiting", party.ErrPartyNotRecruiting, 422},
			{"busy dungeon member", dungeon.ErrActiveExpeditionExists, 422},
			{"sleeping member", party.ErrMemberBusy, 422},
		} {
			t.Run(domain+"/"+tc.name, func(t *testing.T) {
				called := false
				verify := func(actor string, ids []string) {
					called = true
					if actor != "c1" || len(ids) != 0 {
						t.Fatalf("HTTP invented or changed the roster: %s %v", actor, ids)
					}
				}
				ds := &stubDungeonService{startPartyExpeditionFn: func(ctx context.Context, actor string, ids []string, target, partyID string) (*dungeon.ActiveExpedition, error) {
					verify(actor, ids)
					return &dungeon.ActiveExpedition{}, tc.err
				}}
				player := coreplayer.Player{ID: "p1"}
				h := newTestHandler(t, &stubPlayerService{authenticateFn: alwaysAuthPlayer(player)}, &stubCharacterService{getFn: func(context.Context, string) (corecharacter.Character, error) {
					return corecharacter.Character{ID: "c1", PlayerID: player.ID}, nil
				}}, &stubAdventureService{}, &stubShopService{}, apihttp.WithDungeon(ds))
				body := `{"dungeon_id":"dungeon-01"}`
				req := jsonRequest(t, http.MethodPost, "/characters/c1/"+domain+"/party-start", body)
				req.Header.Set("Authorization", "Bearer valid-token")
				rec := httptest.NewRecorder()
				h.Router().ServeHTTP(rec, req)
				if !called || rec.Code != tc.status {
					t.Fatalf("called=%v status=%d body=%s", called, rec.Code, rec.Body.String())
				}
			})
		}
	}
}

func TestStartOutcomeUnknownHTTP(t *testing.T) {
	causeSave := errors.New("secret save response lost")
	causeCleanup := errors.New("secret cleanup failure")
	player := coreplayer.Player{ID: "p1"}
	for _, tc := range []struct {
		name, path, body string
		sentinel         error
	}{
		{"dungeon solo", "/characters/c1/dungeons/start", `{"dungeon_id":"dungeon-01"}`, dungeon.ErrStartOutcomeUnknown},
		{"dungeon party", "/characters/c1/dungeons/party-start", `{"dungeon_id":"dungeon-01"}`, dungeon.ErrStartOutcomeUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logBuf bytes.Buffer
			prevLogger := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, nil)))
			t.Cleanup(func() { slog.SetDefault(prevLogger) })

			joined := errors.Join(tc.sentinel, causeSave, causeCleanup)
			ds := &stubDungeonService{
				startExpeditionFn: func(context.Context, string, string) (*dungeon.ActiveExpedition, error) { return nil, joined },
				startPartyExpeditionFn: func(context.Context, string, []string, string, string) (*dungeon.ActiveExpedition, error) {
					return nil, joined
				},
			}
			h := newTestHandler(t, &stubPlayerService{authenticateFn: alwaysAuthPlayer(player)}, &stubCharacterService{getFn: func(context.Context, string) (corecharacter.Character, error) {
				return corecharacter.Character{ID: "c1", PlayerID: player.ID}, nil
			}}, &stubAdventureService{}, &stubShopService{}, apihttp.WithDungeon(ds))
			req := jsonRequest(t, http.MethodPost, tc.path, tc.body)
			req.Header.Set("Authorization", "Bearer valid-token")
			rec := httptest.NewRecorder()
			h.Router().ServeHTTP(rec, req)
			body := rec.Body.String()
			wantStatus := http.StatusInternalServerError
			if rec.Code != wantStatus || !strings.Contains(body, "internal server error") || strings.Contains(body, tc.sentinel.Error()) || strings.Contains(body, "secret") {
				t.Fatalf("status=%d body=%s", rec.Code, body)
			}
			logged := logBuf.String()
			if !strings.Contains(logged, tc.sentinel.Error()) || !strings.Contains(logged, "secret save response lost") || !strings.Contains(logged, "secret cleanup failure") {
				t.Fatalf("expected joined error details in server log, got %q", logged)
			}
		})
	}
}
