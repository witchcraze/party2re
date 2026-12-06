package casino

import (
	"context"
	"errors"
	"slices"
	"time"
)

func (v *ValkeyRoomRepository) PublishDeparture(ctx context.Context, d Departure) error {
	return v.WithRoomLock(ctx, d.Detail.Room.ID, func(ctx context.Context) error {
		d.Detail.Room.PasswordHash = d.PasswordHash
		d.Detail.Room.DepartureVersion = d.Version
		live := time.Since(d.Detail.Room.UpdatedAt) <= IdleRoomTimeout
		ttl := time.Until(d.Detail.Room.UpdatedAt.Add(roomRosterTTL))
		var publishErr error
		if ttl <= 0 || (!live && d.Detail.Room.Status == RoomStatusDisbanded) {
			publishErr = v.DeleteRoom(ctx, d.Detail.Room.ID)
		} else {
			// An idle roster is invisible to play and remains available for the sleep sweep.
			publishErr = v.saveRoomDetailWithTTL(ctx, &valkeyRoomDetailDTO{Room: d.Detail.Room, Members: d.Detail.Members}, "", ttl)
			if publishErr != nil && !errors.Is(publishErr, ErrSecondarySync) {
				return publishErr
			}
		}
		for _, characterID := range d.ClaimedIDs {
			retained := live && d.Detail.Room.Status != RoomStatusDisbanded && slices.ContainsFunc(d.Detail.Members, func(m RoomMember) bool { return m.CharacterID == characterID })
			var err error
			if retained {
				// SQL claims permit restoring missing mappings, but never replacing another room.
				err = v.claimAdmittedMemberMapping(ctx, d.Detail.Room.ID, characterID, "")
			} else {
				err = v.deleteMemberMapping(ctx, d.Detail.Room.ID, characterID)
			}
			if err != nil {
				publishErr = errors.Join(publishErr, &SecondarySyncError{Err: err})
			}
		}
		return publishErr
	})
}

func (m *MemoryRoomRepository) PublishDeparture(ctx context.Context, d Departure) error { //lint:ignore production-deadcode tracked in #3409
	d.Detail.Room.PasswordHash = d.PasswordHash
	d.Detail.Room.DepartureVersion = d.Version
	elapsed := time.Since(d.Detail.Room.UpdatedAt)
	live := elapsed <= IdleRoomTimeout
	if elapsed >= roomRosterTTL || (!live && d.Detail.Room.Status == RoomStatusDisbanded) {
		if err := m.DeleteRoom(ctx, d.Detail.Room.ID); err != nil {
			return err
		}
	} else {
		m.mu.Lock()
		// A pending snapshot can restore a lost room, just as the real adapter does.
		if _, exists := m.rooms[d.Detail.Room.ID]; !exists {
			m.rooms[d.Detail.Room.ID] = d.Detail.Room
		}
		m.mu.Unlock()
		if err := m.UpdateRoomDetail(ctx, d.Detail); err != nil {
			return err
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var syncErr error
	for _, characterID := range d.ClaimedIDs {
		retained := live && d.Detail.Room.Status != RoomStatusDisbanded && slices.ContainsFunc(d.Detail.Members, func(member RoomMember) bool { return member.CharacterID == characterID })
		current := m.charRooms[characterID]
		if retained {
			if current != "" && current != d.Detail.Room.ID {
				syncErr = errors.Join(syncErr, &SecondarySyncError{Err: ErrAlreadyInRoom})
			} else {
				m.charRooms[characterID] = d.Detail.Room.ID
			}
		} else if current == d.Detail.Room.ID {
			delete(m.charRooms, characterID)
		}
	}
	return syncErr
}
