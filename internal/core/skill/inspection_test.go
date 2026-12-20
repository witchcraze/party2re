package skill

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// ff97fc5:_skill.cgi:1306–1323,1471–1499,1818–1824,6018–6114,
// 6480–6499 and _data.cgi:1641–1675. Content is frozen native definition data.
func TestInspectionEntriesContentAndFlavor(t *testing.T) {
	entries := corebattle.InspectionEntries()
	if len(entries) != 6 {
		t.Fatal(entries)
	}
	for i, row := range []struct {
		id     string
		sp, mp int
	}{
		{"job-7-entry-4", 20, 0}, {"job-9-entry-4", 20, 0}, {"job-9-entry-6", 50, 1},
		{"job-16-entry-1", 10, 2}, {"job-78-entry-1", 15, 0}, {"job-81-entry-1", 30, 0},
	} {
		if e := entries[i]; e.ID != row.id || e.RequiredSP != row.sp || e.MPCost != row.mp || e.Extended {
			t.Fatal(e, row)
		}
	}
	for _, id := range []string{"job-7-entry-4", "job-9-entry-4", "job-81-entry-1", "tool-151"} {
		for _, empty := range []bool{false, true} {
			s, c, d := ordinaryToolFixture()
			c.Inspection["enemy"] = corebattle.InspectionContent{Treasure: true, Empty: empty, DefinitionID: "item-200", Price: 5000}
			want := corebattle.Narration{Kind: corebattle.NarrateInspectContent, Target: "enemy", Item: "item-200"}
			if id == "tool-151" {
				want.Kind = corebattle.NarrateInspectBox
			}
			if empty {
				want.Item = ""
			}
			if got := executeOrdinaryTool(t, &s, c, d, id, []string{"enemy", "tail"}); !slices.Equal(got, []corebattle.Narration{want}) {
				t.Fatal(id, got)
			}
			if s.Actors[1].HP != 1000 || len(s.Actors[0].ConsumedItems) != 0 {
				t.Fatal(s.Actors)
			}
		}
		for flavor := range 8 {
			s, c, d := ordinaryToolFixture()
			got := executeOrdinaryTool(t, &s, c, d, id, []string{"enemy"}, float64(flavor)/8)
			if !slices.Equal(got, []corebattle.Narration{{Kind: corebattle.NarrateInspectScent, Target: "enemy", Amount: flavor}}) {
				t.Fatal(id, got)
			}
		}
	}
}

func TestInspectionFallbackIncludesFallenAndStatsUseBaselines(t *testing.T) {
	for _, id := range []string{"job-7-entry-4", "job-9-entry-4", "job-81-entry-1", "job-9-entry-6", "job-16-entry-1"} {
		for _, target := range []string{"", "invalid", "fallen"} {
			s, c, d := ordinaryToolFixture()
			s.Actors[2].Attack = 999
			s.Actors[2].MaxHP = 200
			draws := []float64{}
			if target != "fallen" {
				draws = append(draws, .99)
			}
			stats := id == "job-9-entry-6" || id == "job-16-entry-1"
			if !stats {
				draws = append(draws, .99)
			}
			result := executeOrdinaryTool(t, &s, c, d, id, []string{target, "tail"}, draws...)
			if len(result) != 1 || result[0].Target != "fallen" {
				t.Fatal(id, target, result)
			}
			fact := result[0]
			if stats && (fact.Kind != corebattle.NarrateInspectStats || *fact.Stats != (corebattle.InspectedStats{HP: 0, MaxHP: 200, MP: s.Actors[2].MP, MaxMP: 100, Base: s.Actors[2].BaseStats})) {
				t.Fatal(fact)
			}
			if !stats && (fact.Kind != corebattle.NarrateInspectScent || fact.Amount != 7) {
				t.Fatal(fact)
			}
		}
	}
	// Existing enemies are inspected directly, without wrong-side fallback.
	for _, id := range []string{"job-9-entry-6", "job-16-entry-1"} {
		s, c, d := ordinaryToolFixture()
		result := executeOrdinaryTool(t, &s, c, d, id, []string{"enemy"})
		if len(result) != 1 || result[0].Target != "enemy" {
			t.Fatal(result)
		}
	}
}

