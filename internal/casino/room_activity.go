package casino

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"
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
	if room.Status == RoomStatusDisbanded || room.UpdatedAt.Before(time.Now().UTC().Add(-IdleRoomTimeout)) {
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
		if room.Status == RoomStatusDisbanded || room.UpdatedAt.Before(now.Add(-IdleRoomTimeout)) {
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
