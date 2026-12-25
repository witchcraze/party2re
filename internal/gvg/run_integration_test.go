package gvg_test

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
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/gvgtest"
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

// hookedRooms runs beforeSave before each room save.
type hookedRooms struct {
	gvg.RoomRepository
	beforeSave func(context.Context)
}

func (h *hookedRooms) Unwrap() gvg.RoomRepository { return h.RoomRepository }

func (h *hookedRooms) SaveRoom(ctx context.Context, room gvg.GvGRoom, members []gvg.GvGMember) error {
	if hook := h.beforeSave; hook != nil {
		hook(ctx)
	}
	return h.RoomRepository.SaveRoom(ctx, room, members)
}

// hookedRuns runs beforeLock before each run lock. The memory room lock is
// reentrant per context, so a hook given the caller's context acts as a room
// lock holder after a lapsed lease.
type hookedRuns struct {
	runhost.Store[gvg.Run]
	beforeLock func(context.Context)
}

func (h *hookedRuns) WithRunForUpdate(ctx context.Context, id string, create bool, fn func(context.Context) error) error {
	if hook := h.beforeLock; hook != nil {
		hook(ctx)
	}
	return h.Store.WithRunForUpdate(ctx, id, create, fn)
}

type matchFixture struct {
	db     *sql.DB
	chars  *database.CharacterRepository
	gvgDB  *database.GvGRepository
	guilds *database.GuildRepository
	rooms  *gvg.MemoryRoomRepository
	hooks  *hookedRooms
	store  runhost.Store[gvg.Run]
	runs   *hookedRuns
	clock  *runClock
	lobby  *gvg.Service
	cfg    gvg.RunConfig
	svc    *gvg.RunService
	// actors[i] belongs to guildIDs[teams[i]].
	actors   []corecharacter.Character
	guildIDs []string
	colors   []string
	roomID   string
}

// newMatchFixture opens a lobby room: member i joins guild teams[i], each
// guild with its own color; member 0 creates the room.
func newMatchFixture(t *testing.T, targetWins int, teams ...int) *matchFixture {
	t.Helper()
	return newRoomFixtureWithOptions(t, gvg.CreateRoomRequest{TargetWins: targetWins}, nil, teams...)
}

func newMatchFixtureWithOptions(t *testing.T, targetWins int, lobbyOpts []gvg.Option, teams ...int) *matchFixture {
	t.Helper()
	return newRoomFixtureWithOptions(t, gvg.CreateRoomRequest{TargetWins: targetWins}, lobbyOpts, teams...)
}

// newRoomFixture is newMatchFixture with req's other creation inputs, such as
// 見学可 and 合言葉; members join with req.Password.
func newRoomFixture(t *testing.T, req gvg.CreateRoomRequest, teams ...int) *matchFixture {
	t.Helper()
	return newRoomFixtureWithOptions(t, req, nil, teams...)
}

