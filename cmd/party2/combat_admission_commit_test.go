package main

import (
	"context"
	"errors"
	"os"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/testutil"
)

// commitFault wraps the real transaction provider. "abort" makes the real
// transaction roll back after the start callback published its Valkey state;
// "lost-ack" lets the real transaction commit and then reports an error, as
// when only the commit acknowledgement is lost. Both inject the failure at the
// provider boundary: they do not exercise a real MariaDB commit outage.
type commitFault struct {
	inner interface {
		RunInTx(context.Context, func(context.Context) error) error
	}
	mode string
	err  error
}

func (f commitFault) RunInTx(ctx context.Context, fn func(context.Context) error) error {
	if f.mode == "abort" {
		return f.inner.RunInTx(ctx, func(ctx context.Context) error {
			if err := fn(ctx); err != nil {
				return err
			}
			return f.err
		})
	}
	if err := f.inner.RunInTx(ctx, fn); err != nil {
		return err
	}
	return f.err
}

func TestCombatAdmissionCommitFailureProduction(t *testing.T) {
	if os.Getenv("PARTY2_DB_DSN") == "" || os.Getenv("PARTY2_VALKEY_ADDR") == "" {
		t.Skip("requires MariaDB and Valkey")
	}
	ctx := context.Background()
	db := database.OpenTestDB(t)
	client := testutil.OpenValkey(t)
	core, err := newCoreServices(db, client)
	if err != nil {
		t.Fatal(err)
	}
	econ, err := newEconServices(db, core)
	if err != nil {
		t.Fatal(err)
	}
	soc, err := newSocServices(db, core, econ, client, logging.Nop())
	if err != nil {
		t.Fatal(err)
	}
	combat, err := newCmbtServices(db, core, soc, econ, client)
	if err != nil {
		t.Fatal(err)
	}
	chars := make([]corecharacter.Character, 2)
	for i := range chars {
		char, err := database.CreateTestCharacterWithFunds(ctx, db, "Commit_"+id.New()[:8], 1000)
		if err != nil {
			t.Fatal(err)
		}
		char.Level = 15
		char.Stats.HP = 200
		char.Stats.MaxHP = 200
		if err := core.charRepo.Update(ctx, char); err != nil {
			t.Fatal(err)
		}
		chars[i] = char
		t.Cleanup(func() {
			if err := core.charRepo.Delete(ctx, char.ID); err != nil {
				t.Error(err)
			}
			if err := core.playerRepo.Delete(ctx, char.PlayerID); err != nil {
				t.Error(err)
			}
		})
	}
	leader, member := chars[0], chars[1]
	// Registered after the character cleanup so it runs first: sessions reference characters.
	ds, _ := dungeon.NewValkeyExpeditionRepository(client)
	t.Cleanup(func() {
		for _, c := range chars {
			if err := retireDungeon(ctx, ds, c.ID); err != nil {
				t.Error(err)
			}
		}
	})
	lobby, err := combat.party.CreateParty(ctx, leader.ID, party.CreatePartyRequest{Speed: 18, Name: "CommitFault", StageID: "stage-00"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, id := range []string{member.ID, leader.ID} {
			if _, err := combat.party.LeaveParty(ctx, lobby.Party.ID, id); err != nil {
				t.Error(err)
			}
		}
	})
	if _, err := combat.party.JoinParty(ctx, lobby.Party.ID, member.ID, ""); err != nil {
		t.Fatal(err)
	}
	errInjected := errors.New("injected commit failure")

	busy := func(ctx context.Context, actor string) error {
		exp, err := combat.dungeon.GetActiveExpedition(ctx, actor)
		if err != nil {
			return err
		}
		if exp != nil {
			return dungeon.ErrActiveExpeditionExists
		}
		return nil
	}
	useAdmission := func(mode string) {
		adm := combatAdmission{party: combat.party, characters: core.charRepo, busy: busy,
			tx: commitFault{inner: core.txProvider, mode: mode, err: errInjected}}
		combat.dungeon.ConfigureAdmission(adm)
	}
	t.Run("dungeon party lost acknowledgement", func(t *testing.T) {
		useAdmission("lost-ack")
		run, err := combat.dungeon.StartPartyExpedition(ctx, leader.ID, nil, dungeon.NativeMap0ID, lobby.Party.ID)
		if err != nil || run == nil {
			t.Fatalf("published run must be returned: %+v %v", run, err)
		}
		if active, err := combat.dungeon.GetActiveExpedition(ctx, member.ID); err != nil || active == nil || active.ID != run.ID {
			t.Fatalf("member lost the run: %+v %v", active, err)
		}
		if _, err := combat.dungeon.StartPartyExpedition(ctx, leader.ID, nil, dungeon.NativeMap0ID, lobby.Party.ID); !errors.Is(err, dungeon.ErrActiveExpeditionExists) {
			t.Fatalf("no duplicate run: %v", err)
		}
		if err := ds.DeleteActiveExpedition(ctx, leader.ID, run.ID); err != nil {
			t.Fatal(err)
		}
	})
}
