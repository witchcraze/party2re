package runhost

import (
	"reflect"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// _battle.cgi:386–435: a state hides tension, and only item238 shows the CMP countdown.
func TestObserveActorReadsTheBattleHeader(t *testing.T) {
	a := corebattle.LifetimeActor{ID: "a", CMP: 3, MaxCMP: 8, CMPNeedCharge: 6, CMPCharge: 2, Tension: 1.7,
		Custom: &corebattle.CustomLoadout{Gems: [3]string{"gem-1", "", "gem-2"}}}
	got := ObserveActor(a)
	if want := (&ObservedHeader{CMP: 3, MaxCMP: 8, GemIDs: []string{"gem-1", "gem-2"}}); !reflect.DeepEqual(got.Header, want) {
		t.Fatalf("header: %+v", got.Header)
	}
	if got.ObservedState != (ObservedState{Tension: 1.7}) {
		t.Fatalf("state: %+v", got.ObservedState)
	}
	a.ItemDefinitionIDs, a.Temporary = []string{"item-238"}, corebattle.TemporaryDefense
	got = ObserveActor(a)
	if got.Header.CMPTurns == nil || *got.Header.CMPTurns != 5 || got.ObservedState != (ObservedState{Temporary: corebattle.TemporaryDefense}) {
		t.Fatalf("with item238 and an effect: %+v", got)
	}
	if ObserveHeader(nil) != nil || acceptsSecond(nil) || acceptsSecond(&a) || !acceptsSecond(&corebattle.LifetimeActor{Extended: corebattle.ExtendedAdditional}) {
		t.Fatal("missing or ordinary actor misread")
	}
}
