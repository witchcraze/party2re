package skill

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/economy"
)

type catalogProbe struct {
	name  string
	state *corebattle.LifetimeState
	frame *corebattle.CallbackContext
}

func productionCatalog(npc bool) (corebattle.CallbackCatalog, []catalogProbe) {
	s, e := recoveryGemFixture(npc)
	for i := range s.Actors {
		a := &s.Actors[i]
		a.Gear, a.MaxMP, a.Agility = &corebattle.BattleGearStats{}, 200, 60
		a.Jobs.JobID, a.OriginalJobs.JobID = "job-01", "job-01"
	}
	maxHP := 1000
	transformations := &corebattle.TransformationContext{
		EffectContext:   e,
		RequesterGender: "m",
		AreaDamage: func(corebattle.TargetContext, float64, corebattle.CallbackCategory, bool, random.Generator) error {
			return nil
		},
	}
	transformations.Damage = func(corebattle.TargetContext, corebattle.TargetEffect, random.Generator) error { return nil }
	damage := corebattle.DamageContext{EffectContext: e, GuaranteedHit: true, Defeat: nativeDefeatContext(e.TargetContext)}
	reset := &damage.Defeat.EquipmentResetContext
	status := &corebattle.StatusContext{EffectContext: e, Defeat: damage.Defeat}
	shared := PlayerCallbackContexts{
		BaseGuard:           &corebattle.BaseGuardContext{DamageContext: damage, Status: status},
		Martial:             &corebattle.MartialContext{DamageContext: damage, Status: status},
		BasicMagic:          &corebattle.BasicMagicContext{DamageContext: damage},
		Incidental:          &corebattle.IncidentalJobContext{DamageContext: damage, Status: *status},
		BeastClone:          &corebattle.BeastCloneContext{DamageContext: damage, StatusDefeat: damage.Defeat},
		Ranged:              &corebattle.RangedContext{DamageContext: damage, Status: *status},
		SongDanceDrain:      &corebattle.SongDanceDrainContext{DamageContext: damage, Status: status},
		AdvancedMagic:       &corebattle.AdvancedMagicContext{DamageContext: damage, Status: *status},
		GuardianHealing:     &corebattle.GuardianHealingContext{DamageContext: damage},
		RecoilDarkState:     &corebattle.RecoilDarkStateContext{DamageContext: damage, RawDefeat: damage.Defeat},
		WeaponWeatherStance: &corebattle.WeaponWeatherStanceContext{DamageContext: damage, StatusDefeat: damage.Defeat},
		Roster:              &corebattle.RosterContext{DamageContext: damage, EnemyTeamID: "enemy", Death: damage.Defeat},
		Transformations:     transformations,
		MachineFamiliar:     &corebattle.MachineFamiliarContext{DamageContext: damage},
		JobAssets:           &corebattle.JobAssetContext{DamageContext: damage, DefeatContext: damage.Defeat},
		JobEncounters:       &corebattle.JobEncounterContext{DamageContext: damage, DefeatContext: damage.Defeat},
		Resources:           &damage,
		EquippedExtensions:  &corebattle.EquippedExtensionContext{DamageContext: damage, Death: damage.Defeat},
		Status:              status,
		Reset:               reset,
		Revival:             &corebattle.RevivalContext{TargetContext: e.TargetContext, Defeat: damage.Defeat, Deaths: status},
		Books:               &corebattle.BookContext{DamageContext: damage},
		TimeMixedMagic:      &corebattle.TimeMixedMagicContext{DamageContext: damage},
		ProtectiveMagic:     &corebattle.ProtectiveMagicContext{DamageContext: damage},
		CounterReset:        &corebattle.CounterResetContext{DamageContext: damage, StatusDefeat: damage.Defeat},
		HybridBreath:        &corebattle.HybridBreathContext{DamageContext: damage},
		TreatmentChance:     &corebattle.TreatmentChanceContext{DamageContext: damage, Status: *status},
		HighPower:           &corebattle.HighPowerContext{DamageContext: damage, EquipmentReset: reset},
		TreatmentMischief:   &corebattle.TreatmentMischiefContext{DamageContext: damage, Status: *status},
		ControlClimax:       &corebattle.ControlClimaxContext{DamageContext: damage},
		DuelCrown:           &corebattle.DuelCrownContext{DamageContext: damage},
		RitualDance:         &corebattle.RitualDanceContext{DamageContext: damage},
		DualAgility:         &corebattle.DualAgilityContext{DamageContext: damage, Status: status},
		LateBreathSong:      &corebattle.LateBreathSongContext{DamageContext: damage, Death: status},
		Fields:              &corebattle.NamedFieldContext{DamageContext: damage, Death: damage.Defeat},
		Arithmetic:          &corebattle.ArithmeticContext{Defeat: damage.Defeat},
		Tools:               &corebattle.OrdinaryToolContext{DamageContext: damage, EquipmentReset: reset, Death: damage.Defeat, OrdinaryToolInput: corebattle.OrdinaryToolInput{RequesterMaxHP: &maxHP}},
	}
	shared.JobAssets.Roster = shared.Roster
	held, durable := "", ""
	s.Actors[0].HeldToolID = &held
	frame := corebattle.CallbackContext{
		TargetContext: e.TargetContext,
		Damage:        &damage,
		Defeat:        damage.Defeat,
		Assets:        &corebattle.JobAssets{RequesterID: s.Actors[0].ID, Wallet: 100, HeldToolID: &durable, HelperToolIDs: []int{}, AddWallet: economy.SafeAdd, StoredTools: []corebattle.StoredTool{}},
	}
	var d BattleDefinitions
	if npc {
		d.RegisterNPCCallbacks(shared, &frame)
	} else {
		d.RegisterPlayerCallbacks(shared, 3)
		d.RegisterGemCallbacks(shared, &damage)
	}

	helperState := s
	helperState.Actors = slices.Clone(s.Actors)
	helperState.Actors = append(helperState.Actors, corebattle.LifetimeActor{
		Participant:    corebattle.Participant{ID: "helper-80", TeamID: "party", HP: 100, MaxHP: 100, Icon: "assets/images/placeholders/battle/helpers.svg#calling-80-1"},
		RosterIdentity: "calling-80",
	})
	helperFrame := frame
	helperFrame.PartyIDs = append(slices.Clone(frame.PartyIDs), "helper-80")

	npcState := s
	npcState.Actors = slices.Clone(s.Actors)
	npcState.Actors[0].NPC = true
	npcFrame := frame

	probes := []catalogProbe{
		{name: "calling-80", state: &helperState, frame: &helperFrame},
		{name: "npc", state: &npcState, frame: &npcFrame},
	}
	return d.Invocations, probes
}