func newRoomFixtureWithOptions(t *testing.T, req gvg.CreateRoomRequest, lobbyOpts []gvg.Option, teams ...int) *matchFixture {
	t.Helper()
	ctx := context.Background()
	f := &matchFixture{db: database.OpenTestDB(t), clock: &runClock{}, rooms: gvg.NewMemoryRoomRepository()}
	f.clock.nanos.Store(time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC).UnixNano())
	var err error
	if f.chars, err = database.NewCharacterRepository(f.db); err != nil {
		t.Fatal(err)
	}
	if f.gvgDB, err = database.NewGvGRepository(f.db); err != nil {
		t.Fatal(err)
	}
	if f.guilds, err = database.NewGuildRepository(f.db); err != nil {
		t.Fatal(err)
	}
	if f.store, err = database.NewRunRepository[gvg.Run](f.db); err != nil {
		t.Fatal(err)
	}
	f.runs = &hookedRuns{Store: f.store}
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
	adapter, err := battle.NewService(battle.WithCharacterRepository(f.chars), battle.WithCustomSkillRepository(customs), battle.WithInventoryRepository(invs), battle.WithDepotRepository(depots), battle.WithEquipmentRepository(equips), battle.WithJobHistoryRepository(history), battle.WithTransactionProvider(tx), battle.WithTransactionRunner(runner))
	if err != nil {
		t.Fatal(err)
	}
	jobs, err := job.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}
	f.hooks = &hookedRooms{RoomRepository: f.rooms}
	opts := append([]gvg.Option{
		gvgtest.WithStubs(), gvg.WithTransactionProvider(tx), gvg.WithExitClaimRepository(f.gvgDB), gvg.WithPostBattleSettler(adapter), gvg.WithParticipantBuilder(adapter),
	}, lobbyOpts...)
	if f.lobby, err = gvg.NewService(f.hooks, f.guilds, f.chars, opts...); err != nil {
		t.Fatal(err)
	}
	var created []corecharacter.Character
	for _, team := range teams {
		for len(f.guildIDs) <= team {
			g, leader, err := database.CreateTestGuildWithLeader(ctx, f.db, "GvGRun_"+id.New()[:8], 1000)
			if err != nil {
				t.Fatal(err)
			}
			color := "#" + strings.ToUpper(id.New()[:6])
			if err := f.guilds.UpdateColor(ctx, g.ID, color); err != nil {
				t.Fatal(err)
			}
			f.guildIDs, f.colors, created = append(f.guildIDs, g.ID), append(f.colors, color), append(created, leader)
		}
	}
	// Each guild's first member is its leader; later members join it.
	used := map[int]bool{}
	for _, team := range teams {
		c := created[team]
		if used[team] {
			if c, err = database.CreateTestCharacterWithFunds(ctx, f.db, "GvGRun_"+id.New()[:8], 1000); err != nil {
				t.Fatal(err)
			}
			if _, err := f.guilds.AddMember(ctx, guild.Member{GuildID: f.guildIDs[team], CharacterID: c.ID, Role: guild.RoleMember, JoinedAt: time.Now().UTC()}); err != nil {
				t.Fatal(err)
			}
			created = append(created, c)
		}
		used[team] = true
		f.actors = append(f.actors, c)
	}
	database.RegisterCharacterCleanup(t, f.db, created...)
	// Guilds go first: each references its leader.
	t.Cleanup(func() {
		for _, gid := range f.guildIDs {
			if _, err := f.db.ExecContext(context.Background(), "DELETE FROM guilds WHERE id = ?", gid); err != nil {
				t.Error(err)
			}
		}
	})
	req.Name, req.Speed = "clanwar", 3
	room, err := f.lobby.CreateRoom(ctx, f.actors[0].ID, req)
	if err != nil {
		t.Fatal(err)
	}
	f.roomID = room.Room.ID
	t.Cleanup(func() {
		//lint:ignore error-swallow best-effort removal of a room the test may have handed off
		_ = f.rooms.DeleteRoom(context.Background(), f.roomID)
	})
	f.cfg = gvg.RunConfig{
		Common: runhosttest.WithStubs(runhost.Common{
			Characters: f.chars, Inventories: invs, Builder: adapter, Settler: adapter, Jobs: jobs,
			Penalty: runPenalty{}, Clock: f.clock, RNG: zeroRNG{},
			JobAssetRunner: runner, JobAssetDepots: depots, JobAssetEquipment: equips,
			ExitEffects: func(context.Context, string) (*runhost.DeliveryOutcome, error) { return nil, nil },
		}),
		Store: f.runs, Lobby: f.lobby, Rewards: f.gvgDB,
	}
	f.restart(t)
	database.RegisterRunCleanup(t, f.db, f.svc.ID("party:"+f.roomID))
	for _, c := range f.actors[1:] {
		if _, err := f.lobby.JoinRoom(ctx, c.ID, f.roomID, req.Password); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

// restart rebuilds the service; continuation comes only from saved state.
func (f *matchFixture) restart(t *testing.T) {
	t.Helper()
	var err error
	if f.svc, err = gvg.NewRunService(f.cfg); err != nil {
		t.Fatal(err)
	}
}

func (f *matchFixture) start(actor int) (runhost.Receipt, error) {
	c := f.actors[actor]
	return f.svc.EnterParty(context.Background(), c.PlayerID, c.ID, f.roomID)
}

func (f *matchFixture) run(t *testing.T, runID string) *gvg.Run {
	t.Helper()
	r, err := f.store.FindRun(context.Background(), runID)
	if err != nil || r == nil {
		t.Fatal(r, err)
	}
	return r
}

// stage saves a direct edit of the run, as a crash-free prior command would.
func (f *matchFixture) stage(t *testing.T, runID string, edit func(*gvg.Run)) {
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

// points returns each guild's spendable GP, -1 for a disbanded guild.
func (f *matchFixture) points(t *testing.T) []int64 {
	t.Helper()
	var gp []int64
	for _, gid := range f.guildIDs {
		var points int64
		if err := f.db.QueryRowContext(context.Background(), `SELECT COALESCE((SELECT points FROM guilds WHERE id = ?), -1)`, gid).Scan(&points); err != nil {
			t.Fatal(err)
		}
		gp = append(gp, points)
	}
	return gp
}

func (f *matchFixture) medals(t *testing.T, team int) []guild.Decoration {
	t.Helper()
	decorations, err := f.guilds.ListDecorations(t.Context(), f.guildIDs[team])
	if err != nil {
		t.Fatal(err)
	}
	return decorations
}

func TestRunMatchHandsTheLobbyOffAndSettlesGuildsOnce(t *testing.T) {
	f := newMatchFixture(t, 2, 0, 1)
	ctx := context.Background()
	for _, kind := range []string{"bronze_medal", "silver_medal", guild.GoldMedal} {
		for range 4 {
			if err := f.guilds.AddDecoration(ctx, f.guildIDs[0], guild.NewMedalDecoration(kind, f.clock.Now())); err != nil {
				t.Fatal(err)
			}
		}
	}
	a, b := f.actors[0].ID, f.actors[1].ID
	entry, err := f.start(0)
	if err != nil {
		t.Fatal(err)
	}
	runID := entry.Command.RunID
	r := f.run(t, runID)
	// The pool is the lobby's counter: 2 at creation and 1 per join (quest.cgi:868,1067).
	if r.Round != 1 || r.Pool != 3 || r.TargetWins != 2 || r.Actor(a).TeamID != f.colors[0] || r.Actor(b).TeamID != f.colors[1] ||
		r.Guilds[f.colors[1]].ID != f.guildIDs[1] || r.Battle.Fields.DoubleTurns || r.Battle.Fields.ExerciseWithoutResponse {
		t.Fatalf("handoff: %+v", r)
	}
	// The quest list keeps the room's capacity (quest.cgi:126–127).
	// Other tests share the runs table, so find this room's row.
	rooms, err := f.svc.ListQuestRooms(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if i := slices.IndexFunc(rooms, func(q runhost.QuestRoom) bool { return q.RoomID == f.roomID }); i < 0 {
		t.Fatalf("no quest row in %+v", rooms)
	} else if row := rooms[i]; row.MaxMembers != gvg.MaxMembers || len(row.MemberNames) != 2 {
		t.Fatalf("quest row %+v", row)
	}
	if _, err := f.rooms.GetRoom(ctx, f.roomID); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatal("lobby room survived the handoff", err)
	}
	for _, c := range f.actors {
		if _, err := f.rooms.GetCharacterRoom(ctx, c.ID); !errors.Is(err, gvg.ErrRoomNotFound) {
			t.Fatal("lobby mapping survived the handoff", err)
		}
	}
	if again, err := f.start(0); err != nil || again.Command != entry.Command {
		t.Fatal("retried handoff", again, err)
	}
	// The leader's first かいし then round 1; the retry adds none.
	if got := f.run(t, runID).Log; len(got) != 2 || got[1].SpeakerKind != placelog.SpeakerNPC || !reflect.DeepEqual(got[1].Round, &runhost.RoundResult{Started: 1}) ||
		got[0].SpeakerCharacterID != a || got[0].Name != f.actors[0].Name || got[0].Operation.First.Name != "かいし" {
		t.Fatalf("handoff rows: %+v", got)
	}
	if got := f.points(t); got[0] != 0 || got[1] != 0 {
		t.Fatal("the handoff moved guild points", got)
	}

	// The leader's first かいし was its action; another player cannot act for it.
	if _, err := f.command(t, runID, 0, "attack", b); !errors.Is(err, runhost.ErrCooldown) {
		t.Fatal("leader interval", err)
	}
	foreign := runhost.Command{PlayerID: f.actors[1].PlayerID, ActorID: a, RunID: runID, ID: id.New(), Version: r.Version, Action: "start"}
	if _, err := f.svc.Command(ctx, foreign); !errors.Is(err, runhost.ErrForbidden) {
		t.Fatal("foreign command", err)
	}
	// GET never advances; a standing second guild rejects かいし.
	if _, err := f.svc.GetActorRun(ctx, f.actors[0].PlayerID, a); err != nil {
		t.Fatal(err)
	}
	before := *f.run(t, runID)
	f.clock.add(3 * time.Second)
	if _, err := f.command(t, runID, 0, "start", ""); !errors.Is(err, gvg.ErrNotDecided) {
		t.Fatal(err)
	}
	if after := f.run(t, runID); !reflect.DeepEqual(before, *after) {
		t.Fatal("rejected かいし changed the run")
	}

	// An explicit attack fells the HP-1 opponent under the zero RNG.
	f.stage(t, runID, func(r *gvg.Run) { r.Actor(b).HP, r.Actor(b).Status = 1, corebattle.StatusKinju })
	f.send(t, runID, 0, "attack", b)
	if f.run(t, runID).Actor(b).HP > 0 {
		t.Fatal("attack missed")
	}
	// The fallen loser may call かいし; a non-deciding win gives 3 GP (vs_guild.cgi:121).
	round := f.send(t, runID, 1, "start", "")
	if got := f.points(t); got[0] != gvg.RoundWinGP || got[1] != 0 {
		t.Fatal("round GP", got)
	}
	f.restart(t)
	if _, err := f.svc.Command(ctx, round); err != nil || f.points(t)[0] != gvg.RoundWinGP {
		t.Fatal("round replay paid again", err, f.points(t))
	}
	if r := f.run(t, runID); r.Round != 2 || r.Wins[f.colors[0]] != 1 || r.Actor(b).HP != r.Actor(b).MaxHP {
		t.Fatal("round 2", r.Round, r.Wins)
	}

	// The deciding win pays the pool and 4 GP per room member, without the
	// round's 3 GP, and one bronze medal (vs_guild.cgi:109–111,170–194).
	f.stage(t, runID, func(r *gvg.Run) { r.Actor(b).HP = 0 })
	win := f.send(t, runID, 0, "start", "")
	want := []int64{gvg.RoundWinGP + 3 + gvg.MatchParticipantGP, gvg.MatchParticipantGP}
	if got := f.points(t); !reflect.DeepEqual(got, want) {
		t.Fatal("final GP", got, want)
	}
	if _, err := f.svc.Command(ctx, win); err != nil || !reflect.DeepEqual(f.points(t), want) {
		t.Fatal("final replay paid again", err)
	}
	if decorations := f.medals(t, 0); len(decorations) != 1 || decorations[0].Kind != "order" {
		t.Fatalf("winning medal: %+v", decorations)
	}
	final := f.run(t, runID)
	if round := final.Log[len(final.Log)-1].Round; !final.Paid || final.Pool != 0 || final.Round != 2 || round == nil || round.Champions == nil || round.Champions.Guild != final.Guilds[f.colors[0]].Name || round.Started != 0 {
		t.Fatal("payout", final.Paid, final.Pool, final.Round, final.Log)
	}
	f.clock.add(3 * time.Second)
	if _, err := f.command(t, runID, 0, "start", ""); !errors.Is(err, gvg.ErrMatchFinished) {
		t.Fatal(err)
	}

	// Exit after round 0 changes no guild points (_battle.cgi:1236–1239).
	stayed, _ := f.chars.FindByID(ctx, b)
	f.send(t, runID, 1, "exit", "")
	if left, _ := f.chars.FindByID(ctx, b); left.Tired != stayed.Tired+2*3+1 || !reflect.DeepEqual(f.points(t), want) {
		t.Fatal("exit", left.Tired, f.points(t))
	}
}

// The first かいし checks the room member, two colors, then the leader
// (vs_guild.cgi:46–58); a rejection leaves the lobby intact.
func TestRunDefeatCreditIgnoresOppositionSize(t *testing.T) {
	for _, teams := range [][]int{{0, 1}, {0, 1, 1}} {
		f := newMatchFixture(t, 2, teams...)
		entry, err := f.start(0)
		if err != nil {
			t.Fatal(err)
		}
		runID := entry.Command.RunID
		a, b := f.actors[0].ID, f.actors[1].ID
		f.stage(t, runID, func(r *gvg.Run) {
			target := r.Actor(b)
			target.HP, target.Status = 1, corebattle.StatusKinju
			target.ExperienceReward, target.GoldReward = 22, 10
		})
		f.send(t, runID, 0, "attack", b)
		r := f.run(t, runID)
		if credit := r.Recipients[a].Applied; credit.EXP != 22 || credit.Gold != 10 || r.Recipients[b].Pending != (runhost.Earnings{}) {
			t.Fatal("credit with roster", teams, r.Recipients)
		}
	}
}

func TestRunFirstKaishiChecks(t *testing.T) {
	f := newMatchFixture(t, 1, 0, 0, 1)
	ctx := context.Background()
	// The second guild's member leaves, leaving one color.
	if _, err := f.lobby.LeaveRoom(ctx, f.actors[2].ID, f.roomID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.start(0); !errors.Is(err, gvg.ErrNeedAtLeastTwoGuilds) {
		t.Fatal(err)
	}
	if _, err := f.lobby.JoinRoom(ctx, f.actors[2].ID, f.roomID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.start(1); !errors.Is(err, gvg.ErrNotRoomLeader) {
		t.Fatal(err)
	}
	// 2 + 1 + 1, -2 for the departure, +1 for the rejoin.
	if d, err := f.rooms.GetRoom(ctx, f.roomID); err != nil || d.Room.PrizePool != 3 || len(d.Members) != 3 {
		t.Fatal("rejected かいし touched the lobby", d.Room.PrizePool, err)
	}
	if _, err := f.start(0); err != nil {
		t.Fatal(err)
	}
	// A handed-off lobby admits nobody.
	other, err := database.CreateTestCharacterWithFunds(ctx, f.db, "GvGRun_"+id.New()[:8], 1000)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, f.db, other)
	if _, err := f.guilds.AddMember(ctx, guild.Member{GuildID: f.guildIDs[1], CharacterID: other.ID, Role: guild.RoleMember, JoinedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.lobby.JoinRoom(ctx, other.ID, f.roomID, ""); !errors.Is(err, gvg.ErrRoomNotFound) && !errors.Is(err, gvg.ErrRoomNotRecruiting) {
		t.Fatal("joined a handed-off lobby", err)
	}
}

// A departure whose exit committed but whose room publication failed is
// reconciled before the handoff reads the roster (#2632).
func TestRunHandoffAfterAnInterruptedDeparture(t *testing.T) {
	f := newMatchFixture(t, 1, 0, 1, 1)
	ctx := context.Background()
	d, err := f.rooms.GetRoom(ctx, f.roomID)
	if err != nil {
		t.Fatal(err)
	}
	leaver := d.Members[2]
	if _, err := f.gvgDB.ClaimRoomExitForUpdate(ctx, f.roomID, leaver.CharacterID, leaver.JoinID); err != nil {
		t.Fatal(err)
	}
	if err := f.gvgDB.MarkExitDeliveryDone(ctx, f.roomID, leaver.CharacterID, leaver.JoinID); err != nil {
		t.Fatal(err)
	}
	entry, err := f.start(0)
	if err != nil {
		t.Fatal(err)
	}
	r := f.run(t, entry.Command.RunID)
	if len(r.Roster) != 2 || r.Actor(leaver.CharacterID) != nil || r.Pool != 4-gvg.LeavePrizeGP {
		t.Fatal("handoff kept the settled member", r.Roster, r.Pool)
	}
	if active, err := f.svc.HasActiveRun(ctx, leaver.CharacterID); err != nil || active {
		t.Fatal("settled member enrolled", active, err)
	}
}

// A lobby exit after a committed handoff whose publication failed settles
// nothing and finishes the publication instead.
func TestRunLobbyExitAfterAnUnpublishedHandoff(t *testing.T) {
	f := newMatchFixture(t, 1, 0, 1)
	ctx := context.Background()
	b := f.actors[1].ID
	d, err := f.rooms.GetRoom(ctx, f.roomID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.start(0); err != nil {
		t.Fatal(err)
	}
	if err := f.rooms.SaveRoom(ctx, d.Room, d.Members); err != nil {
		t.Fatal(err)
	}
	if err := f.rooms.SetCharacterRoom(ctx, b, f.roomID); err != nil {
		t.Fatal(err)
	}
	before, _ := f.chars.FindByID(ctx, b)
	if _, err := f.lobby.LeaveRoom(ctx, b, f.roomID); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatal(err)
	}
	after, _ := f.chars.FindByID(ctx, b)
	claim, err := f.gvgDB.FindRoomExitClaim(ctx, f.roomID, b, d.Members[1].JoinID)
	if err != nil || claim.AlreadyClaimed || after.Tired != before.Tired {
		t.Fatal("a handed-off member settled a lobby exit", claim, err, after.Tired)
	}
	if _, err := f.rooms.GetRoom(ctx, f.roomID); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatal("handed-off room survived", err)
	}
	if _, err := f.rooms.GetCharacterRoom(ctx, b); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatal("handed-off mapping survived", err)
	}
}

// A handoff that commits between a lobby exit's commit and its publication,
// after the exit's room lease lapsed, is never republished, even briefly.
func TestRunLobbyExitRacingTheHandoffStaysRemoved(t *testing.T) {
	f := newMatchFixture(t, 1, 0, 1, 1)
	ctx := context.Background()
	a, b, c := f.actors[0], f.actors[1].ID, f.actors[2].ID
	var entry runhost.Receipt
	var startErr error
	const armed, running, done = 0, 1, 2
	state, locks := armed, 0
	handoff := func(ctx context.Context) {
		if state == armed {
			state = running
			entry, startErr = f.svc.EnterParty(ctx, a.PlayerID, a.ID, f.roomID)
			state = done
		}
	}
	// The handoff runs once the exit's commit is past: at its second run lock
	// or its first room save, whichever comes first.
	f.runs.beforeLock = func(ctx context.Context) {
		if locks++; locks == 2 {
			handoff(ctx)
		}
	}
	f.hooks.beforeSave = func(ctx context.Context) {
		if state != running {
			handoff(ctx)
			t.Error("the exit republished a handed-off room")
		}
	}
	if _, err := f.lobby.LeaveRoom(ctx, b, f.roomID); err != nil {
		t.Fatal(err)
	}
	f.runs.beforeLock, f.hooks.beforeSave = nil, nil
	if startErr != nil || entry.Command.RunID == "" {
		t.Fatal("handoff did not run between the exit's commit and publication", startErr)
	}
	var enrolled []string
	for _, actor := range f.run(t, entry.Command.RunID).Battle.Actors {
		enrolled = append(enrolled, actor.ID)
	}
	if !reflect.DeepEqual(enrolled, []string{a.ID, c}) {
		t.Fatal("handoff enrolled", enrolled)
	}
	if _, err := f.rooms.GetRoom(ctx, f.roomID); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatal("handed-off room survived", err)
	}
	for _, id := range []string{a.ID, b, c} {
		if _, err := f.rooms.GetCharacterRoom(ctx, id); !errors.Is(err, gvg.ErrRoomNotFound) {
			t.Fatal("mapping survived", id, err)
		}
	}
}

// Two lobby exits across a lapsed room lease: the leader's exit runs between
// B's commit and its publication, and B's publication keeps it (#3283).
func TestRunLobbyExitsAcrossALapsedLeaseKeepEachOther(t *testing.T) {
	f := newMatchFixture(t, 1, 0, 0, 1, 1)
	ctx := context.Background()
	a, b, c, d := f.actors[0].ID, f.actors[1].ID, f.actors[2].ID, f.actors[3].ID
	locks := 0
	var leaderErr error
	f.runs.beforeLock = func(ctx context.Context) {
		if locks++; locks == 2 {
			_, leaderErr = f.lobby.LeaveRoom(ctx, a, f.roomID)
		}
	}
	if _, err := f.lobby.LeaveRoom(ctx, b, f.roomID); err != nil {
		t.Fatal(err)
	}
	f.runs.beforeLock = nil
	if leaderErr != nil || locks < 4 {
		t.Fatal("the leader's exit did not run between B's commit and publication", leaderErr, locks)
	}
	// Read before any later mutation, whose recovery would republish A's exit.
	room, err := f.rooms.GetRoom(ctx, f.roomID)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range room.Members {
		ids = append(ids, m.CharacterID)
	}
	// 2 + 1 + 1 + 1, -2 per exit.
	if !reflect.DeepEqual(ids, []string{c, d}) || room.Room.LeaderCharacterID != c || room.Room.PrizePool != 1 {
		t.Fatal("roster after the exits", ids, room.Room.LeaderCharacterID, room.Room.PrizePool)
	}
	if _, err := f.lobby.LeaveRoom(ctx, b, f.roomID); !errors.Is(err, gvg.ErrCharacterNotInRoom) {
		t.Fatal("retried exit", err)
	}
	if again, err := f.rooms.GetRoom(ctx, f.roomID); err != nil || !reflect.DeepEqual(again, room) {
		t.Fatal("a retried exit changed the room", again, err)
	}
	for _, id := range []string{a, b} {
		if _, err := f.rooms.GetCharacterRoom(ctx, id); !errors.Is(err, gvg.ErrRoomNotFound) {
			t.Fatal("mapping survived", id, err)
		}
		if ch, err := f.chars.FindByID(ctx, id); err != nil || ch.Tired != 1 {
			t.Fatal("exit fatigue", id, ch.Tired, err)
		}
	}
}

// When another write publishes an exit and the character joins again before
// the exit's own publication, that publication keeps the new membership.
func TestRunLobbyExitKeepsARejoinBeforeItsPublication(t *testing.T) {
	f := newMatchFixture(t, 1, 0, 0, 1)
	ctx := context.Background()
	a, b, c := f.actors[0].ID, f.actors[1].ID, f.actors[2].ID
	locks := 0
	var hookErr error
	f.runs.beforeLock = func(ctx context.Context) {
		if locks++; locks == 2 {
			if _, hookErr = f.lobby.LeaveRoom(ctx, c, f.roomID); hookErr == nil {
				_, hookErr = f.lobby.JoinRoom(ctx, b, f.roomID, "")
			}
		}
	}
	if _, err := f.lobby.LeaveRoom(ctx, b, f.roomID); err != nil {
		t.Fatal(err)
	}
	f.runs.beforeLock = nil
	if hookErr != nil {
		t.Fatal(hookErr)
	}
	room, err := f.rooms.GetRoom(ctx, f.roomID)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range room.Members {
		ids = append(ids, m.CharacterID)
	}
	// 2 + 1 + 1, -2 per exit, +1 for the rejoin.
	if !reflect.DeepEqual(ids, []string{a, b}) || room.Room.PrizePool != 1 {
		t.Fatal("roster after the rejoin", ids, room.Room.PrizePool)
	}
	if mapped, err := f.rooms.GetCharacterRoom(ctx, b); err != nil || mapped != f.roomID {
		t.Fatal("the rejoined mapping was removed", mapped, err)
	}
}

// A room emptied between an exit's commit and its publication stays deleted.
func TestRunLobbyExitAfterTheRoomEmptiedStaysDeleted(t *testing.T) {
	f := newMatchFixture(t, 1, 0, 1)
	ctx := context.Background()
	a, b := f.actors[0].ID, f.actors[1].ID
	locks := 0
	var leaderErr error
	f.runs.beforeLock = func(ctx context.Context) {
		if locks++; locks == 2 {
			_, leaderErr = f.lobby.LeaveRoom(ctx, a, f.roomID)
		}
	}
	if _, err := f.lobby.LeaveRoom(ctx, b, f.roomID); err != nil {
		t.Fatal(err)
	}
	f.runs.beforeLock = nil
	if leaderErr != nil {
		t.Fatal(leaderErr)
	}
	if d, err := f.rooms.GetRoom(ctx, f.roomID); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatal("emptied room was recreated", d.Members, err)
	}
}

// ＠きっく and the first かいし are serialized by the waiting-lobby boundary:
// a kick before it leaves the target out of the match, and a kick racing a
// committed handoff is rejected without a wait.
func TestRunKickAndFirstKaishiApplyOnce(t *testing.T) {
	ctx := context.Background()
	t.Run("kick then かいし", func(t *testing.T) {
		waits := recordedWaits{}
		f := newMatchFixtureWithOptions(t, 1, []gvg.Option{gvg.WithActionWait(waits)}, 0, 1, 1)
		target := f.actors[2].ID
		if _, err := f.lobby.KickMember(ctx, f.roomID, f.actors[0].ID, target); err != nil {
			t.Fatal(err)
		}
		if _, ok := waits[target]; !ok {
			t.Fatal("kick imposed no wait")
		}
		entry, err := f.start(0)
		if err != nil {
			t.Fatal(err)
		}
		r := f.run(t, entry.Command.RunID)
		// 2 + 1 + 1: the kicked member's join GP stays in the pool.
		if len(r.Roster) != 2 || r.Actor(target) != nil || r.Pool != 4 {
			t.Fatal("handoff after a kick", r.Roster, r.Pool)
		}
		if claim, err := f.gvgDB.FindRoomExitClaim(ctx, f.roomID, target, ""); err != nil || claim.AlreadyClaimed {
			t.Fatal("a kick claimed an exit", claim, err)
		}
	})
	t.Run("かいし racing a kick", func(t *testing.T) {
		waits := recordedWaits{}
		f := newMatchFixtureWithOptions(t, 1, []gvg.Option{gvg.WithActionWait(waits)}, 0, 1, 1)
		a := f.actors[0]
		var entry runhost.Receipt
		var startErr error
		started := false
		f.runs.beforeLock = func(ctx context.Context) {
			if !started {
				started = true
				entry, startErr = f.svc.EnterParty(ctx, a.PlayerID, a.ID, f.roomID)
			}
		}
		if _, err := f.lobby.KickMember(ctx, f.roomID, a.ID, f.actors[2].ID); !errors.Is(err, gvg.ErrMatchAlreadyStarted) {
			t.Fatal(err)
		}
		f.runs.beforeLock = nil
		if startErr != nil || len(f.run(t, entry.Command.RunID).Roster) != 3 || len(waits) != 0 {
			t.Fatal("the kick applied after the handoff", startErr, waits)
		}
	})
}

func TestRunGuildColorKeepsTheLastJoinRecord(t *testing.T) {
	for _, tc := range []struct {
		name     string
		capacity int
		joinErr  error
		pool     int64
	}{
		{name: "departed", capacity: 3, pool: 2},
		{name: "rejected", capacity: 2, joinErr: gvg.ErrRoomFull, pool: 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testRunGuildColorRecord(t, tc.capacity, tc.joinErr, tc.pool)
		})
	}
}

