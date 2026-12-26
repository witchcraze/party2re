package database_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/witchcraze/party2re/internal/contest"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/id"
)

func TestContestRepository_Database(t *testing.T) {
	if os.Getenv("PARTY2_DB_DSN") == "" {
		t.Skip("PARTY2_DB_DSN is not set")
	}

	db := database.OpenTestDB(t)

	ctx := context.Background()

	char, err := database.CreateTestCharacter(ctx, db, "ContestChar")
	if err != nil {
		t.Fatal(err)
	}

	voter, err := database.CreateTestCharacter(ctx, db, "ContestVoter")
	if err != nil {
		t.Fatal(err)
	}

	repo, err := database.NewContestRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Truncate(time.Second)

	// 1. Photo CRUD
	photoID := id.New()
	capture := contest.ScreenshotCapture{
		Title: "Mountain Stage 3",
		Members: []contest.ScreenshotMember{
			{Kind: "character", Name: char.Name, Color: "#FFFFFF", IconURL: "https://example.com/icon.png", AuraEffect: 2},
		},
		Logs: []contest.ScreenshotLogEntry{
			{OccurredAt: now, SpeakerKind: "character", Name: char.Name, Color: "#FFFFFF", Text: "A lovely vista"},
		},
	}
	photo := contest.Photo{
		ID:          photoID,
		CharacterID: char.ID,
		Capture:     capture,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	if err := repo.SavePhoto(ctx, photo); err != nil {
		t.Fatalf("SavePhoto failed: %v", err)
	}

	foundPhoto, err := repo.FindPhotoByID(ctx, photoID)
	if err != nil {
		t.Fatalf("FindPhotoByID failed: %v", err)
	}
	if foundPhoto.Capture.Title != capture.Title || foundPhoto.CharacterID != char.ID || len(foundPhoto.Capture.Members) != 1 || len(foundPhoto.Capture.Logs) != 1 {
		t.Errorf("unexpected foundPhoto: %+v", foundPhoto)
	}

	foundPhotoForUpdate, err := repo.FindPhotoByIDForUpdate(ctx, photoID)
	if err != nil {
		t.Fatalf("FindPhotoByIDForUpdate failed: %v", err)
	}
	if foundPhotoForUpdate.Capture.Title != capture.Title {
		t.Errorf("unexpected foundPhotoForUpdate: %+v", foundPhotoForUpdate)
	}

	// 1b. Public Screenshot Feed
	if err := repo.AppendScreenshotFeed(ctx, contest.ScreenshotFeedEntry{
		ID:        id.New(),
		Capture:   capture,
		CreatedAt: now,
	}, contest.MaxScreenshotFeedEntries); err != nil {
		t.Fatalf("AppendScreenshotFeed failed: %v", err)
	}
	feed, feedTotal, err := repo.ListScreenshotFeed(ctx, 10, 0)
	if err != nil || feedTotal < 1 || len(feed) == 0 || feed[0].Capture.Title != capture.Title {
		t.Fatalf("ListScreenshotFeed failed: err=%v total=%d len=%d feed=%+v", err, feedTotal, len(feed), feed)
	}

	photos, err := repo.ListPhotosByCharacterID(ctx, char.ID)
	if err != nil || len(photos) == 0 {
		t.Fatalf("ListPhotosByCharacterID failed: %v", err)
	}

	count, err := repo.CountPhotosByCharacterID(ctx, char.ID)
	if err != nil || count != len(photos) {
		t.Fatalf("CountPhotosByCharacterID failed: count=%d, expected=%d", count, len(photos))
	}

	// 2. Contest Rounds
	roundNum := int(now.Unix()%100000) + 10000
	round := contest.ContestRound{
		Round:     roundNum,
		Status:    contest.StatusPreparing,
		StartTime: now,
		EndTime:   now.Add(10 * 24 * time.Hour),
		CreatedAt: now,
		UpdatedAt: now,
	}

	if err := repo.SaveRound(ctx, round); err != nil {
		t.Fatalf("SaveRound failed: %v", err)
	}

	foundRound, err := repo.GetRoundByNumber(ctx, roundNum)
	if err != nil {
		t.Fatalf("GetRoundByNumber failed: %v", err)
	}
	if foundRound.Status != contest.StatusPreparing {
		t.Errorf("expected status preparing, got %s", foundRound.Status)
	}

	foundRoundForUpdate, err := repo.GetRoundByNumberForUpdate(ctx, roundNum)
	if err != nil {
		t.Fatalf("GetRoundByNumberForUpdate failed: %v", err)
	}
	if foundRoundForUpdate.Round != roundNum {
		t.Errorf("expected round %d, got %d", roundNum, foundRoundForUpdate.Round)
	}

	// 3. Contest Entry
	entryID := id.New()
	entry := contest.ContestEntry{
		ID:            entryID,
		Round:         roundNum,
		CharacterID:   char.ID,
		CharacterName: char.Name,
		GuildID:       "guild-db-test",
		GuildName:     "DBTestGuild",
		Title:         "Epic Sunrise Over Peaks",
		PhotoID:       photoID,
		Capture:       photo.Capture,
		Votes:         0,
		CreatedAt:     now,
		UpdatedAt:     now,
	}

	if err := repo.SaveEntry(ctx, entry); err != nil {
		t.Fatalf("SaveEntry failed: %v", err)
	}

	foundEntry, err := repo.FindEntryByID(ctx, entryID)
	if err != nil {
		t.Fatalf("FindEntryByID failed: %v", err)
	}
	if foundEntry.Title != entry.Title {
		t.Errorf("unexpected foundEntry: %+v", foundEntry)
	}
	if foundEntry.GuildID != entry.GuildID {
		t.Errorf("expected GuildID %q, got %q", entry.GuildID, foundEntry.GuildID)
	}
	if foundEntry.GuildName != entry.GuildName {
		t.Errorf("expected GuildName %q, got %q", entry.GuildName, foundEntry.GuildName)
	}

	byChar, err := repo.FindEntryByRoundAndCharacter(ctx, roundNum, char.ID)
	if err != nil || byChar.ID != entryID {
		t.Fatalf("FindEntryByRoundAndCharacter failed: %v", err)
	}

	byTitle, err := repo.FindEntryByRoundAndTitle(ctx, roundNum, entry.Title)
	if err != nil || byTitle.ID != entryID {
		t.Fatalf("FindEntryByRoundAndTitle failed: %v", err)
	}

	entries, err := repo.ListEntriesByRound(ctx, roundNum)
	if err != nil || len(entries) != 1 {
		t.Fatalf("ListEntriesByRound failed: %v", err)
	}
	if entries[0].GuildID != entry.GuildID || entries[0].GuildName != entry.GuildName {
		t.Errorf("ListEntriesByRound unexpected guild info: %+v", entries[0])
	}

	entryCount, err := repo.CountEntriesByRound(ctx, roundNum)
	if err != nil || entryCount != 1 {
		t.Fatalf("CountEntriesByRound failed: %v, count=%d", err, entryCount)
	}

	// 4. Contest Vote & Increment
	voteID := id.New()
	vote := contest.ContestVote{
		ID:                 voteID,
		Round:              roundNum,
		EntryID:            entryID,
		VoterCharacterID:   voter.ID,
		VoterCharacterName: voter.Name,
		Comment:            "Gorgeous colors!",
		CreatedAt:          now,
	}

	if err := repo.SaveVote(ctx, vote); err != nil {
		t.Fatalf("SaveVote failed: %v", err)
	}

	hasVoted, err := repo.HasVotedInRound(ctx, roundNum, voter.ID)
	if err != nil || !hasVoted {
		t.Fatalf("HasVotedInRound failed: %v, hasVoted=%v", err, hasVoted)
	}

	if err := repo.IncrementEntryVotes(ctx, entryID); err != nil {
		t.Fatalf("IncrementEntryVotes failed: %v", err)
	}

	updatedEntry, _ := repo.FindEntryByID(ctx, entryID)
	if updatedEntry.Votes != 1 {
		t.Errorf("expected 1 vote, got %d", updatedEntry.Votes)
	}

	votesByEntry, err := repo.ListVotesByEntryID(ctx, entryID)
	if err != nil || len(votesByEntry) != 1 {
		t.Fatalf("ListVotesByEntryID failed: %v", err)
	}

	votesByRound, err := repo.ListVotesByRound(ctx, roundNum)
	if err != nil || len(votesByRound) != 1 {
		t.Fatalf("ListVotesByRound failed: %v, len=%d", err, len(votesByRound))
	}

	// 5. Contest Legend
	legend := contest.ContestLegend{
		Round:         roundNum,
		EntryID:       entryID,
		Title:         entry.Title,
		CharacterID:   char.ID,
		CharacterName: char.Name,
		Votes:         1,
		Capture:       entry.Capture,
		SettledAt:     now,
	}

	if err := repo.SaveLegend(ctx, legend); err != nil {
		t.Fatalf("SaveLegend failed: %v", err)
	}

	legends, total, err := repo.ListLegends(ctx, 10, 0)
	if err != nil || len(legends) == 0 || total < 1 {
		t.Fatalf("ListLegends failed: err=%v, len=%d, total=%d", err, len(legends), total)
	}

	// 6. Delete Photo
	if err := repo.DeletePhoto(ctx, photoID); err != nil {
		t.Fatalf("DeletePhoto failed: %v", err)
	}

	_, err = repo.FindPhotoByID(ctx, photoID)
	if !errors.Is(err, contest.ErrPhotoNotFound) {
		t.Errorf("expected ErrPhotoNotFound, got %v", err)
	}
}

func TestContestRepository_TransitionRound_Database(t *testing.T) {
	dsn := os.Getenv("PARTY2_DB_DSN")
	if dsn == "" {
		t.Skip("PARTY2_DB_DSN is not set")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}

	for _, foundRows := range []bool{false, true} {
		t.Run(fmt.Sprintf("clientFoundRows=%t", foundRows), func(t *testing.T) {
			cfgCopy := *cfg
			cfgCopy.ClientFoundRows = foundRows
			t.Setenv("PARTY2_DB_DSN", cfgCopy.FormatDSN())

			db := database.CreateTestDatabase(t, "contest_rounds")
			repo, err := database.NewContestRepository(db)
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			now := time.Now().UTC().Truncate(time.Second)

			round := contest.ContestRound{
				Round:     10,
				Status:    contest.StatusPreparing,
				StartTime: now,
				EndTime:   now.Add(10 * 24 * time.Hour),
				CreatedAt: now,
				UpdatedAt: now,
			}
			if err := repo.SaveRound(ctx, round); err != nil {
				t.Fatalf("SaveRound failed: %v", err)
			}

			// Same-state deadline extension with updated timestamps succeeds.
			extended := round
			extended.EndTime = now.Add(20 * 24 * time.Hour)
			extended.UpdatedAt = now.Add(time.Minute)
			if err := repo.TransitionRound(ctx, extended, contest.StatusPreparing); err != nil {
				t.Fatalf("same-state deadline update failed: %v", err)
			}

			// Same-state no-op with identical values must not return a spurious conflict.
			if err := repo.TransitionRound(ctx, extended, contest.StatusPreparing); err != nil {
				t.Fatalf("same-state no-op transition failed: %v", err)
			}

			// Matching transition: preparing -> active.
			promoted := extended
			promoted.Status = contest.StatusActive
			promoted.StartTime = now.Add(2 * time.Minute)
			promoted.EndTime = now.Add(12 * 24 * time.Hour)
			promoted.UpdatedAt = now.Add(2 * time.Minute)
			if err := repo.TransitionRound(ctx, promoted, contest.StatusPreparing); err != nil {
				t.Fatalf("preparing -> active transition failed: %v", err)
			}
			got, err := repo.GetRoundByNumber(ctx, round.Round)
			if err != nil {
				t.Fatalf("GetRoundByNumber failed: %v", err)
			}
			if got.Status != contest.StatusActive || !got.EndTime.Equal(promoted.EndTime) {
				t.Fatalf("unexpected promoted round: %+v", got)
			}

			// Mismatched expected status must return conflict and leave the row untouched.
			stalePromote := promoted
			stalePromote.EndTime = now.Add(99 * 24 * time.Hour)
			if err := repo.TransitionRound(ctx, stalePromote, contest.StatusPreparing); !errors.Is(err, contest.ErrRoundTransitionConflict) {
				t.Fatalf("mismatched status transition err = %v, want ErrRoundTransitionConflict", err)
			}
			// Empty expected status must also return conflict.
			if err := repo.TransitionRound(ctx, stalePromote, ""); !errors.Is(err, contest.ErrRoundTransitionConflict) {
				t.Fatalf("empty expected status err = %v, want ErrRoundTransitionConflict", err)
			}
			got, err = repo.GetRoundByNumber(ctx, round.Round)
			if err != nil {
				t.Fatalf("GetRoundByNumber after conflict failed: %v", err)
			}
			if got.Status != contest.StatusActive || !got.EndTime.Equal(promoted.EndTime) {
				t.Fatalf("row mutated after conflict: %+v", got)
			}

			// Matching transition: active -> settled.
			settled := promoted
			settled.Status = contest.StatusSettled
			settled.UpdatedAt = now.Add(3 * time.Minute)
			if err := repo.TransitionRound(ctx, settled, contest.StatusActive); err != nil {
				t.Fatalf("active -> settled transition failed: %v", err)
			}

			// Same-state update against a mismatched persisted status must still conflict.
			if err := repo.TransitionRound(ctx, promoted, contest.StatusActive); !errors.Is(err, contest.ErrRoundTransitionConflict) {
				t.Fatalf("same-state update on settled row err = %v, want ErrRoundTransitionConflict", err)
			}

			// Missing row must return conflict and must not insert a new row.
			missing := contest.ContestRound{
				Round:     999,
				Status:    contest.StatusActive,
				StartTime: now,
				EndTime:   now.Add(24 * time.Hour),
				UpdatedAt: now,
			}
			if err := repo.TransitionRound(ctx, missing, contest.StatusPreparing); !errors.Is(err, contest.ErrRoundTransitionConflict) {
				t.Fatalf("missing row transition err = %v, want ErrRoundTransitionConflict", err)
			}
			if err := repo.TransitionRound(ctx, missing, contest.StatusActive); !errors.Is(err, contest.ErrRoundTransitionConflict) {
				t.Fatalf("missing row same-state transition err = %v, want ErrRoundTransitionConflict", err)
			}
			if _, err := repo.GetRoundByNumber(ctx, missing.Round); !errors.Is(err, contest.ErrContestNotFound) {
				t.Fatalf("missing row should not be inserted, got err = %v", err)
			}
		})
	}
}

func TestContestEntryTitleExactCollation(t *testing.T) {
	for _, tc := range []struct {
		name     string
		existing string
		distinct string
	}{
		{"ascii_case", "ABC", "abc"},
		{"kana_and_voicing", "ぱん屋", "ハン屋"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := database.CreateTestDatabase(t, "players", "characters", "character_depots", "contest_rounds", "contest_entries")
			ctx := t.Context()

			repo, err := database.NewContestRepository(db)
			if err != nil {
				t.Fatal(err)
			}

			char1, err := database.CreateTestCharacter(ctx, db, "Entrant1")
			if err != nil {
				t.Fatal(err)
			}
			char2, err := database.CreateTestCharacter(ctx, db, "Entrant2")
			if err != nil {
				t.Fatal(err)
			}
			char3, err := database.CreateTestCharacter(ctx, db, "Entrant3")
			if err != nil {
				t.Fatal(err)
			}

			now := time.Now().UTC().Truncate(time.Second)
			const roundNum = 1
			if err := repo.SaveRound(ctx, contest.ContestRound{
				Round:     roundNum,
				Status:    contest.StatusPreparing,
				StartTime: now,
				EndTime:   now.Add(10 * 24 * time.Hour),
				CreatedAt: now,
				UpdatedAt: now,
			}); err != nil {
				t.Fatalf("SaveRound failed: %v", err)
			}

			entry1 := contest.ContestEntry{
				ID:            id.New(),
				Round:         roundNum,
				CharacterID:   char1.ID,
				CharacterName: char1.Name,
				Title:         tc.existing,
				PhotoID:       id.New(),
				CreatedAt:     now,
				UpdatedAt:     now,
			}
			if err := repo.SaveEntry(ctx, entry1); err != nil {
				t.Fatalf("SaveEntry(%q) failed: %v", tc.existing, err)
			}

			if _, err := repo.FindEntryByRoundAndTitle(ctx, roundNum, tc.distinct); !errors.Is(err, contest.ErrEntryNotFound) {
				t.Fatalf("FindEntryByRoundAndTitle(%q) = %v, want ErrEntryNotFound", tc.distinct, err)
			}
			gotExisting, err := repo.FindEntryByRoundAndTitle(ctx, roundNum, tc.existing)
			if err != nil || gotExisting.ID != entry1.ID {
				t.Fatalf("FindEntryByRoundAndTitle(%q) = (%+v, %v), want ID=%s", tc.existing, gotExisting, err, entry1.ID)
			}

			entry2 := contest.ContestEntry{
				ID:            id.New(),
				Round:         roundNum,
				CharacterID:   char2.ID,
				CharacterName: char2.Name,
				Title:         tc.distinct,
				PhotoID:       id.New(),
				CreatedAt:     now,
				UpdatedAt:     now,
			}
			if err := repo.SaveEntry(ctx, entry2); err != nil {
				t.Fatalf("SaveEntry(%q) failed while %q exists: %v", tc.distinct, tc.existing, err)
			}

			gotDistinct, err := repo.FindEntryByRoundAndTitle(ctx, roundNum, tc.distinct)
			if err != nil || gotDistinct.ID != entry2.ID {
				t.Fatalf("FindEntryByRoundAndTitle(%q) = (%+v, %v), want ID=%s", tc.distinct, gotDistinct, err, entry2.ID)
			}

			// Identical title in the same round must still violate uq_contest_entries_round_title.
			_, err = db.ExecContext(ctx, `
				INSERT INTO contest_entries (id, round, character_id, character_name, guild_id, guild_name, title, photo_id, capture_json, votes, ranking, created_at, updated_at)
				VALUES (?, ?, ?, ?, '', '', ?, ?, NULL, 0, 0, ?, ?)
			`, id.New(), roundNum, char3.ID, char3.Name, tc.existing, id.New(), now, now)
			var mysqlErr *mysql.MySQLError
			if !errors.As(err, &mysqlErr) || mysqlErr.Number != 1062 {
				t.Fatalf("duplicate title insert err = %v, want MySQL 1062", err)
			}
		})
	}
}

