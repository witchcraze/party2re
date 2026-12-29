package main

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/testutil"
)

func TestGuildFoundingProductionWiring(t *testing.T) {
	fault := &valkeyCommandFault{Client: newIsolatedValkeyClient(t)}
	f := newHookWiringFixture(t, fault)
	ctx := context.Background()
	pc := newPlayerContext(f.core, f.soc, f.econ, f.cmbt, f.misc, 0)
	lobby := placelog.Place{Kind: placelog.KindFacility, ID: "join_guild"}

	const purse = guild.CreationFee + 500
	founders := []corecharacter.Character{f.char, createAdditionalTestCharacter(t, f), createAdditionalTestCharacter(t, f)}
	for i := range founders {
		c := &founders[i]
		t.Cleanup(func() {
			for _, query := range []string{"DELETE FROM guild_members WHERE character_id = ?", "DELETE FROM guilds WHERE leader_character_id = ?"} {
				if _, err := f.db.ExecContext(context.Background(), query, c.ID); err != nil {
					t.Errorf("clean up founder: %v", err)
				}
			}
		})
		c.Money = purse
		if err := f.core.charRepo.Update(ctx, *c); err != nil {
			t.Fatal(err)
		}
		if _, err := pc.Enter(ctx, c.PlayerID, c.ID, "join_guild"); err != nil {
			t.Fatal(err)
		}
		if err := f.soc.placeMembers.Refresh(ctx, lobby, placelog.Member{CharacterID: c.ID, Name: c.Name}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	// assertFounder checks the fee, the scene and the association's member list.
	assertFounder := func(c corecharacter.Character, charged bool, scene string) {
		t.Helper()
		saved, err := f.core.charRepo.FindByID(ctx, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		money := purse
		if charged {
			money -= guild.CreationFee
		}
		observed, err := pc.Query(ctx, c.ID, c.PlayerID)
		if err != nil {
			t.Fatal(err)
		}
		members, err := f.soc.placeMembers.Read(ctx, lobby, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		listed := slices.ContainsFunc(members, func(m placelog.Member) bool { return m.CharacterID == c.ID })
		if saved.Money != money || observed.Navigation.Selection != (playercontext.Selection{Destination: scene}) || listed != (scene == "join_guild") {
			t.Fatalf("founder: money=%d want %d, at %+v want %s, listed=%v", saved.Money, money, observed.Navigation.Selection, scene, listed)
		}
	}

	// Two founders race for one name: only the winner pays and moves.
	name := "g" + id.New()[:10]
	foundings := make([]guild.Founding, 2)
	found := func(i int) func() error {
		return func() (err error) {
			foundings[i], err = f.soc.guild.Found(ctx, founders[i].ID, name)
			return err
		}
	}
	errs := testutil.RunRace(found(0), found(1))
	winner := slices.Index(errs, nil)
	if winner < 0 || !errors.Is(errs[1-winner], guild.ErrGuildNameTaken) || !foundings[winner].Moved || foundings[1-winner] != (guild.Founding{}) {
		t.Fatalf("race: %v %+v", errs, foundings)
	}
	assertFounder(founders[winner], true, "guild")
	assertFounder(founders[1-winner], false, "join_guild")

	// A failed move keeps the founding, its single fee and the founder's place.
	last := founders[2]
	fault.before = func(_ context.Context, args []string) error {
		if args[0] == "SET" && slices.Contains(args, "party2:playercontext:navigation:"+last.ID) {
			return errors.New("navigation unavailable")
		}
		return nil
	}
	founding, err := f.soc.guild.Found(ctx, last.ID, "g"+id.New()[:10])
	fault.before = nil
	if err != nil || founding.Moved {
		t.Fatalf("failed move: %+v %v", founding, err)
	}
	if g, _, err := f.soc.guild.GetByCharacter(ctx, last.ID); err != nil || g.ID != founding.Guild.ID {
		t.Fatalf("founding lost: %+v %v", g, err)
	}
	assertFounder(last, true, "join_guild")
	if _, err := pc.Enter(ctx, last.PlayerID, last.ID, "guild"); err != nil {
		t.Fatal(err)
	}
	assertFounder(last, true, "guild")
}
