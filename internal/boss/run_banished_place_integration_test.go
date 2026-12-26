package boss_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/boss"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/stagedata"
)

// banishedRoom is a room of size members where Dejon has just banished the
// first of them, with 7 gold in stock. Setting rng.v to 0 makes the boss attack.
func banishedRoom(t *testing.T, size, capacity int) (f *sealFixture, rng *fixedRNG, runID string, gone corecharacter.Character, rest []corecharacter.Character) {
	t.Helper()
	rng = &fixedRNG{v: 0.99} // the last NPC choice, デジョン
	f = newStageFixture(t, rng, boss.BossStage{Name: "@試練@", LeaderName: "王", Speed: 12, MaxMembers: capacity,
		Treasures: stagedata.Treasure{Items: []string{"item-059"}},
		Bosses:    []boss.BossMonster{{Name: "王", HP: 900000, Defense: 900000, Attack: 1, Agility: 1}}})
	runID = f.open(t)
	for range size {
		c := f.hero(t)
		f.join(t, c, runID)
		rest = append(rest, c)
	}
	gone, rest = rest[0], rest[1:]
	f.editRun(t, runID, func(r *boss.Run) {
		r.Actor(gone.ID).HP = 0
		p := r.Recipients[gone.ID]
		p.Pending.Gold = 7
		r.Recipients[gone.ID] = p
	})
	// The ledger row takes the stock at the banishing command.
	if _, err := f.command(rest[0], runID, "attack", f.room(t).Leader); err != nil {
		t.Fatal(err)
	}
	if r := f.room(t); !r.HoldsPlace(gone.ID) || slices.Contains(r.Roster, gone.ID) {
		t.Fatalf("banished line: roster=%v actors=%+v", r.Roster, r.Battle.Actors)
	}
	return f, rng, runID, gone, rest
}

func (f *sealFixture) tryJoin(c corecharacter.Character, runID string) error {
	_, err := f.svc.Join(context.Background(), c.PlayerID, c.ID, runID, id.New())
	return err
}

func TestSealingBanishedPlaceRefusesRejoinAndCounts(t *testing.T) {
	f, rng, runID, a, rest := banishedRoom(t, 2, 2)
	b, late := rest[0], f.hero(t)
	before, version := f.character(t, a.ID), f.room(t).Version
	if err := f.tryJoin(a, runID); !errors.Is(err, runhost.ErrPlaceHeld) {
		t.Fatalf("rejoin with a standing place = %v", err)
	}
	if err := f.tryJoin(late, runID); !errors.Is(err, runhost.ErrRoomFull) {
		t.Fatalf("join past a standing place = %v", err)
	}
	if got := f.character(t, a.ID); got.Tired != before.Tired || got.Stats != before.Stats || f.room(t).Version != version {
		t.Fatal("a refused join changed state")
	}
	f.assertQuestRow(t, runID, 1, false, b.Name, a.Name)

	// The next response drops the line; the player rejoins with the saved HP.
	rng.v = 0
	if _, err := f.command(b, runID, "attack", f.room(t).Leader); err != nil {
		t.Fatal(err)
	}
	if r := f.room(t); r.Actor(a.ID) != nil {
		t.Fatalf("a response kept the banished line: %+v", r.Battle.Actors)
	}
	if got := f.character(t, a.ID).Tired; got != before.Tired {
		t.Fatalf("dropping the line charged tired %d, want %d", got, before.Tired)
	}
	f.assertQuestRow(t, runID, 1, true, b.Name)
	f.join(t, a, runID)
	if r := f.room(t); r.Actor(a.ID).HP != a.Stats.HP || r.Recipients[a.ID].Pending.Gold != 7 {
		t.Fatalf("rejoined line %+v recipient %+v", r.Actor(a.ID), r.Recipients[a.ID])
	}
}

