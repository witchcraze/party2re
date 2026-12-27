package database

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/id"
)

func TestGuildRepositoryLifecycle(t *testing.T) {
	db := OpenTestDB(t)

	guildRepo, err := NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	// 1. Create test characters
	leaderChar, err := CreateTestCharacter(ctx, db, "GuildLeader")
	if err != nil {
		t.Fatal(err)
	}
	RegisterCharacterCleanup(t, db, leaderChar)
	if _, err := db.ExecContext(ctx, "UPDATE characters SET money = ? WHERE id = ?", 10000, leaderChar.ID); err != nil {
		t.Fatal(err)
	}

	memberChar, err := CreateTestCharacter(ctx, db, "GuildMember")
	if err != nil {
		t.Fatal(err)
	}
	RegisterCharacterCleanup(t, db, memberChar)
	if _, err := db.ExecContext(ctx, "UPDATE characters SET money = ? WHERE id = ?", 5000, memberChar.ID); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	guildID := fmt.Sprintf("g_%016x", time.Now().UnixNano())
	guildName := fmt.Sprintf("Knights_%d", time.Now().UnixNano()%1000000)

	g := guild.Guild{
		ID:                guildID,
		Name:              guildName,
		LeaderCharacterID: leaderChar.ID,
		Points:            0,
		Notice:            "Welcome to the guild",
		Color:             guild.DefaultColor,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	creatorMember := guild.Member{
		GuildID:     guildID,
		CharacterID: leaderChar.ID,
		Role:        guild.RoleLeader,
		Title:       guild.DefaultTitleLeader,
		JoinedAt:    now,
	}

	// 2. Create Guild (fee 5000)
	createdG, createdM, updatedLeader, err := guildRepo.CreateGuild(ctx, g, creatorMember, 5000)
	if err != nil {
		t.Fatalf("CreateGuild failed: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		if _, err := db.ExecContext(cleanupCtx, "DELETE FROM guild_members WHERE guild_id = ?", createdG.ID); err != nil {
			t.Errorf("cleanup guild_members %s: %v", createdG.ID, err)
		}
		if _, err := db.ExecContext(cleanupCtx, "DELETE FROM guilds WHERE id = ?", createdG.ID); err != nil {
			t.Errorf("cleanup guild %s: %v", createdG.ID, err)
		}
	})
	if createdG.ID != guildID || createdM.Role != guild.RoleLeader || createdM.Title != guild.DefaultTitleLeader {
		t.Errorf("unexpected created guild/member: %+v, %+v", createdG, createdM)
	}
	if updatedLeader.Money != 5000 {
		t.Errorf("leader remaining money = %d, want 5000", updatedLeader.Money)
	}

	// 3. Duplicate guild name should fail
	dupGuildID := fmt.Sprintf("dup_%016x", time.Now().UnixNano())
	dupG := guild.Guild{
		ID:                dupGuildID,
		Name:              guildName,
		LeaderCharacterID: memberChar.ID,
		Points:            0,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	dupM := guild.Member{
		GuildID:     dupGuildID,
		CharacterID: memberChar.ID,
		Role:        guild.RoleLeader,
		Title:       guild.DefaultTitleLeader,
		JoinedAt:    now,
	}
	if _, _, _, err := guildRepo.CreateGuild(ctx, dupG, dupM, 5000); !errors.Is(err, guild.ErrGuildNameTaken) {
		t.Errorf("duplicate name err = %v, want %v", err, guild.ErrGuildNameTaken)
	}

	// 4. GetGuild & GetGuildByCharacter
	fetchedG, members, err := guildRepo.GetGuild(ctx, guildID)
	if err != nil {
		t.Fatalf("GetGuild failed: %v", err)
	}
	if fetchedG.Name != guildName || len(members) != 1 {
		t.Errorf("fetched guild = %+v, members len = %d", fetchedG, len(members))
	}

	charGuild, charM, err := guildRepo.GetGuildByCharacter(ctx, leaderChar.ID)
	if err != nil {
		t.Fatalf("GetGuildByCharacter failed: %v", err)
	}
	if charGuild.ID != guildID || charM.Role != guild.RoleLeader {
		t.Errorf("char guild = %+v, member = %+v", charGuild, charM)
	}

	// 5. Add Member
	newMember := guild.Member{
		GuildID:     guildID,
		CharacterID: memberChar.ID,
		Role:        guild.RoleMember,
		Title:       "",
		JoinedAt:    now,
	}
	addedM, err := guildRepo.AddMember(ctx, newMember)
	if err != nil {
		t.Fatalf("AddMember failed: %v", err)
	}
	if addedM.CharacterID != memberChar.ID || addedM.Role != guild.RoleMember {
		t.Errorf("added member = %+v", addedM)
	}

	// Adding same member again to another guild must fail (enforcing unique membership)
	anotherGuildID := fmt.Sprintf("oth_%016x", time.Now().UnixNano())
	if _, err := guildRepo.AddMember(ctx, guild.Member{
		GuildID:     anotherGuildID,
		CharacterID: memberChar.ID,
		Role:        guild.RoleMember,
		Title:       "",
		JoinedAt:    now,
	}); !errors.Is(err, guild.ErrCharacterAlreadyInGuild) {
		t.Errorf("duplicate member err = %v, want %v", err, guild.ErrCharacterAlreadyInGuild)
	}

	// 6. Assign Custom Role Title
	if err := guildRepo.AssignCustomRole(ctx, guildID, memberChar.ID, "親衛隊長"); err != nil {
		t.Fatalf("AssignCustomRole failed: %v", err)
	}
	if err := guildRepo.AssignCustomRole(ctx, guildID, memberChar.ID, "親衛隊長"); err != nil {
		t.Fatalf("repeated AssignCustomRole failed: %v", err)
	}
	_, updatedM, err := guildRepo.GetGuildByCharacter(ctx, memberChar.ID)
	if err != nil || updatedM.Title != "親衛隊長" {
		t.Errorf("updated member title = %v, err = %v", updatedM.Title, err)
	}

	// 7. Update Notice
	if err := guildRepo.UpdateNotice(ctx, guildID, "Updated Guild Notice!"); err != nil {
		t.Fatalf("UpdateNotice failed: %v", err)
	}
	// Repeating it within the same second changes no row and must still succeed (#3011).
	if err := guildRepo.UpdateNotice(ctx, guildID, "Updated Guild Notice!"); err != nil {
		t.Fatalf("repeated UpdateNotice failed: %v", err)
	}
	gNotice, _, _ := guildRepo.GetGuild(ctx, guildID)
	if gNotice.Notice != "Updated Guild Notice!" {
		t.Errorf("notice = %q, want %q", gNotice.Notice, "Updated Guild Notice!")
	}

	// 8. Add Guild Points
	if err := guildRepo.AddPoints(ctx, guildID, 500); err != nil {
		t.Fatalf("AddPoints failed: %v", err)
	}
	if err := guildRepo.AddGuildPoints(ctx, memberChar.ID, 200); err != nil {
		t.Fatalf("AddGuildPoints failed: %v", err)
	}
	gPoints, _, _ := guildRepo.GetGuild(ctx, guildID)
	if gPoints.Points != 700 {
		t.Errorf("expected points 700, got %d", gPoints.Points)
	}

	// 9. Update Color and verify uniqueness check
	testColor := fmt.Sprintf("#%06X", (time.Now().UnixNano()/1000)%0xFFFFFF)
	if err := guildRepo.UpdateColor(ctx, guildID, testColor); err != nil {
		t.Fatalf("UpdateColor failed: %v", err)
	}
	if err := guildRepo.UpdateColor(ctx, guildID, testColor); err != nil {
		t.Fatalf("repeated UpdateColor failed: %v", err)
	}
	taken, err := guildRepo.IsColorTaken(ctx, testColor, "")
	if err != nil || !taken {
		t.Fatalf("IsColorTaken expected true, got %v, err %v", taken, err)
	}
	takenExcludeSelf, err := guildRepo.IsColorTaken(ctx, testColor, guildID)
	if err != nil || takenExcludeSelf {
		t.Fatalf("IsColorTaken excluding self expected false, got %v, err %v", takenExcludeSelf, err)
	}

	// 10. Transfer Leadership
	if err := guildRepo.TransferLeadership(ctx, guildID, leaderChar.ID, memberChar.ID); err != nil {
		t.Fatalf("TransferLeadership failed: %v", err)
	}
	gAfterTransfer, membersAfterTransfer, _ := guildRepo.GetGuild(ctx, guildID)
	if gAfterTransfer.LeaderCharacterID != memberChar.ID {
		t.Errorf("leader = %q, want %q", gAfterTransfer.LeaderCharacterID, memberChar.ID)
	}
	for _, m := range membersAfterTransfer {
		if m.CharacterID == memberChar.ID && (m.Role != guild.RoleLeader || m.Title != guild.DefaultTitleLeader) {
			t.Errorf("new leader role/title = %v / %v, want leader / ギルマス", m.Role, m.Title)
		}
		if m.CharacterID == leaderChar.ID && (m.Role != guild.RoleMember || m.Title != "") {
			t.Errorf("former leader role/title = %v / %v, want member / ''", m.Role, m.Title)
		}
	}

	// 11. List Guilds (ordered by points DESC)
	guildList, err := guildRepo.ListGuilds(ctx, 0, 10)
	if err != nil {
		t.Fatalf("ListGuilds failed: %v", err)
	}
	if len(guildList) == 0 {
		t.Error("expected non-empty guild list")
	}

	// 12. Remove Member
	if err := guildRepo.RemoveMember(ctx, guildID, leaderChar.ID); err != nil {
		t.Fatalf("RemoveMember failed: %v", err)
	}
	if _, _, err := guildRepo.GetGuildByCharacter(ctx, leaderChar.ID); !errors.Is(err, guild.ErrCharacterNotInGuild) {
		t.Errorf("removed member err = %v, want %v", err, guild.ErrCharacterNotInGuild)
	}

	// 13. Disband Guild
	if err := guildRepo.DisbandGuild(ctx, guildID); err != nil {
		t.Fatalf("DisbandGuild failed: %v", err)
	}
	if _, _, err := guildRepo.GetGuild(ctx, guildID); !errors.Is(err, guild.ErrGuildNotFound) {
		t.Errorf("disbanded guild err = %v, want %v", err, guild.ErrGuildNotFound)
	}
}

func TestGuildRepository_ConcurrentPoints(t *testing.T) {
	db := OpenTestDB(t)

	ctx := context.Background()
	guildRepo, err := NewGuildRepository(db)
	if err != nil {
		t.Fatalf("failed to create guild repo: %v", err)
	}

	charRepo, err := NewCharacterRepository(db)
	if err != nil {
		t.Fatalf("failed to create character repo: %v", err)
	}

	leaderChar, err := CreateTestCharacter(ctx, db, "Points Leader")
	if err != nil {
		t.Fatalf("failed to create leader char: %v", err)
	}
	RegisterCharacterCleanup(t, db, leaderChar)

	guildID := id.New()
	g, m, _, err := guildRepo.CreateGuild(ctx, guild.Guild{
		ID:                guildID,
		Name:              fmt.Sprintf("Concurrent Points %s", guildID),
		LeaderCharacterID: leaderChar.ID,
		Points:            0,
		Notice:            "",
		Color:             guild.DefaultColor,
		CreatedAt:         time.Now().UTC(),
		UpdatedAt:         time.Now().UTC(),
	}, guild.Member{
		GuildID:     "",
		CharacterID: leaderChar.ID,
		Role:        guild.RoleLeader,
		Title:       guild.DefaultTitleLeader,
		JoinedAt:    time.Now().UTC(),
	}, 0)
	if err != nil {
		t.Fatalf("failed to create guild: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		if _, err := db.ExecContext(cleanupCtx, "DELETE FROM guild_members WHERE guild_id = ?", g.ID); err != nil {
			t.Errorf("cleanup guild_members %s: %v", g.ID, err)
		}
		if _, err := db.ExecContext(cleanupCtx, "DELETE FROM guilds WHERE id = ?", g.ID); err != nil {
			t.Errorf("cleanup guild %s: %v", g.ID, err)
		}
	})
	_ = m

	// Create 4 members, each adding 500 GP concurrently
	const numMembers = 4
	const pointsAmount = 500
	var memberIDs []string
	for i := 0; i < numMembers; i++ {
		memChar, err := CreateTestCharacter(ctx, db, fmt.Sprintf("Member %d", i+1))
		if err != nil {
			t.Fatalf("failed to create member char %d: %v", i+1, err)
		}
		RegisterCharacterCleanup(t, db, memChar)
		if err := charRepo.Update(ctx, memChar); err != nil {
			t.Fatal(err)
		}

		_, err = guildRepo.AddMember(ctx, guild.Member{
			GuildID:     g.ID,
			CharacterID: memChar.ID,
			Role:        guild.RoleMember,
			Title:       "",
			JoinedAt:    time.Now().UTC(),
		})
		if err != nil {
			t.Fatalf("failed to add member %d: %v", i+1, err)
		}
		memberIDs = append(memberIDs, memChar.ID)
	}

	var wg sync.WaitGroup
	errs := make(chan error, numMembers)
	for _, mID := range memberIDs {
		wg.Add(1)
		go func(charID string) {
			defer wg.Done()
			errs <- guildRepo.AddGuildPoints(ctx, charID, pointsAmount)
		}(mID)
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			t.Errorf("AddGuildPoints returned error: %v", err)
		}
	}

	finalGuild, _, err := guildRepo.GetGuild(ctx, g.ID)
	if err != nil {
		t.Fatalf("GetGuild failed: %v", err)
	}

	expectedPoints := int64(numMembers * pointsAmount)
	if finalGuild.Points != expectedPoints {
		t.Errorf("final guild points = %d, want %d", finalGuild.Points, expectedPoints)
	}
}

