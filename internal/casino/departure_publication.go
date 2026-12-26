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
		live := time.Since(d.Detail.Room.UpdatedAt) <= v.idle.Timeout
		ttl := time.Until(d.Detail.Room.UpdatedAt.Add(v.idle.SafetyTTL()))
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