func TestInspectionToolTenCapAndNoLoot(t *testing.T) {
	s, c, d := ordinaryToolFixture()
	c.EnemyIDs = nil
	s.Actors = s.Actors[:1]
	c.PartyIDs = []string{"self"}
	for i := range 12 {
		a := s.Actors[0]
		a.ID, a.TeamID = fmt.Sprintf("chest-%d", i), "enemy"
		s.Actors = append(s.Actors, a)
		c.EnemyIDs = append(c.EnemyIDs, a.ID)
		c.Inspection[a.ID] = corebattle.InspectionContent{Treasure: true, Empty: i == 0, DefinitionID: fmt.Sprintf("item-%d", i), Price: 999}
	}
	before := s
	delete(c.Inspection, "chest-10")
	delete(c.Inspection, "chest-11")
	result := executeOrdinaryTool(t, &s, c, d, "tool-151", nil)
	if len(result) != 10 || result[0].Item != "" || result[9].Target != "chest-9" || result[9].Item != "item-9" || !reflect.DeepEqual(s, before) {
		t.Fatal(result, s)
	}
}

func TestInspectionValuationThresholdsAndBranches(t *testing.T) {
	for _, row := range []struct{ price, band int }{{0, 0}, {999, 0}, {1000, 1}, {4999, 1}, {5000, 2}, {9999, 2}, {10000, 3}, {14999, 3}, {15000, 4}, {19999, 4}, {20000, 5}} {
		s, c, d := ordinaryToolFixture()
		c.Inspection["enemy"] = corebattle.InspectionContent{Treasure: true, Empty: row.price == 0, DefinitionID: "item-200", Price: row.price}
		want := []corebattle.Narration{{Kind: corebattle.NarrateInspectValue, Target: "enemy", Amount: row.band}}
		if got := executeOrdinaryTool(t, &s, c, d, "job-78-entry-1", []string{"enemy"}); !slices.Equal(got, want) {
			t.Fatal(row, got)
		}
		// Omitted selector first draws a member and then values its chest.
		if got := executeOrdinaryTool(t, &s, c, d, "job-78-entry-1", nil, .4); !slices.Equal(got, want) {
			t.Fatal(row, got)
		}
	}
	s, c, d := ordinaryToolFixture()
	other := s.Actors[1]
	other.ID = "other"
	s.Actors = append(s.Actors, other)
	c.EnemyIDs = append(c.EnemyIDs, "other")
	// Search includes nonchest enemies; an enemy selector is searched by name.
	for _, target := range []string{"enemy", "other"} {
		c.Inspection[target] = corebattle.InspectionContent{DefinitionID: "weapon-1", Price: 100}
	}
	for _, row := range []struct {
		selector string
		want     corebattle.Narration
	}{
		{"weapon-1", corebattle.Narration{Kind: corebattle.NarrateSearchFound, Item: "weapon-1"}},
		{"invalid", corebattle.Narration{Kind: corebattle.NarrateSearchMissing, Item: "invalid"}},
		{"enemy", corebattle.Narration{Kind: corebattle.NarrateSearchMissing, Target: "enemy"}},
	} {
		if got := executeOrdinaryTool(t, &s, c, d, "job-78-entry-1", []string{row.selector}); !slices.Equal(got, []corebattle.Narration{row.want}) {
			t.Fatal(row, got)
		}
	}
	for _, selector := range []string{"self", "fallen", "", "  "} {
		draws := []float64{.5}
		if selector == "" || selector == "  " {
			draws = []float64{.6, .5}
		}
		result := executeOrdinaryTool(t, &s, c, d, "job-78-entry-1", []string{selector}, draws...)
		if len(result) != 1 || result[0].Kind != corebattle.NarrateInspectCharacter || result[0].Amount != 4 {
			t.Fatal(selector, result)
		}
	}
	// A treasure selector wins over nonparty item search, without any draw.
	c.Inspection["enemy"] = corebattle.InspectionContent{Treasure: true, Empty: true}
	result := executeOrdinaryTool(t, &s, c, d, "job-78-entry-1", []string{"enemy"})
	if len(result) != 1 || result[0].Kind != corebattle.NarrateInspectValue || result[0].Amount != 0 {
		t.Fatal(result)
	}
}

func TestInspectionCallbackContextOverlayPreservesPortDefaults(t *testing.T) {
	s, c, d := ordinaryToolFixture()
	c.Inspection["enemy"] = corebattle.InspectionContent{Treasure: true, Empty: true}
	f := corebattle.CallbackContext{
		TargetContext: c.TargetContext,
		Arguments:     []string{"enemy"},
		Inspection: map[string]corebattle.InspectionContent{
			"enemy": {Treasure: true, DefinitionID: "item-200", Price: 15000},
		},
	}
	ops, err := d.InvocationAction(&s, &f, []string{"job-78-entry-1"}, noArithmeticDraws{t})
	if err != nil || !c.Inspection["enemy"].Empty {
		t.Fatalf("overlay mutated port defaults during validation: ops=%+v err=%v c=%+v", ops, err, c.Inspection)
	}
	if err := s.ApplyInvocations(&f, d.Invocations, ops, noArithmeticDraws{t}); err != nil {
		t.Fatal(err)
	}
	if got := s.TakeNarration(); len(got) != 1 || got[0].Kind != corebattle.NarrateInspectValue || got[0].Amount != 4 {
		t.Fatalf("unexpected overlay inspection result: %+v", got)
	}
}

