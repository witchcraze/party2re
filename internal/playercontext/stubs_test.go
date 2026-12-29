package playercontext

import (
	"context"

	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/runhost"
)

// newTestService is contexttest.NewService for this package, which contexttest imports.
func newTestService(characters CharacterReader, actions ActionReader, timers TimerReader, options ...func(*Service)) *Service {
	if characters == nil {
		characters = struct{ CharacterReader }{}
	}
	if actions == nil {
		actions = struct{ ActionReader }{}
	}
	if timers == nil {
		timers = struct{ TimerReader }{}
	}
	return NewService(characters, actions, timers, append(stubOptions(), options...)...)
}

func stubOptions() []func(*Service) {
	return []func(*Service){
		WithCharacterNames(struct{ placelog.CharacterNameLookup }{}),
		WithRunObserver(func(context.Context, string, string) (*runhost.Observation, error) { return nil, nil }),
		WithActivities(func(context.Context, string, string) ([]Activity, error) { return nil, nil }),
		WithPublicActivities(func(context.Context, string) (PublicActivityKind, error) { return PublicActivityNone, nil }),
		WithActionWait(struct{ ActionWaitWriter }{}, 0),
		WithSleepStatus(func(context.Context, string) (SleepStatus, error) { return SleepStatus{}, nil }),
		WithPlaceDeparture(func(context.Context, string) error { return nil }),
	}
}
