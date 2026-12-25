package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/contest"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/pagination"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/replay"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

type recordingLobbyArchive struct {
	scenes   []recordedLobbyScene
	stageErr error
}

type recordedLobbyScene struct {
	partyID string
	facts   runhost.SceneFacts
}

func (r *recordingLobbyArchive) GetLatest(context.Context, string, string, int, int) (replay.LatestArchive, error) {
	return replay.LatestArchive{}, nil
}

func (r *recordingLobbyArchive) StageLobbyScene(_ context.Context, partyID string, f runhost.SceneFacts) (bool, error) {
	if r.stageErr != nil {
		return false, r.stageErr
	}
	r.scenes = append(r.scenes, recordedLobbyScene{partyID: partyID, facts: f})
	return true, nil
}

type lobbyReplayPartyStub struct {
	detail  party.PartyDetail
	kicked  bool
	kickErr error
}

func (s *lobbyReplayPartyStub) CreateParty(context.Context, string, party.CreatePartyRequest) (party.PartyDetail, error) {
	return party.PartyDetail{}, nil
}
func (s *lobbyReplayPartyStub) ListParties(context.Context, string, int, int) (pagination.Page[party.PartySummary], error) {
	return pagination.Page[party.PartySummary]{}, nil
}
func (s *lobbyReplayPartyStub) GetPartySummary(context.Context, string) (party.PartySummary, error) {
	return party.PartySummary{}, nil
}
func (s *lobbyReplayPartyStub) JoinParty(context.Context, string, string, string) (party.PartyDetail, error) {
	return party.PartyDetail{}, nil
}
func (s *lobbyReplayPartyStub) LeaveParty(_ context.Context, _, characterID string) (party.LeaveResult, error) {
	s.detail.Members = slices.DeleteFunc(s.detail.Members, func(m party.Member) bool { return m.CharacterID == characterID })
	if len(s.detail.Members) == 0 {
		s.detail.Party.ID = ""
		return party.LeaveResult{}, nil
	}
	next := &s.detail.Members[0]
	next.IsLeader, s.detail.Party.LeaderCharacterID = true, next.CharacterID
	return party.LeaveResult{PartyName: s.detail.Party.Name, NewLeader: next.CharacterName}, nil
}
func (s *lobbyReplayPartyStub) KickMember(_ context.Context, partyID, leaderCharID, targetCharID string) (party.KickResult, error) {
	if s.kickErr != nil {
		return party.KickResult{}, s.kickErr
	}
	if partyID != s.detail.Party.ID {
		return party.KickResult{}, party.ErrNotFound
	}
	if leaderCharID != s.detail.Party.LeaderCharacterID {
		return party.KickResult{}, party.ErrNotPartyLeader
	}
	if leaderCharID == targetCharID {
		return party.KickResult{}, party.ErrCannotKickSelf
	}
	var kept []party.Member
	var targetName string
	for _, m := range s.detail.Members {
		if m.CharacterID == targetCharID {
			targetName = m.CharacterName
			continue
		}
		kept = append(kept, m)
	}
	if targetName == "" {
		return party.KickResult{}, party.ErrCharacterNotInParty
	}
	s.detail.Members = kept
	s.kicked = true
	return party.KickResult{PartyName: s.detail.Party.Name, LeaderName: "Hero", TargetName: targetName}, nil
}
func (s *lobbyReplayPartyStub) RenewLobby(ctx context.Context, partyID, characterID string, publish func(context.Context) error) error {
	if partyID != s.detail.Party.ID {
		return party.ErrNotFound
	}
	admitted := s.detail.Party.AllowSpectators
	for _, m := range s.detail.Members {
		if m.CharacterID == characterID {
			admitted = true
			break
		}
	}
	if !admitted {
		return party.ErrCharacterNotInParty
	}
	if publish != nil {
		return publish(ctx)
	}
	return nil
}
func (s *lobbyReplayPartyStub) GetParty(_ context.Context, partyID string) (party.PartyDetail, error) {
	if partyID != s.detail.Party.ID {
		return party.PartyDetail{}, party.ErrNotFound
	}
	return s.detail, nil
}

type noopPvPRenewStub struct{ PvPService }

func (noopPvPRenewStub) RenewRoom(ctx context.Context, _, _ string, publish func(context.Context) error) error {
	if publish != nil {
		return publish(ctx)
	}
	return nil
}

type noopContestScreenshotStub struct{ ContestService }

