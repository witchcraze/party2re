package main

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/casino"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/pvp"
)

// A kick whose wait write failed is finished by the target's next command and
// never by an observation.
func TestDepartureRecoveryProductionWiring(t *testing.T) {
	for _, kind := range []string{"casino", "pvp"} {
		t.Run(kind, func(t *testing.T) {
			fault := &valkeyCommandFault{Client: newIsolatedValkeyClient(t)}
			f := newHookWiringFixture(t, fault)
			peer := createAdditionalTestCharacter(t, f)
			ctx := context.Background()
			for _, member := range []corecharacter.Character{f.char, peer} {
				member.Money = 10000
				if err := f.core.charRepo.Update(ctx, member); err != nil {
					t.Fatal(err)
				}
				if _, _, err := f.misc.casino.ExchangeGoldToCoins(ctx, member.ID, 100); err != nil {
					t.Fatal(err)
				}
			}
			var kick func() error
			if kind == "casino" {
				room, err := f.misc.casino.CreateRoom(ctx, f.char.ID, casino.CreateRoomRequest{Name: "Recovery", GameType: casino.GameTypeHighLow, Speed: casino.SpeedNormal, MaxPlayers: 4, Rate: 10})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := f.misc.casino.JoinRoom(ctx, room.Room.ID, peer.ID, ""); err != nil {
					t.Fatal(err)
				}
				kick = func() error {
					_, err := f.misc.casino.KickMember(ctx, room.Room.ID, f.char.ID, peer.ID)
					return err
				}
			} else {
				room, err := f.cmbt.pvp.CreateRoom(ctx, f.char.ID, pvp.CreateRoomRequest{Name: "Recovery", Bet: 10})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := f.cmbt.pvp.JoinRoom(ctx, peer.ID, room.Room.ID, ""); err != nil {
					t.Fatal(err)
				}
				kick = func() error {
					_, err := f.cmbt.pvp.KickMember(ctx, room.Room.ID, f.char.ID, peer.ID)
					return err
				}
			}

			failure := errors.New("wait write rejected")
			waitKey := timer.PrefixTimer + timer.CategoryActionWait + ":" + peer.ID
			fault.before = func(_ context.Context, args []string) error {
				if slices.Contains(args, waitKey) {
					return failure
				}
				return nil
			}
			if err := kick(); !errors.Is(err, failure) {
				t.Fatalf("kick = %v, want the injected wait failure", err)
			}
			fault.before = nil

			pc := newPlayerContext(f.core, f.soc, f.econ, f.cmbt, f.misc, playercontext.WithActionWait(f.soc.timer, playercontext.DefaultActionWait))
			if got, err := pc.Query(ctx, peer.ID, peer.PlayerID); err == nil && got.Snapshot.ActionWait != 0 {
				t.Fatalf("observation finished the kick: %+v", got.Snapshot)
			}
			got, err := pc.QueryForCommand(ctx, peer.ID, peer.PlayerID)
			if err != nil || got.Snapshot.ActionWait <= playercontext.DefaultActionWait || len(got.Snapshot.Activities) != 0 {
				t.Fatalf("command preflight left the kick unfinished: %+v %v", got.Snapshot, err)
			}
		})
	}
}
