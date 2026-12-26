package main

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	apihttp "github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/pvp"
)

// Members and spectators of waiting Party, PvP and GvG rooms comment, whisper
// and take screenshots in the room's own log (_skill.cgi:157–159). Talk
// renews the room and a screenshot does not (quest.cgi:86–91); the log opens
// the run's log at the start (_battle.cgi:20).
func TestGameplayScenario_WaitingRoomTalk(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	questRoom, gvgRoom := questName("talk"), questName("clan-talk")
	ctx := context.Background()
	_, leaderName, leaderToken, leader := a.registerAccount(true)
	_, memberName, memberToken, member := a.registerAccount(true)
	_, watcherName, watcherToken, watcher := a.registerAccount(true)
	_, _, otherToken, other := a.registerAccount(true)

	texts := func(token, actor string) string {
		t.Helper()
		var out []string
		for _, row := range a.runContext(token, actor).Scene.PlaceLog {
			out = append(out, row.Text)
		}
		return strings.Join(out, "\n")
	}
	shoot := func(token, actor string) apihttp.ScreenshotResult {
		t.Helper()
		var shot apihttp.ScreenshotResult
		if err := json.Unmarshal(a.offered(token, actor, a.context(token, actor), "place_screenshot", nil, http.StatusOK).Result, &shot); err != nil {
			t.Fatal(err)
		}
		return shot
	}
	// talk comments, whispers to recipient and shoots, checking that only the
	// talk renews the room; age moves the room's deadline back and renewed
	// reports whether it has moved past that since.
	talk := func(role, token, actor, recipient string, age func(), renewed func() bool) apihttp.ScreenshotResult {
		t.Helper()
		age()
		a.offered(token, actor, a.context(token, actor), "place_say", map[string]any{"text": role + "-comment"}, http.StatusOK)
		if !renewed() {
			t.Fatalf("%s comment did not renew the room", role)
		}
		age()
		a.offered(token, actor, a.context(token, actor), "place_whisper", map[string]any{"recipient_name": recipient, "text": role + "-secret"}, http.StatusOK)
		if !renewed() {
			t.Fatalf("%s whisper did not renew the room", role)
		}
		age()
		shot := shoot(token, actor)
		if renewed() {
			t.Fatalf("%s screenshot renewed the room", role)
		}
		for _, row := range shot.Photo.Capture.Logs {
			if strings.Contains(row.Text, "secret") {
				t.Fatalf("%s captured a whisper: %+v", role, shot.Photo.Capture.Logs)
			}
		}
		a.resetRateLimits(leaderToken, memberToken, watcherToken, otherToken)
		return shot
	}
	names := func(shot apihttp.ScreenshotResult) []string {
		var out []string
		for _, m := range shot.Photo.Capture.Members {
			out = append(out, m.Name)
		}
		return out
	}

	// Party: the leader creates a lobby open to visitors, a member joins and a
	// watcher spectates it.
	leaderQuest := a.enter(leaderToken, leader, a.context(leaderToken, leader), "quest")
	var lobby party.PartyDetail
	if err := json.Unmarshal(a.offered(leaderToken, leader, leaderQuest, "party_create", map[string]any{"name": questRoom, "stage_id": offeredQuestStageID(t, leaderQuest, "stage-00"), "speed": 3, "max_members": 4, "allow_spectators": true}, http.StatusOK).Result, &lobby); err != nil {
		t.Fatal(err)
	}
	partyID := lobby.Party.ID
	quest := a.enter(memberToken, member, a.context(memberToken, member), "quest")
	rows := sceneData[struct {
		Parties []questPartyRow `json:"parties"`
	}](t, quest).Parties
	i := slices.IndexFunc(rows, func(p questPartyRow) bool { return p.Name == questRoom })
	if i < 0 {
		t.Fatalf("lobby not listed: %+v", rows)
	}
	a.offered(memberToken, member, quest, "scene_select", rows[i].SelectParams, http.StatusOK)
	a.offered(memberToken, member, a.context(memberToken, member), "party_join", nil, http.StatusOK)
	a.offered(watcherToken, watcher, a.enter(watcherToken, watcher, a.context(watcherToken, watcher), "quest"), "run_spectate", map[string]any{"room_id": partyID}, http.StatusOK)
	a.enter(otherToken, other, a.context(otherToken, other), "quest")
	for _, id := range []string{leader, member, watcher, other} {
		a.elapseActionWait(id)
	}
	partyIdle := func() float64 {
		t.Helper()
		score, err := a.valkey.Do(ctx, a.valkey.B().Zscore().Key(party.DefaultLobbiesIndexKey).Member(partyID).Build()).AsFloat64()
		if err != nil {
			t.Fatal(err)
		}
		return score
	}
	var agedParty float64
	ageParty := func() {
		agedParty = float64(time.Now().Add(time.Minute).UnixMilli())
		if err := a.valkey.Do(ctx, a.valkey.B().Zadd().Key(party.DefaultLobbiesIndexKey).Xx().ScoreMember().ScoreMember(agedParty, partyID).Build()).Error(); err != nil {
			t.Fatal(err)
		}
	}
	partyRenewed := func() bool { return partyIdle() > agedParty+float64(5*time.Minute/time.Millisecond) }

	shot := talk("member", memberToken, member, leaderName, ageParty, partyRenewed)
	if got := names(shot); !slices.Contains(got, leaderName) || !slices.Contains(got, memberName) || slices.Contains(got, watcherName) {
		t.Fatalf("party lobby capture members: %v", got)
	}
	if shot.Photo.Capture.Logs[0].Text != "member-comment" {
		t.Fatalf("party lobby capture logs: %+v", shot.Photo.Capture.Logs)
	}
	talk("spectator", watcherToken, watcher, memberName, ageParty, partyRenewed)
	if log := texts(leaderToken, leader); !strings.Contains(log, "member-secret") || strings.Contains(log, "spectator-secret") || !strings.Contains(log, "spectator-comment") {
		t.Fatalf("leader's lobby log: %s", log)
	}
	if log := texts(memberToken, member); !strings.Contains(log, "member-secret") || !strings.Contains(log, "spectator-secret") {
		t.Fatalf("member's lobby log: %s", log)
	}
	// An outsider's speech stays in its own place.
	a.offered(otherToken, other, a.context(otherToken, other), "place_say", map[string]any{"text": "outsider-comment"}, http.StatusOK)
	if log := texts(memberToken, member); strings.Contains(log, "outsider") {
		t.Fatalf("outsider wrote the lobby log: %s", log)
	}

	// The leader's leave hands the lobby to the member, whose start carries its
	// log into the run, private rows included.
	a.elapseActionWait(leader)
	a.offered(leaderToken, leader, a.context(leaderToken, leader), "party_leave", nil, http.StatusOK)
	a.elapseActionWait(member)
	started := a.runCommand(memberToken, member, a.runContext(memberToken, member), "party_start", nil, http.StatusOK)
	a.exitRunCleanup(memberToken, member, started.Result.RunID)
	if log := texts(memberToken, member); !strings.Contains(log, questRoom+"のリーダーは"+memberName+"に引き継がれました。\n＠にげる\n") {
		t.Fatalf("run log lost the leader's leave: %s", log)
	}
	if log := texts(memberToken, member); !strings.Contains(log, "member-comment") || !strings.Contains(log, "spectator-secret") ||
		strings.Index(log, "spectator-comment") > strings.Index(log, "member-comment") {
		t.Fatalf("member's run log after the start: %s", log)
	}
	if log := texts(watcherToken, watcher); !strings.Contains(log, "member-comment") || strings.Contains(log, "member-secret") {
		t.Fatalf("spectator's run log after the start: %s", log)
	}

	// PvP: a member of a waiting Colosseum room.
	pvpLeaderToken, pvpLeader := a.register()
	if _, err := a.db.ExecContext(ctx, `UPDATE characters SET money = 1000 WHERE id = ?`, pvpLeader); err != nil {
		t.Fatal(err)
	}
	var arena pvp.RoomDetail
	if err := json.Unmarshal(a.offered(pvpLeaderToken, pvpLeader, a.enter(pvpLeaderToken, pvpLeader, a.context(pvpLeaderToken, pvpLeader), "quest"), "pvp_create", map[string]any{"name": questName("arena-talk"), "bet": 100, "max_members": 2, "target_wins": 1, "allow_spectators": false}, http.StatusOK).Result, &arena); err != nil {
		t.Fatal(err)
	}
	a.elapseActionWait(pvpLeader)
	a.refuseQuestRow(otherToken, other, arena.Room.ID)
	var agedPvP time.Time
	agePvP := func() {
		agedPvP = time.Now().UTC().Add(-10 * time.Minute).Truncate(time.Second)
		if _, err := a.db.ExecContext(ctx, `UPDATE pvp_room_transitions SET last_activity_at = ? WHERE room_id = ?`, agedPvP, arena.Room.ID); err != nil {
			t.Fatal(err)
		}
	}
	pvpRenewed := func() bool {
		t.Helper()
		var last time.Time
		if err := a.db.QueryRowContext(ctx, `SELECT last_activity_at FROM pvp_room_transitions WHERE room_id = ?`, arena.Room.ID).Scan(&last); err != nil {
			t.Fatal(err)
		}
		return last.After(agedPvP.Add(5 * time.Minute))
	}
	talk("pvp", pvpLeaderToken, pvpLeader, leaderName, agePvP, pvpRenewed)

	// GvG: a guild member's waiting room.
	gvgLeaderToken, gvgLeader := a.register()
	guilds, err := database.NewGuildRepository(a.db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	g, _, _, err := guilds.CreateGuild(ctx, guild.Guild{ID: id.New(), Name: "g" + id.New()[:7], LeaderCharacterID: gvgLeader, Color: guild.DefaultColor, CreatedAt: now, UpdatedAt: now},
		guild.Member{CharacterID: gvgLeader, Role: guild.RoleLeader, Title: guild.DefaultTitleLeader, JoinedAt: now}, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := a.db.ExecContext(context.Background(), "DELETE FROM guilds WHERE id = ?", g.ID); err != nil {
			t.Error(err)
		}
	})
	if err := guilds.UpdateColor(ctx, g.ID, "#"+strings.ToUpper(id.New()[:6])); err != nil {
		t.Fatal(err)
	}
	var clanwar gvg.RoomDetail
	if err := json.Unmarshal(a.offered(gvgLeaderToken, gvgLeader, a.enter(gvgLeaderToken, gvgLeader, a.context(gvgLeaderToken, gvgLeader), "quest"), "gvg_create", map[string]any{"name": gvgRoom, "target_wins": 1, "allow_spectators": false}, http.StatusOK).Result, &clanwar); err != nil {
		t.Fatal(err)
	}
	a.elapseActionWait(gvgLeader)
	a.refuseQuestRow(otherToken, other, clanwar.Room.ID)
	// The room and its member's reverse mapping expire together.
	gvgKeys := []string{gvg.DefaultRoomKeyPrefix + clanwar.Room.ID, gvg.DefaultCharacterKeyPrefix + gvgLeader}
	ageGvG := func() {
		for _, key := range gvgKeys {
			if err := a.valkey.Do(ctx, a.valkey.B().Pexpire().Key(key).Milliseconds(60_000).Build()).Error(); err != nil {
				t.Fatal(err)
			}
		}
	}
	gvgRenewed := func() bool {
		t.Helper()
		renewed := 0
		for _, key := range gvgKeys {
			ttl, err := a.valkey.Do(ctx, a.valkey.B().Pttl().Key(key).Build()).AsInt64()
			if err != nil {
				t.Fatal(err)
			}
			if ttl > int64(5*time.Minute/time.Millisecond) {
				renewed++
			}
		}
		if renewed != 0 && renewed != len(gvgKeys) {
			t.Fatalf("gvg room and mapping lifetimes diverged: %d of %d renewed", renewed, len(gvgKeys))
		}
		return renewed == len(gvgKeys)
	}
	shot = talk("gvg", gvgLeaderToken, gvgLeader, leaderName, ageGvG, gvgRenewed)
	if shot.Photo.Capture.Title != gvgRoom+"(1先勝) 0回戦目" || len(shot.Photo.Capture.Members) != 1 {
		t.Fatalf("gvg capture: %+v", shot.Photo.Capture)
	}
}