func TestGuildRepository_TransferLeadership_PendingApplicant(t *testing.T) {
	db := OpenTestDB(t)

	guildRepo, err := NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	guildName := fmt.Sprintf("SuccG_%08x", time.Now().UnixNano()%0xFFFFFFFF)
	gCreated, leaderChar, err := CreateTestGuildWithLeader(ctx, db, guildName, 10000)
	if err != nil {
		t.Fatalf("CreateTestGuildWithLeader failed: %v", err)
	}
	applicantChar, err := CreateTestCharacter(ctx, db, "PendingSuccApp")
	if err != nil {
		t.Fatal(err)
	}
	RegisterCharacterCleanup(t, db, leaderChar, applicantChar)
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		if _, err := db.ExecContext(cleanupCtx, "DELETE FROM guild_members WHERE guild_id = ?", gCreated.ID); err != nil {
			t.Errorf("cleanup guild_members %s: %v", gCreated.ID, err)
		}
		if _, err := db.ExecContext(cleanupCtx, "DELETE FROM guilds WHERE id = ?", gCreated.ID); err != nil {
			t.Errorf("cleanup guild %s: %v", gCreated.ID, err)
		}
	})
	guildID := gCreated.ID
	now := time.Now().UTC().Truncate(time.Second)

	// Add pending applicant
	_, err = guildRepo.AddMember(ctx, guild.Member{
		GuildID:     guildID,
		CharacterID: applicantChar.ID,
		Role:        guild.RoleMember,
		Title:       "参加申請中",
		IsPending:   true,
		JoinedAt:    now.Add(time.Second),
	})
	if err != nil {
		t.Fatalf("AddMember failed: %v", err)
	}

	// Transfer leadership to pending applicant
	if err := guildRepo.TransferLeadership(ctx, guildID, leaderChar.ID, applicantChar.ID); err != nil {
		t.Fatalf("TransferLeadership failed: %v", err)
	}

	gAfter, membersAfter, err := guildRepo.GetGuild(ctx, guildID)
	if err != nil {
		t.Fatalf("GetGuild failed: %v", err)
	}
	if gAfter.LeaderCharacterID != applicantChar.ID {
		t.Errorf("leader = %q, want %q", gAfter.LeaderCharacterID, applicantChar.ID)
	}

	for _, m := range membersAfter {
		if m.CharacterID == applicantChar.ID {
			if m.Role != guild.RoleLeader {
				t.Errorf("successor role = %v, want %v", m.Role, guild.RoleLeader)
			}
			if m.Title != guild.DefaultTitleLeader {
				t.Errorf("successor title = %q, want %q", m.Title, guild.DefaultTitleLeader)
			}
			if m.IsPending {
				t.Errorf("successor IsPending = true, want false")
			}
		}
		if m.CharacterID == leaderChar.ID {
			if m.Role != guild.RoleMember {
				t.Errorf("former leader role = %v, want %v", m.Role, guild.RoleMember)
			}
			if m.Title != "" {
				t.Errorf("former leader title = %q, want empty", m.Title)
			}
		}
	}
}

