package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil"
)

type noopMonsterTamer struct{}

func (noopMonsterTamer) TameMonster(context.Context, string, string, string) error { return nil }

func TestCombatAdmissionProduction(t *testing.T) {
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
	// Map0 moves settle defeat credits under production RNG without wireHooks.
	combat.battle.SetMonsterTamer(noopMonsterTamer{})
	newRosterChar := func(t *testing.T) corecharacter.Character {
		t.Helper()
		char, err := database.CreateTestCharacterWithFunds(ctx, db, "Roster_"+id.New()[:8], 1000)
		if err != nil {
			t.Fatal(err)
		}
		char.Level = 15
		char.Stats.HP = 200
		char.Stats.MaxHP = 200
		if err := core.charRepo.Update(ctx, char); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := core.charRepo.Delete(ctx, char.ID); err != nil {
				t.Error(err)
			}
			if err := core.playerRepo.Delete(ctx, char.PlayerID); err != nil {
				t.Error(err)
			}
		})
		return char
	}
	chars := []corecharacter.Character{newRosterChar(t), newRosterChar(t)}
	leader, member := chars[0], chars[1]
	if leader.PlayerID == member.PlayerID {
		t.Fatal("fixture must exercise cross-account consent")
	}
	lobby, err := combat.party.CreateParty(ctx, leader.ID, party.CreatePartyRequest{Speed: 18, Name: "AuthorizedRoster", StageID: "stage-00"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// Run exits may already have removed members; only the lobby must go.
		for _, id := range []string{member.ID, leader.ID} {
			if _, err := combat.party.LeaveParty(ctx, lobby.Party.ID, id); err != nil && !errors.Is(err, party.ErrCharacterNotInParty) && !errors.Is(err, party.ErrNotFound) {
				t.Error(err)
			}
		}
	})
	if _, err := combat.party.JoinParty(ctx, lobby.Party.ID, member.ID, ""); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, char := range chars {
			if err := exitRun(ctx, combat.challenge, char); err != nil {
				t.Error(err)
			}
		}
	})
	// This fixture constructs combat services without the later Tavern wiring.
	combat.challenge.SetExitEffects(func(context.Context, string) (*runhost.DeliveryOutcome, error) { return nil, nil })
	combat.dungeon.SetExitEffects(func(context.Context, string) (*runhost.DeliveryOutcome, error) { return nil, nil })
	// A Dungeon lobby hands its consented cross-account roster to the run host.
	t.Run("dungeon", func(t *testing.T) {
		lead, mate := newRosterChar(t), newRosterChar(t)
		lob, err := combat.party.CreateParty(ctx, lead.ID, party.CreatePartyRequest{Kind: party.KindDungeon, Speed: 18, Name: "Delve", StageID: dungeon.NativeMap0ID, MaxMembers: 4})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := combat.party.JoinParty(ctx, lob.Party.ID, mate.ID, ""); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := soc.timer.ReleaseLock(ctx, timer.CategorySleep, mate.ID); err != nil {
				t.Error(err)
			}
			for _, c := range []corecharacter.Character{mate, lead} {
				if err := exitRun(ctx, combat.dungeon, c); err != nil {
					t.Error(err)
				}
				if _, err := combat.party.LeaveParty(ctx, lob.Party.ID, c.ID); err != nil && !errors.Is(err, party.ErrCharacterNotInParty) && !errors.Is(err, party.ErrNotFound) {
					t.Error(err)
				}
			}
		})
		enter := func(c corecharacter.Character) error {
			_, err := combat.dungeon.EnterParty(ctx, c.PlayerID, c.ID, lob.Party.ID)
			return err
		}
		if err := enter(mate); !errors.Is(err, party.ErrNotPartyLeader) {
			t.Fatalf("nonleader accepted: %v", err)
		}
		// An Adventure start never takes a Dungeon roster.
		if _, err := combat.normal.EnterParty(ctx, lead.PlayerID, lead.ID, lob.Party.ID); !errors.Is(err, party.ErrLobbyKind) {
			t.Fatalf("Adventure start of a Dungeon lobby: %v", err)
		}
		if err := soc.timer.SetLock(ctx, timer.CategorySleep, mate.ID, time.Minute); err != nil {
			t.Fatal(err)
		}
		if err := enter(lead); !errors.Is(err, party.ErrMemberBusy) {
			t.Fatalf("sleeping member accepted: %v", err)
		}
		if err := soc.timer.ReleaseLock(ctx, timer.CategorySleep, mate.ID); err != nil {
			t.Fatal(err)
		}
		if err := enter(lead); err != nil {
			t.Fatalf("consented cross-account party rejected: %v", err)
		}
		obs, err := combat.dungeon.ObserveRun(ctx, mate.PlayerID, mate.ID)
		if err != nil || obs == nil || obs.LeaderID != lead.ID || obs.PartyID != lob.Party.ID {
			t.Fatalf("member discovery: %+v %v", obs, err)
		}
		// Every other entry sees the Dungeon enrollment on the shared host.
		if _, err := combat.challenge.Enroll(ctx, mate.PlayerID, "busy", runhost.Admission{ActorID: mate.ID, Name: "busy", StageID: "0", Speed: 3}); !errors.Is(err, runhost.ErrBusy) {
			t.Fatalf("busy member accepted: %v", err)
		}
		if _, err := soc.home.Sleep(ctx, mate.ID, ""); !errors.Is(err, party.ErrMemberBusy) {
			t.Fatal("sleep bypassed Dungeon enrollment", err)
		}
	})
	t.Run("normal run owns live state", func(t *testing.T) {
		combat.normal.SetExitEffects(func(context.Context, string) (*runhost.DeliveryOutcome, error) { return nil, nil })
		for _, c := range chars {
			for _, host := range []runExiter{combat.normal, combat.challenge} {
				if err := exitRun(ctx, host, c); err != nil {
					t.Fatal(err)
				}
			}
		}
		if _, err := combat.party.LeaveParty(ctx, lobby.Party.ID, member.ID); err != nil {
			t.Fatal(err)
		}
		entry, err := combat.normal.Enroll(ctx, member.PlayerID, "normal-owned", runhost.Admission{ActorID: member.ID, Name: "normal-owned-run", StageID: adventure.StarterAdventure, Mode: "normal", Speed: 3})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := soc.home.Sleep(ctx, member.ID, ""); !errors.Is(err, party.ErrMemberBusy) {
			t.Fatal("sleep bypassed enrollment", err)
		}
		if _, err := combat.dungeon.Enroll(ctx, member.PlayerID, "dungeon-busy", runhost.Admission{ActorID: member.ID, Name: "busy", StageID: dungeon.NativeMap0ID, Speed: 3}); !errors.Is(err, runhost.ErrBusy) {
			t.Fatal("Dungeon bypassed enrollment", err)
		}
		if _, err := combat.challenge.Enroll(ctx, member.PlayerID, "busy", runhost.Admission{ActorID: member.ID, Name: "busy", StageID: "0", Speed: 3}); !errors.Is(err, runhost.ErrBusy) {
			t.Fatal("Challenge bypassed enrollment", err)
		}
		called := false
		if _, err := core.economy.ExecuteTransaction(ctx, economy.TransactionRequest{CharacterID: member.ID}, func(*economy.TxContext) error { called = true; return nil }); !errors.Is(err, runhost.ErrBusy) || called {
			t.Fatal("actor mutation bypassed enrollment", err)
		}
		if err := core.txProvider.RunInTx(ctx, func(ctx context.Context) error {
			_, err := normalWriter(core).FindByIDForUpdate(ctx, member.ID)
			return err
		}); !errors.Is(err, runhost.ErrBusy) {
			t.Fatal("live-state writer bypassed enrollment", err)
		}
		if err := normalWriter(core).Delete(ctx, member.ID); !errors.Is(err, runhost.ErrBusy) {
			t.Fatal("deletion orphaned an enrolled actor", err)
		}
		// Incoming peer credits remain valid and must survive later native exit.
		start, err := core.charRepo.FindByID(ctx, member.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := core.txProvider.RunInTx(ctx, func(ctx context.Context) error {
			c, err := core.charRepo.FindByIDForUpdate(ctx, member.ID)
			if err != nil {
				return err
			}
			if err := c.AddMoney(7); err != nil {
				return err
			}
			return core.charRepo.Update(ctx, c)
		}); err != nil {
			t.Fatal(err)
		}
		// This fixture constructs combat services without the later Tavern wiring.
		combat.normal.SetExitEffects(func(context.Context, string) (*runhost.DeliveryOutcome, error) { return nil, nil })
		if _, err := combat.normal.Command(ctx, runhost.Command{PlayerID: member.PlayerID, ActorID: member.ID, RunID: entry.Command.RunID, ID: "exit", Version: 1, Action: "exit"}); err != nil {
			t.Fatal(err)
		}
		if after, err := core.charRepo.FindByID(ctx, member.ID); err != nil || after.Money != start.Money+7 {
			t.Fatal("exit overwrote a peer credit", after, err)
		}
	})
	// The other gates read the run host's enrollment, which covers every run kind.
	t.Run("challenge run owns live state", func(t *testing.T) {
		if _, err := db.ExecContext(ctx, `UPDATE characters SET experience = 0 WHERE id = ?`, member.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := combat.challenge.Enroll(ctx, member.PlayerID, "gates", runhost.Admission{ActorID: member.ID, Name: "gates", StageID: "0", Speed: 3}); err != nil {
			t.Fatal(err)
		}
		if _, err := soc.home.Sleep(ctx, member.ID, ""); !errors.Is(err, party.ErrMemberBusy) {
			t.Fatal("sleep bypassed Challenge enrollment", err)
		}
		if _, err := combat.dungeon.Enroll(ctx, member.PlayerID, "dungeon-busy", runhost.Admission{ActorID: member.ID, Name: "busy", StageID: dungeon.NativeMap0ID, Speed: 3}); !errors.Is(err, runhost.ErrBusy) {
			t.Fatal("Dungeon bypassed Challenge enrollment", err)
		}
		if _, err := combat.normal.Enroll(ctx, member.PlayerID, "normal-busy", runhost.Admission{ActorID: member.ID, Name: "normal-busy", StageID: adventure.StarterAdventure, Mode: "normal", Speed: 3}); !errors.Is(err, runhost.ErrBusy) {
			t.Fatal("normal run bypassed Challenge enrollment", err)
		}
		if _, err := combat.pvp.CreateRoom(ctx, member.ID, pvp.CreateRoomRequest{Name: "busy", Bet: pvp.MinBet}); !errors.Is(err, runhost.ErrBusy) {
			t.Fatal("PvP lobby bypassed Challenge enrollment", err)
		}
		if err := exitRun(ctx, combat.challenge, member); err != nil {
			t.Fatal(err)
		}
	})
}

// stage26Fixture wires production services on MariaDB and Valkey with one
// stage-26-eligible character per name, cleaned up with its once lock.
func stage26Fixture(t *testing.T, names ...string) (*coreServices, *socServices, *cmbtServices, []corecharacter.Character) {
	t.Helper()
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
	// The fixture constructs combat services without the later Tavern wiring.
	combat.normal.SetExitEffects(func(context.Context, string) (*runhost.DeliveryOutcome, error) { return nil, nil })
	chars := make([]corecharacter.Character, len(names))
	for i, name := range names {
		c, err := database.CreateTestCharacterWithFunds(ctx, db, name+id.New()[:8], 1000)
		if err != nil {
			t.Fatal(err)
		}
		c.Level, c.Stats.HP, c.Stats.MaxHP = 99, 500, 500
		if err := core.charRepo.Update(ctx, c); err != nil {
			t.Fatal(err)
		}
		chars[i] = c
		t.Cleanup(func() {
			if err := soc.timer.ReleaseLock(ctx, timer.CategoryDungeonOnce, c.ID); err != nil {
				t.Error(err)
			}
			if err := core.charRepo.Delete(ctx, c.ID); err != nil {
				t.Error(err)
			}
			if err := core.playerRepo.Delete(ctx, c.PlayerID); err != nil {
				t.Error(err)
			}
		})
	}
	return core, soc, combat, chars
}

func exitNormalRun(t *testing.T, combat *cmbtServices, c corecharacter.Character, entry runhost.Receipt) {
	t.Helper()
	if _, err := combat.normal.Command(context.Background(), runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: entry.Command.RunID, ID: "exit-" + id.New()[:8], Version: entry.Version, Action: "exit"}); err != nil {
		t.Fatal(err)
	}
}

