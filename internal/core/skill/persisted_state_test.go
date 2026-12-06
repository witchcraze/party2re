package skill

import (
	"reflect"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// samePersisted compares the state a reload keeps: the running operation's
// narration is dropped, and a continuation does not depend on it.
func samePersisted(a, b corebattle.LifetimeState) bool {
	a.TakeNarration()
	b.TakeNarration()
	return reflect.DeepEqual(a, b)
}
