package casino

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/witchcraze/party2re/internal/playercontext"
)

var ErrInvalidRoomMapping = errors.New("casino character room mapping is invalid")

// HasCharacterRoom reveals only actual admission, including spectators, without renewal.
func (s *Service) HasCharacterRoom(ctx context.Context, characterID string) (bool, error) {
	if s.roomRepo == nil {
		return false, errors.New("casino activity reader is required")
	}
	if err := s.checkPendingDeparture(ctx, characterID); err != nil {
		return false, err
	}
	roomID, err := s.roomRepo.GetCharacterRoom(ctx, characterID)
	if errors.Is(err, ErrRoomNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(roomID) == "" {
		return false, ErrInvalidRoomMapping
	}
	room, err := s.roomRepo.GetRoom(ctx, roomID)
	if errors.Is(err, ErrRoomNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if room.Status == RoomStatusDisbanded || room.UpdatedAt.Before(time.Now().UTC().Add(-s.idle.Timeout)) {
		return false, nil
	}
	members, err := s.roomRepo.ListMembers(ctx, roomID)
	if err != nil {
		return false, err
	}
	for _, member := range members {
		if member.CharacterID == characterID {
			return true, nil
		}
	}
	return false, nil
}

// GetCharacterRoomView discovers actual admission through the owner index and
// reuses the authorized, masked projection. Missing/expired rooms are absent.
func (s *Service) GetCharacterRoomView(ctx context.Context, playerID, characterID string) (*RoomView, error) {
	if playerID == "" || characterID == "" {
		return nil, ErrRoomViewForbidden
	}
	if s.charRepo == nil || s.roomRepo == nil {
		return nil, errors.New("casino activity readers are required")
	}
	char, err := s.charRepo.FindByID(ctx, characterID)
	if err != nil {
		return nil, err
	}
	if char.ID != characterID || char.PlayerID != playerID {
		return nil, ErrRoomViewForbidden
	}
	if err := s.checkPendingDeparture(ctx, characterID); err != nil {
		return nil, err
	}
	roomID, err := s.roomRepo.GetCharacterRoom(ctx, characterID)
	if errors.Is(err, ErrRoomNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(roomID) == "" {
		return nil, ErrInvalidRoomMapping
	}
	view, err := s.GetRoomView(ctx, roomID, playerID, characterID)
	if errors.Is(err, ErrRoomNotFound) || errors.Is(err, ErrRoomViewForbidden) {
		return nil, nil
	}
	return view, err
}

// RoomActivitySnapshot carries the authorized room view, coin balance and
// controls read alongside a casino Activity so HTTP does not re-read them.
type RoomActivitySnapshot struct {
	Coins    int64
	View     RoomView
	Controls RoomControls
}

// WithSpeeds overrides the wait of each speed option; a missing option waits its
// own number of seconds.
func WithSpeeds(speeds map[RoomSpeed]time.Duration) Option {
	return func(s *Service) { s.speeds = speeds }
}

func (s *Service) pace(speed RoomSpeed) time.Duration {
	if d := s.speeds[speed]; d > 0 {
		return d
	}
	return time.Duration(speed) * time.Second
}

// RoomActivity maps an admitted room view and its controls to Gateway activity facts.
func RoomActivity(view *RoomView, controls RoomControls, pace time.Duration) playercontext.Activity {
	activity := playercontext.Activity{
		Kind:  "casino",
		ID:    view.Room.ID,
		Phase: string(view.Room.Status),
		Round: view.Room.Round,
		Role:  controls.Role,
		// Rooms register no ＠ささやき (_casino.cgi:10–33).
		Actions: []string{"casino_room_leave", "place_say", "place_screenshot"},
		// Room commands use the room speed as their wait (_casino.cgi:57,114).
		Pace: pace,
	}
	if controls.CanStart {
		activity.Actions = append(activity.Actions, "casino_room_start", "casino_room_kick")
	}
	// The invitation is a pregame command for participants (_casino.cgi:11–27).
	if view.Room.Round == 0 && controls.Role != playercontext.RoleSpectator {
		activity.Actions = append(activity.Actions, "casino_room_invite")
	}
	if len(controls.Actions) > 0 {
		activity.Actions = append(activity.Actions, "casino_room_action")
	}
	return activity
}

// ReadActivity observes the character's admitted casino room as a PlayerContext activity.
func (s *Service) ReadActivity(ctx context.Context, playerID, characterID string) (*playercontext.Activity, error) {
	view, err := s.GetCharacterRoomView(ctx, playerID, characterID)
	if err != nil {
		return nil, fmt.Errorf("casino activity: %w", err)
	}
	if view == nil {
		return nil, nil
	}
	account, err := s.GetAccount(ctx, characterID)
	if err != nil {
		return nil, fmt.Errorf("casino activity: %w", err)
	}
	controls, err := view.Controls(characterID, account.Coins)
	if err != nil {
		return nil, err
	}
	a := RoomActivity(view, controls, s.pace(view.Room.Speed))
	a.Detail = &RoomActivitySnapshot{Coins: account.Coins, View: *view, Controls: controls}
	return &a, nil
}

// HasPublicActivity reports whether the character is admitted to a live casino room.
func (s *Service) HasPublicActivity(ctx context.Context, characterID string) (bool, error) {
	active, err := s.HasCharacterRoom(ctx, characterID)
	if err != nil {
		return false, fmt.Errorf("public casino activity: %w", err)
	}
	return active, nil
}

// RenewRoom validates room admission under the room lock, runs publish (when
// provided) to append the room log, and then restarts the member's room idle
// lifetime: legacy measures idleness by the log's mtime (casino.cgi:124-129).
// A failed publish leaves UpdatedAt and LastActionAt unchanged; after a
// committed publish, renewal retries once and falls back to a warning so
// callers do not blindly resubmit the same chat row.
func (s *Service) RenewRoom(ctx context.Context, roomID, characterID string, publish func(context.Context) error) error {
	if s.roomRepo == nil {
		return errors.New("room repository is required")
	}
	return s.withRoomMutationLock(ctx, roomID, characterID, func(lockedCtx context.Context) error {
		room, err := s.roomRepo.GetRoomForUpdate(lockedCtx, roomID)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		if room.Status == RoomStatusDisbanded || room.UpdatedAt.Before(now.Add(-s.idle.Timeout)) {
			return ErrRoomNotFound
		}
		members, err := s.roomRepo.ListMembersForUpdate(lockedCtx, roomID)
		if err != nil {
			return err
		}
		index := slices.IndexFunc(members, func(m RoomMember) bool { return m.CharacterID == characterID })
		if index < 0 {
			return ErrMemberNotFound
		}
		if publish != nil {
			if err := publish(lockedCtx); err != nil {
				return err
			}
		}
		now = time.Now().UTC()
		members[index].LastActionAt = now
		room.UpdatedAt = now
		detail := RoomDetail{Room: *room, Members: members}
		err = s.roomRepo.UpdateRoomDetail(lockedCtx, detail)
		if err == nil {
			return nil
		}
		if publish == nil {
			return err
		}
		if lockedCtx.Err() == nil {
			err = s.roomRepo.UpdateRoomDetail(lockedCtx, detail)
		}
		if err != nil {
			slog.WarnContext(lockedCtx, "casino room renewal failed after speech log append",
				slog.String("room_id", roomID), slog.String("character_id", characterID), slog.String("error", err.Error()))
		}
		return nil
	})
}