func cloneCatalog(d corebattle.CallbackCatalog) corebattle.CallbackCatalog {
	return corebattle.CallbackCatalog{
		JobTables: maps.Clone(d.JobTables),
		Entries:   maps.Clone(d.Entries),
	}
}

func checkCatalogCompleteness(d corebattle.CallbackCatalog, probes []catalogProbe) ([]string, map[string]bool) {
	var errs []string
	delegated := make(map[string]bool)
	visited := make(map[string]bool)

	record := func(path, msg string) {
		errs = append(errs, fmt.Sprintf("%s: %s", path, msg))
	}

	var visitEntry func(id, path string)
	var visitInvocation func(op corebattle.CallbackInvocation, path string)
	var visitTable func(job int, kind, path string)

	visitTable = func(job int, kind, path string) {
		table, ok := d.JobTables[job]
		if !ok {
			record(path, fmt.Sprintf("missing job table %d", job))
			return
		}
		if len(table.Variants) == 0 {
			record(path, fmt.Sprintf("empty variants for job table %d", job))
			return
		}
		if len(table.Variants) > 1 && table.Select == nil {
			record(path, fmt.Sprintf("job table %d has %d variants without Select", job, len(table.Variants)))
		}
		for vIdx, entries := range table.Variants {
			vPath := fmt.Sprintf("%s -> job[%d].variant[%d]", path, job, vIdx)
			if len(entries) == 0 {
				record(vPath, "empty variant")
				continue
			}
			// The original random draw repeats until it finds a non-extended entry
			// (party2/lib/_skill.cgi:9773-9787).
			if job >= 1 && job <= 87 && job != 73 && !slices.ContainsFunc(entries, func(e corebattle.CallbackEntry) bool { return !e.Extended }) {
				record(vPath, "no non-extended entry")
			}
			if kind == "gem_secret_art_sky" {
				last := entries[len(entries)-1]
				if !last.Extended {
					continue
				}
				entries = entries[len(entries)-1:]
			} else if name, isCalling := callingCommandForTest(kind); isCalling {
				var first []corebattle.CallbackEntry
				for _, entry := range entries {
					if callingMatchForTest(entry, name) {
						first = []corebattle.CallbackEntry{entry}
						break
					}
				}
				entries = first
			}
			for _, entry := range entries {
				if (kind == "random" || kind == "job-79-random") && entry.Extended {
					continue
				}
				ePath := fmt.Sprintf("%s -> %s", vPath, entry.ID)
				if entry.ID == "" || entry.RequiredSP < 0 || entry.MPCost < 0 {
					record(ePath, "invalid entry metadata")
					continue
				}
				if def, exists := d.Entries[entry.ID]; exists && def.Invocation.Kind == "job-82-generated" && job != 82 {
					record(ePath, "job-82-generated entry outside job 82")
				}
				visitEntry(entry.ID, ePath)
			}
		}
	}

	visitInvocation = func(op corebattle.CallbackInvocation, path string) {
		switch op.Kind {
		case "entry":
			visitEntry(op.EntryID, fmt.Sprintf("%s -> entry(%s)", path, op.EntryID))
		case "random", "job-79-random":
			for job := 1; job <= 87; job++ {
				if job == 73 {
					continue
				}
				visitTable(job, op.Kind, fmt.Sprintf("%s -> %s", path, op.Kind))
			}
		case "job-82-generated":
			for job := 1; job < 87; job++ {
				if job == 73 || job == 82 {
					continue
				}
				visitTable(job, op.Kind, fmt.Sprintf("%s -> %s", path, op.Kind))
			}
		case "tool-84", "gem_secret_art_sky":
			jobs := []int{}
			for job := 1; job <= 87; job++ {
				if job != 73 {
					jobs = append(jobs, job)
				}
			}
			jobs = append(jobs, 300)
			for _, job := range sortedTableKeys(d.JobTables) {
				if job == 0 || job > 87 && job != 300 {
					jobs = append(jobs, job)
				}
			}
			for _, job := range jobs {
				visitTable(job, op.Kind, fmt.Sprintf("%s -> %s", path, op.Kind))
			}
		default:
			if _, ok := callingCommandForTest(op.Kind); !ok {
				record(path, fmt.Sprintf("unknown invocation kind %q", op.Kind))
				return
			}
			for job := 1; job <= 87; job++ {
				if corebattle.IsCallingJob(job) {
					visitTable(job, op.Kind, fmt.Sprintf("%s -> %s", path, op.Kind))
				}
			}
		}
	}

	visitEntry = func(id, path string) {
		def, ok := d.Entries[id]
		if !ok {
			record(path, fmt.Sprintf("missing entry %q", id))
			return
		}
		if def.Invocation.Kind != "" {
			if def.Execute != nil || def.Invocation.Kind == "entry" {
				record(path, fmt.Sprintf("malformed wrapper entry %q", id))
				return
			}
		} else if def.Execute == nil || def.Validate == nil {
			record(path, fmt.Sprintf("incomplete entry %q (nil Execute or Validate)", id))
			return
		}
		if visited[id] {
			return
		}
		visited[id] = true
		if def.Invocation.Kind != "" {
			visitInvocation(def.Invocation, path)
		}
		for _, child := range def.Children {
			visitInvocation(child, fmt.Sprintf("%s -> child(%s)", path, child.Kind))
		}
		if def.Delegates != nil {
			for _, probe := range probes {
				for _, child := range def.Delegates(probe.state, probe.frame) {
					delegated[id] = true
					visitInvocation(child, fmt.Sprintf("%s -> delegate[%s](%s)", path, probe.name, child.Kind))
				}
			}
		}
	}

	// Verify required player tables exist and have non-extended entries.
	required := []int{0, 300}
	for job := 1; job <= 87; job++ {
		if job != 73 {
			required = append(required, job)
		}
	}
	for _, job := range required {
		if _, ok := d.JobTables[job]; !ok {
			record(fmt.Sprintf("job[%d]", job), "missing required job table")
		}
	}
	for _, job := range sortedTableKeys(d.JobTables) {
		visitTable(job, "table", fmt.Sprintf("job[%d]", job))
	}
	entryIDs := make([]string, 0, len(d.Entries))
	for id := range d.Entries {
		entryIDs = append(entryIDs, id)
	}
	slices.Sort(entryIDs)
	for _, id := range entryIDs {
		visitEntry(id, fmt.Sprintf("entry(%s)", id))
	}
	return errs, delegated
}

