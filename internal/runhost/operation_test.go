package runhost

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	corejob "github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/core/skill"
)

// treasureFloor and chestRoom stand in for a room library's treasure floor,
// where add_battle_action lists しらべる.
const treasureFloor = 11

var chestRoom = []Choice{{Action: "chest", Source: "しらべる"}}

func operationFixture() (*State, OperationContext) {
	r := &State{Round: 1, LeaderID: "a", Roster: []string{"a", "b"}, Enemies: []string{"c"}, Battle: corebattle.LifetimeState{Actors: []corebattle.LifetimeActor{
		{Participant: corebattle.Participant{ID: "a", Name: "Alice", TeamID: "party", HP: 100, MaxHP: 100, MP: 120, MaxMP: 120, Gear: &corebattle.BattleGearStats{}}},
		{Participant: corebattle.Participant{ID: "b", Name: "Bob", TeamID: "party", HP: 100, MaxHP: 100, Gear: &corebattle.BattleGearStats{}}},
		{Participant: corebattle.Participant{ID: "c", Name: "Enemy", TeamID: "enemy", HP: 100, MaxHP: 100, Gear: &corebattle.BattleGearStats{}}, NPC: true},
	}}}
	level := 10
	damage := corebattle.DamageContext{EffectContext: corebattle.EffectContext{TargetContext: corebattle.TargetContext{ActorID: "a", PartyIDs: []string{"a", "b"}, EnemyIDs: []string{"c"}}, RequesterLevel: &level, RequesterGender: "m"}}
	ctx := OperationContext{Callback: corebattle.CallbackContext{TargetContext: damage.TargetContext, Damage: &damage}}
	ctx.Definitions.RegisterPlayerCallbacks(skill.PlayerCallbackContexts{
		BaseGuard:          &corebattle.BaseGuardContext{DamageContext: damage},
		BasicMagic:         &corebattle.BasicMagicContext{DamageContext: damage},
		ProtectiveMagic:    &corebattle.ProtectiveMagicContext{DamageContext: damage},
		Transformations:    &corebattle.TransformationContext{EffectContext: damage.EffectContext},
		Revival:            &corebattle.RevivalContext{},
		Books:              &corebattle.BookContext{DamageContext: damage},
		Roster:             &corebattle.RosterContext{DamageContext: damage},
		Resources:          &damage,
		EquippedExtensions: &corebattle.EquippedExtensionContext{DamageContext: damage},
		Tools:              &corebattle.OrdinaryToolContext{DamageContext: damage},
	}, 2)
	return r, ctx
}

func TestHeldJobRecallOperation(t *testing.T) {
	r, ctx := operationFixture()
	jobs, err := corejob.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}
	ctx.Jobs = jobs
	a := r.Actor("a")
	a.HeldToolID = new("item-168")
	a.Jobs = corebattle.BattleJobs{JobID: "job-02", OldJobID: "job-01"}
	a.JobHistory = map[string]*int{"starter": new(0), "job-01": new(5), "job-02": new(10), "job-03": new(0), "job-05": nil}

	for _, tc := range []struct {
		cmd   Command
		jobID string
	}{
		{Command{ActorID: "a", Action: "tool", Input: "騎士"}, "job-03"},
		{Command{ActorID: "a", Action: "tool", Input: "job-03"}, "job-03"},
		{Command{ActorID: "a", Action: "tool", Input: "starter"}, "starter"},
		{Command{ActorID: "a", Action: "tool", Input: "----"}, "starter"},
	} {
		parsed, err := r.parseOperation(tc.cmd, ctx, nil)
		if err != nil || !slices.Equal(parsed.First.Arguments, []string{tc.jobID}) || !selectsRecallJob(a, parsed.First.Arguments) {
			t.Fatalf("%+v: %+v, %v", tc.cmd, parsed.First, err)
		}
	}
	trySelection := func(cmd Command) error {
		parsed, err := r.parseOperation(cmd, ctx, nil)
		if err != nil {
			return err
		}
		bindJobRecall(&parsed.First, cmd.ActorID, jobs)
		_, err = parsed.First.Execute(&r.Battle, random.Default())
		return err
	}
	for _, input := range []string{"", "存在しない職業", "戦士", "剣士"} {
		err := trySelection(Command{ActorID: "a", Action: "tool", Input: input})
		var selection *JobRecallSelectionError
		if !errors.As(err, &selection) || !selection.HasHistory ||
			!slices.Equal(selection.RecordedJobs, []string{"戦士", "剣士", "騎士", "僧侶"}) {
			t.Fatalf("input %q: %+v, %v", input, selection, err)
		}
	}
	if _, err := r.parseOperation(Command{ActorID: "a", Action: "tool", Input: "僧侶"}, ctx, nil); !errors.Is(err, corebattle.ErrChoiceUnavailable) {
		t.Fatalf("unknown historical SP: %v", err)
	}
	choices, err := r.DiscoverOperations(Command{ActorID: "a"}, ctx, nil)
	i := slices.IndexFunc(choices, func(c OperationChoice) bool { return c.Action == "tool" })
	if err != nil || i < 0 || choices[i].Gated || !choices[i].NoTarget ||
		!slices.Equal(choices[i].Inputs, []InputChoice{{Value: "job-03", Name: "騎士"}}) {
		t.Fatalf("choices: %+v, %v", choices, err)
	}
	// Listed jobs do not admit another input that parsing rejects.
	choices, err = r.DiscoverOperations(Command{ActorID: "a", Input: "job-05"}, ctx, nil)
	if i = slices.IndexFunc(choices, func(c OperationChoice) bool { return c.Action == "tool" }); err != nil || i < 0 || !choices[i].Gated {
		t.Fatalf("rejected input is not gated: %+v, %v", choices, err)
	}
	a.JobHistory = nil
	err = trySelection(Command{ActorID: "a", Action: "tool"})
	var selection *JobRecallSelectionError
	if !errors.As(err, &selection) || selection.HasHistory || selection.ActorName != "Alice" {
		t.Fatalf("empty history: %+v, %v", selection, err)
	}
	r.Round, r.Enemies = 0, nil
	choices, err = r.DiscoverOperations(Command{ActorID: "a"}, ctx, nil)
	i = slices.IndexFunc(choices, func(c OperationChoice) bool { return c.Action == "tool" })
	if err != nil || i < 0 || choices[i].Gated || len(choices[i].Inputs) != 0 {
		t.Fatalf("empty history at floor zero: %+v, %v", choices, err)
	}
}

