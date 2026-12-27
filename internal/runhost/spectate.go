package runhost

import (
	"context"
	"errors"
	"slices"
	"strings"

	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/id"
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

// Spectation is a non-member's read-only view of a room (legacy ＠けんがく):
// what every member sees, never ledgers or action timing. Its choices are the
// spectator's ささやき, にげる and すくしょ (_skill.cgi:22–31) and a comment, none
// of them a run command.
type Spectation struct {
	RunID, Kind, Name, StageID, Mode string
	Round, Speed                     int
	Field                            ObservedField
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

// AdmitSpectator checks roomID's visitor flag and password.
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
	return admitSpectator(r.Admission.AllowSpectators, r.Admission.PasswordHash, password)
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
	if !r.Admission.AllowSpectators || slices.Contains(r.Roster, spectator) {
		return nil, nil
	}
	a := r.Admission
	view := &Spectation{RunID: r.ID, Kind: r.Kind, Name: a.Name, StageID: r.stageID(), Mode: r.Mode, Round: r.Round, Speed: a.Speed, Field: observedField(r.Battle.Fields),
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

// LeaveRoom is a spectator's にげる. It changes nothing, except for a banished
// player whose line still stands: nigeru finds the line and settles a member's
// exit (_battle.cgi:1192–1218).
func (s *Service[R, P]) LeaveRoom(ctx context.Context, player, actor, roomID string) (*DeliveryOutcome, error) {
	if err := s.authorize(ctx, player, actor); err != nil {
		return nil, err
	}
	run, err := s.roomRun(ctx, roomID)
	if err != nil || run == nil {
		return nil, err
	}
	r := P(run).Host()
	if !r.HoldsPlace(actor) {
		return nil, nil
	}
	receipt, err := s.Command(ctx, Command{PlayerID: player, ActorID: actor, RunID: r.ID, ID: id.New(), Version: r.Version, Action: "exit"})
	if !errors.Is(err, ErrRecovery) && (errors.Is(err, ErrForbidden) || errors.Is(err, ErrNotFound)) {
		return nil, nil // the place or the room went since the read above
	}
	return receipt.Delivery, err
}

// Spectating is the ＠けんがく port of one kind's rooms, started or waiting.
// AdmitSpectator answers ErrNotFound, SpectateRoom nil, and LeaveRoom nothing,
// for a room it does not hold.
type Spectating interface {
	AdmitSpectator(ctx context.Context, roomID, password string) error
	SpectateRoom(ctx context.Context, spectator, roomID string) (*Spectation, error)
	LeaveRoom(ctx context.Context, player, actor, roomID string) (*DeliveryOutcome, error)
}

// SpectatedRooms asks each kind in turn; the first that holds the room decides.
type SpectatedRooms []Spectating

func (rooms SpectatedRooms) AdmitSpectator(ctx context.Context, roomID, password string) error {
	for _, kind := range rooms {
		if err := kind.AdmitSpectator(ctx, roomID, password); !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	return ErrNotFound
}

func (rooms SpectatedRooms) SpectateRoom(ctx context.Context, spectator, roomID string) (*Spectation, error) {
	for _, kind := range rooms {
		view, err := kind.SpectateRoom(ctx, spectator, roomID)
		if err != nil || view != nil {
			return view, err
		}
	}
	return nil, nil
}

func (rooms SpectatedRooms) LeaveRoom(ctx context.Context, player, actor, roomID string) (*DeliveryOutcome, error) {
	for _, kind := range rooms {
		delivery, err := kind.LeaveRoom(ctx, player, actor, roomID)
		if err != nil || delivery != nil {
			return delivery, err
		}
	}
	return nil, nil
}

// WaitingRoom is a round-0 room before its run exists. Legacy already keeps it
// as a battle room, so a spectator sees the same view with no RunID.
type WaitingRoom struct {
	Spectation
	AllowSpectators bool
	PasswordHash    string
}

// WaitingRooms serves ＠けんがく over one kind's waiting rooms, found by room
// ID; nil means none waits under it.
type WaitingRooms func(ctx context.Context, roomID string) (*WaitingRoom, error)

func (find WaitingRooms) AdmitSpectator(ctx context.Context, roomID, password string) error {
	room, err := find(ctx, roomID)
	if err != nil {
		return err
	}
	if room == nil {
		return ErrNotFound
	}
	return admitSpectator(room.AllowSpectators, room.PasswordHash, password)
}

func (find WaitingRooms) SpectateRoom(ctx context.Context, spectator, roomID string) (*Spectation, error) {
	room, err := find(ctx, roomID)
	if err != nil || room == nil || !room.AllowSpectators || (spectator != "" && slices.ContainsFunc(room.Actors, func(a ObservedActor) bool { return a.ID == spectator })) {
		return nil, err
	}
	return &room.Spectation, nil
}

// LeaveRoom does nothing: a waiting room has no banished lines.
func (WaitingRooms) LeaveRoom(context.Context, string, string, string) (*DeliveryOutcome, error) {
	return nil, nil
}

// admitSpectator is けんがく's check order, whatever the round or head count
// (quest.cgi:1109–1156).
func admitSpectator(allowed bool, passwordHash, password string) error {
	if !allowed {
		return ErrSpectatorsNotAllowed
	}
	if !PasswordMatches(passwordHash, password) {
		return ErrInvalidPassword
	}
	return nil
}
