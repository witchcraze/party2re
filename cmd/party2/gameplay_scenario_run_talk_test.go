package main

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	apihttp "github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/database"
)

// A member, once fallen too, and a spectator comment, whisper and screenshot in
// a quest room; only talk renews the room, and nothing moves the run's version.
func TestGameplayScenario_RunRoomTalk(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	_, heroName, token, hero := a.registerAccount(true)
	_, guestName, guestToken, guest := a.registerAccount(true)
	_, _, otherToken, other := a.registerAccount(true)
	a.enter(token, hero, a.context(token, hero), "quest")
	runID := a.runCommand(token, hero, a.runContext(token, hero), "adventure_start", map[string]any{"name": "talk-" + hero[:8], "stage_id": "stage-00", "speed": 18, "command_id": "start"}, http.StatusOK).Result.RunID
	a.exitRunCleanup(token, hero, runID)
	for _, w := range [][2]string{{guestToken, guest}, {otherToken, other}} {
		quest := a.enter(w[0], w[1], a.context(w[0], w[1]), "quest")
		a.offered(w[0], w[1], quest, "run_spectate", map[string]any{"room_id": runID}, http.StatusOK)
		a.elapseActionWait(w[1])
	}
	a.elapseActionWait(hero)
	a.runCommand(token, hero, a.runContext(token, hero), "run_operation", map[string]any{"command_id": "advance", "operation": "advance"}, http.StatusOK)
	version := a.runContext(token, hero).Scene.Data.Run.Version

	age := func() time.Time {
		t.Helper()
		at := time.Now().UTC().Add(-10 * time.Minute).Truncate(time.Second)
		a.editRun(runID, func(state map[string]any) { state["last_activity"] = at.Format(time.RFC3339Nano) })
		return at
	}
	renewed := func(since time.Time) bool {
		t.Helper()
		_, run := a.readNormalRun(runID)
		return run.LastActivity.After(since)
	}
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

	// The advance started the member's interval: a comment ignores it, the rest wait.
	a.offered(token, hero, a.context(token, hero), "place_say", map[string]any{"text": "hero-says"}, http.StatusOK)
	for action, inputs := range map[string]map[string]any{"place_whisper": {"recipient_name": guestName, "text": "early"}, "place_screenshot": nil} {
		if out := a.offered(token, hero, a.context(token, hero), action, inputs, http.StatusConflict); out.Error.Code != "RUN_COOLDOWN" {
			t.Fatalf("%s in cooldown: %+v", action, out.Error)
		}
	}
	a.expireRunInterval(runID, hero)

	photos, err := database.NewContestRepository(a.db)
	if err != nil {
		t.Fatal(err)
	}
	a.editRun(runID, func(state map[string]any) {
		battle := state["battle"].(map[string]any)
		actors := battle["actors"].([]any)
		opponent := maps.Clone(actors[0].(map[string]any))
		opponent["ID"], opponent["Name"], opponent["HP"], opponent["TeamID"], opponent["npc"] = "fallen-opponent", "Fallen opponent", 0, "enemies", true
		helper := maps.Clone(actors[0].(map[string]any))
		helper["ID"], helper["Name"], helper["npc"], helper["roster_identity"] = "summoned-1", "Helper", false, "guardian"
		battle["actors"] = append(actors, opponent, helper)
		state["boxes"] = []map[string]any{
			{"id": "box-unopened", "name": "普通の宝箱A", "item_id": "item-001", "item_name": "やくそう"},
			{"id": "box-opened", "name": "黒い宝箱B", "opened_by": hero, "item_id": "item-002", "item_name": "どくけしそう"},
			{"id": "box-defeated", "name": "古い宝箱C", "defeated": true, "item_id": "item-003", "item_name": "まんげつそう"},
		}
	})
	for _, tc := range []struct{ role, token, actor, name, to string }{
		{"member", token, hero, heroName, guestName},
		{"fallen", token, hero, heroName, guestName},
		{"spectator", guestToken, guest, guestName, heroName},
	} {
		if tc.role == "fallen" {
			a.editRun(runID, func(state map[string]any) {
				for _, raw := range state["battle"].(map[string]any)["actors"].([]any) {
					if actor := raw.(map[string]any); actor["ID"] == hero {
						actor["HP"] = 0
					}
				}
			})
			a.expireRunInterval(runID, hero)
		}
		submittable := []string{}
		observed := a.runContext(tc.token, tc.actor)
		rawCtx := a.context(tc.token, tc.actor)
		var observedBoxes []apihttp.RunBoxView
		if run := observed.Scene.Data.Run; run != nil && tc.role != "spectator" {
			observedBoxes = sceneData[apihttp.ActivitySceneData](t, rawCtx).Run.Boxes
			for _, o := range run.Operations {
				if o.Submittable {
					submittable = append(submittable, o.Operation)
				}
			}
		} else {
			spectated := sceneData[apihttp.SpectateSceneData](t, rawCtx)
			observedBoxes = spectated.Run.Boxes
			for _, o := range spectated.Operations {
				if o.Submittable {
					submittable = append(submittable, o.Operation)
				}
			}
		}
		if !slices.ContainsFunc(observedBoxes, func(b apihttp.RunBoxView) bool {
			return b.Name == "普通の宝箱A" && b.OpenedBy == "" && !b.Defeated
		}) {
			t.Fatalf("%s: observation missing unopened box: %+v", tc.role, observedBoxes)
		}
		for _, op := range []string{"comment", "whisper", "screenshot"} {
			if !slices.Contains(submittable, op) {
				t.Fatalf("%s: %s is not submittable: %v", tc.role, op, submittable)
			}
		}

		at := age()
		a.offered(tc.token, tc.actor, a.context(tc.token, tc.actor), "place_whisper", map[string]any{"recipient_name": tc.to, "text": tc.role + "-secret"}, http.StatusOK)
		if !renewed(at) {
			t.Fatalf("%s whisper did not renew the room", tc.role)
		}
		at = age()
		a.offered(tc.token, tc.actor, a.context(tc.token, tc.actor), "place_say", map[string]any{"text": tc.role + "-comment"}, http.StatusOK)
		if !renewed(at) {
			t.Fatalf("%s comment did not renew the room", tc.role)
		}
		if !strings.Contains(texts(token, hero), tc.role+"-secret") || !strings.Contains(texts(guestToken, guest), tc.role+"-secret") {
			t.Fatalf("%s whisper is hidden from its sender or recipient", tc.role)
		}
		if log := texts(otherToken, other); strings.Contains(log, "secret") || !strings.Contains(log, tc.role+"-comment") {
			t.Fatalf("other spectator's log after %s: %s", tc.role, log)
		}

		at = age()
		shot := shoot(tc.token, tc.actor)
		if renewed(at) {
			t.Fatalf("%s screenshot renewed the room", tc.role)
		}
		saved, err := photos.FindPhotoByID(t.Context(), shot.Photo.ID)
		if err != nil {
			t.Fatal(err)
		}
		capture := saved.Capture
		if !strings.HasSuffix(capture.Title, " 1階") || capture.Title != observed.Scene.Title || len(capture.Logs) != 3 || capture.Logs[0].Name != tc.name || capture.Logs[0].Text != tc.role+"-comment" {
			t.Fatalf("%s capture: %+v", tc.role, capture)
		}
		names := []string{}
		hasHelper, hasBox := false, false
		for _, m := range capture.Members {
			names = append(names, m.Name)
			hasHelper = hasHelper || (m.Name == "@Helper" && m.Kind == "npc")
			hasBox = hasBox || (m.Name == "@普通の宝箱A" && m.Kind == "npc")
		}
		if slices.Contains(names, heroName) != (tc.role != "spectator") || slices.Contains(names, guestName) ||
			slices.Contains(names, "@Fallen opponent") || !hasHelper ||
			!hasBox || slices.Contains(names, "@黒い宝箱B") || slices.Contains(names, "@古い宝箱C") {
			t.Fatalf("%s captured members: %v", tc.role, names)
		}
		rawCapture, err := json.Marshal(capture)
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{"やくそう", "どくけしそう", "まんげつそう", "item-001"} {
			if strings.Contains(string(rawCapture), secret) {
				t.Fatalf("%s capture leaked box reward %q: %s", tc.role, secret, rawCapture)
			}
		}
		for _, row := range capture.Logs {
			if strings.Contains(row.Text, "secret") {
				t.Fatalf("%s captured a whisper: %+v", tc.role, capture.Logs)
			}
		}
		a.resetRateLimits(token, guestToken, otherToken)
	}

	if out := a.offered(guestToken, guest, a.context(guestToken, guest), "place_whisper", map[string]any{"recipient_name": "nosuchnm", "text": "x"}, http.StatusNotFound); out.Error.Code != "RECIPIENT_NOT_FOUND" {
		t.Fatalf("unknown recipient: %+v", out.Error)
	}
	if got := a.runContext(token, hero).Scene.Data.Run.Version; got != version {
		t.Fatalf("talk moved the run version %d to %d", version, got)
	}

	// The exit copies the Replay: the advance, every comment and every whisper, but no screenshot.
	a.resetRateLimits(token)
	a.expireRunInterval(runID, hero)
	if got := a.runCommand(token, hero, a.runContext(token, hero), "run_exit", map[string]any{"command_id": "exit"}, http.StatusOK).Result.Replay; got != "saved" {
		t.Fatalf("exit replay = %q", got)
	}
	var scenes int
	if err := a.db.QueryRow(`SELECT c.prefix_len FROM replay_latest_slots s JOIN replay_archive_copies c ON c.id = s.copy_id WHERE s.recipient_id = ?`, hero).Scan(&scenes); err != nil || scenes != 8 {
		t.Fatalf("replay holds %d scenes, %v", scenes, err)
	}
}