func TestStoredJobRecallOperation(t *testing.T) {
	r, ctx := operationFixture()
	jobs, err := corejob.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}
	ctx.Jobs = jobs
	a := r.Actor("a")
	a.Jobs = corebattle.BattleJobs{JobID: "job-50", SP: 200, OldJobID: "job-01", OldSP: 5}
	a.MP, a.MaxMP = 200, 200
	a.ItemDefinitionIDs = []string{"item-158"}
	a.JobHistory = map[string]*int{"starter": new(0), "job-01": new(5), "job-03": new(17), "job-05": nil}
	ctx.Definitions.Invocations.Entries["job-50-entry-7"] = corebattle.CallbackDefinition{
		Validate: func(*corebattle.LifetimeState, *corebattle.CallbackContext) error { return nil },
		Execute:  func(*corebattle.LifetimeState, *corebattle.CallbackContext, random.Generator) error { return nil },
	}

	for _, tc := range []struct {
		input     string
		wantInput string
		wantArgs  []string
	}{
		{"騎士", "job-03", []string{"item-168", "job-03"}},
		{" >騎士 ", "job-03", []string{"item-168", "job-03"}},
		{"job-03", "job-03", []string{"item-168", "job-03"}},
		{"----", "starter", []string{"item-168", "starter"}},
		{"存在しない職業", "存在しない職業", []string{"item-168", "存在しない職業"}},
		{"", "", []string{"item-168"}},
	} {
		parsed, err := r.parseOperation(Command{ActorID: "a", Action: "job-50-entry-7", TargetID: "item-168", Input: tc.input}, ctx, nil)
		if err != nil || parsed.First.TargetID != "item-168" || parsed.First.Input != tc.wantInput || !slices.Equal(parsed.First.Arguments, tc.wantArgs) {
			t.Fatalf("input %q: %+v, %v", tc.input, parsed.First, err)
		}
	}
	// Unknown historical SP is still rejected before execution when item-168 is in the depot.
	ctx.Callback.Assets = &corebattle.JobAssets{
		RequesterID: "a",
		HeldToolID:  new(""),
		StoredTools: []corebattle.StoredTool{{InstanceID: "mem", DefinitionID: "item-168", Category: coreitem.UsageCategoryCombatOnly}},
	}
	ctx.Definitions.RegisterJobAssets(&corebattle.JobAssetContext{DamageContext: *ctx.Callback.Damage})
	if _, err := r.parseOperation(Command{ActorID: "a", Action: "job-50-entry-7", TargetID: "item-168", Input: "僧侶"}, ctx, nil); !errors.Is(err, corebattle.ErrChoiceUnavailable) {
		t.Fatalf("unknown historical SP: %v", err)
	}
}

func TestDiscoverNormalOperationGates(t *testing.T) {
	for _, tc := range []struct {
		name, id string
		change   func(*State, *OperationContext)
		listed   bool
		cost     int
	}{
		{"attack", "attack", nil, true, 0},
		{"defend", "defend", nil, true, 0},
		{"tension", "tension", nil, true, 0},
		{"previous SP with current SP zero", "job-1-entry-1", func(r *State, _ *OperationContext) {
			r.Actor("a").Jobs = corebattle.BattleJobs{JobID: "job-06", OldJobID: "job-01", OldSP: 5}
		}, true, 5},
		{"current SP cannot pay previous threshold", "job-1-entry-1", func(r *State, _ *OperationContext) {
			r.Actor("a").Jobs = corebattle.BattleJobs{JobID: "job-06", SP: 80, OldJobID: "job-01", OldSP: 4}
		}, false, 0},
		{"item249 truncates odd magician amount", "job-6-entry-3", func(r *State, _ *OperationContext) {
			a := r.Actor("a")
			a.Jobs.JobID, a.Jobs.SP, a.MP, a.ItemDefinitionIDs = "job-06", 8, 2, []string{"item-249"}
		}, true, 2},
		{"item249 doubles non-magician amount", "job-1-entry-1", func(r *State, _ *OperationContext) {
			a := r.Actor("a")
			a.Jobs.JobID, a.Jobs.SP, a.MP, a.ItemDefinitionIDs = "job-01", 5, 10, []string{"item-249"}
		}, true, 10},
		{"item249 doubled amount too expensive", "job-1-entry-1", func(r *State, _ *OperationContext) {
			a := r.Actor("a")
			a.Jobs.JobID, a.Jobs.SP, a.MP, a.ItemDefinitionIDs = "job-01", 5, 9, []string{"item-249"}
		}, false, 0},
		{"magician amulet extended SP zero", "job-6-entry-0", func(r *State, _ *OperationContext) {
			a := r.Actor("a")
			a.Jobs.JobID, a.Jobs.SP, a.ItemDefinitionIDs = "job-06", 1, []string{"item-249"}
		}, true, 0},
		{"warrior amulet wrong job", "job-6-entry-0", func(r *State, _ *OperationContext) {
			a := r.Actor("a")
			a.Jobs.JobID, a.Jobs.SP, a.ItemDefinitionIDs = "job-06", 1, []string{"item-181"}
		}, false, 0},
		{"shift gear via item240", "job-73-gear-previous", func(r *State, ctx *OperationContext) {
			a := r.Actor("a")
			a.Jobs.OldJobID, a.Jobs.OldSP, a.ItemDefinitionIDs = "job-73", 1, []string{"item-240"}
			ctx.Callback.Assets = &corebattle.JobAssets{RequesterID: "a", Wallet: 100, HeldToolID: new(""), HelperToolIDs: []int{}, AddWallet: func(x, y int) (int, error) { return x + y, nil }}
			ctx.Definitions.RegisterJobAssets(&corebattle.JobAssetContext{DamageContext: *ctx.Callback.Damage})
			ctx.Definitions.RegisterIncidentalJobs(&corebattle.IncidentalJobContext{DamageContext: *ctx.Callback.Damage})
		}, true, 1},
		{"curse hides job but keeps book", "book-172", func(r *State, _ *OperationContext) {
			r.Actor("a").Abilities, r.Actor("a").ItemDefinitionIDs = []string{"cursed"}, []string{"item-249", "item-172"}
		}, true, 18},
		{"curse hides job", "job-1-entry-1", func(r *State, _ *OperationContext) {
			a := r.Actor("a")
			a.Jobs.JobID, a.Jobs.SP, a.Abilities = "job-01", 5, []string{"cursed"}
		}, false, 0},
		{"equipped extension independent of previous SP", "extension-163", func(r *State, _ *OperationContext) {
			r.Actor("a").ItemDefinitionIDs = []string{"item-163"}
		}, true, 12},
		{"seal requires previous SP", "seal-8-magic", func(r *State, _ *OperationContext) {
			a := r.Actor("a")
			a.Gear, a.Jobs.OldSP, a.WeaponSeal = &corebattle.BattleGearStats{WeaponID: "weapon-50"}, 90, 8
			a.ItemDefinitionIDs = []string{"item-249"}
		}, true, 54},
		{"seal cannot use current SP", "seal-8-magic", func(r *State, _ *OperationContext) {
			a := r.Actor("a")
			a.Gear, a.Jobs.SP, a.Jobs.OldSP, a.WeaponSeal = &corebattle.BattleGearStats{WeaponID: "weapon-50"}, 120, 89, 8
		}, false, 0},
		{"category 1 tool at floor zero", "tool", func(r *State, _ *OperationContext) {
			r.Round, r.Enemies, r.Actor("a").HeldToolID = 0, nil, new("item-001")
		}, true, 0},
		{"category 2 item", "tool", func(r *State, _ *OperationContext) {
			r.Actor("a").HeldToolID = new("item-033")
		}, false, 0},
		{"equipped inventory cannot infer hand", "tool", func(r *State, _ *OperationContext) {
			r.Actor("a").ItemDefinitionIDs = []string{"item-001"}
		}, false, 0},
		{"between encounters survival", "between-encounter-survival", func(r *State, _ *OperationContext) {
			r.Actor("c").HP, r.Actor("a").Jobs.JobID, r.Actor("a").Jobs.SP = 0, "job-78", 55
		}, true, 10},
		{"between encounters form uses current job SP", "job-82-form", func(r *State, _ *OperationContext) {
			r.Actor("c").HP = 0
			r.Actor("a").Jobs = corebattle.BattleJobs{JobID: "job-82", SP: 111, OldJobID: "job-01", OldSP: 0}
		}, true, 10},
		{"between encounters reverse form wins", "job-300-form", func(r *State, _ *OperationContext) {
			r.Actor("c").HP = 0
			r.Actor("a").Jobs = corebattle.BattleJobs{JobID: "job-82", SP: 111, OldJobID: "job-300"}
		}, true, 0},
		{"call at floor zero uses previous SP and item165 override", "job-59-summon", func(r *State, _ *OperationContext) {
			r.Round, r.Enemies = 0, nil
			a := r.Actor("a")
			a.Jobs.JobID, a.Jobs.OldSP, a.ItemDefinitionIDs = "job-59", 10, []string{"item-165"}
		}, true, 0},
		{"front with two allies", "front", nil, true, 0},
		{"back with solo member", "back", func(r *State, _ *OperationContext) {
			r.Battle.Actors = slices.Delete(r.Battle.Actors, 1, 2)
			r.Roster = []string{"a"}
		}, false, 0},
		{"stock uses persistent exp at threshold", "stock-level", func(r *State, ctx *OperationContext) {
			r.Enemies = nil
			ctx.Requester = &corecharacter.Character{Level: 100, OverLevel: true, Experience: 100000}
		}, true, 0},
		{"stock refuses capped ordinary level", "stock-level", func(r *State, ctx *OperationContext) {
			r.Enemies = nil
			ctx.Requester = &corecharacter.Character{Level: 99, Experience: 100000}
		}, false, 0},
		{"invite for nonleader", "invite", func(r *State, _ *OperationContext) { r.Round, r.LeaderID = 0, "b" }, true, 0},
		{"kick for leader", "kick", func(r *State, _ *OperationContext) { r.Round = 0 }, true, 0},
		{"kick withheld from nonleader", "kick", func(r *State, _ *OperationContext) { r.Round, r.LeaderID = 0, "b" }, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, ctx := operationFixture()
			if tc.change != nil {
				tc.change(r, &ctx)
			}
			choices, err := r.DiscoverOperations(Command{ActorID: "a"}, ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			i := slices.IndexFunc(choices, func(c OperationChoice) bool { return c.Action == tc.id })
			if (i >= 0) != tc.listed || i >= 0 && choices[i].MPCost != tc.cost {
				t.Fatalf("choice %s, want listed=%t MP=%d, got %+v", tc.id, tc.listed, tc.cost, choices)
			}
		})
	}
}