// ＠まえ lists the fallen line among the enemies, so the response keeps it
// (_skill.cgi:894–909).
func TestSealingBanishedPlaceSurvivesFormation(t *testing.T) {
	f, rng, runID, a, rest := banishedRoom(t, 3, 6)
	rng.v = 0
	if _, err := f.command(rest[0], runID, "front", ""); err != nil {
		t.Fatal(err)
	}
	if r := f.room(t); !r.HoldsPlace(a.ID) || r.Log[len(r.Log)-1].Name != "王" {
		t.Fatalf("formation dropped the line or no response came: %+v", r.Log[len(r.Log)-1])
	}
	if _, err := f.command(rest[0], runID, "attack", f.room(t).Leader); err != nil {
		t.Fatal(err)
	}
	if f.room(t).Actor(a.ID) != nil {
		t.Fatal("the next response kept the line")
	}
}

func TestSealingBanishedPlayerFleesAsMember(t *testing.T) {
	ctx := context.Background()
	f, _, runID, a, rest := banishedRoom(t, 2, 6)
	before := f.character(t, a.ID)
	if before.Stats.HP != a.Stats.HP {
		t.Fatalf("dejon wrote HP %d", before.Stats.HP)
	}
	f.editRun(t, runID, func(r *boss.Run) { r.Actor(a.ID).MP = 33 })
	if view, err := f.svc.SpectateRoom(ctx, a.ID, runID); err != nil || view == nil {
		t.Fatalf("banished player cannot watch: %+v %v", view, err)
	}
	// Another spectator leaves without touching the room.
	version := f.room(t).Version
	other := f.hero(t)
	if _, err := f.svc.LeaveRoom(ctx, other.PlayerID, other.ID, runID); err != nil || f.room(t).Version != version {
		t.Fatalf("a plain spectator's leave: %v", err)
	}
	if _, err := f.svc.LeaveRoom(ctx, other.PlayerID, a.ID, runID); !errors.Is(err, runhost.ErrForbidden) || !f.room(t).HoldsPlace(a.ID) {
		t.Fatalf("a foreign player's leave = %v", err)
	}
	// A lost acknowledgement, then the client's retry.
	f.lose.Store(true)
	for range 2 {
		if _, err := f.svc.LeaveRoom(ctx, a.PlayerID, a.ID, runID); err != nil {
			t.Fatal(err)
		}
	}
	got := f.character(t, a.ID)
	if got.Stats.HP != 0 || got.Stats.MP != 33 || got.Tired != before.Tired+4 || got.Money != before.Money+7 {
		t.Fatalf("exit: hp=%d mp=%d tired=%d money=%d from %+v", got.Stats.HP, got.Stats.MP, got.Tired, got.Money, before)
	}
	r := f.room(t)
	if r.Actor(a.ID) != nil || r.Recipients[a.ID].Disposition != "exit" || !slices.Equal(r.Roster, []string{rest[0].ID}) {
		t.Fatalf("after the exit: roster=%v recipient=%+v", r.Roster, r.Recipients[a.ID])
	}
	if applied := r.Recipients[a.ID].Applied; applied.Gold != 7 {
		t.Fatalf("applied = %+v", applied)
	}
}