func testRunGuildColorRecord(t *testing.T, capacity int, joinErr error, pool int64) {
	t.Helper()
	f := newRoomFixture(t, gvg.CreateRoomRequest{TargetWins: 1, MaxMembers: capacity}, 0, 1)
	ctx := context.Background()
	reused := f.colors[0]
	if err := f.guilds.UpdateColor(ctx, f.guildIDs[0], "#"+strings.ToUpper(id.New()[:6])); err != nil {
		t.Fatal(err)
	}
	g, x, err := database.CreateTestGuildWithLeader(ctx, f.db, "GvGRun_"+id.New()[:8], 1000)
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, f.db, x)
	t.Cleanup(func() {
		if _, err := f.db.ExecContext(context.Background(), "DELETE FROM guilds WHERE id = ?", g.ID); err != nil {
			t.Error(err)
		}
	})
	if err := f.guilds.UpdateColor(ctx, g.ID, reused); err != nil {
		t.Fatal(err)
	}
	if _, err := f.lobby.JoinRoom(ctx, x.ID, f.roomID, ""); !errors.Is(err, joinErr) {
		t.Fatalf("JoinRoom = %v, want %v", err, joinErr)
	}
	if joinErr == nil {
		if _, err := f.lobby.LeaveRoom(ctx, x.ID, f.roomID); err != nil {
			t.Fatal(err)
		}
	}
	entry, err := f.start(0)
	if err != nil {
		t.Fatal(err)
	}
	runID := entry.Command.RunID
	initial := f.run(t, runID)
	if len(initial.Roster) != 2 || initial.Guilds[reused].ID != g.ID {
		t.Fatalf("handoff roster = %+v, color guilds = %+v", initial.Roster, initial.Guilds)
	}
	f.stage(t, runID, func(r *gvg.Run) { r.Actor(f.actors[1].ID).HP = 0 })
	f.send(t, runID, 0, "start", "")
	paid, _, err := f.guilds.GetGuild(ctx, g.ID)
	if err != nil || paid.Points != pool+gvg.MatchParticipantGP {
		t.Fatalf("recorded guild GP = %d, %v", paid.Points, err)
	}
	if got := f.points(t); got[0] != 0 || got[1] != gvg.MatchParticipantGP {
		t.Fatalf("participant guilds' GP = %v", got)
	}
}