func TestParseNormalOperationTargetsAndDispatch(t *testing.T) {
	r, ctx := operationFixture()
	r.Actor("a").Jobs = corebattle.BattleJobs{JobID: "job-01", SP: 8}
	for _, tc := range []struct {
		name, action, target, input string
		kind                        OperationKind
		binding, gotTarget          string
		wantErr                     error
	}{
		{"omission", "defend", "", "", OperationBattle, "job-0-entry-4", "", nil},
		{"wrong side remains supplied", "defend", "c", "", OperationBattle, "job-0-entry-4", "c", nil},
		{"stale", "defend", "previous-enemy", "", "", "", "", ErrConflict},
		{"foreign", "job-1-entry-2", "foreign", "", "", "", "", ErrConflict},
		{"empty action rejected", "", "", "a comment", "", "", "", ErrUnavailable},
		{"comment action rejected", "comment", "", "＠no-such-skill>foreign", "", "", "", ErrUnavailable},
		{"unknown typed command", "no-such-skill", "", "", "", "", "", ErrUnavailable},
		{"whisper outside the encounter", "whisper", "Carol", "", OperationWhisper, "whisper", "Carol", nil},
		{"screenshot", "screenshot", "", "", OperationScreenshot, "screenshot", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := r.parseOperation(Command{ActorID: "a", Action: tc.action, TargetID: tc.target, Input: tc.input}, ctx, nil)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("got %v want %v", err, tc.wantErr)
			}
			if err == nil && (got.Kind != tc.kind || got.First.EntryID != tc.binding || got.First.TargetID != tc.gotTarget) {
				t.Fatalf("unexpected operation %+v", got)
			}
		})
	}
}

func TestParseNormalOperationDuplicateAndSecondCost(t *testing.T) {
	r, ctx := operationFixture()
	a := r.Actor("a")
	a.Jobs = corebattle.BattleJobs{JobID: "job-17", SP: 40, OldJobID: "job-33", OldSP: 30}
	a.ItemDefinitionIDs, a.Extended = []string{"item-249"}, corebattle.ExtendedAdditional
	cmd := Command{ActorID: "a", Action: "job-33-entry-0", SecondAction: "job-33-entry-2", SecondTargetID: "b"}
	got, err := r.parseOperation(cmd, ctx, nil)
	if err != nil || got.First.EntryID != "job-33-entry-0" || got.First.Cost != 12 || !got.First.Whitelisted ||
		got.Second == nil || got.Second.EntryID != "job-33-entry-2" || got.Second.Cost != 7 || got.Second.TargetID != "b" || !got.Second.Whitelisted {
		t.Fatalf("got %+v, second=%+v, err=%v", got, got.Second, err)
	}
	if _, err := r.parseOperation(Command{ActorID: "a", Action: "job-17-entry-2"}, ctx, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("overwritten older entry still selectable: %v", err)
	}
	secondDef := ctx.Definitions.Invocations.Entries["job-33-entry-2"]
	secondDef.Validate = func(*corebattle.LifetimeState, *corebattle.CallbackContext) error {
		return errors.New("entry state validator should not run for second parse")
	}
	ctx.Definitions.Invocations.Entries["job-33-entry-2"] = secondDef
	if got, err := r.parseOperation(cmd, ctx, nil); err != nil || got.Second == nil || got.Second.EntryID != "job-33-entry-2" {
		t.Fatalf("second parse ran state validator: %+v %v", got, err)
	}
}

