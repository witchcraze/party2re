package guild_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/testutil/socialtest"
)

func createGuildTestCharacter(t *testing.T, ctx context.Context, db *sql.DB, name string, money int) corecharacter.Character {
	t.Helper()
	char, err := database.CreateTestCharacterWithFunds(ctx, db, name, money)
	if err != nil {
		t.Fatal(err)
	}
	registerGuildCharacterCleanup(t, db, char)
	return char
}

func registerGuildCharacterCleanup(t *testing.T, db *sql.DB, char corecharacter.Character) {
	t.Helper()
	chars, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	players, err := database.NewPlayerRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		if err := chars.Delete(ctx, char.ID); err != nil {
			t.Errorf("cleanup character %s: %v", char.ID, err)
		}
		if err := players.Delete(ctx, char.PlayerID); err != nil {
			t.Errorf("cleanup player %s: %v", char.PlayerID, err)
		}
	})
}

func registerTestGuildCleanup(t *testing.T, repo *database.GuildRepository, guildID string) {
	t.Helper()
	t.Cleanup(func() {
		if err := repo.DisbandGuild(context.Background(), guildID); err != nil && !errors.Is(err, guild.ErrGuildNotFound) {
			t.Errorf("cleanup guild %s: %v", guildID, err)
		}
	})
}

func TestGuildServiceDatabaseIntegration(t *testing.T) {
	db := database.OpenTestDB(t)

	guildRepo, err := database.NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	service, err := guild.NewService(guildRepo, socialtest.Guild(), guild.WithTransactionProvider(database.NewTransactionProvider(db)))
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	// Create test characters
	leaderChar := createGuildTestCharacter(t, ctx, db, "SvcGuildLeader", 20000)

	memberChar1 := createGuildTestCharacter(t, ctx, db, "SvcGuildMember1", 15000)

	memberChar2 := createGuildTestCharacter(t, ctx, db, "SvcGuildMember2", corecharacter.InitialMoney)

	guildName := fmt.Sprintf("Integ_%s", leaderChar.ID[:8])

	// 1. Create Guild
	g, leaderM, _, err := service.Create(ctx, leaderChar.ID, guildName)
	if err != nil {
		t.Fatalf("service.Create failed: %v", err)
	}
	registerTestGuildCleanup(t, guildRepo, g.ID)
	if g.Name != guildName || leaderM.Role != guild.RoleLeader || leaderM.Title != guild.DefaultTitleLeader {
		t.Errorf("unexpected guild/member: %+v, %+v", g, leaderM)
	}
	if g.Points != 0 || g.Color != guild.DefaultColor {
		t.Errorf("expected points 0, color #FFFFFF, got points %d, color %s", g.Points, g.Color)
	}

	// 2-3. Member1 applies and the leader approves it with a custom title (さんか, あたえる: 親衛隊長)
	if err := service.ApplyToJoin(ctx, g.ID, memberChar1.ID); err != nil {
		t.Fatalf("service.ApplyToJoin failed: %v", err)
	}
	if err := assigned(service.Assign(ctx, g.ID, leaderChar.ID, memberChar1.ID, "親衛隊長")); err != nil {
		t.Fatalf("service.Assign failed: %v", err)
	}
	_, m1Updated, err := service.GetByCharacter(ctx, memberChar1.ID)
	if err != nil || m1Updated.Title != "親衛隊長" {
		t.Fatalf("expected title '親衛隊長', got %q, err = %v", m1Updated.Title, err)
	}

	// 4. Leader updates guild color (からー)
	testColor := fmt.Sprintf("#%06X", (time.Now().UnixNano()/1000)%0xFFFFFF)
	if testColor == guild.DefaultColor || testColor == guild.NPCColor {
		testColor = "#FF3333"
	}
	if err := service.UpdateColor(ctx, g.ID, leaderChar.ID, testColor); err != nil {
		t.Fatalf("service.UpdateColor failed: %v", err)
	}
	detail, err := service.Get(ctx, g.ID)
	if err != nil || detail.Guild.Color != testColor {
		t.Fatalf("expected color %s, got %s, err = %v", testColor, detail.Guild.Color, err)
	}

	// 5. Member2 applies and is approved
	if err := service.ApplyToJoin(ctx, g.ID, memberChar2.ID); err != nil {
		t.Fatalf("service.ApplyToJoin (member2) failed: %v", err)
	}
	if err := assigned(service.Assign(ctx, g.ID, leaderChar.ID, memberChar2.ID, "member")); err != nil {
		t.Fatalf("service.Assign (member2) failed: %v", err)
	}

	// 6. Leader updates notice
	if err := service.UpdateNotice(ctx, g.ID, leaderChar.ID, "Leader notice update"); err != nil {
		t.Fatalf("service.UpdateNotice failed: %v", err)
	}

	// 7. Leader kicks Member2
	if err := assigned(service.Assign(ctx, g.ID, leaderChar.ID, memberChar2.ID, guild.RemovalTitle)); err != nil {
		t.Fatalf("service.Kick failed: %v", err)
	}

	// 8. Add Guild Points dynamically
	if err := service.AddGuildPoints(ctx, memberChar1.ID, 100); err != nil {
		t.Fatalf("service.AddGuildPoints failed: %v", err)
	}
	gWithPoints, _, err := service.GetByCharacter(ctx, leaderChar.ID)
	if err != nil || gWithPoints.Points != 100 {
		t.Fatalf("expected points 100, got %d, err = %v", gWithPoints.Points, err)
	}

	// 9. Leader leaves; leadership passes to Member1
	if err := service.Leave(ctx, g.ID, leaderChar.ID); err != nil {
		t.Fatalf("service.Leave failed: %v", err)
	}
	if successor, err := service.Get(ctx, g.ID); err != nil || successor.Guild.LeaderCharacterID != memberChar1.ID {
		t.Fatalf("successor = %+v, err = %v; want %s", successor.Guild, err, memberChar1.ID)
	}

	// 10. Sole leader (Member1) leaves -> disbands guild
	if err := service.Leave(ctx, g.ID, memberChar1.ID); err != nil {
		t.Fatalf("service.Leave (sole leader disband) failed: %v", err)
	}

	// 11. Verify guild is deleted
	if _, err := service.Get(ctx, g.ID); err == nil {
		t.Error("expected error getting disbanded guild, got nil")
	}
}