// Later かいし: a draw adds no tally or GP, round 10 still starts round 11,
// and round 11 is never counted (vs_guild.cgi:62–70,83–86,151).
func TestRunKaishiTallyAndRoundLimit(t *testing.T) {
	f := newMatchFixture(t, 3, 0, 1)
	entry, err := f.start(0)
	if err != nil {
		t.Fatal(err)
	}
	runID := entry.Command.RunID
	a, b := f.actors[0].ID, f.actors[1].ID
	f.stage(t, runID, func(r *gvg.Run) { r.Actor(a).HP, r.Actor(b).HP = 0, 0 })
	f.send(t, runID, 0, "start", "")
	if r := f.run(t, runID); r.Round != 2 || len(r.Wins) != 0 || r.Actor(a).HP != r.Actor(a).MaxHP || r.Log[len(r.Log)-1].Round == nil || !r.Log[len(r.Log)-1].Round.Draw {
		t.Fatal("draw", r.Round, r.Wins, r.Log)
	}
	if got := f.points(t); got[0] != 0 || got[1] != 0 {
		t.Fatal("draw GP", got)
	}
	f.stage(t, runID, func(r *gvg.Run) { r.Round, r.Actor(b).HP = 10, 0 })
	f.send(t, runID, 0, "start", "")
	if r := f.run(t, runID); r.Round != 11 || r.Wins[f.colors[0]] != 1 {
		t.Fatal("round 10", r.Round, r.Wins)
	}
	f.stage(t, runID, func(r *gvg.Run) { r.Actor(b).HP = 0 })
	f.clock.add(3 * time.Second)
	if _, err := f.command(t, runID, 0, "start", ""); !errors.Is(err, gvg.ErrRoundLimit) {
		t.Fatal(err)
	}
	if r := f.run(t, runID); r.Wins[f.colors[0]] != 1 || r.Pool != 3 || f.points(t)[0] != gvg.RoundWinGP {
		t.Fatal("round 11 counted", r.Wins, f.points(t))
	}
}