// A standing line keeps the room past its last member and a defeated leader;
// its own exit or the idle cleanup ends the room, and the stage reopens clean.
func TestSealingBanishedPlaceKeepsRoom(t *testing.T) {
	ctx := context.Background()
	for _, idle := range []bool{false, true} {
		f, rng, runID, a, rest := banishedRoom(t, 2, 6)
		rng.v = 0
		f.editRun(t, runID, func(r *boss.Run) { r.Actor(r.Leader).HP = 0 })
		// No enemy responds, so sealing keeps the place without Hero Count or a chest share.
		if _, err := f.command(rest[0], runID, "seal", ""); err != nil {
			t.Fatal(err)
		}
		if r := f.room(t); !r.HoldsPlace(a.ID) || f.character(t, a.ID).HeroCount != a.HeroCount {
			t.Fatalf("sealing changed the place: %+v", r.Battle.Actors)
		}
		if _, err := f.command(rest[0], runID, "exit", ""); err != nil {
			t.Fatal(err)
		}
		if r := f.room(t); r == nil || len(r.Roster) != 0 || !r.HoldsPlace(a.ID) {
			t.Fatalf("the last member's exit removed the place: %+v", r)
		}
		tired := f.character(t, a.ID).Tired
		if idle {
			f.clock.Add(31 * time.Minute)
			f.owned[runID] = true
			if err := f.svc.SweepIdle(ctx); err != nil {
				t.Fatal(err)
			}
		} else {
			if _, err := f.svc.LeaveRoom(ctx, a.PlayerID, a.ID, runID); err != nil {
				t.Fatal(err)
			}
			tired += 7 // round 2
		}
		if f.room(t) != nil || f.character(t, a.ID).Tired != tired {
			t.Fatalf("idle=%v: room=%+v tired=%d want %d", idle, f.room(t), f.character(t, a.ID).Tired, tired)
		}
		if idle {
			if reopened := f.open(t); reopened == runID || f.tryJoin(a, reopened) != nil {
				t.Fatalf("reopened room %s refused the banished player", reopened)
			}
		}
	}
}

// A place standing while its player is in another room is charged, never
// unenrolled, and cannot be settled from there.
func TestSealingBanishedPlayerInAnotherRoom(t *testing.T) {
	f, _, runID, a, rest := banishedRoom(t, 2, 6)
	other := newSealFixture(t, fixedRNG{})
	otherID := other.open(t)
	other.join(t, a, otherID)
	if _, err := f.svc.LeaveRoom(context.Background(), a.PlayerID, a.ID, runID); !errors.Is(err, runhost.ErrBusy) {
		t.Fatalf("leave while enrolled elsewhere = %v", err)
	}
	before := f.character(t, a.ID)
	if _, err := f.command(rest[0], runID, "attack", f.room(t).Leader); err != nil {
		t.Fatal(err)
	}
	if got := f.character(t, a.ID); got.Tired != before.Tired+30 || !slices.Contains(other.room(t).Roster, a.ID) {
		t.Fatalf("second dejon: tired %d→%d roster=%v", before.Tired, got.Tired, other.room(t).Roster)
	}
	if run, err := other.svc.GetActorRun(context.Background(), a.PlayerID, a.ID); err != nil || run == nil {
		t.Fatalf("enrollment elsewhere lost: %+v %v", run, err)
	}
}

func TestSealingBanishedPlaceConcurrentLastJoin(t *testing.T) {
	f, _, runID, a, _ := banishedRoom(t, 2, 3)
	contenders := []corecharacter.Character{f.hero(t), f.hero(t), a}
	errs := make(chan error, len(contenders))
	start := make(chan struct{})
	for _, c := range contenders {
		go func() {
			<-start
			errs <- f.tryJoin(c, runID)
		}()
	}
	close(start)
	var joined, full, held int
	for range contenders {
		switch err := <-errs; {
		case err == nil:
			joined++
		case errors.Is(err, runhost.ErrRoomFull):
			full++
		case errors.Is(err, runhost.ErrPlaceHeld):
			held++
		default:
			t.Error(err)
		}
	}
	if r := f.room(t); joined != 1 || full != 1 || held != 1 || r.Occupied() != 3 {
		t.Fatalf("joined=%d full=%d held=%d occupied=%d", joined, full, held, r.Occupied())
	}
	// Every member line fights on; the place joins neither side.
	for _, x := range f.room(t).Battle.Actors {
		if x.ID != a.ID && x.TeamID != "allies" && x.TeamID != "enemies" {
			t.Fatalf("line %+v", x)
		}
	}
}