func TestInspectionCallbackContextEmptyPlaceholderPreservesExistingRewards(t *testing.T) {
	s, c, d := ordinaryToolFixture()
	c.Inspection["enemy"] = corebattle.InspectionContent{DefinitionID: "weapon-1", Price: 100}
	chest := s.Actors[1]
	chest.ID = "box-1"
	s.Actors = append(s.Actors, chest)
	c.EnemyIDs = append(c.EnemyIDs, "box-1")
	c.Inspection["box-1"] = corebattle.InspectionContent{Treasure: true, DefinitionID: "item-1", Price: 50}

	f := corebattle.CallbackContext{
		TargetContext: c.TargetContext,
		Arguments:     []string{"weapon-1"},
		Inspection: map[string]corebattle.InspectionContent{
			"self":   {Empty: true},
			"enemy":  {Empty: true}, // Non-box placeholder such as ProjectCombat produces.
			"fallen": {Empty: true},
			"box-1":  {Treasure: true, Empty: true}, // Explicit empty chest still updates.
		},
	}
	ops, err := d.InvocationAction(&s, &f, []string{"job-78-entry-1"}, noArithmeticDraws{t})
	if err != nil {
		t.Fatalf("unexpected validation error: %v", err)
	}
	if err := s.ApplyInvocations(&f, d.Invocations, ops, noArithmeticDraws{t}); err != nil {
		t.Fatal(err)
	}
	if got := s.TakeNarration(); len(got) != 1 || got[0].Kind != corebattle.NarrateSearchFound {
		t.Fatalf("expected enemy reward search hit, got %+v", got)
	}
	if got := c.Inspection["enemy"]; got.DefinitionID != "weapon-1" || got.Empty {
		t.Fatalf("ordinary enemy inspection overwritten: %+v", got)
	}
	if got := c.Inspection["box-1"]; !got.Treasure || !got.Empty {
		t.Fatalf("explicit empty chest overlay did not apply: %+v", got)
	}
}

func TestInspectionSearchEmptyTarget(t *testing.T) {
	// Missing when no EnemyIDs entry is empty.
	s, c, d := ordinaryToolFixture()
	c.Inspection["enemy"] = corebattle.InspectionContent{Treasure: true, DefinitionID: "weapon-1", Price: 100}
	if got := executeOrdinaryTool(t, &s, c, d, "job-78-entry-1", []string{"からっぽ"}); !slices.Equal(got, []corebattle.Narration{{Kind: corebattle.NarrateSearchMissing, Item: "からっぽ"}}) {
		t.Fatalf("expected missing when no entry is empty, got %+v", got)
	}

	// Found when an empty treasure chest or drop-less enemy is present in EnemyIDs;
	// non-empty DefinitionID on an empty entry still does not match item search.
	for _, tc := range []struct {
		name    string
		content corebattle.InspectionContent
	}{
		{"empty chest", corebattle.InspectionContent{Treasure: true, Empty: true, DefinitionID: "weapon-1"}},
		{"drop-less enemy", corebattle.InspectionContent{Treasure: false, Empty: true, DefinitionID: "weapon-1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, c, d := ordinaryToolFixture()
			other := s.Actors[1]
			other.ID = "other"
			s.Actors = append(s.Actors, other)
			c.EnemyIDs = append(c.EnemyIDs, "other")
			c.Inspection["enemy"] = corebattle.InspectionContent{DefinitionID: "item-1", Price: 50}
			c.Inspection["other"] = tc.content

			if got := executeOrdinaryTool(t, &s, c, d, "job-78-entry-1", []string{"からっぽ"}); !slices.Equal(got, []corebattle.Narration{{Kind: corebattle.NarrateSearchFound, Item: "からっぽ"}}) {
				t.Fatalf("expected found for からっぽ, got %+v", got)
			}
			if got := executeOrdinaryTool(t, &s, c, d, "job-78-entry-1", []string{"weapon-1"}); !slices.Equal(got, []corebattle.Narration{{Kind: corebattle.NarrateSearchMissing, Item: "weapon-1"}}) {
				t.Fatalf("expected empty entry DefinitionID not to match, got %+v", got)
			}
		})
	}
}