// A typed second submission passes the legacy text's additional-submission
// gate and binds the same entry, cost and target.
func TestParseTypedSecondSubmission(t *testing.T) {
	r, ctx := operationFixture()
	a := r.Actor("a")
	a.Jobs = corebattle.BattleJobs{JobID: "job-17", SP: 40, OldJobID: "job-33", OldSP: 30}
	a.ItemDefinitionIDs, a.Extended = []string{"item-249"}, corebattle.ExtendedAdditional
	cmd := Command{ActorID: "a", Action: "job-33-entry-0", SecondAction: "job-33-entry-2", SecondTargetID: "b"}
	got, err := r.parseOperation(cmd, ctx, nil)
	if err != nil || got.First.EntryID != "job-33-entry-0" || got.First.Cost != 12 ||
		got.Second == nil || got.Second.EntryID != "job-33-entry-2" || got.Second.Cost != 7 || got.Second.TargetID != "b" || !got.Second.Whitelisted {
		t.Fatalf("got %+v, second=%+v, err=%v", got, got.Second, err)
	}
	for name, edit := range map[string]func(*Command){
		"stale target":        func(c *Command) { c.SecondTargetID = "stale" },
		"target without step": func(c *Command) { c.SecondAction = "" },
		"unlisted second":     func(c *Command) { c.SecondAction = "job-99-entry-0" },
		"non-battle second":   func(c *Command) { c.SecondAction, c.SecondTargetID = "exit", "" },
		"without extended":    func(*Command) { a.Extended = "" },
		"non-battle first":    func(c *Command) { c.Action = "exit" },
	} {
		c := cmd
		edit(&c)
		if _, err := r.parseOperation(c, ctx, nil); !errors.Is(err, ErrConflict) && !errors.Is(err, ErrUnavailable) {
			t.Fatalf("%s admitted: %v", name, err)
		}
		a.Extended = corebattle.ExtendedAdditional
	}
}

// The darkness field's typed follow-up freezes the continuation like its
// legacy `>` text (_skill.cgi:2208–2222); only the darkness field takes one.
func TestParseTypedDarknessFollowUp(t *testing.T) {
	r, ctx := operationFixture()
	a := r.Actor("a")
	a.Jobs, a.ItemDefinitionIDs = corebattle.BattleJobs{JobID: "job-22", SP: 140}, []string{"item-240"}
	fields := &corebattle.NamedFieldContext{DamageContext: *ctx.Callback.Damage, NameKey: skill.OperationNameKey, EntryKey: func(id string) string { return skill.EntrySourceKey(id, false) }}
	ctx.Definitions.RegisterRecoilDarkState(&corebattle.RecoilDarkStateContext{DamageContext: *ctx.Callback.Damage})
	ctx.Definitions.RegisterNamedFields(fields)
	ctx.Fields = fields
	dark := Command{ActorID: "a", Action: "job-22-entry-5", FollowUpAction: "job-22-entry-0", FollowUpTargetID: "c"}
	got, err := r.parseOperation(dark, ctx, nil)
	key := skill.OperationNameKey("あんこく")
	if err != nil || got.First.EntryID != "job-22-entry-5" || got.Second != nil || fields.SubmittedCommand != "＠"+key || fields.SubmittedTarget != "c" || fields.NameKey(key) != key {
		t.Fatalf("got %+v second=%+v fields=%+v err=%v", got.First, got.Second, fields, err)
	}
	choices, err := r.DiscoverOperations(Command{ActorID: "a"}, ctx, nil)
	if err != nil || slices.IndexFunc(choices, func(c OperationChoice) bool { return c.FollowUp != (c.Action == dark.Action) }) >= 0 ||
		!slices.ContainsFunc(choices, func(c OperationChoice) bool { return c.FollowUp }) {
		t.Fatalf("follow-up choices: %+v, %v", choices, err)
	}
	if fields.NameKey("あんこく") != key {
		t.Fatal("follow-up key mapping replaced submitted-name keys")
	}
	if !slices.Contains(fields.Discovered, corebattle.CallbackEntry{ID: "job-22-entry-0", Name: key}) {
		t.Fatalf("discovered %+v", fields.Discovered)
	}
	for name, edit := range map[string]func(*Command){
		"unknown target":          func(c *Command) { c.FollowUpTargetID = "nobody" },
		"target without step":     func(c *Command) { c.FollowUpAction = "" },
		"other first step":        func(c *Command) { c.Action = "attack" },
		"target with second step": func(c *Command) { c.SecondAction = "defend" },
		"second without extended": func(c *Command) { c.FollowUpTargetID, c.SecondAction = "", "defend" },
	} {
		c := dark
		edit(&c)
		if _, err := r.parseOperation(c, ctx, nil); !errors.Is(err, ErrConflict) && !errors.Is(err, ErrUnavailable) {
			t.Fatalf("%s admitted: %v", name, err)
		}
	}
	// Under the double pattern `$3` is the second command's name, naming no participant.
	a.Extended = corebattle.ExtendedAdditional
	got, err = r.parseOperation(Command{ActorID: "a", Action: "job-22-entry-5", FollowUpAction: "job-22-entry-0", SecondAction: "defend", SecondTargetID: "a"}, ctx, nil)
	if err != nil || got.Second == nil || got.Second.EntryID != "job-0-entry-4" || fields.SubmittedTarget != "defend" {
		t.Fatalf("combined: %+v second=%+v target=%q err=%v", got.First, got.Second, fields.SubmittedTarget, err)
	}
}

func TestParseNormalOperationCustomAndUnsupportedAdmissionArePure(t *testing.T) {
	r, ctx := operationFixture()
	a := r.Actor("a")
	a.CMP = 20
	a.Custom = &corebattle.CustomLoadout{Name: "Echo", Cost: 20, Gems: [3]string{"test-gem", "test-gem"}}
	validations := 0
	ctx.Definitions.Invocations.Entries["test-gem"] = corebattle.CallbackDefinition{
		Validate: func(_ *corebattle.LifetimeState, f *corebattle.CallbackContext) error {
			validations++
			if !f.Custom || f.Arguments[0] != "a" {
				t.Fatalf("expected custom self fallback: %+v", f)
			}
			return nil
		},
		Execute: func(*corebattle.LifetimeState, *corebattle.CallbackContext, random.Generator) error {
			t.Fatal("discovery or parse executed a callback")
			return nil
		},
	}
	cmd := Command{ActorID: "a", Action: "Echo"}
	op, err := r.parseOperation(cmd, ctx, nil)
	if err != nil || !op.First.Custom || op.First.EntryID != "custom" || op.First.TargetID != "" || validations == 0 {
		t.Fatalf("custom not bound: %+v %v, %d checks", op, err, validations)
	}
	a.Custom.Gems[2] = "unsupported"
	before, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.DiscoverOperations(cmd, ctx, nil); !errors.Is(err, corebattle.ErrInternal) {
		t.Fatalf("missing custom gem did not return ErrInternal")
	}
	if _, err = r.parseOperation(cmd, ctx, nil); !errors.Is(err, corebattle.ErrInternal) {
		t.Fatalf("missing descendant err=%v, want ErrInternal", err)
	}
	after, err := json.Marshal(r)
	if err != nil || string(before) != string(after) {
		t.Fatal("admission changed run", err)
	}
	a.Custom.Name = "こうげき"
	choices, err := r.DiscoverOperations(cmd, ctx, nil)
	if err != nil || slices.ContainsFunc(choices, func(c OperationChoice) bool { return c.Action == "custom" }) {
		t.Fatalf("colliding custom was listed: %+v %v", choices, err)
	}
}