func TestGuildRepository_TransferLeadership_InvalidSuccessor(t *testing.T) {
	db := OpenTestDB(t)

	guildRepo, err := NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	guildName := fmt.Sprintf("InvSuccG_%08x", time.Now().UnixNano()%0xFFFFFFFF)
	gCreated, leaderChar, err := CreateTestGuildWithLeader(ctx, db, guildName, 10000)
	if err != nil {
		t.Fatalf("CreateTestGuildWithLeader failed: %v", err)
	}
	RegisterCharacterCleanup(t, db, leaderChar)
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		if _, err := db.ExecContext(cleanupCtx, "DELETE FROM guild_members WHERE guild_id = ?", gCreated.ID); err != nil {
			t.Errorf("cleanup guild_members %s: %v", gCreated.ID, err)
		}
		if _, err := db.ExecContext(cleanupCtx, "DELETE FROM guilds WHERE id = ?", gCreated.ID); err != nil {
			t.Errorf("cleanup guild %s: %v", gCreated.ID, err)
		}
	})

	// Create a real character who is NOT in the guild
	nonMemberChar, err := CreateTestCharacter(ctx, db, "NonMemberSucc")
	if err != nil {
		t.Fatal(err)
	}
	RegisterCharacterCleanup(t, db, nonMemberChar)

	// Attempt transfer to a non-member successor
	err = guildRepo.TransferLeadership(ctx, gCreated.ID, leaderChar.ID, nonMemberChar.ID)
	if !errors.Is(err, guild.ErrTargetNotMember) {
		t.Fatalf("expected ErrTargetNotMember, got %v", err)
	}

	// Verify no partial leadership change occurred
	gAfter, membersAfter, err := guildRepo.GetGuild(ctx, gCreated.ID)
	if err != nil {
		t.Fatalf("GetGuild failed: %v", err)
	}
	if gAfter.LeaderCharacterID != leaderChar.ID {
		t.Errorf("leader = %q, want %q (should remain unchanged)", gAfter.LeaderCharacterID, leaderChar.ID)
	}
	if len(membersAfter) != 1 || membersAfter[0].CharacterID != leaderChar.ID || membersAfter[0].Role != guild.RoleLeader {
		t.Errorf("leader membership modified on failed transfer: %+v", membersAfter)
	}
}

