package pvp_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/battletest"
	"github.com/witchcraze/party2re/internal/testutil/pvptest"
	"github.com/witchcraze/party2re/internal/testutil/runhosttest"
)

type runClock struct{ nanos atomic.Int64 }

func (c *runClock) Now() time.Time      { return time.Unix(0, c.nanos.Load()).UTC() }
func (c *runClock) add(d time.Duration) { c.nanos.Add(int64(d)) }

type runPenalty struct{}

func (runPenalty) ExtendLockUntil(context.Context, string, string, time.Time) error { return nil }

type zeroRNG struct{}

func (zeroRNG) Intn(int) int     { return 0 }
func (zeroRNG) Float64() float64 { return 0 }

const runBet = 100

type matchFixture struct {
	db     *sql.DB
	chars  *database.CharacterRepository
	claims *database.PvPTransitionRepository
	rooms  *memoryRoomRepository
	store  runhost.Store[pvp.Run]
	clock  *runClock
	lobby  *pvp.Service
	cfg    pvp.RunConfig
	svc    *pvp.RunService
	actors []corecharacter.Character
	roomID string
	exits  atomic.Int64
}

// newMatchFixture opens a lobby room with one bet per member; colors[i] is
// member i's team color, "" leaving it unset.
func newMatchFixture(t *testing.T, targetWins int, colors ...string) *matchFixture {
	t.Helper()
	return newRoomFixture(t, pvp.CreateRoomRequest{TargetWins: targetWins}, colors...)
}

// newRoomFixture is newMatchFixture with req's other creation inputs, such as
// 見学可 and 合言葉; members join with req.Password.
func newRoomFixture(t *testing.T, req pvp.CreateRoomRequest, colors ...string) *matchFixture {
	t.Helper()
	ctx := context.Background()
	f := &matchFixture{db: database.OpenTestDB(t), clock: &runClock{}, rooms: newMemoryRoomRepository()}
	f.clock.nanos.Store(time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC).UnixNano())
	var err error
	if f.chars, err = database.NewCharacterRepository(f.db); err != nil {
		t.Fatal(err)
	}
	if f.claims, err = database.NewPvPTransitionRepository(f.db); err != nil {
		t.Fatal(err)
	}
	store, err := database.NewRunRepository[pvp.Run](f.db)
	if err != nil {
		t.Fatal(err)
	}
	f.store = store
	invs, err := database.NewInventoryRepository(f.db)
	if err != nil {
		t.Fatal(err)
	}
	equips, err := database.NewEquipmentRepository(f.db)
	if err != nil {
		t.Fatal(err)
	}
	tx := database.NewTransactionProvider(f.db)
	runner, err := economy.NewService(f.chars, invs, economy.WithTransactionProvider(tx))
	if err != nil {
		t.Fatal(err)
	}
	customs, err := database.NewCustomSkillRepository(f.db)
	if err != nil {
		t.Fatal(err)
	}
	depots, err := database.NewDepotRepository(f.db)
	if err != nil {
		t.Fatal(err)
	}
	history, err := database.NewCharacterJobRepository(f.db)
	if err != nil {
		t.Fatal(err)
	}
	adapter, err := battle.NewService(battletest.WithStubs(), battle.WithCharacterRepository(f.chars), battle.WithCustomSkillRepository(customs), battle.WithInventoryRepository(invs), battle.WithDepotRepository(depots), battle.WithEquipmentRepository(equips), battle.WithJobHistoryRepository(history), battle.WithTransactionProvider(tx), battle.WithTransactionRunner(runner))
	if err != nil {
		t.Fatal(err)
	}
	jobs, err := job.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}
	prizes := newSQLPrizeRemitter(t, f.db)
	if f.lobby, err = pvp.NewService(f.rooms, f.chars, pvptest.WithStubs(), pvp.WithParticipantBuilder(adapter), pvp.WithPostBattleSettler(adapter), pvp.WithTransactionProvider(tx), pvp.WithTransitionRepository(f.claims), pvp.WithClock(f.clock.Now)); err != nil {
		t.Fatal(err)
	}
	for range colors {
		c, err := database.CreateTestCharacterWithFunds(ctx, f.db, id.New()[:8], 1000)
		if err != nil {
			t.Fatal(err)
		}
		database.RegisterCharacterCleanup(t, f.db, c)
		f.actors = append(f.actors, c)
	}
	req.Name, req.Speed, req.Bet, req.MaxMembers = "arena", 3, runBet, len(colors)
	room, err := f.lobby.CreateRoom(ctx, f.actors[0].ID, req)
	if err != nil {
		t.Fatal(err)
	}
	f.roomID = room.Room.ID
	t.Cleanup(func() {
		if _, err := f.db.ExecContext(context.Background(), "DELETE FROM pvp_room_transitions WHERE room_id = ?", f.roomID); err != nil {
			t.Errorf("cleanup DELETE pvp_room_transitions %s: %v", f.roomID, err)
		}
	})
	for i, c := range f.actors {
		if i > 0 {
			if _, err := f.lobby.JoinRoom(ctx, c.ID, f.roomID, req.Password); err != nil {
				t.Fatal(err)
			}
		}
		if colors[i] != "" {
			if _, err := f.lobby.SelectTeam(ctx, c.ID, f.roomID, colors[i]); err != nil {
				t.Fatal(err)
			}
		}
	}
	f.cfg = pvp.RunConfig{
		Common: runhosttest.WithStubs(runhost.Common{
			Characters: f.chars, Inventories: invs, Builder: adapter, Settler: adapter, Jobs: jobs,
			Penalty: runPenalty{}, Clock: f.clock, RNG: zeroRNG{},
			JobAssetRunner: runner, JobAssetDepots: depots, JobAssetEquipment: equips,
			ExitEffects: func(context.Context, string) (*runhost.DeliveryOutcome, error) { f.exits.Add(1); return nil, nil },
		}),
		Store: f.store, Lobby: f.lobby, Prizes: prizes,
	}
	f.restart(t)
	database.RegisterRunCleanup(t, f.db, f.svc.ID("party:"+f.roomID))
	return f
}

