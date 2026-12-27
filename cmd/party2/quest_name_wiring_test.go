package main

import (
	"context"
	"errors"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil"
)

const questNameMoney = 1000

type questNameFixture struct{ hookWiringFixture }

func newQuestNameFixture(t *testing.T) questNameFixture {
	t.Helper()
	return questNameFixture{newHookWiringFixture(t, newIsolatedValkeyClient(t), func(soc *socServices) {
		soc.battleSpeeds = map[int]time.Duration{3: time.Nanosecond}
	})}
}

func (f questNameFixture) prepare(t *testing.T, c corecharacter.Character) corecharacter.Character {
	t.Helper()
	if _, err := f.db.ExecContext(t.Context(), `UPDATE characters SET money = ?, level = 15, job_level = 99 WHERE id = ?`, questNameMoney, c.ID); err != nil {
		t.Fatal(err)
	}
	return c
}

func (f questNameFixture) actor(t *testing.T) corecharacter.Character {
	t.Helper()
	return f.prepare(t, createAdditionalTestCharacter(t, f.hookWiringFixture))
}

func (f questNameFixture) guildLeader(t *testing.T) corecharacter.Character {
	t.Helper()
	g, c, err := database.CreateTestGuildWithLeader(t.Context(), f.db, "q"+id.New()[:8], questNameMoney)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, f.db, c)
	t.Cleanup(func() {
		if _, err := f.db.ExecContext(context.Background(), `DELETE FROM guilds WHERE id = ?`, g.ID); err != nil {
			t.Error(err)
		}
	})
	if _, err := f.db.ExecContext(t.Context(), `UPDATE guilds SET color = '#33CCFF' WHERE id = ?`, g.ID); err != nil {
		t.Fatal(err)
	}
	return f.prepare(t, c)
}

// questKind opens a quest and returns how its only member leaves it. The Party
// and Dungeon kinds use stages that consume the once quota.
type questKind struct {
	name  string
	actor func(*testing.T) corecharacter.Character
	open  func(ctx context.Context, c corecharacter.Character, name string) (leave func() error, err error)
}

func (f questNameFixture) kinds() []questKind {
	lobby := func(kind, stage string) func(context.Context, corecharacter.Character, string) (func() error, error) {
		return func(ctx context.Context, c corecharacter.Character, name string) (func() error, error) {
			d, err := f.cmbt.party.CreateParty(ctx, c.ID, party.CreatePartyRequest{Kind: kind, Name: name, StageID: stage, Speed: 3})
			return func() error { _, err := f.cmbt.party.LeaveParty(ctx, d.Party.ID, c.ID); return err }, err
		}
	}
	type host interface {
		Enroll(context.Context, string, string, runhost.Admission) (runhost.Receipt, error)
		Command(context.Context, runhost.Command) (runhost.Receipt, error)
	}
	solo := func(runs host, stage string) func(context.Context, corecharacter.Character, string) (func() error, error) {
		return func(ctx context.Context, c corecharacter.Character, name string) (func() error, error) {
			r, err := runs.Enroll(ctx, c.PlayerID, id.New(), runhost.Admission{ActorID: c.ID, Name: name, StageID: stage, Speed: 3})
			return func() error {
				_, err := runs.Command(ctx, runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: r.Command.RunID, ID: id.New(), Version: r.Version, Action: "exit"})
				return err
			}, err
		}
	}
	return []questKind{
		{"party", f.actor, lobby("", "stage-26")},
		{"dungeon", f.actor, lobby(party.KindDungeon, "native-map-16")},
		{"challenge", f.actor, lobby(party.KindChallenge, "0")},
		{"pvp", f.actor, func(ctx context.Context, c corecharacter.Character, name string) (func() error, error) {
			d, err := f.cmbt.pvp.CreateRoom(ctx, c.ID, pvp.CreateRoomRequest{Name: name, Bet: 100})
			return func() error { _, err := f.cmbt.pvp.LeaveRoom(ctx, c.ID, d.Room.ID); return err }, err
		}},
		{"gvg", f.guildLeader, func(ctx context.Context, c corecharacter.Character, name string) (func() error, error) {
			d, err := f.cmbt.gvg.CreateRoom(ctx, c.ID, gvg.CreateRoomRequest{Name: name})
			return func() error { _, err := f.cmbt.gvg.LeaveRoom(ctx, c.ID, d.Room.ID); return err }, err
		}},
		{"solo adventure", f.actor, solo(f.cmbt.normal, "stage-26")},
		{"solo dungeon", f.actor, solo(f.cmbt.dungeon, "native-map-16")},
		{"solo challenge", f.actor, solo(f.cmbt.challenge, "0")},
	}
}

