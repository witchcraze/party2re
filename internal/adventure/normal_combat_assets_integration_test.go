package adventure_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/core/progression"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/runhost"
)

// assetRunCombat serves Command with the requester's asset session (economy
// runner, helper requests and the requester depot).
func assetRunCombat(t *testing.T, count int) (*normalFixture, *storedDepots) {
	t.Helper()
	f := newNormalFixture(t, count)
	f.cfg.RNG = &midRNG{}
	depots := withAssetSession(t, f)
	f.restart(t)
	return f, depots
}

// withAssetSession configures the production asset session, as cmd/party2 does.
func withAssetSession(t *testing.T, f *normalFixture) *storedDepots {
	t.Helper()
	runner, err := economy.NewService(f.chars, f.invs, economy.WithTransactionProvider(database.NewTransactionProvider(f.db)))
	if err != nil {
		t.Fatal(err)
	}
	depots := &storedDepots{DepotRepository: f.depots}
	f.cfg.JobAssetRunner, f.cfg.JobAssetDepots = runner, depots
	f.cfg.JobAssetEquipment = f.equips
	f.cfg.JobAssetHelpers = func(context.Context) ([]int, error) { return []int{}, nil }
	return depots
}

// assertUnchanged checks that a rejected command left run, hands, depot and
// receipt untouched.
func assertUnchanged(t *testing.T, f *normalFixture, depots *storedDepots, cmd runhost.Command, run *adventure.NormalRun, held, stored []item.Instance) {
	t.Helper()
	if got := readStockRoom(t, f, cmd.RunID); !reflect.DeepEqual(got, run) {
		t.Fatalf("%s changed the run", cmd.ID)
	}
	if got := heldItems(t, f, 0); !reflect.DeepEqual(got, held) {
		t.Fatalf("%s changed the hand: %+v", cmd.ID, got)
	}
	if got := depotItems(t, depots, cmd.ActorID); (len(got) != 0 || len(stored) != 0) && !reflect.DeepEqual(got, stored) {
		t.Fatalf("%s changed the depot: %+v", cmd.ID, got)
	}
	if got, err := f.svc.GetRunReceipt(t.Context(), cmd); err != nil || got != nil {
		t.Fatalf("%s stored receipt: %+v %v", cmd.ID, got, err)
	}
}

func TestRunCombatHeldToolConsumesOnceAndRejectsAtomically(t *testing.T) {
	f, depots := assetRunCombat(t, 1)
	// Weapon and armor rows beside the hand do not hide it.
	grantHeldTo(t, f, 0, "weapon-01")
	grantHeldTo(t, f, 0, "armor-01")
	grantHeldTo(t, f, 0, "item-001")
	cmd := combatRoom(t, f, f.actors[0], func(r *adventure.NormalRun) {
		runActorByID(r, f.actors[0].ID).HP = 100
		r.LastActions[f.actors[0].ID] = f.clock.Now().Add(time.Hour)
	}, runEnemy("foe", 900))
	held := heldItems(t, f, 0)
	before := readStockRoom(t, f, cmd.RunID)
	early := combatCommand(cmd, "herb-early", "tool", "", "")
	if _, err := f.svc.Command(t.Context(), early); !errors.Is(err, runhost.ErrCooldown) {
		t.Fatalf("early tool: %v", err)
	}
	assertUnchanged(t, f, depots, early, before, held, nil)

	f.clock.add(2 * time.Hour)
	herb := combatCommand(cmd, "herb", "tool", "", "")
	receipt, err := f.svc.Command(t.Context(), herb)
	if err != nil {
		t.Fatal(err)
	}
	r := readStockRoom(t, f, cmd.RunID)
	a := runActorByID(r, cmd.ActorID)
	gear := slices.DeleteFunc(slices.Clone(held), func(i item.Instance) bool { return i.DefinitionID == "item-001" })
	if a.HP <= 100 || a.HeldToolID == nil || *a.HeldToolID != "" || !reflect.DeepEqual(heldItems(t, f, 0), gear) {
		t.Fatalf("herb not applied and consumed: hp=%d held=%v items=%+v", a.HP, a.HeldToolID, heldItems(t, f, 0))
	}
	f.restart(t)
	if again, err := f.svc.Command(t.Context(), herb); err != nil || !reflect.DeepEqual(again, receipt) {
		t.Fatalf("replay: %+v %v", again, err)
	}
	if !reflect.DeepEqual(readStockRoom(t, f, cmd.RunID), r) {
		t.Fatal("replay re-executed the tool")
	}
}

