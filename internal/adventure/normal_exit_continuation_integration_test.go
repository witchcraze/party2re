package adventure_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/runhost"
)

func TestLivingExitContinuation(t *testing.T) {
	t.Run("surviving room levels once, keeps exit HP/MP snapshot, disables NPC, copies pre-tail replay, and replays receipt", func(t *testing.T) {
		f := newReplayFixture(t, 2)
		f.cfg.RNG = &midRNG{}
		f.restart(t)
		a, b := f.actors[0], f.actors[1]
		a.Level, a.Experience, a.JobID = 1, 9, "job-01"
		a.Stats.HP, a.Stats.MaxHP, a.Stats.MP, a.Stats.MaxMP = 100, 100, 50, 50
		if err := f.chars.Update(t.Context(), a); err != nil {
			t.Fatal(err)
		}
		f.actors[0] = a

		_, lobby := f.waitingParty(t, adventure.CrawlModeNormal)
		entry, err := f.svc.EnterParty(t.Context(), a.PlayerID, a.ID, lobby)
		if err != nil {
			t.Fatal(err)
		}
		runID := entry.Command.RunID
		f.speak(t, runID, a, "before exit", "")
		f.stage(t, runID, func(r *adventure.NormalRun) {
			r.Round, r.EncounterFloor, r.EncounterStageID = 1, 1, r.Stage.ID
			enemy := runEnemy("ready", 900)
			r.Battle.Actors = append(r.Battle.Actors, enemy)
			r.Enemies = append(r.Enemies, enemy.ID)
			act := r.Actor(a.ID)
			act.HP, act.MaxHP, act.MP, act.MaxMP = 80, 100, 30, 50
			act.Status = corebattle.StatusPoison
			r.Battle.Fields.Temporary, r.Battle.Fields.Turns = "burn", 2
			p := r.Recipients[a.ID]
			p.Pending = runhost.Earnings{EXP: 1, Gold: 5}
			r.Recipients[a.ID] = p
			r.LastActions[a.ID] = f.clock.Now()
		})
		f.clock.add(3 * time.Second)
		before := readStockRoom(t, f.normalFixture, runID)
		cmd := runhost.Command{
			PlayerID: a.PlayerID, ActorID: a.ID, RunID: runID,
			ID: id.New(), Version: before.Version, Action: "exit",
		}
		receipt := replayReceipt(t, f.normalFixture, cmd)
		if receipt.Disposition != "exit" || receipt.BlockedByStatus != "" || receipt.ReplayCopy == "" {
			t.Fatalf("unexpected receipt: %+v", receipt)
		}

		after := readStockRoom(t, f.normalFixture, runID)
		if !reflect.DeepEqual(after.Roster, []string{b.ID}) || after.Actor(a.ID) != nil || after.LeaderID != b.ID {
			t.Fatalf("membership/leader = roster:%v leader:%s actor:%v", after.Roster, after.LeaderID, after.Actor(a.ID))
		}
		if after.Battle.Fields.Turns != 1 {
			t.Fatalf("field turns = %d, want 1 (tail ticked once)", after.Battle.Fields.Turns)
		}
		if !after.LastActions["ready"].IsZero() {
			t.Fatalf("NPC responded during surviving exit: %v", after.LastActions)
		}

		gotA, err := f.chars.FindByID(t.Context(), a.ID)
		if err != nil {
			t.Fatal(err)
		}
		if gotA.Level != 2 || gotA.Experience != 10 || gotA.Money != a.Money+5 {
			t.Fatalf("growth/stock = lv:%d exp:%d money:%d, want lv:2 exp:10 money:%d", gotA.Level, gotA.Experience, gotA.Money, a.Money+5)
		}
		if gotA.Stats.HP != 80 || gotA.Stats.MP != 30 {
			t.Fatalf("exit HP/MP snapshot = %d/%d, want 80/30 (pre-tail)", gotA.Stats.HP, gotA.Stats.MP)
		}
		if gotA.Tired != a.Tired+adventure.CalculateExitFatigue(1, adventure.CrawlModeNormal) {
			t.Fatalf("tired = %d, want %d", gotA.Tired, a.Tired+adventure.CalculateExitFatigue(1, adventure.CrawlModeNormal))
		}

		copyA := f.latest(t, a)
		if copyA.CopyID != receipt.ReplayCopy || len(copyA.Scenes) != 1 || f.staged(t, runID) != 2 {
			t.Fatalf("replay boundary = copy:%+v staged:%d", copyA, f.staged(t, runID))
		}

		// Receipt retry after reload must not re-run growth, stock, or tail ticks.
		f.restart(t)
		replayed := replayReceipt(t, f.normalFixture, cmd)
		if !reflect.DeepEqual(replayed, receipt) {
			t.Fatalf("replayed receipt = %+v, want %+v", replayed, receipt)
		}
		gotA2, err := f.chars.FindByID(t.Context(), a.ID)
		if err != nil {
			t.Fatal(err)
		}
		if gotA2.Level != 2 || gotA2.Experience != 10 || gotA2.Money != a.Money+5 || gotA2.Stats.HP != 80 || gotA2.Stats.MP != 30 || gotA2.Tired != gotA.Tired {
			t.Fatalf("retry mutated character: %+v vs %+v", gotA2, gotA)
		}
		reloaded := readStockRoom(t, f.normalFixture, runID)
		if reloaded.Battle.Fields.Turns != 1 || !reloaded.LastActions["ready"].IsZero() || reloaded.LeaderID != b.ID {
			t.Fatalf("retry mutated room: turns=%d leader=%s times=%v", reloaded.Battle.Fields.Turns, reloaded.LeaderID, reloaded.LastActions)
		}
	})

	t.Run("leader transfer gates combat-only tail while non-leader reaches it with NPC disabled", func(t *testing.T) {
		for _, tc := range []struct {
			name        string
			exiterIndex int
			wantBan     int
			wantLeader  int
		}{
			{name: "leader exit gates combat-only tail", exiterIndex: 0, wantBan: 2, wantLeader: 1},
			{name: "non-leader exit reaches combat-only tail", exiterIndex: 1, wantBan: 1, wantLeader: 0},
		} {
			t.Run(tc.name, func(t *testing.T) {
				f := newReplayFixture(t, 2)
				f.cfg.RNG = &midRNG{}
				f.restart(t)
				a, b := f.actors[0], f.actors[1]
				_, lobby := f.waitingParty(t, adventure.CrawlModeNormal)
				entry, err := f.svc.EnterParty(t.Context(), a.PlayerID, a.ID, lobby)
				if err != nil {
					t.Fatal(err)
				}
				runID := entry.Command.RunID
				exiter := f.actors[tc.exiterIndex]
				f.stage(t, runID, func(r *adventure.NormalRun) {
					r.Round, r.EncounterFloor, r.EncounterStageID = 1, 1, r.Stage.ID
					enemy := runEnemy("ready", 900)
					r.Battle.Actors = append(r.Battle.Actors, enemy)
					r.Enemies = append(r.Enemies, enemy.ID)
					r.Battle.SkillBans = map[string]int{"ban-test": 2}
					r.LastActions[exiter.ID] = f.clock.Now()
				})
				f.clock.add(3 * time.Second)
				before := readStockRoom(t, f.normalFixture, runID)
				cmd := runhost.Command{
					PlayerID: exiter.PlayerID, ActorID: exiter.ID, RunID: runID,
					ID: id.New(), Version: before.Version, Action: "exit",
				}
				receipt := replayReceipt(t, f.normalFixture, cmd)
				if receipt.Disposition != "exit" {
					t.Fatalf("unexpected receipt: %+v", receipt)
				}
				after := readStockRoom(t, f.normalFixture, runID)
				if after.LeaderID != f.actors[tc.wantLeader].ID {
					t.Fatalf("leader = %s, want %s", after.LeaderID, f.actors[tc.wantLeader].ID)
				}
				if after.Battle.SkillBans["ban-test"] != tc.wantBan {
					t.Fatalf("SkillBans[ban-test] = %d, want %d", after.Battle.SkillBans["ban-test"], tc.wantBan)
				}
				if !after.LastActions["ready"].IsZero() {
					t.Fatalf("NPC responded on exit: %v", after.LastActions)
				}
				if tc.exiterIndex == 0 && b.ID != after.LeaderID {
					t.Fatalf("leader not transferred to %s", b.ID)
				}
			})
		}
	})

	t.Run("disposing exit keeps early return without tail growth", func(t *testing.T) {
		f := combatFixture(t, 1)
		c := f.actors[0]
		c.Level, c.Experience, c.JobID = 1, 9, "job-01"
		if err := f.chars.Update(t.Context(), c); err != nil {
			t.Fatal(err)
		}
		f.actors[0] = c
		cmd := combatRoom(t, f, c, func(r *adventure.NormalRun) {
			p := r.Recipients[c.ID]
			p.Pending = runhost.Earnings{EXP: 1, Gold: 5}
			r.Recipients[c.ID] = p
		}, runEnemy("ready", 900))
		exitCmd := combatCommand(cmd, "dispose-exit", "exit", "", "")
		receipt := replayReceipt(t, f, exitCmd)
		if receipt.Disposition != "exit" {
			t.Fatalf("unexpected receipt: %+v", receipt)
		}
		if active, err := f.svc.GetActorRun(t.Context(), c.PlayerID, c.ID); err != nil || active != nil {
			t.Fatalf("disposed run still active: active=%+v err=%v", active, err)
		}
		got, err := f.chars.FindByID(t.Context(), c.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Level != 1 || got.Experience != 10 || got.Money != c.Money+5 {
			t.Fatalf("disposing exit character = lv:%d exp:%d money:%d, want lv:1 exp:10 money:%d", got.Level, got.Experience, got.Money, c.Money+5)
		}
		f.restart(t)
		if replayed := replayReceipt(t, f, exitCmd); !reflect.DeepEqual(replayed, receipt) {
			t.Fatalf("disposing retry = %+v, want %+v", replayed, receipt)
		}
	})

	t.Run("fallen exit in surviving room keeps early return without tail", func(t *testing.T) {
		f := newReplayFixture(t, 2)
		f.cfg.RNG = &midRNG{}
		f.restart(t)
		a, b := f.actors[0], f.actors[1]
		a.Level, a.Experience, a.JobID = 1, 9, "job-01"
		if err := f.chars.Update(t.Context(), a); err != nil {
			t.Fatal(err)
		}
		f.actors[0] = a

		_, lobby := f.waitingParty(t, adventure.CrawlModeNormal)
		entry, err := f.svc.EnterParty(t.Context(), a.PlayerID, a.ID, lobby)
		if err != nil {
			t.Fatal(err)
		}
		runID := entry.Command.RunID
		f.stage(t, runID, func(r *adventure.NormalRun) {
			r.Round, r.EncounterFloor, r.EncounterStageID = 1, 1, r.Stage.ID
			enemy := runEnemy("ready", 900)
			r.Battle.Actors = append(r.Battle.Actors, enemy)
			r.Enemies = append(r.Enemies, enemy.ID)
			r.Actor(a.ID).HP = 0
			r.Battle.Fields.Temporary, r.Battle.Fields.Turns = "burn", 2
			p := r.Recipients[a.ID]
			p.Pending = runhost.Earnings{EXP: 1}
			r.Recipients[a.ID] = p
			r.LastActions[a.ID] = f.clock.Now()
		})
		f.clock.add(3 * time.Second)
		before := readStockRoom(t, f.normalFixture, runID)
		cmd := runhost.Command{
			PlayerID: a.PlayerID, ActorID: a.ID, RunID: runID,
			ID: id.New(), Version: before.Version, Action: "exit",
		}
		receipt := replayReceipt(t, f.normalFixture, cmd)
		if receipt.Disposition != "exit" {
			t.Fatalf("unexpected receipt: %+v", receipt)
		}
		after := readStockRoom(t, f.normalFixture, runID)
		if after.LeaderID != b.ID || after.Battle.Fields.Turns != 2 || !after.LastActions["ready"].IsZero() {
			t.Fatalf("fallen exit ran tail: leader=%s turns=%d times=%v", after.LeaderID, after.Battle.Fields.Turns, after.LastActions)
		}
		got, err := f.chars.FindByID(t.Context(), a.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Level != 1 || got.Experience != 10 {
			t.Fatalf("fallen exit grew: lv:%d exp:%d, want lv:1 exp:10", got.Level, got.Experience)
		}
	})

	t.Run("ally item-193 revival during surviving exit consumes ally tool without leaking exit fatigue", func(t *testing.T) {
		f := newReplayFixture(t, 2)
		f.cfg.RNG = &midRNG{}
		f.restart(t)
		a, b := f.actors[0], f.actors[1]
		addTravelTool(t, f.normalFixture, 1, "item-193")

		_, lobby := f.waitingParty(t, adventure.CrawlModeNormal)
		entry, err := f.svc.EnterParty(t.Context(), a.PlayerID, a.ID, lobby)
		if err != nil {
			t.Fatal(err)
		}
		runID := entry.Command.RunID
		f.stage(t, runID, func(r *adventure.NormalRun) {
			r.Round, r.EncounterFloor, r.EncounterStageID = 1, 1, r.Stage.ID
			enemy := runEnemy("ready", 900)
			r.Battle.Actors = append(r.Battle.Actors, enemy)
			r.Enemies = append(r.Enemies, enemy.ID)
			ally := r.Actor(b.ID)
			ally.HP, ally.MaxHP, ally.Status = 5, 100, corebattle.StatusVirulentPoison
			ally.SetHeldTool("item-193")
			r.LastActions[a.ID] = f.clock.Now()
		})
		f.clock.add(3 * time.Second)
		before := readStockRoom(t, f.normalFixture, runID)
		cmd := runhost.Command{
			PlayerID: a.PlayerID, ActorID: a.ID, RunID: runID,
			ID: id.New(), Version: before.Version, Action: "exit",
		}
		receipt := replayReceipt(t, f.normalFixture, cmd)
		if receipt.Disposition != "exit" {
			t.Fatalf("unexpected receipt: %+v", receipt)
		}
		invB, err := f.invs.FindByCharacterID(t.Context(), b.ID)
		if err != nil {
			t.Fatal(err)
		}
		if held, ok := invB.HeldTool(); !ok || held.ID != "" {
			t.Fatalf("ally item-193 was not consumed on surviving exit: %+v", invB.Items)
		}
		gotA, err := f.chars.FindByID(t.Context(), a.ID)
		if err != nil {
			t.Fatal(err)
		}
		gotB, err := f.chars.FindByID(t.Context(), b.ID)
		if err != nil {
			t.Fatal(err)
		}
		if gotB.Tired != b.Tired {
			t.Fatalf("exit fatigue leaked to ally: got %d, want %d", gotB.Tired, b.Tired)
		}
		if gotA.Tired != a.Tired+adventure.CalculateExitFatigue(1, adventure.CrawlModeNormal) {
			t.Fatalf("exiter tired = %d, want %d", gotA.Tired, a.Tired+adventure.CalculateExitFatigue(1, adventure.CrawlModeNormal))
		}
	})

	t.Run("try mode surviving exit forfeits conditional tail defeat EXP and grows only on unconditional bonus", func(t *testing.T) {
		// Subcase A: item-206 tail kills an enemy in Try mode -> no phantom level-up and no orphaned Conditional stock.
		f := newReplayFixture(t, 2)
		f.cfg.RNG = &scriptRNG{draws: []float64{0.1, 0.5, 0.5, 0.1, 0.5}}
		f.restart(t)
		a := f.actors[0]
		a.Level, a.Experience, a.JobID = 1, 9, "job-01"
		if err := f.chars.Update(t.Context(), a); err != nil {
			t.Fatal(err)
		}
		f.actors[0] = a

		_, lobby := f.waitingParty(t, adventure.CrawlModeTry)
		entry, err := f.svc.EnterParty(t.Context(), a.PlayerID, a.ID, lobby)
		if err != nil {
			t.Fatal(err)
		}
		runID := entry.Command.RunID
		f.stage(t, runID, func(r *adventure.NormalRun) {
			r.Round, r.EncounterFloor, r.EncounterStageID = 1, 1, r.Stage.ID
			enemy := runEnemy("weak", 1)
			enemy.ExperienceReward = 50
			r.Battle.Actors = append(r.Battle.Actors, enemy)
			r.Enemies = append(r.Enemies, enemy.ID)
			act := r.Actor(a.ID)
			act.HP, act.MaxHP, act.Attack = 100, 100, 500
			act.Status = corebattle.StatusPoison
			act.ItemDefinitionIDs = []string{"item-246", "item-206"}
			r.LastActions[a.ID] = f.clock.Now()
		})
		f.clock.add(3 * time.Second)
		before := readStockRoom(t, f.normalFixture, runID)
		cmd := runhost.Command{
			PlayerID: a.PlayerID, ActorID: a.ID, RunID: runID,
			ID: id.New(), Version: before.Version, Action: "exit",
		}
		receipt := replayReceipt(t, f.normalFixture, cmd)
		if receipt.Disposition != "exit" {
			t.Fatalf("unexpected receipt: %+v", receipt)
		}
		if receipt.Recipient.Conditional != (runhost.Earnings{}) {
			t.Fatalf("exited try recipient retained conditional stock: %+v", receipt.Recipient.Conditional)
		}
		gotA, err := f.chars.FindByID(t.Context(), a.ID)
		if err != nil {
			t.Fatal(err)
		}
		if gotA.Level != 1 || gotA.Experience != 9 {
			t.Fatalf("try mode exit phantom-leveled: lv:%d exp:%d, want lv:1 exp:9", gotA.Level, gotA.Experience)
		}

		// Subcase B: item-105 unconditional exit bonus in Try mode DOES level up once.
		f2 := newReplayFixture(t, 2)
		f2.cfg.RNG = &midRNG{}
		f2.restart(t)
		a2 := f2.actors[0]
		a2.Level, a2.Experience, a2.JobID = 1, 0, "job-01"
		if err := f2.chars.Update(t.Context(), a2); err != nil {
			t.Fatal(err)
		}
		f2.actors[0] = a2
		_, lobby2 := f2.waitingParty(t, adventure.CrawlModeTry)
		entry2, err := f2.svc.EnterParty(t.Context(), a2.PlayerID, a2.ID, lobby2)
		if err != nil {
			t.Fatal(err)
		}
		runID2 := entry2.Command.RunID
		f2.stage(t, runID2, func(r *adventure.NormalRun) {
			r.Round, r.EncounterFloor, r.EncounterStageID = 1, 1, r.Stage.ID
			act := r.Actor(a2.ID)
			act.Gear = &corebattle.BattleGearStats{AccessoryID: "item-105"}
			act.ItemDefinitionIDs = []string{"item-105"}
			r.LastActions[a2.ID] = f2.clock.Now()
		})
		f2.clock.add(3 * time.Second)
		before2 := readStockRoom(t, f2.normalFixture, runID2)
		cmd2 := runhost.Command{
			PlayerID: a2.PlayerID, ActorID: a2.ID, RunID: runID2,
			ID: id.New(), Version: before2.Version, Action: "exit",
		}
		receipt2 := replayReceipt(t, f2.normalFixture, cmd2)
		if receipt2.Disposition != "exit" {
			t.Fatalf("unexpected receipt: %+v", receipt2)
		}
		gotA2, err := f2.chars.FindByID(t.Context(), a2.ID)
		if err != nil {
			t.Fatal(err)
		}
		if gotA2.Level != 2 || gotA2.Experience != 20 {
			t.Fatalf("try mode item-105 exit = lv:%d exp:%d, want lv:2 exp:20", gotA2.Level, gotA2.Experience)
		}
	})

	t.Run("living exit felled by tail poison keeps living HP snapshot and non-defeat history", func(t *testing.T) {
		f := newReplayFixture(t, 2)
		f.cfg.RNG = &midRNG{}
		f.restart(t)
		a := f.actors[0]
		a.Stats.HP, a.Stats.MaxHP = 100, 100
		if err := f.chars.Update(t.Context(), a); err != nil {
			t.Fatal(err)
		}
		f.actors[0] = a

		_, lobby := f.waitingParty(t, adventure.CrawlModeNormal)
		entry, err := f.svc.EnterParty(t.Context(), a.PlayerID, a.ID, lobby)
		if err != nil {
			t.Fatal(err)
		}
		runID := entry.Command.RunID
		f.stage(t, runID, func(r *adventure.NormalRun) {
			r.Round, r.EncounterFloor, r.EncounterStageID = 1, 1, r.Stage.ID
			act := r.Actor(a.ID)
			act.HP, act.MaxHP, act.Status = 10, 100, corebattle.StatusPoison
			r.LastActions[a.ID] = f.clock.Now()
		})
		f.clock.add(3 * time.Second)
		before := readStockRoom(t, f.normalFixture, runID)
		cmd := runhost.Command{
			PlayerID: a.PlayerID, ActorID: a.ID, RunID: runID,
			ID: id.New(), Version: before.Version, Action: "exit",
		}
		receipt := replayReceipt(t, f.normalFixture, cmd)
		if receipt.Disposition != "exit" {
			t.Fatalf("unexpected receipt: %+v", receipt)
		}
		gotA, err := f.chars.FindByID(t.Context(), a.ID)
		if err != nil {
			t.Fatal(err)
		}
		if gotA.Stats.HP != 10 {
			t.Fatalf("character HP = %d, want 10 (pre-tail snapshot)", gotA.Stats.HP)
		}
		var persisted, cleared int
		if err := f.db.QueryRowContext(t.Context(), `
			SELECT COUNT(*), COALESCE(SUM(CASE WHEN is_cleared THEN 1 ELSE 0 END), 0)
			FROM adventures WHERE character_id = ? AND resolved = TRUE
		`, a.ID).Scan(&persisted, &cleared); err != nil || persisted != 1 || cleared != 0 {
			t.Fatalf("persisted=%d cleared=%d err=%v, want 1 row and 0 clears", persisted, cleared, err)
		}
		counts, err := f.history.GetStageClearCounts(t.Context(), a.ID)
		if err != nil || len(counts) != 0 {
			t.Fatalf("clear counts = %+v err=%v, want empty", counts, err)
		}
	})
}