// Every kind of quest shares one namespace (quest.cgi:572–574, 627–629, 727–729,
// 791–793, 843–845). A refused creation costs nothing, and the last exit frees the name.
func TestQuestNameIsUniqueAcrossKinds(t *testing.T) {
	t.Parallel()
	f := newQuestNameFixture(t)
	ctx := t.Context()
	kinds := f.kinds()
	rivals := make([]corecharacter.Character, len(kinds))
	for i, k := range kinds {
		rivals[i] = k.actor(t)
	}
	for _, held := range kinds {
		// A run and a Colosseum room compare names from JSON, a lobby in Go.
		name := questName("名前Ａ")
		leave, err := held.open(ctx, held.actor(t), name)
		if err != nil {
			t.Fatalf("%s: %v", held.name, err)
		}
		for i, k := range kinds {
			if _, err := k.open(ctx, rivals[i], name); !errors.Is(err, runhost.ErrNameTaken) {
				t.Errorf("%s under a live %s's name: %v, want ErrNameTaken", k.name, held.name, err)
			}
			c, err := f.core.charRepo.FindByID(ctx, rivals[i].ID)
			if err != nil {
				t.Fatal(err)
			}
			used, err := f.soc.timer.IsLocked(ctx, timer.CategoryDungeonOnce, c.ID)
			if c.Money != questNameMoney || used || err != nil {
				t.Errorf("refused %s cost money %d or quota %v (%v)", k.name, questNameMoney-c.Money, used, err)
			}
		}
		if err := leave(); err != nil {
			t.Fatalf("%s leave: %v", held.name, err)
		}
		again, err := held.open(ctx, held.actor(t), name)
		if err != nil {
			t.Fatalf("%s name after its last exit: %v", held.name, err)
		}
		if err := again(); err != nil {
			t.Fatal(err)
		}
	}
}

// Workers of every kind race for one name; one quest opens.
func TestQuestNameConcurrentCreation(t *testing.T) {
	t.Parallel()
	f := newQuestNameFixture(t)
	kinds := f.kinds()
	name := questName("race")
	fns := make([]func() error, testutil.GetStressConfig().Workers)
	leaves := make([]func() error, len(fns))
	for i := range fns {
		k := kinds[i%len(kinds)]
		c := k.actor(t)
		fns[i] = func() error {
			leave, err := k.open(t.Context(), c, name)
			if err == nil {
				leaves[i] = leave
			}
			return err
		}
	}
	opened := 0
	for i, err := range testutil.RunRace(fns...) {
		switch {
		case err == nil:
			opened++
			if err := leaves[i](); err != nil {
				t.Error(err)
			}
		case !errors.Is(err, runhost.ErrNameTaken):
			t.Errorf("%s: %v", kinds[i%len(kinds)].name, err)
		}
	}
	if opened != 1 {
		t.Fatalf("%d quests opened under one name", opened)
	}
}

