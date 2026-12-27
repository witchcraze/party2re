package gvg

import (
	"context"
	"errors"
	"testing"

	"github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/testutil"
)

func TestRejectedJoinPublicationFencesStaleRoomWrites(t *testing.T) {
	base := testutil.OpenValkey(t)
	for _, tc := range []struct {
		name       string
		afterWatch bool
		removeLock bool
		changeRoom bool
	}{
		{name: "lock missing", removeLock: true, changeRoom: true},
		{name: "lock replaced", changeRoom: true},
		{name: "lock changed after WATCH", afterWatch: true},
		{name: "room changed after WATCH", afterWatch: true, changeRoom: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			roomID, token := id.New(), id.New()
			roomKey, lockKey := DefaultRoomKeyPrefix+roomID, DefaultRoomLockKeyPrefix+roomID
			client := &rejectedJoinWatchClient{Client: base}
			repo, err := NewValkeyRoomRepository(client)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := base.Do(context.Background(), base.B().Del().Key(lockKey).Build()).Error(); err != nil {
					t.Error(err)
				}
				if err := repo.DeleteRoom(context.Background(), roomID); err != nil {
					t.Error(err)
				}
			})
			room := GvGRoom{ID: roomID, PrizePool: InitialPrizeGP}
			members := []GvGMember{{CharacterID: "leader"}}
			if err := repo.SaveRoom(ctx, room, members); err != nil {
				t.Fatal(err)
			}
			if err := base.Do(ctx, base.B().Set().Key(lockKey).Value(token).Ex(timer.HeldLockTTL).Build()).Error(); err != nil {
				t.Fatal(err)
			}
			stale, err := repo.GetRoom(ctx, roomID)
			if err != nil {
				t.Fatal(err)
			}
			stale.Room.GuildColors = map[string]MatchGuild{"#FF3333": {ID: "stale"}}
			want, err := base.Do(ctx, base.B().Get().Key(roomKey).Build()).ToString()
			if err != nil {
				t.Fatal(err)
			}
			committed := false
			commit := func() {
				if tc.removeLock {
					err = base.Do(ctx, base.B().Del().Key(lockKey).Build()).Error()
				} else if !tc.afterWatch || !tc.changeRoom {
					err = base.Do(ctx, base.B().Set().Key(lockKey).Value(id.New()).Ex(timer.HeldLockTTL).Build()).Error()
				}
				if err != nil {
					t.Fatal(err)
				}
				if tc.changeRoom {
					room.PrizePool += JoinPrizeGP
					if err := repo.SaveRoom(ctx, room, append(members, GvGMember{CharacterID: "new-member"})); err != nil {
						t.Fatal(err)
					}
					want, err = base.Do(ctx, base.B().Get().Key(roomKey).Build()).ToString()
					if err != nil {
						t.Fatal(err)
					}
				}
				committed = true
			}
			if tc.afterWatch {
				client.beforeMulti = commit
			} else {
				commit()
			}
			if err := repo.publishRejectedJoin(withRoomLockedContext(ctx, roomID, token), stale); !errors.Is(err, errAdmissionChanged) {
				t.Fatalf("stale publication = %v, want errAdmissionChanged", err)
			}
			if !committed {
				t.Fatal("the competing update did not run")
			}
			if got, err := base.Do(ctx, base.B().Get().Key(roomKey).Build()).ToString(); err != nil || got != want {
				t.Fatalf("stored room = %s, %v, want %s", got, err, want)
			}
		})
	}
}

type rejectedJoinWatchClient struct {
	valkey.Client
	beforeMulti func()
}

func (c *rejectedJoinWatchClient) Dedicated(fn func(valkey.DedicatedClient) error) error {
	return c.Client.Dedicated(func(client valkey.DedicatedClient) error {
		return fn(rejectedJoinWatchConnection{DedicatedClient: client, beforeMulti: c.beforeMulti})
	})
}

type rejectedJoinWatchConnection struct {
	valkey.DedicatedClient
	beforeMulti func()
}

func (c rejectedJoinWatchConnection) Do(ctx context.Context, cmd valkey.Completed) valkey.ValkeyResult {
	if c.beforeMulti != nil && cmd.Commands()[0] == "MULTI" {
		c.beforeMulti()
	}
	return c.DedicatedClient.Do(ctx, cmd)
}
