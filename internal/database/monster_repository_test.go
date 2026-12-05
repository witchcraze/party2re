package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/god"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/monster"
)

func openMonsterTestDB(t *testing.T) (*sql.DB, *CharacterRepository, *MonsterRepository, *monster.Service) {
	t.Helper()
	db := OpenTestDB(t)

	charRepo, err := NewCharacterRepository(db)
	if err != nil {
		t.Fatalf("NewCharacterRepository: %v", err)
	}
	monRepo, err := NewMonsterRepository(db)
	if err != nil {
		t.Fatalf("NewMonsterRepository: %v", err)
	}
	svc := monster.NewService(charRepo, monRepo, monster.WithTransactionProvider(NewTransactionProvider(db)))
	return db, charRepo, monRepo, svc
}

func TestMonsterService_SQL_LocationAndOwnershipMatrix(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	db, _, monRepo, svc := openMonsterTestDB(t)

	// Ensure deterministic ID ordering for sender/recipient lock order coverage
	c1, err := CreateTestCharacter(ctx, db, "MonM1")
	if err != nil {
		t.Fatalf("CreateTestCharacter c1: %v", err)
	}
	c2, err := CreateTestCharacter(ctx, db, "MonM2")
	if err != nil {
		t.Fatalf("CreateTestCharacter c2: %v", err)
	}
	RegisterCharacterCleanup(t, db, c1, c2)

	// 1. Tame and bring a pet home for c1, then fill c1's box to capacity (50)
	homePet, err := svc.TameMonster(ctx, c1.ID, "slime", "家スラ")
	if err != nil {
		t.Fatalf("TameMonster homePet: %v", err)
	}
	if _, err := svc.BringToHome(ctx, c1.ID, homePet.ID); err != nil {
		t.Fatalf("BringToHome: %v", err)
	}

	now := time.Now().UTC()
	var c1BoxMonster monster.MonsterInstance
	for i := 0; i < monster.BaseBoxCapacity; i++ {
		inst := monster.MonsterInstance{
			ID:          id.New(),
			CharacterID: c1.ID,
			MonsterID:   "slime",
			CustomName:  fmt.Sprintf("箱%d", i),
			Location:    monster.LocationBox,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if err := monRepo.Save(ctx, inst); err != nil {
			t.Fatalf("Save c1 box monster %d: %v", i, err)
		}
		if i == 0 {
			c1BoxMonster = inst
		}
	}

	// DepositToBox must fail when box is full
	if _, err := svc.DepositToBox(ctx, c1.ID, homePet.ID); !errors.Is(err, monster.ErrBoxFull) {
		t.Fatalf("DepositToBox on full box: got %v, want %v", err, monster.ErrBoxFull)
	}

	// 2. Home pet must be rejected by Rename, SendMonster, and ReleaseMonster (cannot bypass full box)
	if _, _, err := svc.Rename(ctx, c1.ID, homePet.ID, "改名不可"); !errors.Is(err, monster.ErrInvalidLocation) {
		t.Fatalf("Rename home pet: got %v, want %v", err, monster.ErrInvalidLocation)
	}
	if _, err := svc.SendMonster(ctx, c1.ID, c2.ID, homePet.ID); !errors.Is(err, monster.ErrInvalidLocation) {
		t.Fatalf("SendMonster home pet: got %v, want %v", err, monster.ErrInvalidLocation)
	}
	if _, err := svc.ReleaseMonster(ctx, c1.ID, homePet.ID); !errors.Is(err, monster.ErrInvalidLocation) {
		t.Fatalf("ReleaseMonster home pet: got %v, want %v", err, monster.ErrInvalidLocation)
	}

	storedHome, err := monRepo.FindByID(ctx, homePet.ID)
	if err != nil {
		t.Fatalf("FindByID homePet: %v", err)
	}
	if storedHome.CharacterID != c1.ID || storedHome.Location != monster.LocationHome || storedHome.CustomName != "家スラ" {
		t.Fatalf("homePet mutated in SQL after rejected ops: %+v", storedHome)
	}

	// 3. Unowned monsters (both home and box) must be rejected with ErrForbidden
	if _, _, err := svc.Rename(ctx, c2.ID, homePet.ID, "他家"); !errors.Is(err, monster.ErrForbidden) {
		t.Fatalf("Rename unowned home pet: got %v, want %v", err, monster.ErrForbidden)
	}
	if _, _, err := svc.Rename(ctx, c2.ID, c1BoxMonster.ID, "他箱"); !errors.Is(err, monster.ErrForbidden) {
		t.Fatalf("Rename unowned box monster: got %v, want %v", err, monster.ErrForbidden)
	}
	if _, err := svc.SendMonster(ctx, c2.ID, c1.ID, c1BoxMonster.ID); !errors.Is(err, monster.ErrForbidden) {
		t.Fatalf("SendMonster unowned box monster: got %v, want %v", err, monster.ErrForbidden)
	}
	if _, err := svc.ReleaseMonster(ctx, c2.ID, c1BoxMonster.ID); !errors.Is(err, monster.ErrForbidden) {
		t.Fatalf("ReleaseMonster unowned box monster: got %v, want %v", err, monster.ErrForbidden)
	}

	// 4. Boxed monster succeeds for Rename, SendMonster (c1 -> c2 and c2 -> c1 after freeing a slot), and ReleaseMonster
	renamed, _, err := svc.Rename(ctx, c1.ID, c1BoxMonster.ID, "改名成功")
	if err != nil {
		t.Fatalf("Rename box monster: %v", err)
	}
	if renamed.CustomName != "改名成功" {
		t.Fatalf("Rename custom_name = %q, want %q", renamed.CustomName, "改名成功")
	}

	// Send c1 -> c2 (now c1 box has 49, c2 box has 1)
	if _, err := svc.SendMonster(ctx, c1.ID, c2.ID, c1BoxMonster.ID); err != nil {
		t.Fatalf("SendMonster c1 -> c2: %v", err)
	}
	// Send back c2 -> c1 (covers reverse character lock order)
	if _, err := svc.SendMonster(ctx, c2.ID, c1.ID, c1BoxMonster.ID); err != nil {
		t.Fatalf("SendMonster c2 -> c1: %v", err)
	}
	// Release from c1 box
	if _, err := svc.ReleaseMonster(ctx, c1.ID, c1BoxMonster.ID); err != nil {
		t.Fatalf("ReleaseMonster box monster: %v", err)
	}
	if _, err := monRepo.FindByID(ctx, c1BoxMonster.ID); !errors.Is(err, monster.ErrMonsterNotFound) {
		t.Fatalf("FindByID after release: got %v, want %v", err, monster.ErrMonsterNotFound)
	}
}

func TestMonsterService_SQL_BoxEntryOrder(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	db, charRepo, monRepo, svc := openMonsterTestDB(t)
	homeMemberRepo, err := NewHomeMemberRepository(db)
	if err != nil {
		t.Fatalf("NewHomeMemberRepository: %v", err)
	}
	svc = monster.NewService(
		charRepo,
		monRepo,
		monster.WithTransactionProvider(NewTransactionProvider(db)),
		monster.WithHomeCompanionStore(homeMemberRepo),
	)

	alice, err := CreateTestCharacter(ctx, db, "BoxOrdA")
	if err != nil {
		t.Fatal(err)
	}
	bob, err := CreateTestCharacter(ctx, db, "BoxOrdB")
	if err != nil {
		t.Fatal(err)
	}
	RegisterCharacterCleanup(t, db, alice, bob)

	boxIDs := func(repo *MonsterRepository, charID string) []string {
		t.Helper()
		list, err := repo.ListByCharacterIDAndLocation(ctx, charID, monster.LocationBox)
		if err != nil {
			t.Fatalf("ListByCharacterIDAndLocation(%s): %v", charID, err)
		}
		ids := make([]string, len(list))
		for i, m := range list {
			ids[i] = m.ID
		}
		return ids
	}

	// Same-timestamp entries saved with reverse lexical IDs still keep insertion order across reload.
	sameTime := time.Now().UTC().Truncate(time.Second)
	first := monster.MonsterInstance{
		ID: "zzz-" + id.New()[:28], CharacterID: bob.ID, MonsterID: "slime", CustomName: "先1",
		Location: monster.LocationBox, CreatedAt: sameTime, UpdatedAt: sameTime,
	}
	second := monster.MonsterInstance{
		ID: "aaa-" + id.New()[:28], CharacterID: bob.ID, MonsterID: "goblin", CustomName: "後2",
		Location: monster.LocationBox, CreatedAt: sameTime, UpdatedAt: sameTime,
	}
	if err := monRepo.Save(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := monRepo.Save(ctx, second); err != nil {
		t.Fatal(err)
	}

	// Older Alice monster gifted after Bob's newer monsters appends to Bob's box while preserving ID and CreatedAt.
	olderTime := sameTime.Add(-24 * time.Hour)
	older := monster.MonsterInstance{
		ID: "old-" + id.New()[:28], CharacterID: alice.ID, MonsterID: "dragon", CustomName: "古竜",
		Location: monster.LocationBox, CreatedAt: olderTime, UpdatedAt: olderTime,
	}
	if err := monRepo.Save(ctx, older); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SendMonster(ctx, alice.ID, bob.ID, older.ID); err != nil {
		t.Fatalf("SendMonster alice -> bob: %v", err)
	}

	reloadedRepo, err := NewMonsterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := boxIDs(reloadedRepo, bob.ID), []string{first.ID, second.ID, older.ID}; !slices.Equal(got, want) {
		t.Fatalf("after gift + reload = %v, want %v", got, want)
	}
	storedOlder, err := reloadedRepo.FindByID(ctx, older.ID)
	if err != nil || storedOlder.ID != older.ID || !storedOlder.CreatedAt.Equal(olderTime) {
		t.Fatalf("gifted monster identity/timestamp = %+v, %v", storedOlder, err)
	}

	// Self gift moves selected entry to the end.
	if _, err := svc.SendMonster(ctx, bob.ID, bob.ID, first.ID); err != nil {
		t.Fatalf("SendMonster self: %v", err)
	}
	if got, want := boxIDs(reloadedRepo, bob.ID), []string{second.ID, older.ID, first.ID}; !slices.Equal(got, want) {
		t.Fatalf("after self gift = %v, want %v", got, want)
	}

	// Rename keeps position.
	if _, _, err := svc.Rename(ctx, bob.ID, older.ID, "古改"); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if got, want := boxIDs(reloadedRepo, bob.ID), []string{second.ID, older.ID, first.ID}; !slices.Equal(got, want) {
		t.Fatalf("after rename = %v, want %v", got, want)
	}

	// BringToHome + DepositToBox moves deposited entry to the end; God companion deposit appends too.
	if _, err := svc.BringToHome(ctx, bob.ID, second.ID); err != nil {
		t.Fatalf("BringToHome: %v", err)
	}
	if _, err := svc.DepositToBox(ctx, bob.ID, second.ID); err != nil {
		t.Fatalf("DepositToBox: %v", err)
	}
	compID := id.New()
	if err := homeMemberRepo.AddMember(ctx, god.HomeMember{
		ID: compID, CharacterID: bob.ID, IsNPC: true, Name: "白猫", Icon: "chr/030.gif", Color: "#ffffff", CreatedAt: olderTime,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DepositToBox(ctx, bob.ID, compID); err != nil {
		t.Fatalf("DepositToBox companion: %v", err)
	}
	if got, want := boxIDs(reloadedRepo, bob.ID), []string{older.ID, first.ID, second.ID, compID}; !slices.Equal(got, want) {
		t.Fatalf("after deposits = %v, want %v", got, want)
	}

	// Release preserves remaining order.
	if _, err := svc.ReleaseMonster(ctx, bob.ID, first.ID); err != nil {
		t.Fatalf("ReleaseMonster: %v", err)
	}
	if got, want := boxIDs(reloadedRepo, bob.ID), []string{older.ID, second.ID, compID}; !slices.Equal(got, want) {
		t.Fatalf("after release = %v, want %v", got, want)
	}

	// Self gift at capacity leaves order unchanged.
	for i := len(boxIDs(reloadedRepo, bob.ID)); i < monster.BaseBoxCapacity; i++ {
		if _, err := svc.TameMonster(ctx, bob.ID, "slime", fmt.Sprintf("埋%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	beforeFull := boxIDs(reloadedRepo, bob.ID)
	if _, err := svc.SendMonster(ctx, bob.ID, bob.ID, older.ID); !errors.Is(err, monster.ErrRecipientBoxFull) {
		t.Fatalf("self gift at capacity = %v, want ErrRecipientBoxFull", err)
	}
	if got := boxIDs(reloadedRepo, bob.ID); !slices.Equal(got, beforeFull) {
		t.Fatalf("order changed after full self gift: %v != %v", got, beforeFull)
	}
}

// Dead-man bound per subtest: the per-worker fixtures commit row by row, which alone can exceed 60s under full-suite load.
const monsterStressBudget = 180 * time.Second

func TestMonsterService_SQL_ConcurrencyStress(t *testing.T) {
	db, charRepo, monRepo, svc := openMonsterTestDB(t)
	cfg := GetStressConfig()

	t.Run("SendToSelf", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), monsterStressBudget)
		defer cancel()
		actor, err := CreateTestCharacter(ctx, db, "SelfGift")
		if err != nil {
			t.Fatal(err)
		}
		RegisterCharacterCleanup(t, db, actor)
		inst, err := svc.TameMonster(ctx, actor.ID, "slime", "スラりん")
		if err != nil {
			t.Fatal(err)
		}
		before, err := monRepo.FindByID(ctx, inst.ID)
		if err != nil {
			t.Fatal(err)
		}

		res := RunConcurrentStressTest(t, cfg, func(_, _ int) error {
			_, err := svc.SendMonster(ctx, actor.ID, actor.ID, inst.ID)
			return err
		})
		if res.Failures != 0 {
			t.Fatalf("self-gift failures: %+v", res)
		}
		box, err := monRepo.ListByCharacterIDAndLocation(ctx, actor.ID, monster.LocationBox)
		if err != nil || len(box) != 1 ||
			box[0].ID != before.ID || box[0].CharacterID != before.CharacterID ||
			box[0].MonsterID != before.MonsterID || box[0].CustomName != before.CustomName ||
			box[0].Location != before.Location || !box[0].CreatedAt.Equal(before.CreatedAt) {
			t.Fatalf("box after self gifts = %+v, %v, want identity/created_at of %+v", box, err, before)
		}
	})

	createHighCapChar := func(ctx context.Context, t *testing.T, prefix string) corecharacter.Character {
		t.Helper()
		c, err := CreateTestCharacter(ctx, db, prefix)
		if err != nil {
			t.Fatalf("CreateTestCharacter %s: %v", prefix, err)
		}
		c.JobLevel = 100
		c.OverMonster = 5
		if err := charRepo.Update(ctx, c); err != nil {
			t.Fatalf("Update high-cap character %s: %v", prefix, err)
		}
		return c
	}

	t.Run("SendVsSend", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), monsterStressBudget)
		defer cancel()

		chars := []corecharacter.Character{
			createHighCapChar(ctx, t, "SvS1"),
			createHighCapChar(ctx, t, "SvS2"),
			createHighCapChar(ctx, t, "SvS3"),
		}
		RegisterCharacterCleanup(t, db, chars[0], chars[1], chars[2])

		// Order characters so c2.ID < c1.ID < c3.ID, ensuring c1->c2 (sender > recipient)
		// and c1->c3 (sender < recipient) exercise both ID lock ordering directions.
		if chars[0].ID > chars[1].ID {
			chars[0], chars[1] = chars[1], chars[0]
		}
		if chars[1].ID > chars[2].ID {
			chars[1], chars[2] = chars[2], chars[1]
		}
		if chars[0].ID > chars[1].ID {
			chars[0], chars[1] = chars[1], chars[0]
		}
		c2, c1, c3 := chars[0], chars[1], chars[2]

		totalMonsters := cfg.Workers / 2
		if totalMonsters < 1 {
			totalMonsters = 1
		}

		now := time.Now().UTC()
		monsters := make([]monster.MonsterInstance, totalMonsters)
		for i := range monsters {
			inst := monster.MonsterInstance{
				ID:          id.New(),
				CharacterID: c1.ID,
				MonsterID:   "slime",
				CustomName:  fmt.Sprintf("送%d", i),
				Location:    monster.LocationBox,
				CreatedAt:   now,
				UpdatedAt:   now,
			}
			if err := monRepo.Save(ctx, inst); err != nil {
				t.Fatalf("Save monster %d: %v", i, err)
			}
			monsters[i] = inst
		}

		sentToC2 := make([]atomic.Int32, totalMonsters)
		sentToC3 := make([]atomic.Int32, totalMonsters)
		var forbiddenCount atomic.Int32

		res := RunConcurrentStressTest(t, cfg, func(workerID, op int) error {
			// Pair workers (2k, 2k+1) on the same monster index while alternating target recipients
			idx := (workerID/2 + op) % totalMonsters
			instID := monsters[idx].ID

			if (workerID+op)%2 == 0 {
				_, err := svc.SendMonster(ctx, c1.ID, c2.ID, instID)
				if err == nil {
					sentToC2[idx].Add(1)
					return nil
				}
				if errors.Is(err, monster.ErrForbidden) {
					forbiddenCount.Add(1)
					return nil
				}
				return err
			}

			_, err := svc.SendMonster(ctx, c1.ID, c3.ID, instID)
			if err == nil {
				sentToC3[idx].Add(1)
				return nil
			}
			if errors.Is(err, monster.ErrForbidden) {
				forbiddenCount.Add(1)
				return nil
			}
			return err
		})

		if res.Failures != 0 {
			t.Fatalf("SendVsSend unexpected failures: %+v", res)
		}
		if int64(forbiddenCount.Load()) != res.TotalOps-int64(totalMonsters) {
			t.Fatalf("SendVsSend forbidden rejections = %d, want %d", forbiddenCount.Load(), res.TotalOps-int64(totalMonsters))
		}

		wantC2Count := 0
		wantC3Count := 0
		for i, m := range monsters {
			toC2 := sentToC2[i].Load()
			toC3 := sentToC3[i].Load()
			if toC2+toC3 != 1 {
				t.Fatalf("monster %d (%s) send success count: toC2=%d, toC3=%d, want exactly 1 total", i, m.ID, toC2, toC3)
			}
			wantOwner := c2.ID
			if toC3 == 1 {
				wantOwner = c3.ID
				wantC3Count++
			} else {
				wantC2Count++
			}

			stored, err := monRepo.FindByID(ctx, m.ID)
			if err != nil {
				t.Fatalf("FindByID monster %s: %v", m.ID, err)
			}
			if stored.CharacterID != wantOwner || stored.Location != monster.LocationBox {
				t.Fatalf("monster %s owner/location = (%s, %s), want (%s, box)", m.ID, stored.CharacterID, stored.Location, wantOwner)
			}
		}

		c1Count, err := monRepo.CountByLocation(ctx, c1.ID, monster.LocationBox)
		if err != nil {
			t.Fatalf("CountByLocation c1: %v", err)
		}
		c2Count, err := monRepo.CountByLocation(ctx, c2.ID, monster.LocationBox)
		if err != nil {
			t.Fatalf("CountByLocation c2: %v", err)
		}
		c3Count, err := monRepo.CountByLocation(ctx, c3.ID, monster.LocationBox)
		if err != nil {
			t.Fatalf("CountByLocation c3: %v", err)
		}
		if c1Count != 0 || c2Count != wantC2Count || c3Count != wantC3Count {
			t.Fatalf("final box counts (c1=%d, c2=%d, c3=%d), want (0, %d, %d)", c1Count, c2Count, c3Count, wantC2Count, wantC3Count)
		}
		t.Logf("SendVsSend completed: %d ops in %v (sentToC2=%d, sentToC3=%d, forbidden=%d, 0 deadlocks)",
			res.TotalOps, res.Duration, wantC2Count, wantC3Count, forbiddenCount.Load())
	})

	t.Run("SendVsRelease", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), monsterStressBudget)
		defer cancel()

		sender := createHighCapChar(ctx, t, "SvR1")
		recipient := createHighCapChar(ctx, t, "SvR2")
		RegisterCharacterCleanup(t, db, sender, recipient)

		totalMonsters := cfg.Workers / 2
		if totalMonsters < 1 {
			totalMonsters = 1
		}

		now := time.Now().UTC()
		monsters := make([]monster.MonsterInstance, totalMonsters)
		for i := range monsters {
			inst := monster.MonsterInstance{
				ID:          id.New(),
				CharacterID: sender.ID,
				MonsterID:   "dragon",
				CustomName:  fmt.Sprintf("競%d", i),
				Location:    monster.LocationBox,
				CreatedAt:   now,
				UpdatedAt:   now,
			}
			if err := monRepo.Save(ctx, inst); err != nil {
				t.Fatalf("Save monster %d: %v", i, err)
			}
			monsters[i] = inst
		}

		sentFlags := make([]atomic.Int32, totalMonsters)
		releasedFlags := make([]atomic.Int32, totalMonsters)

		res := RunConcurrentStressTest(t, cfg, func(workerID, op int) error {
			idx := (workerID/2 + op) % totalMonsters
			instID := monsters[idx].ID

			if (workerID+op)%2 == 0 {
				_, err := svc.SendMonster(ctx, sender.ID, recipient.ID, instID)
				if err == nil {
					sentFlags[idx].Add(1)
					return nil
				}
				if errors.Is(err, monster.ErrForbidden) || errors.Is(err, monster.ErrMonsterNotFound) {
					return nil
				}
				return err
			}

			_, err := svc.ReleaseMonster(ctx, sender.ID, instID)
			if err == nil {
				releasedFlags[idx].Add(1)
				return nil
			}
			if errors.Is(err, monster.ErrForbidden) || errors.Is(err, monster.ErrMonsterNotFound) {
				return nil
			}
			return err
		})

		if res.Failures != 0 {
			t.Fatalf("SendVsRelease unexpected failures: %+v", res)
		}

		expectedRecipientCount := 0
		for i, m := range monsters {
			sent := sentFlags[i].Load()
			released := releasedFlags[i].Load()
			if sent+released != 1 {
				t.Fatalf("monster %d (%s) non-exclusive terminal outcome: sent=%d, released=%d", i, m.ID, sent, released)
			}
			stored, err := monRepo.FindByID(ctx, m.ID)
			if sent == 1 {
				expectedRecipientCount++
				if err != nil {
					t.Fatalf("sent monster %s missing in SQL: %v", m.ID, err)
				}
				if stored.CharacterID != recipient.ID || stored.Location != monster.LocationBox {
					t.Fatalf("sent monster %s unexpected state: %+v", m.ID, stored)
				}
			} else {
				if !errors.Is(err, monster.ErrMonsterNotFound) {
					t.Fatalf("released monster %s still present in SQL: %+v (err=%v)", m.ID, stored, err)
				}
			}
		}

		recipientBoxCount, err := monRepo.CountByLocation(ctx, recipient.ID, monster.LocationBox)
		if err != nil {
			t.Fatalf("CountByLocation recipient: %v", err)
		}
		if recipientBoxCount != expectedRecipientCount {
			t.Fatalf("recipient box count = %d, want %d", recipientBoxCount, expectedRecipientCount)
		}
		t.Logf("SendVsRelease completed: %d ops in %v (sent=%d, released=%d)", res.TotalOps, res.Duration, expectedRecipientCount, totalMonsters-expectedRecipientCount)
	})

	t.Run("LastSlotCapacityRace", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), monsterStressBudget)
		defer cancel()

		// The gift limit is the sender's: a high-cap recipient is still full at the senders' base capacity.
		recipient := createHighCapChar(ctx, t, "CapRec")
		senders := make([]corecharacter.Character, cfg.Workers)
		cleanupChars := []corecharacter.Character{recipient}
		for w := 0; w < cfg.Workers; w++ {
			sender, err := CreateTestCharacter(ctx, db, fmt.Sprintf("CapS%d", w))
			if err != nil {
				t.Fatalf("CreateTestCharacter sender %d: %v", w, err)
			}
			senders[w] = sender
			cleanupChars = append(cleanupChars, sender)
		}
		RegisterCharacterCleanup(t, db, cleanupChars...)

		now := time.Now().UTC()
		// Pre-fill recipient box to one below the senders' limit plus 1 home pet
		for i := 0; i < monster.BaseBoxCapacity-1; i++ {
			if err := monRepo.Save(ctx, monster.MonsterInstance{
				ID:          id.New(),
				CharacterID: recipient.ID,
				MonsterID:   "slime",
				CustomName:  fmt.Sprintf("先%d", i),
				Location:    monster.LocationBox,
				CreatedAt:   now,
				UpdatedAt:   now,
			}); err != nil {
				t.Fatalf("Save recipient prefill %d: %v", i, err)
			}
		}
		if err := monRepo.Save(ctx, monster.MonsterInstance{
			ID:          id.New(),
			CharacterID: recipient.ID,
			MonsterID:   "slime",
			CustomName:  "家ペット",
			Location:    monster.LocationHome,
			CreatedAt:   now,
			UpdatedAt:   now,
		}); err != nil {
			t.Fatalf("Save recipient home pet: %v", err)
		}

		contenderMonsters := make([][]monster.MonsterInstance, cfg.Workers)
		for w := 0; w < cfg.Workers; w++ {
			contenderMonsters[w] = make([]monster.MonsterInstance, cfg.OpsPerWorker)
			for op := 0; op < cfg.OpsPerWorker; op++ {
				inst := monster.MonsterInstance{
					ID:          id.New(),
					CharacterID: senders[w].ID,
					MonsterID:   "goblin",
					CustomName:  fmt.Sprintf("枠%d_%d", w, op),
					Location:    monster.LocationBox,
					CreatedAt:   now,
					UpdatedAt:   now,
				}
				if err := monRepo.Save(ctx, inst); err != nil {
					t.Fatalf("Save contender [%d][%d]: %v", w, op, err)
				}
				contenderMonsters[w][op] = inst
			}
		}

		var accepted atomic.Int32
		var rejectedFull atomic.Int32

		res := RunConcurrentStressTest(t, cfg, func(workerID, op int) error {
			_, err := svc.SendMonster(ctx, senders[workerID].ID, recipient.ID, contenderMonsters[workerID][op].ID)
			if err == nil {
				accepted.Add(1)
				return nil
			}
			if errors.Is(err, monster.ErrRecipientBoxFull) {
				rejectedFull.Add(1)
				return nil
			}
			return err
		})

		if res.Failures != 0 {
			t.Fatalf("LastSlotCapacityRace unexpected failures: %+v", res)
		}
		if accepted.Load() != 1 {
			t.Fatalf("accepted into final slot = %d, want 1", accepted.Load())
		}
		if int64(rejectedFull.Load()) != res.TotalOps-1 {
			t.Fatalf("rejectedFull = %d, want %d", rejectedFull.Load(), res.TotalOps-1)
		}

		finalRecipientBox, err := monRepo.CountByLocation(ctx, recipient.ID, monster.LocationBox)
		if err != nil {
			t.Fatalf("CountByLocation recipient: %v", err)
		}
		if finalRecipientBox != monster.BaseBoxCapacity {
			t.Fatalf("recipient final box count = %d, want %d", finalRecipientBox, monster.BaseBoxCapacity)
		}

		totalSenderRemaining := 0
		for w := 0; w < cfg.Workers; w++ {
			c, err := monRepo.CountByLocation(ctx, senders[w].ID, monster.LocationBox)
			if err != nil {
				t.Fatalf("CountByLocation sender %d: %v", w, err)
			}
			totalSenderRemaining += c
		}
		if int64(totalSenderRemaining) != res.TotalOps-1 {
			t.Fatalf("remaining sender monsters = %d, want %d", totalSenderRemaining, res.TotalOps-1)
		}
		t.Logf("LastSlotCapacityRace completed: %d contenders, 1 accepted, %d rejected with ErrRecipientBoxFull in %v",
			res.TotalOps, rejectedFull.Load(), res.Duration)
	})
}

