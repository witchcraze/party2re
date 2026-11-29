package main

import (
	"context"
	"net/http"
	"slices"
	"testing"
)

// A Challenge room (quest.cgi challenge) is a stage-fixed lobby: only the
// creator passes the stage gates, the stage file fixes the cap and join
// condition, and the Adventure Party start does not take it.
func TestGameplayScenario_ChallengeRoomLobby(t *testing.T) {
	a := newScenarioApp(t)
	leaderToken, leader := a.register()
	memberToken, member := a.register()
	thirdToken, third := a.register()
	ctx := context.Background()

	// Stage 1 needs one job change from its creator (quest.cgi:710–712).
	create := map[string]any{"name": "trial", "stage_id": "1", "speed": 3}
	quest := a.enter(leaderToken, leader, a.context(leaderToken, leader), "quest")
	if out := a.offered(leaderToken, leader, quest, "challenge_create", create, http.StatusUnprocessableEntity); out.Error.Code != "PARTY_STAGE_UNAVAILABLE" {
		t.Fatalf("job-level gate: %+v", out.Error)
	}
	if _, err := a.db.ExecContext(ctx, `UPDATE characters SET job_level = 1 WHERE id = ?`, leader); err != nil {
		t.Fatal(err)
	}
	a.offered(leaderToken, leader, a.context(leaderToken, leader), "challenge_create", create, http.StatusOK)

	find := func(token, id string) (scenarioContext, questPartyRow) {
		t.Helper()
		quest := a.enter(token, id, a.context(token, id), "quest")
		i := slices.IndexFunc(quest.Scene.Data.Parties, func(p questPartyRow) bool { return p.Name == "trial" })
		if i < 0 {
			t.Fatalf("room not listed: %+v", quest.Scene.Data.Parties)
		}
		return quest, quest.Scene.Data.Parties[i]
	}
	quest, row := find(memberToken, member)
	if row.Kind != "challenge" || row.StageName != "怒羊牧場" || row.MaxMembers != 2 || row.NeedJoin != "hp_400_u" {
		t.Fatalf("room row: %+v", row)
	}
	// A joiner needs no job change (add_member).
	a.offered(memberToken, member, quest, "scene_select", row.SelectParams, http.StatusOK)
	a.offered(memberToken, member, a.context(memberToken, member), "party_join", nil, http.StatusOK)
	quest, row = find(thirdToken, third)
	a.offered(thirdToken, third, quest, "scene_select", row.SelectParams, http.StatusOK)
	if a.context(thirdToken, third).offers("party_join") {
		t.Fatal("a room full at the stage cap offers party_join")
	}

	a.elapseActionWait(leader)
	if out := a.runCommand(leaderToken, leader, a.runContext(leaderToken, leader), "party_start", nil, http.StatusUnprocessableEntity); out.Error.Code != "RUN_OPERATION_UNAVAILABLE" {
		t.Fatalf("Adventure start of a Challenge room: %+v", out.Error)
	}
	var runs int
	if err := a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM runs WHERE JSON_VALUE(state_json, '$.leader_id') = ?`, leader).Scan(&runs); err != nil {
		t.Fatal(err)
	}
	list := a.command(thirdToken, third, "scene_back", map[string]any{}, http.StatusOK).Context.Scene.Data.Parties
	if i := slices.IndexFunc(list, func(p questPartyRow) bool { return p.Name == "trial" }); runs != 0 || i < 0 || len(list[i].MemberNames) != 2 {
		t.Fatalf("rejected start changed state: runs=%d rooms=%+v", runs, list)
	}
}
