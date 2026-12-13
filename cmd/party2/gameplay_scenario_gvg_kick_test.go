package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	valkeygo "github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/testutil/valkeytest"
)

type gvgKickDeleteFaultClient struct {
	valkeygo.Client
	targetSuffix string
	failOnce     atomic.Bool
}

func (c *gvgKickDeleteFaultClient) Do(ctx context.Context, cmd valkeygo.Completed) valkeygo.ValkeyResult {
	args := cmd.Commands()
	if len(args) >= 4 && (strings.EqualFold(args[0], "EVALSHA") || strings.EqualFold(args[0], "EVAL")) &&
		args[2] == "1" && strings.HasSuffix(args[3], c.targetSuffix) {
		if c.failOnce.CompareAndSwap(true, false) {
			return valkeytest.MakeErrorResult(errors.New("injected reverse-map deletion fault"))
		}
	}
	return c.Client.Do(ctx, cmd)
}

// A pre-start GvG kick whose reverse-mapping deletion fails must preserve its
// public kick row in waiting-room order across the first かいし without
// duplicating rows on normal kicks, pre-start replays, or post-handoff replays.
func TestGameplayScenario_GvGRecoveredKickPreservedAcrossFirstKaishi(t *testing.T) {
	t.Parallel()
	if os.Getenv("PARTY2_DB_DSN") == "" || os.Getenv("PARTY2_VALKEY_ADDR") == "" {
		t.Skip("requires MariaDB and Valkey")
	}
	tables, err := scenarioBaseTables()
	if err != nil {
		t.Fatal(err)
	}

	type logEntry struct {
		Name    string `json:"name"`
		Color   string `json:"color"`
		Text    string `json:"text"`
		Private bool   `json:"private"`
	}
	readLog := func(t *testing.T, a *scenarioApp, token, charID string) []logEntry {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/characters/"+charID+"/context", nil)
		if a.remoteAddr != "" {
			req.RemoteAddr = a.remoteAddr
		}
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		a.router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET context status=%d body=%s", rec.Code, rec.Body.String())
		}
		var body struct {
			Scene struct {
				PlaceLog []logEntry `json:"place_log"`
			} `json:"scene"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode context place_log: %v", err)
		}
		return body.Scene.PlaceLog
	}

	for _, tc := range []struct {
		name               string
		injectFault        bool
		sayAfterKick       bool
		replayBeforeKaishi bool
	}{
		{name: "interrupted_recovered_at_first_kaishi", injectFault: true},
		{name: "healthy_contrast"},
		{name: "recovered_while_waiting_replayed_before_start", injectFault: true, sayAfterKick: true, replayBeforeKaishi: true},
		{name: "recovered_while_waiting_handed_off_without_replay", injectFault: true, sayAfterKick: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			db := database.CreateTestDatabase(t, tables...)
			baseClient := newIsolatedValkeyClient(t)
			faultClient := &gvgKickDeleteFaultClient{Client: baseClient}
			a := newScenarioAppWithDB(t, db, faultClient)

			_, leaderName, leaderToken, leader := a.registerAccount(true)
			_, allyName, allyToken, ally := a.registerAccount(true)
			_, rivalName, rivalToken, rival := a.registerAccount(true)
			_ = rivalName

			var leaderColor string
			if err := db.QueryRowContext(ctx, `SELECT color FROM characters WHERE id = ?`, leader).Scan(&leaderColor); err != nil {
				t.Fatalf("read leader color: %v", err)
			}

			guilds, err := database.NewGuildRepository(db)
			if err != nil {
				t.Fatal(err)
			}
			var guildIDs []string
			for _, founder := range []string{leader, rival} {
				now := time.Now().UTC()
				g, _, _, err := guilds.CreateGuild(ctx, guild.Guild{
					ID: id.New(), Name: "g" + id.New()[:7], LeaderCharacterID: founder,
					Color: guild.DefaultColor, CreatedAt: now, UpdatedAt: now,
				}, guild.Member{CharacterID: founder, Role: guild.RoleLeader, Title: guild.DefaultTitleLeader, JoinedAt: now}, 0)
				if err != nil {
					t.Fatal(err)
				}
				if err := guilds.UpdateColor(ctx, g.ID, "#"+strings.ToUpper(id.New()[:6])); err != nil {
					t.Fatal(err)
				}
				guildIDs = append(guildIDs, g.ID)
			}
			if _, err := guilds.AddMember(ctx, guild.Member{GuildID: guildIDs[0], CharacterID: ally, Role: guild.RoleMember, JoinedAt: time.Now().UTC()}); err != nil {
				t.Fatal(err)
			}

			var created gvg.RoomDetail
			if err := json.Unmarshal(a.offered(leaderToken, leader, a.enter(leaderToken, leader, a.context(leaderToken, leader), "quest"), "gvg_create", map[string]any{
				"name": "kick-handoff", "target_wins": 1,
			}, http.StatusOK).Result, &created); err != nil {
				t.Fatal(err)
			}
			roomID := created.Room.ID
			a.offered(allyToken, ally, a.enter(allyToken, ally, a.context(allyToken, ally), "quest"), "gvg_join", map[string]any{"room_id": roomID}, http.StatusOK)
			a.offered(rivalToken, rival, a.enter(rivalToken, rival, a.context(rivalToken, rival), "quest"), "gvg_join", map[string]any{"room_id": roomID}, http.StatusOK)
			for _, cid := range []string{leader, ally, rival} {
				a.elapseActionWait(cid)
			}

			a.offered(leaderToken, leader, a.context(leaderToken, leader), "place_say", map[string]any{"text": "before-kick"}, http.StatusOK)
			a.elapseActionWait(leader)

			wantKickRow := "＠きっく>" + allyName + " " + allyName + "をきっくしました"
			kickParams := map[string]any{"room_id": roomID, "target_character_id": ally}
			if tc.injectFault {
				faultClient.targetSuffix = gvg.DefaultCharacterKeyPrefix + ally
				faultClient.failOnce.Store(true)
				a.command(leaderToken, leader, "gvg_kick", kickParams, http.StatusInternalServerError)
				if faultClient.failOnce.Load() {
					t.Fatal("expected reverse-map deletion fault to trigger")
				}
			} else {
				a.offered(leaderToken, leader, a.context(leaderToken, leader), "gvg_kick", map[string]any{"target_character_id": ally}, http.StatusOK)
			}
			waitAfterKick := a.actionWaitDeadline(ally)
			if wait := time.UnixMilli(waitAfterKick); time.Until(wait) < 50*time.Second {
				t.Fatalf("kicked ally wait ends at %v", wait)
			}

			if tc.sayAfterKick {
				a.offered(rivalToken, rival, a.context(rivalToken, rival), "place_say", map[string]any{"text": "after-kick"}, http.StatusOK)
				a.elapseActionWait(rival)
			}
			if tc.replayBeforeKaishi {
				a.elapseActionWait(leader)
				replayed := a.command(leaderToken, leader, "gvg_kick", kickParams, http.StatusOK)
				if !strings.Contains(string(replayed.Result), allyName+"をきっくしました") {
					t.Fatalf("pre-start replay result = %s", replayed.Result)
				}
			}

			a.elapseActionWait(leader)
			started := a.runCommand(leaderToken, leader, a.runContext(leaderToken, leader), "gvg_start", nil, http.StatusOK)
			a.exitRunCleanup(leaderToken, leader, started.Result.RunID)
			a.exitRunCleanup(rivalToken, rival, started.Result.RunID)
			run := started.Context.Scene.Data.Run
			if run == nil || run.Round != 1 || len(run.Actors) != 2 ||
				slices.ContainsFunc(run.Actors, func(act struct {
					ID    string `json:"id"`
					Enemy bool   `json:"enemy"`
				}) bool {
					return act.ID == ally
				}) {
				t.Fatalf("started run actors = %+v", run)
			}

			// Replay the original gvg_kick twice after handoff.
			if tc.injectFault {
				for i := range 2 {
					replayed := a.command(leaderToken, leader, "gvg_kick", kickParams, http.StatusOK)
					if !strings.Contains(string(replayed.Result), allyName+"をきっくしました") {
						t.Fatalf("post-handoff replay %d result = %s", i+1, replayed.Result)
					}
				}
			}

			if gotWait := a.actionWaitDeadline(ally); gotWait != waitAfterKick {
				t.Fatalf("ally wait deadline changed: got %d, want %d", gotWait, waitAfterKick)
			}

			runLog := readLog(t, a, leaderToken, leader)
			kickIdx := -1
			beforeIdx := -1
			afterIdx := -1
			kaishiIdx := -1
			kickCount := 0
			for i, row := range runLog {
				switch row.Text {
				case wantKickRow:
					kickCount++
					kickIdx = i
					if row.Name != leaderName || row.Color != leaderColor || row.Private {
						t.Fatalf("kick row display facts = %+v, want name=%q color=%q public", row, leaderName, leaderColor)
					}
				case "before-kick":
					beforeIdx = i
				case "after-kick":
					afterIdx = i
				case "＠かいし":
					kaishiIdx = i
				}
			}
			if kickCount != 1 {
				t.Fatalf("active run kick rows = %d, want 1 (log=%+v)", kickCount, runLog)
			}
			// Newest-first ordering: first かいし is newer (smaller index) than the kick row,
			// which is newer than before-kick.
			if kaishiIdx < 0 || beforeIdx < 0 || !(kaishiIdx < kickIdx && kickIdx < beforeIdx) {
				t.Fatalf("unexpected run log order: kaishi=%d kick=%d before=%d (log=%+v)", kaishiIdx, kickIdx, beforeIdx, runLog)
			}
			if tc.sayAfterKick && !tc.replayBeforeKaishi {
				// Recovered kick occurred before after-kick; newest-first puts after-kick at a smaller index.
				if afterIdx < 0 || !(kaishiIdx < afterIdx && afterIdx < kickIdx && kickIdx < beforeIdx) {
					t.Fatalf("waiting-room ordering broken: kaishi=%d after=%d kick=%d before=%d (log=%+v)", kaishiIdx, afterIdx, kickIdx, beforeIdx, runLog)
				}
			}

			// Verify old Valkey waiting-room bucket received no stray kick row after handoff.
			if tc.injectFault && !tc.replayBeforeKaishi {
				oldLog := placelog.New(baseClient, placelog.Config{})
				oldRows, err := oldLog.ReadAll(ctx, placelog.Place{Kind: placelog.KindQuestRoom, ID: roomID})
				if err != nil {
					t.Fatalf("read old waiting log: %v", err)
				}
				for _, r := range oldRows {
					if r.Text == wantKickRow {
						t.Fatalf("post-handoff replay wrote stray kick row to retired waiting log: %+v", oldRows)
					}
				}
			}

			// Verify persisted SQL roster excludes the kicked ally.
			var enrolledCount int
			if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM run_enrollments WHERE run_id = ?`, started.Result.RunID).Scan(&enrolledCount); err != nil {
				t.Fatalf("count run_enrollments: %v", err)
			}
			if enrolledCount != 2 {
				t.Fatalf("persisted run_enrollments = %d, want 2", enrolledCount)
			}

			// Verify the kicked ally sees exactly one private kick notice in the quest lobby.
			a.elapseActionWait(ally)
			questLog := readLog(t, a, allyToken, ally)
			wantNotice := "kick-handoffのリーダー" + leaderName + "からきっくされました"
			noticeCount := 0
			for _, row := range questLog {
				if row.Text == wantNotice && row.Private {
					noticeCount++
				}
			}
			if noticeCount != 1 {
				t.Fatalf("ally private kick notices = %d, want 1 (log=%+v)", noticeCount, questLog)
			}
		})
	}
}
