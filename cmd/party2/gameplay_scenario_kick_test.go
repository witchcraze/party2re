package main

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// The leader's round-0 ＠きっく sends a member back to the quest place under
// a 60 s wait with a private notice (_skill.cgi:163–164,796–837).
func TestGameplayScenario_RoundZeroRunKick(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	leaderToken, leader := a.register()
	memberToken, member := a.register()

	a.enter(leaderToken, leader, a.context(leaderToken, leader), "quest")
	a.offered(leaderToken, leader, a.context(leaderToken, leader), "party_create", map[string]any{"name": "kickers", "stage_id": "stage-00", "speed": 3, "max_members": 4}, http.StatusOK)
	quest := a.enter(memberToken, member, a.context(memberToken, member), "quest")
	parties := sceneData[struct {
		Parties []questPartyRow `json:"parties"`
	}](t, quest).Parties
	i := slices.IndexFunc(parties, func(p questPartyRow) bool { return p.Name == "kickers" })
	if i < 0 {
		t.Fatalf("lobby not listed: %+v", parties)
	}
	a.offered(memberToken, member, quest, "scene_select", parties[i].SelectParams, http.StatusOK)
	a.offered(memberToken, member, a.context(memberToken, member), "party_join", nil, http.StatusOK)
	a.elapseActionWait(leader)
	a.elapseActionWait(member)
	started := a.runCommand(leaderToken, leader, a.runContext(leaderToken, leader), "party_start", nil, http.StatusOK)
	if started.Result.Round != 0 || !submittable(started.Context, "kick") || submittable(a.runContext(memberToken, member), "kick") {
		t.Fatalf("round-0 kick offer: %+v", started.Context.Scene.Data.Run)
	}

	a.elapseActionWait(leader)
	a.expireRunInterval(started.Result.RunID, leader)
	kicked := a.runCommand(leaderToken, leader, a.runContext(leaderToken, leader), "run_operation", map[string]any{"command_id": "kick-1", "operation": "kick", "target_id": member}, http.StatusOK)
	if run := kicked.Context.Scene.Data.Run; run == nil || len(run.Actors) != 1 || len(kicked.Context.Scene.PlaceLog) == 0 || !strings.HasSuffix(kicked.Context.Scene.PlaceLog[0].Text, "をきっくしました") {
		t.Fatalf("leader after kick: %+v", kicked.Context.Scene)
	}
	if wait := time.UnixMilli(a.actionWaitDeadline(member)); time.Until(wait) < 50*time.Second {
		t.Fatalf("kicked member wait ends at %v", wait)
	}
	// The started lobby the member had selected is gone; going back lands in the quest place.
	if stale := a.runContext(memberToken, member); stale.Scene.Kind != "selection_unavailable" || stale.Scene.Data.Run != nil {
		t.Fatalf("kicked member scene: %+v", stale.Scene)
	}
	a.elapseActionWait(member)
	a.command(memberToken, member, "scene_back", map[string]any{}, http.StatusOK)
	back := a.runContext(memberToken, member)
	if back.Scene.Data.Run != nil || !slices.ContainsFunc(back.Scene.PlaceLog, func(row struct {
		Name string `json:"name"`
		Text string `json:"text"`
	}) bool {
		return strings.HasPrefix(row.Text, "kickersのリーダー") && strings.HasSuffix(row.Text, "からきっくされました")
	}) {
		t.Fatalf("quest place after kick: %+v", back.Scene)
	}

	a.elapseActionWait(leader)
	a.expireRunInterval(started.Result.RunID, leader)
	a.runCommand(leaderToken, leader, a.runContext(leaderToken, leader), "run_exit", map[string]any{"command_id": "exit-1"}, http.StatusOK)
}
