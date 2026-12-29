// Package contexttest supplies player context dependencies a test does not exercise.
package contexttest

import (
	"context"

	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/runhost"
)

// NewService builds a player context for an awake character without activities
// or an action wait; options replace these. A nil reader and the unset name
// lookup panic when called.
func NewService(characters playercontext.CharacterReader, actions playercontext.ActionReader, timers playercontext.TimerReader, options ...func(*playercontext.Service)) *playercontext.Service {
	if characters == nil {
		characters = struct{ playercontext.CharacterReader }{}
	}
	if actions == nil {
		actions = struct{ playercontext.ActionReader }{}
	}
	if timers == nil {
		timers = struct{ playercontext.TimerReader }{}
	}
	return playercontext.NewService(characters, actions, timers, append([]func(*playercontext.Service){
		playercontext.WithCharacterNames(struct{ placelog.CharacterNameLookup }{}),
		playercontext.WithRunObserver(func(context.Context, string, string) (*runhost.Observation, error) { return nil, nil }),
		playercontext.WithActivities(func(context.Context, string, string) ([]playercontext.Activity, error) { return nil, nil }),
		playercontext.WithPublicActivities(func(context.Context, string) (playercontext.PublicActivityKind, error) {
			return playercontext.PublicActivityNone, nil
		}),
		playercontext.WithActionWait(struct{ playercontext.ActionWaitWriter }{}, 0),
		playercontext.WithSleepStatus(func(context.Context, string) (playercontext.SleepStatus, error) {
			return playercontext.SleepStatus{}, nil
		}),
		playercontext.WithPlaceDeparture(func(context.Context, string) error { return nil }),
	}, options...)...)
}
