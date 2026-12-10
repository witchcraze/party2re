package runhost

import (
	"context"
	"errors"
	"slices"
	"strings"

	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/validation"
)

var (
	ErrSpectatorsNotAllowed = errors.New("room does not allow spectators")
	ErrInvalidPassword      = errors.New("invalid room password")
	ErrPasswordTooLong      = coreplayer.ErrPasswordTooLong
)

// HashPassword is the room password verifier every quest room kind shares; an
// empty password means none. Surrounding spaces are trimmed: legacy commands
// cut ＠あいことば at the first space (system.cgi:640–641), so a spaced password
// could never be entered.
func HashPassword(pass string) (string, error) {
	pass = normalizePassword(pass)
	if pass == "" {
		return "", nil
	}
	return coreplayer.HashPassword(pass)
}

func normalizePassword(pass string) string {
	return strings.TrimSpace(validation.StripLegacyText(pass))
}

// PasswordMatches reports whether input passes a room's verifier.
// Non-empty non-bcrypt verifiers fail closed and are never treated as passwordless.
func PasswordMatches(hash, input string) bool {
	if hash == "" {
		return true
	}
	input = normalizePassword(input)
	if input == "" {
		return false
	}
	ok, err := coreplayer.VerifyPassword(input, hash)
	return err == nil && ok
}

// Spectation is a non-member's read-only view of a run (legacy ＠けんがく):
// what every member sees, never ledgers or action timing. Its choices are the
// spectator's ささやき, にげる and すくしょ (_skill.cgi:22–31) and a comment, none
// of them a run command.
type Spectation struct {
	RunID, Kind, Name, StageID, Mode string
	Round, Speed                     int
	Actors                           []ObservedActor
	Boxes                            []ObservedBox
	Choices                          []OperationChoice
	// Log is the room log the spectator may see, newest first.
	Log  []LogRow
	Room any
}

// roomRun finds roomID's live run of this kind: a solo run by its own ID, a
// lobby's run by the lobby ID its identity derives from.
func (s *Service[R, P]) roomRun(ctx context.Context, roomID string) (*R, error) {
	if roomID == "" {
		return nil, nil
	}
	for _, id := range []string{roomID, s.ID("party:" + roomID)} {
		run, err := s.cfg.Store.FindRun(ctx, id)
		if err != nil {
			return nil, err
		}
		if run == nil {
			continue
		}
		r := P(run).Host()
		if r.Kind == s.cfg.Kind && (r.Retained || len(r.Roster) > 0) {
			return run, nil
		}
	}
	return nil, nil
}

func (r *State) allowsSpectators() bool {
	// System-opened type-6 rooms are public, including older saves without the flag.
	return r.Retained || r.Admission.AllowSpectators
}

// AdmitSpectator checks roomID's visitor flag and password (quest.cgi:1109–1156).
// It writes nothing: spectating is the spectator's own location.
func (s *Service[R, P]) AdmitSpectator(ctx context.Context, roomID, password string) error {
	run, err := s.roomRun(ctx, roomID)
	if err != nil {
		return err
	}
	if run == nil {
		return ErrNotFound
	}
	r := P(run).Host()
	if !r.allowsSpectators() {
		return ErrSpectatorsNotAllowed
	}
	if !PasswordMatches(r.Admission.PasswordHash, password) {
		return ErrInvalidPassword
	}
	return nil
}

// SpectateRoom reads roomID's run for spectator without a lock or change; nil
// means no live run of this kind that allows spectators.
func (s *Service[R, P]) SpectateRoom(ctx context.Context, spectator, roomID string) (*Spectation, error) {
	run, err := s.roomRun(ctx, roomID)
	if err != nil || run == nil {
		return nil, err
	}
	r := P(run).Host()
	// A member observes its own run instead.
	if !r.allowsSpectators() || slices.Contains(r.Roster, spectator) {
		return nil, nil
	}
	a := r.Admission
	view := &Spectation{RunID: r.ID, Kind: r.Kind, Name: a.Name, StageID: a.StageID, Mode: a.Mode, Round: r.Round, Speed: a.Speed,
		Actors: observedActors(r), Boxes: observedBoxes(r), Choices: []OperationChoice{}, Log: r.visibleLog(spectator)}
	if s.cfg.ObserveRoom != nil {
		view.Room = s.cfg.ObserveRoom(run, "")
	}
	if !r.TimedOut {
		if view.Choices, err = r.DiscoverOperations(Command{ActorID: spectator}, OperationContext{}, nil); err != nil {
			return nil, err
		}
		for i, c := range view.Choices {
			view.Choices[i].Submittable = c.Kind.Talk()
		}
	}
	return view, nil
}

// AdmitSpectator asks every kind's host; the first that holds roomID decides.
func (h Hosts) AdmitSpectator(ctx context.Context, roomID, password string) error {
	for _, host := range h {
		if err := host.AdmitSpectator(ctx, roomID, password); !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	return ErrNotFound
}

func (h Hosts) SpectateRoom(ctx context.Context, spectator, roomID string) (*Spectation, error) {
	for _, host := range h {
		view, err := host.SpectateRoom(ctx, spectator, roomID)
		if err != nil || view != nil {
			return view, err
		}
	}
	return nil, nil
}
