package runhost

import (
	"slices"
	"strconv"
	"testing"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	corejob "github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/core/skill"
)

func allCombatOnlyStoredTools(tb testing.TB) []corebattle.StoredTool {
	tb.Helper()
	catalog, err := coreitem.DefaultCatalog()
	if err != nil {
		tb.Fatal(err)
	}
	var rows []corebattle.StoredTool
	for _, def := range catalog.Definitions() {
		if def.UsageCategory != coreitem.UsageCategoryCombatOnly {
			continue
		}
		rows = append(rows, corebattle.StoredTool{
			InstanceID:   "inst-" + def.ID,
			DefinitionID: def.ID,
			Category:     def.UsageCategory,
		})
	}
	return rows
}

func storedToolsBenchFixture(tb testing.TB, stored []corebattle.StoredTool, heldTool string) (*State, OperationContext) {
	tb.Helper()
	jobs, err := corejob.InitialCatalog()
	if err != nil {
		tb.Fatal(err)
	}
	r := &State{
		Round:    1,
		LeaderID: "p1",
		Roster:   []string{"p1", "p2", "p3"},
		Enemies:  []string{"e1", "e2"},
		Battle: corebattle.LifetimeState{Actors: []corebattle.LifetimeActor{
			{
				Participant: corebattle.Participant{ID: "p1", Name: "Alice", TeamID: "party", HP: 200, MaxHP: 200, MP: 200, MaxMP: 200, Attack: 50, Defense: 40, Agility: 30, ItemDefinitionIDs: []string{"item-158"}, Gear: &corebattle.BattleGearStats{}},
				Jobs:        corebattle.BattleJobs{JobID: "job-50", SP: 200, OldJobID: "job-01", OldSP: 50},
				HeldToolID:  new(heldTool),
				JobHistory:  map[string]*int{"starter": new(0), "job-01": new(50), "job-50": new(200)},
			},
			{Participant: corebattle.Participant{ID: "p2", Name: "Bob", TeamID: "party", HP: 200, MaxHP: 200, MP: 100, MaxMP: 100, Gear: &corebattle.BattleGearStats{}}},
			{Participant: corebattle.Participant{ID: "p3", Name: "Carol", TeamID: "party", HP: 200, MaxHP: 200, MP: 100, MaxMP: 100, Gear: &corebattle.BattleGearStats{}}},
			{Participant: corebattle.Participant{ID: "e1", Name: "SlimeA", TeamID: "enemy", HP: 150, MaxHP: 150, MP: 50, MaxMP: 50, Gear: &corebattle.BattleGearStats{}}, NPC: true},
			{Participant: corebattle.Participant{ID: "e2", Name: "SlimeB", TeamID: "enemy", HP: 150, MaxHP: 150, MP: 50, MaxMP: 50, Gear: &corebattle.BattleGearStats{}}, NPC: true},
		}},
	}
	state, frame, inspection, err := r.ProjectCombat("p1")
	if err != nil {
		tb.Fatal(err)
	}
	level := 30
	requester := &corecharacter.Character{ID: "p1", Name: "Alice", JobID: "job-50", Level: level, Gender: corecharacter.GenderMale}
	requester.Stats.MaxHP = 200
	assets := &corebattle.JobAssets{
		RequesterID:   "p1",
		Wallet:        1000,
		AddWallet:     func(a, b int) (int, error) { return a + b, nil },
		HeldToolID:    new(heldTool),
		HelperToolIDs: []int{1},
		StoredTools:   stored,
	}
	reset, err := r.ResetContext(tb.Context(), "p1", &level)
	if err != nil {
		tb.Fatal(err)
	}
	summon := corebattle.LifetimeActor{Participant: corebattle.Participant{ID: "summon", Name: "Summon", TeamID: "enemy", HP: 100, MaxHP: 100, Gear: &corebattle.BattleGearStats{}}, NPC: true, EncounterIdentity: "summon"}
	room := RoomCombat{
		NormalStage: true,
		JobRoom: JobRoom{
			Validate: func(string) error { return nil },
			Apply:    func(string) error { return nil },
		},
		Summons: func() Summons {
			return Summons{
				EnemyPool: []corebattle.LifetimeActor{summon},
				EXPool:    []corebattle.LifetimeActor{summon},
				EXXPool:   []corebattle.LifetimeActor{summon},
			}
		},
	}
	rewards := defeatRewards(r, room, *requester, battle.BlessingNone, false, random.Default(), &Effects{})
	ports := newRunPorts(frame, &level, &corebattle.WeaponSealTable{}, state.Fields.Current(), rewards, false, random.Default())
	ports.damage.Defeat = ports.defeat
	contexts := ports.callbacks(room, &state, requester, inspection, &ports.damage)
	contexts.Tools.RequesterMaxHP = &requester.Stats.MaxHP
	bindRoomPorts(r, room, &state, frame, &reset, &contexts, &ports, assets)
	var defs skill.BattleDefinitions
	defs.RegisterPlayerCallbacks(contexts, len(frame.PartyIDs))
	defs.RegisterGemCallbacks(contexts, &ports.damage)
	op := OperationContext{
		Definitions: defs,
		Callback: corebattle.CallbackContext{
			TargetContext: frame,
			Damage:        &ports.damage,
			Status:        ports.status,
			Defeat:        ports.defeat,
			Inspection:    inspection,
			Assets:        assets,
		},
		Requester:  requester,
		Jobs:       jobs,
		Arithmetic: contexts.Arithmetic,
		Fields:     contexts.Fields,
	}
	return r, op
}

