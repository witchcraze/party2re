package god_test

import (
	"context"
	"errors"
	"testing"

	"github.com/witchcraze/party2re/internal/casino"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/god"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/testutil/godtest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type fakeJobChanger struct{ err error }

func (f fakeJobChanger) ApplyGrantedJobChange(_ context.Context, char *corecharacter.Character, target string) error {
	if f.err != nil {
		return f.err
	}
	return char.ApplyJobChange(target, 0)
}

type mockCasinoRepo struct {
	coins map[string]int64
}

func (m *mockCasinoRepo) AdjustCoins(_ context.Context, charID string, delta int64) (casino.Account, error) {
	if m.coins == nil {
		m.coins = make(map[string]int64)
	}
	m.coins[charID] += delta
	return casino.Account{CharacterID: charID, Coins: m.coins[charID]}, nil
}

type mockLotteryRepo struct {
	tickets map[string]int
}

func (m *mockLotteryRepo) AddRaffleTickets(_ context.Context, charID string, count int) (int, error) {
	if m.tickets == nil {
		m.tickets = make(map[string]int)
	}
	m.tickets[charID] += count
	return m.tickets[charID], nil
}

type mockGuildRepo struct {
	guilds      map[string]guild.Guild
	members     map[string]guild.Member
	decorations int
}

func (m *mockGuildRepo) MakeGorgeous(ctx context.Context, characterID string) error {
	g, _, err := m.GetByCharacter(ctx, characterID)
	if err != nil {
		return err
	}
	if err := m.UpdateBgimg(ctx, g.ID, "god.gif"); err != nil {
		return err
	}
	m.decorations++
	return nil
}

func (m *mockGuildRepo) GetByCharacter(_ context.Context, charID string) (guild.Guild, guild.Member, error) {
	mem, ok := m.members[charID]
	if !ok {
		return guild.Guild{}, guild.Member{}, guild.ErrCharacterNotInGuild
	}
	g, ok := m.guilds[mem.GuildID]
	if !ok {
		return guild.Guild{}, guild.Member{}, guild.ErrGuildNotFound
	}
	return g, mem, nil
}

func (m *mockGuildRepo) AddPoints(_ context.Context, guildID string, points int64) error {
	g, ok := m.guilds[guildID]
	if !ok {
		return guild.ErrGuildNotFound
	}
	g.Points += points
	m.guilds[guildID] = g
	return nil
}

func (m *mockGuildRepo) UpdateBgimg(_ context.Context, guildID string, bgimg string) error {
	g, ok := m.guilds[guildID]
	if !ok {
		return guild.ErrGuildNotFound
	}
	g.Bgimg = bgimg
	m.guilds[guildID] = g
	return nil
}

type mockHomeMemberRepo struct {
	members map[string][]god.HomeMember
}

func (m *mockHomeMemberRepo) AddMember(_ context.Context, member god.HomeMember) error {
	if m.members == nil {
		m.members = make(map[string][]god.HomeMember)
	}
	m.members[member.CharacterID] = append(m.members[member.CharacterID], member)
	return nil
}

type mockCostumes struct {
	icons map[string]string
}

func (m *mockCostumes) ApplyCostume(_ context.Context, charID, icon string) (func(context.Context) error, error) {
	m.icons[charID] = icon
	return func(context.Context) error { delete(m.icons, charID); return nil }, nil
}

type mockHomeRepo struct {
	bgimgs map[string]string
}

func (m *mockHomeRepo) UpdateHomeWallpaper(_ context.Context, charID string, bgimg string) error {
	if m.bgimgs == nil {
		m.bgimgs = make(map[string]string)
	}
	m.bgimgs[charID] = bgimg
	return nil
}

func setupHeavenService() (*god.Service, *mockCharacterRepo, *mockDepotRepo, *mockCasinoRepo, *mockLotteryRepo, *mockGuildRepo, *mockHomeMemberRepo, *mockCostumes, *mockHomeRepo) {
	charRepo := newMockCharacterRepo()
	depotRepo := newMockDepotRepo()
	casinoRepo := &mockCasinoRepo{coins: make(map[string]int64)}
	lotteryRepo := &mockLotteryRepo{tickets: make(map[string]int)}
	guildRepo := &mockGuildRepo{
		guilds:  make(map[string]guild.Guild),
		members: make(map[string]guild.Member),
	}
	homeMemberRepo := &mockHomeMemberRepo{members: make(map[string][]god.HomeMember)}
	costumes := &mockCostumes{icons: make(map[string]string)}
	homeRepo := &mockHomeRepo{bgimgs: make(map[string]string)}

	svc, _ := god.NewService(
		charRepo, godtest.WithStubs(),
		god.WithDepotRepository(depotRepo),
		god.WithCasinoRepository(casinoRepo),
		god.WithLotteryRepository(lotteryRepo),
		god.WithGuildRepository(guildRepo),
		god.WithHomeMemberRepository(homeMemberRepo),
		god.WithCostumeApplier(costumes),
		god.WithHomeRepository(homeRepo),
		god.WithJobChanger(fakeJobChanger{}),
		god.WithTransactionProvider(txtest.Passthrough{}),
	)

	charRepo.admit = god.RealmHeaven
	return svc, charRepo, depotRepo, casinoRepo, lotteryRepo, guildRepo, homeMemberRepo, costumes, homeRepo
}

func TestGod_HeavenWishResultMatchesCatalog(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name      string
		level     int
		overLevel bool
	}{
		{"normal level limit", 99, false},
		{"raised level limit", 100, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo, _, _, _, _, _, _, _ := setupHeavenService()
			char := corecharacter.Character{ID: "hero", Name: "Hero", JobID: "job-01", Level: tc.level, OverLevel: tc.overLevel}
			repo.characters[char.ID] = char
			wishes, err := svc.GetWishes(ctx, char.ID, god.RealmHeaven)
			if err != nil {
				t.Fatal(err)
			}
			for _, listed := range wishes {
				t.Run(listed.ID, func(t *testing.T) {
					repo.characters[char.ID] = char
					res, err := svc.GrantWish(ctx, char.ID, listed.ID)
					if err != nil {
						t.Fatal(err)
					}
					want := listed
					refused := listed.ID == god.WishLover || (listed.ID == god.WishStats && tc.overLevel)
					if !refused {
						want.Available = true
					}
					if res.Refused != refused || res.Wish != want {
						t.Errorf("got wish %+v (refused=%v), want %+v (refused=%v)", res.Wish, res.Refused, want, refused)
					}
				})
			}
		})
	}
}

