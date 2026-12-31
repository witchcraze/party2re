package guild_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/socialtest"
)

type mutationLockFixture struct {
	db             *sql.DB
	repo           *database.GuildRepository
	service        *guild.Service
	g              guild.Guild
	leader, active corecharacter.Character
	initialMoney   int
	color          string
}

func newMutationLockFixture(t *testing.T, mode string) *mutationLockFixture {
	t.Helper()
	ctx := context.Background()
	isolated := mode == "color"
	var db *sql.DB
	if isolated {
		db = guildIsolatedDB(t)
	} else {
		db = database.OpenTestDB(t)
	}
	repo, err := database.NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	if isolated {
		occupied, _, err := database.CreateTestGuildWithLeader(ctx, db, "OccupiedColor", 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.UpdateColor(ctx, occupied.ID, "#112233"); err != nil {
			t.Fatal(err)
		}
	}
	active, err := database.CreateTestCharacter(ctx, db, "MutAct_"+id.New()[:8])
	if err != nil {
		t.Fatal(err)
	}
	if !isolated {
		registerGuildCharacterCleanup(t, db, active)
	}
	const initFunds = 50000
	g, leader, err := database.CreateTestGuildWithLeader(ctx, db, "MutL_"+id.New()[:8], initFunds)
	if err != nil {
		t.Fatal(err)
	}
	if !isolated {
		registerGuildCharacterCleanup(t, db, leader)
		registerTestGuildCleanup(t, repo, g.ID)
	}
	f := &mutationLockFixture{db: db, repo: repo, g: g, leader: leader, active: active, initialMoney: initFunds, color: "#223344"}
	f.service = f.newService(t, repo)

	addActiveMember(t, repo, g.ID, active.ID)
	return f
}

func (f *mutationLockFixture) newService(t *testing.T, repo guild.Repository) *guild.Service {
	t.Helper()
	txProvider := database.NewTransactionProvider(f.db)
	svc, err := guild.NewService(repo, socialtest.Guild(), guild.WithTransactionProvider(txProvider))
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func (f *mutationLockFixture) getLeaderMoney(t *testing.T) int {
	t.Helper()
	var money int
	err := f.db.QueryRow("SELECT money FROM characters WHERE id = ?", f.leader.ID).Scan(&money)
	if err != nil {
		t.Fatal(err)
	}
	return money
}

func (f *mutationLockFixture) executeOp(ctx context.Context, svc *guild.Service, mode string) error {
	switch mode {
	case "disband":
		return svc.Disband(ctx, f.g.ID, f.leader.ID)
	case "color":
		return svc.UpdateColor(ctx, f.g.ID, f.leader.ID, f.color)
	case "notice":
		return svc.UpdateNotice(ctx, f.g.ID, f.leader.ID, "AuditNoticeUpdate")
	case "mark":
		_, err := svc.ChangeMark(ctx, f.g.ID, f.leader.ID, "mark_042")
		return err
	case "wallpaper":
		_, err := svc.ChangeWallpaper(ctx, f.g.ID, f.leader.ID, "bg_stage0")
		return err
	default:
		return fmt.Errorf("unknown mode: %s", mode)
	}
}

func TestGuildMutationLock_LeaderLeaveFirst(t *testing.T) {
	modes := []string{"disband", "color", "notice", "mark", "wallpaper"}
	for _, mode := range modes {
		t.Run(mode, func(t *testing.T) {
			f := newMutationLockFixture(t, mode)
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			t.Cleanup(cancel)

			locked, resume, opStarted := make(chan struct{}), make(chan struct{}), make(chan struct{})
			var started sync.Once

			var leaveLockedOnce sync.Once
			leaveRepo := &guildGateRepo{GuildRepository: f.repo, afterLocked: func(context.Context) {
				leaveLockedOnce.Do(func() {
					close(locked)
					select {
					case <-resume:
					case <-ctx.Done():
					}
				})
			}}
			leave := f.newService(t, leaveRepo)

			// Leave holds every member's character lock, which Disband and paid settings take first.
			opRepo := &guildGateRepo{GuildRepository: f.repo,
				beforeLock: func(context.Context) { started.Do(func() { close(opStarted) }) },
			}
			opService := f.newService(t, opRepo)

			leaveDone := startGuildWorker(t, ctx, cancel, f.db, 0, "leave", func() error {
				return leave.Leave(ctx, f.g.ID, f.leader.ID)
			})
			if err := awaitGuildSignal(ctx, locked); err != nil {
				t.Fatalf("leave lock gate: %v", err)
			}

			opDone := startGuildWorker(t, ctx, cancel, f.db, 0, mode, func() error {
				return f.executeOp(ctx, opService, mode)
			})
			if err := awaitGuildSignal(ctx, opStarted); err != nil {
				t.Fatalf("op start gate: %v", err)
			}
			close(resume)

			if err := leaveDone(); err != nil {
				t.Fatalf("leave failed: %v", err)
			}
			if err := opDone(); !errors.Is(err, guild.ErrUnauthorized) {
				t.Fatalf("former leader operation %s = %v, want ErrUnauthorized", mode, err)
			}

			// Verify former leader's money was not deducted
			currentMoney := f.getLeaderMoney(t)
			if currentMoney != f.initialMoney {
				t.Fatalf("money changed on rejected operation: got %d, want %d", currentMoney, f.initialMoney)
			}

			// Verify guild survived and active member is now leader
			gDetail, _, err := f.repo.GetGuild(context.Background(), f.g.ID)
			if err != nil {
				t.Fatalf("expected guild to survive succession: %v", err)
			}
			if gDetail.LeaderCharacterID != f.active.ID {
				t.Fatalf("expected leader to be %s, got %s", f.active.ID, gDetail.LeaderCharacterID)
			}
			if mode == "color" && gDetail.Color != f.g.Color {
				t.Fatalf("color after rejected mutation = %s, want %s", gDetail.Color, f.g.Color)
			}
			if mode == "notice" && gDetail.Notice == "AuditNoticeUpdate" {
				t.Fatal("notice was modified by former leader")
			}
			if mode == "mark" && gDetail.Mark == "mark_042" {
				t.Fatal("mark was modified by former leader")
			}
			if mode == "wallpaper" && gDetail.Bgimg == "bg_stage0" {
				t.Fatal("wallpaper was modified by former leader")
			}
		})
	}
}

func TestGuildMutationLock_MutationFirst(t *testing.T) {
	modes := []string{"disband", "color", "notice", "mark", "wallpaper"}
	for _, mode := range modes {
		t.Run(mode, func(t *testing.T) {
			f := newMutationLockFixture(t, mode)
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			t.Cleanup(cancel)

			var lockOnce, leaveStartedOnce sync.Once
			locked, resume, leaveStarted := make(chan struct{}), make(chan struct{}), make(chan struct{})
			opRepo := &guildGateRepo{GuildRepository: f.repo, afterLocked: func(c context.Context) {
				lockOnce.Do(func() {
					close(locked)
					select {
					case <-resume:
					case <-ctx.Done():
					}
				})
			}}
			opService := f.newService(t, opRepo)

			leaveRepo := &guildGateRepo{GuildRepository: f.repo, beforeLock: func(context.Context) {
				leaveStartedOnce.Do(func() { close(leaveStarted) })
			}}
			leave := f.newService(t, leaveRepo)

			opDone := startGuildWorker(t, ctx, cancel, f.db, 0, mode, func() error {
				return f.executeOp(ctx, opService, mode)
			})
			if err := awaitGuildSignal(ctx, locked); err != nil {
				t.Fatalf("op lock gate: %v", err)
			}

			leaveDone := startGuildWorker(t, ctx, cancel, f.db, 0, "leave", func() error {
				return leave.Leave(ctx, f.g.ID, f.leader.ID)
			})
			if err := awaitGuildSignal(ctx, leaveStarted); err != nil {
				t.Fatalf("leave start gate: %v", err)
			}
			close(resume)

			if err := opDone(); err != nil {
				t.Fatalf("op %s failed: %v", mode, err)
			}

			if mode == "disband" {
				// Guild was disbanded first; Leave must fail with ErrGuildNotFound
				if err := leaveDone(); !errors.Is(err, guild.ErrGuildNotFound) {
					t.Fatalf("leave after disband = %v, want ErrGuildNotFound", err)
				}
				// Guild must not exist
				_, _, err := f.repo.GetGuild(context.Background(), f.g.ID)
				if !errors.Is(err, guild.ErrGuildNotFound) {
					t.Fatalf("expected guild not found after disband, got %v", err)
				}
			} else {
				// Mutation succeeded, then the leader left
				if err := leaveDone(); err != nil {
					t.Fatalf("leave failed: %v", err)
				}
				gDetail, _, err := f.repo.GetGuild(context.Background(), f.g.ID)
				if err != nil {
					t.Fatalf("expected guild to exist: %v", err)
				}
				if gDetail.LeaderCharacterID != f.active.ID {
					t.Fatalf("expected active member to be promoted leader: got %s, want %s", gDetail.LeaderCharacterID, f.active.ID)
				}

				switch mode {
				case "color":
					if gDetail.Color != f.color {
						t.Fatalf("color = %s, want %s", gDetail.Color, f.color)
					}
				case "notice":
					if gDetail.Notice != "AuditNoticeUpdate" {
						t.Fatalf("notice = %s, want 'AuditNoticeUpdate'", gDetail.Notice)
					}
				case "mark":
					if gDetail.Mark != "mark_042" {
						t.Fatalf("mark = %s, want 'mark_042'", gDetail.Mark)
					}
					if money := f.getLeaderMoney(t); money != f.initialMoney-guild.MarkChangeFee {
						t.Fatalf("mark fee not deducted correctly: money = %d, want %d", money, f.initialMoney-guild.MarkChangeFee)
					}
				case "wallpaper":
					if gDetail.Bgimg != "bg_stage0" {
						t.Fatalf("bgimg = %s, want 'bg_stage0'", gDetail.Bgimg)
					}
					price := 6000
					if money := f.getLeaderMoney(t); money != f.initialMoney-price {
						t.Fatalf("wallpaper fee not deducted correctly: money = %d, want %d", money, f.initialMoney-price)
					}
				}
			}
		})
	}
}

func TestGuildMutationLock_Stress(t *testing.T) {
	modes := []string{"color", "notice", "mark", "wallpaper"}
	for _, mode := range modes {
		t.Run(mode, func(t *testing.T) {
			f := newMutationLockFixture(t, mode)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			res := testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(worker, op int) error {
				err1, err2 := testutil.RunRace2(
					func() error { return f.executeOp(ctx, f.service, mode) },
					func() error { return f.service.Leave(ctx, f.g.ID, f.leader.ID) },
				)
				for _, err := range []error{err1, err2} {
					if err != nil &&
						!errors.Is(err, guild.ErrUnauthorized) &&
						!errors.Is(err, guild.ErrCharacterNotInGuild) {
						return err
					}
				}
				return nil
			})
			if res.Failures != 0 {
				t.Fatalf("unexpected stress failures: %+v", res)
			}

			gDetail, _, err := f.repo.GetGuild(context.Background(), f.g.ID)
			if err != nil {
				t.Fatalf("expected guild to exist: %v", err)
			}
			if gDetail.LeaderCharacterID != f.active.ID {
				t.Fatalf("unexpected leader: %+v", gDetail)
			}
		})
	}
}

func TestGuildMutationLock_CharacterToGuildInterleaving(t *testing.T) {
	modes := []string{"mark", "wallpaper"}
	for _, mode := range modes {
		t.Run(mode, func(t *testing.T) {
			f := newMutationLockFixture(t, mode)
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			t.Cleanup(cancel)

			var charLockedOnce, opAttemptedOnce sync.Once
			charLocked := make(chan struct{})
			opThread := make(chan int64, 1)
			opResult := make(chan error, 1)
			proceedTxA := make(chan struct{})

			opRepo := &guildGateRepo{
				GuildRepository: f.repo,
				beforeLock: func(ctx context.Context) {
					opAttemptedOnce.Do(func() { opThread <- guildConnectionID(t, ctx, f.db) })
				},
			}
			opService := f.newService(t, opRepo)

			// Tx A: locks leader character first, then waits for Op (Tx B) to attempt locking
			txADone := startGuildWorker(t, ctx, cancel, f.db, 0, "txA", func() error {
				return database.RunInTx(ctx, f.db, func(txCtx context.Context) error {
					var cid string
					exec := database.ExecutorFromContext(txCtx, f.db)
					if err := exec.QueryRowContext(txCtx, `SELECT id FROM characters WHERE id = ? FOR UPDATE`, f.leader.ID).Scan(&cid); err != nil {
						return err
					}
					charLockedOnce.Do(func() { close(charLocked) })
					select {
					case <-proceedTxA:
					case <-ctx.Done():
						return ctx.Err()
					}
					return f.repo.AddPoints(txCtx, f.g.ID, 100)
				})
			})

			if err := awaitGuildSignal(ctx, charLocked); err != nil {
				t.Fatalf("char lock gate: %v", err)
			}

			// Tx B: runs ChangeMark / ChangeWallpaper, which tries to lock leader character
			opDone := startGuildWorker(t, ctx, cancel, f.db, 0, mode, func() error {
				err := f.executeOp(ctx, opService, mode)
				opResult <- err
				return err
			})

			// Tx B's first lock is the leader character, which Tx A holds.
			if err := awaitGuildLockWait(ctx, f.db, opThread, opResult); err != nil {
				t.Fatalf("Tx B (%s) character lock wait: %v", mode, err)
			}

			// Allow Tx A to proceed with AddPoints and commit (releases character lock)
			close(proceedTxA)

			if err := txADone(); err != nil {
				t.Fatalf("Tx A (AddPoints) failed: %v", err)
			}
			if err := opDone(); err != nil {
				t.Fatalf("Tx B (%s) failed: %v", mode, err)
			}

			// Verify results: points added, fee deducted, settings updated
			gDetail, _, err := f.repo.GetGuild(context.Background(), f.g.ID)
			if err != nil {
				t.Fatalf("failed to get guild: %v", err)
			}
			if gDetail.Points != 100 {
				t.Errorf("expected 100 points, got %d", gDetail.Points)
			}
			fee := guild.MarkChangeFee
			if mode == "wallpaper" {
				fee = 6000
				if gDetail.Bgimg != "bg_stage0" {
					t.Errorf("expected bgimg 'bg_stage0', got %s", gDetail.Bgimg)
				}
			} else {
				if gDetail.Mark != "mark_042" {
					t.Errorf("expected mark 'mark_042', got %s", gDetail.Mark)
				}
			}
			expectedMoney := f.initialMoney - fee
			if currentMoney := f.getLeaderMoney(t); currentMoney != expectedMoney {
				t.Errorf("expected leader money %d, got %d", expectedMoney, currentMoney)
			}
		})
	}
}

func TestGuildMutationLock_PaidSettingsPairedConcurrency(t *testing.T) {
	modes := []string{"mark", "wallpaper"}
	for _, mode := range modes {
		t.Run(mode, func(t *testing.T) {
			f := newMutationLockFixture(t, mode)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			// Ensure leader has enough funds for all iterations
			_, err := f.db.ExecContext(ctx, "UPDATE characters SET money = 5000000 WHERE id = ?", f.leader.ID)
			if err != nil {
				t.Fatal(err)
			}

			res := testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(worker, op int) error {
				val := "mark_042"
				if op%2 == 0 {
					val = "mark_042"
				}
				wallpaperVal := "bg_stage0"
				if op%2 == 0 {
					wallpaperVal = "bg_stage1"
				}

				err1, err2 := testutil.RunRace2(
					func() error {
						if mode == "mark" {
							_, err := f.service.ChangeMark(ctx, f.g.ID, f.leader.ID, val)
							return err
						}
						_, err := f.service.ChangeWallpaper(ctx, f.g.ID, f.leader.ID, wallpaperVal)
						return err
					},
					func() error {
						return f.repo.AddGuildPoints(ctx, f.leader.ID, 10)
					},
				)
				for _, err := range []error{err1, err2} {
					if err != nil &&
						!errors.Is(err, guild.ErrUnauthorized) &&
						!errors.Is(err, guild.ErrInsufficientFunds) {
						return err
					}
				}
				return nil
			})
			if res.Failures != 0 {
				t.Fatalf("unexpected stress failures: %+v", res)
			}

			gDetail, _, err := f.repo.GetGuild(context.Background(), f.g.ID)
			if err != nil {
				t.Fatalf("expected guild to exist: %v", err)
			}
			if gDetail.Points <= 0 {
				t.Fatalf("expected points to be incremented, got %d", gDetail.Points)
			}
		})
	}
}

func TestGuildMutationLock_InsufficientFundsAtomicity(t *testing.T) {
	modes := []string{"mark", "wallpaper"}
	for _, mode := range modes {
		t.Run(mode, func(t *testing.T) {
			f := newMutationLockFixture(t, mode)
			ctx := context.Background()

			// Drain leader money to 0
			_, err := f.db.ExecContext(ctx, "UPDATE characters SET money = 0 WHERE id = ?", f.leader.ID)
			if err != nil {
				t.Fatal(err)
			}

			err = f.executeOp(ctx, f.service, mode)
			if !errors.Is(err, guild.ErrInsufficientFunds) {
				t.Fatalf("expected ErrInsufficientFunds, got %v", err)
			}

			// Verify zero change in money
			if money := f.getLeaderMoney(t); money != 0 {
				t.Errorf("expected 0 money, got %d", money)
			}

			// Verify settings not changed
			gDetail, _, err := f.repo.GetGuild(ctx, f.g.ID)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "mark" && gDetail.Mark == "mark_042" {
				t.Error("mark was modified despite insufficient funds")
			}
			if mode == "wallpaper" && gDetail.Bgimg == "bg_stage0" {
				t.Error("wallpaper was modified despite insufficient funds")
			}
		})
	}
}
