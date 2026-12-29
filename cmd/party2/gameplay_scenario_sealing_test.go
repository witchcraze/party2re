package main

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/boss"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/runhosttest"
)

type sealingRow struct {
	RoomID      string         `json:"room_id"`
	Name        string         `json:"name"`
	Round       int            `json:"round"`
	LeaderName  string         `json:"leader_name"`
	MemberNames []string       `json:"member_names"`
	MaxMembers  int            `json:"max_members"`
	JoinParams  map[string]any `json:"join_params"`
	Spectate    map[string]any `json:"spectate_params"`
}

// sealingObserved is the part of the context a sealing-room journey reads.
type sealingObserved struct {
	Scene struct {
		Kind  string `json:"kind"`
		Title string `json:"title"`
		Data  struct {
			SealingRooms []sealingRow `json:"sealing_rooms"`
			Run          *struct {
				RunID   string `json:"run_id"`
				Version int    `json:"version"`
				Round   int    `json:"round"`
				Actors  []struct {
					NPC   bool `json:"npc"`
					Enemy bool `json:"enemy"`
				} `json:"actors"`
				Boxes []struct {
					ID string `json:"id"`
				} `json:"boxes"`
			} `json:"run"`
		} `json:"data"`
	} `json:"scene"`
}

func (a *scenarioApp) sealingContext(token, actor string) (sealingObserved, json.RawMessage) {
	a.t.Helper()
	var raw json.RawMessage
	a.call(token, http.MethodGet, "/api/v1/characters/"+actor+"/context", "", http.StatusOK, &raw)
	var o sealingObserved
	if err := json.Unmarshal(raw, &o); err != nil {
		a.t.Fatal(err)
	}
	return o, raw
}

// openSealingRooms opens every king stage's room as stage19's unseal does.
func (a *scenarioApp) openSealingRooms() {
	a.t.Helper()
	store, err := database.NewRunRepository[boss.Run](a.db)
	if err != nil {
		a.t.Fatal(err)
	}
	chars, err := database.NewCharacterRepository(a.db)
	if err != nil {
		a.t.Fatal(err)
	}
	clock, err := database.NewBossRepository(a.db)
	if err != nil {
		a.t.Fatal(err)
	}
	// Opening builds no actor and settles nothing; the app's own service plays the rooms.
	svc, err := boss.NewRunService(boss.RunConfig{
		Common: runhosttest.WithStubs(runhost.Common{
			Characters: chars, Clock: adventure.RealClock{},
			Inventories: struct{ runhost.Inventories }{}, Jobs: struct{ job.DefinitionProvider }{},
			Builder: struct{ runhost.ActorBuilder }{}, Settler: struct{ runhost.Settler }{}, Penalty: struct{ runhost.Penalty }{},
			ExitEffects: func(context.Context, string) (*runhost.DeliveryOutcome, error) { return nil, nil },
		}),
		Store: store, UnsealClock: clock, News: func(context.Context, string, string) error { return nil },
	})
	if err != nil {
		a.t.Fatal(err)
	}
	unsealer := corebattle.LifetimeActor{Participant: corebattle.Participant{ID: "unsealer", Name: "U", HP: 1, MaxHP: 1}}
	if err := svc.OpenSealingRooms(context.Background(), "テスト", []corebattle.LifetimeActor{unsealer}); err != nil {
		a.t.Fatal(err)
	}
}

