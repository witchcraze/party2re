package skill

import (
	"encoding/json"
	"errors"
	"testing"

	battle "github.com/witchcraze/party2re/internal/core/battle"
)

// assertNPCBodyRejects runs one body to its rejection, which must restore the
// state and the context the body already changed.
func assertNPCBodyRejects(t *testing.T, s battle.LifetimeState, f battle.CallbackContext, d BattleDefinitions, id string) {
	t.Helper()
	before, _ := json.Marshal(s)
	err := s.ApplyInvocations(&f, d.Invocations, []battle.CallbackInvocation{{Kind: "entry", EntryID: id}}, lowDraws{})
	after, _ := json.Marshal(s)
	if !errors.Is(err, battle.ErrUnsupportedEffect) || string(after) != string(before) ||
		f.Damage.DamageCalls != 0 || f.Damage.AreaDamageCalls != 0 || f.Damage.AdditionalEffect ||
		f.Defeat != nil && f.Defeat.Cursor != (battle.TargetCursor{}) {
		t.Errorf("%s: error %v, state restored %t, context %+v", id, err, string(after) == string(before), f.Damage)
	}
}

// Each body fells or resets an enemy whose equipment reset is unsupported.
func TestNPCBodyRejectionRestoresState(t *testing.T) {
	for job, positions := range map[string][]string{
		"100": {"1"},
		"400": {"0", "1", "2", "4", "5"},
		"402": {"0", "2", "3", "4", "5"},
		"403": {"0", "2", "3"},
		"405": {"0", "0-wounded", "2", "3", "4", "4-wounded", "5", "5-wounded"},
		"406": {"1", "2"},
		"408": {"0", "1", "2"},
		"444": {"0", "1", "2", "4"},
		"501": {"0", "3", "4"},
		"502": {"0", "1", "2"},
		"503": {"0", "0-wounded", "1", "2", "2-wounded", "4"},
		"504": {"0", "2", "4", "5"},
		"505": {"1", "2", "3", "4"},
		"506": {"0"},
		"507": {"2"},
		"88":  {"1"},
		"90":  {"0", "1"},
		"91":  {"0", "1"},
		"92":  {"1"},
		"93":  {"0", "1", "2"},
		"94":  {"0"},
		"96":  {"1"},
		"97":  {"0", "1", "10", "2", "4", "5", "7", "8"},
		"98":  {"1", "10", "6", "7", "8", "9"},
	} {
		for _, position := range positions {
			s, f, d := npc50xFixture(t)
			f.Damage.GuaranteedHit = true
			for _, i := range []int{1, 3} {
				s.Actors[i].HP, s.Actors[i].Status, s.Actors[i].WeaponSeal = 1, battle.StatusPoison, 13
			}
			assertNPCBodyRejects(t, s, f, d, "npc-job-"+job+"-position-"+position)
		}
	}
	for _, id := range []string{"npc-job-404-position-1", "npc-job-404-position-4"} {
		s, f, d := npc404Fixture(t, true)
		s.Actors[1].HP, s.Actors[1].WeaponSeal, s.Actors[2].Attack = 1, 13, 200
		f.Damage.GuaranteedHit = true
		assertNPCBodyRejects(t, s, f, d, id)
	}
}

// A body checks the facts its own effect needs when that effect runs.
func TestNPCBodyRejectsMissingFacts(t *testing.T) {
	for id, remove := range map[string]func(*battle.LifetimeState, *battle.CallbackContext){
		"npc-job-88-position-1":  func(s *battle.LifetimeState, _ *battle.CallbackContext) { s.Actors[0].Gear = nil },
		"npc-job-94-position-0":  func(_ *battle.LifetimeState, f *battle.CallbackContext) { f.Defeat = nil },
		"npc-job-97-position-6":  func(s *battle.LifetimeState, _ *battle.CallbackContext) { s.Actors[0].Tension = 5 },
		"npc-job-503-position-5": func(*battle.LifetimeState, *battle.CallbackContext) {}, // no stage pool
	} {
		s, f, d := npc50xFixture(t)
		remove(&s, &f)
		assertNPCBodyRejects(t, s, f, d, id)
	}
	s, f, d := npc404Fixture(t, false)
	f.Damage.RequesterLevel = nil
	assertNPCBodyRejects(t, s, f, d, "npc-job-404-shadow-call")
}