// かいし hands a waiting room to its run while another player keeps trying its name.
func TestQuestNameSurvivesHandoff(t *testing.T) {
	t.Parallel()
	f := newQuestNameFixture(t)
	ctx := t.Context()
	start := map[string]func(name string) (exit func() error, begin func() error){
		"party": func(name string) (func() error, func() error) {
			c := f.actor(t)
			d, err := f.cmbt.party.CreateParty(ctx, c.ID, party.CreatePartyRequest{Name: name, StageID: "stage-00", Speed: 3})
			if err != nil {
				t.Fatal(err)
			}
			var r runhost.Receipt
			return func() error {
				_, err := f.cmbt.normal.Command(ctx, runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: r.Command.RunID, ID: id.New(), Version: r.Version, Action: "exit"})
				return err
			}, func() (err error) { r, err = f.cmbt.normal.EnterParty(ctx, c.PlayerID, c.ID, d.Party.ID); return err }
		},
		"pvp": func(name string) (func() error, func() error) {
			a, b := f.actor(t), f.actor(t)
			d, err := f.cmbt.pvp.CreateRoom(ctx, a.ID, pvp.CreateRoomRequest{Name: name, Bet: 100, MaxMembers: 2, Speed: 3})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.cmbt.pvp.JoinRoom(ctx, b.ID, d.Room.ID, ""); err != nil {
				t.Fatal(err)
			}
			for c, color := range map[string]string{a.ID: pvp.ColorRed, b.ID: pvp.ColorBlue} {
				if _, err := f.cmbt.pvp.SelectTeam(ctx, c, d.Room.ID, color); err != nil {
					t.Fatal(err)
				}
			}
			var r runhost.Receipt
			return func() error {
				for _, c := range []corecharacter.Character{a, b} {
					var err error
					if r, err = f.cmbt.pvpRuns.Command(ctx, runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: r.Command.RunID, ID: id.New(), Version: r.Version, Action: "exit"}); err != nil {
						return err
					}
				}
				return nil
			}, func() (err error) { r, err = f.cmbt.pvpRuns.EnterParty(ctx, a.PlayerID, a.ID, d.Room.ID); return err }
		},
	}
	for kind, prepare := range start {
		name := questName("handoff")
		exit, begin := prepare(name)
		rival := f.actor(t)
		attempt := func() error {
			_, err := f.cmbt.party.CreateParty(ctx, rival.ID, party.CreatePartyRequest{Name: name, StageID: "stage-00", Speed: 3})
			return err
		}
		done := make(chan struct{})
		began, polled := testutil.RunRace2(func() error { defer close(done); return begin() }, func() error {
			for {
				if err := attempt(); !errors.Is(err, runhost.ErrNameTaken) {
					return errors.Join(errors.New("name was free during the handoff"), err)
				}
				select {
				case <-done:
					return nil
				default:
				}
			}
		})
		if began != nil || polled != nil {
			t.Fatalf("%s: begin %v, rival %v", kind, began, polled)
		}
		if err := attempt(); !errors.Is(err, runhost.ErrNameTaken) {
			t.Fatalf("%s: started run lost its name: %v", kind, err)
		}
		if err := exit(); err != nil {
			t.Fatalf("%s exit: %v", kind, err)
		}
		if err := attempt(); err != nil {
			t.Fatalf("%s name after the run ended: %v", kind, err)
		}
	}
}

// A retried solo start, also one racing the original, returns the receipt; a
// creation that rolls back leaves its name free.
func TestQuestNameRetryAndRollback(t *testing.T) {
	t.Parallel()
	f := newQuestNameFixture(t)
	ctx := t.Context()
	c, name, key := f.actor(t), questName("retry"), id.New()

	poor := f.actor(t)
	if _, err := f.cmbt.pvp.CreateRoom(ctx, poor.ID, pvp.CreateRoomRequest{Name: name, Bet: questNameMoney + 1}); !errors.Is(err, pvp.ErrInsufficientBetFunds) {
		t.Fatalf("unaffordable bet: %v", err)
	}

	// Names compare as they are stored: normalized.
	if _, err := f.cmbt.party.CreateParty(ctx, f.actor(t).ID, party.CreatePartyRequest{Name: name + "か\u3099", StageID: "stage-00", Speed: 3}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.cmbt.pvp.CreateRoom(ctx, poor.ID, pvp.CreateRoomRequest{Name: name + "が", Bet: 10}); !errors.Is(err, runhost.ErrNameTaken) {
		t.Fatalf("composed form of a live name: %v", err)
	}

	var receipts [2]runhost.Receipt
	enroll := func(i int) func() error {
		return func() (err error) {
			receipts[i], err = f.cmbt.normal.Enroll(ctx, c.PlayerID, key, runhost.Admission{ActorID: c.ID, Name: name, StageID: "stage-00", Speed: 3})
			return err
		}
	}
	if a, b := testutil.RunRace2(enroll(0), enroll(1)); a != nil || b != nil || receipts[0].Command != receipts[1].Command {
		t.Fatalf("racing retries: %v, %v, %+v, %+v", a, b, receipts[0].Command, receipts[1].Command)
	}
	if err := enroll(1)(); err != nil || receipts[0].Command != receipts[1].Command {
		t.Fatalf("later retry: %v, %+v", err, receipts[1].Command)
	}
	if _, err := f.cmbt.normal.Command(ctx, runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: receipts[0].Command.RunID, ID: id.New(), Version: receipts[0].Version, Action: "exit"}); err != nil {
		t.Fatal(err)
	}
}
