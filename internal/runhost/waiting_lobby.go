package runhost

import (
	"context"
	"fmt"
)

// HandedOffError is WithWaitingLobby's ErrBusy for a lobby whose admission
// committed; it carries the admission so the lobby can finish its cleanup.
type HandedOffError struct{ Admission Admission }

func (HandedOffError) Error() string { return ErrBusy.Error() }
func (HandedOffError) Unwrap() error { return ErrBusy }

// ErrLobbyTimedOut is WithWaitingLobby's ErrBusy for a lobby whose idle timeout
// already committed on its coordination row and only awaits Valkey cleanup.
var ErrLobbyTimedOut = fmt.Errorf("waiting lobby timed out: %w", ErrBusy)

type lobbyTimeoutMarkerKey struct{}

// MarkWaitingLobbyTimedOut records waiting-lobby timeout settlement on the
// locked coordination row inside a WithWaitingLobby transaction.
func MarkWaitingLobbyTimedOut(ctx context.Context) error {
	mark, ok := ctx.Value(lobbyTimeoutMarkerKey{}).(func(context.Context) error)
	if !ok {
		return nil
	}
	return mark(ctx)
}

// CheckWaitingLobby reports committed handoff or timeout without creating a row.
func (s *Service[R, P]) CheckWaitingLobby(ctx context.Context, partyID string) error {
	id := s.ID("party:" + partyID)
	a, err := s.cfg.Store.FindAdmission(ctx, id)
	if err != nil {
		return err
	}
	if a != nil {
		return HandedOffError{Admission: *a}
	}
	timedOut, err := s.cfg.Store.IsLobbyTimedOut(ctx, id)
	if err != nil {
		return err
	}
	if timedOut {
		return ErrLobbyTimedOut
	}
	return nil
}

// WithWaitingLobby serializes roster writers with the one-way SQL handoff, even
// when the Valkey coordination lease expires during an in-flight admission.
// Transaction: WithRunForUpdate. Lock Order: run(0) -> callback characters/assets(2+).
func (s *Service[R, P]) WithWaitingLobby(ctx context.Context, partyID string, fn func(context.Context) error) error {
	id := s.ID("party:" + partyID)
	return s.cfg.Store.WithRunForUpdate(ctx, id, true, func(ctx context.Context) error {
		if err := s.CheckWaitingLobby(ctx, partyID); err != nil {
			return err
		}
		ctx = context.WithValue(ctx, admissionContext{}, id)
		ctx = context.WithValue(ctx, lobbyTimeoutMarkerKey{}, func(ctx context.Context) error {
			return s.cfg.Store.MarkLobbyTimedOut(ctx, id)
		})
		return fn(ctx)
	})
}