func TestRunCombatEnhancedItem87NoticeSkipsReadyNPC(t *testing.T) {
	f, _ := assetRunCombat(t, 1)
	grantHeldTo(t, f, 0, "item-087")
	foe := runEnemy("ready-foe", 900)
	foe.Name, foe.Temporary = "87", corebattle.TemporaryDefense
	cmd := combatRoom(t, f, f.actors[0], func(r *adventure.NormalRun) {
		a := r.Actor(f.actors[0].ID)
		a.Jobs.JobID, a.Jobs.SP = "job-78", 250
		r.Battle.Fields.AntiTurns = 3
		r.Battle.SkillBans = map[string]int{"job-79-entry-2": 2}
	}, foe)
	if before := readStockRoom(t, f, cmd.RunID); before.NextNPC(f.clock.Now()) != foe.ID {
		t.Fatal("fixture needs a ready NPC")
	}

	f.send(t, cmd.RunID, 0, "job-78-entry-0", "")
	after := readStockRoom(t, f, cmd.RunID)
	if target := after.Actor(foe.ID); target == nil || target.Temporary != "" || len(heldItems(t, f, 0)) != 0 || after.Battle.Fields.AntiTurns != 2 {
		t.Fatal("enhanced tool did not reset, consume, or reach the early tail")
	}
	if !after.LastActions[foe.ID].IsZero() || after.Battle.SkillBans["job-79-entry-2"] != 2 {
		t.Error("time notice allowed the late tail or the NPC response")
	}
	if row := after.Log[len(after.Log)-1]; !slices.ContainsFunc(row.Narration, func(n runhost.LoggedNarration) bool {
		return n.Kind == corebattle.NarrateTimeFlowed
	}) {
		t.Error("time notice missing from the NPC row")
	}
}

func TestRunCombatHeldJobRecall(t *testing.T) {
	f, depots := assetRunCombat(t, 1)
	grantHeldTo(t, f, 0, "item-168")
	cmd := combatRoom(t, f, f.actors[0], func(r *adventure.NormalRun) {
		a := runActorByID(r, f.actors[0].ID)
		a.JobHistory = map[string]*int{"job-03": new(17)}
		a.Status = corebattle.StatusDofuu
		r.LastActions[a.ID] = f.clock.Now().Add(10 * time.Second)
	}, runEnemy("foe", 900))
	held := heldItems(t, f, 0)
	before := readStockRoom(t, f, cmd.RunID)
	early := combatCommand(cmd, "recall-early", "tool", "", "")
	if _, err := f.svc.Command(t.Context(), early); !errors.Is(err, runhost.ErrCooldown) {
		t.Fatalf("early recall: %v", err)
	}
	assertUnchanged(t, f, depots, early, before, held, nil)
	f.clock.add(time.Minute)

	obs, err := f.svc.ObserveRun(t.Context(), cmd.PlayerID, cmd.ActorID)
	if err != nil || obs == nil {
		t.Fatalf("observe recall: %+v, %v", obs, err)
	}
	i := slices.IndexFunc(obs.Choices, func(c runhost.OperationChoice) bool { return c.Action == "tool" })
	if i < 0 || !obs.Choices[i].Submittable || !obs.Choices[i].NoTarget || !slices.Equal(obs.Choices[i].Inputs, []runhost.InputChoice{{Value: "job-03", Name: "騎士"}}) {
		t.Fatalf("recall choices: %+v", obs.Choices)
	}

	blocked, err := f.svc.Command(t.Context(), combatCommand(cmd, "recall-blocked", "tool", "", ""))
	if err != nil {
		t.Fatalf("incapacitated turn: %v", err)
	}
	cmd.Version = blocked.Version
	before = readStockRoom(t, f, cmd.RunID)
	if a := runActorByID(before, cmd.ActorID); a.Status == corebattle.StatusDofuu || !reflect.DeepEqual(heldItems(t, f, 0), held) {
		t.Fatalf("movement seal did not clear with the item retained: %q", a.Status)
	}
	f.clock.add(time.Minute)
	for _, input := range []string{"", "存在しない職業"} {
		invalid := combatCommand(cmd, "recall-invalid-"+input, "tool", "", input)
		_, err := f.svc.Command(t.Context(), invalid)
		var selection *runhost.JobRecallSelectionError
		if !errors.As(err, &selection) || !slices.Equal(selection.RecordedJobs, []string{"騎士"}) {
			t.Fatalf("input %q: %+v, %v", input, selection, err)
		}
		assertUnchanged(t, f, depots, invalid, before, held, nil)
	}

	valid := combatCommand(cmd, "recall-knight", "tool", "", "騎士")
	if _, err := f.svc.Command(t.Context(), valid); err != nil {
		t.Fatal(err)
	}
	a := runActorByID(readStockRoom(t, f, cmd.RunID), cmd.ActorID)
	if a.Jobs.OldJobID != "job-03" || a.Jobs.OldSP != 17 || len(heldItems(t, f, 0)) != 0 {
		t.Fatalf("recall did not update the previous job and consume the tool: %+v", a.Jobs)
	}
}

