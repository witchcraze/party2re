package database

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/id"
)

func TestGuildRepository_ApplicationsAndApprovals(t *testing.T) {
	db := OpenTestDB(t)

	guildRepo, err := NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	leaderChar, err := CreateTestCharacter(ctx, db, "LeaderApp")
	if err != nil {
		t.Fatal(err)
	}
	RegisterCharacterCleanup(t, db, leaderChar)
	if _, err := db.ExecContext(ctx, "UPDATE characters SET money = 10000 WHERE id = ?", leaderChar.ID); err != nil {
		t.Fatal(err)
	}

	appChar1, err := CreateTestCharacter(ctx, db, "Applicant1")
	if err != nil {
		t.Fatal(err)
	}
	RegisterCharacterCleanup(t, db, appChar1)

	appChar2, err := CreateTestCharacter(ctx, db, "Applicant2")
	if err != nil {
		t.Fatal(err)
	}
	RegisterCharacterCleanup(t, db, appChar2)

	guildID := id.New()
	g, _, _, err := guildRepo.CreateGuild(ctx, guild.Guild{
		ID:                guildID,
		Name:              fmt.Sprintf("AppGuild_%s", guildID[:8]),
		LeaderCharacterID: leaderChar.ID,
		Points:            0,
		Notice:            "Test Notice",
		Color:             guild.DefaultColor,
		CreatedAt:         time.Now().UTC(),
		UpdatedAt:         time.Now().UTC(),
	}, guild.Member{
		GuildID:     guildID,
		CharacterID: leaderChar.ID,
		Role:        guild.RoleLeader,
		Title:       guild.DefaultTitleLeader,
		JoinedAt:    time.Now().UTC(),
	}, 0)
	if err != nil {
		t.Fatalf("CreateGuild failed: %v", err)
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

	// 1. Applicant 1 applies
	_, err = guildRepo.AddMember(ctx, guild.Member{
		GuildID:     g.ID,
		CharacterID: appChar1.ID,
		Role:        guild.RoleMember,
		Title:       guild.DefaultTitlePending,
		IsPending:   true,
		JoinedAt:    time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("AddMember (applicant 1) failed: %v", err)
	}

	findMember := func(members []guild.Member, charID string) *guild.Member {
		for i := range members {
			if members[i].CharacterID == charID {
				return &members[i]
			}
		}
		return nil
	}

	// Verify applicant 1 is pending
	_, members, err := guildRepo.GetGuild(ctx, g.ID)
	if err != nil {
		t.Fatalf("GetGuild failed: %v", err)
	}
	if len(members) != 2 {
		t.Fatalf("expected 2 members, got %d", len(members))
	}
	m1 := findMember(members, appChar1.ID)
	if m1 == nil || !m1.IsPending || m1.Title != guild.DefaultTitlePending {
		t.Errorf("expected applicant 1 to be pending with %q, got %+v",
			guild.DefaultTitlePending, m1)
	}

	// 2. Leader approves Applicant 1 with role title
	err = guildRepo.ApproveMember(ctx, g.ID, appChar1.ID, "親衛隊長")
	if err != nil {
		t.Fatalf("ApproveMember failed: %v", err)
	}

	// Verify Applicant 1 is now active
	_, members, err = guildRepo.GetGuild(ctx, g.ID)
	if err != nil {
		t.Fatalf("GetGuild failed: %v", err)
	}
	m1 = findMember(members, appChar1.ID)
	if m1 == nil || m1.IsPending || m1.Title != "親衛隊長" {
		t.Errorf("expected applicant 1 to be approved with %q, got %+v",
			"親衛隊長", m1)
	}

	// Re-approving active member should fail with ErrMemberNotPending
	err = guildRepo.ApproveMember(ctx, g.ID, appChar1.ID, "副隊長")
	if !errors.Is(err, guild.ErrMemberNotPending) {
		t.Errorf("expected ErrMemberNotPending on already approved member, got %v", err)
	}

	// 3. Applicant 2 applies and is rejected (removed)
	_, err = guildRepo.AddMember(ctx, guild.Member{
		GuildID:     g.ID,
		CharacterID: appChar2.ID,
		Role:        guild.RoleMember,
		Title:       guild.DefaultTitlePending,
		IsPending:   true,
		JoinedAt:    time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("AddMember (applicant 2) failed: %v", err)
	}

	err = guildRepo.RemoveMember(ctx, g.ID, appChar2.ID)
	if err != nil {
		t.Fatalf("RemoveMember (reject) failed: %v", err)
	}

	// Verify applicant 2 is no longer in guild
	_, _, err = guildRepo.GetGuildByCharacter(ctx, appChar2.ID)
	if !errors.Is(err, guild.ErrCharacterNotInGuild) {
		t.Errorf("expected ErrCharacterNotInGuild after rejection, got %v", err)
	}
}

func TestGuildRepository_CustomizationMarkAndWallpaper(t *testing.T) {
	db := OpenTestDB(t)

	guildRepo, err := NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	leaderChar, err := CreateTestCharacter(ctx, db, "LeaderCust")
	if err != nil {
		t.Fatal(err)
	}
	RegisterCharacterCleanup(t, db, leaderChar)
	if _, err := db.ExecContext(ctx, "UPDATE characters SET money = 10000 WHERE id = ?", leaderChar.ID); err != nil {
		t.Fatal(err)
	}

	guildID := id.New()
	g, _, _, err := guildRepo.CreateGuild(ctx, guild.Guild{
		ID:                guildID,
		Name:              fmt.Sprintf("CustGuild_%s", guildID[:8]),
		LeaderCharacterID: leaderChar.ID,
		Points:            0,
		Notice:            "",
		Color:             guild.DefaultColor,
		CreatedAt:         time.Now().UTC(),
		UpdatedAt:         time.Now().UTC(),
	}, guild.Member{
		GuildID:     guildID,
		CharacterID: leaderChar.ID,
		Role:        guild.RoleLeader,
		Title:       guild.DefaultTitleLeader,
		JoinedAt:    time.Now().UTC(),
	}, 0)
	if err != nil {
		t.Fatalf("CreateGuild failed: %v", err)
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

	// 1. Update Mark (3,000G fee)
	updatedChar, err := guildRepo.UpdateMark(ctx, g.ID, "mark_042", 3000, leaderChar.ID)
	if err != nil {
		t.Fatalf("UpdateMark failed: %v", err)
	}
	if updatedChar.Money != 7000 {
		t.Errorf("expected leader money 7000, got %d", updatedChar.Money)
	}

	fetchedGuild, _, err := guildRepo.GetGuild(ctx, g.ID)
	if err != nil {
		t.Fatalf("GetGuild failed: %v", err)
	}
	if fetchedGuild.Mark != "mark_042" {
		t.Errorf("expected guild mark %q, got %q", "mark_042", fetchedGuild.Mark)
	}

	// 2. Update Wallpaper (6,000G fee)
	updatedChar, err = guildRepo.UpdateWallpaper(ctx, g.ID, "bg_stage0", 6000, leaderChar.ID)
	if err != nil {
		t.Fatalf("UpdateWallpaper failed: %v", err)
	}
	if updatedChar.Money != 1000 {
		t.Errorf("expected leader money 1000, got %d", updatedChar.Money)
	}

	fetchedGuild, _, err = guildRepo.GetGuild(ctx, g.ID)
	if err != nil {
		t.Fatalf("GetGuild failed: %v", err)
	}
	if fetchedGuild.Bgimg != "bg_stage0" {
		t.Errorf("expected guild bgimg %q, got %q", "bg_stage0", fetchedGuild.Bgimg)
	}

	// 3. Insufficient funds test
	_, err = guildRepo.UpdateMark(ctx, g.ID, "mark_099", 3000, leaderChar.ID)
	if !errors.Is(err, guild.ErrInsufficientFunds) {
		t.Errorf("expected ErrInsufficientFunds, got %v", err)
	}
}

func TestGuildRepository_InactivityScanAndDisband(t *testing.T) {
	db := CreateTestDatabase(t, "players", "characters", "character_depots", "guilds", "guild_members")

	guildRepo, err := NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	leaderChar, err := CreateTestCharacter(ctx, db, "LeaderInactive")
	if err != nil {
		t.Fatal(err)
	}

	guildID := id.New()
	g, _, _, err := guildRepo.CreateGuild(ctx, guild.Guild{
		ID:                guildID,
		Name:              fmt.Sprintf("InactiveGuild_%s", guildID[:8]),
		LeaderCharacterID: leaderChar.ID,
		Points:            0,
		Notice:            "",
		Color:             guild.DefaultColor,
		CreatedAt:         time.Now().UTC(),
		UpdatedAt:         time.Now().UTC(),
	}, guild.Member{
		GuildID:     guildID,
		CharacterID: leaderChar.ID,
		Role:        guild.RoleLeader,
		Title:       guild.DefaultTitleLeader,
		JoinedAt:    time.Now().UTC(),
	}, 0)
	if err != nil {
		t.Fatalf("CreateGuild failed: %v", err)
	}

	// Manually set last_active_at to 25 days ago
	oldTime := time.Now().UTC().Add(-25 * 24 * time.Hour)
	_, err = db.ExecContext(ctx, "UPDATE guilds SET last_active_at = ? WHERE id = ?", oldTime, g.ID)
	if err != nil {
		t.Fatalf("failed to update last_active_at: %v", err)
	}

	// Scan with cutoff 20 days ago -> should find our guild
	cutoff := time.Now().UTC().Add(-20 * 24 * time.Hour)
	inactive, err := guildRepo.ListInactiveGuilds(ctx, cutoff, 100)
	if err != nil {
		t.Fatalf("ListInactiveGuilds failed: %v", err)
	}
	found := false
	for _, in := range inactive {
		if in.ID == g.ID {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected guild %s to be listed as inactive", g.ID)
	}

	// TouchActive updates last_active_at to now
	err = guildRepo.TouchActive(ctx, g.ID)
	if err != nil {
		t.Fatalf("TouchActive failed: %v", err)
	}

	// Now scan again -> should not find our guild
	inactive, err = guildRepo.ListInactiveGuilds(ctx, cutoff, 100)
	if err != nil {
		t.Fatalf("ListInactiveGuilds after touch failed: %v", err)
	}
	for _, in := range inactive {
		if in.ID == g.ID {
			t.Errorf("guild %s should no longer be inactive after TouchActive", g.ID)
		}
	}

	// DisbandGuild cleans up
	err = guildRepo.DisbandGuild(ctx, g.ID)
	if err != nil {
		t.Fatalf("DisbandGuild failed: %v", err)
	}

	_, _, err = guildRepo.GetGuild(ctx, g.ID)
	if !errors.Is(err, guild.ErrGuildNotFound) {
		t.Errorf("expected ErrGuildNotFound after DisbandGuild, got %v", err)
	}
}

func TestGuildRepository_CreateGuild_DefaultsZeroTimestamps(t *testing.T) {
	db := CreateTestDatabase(t, "players", "characters", "character_depots", "guilds", "guild_members")

	guildRepo, err := NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	leader1, err := CreateTestCharacter(ctx, db, "ZeroTSL1")
	if err != nil {
		t.Fatal(err)
	}
	leader2, err := CreateTestCharacter(ctx, db, "ZeroTSL2")
	if err != nil {
		t.Fatal(err)
	}
	member2, err := CreateTestCharacter(ctx, db, "ZeroTSM2")
	if err != nil {
		t.Fatal(err)
	}

	before := time.Now().UTC().Truncate(time.Second)
	g1ID := id.New()
	g1, m1, _, err := guildRepo.CreateGuild(ctx, guild.Guild{
		ID:                g1ID,
		Name:              fmt.Sprintf("ZeroTS1_%s", g1ID[:8]),
		LeaderCharacterID: leader1.ID,
	}, guild.Member{
		GuildID:     g1ID,
		CharacterID: leader1.ID,
		Role:        guild.RoleLeader,
	}, 0)
	if err != nil {
		t.Fatalf("CreateGuild (zero timestamps) failed: %v", err)
	}
	if g1.CreatedAt.IsZero() || g1.UpdatedAt.IsZero() || g1.LastActiveAt.IsZero() || m1.JoinedAt.IsZero() {
		t.Fatalf("expected CreateGuild to populate non-zero timestamps, got guild=%+v member=%+v", g1, m1)
	}

	persisted1, members1, err := guildRepo.GetGuild(ctx, g1.ID)
	if err != nil {
		t.Fatalf("GetGuild failed: %v", err)
	}
	if persisted1.CreatedAt.Before(before) || persisted1.UpdatedAt.Before(before) || persisted1.LastActiveAt.Before(before) {
		t.Errorf("expected persisted timestamps >= %v, got created=%v updated=%v lastActive=%v",
			before, persisted1.CreatedAt, persisted1.UpdatedAt, persisted1.LastActiveAt)
	}
	if len(members1) != 1 || members1[0].JoinedAt.Before(before) {
		t.Errorf("expected persisted member joined_at >= %v, got %+v", before, members1)
	}

	// Explicit CreatedAt with zero LastActiveAt/UpdatedAt/JoinedAt falls back to CreatedAt.
	explicitCreatedAt := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	g2ID := id.New()
	g2, m2, _, err := guildRepo.CreateGuild(ctx, guild.Guild{
		ID:                g2ID,
		Name:              fmt.Sprintf("ZeroTS2_%s", g2ID[:8]),
		LeaderCharacterID: leader2.ID,
		CreatedAt:         explicitCreatedAt,
	}, guild.Member{
		GuildID:     g2ID,
		CharacterID: leader2.ID,
		Role:        guild.RoleLeader,
	}, 0)
	if err != nil {
		t.Fatalf("CreateGuild (explicit CreatedAt) failed: %v", err)
	}
	if !g2.UpdatedAt.Equal(explicitCreatedAt) || !g2.LastActiveAt.Equal(explicitCreatedAt) || !m2.JoinedAt.Equal(explicitCreatedAt) {
		t.Errorf("expected fallback to CreatedAt %v, got updated=%v lastActive=%v joined=%v",
			explicitCreatedAt, g2.UpdatedAt, g2.LastActiveAt, m2.JoinedAt)
	}

	added, err := guildRepo.AddMember(ctx, guild.Member{
		GuildID:     g2.ID,
		CharacterID: member2.ID,
		Role:        guild.RoleMember,
	})
	if err != nil {
		t.Fatalf("AddMember (zero JoinedAt) failed: %v", err)
	}
	if added.JoinedAt.IsZero() {
		t.Errorf("expected AddMember to populate non-zero JoinedAt")
	}
	_, members2, err := guildRepo.GetGuild(ctx, g2.ID)
	if err != nil {
		t.Fatalf("GetGuild 2 failed: %v", err)
	}
	for _, m := range members2 {
		if m.CharacterID == member2.ID && m.JoinedAt.Before(before) {
			t.Errorf("expected persisted added member joined_at >= %v, got %v", before, m.JoinedAt)
		}
	}
}

func TestGuildRepository_MultiplePendingApplicationsAndAffiliation(t *testing.T) {
	db := OpenTestDB(t)

	guildRepo, err := NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	// 1. Setup two guilds
	leader1, err := CreateTestCharacter(ctx, db, "L1_MultiApp")
	if err != nil {
		t.Fatal(err)
	}
	RegisterCharacterCleanup(t, db, leader1)
	leader2, err := CreateTestCharacter(ctx, db, "L2_MultiApp")
	if err != nil {
		t.Fatal(err)
	}
	RegisterCharacterCleanup(t, db, leader2)
	applicant, err := CreateTestCharacter(ctx, db, "Applicant_Multi")
	if err != nil {
		t.Fatal(err)
	}
	RegisterCharacterCleanup(t, db, applicant)

	g1ID := id.New()
	g1, _, _, err := guildRepo.CreateGuild(ctx, guild.Guild{
		ID:                g1ID,
		Name:              fmt.Sprintf("G1_%s", g1ID[:8]),
		LeaderCharacterID: leader1.ID,
		Points:            0,
		Notice:            "Guild 1",
		Color:             "#111111",
		CreatedAt:         time.Now().UTC(),
		UpdatedAt:         time.Now().UTC(),
	}, guild.Member{
		GuildID:     g1ID,
		CharacterID: leader1.ID,
		Role:        guild.RoleLeader,
		Title:       guild.DefaultTitleLeader,
		JoinedAt:    time.Now().UTC(),
	}, 0)
	if err != nil {
		t.Fatalf("CreateGuild 1 failed: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		if _, err := db.ExecContext(cleanupCtx, "DELETE FROM guild_members WHERE guild_id = ?", g1.ID); err != nil {
			t.Errorf("cleanup guild_members %s: %v", g1.ID, err)
		}
		if _, err := db.ExecContext(cleanupCtx, "DELETE FROM guilds WHERE id = ?", g1.ID); err != nil {
			t.Errorf("cleanup guild %s: %v", g1.ID, err)
		}
	})

	g2ID := id.New()
	g2, _, _, err := guildRepo.CreateGuild(ctx, guild.Guild{
		ID:                g2ID,
		Name:              fmt.Sprintf("G2_%s", g2ID[:8]),
		LeaderCharacterID: leader2.ID,
		Points:            0,
		Notice:            "Guild 2",
		Color:             "#222222",
		CreatedAt:         time.Now().UTC(),
		UpdatedAt:         time.Now().UTC(),
	}, guild.Member{
		GuildID:     g2ID,
		CharacterID: leader2.ID,
		Role:        guild.RoleLeader,
		Title:       guild.DefaultTitleLeader,
		JoinedAt:    time.Now().UTC(),
	}, 0)
	if err != nil {
		t.Fatalf("CreateGuild 2 failed: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		if _, err := db.ExecContext(cleanupCtx, "DELETE FROM guild_members WHERE guild_id = ?", g2.ID); err != nil {
			t.Errorf("cleanup guild_members %s: %v", g2.ID, err)
		}
		if _, err := db.ExecContext(cleanupCtx, "DELETE FROM guilds WHERE id = ?", g2.ID); err != nil {
			t.Errorf("cleanup guild %s: %v", g2.ID, err)
		}
	})

	// 2. Applicant can apply to Guild 1 and Guild 2
	_, err = guildRepo.AddMember(ctx, guild.Member{
		GuildID:     g1.ID,
		CharacterID: applicant.ID,
		Role:        guild.RoleMember,
		Title:       guild.DefaultTitlePending,
		IsPending:   true,
		JoinedAt:    time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("applying to G1 failed: %v", err)
	}

	_, err = guildRepo.AddMember(ctx, guild.Member{
		GuildID:     g2.ID,
		CharacterID: applicant.ID,
		Role:        guild.RoleMember,
		Title:       guild.DefaultTitlePending,
		IsPending:   true,
		JoinedAt:    time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("applying to G2 failed: %v", err)
	}

	// Duplicate application to Guild 1 fails with ErrApplicationAlreadyPending
	_, err = guildRepo.AddMember(ctx, guild.Member{
		GuildID:     g1.ID,
		CharacterID: applicant.ID,
		Role:        guild.RoleMember,
		Title:       guild.DefaultTitlePending,
		IsPending:   true,
		JoinedAt:    time.Now().UTC(),
	})
	if !errors.Is(err, guild.ErrApplicationAlreadyPending) {
		t.Fatalf("duplicate application to G1 expected ErrApplicationAlreadyPending, got: %v", err)
	}

	// 3. GetGuildByCharacter returns ErrCharacterNotInGuild for pending applicant
	_, _, err = guildRepo.GetGuildByCharacter(ctx, applicant.ID)
	if !errors.Is(err, guild.ErrCharacterNotInGuild) {
		t.Fatalf("expected ErrCharacterNotInGuild for pending applicant, got: %v", err)
	}

	// 4. AddGuildPoints for pending applicant does not grant points to unapproved guilds
	if err := guildRepo.AddGuildPoints(ctx, applicant.ID, 100); err != nil {
		t.Fatalf("AddGuildPoints returned error: %v", err)
	}
	fetchedG1, _, err := guildRepo.GetGuild(ctx, g1.ID)
	if err != nil || fetchedG1.Points != 0 {
		t.Fatalf("expected G1 points 0, got %d (err: %v)", fetchedG1.Points, err)
	}
	fetchedG2, _, err := guildRepo.GetGuild(ctx, g2.ID)
	if err != nil || fetchedG2.Points != 0 {
		t.Fatalf("expected G2 points 0, got %d (err: %v)", fetchedG2.Points, err)
	}

	// 5. Leader 2 approves applicant into Guild 2
	err = guildRepo.ApproveMember(ctx, g2.ID, applicant.ID, "副隊長")
	if err != nil {
		t.Fatalf("ApproveMember in G2 failed: %v", err)
	}

	// Applicant is now active member of G2
	activeG, activeM, err := guildRepo.GetGuildByCharacter(ctx, applicant.ID)
	if err != nil || activeG.ID != g2.ID || activeM.IsPending {
		t.Fatalf("expected active membership in G2, got guild: %+v, member: %+v, err: %v", activeG, activeM, err)
	}

	// 6. AddGuildPoints now awards points to G2
	if err := guildRepo.AddGuildPoints(ctx, applicant.ID, 50); err != nil {
		t.Fatalf("AddGuildPoints for active member failed: %v", err)
	}
	fetchedG2, _, _ = guildRepo.GetGuild(ctx, g2.ID)
	if fetchedG2.Points != 50 {
		t.Fatalf("expected G2 points 50, got %d", fetchedG2.Points)
	}
}

func TestGuildRepository_LockCharacterForUpdate(t *testing.T) {
	db := OpenTestDB(t)

	guildRepo, err := NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	// 1. Non-existent character returns ErrCharacterNotFound
	err = guildRepo.LockCharacterForUpdate(ctx, "nonexistent-char-id")
	if !errors.Is(err, guild.ErrCharacterNotFound) {
		t.Fatalf("expected ErrCharacterNotFound, got %v", err)
	}

	// 2. Existing character locks successfully
	char, err := CreateTestCharacter(ctx, db, "LockChar_"+id.New()[:8])
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if chars, err := NewCharacterRepository(db); err != nil {
			t.Errorf("cleanup NewCharacterRepository: %v", err)
		} else if err := chars.Delete(ctx, char.ID); err != nil {
			t.Errorf("cleanup delete character %s: %v", char.ID, err)
		}
		if players, err := NewPlayerRepository(db); err != nil {
			t.Errorf("cleanup NewPlayerRepository: %v", err)
		} else if err := players.Delete(ctx, char.PlayerID); err != nil {
			t.Errorf("cleanup delete player %s: %v", char.PlayerID, err)
		}
	}()

	err = RunInTx(ctx, db, func(txCtx context.Context) error {
		return guildRepo.LockCharacterForUpdate(txCtx, char.ID)
	})
	if err != nil {
		t.Fatalf("LockCharacterForUpdate in tx failed: %v", err)
	}
}