func TestContestVoteComment500Chars(t *testing.T) {
	db := database.CreateTestDatabase(t, "players", "characters", "character_depots", "contest_rounds", "contest_entries", "contest_votes")
	ctx := t.Context()

	charRepo, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := database.NewContestRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := contest.NewService(charRepo, repo, contest.WithTransactionProvider(database.NewTransactionProvider(db)))
	if err != nil {
		t.Fatal(err)
	}

	author, err := database.CreateTestCharacter(ctx, db, "Author")
	if err != nil {
		t.Fatal(err)
	}
	voter, err := database.CreateTestCharacter(ctx, db, "Voter")
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	const roundNum = 1
	if err := repo.SaveRound(ctx, contest.ContestRound{
		Round:     roundNum,
		Status:    contest.StatusActive,
		StartTime: now,
		EndTime:   now.Add(10 * 24 * time.Hour),
		CreatedAt: now,
		UpdatedAt: now,
	}); err != nil {
		t.Fatalf("SaveRound failed: %v", err)
	}
	entry := contest.ContestEntry{
		ID:            id.New(),
		Round:         roundNum,
		CharacterID:   author.ID,
		CharacterName: author.Name,
		Title:         "春の一枚",
		PhotoID:       id.New(),
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := repo.SaveEntry(ctx, entry); err != nil {
		t.Fatalf("SaveEntry failed: %v", err)
	}

	// NFD voiced kana (か + U+3099) is 1000 runes before NFC, 500 runes after NFC.
	comment500 := strings.Repeat("が", 500)
	if _, err := svc.Vote(ctx, voter.ID, entry.ID, strings.Repeat("か\u3099", 500)); err != nil {
		t.Fatalf("Vote(500 NFD chars) failed: %v", err)
	}

	votes, err := repo.ListVotesByEntryID(ctx, entry.ID)
	if err != nil || len(votes) != 1 || votes[0].Comment != comment500 {
		t.Fatalf("ListVotesByEntryID = (%+v, %v), want 1 vote with 500-char comment", votes, err)
	}

	if err := repo.SaveRound(ctx, contest.ContestRound{
		Round:     roundNum,
		Status:    contest.StatusSettled,
		StartTime: now,
		EndTime:   now.Add(10 * 24 * time.Hour),
		CreatedAt: now,
		UpdatedAt: now,
	}); err != nil {
		t.Fatalf("SaveRound settled failed: %v", err)
	}

	_, pastEntries, err := svc.GetPastResults(ctx)
	if err != nil || len(pastEntries) != 1 {
		t.Fatalf("GetPastResults = (%+v, %v), want 1 entry", pastEntries, err)
	}
	wantComment := fmt.Sprintf("%s: %s", voter.Name, comment500)
	if len(pastEntries[0].Comments) != 1 || pastEntries[0].Comments[0] != wantComment {
		t.Fatalf("past results comments = %+v, want [%q]", pastEntries[0].Comments, wantComment)
	}
}

func TestWidenContestVoteCommentMigration(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "migrations", "189_widen_contest_vote_comment.sql"))
	if err != nil {
		t.Fatal(err)
	}

	db := database.CreateTestDatabase(t)
	ctx := t.Context()
	for _, query := range []string{
		"CREATE TABLE schema_migrations (version VARCHAR(255) PRIMARY KEY)",
		"CREATE TABLE contest_votes (id CHAR(32) NOT NULL PRIMARY KEY, round INT NOT NULL, entry_id CHAR(32) NOT NULL, voter_character_id CHAR(32) NOT NULL, voter_character_name VARCHAR(64) NOT NULL, comment VARCHAR(255) NOT NULL DEFAULT '') ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci",
		"INSERT INTO contest_votes (id, round, entry_id, voter_character_id, voter_character_name, comment) VALUES ('v01', 1, 'e01', 'c01', 'Voter', '既存コメント')",
	} {
		if _, err := db.ExecContext(ctx, query); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}

	for range 2 {
		for _, stmt := range strings.Split(string(source), ";") {
			if query := strings.TrimSpace(stmt); query != "" {
				if _, err := db.ExecContext(ctx, query); err != nil {
					t.Fatalf("apply migration 189: %v", err)
				}
			}
		}
	}

	var colType, nullable string
	var colDefault string
	if err := db.QueryRowContext(ctx, `
		SELECT COLUMN_TYPE, IS_NULLABLE, COLUMN_DEFAULT
		FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'contest_votes' AND COLUMN_NAME = 'comment'
	`).Scan(&colType, &nullable, &colDefault); err != nil {
		t.Fatalf("inspect contest_votes.comment: %v", err)
	}
	if colType != "varchar(500)" || nullable != "NO" || (colDefault != "" && colDefault != "''") {
		t.Fatalf("contest_votes.comment = (%s, nullable=%s, default=%q), want (varchar(500), nullable=NO, default='')",
			colType, nullable, colDefault)
	}

	var preserved string
	if err := db.QueryRowContext(ctx, `SELECT comment FROM contest_votes WHERE id = 'v01'`).Scan(&preserved); err != nil || preserved != "既存コメント" {
		t.Fatalf("preserved comment = %q, %v; want %q", preserved, err, "既存コメント")
	}

	comment500 := strings.Repeat("あ", 500)
	if _, err := db.ExecContext(ctx, `
		INSERT INTO contest_votes (id, round, entry_id, voter_character_id, voter_character_name, comment)
		VALUES ('v02', 1, 'e01', 'c02', 'Voter2', ?)
	`, comment500); err != nil {
		t.Fatalf("insert 500-char comment after migration: %v", err)
	}

	var applied int
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM schema_migrations WHERE version = '189_widen_contest_vote_comment'
	`).Scan(&applied); err != nil || applied != 1 {
		t.Fatalf("schema_migrations count = %d, %v; want 1", applied, err)
	}
}
