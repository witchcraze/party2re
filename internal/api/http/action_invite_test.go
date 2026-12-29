package http

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/casino"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

func invite(t *testing.T, router http.Handler, action, params string) (int, map[string]json.RawMessage) {
	t.Helper()
	return gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"`+action+`","params":`+params+`}`, nil)
}

func inviteCandidates(t *testing.T, raw map[string]json.RawMessage) InviteCandidates {
	t.Helper()
	var c InviteCandidates
	if err := json.Unmarshal(raw["result"], &c); err != nil {
		t.Fatal(err)
	}
	return c
}

// pvpInviteRouter has a pre-start PvP activity and no PvP service, so a
// successful invitation cannot have touched the room (_skill.cgi:769-779).
func pvpInviteRouter(t *testing.T, round int) (*fakePlaceLog, *fakePlaceMembers, http.Handler) {
	return roomInviteRouter(t, "pvp", "pvp_invite", round)
}

// roomInviteRouter observes the actor as a member of room ROOM of kind; the
// activity offers action only before round 1, as the composition root does.
func roomInviteRouter(t *testing.T, kind, action string, round int, opts ...Option) (*fakePlaceLog, *fakePlaceMembers, http.Handler) {
	t.Helper()
	f := newBankGatewayFixture(t)
	timers := timertest.NewMemoryService()
	actions := []string{}
	if round == 0 {
		actions = append(actions, action)
	}
	pc := contexttest.NewService(f.gatewayFixture, f.gatewayFixture, timers, StandingIn("town"),
		playercontext.WithActionWait(timers, playercontext.DefaultActionWait),
		playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) {
			return []playercontext.Activity{{Kind: kind, ID: "ROOM", Round: round, Role: "member", Actions: actions}}, nil
		}))
	log := &fakePlaceLog{byPlace: map[placelog.Place][]placelog.Entry{}}
	members := &fakePlaceMembers{byPlace: map[placelog.Place][]placelog.Member{placelog.QuestLobbyPlace: {{CharacterID: "bob", Name: "Bob", Color: "#123456"}}}}
	h, err := NewTestHandler(f.gatewayFixture, f.gatewayFixture, &struct{ AdventureService }{}, &struct{ ShopService }{},
		append(opts, WithPlayerContext(pc), WithPlaceLog(log), WithPlaceMembers(members), WithSpeechNames(fakeCharacterNames{"Bob": "bob", "Carol": "carol"}))...)
	if err != nil {
		t.Fatal(err)
	}
	return log, members, h.Router()
}

func TestPvPInviteListsTheQuestLobbyAndWhispersIntoItsLog(t *testing.T) {
	log, _, router := pvpInviteRouter(t, 0)

	status, raw := invite(t, router, "pvp_invite", `{"room_id":"ROOM"}`)
	if c := inviteCandidates(t, raw); status != 200 || c.Message != "招待する相手を選んでください。" || len(c.Candidates) != 1 || c.Candidates[0] != (PlaceMember{Kind: "character", Name: "Bob", Color: "#123456"}) || len(log.byPlace) != 0 {
		t.Fatalf("listing: %d %s %+v", status, raw["error"], log.byPlace)
	}

	// Any existing character may be invited, present in the lobby or not.
	status, raw = invite(t, router, "pvp_invite", `{"room_id":"ROOM","recipient_name":"Carol","text":"come"}`)
	if status != 200 || waitMS(t, raw) != 0 || speechResult(t, raw) != (SpeechResult{Text: "＠さそう>Carol come", Private: true}) {
		t.Fatalf("invite: %d %s %s", status, raw["result"], raw["error"])
	}
	rows := log.byPlace[placelog.QuestLobbyPlace]
	if len(log.byPlace) != 1 || len(rows) != 1 || rows[0].RecipientCharacterID != "carol" || rows[0].SpeakerCharacterID != "hero" {
		t.Fatalf("quest lobby rows: %+v", log.byPlace)
	}

	status, raw = invite(t, router, "pvp_invite", `{"room_id":"OTHER","recipient_name":"Bob"}`)
	if status != http.StatusForbidden || actionErrorCode(t, raw) != "PVP_NOT_IN_ROOM" {
		t.Fatalf("stale room: %d %s", status, raw["error"])
	}
	status, raw = invite(t, router, "pvp_invite", `{"room_id":"ROOM","recipient_name":"Nobody"}`)
	if status != http.StatusNotFound || actionErrorCode(t, raw) != "RECIPIENT_NOT_FOUND" || len(log.byPlace[placelog.QuestLobbyPlace]) != 1 {
		t.Fatalf("unknown recipient: %d %s", status, raw["error"])
	}
}

func TestPvPInviteIsUnavailableAfterTheMatchStarts(t *testing.T) {
	log, _, router := pvpInviteRouter(t, 1)
	status, raw := invite(t, router, "pvp_invite", `{"room_id":"ROOM","recipient_name":"Bob"}`)
	if status != http.StatusConflict || actionErrorCode(t, raw) != "ACTION_UNAVAILABLE" || len(log.byPlace) != 0 {
		t.Fatalf("started room: %d %s", status, raw["error"])
	}
}

// Party lobbies, round-0 runs and GvG rooms invite into the quest place like
// PvP rooms (_skill.cgi:161-162, vs_guild.cgi:1); a started room offers none.
// Only a run's accepted named invitation records a Replay scene, with the
// lobby's public rows (_skill.cgi:769–777, party.cgi:20–27).
func TestQuestRoomInvitesWhisperIntoTheQuestLobbyBeforeRoundOne(t *testing.T) {
	for _, tc := range []struct{ kind, action, param, other, stale string }{
		{"party", "party_invite", "party_id", "room_id", "PARTY_NOT_MEMBER"},
		{"adventure", "run_invite", "run_id", "party_id", "RUN_FORBIDDEN"},
		{"gvg", "gvg_invite", "room_id", "run_id", "GVG_NOT_IN_ROOM"},
	} {
		t.Run(tc.action, func(t *testing.T) {
			runs := &runStub{t: t}
			log, _, router := roomInviteRouter(t, tc.kind, tc.action, 0, WithNormalRuns(runs))
			status, raw := invite(t, router, tc.action, `{"`+tc.param+`":"ROOM"}`)
			if c := inviteCandidates(t, raw); status != 200 || len(c.Candidates) != 1 || c.Candidates[0].Name != "Bob" || len(log.byPlace) != 0 {
				t.Fatalf("listing: %d %s %+v", status, raw["error"], log.byPlace)
			}
			status, raw = invite(t, router, tc.action, `{"`+tc.param+`":"ROOM","recipient_name":"Carol","text":"come"}`)
			if status != 200 || waitMS(t, raw) != 0 || speechResult(t, raw) != (SpeechResult{Text: "＠さそう>Carol come", Private: true}) {
				t.Fatalf("invite: %d %s %s", status, raw["result"], raw["error"])
			}
			if rows := log.byPlace[placelog.QuestLobbyPlace]; len(log.byPlace) != 1 || len(rows) != 1 || rows[0].RecipientCharacterID != "carol" {
				t.Fatalf("quest lobby rows: %+v", log.byPlace)
			}
			status, raw = invite(t, router, tc.action, `{"`+tc.param+`":"ROOM","recipient_name":"Nobody"}`)
			if status != http.StatusNotFound || actionErrorCode(t, raw) != "RECIPIENT_NOT_FOUND" {
				t.Fatalf("unknown recipient: %d %s", status, raw["error"])
			}
			status, raw = invite(t, router, tc.action, `{"`+tc.param+`":"OTHER","recipient_name":"Bob"}`)
			if status != http.StatusForbidden && status != http.StatusUnprocessableEntity || actionErrorCode(t, raw) != tc.stale {
				t.Fatalf("stale room: %d %s", status, raw["error"])
			}
			// Another room kind's ID parameter is not accepted.
			status, _ = invite(t, router, tc.action, `{"`+tc.param+`":"ROOM","recipient_name":"Bob","`+tc.other+`":"ROOM"}`)
			if status != http.StatusBadRequest || len(log.byPlace[placelog.QuestLobbyPlace]) != 1 {
				t.Fatalf("mixed room parameters: %d", status)
			}
			want := 0
			if tc.kind == "adventure" {
				want = 1
			}
			if len(runs.invites) != want {
				t.Fatalf("recorded invites: %+v", runs.invites)
			}
			// The lobby is read as anyone sees it, so the whisper is not a comment.
			if want == 1 {
				if inv := runs.invites[0]; inv.ActorID != "hero" || inv.PlayerID == "" || inv.RunID != "ROOM" || len(inv.Lobby) != 0 {
					t.Fatalf("recorded invite: %+v", inv)
				}
			}

			log, _, router = roomInviteRouter(t, tc.kind, tc.action, 1)
			status, raw = invite(t, router, tc.action, `{"`+tc.param+`":"ROOM","recipient_name":"Bob"}`)
			if status != http.StatusConflict || actionErrorCode(t, raw) != "ACTION_UNAVAILABLE" || len(log.byPlace) != 0 {
				t.Fatalf("started room: %d %s", status, raw["error"])
			}
		})
	}
}

// The casino invitation writes the lobby log, not the room's, and does not
// renew the room (_casino.cgi:122-133).
func TestCasinoRoomInviteWhispersIntoTheLobbyWithoutRenewingTheRoom(t *testing.T) {
	f, log, members, router := casinoLogRouter(t)
	members.byPlace[casinoLobbyPlace] = []placelog.Member{{CharacterID: "peer", Name: "peer"}}

	// Outside a room the invitation is not offered.
	status, raw := invite(t, router, "casino_room_invite", `{"room_id":"mine"}`)
	if status != http.StatusConflict || actionErrorCode(t, raw) != "ACTION_UNAVAILABLE" {
		t.Fatalf("outsider: %d %s", status, raw["error"])
	}

	f.room("mine", casino.GameTypeIndian, true)
	ageRoom(t, f, "mine", 20*time.Minute)
	before := roomUpdatedAt(t, f, "mine")
	status, raw = invite(t, router, "casino_room_invite", `{"room_id":"mine"}`)
	// The fixture seats the actor without room entry, so its lobby entry from the outsider request remains.
	if c := inviteCandidates(t, raw); status != 200 || len(c.Candidates) != 2 || c.Candidates[0].Name != "peer" {
		t.Fatalf("listing: %d %s", status, raw["result"])
	}
	status, raw = invite(t, router, "casino_room_invite", `{"room_id":"mine","recipient_name":"peer","text":"play"}`)
	if status != 200 || waitMS(t, raw) != 0 || speechResult(t, raw).Text != "＠さそう>peer play" {
		t.Fatalf("invite: %d %s %s", status, raw["result"], raw["error"])
	}
	if rows := log.byPlace[casinoLobbyPlace]; len(rows) != 1 || rows[0].RecipientCharacterID != "peer" || len(log.byPlace[casinoRoomPlace("mine")]) != 0 {
		t.Fatalf("rows: %+v", log.byPlace)
	}
	if !roomUpdatedAt(t, f, "mine").Equal(before) {
		t.Fatal("invitation renewed the room")
	}
	status, raw = invite(t, router, "casino_room_invite", `{"room_id":"other","recipient_name":"peer"}`)
	if status == 200 || len(log.byPlace[casinoLobbyPlace]) != 1 {
		t.Fatalf("stale room: %d %s", status, raw["error"])
	}
}