// Job79's time skip and job78's treasure retry rebuild the member list without
// an NPC response (_skill.cgi:6210–6215,6269).
func TestSealingBanishedPlaceFreedByRebuildingSkills(t *testing.T) {
	for _, tc := range []struct {
		name, job, entry string
		sp               int
		sealed           bool
	}{
		{"time skip", "job-79", "job-79-entry-2", 55, false},
		{"treasure retry", "job-78", "job-78-entry-6", 200, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, rng, runID, a, rest := banishedRoom(t, 2, 6)
			rng.v = 0.5 // no sleep from the skip; a successful retry
			f.editRun(t, runID, func(r *boss.Run) {
				b := r.Actor(rest[0].ID)
				b.Jobs.JobID, b.Jobs.SP = tc.job, tc.sp
				if tc.sealed {
					r.Actor(r.Leader).HP = 0
				}
			})
			target := ""
			if tc.sealed {
				if _, err := f.command(rest[0], runID, "seal", ""); err != nil {
					t.Fatal(err)
				}
				target = f.room(t).Boxes[0].ID
			}
			if !f.room(t).HoldsPlace(a.ID) {
				t.Fatal("no place to free")
			}
			if _, err := f.command(rest[0], runID, tc.entry, target); err != nil {
				t.Fatal(err)
			}
			if r := f.room(t); r.Actor(a.ID) != nil {
				t.Fatalf("place kept; last log row %+v", r.Log[len(r.Log)-1])
			}
		})
	}
}

// A timed-out room is gone for its spectators, though its penalties are not
// projected yet: the banished player just leaves (quest.cgi auto_delete_quest).
func TestSealingBanishedPlayerLeavesTimedOutRoom(t *testing.T) {
	f, _, runID, a, _ := banishedRoom(t, 2, 6)
	f.editRun(t, runID, func(r *boss.Run) { r.TimedOut = true })
	before := f.character(t, a.ID)
	if delivery, err := f.svc.LeaveRoom(context.Background(), a.PlayerID, a.ID, runID); err != nil || delivery != nil {
		t.Fatalf("leave a timed-out room: %+v, %v", delivery, err)
	}
	if after := f.character(t, a.ID); after.Tired != before.Tired || after.Stats != before.Stats || after.Money != before.Money {
		t.Fatalf("a timed-out room settled an exit: %+v from %+v", after, before)
	}
}

// Stock claimed elsewhere before the exit is neither paid again nor lost from
// the ledger's applied total.
func TestSealingBanishedExitKeepsClaimedLedger(t *testing.T) {
	ctx := context.Background()
	f, _, runID, a, _ := banishedRoom(t, 2, 6)
	other := newSealFixture(t, fixedRNG{})
	otherID := other.open(t)
	other.join(t, a, otherID)
	if _, err := other.command(a, otherID, "defend", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := other.command(a, otherID, "exit", ""); err != nil {
		t.Fatal(err)
	}
	claimed := f.character(t, a.ID).Money
	if claimed != a.Money+7 {
		t.Fatalf("the other room paid money %d, want %d", claimed, a.Money+7)
	}
	if _, err := f.svc.LeaveRoom(ctx, a.PlayerID, a.ID, runID); err != nil {
		t.Fatal(err)
	}
	var data []byte
	if err := f.db.QueryRowContext(ctx, `SELECT recipient_json FROM run_recipients WHERE run_id=? AND character_id=?`, runID, a.ID).Scan(&data); err != nil {
		t.Fatal(err)
	}
	var p runhost.Recipient
	if err := json.Unmarshal(data, &p); err != nil {
		t.Fatal(err)
	}
	if p.Disposition != "exit" || p.Applied.Gold != 7 || p.Pending != (runhost.Earnings{}) || f.character(t, a.ID).Money != claimed {
		t.Fatalf("ledger after the exit = %+v, money %d want %d", p, f.character(t, a.ID).Money, claimed)
	}
}
