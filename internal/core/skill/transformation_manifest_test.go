package skill

import (
	"errors"
	"reflect"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/random"
)

// Independent source vectors at ff97fc5:_skill.cgi. Each row binds the full
// intrinsic body, not merely availability of its damage/stat descendant.
func TestTransformationManifestIntrinsicResults(t *testing.T) {
	for _, tc := range []struct {
		id, span, name, label string
		job, pos, sp, mp      int
		draws                 []float64
	}{
		{"job-36-copy", "2946–2964", "copy-form", "姿写し", 36, 4, 100, 50, nil},
		{"job-79-breath", "6279–6287", "wing-shift", "翼形変化", 79, 3, 77, 21, nil},
		{"job-79-speed", "6288–6292", "wing-release", "翼形解除", 79, 3, 77, 21, nil},
		{"job-82-form", "6596–6610", "form-change", "フォームチェンジ", 82, 6, 111, 10, nil},
		{"job-300-tune", "7470–7475", "mechanical-tune", "カラクリスーパーチューン", 300, 0, 0, 30, []float64{0, .99}},
		{"job-300-strike", "7480–7486", "piercing-strike", "エクスカラクリバー", 300, 1, 0, 48, nil},
		{"job-300-burst", "7491–7515", "mechanical-burst", "カラクリブラスター", 300, 2, 0, 99, []float64{0, 0}},
		{"job-300-form", "7520–7530", "form-change", "フォームチェンジ", 300, 3, 0, 0, nil},
	} {
		t.Run(tc.id, func(t *testing.T) {
			s, c, d := transformationRegistryFixture()
			a := &s.Actors[0]
			if tc.job == 300 {
				a.Jobs.JobID = "job-300"
			}
			s.Actors[2].Temporary = corebattle.TemporaryStrongDefense
			calls := 0
			c.AreaDamage = func(ctx corebattle.TargetContext, power float64, category corebattle.CallbackCategory, direct bool, _ random.Generator) error {
				calls++
				if ctx.ActorID != "self" || power != 150 || category != corebattle.CategoryBreath || !direct {
					t.Fatal(tc.span, ctx, power, category, direct)
				}
				return nil
			}
			c.Damage = func(ctx corebattle.TargetContext, e corebattle.TargetEffect, _ random.Generator) error {
				calls++
				power, category := 200.0, corebattle.CategoryBreath
				if tc.id == "job-300-strike" {
					power, category = 100, corebattle.CategoryPhysical
					if s.Actors[2].Temporary != "" {
						t.Fatal("strike did not clear temporary")
					}
					s.Actors[2].Temporary = corebattle.TemporaryDefense
				}
				if e.TargetID != "enemy" || e.Category != category || e.Payload.Number != power || !reflect.DeepEqual(e.Arguments, []string{"1"}) || ctx.ActorID != "self" {
					t.Fatal(tc.span, ctx, e)
				}
				c.DamageCalls++
				return nil
			}
			d.RegisterTransformations(&c)
			target := "enemy"
			if tc.id == "job-36-copy" {
				target = "ally"
			}
			if err := s.ValidateTransformation(&c, tc.id, target, noArithmeticDraws{t}); err != nil {
				t.Fatal(tc.span, err)
			}
			entry := corebattle.MustJobEntry(tc.id)
			if entry.ID != tc.id || entry.Name != tc.name || entry.RequiredSP != tc.sp || entry.MPCost != tc.mp || entry.Extended {
				t.Fatal(tc.span, entry)
			}
			variant := 0
			if tc.id == "job-79-speed" {
				variant = 1
			}
			registered := d.Invocations.JobTables[tc.job].Variants[variant][tc.pos]
			if registered != entry {
				t.Fatal("wrong source position", tc.span, registered)
			}
			if got := BindingLabel(corebattle.CallbackBinding{CallbackEntry: registered}, false); got != tc.label {
				t.Fatalf("label = %q, want %q", got, tc.label)
			}
			frame := corebattle.CallbackContext{TargetContext: c.TargetContext, Arguments: []string{target, "trailing"}}
			rng := &damageGemDraws{t: t, draws: tc.draws}
			if err := s.ApplyInvocations(&frame, d.Invocations, []corebattle.CallbackInvocation{{Kind: "entry", EntryID: tc.id}}, rng); err != nil || rng.used != len(tc.draws) {
				t.Fatal(tc.span, err, rng)
			}
			switch tc.id {
			case "job-36-copy":
				if a.Jobs != s.Actors[1].Jobs || a.MP != 50 || a.MaxMP != 20 || a.Icon != "ally.svg" || a.BaseStats != s.Actors[1].BaseStats {
					t.Fatal(a)
				}
			case "job-79-breath":
				if calls != 1 || a.Icon != "assets/images/placeholders/battle/forms.svg#winged-m" {
					t.Fatal(calls, a)
				}
			case "job-79-speed":
				if a.Agility != 250 || a.Icon != c.RequesterIcon {
					t.Fatal(a, c)
				}
			case "job-82-form":
				if a.Jobs.JobID != "job-300" || a.Jobs.OldJobID != "job-36" || a.Icon != "assets/images/placeholders/battle/forms.svg#mechanical-m" {
					t.Fatal(a)
				}
			case "job-300-tune":
				if a.Agility != 150 || a.Attack != 150 || a.Defense != 100 {
					t.Fatal(a, c)
				}
			case "job-300-strike":
				if calls != 1 || c.DamageCalls != 1 || s.Actors[2].Temporary != corebattle.TemporaryStrongDefense {
					t.Fatal(calls, c, s)
				}
			case "job-300-burst":
				if calls != 2 || c.DamageCalls != 2 || a.Jobs.JobID != "job-82" || a.Status != corebattle.StatusDofuu || a.Tension != 1 {
					t.Fatal(calls, a, c)
				}
			case "job-300-form":
				if a.Jobs.JobID != "job-82" || a.Icon != c.RequesterIcon {
					t.Fatal(a)
				}
			}
			if tc.id != "job-36-copy" && a.MP != 200 || a.CMP != 0 {
				t.Fatal("intrinsic callback charged an outer cost", a)
			}
		})
	}
}