func TestGuildRepository_TransferLeadership_StaleLeader(t *testing.T) {
	db := OpenTestDB(t)

	guildRepo, err := NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	guildName := fmt.Sprintf("StaleLdrG_%08x", time.Now().UnixNano()%0xFFFFFFFF)
	gCreated, leaderChar, err := CreateTestGuildWithLeader(ctx, db, guildName, 10000)
	if err != nil {
		t.Fatalf("CreateTestGuildWithLeader failed: %v", err)
	}
	RegisterCharacterCleanup(t, db, leaderChar)
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		if _, err := db.ExecContext(cleanupCtx, "DELETE FROM guild_members WHERE guild_id = ?", gCreated.ID); err != nil {
			t.Errorf("cleanup guild_members %s: %v", gCreated.ID, err)
		}
		if _, err := db.ExecContext(cleanupCtx, "DELETE FROM guilds WHERE id = ?", gCreated.ID); err != nil {
			t.Errorf("cleanup guild %s: %v", gCreated.ID, err)
		}
	})
	memberChar, err := CreateTestCharacter(ctx, db, "MemberForStale")
	if err != nil {
		t.Fatal(err)
	}
	RegisterCharacterCleanup(t, db, memberChar)
	_, err = guildRepo.AddMember(ctx, guild.Member{
		GuildID:     gCreated.ID,
		CharacterID: memberChar.ID,
		Role:        guild.RoleMember,
		Title:       "",
		JoinedAt:    time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Attempt transfer with incorrect/stale oldLeaderID
	staleLeaderID := "stale_char_" + id.New()[:8]
	err = guildRepo.TransferLeadership(ctx, gCreated.ID, staleLeaderID, memberChar.ID)
	if !errors.Is(err, guild.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized, got %v", err)
	}

	// Verify no partial leadership change occurred
	gAfter, _, err := guildRepo.GetGuild(ctx, gCreated.ID)
	if err != nil {
		t.Fatalf("GetGuild failed: %v", err)
	}
	if gAfter.LeaderCharacterID != leaderChar.ID {
		t.Errorf("leader = %q, want %q (should remain unchanged)", gAfter.LeaderCharacterID, leaderChar.ID)
	}
}

func TestGuildRepository_GetGuildForUpdate(t *testing.T) {
	db := OpenTestDB(t)

	guildRepo, err := NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	guildName := fmt.Sprintf("LockG_%08x", time.Now().UnixNano()%0xFFFFFFFF)
	gCreated, leaderChar, err := CreateTestGuildWithLeader(ctx, db, guildName, 10000)
	if err != nil {
		t.Fatalf("CreateTestGuildWithLeader failed: %v", err)
	}
	RegisterCharacterCleanup(t, db, leaderChar)
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		if _, err := db.ExecContext(cleanupCtx, "DELETE FROM guild_members WHERE guild_id = ?", gCreated.ID); err != nil {
			t.Errorf("cleanup guild_members %s: %v", gCreated.ID, err)
		}
		if _, err := db.ExecContext(cleanupCtx, "DELETE FROM guilds WHERE id = ?", gCreated.ID); err != nil {
			t.Errorf("cleanup guild %s: %v", gCreated.ID, err)
		}
	})

	// Inside RunInTx, acquire Rank 7 lock
	err = RunInTx(ctx, db, func(txCtx context.Context) error {
		gLocked, members, err := guildRepo.GetGuildForUpdate(txCtx, gCreated.ID)
		if err != nil {
			return err
		}
		if gLocked.ID != gCreated.ID {
			t.Errorf("locked guild ID = %s, want %s", gLocked.ID, gCreated.ID)
		}
		if len(members) != 1 || members[0].CharacterID != leaderChar.ID {
			t.Errorf("unexpected members: %+v", members)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("GetGuildForUpdate in tx failed: %v", err)
	}

	// Non-existent guild returns ErrGuildNotFound
	_, _, err = guildRepo.GetGuildForUpdate(ctx, "nonexistent_guild_id")
	if !errors.Is(err, guild.ErrGuildNotFound) {
		t.Fatalf("expected ErrGuildNotFound, got %v", err)
	}
}

func TestGuildRepository_GetGuildReturnsMemberNames(t *testing.T) {
	db := OpenTestDB(t)

	guildRepo, err := NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	guildName := fmt.Sprintf("NamesG_%08x", time.Now().UnixNano()%0xFFFFFFFF)
	gCreated, leaderChar, err := CreateTestGuildWithLeader(ctx, db, guildName, 10000)
	if err != nil {
		t.Fatalf("CreateTestGuildWithLeader failed: %v", err)
	}
	activeChar, err := CreateTestCharacter(ctx, db, "ActMem")
	if err != nil {
		t.Fatal(err)
	}
	pendingChar, err := CreateTestCharacter(ctx, db, "PendMem")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := guildRepo.DisbandGuild(cleanupCtx, gCreated.ID); err != nil && !errors.Is(err, guild.ErrGuildNotFound) {
			t.Errorf("cleanup DisbandGuild %s: %v", gCreated.ID, err)
		}
		for _, c := range []struct{ id, playerID string }{
			{leaderChar.ID, leaderChar.PlayerID},
			{activeChar.ID, activeChar.PlayerID},
			{pendingChar.ID, pendingChar.PlayerID},
		} {
			if _, err := db.ExecContext(cleanupCtx, "DELETE FROM character_depots WHERE character_id = ?", c.id); err != nil {
				t.Errorf("cleanup character_depots %s: %v", c.id, err)
			}
			if _, err := db.ExecContext(cleanupCtx, "DELETE FROM characters WHERE id = ?", c.id); err != nil {
				t.Errorf("cleanup character %s: %v", c.id, err)
			}
			if c.playerID != "" {
				if _, err := db.ExecContext(cleanupCtx, "DELETE FROM players WHERE id = ?", c.playerID); err != nil {
					t.Errorf("cleanup player %s: %v", c.playerID, err)
				}
			}
		}
	})

	base := gCreated.CreatedAt.Add(time.Second)
	if _, err := guildRepo.AddMember(ctx, guild.Member{
		GuildID: gCreated.ID, CharacterID: activeChar.ID, Role: guild.RoleMember, Title: "副長", JoinedAt: base,
	}); err != nil {
		t.Fatalf("AddMember active: %v", err)
	}
	if _, err := guildRepo.AddMember(ctx, guild.Member{
		GuildID: gCreated.ID, CharacterID: pendingChar.ID, Role: guild.RoleMember, IsPending: true, JoinedAt: base.Add(time.Second),
	}); err != nil {
		t.Fatalf("AddMember pending: %v", err)
	}

	_, members, err := guildRepo.GetGuild(ctx, gCreated.ID)
	if err != nil {
		t.Fatalf("GetGuild failed: %v", err)
	}
	if len(members) != 3 {
		t.Fatalf("len(members) = %d, want 3: %+v", len(members), members)
	}
	want := []struct {
		id, name string
		pending  bool
	}{
		{leaderChar.ID, leaderChar.Name, false},
		{activeChar.ID, activeChar.Name, false},
		{pendingChar.ID, pendingChar.Name, true},
	}
	for i, w := range want {
		if members[i].CharacterID != w.id || members[i].CharacterName != w.name || members[i].IsPending != w.pending {
			t.Errorf("member[%d] = %+v, want id=%s name=%q pending=%v", i, members[i], w.id, w.name, w.pending)
		}
	}
}