// restart rebuilds the service; continuation comes only from saved state.
func (f *matchFixture) restart(t *testing.T) {
	t.Helper()
	var err error
	if f.svc, err = pvp.NewRunService(f.cfg); err != nil {
		t.Fatal(err)
	}
}

func (f *matchFixture) start(t *testing.T, actor int) (runhost.Receipt, error) {
	t.Helper()
	c := f.actors[actor]
	return f.svc.EnterParty(context.Background(), c.PlayerID, c.ID, f.roomID)
}

func (f *matchFixture) run(t *testing.T, runID string) *pvp.Run {
	t.Helper()
	r, err := f.store.FindRun(context.Background(), runID)
	if err != nil || r == nil {
		t.Fatal(r, err)
	}
	return r
}

// stage saves a direct edit of the run, as a crash-free prior command would.
func (f *matchFixture) stage(t *testing.T, runID string, edit func(*pvp.Run)) {
	t.Helper()
	r := f.run(t, runID)
	edit(r)
	if err := f.store.WithRunForUpdate(context.Background(), runID, false, func(ctx context.Context) error {
		version := r.Version
		r.Version++
		return f.store.SaveRun(ctx, *r, version)
	}); err != nil {
		t.Fatal(err)
	}
}

func (f *matchFixture) command(t *testing.T, runID string, actor int, action, target string) (runhost.Command, error) {
	t.Helper()
	c := f.actors[actor]
	cmd := runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: runID, ID: id.New(), Version: f.run(t, runID).Version, Action: action, TargetID: target}
	_, err := f.svc.Command(context.Background(), cmd)
	return cmd, err
}

func (f *matchFixture) send(t *testing.T, runID string, actor int, action, target string) runhost.Command {
	t.Helper()
	f.clock.add(3 * time.Second)
	cmd, err := f.command(t, runID, actor, action, target)
	if err != nil {
		t.Fatal(action, err)
	}
	return cmd
}

