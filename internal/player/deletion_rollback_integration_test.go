package player_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/notification"
	"github.com/witchcraze/party2re/internal/player"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/socialtest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

var errInjected = errors.New("injected deletion failure")

// deletionTestPassword matches database.CreateTestPlayer's prehashed password.
const deletionTestPassword = "testpassword123"

// failingCharacterRepo injects failures into the real repository.
type failingCharacterRepo struct {
	*database.CharacterRepository
	failDelete     string // character ID whose deletion fails after its SQL cleanup ran
	deleting       chan struct{}
	failListing    bool
	failLetterLock bool
}

func (r *failingCharacterRepo) LockDeletionLetters(ctx context.Context, ids ...string) error {
	if err := r.CharacterRepository.LockDeletionLetters(ctx, ids...); err != nil {
		return err
	}
	if r.failLetterLock {
		return errInjected
	}
	return nil
}

func (r *failingCharacterRepo) DeleteIf(ctx context.Context, id string, confirm func(context.Context) error) error {
	if r.deleting != nil && confirm != nil {
		r.deleting <- struct{}{}
	}
	if err := r.CharacterRepository.DeleteIf(ctx, id, confirm); err != nil {
		return err
	}
	if id == r.failDelete {
		return errInjected
	}
	return nil
}

func (r *failingCharacterRepo) FindByPlayerID(ctx context.Context, playerID string) (corecharacter.Character, error) {
	if r.failListing {
		return corecharacter.Character{}, errInjected
	}
	return r.CharacterRepository.FindByPlayerID(ctx, playerID)
}

type failingPlayerRepo struct {
	*database.PlayerRepository
	failDelete bool
}

func (r *failingPlayerRepo) Delete(ctx context.Context, id string) error {
	if err := r.PlayerRepository.Delete(ctx, id); err != nil {
		return err
	}
	if r.failDelete {
		return errInjected
	}
	return nil
}

type deletionFixture struct {
	db        *sql.DB
	chars     *failingCharacterRepo
	players   *failingPlayerRepo
	guilds    *guild.Service
	charSvc   *character.Service
	accounts  *player.Service
	tokens    *database.PlayerAPITokenRepository
	playerIDs []string
	sessions  *memorySessionRepository
	newsIDs   []string
}

func newDeletionFixture(t *testing.T) *deletionFixture {
	t.Helper()
	return newDeletionFixtureWithDB(t, database.OpenTestDB(t))
}

func newDeletionFixtureWithDB(t *testing.T, db *sql.DB) *deletionFixture {
	t.Helper()
	tx := database.NewTransactionProvider(db)
	f := &deletionFixture{db: db}
	charRepo, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	f.chars = &failingCharacterRepo{CharacterRepository: charRepo}
	playerRepo, err := database.NewPlayerRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	f.players = &failingPlayerRepo{PlayerRepository: playerRepo}
	if f.tokens, err = database.NewPlayerAPITokenRepository(db); err != nil {
		t.Fatal(err)
	}
	guildRepo, err := database.NewGuildRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	notifRepo, err := database.NewNotificationRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	news, err := notification.NewService(notifRepo)
	if err != nil {
		t.Fatal(err)
	}
	f.guilds, err = guild.NewService(guildRepo, socialtest.Guild(), guild.WithTransactionProvider(tx),
		guild.WithNewsPublisher(func(ctx context.Context, cat, line string) error {
			n, err := news.PublishNews(ctx, cat, line, line)
			if err == nil {
				f.newsIDs = append(f.newsIDs, n.ID)
			}
			return err
		}))
	if err != nil {
		t.Fatal(err)
	}
	f.charSvc, err = character.NewService(f.chars, socialtest.Character(), character.WithTransactionProvider(tx), character.WithTransactionRunner(txtest.UnusedRunner{}),
		character.WithCleanupHook(character.CleanupHookFunc(f.guilds.RemoveFromGuilds)))
	if err != nil {
		t.Fatal(err)
	}
	f.sessions = newMemorySessionRepository()
	f.accounts, err = player.NewService(f.players, f.sessions, player.WithStubs,
		player.WithCharacterService(f.charSvc), player.WithAPITokenRepository(f.tokens), player.WithTransactionProvider(tx))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		// Workers join before cleanup; rollback injections must not prevent teardown.
		f.chars.failDelete, f.chars.failListing, f.players.failDelete = "", false, false
		f.chars.failLetterLock = false
		for _, playerID := range f.playerIDs {
			if _, err := f.charSvc.DeleteByPlayerID(ctx, playerID, nil); err != nil {
				t.Error(err)
			}
			if err := f.players.PlayerRepository.Delete(ctx, playerID); err != nil {
				t.Error(err)
			}
		}
		for _, newsID := range f.newsIDs {
			if _, err := f.db.ExecContext(ctx, `DELETE FROM news_articles WHERE id = ?`, newsID); err != nil {
				t.Error(err)
			}
		}
	})
	return f
}

