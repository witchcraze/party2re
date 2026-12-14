package casino

import (
	"context"
	"errors"
	"strconv"
	"time"
)

// ListActiveRooms reads recent entries and filters missing, idle and disbanded rooms.
func (v *ValkeyRoomRepository) ListActiveRooms(ctx context.Context) ([]RoomDetail, error) {
	cutoff := time.Now().Add(-IdleRoomTimeout)
	cmd := v.client.B().Zrevrangebyscore().Key(DefaultRoomsActiveIndexKey).
		Max("+inf").Min(strconv.FormatInt(cutoff.Unix(), 10)).Limit(0, 100).Build()
	res := v.client.Do(ctx, cmd)
	if err := res.Error(); err != nil {
		return nil, err
	}

	roomIDs, err := res.AsStrSlice()
	if err != nil {
		return nil, err
	}

	var list []RoomDetail
	for _, id := range roomIDs {
		dto, err := v.getRoomDetail(ctx, id)
		if errors.Is(err, ErrRoomNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if dto.Room.Status != RoomStatusDisbanded && !dto.Room.UpdatedAt.Before(cutoff) {
			list = append(list, RoomDetail{
				Room:    dto.Room,
				Members: dto.Members,
			})
		}
	}
	return list, nil
}

func (v *ValkeyRoomRepository) ListIdleRoomIDs(ctx context.Context, cutoff time.Time, limit int) ([]string, error) {
	if limit <= 0 {
		return nil, nil
	}
	cmd := v.client.B().Zrangebyscore().Key(DefaultRoomsActiveIndexKey).
		Min("-inf").Max(strconv.FormatInt(cutoff.Unix(), 10)).Limit(0, int64(limit)).Build()
	return v.client.Do(ctx, cmd).AsStrSlice()
}

func (v *ValkeyRoomRepository) DeferIdleRoom(ctx context.Context, roomID string, cutoff time.Time) error {
	cmd := v.client.B().Zadd().Key(DefaultRoomsActiveIndexKey).Xx().Gt().ScoreMember().
		ScoreMember(float64(cutoff.Unix()), roomID).Build()
	return v.client.Do(ctx, cmd).Error()
}

func (v *ValkeyRoomRepository) GetRoomForPurge(ctx context.Context, roomID string) (*RoomDetail, error) {
	dto, err := v.getRoomDetail(ctx, roomID)
	if err != nil {
		return nil, err
	}
	return &RoomDetail{Room: dto.Room, Members: dto.Members}, nil
}

func (v *ValkeyRoomRepository) populateMemberName(ctx context.Context, m *RoomMember) error {
	if m.CharacterName != "" || v.charRepo == nil {
		return nil
	}
	ch, err := v.charRepo.FindByID(ctx, m.CharacterID)
	if err != nil {
		return err
	}
	m.CharacterName = ch.Name
	return nil
}

func (v *ValkeyRoomRepository) populateMemberNames(ctx context.Context, members []RoomMember) error {
	for i := range members {
		if err := v.populateMemberName(ctx, &members[i]); err != nil {
			return err
		}
	}
	return nil
}
