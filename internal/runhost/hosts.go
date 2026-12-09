package runhost

import "context"

// Host is one run kind's owned command, receipt and observation port.
type Host interface {
	Command(context.Context, Command) (Receipt, error)
	GetRunReceipt(ctx context.Context, player, actor, runID, key string) (*Receipt, error)
	ObserveRun(ctx context.Context, player, actor string) (*Observation, error)
	RecoverTimeout(ctx context.Context, player, actor, runID string) error
	OwnsRun(ctx context.Context, runID string) (bool, error)
	AdmitSpectator(ctx context.Context, roomID, password string) error
	SpectateRoom(ctx context.Context, spectator, roomID string) (*Spectation, error)
	Speak(context.Context, Speech) error
	RecordInvite(context.Context, Invite) error
}

// Hosts routes the mode-neutral run commands to the host of the run's kind.
// Receipts and enrollments are shared by every kind, so a run no host owns
// (disposed, or of an unrouted kind) goes to the first host, which still
// replays a stored receipt or rejects the command.
type Hosts []Host

// OwnsRun reports whether runID is a live run of this service's kind.
func (s *Service[R, P]) OwnsRun(ctx context.Context, runID string) (bool, error) {
	run, err := s.cfg.Store.FindRun(ctx, runID)
	if err != nil || run == nil {
		return false, err
	}
	return P(run).Host().Kind == s.cfg.Kind, nil
}

func (h Hosts) owner(ctx context.Context, runID string) (Host, error) {
	if len(h) == 0 {
		return nil, ErrUnavailable
	}
	for _, host := range h {
		owns, err := host.OwnsRun(ctx, runID)
		if err != nil {
			return nil, err
		}
		if owns {
			return host, nil
		}
	}
	return h[0], nil
}

func (h Hosts) Command(ctx context.Context, cmd Command) (Receipt, error) {
	host, err := h.owner(ctx, cmd.RunID)
	if err != nil {
		return Receipt{}, err
	}
	return host.Command(ctx, cmd)
}

func (h Hosts) GetRunReceipt(ctx context.Context, player, actor, runID, key string) (*Receipt, error) {
	host, err := h.owner(ctx, runID)
	if err != nil {
		return nil, err
	}
	return host.GetRunReceipt(ctx, player, actor, runID, key)
}

func (h Hosts) RecoverTimeout(ctx context.Context, player, actor, runID string) error {
	host, err := h.owner(ctx, runID)
	if err != nil {
		return err
	}
	return host.RecoverTimeout(ctx, player, actor, runID)
}

// ObserveRun returns the actor's run from the host of its kind; an actor is
// enrolled in at most one run across kinds.
func (h Hosts) ObserveRun(ctx context.Context, player, actor string) (*Observation, error) {
	for _, host := range h {
		obs, err := host.ObserveRun(ctx, player, actor)
		if err != nil || obs != nil {
			return obs, err
		}
	}
	return nil, nil
}