func TestGuildService_PendingSuccessionIntegration(t *testing.T) {
	db := database.OpenTestDB(t)

	guildRepo, err := database.NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	service, err := guild.NewService(guildRepo, socialtest.Guild(), guild.WithTransactionProvider(database.NewTransactionProvider(db)))
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	leaderChar := createGuildTestCharacter(t, ctx, db, "SvcSuccLeader", 20000)

	applicantChar := createGuildTestCharacter(t, ctx, db, "SvcSuccApplicant", corecharacter.InitialMoney)

	guildName := fmt.Sprintf("IntgS_%s", leaderChar.ID[:8])

	// 1. Create Guild
	g, _, _, err := service.Create(ctx, leaderChar.ID, guildName)
	if err != nil {
		t.Fatalf("service.Create failed: %v", err)
	}
	registerTestGuildCleanup(t, guildRepo, g.ID)

	// 2. Applicant applies to join
	if err := service.ApplyToJoin(ctx, g.ID, applicantChar.ID); err != nil {
		t.Fatalf("service.ApplyToJoin failed: %v", err)
	}

	// 3. Leader leaves -> leadership transfers to applicant, guild preserved
	if err := service.Leave(ctx, g.ID, leaderChar.ID); err != nil {
		t.Fatalf("service.Leave (leader departure) failed: %v", err)
	}

	// 4. Verify guild is preserved and applicant is now leader
	gDetail, err := service.Get(ctx, g.ID)
	if err != nil {
		t.Fatalf("expected guild to be preserved, got error: %v", err)
	}
	if gDetail.Guild.LeaderCharacterID != applicantChar.ID {
		t.Errorf("leader = %q, want %q", gDetail.Guild.LeaderCharacterID, applicantChar.ID)
	}
	if len(gDetail.Members) != 1 {
		t.Fatalf("expected 1 remaining member, got %d", len(gDetail.Members))
	}
	newLeaderMember := gDetail.Members[0]
	if newLeaderMember.CharacterID != applicantChar.ID {
		t.Errorf("member = %q, want %q", newLeaderMember.CharacterID, applicantChar.ID)
	}
	if newLeaderMember.Role != guild.RoleLeader || newLeaderMember.Title != guild.DefaultTitleLeader || newLeaderMember.IsPending {
		t.Errorf("unexpected member state: role=%v, title=%q, isPending=%v", newLeaderMember.Role, newLeaderMember.Title, newLeaderMember.IsPending)
	}

	// 5. New leader leaves -> sole member left -> guild disbands
	if err := service.Leave(ctx, g.ID, applicantChar.ID); err != nil {
		t.Fatalf("service.Leave (sole leader departure) failed: %v", err)
	}

	if _, err := service.Get(ctx, g.ID); err == nil {
		t.Error("expected error getting disbanded guild, got nil")
	}
}