// Names are display labels: fixed actions show their legacy text, catalogued
// entries their reviewed label; the action stays the native command input.
func TestDiscoverOperationNamesAreLabels(t *testing.T) {
	r, ctx := operationFixture()
	a := r.Actor("a")
	a.Jobs = corebattle.BattleJobs{JobID: "job-06", SP: 8, OldJobID: "job-01", OldSP: 5}
	a.ItemDefinitionIDs, a.HeldToolID = []string{"item-172"}, new("item-001")
	choices, err := r.DiscoverOperations(Command{ActorID: "a"}, ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, c := range choices {
		got[c.Action] = c.Name
	}
	for action, want := range map[string]string{"attack": "こうげき", "exit": "にげる", "tool": "どうぐ",
		"job-1-entry-1": "かぶとわり", "job-6-entry-3": "閃熱", "book-172": "中回復"} {
		if got[action] != want {
			t.Errorf("%s named %q, want %q", action, got[action], want)
		}
	}
}

func TestDiscoverFallenAndSpectatorOperations(t *testing.T) {
	r, ctx := operationFixture()
	a := r.Actor("a")
	a.HP, a.Jobs.JobID, a.Jobs.SP, a.ItemDefinitionIDs = 0, "job-66", 150, []string{"item-158"}
	r.Actor("b").RosterIdentity = "calling-66"
	cmd := Command{ActorID: "a", Action: "job-66-revive", TargetID: "c"}
	got, err := r.parseOperation(cmd, ctx, nil)
	if err != nil || !got.First.FallenSelf || got.First.TargetID != cmd.TargetID || got.First.Validate == nil || got.First.Execute == nil {
		t.Fatalf("fallen revival: %+v %v", got, err)
	}
	r.Actor("b").HP = 0
	if got, err := r.parseOperation(cmd, ctx, nil); err != nil || !got.First.FallenSelf {
		t.Fatalf("fallen designated helper means the listed callback has no effect: %+v %v", got, err)
	}
	r.Actor("b").RosterIdentity = ""
	if got, err := r.parseOperation(cmd, ctx, nil); err != nil || !got.First.FallenSelf {
		t.Fatalf("missing designated helper means the listed callback has no effect: %+v %v", got, err)
	}
	for _, tc := range []struct {
		name   string
		change func(*State, *corebattle.LifetimeActor)
	}{
		{"missing amulet", func(_ *State, a *corebattle.LifetimeActor) { a.ItemDefinitionIDs = nil }},
		{"insufficient sp", func(_ *State, a *corebattle.LifetimeActor) { a.Jobs.SP = 149 }},
		{"cursed", func(_ *State, a *corebattle.LifetimeActor) { a.Abilities = []string{"cursed"} }},
		{"banned", func(r *State, _ *corebattle.LifetimeActor) {
			r.Battle.SkillBans = map[string]int{"job-66-revive": 1}
		}},
		{"no living enemy", func(r *State, _ *corebattle.LifetimeActor) { r.Actor("c").HP = 0 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, ctx := operationFixture()
			a := r.Actor("a")
			a.HP, a.Jobs.JobID, a.Jobs.SP, a.ItemDefinitionIDs = 0, "job-66", 150, []string{"item-158"}
			tc.change(r, a)
			if _, err := r.parseOperation(cmd, ctx, nil); !errors.Is(err, ErrUnavailable) {
				t.Fatalf("expected ErrUnavailable, got %v", err)
			}
		})
	}
	cmd.Action = "attack"
	if _, err := r.parseOperation(cmd, ctx, nil); !errors.Is(err, ErrActorUnconscious) {
		t.Fatalf("fallen actor allowed ordinary attack: %v", err)
	}
	choices, err := r.DiscoverOperations(Command{ActorID: "viewer"}, ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, c := range choices {
		actions = append(actions, c.Action)
	}
	if !slices.Equal(actions, []string{"whisper", "exit", "screenshot", "comment"}) {
		t.Fatalf("unexpected spectator actions %v", actions)
	}
}

func TestDiscoverOrdinaryTreasureProjectsUnopenedBoxes(t *testing.T) {
	r, ctx := operationFixture()
	r.Round, r.Enemies = treasureFloor, nil
	r.Boxes = []TreasureBox{{ID: "box-1", Name: "普通の宝箱A", ItemID: "item-001"}}
	ctx.Requester = &corecharacter.Character{Level: 1, Experience: 10}
	choices, err := r.DiscoverOperations(Command{ActorID: "a"}, ctx, chestRoom)
	if err != nil ||
		!slices.ContainsFunc(choices, func(c OperationChoice) bool { return c.Action == "attack" && !c.Gated }) ||
		!slices.ContainsFunc(choices, func(c OperationChoice) bool { return c.Action == "chest" && c.Gated }) ||
		slices.ContainsFunc(choices, func(c OperationChoice) bool { return c.Action == "stock-level" }) {
		t.Fatalf("treasure discovery with unopened box: %+v %v", choices, err)
	}
	// Targeting the unopened box un-gates chest discovery.
	choices, err = r.DiscoverOperations(Command{ActorID: "a", TargetID: "box-1"}, ctx, chestRoom)
	if err != nil || !slices.ContainsFunc(choices, func(c OperationChoice) bool { return c.Action == "chest" && !c.Gated }) {
		t.Fatalf("targeted chest discovery gated: %+v %v", choices, err)
	}
	// Once opened (or defeated), combat choices disappear and stock-level returns.
	r.Boxes[0].OpenedBy = "a"
	choices, err = r.DiscoverOperations(Command{ActorID: "a"}, ctx, chestRoom)
	if err != nil ||
		slices.ContainsFunc(choices, func(c OperationChoice) bool { return c.Action == "attack" }) ||
		!slices.ContainsFunc(choices, func(c OperationChoice) bool { return c.Action == "chest" && c.Gated }) ||
		!slices.ContainsFunc(choices, func(c OperationChoice) bool { return c.Action == "stock-level" }) {
		t.Fatalf("post-open treasure discovery: %+v %v", choices, err)
	}
}

func TestParseNormalOperationTreasureChestTargets(t *testing.T) {
	r, ctx := operationFixture()
	r.Round, r.Enemies = treasureFloor, nil
	r.Boxes = []TreasureBox{
		{ID: "box-1", Name: "普通の宝箱A", ItemID: "item-001"},
		{ID: "box-2", Name: "青い宝箱B", OpenedBy: "b", ItemID: "item-002"},
		{ID: "box-3", Name: "黒い宝箱C", Defeated: true, ItemID: "item-003"},
	}
	for _, tc := range []struct {
		name    string
		cmd     Command
		wantID  string
		wantErr error
	}{
		{"typed unopened ID", Command{ActorID: "a", Action: "chest", TargetID: "box-1"}, "box-1", nil},
		{"typed empty target", Command{ActorID: "a", Action: "chest", TargetID: ""}, "", ErrNoUnopenedTreasure},
		{"typed foreign target", Command{ActorID: "a", Action: "chest", TargetID: "foreign"}, "", ErrNoUnopenedTreasure},
		{"typed opened target", Command{ActorID: "a", Action: "chest", TargetID: "box-2"}, "", ErrNoUnopenedTreasure},
		{"typed defeated target", Command{ActorID: "a", Action: "chest", TargetID: "box-3"}, "", ErrNoUnopenedTreasure},
		{"typed display name rejected", Command{ActorID: "a", Action: "chest", TargetID: "普通の宝箱A"}, "", ErrNoUnopenedTreasure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := r.parseOperation(tc.cmd, ctx, chestRoom)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("got err=%v want %v (op=%+v)", err, tc.wantErr, got)
			}
			if err == nil && (got.Kind != OperationRoom || got.First.Action != "chest" || got.First.TargetID != tc.wantID || !slices.Equal(got.First.Arguments, []string{tc.wantID})) {
				t.Fatalf("unexpected parsed chest op: %+v", got)
			}
		})
	}
}

