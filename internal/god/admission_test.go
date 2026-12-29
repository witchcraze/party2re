package god_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/casino"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/god"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/godtest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

var errCasinoSave = errors.New("casino save failed")

type failingCasino struct{}

func (failingCasino) AdjustCoins(context.Context, string, int64) (casino.Account, error) {
	return casino.Account{}, errCasinoSave
}

func TestGod_GrantWish_Admission(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name    string
		visit   string
		wish    string
		casino  god.CasinoRepository
		wantErr error
		// wantVisit is the stored visit afterwards; wantMoney the stored gold.
		wantVisit string
		wantMoney int
	}{
		{"no visit", "", god.WishMoney, nil, god.ErrNotAdmitted, "", 0},
		// The visit decides the realm, so an Underworld wish is unknown in Heaven.
		{"other realm wish", corecharacter.GodVisitHeaven, god.WishExpandDepot, nil, god.ErrWishNotFound, corecharacter.GodVisitHeaven, 0},
		{"granted ends visit", corecharacter.GodVisitHeaven, god.WishMoney, nil, nil, "", 100000},
		{"unmet requirement keeps visit", corecharacter.GodVisitHeaven, god.WishLimitBreakLevel, nil, god.ErrWishRequirement, corecharacter.GodVisitHeaven, 0},
		{"lover keeps visit", corecharacter.GodVisitHeaven, god.WishLover, nil, nil, corecharacter.GodVisitHeaven, 0},
		{"dependency failure keeps visit", corecharacter.GodVisitHeaven, god.WishCasinoCoins, failingCasino{}, errCasinoSave, corecharacter.GodVisitHeaven, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := newMockCharacterRepo()
			repo.characters["c"] = corecharacter.Character{ID: "c", Name: "Hero", GodVisit: tc.visit}
			var memories []string
			opts := []god.Option{
				god.WithTransactionProvider(txtest.Passthrough{}),
				god.WithMemoryRecorder(func(_ context.Context, id string, kind corecharacter.MemoryKind, content string) error {
					memories = append(memories, id+"|"+string(kind)+"|"+content)
					return nil
				}),
			}
			if tc.casino != nil {
				opts = append(opts, god.WithCasinoRepository(tc.casino))
			}
			svc, err := god.NewService(repo, append([]god.Option{godtest.WithStubs()}, opts...)...)
			if err != nil {
				t.Fatal(err)
			}
			_, err = svc.GrantWish(ctx, "c", tc.wish)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if c := repo.characters["c"]; c.GodVisit != tc.wantVisit || c.Money != tc.wantMoney {
				t.Fatalf("stored visit=%q money=%d, want %q/%d", c.GodVisit, c.Money, tc.wantVisit, tc.wantMoney)
			}
			// Only a granted wish is a milestone (god.cgi negau).
			var wantMemories []string
			if tc.wantErr == nil && tc.wantVisit == "" {
				wantMemories = []string{"c|wish|Heroは神に「旅の資金をください」と願い、聞き届けられた。"}
			}
			if !slices.Equal(memories, wantMemories) {
				t.Fatalf("memories = %q, want %q", memories, wantMemories)
			}
			if tc.wantErr == nil && tc.wantVisit == "" {
				if _, err := svc.GrantWish(ctx, "c", tc.wish); !errors.Is(err, god.ErrNotAdmitted) {
					t.Fatalf("second wish err = %v, want ErrNotAdmitted", err)
				}
			}
		})
	}
}

func TestGod_GrantWish_Integration_ConcurrentDoubleSubmit(t *testing.T) {
	db := database.OpenTestDB(t)
	ctx := context.Background()
	c, err := database.CreateTestCharacter(ctx, db, "GodDouble")
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, db, c)
	repo, err := database.NewCharacterRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	c.GodVisit = corecharacter.GodVisitHeaven
	if err := repo.Update(ctx, c); err != nil {
		t.Fatal(err)
	}
	svc, err := god.NewService(repo, godtest.WithStubs(), god.WithTransactionProvider(database.NewTransactionProvider(db)))
	if err != nil {
		t.Fatal(err)
	}

	wish := func() error {
		_, err := svc.GrantWish(ctx, c.ID, god.WishMoney)
		return err
	}
	errs := testutil.RunRace(wish, wish)
	granted := 0
	for _, err := range errs {
		switch {
		case err == nil:
			granted++
		case !errors.Is(err, god.ErrNotAdmitted):
			t.Fatalf("unexpected error: %v", err)
		}
	}
	after, err := repo.FindByID(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if granted != 1 || after.Money != c.Money+100000 || after.GodVisit != "" {
		t.Fatalf("granted=%d money=%d visit=%q, want 1, %d, empty", granted, after.Money, after.GodVisit, c.Money+100000)
	}
}

func TestNewService_RequiresDependencies(t *testing.T) {
	if _, err := god.NewService(newMockCharacterRepo(), godtest.WithStubs()); err != nil {
		t.Fatal(err)
	}
	for name, drop := range map[string]god.Option{
		"transactions": god.WithTransactionProvider(nil),
		"depot":        god.WithDepotRepository(nil),
		"casino":       god.WithCasinoRepository(nil),
		"lottery":      god.WithLotteryRepository(nil),
		"guild":        god.WithGuildRepository(nil),
		"home members": god.WithHomeMemberRepository(nil),
		"home":         god.WithHomeRepository(nil),
		"costume":      god.WithCostumeApplier(nil),
		"jobs":         god.WithJobChanger(nil),
		"memories":     god.WithMemoryRecorder(nil),
	} {
		if _, err := god.NewService(newMockCharacterRepo(), godtest.WithStubs(), drop); !errors.Is(err, god.ErrNilDependency) {
			t.Errorf("without %s: err = %v, want %v", name, err, god.ErrNilDependency)
		}
	}
	if _, err := god.NewService(nil, godtest.WithStubs()); !errors.Is(err, god.ErrNilDependency) {
		t.Errorf("without characters: err = %v, want %v", err, god.ErrNilDependency)
	}
}