func TestGuildNameExactCollation(t *testing.T) {
	for _, tc := range []struct {
		name     string
		existing string
		distinct string
	}{
		{"ascii_case", "ABC", "abc"},
		{"kana_and_voicing", "ぱん屋", "ハン屋"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := CreateTestDatabase(t, "players", "characters", "character_depots", "guilds", "guild_members")
			ctx := t.Context()

			guildRepo, err := NewGuildRepository(db)
			if err != nil {
				t.Fatal(err)
			}

			char1, err := CreateTestCharacterWithFunds(ctx, db, "Leader1", 10000)
			if err != nil {
				t.Fatal(err)
			}
			char2, err := CreateTestCharacterWithFunds(ctx, db, "Leader2", 10000)
			if err != nil {
				t.Fatal(err)
			}
			char3, err := CreateTestCharacterWithFunds(ctx, db, "Leader3", 10000)
			if err != nil {
				t.Fatal(err)
			}

			now := time.Now().UTC()
			makeGuild := func(name, leaderID string) (guild.Guild, guild.Member) {
				gid := id.New()
				return guild.Guild{
					ID:                gid,
					Name:              name,
					LeaderCharacterID: leaderID,
					Color:             guild.DefaultColor,
					CreatedAt:         now,
					UpdatedAt:         now,
				}, guild.Member{
					GuildID:     gid,
					CharacterID: leaderID,
					Role:        guild.RoleLeader,
					Title:       guild.DefaultTitleLeader,
					JoinedAt:    now,
				}
			}

			g1, m1 := makeGuild(tc.existing, char1.ID)
			if _, _, _, err := guildRepo.CreateGuild(ctx, g1, m1, 5000); err != nil {
				t.Fatalf("CreateGuild(%q) failed: %v", tc.existing, err)
			}

			g2, m2 := makeGuild(tc.distinct, char2.ID)
			if _, _, _, err := guildRepo.CreateGuild(ctx, g2, m2, 5000); err != nil {
				t.Fatalf("CreateGuild(%q) failed while %q exists: %v", tc.distinct, tc.existing, err)
			}

			gDup, mDup := makeGuild(tc.existing, char3.ID)
			if _, _, _, err := guildRepo.CreateGuild(ctx, gDup, mDup, 5000); !errors.Is(err, guild.ErrGuildNameTaken) {
				t.Fatalf("CreateGuild(%q) duplicate = %v, want ErrGuildNameTaken", tc.existing, err)
			}
		})
	}
}