func (f *deletionFixture) player(t *testing.T) coreplayer.Player {
	t.Helper()
	p, err := database.CreateTestPlayer(context.Background(), f.db)
	if err != nil {
		t.Fatal(err)
	}
	f.playerIDs = append(f.playerIDs, p.ID)
	return p
}

// character creates a funded character, optionally owned by an existing player.
func (f *deletionFixture) character(t *testing.T, playerID string) corecharacter.Character {
	t.Helper()
	ctx := context.Background()
	c, err := database.CreateTestCharacterWithFunds(ctx, f.db, "Del", 100000)
	if err != nil {
		t.Fatal(err)
	}
	f.playerIDs = append(f.playerIDs, c.PlayerID)
	if playerID != "" {
		if _, err := f.db.ExecContext(ctx, `UPDATE characters SET player_id = ? WHERE id = ?`, playerID, c.ID); err != nil {
			t.Fatal(err)
		}
		c.PlayerID = playerID
	}
	it, err := coreitem.NewInstance("potion-01", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreateTestInventoryWithItems(ctx, f.db, c.ID, []coreitem.Instance{it}); err != nil {
		t.Fatal(err)
	}
	return c
}

func (f *deletionFixture) createGuild(t *testing.T, leader corecharacter.Character, members ...corecharacter.Character) guild.Guild {
	t.Helper()
	ctx := context.Background()
	g, _, _, err := f.guilds.Create(ctx, leader.ID, "Del_"+id.New()[:8])
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range members {
		if err := f.guilds.ApplyToJoin(ctx, g.ID, m.ID); err != nil {
			t.Fatal(err)
		}
		if err := assigned(f.guilds.Assign(ctx, g.ID, leader.ID, m.ID, "member")); err != nil {
			t.Fatal(err)
		}
	}
	return g
}

func (f *deletionFixture) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := f.db.QueryRowContext(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (f *deletionFixture) leader(t *testing.T, guildID string) string {
	t.Helper()
	var leader string
	err := f.db.QueryRowContext(context.Background(), `SELECT leader_character_id FROM guilds WHERE id = ?`, guildID).Scan(&leader)
	if errors.Is(err, sql.ErrNoRows) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return leader
}

func (f *deletionFixture) dissolutionNews(t *testing.T, g guild.Guild) int {
	return f.count(t, `SELECT COUNT(*) FROM news_articles WHERE title = ?`, "【ギルド解散】「"+g.Name+"」は活動を終えました。")
}

// assertIntact verifies characters, their inventory and guild memberships are unchanged.
func (f *deletionFixture) assertIntact(t *testing.T, chars ...corecharacter.Character) {
	t.Helper()
	for _, c := range chars {
		if f.count(t, `SELECT COUNT(*) FROM characters WHERE id = ?`, c.ID) != 1 ||
			f.count(t, `SELECT COUNT(*) FROM inventory_items WHERE character_id = ?`, c.ID) == 0 {
			t.Fatalf("character %s or its inventory was not restored", c.ID)
		}
	}
}

// A failure anywhere in account deletion leaves the account, every character,
// their assets, guild leadership and API tokens as they were (#1095).
func TestAccountDeletionRollsBackOnFailure(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name   string
		inject func(f *deletionFixture, target string)
	}{
		{"character fails", func(f *deletionFixture, target string) { f.chars.failDelete = target }},
		{"player delete fails", func(f *deletionFixture, _ string) { f.players.failDelete = true }},
		{"character listing fails", func(f *deletionFixture, _ string) { f.chars.failListing = true }},
		{"mailbox lock fails", func(f *deletionFixture, _ string) { f.chars.failLetterLock = true }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newDeletionFixture(t)
			owner := f.player(t)
			a, b := f.character(t, owner.ID), f.character(t, "")
			other := f.character(t, "")
			solo := f.createGuild(t, a) // A alone: deletion would disband it
			shared := f.createGuild(t, b, other)
			homes, err := database.NewHomeRepository(f.db)
			if err != nil {
				t.Fatal(err)
			}
			var letters []home.Letter
			for i, pair := range [][2]corecharacter.Character{{a, b}, {a, other}, {other, b}, {b, b}} {
				letter := home.Letter{ID: id.New(), SenderCharacterID: pair[0].ID, SenderName: pair[0].Name,
					RecipientCharacterID: pair[1].ID, RecipientName: pair[1].Name,
					Content: "rollback", Color: "#123456", IsDeletedBySender: i == 1,
					CreatedAt: time.Now().UTC().Add(time.Duration(i) * time.Minute)}
				if err := homes.CreateLetter(ctx, letter, 100, home.DefaultLetterWait); err != nil {
					t.Fatal(err)
				}
				letter, err = homes.GetLetterByID(ctx, letter.ID)
				if err != nil {
					t.Fatal(err)
				}
				letters = append(letters, letter)
			}
			if _, _, err := f.accounts.IssueAPIToken(ctx, owner.ID, nil); err != nil {
				t.Fatal(err)
			}
			tc.inject(f, a.ID)

			if err := f.accounts.DeleteAccount(ctx, owner.ID, deletionTestPassword); !errors.Is(err, errInjected) {
				t.Fatalf("DeleteAccount() = %v, want injected failure", err)
			}
			f.assertIntact(t, a, b)
			if f.count(t, `SELECT COUNT(*) FROM players WHERE id = ?`, owner.ID) != 1 ||
				f.count(t, `SELECT COUNT(*) FROM player_api_tokens WHERE player_id = ?`, owner.ID) != 1 {
				t.Fatal("player or API token was not restored")
			}
			if f.leader(t, solo.ID) != a.ID || f.leader(t, shared.ID) != b.ID || f.dissolutionNews(t, solo) != 0 {
				t.Fatal("guild state or dissolution news survived the rollback")
			}
			for _, want := range letters {
				got, err := homes.GetLetterByID(ctx, want.ID)
				if err != nil || !reflect.DeepEqual(got, want) {
					t.Fatalf("letter was not restored: got %+v, %v; want %+v", got, err, want)
				}
			}
		})
	}
}

