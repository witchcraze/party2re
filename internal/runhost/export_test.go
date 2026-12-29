package runhost

import (
	"context"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// PlainRoom is a combat room that offers actions and adds nothing to combat.
type PlainRoom[R any] struct{ Offers []Choice }

func (r PlainRoom[R]) Choices(*R, string) []Choice { return r.Offers }
func (PlainRoom[R]) Responds(*R) bool              { return true }
func (PlainRoom[R]) Combat(context.Context, *R, string, *corebattle.EquipmentResetContext, bool) (RoomCombat, error) {
	return RoomCombat{}, nil
}

// ObserveNothing is an ObserveRoom without mode-specific facts.
func ObserveNothing[R any](*R, string) any { return nil }