func TestRunCombatHeldAccessoryClearsCombatIdentity(t *testing.T) {
	f, _ := assetRunCombat(t, 1)
	rows := seedGear(t, f, f.actors[0].ID, "item-012")
	cmd := combatRoom(t, f, f.actors[0], nil, runEnemy("foe", 900))
	before := runActorByID(readStockRoom(t, f, cmd.RunID), cmd.ActorID)
	if before.HeldToolID == nil || *before.HeldToolID != "item-012" ||
		before.Gear == nil || before.Gear.AccessoryID != "item-012" ||
		!slices.Contains(before.ItemDefinitionIDs, "item-012") {
		t.Fatalf("equipped ring missing from run entry: %+v gear=%+v", before, before.Gear)
	}

	if _, err := f.svc.Command(t.Context(), combatCommand(cmd, "ring", "tool", "", "")); err != nil {
		t.Fatal(err)
	}
	f.restart(t)
	a := runActorByID(readStockRoom(t, f, cmd.RunID), cmd.ActorID)
	if a.HeldToolID == nil || *a.HeldToolID != "" || a.Gear == nil || a.Gear.AccessoryID != "" ||
		slices.Contains(a.ItemDefinitionIDs, "item-012") {
		t.Fatalf("consumed ring remains in combat identity: %+v gear=%+v", a, a.Gear)
	}
	if a.Gear.WeaponID != before.Gear.WeaponID || a.Gear.ArmorID != before.Gear.ArmorID ||
		!slices.Contains(a.ItemDefinitionIDs, "weapon-01") || !slices.Contains(a.ItemDefinitionIDs, "armor-01") {
		t.Fatalf("consumption changed weapon or armor: %+v gear=%+v", a, a.Gear)
	}
	if got := heldItems(t, f, 0); len(got) != 2 || !slices.Contains(got, rows["weapon-01"]) || !slices.Contains(got, rows["armor-01"]) {
		t.Fatalf("consumption changed other inventory rows: %+v", got)
	}
}

func TestRunCombatAssetSessionPersistsTailGrowth(t *testing.T) {
	f, _ := assetRunCombat(t, 1)
	actor := f.actors[0]
	threshold, err := progression.ExperienceForNextLevel(actor.Level)
	if err != nil {
		t.Fatal(err)
	}
	actor.Experience = threshold
	cmd := combatRoom(t, f, actor, nil, runEnemy("foe", 900))
	if _, err := f.svc.Command(t.Context(), combatCommand(cmd, "grow", "defend", "", "")); err != nil {
		t.Fatal(err)
	}
	got, err := f.chars.FindByID(t.Context(), cmd.ActorID)
	if err != nil || got.Level != actor.Level+1 || got.SP <= actor.SP {
		t.Fatalf("tail growth was not persisted: level=%d SP=%d err=%v", got.Level, got.SP, err)
	}
}

func TestRunCombatNPCPurchaseUsesRequesterAssets(t *testing.T) {
	f, depots := assetRunCombat(t, 1)
	rng := f.cfg.RNG.(*midRNG)
	grantHeldTo(t, f, 0, "item-001")
	requester := f.actors[0]
	requester.Money = 300
	npc := runEnemy("shopper", 900)
	npc.Jobs.JobID, npc.Jobs.SP = "job-78", 1
	// A .5 draw selects job78's only eligible entry after the normal attack,
	// then item14 (price 100, enhanced purchase cost 250).
	cmd := combatCommand(combatRoom(t, f, requester, nil, npc), "npc-purchase", "defend", "", "")
	before := readStockRoom(t, f, cmd.RunID)
	held := heldItems(t, f, 0)

	f.store.failWrite.Store(true)
	if _, err := f.svc.Command(t.Context(), cmd); err == nil || err.Error() != "receipt write failure" {
		t.Fatalf("expected failure after the NPC response at receipt write, got %v", err)
	}
	assertUnchanged(t, f, depots, cmd, before, held, nil)
	assertAssets(t, f, cmd.ActorID, 300, 1)

	f.store.failWrite.Store(false)
	receipt, err := f.svc.Command(t.Context(), cmd)
	if err != nil {
		t.Fatal(err)
	}
	after := readStockRoom(t, f, cmd.RunID)
	if buyer := runActorByID(after, npc.ID); buyer == nil || buyer.HeldToolID == nil || *buyer.HeldToolID != "item-014" {
		t.Fatalf("NPC did not buy the tool: %+v", buyer)
	}
	assertAssets(t, f, cmd.ActorID, 50, 1)
	if got := heldItems(t, f, 0); !reflect.DeepEqual(got, held) {
		t.Fatalf("NPC purchase changed the requester's hand: %+v", got)
	}

	f.restart(t)
	draws := rng.calls.Load()
	if again, err := f.svc.Command(t.Context(), cmd); err != nil || !reflect.DeepEqual(again, receipt) || rng.calls.Load() != draws {
		t.Fatalf("NPC purchase replay: receipt=%+v draws=%d err=%v", again, rng.calls.Load()-draws, err)
	}
	assertAssets(t, f, cmd.ActorID, 50, 1)
}