// A sealing room (vs_king.cgi) is played only through Gateway commands: the
// quest list offers ＠さんか for an open room, the joiner fights with run
// commands, ＠ふういん seals it once no enemy remains, しらべる opens a chest
// and にげる leaves. A sealed room offers only ＠けんがく, whose view carries
// no ledger, and observations never advance the room.
func TestGameplayScenario_SealingRoom(t *testing.T) {
	t.Parallel()
	// A dedicated database: each king stage has one live room.
	a := newIsolatedScenarioApp(t)
	heroToken, hero := a.register()
	watcherToken, watcher := a.register()
	a.openSealingRooms()

	// king9 admits max HP under 200 (stage/king9.cgi), which a new character has.
	a.enter(heroToken, hero, a.context(heroToken, hero), "quest")
	quest, _ := a.sealingContext(heroToken, hero)
	i := slices.IndexFunc(quest.Scene.Data.SealingRooms, func(r sealingRow) bool {
		return r.Name == "@悪の城@"
	})
	if len(quest.Scene.Data.SealingRooms) != 11 || i < 0 {
		t.Fatalf("sealing rooms: %+v", quest.Scene.Data.SealingRooms)
	}
	room := quest.Scene.Data.SealingRooms[i]
	if room.Round != 1 || room.LeaderName != "悪の城" || room.MaxMembers != 6 || len(room.MemberNames) != 0 || room.JoinParams["run_id"] != room.RoomID || room.Spectate != nil {
		t.Fatalf("open room row: %+v", room)
	}
	runID := room.RoomID
	spectate := func(quest scenarioContext) {
		t.Helper()
		a.offered(watcherToken, watcher, quest, "run_spectate", map[string]any{"room_id": runID}, http.StatusOK)
	}
	watch := func(round int) sealingObserved {
		t.Helper()
		watched, raw := a.sealingContext(watcherToken, watcher)
		if run := watched.Scene.Data.Run; run == nil || run.RunID != runID || run.Round != round ||
			strings.Contains(string(raw), `"recipient"`) || strings.Contains(string(raw), `"pending"`) {
			t.Fatalf("watch-only view: %s", raw)
		}
		return watched
	}
	spectate(a.enter(watcherToken, watcher, a.context(watcherToken, watcher), "quest"))
	actors := watch(1).Scene.Data.Run.Actors
	if len(actors) == 0 {
		t.Fatal("empty room's bosses are missing from the spectator view")
	}
	for _, actor := range actors {
		if !actor.NPC || !actor.Enemy {
			t.Fatalf("non-boss in the starting room: %+v", actor)
		}
	}
	join := map[string]any{"run_id": runID, "command_id": "join"}
	joined := a.offered(heroToken, hero, a.context(heroToken, hero), "sealing_join", join, http.StatusOK)
	// Replay returns the committed join, also while the actor is now in the room.
	if again := a.command(heroToken, hero, "sealing_join", join, http.StatusOK); string(again.Result) != string(joined.Result) {
		t.Fatalf("join replay %s, want %s", again.Result, joined.Result)
	}
	if other := a.command(watcherToken, watcher, "sealing_join", join, http.StatusConflict); other.Result != nil {
		t.Fatalf("foreign replay of the join: %+v", other)
	}
	exited := false
	t.Cleanup(func() {
		if !exited {
			a.resetRateLimits(heroToken)
			a.elapseActionWait(hero)
			a.expireRunInterval(runID, hero)
			a.runCommand(heroToken, hero, a.runContext(heroToken, hero), "run_exit", map[string]any{"command_id": "cleanup-exit"}, http.StatusOK)
		}
	})
	if title := joined.Context.Scene.Title; title != room.Name {
		t.Fatalf("join refresh title = %q, want %q", title, room.Name)
	}
	var receipt struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(joined.Result, &receipt); err != nil {
		t.Fatal(err)
	}

	// Owned observation shows the room without advancing it.
	for range 2 {
		o, _ := a.sealingContext(heroToken, hero)
		if run := o.Scene.Data.Run; run == nil || run.Version != receipt.Version || run.Round != 1 {
			t.Fatalf("observation changed the room: %+v", run)
		}
		if title := o.Scene.Title; title != room.Name {
			t.Fatalf("joined GET title = %q, want %q", title, room.Name)
		}
	}
	// ＠さんか starts the legacy action wait like any town command.
	a.elapseActionWait(hero)
	observed := a.runContext(heroToken, hero)
	if submittable(observed, "seal") {
		t.Fatal("seal offered while enemies remain")
	}
	stale := map[string]any{"command_id": "stale", "operation": "attack", "version": receipt.Version - 1}
	if out := a.runCommand(heroToken, hero, observed, "run_operation", stale, http.StatusConflict); out.Error.Code != "RUN_CONFLICT" {
		t.Fatalf("stale version: %s", out.Error.Code)
	}
	body, err := json.Marshal(map[string]any{"action": "run_exit", "params": map[string]any{"run_id": runID, "version": receipt.Version, "command_id": "foreign-exit"}})
	if err != nil {
		t.Fatal(err)
	}
	a.call(watcherToken, http.MethodPost, "/api/v1/characters/"+hero+"/actions", string(body), http.StatusForbidden, nil)

	a.weakenWave(runID)
	a.clearWave(runID, map[string]string{hero: heroToken})
	a.expireRunInterval(runID, hero)
	a.resetRateLimits(heroToken)
	observed = a.runContext(heroToken, hero)
	if !submittable(observed, "seal") {
		t.Fatalf("seal not offered once no enemy remains: %+v", observed.Scene.Data.Run)
	}
	sealed := a.runCommand(heroToken, hero, observed, "run_operation", map[string]any{"command_id": "seal", "operation": "seal"}, http.StatusOK)
	if sealed.Result.Round != 2 {
		t.Fatalf("seal receipt: %+v", sealed.Result)
	}
	if title := sealed.Context.Scene.Title; title != room.Name {
		t.Fatalf("seal refresh title = %q, want %q", title, room.Name)
	}

	watch(2)
	// The sealed room lists ＠けんがく only.
	a.elapseActionWait(watcher)
	a.offered(watcherToken, watcher, a.context(watcherToken, watcher), "scene_back", nil, http.StatusOK)
	a.elapseActionWait(watcher)
	questAfterBack := a.context(watcherToken, watcher)
	list, _ := a.sealingContext(watcherToken, watcher)
	i = slices.IndexFunc(list.Scene.Data.SealingRooms, func(r sealingRow) bool { return r.RoomID == runID })
	if i < 0 {
		t.Fatal("sealed room missing from quest list")
	}
	if r := list.Scene.Data.SealingRooms[i]; r.JoinParams != nil || r.Spectate["room_id"] != runID || r.Round != 2 || len(r.MemberNames) != 1 {
		t.Fatalf("sealed room row: %+v", r)
	}
	spectate(questAfterBack)
	watch(2)

	a.expireRunInterval(runID, hero)
	a.resetRateLimits(heroToken)
	treasure, _ := a.sealingContext(heroToken, hero)
	if run := treasure.Scene.Data.Run; run == nil || run.Version != sealed.Result.Version || len(run.Boxes) == 0 {
		t.Fatalf("spectating changed the room or no chest: %+v", run)
	}
	if title := treasure.Scene.Title; title != room.Name {
		t.Fatalf("sealed GET title = %q, want %q", title, room.Name)
	}
	observed = a.runContext(heroToken, hero)
	opened := a.runCommand(heroToken, hero, observed, "run_chest", map[string]any{"command_id": "chest", "box_id": treasure.Scene.Data.Run.Boxes[0].ID}, http.StatusOK)
	if opened.Result.Box == nil || opened.Result.Box.OpenedBy != hero {
		t.Fatalf("chest receipt: %+v", opened.Result)
	}
	a.expireRunInterval(runID, hero)
	a.resetRateLimits(heroToken)
	exit := a.runCommand(heroToken, hero, a.runContext(heroToken, hero), "run_exit", map[string]any{"command_id": "exit"}, http.StatusOK)
	exited = true
	if exit.Result.Disposition != "exit" || exit.Context.Scene.Data.Run != nil {
		t.Fatalf("exit: %+v", exit.Result)
	}
	if gone, _ := a.sealingContext(watcherToken, watcher); gone.Scene.Kind != "selection_unavailable" || gone.Scene.Data.Run != nil {
		t.Fatalf("disposed room scene: %+v", gone.Scene)
	}
	if again := a.command(heroToken, hero, "sealing_join", join, http.StatusOK); string(again.Result) != string(joined.Result) {
		t.Fatalf("join replay after exit %s, want %s", again.Result, joined.Result)
	}
}