func (f *matchFixture) character(t *testing.T, i int) corecharacter.Character {
	t.Helper()
	c, err := f.chars.FindByID(context.Background(), f.actors[i].ID)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (f *matchFixture) prize(t *testing.T, i int) int {
	t.Helper()
	var total int
	if err := f.db.QueryRowContext(context.Background(), `SELECT COALESCE(SUM(amount),0) FROM character_pending_remittances WHERE character_id = ?`, f.actors[i].ID).Scan(&total); err != nil {
		t.Fatal(err)
	}
	return total
}

func TestRunMatchHandsTheLobbyOffAndPaysTheWinnersOnce(t *testing.T) {
	t.Parallel()
	f := newMatchFixture(t, 1, pvp.ColorRed, pvp.ColorBlue)
	ctx := context.Background()
	loser := f.character(t, 1)
	wantEXP, _ := loser.BattleRowRewards()
	loser.Level, loser.JobLevel = 8, 0
	if err := f.chars.Update(ctx, loser); err != nil {
		t.Fatal(err)
	}
	entry, err := f.start(t, 0)
	if err != nil {
		t.Fatal(err)
	}
	runID := entry.Command.RunID
	r := f.run(t, runID)
	a, b := f.actors[0].ID, f.actors[1].ID
	// The row was frozen at admission, before the level changed.
	if got := r.Actor(b).ExperienceReward; got != wantEXP {
		t.Fatalf("frozen row EXP = %d, want %d", got, wantEXP)
	}
	if r.Round != 1 || r.Pool != 2*runBet || r.TargetWins != 1 || r.Actor(a).TeamID != pvp.ColorRed || r.Actor(b).TeamID != pvp.ColorBlue {
		t.Fatal("handoff", r.Round, r.Pool, r.TargetWins)
	}
	// The quest list keeps the room's capacity and per-member bet (quest.cgi:124,126).
	// Other tests share the runs table, so find this room's row.
	rooms, err := f.svc.ListQuestRooms(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if i := slices.IndexFunc(rooms, func(q runhost.QuestRoom) bool { return q.RoomID == f.roomID }); i < 0 {
		t.Fatalf("no quest row in %+v", rooms)
	} else if row := rooms[i]; row.MaxMembers != 2 || row.Bet != runBet || len(row.MemberNames) != 2 {
		t.Fatalf("quest row %+v", row)
	}
	// The receipt reports the committed round 1, as the owned read does (#2750).
	if obs, err := f.svc.GetActorRun(ctx, f.actors[0].PlayerID, a); err != nil || entry.Round != 1 || entry.Version != r.Version || obs.Round != entry.Round || obs.Version != entry.Version {
		t.Fatal("receipt round", entry.Round, entry.Version, obs, err)
	}
	// A handed-off member cannot pay into another lobby.
	f.lobby.SetEntryCheck(func(ctx context.Context, actor string) error {
		active, err := f.svc.HasActiveRun(ctx, actor)
		if err == nil && active {
			err = runhost.ErrBusy
		}
		return err
	})
	if _, err := f.lobby.CreateRoom(ctx, b, pvp.CreateRoomRequest{Name: "Second", Bet: runBet}); !errors.Is(err, pvp.ErrAlreadyInRoom) || f.character(t, 1).Money != 1000-runBet {
		t.Fatal("enrolled member opened a lobby", err)
	}
	if _, err := f.rooms.GetRoom(ctx, f.roomID); !errors.Is(err, pvp.ErrRoomNotFound) {
		t.Fatal("lobby room survived the handoff", err)
	}
	for _, c := range f.actors {
		if claim, err := f.claims.FindCharacterClaim(ctx, c.ID); err != nil || claim != "" {
			t.Fatal("lobby claim survived the handoff", claim, err)
		}
	}
	if again, err := f.start(t, 0); err != nil || again.Command != entry.Command {
		t.Fatal("retried handoff", again, err)
	}
	if got := f.run(t, runID); got.Version != r.Version || len(got.Log) != 2 || f.character(t, 0).Money != 1000-runBet {
		t.Fatal("retried handoff changed state")
	}
	// Every member observes the leader's first かいし and round 1, newest first.
	if obs, err := f.svc.ObserveRun(ctx, f.actors[1].PlayerID, b); err != nil || len(obs.Log) != 2 ||
		obs.Log[0].SpeakerKind != placelog.SpeakerNPC || !reflect.DeepEqual(obs.Log[0].Round, &runhost.RoundResult{Started: 1}) ||
		obs.Log[1].SpeakerCharacterID != a || obs.Log[1].Name != f.actors[0].Name || obs.Log[1].Color != f.actors[0].Color || obs.Log[1].Operation.First.Name != "かいし" {
		t.Fatalf("handoff rows: %+v / %v", obs, err)
	}

	// The leader's first かいし was its action.
	if _, err := f.command(t, runID, 0, "attack", b); !errors.Is(err, runhost.ErrCooldown) {
		t.Fatal("leader interval", err)
	}
	foreign := runhost.Command{PlayerID: f.actors[1].PlayerID, ActorID: a, RunID: runID, ID: id.New(), Version: r.Version, Action: "start"}
	if _, err := f.svc.Command(ctx, foreign); !errors.Is(err, runhost.ErrForbidden) {
		t.Fatal("foreign command", err)
	}

	// GET never advances; a standing second team rejects かいし.
	if _, err := f.svc.GetActorRun(ctx, f.actors[0].PlayerID, a); err != nil {
		t.Fatal(err)
	}
	before := *f.run(t, runID)
	f.clock.add(3 * time.Second)
	if _, err := f.command(t, runID, 0, "start", ""); !errors.Is(err, pvp.ErrNotDecided) {
		t.Fatal(err)
	}
	if after := f.run(t, runID); !reflect.DeepEqual(before, *after) {
		t.Fatal("rejected かいし changed the run")
	}

	// An HP-1 target that cannot dodge under the zero RNG.
	f.stage(t, runID, func(r *pvp.Run) {
		r.Actor(b).HP, r.Actor(b).Status = 1, corebattle.StatusKinju
		r.Actor(b).ExperienceReward, r.Actor(b).GoldReward = 8, 4
		r.Actor(a).Gear.AccessoryID = "item-167"
	})
	winner := f.character(t, 0)
	attack := f.send(t, runID, 0, "attack", b)
	if f.run(t, runID).Actor(b).HP > 0 {
		t.Fatal("attack missed")
	}
	// Item 167 raises the defeated row's 8 EXP to 9.
	if got := f.run(t, runID).Recipients[a].Applied; got.EXP != 9 || got.Gold != 4 {
		t.Fatalf("defeat paid %+v; want 9 EXP / 4 gold", got)
	}
	f.restart(t)
	if _, err := f.svc.Command(ctx, attack); err != nil {
		t.Fatal("attack replay", err)
	}
	if got := f.character(t, 0); got.Experience != winner.Experience+9 || got.Money != winner.Money+4 {
		t.Fatalf("defeat credited %d EXP / %d gold after replay; want one payment of 9 EXP / 4 gold", got.Experience-winner.Experience, got.Money-winner.Money)
	}
	if again, err := f.start(t, 0); err != nil || !reflect.DeepEqual(again, entry) {
		t.Fatal("handoff retry after a later command", again, err)
	}

	// The fallen loser is offered only かいし, にげる and talk (_battle.cgi:646–662).
	obs, err := f.svc.ObserveRun(ctx, f.actors[1].PlayerID, b)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range obs.Choices {
		if c.Submittable != (c.Action == "start" || c.Action == "exit" || c.Kind.Talk()) {
			t.Fatal("fallen choice", c)
		}
	}
	// The fallen loser may call かいし without renewing its action time
	// (_battle.cgi:655–662); the winning color takes the whole pool.
	acted := f.run(t, runID).LastActions[b]
	win := f.send(t, runID, 1, "start", "")
	if got := f.run(t, runID).LastActions[b]; !got.Equal(acted) {
		t.Fatal("fallen かいし renewed the action time", acted, got)
	}
	if f.prize(t, 0) != 2*runBet || f.prize(t, 1) != 0 {
		t.Fatal("prize", f.prize(t, 0), f.prize(t, 1))
	}
	// give_bet's $npc_com follows the caller's row (vs_player.cgi:186–216).
	logged := f.run(t, runID).Log
	payout := runhost.Payout{Names: []string{f.actors[0].Name}, Share: 2 * runBet}
	if n := len(logged); n < 2 || logged[n-2].Name != f.actors[1].Name || logged[n-2].Operation.First.Name != "かいし" ||
		logged[n-1].Round == nil || logged[n-1].Round.Started != 0 || !reflect.DeepEqual(logged[n-1].Round.Payout, &payout) {
		t.Fatalf("payout rows: %+v", logged)
	}
	if _, err := f.svc.Command(ctx, win); err != nil || f.prize(t, 0) != 2*runBet {
		t.Fatal("prize replay paid again", err)
	}
	if got := f.run(t, runID).Log; len(got) != len(logged) {
		t.Fatal("replay wrote rows", len(got), len(logged))
	}
	if r := f.run(t, runID); !r.Paid || r.Pool != 0 || r.Round != 1 || r.Wins[pvp.ColorRed] != 1 {
		t.Fatal("payout", r.Paid, r.Pool, r.Round, r.Wins)
	}
	f.clock.add(3 * time.Second)
	if _, err := f.command(t, runID, 0, "start", ""); !errors.Is(err, pvp.ErrMatchFinished) {
		t.Fatal(err)
	}

	stayed := f.character(t, 1)
	f.send(t, runID, 1, "exit", "")
	if left := f.character(t, 1); left.Tired != stayed.Tired+1*3+1 || left.Money != stayed.Money || f.exits.Load() != 1 {
		t.Fatal("exit refunded or skipped fatigue", left.Tired, left.Money)
	}
}

// The first かいし checks two colors, then every color, then the leader
// (vs_player.cgi:75–93); a rejection leaves the lobby intact.
func TestRunDefeatPersistsAccessoryEXPAcrossRounds(t *testing.T) {
	t.Parallel()
	f := newMatchFixture(t, 2, pvp.ColorRed, pvp.ColorBlue)
	entry, err := f.start(t, 0)
	if err != nil {
		t.Fatal(err)
	}
	runID := entry.Command.RunID
	a, b := f.actors[0].ID, f.actors[1].ID
	f.stage(t, runID, func(r *pvp.Run) {
		r.Actor(a).SetHeldTool("item-167")
		target := r.Actor(b)
		target.HP, target.MaxHP, target.Status = 1, 10, corebattle.StatusKinju
		target.ExperienceReward, target.GoldReward, target.Temporary = 5, 10, corebattle.TemporaryRevival
	})
	f.send(t, runID, 0, "attack", b)
	r := f.run(t, runID)
	if target := r.Actor(b); target.HP != 1 || target.Temporary != "" || target.ExperienceReward != 5 || r.Recipients[a].Applied != (runhost.Earnings{}) {
		t.Fatal("revival changed defeat earnings", target, r.Recipients[a])
	}
	f.stage(t, runID, func(r *pvp.Run) { r.Actor(b).Status = corebattle.StatusKinju })
	first := f.send(t, runID, 0, "attack", b)
	f.restart(t)
	if _, err := f.svc.Command(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	r = f.run(t, runID)
	if target, credit := r.Actor(b), r.Recipients[a].Applied; target.HP != 0 || target.ExperienceReward != 6 || target.GoldReward != 10 || credit.EXP != 6 || credit.Gold != 10 {
		t.Fatal("first defeat and replay", target, credit)
	}
	f.send(t, runID, 1, "start", "")
	f.restart(t)
	r = f.run(t, runID)
	if target := r.Actor(b); r.Round != 2 || target.HP != target.MaxHP || target.ExperienceReward != 6 {
		t.Fatal("next round", r.Round, target)
	}
	f.stage(t, runID, func(r *pvp.Run) {
		r.Actor(b).HP, r.Actor(b).Status = 1, corebattle.StatusKinju
	})
	f.send(t, runID, 0, "attack", b)
	r = f.run(t, runID)
	if target, credit := r.Actor(b), r.Recipients[a].Applied; target.HP != 0 || target.ExperienceReward != 7 || target.GoldReward != 10 || credit.EXP != 13 || credit.Gold != 20 {
		t.Fatal("second defeat", target, credit)
	}
}

func TestRunDefeatCreditIgnoresOppositionSize(t *testing.T) {
	t.Parallel()
	for _, colors := range [][]string{{pvp.ColorRed, pvp.ColorBlue}, {pvp.ColorRed, pvp.ColorBlue, pvp.ColorBlue}} {
		f := newMatchFixture(t, 2, colors...)
		entry, err := f.start(t, 0)
		if err != nil {
			t.Fatal(err)
		}
		runID := entry.Command.RunID
		a, b := f.actors[0].ID, f.actors[1].ID
		f.stage(t, runID, func(r *pvp.Run) {
			target := r.Actor(b)
			target.HP, target.Status = 1, corebattle.StatusKinju
			target.ExperienceReward, target.GoldReward = 22, 10
		})
		f.send(t, runID, 0, "attack", b)
		r := f.run(t, runID)
		if credit := r.Recipients[a].Applied; credit.EXP != 22 || credit.Gold != 10 || r.Recipients[b].Pending != (runhost.Earnings{}) {
			t.Fatal("credit with roster", colors, r.Recipients)
		}
	}
}

func TestRunFirstKaishiChecks(t *testing.T) {
	t.Parallel()
	f := newMatchFixture(t, 1, pvp.ColorRed, pvp.ColorRed, "")
	if _, err := f.start(t, 1); !errors.Is(err, pvp.ErrTeamsNotConfigured) {
		t.Fatal(err)
	}
	if _, err := f.lobby.SelectTeam(context.Background(), f.actors[2].ID, f.roomID, pvp.ColorRed); err != nil {
		t.Fatal(err)
	}
	if _, err := f.start(t, 0); !errors.Is(err, pvp.ErrNeedAtLeastTwoTeams) {
		t.Fatal(err)
	}
	if _, err := f.lobby.SelectTeam(context.Background(), f.actors[2].ID, f.roomID, pvp.ColorBlue); err != nil {
		t.Fatal(err)
	}
	if _, err := f.start(t, 1); !errors.Is(err, pvp.ErrNotRoomLeader) {
		t.Fatal(err)
	}
	if d, err := f.rooms.GetRoom(context.Background(), f.roomID); err != nil || d.Room.PrizePool != 3*runBet {
		t.Fatal("rejected かいし touched the lobby", d.Room.PrizePool, err)
	}
	if _, err := f.start(t, 0); err != nil {
		t.Fatal(err)
	}
}

// Later かいし: a draw adds no tally, round 10 still starts round 11, and
// round 11 is never counted (vs_player.cgi:101–104,118–120,181).
func TestRunKaishiTallyAndRoundLimit(t *testing.T) {
	t.Parallel()
	f := newMatchFixture(t, 3, pvp.ColorRed, pvp.ColorBlue)
	entry, err := f.start(t, 0)
	if err != nil {
		t.Fatal(err)
	}
	runID := entry.Command.RunID
	a, b := f.actors[0].ID, f.actors[1].ID
	f.stage(t, runID, func(r *pvp.Run) { r.Actor(a).HP, r.Actor(b).HP = 0, 0 })
	f.send(t, runID, 0, "start", "")
	if r := f.run(t, runID); r.Round != 2 || len(r.Wins) != 0 || r.Actor(a).HP != r.Actor(a).MaxHP {
		t.Fatal("draw", r.Round, r.Wins)
	}
	// Every member observes the round rows, newest first.
	obs, err := f.svc.ObserveRun(context.Background(), f.actors[1].PlayerID, b)
	if err != nil || obs == nil || len(obs.Log) != 4 {
		t.Fatalf("observe draw: %v / %v", obs, err)
	}
	if round := obs.Log[0].Round; round == nil || !reflect.DeepEqual(*round, runhost.RoundResult{Round: 1, Draw: true, Started: 2}) || obs.Log[1].Name != f.actors[0].Name {
		t.Fatalf("draw rows: %+v", obs.Log)
	}
	f.stage(t, runID, func(r *pvp.Run) { r.Round, r.Actor(b).HP = 10, 0 })
	f.send(t, runID, 0, "start", "")
	r := f.run(t, runID)
	if r.Round != 11 || r.Wins[pvp.ColorRed] != 1 {
		t.Fatal("round 10", r.Round, r.Wins)
	}
	if round := r.Log[len(r.Log)-1].Round; round == nil || !reflect.DeepEqual(*round, runhost.RoundResult{Round: 10, Tally: []runhost.TeamWins{{Team: "レッド", Wins: 1}}, Started: 11}) {
		t.Fatalf("tally row: %+v", r.Log)
	}
	f.stage(t, runID, func(r *pvp.Run) { r.Actor(b).HP = 0 })
	f.clock.add(3 * time.Second)
	if _, err := f.command(t, runID, 0, "start", ""); !errors.Is(err, pvp.ErrRoundLimit) {
		t.Fatal(err)
	}
	if got := f.run(t, runID); got.Wins[pvp.ColorRed] != 1 || got.Pool != 2*runBet || len(got.Log) != len(r.Log) {
		t.Fatal("round 11 counted", got.Wins, len(got.Log))
	}
}

// Competing first かいし and later かいし apply once with conserved gold.
func TestRunPairedKaishiAppliesOnce(t *testing.T) {
	t.Parallel()
	f := newMatchFixture(t, 2, pvp.ColorRed, pvp.ColorBlue)
	a := f.actors[0]
	var runID atomic.Value
	stats := testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(int, int) error {
		entry, err := f.svc.EnterParty(context.Background(), a.PlayerID, a.ID, f.roomID)
		if err == nil {
			runID.Store(entry.Command.RunID)
		}
		return err
	})
	if stats.Failures != 0 {
		t.Fatal(stats)
	}
	id := runID.Load().(string)
	f.stage(t, id, func(r *pvp.Run) { r.Actor(f.actors[1].ID).HP = 0 })
	f.clock.add(3 * time.Second)
	version := f.run(t, id).Version
	stats = testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(worker, op int) error {
		c := f.actors[(worker+op)%2]
		_, err := f.svc.Command(context.Background(), runhost.Command{PlayerID: c.PlayerID, ActorID: c.ID, RunID: id, ID: "start-" + c.ID, Version: version, Action: "start"})
		if errors.Is(err, runhost.ErrConflict) {
			return nil
		}
		return err
	})
	if stats.Failures != 0 {
		t.Fatal(stats)
	}
	r := f.run(t, id)
	if r.Round != 2 || r.Wins[pvp.ColorRed] != 1 || r.Version != version+1 {
		t.Fatal("かいし applied more than once", r.Round, r.Wins, r.Version)
	}
	if total := f.character(t, 0).Money + f.character(t, 1).Money + r.Pool; total != 2*1000 {
		t.Fatal("gold not conserved", total)
	}
}

// A Colosseum takes up to eight members, and round 1 groups them by color
// (quest.cgi:24, _battle.cgi:1433–1457).
func TestRunHandoffGroupsAFullerRoomByColor(t *testing.T) {
	t.Parallel()
	f := newMatchFixture(t, 1, pvp.ColorRed, pvp.ColorBlue, pvp.ColorRed, pvp.ColorBlue, pvp.ColorRed)
	entry, err := f.start(t, 0)
	if err != nil {
		t.Fatal(err)
	}
	r := f.run(t, entry.Command.RunID)
	var order []string
	for _, id := range r.Roster {
		order = append(order, r.Actor(id).TeamID)
	}
	if want := []string{pvp.ColorRed, pvp.ColorRed, pvp.ColorRed, pvp.ColorBlue, pvp.ColorBlue}; !reflect.DeepEqual(order, want) || r.Pool != 5*runBet {
		t.Fatal(order, r.Pool)
	}
}

func TestRunMatchDoublesFieldDurationAndExercisesTails(t *testing.T) {
	t.Parallel()
	f := newMatchFixture(t, 2, pvp.ColorRed, pvp.ColorBlue)
	ctx := context.Background()
	for i, jobID := range []string{"job-84", "starter"} {
		c := f.actors[i]
		c.JobID, c.SP = jobID, 140
		c.Stats = corecharacter.Stats{HP: 500, MaxHP: 500, MP: 100, MaxMP: 100, Attack: 50, Defense: 50, Agility: 50}
		if err := f.chars.Update(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	entry, err := f.start(t, 0)
	if err != nil {
		t.Fatal(err)
	}
	runID := entry.Command.RunID
	// The lobby froze the starter rows at admission.
	f.stage(t, runID, func(r *pvp.Run) {
		for _, c := range f.actors {
			row, err := f.cfg.Builder.BuildLifetimeActor(ctx, c.ID, "")
			if err != nil {
				t.Fatal(err)
			}
			row.TeamID = r.Actor(c.ID).TeamID
			*r.Actor(c.ID) = row
		}
	})
	r := f.run(t, runID)
	if !r.Battle.Fields.DoubleTurns || !r.Battle.Fields.ExerciseWithoutResponse {
		t.Fatalf("pvp field flags = %+v", r.Battle.Fields)
	}

	// job-84-entry-4 creates a 5-turn burn field -> 10 in PvP, exercises burn tail (500 - 50 = 450), then ticks to 9.
	f.send(t, runID, 0, "job-84-entry-4", "")
	f.restart(t)
	r = f.run(t, runID)
	if r.Battle.Fields.Temporary != "burn" || r.Battle.Fields.Turns != 9 {
		t.Fatalf("burn after pvp cast = %+v", r.Battle.Fields)
	}
	if a := r.Actor(f.actors[0].ID); a.HP != 450 {
		t.Fatalf("actor 0 HP after pvp burn tail = %d, want 450", a.HP)
	}
	oppBefore := r.Actor(f.actors[1].ID).HP

	// Opponent's defend also exercises burn tail (-50 HP) and ticks turns 9 -> 8.
	f.send(t, runID, 1, "defend", "")
	r = f.run(t, runID)
	if r.Battle.Fields.Turns != 8 {
		t.Fatalf("burn turns after opponent defend = %d, want 8", r.Battle.Fields.Turns)
	}
	if b := r.Actor(f.actors[1].ID); b.HP != oppBefore-50 {
		t.Fatalf("actor 1 HP after pvp burn tail = %d, want %d", b.HP, oppBefore-50)
	}

	// Round reset clears active field turns while retaining PvP field flags.
	f.stage(t, runID, func(r *pvp.Run) { r.Actor(f.actors[1].ID).HP = 0 })
	f.send(t, runID, 0, "start", "")
	r = f.run(t, runID)
	if r.Round != 2 || !r.Battle.Fields.DoubleTurns || !r.Battle.Fields.ExerciseWithoutResponse || r.Battle.Fields.Temporary != "" || r.Battle.Fields.Turns != 0 {
		t.Fatalf("round 2 field state = %+v", r.Battle.Fields)
	}
}

func TestRunFourWinMatch(t *testing.T) {
	f := newMatchFixture(t, 4, pvp.ColorRed, pvp.ColorBlue)
	entry, err := f.start(t, 0)
	if err != nil {
		t.Fatal(err)
	}
	runID := entry.Command.RunID
	for wins := 1; wins <= 4; wins++ {
		f.stage(t, runID, func(r *pvp.Run) { r.Actor(f.actors[1].ID).HP = 0 })
		f.send(t, runID, 0, "start", "")
		r := f.run(t, runID)
		if r.Wins[pvp.ColorRed] != wins || r.Paid != (wins == 4) {
			t.Fatalf("after %d wins: tally %v, paid %v", wins, r.Wins, r.Paid)
		}
	}
}

// RoomDetail's public JSON omits the battle rows, as a damaged stored room would.
func TestRunRejectsALobbyMemberWithoutBattleRow(t *testing.T) {
	f := newMatchFixture(t, 1, pvp.ColorRed, pvp.ColorBlue)
	ctx := context.Background()
	d, err := f.rooms.GetRoom(ctx, f.roomID)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(d.Members)
	if err != nil {
		t.Fatal(err)
	}
	var members []pvp.RoomMember
	if err := json.Unmarshal(raw, &members); err != nil {
		t.Fatal(err)
	}
	if err := f.rooms.SaveRoom(ctx, d.Room, members); err != nil {
		t.Fatal(err)
	}
	leader := f.actors[0]
	if _, err := f.start(t, 0); err == nil || !strings.Contains(err.Error(), leader.ID) {
		t.Fatalf("start = %v, want an error naming %s", err, leader.ID)
	}
	if run, err := f.store.FindActorRun(ctx, leader.ID); err != nil || run != nil {
		t.Fatalf("rejected handoff enrolled the leader: %+v, %v", run, err)
	}
	if _, err := f.rooms.GetRoom(ctx, f.roomID); err != nil {
		t.Fatal("rejected handoff removed the room", err)
	}
}