func TestRunCombatNPCBookSearchInLibrary(t *testing.T) {
	f, depots := assetRunCombat(t, 1)
	f.cfg.RNG = &stockRunRNG{}
	f.restart(t)
	requester := f.actors[0]
	npc := runEnemy("librarian", 900)
	npc.Jobs.JobID, npc.Jobs.SP = "job-86", 5
	npc.MP, npc.MaxMP = 20, 20
	cmd := combatRoom(t, f, requester, nil, npc)
	rows := seedDepot(t, depots, requester.ID, "item-169")

	// From [attack, book search, library], the first draw selects library.
	first := combatCommand(cmd, "create-library", "defend", "", "")
	created, err := f.svc.Command(t.Context(), first)
	if err != nil {
		t.Fatal(err)
	}
	r := readStockRoom(t, f, cmd.RunID)
	if foe := runActorByID(r, npc.ID); foe == nil || r.Battle.Fields.Current() != "library" || foe.MP != 10 {
		t.Fatalf("NPC did not create the library: field=%s NPC=%+v", r.Battle.Fields.Current(), foe)
	}

	f.cfg.RNG = &midRNG{}
	f.restart(t)
	f.clock.add(time.Duration(r.Admission.Speed) * time.Second)
	cmd.Version = created.Version
	// The middle draw selects book search. The response has no book selector.
	second := combatCommand(cmd, "npc-book-search", "attack", npc.ID, "")
	receipt, err := f.svc.Command(t.Context(), second)
	if err != nil {
		t.Fatal(err)
	}
	r = readStockRoom(t, f, cmd.RunID)
	foe := runActorByID(r, npc.ID)
	if foe == nil || receipt.Version != cmd.Version+1 || foe.HP >= npc.HP || foe.MP != 7 || foe.HeldToolID == nil || *foe.HeldToolID != "" {
		t.Fatalf("expected a committed attack and a 3 MP response with no withdrawal: receipt=%+v NPC=%+v", receipt, foe)
	}
	if got := depotItems(t, depots, requester.ID); !reflect.DeepEqual(got, rows) || len(heldItems(t, f, 0)) != 0 {
		t.Fatalf("NPC search moved a durable item: depot=%+v hand=%+v", got, heldItems(t, f, 0))
	}
}

// Job86.3 (_skill.cgi:6842–6856) withdraws a book, writes the default ban of 2
// (10831–10839) and sets `$npc_turn_skip`, so the eligible tail that would tick
// the ban and the NPC response are both skipped (_battle.cgi:938,1137–1150).
func TestRunCombatBookReleaseBansTwiceAndSuppressesTail(t *testing.T) {
	f, depots := assetRunCombat(t, 1)
	grantHeldTo(t, f, 0, "item-169")
	actor := f.actors[0].ID
	cmd := combatRoom(t, f, f.actors[0], func(r *adventure.NormalRun) {
		a := runActorByID(r, actor)
		a.Jobs, a.MP, a.MaxMP = corebattle.BattleJobs{JobID: "job-86", SP: 100}, 200, 200
	}, runEnemy("foe", 900))
	rows := seedDepot(t, depots, actor, "item-170")
	foeTime := readStockRoom(t, f, cmd.RunID).LastActions["foe"]
	release := combatCommand(cmd, "release", "job-86-entry-3", "item-170", "")
	if _, err := f.svc.Command(t.Context(), release); err != nil {
		t.Fatal(err)
	}
	f.restart(t)
	r := readStockRoom(t, f, cmd.RunID)
	if r.Battle.SkillBans["job-86-entry-3"] != 2 || !r.LastActions["foe"].Equal(foeTime) {
		t.Fatalf("ban=%d foe=%v want 2 and no response", r.Battle.SkillBans["job-86-entry-3"], r.LastActions["foe"])
	}
	if got := heldItems(t, f, 0); len(got) != 1 || got[0] != rows[0] || *runActorByID(r, actor).HeldToolID != "item-170" {
		t.Fatalf("withdrawn book not held: %+v", got)
	}
	if got := depotItems(t, depots, actor); len(got) != 1 || got[0].DefinitionID != "item-169" {
		t.Fatalf("previous book not stored: %+v", got)
	}

	f.clock.add(time.Hour)
	cmd.Version = r.Version
	banned := combatCommand(cmd, "release-again", "job-86-entry-3", "item-169", "")
	if _, err := f.svc.Command(t.Context(), banned); !errors.Is(err, runhost.ErrUnavailable) {
		t.Fatalf("banned release: %v", err)
	}
	assertUnchanged(t, f, depots, banned, r, heldItems(t, f, 0), depotItems(t, depots, actor))
	if _, err := f.svc.Command(t.Context(), combatCommand(cmd, "strike", "attack", "foe", "")); err != nil {
		t.Fatal(err)
	}
	if got := readStockRoom(t, f, cmd.RunID).Battle.SkillBans["job-86-entry-3"]; got != 1 {
		t.Fatalf("eligible tail ban = %d, want 1", got)
	}
}