func (noopContestScreenshotStub) CaptureScreenshot(_ context.Context, _ string, cap contest.ScreenshotCapture) (contest.Photo, error) {
	if cap.Members == nil {
		cap.Members = []contest.ScreenshotMember{}
	}
	return contest.Photo{ID: "shot-1", Capture: cap}, nil
}

type noopGvGRenewStub struct{ GvGService }

func (noopGvGRenewStub) RenewRoom(ctx context.Context, _, _ string, publish func(context.Context) error) error {
	if publish != nil {
		return publish(ctx)
	}
	return nil
}

func newLobbyReplayRouter(t *testing.T, kind, role string, partyKind string, opts ...Option) (*recordingLobbyArchive, *fakePlaceLog, *lobbyReplayPartyStub, http.Handler) {
	t.Helper()
	f := newBankGatewayFixture(t)
	f.char.Color = "#336699"
	var chars CharacterService = f.gatewayFixture
	if role == "spectator" || role == "leader" {
		chars = &multiActorGateway{gatewayFixture: f.gatewayFixture, peer: corecharacter.Character{ID: "bob", Name: "Bob", Color: "#cc5500"}}
	}
	timers := timertest.NewMemoryService()
	actions := []string{"place_say", "place_whisper", "place_screenshot", "party_kick", "party_leave", "party_invite", "pvp_invite", "gvg_invite"}
	pc := playercontext.NewService(f.gatewayFixture, f.gatewayFixture, timers, StandingIn("town"),
		playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) {
			return []playercontext.Activity{{Kind: kind, ID: "ROOM", Phase: "recruiting", Round: 0, Role: role, Actions: actions}}, nil
		}))
	members := []party.Member{
		{PartyID: "ROOM", CharacterID: "hero", CharacterName: "Hero", HP: 100, MaxHP: 100, IsLeader: true,
			BattleActor: corebattle.LifetimeActor{ID: "hero", Name: "Hero", HP: 100, MaxHP: 100, Tension: 1}},
		{PartyID: "ROOM", CharacterID: "bob", CharacterName: "Bob", HP: 80, MaxHP: 80,
			BattleActor: corebattle.LifetimeActor{ID: "bob", Name: "Bob", HP: 80, MaxHP: 80, Tension: 1}},
	}
	if role == "spectator" {
		// Actor ("hero") is spectating a lobby led by another character.
		members = []party.Member{
			{PartyID: "ROOM", CharacterID: "bob", CharacterName: "Bob", HP: 80, MaxHP: 80, IsLeader: true,
				BattleActor: corebattle.LifetimeActor{ID: "bob", Name: "Bob", HP: 80, MaxHP: 80, Tension: 1}},
		}
	}
	leaderID := members[0].CharacterID
	partyStub := &lobbyReplayPartyStub{
		detail: party.PartyDetail{
			Party: party.Party{
				ID: "ROOM", LeaderCharacterID: leaderID, Name: "冒険隊", Kind: partyKind,
				StageID: "stage-00", Season: "spring", Status: party.StatusRecruiting, AllowSpectators: true,
			},
			Members: members,
		},
	}
	log := &fakePlaceLog{byPlace: map[placelog.Place][]placelog.Entry{
		placelog.QuestLobbyPlace: {{SpeakerKind: placelog.SpeakerCharacter, Name: "Carol", Text: "クエストロビー発言"}},
	}}
	archive := &recordingLobbyArchive{}
	baseOpts := []Option{
		WithPlayerContext(pc),
		WithPlaceLog(log),
		WithPlaceMembers(&fakePlaceMembers{byPlace: map[placelog.Place][]placelog.Member{}}),
		WithCharacterNames(fakeCharacterNames{"Bob": "bob", "Carol": "carol"}),
		WithQuestStages(questStageStub{{ID: "stage-00", Name: "はじまりの森"}}),
		WithReplay(archive),
		WithContest(noopContestScreenshotStub{}),
	}
	if kind == "party" {
		baseOpts = append(baseOpts, WithParty(partyStub))
	} else if kind == "pvp" {
		baseOpts = append(baseOpts, WithParty(&lobbyReplayPartyStub{detail: party.PartyDetail{Party: party.Party{ID: "OTHER"}}}), WithPvP(noopPvPRenewStub{}))
	} else if kind == "gvg" {
		baseOpts = append(baseOpts, WithParty(&lobbyReplayPartyStub{detail: party.PartyDetail{Party: party.Party{ID: "OTHER"}}}), WithGvG(noopGvGRenewStub{}))
	}
	h, err := NewTestHandler(f.gatewayFixture, chars, &struct{ AdventureService }{}, &struct{ ShopService }{}, append(baseOpts, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return archive, log, partyStub, h.Router()
}

func TestWaitingAdventurePartyLobbyRecordsReplayScenes(t *testing.T) {
	archive, _, _, router := newLobbyReplayRouter(t, "party", "leader", "")

	// 1. Member comment records a scene with public comment, stage title/bg, floor 0, leader color, team allies.
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"place_say","params":{"text":"こんにちは"}}`, nil)
	if status != http.StatusOK {
		t.Fatalf("place_say: %d %s", status, raw["error"])
	}
	if len(archive.scenes) != 1 {
		t.Fatalf("scenes after say = %d, want 1", len(archive.scenes))
	}
	s1 := archive.scenes[0]
	if s1.partyID != "ROOM" || s1.facts.Title != "はじまりの森" || s1.facts.Floor != 0 || s1.facts.Background != "stage-00-spring" || s1.facts.Color != "#336699" || s1.facts.Team != "allies" {
		t.Fatalf("scene 1 facts = %+v", s1.facts)
	}
	if len(s1.facts.Log) != 1 || s1.facts.Log[0].Text != "こんにちは" {
		t.Fatalf("scene 1 log = %+v", s1.facts.Log)
	}

	// 2. Whisper records a scene without exposing the whisper text in public comments.
	status, raw = gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"place_whisper","params":{"recipient_name":"Bob","text":"ひみつ"}}`, nil)
	if status != http.StatusOK {
		t.Fatalf("place_whisper: %d %s", status, raw["error"])
	}
	if len(archive.scenes) != 2 {
		t.Fatalf("scenes after whisper = %d, want 2", len(archive.scenes))
	}
	projected, err := replay.Project(archive.scenes[1].facts)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range projected.Comments {
		if c.Text == "＠ささやき>Bob ひみつ" {
			t.Fatalf("whisper leaked into projected scene comments: %+v", projected.Comments)
		}
	}

	// 3. party_invite without recipient lists candidates and records no scene.
	status, raw = gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"party_invite","params":{"party_id":"ROOM"}}`, nil)
	if status != http.StatusOK || len(archive.scenes) != 2 {
		t.Fatalf("party_invite listing: %d scenes=%d", status, len(archive.scenes))
	}

	// 4. party_invite with recipient records a scene whose comments come from the quest lobby.
	status, raw = gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"party_invite","params":{"party_id":"ROOM","recipient_name":"Carol","text":"きて"}}`, nil)
	if status != http.StatusOK || len(archive.scenes) != 3 {
		t.Fatalf("party_invite named: %d %s scenes=%d", status, raw["error"], len(archive.scenes))
	}
	if invLog := archive.scenes[2].facts.Log; len(invLog) != 1 || invLog[0].Text != "クエストロビー発言" {
		t.Fatalf("invite scene comments = %+v, want quest lobby public row", invLog)
	}

	// 5. Rejected party_kick (self) records no scene.
	status, _ = gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"party_kick","params":{"party_id":"ROOM","target_character_id":"hero"}}`, nil)
	if status != http.StatusUnprocessableEntity || len(archive.scenes) != 3 {
		t.Fatalf("rejected kick: %d scenes=%d", status, len(archive.scenes))
	}

	// 6. Accepted party_kick records a scene after the kick echo, with remaining members and kick log row.
	status, raw = gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"party_kick","params":{"party_id":"ROOM","target_character_id":"bob"}}`, nil)
	if status != http.StatusOK || len(archive.scenes) != 4 {
		t.Fatalf("accepted kick: %d %s scenes=%d", status, raw["error"], len(archive.scenes))
	}
	kickScene := archive.scenes[3].facts
	if len(kickScene.Actors) != 1 || kickScene.Actors[0].Name != "Hero" {
		t.Fatalf("kick scene actors = %+v, want [Hero]", kickScene.Actors)
	}
	if len(kickScene.Log) == 0 || kickScene.Log[0].Text != "＠きっく>Bob Bobを部屋から外しました。" {
		t.Fatalf("kick scene log = %+v, want kick echo newest", kickScene.Log)
	}

	// 6b. place_screenshot records no Replay scene.
	status, raw = gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"place_screenshot"}`, nil)
	if status != http.StatusOK || len(archive.scenes) != 4 {
		t.Fatalf("place_screenshot: %d %s scenes=%d", status, raw["error"], len(archive.scenes))
	}

	// 7. Spectator talk records a scene with empty Team.
	specArchive, _, _, specRouter := newLobbyReplayRouter(t, "party", "spectator", "")
	status, raw = gatewayRequest(t, specRouter, "hero", "session", "application/json", `{"action":"place_say","params":{"text":"がんばれ"}}`, nil)
	if status != http.StatusOK || len(specArchive.scenes) != 1 {
		t.Fatalf("spectator say: %d %s scenes=%d", status, raw["error"], len(specArchive.scenes))
	}
	if specArchive.scenes[0].facts.Team != "" {
		t.Fatalf("spectator scene team = %q, want empty", specArchive.scenes[0].facts.Team)
	}
	if specArchive.scenes[0].facts.Color != "#cc5500" {
		t.Fatalf("spectator scene leader color = %q, want #cc5500", specArchive.scenes[0].facts.Color)
	}
}

func TestNonAdventureWaitingRoomsRecordNoReplayScenes(t *testing.T) {
	cases := []struct {
		name      string
		kind      string
		partyKind string
		inviteAct string
		invitePar string
	}{
		{name: "dungeon", kind: "party", partyKind: party.KindDungeon, inviteAct: "party_invite", invitePar: `{"party_id":"ROOM","recipient_name":"Carol"}`},
		{name: "challenge", kind: "party", partyKind: party.KindChallenge, inviteAct: "party_invite", invitePar: `{"party_id":"ROOM","recipient_name":"Carol"}`},
		{name: "pvp", kind: "pvp", inviteAct: "pvp_invite", invitePar: `{"room_id":"ROOM","recipient_name":"Carol"}`},
		{name: "gvg", kind: "gvg", inviteAct: "gvg_invite", invitePar: `{"room_id":"ROOM","recipient_name":"Carol"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			archive, _, _, router := newLobbyReplayRouter(t, tc.kind, "leader", tc.partyKind)
			for _, body := range []string{
				`{"action":"place_say","params":{"text":"hello"}}`,
				`{"action":"place_whisper","params":{"recipient_name":"Bob","text":"secret"}}`,
				`{"action":"` + tc.inviteAct + `","params":` + tc.invitePar + `}`,
			} {
				status, raw := gatewayRequest(t, router, "hero", "session", "application/json", body, nil)
				if status != http.StatusOK {
					t.Fatalf("%s: %d %s", body, status, raw["error"])
				}
			}
			if tc.kind == "party" {
				status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"party_kick","params":{"party_id":"ROOM","target_character_id":"bob"}}`, nil)
				if status != http.StatusOK {
					t.Fatalf("party_kick: %d %s", status, raw["error"])
				}
			}
			if len(archive.scenes) != 0 {
				t.Fatalf("%s recorded %d scenes, want 0", tc.name, len(archive.scenes))
			}
		})
	}
}

func TestWaitingLobbyReplayStagingFailurePreservesCommittedSpeechAndInvite(t *testing.T) {
	archive, log, _, router := newLobbyReplayRouter(t, "party", "leader", "")
	archive.stageErr = errors.New("valkey staging down")

	decodeResult := func(raw map[string]json.RawMessage) SpeechResult {
		t.Helper()
		var out SpeechResult
		if err := json.Unmarshal(raw["result"], &out); err != nil {
			t.Fatalf("unmarshal result: %v (%s)", err, raw["result"])
		}
		return out
	}

	// 1. place_say commits the waiting-room place log and returns HTTP 200 even if lobby replay staging fails.
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"place_say","params":{"text":"こんにちは"}}`, nil)
	if status != http.StatusOK {
		t.Fatalf("place_say on staging failure: %d %s", status, raw["error"])
	}
	result := decodeResult(raw)
	if result.Text != "こんにちは" || result.Private {
		t.Fatalf("place_say result = %+v", result)
	}
	roomPlace := placelog.Place{Kind: placelog.KindQuestRoom, ID: "ROOM"}
	if len(log.byPlace[roomPlace]) != 1 || log.byPlace[roomPlace][0].Text != "こんにちは" {
		t.Fatalf("room place log = %+v", log.byPlace[roomPlace])
	}

	// 2. place_whisper commits the whisper row and returns HTTP 200 even if lobby replay staging fails.
	status, raw = gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"place_whisper","params":{"recipient_name":"Bob","text":"ひみつ"}}`, nil)
	if status != http.StatusOK {
		t.Fatalf("place_whisper on staging failure: %d %s", status, raw["error"])
	}
	result = decodeResult(raw)
	if result.Text != "＠ささやき>Bob ひみつ" || !result.Private {
		t.Fatalf("place_whisper result = %+v", result)
	}
	if len(log.byPlace[roomPlace]) != 2 || log.byPlace[roomPlace][0].RecipientCharacterID != "bob" {
		t.Fatalf("room place log after whisper = %+v", log.byPlace[roomPlace])
	}

	// 3. party_invite commits the quest-lobby whisper row and returns HTTP 200 even if lobby replay staging fails.
	status, raw = gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"party_invite","params":{"party_id":"ROOM","recipient_name":"Carol","text":"きて"}}`, nil)
	if status != http.StatusOK {
		t.Fatalf("party_invite on staging failure: %d %s", status, raw["error"])
	}
	result = decodeResult(raw)
	if !result.Private {
		t.Fatalf("party_invite result = %+v", result)
	}
	if got := log.byPlace[placelog.QuestLobbyPlace]; len(got) != 2 || got[0].RecipientCharacterID != "carol" {
		t.Fatalf("quest lobby log after invite = %+v", got)
	}
	if len(archive.scenes) != 0 {
		t.Fatalf("unexpected staged scenes = %d, want 0", len(archive.scenes))
	}
}