func TestNormalOperationTreasureCallbacksAndValuationSearch(t *testing.T) {
	r, ctx := operationFixture()
	r.Round, r.Enemies = treasureFloor, nil
	r.Boxes = []TreasureBox{
		{ID: "box-1", Name: "普通の宝箱A", ItemID: "item-001"},
		{ID: "box-2", Name: "青い宝箱B", OpenedBy: "b", ItemID: "item-002"},
	}
	a := r.Actor("a")
	a.Jobs = corebattle.BattleJobs{JobID: "job-78", SP: 200, OldJobID: "job-81", OldSP: 30}
	a.Gear = &corebattle.BattleGearStats{}
	a.HeldToolID = new("item-151")
	tools := &corebattle.OrdinaryToolContext{DamageContext: *ctx.Callback.Damage}
	// A room library's job78 room: treasure retry can reach the unopened box.
	jobEnc := &corebattle.JobEncounterContext{DamageContext: *ctx.Callback.Damage, Room: &corebattle.JobRoomContext{
		ActorID: "a", NormalStage: true, Floor: treasureFloor, TreasureIDs: []string{"box-1"},
		Validate: func(string) error { return nil },
		Apply:    func(string) (corebattle.TargetContext, error) { return corebattle.TargetContext{}, nil },
	}}
	ctx.Definitions.RegisterPlayerCallbacks(skill.PlayerCallbackContexts{
		BaseGuard:         &corebattle.BaseGuardContext{DamageContext: *ctx.Callback.Damage},
		BasicMagic:        &corebattle.BasicMagicContext{DamageContext: *ctx.Callback.Damage},
		ProtectiveMagic:   &corebattle.ProtectiveMagicContext{DamageContext: *ctx.Callback.Damage},
		Transformations:   &corebattle.TransformationContext{EffectContext: corebattle.EffectContext{RequesterGender: "m"}},
		Revival:           &corebattle.RevivalContext{},
		Books:             &corebattle.BookContext{DamageContext: *ctx.Callback.Damage},
		Roster:            &corebattle.RosterContext{DamageContext: *ctx.Callback.Damage},
		Tools:             tools,
		JobEncounters:     jobEnc,
		JobAssets:         &corebattle.JobAssetContext{DamageContext: *ctx.Callback.Damage},
		TreatmentMischief: &corebattle.TreatmentMischiefContext{DamageContext: *ctx.Callback.Damage},
		MachineFamiliar:   &corebattle.MachineFamiliarContext{DamageContext: *ctx.Callback.Damage},
		SongDanceDrain:    &corebattle.SongDanceDrainContext{DamageContext: *ctx.Callback.Damage},
		LateBreathSong:    &corebattle.LateBreathSongContext{DamageContext: *ctx.Callback.Damage},
		DualAgility:       &corebattle.DualAgilityContext{DamageContext: *ctx.Callback.Damage},
		Status:            &corebattle.StatusContext{EffectContext: ctx.Callback.Damage.EffectContext},
	}, 2)
	ctx.Callback.Assets = &corebattle.JobAssets{RequesterID: "a", Wallet: 100, HeldToolID: new("item-151"), HelperToolIDs: []int{}, AddWallet: func(x, y int) (int, error) { return x + y, nil }}
	ctx.Definitions.RegisterOrdinaryTools(tools)

	choices, err := r.DiscoverOperations(Command{ActorID: "a"}, ctx, chestRoom)
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"job-78-entry-1", "job-81-entry-1", "job-78-entry-6", "tool"} {
		wantTyped := action == "job-78-entry-1"
		if !slices.ContainsFunc(choices, func(c OperationChoice) bool { return c.Action == action && !c.Gated && c.TypedTarget == wantTyped }) {
			t.Fatalf("expected ungated %s (typedTarget=%v) in treasure choices: %+v", action, wantTyped, choices)
		}
	}

	for _, tc := range []struct {
		name, action, target, input, wantEntry, wantTarget string
		wantErr                                            error
	}{
		{"valuation by box ID", "job-78-entry-1", "box-1", "", "job-78-entry-1", "box-1", nil},
		{"valuation by party member ID", "job-78-entry-1", "a", "", "job-78-entry-1", "a", nil},
		{"valuation with empty target", "job-78-entry-1", "", "", "job-78-entry-1", "", nil},
		{"reward search by item ID", "job-78-entry-1", "item-001", "", "job-78-entry-1", "item-001", nil},
		{"reward search by typed item name", "job-78-entry-1", itemName("item-001"), "", "job-78-entry-1", "item-001", nil},
		{"reward search keeps unknown typed name", "job-78-entry-1", "ないもの", "", "job-78-entry-1", "ないもの", nil},
		{"reward search treats opened box ID as unmatched text", "job-78-entry-1", "box-2", "", "job-78-entry-1", "box-2", nil},
		{"content inspection by box ID", "job-81-entry-1", "box-1", "", "job-81-entry-1", "box-1", nil},
		{"content inspection rejects opened box", "job-81-entry-1", "box-2", "", "", "", ErrConflict},
		{"tool151 inspection", "tool", "", "", "tool-151", "", nil},
		{"job78.6 by box ID", "job-78-entry-6", "box-1", "", "job-78-entry-6", "box-1", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := r.parseOperation(Command{ActorID: "a", Action: tc.action, TargetID: tc.target, Input: tc.input}, ctx, chestRoom)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("got err=%v want %v", err, tc.wantErr)
			}
			if err == nil && (got.First.EntryID != tc.wantEntry || got.First.TargetID != tc.wantTarget) {
				t.Fatalf("got %+v want entry=%s target=%s", got.First, tc.wantEntry, tc.wantTarget)
			}
		})
	}
}