func TestGuildNameAndContestTitleCollationMigration(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "migrations", "188_guild_name_contest_title_exact_collation.sql"))
	if err != nil {
		t.Fatal(err)
	}

	db := CreateTestDatabase(t)
	ctx := t.Context()
	for _, query := range []string{
		"CREATE TABLE schema_migrations (version VARCHAR(255) PRIMARY KEY)",
		"CREATE TABLE guilds (id CHAR(32) NOT NULL PRIMARY KEY, name VARCHAR(64) NOT NULL UNIQUE, leader_character_id CHAR(32) NOT NULL, notice TEXT NOT NULL) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci",
		"INSERT INTO guilds (id, name, leader_character_id, notice) VALUES ('g01', 'ぱん屋', 'c01', ''), ('g02', 'ABC', 'c02', '')",
		"CREATE TABLE contest_entries (id CHAR(32) NOT NULL PRIMARY KEY, round INT NOT NULL, character_id CHAR(32) NOT NULL, character_name VARCHAR(64) NOT NULL, title VARCHAR(128) NOT NULL, photo_id CHAR(32) NOT NULL, UNIQUE KEY uq_contest_entries_round_char (round, character_id), UNIQUE KEY uq_contest_entries_round_title (round, title)) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci",
		"INSERT INTO contest_entries (id, round, character_id, character_name, title, photo_id) VALUES ('e01', 1, 'c01', 'A', 'ぱん屋', 'p01'), ('e02', 1, 'c02', 'B', 'ABC', 'p02')",
	} {
		if _, err := db.ExecContext(ctx, query); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}

	for range 2 {
		for _, stmt := range strings.Split(string(source), ";") {
			if query := strings.TrimSpace(stmt); query != "" {
				if _, err := db.ExecContext(ctx, query); err != nil {
					t.Fatalf("apply migration 188: %v", err)
				}
			}
		}
	}

	for _, wantCol := range []struct {
		table   string
		column  string
		colType string
	}{
		{"guilds", "name", "varchar(64)"},
		{"contest_entries", "title", "varchar(128)"},
	} {
		var colType, charset, collation, nullable string
		if err := db.QueryRowContext(ctx, `
			SELECT COLUMN_TYPE, CHARACTER_SET_NAME, COLLATION_NAME, IS_NULLABLE
			FROM information_schema.COLUMNS
			WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = ?
		`, wantCol.table, wantCol.column).Scan(&colType, &charset, &collation, &nullable); err != nil {
			t.Fatalf("inspect %s.%s: %v", wantCol.table, wantCol.column, err)
		}
		if colType != wantCol.colType || charset != "utf8mb4" || collation != "utf8mb4_nopad_bin" || nullable != "NO" {
			t.Fatalf("%s.%s = (%s, %s, %s, nullable=%s), want (%s, utf8mb4, utf8mb4_nopad_bin, nullable=NO)",
				wantCol.table, wantCol.column, colType, charset, collation, nullable, wantCol.colType)
		}
	}

	var guildUniqueCount int
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM information_schema.STATISTICS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'guilds' AND COLUMN_NAME = 'name' AND NON_UNIQUE = 0
	`).Scan(&guildUniqueCount); err != nil || guildUniqueCount != 1 {
		t.Fatalf("guilds.name unique index count = %d, %v; want 1", guildUniqueCount, err)
	}

	var contestUniqueCols int
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM information_schema.STATISTICS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'contest_entries' AND INDEX_NAME = 'uq_contest_entries_round_title' AND NON_UNIQUE = 0
	`).Scan(&contestUniqueCols); err != nil || contestUniqueCols != 2 {
		t.Fatalf("uq_contest_entries_round_title unique column count = %d, %v; want 2", contestUniqueCols, err)
	}

	for id, want := range map[string]string{"g01": "ぱん屋", "g02": "ABC"} {
		var got string
		if err := db.QueryRowContext(ctx, `SELECT name FROM guilds WHERE id = ?`, id).Scan(&got); err != nil || got != want {
			t.Fatalf("guild %s name = %q, %v; want %q", id, got, err, want)
		}
	}
	for id, want := range map[string]string{"e01": "ぱん屋", "e02": "ABC"} {
		var got string
		if err := db.QueryRowContext(ctx, `SELECT title FROM contest_entries WHERE id = ?`, id).Scan(&got); err != nil || got != want {
			t.Fatalf("contest_entry %s title = %q, %v; want %q", id, got, err, want)
		}
	}

	var applied int
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM schema_migrations WHERE version = '188_guild_name_contest_title_exact_collation'
	`).Scan(&applied); err != nil || applied != 1 {
		t.Fatalf("schema_migrations count = %d, %v; want 1", applied, err)
	}
}