// Stage 26 once per wake across Party creation and solo entry on production
// Valkey (quest.cgi:594–599 $m{once}=1; cleared only on waking at Home).
func TestCombatAdmissionProduction_Stage26OncePerWake(t *testing.T) {
	ctx := context.Background()
	_, soc, combat, chars := stage26Fixture(t, "S26L_", "S26M_")
	leader, member := chars[0], chars[1]
	stage26 := party.CreatePartyRequest{Speed: 18, Name: "Stage26Party", StageID: "stage-26", MaxMembers: 2}
	lobby, err := combat.party.CreateParty(ctx, leader.ID, stage26)
	if err != nil {
		t.Fatal(err)
	}
	switch lobby.Party.Season {
	case "spring", "summer", "autumn", "winter":
	default:
		t.Fatalf("stage-26 lobby did not retain a catalog season: %q", lobby.Party.Season)
	}
	if _, err := combat.party.JoinParty(ctx, lobby.Party.ID, member.ID, ""); err != nil {
		t.Fatal(err)
	}
	for c, want := range map[string]bool{leader.ID: true, member.ID: false} {
		if locked, err := soc.timer.IsLocked(ctx, timer.CategoryDungeonOnce, c); err != nil || locked != want {
			t.Fatalf("once lock for %s = %v (err=%v), want %v", c, locked, err, want)
		}
	}
	for _, c := range []string{member.ID, leader.ID} {
		if _, err := combat.party.LeaveParty(ctx, lobby.Party.ID, c); err != nil {
			t.Fatal(err)
		}
	}
	// Leaving does not restore the quota for either entry route.
	if _, err := combat.party.CreateParty(ctx, leader.ID, stage26); !errors.Is(err, timer.ErrOnceQuotaUsed) {
		t.Fatalf("leader re-created stage-26 party: %v", err)
	}
	if _, err := combat.normal.Enroll(ctx, leader.PlayerID, "s26-blocked", runhost.Admission{ActorID: leader.ID, Name: "solo-quest", StageID: "stage-26", Mode: "normal", Speed: 3}); !errors.Is(err, timer.ErrOnceQuotaUsed) {
		t.Fatalf("leader entered stage-26 solo: %v", err)
	}
	// Waking at Home releases the quota.
	if err := soc.timer.ReleaseLock(ctx, timer.CategoryDungeonOnce, leader.ID); err != nil {
		t.Fatal(err)
	}
	entry, err := combat.normal.Enroll(ctx, leader.PlayerID, "s26-after-wake", runhost.Admission{ActorID: leader.ID, Name: "solo-quest", StageID: "stage-26", Mode: "normal", Speed: 3})
	if err != nil {
		t.Fatalf("leader rejected after wake: %v", err)
	}
	exitNormalRun(t, combat, leader, entry)
}