func TestNormalStockLevelBindsTypedSelection(t *testing.T) {
	r, ctx := operationFixture()
	r.Actor("c").HP = 0
	ctx.Requester = &corecharacter.Character{Level: 1, Experience: 10}
	got, err := r.parseOperation(Command{ActorID: "a", Action: StockLevelAction}, ctx, nil)
	if err != nil || got.Kind != OperationBattle || got.First.EntryID != StockLevelAction || got.First.Cost != 0 || got.Second != nil {
		t.Fatalf("stock selection: %+v, %v", got, err)
	}
	choices, err := r.DiscoverOperations(Command{ActorID: "a"}, ctx, nil)
	if err != nil || !slices.ContainsFunc(choices, func(c OperationChoice) bool { return c.Action == StockLevelAction && !c.Gated }) {
		t.Fatalf("stock discovery: %+v, %v", choices, err)
	}
}

func TestNormalOperationSourceKeysCoverRegisteredTablePositions(t *testing.T) {
	_, ctx := operationFixture()
	for job, table := range ctx.Definitions.Invocations.JobTables {
		for _, variant := range table.Variants {
			for _, entry := range variant {
				if entry.ID != "job-82-entry-0" && skill.EntrySourceKey(entry.ID, false) == "" {
					t.Errorf("job %d entry %s missing its source name key", job, entry.ID)
				}
			}
		}
	}
}

func TestParseEntryPerEntryTargetRules(t *testing.T) {
	noop := corebattle.CallbackDefinition{
		Validate: func(*corebattle.LifetimeState, *corebattle.CallbackContext) error { return nil },
		Execute:  func(*corebattle.LifetimeState, *corebattle.CallbackContext, random.Generator) error { return nil },
	}
	setup := func(t *testing.T, change func(*State, *corebattle.LifetimeActor)) (*State, OperationContext) {
		t.Helper()
		r, ctx := operationFixture()
		a := r.Actor("a")
		a.Jobs = corebattle.BattleJobs{JobID: "job-50", SP: 200, OldJobID: "job-86", OldSP: 200}
		a.MP, a.MaxMP = 200, 200
		a.ItemDefinitionIDs = []string{"item-158"}
		for _, id := range []string{"job-50-entry-7", "job-86-entry-0", "job-86-entry-3", "job-86-entry-5", "tool-1", "tool-83"} {
			ctx.Definitions.Invocations.Entries[id] = noop
		}
		if change != nil {
			change(r, a)
		}
		return r, ctx
	}

	for _, tc := range []struct {
		name                             string
		change                           func(*State, *corebattle.LifetimeActor)
		cmd                              Command
		wantEntry, wantTarget, wantInput string
		wantArgs                         []string
		wantErr                          error
	}{
		{
			name:      "job50 typed stored item and participant input",
			cmd:       Command{ActorID: "a", Action: "job-50-entry-7", TargetID: "item-001", Input: "b"},
			wantEntry: "job-50-entry-7", wantTarget: "item-001", wantInput: "b", wantArgs: []string{"item-001", "b"},
		},
		{
			name:    "job50 typed non-selector tool rejects unknown input",
			cmd:     Command{ActorID: "a", Action: "job-50-entry-7", TargetID: "item-001", Input: "unknown"},
			wantErr: ErrConflict,
		},
		{
			name:      "job50 typed selector tool keeps raw input",
			cmd:       Command{ActorID: "a", Action: "job-50-entry-7", TargetID: "item-083", Input: "5"},
			wantEntry: "job-50-entry-7", wantTarget: "item-083", wantInput: "5", wantArgs: []string{"item-083", "5"},
		},
		{
			name:      "job50 typed empty target with participant input keeps leading empty arg",
			cmd:       Command{ActorID: "a", Action: "job-50-entry-7", Input: "b"},
			wantEntry: "job-50-entry-7", wantInput: "b", wantArgs: []string{"", "b"},
		},
		{
			name:      "job86.0 typed target",
			cmd:       Command{ActorID: "a", Action: "job-86-entry-0", TargetID: "item-170"},
			wantEntry: "job-86-entry-0", wantTarget: "item-170", wantArgs: []string{"item-170"},
		},
		{
			name:      "job86.0 typed input omits empty target from args",
			cmd:       Command{ActorID: "a", Action: "job-86-entry-0", Input: "item-170"},
			wantEntry: "job-86-entry-0", wantInput: "item-170", wantArgs: []string{"item-170"},
		},
		{
			name:    "job86.0 typed rejects both target and input",
			cmd:     Command{ActorID: "a", Action: "job-86-entry-0", TargetID: "item-170", Input: "item-171"},
			wantErr: ErrConflict,
		},
		{
			name:      "job86.3 typed input omits empty target from args",
			cmd:       Command{ActorID: "a", Action: "job-86-entry-3", Input: "item-170"},
			wantEntry: "job-86-entry-3", wantInput: "item-170", wantArgs: []string{"item-170"},
		},
		{
			name:    "job86.3 typed rejects both target and input",
			cmd:     Command{ActorID: "a", Action: "job-86-entry-3", TargetID: "item-170", Input: "item-171"},
			wantErr: ErrConflict,
		},
		{
			name:      "job86.5 typed resolves target and input participants",
			cmd:       Command{ActorID: "a", Action: "job-86-entry-5", TargetID: "a", Input: "b"},
			wantEntry: "job-86-entry-5", wantTarget: "a", wantInput: "b", wantArgs: []string{"a", "b"},
		},
		{
			name:    "job86.5 typed rejects unknown target",
			cmd:     Command{ActorID: "a", Action: "job-86-entry-5", TargetID: "unknown", Input: "b"},
			wantErr: ErrConflict,
		},
		{
			name:    "job86.5 typed rejects unknown input",
			cmd:     Command{ActorID: "a", Action: "job-86-entry-5", TargetID: "a", Input: "unknown"},
			wantErr: ErrConflict,
		},
		{
			name:      "selector held tool typed input",
			change:    func(_ *State, a *corebattle.LifetimeActor) { a.HeldToolID = new("item-083") },
			cmd:       Command{ActorID: "a", Action: "tool", Input: "5"},
			wantEntry: "tool-83", wantInput: "5", wantArgs: []string{"5"},
		},
		{
			name:    "selector held tool typed rejects target",
			change:  func(_ *State, a *corebattle.LifetimeActor) { a.HeldToolID = new("item-083") },
			cmd:     Command{ActorID: "a", Action: "tool", TargetID: "5"},
			wantErr: ErrConflict,
		},
		{
			name:      "selector held tool typed empty input",
			change:    func(_ *State, a *corebattle.LifetimeActor) { a.HeldToolID = new("item-083") },
			cmd:       Command{ActorID: "a", Action: "tool"},
			wantEntry: "tool-83",
		},
		{
			name:      "non-selector held tool typed resolves participant target",
			change:    func(_ *State, a *corebattle.LifetimeActor) { a.HeldToolID = new("item-001") },
			cmd:       Command{ActorID: "a", Action: "tool", TargetID: "b"},
			wantEntry: "tool-1", wantTarget: "b", wantArgs: []string{"b"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, ctx := setup(t, tc.change)
			got, err := r.parseOperation(tc.cmd, ctx, nil)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("got err=%v want %v (op=%+v)", err, tc.wantErr, got)
			}
			if err != nil {
				return
			}
			if got.First.EntryID != tc.wantEntry || got.First.TargetID != tc.wantTarget || got.First.Input != tc.wantInput || !slices.Equal(got.First.Arguments, tc.wantArgs) {
				t.Fatalf("got %+v want entry=%q target=%q input=%q args=%v", got.First, tc.wantEntry, tc.wantTarget, tc.wantInput, tc.wantArgs)
			}
		})
	}
}