// A missing book is the source's selection message: nothing but the receipt
// commits, and the actor's interval is not spent (_skill.cgi:10489–10535).
func TestRunCombatBookSelectionErrorCommitsNothing(t *testing.T) {
	f, depots := assetRunCombat(t, 1)
	grantHeldTo(t, f, 0, "item-169")
	actor := f.actors[0].ID
	cmd := combatRoom(t, f, f.actors[0], func(r *adventure.NormalRun) {
		a := runActorByID(r, actor)
		a.Jobs, a.MP, a.MaxMP = corebattle.BattleJobs{JobID: "job-86", SP: 100}, 200, 200
	}, runEnemy("foe", 900))
	rows := seedDepot(t, depots, actor, "item-001", "item-171")
	before := readStockRoom(t, f, cmd.RunID)
	held := heldItems(t, f, 0)
	for _, id := range []string{"job-86-entry-0", "job-86-entry-3"} {
		if c := observedChoice(t, f, cmd, id); !c.Submittable || len(c.StoredTools) != 1 || c.StoredTools[0].ID != "item-171" || c.StoredTools[0].Inputs != nil {
			t.Fatalf("%s lists other than the stored book: %+v", id, c)
		}
	}
	if _, err := f.svc.Command(t.Context(), combatCommand(cmd, "missing", "job-86-entry-0", "item-170", "")); err != nil {
		t.Fatal(err)
	}
	r := readStockRoom(t, f, cmd.RunID)
	a, was := runActorByID(r, actor), runActorByID(before, actor)
	if a.MP != was.MP || !r.LastActions[actor].Equal(before.LastActions[actor]) || !reflect.DeepEqual(r.Battle, before.Battle) {
		t.Fatalf("selection error changed combat: mp=%d last=%v", a.MP, r.LastActions[actor])
	}
	if !reflect.DeepEqual(heldItems(t, f, 0), held) || !reflect.DeepEqual(depotItems(t, depots, actor), rows) {
		t.Fatal("selection error moved assets")
	}
}

func observedChoice(t *testing.T, f *normalFixture, cmd runhost.Command, action string) runhost.OperationChoice {
	t.Helper()
	obs, err := f.svc.ObserveRun(t.Context(), cmd.PlayerID, cmd.ActorID)
	if err != nil || obs == nil {
		t.Fatalf("observe: %+v, %v", obs, err)
	}
	i := slices.IndexFunc(obs.Choices, func(c runhost.OperationChoice) bool { return c.Action == action })
	if i < 0 {
		t.Fatalf("%s is not listed: %+v", action, obs.Choices)
	}
	return obs.Choices[i]
}

// Every travel destination listed for a held or stored tool is one its command takes.
func TestRunCombatListsTravelDestinations(t *testing.T) {
	floors := func(c []runhost.InputChoice) bool { return len(c) == 10 && c[0].Value == "1" && c[9].Value == "10" }
	stages := func(c []runhost.InputChoice) bool {
		return len(c) == 2 && c[0].Value == "stage-23" && c[1].Value == "stage-25" && c[0].Name != "" && c[1].Name != ""
	}
	for tool, listed := range map[string]func([]runhost.InputChoice) bool{"item-150": floors, "item-184": stages} {
		t.Run(tool, func(t *testing.T) {
			f, _ := assetRunCombat(t, 1)
			grantHeldTo(t, f, 0, tool)
			cmd := combatRoom(t, f, f.actors[0], nil)
			c := observedChoice(t, f, cmd, "tool")
			if !c.Submittable || !c.NoTarget || !listed(c.Inputs) {
				t.Fatalf("held: %+v", c)
			}
			if _, err := f.svc.Command(t.Context(), combatCommand(cmd, "held", "tool", "", c.Inputs[0].Value)); err != nil {
				t.Fatal(err)
			}
			if len(heldItems(t, f, 0)) != 0 {
				t.Fatal("the held tool did not travel")
			}

			f, depots := assetRunCombat(t, 1)
			actor := f.actors[0].ID
			foe := runEnemy("foe", 900)
			foe.EncounterIdentity = "foe" // A warp replaces only an enemy with an identity.
			cmd = combatRoom(t, f, f.actors[0], func(r *adventure.NormalRun) {
				a := runActorByID(r, actor)
				a.Jobs, a.MP = corebattle.BattleJobs{JobID: "job-50", SP: 200}, 50
				a.ItemDefinitionIDs = append(a.ItemDefinitionIDs, "item-158")
			}, foe)
			seedDepot(t, depots, actor, tool)
			c = observedChoice(t, f, cmd, storedAction)
			if !c.Submittable || len(c.StoredTools) != 1 || c.StoredTools[0].ID != tool || !listed(c.StoredTools[0].Inputs) {
				t.Fatalf("stored: %+v", c)
			}
			if _, err := f.svc.Command(t.Context(), combatCommand(cmd, "stored", storedAction, tool, c.StoredTools[0].Inputs[0].Value)); err != nil {
				t.Fatal(err)
			}
			if len(depotItems(t, depots, actor)) != 0 {
				t.Fatal("the stored tool did not travel")
			}
		})
	}
}