// One character racing solo entry against Party creation for stage 26 gets
// exactly one admission; the others are rejected without unexpected errors.
func TestCombatAdmissionProduction_Stage26ConcurrentSoloAndParty(t *testing.T) {
	ctx := context.Background()
	_, soc, combat, chars := stage26Fixture(t, "S26R_")
	c := chars[0]
	var mu sync.Mutex
	var lobbies []string
	var entries []runhost.Receipt
	var fns []func() error
	for i := 0; i < 3; i++ {
		key, name := fmt.Sprintf("s26-race-%d", i), fmt.Sprintf("Race%d", i)
		fns = append(fns,
			func() error {
				entry, err := combat.normal.Enroll(ctx, c.PlayerID, key, runhost.Admission{ActorID: c.ID, Name: "solo-quest", StageID: "stage-26", Mode: "normal", Speed: 3})
				if err == nil {
					mu.Lock()
					entries = append(entries, entry)
					mu.Unlock()
				}
				return err
			},
			func() error {
				lobby, err := combat.party.CreateParty(ctx, c.ID, party.CreatePartyRequest{Speed: 18, Name: name, StageID: "stage-26"})
				if err == nil {
					mu.Lock()
					lobbies = append(lobbies, lobby.Party.ID)
					mu.Unlock()
				}
				return err
			})
	}
	errs := testutil.RunRace(fns...)
	for _, p := range lobbies {
		if _, err := combat.party.LeaveParty(ctx, p, c.ID); err != nil {
			t.Error(err)
		}
	}
	for _, e := range entries {
		exitNormalRun(t, combat, c, e)
	}
	admitted := 0
	for _, err := range errs {
		switch {
		case err == nil:
			admitted++
		case errors.Is(err, timer.ErrOnceQuotaUsed), errors.Is(err, party.ErrAlreadyInParty),
			errors.Is(err, party.ErrMemberBusy), errors.Is(err, runhost.ErrBusy):
		default:
			t.Errorf("unexpected admission error (deadlock=%v): %v", testutil.IsDeadlockError(err), err)
		}
	}
	if admitted != 1 || len(lobbies)+len(entries) != 1 {
		t.Fatalf("admitted %d (lobbies=%v entries=%d), want exactly one: %v", admitted, lobbies, len(entries), errs)
	}
	if locked, err := soc.timer.IsLocked(ctx, timer.CategoryDungeonOnce, c.ID); err != nil || !locked {
		t.Fatalf("winner's once lock missing: %v %v", locked, err)
	}
}

// runExiter is a run host's observation and command port.
type runExiter interface {
	ObserveRun(ctx context.Context, player, actor string) (*runhost.Observation, error)
	Command(context.Context, runhost.Command) (runhost.Receipt, error)
}

// exitRun exits c's run on svc, if any.
func exitRun(ctx context.Context, svc runExiter, c corecharacter.Character) error {
	obs, err := svc.ObserveRun(ctx, c.PlayerID, c.ID)
	if err != nil || obs == nil {
		return err
	}
	_, err = svc.Command(ctx, runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: obs.RunID, ID: "exit-" + id.New(), Version: obs.Version, Action: "exit"})
	return err
}
