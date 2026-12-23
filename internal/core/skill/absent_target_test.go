package skill

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/core/random"
)

// The original writes these effects to a blank name when its ally or enemy
// check finds nobody: the lines still show, no member changes, and the actor
// pays as for any other command.
func TestEntriesWithoutTargetNarrateBlankName(t *testing.T) {
	sealed := func(s *corebattle.LifetimeState, f *corebattle.CallbackContext) {
		s.Actors[0].Status, f.Arguments = corebattle.StatusMagicSeal, []string{"ally"}
	}
	// Under the special boss field a confused actor keeps an absent name at 2/3.
	boss := func(s *corebattle.LifetimeState, f *corebattle.CallbackContext) {
		s.SpecialBossField, s.Actors[0].Status, f.Arguments = true, corebattle.StatusConfusion, []string{"missing"}
	}
	uncustomed := func(s *corebattle.LifetimeState, f *corebattle.CallbackContext) {
		boss(s, f)
		f.Custom = false // A custom command replaces an absent name with the actor.
	}
	held := func(id string) func(*corebattle.LifetimeState, *corebattle.CallbackContext) {
		return func(s *corebattle.LifetimeState, f *corebattle.CallbackContext) {
			boss(s, f)
			s.Actors[0].SetHeldTool(id)
			*f.Assets.HeldToolID = id
		}
	}
	raised := func(a *corebattle.LifetimeActor) { a.Tension = 1.7 }
	noEnemy := func(s *corebattle.LifetimeState, f *corebattle.CallbackContext) {
		s.Actors[3].HP, f.Arguments = 0, []string{"enemy"}
	}
	spent := func(id string) func(*corebattle.LifetimeActor) {
		return func(a *corebattle.LifetimeActor) { a.ClearConsumedHeldTool(id) }
	}
	arrow := func(s *corebattle.LifetimeState, f *corebattle.CallbackContext) {
		noEnemy(s, f)
		s.Actors[0].Status = corebattle.StatusPoison
	}
	noEnemyNamed := func(s *corebattle.LifetimeState, f *corebattle.CallbackContext) {
		noEnemy(s, f)
		f.Arguments = []string{"missing"}
	}
	grave := func(s *corebattle.LifetimeState, f *corebattle.CallbackContext) {
		noEnemy(s, f)
		s.Actors[2].RosterIdentity = "calling-64"
	}
	for _, tc := range []struct {
		id    string
		setup func(*corebattle.LifetimeState, *corebattle.CallbackContext)
		draws []float64
		want  string // Each line's kind and target.
		actor func(*corebattle.LifetimeActor)
		calls [4]int // Damage, heal, party heal and tension counters.
	}{
		{id: "gem_nullify_phys", setup: sealed, draws: []float64{.25}, want: "sealed: light:"},
		{id: "gem_nullify_magic_1", setup: sealed, draws: []float64{.25}, want: "sealed: magic_proof:"},
		{id: "gem_counter_phys_sky", setup: sealed, draws: []float64{.25}, want: "sealed: counter_stance:"},
		{id: "gem_awakening_sky", setup: uncustomed, draws: []float64{.34}, want: "confused:self awakened:"},
		{id: "gem_inspire_sky", setup: uncustomed, draws: []float64{.34}, want: "confused:self tension:self", actor: raised, calls: [4]int{3: 1}},
		{id: "job-55-entry-5", setup: noEnemyNamed, draws: []float64{0}, want: "tension:self", actor: raised, calls: [4]int{3: 1}},
		{id: "job-76-entry-4", setup: boss, draws: []float64{.34, .5}, want: "confused:self lotus_leaf:"},
		{id: "job-50-entry-3", setup: sealed, draws: []float64{.25}, want: "sealed: mystic_wind:"},
		{id: "job-16-entry-8", setup: sealed, draws: []float64{.25, .25}, want: "sealed: light: sealed:"},
		{id: "job-58-entry-6", setup: arrow, draws: []float64{0, 0}, want: "arrow_light: status:", actor: func(a *corebattle.LifetimeActor) { a.Status = "" }},
		{id: "job-70-entry-4", setup: noEnemy, draws: []float64{0}, want: ""},
		{id: "job-53-entry-6", setup: noEnemy, draws: []float64{0, 0}, want: "antlion: status:"},
		{id: "job-64-grave", setup: grave, draws: []float64{0, 0, 0, 0}, want: "ghost_flood: haunted: status:"},
		{id: "job-78-entry-0", setup: held("item-013"), draws: []float64{.34, .34}, want: "confused:self tool_used: effects_erased:", actor: spent("item-013")},
		{id: "job-78-entry-0", setup: held("item-014"), draws: []float64{.34}, want: "confused:self tool_used: guard_stance:", actor: spent("item-014")},
	} {
		t.Run(tc.id, func(t *testing.T) {
			s, f, d := narrationFixture()
			tc.setup(&s, &f)
			var before []corebattle.LifetimeActor
			for _, a := range s.Actors {
				before = append(before, a.Clone())
			}
			rng := &damageGemDraws{t: t, draws: tc.draws}
			var calls [4]int
			op := &corebattle.PlayerOperation{
				First: corebattle.PlayerAction{EntryID: tc.id, Cost: 7, Validate: func(s *corebattle.LifetimeState) error {
					_, err := d.InvocationAction(s, &f, []string{tc.id}, noArithmeticDraws{t})
					return err
				}, Execute: func(s *corebattle.LifetimeState, _ random.Generator) (corebattle.PlayerActionFacts, error) {
					err := s.ApplyInvocations(&f, d.Invocations, []corebattle.CallbackInvocation{{Kind: "entry", EntryID: tc.id}}, rng)
					calls = [4]int{f.Damage.DamageCalls, f.Damage.HealCalls, f.Damage.PartyHealCalls, f.Damage.TensionCalls}
					return corebattle.PlayerActionFacts{}, err
				}},
				Tail: corebattle.PlayerTailContext{DamageContext: *f.Damage, DefeatContext: f.Damage.Defeat},
			}
			result, err := s.ApplyPlayerOperation(op, repeatedDraw(.99))
			if err != nil || !result.Accepted || rng.used != len(tc.draws) || calls != tc.calls {
				t.Fatal(result, err, rng.used, calls)
			}
			var lines []string
			for _, n := range s.TakeNarration() {
				if n.Stat != corebattle.StatCMP { // The turn's own CMP recovery.
					lines = append(lines, string(n.Kind)+":"+n.Target)
				}
			}
			if got := strings.Join(lines, " "); got != tc.want {
				t.Fatalf("lines %q, want %q", got, tc.want)
			}
			self := &before[0]
			self.MP -= 7
			self.CMP, self.CMPNeedCharge = s.Actors[0].CMP, s.Actors[0].CMPNeedCharge
			if tc.actor != nil {
				tc.actor(self)
			}
			for i := range before {
				if !reflect.DeepEqual(before[i], s.Actors[i]) {
					t.Errorf("%+v\nbecame %+v", before[i], s.Actors[i])
				}
			}
		})
	}
}