// Job50 consumes a stored category-1 tool through its catalog child; a travel
// tool whose validation fails keeps the row and commits only the history.
func TestRunCombatStoredToolConsumesAndTravelSelectionKeepsHistory(t *testing.T) {
	f, depots := assetRunCombat(t, 1)
	rng := f.cfg.RNG.(*midRNG)
	actor := f.actors[0].ID
	cmd := combatRoom(t, f, f.actors[0], func(r *adventure.NormalRun) {
		a := runActorByID(r, actor)
		a.Jobs, a.MP, a.HP = corebattle.BattleJobs{JobID: "job-50", SP: 200}, 50, 100
		a.ItemDefinitionIDs = append(a.ItemDefinitionIDs, "item-158")
	}, runEnemy("foe", 900))
	rows := seedDepot(t, depots, actor, "item-001", "item-001", "item-071", "item-085")
	checkTools := func(want ...string) {
		t.Helper()
		obs, err := f.svc.ObserveRun(t.Context(), cmd.PlayerID, actor)
		if err != nil || obs == nil {
			t.Fatalf("observe: %+v, %v", obs, err)
		}
		i := slices.IndexFunc(obs.Choices, func(c runhost.OperationChoice) bool { return c.Action == storedAction })
		if i < 0 || !obs.Choices[i].Submittable || len(obs.Choices[i].StoredTools) != len(want) {
			t.Fatalf("want tools %v, choices: %+v", want, obs.Choices)
		}
		for n, tool := range obs.Choices[i].StoredTools {
			// Only the herb asks for a recipient; item-071 has one destination.
			recipient := slices.ContainsFunc(tool.Inputs, func(c runhost.InputChoice) bool { return c.Value == actor })
			if tool.ID != want[n] || recipient != (tool.ID == "item-001") || !recipient && len(tool.Inputs) != 0 {
				t.Fatalf("want tools %v, got %+v", want, obs.Choices[i].StoredTools)
			}
		}
	}
	checkTools("item-001", "item-071")
	before := readStockRoom(t, f, cmd.RunID)
	color := runActorByID(before, actor).TeamID
	draws := rng.calls.Load()
	unbound := combatCommand(cmd, "unbound-tool", "job-50-entry-7", "item-085", "")
	if _, err := f.svc.Command(t.Context(), unbound); !errors.Is(err, corebattle.ErrUnsupportedEffect) {
		t.Fatalf("unregistered stored tool: %v", err)
	}
	assertUnchanged(t, f, depots, unbound, before, nil, rows)
	if rng.calls.Load() != draws+1 { // The weapon seal table draws once when the request loads.
		t.Fatal("unregistered stored tool consumed an effect draw")
	}
	if _, err := f.svc.Command(t.Context(), combatCommand(cmd, "stored-herb", "job-50-entry-7", "item-001", actor)); err != nil {
		t.Fatal(err)
	}
	r := readStockRoom(t, f, cmd.RunID)
	if got := depotItems(t, depots, actor); !reflect.DeepEqual(got, rows[1:]) || runActorByID(r, actor).HP <= 100 || !r.Battle.StoredToolHistory[color]["item-001"] {
		t.Fatalf("stored herb: depot=%+v hp=%d history=%v", got, runActorByID(r, actor).HP, r.Battle.StoredToolHistory)
	}

	f.clock.add(time.Hour)
	cmd.Version = r.Version
	// Item071 requires the matching gear; its validation error is a selection message.
	checkTools("item-071")
	if _, err := f.svc.Command(t.Context(), combatCommand(cmd, "stored-travel", "job-50-entry-7", "item-071", "")); err != nil {
		t.Fatal(err)
	}
	after := readStockRoom(t, f, cmd.RunID)
	if after.Round != r.Round || after.Stage.ID != r.Stage.ID || !after.Battle.StoredToolHistory[color]["item-071"] || runActorByID(after, actor).MP != runActorByID(r, actor).MP {
		t.Fatalf("selection error: floor=%d stage=%s history=%v", after.Round, after.Stage.ID, after.Battle.StoredToolHistory)
	}
	if got := depotItems(t, depots, actor); !reflect.DeepEqual(got, rows[1:]) {
		t.Fatalf("selection error moved the row: %+v", got)
	}
}

