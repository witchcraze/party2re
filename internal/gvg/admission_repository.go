package gvg

import (
	"context"
	"errors"
	"time"

	"github.com/valkey-io/valkey-go"
)

var errAdmissionChanged = errors.New("gvg admission state changed; retry the request")

type admissionRepository interface {
	PublishAdmission(ctx context.Context, detail RoomDetail, member GvGMember) error
	publishRejectedJoin(ctx context.Context, detail RoomDetail) error
}

func (m *MemoryRoomRepository) publishRejectedJoin(_ context.Context, detail RoomDetail) error { //lint:ignore production-deadcode tracked in #3408
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.rooms[detail.Room.ID]; !exists {
		return ErrRoomNotFound
	}
	m.saveRoom(detail.Room, detail.Members)
	return nil
}

// publishRejectedJoin runs under the waiting-lobby lock and preserves the idle deadline.
func (v *ValkeyRoomRepository) publishRejectedJoin(ctx context.Context, detail RoomDetail) error {
	data, err := marshalRoom(detail)
	if err != nil {
		return err
	}
	roomID := detail.Room.ID
	roomKey := DefaultRoomKeyPrefix + roomID
	lockKey := DefaultRoomLockKeyPrefix + roomID
	return v.client.Dedicated(func(client valkey.DedicatedClient) error {
		b := client.B()
		defer releaseAdmissionWatch(ctx, client)
		if err := client.Do(ctx, b.Watch().Key(roomKey, lockKey).Build()).Error(); err != nil {
			return err
		}
		if err := checkLockedAdmissionRoom(ctx, client, roomID); err != nil {
			return err
		}
		if err := client.Do(ctx, b.Multi().Build()).Error(); err != nil {
			return err
		}
		results := client.DoMulti(ctx,
			b.Set().Key(roomKey).Value(string(data)).Xx().Keepttl().Build(),
			b.Exec().Build(),
		)
		committed, err := results[1].ToArray()
		if valkey.IsValkeyNil(err) {
			return errAdmissionChanged
		}
		if err != nil {
			return err
		}
		err = committed[0].Error()
		if valkey.IsValkeyNil(err) {
			return ErrRoomNotFound
		}
		return err
	})
}

func (m *MemoryRoomRepository) PublishAdmission(_ context.Context, detail RoomDetail, member GvGMember) error { //lint:ignore production-deadcode tracked in #3408
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.charRooms[member.CharacterID] != "" {
		return ErrAlreadyInRoom
	}
	if _, exists := m.rooms[detail.Room.ID]; !member.IsLeader && !exists {
		return ErrRoomNotFound
	}
	m.saveRoom(detail.Room, detail.Members)
	m.charRooms[member.CharacterID] = detail.Room.ID
	return nil
}

// PublishAdmission claims the character and publishes their roster and prize together.
func (v *ValkeyRoomRepository) PublishAdmission(ctx context.Context, detail RoomDetail, member GvGMember) error {
	data, err := marshalRoom(detail)
	if err != nil {
		return err
	}
	if err := v.indexRoom(ctx, detail.Room); err != nil {
		return err
	}

	roomID := detail.Room.ID
	roomKey := DefaultRoomKeyPrefix + roomID
	charKey := DefaultCharacterKeyPrefix + member.CharacterID
	lockKey := DefaultRoomLockKeyPrefix + roomID
	// A join keeps the last activity, so the entrant shares the other members' deadline.
	expiry := lobbyExpiry(detail.Room).UnixMilli()
	unknownCommit := false

	err = v.client.Dedicated(func(client valkey.DedicatedClient) error {
		b := client.B()
		defer releaseAdmissionWatch(ctx, client)
		keys := []string{charKey, roomKey}
		if !member.IsLeader {
			keys = append(keys, lockKey)
		}
		if err := client.Do(ctx, b.Watch().Key(keys...).Build()).Error(); err != nil {
			return err
		}
		if err := client.Do(ctx, b.Get().Key(charKey).Build()).Error(); !valkey.IsValkeyNil(err) {
			if err == nil {
				return ErrAlreadyInRoom
			}
			return err
		}
		if !member.IsLeader {
			if err := checkLockedAdmissionRoom(ctx, client, roomID); err != nil {
				return err
			}
		}
		// Confirm MULTI before sending the write so a rejected MULTI cannot publish it.
		if err := client.Do(ctx, b.Multi().Build()).Error(); err != nil {
			return err
		}
		// MSET keeps the roster and mapping indivisible even if a write fails during EXEC.
		results := client.DoMulti(ctx,
			b.Mset().KeyValue().KeyValue(roomKey, string(data)).KeyValue(charKey, roomID).Build(),
			b.Pexpireat().Key(roomKey).MillisecondsTimestamp(expiry).Build(),
			b.Pexpireat().Key(charKey).MillisecondsTimestamp(expiry).Build(),
			b.Exec().Build(),
		)
		exec := results[len(results)-1]
		committed, err := exec.ToArray()
		if valkey.IsValkeyNil(err) {
			return errAdmissionChanged
		}
		unknownCommit = exec.NonValkeyError() != nil
		if err != nil {
			return err
		}
		for _, result := range committed {
			if err := result.Error(); err != nil {
				return err
			}
		}
		return nil
	})
	if unknownCommit {
		// Only the exact join ID proves that this request committed.
		checkCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		if mapped, lookupErr := v.GetCharacterRoom(checkCtx, member.CharacterID); lookupErr == nil && mapped == roomID {
			if stored, lookupErr := v.GetRoom(checkCtx, roomID); lookupErr == nil {
				if joined, ok := findMember(stored.Members, member.CharacterID); ok && joined.JoinID == member.JoinID {
					return nil
				}
			}
		}
	}
	if errors.Is(err, errAdmissionChanged) {
		if _, lookupErr := v.GetCharacterRoom(ctx, member.CharacterID); lookupErr == nil {
			return ErrAlreadyInRoom
		}
	}
	return err
}

func checkLockedAdmissionRoom(ctx context.Context, client valkey.DedicatedClient, roomID string) error {
	b := client.B()
	lock, _ := ctx.Value(roomLockContextKey{}).(roomLock)
	token, err := client.Do(ctx, b.Get().Key(DefaultRoomLockKeyPrefix+roomID).Build()).ToString()
	if valkey.IsValkeyNil(err) {
		return errAdmissionChanged
	}
	if err != nil {
		return err
	}
	if lock.roomID != roomID || token != lock.token {
		return errAdmissionChanged
	}
	exists, err := client.Do(ctx, b.Exists().Key(DefaultRoomKeyPrefix+roomID).Build()).ToInt64()
	if err != nil {
		return err
	}
	if exists == 0 {
		return ErrRoomNotFound
	}
	return nil
}

func releaseAdmissionWatch(ctx context.Context, client valkey.DedicatedClient) {
	// A request that stopped mid-transaction may have left the connection in MULTI.
	if reply, err := client.Do(ctx, client.B().Unwatch().Build()).ToString(); err != nil || reply != "OK" {
		client.Close()
	}
}