func BenchmarkDiscoverOperationsStoredTools(b *testing.B) {
	all := allCombatOnlyStoredTools(b)
	for _, count := range []int{1, len(all)} {
		b.Run("tools="+strconv.Itoa(count), func(b *testing.B) {
			r, op := storedToolsBenchFixture(b, slices.Clone(all[:count]), "")
			cmd := Command{ActorID: "p1"}
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				choices, err := r.DiscoverOperations(cmd, op, nil)
				if err != nil {
					b.Fatal(err)
				}
				i := slices.IndexFunc(choices, func(c OperationChoice) bool { return c.Action == "job-50-entry-7" })
				if i < 0 || choices[i].Gated || len(choices[i].StoredTools) == 0 {
					b.Fatalf("job-50-entry-7 missing or empty stored tools: idx=%d", i)
				}
			}
		})
	}
}

func TestDiscoverOperationsStoredToolsMatchesSubmission(t *testing.T) {
	all := allCombatOnlyStoredTools(t)
	r, op := storedToolsBenchFixture(t, all, "item-085")
	choices, err := r.DiscoverOperations(Command{ActorID: "p1"}, op, nil)
	if err != nil {
		t.Fatal(err)
	}
	idx := slices.IndexFunc(choices, func(c OperationChoice) bool { return c.Action == "job-50-entry-7" })
	if idx < 0 || choices[idx].Gated {
		t.Fatalf("expected ungated job-50-entry-7 choice, got idx=%d", idx)
	}
	var want []string
	for _, row := range all {
		if _, err := r.parseOperation(Command{ActorID: "p1", Action: "job-50-entry-7", TargetID: row.DefinitionID}, op, nil); err == nil {
			want = append(want, row.DefinitionID)
		}
	}
	var got []string
	for _, tool := range choices[idx].StoredTools {
		got = append(got, tool.ID)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("discovered stored tools = %v, want %v", got, want)
	}
}

// Entries that a random tool might draw never hide the tool: the original lists it without looking inside (_skill.cgi:9773).
func TestDiscoverOperationsKeepsRandomToolWhenACandidateRejects(t *testing.T) {
	for name, mutate := range map[string]func(*State){
		"magic seal": func(r *State) { r.Actor("p1").Status = corebattle.StatusMagicSeal },
		"boss field confusion": func(r *State) {
			r.Battle.SpecialBossField = true
			r.Actor("p1").Status = corebattle.StatusConfusion
		},
	} {
		t.Run(name, func(t *testing.T) {
			row := corebattle.StoredTool{InstanceID: "tail", DefinitionID: "item-085", Category: coreitem.UsageCategoryCombatOnly}
			r, op := storedToolsBenchFixture(t, []corebattle.StoredTool{row}, "")
			mutate(r)
			choices, err := r.DiscoverOperations(Command{ActorID: "p1"}, op, nil)
			if err != nil {
				t.Fatal(err)
			}
			i := slices.IndexFunc(choices, func(c OperationChoice) bool { return c.Action == "job-50-entry-7" })
			if i < 0 || len(choices[i].StoredTools) != 1 {
				t.Fatalf("random tool is not offered: %d %+v", i, choices)
			}
		})
	}
}