// nigeru sets $mes only when the last member's leave deletes the room
// (_battle.cgi:1330–1345); otherwise the room logs it and an Adventure lobby
// records the scene the leaver's command shows (party.cgi:21–26).
func TestPartyLeaveLogsAndRecordsReplayScene(t *testing.T) {
	room := placelog.Place{Kind: placelog.KindQuestRoom, ID: "ROOM"}
	for _, tc := range []struct {
		name, partyKind string
		last, conflict  bool
		stageErr        error
		rows, scenes    int
	}{
		{name: "adventure", rows: 2, scenes: 1},
		{name: "adventure in an activity conflict", conflict: true, rows: 2, scenes: 1},
		{name: "last member", last: true},
		{name: "dungeon", partyKind: party.KindDungeon, rows: 2},
		{name: "challenge", partyKind: party.KindChallenge, rows: 2},
		{name: "staging failure", stageErr: errors.New("valkey staging down"), rows: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var opts []Option
			if tc.conflict {
				f := newBankGatewayFixture(t).gatewayFixture
				opts = append(opts, WithPlayerContext(playercontext.NewService(f, f, timertest.NewMemoryService(), StandingIn("town"), playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) {
					return []playercontext.Activity{{Kind: "party", ID: "ROOM", Phase: "recruiting", Role: "leader", Actions: []string{"party_leave"}}, {Kind: "pvp", ID: "other", Phase: "recruiting", Role: "member"}}, nil
				}))))
			}
			archive, log, lobby, router := newLobbyReplayRouter(t, "party", "leader", tc.partyKind, opts...)
			archive.stageErr = tc.stageErr
			if tc.last {
				lobby.detail.Members = lobby.detail.Members[:1]
			}
			status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"party_leave","params":{"party_id":"ROOM"}}`, nil)
			if status != http.StatusOK {
				t.Fatalf("party_leave: %d %s", status, raw["error"])
			}
			if rows := log.byPlace[room]; len(rows) != tc.rows || len(archive.scenes) != tc.scenes {
				t.Fatalf("rows = %+v, scenes = %+v", rows, archive.scenes)
			}
			if tc.scenes == 0 {
				return
			}
			scene := archive.scenes[0].facts
			if archive.scenes[0].partyID != "ROOM" || len(scene.Actors) != 1 || scene.Actors[0].Name != "Bob" || scene.Color != "#cc5500" || scene.Team != "" ||
				len(scene.Log) != 2 || scene.Log[0].SpeakerKind != placelog.SpeakerNPC || scene.Log[0].Name != "" || scene.Log[0].Text != "冒険隊のリーダーはBobに引き継がれました。" || scene.Log[1].Text != "＠にげる" {
				t.Fatalf("departure scene = %+v", archive.scenes[0])
			}
			projected, err := replay.Project(scene)
			if err != nil {
				t.Fatal(err)
			}
			rendered := runLogEntries(projected.Comments)
			if len(rendered) != 2 || rendered[0].Name != "＠" || rendered[0].Text != "冒険隊のリーダーはBobに引き継がれました。" || rendered[1].Text != "＠にげる" {
				t.Fatalf("rendered departure comments = %+v", rendered)
			}
		})
	}
}