type failingDeleteCompanionStore struct {
	monster.HomeCompanionStore
	err error
}

func (f *failingDeleteCompanionStore) DeleteHomeCompanion(_ context.Context, _, _ string) error {
	return f.err
}

func TestMonsterService_SQL_GodHomeCompanionsAndRollback(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	db, charRepo, monRepo, _ := openMonsterTestDB(t)
	homeMemberRepo, err := NewHomeMemberRepository(db)
	if err != nil {
		t.Fatalf("NewHomeMemberRepository: %v", err)
	}

	c1, err := CreateTestCharacter(ctx, db, "GodMon1")
	if err != nil {
		t.Fatalf("CreateTestCharacter c1: %v", err)
	}
	c2, err := CreateTestCharacter(ctx, db, "GodMon2")
	if err != nil {
		t.Fatalf("CreateTestCharacter c2: %v", err)
	}
	RegisterCharacterCleanup(t, db, c1, c2)

	txProvider := NewTransactionProvider(db)
	svc := monster.NewService(
		charRepo,
		monRepo,
		monster.WithTransactionProvider(txProvider),
		monster.WithHomeCompanionStore(homeMemberRepo),
	)

	now := time.Now().UTC().Truncate(time.Second)
	ortegaID := id.New()
	if err := homeMemberRepo.AddMember(ctx, god.HomeMember{
		ID:          ortegaID,
		CharacterID: c1.ID,
		IsNPC:       true,
		Name:        "オルテガ",
		Icon:        "chr/029.gif",
		Color:       "#ffffff",
		CreatedAt:   now,
	}); err != nil {
		t.Fatalf("AddMember ortega: %v", err)
	}
	nonNPCID := id.New()
	if err := homeMemberRepo.AddMember(ctx, god.HomeMember{
		ID:          nonNPCID,
		CharacterID: c1.ID,
		IsNPC:       false,
		Name:        "同居人",
		Icon:        "chr/001.gif",
		Color:       "#ffffff",
		CreatedAt:   now,
	}); err != nil {
		t.Fatalf("AddMember nonNPC: %v", err)
	}

	// 1. Only is_npc=true members are counted as Home pets or depositable
	summary, err := svc.GetSummary(ctx, c1.ID)
	if err != nil {
		t.Fatalf("GetSummary: %v", err)
	}
	if summary.HomeCount != 1 || len(summary.Monsters) != 1 || summary.Monsters[0].ID != ortegaID {
		t.Fatalf("expected only ortega in summary, got %+v", summary)
	}
	if _, err := svc.DepositToBox(ctx, c1.ID, nonNPCID); !errors.Is(err, monster.ErrMonsterNotFound) {
		t.Fatalf("DepositToBox non-NPC member: got %v, want %v", err, monster.ErrMonsterNotFound)
	}
	if _, err := svc.DepositToBox(ctx, c2.ID, ortegaID); !errors.Is(err, monster.ErrForbidden) {
		t.Fatalf("DepositToBox unowned ortega: got %v, want %v", err, monster.ErrForbidden)
	}

	// Verify repository-level DeleteHomeCompanion scopes by character_id and is_npc=TRUE
	if err := homeMemberRepo.DeleteHomeCompanion(ctx, c2.ID, ortegaID); !errors.Is(err, monster.ErrMonsterNotFound) {
		t.Fatalf("DeleteHomeCompanion with wrong characterID: got %v, want %v", err, monster.ErrMonsterNotFound)
	}
	if err := homeMemberRepo.DeleteHomeCompanion(ctx, c1.ID, nonNPCID); !errors.Is(err, monster.ErrMonsterNotFound) {
		t.Fatalf("DeleteHomeCompanion on is_npc=false resident: got %v, want %v", err, monster.ErrMonsterNotFound)
	}
	membersAfterRejectedDelete, err := homeMemberRepo.FindByCharacterID(ctx, c1.ID)
	if err != nil {
		t.Fatalf("FindByCharacterID after rejected deletes: %v", err)
	}
	if len(membersAfterRejectedDelete) != 2 {
		t.Fatalf("expected both ortega and nonNPC resident intact, got %+v", membersAfterRejectedDelete)
	}

	// 2. Duplicate name collision with Ortega in home_members
	dupBox, err := svc.TameMonster(ctx, c1.ID, "slime", "オルテガ")
	if err != nil {
		t.Fatalf("TameMonster dupBox: %v", err)
	}
	if _, err := svc.BringToHome(ctx, c1.ID, dupBox.ID); !errors.Is(err, monster.ErrDuplicatePetNameAtHome) {
		t.Fatalf("BringToHome colliding with Ortega: got %v, want %v", err, monster.ErrDuplicatePetNameAtHome)
	}

	// 3. Mixed capacity: 1 God companion + 49 character_monsters = box capacity 50 -> 51st rejected with ErrHomeFull
	for i := 1; i < monster.BaseBoxCapacity; i++ {
		m, err := svc.TameMonster(ctx, c1.ID, "slime", fmt.Sprintf("家ペット%d", i))
		if err != nil {
			t.Fatalf("TameMonster %d: %v", i, err)
		}
		if _, err := svc.BringToHome(ctx, c1.ID, m.ID); err != nil {
			t.Fatalf("BringToHome %d: %v", i, err)
		}
	}
	overflowPet, err := svc.TameMonster(ctx, c1.ID, "slime", "家ペット50")
	if err != nil {
		t.Fatalf("TameMonster overflowPet: %v", err)
	}
	if _, err := svc.BringToHome(ctx, c1.ID, overflowPet.ID); !errors.Is(err, monster.ErrHomeFull) {
		t.Fatalf("BringToHome overflow pet: got %v, want %v", err, monster.ErrHomeFull)
	}

	// 4. Full box (50 monsters in box) rejects DepositToBox on Ortega without mutating home_members or character_monsters
	// c1 currently has 2 boxed monsters (dupBox, overflowPet); add 48 more to reach BaseBoxCapacity (50)
	var extraBoxIDs []string
	for i := 1; i <= monster.BaseBoxCapacity-2; i++ {
		bid := id.New()
		extraBoxIDs = append(extraBoxIDs, bid)
		if err := monRepo.Save(ctx, monster.MonsterInstance{
			ID:          bid,
			CharacterID: c1.ID,
			MonsterID:   "slime",
			CustomName:  fmt.Sprintf("箱満%d", i),
			Location:    monster.LocationBox,
			CreatedAt:   now,
			UpdatedAt:   now,
		}); err != nil {
			t.Fatalf("Save extra box monster %d: %v", i, err)
		}
	}
	if _, err := svc.DepositToBox(ctx, c1.ID, ortegaID); !errors.Is(err, monster.ErrBoxFull) {
		t.Fatalf("DepositToBox ortega on full box: got %v, want %v", err, monster.ErrBoxFull)
	}
	if _, err := monRepo.FindByID(ctx, ortegaID); !errors.Is(err, monster.ErrMonsterNotFound) {
		t.Fatalf("expected ortega not in character_monsters after ErrBoxFull, got err=%v", err)
	}
	companionsAfterBoxFull, err := homeMemberRepo.ListHomeCompanions(ctx, c1.ID)
	if err != nil {
		t.Fatalf("ListHomeCompanions after ErrBoxFull: %v", err)
	}
	if len(companionsAfterBoxFull) != 1 || companionsAfterBoxFull[0].ID != ortegaID {
		t.Fatalf("expected ortega still in home_members after ErrBoxFull, got %+v", companionsAfterBoxFull)
	}
	if _, err := svc.ReleaseMonster(ctx, c1.ID, extraBoxIDs[0]); err != nil {
		t.Fatalf("ReleaseMonster to free box slot: %v", err)
	}

	// 5. Mid-transaction storage error after character_monsters.Save rolls back both stores
	simulatedErr := errors.New("simulated home_members delete failure")
	failingSvc := monster.NewService(
		charRepo,
		monRepo,
		monster.WithTransactionProvider(txProvider),
		monster.WithHomeCompanionStore(&failingDeleteCompanionStore{
			HomeCompanionStore: homeMemberRepo,
			err:                simulatedErr,
		}),
	)
	if _, err := failingSvc.DepositToBox(ctx, c1.ID, ortegaID); !errors.Is(err, simulatedErr) {
		t.Fatalf("DepositToBox with failing delete: got %v, want %v", err, simulatedErr)
	}
	if _, err := monRepo.FindByID(ctx, ortegaID); !errors.Is(err, monster.ErrMonsterNotFound) {
		t.Fatalf("expected character_monsters insert to roll back, got err=%v", err)
	}
	companionsAfterRollback, err := homeMemberRepo.ListHomeCompanions(ctx, c1.ID)
	if err != nil {
		t.Fatalf("ListHomeCompanions: %v", err)
	}
	if len(companionsAfterRollback) != 1 || companionsAfterRollback[0].ID != ortegaID {
		t.Fatalf("expected ortega still in home_members after rollback, got %+v", companionsAfterRollback)
	}

	// 5. Successful DepositToBox moves Ortega from home_members to character_monsters (location=box),
	// and BringToHome brings Ortega back to location=home preserving ID, icon, and custom name.
	deposited, err := svc.DepositToBox(ctx, c1.ID, ortegaID)
	if err != nil {
		t.Fatalf("DepositToBox ortega: %v", err)
	}
	if deposited.ID != ortegaID || deposited.CharacterID != c1.ID || deposited.MonsterID != "chr/029.gif" || deposited.CustomName != "オルテガ" || deposited.Location != monster.LocationBox {
		t.Fatalf("unexpected deposited ortega: %+v", deposited)
	}
	companionsAfterDeposit, err := homeMemberRepo.ListHomeCompanions(ctx, c1.ID)
	if err != nil {
		t.Fatalf("ListHomeCompanions after deposit: %v", err)
	}
	if len(companionsAfterDeposit) != 0 {
		t.Fatalf("expected 0 companions in home_members after deposit, got %+v", companionsAfterDeposit)
	}
	remainingMembers, err := homeMemberRepo.FindByCharacterID(ctx, c1.ID)
	if err != nil {
		t.Fatalf("FindByCharacterID after deposit: %v", err)
	}
	if len(remainingMembers) != 1 || remainingMembers[0].ID != nonNPCID || remainingMembers[0].IsNPC {
		t.Fatalf("expected non-NPC resident to remain in home_members, got %+v", remainingMembers)
	}

	broughtHome, err := svc.BringToHome(ctx, c1.ID, ortegaID)
	if err != nil {
		t.Fatalf("BringToHome ortega: %v", err)
	}
	if broughtHome.ID != ortegaID || broughtHome.CharacterID != c1.ID || broughtHome.MonsterID != "chr/029.gif" || broughtHome.CustomName != "オルテガ" || broughtHome.Location != monster.LocationHome {
		t.Fatalf("unexpected broughtHome ortega: %+v", broughtHome)
	}
}

