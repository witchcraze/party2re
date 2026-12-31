package guild_test

import (
	"context"
	"errors"
	"github.com/witchcraze/party2re/internal/testutil/hometest"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/socialtest"
)

var errRosterStorage = errors.New("storage unavailable")

// failAfterSave saves the letter and then fails, so only a rollback can remove it.
type failAfterSave struct{ guild.LetterSender }

func (f failAfterSave) SendLetter(ctx context.Context, senderID, recipientID, content string) error {
	return errors.Join(f.LetterSender.SendLetter(ctx, senderID, recipientID, content), errRosterStorage)
}

type failingTouchRepo struct{ *database.GuildRepository }

func (failingTouchRepo) TouchActive(context.Context, string) error { return errRosterStorage }

func rosterLetterService(t *testing.T, f *approvalRoleFixture, repo guild.Repository, wrap func(guild.LetterSender) guild.LetterSender) *guild.Service {
	t.Helper()
	chars, err := database.NewCharacterRepository(f.db)
	if err != nil {
		t.Fatal(err)
	}
	homes, err := database.NewHomeRepository(f.db)
	if err != nil {
		t.Fatal(err)
	}
	letters, err := home.NewService(homes, chars, hometest.WithStubs(), home.WithTransactionProvider(database.NewTransactionProvider(f.db)))
	if err != nil {
		t.Fatal(err)
	}
	s, err := guild.NewService(repo, socialtest.Guild(), guild.WithTransactionProvider(database.NewTransactionProvider(f.db)),
		guild.WithCharacterReader(chars), guild.WithLetterSender(wrap(removalLetterAdapter{letters})))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (f *approvalRoleFixture) letterCount(t *testing.T) int {
	t.Helper()
	n := 0
	for _, c := range []corecharacter.Character{f.leader, f.active, f.pending} {
		n += len(f.recipientLetters(t, c.ID))
	}
	return n
}

func TestGuildRosterChange_StorageFailureRollsBack(t *testing.T) {
	f := newApprovalRoleFixture(t)
	outsider := createGuildTestCharacter(t, f.ctx, f.db, "ArOut_"+id.New()[:8], 0)
	before, letters := f.assertRoster(t).Members, f.letterCount(t)
	keep := func(s guild.LetterSender) guild.LetterSender { return s }

	for name, s := range map[string]*guild.Service{
		"letter":    rosterLetterService(t, f, f.repo, func(s guild.LetterSender) guild.LetterSender { return failAfterSave{s} }),
		"timestamp": rosterLetterService(t, f, failingTouchRepo{f.repo}, keep),
	} {
		changes := map[string]func() error{
			"apply":   func() error { return s.ApplyToJoin(f.ctx, f.g.ID, outsider.ID) },
			"approve": func() error { return assigned(s.Assign(f.ctx, f.g.ID, f.leader.ID, f.pending.ID, "隊長")) },
			"reject":  func() error { return assigned(s.Assign(f.ctx, f.g.ID, f.leader.ID, f.pending.ID, guild.RemovalTitle)) },
			"expel":   func() error { return assigned(s.Assign(f.ctx, f.g.ID, f.leader.ID, f.active.ID, guild.RemovalTitle)) },
		}
		if name == "timestamp" {
			changes["retitle"] = func() error { return assigned(s.Assign(f.ctx, f.g.ID, f.leader.ID, f.active.ID, "隊長")) }
			changes["leave"] = func() error { return s.Leave(f.ctx, f.g.ID, f.active.ID) }
		}
		for change, run := range changes {
			t.Run(name+"/"+change, func(t *testing.T) {
				if err := run(); !errors.Is(err, errRosterStorage) {
					t.Fatalf("error = %v, want the storage failure", err)
				}
				if after := f.assertRoster(t).Members; !slices.Equal(after, before) {
					t.Fatalf("roster changed: %+v, want %+v", after, before)
				}
				if n := f.letterCount(t); n != letters {
					t.Fatalf("letters = %d, want %d", n, letters)
				}
			})
		}
	}
}

func TestGuildRosterChange_ThrottledLetterIsSkipped(t *testing.T) {
	f := newApprovalRoleFixture(t)
	if err := assigned(f.service.Assign(f.ctx, f.g.ID, f.leader.ID, f.pending.ID, "隊長")); err != nil {
		t.Fatal(err)
	}
	outcome, err := f.service.Assign(f.ctx, f.g.ID, f.leader.ID, f.pending.ID, guild.RemovalTitle)
	if err != nil || outcome != guild.AssignExpelled {
		t.Fatalf("Assign = %q, %v; want expelled", outcome, err)
	}
	if slices.ContainsFunc(f.assertRoster(t).Members, func(m guild.Member) bool { return m.CharacterID == f.pending.ID }) {
		t.Fatal("expelled member is still on the roster")
	}
	if letters := f.recipientLetters(t, f.pending.ID); len(letters) != 1 {
		t.Fatalf("letters = %v, want only the approval", letters)
	}
}

func TestGuildSettingsRefreshActivity(t *testing.T) {
	f := newApprovalRoleFixture(t)
	for name, change := range map[string]func() error{
		"color":     func() error { return f.service.UpdateColor(f.ctx, f.g.ID, f.leader.ID, guild.DefaultColor) },
		"message":   func() error { return f.service.UpdateNotice(f.ctx, f.g.ID, f.leader.ID, "集合") },
		"mark":      func() error { _, err := f.service.ChangeMark(f.ctx, f.g.ID, f.leader.ID, "mark_007"); return err },
		"wallpaper": func() error { _, err := f.service.ChangeWallpaper(f.ctx, f.g.ID, f.leader.ID, "bg_farm"); return err },
	} {
		old := time.Now().UTC().Add(-24 * time.Hour)
		if _, err := f.db.ExecContext(f.ctx, "UPDATE guilds SET last_active_at = ? WHERE id = ?", old, f.g.ID); err != nil {
			t.Fatal(err)
		}
		if err := change(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if d := f.assertRoster(t); d.Guild.LastActiveAt.Before(old.Add(time.Hour)) {
			t.Errorf("%s left last_active_at at %v", name, d.Guild.LastActiveAt)
		}
	}
}

// spacedLetters saves through the production repository with a clock that outruns the wait,
// so every committed roster change must leave exactly one letter.
type spacedLetters struct {
	homes *database.HomeRepository
	base  time.Time
	sent  atomic.Int64
}

func (l *spacedLetters) SendLetter(ctx context.Context, senderID, recipientID, content string) error {
	at := l.base.Add(time.Duration(l.sent.Add(1)) * home.DefaultLetterWait)
	return l.homes.CreateLetter(ctx, home.Letter{ID: id.New(), SenderCharacterID: senderID, SenderName: "s",
		RecipientCharacterID: recipientID, RecipientName: "r", Content: content, Color: "#FFFFFF", CreatedAt: at}, 100000, home.DefaultLetterWait)
}

// Applications lock applicant and master, rejections lock master and applicant; crossing two
// guilds and two applicants gives pairs whose IDs sort in either direction.
func TestGuildRosterLetters_OppositeDirectionStress(t *testing.T) {
	f := newApprovalRoleFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	other, otherLeader, err := database.CreateTestGuildWithLeader(ctx, f.db, "Ar2_"+id.New()[:8], 0)
	if err != nil {
		t.Fatal(err)
	}
	registerGuildCharacterCleanup(t, f.db, otherLeader)
	registerTestGuildCleanup(t, f.repo, other.ID)
	outsider := createGuildTestCharacter(t, ctx, f.db, "ArOut_"+id.New()[:8], 0)

	homes, err := database.NewHomeRepository(f.db)
	if err != nil {
		t.Fatal(err)
	}
	letters := &spacedLetters{homes: homes, base: time.Now().UTC().Add(time.Hour)}
	s := rosterLetterService(t, f, f.repo, func(guild.LetterSender) guild.LetterSender { return letters })

	guilds := []struct{ id, leader string }{{f.g.ID, f.leader.ID}, {other.ID, otherLeader.ID}}
	applicants := []string{f.pending.ID, outsider.ID}
	var changes atomic.Int64
	res := testutil.RunConcurrentStressTest(t, testutil.GetStressConfig(), func(worker, op int) error {
		g, applicant := guilds[worker%2], applicants[(worker/2+op)%2]
		applyErr, rejectErr := testutil.RunRace2(
			func() error { return s.ApplyToJoin(ctx, g.id, applicant) },
			func() error { return assigned(s.Assign(ctx, g.id, g.leader, applicant, guild.RemovalTitle)) },
		)
		for err, allowed := range map[*error]error{&applyErr: guild.ErrApplicationAlreadyPending, &rejectErr: guild.ErrTargetNotMember} {
			switch {
			case *err == nil:
				changes.Add(1)
			case !errors.Is(*err, allowed):
				return *err
			}
		}
		return nil
	})
	if res.Failures != 0 || res.Deadlocks != 0 {
		t.Fatalf("unexpected stress failures: %+v", res)
	}
	var saved int64
	if err := f.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM character_letters
		WHERE created_at > ? AND (sender_character_id IN (?, ?) OR recipient_character_id IN (?, ?))`,
		letters.base, applicants[0], applicants[1], applicants[0], applicants[1]).Scan(&saved); err != nil {
		t.Fatal(err)
	}
	if saved == 0 || saved != changes.Load() {
		t.Fatalf("letters = %d, want one for each of %d committed changes", saved, changes.Load())
	}
	t.Logf("%+v changes=%d", res, changes.Load())
}