// Direct character deletion rolls back guild succession when SQL cleanup fails.
func TestCharacterDeletionRollsBackGuildDeparture(t *testing.T) {
	f := newDeletionFixture(t)
	ctx := context.Background()
	leader, member := f.character(t, ""), f.character(t, "")
	solo := f.character(t, "")
	shared := f.createGuild(t, leader, member)
	alone := f.createGuild(t, solo)

	for _, c := range []corecharacter.Character{leader, solo} {
		f.chars.failDelete = c.ID
		if _, err := f.charSvc.DeleteByPlayerID(ctx, c.PlayerID, nil); !errors.Is(err, errInjected) {
			t.Fatalf("Delete(%s) = %v, want injected failure", c.ID, err)
		}
	}
	f.assertIntact(t, leader, solo)
	if f.leader(t, shared.ID) != leader.ID || f.leader(t, alone.ID) != solo.ID || f.dissolutionNews(t, alone) != 0 {
		t.Fatal("guild departure survived the rolled-back deletion")
	}
}

// Successful account deletion hands over or dissolves guilds once and stops authentication.
func TestAccountDeletionSucceedsAcrossSharedGuild(t *testing.T) {
	f := newDeletionFixture(t)
	ctx := context.Background()
	owner := f.player(t)
	a := f.character(t, owner.ID)
	other, solo := f.character(t, ""), f.character(t, "")
	shared := f.createGuild(t, a, other)
	alone := f.createGuild(t, solo)
	_, token, err := f.accounts.IssueAPIToken(ctx, owner.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	// A casino departure whose publication never completes.
	if _, err := f.db.ExecContext(ctx, `INSERT INTO casino_departure_claims (character_id, room_id) VALUES (?, ?)`, a.ID, id.New()); err != nil {
		t.Fatal(err)
	}

	if err := f.accounts.DeleteAccount(ctx, owner.ID, deletionTestPassword); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM casino_departure_claims WHERE character_id = ?`, a.ID); n != 0 {
		t.Fatalf("%d casino departure claims survived", n)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM characters WHERE player_id = ?`, owner.ID); n != 0 {
		t.Fatalf("%d characters survived", n)
	}
	if f.leader(t, shared.ID) != other.ID || f.count(t, `SELECT COUNT(*) FROM guild_members WHERE guild_id = ?`, shared.ID) != 1 {
		t.Fatal("shared guild did not pass to the surviving member")
	}
	if err := f.accounts.DeleteAccount(ctx, solo.PlayerID, deletionTestPassword); err != nil {
		t.Fatal(err)
	}
	if f.leader(t, alone.ID) != "" || f.dissolutionNews(t, alone) != 1 {
		t.Fatal("sole guild was not dissolved exactly once")
	}
	if _, err := f.accounts.Authenticate(ctx, token); err == nil {
		t.Fatal("API token still authenticates after account deletion")
	}

	// Non-playable account without a character deletes cleanly.
	noChar := f.player(t)
	if err := f.accounts.DeleteAccount(ctx, noChar.ID, deletionTestPassword); err != nil {
		t.Fatalf("DeleteAccount(without character) = %v", err)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM players WHERE id = ?`, noChar.ID); n != 0 {
		t.Fatalf("player without character survived deletion: %d", n)
	}
}

// Account deletion and a guildmate's departure lock characters before guilds in
// ascending order, so they never deadlock and leave a consistent guild.
func TestAccountDeletionRacingGuildDeparture(t *testing.T) {
	f := newDeletionFixture(t)
	ctx := context.Background()
	cfg := testutil.GetStressConfig()
	for round := 0; round < cfg.Workers/3+1; round++ {
		owner := f.player(t)
		a := f.character(t, owner.ID)
		x, y := f.character(t, ""), f.character(t, "")
		g := f.createGuild(t, a, x, y)

		errDelete, errLeave := testutil.RunRace2(
			func() error { return f.accounts.DeleteAccount(ctx, owner.ID, deletionTestPassword) },
			func() error { return f.guilds.Leave(ctx, g.ID, x.ID) },
		)
		if errDelete != nil || errLeave != nil {
			t.Fatalf("round %d: delete=%v leave=%v", round, errDelete, errLeave)
		}
		if f.leader(t, g.ID) != y.ID || f.count(t, `SELECT COUNT(*) FROM guild_members WHERE guild_id = ?`, g.ID) != 1 {
			t.Fatalf("round %d: guild should be left to its only survivor", round)
		}
		if _, err := f.charSvc.DeleteByPlayerID(ctx, x.PlayerID, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := f.charSvc.DeleteByPlayerID(ctx, y.PlayerID, nil); err != nil {
			t.Fatal(err)
		}
	}
}

// Concurrent deletion of two characters with mutual letters updates shared letter
// rows in ascending ID order and purges both copies (#2017).
func TestMutualCharacterDeletionDoesNotDeadlock(t *testing.T) {
	f := newDeletionFixture(t)
	ctx := context.Background()
	homes, err := database.NewHomeRepository(f.db)
	if err != nil {
		t.Fatal(err)
	}
	for round := 0; round < 10; round++ {
		a, b := f.character(t, ""), f.character(t, "")
		var letters []string
		base := time.Now().UTC().Add(-time.Hour)
		for i := range 20 {
			from, to := a, b
			if i%2 == 1 {
				from, to = b, a
			}
			l := home.Letter{ID: id.New(), SenderCharacterID: from.ID, SenderName: from.Name,
				RecipientCharacterID: to.ID, RecipientName: to.Name, Content: "mutual", Color: "#000000",
				CreatedAt: base.Add(time.Duration(i) * time.Minute)}
			if err := homes.CreateLetter(ctx, l, 100, home.DefaultLetterWait); err != nil {
				t.Fatal(err)
			}
			letters = append(letters, l.ID)
		}
		errA, errB := testutil.RunRace2(
			func() error { _, err := f.charSvc.DeleteByPlayerID(ctx, a.PlayerID, nil); return err },
			func() error { _, err := f.charSvc.DeleteByPlayerID(ctx, b.PlayerID, nil); return err },
		)
		if errA != nil || errB != nil {
			t.Fatalf("round %d: A=%v B=%v", round, errA, errB)
		}
		for _, l := range letters {
			if f.count(t, `SELECT COUNT(*) FROM character_letters WHERE id = ?`, l) != 0 {
				t.Fatalf("round %d: letter %s survived both owners", round, l)
			}
		}
	}
}

// lockOrderTx holds locks on a dedicated connection the way a competing operation does.
type lockOrderTx struct {
	*sql.Tx
	thread int64
}

func beginLockOrderTx(t *testing.T, db *sql.DB) lockOrderTx {
	t.Helper()
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			t.Errorf("cleanup tx rollback: %v", err)
		}
	})
	l := lockOrderTx{Tx: tx}
	if err := tx.QueryRowContext(ctx, `SELECT CONNECTION_ID()`).Scan(&l.thread); err != nil {
		t.Fatal(err)
	}
	return l
}

func (l lockOrderTx) lock(table, id string) error {
	var got string
	return l.QueryRowContext(context.Background(), `SELECT id FROM `+table+` WHERE id = ? FOR UPDATE`, id).Scan(&got)
}

// lockMonitor opens an admin connection; reading lock waits needs the PROCESS privilege.
func lockMonitor(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("PARTY2_TEST_DB_ADMIN_DSN")
	if dsn == "" {
		t.Skip("PARTY2_TEST_DB_ADMIN_DSN is required to observe lock waits")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// waitBlocked returns once another connection is executing a statement matching one of
// patterns. Callers pass statements that can only be waiting on a lock l holds. PROCESSLIST
// is used because MariaDB omits primary-key waits (state "Statistics") from INNODB_LOCK_WAITS.
func (l lockOrderTx) waitBlocked(t *testing.T, db *sql.DB, done <-chan error, patterns ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for {
		for _, p := range patterns {
			var n int
			if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.PROCESSLIST
				WHERE ID <> ? AND INFO LIKE ?`, l.thread, p).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n > 0 {
				return
			}
		}
		select {
		case err := <-done:
			t.Fatalf("deletion finished without waiting on the competing lock: %v", err)
		case <-ctx.Done():
			t.Fatal("deletion never waited on the competing lock")
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// BanPlayer locks the player row (Rank 1) before characters. Account deletion takes the
// player row first too, so a concurrent ban waits instead of deadlocking.
func TestAccountDeletionSerializesWithBanLockOrder(t *testing.T) {
	f := newDeletionFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	owner := f.player(t)
	a := f.character(t, owner.ID)

	monitor := lockMonitor(t)
	ban := beginLockOrderTx(t, f.db)
	if err := ban.lock("players", owner.ID); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		done <- f.accounts.DeleteAccount(ctx, owner.ID, deletionTestPassword)
	}()
	t.Cleanup(func() {
		if err := ban.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			t.Errorf("cleanup ban rollback: %v", err)
		}
		<-finished
	})
	ban.waitBlocked(t, monitor, done,
		"%FROM players WHERE id = ? FOR UPDATE", // current: player row first
		"DELETE FROM players WHERE id = ?")      // previous order: player row last
	if err := ban.lock("characters", a.ID); err != nil {
		t.Fatalf("ban-order character lock: %v", err)
	}
	if err := ban.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("DeleteAccount: %v", err)
	}
}