func TestGuildService_ConcurrentDepartureRace(t *testing.T) {
	db := database.OpenTestDB(t)

	guildRepo, err := database.NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	txProvider := database.NewTransactionProvider(db)
	service, err := guild.NewService(guildRepo, socialtest.Guild(), guild.WithTransactionProvider(txProvider))
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	// Run multiple paired races to test concurrency interleavings
	const iterations = 5
	for iter := 0; iter < iterations; iter++ {
		leaderChar := createGuildTestCharacter(t, ctx, db, fmt.Sprintf("RaceLdr_%d", iter), 20000)

		applicantChar := createGuildTestCharacter(t, ctx, db, fmt.Sprintf("RaceApp_%d", iter), corecharacter.InitialMoney)

		guildName := fmt.Sprintf("RaceG_%s_%d", leaderChar.ID[:6], iter)
		g, _, _, err := service.Create(ctx, leaderChar.ID, guildName)
		if err != nil {
			t.Fatalf("Create failed: %v", err)
		}
		registerTestGuildCleanup(t, guildRepo, g.ID)

		if err := service.ApplyToJoin(ctx, g.ID, applicantChar.ID); err != nil {
			t.Fatalf("ApplyToJoin failed: %v", err)
		}

		// Concurrently race leader leave and applicant leave
		err1, err2 := database.RunRace2(
			func() error {
				return service.Leave(ctx, g.ID, leaderChar.ID)
			},
			func() error {
				return service.Leave(ctx, g.ID, applicantChar.ID)
			},
		)

		if database.IsDeadlockError(err1) || database.IsDeadlockError(err2) {
			t.Fatalf("iter %d: DEADLOCK detected! err1=%v, err2=%v", iter, err1, err2)
		}

		// Invariant verification:
		// A surviving guild must have >= 1 member in guild_members, and its leader must be present in guild_members.
		// If 0 members remain, the guild MUST be disbanded (GetGuild returns ErrGuildNotFound).
		gDetail, err := service.Get(ctx, g.ID)
		if err == nil {
			// Guild survived
			if len(gDetail.Members) == 0 {
				t.Fatalf("iter %d: INVARIANT VIOLATION: surviving guild %s has 0 members in guild_members (empty guild pointing to leader %s)",
					iter, g.ID, gDetail.Guild.LeaderCharacterID)
			}
			var leaderInRoster bool
			for _, m := range gDetail.Members {
				if m.CharacterID == gDetail.Guild.LeaderCharacterID {
					leaderInRoster = true
					if m.Role != guild.RoleLeader {
						t.Errorf("iter %d: leader character %s has role %v, want RoleLeader", iter, m.CharacterID, m.Role)
					}
					break
				}
			}
			if !leaderInRoster {
				t.Fatalf("iter %d: INVARIANT VIOLATION: leader %s is absent from surviving guild roster",
					iter, gDetail.Guild.LeaderCharacterID)
			}
		} else if !errors.Is(err, guild.ErrGuildNotFound) {
			t.Fatalf("iter %d: unexpected Get error: %v", iter, err)
		}
	}
}