func TestRunCombatStoredJobRecall(t *testing.T) {
	setupRoom := func(t *testing.T) (*normalFixture, *storedDepots, runhost.Command, string, []item.Instance) {
		t.Helper()
		f, depots := assetRunCombat(t, 1)
		actor := f.actors[0].ID
		cmd := combatRoom(t, f, f.actors[0], func(r *adventure.NormalRun) {
			a := runActorByID(r, actor)
			a.Jobs, a.MP = corebattle.BattleJobs{JobID: "job-50", SP: 200, OldJobID: "job-01", OldSP: 5}, 50
			a.ItemDefinitionIDs = append(a.ItemDefinitionIDs, "item-158")
			a.JobHistory = map[string]*int{"job-01": new(5), "job-03": new(17)}
		}, runEnemy("foe", 900))
		rows := seedDepot(t, depots, actor, "item-168", "item-168")
		return f, depots, cmd, actor, rows
	}

	// Invalid/blank selection keeps the depot row, starts no turn, and saves the
	// team/item history across reload so a second use of item-168 in the room fails.
	f, depots, cmd, actor, rows := setupRoom(t)
	before := readStockRoom(t, f, cmd.RunID)
	color := runActorByID(before, actor).TeamID
	if tools := observedChoice(t, f, cmd, storedAction).StoredTools; len(tools) != 1 || !slices.Equal(tools[0].Inputs, []runhost.InputChoice{{Value: "job-03", Name: "騎士"}}) {
		t.Fatalf("stored recall jobs: %+v", tools)
	}
	for _, input := range []string{"", "存在しない職業", "戦士"} {
		invalid := combatCommand(cmd, "stored-recall-invalid-"+input, "job-50-entry-7", "item-168", input)
		invalid.Version = readStockRoom(t, f, cmd.RunID).Version
		receipt, err := f.svc.Command(t.Context(), invalid)
		if err != nil {
			t.Fatalf("input %q: %v", input, err)
		}
		after := readStockRoom(t, f, cmd.RunID)
		if !after.LastActions[actor].Equal(before.LastActions[actor]) ||
			len(after.Log) != len(before.Log) ||
			runActorByID(after, actor).Jobs != runActorByID(before, actor).Jobs ||
			runActorByID(after, actor).MP != runActorByID(before, actor).MP ||
			!after.Battle.StoredToolHistory[color]["item-168"] {
			t.Fatalf("input %q mutated turn or missed history: jobs=%+v mp=%d history=%v", input, runActorByID(after, actor).Jobs, runActorByID(after, actor).MP, after.Battle.StoredToolHistory)
		}
		if !reflect.DeepEqual(depotItems(t, depots, actor), rows) {
			t.Fatalf("input %q moved depot rows: %+v", input, depotItems(t, depots, actor))
		}
		cmd.Version = receipt.Version
	}
	f.restart(t)
	retryValid := combatCommand(cmd, "stored-recall-after-history", "job-50-entry-7", "item-168", "騎士")
	if _, err := f.svc.Command(t.Context(), retryValid); err != nil {
		t.Fatalf("repeat item-168 after history: %v", err)
	}
	reloaded := readStockRoom(t, f, cmd.RunID)
	if runActorByID(reloaded, actor).Jobs.OldJobID != "job-01" || !reflect.DeepEqual(depotItems(t, depots, actor), rows) {
		t.Fatalf("history did not block second stored item-168: jobs=%+v depot=%+v", runActorByID(reloaded, actor).Jobs, depotItems(t, depots, actor))
	}

	// Both display name and typed job ID recall the recorded job and SP and consume one row.
	for _, input := range []string{"騎士", "job-03"} {
		f, depots, cmd, actor, rows := setupRoom(t)
		if _, err := f.svc.Command(t.Context(), combatCommand(cmd, "stored-recall-"+input, "job-50-entry-7", "item-168", input)); err != nil {
			t.Fatalf("valid %q: %v", input, err)
		}
		f.restart(t)
		after := readStockRoom(t, f, cmd.RunID)
		a := runActorByID(after, actor)
		if a.Jobs.OldJobID != "job-03" || a.Jobs.OldSP != 17 || !reflect.DeepEqual(depotItems(t, depots, actor), rows[1:]) {
			t.Fatalf("valid %q: jobs=%+v depot=%+v", input, a.Jobs, depotItems(t, depots, actor))
		}
	}
}

// An ambiguous hand gates job78's enhanced tool before costs or draws.
func TestRunCombatUnknownHandGatesEnhancedTool(t *testing.T) {
	f, depots := assetRunCombat(t, 1)
	actor := f.actors[0].ID
	seedStackedToolHand(t, f, actor)
	cmd := combatRoom(t, f, f.actors[0], func(r *adventure.NormalRun) {
		a := runActorByID(r, actor)
		a.Jobs, a.MP = corebattle.BattleJobs{JobID: "job-78", SP: 200}, 50
	}, runEnemy("foe", 900))
	before := readStockRoom(t, f, cmd.RunID)
	rng := f.cfg.RNG.(*midRNG)
	// Baseline: the per-request seal table draws before any parsing.
	calls := rng.calls.Load()
	if _, err := f.svc.Command(t.Context(), combatCommand(cmd, "nobody", "attack", "nobody", "")); !errors.Is(err, runhost.ErrConflict) {
		t.Fatal(err)
	}
	baseline := rng.calls.Load() - calls
	enhanced := combatCommand(cmd, "enhanced", "job-78-entry-0", "", "")
	calls = rng.calls.Load()
	if _, err := f.svc.Command(t.Context(), enhanced); err == nil {
		t.Fatal("unknown hand admitted")
	}
	assertUnchanged(t, f, depots, enhanced, before, heldItems(t, f, 0), nil)
	if rng.calls.Load()-calls != baseline {
		t.Fatal("gated entry drew")
	}
}

func seedStackedToolHand(t *testing.T, f *normalFixture, actor string) {
	t.Helper()
	stack, err := item.NewInstance("item-001", 2)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.invs.Save(t.Context(), coreinventory.Inventory{CharacterID: actor, Items: []item.Instance{stack}}); err != nil {
		t.Fatal(err)
	}
}