func TestGod_ForfeitVisit(t *testing.T) {
	repo := newMockCharacterRepo()
	repo.characters["c"] = corecharacter.Character{ID: "c", GodVisit: corecharacter.GodVisitUnderworld, Money: 7}
	svc, err := god.NewService(repo, godtest.WithStubs(), god.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 { // a second forfeit is a no-op
		if err := svc.ForfeitVisit(context.Background(), "c"); err != nil {
			t.Fatal(err)
		}
	}
	if c := repo.characters["c"]; c.GodVisit != "" || c.Money != 7 {
		t.Fatalf("stored %+v, want only the visit cleared", c)
	}
	if _, err := svc.GrantWish(context.Background(), "c", god.WishExpandDepot); !errors.Is(err, god.ErrNotAdmitted) {
		t.Fatalf("wish after forfeit: %v", err)
	}
}

// failingGuilds fails every membership read, unlike "not in a guild".
type failingGuilds struct{ mockGuildRepo }

var errGuildRead = errors.New("guild read failed")

func (failingGuilds) GetByCharacter(context.Context, string) (guild.Guild, guild.Member, error) {
	return guild.Guild{}, guild.Member{}, errGuildRead
}

func (failingGuilds) MakeGorgeous(context.Context, string) error {
	return errGuildRead
}

func TestGod_GuildReadFailureIsNotNoGuild(t *testing.T) {
	ctx := context.Background()
	repo := newMockCharacterRepo()
	repo.characters["c"] = corecharacter.Character{ID: "c", Level: 99, GodVisit: corecharacter.GodVisitHeaven}
	svc, err := god.NewService(repo, godtest.WithStubs(), god.WithTransactionProvider(txtest.Passthrough{}), god.WithGuildRepository(&failingGuilds{}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetWishes(ctx, "c", god.RealmHeaven); !errors.Is(err, errGuildRead) {
		t.Fatalf("GetWishes err = %v", err)
	}
	for _, wish := range []string{god.WishGuildRank, god.WishGuildGorgeous} {
		if _, err := svc.GrantWish(ctx, "c", wish); !errors.Is(err, errGuildRead) || errors.Is(err, god.ErrWishRequirement) {
			t.Fatalf("%s err = %v", wish, err)
		}
		if repo.characters["c"].GodVisit != corecharacter.GodVisitHeaven {
			t.Fatal("failed grant ended the visit")
		}
	}
}

func TestGod_CanEnterRealm(t *testing.T) {
	for _, tc := range []struct {
		visit          string
		wantHeaven     bool
		wantUnderworld bool
	}{
		{corecharacter.GodVisitHeaven, true, false},
		{corecharacter.GodVisitUnderworld, false, true},
		{"", false, false},
		{"other", false, false},
	} {
		c := corecharacter.Character{GodVisit: tc.visit}
		if got := god.CanEnterHeaven(c); got != tc.wantHeaven {
			t.Errorf("CanEnterHeaven(%q) = %t, want %t", tc.visit, got, tc.wantHeaven)
		}
		if got := god.CanEnterUnderworld(c); got != tc.wantUnderworld {
			t.Errorf("CanEnterUnderworld(%q) = %t, want %t", tc.visit, got, tc.wantUnderworld)
		}
	}
}

type failingCharacters struct {
	*mockCharacterRepo
	readErr error
}

func (f failingCharacters) FindByID(context.Context, string) (corecharacter.Character, error) {
	return corecharacter.Character{}, f.readErr
}

func (f failingCharacters) FindByIDForUpdate(context.Context, string) (corecharacter.Character, error) {
	return corecharacter.Character{}, f.readErr
}

func TestGod_CharacterReadErrors(t *testing.T) {
	ctx := context.Background()
	cause := errors.New("db down")
	calls := []struct {
		name string
		run  func(*god.Service) error
	}{
		{"GetWishes", func(s *god.Service) error { _, err := s.GetWishes(ctx, "missing", god.RealmHeaven); return err }},
		{"GrantWish", func(s *god.Service) error { _, err := s.GrantWish(ctx, "missing", god.WishMoney); return err }},
		{"ForfeitVisit", func(s *god.Service) error { return s.ForfeitVisit(ctx, "missing") }},
	}

	for _, tc := range calls {
		t.Run(tc.name+"/missing", func(t *testing.T) {
			svc, err := god.NewService(newMockCharacterRepo(), godtest.WithStubs(), god.WithTransactionProvider(txtest.Passthrough{}))
			if err != nil {
				t.Fatal(err)
			}
			if err := tc.run(svc); !errors.Is(err, corecharacter.ErrNotFound) {
				t.Fatalf("err = %v, want %v", err, corecharacter.ErrNotFound)
			}
		})
		t.Run(tc.name+"/failure", func(t *testing.T) {
			repo := failingCharacters{mockCharacterRepo: newMockCharacterRepo(), readErr: cause}
			svc, err := god.NewService(repo, godtest.WithStubs(), god.WithTransactionProvider(txtest.Passthrough{}))
			if err != nil {
				t.Fatal(err)
			}
			err = tc.run(svc)
			if !errors.Is(err, cause) || errors.Is(err, corecharacter.ErrNotFound) {
				t.Fatalf("err = %v, want %v and not %v", err, cause, corecharacter.ErrNotFound)
			}
		})
	}
}