// An allied summon is a room member with its summoner's color, so the final
// payout gives that guild another 4 GP; a disbanded guild is skipped.
func TestRunPayoutCountsSummonsAndSkipsDisbandedGuilds(t *testing.T) {
	f := newMatchFixture(t, 1, 0, 1, 2)
	ctx := context.Background()
	entry, err := f.start(0)
	if err != nil {
		t.Fatal(err)
	}
	runID := entry.Command.RunID
	b, c := f.actors[1].ID, f.actors[2].ID
	f.stage(t, runID, func(r *gvg.Run) {
		summon := r.Actor(f.actors[0].ID).Clone()
		summon.ID, summon.Name, summon.NPC = "@summon", "@summon", true
		r.Battle.Actors = append(r.Battle.Actors, summon)
		r.Actor(b).HP, r.Actor(c).HP = 0, 0
	})
	if _, err := f.db.ExecContext(ctx, "DELETE FROM guilds WHERE id = ?", f.guildIDs[2]); err != nil {
		t.Fatal(err)
	}
	f.send(t, runID, 0, "start", "")
	want := []int64{4 + 2*gvg.MatchParticipantGP, gvg.MatchParticipantGP, -1}
	if got := f.points(t); !reflect.DeepEqual(got, want) {
		t.Fatal("payout", got, want)
	}
}