// A definite place-log append failure must not renew waiting Party, PvP, or GvG
// rooms, while healthy comments and whispers still renew them once and
// screenshots leave the deadline unchanged.
func TestGameplayScenario_WaitingRoomTalkAppendFailurePreservesDeadline(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	ctx := context.Background()
	_, recipientName, _, _ := a.registerAccount(true)

	corruptLogKey := func(roomID string) {
		t.Helper()
		key := "party2:placelog:" + placelog.KindQuestRoom + ":" + roomID
		t.Cleanup(func() {
			if err := a.valkey.Do(context.Background(), a.valkey.B().Del().Key(key).Build()).Error(); err != nil {
				t.Errorf("cleanup corrupt log key %s: %v", key, err)
			}
		})
		if err := a.valkey.Do(ctx, a.valkey.B().Set().Key(key).Value("wrong-type-string").Build()).Error(); err != nil {
			t.Fatal(err)
		}
	}
	clearLogKey := func(roomID string) {
		t.Helper()
		key := "party2:placelog:" + placelog.KindQuestRoom + ":" + roomID
		if err := a.valkey.Do(ctx, a.valkey.B().Del().Key(key).Build()).Error(); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Party waiting room.
	partyToken, partyLeader := a.register()
	partyQuest := a.enter(partyToken, partyLeader, a.context(partyToken, partyLeader), "quest")
	var lobby party.PartyDetail
	if err := json.Unmarshal(a.offered(partyToken, partyLeader, partyQuest, "party_create",
		map[string]any{"name": questName("fail-party"), "stage_id": offeredQuestStageID(t, partyQuest, "stage-00"), "speed": 3, "max_members": 4}, http.StatusOK).Result, &lobby); err != nil {
		t.Fatal(err)
	}
	partyID := lobby.Party.ID
	a.elapseActionWait(partyLeader)
	partyScore := func() float64 {
		t.Helper()
		score, err := a.valkey.Do(ctx, a.valkey.B().Zscore().Key(party.DefaultLobbiesIndexKey).Member(partyID).Build()).AsFloat64()
		if err != nil {
			t.Fatal(err)
		}
		return score
	}
	ageParty := func() float64 {
		t.Helper()
		due := float64(time.Now().Add(time.Minute).UnixMilli())
		if err := a.valkey.Do(ctx, a.valkey.B().Zadd().Key(party.DefaultLobbiesIndexKey).Xx().ScoreMember().ScoreMember(due, partyID).Build()).Error(); err != nil {
			t.Fatal(err)
		}
		return due
	}
	// Healthy contrast: comment renews the Party idle score.
	due := ageParty()
	a.offered(partyToken, partyLeader, a.context(partyToken, partyLeader), "place_say", map[string]any{"text": "party-healthy"}, http.StatusOK)
	if got := partyScore(); got <= due+float64(5*time.Minute/time.Millisecond) {
		t.Fatalf("healthy party comment did not renew score: got=%v aged=%v", got, due)
	}
	// Definite append failure leaves Party idle score unchanged.
	due = ageParty()
	corruptLogKey(partyID)
	if fail := a.command(partyToken, partyLeader, "place_say", map[string]any{"text": "party-fail-say"}, http.StatusInternalServerError); fail.Error.Code != "EXECUTION_FAILED" {
		t.Fatalf("party say append failure = %+v, want EXECUTION_FAILED", fail.Error)
	}
	if got := partyScore(); got != due {
		t.Fatalf("party say append failure changed idle score: got=%v want=%v", got, due)
	}
	if fail := a.command(partyToken, partyLeader, "place_whisper", map[string]any{"recipient_name": recipientName, "text": "party-fail-whisper"}, http.StatusInternalServerError); fail.Error.Code != "EXECUTION_FAILED" {
		t.Fatalf("party whisper append failure = %+v, want EXECUTION_FAILED", fail.Error)
	}
	if got := partyScore(); got != due {
		t.Fatalf("party whisper append failure changed idle score: got=%v want=%v", got, due)
	}
	// Dissolve the waiting lobby and confirm cleanup.
	clearLogKey(partyID)
	a.elapseActionWait(partyLeader)
	a.offered(partyToken, partyLeader, a.context(partyToken, partyLeader), "party_leave", nil, http.StatusOK)

	// 2. PvP waiting room.
	pvpToken, pvpLeader := a.register()
	if _, err := a.db.ExecContext(ctx, `UPDATE characters SET money = 1000 WHERE id = ?`, pvpLeader); err != nil {
		t.Fatal(err)
	}
	var arena pvp.RoomDetail
	if err := json.Unmarshal(a.offered(pvpToken, pvpLeader, a.enter(pvpToken, pvpLeader, a.context(pvpToken, pvpLeader), "quest"), "pvp_create",
		map[string]any{"name": questName("fail-pvp"), "bet": 100, "max_members": 2, "target_wins": 1}, http.StatusOK).Result, &arena); err != nil {
		t.Fatal(err)
	}
	pvpID := arena.Room.ID
	a.elapseActionWait(pvpLeader)
	pvpLastActivity := func() time.Time {
		t.Helper()
		var last time.Time
		if err := a.db.QueryRowContext(ctx, `SELECT last_activity_at FROM pvp_room_transitions WHERE room_id = ?`, pvpID).Scan(&last); err != nil {
			t.Fatal(err)
		}
		return last.UTC()
	}
	agePvP := func() time.Time {
		t.Helper()
		aged := time.Now().UTC().Add(-29 * time.Minute).Truncate(time.Second)
		if _, err := a.db.ExecContext(ctx, `UPDATE pvp_room_transitions SET last_activity_at = ? WHERE room_id = ?`, aged, pvpID); err != nil {
			t.Fatal(err)
		}
		return aged
	}
	// Healthy contrast: comment renews PvP transition last_activity_at.
	agedPvP := agePvP()
	a.offered(pvpToken, pvpLeader, a.context(pvpToken, pvpLeader), "place_say", map[string]any{"text": "pvp-healthy"}, http.StatusOK)
	if got := pvpLastActivity(); !got.After(agedPvP.Add(5 * time.Minute)) {
		t.Fatalf("healthy pvp comment did not renew last_activity_at: got=%s aged=%s", got, agedPvP)
	}
	// Definite append failure leaves PvP transition last_activity_at unchanged.
	agedPvP = agePvP()
	corruptLogKey(pvpID)
	if fail := a.command(pvpToken, pvpLeader, "place_say", map[string]any{"text": "pvp-fail-say"}, http.StatusInternalServerError); fail.Error.Code != "EXECUTION_FAILED" {
		t.Fatalf("pvp say append failure = %+v, want EXECUTION_FAILED", fail.Error)
	}
	if got := pvpLastActivity(); !got.Equal(agedPvP) {
		t.Fatalf("pvp say append failure changed last_activity_at: got=%s want=%s", got, agedPvP)
	}
	if fail := a.command(pvpToken, pvpLeader, "place_whisper", map[string]any{"recipient_name": recipientName, "text": "pvp-fail-whisper"}, http.StatusInternalServerError); fail.Error.Code != "EXECUTION_FAILED" {
		t.Fatalf("pvp whisper append failure = %+v, want EXECUTION_FAILED", fail.Error)
	}
	if got := pvpLastActivity(); !got.Equal(agedPvP) {
		t.Fatalf("pvp whisper append failure changed last_activity_at: got=%s want=%s", got, agedPvP)
	}
	clearLogKey(pvpID)
	a.elapseActionWait(pvpLeader)
	a.offered(pvpToken, pvpLeader, a.context(pvpToken, pvpLeader), "pvp_leave", nil, http.StatusOK)

	// 3. GvG waiting room.
	gvgToken, gvgLeader := a.register()
	guilds, err := database.NewGuildRepository(a.db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	g, _, _, err := guilds.CreateGuild(ctx, guild.Guild{ID: id.New(), Name: "f" + id.New()[:7], LeaderCharacterID: gvgLeader, Color: guild.DefaultColor, CreatedAt: now, UpdatedAt: now},
		guild.Member{CharacterID: gvgLeader, Role: guild.RoleLeader, Title: guild.DefaultTitleLeader, JoinedAt: now}, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := a.db.ExecContext(context.Background(), "DELETE FROM guilds WHERE id = ?", g.ID); err != nil {
			t.Error(err)
		}
	})
	if err := guilds.UpdateColor(ctx, g.ID, "#"+strings.ToUpper(id.New()[:6])); err != nil {
		t.Fatal(err)
	}
	var clanwar gvg.RoomDetail
	if err := json.Unmarshal(a.offered(gvgToken, gvgLeader, a.enter(gvgToken, gvgLeader, a.context(gvgToken, gvgLeader), "quest"), "gvg_create",
		map[string]any{"name": questName("fail-gvg"), "target_wins": 1}, http.StatusOK).Result, &clanwar); err != nil {
		t.Fatal(err)
	}
	gvgID := clanwar.Room.ID
	a.elapseActionWait(gvgLeader)
	gvgScore := func() float64 {
		t.Helper()
		score, err := a.valkey.Do(ctx, a.valkey.B().Zscore().Key(gvg.DefaultRoomsActiveIndexKey).Member(gvgID).Build()).AsFloat64()
		if err != nil {
			t.Fatal(err)
		}
		return score
	}
	ageGvG := func() float64 {
		t.Helper()
		aged := float64(time.Now().UTC().Add(-29 * time.Minute).Unix())
		if err := a.valkey.Do(ctx, a.valkey.B().Zadd().Key(gvg.DefaultRoomsActiveIndexKey).Xx().ScoreMember().ScoreMember(aged, gvgID).Build()).Error(); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{gvg.DefaultRoomKeyPrefix + gvgID, gvg.DefaultCharacterKeyPrefix + gvgLeader} {
			if err := a.valkey.Do(ctx, a.valkey.B().Pexpire().Key(key).Milliseconds(60_000).Build()).Error(); err != nil {
				t.Fatal(err)
			}
		}
		return aged
	}
	// Healthy contrast: comment renews GvG active score.
	agedGvG := ageGvG()
	a.offered(gvgToken, gvgLeader, a.context(gvgToken, gvgLeader), "place_say", map[string]any{"text": "gvg-healthy"}, http.StatusOK)
	if got := gvgScore(); got <= agedGvG+float64(5*time.Minute/time.Second) {
		t.Fatalf("healthy gvg comment did not renew score: got=%v aged=%v", got, agedGvG)
	}
	// Definite append failure leaves GvG active score unchanged.
	agedGvG = ageGvG()
	corruptLogKey(gvgID)
	if fail := a.command(gvgToken, gvgLeader, "place_say", map[string]any{"text": "gvg-fail-say"}, http.StatusInternalServerError); fail.Error.Code != "EXECUTION_FAILED" {
		t.Fatalf("gvg say append failure = %+v, want EXECUTION_FAILED", fail.Error)
	}
	if got := gvgScore(); got != agedGvG {
		t.Fatalf("gvg say append failure changed active score: got=%v want=%v", got, agedGvG)
	}
	if fail := a.command(gvgToken, gvgLeader, "place_whisper", map[string]any{"recipient_name": recipientName, "text": "gvg-fail-whisper"}, http.StatusInternalServerError); fail.Error.Code != "EXECUTION_FAILED" {
		t.Fatalf("gvg whisper append failure = %+v, want EXECUTION_FAILED", fail.Error)
	}
	if got := gvgScore(); got != agedGvG {
		t.Fatalf("gvg whisper append failure changed active score: got=%v want=%v", got, agedGvG)
	}
	clearLogKey(gvgID)
	a.elapseActionWait(gvgLeader)
	a.offered(gvgToken, gvgLeader, a.context(gvgToken, gvgLeader), "gvg_leave", nil, http.StatusOK)
}