func TestGod_HeavenWishes_AllCatalog(t *testing.T) {
	ctx := context.Background()

	t.Run("wish_stats adds 40 to all stats and rejects if OverLevel", func(t *testing.T) {
		svc, charRepo, _, _, _, _, _, _, _ := setupHeavenService()
		char := corecharacter.Character{
			ID: "char-stats", Name: "Hero",
			Stats: corecharacter.Stats{
				MaxHP: 100, HP: 50, MaxMP: 50, MP: 20, Attack: 30, Defense: 25, Agility: 20,
			},
		}
		charRepo.characters[char.ID] = char

		res, err := svc.GrantWish(ctx, char.ID, god.WishStats)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Character.Stats.MaxHP != 140 || res.Character.Stats.HP != 50 {
			t.Errorf("expected HP 50/140, got %d/%d", res.Character.Stats.HP, res.Character.Stats.MaxHP)
		}
		if res.Character.Stats.MaxMP != 90 || res.Character.Stats.MP != 20 {
			t.Errorf("expected MP 20/90, got %d/%d", res.Character.Stats.MP, res.Character.Stats.MaxMP)
		}
		if res.Character.Stats.Attack != 70 || res.Character.Stats.Defense != 65 || res.Character.Stats.Agility != 60 {
			t.Errorf("unexpected stats: %+v", res.Character.Stats)
		}
		if res.Character.GodVisit != "" {
			t.Errorf("expected the granted wish to end the visit, got %q", res.Character.GodVisit)
		}

		// Refuse if OverLevel
		char.OverLevel = true
		charRepo.characters[char.ID] = char
		if res, err := svc.GrantWish(ctx, char.ID, god.WishStats); err != nil || !res.Refused {
			t.Errorf("expected refusal for OverLevel, got %+v %v", res, err)
		}
	})

	t.Run("wish_sp adds 50 SP", func(t *testing.T) {
		svc, charRepo, _, _, _, _, _, _, _ := setupHeavenService()
		char := corecharacter.Character{ID: "char-sp", Name: "Mage", SP: 10}
		charRepo.characters[char.ID] = char

		res, err := svc.GrantWish(ctx, char.ID, god.WishSP)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Character.SP != 60 {
			t.Errorf("expected SP 60, got %d", res.Character.SP)
		}
		if res.Character.GodVisit != "" {
			t.Errorf("expected the granted wish to end the visit, got %q", res.Character.GodVisit)
		}
	})

	t.Run("wish_money adds 100000 G", func(t *testing.T) {
		svc, charRepo, _, _, _, _, _, _, _ := setupHeavenService()
		char := corecharacter.Character{ID: "char-money", Name: "Merchant", Money: 500}
		charRepo.characters[char.ID] = char

		res, err := svc.GrantWish(ctx, char.ID, god.WishMoney)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Character.Money != 100500 {
			t.Errorf("expected Money 100500, got %d", res.Character.Money)
		}
		if res.Character.GodVisit != "" {
			t.Errorf("expected the granted wish to end the visit, got %q", res.Character.GodVisit)
		}
	})

	t.Run("wish_casino_coins adds 50000 coins", func(t *testing.T) {
		svc, charRepo, _, casinoRepo, _, _, _, _, _ := setupHeavenService()
		char := corecharacter.Character{ID: "char-casino", Name: "Gambler"}
		charRepo.characters[char.ID] = char

		res, err := svc.GrantWish(ctx, char.ID, god.WishCasinoCoins)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if casinoRepo.coins[char.ID] != 50000 {
			t.Errorf("expected 50000 casino coins, got %d", casinoRepo.coins[char.ID])
		}
		if res.Character.GodVisit != "" {
			t.Errorf("expected the granted wish to end the visit, got %q", res.Character.GodVisit)
		}
	})

	t.Run("wish_small_medals adds 20 medals", func(t *testing.T) {
		svc, charRepo, _, _, _, _, _, _, _ := setupHeavenService()
		char := corecharacter.Character{ID: "char-medals", Name: "Collector", SmallMedals: 5}
		charRepo.characters[char.ID] = char

		res, err := svc.GrantWish(ctx, char.ID, god.WishSmallMedals)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Character.SmallMedals != 25 {
			t.Errorf("expected SmallMedals 25, got %d", res.Character.SmallMedals)
		}
		if res.Character.GodVisit != "" {
			t.Errorf("expected the granted wish to end the visit, got %q", res.Character.GodVisit)
		}
	})

	t.Run("wish_lottery_tickets adds 1000 tickets", func(t *testing.T) {
		svc, charRepo, _, _, lotteryRepo, _, _, _, _ := setupHeavenService()
		char := corecharacter.Character{ID: "char-lottery", Name: "Lucky"}
		charRepo.characters[char.ID] = char

		res, err := svc.GrantWish(ctx, char.ID, god.WishLotteryTickets)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if lotteryRepo.tickets[char.ID] != 1000 {
			t.Errorf("expected 1000 raffle tickets, got %d", lotteryRepo.tickets[char.ID])
		}
		if res.Character.GodVisit != "" {
			t.Errorf("expected the granted wish to end the visit, got %q", res.Character.GodVisit)
		}
	})

	t.Run("wish_guild_rank and wish_guild_gorgeous affect only a guild member", func(t *testing.T) {
		svc, charRepo, _, _, _, guildRepo, _, _, _ := setupHeavenService()
		char := corecharacter.Character{ID: "char-guild", Name: "GuildMaster"}
		charRepo.characters[char.ID] = char

		// Without guild: granted with no effect (god.cgi:38,46)
		for _, wish := range []string{god.WishGuildRank, god.WishGuildGorgeous} {
			charRepo.characters[char.ID] = char
			res, err := svc.GrantWish(ctx, char.ID, wish)
			if err != nil || res.Refused || res.Character.GodVisit != "" || len(guildRepo.guilds) != 0 || guildRepo.decorations != 0 {
				t.Errorf("%s without guild: %+v %v", wish, res, err)
			}
		}
		charRepo.characters[char.ID] = char

		// Join guild
		guildRepo.guilds["guild-1"] = guild.Guild{ID: "guild-1", Name: "Test Guild", Points: 200}
		guildRepo.members[char.ID] = guild.Member{GuildID: "guild-1", CharacterID: char.ID}

		// Rank up wish
		res, err := svc.GrantWish(ctx, char.ID, god.WishGuildRank)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if guildRepo.guilds["guild-1"].Points != 1200 {
			t.Errorf("expected 1200 guild points, got %d", guildRepo.guilds["guild-1"].Points)
		}
		if res.Character.GodVisit != "" {
			t.Errorf("expected the granted wish to end the visit, got %q", res.Character.GodVisit)
		}

		// Gorgeous wish
		res, err = svc.GrantWish(ctx, char.ID, god.WishGuildGorgeous)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if guildRepo.guilds["guild-1"].Bgimg != "god.gif" {
			t.Errorf("expected god.gif guild bgimg, got %s", guildRepo.guilds["guild-1"].Bgimg)
		}
		if guildRepo.decorations != 1 {
			t.Errorf("expected one gold medal decoration, got %d", guildRepo.decorations)
		}
	})

	t.Run("wish_refresh only reduces fatigue by 150% and keeps HP and MP", func(t *testing.T) {
		svc, charRepo, _, _, _, _, _, _, _ := setupHeavenService()
		char := corecharacter.Character{
			ID: "char-refresh", Name: "Tired",
			Tired: 80,
			Stats: corecharacter.Stats{MaxHP: 300, HP: 10, MaxMP: 150, MP: 0},
		}
		charRepo.characters[char.ID] = char

		res, err := svc.GrantWish(ctx, char.ID, god.WishRefresh)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Character.Stats.HP != 10 || res.Character.Stats.MP != 0 {
			t.Errorf("expected unchanged HP/MP (10/0), got %d/%d", res.Character.Stats.HP, res.Character.Stats.MP)
		}
		if res.Character.Tired != -70 {
			t.Errorf("expected Tired -70 (80 - 150), got %d", res.Character.Tired)
		}
		if stored := charRepo.characters[char.ID]; stored.Stats.HP != 10 || stored.Stats.MP != 0 || stored.Tired != -70 {
			t.Errorf("expected persisted Tired -70 and HP/MP 10/0, got %d and %d/%d", stored.Tired, stored.Stats.HP, stored.Stats.MP)
		}
		if res.Character.GodVisit != "" {
			t.Errorf("expected the granted wish to end the visit, got %q", res.Character.GodVisit)
		}
	})

	t.Run("wish_all_orbs gives all 6 standard orbs and replaces existing state", func(t *testing.T) {
		cases := []struct {
			name       string
			initialOrb string
		}{
			{name: "empty initial", initialOrb: ""},
			{name: "partial initial", initialOrb: "sb"},
			{name: "all orbs initial", initialOrb: "srbgyp"},
			{name: "awakened Ramia initial", initialOrb: "G"},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				svc, charRepo, _, _, _, _, _, _, _ := setupHeavenService()
				char := corecharacter.Character{ID: "char-orbs", Name: "OrbHunter", Orb: tc.initialOrb}
				charRepo.characters[char.ID] = char

				res, err := svc.GrantWish(ctx, char.ID, god.WishAllOrbs)
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if !res.Character.HasAllOrbs() {
					t.Errorf("expected character to have all orbs, got %s", res.Character.Orb)
				}
				if res.Character.IsRamiaAwakened() {
					t.Errorf("expected character not to be awakened, got %s", res.Character.Orb)
				}
				if res.Character.Orb != "srbgyp" {
					t.Errorf("expected orb to be %q, got %q", "srbgyp", res.Character.Orb)
				}
				if res.Character.GodVisit != "" {
					t.Errorf("expected the granted wish to end the visit, got %q", res.Character.GodVisit)
				}
			})
		}
	})

	t.Run("wish_celestial_dragon changes job to job-70 and rejects if already job-70", func(t *testing.T) {
		svc, charRepo, _, _, _, _, _, _, _ := setupHeavenService()
		char := corecharacter.Character{
			ID: "char-dragon", Name: "Warrior", JobID: "job-01",
			Stats: corecharacter.Stats{MaxHP: 200, HP: 200, Attack: 80, Defense: 60, Agility: 40},
		}
		charRepo.characters[char.ID] = char

		res, err := svc.GrantWish(ctx, char.ID, god.WishCelestialDragon)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Character.JobID != "job-70" {
			t.Errorf("expected job-70, got %s", res.Character.JobID)
		}
		if res.Character.OverLevel != false {
			t.Errorf("expected OverLevel false, got %v", res.Character.OverLevel)
		}
		if res.Character.GodVisit != "" {
			t.Errorf("expected the granted wish to end the visit, got %q", res.Character.GodVisit)
		}

		// Refuse if already job-70
		if res, err := svc.GrantWish(ctx, char.ID, god.WishCelestialDragon); err != nil || !res.Refused || res.Character.JobID != "job-70" {
			t.Errorf("expected refusal for existing job-70, got %+v %v", res, err)
		}
	})

	t.Run("wish_celestial_dragon preserves OverLevel true", func(t *testing.T) {
		svc, charRepo, _, _, _, _, _, _, _ := setupHeavenService()
		char := corecharacter.Character{
			ID:        "char-celestial-overlevel",
			Name:      "AscendedHero",
			JobID:     "job-01",
			Level:     99,
			OverLevel: true,
			Stats:     corecharacter.Stats{MaxHP: 500, MaxMP: 300, HP: 500, MP: 300, Attack: 200, Defense: 150, Agility: 180},
		}
		charRepo.characters[char.ID] = char

		res, err := svc.GrantWish(ctx, char.ID, god.WishCelestialDragon)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Character.JobID != "job-70" {
			t.Errorf("expected job-70, got %s", res.Character.JobID)
		}
		if !res.Character.OverLevel {
			t.Errorf("expected OverLevel true to be preserved, got %v", res.Character.OverLevel)
		}
		if res.Character.Level != 1 {
			t.Errorf("expected Level 1, got %d", res.Character.Level)
		}
		if res.Character.Experience != 0 {
			t.Errorf("expected Experience 0, got %d", res.Character.Experience)
		}
		if res.Character.Stats.MaxHP != 250 {
			t.Errorf("expected MaxHP 250, got %d", res.Character.Stats.MaxHP)
		}
	})

	t.Run("wish_celestial_dragon leaves character unsaved when job records fail", func(t *testing.T) {
		charRepo := newMockCharacterRepo()
		charRepo.admit = god.RealmHeaven
		sentinel := errors.New("job records failed")
		svc, _ := god.NewService(charRepo, godtest.WithStubs(), god.WithJobChanger(fakeJobChanger{err: sentinel}), god.WithTransactionProvider(txtest.Passthrough{}))
		char := corecharacter.Character{ID: "char-celestial-fail", JobID: "job-01", Level: 50}
		charRepo.characters[char.ID] = char

		if _, err := svc.GrantWish(ctx, char.ID, god.WishCelestialDragon); !errors.Is(err, sentinel) {
			t.Fatalf("expected job record error, got %v", err)
		}
		if got := charRepo.characters[char.ID]; got.JobID != "job-01" || got.Level != 50 {
			t.Errorf("character saved despite failure: %+v", got)
		}
	})

	t.Run("wish_god_of_new_world changes the appearance and home wallpaper", func(t *testing.T) {
		svc, charRepo, _, _, _, _, _, costumes, homeRepo := setupHeavenService()
		char := corecharacter.Character{ID: "char-god-new-world", Name: "Light"}
		charRepo.characters[char.ID] = char

		res, err := svc.GrantWish(ctx, char.ID, god.WishGodOfNewWorld)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if costumes.icons[char.ID] != "chr_052" {
			t.Errorf("expected appearance chr_052, got %s", costumes.icons[char.ID])
		}
		if homeRepo.bgimgs[char.ID] != "god.gif" {
			t.Errorf("expected home bgimg god.gif, got %s", homeRepo.bgimgs[char.ID])
		}
		if res.Character.GodVisit != "" {
			t.Errorf("expected the granted wish to end the visit, got %q", res.Character.GodVisit)
		}
	})

	t.Run("wish_ortega and wish_cat add home members", func(t *testing.T) {
		svc, charRepo, _, _, _, _, homeMemberRepo, _, _ := setupHeavenService()
		char := corecharacter.Character{ID: "char-family", Name: "Hero"}
		charRepo.characters[char.ID] = char

		// Ortega
		res, err := svc.GrantWish(ctx, char.ID, god.WishOrtega)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(homeMemberRepo.members[char.ID]) != 1 || homeMemberRepo.members[char.ID][0].Name != "オルテガ" {
			t.Errorf("expected オルテガ home member, got %+v", homeMemberRepo.members[char.ID])
		}
		if res.Character.GodVisit != "" {
			t.Errorf("expected the granted wish to end the visit, got %q", res.Character.GodVisit)
		}

		// Cat
		_, err = svc.GrantWish(ctx, char.ID, god.WishCat)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(homeMemberRepo.members[char.ID]) != 2 {
			t.Fatalf("expected 2 home members, got %d", len(homeMemberRepo.members[char.ID]))
		}

		// The maid wish adds another maid on every request (no repeat limit, #2107)
		for i := 3; i <= 4; i++ {
			res, err = svc.GrantWish(ctx, char.ID, god.WishSecretMaid)
			if err != nil {
				t.Fatalf("maid wish %d: unexpected error: %v", i, err)
			}
			members := homeMemberRepo.members[char.ID]
			if len(members) != i {
				t.Fatalf("expected %d home members, got %+v", i, members)
			}
			if m := members[i-1]; m.Name != "メイド" || m.Icon != "chr_026" || !m.IsNPC {
				t.Errorf("expected an NPC メイド with chr_026, got %+v", m)
			}
			want := god.Wish{
				ID: god.WishSecretMaid, Name: "家にメイドを迎えたい", Realm: god.RealmHeaven,
				Description: "お世話係", Available: true,
			}
			if res.Refused || res.Wish != want {
				t.Errorf("got wish %+v (refused=%v), want %+v granted", res.Wish, res.Refused, want)
			}
		}
	})

	t.Run("wish_erotic_book and wish_alchemy_recipe deliver items to depot", func(t *testing.T) {
		svc, charRepo, depotRepo, _, _, _, _, _, _ := setupHeavenService()
		char := corecharacter.Character{ID: "char-items", Name: "Scholar"}
		charRepo.characters[char.ID] = char

		// Erotic book -> depot
		res, err := svc.GrantWish(ctx, char.ID, god.WishEroticBook)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		dep := depotRepo.depots[char.ID]
		if len(dep.Items) != 1 || dep.Items[0].DefinitionID != "item-058" {
			t.Errorf("expected item-058 in depot, got %+v", dep.Items)
		}
		if res.Character.GodVisit != "" {
			t.Errorf("expected the granted wish to end the visit, got %q", res.Character.GodVisit)
		}

		// Alchemy recipe -> depot
		_, err = svc.GrantWish(ctx, char.ID, god.WishAlchemyRecipe)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		dep = depotRepo.depots[char.ID]
		if len(dep.Items) != 2 {
			t.Fatalf("expected 2 items in depot, got %d", len(dep.Items))
		}
		if dep.Items[1].DefinitionID != "item-128" && dep.Items[1].DefinitionID != "item-129" {
			t.Errorf("expected item-128 or item-129 in depot, got %s", dep.Items[1].DefinitionID)
		}
	})

	t.Run("wish_lover gives joke rejection and does not teleport", func(t *testing.T) {
		svc, charRepo, _, _, _, _, _, _, _ := setupHeavenService()
		char := corecharacter.Character{ID: "char-lover", Name: "Lonely"}
		charRepo.characters[char.ID] = char

		res, err := svc.GrantWish(ctx, char.ID, god.WishLover)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Character.GodVisit != string(god.RealmHeaven) {
			t.Errorf("expected the refused wish to keep the visit, got %q", res.Character.GodVisit)
		}
	})
}