// PurchaseListing locks the listing (Rank 0) before the seller. Character deletion removes
// listings before locking characters, so a concurrent purchase completes first.
func TestCharacterDeletionSerializesWithListingPurchase(t *testing.T) {
	f := newDeletionFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	seller := f.character(t, "")
	listingID := id.New()
	if _, err := f.db.ExecContext(ctx, `INSERT INTO fleamarket_listings (id, seller_character_id, seller_name, item_id, item_name, price)
		VALUES (?, ?, ?, 'potion-01', 'potion', 100)`, listingID, seller.ID, seller.Name); err != nil {
		t.Fatal(err)
	}

	monitor := lockMonitor(t)
	purchase := beginLockOrderTx(t, f.db)
	if err := purchase.lock("fleamarket_listings", listingID); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		_, err := f.charSvc.DeleteByPlayerID(ctx, seller.PlayerID, nil)
		done <- err
	}()
	t.Cleanup(func() {
		if err := purchase.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			t.Errorf("cleanup purchase rollback: %v", err)
		}
		<-finished
	})
	purchase.waitBlocked(t, monitor, done, "DELETE FROM fleamarket_listings WHERE seller_character_id = ?")
	if err := purchase.lock("characters", seller.ID); err != nil {
		t.Fatalf("purchase-order seller lock: %v", err)
	}
	if err := purchase.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if f.count(t, `SELECT COUNT(*) FROM fleamarket_listings WHERE id = ?`, listingID) != 0 {
		t.Fatal("listing survived seller deletion")
	}
}

func assigned(_ guild.AssignOutcome, err error) error { return err }