// A held coordinate tool assigns the floor, keeps the encounter, consumes the
// hand and lets an old enemy respond (_battle.cgi:761–1178).
func TestRunCombatHeldTravelKeepsEncounterAndResponds(t *testing.T) {
	f, depots := assetRunCombat(t, 1)
	grantHeldTo(t, f, 0, "item-083")
	cmd := combatRoom(t, f, f.actors[0], nil, runEnemy("foe", 900))
	if _, err := f.svc.Command(t.Context(), combatCommand(cmd, "assign", "tool", "", "")); err != nil {
		t.Fatal(err)
	}
	r := readStockRoom(t, f, cmd.RunID)
	if r.Round != 2 || !reflect.DeepEqual(r.Enemies, []string{"foe"}) || !r.LastActions["foe"].Equal(f.clock.Now()) || len(heldItems(t, f, 0)) != 0 {
		t.Fatalf("travel: floor=%d enemies=%v foe=%v items=%+v", r.Round, r.Enemies, r.LastActions["foe"], heldItems(t, f, 0))
	}
	if len(depotItems(t, depots, cmd.ActorID)) != 0 {
		t.Fatal("held travel touched the depot")
	}
	// dougu names the tool before the tool's own text.
	row := r.Log[slices.IndexFunc(r.Log, func(row runhost.LogRow) bool { return row.Operation != nil })]
	if n := row.Narration; len(n) < 2 || n[0].Kind != corebattle.NarrateToolUsed || n[0].Item != "帰還の翼" || n[1].Kind != corebattle.NarrateWingThrown {
		t.Fatalf("held travel text: %+v", n)
	}
}

// Job86.5 uses the held book on two scoped participants, then returns it (_skill.cgi:6868–6897).
func TestRunCombatBookDoubleUseTargetsBothParticipants(t *testing.T) {
	f, depots := assetRunCombat(t, 1)
	grantHeldTo(t, f, 0, "item-169")
	actor := f.actors[0].ID
	cmd := combatRoom(t, f, f.actors[0], func(r *adventure.NormalRun) {
		a := runActorByID(r, actor)
		a.Jobs, a.MP, a.MaxMP, a.HP = corebattle.BattleJobs{JobID: "job-86", SP: 200}, 200, 200, 100
		helper := runEnemy("helper", 500)
		helper.TeamID, helper.HP = a.TeamID, 200
		r.Battle.Actors = append(r.Battle.Actors, helper)
		r.LastActions["foe"] = f.clock.Now().Add(time.Hour)
	}, runEnemy("foe", 900))
	choice := observedChoice(t, f, cmd, "job-86-entry-5")
	recipients := []string{}
	for _, c := range choice.Inputs {
		recipients = append(recipients, c.Value)
	}
	if !choice.Submittable || !slices.Equal(slices.Sorted(slices.Values(recipients)), slices.Sorted(slices.Values([]string{actor, "helper", "foe"}))) {
		t.Fatalf("double use recipients: %+v", choice)
	}
	// At .5, each heal adds floor(30 × 1.05). The pair costs floor(6 × 1.5) once.
	if _, err := f.svc.Command(t.Context(), combatCommand(cmd, "double", "job-86-entry-5", actor, "helper")); err != nil {
		t.Fatal(err)
	}
	r := readStockRoom(t, f, cmd.RunID)
	a, helper := runActorByID(r, actor), runActorByID(r, "helper")
	if a.HP != 131 || helper == nil || helper.HP != 231 || a.MP != 191 {
		t.Fatalf("double use: hp=%d mp=%d helper=%+v", a.HP, a.MP, helper)
	}
	// Then the book returns to the depot (send_item).
	if got := depotItems(t, depots, actor); len(heldItems(t, f, 0)) != 0 || len(got) != 1 || got[0].DefinitionID != "item-169" {
		t.Fatalf("book not returned: held=%+v depot=%+v", heldItems(t, f, 0), got)
	}
}

// Without a book double use does nothing, so it asks for no participant.
func TestRunCombatBookDoubleUseWithoutBookAsksForNobody(t *testing.T) {
	f, _ := assetRunCombat(t, 1)
	grantHeldTo(t, f, 0, "item-001")
	cmd := combatRoom(t, f, f.actors[0], func(r *adventure.NormalRun) {
		a := runActorByID(r, f.actors[0].ID)
		a.Jobs, a.MP, a.MaxMP = corebattle.BattleJobs{JobID: "job-86", SP: 200}, 200, 200
	}, runEnemy("foe", 900))
	if c := observedChoice(t, f, cmd, "job-86-entry-5"); !c.Submittable || !c.NoTarget || len(c.Inputs) != 0 {
		t.Fatalf("double use without a book: %+v", c)
	}
}

// Roster tools reuse the calling body under their tool identity.
func TestRunCombatHeldRosterToolSummonsHelper(t *testing.T) {
	f, _ := assetRunCombat(t, 1)
	grantHeldTo(t, f, 0, "item-072")
	cmd := combatRoom(t, f, f.actors[0], nil, runEnemy("foe", 900))
	if _, err := f.svc.Command(t.Context(), combatCommand(cmd, "doll", "tool", "", "")); err != nil {
		t.Fatal(err)
	}
	r := readStockRoom(t, f, cmd.RunID)
	helper := false
	for _, a := range r.Battle.Actors {
		helper = helper || a.RosterIdentity == "dummy" && a.TeamID == runActorByID(r, cmd.ActorID).TeamID
	}
	if !helper || len(heldItems(t, f, 0)) != 0 {
		t.Fatalf("tool72: helper=%v items=%+v", helper, heldItems(t, f, 0))
	}
}