func TestTransformationMissingDescendantsRejectBeforeExecution(t *testing.T) {
	for _, id := range []string{"job-79-breath", "job-79-speed", "job-300-tune", "job-300-strike", "job-300-burst"} {
		s, c, d := transformationRegistryFixture()
		d.RegisterTransformations(&c)
		if id == "job-79-speed" || id == "job-300-tune" {
			s.Actors[0].ItemDefinitionIDs = []string{"item-201"}
		}
		before := append([]corebattle.LifetimeActor(nil), s.Actors...)
		frame := corebattle.CallbackContext{TargetContext: c.TargetContext, Arguments: []string{"enemy"}}
		ops := []corebattle.CallbackInvocation{{Kind: "entry", EntryID: "job-82-form"}, {Kind: "entry", EntryID: id}}
		if err := s.ApplyInvocations(&frame, d.Invocations, ops, constantDraws(0)); !errors.Is(err, corebattle.ErrUnsupportedEffect) || !reflect.DeepEqual(before, s.Actors) || c.DamageCalls != 0 {
			t.Fatal(id, err, s, c)
		}
	}
}

// Without a living enemy both bodies still hit through the shared damage owner,
// which resolves its own target; the burst also immobilizes and reverts.
func TestTransformationStrikesWithoutOuterTarget(t *testing.T) {
	for _, tc := range []struct {
		id    string
		hits  int
		power float64
		draws []float64
	}{
		{"job-300-strike", 1, 0, []float64{0}},
		{"job-300-burst", 2, 200, []float64{0, 0, 0}},
	} {
		s, c, d := transformationRegistryFixture()
		s.Actors[0].Jobs.JobID = "job-300"
		s.Actors[2].HP, s.Actors[2].MaxHP, s.Actors[2].Temporary = 0, 100, corebattle.TemporaryStrongDefense
		var hits []corebattle.TargetEffect
		c.Damage = func(_ corebattle.TargetContext, e corebattle.TargetEffect, _ random.Generator) error {
			hits = append(hits, e)
			return nil
		}
		d.RegisterTransformations(&c)
		if tc.power == 0 {
			tc.power = float64(s.Actors[0].Attack)
		}
		ally, enemy, mp := s.Actors[1].Clone(), s.Actors[2].Clone(), s.Actors[0].MP
		frame := corebattle.CallbackContext{TargetContext: c.TargetContext, Arguments: []string{""}}
		rng := &damageGemDraws{t: t, draws: tc.draws}
		if err := s.ApplyInvocations(&frame, d.Invocations, []corebattle.CallbackInvocation{{Kind: "entry", EntryID: tc.id}}, rng); err != nil || rng.used != len(tc.draws) {
			t.Fatal(tc.id, err, rng.used)
		}
		if len(hits) != tc.hits || hits[0].TargetID != "" || hits[0].Payload.Number != tc.power {
			t.Fatal(tc.id, hits)
		}
		if !reflect.DeepEqual(s.Actors[1], ally) || !reflect.DeepEqual(s.Actors[2], enemy) || s.Actors[0].MP != mp {
			t.Fatal(tc.id, s.Actors)
		}
		if burst := tc.id == "job-300-burst"; burst != (s.Actors[0].Status == corebattle.StatusDofuu) || burst != (s.Actors[0].Jobs.JobID == "job-82") {
			t.Fatal(tc.id, s.Actors[0])
		}
	}
}