func TestMonsterFixtureCleanup(t *testing.T) {
	observer := OpenTestDB(t)

	ctx := context.Background()
	obsCharRepo, err := NewCharacterRepository(observer)
	if err != nil {
		t.Fatalf("NewCharacterRepository observer: %v", err)
	}
	obsMonRepo, err := NewMonsterRepository(observer)
	if err != nil {
		t.Fatalf("NewMonsterRepository observer: %v", err)
	}
	obsHomeRepo, err := NewHomeMemberRepository(observer)
	if err != nil {
		t.Fatalf("NewHomeMemberRepository observer: %v", err)
	}

	unrelated, err := CreateTestCharacter(ctx, observer, "UnrelMon")
	if err != nil {
		t.Fatalf("CreateTestCharacter unrelated: %v", err)
	}
	RegisterCharacterCleanup(t, observer, unrelated)

	now := time.Now().UTC().Truncate(time.Second)
	unrelatedMon := monster.MonsterInstance{
		ID:          id.New(),
		CharacterID: unrelated.ID,
		MonsterID:   "slime",
		CustomName:  "無関係スラ",
		Location:    monster.LocationBox,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := obsMonRepo.Save(ctx, unrelatedMon); err != nil {
		t.Fatalf("Save unrelated monster: %v", err)
	}
	unrelatedHomeID := id.New()
	if err := obsHomeRepo.AddMember(ctx, god.HomeMember{
		ID:          unrelatedHomeID,
		CharacterID: unrelated.ID,
		IsNPC:       true,
		Name:        "無関係仲間",
		Icon:        "chr/001.gif",
		Color:       "#ffffff",
		CreatedAt:   now,
	}); err != nil {
		t.Fatalf("AddMember unrelated: %v", err)
	}

	seedOwnedFixtures := func(t *testing.T, db *sql.DB, charID string) {
		t.Helper()
		monRepo, err := NewMonsterRepository(db)
		if err != nil {
			t.Fatalf("NewMonsterRepository: %v", err)
		}
		homeRepo, err := NewHomeMemberRepository(db)
		if err != nil {
			t.Fatalf("NewHomeMemberRepository: %v", err)
		}
		if err := monRepo.Save(ctx, monster.MonsterInstance{
			ID:          id.New(),
			CharacterID: charID,
			MonsterID:   "slime",
			CustomName:  "削除スラ",
			Location:    monster.LocationBox,
			CreatedAt:   now,
			UpdatedAt:   now,
		}); err != nil {
			t.Fatalf("Save owned monster: %v", err)
		}
		if err := homeRepo.AddMember(ctx, god.HomeMember{
			ID:          id.New(),
			CharacterID: charID,
			IsNPC:       true,
			Name:        "削除仲間",
			Icon:        "chr/029.gif",
			Color:       "#ffffff",
			CreatedAt:   now,
		}); err != nil {
			t.Fatalf("AddMember owned: %v", err)
		}
	}

	var normalChar, earlyChar corecharacter.Character
	t.Run("normal scope end", func(t *testing.T) {
		db, _, _, _ := openMonsterTestDB(t)
		var err error
		normalChar, err = CreateTestCharacter(ctx, db, "CleanNorm")
		if err != nil {
			t.Fatalf("CreateTestCharacter normal: %v", err)
		}
		RegisterCharacterCleanup(t, db, normalChar)
		seedOwnedFixtures(t, db, normalChar.ID)
	})

	t.Run("early return path", func(t *testing.T) {
		db, _, _, _ := openMonsterTestDB(t)
		var err error
		earlyChar, err = CreateTestCharacter(ctx, db, "CleanEarly")
		if err != nil {
			t.Fatalf("CreateTestCharacter early: %v", err)
		}
		RegisterCharacterCleanup(t, db, earlyChar)
		seedOwnedFixtures(t, db, earlyChar.ID)
		return
	})

	sharedPlayer, err := CreateTestPlayer(ctx, observer)
	if err != nil {
		t.Fatalf("CreateTestPlayer shared: %v", err)
	}
	sharedChar1, err := corecharacter.New("ShrMon1")
	if err != nil {
		t.Fatalf("corecharacter.New sharedChar1: %v", err)
	}
	sharedChar1.PlayerID = sharedPlayer.ID
	if err := obsCharRepo.Save(ctx, sharedChar1); err != nil {
		t.Fatalf("Save sharedChar1: %v", err)
	}
	sharedChar2, err := corecharacter.New("ShrMon2")
	if err != nil {
		t.Fatalf("corecharacter.New sharedChar2: %v", err)
	}
	sharedChar2.PlayerID = sharedPlayer.ID
	if err := obsCharRepo.Save(ctx, sharedChar2); err != nil {
		t.Fatalf("Save sharedChar2: %v", err)
	}
	RegisterCharacterCleanup(t, observer, sharedChar2)

	t.Run("shared player retained while sibling remains", func(t *testing.T) {
		db, _, _, _ := openMonsterTestDB(t)
		RegisterCharacterCleanup(t, db, sharedChar1)
		seedOwnedFixtures(t, db, sharedChar1.ID)
	})

	assertRowCount := func(query, arg string, want int) {
		t.Helper()
		assertFixtureRowCount(t, ctx, observer, query, arg, want)
	}

	for _, c := range []corecharacter.Character{normalChar, earlyChar} {
		assertRowCount("SELECT COUNT(*) FROM characters WHERE id = ?", c.ID, 0)
		assertRowCount("SELECT COUNT(*) FROM character_depots WHERE character_id = ?", c.ID, 0)
		assertRowCount("SELECT COUNT(*) FROM character_monsters WHERE character_id = ?", c.ID, 0)
		assertRowCount("SELECT COUNT(*) FROM home_members WHERE character_id = ?", c.ID, 0)
		assertRowCount("SELECT COUNT(*) FROM players WHERE id = ?", c.PlayerID, 0)
	}

	assertRowCount("SELECT COUNT(*) FROM characters WHERE id = ?", sharedChar1.ID, 0)
	assertRowCount("SELECT COUNT(*) FROM character_depots WHERE character_id = ?", sharedChar1.ID, 0)
	assertRowCount("SELECT COUNT(*) FROM character_monsters WHERE character_id = ?", sharedChar1.ID, 0)
	assertRowCount("SELECT COUNT(*) FROM home_members WHERE character_id = ?", sharedChar1.ID, 0)
	assertRowCount("SELECT COUNT(*) FROM characters WHERE id = ?", sharedChar2.ID, 1)
	assertRowCount("SELECT COUNT(*) FROM players WHERE id = ?", sharedPlayer.ID, 1)

	assertRowCount("SELECT COUNT(*) FROM characters WHERE id = ?", unrelated.ID, 1)
	assertRowCount("SELECT COUNT(*) FROM character_depots WHERE character_id = ?", unrelated.ID, 1)
	assertRowCount("SELECT COUNT(*) FROM character_monsters WHERE id = ?", unrelatedMon.ID, 1)
	assertRowCount("SELECT COUNT(*) FROM home_members WHERE id = ?", unrelatedHomeID, 1)
	assertRowCount("SELECT COUNT(*) FROM players WHERE id = ?", unrelated.PlayerID, 1)

	t.Run("cleanup errors reported", func(t *testing.T) {
		// Intentionally closed before cleanup to verify error reporting.
		brokenDB, err := OpenFromEnvironment()
		if err != nil {
			t.Fatalf("OpenFromEnvironment brokenDB: %v", err)
		}
		if err := brokenDB.Close(); err != nil {
			t.Fatalf("close brokenDB: %v", err)
		}
		spy := &cleanupSpyTB{TB: t}
		RegisterCharacterCleanup(spy, brokenDB, corecharacter.Character{
			ID:       "missing-" + id.New(),
			PlayerID: "missing-" + id.New(),
		})
		for i := len(spy.cleanups) - 1; i >= 0; i-- {
			spy.cleanups[i]()
		}
		if len(spy.errs) == 0 {
			t.Fatal("expected cleanup on closed db to report an error, got 0")
		}
	})
}

type cleanupSpyTB struct {
	testing.TB
	cleanups []func()
	errs     []string
}

func (s *cleanupSpyTB) Helper() {}

func (s *cleanupSpyTB) Cleanup(fn func()) {
	s.cleanups = append(s.cleanups, fn)
}

func (s *cleanupSpyTB) Errorf(format string, args ...any) {
	s.errs = append(s.errs, fmt.Sprintf(format, args...))
}