// Competing first and later かいし apply once with conserved guild GP.
func TestRunPairedKaishiAppliesOnce(t *testing.T) {
	f := newMatchFixture(t, 2, 0, 1)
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
	f.stage(t, id, func(r *gvg.Run) { r.Actor(f.actors[1].ID).HP = 0 })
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
	if r.Round != 2 || r.Wins[f.colors[0]] != 1 || r.Version != version+1 {
		t.Fatal("かいし applied more than once", r.Round, r.Wins, r.Version)
	}
	if got := f.points(t); got[0] != gvg.RoundWinGP || got[1] != 0 {
		t.Fatal("guild GP not conserved", got)
	}
}

func TestRunFourWinMatch(t *testing.T) {
	f := newMatchFixture(t, 4, 0, 1)
	entry, err := f.start(0)
	if err != nil {
		t.Fatal(err)
	}
	runID := entry.Command.RunID
	for wins := 1; wins <= 4; wins++ {
		f.stage(t, runID, func(r *gvg.Run) { r.Actor(f.actors[1].ID).HP = 0 })
		f.send(t, runID, 0, "start", "")
		r := f.run(t, runID)
		if r.Wins[f.colors[0]] != wins || r.Paid != (wins == 4) {
			t.Fatalf("after %d wins: tally %v, paid %v", wins, r.Wins, r.Paid)
		}
	}
}

// RoomDetail's public JSON omits the battle rows, as a damaged stored room would.
func TestRunRejectsALobbyMemberWithoutBattleRow(t *testing.T) {
	f := newMatchFixture(t, 1, 0, 1)
	ctx := context.Background()
	d, err := f.rooms.GetRoom(ctx, f.roomID)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(d.Members)
	if err != nil {
		t.Fatal(err)
	}
	var members []gvg.GvGMember
	if err := json.Unmarshal(raw, &members); err != nil {
		t.Fatal(err)
	}
	if err := f.rooms.SaveRoom(ctx, d.Room, members); err != nil {
		t.Fatal(err)
	}
	leader := f.actors[0]
	if _, err := f.start(0); err == nil || !strings.Contains(err.Error(), leader.ID) {
		t.Fatalf("start = %v, want an error naming %s", err, leader.ID)
	}
	if run, err := f.store.FindActorRun(ctx, leader.ID); err != nil || run != nil {
		t.Fatalf("rejected handoff enrolled the leader: %+v, %v", run, err)
	}
	if _, err := f.rooms.GetRoom(ctx, f.roomID); err != nil {
		t.Fatal("rejected handoff removed the room", err)
	}
}