func TestGuildService_DeterministicDepartureInterleaving(t *testing.T) {
	db := database.OpenTestDB(t)

	realRepo, err := database.NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	leaderLocked := make(chan struct{})
	resumeLeader := make(chan struct{})
	var leaderIntercepted atomic.Bool

	repo := &guildGateRepo{
		GuildRepository: realRepo,
		afterLocked: func(ctx context.Context) {
			if leaderIntercepted.CompareAndSwap(false, true) {
				close(leaderLocked)
				select {
				case <-resumeLeader:
				case <-ctx.Done():
				}
			}
		},
	}

	txProvider := database.NewTransactionProvider(db)
	service, err := guild.NewService(repo, socialtest.Guild(), guild.WithTransactionProvider(txProvider))
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)

	leaderChar := createGuildTestCharacter(t, ctx, db, "DetRaceLdr", 20000)

	applicantChar := createGuildTestCharacter(t, ctx, db, "DetRaceApp", corecharacter.InitialMoney)

	guildName := fmt.Sprintf("DetRace_%s", leaderChar.ID[:8])
	g, _, _, err := service.Create(ctx, leaderChar.ID, guildName)
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	registerTestGuildCleanup(t, realRepo, g.ID)

	// The application also locks the guild, so it bypasses the interceptor armed for Leave.
	setup, err := guild.NewService(realRepo, socialtest.Guild(), guild.WithTransactionProvider(txProvider))
	if err != nil {
		t.Fatal(err)
	}
	if err := setup.ApplyToJoin(ctx, g.ID, applicantChar.ID); err != nil {
		t.Fatalf("ApplyToJoin failed: %v", err)
	}

	// 1. Leader starts Leave in background.
	// It will acquire SELECT ... FOR UPDATE on guilds and guild_members, then pause inside afterLocked.
	leaderDone := startGuildWorker(t, ctx, cancel, db, 0, "leader", func() error {
		return service.Leave(ctx, g.ID, leaderChar.ID)
	})

	// Wait until Leader holds the MariaDB row locks
	if err := awaitGuildSignal(ctx, leaderLocked); err != nil {
		t.Fatalf("timed out waiting for leader to acquire lock: %v", err)
	}

	// 2. Applicant attempts Leave concurrently.
	// Leader's transaction holds every member character and the guild, so the applicant's first lock waits.
	var applicantLockOnce sync.Once
	applicantThread := make(chan int64, 1)
	applicantService, err := guild.NewService(&guildGateRepo{
		GuildRepository: realRepo,
		beforeLock: func(ctx context.Context) {
			applicantLockOnce.Do(func() { applicantThread <- guildConnectionID(t, ctx, db) })
		},
	}, socialtest.Guild(), guild.WithTransactionProvider(txProvider))
	if err != nil {
		t.Fatal(err)
	}
	applicantResult := make(chan error, 1)
	applicantDone := startGuildWorker(t, ctx, cancel, db, 0, "applicant", func() error {
		err := applicantService.Leave(ctx, g.ID, applicantChar.ID)
		applicantResult <- err
		return err
	})

	if err := awaitGuildLockWait(ctx, db, applicantThread, applicantResult); err != nil {
		t.Fatalf("applicant Leave must wait for the leader's row locks: %v", err)
	}

	// 3. Resume Leader to complete transfer/removal and commit
	close(resumeLeader)

	// Leader finishes
	if lErr := leaderDone(); lErr != nil {
		t.Fatalf("leader Leave failed: %v", lErr)
	}

	// Applicant now unblocks in MariaDB, reads updated guild state (Applicant is now leader), and leaves
	if err := applicantDone(); err != nil {
		t.Fatalf("applicant Leave failed: %v", err)
	}

	// Invariant verification:
	// Both departed -> guild must be cleanly disbanded, NOT left as an orphan pointing to the applicant!
	_, err = service.Get(ctx, g.ID)
	if !errors.Is(err, guild.ErrGuildNotFound) {
		t.Fatalf("expected guild to be disbanded (ErrGuildNotFound), got %v", err)
	}

	var memberCount int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM guild_members WHERE guild_id = ?", g.ID).Scan(&memberCount); err != nil {
		t.Fatal(err)
	}
	if memberCount != 0 {
		t.Fatalf("INVARIANT VIOLATION: expected 0 members in guild_members, got %d", memberCount)
	}

	var guildCount int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM guilds WHERE id = ?", g.ID).Scan(&guildCount); err != nil {
		t.Fatal(err)
	}
	if guildCount != 0 {
		t.Fatalf("INVARIANT VIOLATION: expected 0 rows in guilds table, got %d (orphan guild exists!)", guildCount)
	}
}