func sortedTableKeys(tables map[int]corebattle.CallbackTable) []int {
	keys := make([]int, 0, len(tables))
	for k := range tables {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func callingCommandForTest(kind string) (string, bool) {
	switch kind {
	case "gem_call_summon":
		return "summon", true
	case "gem_order_flee":
		return "dismiss", true
	case "gem_order_attack":
		return "attack", true
	case "gem_order_finisher":
		return "special", true
	case "gem_order_defend":
		return "defend", true
	case "gem_order_special_sky":
		return "", true
	}
	return "", false
}

func callingMatchForTest(entry corebattle.CallbackEntry, name string) bool {
	if name != "" {
		return entry.Name == name
	}
	switch entry.Name {
	case "summon", "dismiss", "attack", "special", "defend":
		return false
	}
	return !entry.Extended
}

func TestProductionCatalogCompleteness(t *testing.T) {
	for _, tc := range []struct {
		name string
		npc  bool
	}{
		{"player", false},
		{"npc", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			catalog, probes := productionCatalog(tc.npc)
			errs, delegated := checkCatalogCompleteness(catalog, probes)
			if len(errs) > 0 {
				t.Fatalf("%s catalog incomplete (%d errors):\n%s", tc.name, len(errs), strings.Join(errs, "\n"))
			}
			var missed []string
			for id, def := range catalog.Entries {
				if def.Delegates != nil && !delegated[id] {
					missed = append(missed, id)
				}
			}
			slices.Sort(missed)
			if len(missed) > 0 {
				t.Fatalf("%s probe did not exercise delegates for: %s", tc.name, strings.Join(missed, ", "))
			}
			if len(delegated) == 0 {
				t.Fatalf("%s probe exercised no delegates", tc.name)
			}
			if !tc.npc {
				required := []string{"extension-244"}
				for _, entry := range corebattle.WeaponSealEntries() {
					required = append(required, entry.ID)
				}
				for _, entry := range corebattle.EquippedExtensionEntries() {
					required = append(required, entry.ID)
				}
				for _, id := range required {
					if _, ok := catalog.Entries[id]; !ok {
						t.Fatalf("player catalog missing %s", id)
					}
				}
			}
		})
	}
}

func TestCatalogCompletenessDetectsBrokenCopy(t *testing.T) {
	base, probes := productionCatalog(false)

	t.Run("missing_table_entry", func(t *testing.T) {
		copy := cloneCatalog(base)
		delete(copy.Entries, "job-1-entry-0")
		errs, _ := checkCatalogCompleteness(copy, probes)
		if !slices.ContainsFunc(errs, func(msg string) bool {
			return strings.Contains(msg, "job[1]") && strings.Contains(msg, "job-1-entry-0")
		}) {
			t.Fatalf("expected error naming job[1] and job-1-entry-0, got:\n%s", strings.Join(errs, "\n"))
		}
	})

	t.Run("missing_child", func(t *testing.T) {
		copy := cloneCatalog(base)
		def := copy.Entries["job-1-entry-0"]
		def.Children = []corebattle.CallbackInvocation{{Kind: "entry", EntryID: "missing-child"}}
		copy.Entries["job-1-entry-0"] = def
		errs, _ := checkCatalogCompleteness(copy, probes)
		if !slices.ContainsFunc(errs, func(msg string) bool {
			return strings.Contains(msg, "job-1-entry-0") && strings.Contains(msg, "missing-child")
		}) {
			t.Fatalf("expected error naming job-1-entry-0 and missing-child, got:\n%s", strings.Join(errs, "\n"))
		}
	})

	t.Run("missing_delegate", func(t *testing.T) {
		copy := cloneCatalog(base)
		def := copy.Entries["job-1-entry-0"]
		def.Delegates = func(*corebattle.LifetimeState, *corebattle.CallbackContext) []corebattle.CallbackInvocation {
			return []corebattle.CallbackInvocation{{Kind: "entry", EntryID: "missing-delegate"}}
		}
		copy.Entries["job-1-entry-0"] = def
		errs, _ := checkCatalogCompleteness(copy, probes)
		if !slices.ContainsFunc(errs, func(msg string) bool {
			return strings.Contains(msg, "job-1-entry-0") && strings.Contains(msg, "missing-delegate")
		}) {
			t.Fatalf("expected error naming job-1-entry-0 and missing-delegate, got:\n%s", strings.Join(errs, "\n"))
		}
	})

	t.Run("all_extended_job_table", func(t *testing.T) {
		copy := cloneCatalog(base)
		copy.JobTables[1] = corebattle.CallbackTable{
			Variants: [][]corebattle.CallbackEntry{{{ID: "job-1-entry-0", Extended: true}}},
		}
		errs, _ := checkCatalogCompleteness(copy, probes)
		if !slices.ContainsFunc(errs, func(msg string) bool {
			return strings.Contains(msg, "job[1]") && strings.Contains(msg, "no non-extended entry")
		}) {
			t.Fatalf("expected error rejecting all-extended job[1], got:\n%s", strings.Join(errs, "\n"))
		}
	})
}