// A stored random tool that draws one of these entries uses it up like any
// other draw: here job 50's fourth skill, under a magic seal.
func TestStoredRandomToolDrawsEntryWithoutTarget(t *testing.T) {
	s, f, d := narrationFixture()
	s.Actors[0].Status = corebattle.StatusMagicSeal
	f.Assets.StoredTools = []corebattle.StoredTool{{InstanceID: "random", DefinitionID: "item-085", Category: item.UsageCategoryCombatOnly}}
	f.Assets.StoredItem = "item-085"
	rng := &damageGemDraws{t: t, draws: []float64{49.5 / 87, 3.5 / float64(len(corebattle.JobEntries(50))), .25}}
	err := s.ApplyInvocations(&f, d.Invocations, []corebattle.CallbackInvocation{{Kind: "entry", EntryID: storedEntry}}, rng)
	if err != nil || rng.used != 3 || !reflect.DeepEqual(f.Assets.StoredOutcomes, []corebattle.StoredToolOutcome{{InstanceID: "random", Result: corebattle.StoredToolConsumed}}) {
		t.Fatal(err, rng.used, f.Assets.StoredOutcomes)
	}
	facts := s.TakeNarration()
	if last := facts[len(facts)-1]; last != (corebattle.Narration{Kind: corebattle.NarrateMysticWind}) {
		t.Fatal(facts)
	}
}

// Job 53's possession makes an enemy the actor (_skill.cgi:3745–3754). With the
// whole party fallen its last strike falls back to itself (:9637) without end;
// the command restores everything.
func TestPossessionEndlessStrikeRestoresState(t *testing.T) {
	s, f, d := narrationFixture()
	for i := range s.Actors {
		a := &s.Actors[i]
		a.HP, a.Attack, a.ItemDefinitionIDs, a.Gear.AccessoryID = 0, 900, []string{"item-212"}, "item-212"
	}
	s.Actors[0].HP, s.Actors[3].HP = 1, 1
	raider := s.Actors[3].Clone()
	raider.ID, raider.Name = "raider", "raider"
	s.Actors = append(s.Actors, raider)
	f.EnemyIDs = append(f.EnemyIDs, "raider")
	f.Arguments = []string{"enemy"}
	var before []corebattle.LifetimeActor
	for _, a := range s.Actors {
		before = append(before, a.Clone())
	}
	err := s.ApplyInvocations(&f, d.Invocations, []corebattle.CallbackInvocation{{Kind: "entry", EntryID: "job-53-entry-5"}}, repeatedDraw(.5))
	if !errors.Is(err, corebattle.ErrUnsupportedEffect) || !reflect.DeepEqual(before, s.Actors) {
		t.Fatal(err, s.Actors)
	}
}
