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
	"github.com/witchcraze/party2re/internal/pvp"
)

// Members and spectators of waiting Party, PvP and GvG rooms comment, whisper
// and take screenshots in the room's own log (_skill.cgi:157–159). Talk
// renews the room and a screenshot does not (quest.cgi:86–91); the log opens
// the run's log at the start (_battle.cgi:20).
func TestGameplayScenario_WaitingRoomTalk(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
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
	a.enter(leaderToken, leader, a.context(leaderToken, leader), "quest")
	var lobby party.PartyDetail
	if err := json.Unmarshal(a.offered(leaderToken, leader, a.context(leaderToken, leader), "party_create", map[string]any{"name": "talk", "stage_id": "stage-00", "speed": 3, "max_members": 4, "allow_spectators": true}, http.StatusOK).Result, &lobby); err != nil {
		t.Fatal(err)
	}
	partyID := lobby.Party.ID
	quest := a.enter(memberToken, member, a.context(memberToken, member), "quest")
	rows := sceneData[struct {
		Parties []questPartyRow `json:"parties"`
	}](t, quest).Parties
	i := slices.IndexFunc(rows, func(p questPartyRow) bool { return p.Name == "talk" })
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

	// The start carries the lobby's log into the run, private rows included.
	a.elapseActionWait(leader)
	started := a.runCommand(leaderToken, leader, a.runContext(leaderToken, leader), "party_start", nil, http.StatusOK)
	a.exitRunCleanup(leaderToken, leader, started.Result.RunID)
	a.exitRunCleanup(memberToken, member, started.Result.RunID)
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
	if err := json.Unmarshal(a.offered(pvpLeaderToken, pvpLeader, a.enter(pvpLeaderToken, pvpLeader, a.context(pvpLeaderToken, pvpLeader), "quest"), "pvp_create", map[string]any{"name": "arena-talk", "bet": 100, "max_members": 2, "target_wins": 1}, http.StatusOK).Result, &arena); err != nil {
		t.Fatal(err)
	}
	a.elapseActionWait(pvpLeader)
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
	if err := json.Unmarshal(a.offered(gvgLeaderToken, gvgLeader, a.enter(gvgLeaderToken, gvgLeader, a.context(gvgLeaderToken, gvgLeader), "quest"), "gvg_create", map[string]any{"name": "clan-talk", "target_wins": 1}, http.StatusOK).Result, &clanwar); err != nil {
		t.Fatal(err)
	}
	a.elapseActionWait(gvgLeader)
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
	if shot.Photo.Capture.Title != "clan-talk(1先勝) 0回戦目" || len(shot.Photo.Capture.Members) != 1 {
		t.Fatalf("gvg capture: %+v", shot.Photo.Capture)
	}
}