func TestDiscoverAndExecuteWeaponSealAndEquippedExtensions(t *testing.T) {
	setup := func(t *testing.T, configure func(*State)) (*State, OperationContext, *corebattle.LifetimeState, *Effects) {
		t.Helper()
		r := &State{Round: 1, LeaderID: "a", Roster: []string{"a", "b"}, Enemies: []string{"c"}, Battle: corebattle.LifetimeState{Actors: []corebattle.LifetimeActor{
			{Participant: corebattle.Participant{ID: "a", Name: "Alice", TeamID: "party", HP: 100, MaxHP: 100, MP: 120, MaxMP: 120, Attack: 40, Defense: 20, Agility: 30, Gear: &corebattle.BattleGearStats{WeaponID: "weapon-36"}}, Hit: 100, Tension: 1},
			{Participant: corebattle.Participant{ID: "b", Name: "Bob", TeamID: "party", HP: 100, MaxHP: 100, Gear: &corebattle.BattleGearStats{}}},
			{Participant: corebattle.Participant{ID: "c", Name: "Enemy", TeamID: "enemy", HP: 100, MaxHP: 100, Gear: &corebattle.BattleGearStats{}}, NPC: true},
		}}}
		configure(r)
		state, frame, inspection, err := r.ProjectCombat("a")
		if err != nil {
			t.Fatal(err)
		}
		level := 20
		seals := corebattle.WeaponSealTable{}
		var fx Effects
		requester := &corecharacter.Character{ID: "a", Level: level, Gender: corecharacter.GenderMale}
		rewards := defeatRewards(r, RoomCombat{}, *requester, 0, false, &fixedRNG{value: .5}, &fx)
		ports := newRunPorts(frame, &level, &seals, state.Fields.Current(), rewards, false, &fixedRNG{value: .5})
		ports.damage.Defeat = ports.defeat
		cb := ports.callbacks(RoomCombat{}, &state, requester, inspection, &ports.damage)
		var defs skill.BattleDefinitions
		defs.RegisterPlayerCallbacks(cb, len(frame.PartyIDs))
		ctx := OperationContext{
			Definitions: defs,
			Callback:    corebattle.CallbackContext{TargetContext: frame, Damage: &ports.damage, Status: ports.status, Defeat: ports.defeat, Inspection: inspection},
			Requester:   requester,
			Arithmetic:  cb.Arithmetic,
			Fields:      cb.Fields,
		}
		return r, ctx, &state, &fx
	}

	t.Run("weapon seal discovery and execution", func(t *testing.T) {
		r, ctx, state, _ := setup(t, func(r *State) {
			a := r.Actor("a")
			a.WeaponSeal = 7
			a.Jobs.OldSP = 90
		})
		choices, err := r.DiscoverOperations(Command{ActorID: "a"}, ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		idx := slices.IndexFunc(choices, func(c OperationChoice) bool { return c.Action == "seal-7-breath" })
		if idx < 0 || choices[idx].Gated {
			t.Fatalf("expected ungated seal-7-breath choice, got %+v", choices)
		}
		parsed, err := r.parseOperation(Command{ActorID: "a", Action: "seal-7-breath"}, ctx, nil)
		if err != nil {
			t.Fatalf("parseOperation seal-7-breath: %v", err)
		}
		bindRunAction(&parsed.First, ctx.Callback, ctx.Definitions)
		if err := parsed.First.Validate(state); err != nil {
			t.Fatalf("validate seal-7-breath: %v", err)
		}
		if _, err := parsed.First.Execute(state, &fixedRNG{value: .5}); err != nil {
			t.Fatalf("execute seal-7-breath: %v", err)
		}
		if state.Actors[2].HP >= 100 {
			t.Fatalf("expected seal-7-breath to damage enemy, got HP=%d", state.Actors[2].HP)
		}
	})

	t.Run("equipped extension discovery and execution with defeat", func(t *testing.T) {
		r, ctx, state, fx := setup(t, func(r *State) {
			r.Actor("a").ItemDefinitionIDs = []string{"item-248"}
			r.Actor("c").HP = 10
		})
		choices, err := r.DiscoverOperations(Command{ActorID: "a"}, ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		idx := slices.IndexFunc(choices, func(c OperationChoice) bool { return c.Action == "extension-248" })
		if idx < 0 || choices[idx].Gated {
			t.Fatalf("expected ungated extension-248 choice, got %+v", choices)
		}
		parsed, err := r.parseOperation(Command{ActorID: "a", Action: "extension-248", TargetID: "c"}, ctx, nil)
		if err != nil {
			t.Fatalf("parseOperation extension-248: %v", err)
		}
		bindRunAction(&parsed.First, ctx.Callback, ctx.Definitions)
		if err := parsed.First.Validate(state); err != nil {
			t.Fatalf("validate extension-248: %v", err)
		}
		if _, err := parsed.First.Execute(state, &fixedRNG{value: .5}); err != nil {
			t.Fatalf("execute extension-248: %v", err)
		}
		if state.Actors[2].HP != 0 || len(fx.Defeats) != 1 {
			t.Fatalf("expected extension-248 to defeat enemy through Death port, got HP=%d defeats=%d", state.Actors[2].HP, len(fx.Defeats))
		}
	})

	t.Run("extension-244 discovery and execution", func(t *testing.T) {
		r, ctx, state, _ := setup(t, func(r *State) {
			r.Actor("a").ItemDefinitionIDs = []string{"item-244"}
		})
		choices, err := r.DiscoverOperations(Command{ActorID: "a"}, ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		idx := slices.IndexFunc(choices, func(c OperationChoice) bool { return c.Action == "extension-244" })
		if idx < 0 || choices[idx].Gated {
			t.Fatalf("expected ungated extension-244 choice, got %+v", choices)
		}
		parsed, err := r.parseOperation(Command{ActorID: "a", Action: "extension-244"}, ctx, nil)
		if err != nil {
			t.Fatalf("parseOperation extension-244: %v", err)
		}
		bindRunAction(&parsed.First, ctx.Callback, ctx.Definitions)
		if err := parsed.First.Validate(state); err != nil {
			t.Fatalf("validate extension-244: %v", err)
		}
		if _, err := parsed.First.Execute(state, &fixedRNG{value: .1}); err != nil {
			t.Fatalf("execute extension-244: %v", err)
		}
		if !slices.ContainsFunc(state.Actors, func(a corebattle.LifetimeActor) bool { return a.RosterIdentity == "snow" }) {
			t.Fatalf("expected extension-244 to summon snow helper, got actors=%+v", state.Actors)
		}
	})
}