func TestGuildService_MultiApplicationAndAffiliationIntegration(t *testing.T) {
	db := database.OpenTestDB(t)

	guildRepo, err := database.NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	service, err := guild.NewService(guildRepo, socialtest.Guild(), guild.WithTransactionProvider(database.NewTransactionProvider(db)))
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	// 1. Create leaders and applicant
	leaderA := createGuildTestCharacter(t, ctx, db, "SvcLdrA", 20000)

	leaderB := createGuildTestCharacter(t, ctx, db, "SvcLdrB", 20000)

	applicant := createGuildTestCharacter(t, ctx, db, "SvcAppMulti", 20000)

	guildNameA := fmt.Sprintf("MultiA_%s", leaderA.ID[:8])
	gA, _, _, err := service.Create(ctx, leaderA.ID, guildNameA)
	if err != nil {
		t.Fatalf("service.Create guild A failed: %v", err)
	}
	registerTestGuildCleanup(t, guildRepo, gA.ID)

	guildNameB := fmt.Sprintf("MultiB_%s", leaderB.ID[:8])
	gB, _, _, err := service.Create(ctx, leaderB.ID, guildNameB)
	if err != nil {
		t.Fatalf("service.Create guild B failed: %v", err)
	}
	registerTestGuildCleanup(t, guildRepo, gB.ID)

	// 2. Applicant applies to Guild A and Guild B
	if err := service.ApplyToJoin(ctx, gA.ID, applicant.ID); err != nil {
		t.Fatalf("ApplyToJoin A failed: %v", err)
	}
	if err := service.ApplyToJoin(ctx, gB.ID, applicant.ID); err != nil {
		t.Fatalf("ApplyToJoin B failed: %v", err)
	}

	// Duplicate application to Guild A fails with ErrApplicationAlreadyPending
	if err := service.ApplyToJoin(ctx, gA.ID, applicant.ID); !errors.Is(err, guild.ErrApplicationAlreadyPending) {
		t.Fatalf("expected ErrApplicationAlreadyPending for duplicate application to A, got %v", err)
	}

	// 3. Pending applicant is not in an active guild
	if _, _, err := service.GetByCharacter(ctx, applicant.ID); !errors.Is(err, guild.ErrCharacterNotInGuild) {
		t.Fatalf("expected ErrCharacterNotInGuild from GetByCharacter, got %v", err)
	}

	// 4. AddGuildPoints for pending applicant does not award points
	if err := service.AddGuildPoints(ctx, applicant.ID, 100); err != nil {
		t.Fatalf("AddGuildPoints error: %v", err)
	}
	detA, _ := service.Get(ctx, gA.ID)
	detB, _ := service.Get(ctx, gB.ID)
	if detA.Guild.Points != 0 || detB.Guild.Points != 0 {
		t.Fatalf("expected points 0, got A=%d, B=%d", detA.Guild.Points, detB.Guild.Points)
	}

	// 5. Another applicant can create a guild despite having pending applications
	applicant2 := createGuildTestCharacter(t, ctx, db, "SvcApp2", 20000)
	if err := service.ApplyToJoin(ctx, gA.ID, applicant2.ID); err != nil {
		t.Fatalf("ApplyToJoin A for applicant2 failed: %v", err)
	}
	guildNameC := fmt.Sprintf("MultiC_%s", applicant2.ID[:8])
	gC, _, _, err := service.Create(ctx, applicant2.ID, guildNameC)
	if err != nil {
		t.Fatalf("Create guild C by applicant2 failed: %v", err)
	}
	registerTestGuildCleanup(t, guildRepo, gC.ID)
	// Once affiliated as leader of C, applicant2 cannot apply to Guild B
	if err := service.ApplyToJoin(ctx, gB.ID, applicant2.ID); !errors.Is(err, guild.ErrCharacterAlreadyInGuild) {
		t.Fatalf("expected ErrCharacterAlreadyInGuild for affiliated character applying to B, got %v", err)
	}

	// 6. Leader B approves applicant into Guild B
	if err := assigned(service.Assign(ctx, gB.ID, leaderB.ID, applicant.ID, "斥候")); err != nil {
		t.Fatalf("ApproveApplication in B failed: %v", err)
	}

	// Now applicant is active member of Guild B
	charGuild, charMember, err := service.GetByCharacter(ctx, applicant.ID)
	if err != nil || charGuild.ID != gB.ID || charMember.IsPending {
		t.Fatalf("expected active membership in Guild B, got guild=%+v, member=%+v, err=%v", charGuild, charMember, err)
	}

	// 7. Either assignment form clears a stale application without disturbing the active guild.
	for _, tc := range []struct {
		characterID, title, activeGuildID, activeTitle string
	}{
		{applicant.ID, "親衛隊", gB.ID, "斥候"},
		{applicant2.ID, guild.RemovalTitle, gC.ID, guild.DefaultTitleLeader},
	} {
		if outcome, err := service.Assign(ctx, gA.ID, leaderA.ID, tc.characterID, tc.title); err != nil || outcome != guild.AssignStaleApplicationRemoved {
			t.Fatalf("Assign %q = %q, %v; want stale application removed", tc.title, outcome, err)
		}
		active, member, err := service.GetByCharacter(ctx, tc.characterID)
		if err != nil || active.ID != tc.activeGuildID || member.Title != tc.activeTitle {
			t.Fatalf("affiliation after %q = %q / %+v, err: %v", tc.title, active.ID, member, err)
		}
	}
	roster, err := service.Get(ctx, gA.ID)
	if err != nil || len(roster.Members) != 1 || roster.Members[0].CharacterID != leaderA.ID {
		t.Fatalf("roster after stale assignments = %+v, err: %v", roster.Members, err)
	}

	// 8. AddGuildPoints now awards points to Guild B
	if err := service.AddGuildPoints(ctx, applicant.ID, 30); err != nil {
		t.Fatalf("AddGuildPoints for active member failed: %v", err)
	}
	detB, _ = service.Get(ctx, gB.ID)
	if detB.Guild.Points != 30 {
		t.Fatalf("expected B points 30, got %d", detB.Guild.Points)
	}
}
