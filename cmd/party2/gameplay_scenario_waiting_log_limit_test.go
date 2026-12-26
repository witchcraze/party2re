package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/pvp"
)

// A non-default PARTY2_PLACE_LOG_LIMIT must apply identically to waiting quest
// rooms and the runs they hand off to (_battle.cgi:19-20, system.cgi:660-676):
// normal Party preserves all rows across save/reload including private whispers,
// and PvP/GvG keep waiting command echoes and first かいし rows under the same cap.
func TestGameplayScenario_WaitingRoomLogLimitAcrossHandoff(t *testing.T) {
	t.Parallel()
	const limit = 40
	a := newScenarioApp(t)
	questRoom := questName("limit-party")
	a.placeLogLimit = limit
	a.restart()
	ctx := context.Background()
	waitingStore := placelog.New(a.valkey, placelog.Config{Limit: limit})

	seedWaitingRows := func(roomID, speakerID, speakerName string, count int) []string {
		t.Helper()
		base := time.Now().UTC().Add(-time.Duration(count+10) * time.Second).Truncate(time.Second)
		entries := make([]placelog.Entry, count)
		texts := make([]string, count)
		for i := range count {
			text := fmt.Sprintf("seed-%02d", i+1)
			texts[i] = text
			entries[i] = placelog.Entry{
				OccurredAt:         base.Add(time.Duration(i) * time.Second),
				SpeakerKind:        placelog.SpeakerCharacter,
				SpeakerCharacterID: speakerID,
				Name:               speakerName,
				Color:              "#ffffff",
				Text:               text,
			}
		}
		if err := waitingStore.Append(ctx, placelog.Place{Kind: placelog.KindQuestRoom, ID: roomID}, entries...); err != nil {
			t.Fatal(err)
		}
		return texts
	}
	logTexts := func(token, actor string) []string {
		t.Helper()
		rows := a.runContext(token, actor).Scene.PlaceLog
		out := make([]string, len(rows))
		for i, r := range rows {
			out[i] = r.Text
		}
		return out
	}

	// 1. Normal Party: 35 rows (including a private whisper) survive handoff and
	// save/reload under limit 40, then trim only after crossing 40.
	_, leaderName, leaderToken, leader := a.registerAccount(true)
	_, memberName, memberToken, member := a.registerAccount(true)
	_, _, watcherToken, watcher := a.registerAccount(true)

	leaderQuest := a.enter(leaderToken, leader, a.context(leaderToken, leader), "quest")
	var lobby party.PartyDetail
	if err := json.Unmarshal(a.offered(leaderToken, leader, leaderQuest, "party_create", map[string]any{
		"name": questRoom, "stage_id": offeredQuestStageID(t, leaderQuest, "stage-00"), "speed": 3, "max_members": 4, "allow_spectators": true,
	}, http.StatusOK).Result, &lobby); err != nil {
		t.Fatal(err)
	}
	partyID := lobby.Party.ID
	quest := a.enter(memberToken, member, a.context(memberToken, member), "quest")
	rows := sceneData[struct {
		Parties []questPartyRow `json:"parties"`
	}](t, quest).Parties
	idx := slices.IndexFunc(rows, func(p questPartyRow) bool { return p.Name == questRoom })
	if idx < 0 {
		t.Fatalf("lobby not listed: %+v", rows)
	}
	a.offered(memberToken, member, quest, "scene_select", rows[idx].SelectParams, http.StatusOK)
	a.offered(memberToken, member, a.context(memberToken, member), "party_join", nil, http.StatusOK)
	a.offered(watcherToken, watcher, a.enter(watcherToken, watcher, a.context(watcherToken, watcher), "quest"), "run_spectate", map[string]any{"room_id": partyID}, http.StatusOK)
	for _, cid := range []string{leader, member, watcher} {
		a.elapseActionWait(cid)
	}

	// 33 seeded rows + 1 whisper + 1 public say = 35 rows.
	seedWaitingRows(partyID, leader, leaderName, 33)
	a.offered(leaderToken, leader, a.context(leaderToken, leader), "place_whisper", map[string]any{"recipient_name": memberName, "text": "party-secret"}, http.StatusOK)
	a.offered(memberToken, member, a.context(memberToken, member), "place_say", map[string]any{"text": "party-last"}, http.StatusOK)

	wantLeaderWaiting := logTexts(leaderToken, leader)
	wantWatcherWaiting := logTexts(watcherToken, watcher)
	if len(wantLeaderWaiting) != 35 || wantLeaderWaiting[0] != "party-last" || !strings.Contains(wantLeaderWaiting[1], "party-secret") || wantLeaderWaiting[34] != "seed-01" {
		t.Fatalf("party waiting leader log (len=%d): head=%v tail=%v", len(wantLeaderWaiting), wantLeaderWaiting[:min(3, len(wantLeaderWaiting))], wantLeaderWaiting[max(0, len(wantLeaderWaiting)-2):])
	}
	if len(wantWatcherWaiting) != 34 || slices.ContainsFunc(wantWatcherWaiting, func(s string) bool { return strings.Contains(s, "party-secret") }) {
		t.Fatalf("party waiting watcher log (len=%d) leaked whisper or wrong count", len(wantWatcherWaiting))
	}

	a.elapseActionWait(leader)
	startedParty := a.runCommand(leaderToken, leader, a.runContext(leaderToken, leader), "party_start", nil, http.StatusOK)
	a.exitRunCleanup(leaderToken, leader, startedParty.Result.RunID)
	a.exitRunCleanup(memberToken, member, startedParty.Result.RunID)

	// Fresh read after process restart proves persistence in runs.state_json.
	a.restart()
	if got := logTexts(leaderToken, leader); !slices.Equal(got, wantLeaderWaiting) {
		t.Fatalf("party round-0 leader log after reload: len=%d, want %d (head=%v)", len(got), len(wantLeaderWaiting), got[:min(3, len(got))])
	}
	if got := logTexts(memberToken, member); !slices.Equal(got, wantLeaderWaiting) {
		t.Fatalf("party round-0 member log after reload: len=%d, want %d", len(got), len(wantLeaderWaiting))
	}
	if got := logTexts(watcherToken, watcher); !slices.Equal(got, wantWatcherWaiting) {
		t.Fatalf("party round-0 watcher log after reload: len=%d, want %d", len(got), len(wantWatcherWaiting))
	}

	// Fill from 35 to 40, then append 1 more row past the limit.
	for i := 1; i <= 5; i++ {
		a.offered(leaderToken, leader, a.context(leaderToken, leader), "place_say", map[string]any{"text": fmt.Sprintf("post-%02d", i)}, http.StatusOK)
	}
	if got := logTexts(leaderToken, leader); len(got) != limit || got[0] != "post-05" || got[limit-1] != "seed-01" {
		t.Fatalf("party log at limit: len=%d head=%q tail=%q", len(got), got[0], got[len(got)-1])
	}
	a.offered(leaderToken, leader, a.context(leaderToken, leader), "place_say", map[string]any{"text": "post-06"}, http.StatusOK)
	if got := logTexts(leaderToken, leader); len(got) != limit || got[0] != "post-06" || got[limit-1] != "seed-02" {
		t.Fatalf("party log past limit: len=%d head=%q tail=%q", len(got), got[0], got[len(got)-1])
	}
	a.resetRateLimits(leaderToken, memberToken, watcherToken)

	// 2. PvP: 39 waiting rows (including pvp_team echoes and a private whisper)
	// + 2 first-かいし rows = 41 -> trimmed to 40 under the same limit, preserving
	// the team-room opening order (NPC round announcement newest, leader かいし next).
	_, pvpLeaderName, pvpLeaderToken, pvpLeader := a.registerAccount(true)
	_, pvpRivalName, pvpRivalToken, pvpRival := a.registerAccount(true)
	_, _, pvpWatcherToken, pvpWatcher := a.registerAccount(true)
	for _, cid := range []string{pvpLeader, pvpRival} {
		if _, err := a.db.ExecContext(ctx, `UPDATE characters SET money = 1000 WHERE id = ?`, cid); err != nil {
			t.Fatal(err)
		}
	}
	var arena pvp.RoomDetail
	if err := json.Unmarshal(a.offered(pvpLeaderToken, pvpLeader, a.enter(pvpLeaderToken, pvpLeader, a.context(pvpLeaderToken, pvpLeader), "quest"), "pvp_create", map[string]any{
		"name": questName("limit-pvp"), "bet": 100, "max_members": 2, "target_wins": 1, "allow_spectators": true,
	}, http.StatusOK).Result, &arena); err != nil {
		t.Fatal(err)
	}
	pvpID := arena.Room.ID
	a.offered(pvpRivalToken, pvpRival, a.enter(pvpRivalToken, pvpRival, a.context(pvpRivalToken, pvpRival), "quest"), "pvp_join", map[string]any{"room_id": pvpID}, http.StatusOK)
	for _, cid := range []string{pvpLeader, pvpRival} {
		a.elapseActionWait(cid)
	}

	// 36 seeded rows + 2 pvp_team echoes + 1 private whisper = 39 waiting rows.
	seedWaitingRows(pvpID, pvpLeader, pvpLeaderName, 36)
	a.offered(pvpLeaderToken, pvpLeader, a.context(pvpLeaderToken, pvpLeader), "pvp_team", map[string]any{"team_color": pvp.ColorRed}, http.StatusOK)
	a.offered(pvpRivalToken, pvpRival, a.context(pvpRivalToken, pvpRival), "pvp_team", map[string]any{"team_color": pvp.ColorBlue}, http.StatusOK)
	a.elapseActionWait(pvpLeader)
	a.offered(pvpLeaderToken, pvpLeader, a.context(pvpLeaderToken, pvpLeader), "place_whisper", map[string]any{"recipient_name": pvpRivalName, "text": "pvp-secret"}, http.StatusOK)

	if got := logTexts(pvpLeaderToken, pvpLeader); len(got) != 39 {
		t.Fatalf("pvp waiting log len=%d, want 39", len(got))
	}
	a.elapseActionWait(pvpLeader)
	startedPvP := a.runCommand(pvpLeaderToken, pvpLeader, a.runContext(pvpLeaderToken, pvpLeader), "pvp_start", nil, http.StatusOK)
	a.exitRunCleanup(pvpLeaderToken, pvpLeader, startedPvP.Result.RunID)
	a.exitRunCleanup(pvpRivalToken, pvpRival, startedPvP.Result.RunID)

	pvpAfter := logTexts(pvpLeaderToken, pvpLeader)
	if len(pvpAfter) != limit {
		t.Fatalf("pvp run log len=%d, want %d", len(pvpAfter), limit)
	}
	if pvpAfter[0] != "第 1 ラウンド試合開始！" || pvpAfter[1] != "＠かいし" || !strings.Contains(pvpAfter[2], "pvp-secret") ||
		pvpAfter[3] != "＠ぱーてぃー>ブルー ブルーパーティーに加わりました。" || pvpAfter[4] != "＠ぱーてぃー>レッド レッドパーティーに加わりました。" ||
		pvpAfter[limit-1] != "seed-02" {
		t.Fatalf("pvp run log order: head=%q tail=%q", pvpAfter[:min(6, len(pvpAfter))], pvpAfter[limit-1])
	}
	a.offered(pvpWatcherToken, pvpWatcher, a.enter(pvpWatcherToken, pvpWatcher, a.context(pvpWatcherToken, pvpWatcher), "quest"), "run_spectate", map[string]any{"room_id": pvpID}, http.StatusOK)
	if watcherPvP := logTexts(pvpWatcherToken, pvpWatcher); len(watcherPvP) != limit-1 || slices.ContainsFunc(watcherPvP, func(s string) bool { return strings.Contains(s, "pvp-secret") }) {
		t.Fatalf("pvp watcher log len=%d leaked whisper", len(watcherPvP))
	}
	a.offered(pvpLeaderToken, pvpLeader, a.context(pvpLeaderToken, pvpLeader), "place_say", map[string]any{"text": "pvp-post"}, http.StatusOK)
	if got := logTexts(pvpLeaderToken, pvpLeader); len(got) != limit || got[0] != "pvp-post" || got[limit-1] != "seed-03" {
		t.Fatalf("pvp log past limit: len=%d head=%q tail=%q", len(got), got[0], got[len(got)-1])
	}

	// 3. GvG: 39 waiting rows (including a waiting-room gvg_kick echo and a
	// private whisper) + 2 first-かいし rows = 41 -> trimmed to 40 under the same limit.
	_, gvgLeaderName, gvgLeaderToken, gvgLeader := a.registerAccount(true)
	_, gvgKickedName, gvgKickedToken, gvgKicked := a.registerAccount(true)
	_, gvgRivalName, gvgRivalToken, gvgRival := a.registerAccount(true)
	guilds, err := database.NewGuildRepository(a.db)
	if err != nil {
		t.Fatal(err)
	}
	var guildIDs []string
	for _, founder := range []string{gvgLeader, gvgRival} {
		now := time.Now().UTC()
		g, _, _, err := guilds.CreateGuild(ctx, guild.Guild{ID: id.New(), Name: "l" + id.New()[:7], LeaderCharacterID: founder, Color: guild.DefaultColor, CreatedAt: now, UpdatedAt: now},
			guild.Member{CharacterID: founder, Role: guild.RoleLeader, Title: guild.DefaultTitleLeader, JoinedAt: now}, 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := guilds.UpdateColor(ctx, g.ID, "#"+strings.ToUpper(id.New()[:6])); err != nil {
			t.Fatal(err)
		}
		guildIDs = append(guildIDs, g.ID)
	}
	t.Cleanup(func() {
		for _, gid := range guildIDs {
			if _, err := a.db.ExecContext(context.Background(), "DELETE FROM guilds WHERE id = ?", gid); err != nil {
				t.Error(err)
			}
		}
	})
	if _, err := guilds.AddMember(ctx, guild.Member{GuildID: guildIDs[0], CharacterID: gvgKicked, Role: guild.RoleMember, JoinedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}

	var clanwar gvg.RoomDetail
	if err := json.Unmarshal(a.offered(gvgLeaderToken, gvgLeader, a.enter(gvgLeaderToken, gvgLeader, a.context(gvgLeaderToken, gvgLeader), "quest"), "gvg_create", map[string]any{
		"name": questName("limit-gvg"), "target_wins": 1,
	}, http.StatusOK).Result, &clanwar); err != nil {
		t.Fatal(err)
	}
	gvgID := clanwar.Room.ID
	a.offered(gvgKickedToken, gvgKicked, a.enter(gvgKickedToken, gvgKicked, a.context(gvgKickedToken, gvgKicked), "quest"), "gvg_join", map[string]any{"room_id": gvgID}, http.StatusOK)
	a.offered(gvgRivalToken, gvgRival, a.enter(gvgRivalToken, gvgRival, a.context(gvgRivalToken, gvgRival), "quest"), "gvg_join", map[string]any{"room_id": gvgID}, http.StatusOK)
	for _, cid := range []string{gvgLeader, gvgKicked, gvgRival} {
		a.elapseActionWait(cid)
	}

	// 37 seeded rows + 1 gvg_kick echo + 1 private whisper = 39 waiting rows.
	seedWaitingRows(gvgID, gvgLeader, gvgLeaderName, 37)
	a.offered(gvgLeaderToken, gvgLeader, a.context(gvgLeaderToken, gvgLeader), "gvg_kick", map[string]any{"target_character_id": gvgKicked}, http.StatusOK)
	a.elapseActionWait(gvgLeader)
	a.offered(gvgLeaderToken, gvgLeader, a.context(gvgLeaderToken, gvgLeader), "place_whisper", map[string]any{"recipient_name": gvgRivalName, "text": "gvg-secret"}, http.StatusOK)

	if got := logTexts(gvgLeaderToken, gvgLeader); len(got) != 39 {
		t.Fatalf("gvg waiting log len=%d, want 39", len(got))
	}
	a.elapseActionWait(gvgLeader)
	startedGvG := a.runCommand(gvgLeaderToken, gvgLeader, a.runContext(gvgLeaderToken, gvgLeader), "gvg_start", nil, http.StatusOK)
	a.exitRunCleanup(gvgLeaderToken, gvgLeader, startedGvG.Result.RunID)
	a.exitRunCleanup(gvgRivalToken, gvgRival, startedGvG.Result.RunID)

	gvgAfter := logTexts(gvgLeaderToken, gvgLeader)
	if len(gvgAfter) != limit {
		t.Fatalf("gvg run log len=%d, want %d", len(gvgAfter), limit)
	}
	wantKickEcho := "＠きっく>" + gvgKickedName + " " + gvgKickedName + "を部屋から外しました。"
	if gvgAfter[0] != "第 1 ラウンド試合開始！" || gvgAfter[1] != "＠かいし" || !strings.Contains(gvgAfter[2], "gvg-secret") ||
		gvgAfter[3] != wantKickEcho || gvgAfter[limit-1] != "seed-02" {
		t.Fatalf("gvg run log order: head=%q tail=%q", gvgAfter[:min(5, len(gvgAfter))], gvgAfter[limit-1])
	}
}
