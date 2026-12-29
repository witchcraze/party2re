package guild_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/unicode/norm"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/testutil/socialtest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type mockGuildRepo struct {
	createGuildFn            func(ctx context.Context, g guild.Guild, creator guild.Member, fee int) (guild.Guild, guild.Member, corecharacter.Character, error)
	getGuildFn               func(ctx context.Context, guildID string) (guild.Guild, []guild.Member, error)
	getGuildForUpdateFn      func(ctx context.Context, guildID string) (guild.Guild, []guild.Member, error)
	getGuildByCharFn         func(ctx context.Context, characterID string) (guild.Guild, guild.Member, error)
	listGuildsFn             func(ctx context.Context, offset, limit int) ([]guild.Guild, error)
	listInactiveGuildsFn     func(ctx context.Context, cutoff time.Time, limit int) ([]guild.Guild, error)
	addMemberFn              func(ctx context.Context, member guild.Member) (guild.Member, error)
	removeMemberFn           func(ctx context.Context, guildID string, characterID string) error
	transferLeadershipFn     func(ctx context.Context, guildID string, oldLeaderCharID string, newLeaderCharID string) error
	assignCustomRoleFn       func(ctx context.Context, guildID string, targetCharID string, title string) error
	approveMemberFn          func(ctx context.Context, guildID string, characterID string, title string) error
	updateNoticeFn           func(ctx context.Context, guildID string, notice string) error
	updateColorFn            func(ctx context.Context, guildID string, color string) error
	isColorTakenFn           func(ctx context.Context, color string, excludeGuildID string) (bool, error)
	addPointsFn              func(ctx context.Context, guildID string, points int64) error
	addGuildPointsFn         func(ctx context.Context, characterID string, points int) error
	updateMarkFn             func(ctx context.Context, guildID string, mark string, fee int, leaderID string) (corecharacter.Character, error)
	updateBgimgFn            func(ctx context.Context, guildID string, bgimg string) error
	updateWallpaperFn        func(ctx context.Context, guildID string, wallpaper string, fee int, leaderID string) (corecharacter.Character, error)
	touchActiveFn            func(ctx context.Context, guildID string) error
	disbandGuildFn           func(ctx context.Context, guildID string) error
	decayGuildPointsFn       func(ctx context.Context, factor float64, scheduledDate string) error
	lockCharacterForUpdateFn func(ctx context.Context, characterID string) error
}

func (m *mockGuildRepo) CreateGuild(ctx context.Context, g guild.Guild, creator guild.Member, fee int) (guild.Guild, guild.Member, corecharacter.Character, error) {
	if m.createGuildFn != nil {
		return m.createGuildFn(ctx, g, creator, fee)
	}
	return g, creator, corecharacter.Character{ID: creator.CharacterID, Money: 10000 - fee}, nil
}

func (m *mockGuildRepo) GetGuild(ctx context.Context, guildID string) (guild.Guild, []guild.Member, error) {
	if m.getGuildFn != nil {
		return m.getGuildFn(ctx, guildID)
	}
	return guild.Guild{}, nil, guild.ErrGuildNotFound
}

func (m *mockGuildRepo) LockCharacterForUpdate(ctx context.Context, characterID string) error {
	if m.lockCharacterForUpdateFn != nil {
		return m.lockCharacterForUpdateFn(ctx, characterID)
	}
	return nil
}

func (m *mockGuildRepo) GetGuildForUpdate(ctx context.Context, guildID string) (guild.Guild, []guild.Member, error) {
	if m.getGuildForUpdateFn != nil {
		return m.getGuildForUpdateFn(ctx, guildID)
	}
	return m.GetGuild(ctx, guildID)
}

func (m *mockGuildRepo) GetGuildByCharacter(ctx context.Context, characterID string) (guild.Guild, guild.Member, error) {
	if m.getGuildByCharFn != nil {
		return m.getGuildByCharFn(ctx, characterID)
	}
	return guild.Guild{}, guild.Member{}, guild.ErrCharacterNotInGuild
}

func (m *mockGuildRepo) ListGuilds(ctx context.Context, offset, limit int) ([]guild.Guild, error) {
	if m.listGuildsFn != nil {
		return m.listGuildsFn(ctx, offset, limit)
	}
	return nil, nil
}

func (m *mockGuildRepo) ListInactiveGuilds(ctx context.Context, cutoff time.Time, limit int) ([]guild.Guild, error) {
	if m.listInactiveGuildsFn != nil {
		return m.listInactiveGuildsFn(ctx, cutoff, limit)
	}
	return nil, nil
}

func (m *mockGuildRepo) AddMember(ctx context.Context, member guild.Member) (guild.Member, error) {
	if m.addMemberFn != nil {
		return m.addMemberFn(ctx, member)
	}
	return member, nil
}

func (m *mockGuildRepo) RemoveMember(ctx context.Context, guildID string, characterID string) error {
	if m.removeMemberFn != nil {
		return m.removeMemberFn(ctx, guildID, characterID)
	}
	return nil
}

func (m *mockGuildRepo) TransferLeadership(ctx context.Context, guildID string, oldLeaderCharID string, newLeaderCharID string) error {
	if m.transferLeadershipFn != nil {
		return m.transferLeadershipFn(ctx, guildID, oldLeaderCharID, newLeaderCharID)
	}
	return nil
}

func (m *mockGuildRepo) AssignCustomRole(ctx context.Context, guildID string, targetCharID string, title string) error {
	if m.assignCustomRoleFn != nil {
		return m.assignCustomRoleFn(ctx, guildID, targetCharID, title)
	}
	return nil
}

func (m *mockGuildRepo) ApproveMember(ctx context.Context, guildID string, characterID string, title string) error {
	if m.approveMemberFn != nil {
		return m.approveMemberFn(ctx, guildID, characterID, title)
	}
	return nil
}

func (m *mockGuildRepo) UpdateNotice(ctx context.Context, guildID string, notice string) error {
	if m.updateNoticeFn != nil {
		return m.updateNoticeFn(ctx, guildID, notice)
	}
	return nil
}

func (m *mockGuildRepo) UpdateColor(ctx context.Context, guildID string, color string) error {
	if m.updateColorFn != nil {
		return m.updateColorFn(ctx, guildID, color)
	}
	return nil
}

func (m *mockGuildRepo) IsColorTaken(ctx context.Context, color string, excludeGuildID string) (bool, error) {
	if m.isColorTakenFn != nil {
		return m.isColorTakenFn(ctx, color, excludeGuildID)
	}
	return false, nil
}

func (m *mockGuildRepo) AddPoints(ctx context.Context, guildID string, points int64) error {
	if m.addPointsFn != nil {
		return m.addPointsFn(ctx, guildID, points)
	}
	return nil
}

func (m *mockGuildRepo) AddGuildPoints(ctx context.Context, characterID string, points int) error {
	if m.addGuildPointsFn != nil {
		return m.addGuildPointsFn(ctx, characterID, points)
	}
	return nil
}

func (m *mockGuildRepo) UpdateMark(ctx context.Context, guildID string, mark string, fee int, leaderID string) (corecharacter.Character, error) {
	if m.updateMarkFn != nil {
		return m.updateMarkFn(ctx, guildID, mark, fee, leaderID)
	}
	return corecharacter.Character{ID: leaderID, Money: 10000 - fee}, nil
}

func (m *mockGuildRepo) UpdateBgimg(ctx context.Context, guildID string, bgimg string) error {
	if m.updateBgimgFn != nil {
		return m.updateBgimgFn(ctx, guildID, bgimg)
	}
	return nil
}

func (m *mockGuildRepo) UpdateWallpaper(ctx context.Context, guildID string, wallpaper string, fee int, leaderID string) (corecharacter.Character, error) {
	if m.updateWallpaperFn != nil {
		return m.updateWallpaperFn(ctx, guildID, wallpaper, fee, leaderID)
	}
	return corecharacter.Character{ID: leaderID, Money: 10000 - fee}, nil
}

func (m *mockGuildRepo) TouchActive(ctx context.Context, guildID string) error {
	if m.touchActiveFn != nil {
		return m.touchActiveFn(ctx, guildID)
	}
	return nil
}

func (m *mockGuildRepo) DisbandGuild(ctx context.Context, guildID string) error {
	if m.disbandGuildFn != nil {
		return m.disbandGuildFn(ctx, guildID)
	}
	return nil
}

func (m *mockGuildRepo) GetListing(context.Context) (guild.Listing, error) {
	return guild.Listing{}, nil
}

func (m *mockGuildRepo) DecayGuildPoints(ctx context.Context, factor float64, scheduledDate string) error {
	if m.decayGuildPointsFn != nil {
		return m.decayGuildPointsFn(ctx, factor, scheduledDate)
	}
	return nil
}

// -------------------------------------------------------------------
// Domain Unit Tests
// -------------------------------------------------------------------

func TestRole_Valid(t *testing.T) {
	tests := []struct {
		role  guild.Role
		valid bool
	}{
		{guild.RoleLeader, true},
		{guild.RoleMember, true},
		{"officer", false}, // Purged fictional role
		{"admin", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := tt.role.Valid(); got != tt.valid {
			t.Errorf("Role(%q).Valid() = %v, want %v", tt.role, got, tt.valid)
		}
	}
}

func TestCalculateTitleWidth(t *testing.T) {
	tests := []struct {
		title string
		want  int
	}{
		{"隊長", 4},
		{"親衛隊長", 8},
		{"一二三四五六", 12},
		{"一二三四五六七", 14},
		{"Captain", 7},
		{"123456789012", 12},
		{"1234567890123", 13},
	}
	for _, tt := range tests {
		got := guild.CalculateTitleWidth(tt.title)
		if got != tt.want {
			t.Errorf("CalculateTitleWidth(%q) = %d, want %d", tt.title, got, tt.want)
		}
	}
}

func TestValidateRoleTitle(t *testing.T) {
	tests := []struct {
		name     string
		title    string
		wantNorm string
		wantErr  error
	}{
		{"Valid kanji title", "親衛隊長", "親衛隊長", nil},
		{"Valid 6 full-width kanji", "一二三四五六", "一二三四五六", nil},
		{"Valid ASCII title", "Captain", "Captain", nil},
		{"Valid 12 half-width chars", "123456789012", "123456789012", nil},
		{"Empty title", "", "", guild.ErrInvalidRoleTitle},
		{"Contains half-width space", "隊長 副隊長", "", guild.ErrInvalidRoleTitle},
		{"Contains full-width space", "隊長　副隊長", "", guild.ErrInvalidRoleTitle},
		{"Contains nbsp", "隊長\u00A0副", "", guild.ErrInvalidRoleTitle},
		{"Leading nbsp", "\u00A0隊長", "", guild.ErrInvalidRoleTitle},
		{"Trailing nbsp", "隊長\u00A0", "", guild.ErrInvalidRoleTitle},
		{"Contains em space", "隊長\u2003副", "", guild.ErrInvalidRoleTitle},
		{"Leading em space", "\u2003隊長", "", guild.ErrInvalidRoleTitle},
		{"Trailing em space", "隊長\u2003", "", guild.ErrInvalidRoleTitle},
		{"Contains tab", "隊長\t副", "", guild.ErrInvalidRoleTitle},
		{"Contains vertical tab", "隊長\v副", "", guild.ErrInvalidRoleTitle},
		{"Contains form feed", "隊長\f副", "", guild.ErrInvalidRoleTitle},
		{"CR/LF stripped", "隊長\r\n", "隊長", nil},
		{"Only CR/LF empty", "\r\n", "", guild.ErrInvalidRoleTitle},
		{"Contains comma", "隊長,副隊長", "", guild.ErrInvalidRoleTitle},
		{"Contains at sign", "隊長@本部", "", guild.ErrInvalidRoleTitle},
		{"Contains full-width at sign", "隊長＠本部", "", guild.ErrInvalidRoleTitle},
		{"Reserved title 参加申請中", "参加申請中", "", guild.ErrReservedRoleTitle},
		{"Reserved title ギルマス", "ギルマス", "", guild.ErrReservedRoleTitle},
		{"Title containing ギルマス", "副ギルマス", "副ギルマス", nil},
		{"Too long full-width (7 chars = 14 width)", "一二三四五六七", "", guild.ErrRoleTitleTooLong},
		{"Too long ASCII (13 chars = 13 width)", "1234567890123", "", guild.ErrRoleTitleTooLong},
		{"Leading space", " 隊長", "", guild.ErrInvalidRoleTitle},
		{"Trailing space", "隊長 ", "", guild.ErrInvalidRoleTitle},
		{"Control character", "隊長\x00", "", guild.ErrInvalidRoleTitle},
		{"Zero-width space", "隊長\u200B", "", guild.ErrInvalidRoleTitle},
		{"Bidi override", "隊長\u202E", "", guild.ErrInvalidRoleTitle},
		{"Zalgo text", "隊\u20D0\u20D1\u20D2長", "", guild.ErrInvalidRoleTitle},
		{"NFC normalization valid", "か\u3099pt", "がpt", nil},
		{"decode_pt mark stripped", "Ka\u0301pt", "Kapt", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := guild.ValidateRoleTitle(tt.title)
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("ValidateRoleTitle(%q) err = %v, want %v", tt.title, err, tt.wantErr)
			}
			if tt.wantErr == nil && got != tt.wantNorm {
				t.Errorf("ValidateRoleTitle(%q) = %q, want %q", tt.title, got, tt.wantNorm)
			}
		})
	}
}

func TestValidateColorFormat(t *testing.T) {
	tests := []struct {
		color   string
		want    string
		wantErr error
	}{
		{"#FFFFFF", "#FFFFFF", nil},
		{"#ffffff", "#FFFFFF", nil},
		{"#ff3333", "#FF3333", nil},
		{"#33CCFF", "#33CCFF", nil},
		{"invalid", "", guild.ErrInvalidColorFormat},
		{"#FFF", "", guild.ErrInvalidColorFormat},
		{"#GGGGGG", "", guild.ErrInvalidColorFormat},
		{"", "", guild.ErrInvalidColorFormat},
	}
	for _, tt := range tests {
		got, err := guild.ValidateColorFormat(tt.color)
		if !errors.Is(err, tt.wantErr) {
			t.Errorf("ValidateColorFormat(%q) error = %v, want %v", tt.color, err, tt.wantErr)
		}
		if err == nil && got != tt.want {
			t.Errorf("ValidateColorFormat(%q) = %q, want %q", tt.color, got, tt.want)
		}
	}
}

func TestService_Create_Validation(t *testing.T) {
	ctx := context.Background()

	t.Run("Empty character ID", func(t *testing.T) {
		svc, _ := guild.NewService(&mockGuildRepo{}, socialtest.Guild(), guild.WithTransactionProvider(txtest.Passthrough{}))
		_, _, _, err := svc.Create(ctx, "", "Knights")
		if !errors.Is(err, guild.ErrCharacterNotFound) {
			t.Errorf("err = %v, want %v", err, guild.ErrCharacterNotFound)
		}
	})

	t.Run("Invalid guild names rejected", func(t *testing.T) {
		svc, _ := guild.NewService(&mockGuildRepo{}, socialtest.Guild(), guild.WithTransactionProvider(txtest.Passthrough{}))
		invalidNames := []struct {
			name  string
			input string
		}{
			{"empty", ""},
			{"whitespace only", "   "},
			{"leading ascii space", " Knights"},
			{"trailing ascii space", "Knights "},
			{"internal ascii space", "Knights of Round"},
			{"japanese fullwidth space", "騎士団　本部"},
			{"tab character", "Knights\tRound"},
			{"too long name (17 runes ascii)", strings.Repeat("A", 17)},
			{"too long name (17 runes japanese)", strings.Repeat("あ", 17)},
			{"prohibited comma", "Knights,Round"},
			{"prohibited semicolon", "Knights;Round"},
			{"prohibited double quote", `"Knights"`},
			{"prohibited single quote", "'Knights'"},
			{"prohibited ampersand", "Knights&Round"},
			{"prohibited less than", "<Knights>"},
			{"prohibited greater than", "Knights>Round"},
			{"prohibited at sign", "@Knights"},
			{"prohibited fullwidth at sign", "＠Knights"},
			{"control character C0", "Knights\x00Round"},
			{"control character C1", "Knights\u0080Round"},
			{"zero-width space", "Knights\u200BRound"},
			{"bidi override", "Knights\u202ERound"},
			{"zalgo text", "Z\u20D0\u20D1\u20D2algo"},
		}

		for _, tc := range invalidNames {
			t.Run(tc.name, func(t *testing.T) {
				if _, _, _, err := svc.Create(ctx, "char1", tc.input); !errors.Is(err, guild.ErrInvalidGuildName) {
					t.Errorf("Create(%q) err = %v, want %v", tc.input, err, guild.ErrInvalidGuildName)
				}
			})
		}
	})

	t.Run("Success normalizes guild name and accepts backslash/slash", func(t *testing.T) {
		var createdGuild guild.Guild
		repo := &mockGuildRepo{
			createGuildFn: func(_ context.Context, g guild.Guild, m guild.Member, fee int) (guild.Guild, guild.Member, corecharacter.Character, error) {
				createdGuild = g
				return g, m, corecharacter.Character{ID: m.CharacterID, Money: 5000}, nil
			},
		}
		svc, _ := guild.NewService(repo, socialtest.Guild(), guild.WithTransactionProvider(txtest.Passthrough{}))
		for _, tc := range []struct {
			input, want string
		}{
			{"か\u3099", "が"},
			{"Ka\u0301\n", "Ka"},
			{`Knights\Round`, `Knights\Round`},
			{"Knights/Round", "Knights/Round"},
		} {
			g, _, _, err := svc.Create(ctx, "char1", tc.input)
			if err != nil {
				t.Fatalf("Create(%q) unexpected error: %v", tc.input, err)
			}
			if g.Name != tc.want || createdGuild.Name != tc.want {
				t.Errorf("Create(%q): got %q (repo: %q), want %q", tc.input, g.Name, createdGuild.Name, tc.want)
			}
		}
	})

	t.Run("News failure fails the founding", func(t *testing.T) {
		news := &mockNewsPublisher{err: errors.New("news unavailable")}
		svc, _ := guild.NewService(&mockGuildRepo{}, socialtest.Guild(), guild.WithNewsPublisher(news.PublishNews), guild.WithTransactionProvider(txtest.Passthrough{}))
		if _, _, _, err := svc.Create(ctx, "char1", "Knights"); !errors.Is(err, news.err) {
			t.Errorf("err = %v, want %v", err, news.err)
		}
	})

	t.Run("Character already in a guild", func(t *testing.T) {
		repo := &mockGuildRepo{
			getGuildByCharFn: func(_ context.Context, charID string) (guild.Guild, guild.Member, error) {
				return guild.Guild{ID: "g1"}, guild.Member{GuildID: "g1", CharacterID: charID, IsPending: false}, nil
			},
		}
		svc, _ := guild.NewService(repo, socialtest.Guild(), guild.WithTransactionProvider(txtest.Passthrough{}))
		_, _, _, err := svc.Create(ctx, "char1", "Knights")
		if !errors.Is(err, guild.ErrCharacterAlreadyInGuild) {
			t.Errorf("err = %v, want %v", err, guild.ErrCharacterAlreadyInGuild)
		}
	})

	t.Run("Character with pending applications can create guild", func(t *testing.T) {
		repo := &mockGuildRepo{
			getGuildByCharFn: func(_ context.Context, charID string) (guild.Guild, guild.Member, error) {
				return guild.Guild{}, guild.Member{}, guild.ErrCharacterNotInGuild
			},
			createGuildFn: func(_ context.Context, g guild.Guild, m guild.Member, fee int) (guild.Guild, guild.Member, corecharacter.Character, error) {
				return g, m, corecharacter.Character{ID: m.CharacterID, Money: 5000}, nil
			},
		}
		svc, _ := guild.NewService(repo, socialtest.Guild(), guild.WithTransactionProvider(txtest.Passthrough{}))
		_, _, _, err := svc.Create(ctx, "char1", "Knights")
		if err != nil {
			t.Errorf("unexpected error when creating guild with pending applications: %v", err)
		}
	})

	t.Run("Success initializes Points 0 and Leader Title ギルマス", func(t *testing.T) {
		var createdGuild guild.Guild
		var createdMember guild.Member
		repo := &mockGuildRepo{
			createGuildFn: func(_ context.Context, g guild.Guild, m guild.Member, fee int) (guild.Guild, guild.Member, corecharacter.Character, error) {
				createdGuild = g
				createdMember = m
				return g, m, corecharacter.Character{ID: m.CharacterID, Money: 5000}, nil
			},
		}
		svc, _ := guild.NewService(repo, socialtest.Guild(), guild.WithTransactionProvider(txtest.Passthrough{}))
		g, m, _, err := svc.Create(ctx, "char1", "Knights")
		if err != nil {
			t.Fatalf("Create() unexpected error: %v", err)
		}
		if g.Name != "Knights" || m.Role != guild.RoleLeader || m.Title != guild.DefaultTitleLeader || m.CharacterID != "char1" {
			t.Errorf("created guild = %+v, member = %+v", createdGuild, createdMember)
		}
		if g.Points != 0 || g.Color != guild.DefaultColor {
			t.Errorf("expected Points 0, Color #FFFFFF, got %+v", g)
		}
	})

	t.Run("Success with 16 ascii characters", func(t *testing.T) {
		name16 := strings.Repeat("A", 16)
		repo := &mockGuildRepo{
			createGuildFn: func(_ context.Context, g guild.Guild, m guild.Member, fee int) (guild.Guild, guild.Member, corecharacter.Character, error) {
				return g, m, corecharacter.Character{ID: m.CharacterID, Money: 5000}, nil
			},
		}
		svc, _ := guild.NewService(repo, socialtest.Guild(), guild.WithTransactionProvider(txtest.Passthrough{}))
		g, _, _, err := svc.Create(ctx, "char1", name16)
		if err != nil {
			t.Fatalf("Create() unexpected error for 16 ascii chars: %v", err)
		}
		if g.Name != name16 {
			t.Errorf("got name %q, want %q", g.Name, name16)
		}
	})

	t.Run("Success with 16 multibyte characters", func(t *testing.T) {
		name16 := strings.Repeat("あ", 16)
		repo := &mockGuildRepo{
			createGuildFn: func(_ context.Context, g guild.Guild, m guild.Member, fee int) (guild.Guild, guild.Member, corecharacter.Character, error) {
				return g, m, corecharacter.Character{ID: m.CharacterID, Money: 5000}, nil
			},
		}
		svc, _ := guild.NewService(repo, socialtest.Guild(), guild.WithTransactionProvider(txtest.Passthrough{}))
		g, _, _, err := svc.Create(ctx, "char1", name16)
		if err != nil {
			t.Fatalf("Create() unexpected error for 16 multibyte chars: %v", err)
		}
		if g.Name != name16 {
			t.Errorf("got name %q, want %q", g.Name, name16)
		}
	})
}

func TestService_ExistingLongGuildNamePreserved(t *testing.T) {
	ctx := context.Background()
	longName := strings.Repeat("あ", 32)
	repo := &mockGuildRepo{
		getGuildFn: func(_ context.Context, guildID string) (guild.Guild, []guild.Member, error) {
			return guild.Guild{ID: guildID, Name: longName}, []guild.Member{{CharacterID: "c1", Role: guild.RoleLeader}}, nil
		},
		getGuildByCharFn: func(_ context.Context, characterID string) (guild.Guild, guild.Member, error) {
			return guild.Guild{ID: "g1", Name: longName}, guild.Member{GuildID: "g1", CharacterID: characterID, Role: guild.RoleLeader}, nil
		},
		listGuildsFn: func(_ context.Context, offset, limit int) ([]guild.Guild, error) {
			return []guild.Guild{{ID: "g1", Name: longName}}, nil
		},
	}
	svc, _ := guild.NewService(repo, socialtest.Guild(), guild.WithTransactionProvider(txtest.Passthrough{}))

	detail, err := svc.Get(ctx, "g1")
	if err != nil {
		t.Fatalf("Get() unexpected error: %v", err)
	}
	if detail.Guild.Name != longName {
		t.Errorf("Get() detail.Guild.Name = %q, want %q", detail.Guild.Name, longName)
	}

	g, _, err := svc.GetByCharacter(ctx, "c1")
	if err != nil {
		t.Fatalf("GetByCharacter() unexpected error: %v", err)
	}
	if g.Name != longName {
		t.Errorf("GetByCharacter() g.Name = %q, want %q", g.Name, longName)
	}

	list, err := svc.List(ctx, 0, 10)
	if err != nil {
		t.Fatalf("List() unexpected error: %v", err)
	}
	if len(list) != 1 || list[0].Name != longName {
		t.Errorf("List() list[0].Name = %q, want %q", list[0].Name, longName)
	}
}

type newsCall struct{ Category, Line string }

type mockNewsPublisher struct {
	calls []newsCall
	err   error
}

func (m *mockNewsPublisher) PublishNews(_ context.Context, category, line string) error {
	m.calls = append(m.calls, newsCall{category, line})
	return m.err
}

func TestService_Leave(t *testing.T) {
	ctx := context.Background()

	t.Run("Leader leaves with other members transfers leadership (title candidate preferred)", func(t *testing.T) {
		var transferredTo string
		var removedChar string
		repo := &mockGuildRepo{
			getGuildFn: func(_ context.Context, guildID string) (guild.Guild, []guild.Member, error) {
				return guild.Guild{ID: guildID, Name: "TestGuild"}, []guild.Member{
					{CharacterID: "leader1", Role: guild.RoleLeader},
					{CharacterID: "member1", Role: guild.RoleMember, Title: "一般"},
					{CharacterID: "member2", Role: guild.RoleMember, Title: "ギルマス代行"},
				}, nil
			},
			transferLeadershipFn: func(_ context.Context, guildID, oldLeader, newLeader string) error {
				transferredTo = newLeader
				return nil
			},
			removeMemberFn: func(_ context.Context, guildID, charID string) error {
				removedChar = charID
				return nil
			},
		}
		svc, _ := guild.NewService(repo, socialtest.Guild(), guild.WithTransactionProvider(txtest.Passthrough{}))
		if err := svc.Leave(ctx, "g1", "leader1"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if transferredTo != "member2" {
			t.Errorf("transferredTo = %s, want member2 (title candidate)", transferredTo)
		}
		if removedChar != "leader1" {
			t.Errorf("removedChar = %s, want leader1", removedChar)
		}
	})

	t.Run("Leader leaves with other members transfers leadership (next member fallback)", func(t *testing.T) {
		var transferredTo string
		var removedChar string
		repo := &mockGuildRepo{
			getGuildFn: func(_ context.Context, guildID string) (guild.Guild, []guild.Member, error) {
				return guild.Guild{ID: guildID, Name: "TestGuild"}, []guild.Member{
					{CharacterID: "leader1", Role: guild.RoleLeader},
					{CharacterID: "member1", Role: guild.RoleMember, Title: "一般"},
				}, nil
			},
			transferLeadershipFn: func(_ context.Context, guildID, oldLeader, newLeader string) error {
				transferredTo = newLeader
				return nil
			},
			removeMemberFn: func(_ context.Context, guildID, charID string) error {
				removedChar = charID
				return nil
			},
		}
		svc, _ := guild.NewService(repo, socialtest.Guild(), guild.WithTransactionProvider(txtest.Passthrough{}))
		if err := svc.Leave(ctx, "g1", "leader1"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if transferredTo != "member1" {
			t.Errorf("transferredTo = %s, want member1", transferredTo)
		}
		if removedChar != "leader1" {
			t.Errorf("removedChar = %s, want leader1", removedChar)
		}
	})

	t.Run("Sole leader leaving disbands guild and publishes news", func(t *testing.T) {
		disbanded := false
		repo := &mockGuildRepo{
			getGuildFn: func(_ context.Context, guildID string) (guild.Guild, []guild.Member, error) {
				return guild.Guild{ID: guildID, Name: "孤独なギルド"}, []guild.Member{
					{CharacterID: "leader1", Role: guild.RoleLeader},
				}, nil
			},
			disbandGuildFn: func(_ context.Context, guildID string) error {
				disbanded = true
				return nil
			},
		}
		news := &mockNewsPublisher{}
		svc, _ := guild.NewService(repo, socialtest.Guild(), guild.WithNewsPublisher(news.PublishNews), guild.WithTransactionProvider(txtest.Passthrough{}))
		if err := svc.Leave(ctx, "g1", "leader1"); err != nil {
			t.Fatalf("Leave() unexpected error: %v", err)
		}
		if !disbanded {
			t.Error("expected sole leader leave to trigger disband")
		}
		if len(news.calls) != 1 {
			t.Fatalf("expected 1 news publication, got %d", len(news.calls))
		}
		if want := (newsCall{"guild", "【ギルド解散】「孤独なギルド」は活動を終えました。"}); news.calls[0] != want {
			t.Errorf("news = %+v, want %+v", news.calls[0], want)
		}
	})

	t.Run("Regular member leaves", func(t *testing.T) {
		removed := false
		repo := &mockGuildRepo{
			getGuildFn: func(_ context.Context, guildID string) (guild.Guild, []guild.Member, error) {
				return guild.Guild{ID: guildID}, []guild.Member{
					{CharacterID: "leader1", Role: guild.RoleLeader},
					{CharacterID: "member1", Role: guild.RoleMember},
				}, nil
			},
			removeMemberFn: func(_ context.Context, guildID, charID string) error {
				if charID == "member1" {
					removed = true
				}
				return nil
			},
		}
		svc, _ := guild.NewService(repo, socialtest.Guild(), guild.WithTransactionProvider(txtest.Passthrough{}))
		if err := svc.Leave(ctx, "g1", "member1"); err != nil {
			t.Fatalf("Leave() unexpected error: %v", err)
		}
		if !removed {
			t.Error("expected member to be removed")
		}
	})
}

func TestService_Kick(t *testing.T) {
	ctx := context.Background()

	members := []guild.Member{
		{CharacterID: "leader1", Role: guild.RoleLeader},
		{CharacterID: "member1", Role: guild.RoleMember},
	}
	repo := &mockGuildRepo{
		getGuildFn: func(_ context.Context, guildID string) (guild.Guild, []guild.Member, error) {
			return guild.Guild{ID: guildID, LeaderCharacterID: "leader1"}, members, nil
		},
	}
	svc, _ := guild.NewService(repo, socialtest.Guild(), guild.WithTransactionProvider(txtest.Passthrough{}))

	t.Run("Cannot kick leader", func(t *testing.T) {
		err := assigned(svc.Assign(ctx, "g1", "leader1", "leader1", guild.RemovalTitle))
		if err == nil {
			t.Error("expected error kicking leader, got nil")
		}
	})

	t.Run("Member cannot kick anyone", func(t *testing.T) {
		err := assigned(svc.Assign(ctx, "g1", "member1", "leader1", guild.RemovalTitle))
		if !errors.Is(err, guild.ErrUnauthorized) {
			t.Errorf("err = %v, want %v", err, guild.ErrUnauthorized)
		}
	})

	t.Run("Leader can kick member", func(t *testing.T) {
		kicked := false
		repo.removeMemberFn = func(_ context.Context, guildID, charID string) error {
			if charID == "member1" {
				kicked = true
			}
			return nil
		}
		if err := assigned(svc.Assign(ctx, "g1", "leader1", "member1", guild.RemovalTitle)); err != nil {
			t.Errorf("Kick() unexpected error: %v", err)
		}
		if !kicked {
			t.Error("expected member to be kicked")
		}
	})

	for _, rawTitle := range []string{"追\n放", "追放\r\n", "追\u0301放"} {
		t.Run("Leader can kick with stripped RemovalTitle "+rawTitle, func(t *testing.T) {
			kicked := false
			retitled := false
			repo.removeMemberFn = func(_ context.Context, guildID, charID string) error {
				if charID == "member1" {
					kicked = true
				}
				return nil
			}
			repo.assignCustomRoleFn = func(_ context.Context, _, _, _ string) error {
				retitled = true
				return nil
			}
			outcome, err := svc.Assign(ctx, "g1", "leader1", "member1", rawTitle)
			if err != nil || outcome != guild.AssignExpelled {
				t.Fatalf("Assign(%q) = %q, %v; want %q, nil", rawTitle, outcome, err, guild.AssignExpelled)
			}
			if !kicked || retitled {
				t.Fatalf("kicked=%v retitled=%v, want kicked=true retitled=false", kicked, retitled)
			}
		})
	}
}

func TestService_AssignCustomRole(t *testing.T) {
	ctx := context.Background()
	members := []guild.Member{
		{CharacterID: "leader1", Role: guild.RoleLeader, Title: guild.DefaultTitleLeader},
		{CharacterID: "member1", Role: guild.RoleMember, Title: ""},
	}
	repo := &mockGuildRepo{
		getGuildFn: func(_ context.Context, guildID string) (guild.Guild, []guild.Member, error) {
			return guild.Guild{ID: guildID, LeaderCharacterID: "leader1"}, members, nil
		},
	}
	svc, _ := guild.NewService(repo, socialtest.Guild(), guild.WithTransactionProvider(txtest.Passthrough{}))

	t.Run("Unauthorized when non-leader tries to assign custom role", func(t *testing.T) {
		err := assigned(svc.Assign(ctx, "g1", "member1", "member1", "隊長"))
		if !errors.Is(err, guild.ErrUnauthorized) {
			t.Errorf("err = %v, want %v", err, guild.ErrUnauthorized)
		}
	})

	t.Run("Cannot assign custom role to leader", func(t *testing.T) {
		err := assigned(svc.Assign(ctx, "g1", "leader1", "leader1", "大将軍"))
		if !errors.Is(err, guild.ErrCannotAssignToLeader) {
			t.Errorf("err = %v, want %v", err, guild.ErrCannotAssignToLeader)
		}
	})

	t.Run("Target not member", func(t *testing.T) {
		err := assigned(svc.Assign(ctx, "g1", "leader1", "stranger", "親衛隊"))
		if !errors.Is(err, guild.ErrTargetNotMember) {
			t.Errorf("err = %v, want %v", err, guild.ErrTargetNotMember)
		}
	})

	t.Run("Invalid title validations", func(t *testing.T) {
		if err := assigned(svc.Assign(ctx, "g1", "leader1", "member1", "")); !errors.Is(err, guild.ErrInvalidRoleTitle) {
			t.Errorf("expected ErrInvalidRoleTitle, got %v", err)
		}
		if err := assigned(svc.Assign(ctx, "g1", "leader1", "member1", "ギルマス")); !errors.Is(err, guild.ErrReservedRoleTitle) {
			t.Errorf("expected ErrReservedRoleTitle, got %v", err)
		}
		if err := assigned(svc.Assign(ctx, "g1", "leader1", "member1", "参加申請中")); !errors.Is(err, guild.ErrReservedRoleTitle) {
			t.Errorf("expected ErrReservedRoleTitle, got %v", err)
		}
		if err := assigned(svc.Assign(ctx, "g1", "leader1", "member1", "一二三四五六七")); !errors.Is(err, guild.ErrRoleTitleTooLong) {
			t.Errorf("expected ErrRoleTitleTooLong, got %v", err)
		}
	})

	t.Run("Success assign custom title (up to 6 full-width characters)", func(t *testing.T) {
		var assignedTitle string
		repo.assignCustomRoleFn = func(_ context.Context, guildID, targetCharID, title string) error {
			if targetCharID == "member1" {
				assignedTitle = title
			}
			return nil
		}
		if err := assigned(svc.Assign(ctx, "g1", "leader1", "member1", "親衛隊長")); err != nil {
			t.Fatalf("AssignCustomRole failed: %v", err)
		}
		if assignedTitle != "親衛隊長" {
			t.Errorf("assignedTitle = %q, want '親衛隊長'", assignedTitle)
		}
	})

	t.Run("Persists NFC normalized role title for decomposed input", func(t *testing.T) {
		decomposed := strings.Repeat("か\u3099", 6)
		var assignedTitle string
		repo.assignCustomRoleFn = func(_ context.Context, guildID, targetCharID, title string) error {
			if targetCharID == "member1" {
				assignedTitle = title
			}
			return nil
		}
		if err := assigned(svc.Assign(ctx, "g1", "leader1", "member1", decomposed)); err != nil {
			t.Fatalf("AssignCustomRole failed: %v", err)
		}
		expected := norm.NFC.String(decomposed)
		if assignedTitle != expected {
			t.Errorf("assignedTitle = %q (width %d), want %q (width %d)",
				assignedTitle, guild.CalculateTitleWidth(assignedTitle),
				expected, guild.CalculateTitleWidth(expected))
		}
	})

	t.Run("Persists NFC normalized role title when routing through pending approval", func(t *testing.T) {
		pendingMembers := []guild.Member{
			{GuildID: "g_pending", CharacterID: "leader1", Role: guild.RoleLeader},
			{GuildID: "g_pending", CharacterID: "applicant1", Role: guild.RoleMember, IsPending: true},
		}
		var approvedTitle string
		pendingRepo := &mockGuildRepo{
			getGuildFn: func(_ context.Context, guildID string) (guild.Guild, []guild.Member, error) {
				return guild.Guild{ID: guildID, LeaderCharacterID: "leader1"}, pendingMembers, nil
			},
			approveMemberFn: func(_ context.Context, guildID, charID, title string) error {
				if charID == "applicant1" {
					approvedTitle = title
				}
				return nil
			},
		}
		pendingSvc, _ := guild.NewService(pendingRepo, socialtest.Guild(), guild.WithTransactionProvider(txtest.Passthrough{}))
		decomposed := strings.Repeat("か\u3099", 6)
		if err := assigned(pendingSvc.Assign(ctx, "g_pending", "leader1", "applicant1", decomposed)); err != nil {
			t.Fatalf("AssignCustomRole on pending member failed: %v", err)
		}
		expected := norm.NFC.String(decomposed)
		if approvedTitle != expected {
			t.Errorf("approvedTitle = %q (width %d), want %q (width %d)",
				approvedTitle, guild.CalculateTitleWidth(approvedTitle),
				expected, guild.CalculateTitleWidth(expected))
		}
	})
}

func TestService_UpdateColor(t *testing.T) {
	ctx := context.Background()
	members := []guild.Member{
		{CharacterID: "leader1", Role: guild.RoleLeader},
		{CharacterID: "member1", Role: guild.RoleMember},
	}
	repo := &mockGuildRepo{
		getGuildFn: func(_ context.Context, guildID string) (guild.Guild, []guild.Member, error) {
			return guild.Guild{ID: guildID, LeaderCharacterID: "leader1", Color: "#FFFFFF"}, members, nil
		},
	}
	svc, _ := guild.NewService(repo, socialtest.Guild(), guild.WithTransactionProvider(txtest.Passthrough{}))

	t.Run("Unauthorized when non-leader changes color", func(t *testing.T) {
		err := svc.UpdateColor(ctx, "g1", "member1", "#33CCFF")
		if !errors.Is(err, guild.ErrUnauthorized) {
			t.Errorf("err = %v, want %v", err, guild.ErrUnauthorized)
		}
	})

	t.Run("Invalid color format", func(t *testing.T) {
		err := svc.UpdateColor(ctx, "g1", "leader1", "blue")
		if !errors.Is(err, guild.ErrInvalidColorFormat) {
			t.Errorf("err = %v, want %v", err, guild.ErrInvalidColorFormat)
		}
	})

	t.Run("NPC color prohibited", func(t *testing.T) {
		err := svc.UpdateColor(ctx, "g1", "leader1", guild.NPCColor)
		if !errors.Is(err, guild.ErrColorTaken) {
			t.Errorf("err = %v, want %v", err, guild.ErrColorTaken)
		}
	})

	t.Run("Duplicate color taken by another guild", func(t *testing.T) {
		repo.isColorTakenFn = func(_ context.Context, color, excludeGuildID string) (bool, error) {
			if color == "#FF3333" {
				return true, nil
			}
			return false, nil
		}
		err := svc.UpdateColor(ctx, "g1", "leader1", "#FF3333")
		if !errors.Is(err, guild.ErrColorTaken) {
			t.Errorf("err = %v, want %v", err, guild.ErrColorTaken)
		}
	})

	t.Run("Success with unique hex color", func(t *testing.T) {
		var updatedColor string
		repo.isColorTakenFn = func(_ context.Context, color, excludeGuildID string) (bool, error) {
			return false, nil
		}
		repo.updateColorFn = func(_ context.Context, guildID, color string) error {
			updatedColor = color
			return nil
		}
		if err := svc.UpdateColor(ctx, "g1", "leader1", "#33ccff"); err != nil {
			t.Fatalf("UpdateColor failed: %v", err)
		}
		if updatedColor != "#33CCFF" {
			t.Errorf("updatedColor = %q, want '#33CCFF'", updatedColor)
		}
	})

	t.Run("Default white color allows multiple guilds", func(t *testing.T) {
		var updatedColor string
		repo.updateColorFn = func(_ context.Context, guildID, color string) error {
			updatedColor = color
			return nil
		}
		if err := svc.UpdateColor(ctx, "g1", "leader1", "#FFFFFF"); err != nil {
			t.Fatalf("UpdateColor failed: %v", err)
		}
		if updatedColor != "#FFFFFF" {
			t.Errorf("updatedColor = %q, want '#FFFFFF'", updatedColor)
		}
	})
}

func TestService_GuildPoints(t *testing.T) {
	ctx := context.Background()
	repo := &mockGuildRepo{}
	svc, _ := guild.NewService(repo, socialtest.Guild(), guild.WithTransactionProvider(txtest.Passthrough{}))

	t.Run("AddPoints delegates directly", func(t *testing.T) {
		var addedPoints int64
		repo.addPointsFn = func(_ context.Context, guildID string, points int64) error {
			addedPoints = points
			return nil
		}
		if err := svc.AddPoints(ctx, "g1", 100); err != nil {
			t.Fatalf("AddPoints failed: %v", err)
		}
		if addedPoints != 100 {
			t.Errorf("addedPoints = %d, want 100", addedPoints)
		}
	})

	t.Run("AddGuildPoints delegates with character ID", func(t *testing.T) {
		var charID string
		var pointsAdded int
		repo.addGuildPointsFn = func(_ context.Context, cID string, p int) error {
			charID = cID
			pointsAdded = p
			return nil
		}
		if err := svc.AddGuildPoints(ctx, "char1", 50); err != nil {
			t.Fatalf("AddGuildPoints failed: %v", err)
		}
		if charID != "char1" || pointsAdded != 50 {
			t.Errorf("got charID %q, points %d; want 'char1', 50", charID, pointsAdded)
		}
	})
}

func TestService_GetByCharacter(t *testing.T) {
	ctx := context.Background()

	repo := &mockGuildRepo{
		getGuildByCharFn: func(_ context.Context, charID string) (guild.Guild, guild.Member, error) {
			if charID == "char1" {
				return guild.Guild{ID: "g1", Name: "MyGuild"}, guild.Member{GuildID: "g1", CharacterID: charID, Role: guild.RoleLeader, Title: guild.DefaultTitleLeader}, nil
			}
			return guild.Guild{}, guild.Member{}, guild.ErrCharacterNotInGuild
		},
	}
	svc, _ := guild.NewService(repo, socialtest.Guild(), guild.WithTransactionProvider(txtest.Passthrough{}))

	t.Run("empty character ID", func(t *testing.T) {
		_, _, err := svc.GetByCharacter(ctx, "")
		if !errors.Is(err, guild.ErrCharacterNotFound) {
			t.Errorf("got %v, want %v", err, guild.ErrCharacterNotFound)
		}
	})

	t.Run("found character", func(t *testing.T) {
		g, m, err := svc.GetByCharacter(ctx, "char1")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if g.ID != "g1" || m.CharacterID != "char1" {
			t.Errorf("unexpected guild/member: %+v, %+v", g, m)
		}
	})
}

func TestService_Disband(t *testing.T) {
	ctx := context.Background()

	var disbandedID string
	repo := &mockGuildRepo{
		getGuildFn: func(_ context.Context, guildID string) (guild.Guild, []guild.Member, error) {
			if guildID == "g1" {
				return guild.Guild{ID: "g1", Name: "解散ギルド", LeaderCharacterID: "leader"}, []guild.Member{
					{GuildID: "g1", CharacterID: "leader", Role: guild.RoleLeader},
					{GuildID: "g1", CharacterID: "member", Role: guild.RoleMember},
				}, nil
			}
			return guild.Guild{}, nil, guild.ErrGuildNotFound
		},
		disbandGuildFn: func(_ context.Context, guildID string) error {
			disbandedID = guildID
			return nil
		},
	}
	svc, _ := guild.NewService(repo, socialtest.Guild(), guild.WithTransactionProvider(txtest.Passthrough{}))

	t.Run("empty guild ID", func(t *testing.T) {
		err := svc.Disband(ctx, "", "leader")
		if !errors.Is(err, guild.ErrInvalidGuildID) {
			t.Errorf("got %v, want %v", err, guild.ErrInvalidGuildID)
		}
	})

	t.Run("empty leader char ID", func(t *testing.T) {
		err := svc.Disband(ctx, "g1", "")
		if !errors.Is(err, guild.ErrCharacterNotFound) {
			t.Errorf("got %v, want %v", err, guild.ErrCharacterNotFound)
		}
	})

	t.Run("non-leader unauthorized", func(t *testing.T) {
		err := svc.Disband(ctx, "g1", "member")
		if !errors.Is(err, guild.ErrUnauthorized) {
			t.Errorf("got %v, want %v", err, guild.ErrUnauthorized)
		}
	})

	t.Run("successful disband publishes news", func(t *testing.T) {
		news := &mockNewsPublisher{}
		svcWithNews, _ := guild.NewService(repo, socialtest.Guild(), guild.WithNewsPublisher(news.PublishNews), guild.WithTransactionProvider(txtest.Passthrough{}))
		err := svcWithNews.Disband(ctx, "g1", "leader")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if disbandedID != "g1" {
			t.Errorf("disbandedID = %s, want g1", disbandedID)
		}
		if len(news.calls) != 1 {
			t.Fatalf("expected 1 news publication, got %d", len(news.calls))
		}
		if want := (newsCall{"guild", "【ギルド解散】「解散ギルド」は活動を終えました。"}); news.calls[0] != want {
			t.Errorf("news = %+v, want %+v", news.calls[0], want)
		}
		news.err = errors.New("news unavailable")
		if err := svcWithNews.Disband(ctx, "g1", "leader"); !errors.Is(err, news.err) {
			t.Errorf("news failure must fail the disband, got %v", err)
		}
	})
}

func TestNewServiceRequiresDependencies(t *testing.T) {
	for name, drop := range map[string]guild.ServiceOption{
		"":             func(*guild.Service) {},
		"transactions": guild.WithTransactionProvider(nil),
		"characters":   guild.WithCharacterReader(nil),
		"letters":      guild.WithLetterSender(nil),
		"news":         guild.WithNewsPublisher(nil),
		"memories":     guild.WithMemoryRecorder(nil),
	} {
		_, err := guild.NewService(&mockGuildRepo{}, socialtest.Guild(), drop)
		if want := name != ""; errors.Is(err, guild.ErrMissingDependency) != want || !want && err != nil {
			t.Errorf("without %q: err = %v", name, err)
		}
	}
	if _, err := guild.NewService(nil, socialtest.Guild()); !errors.Is(err, guild.ErrMissingDependency) {
		t.Errorf("without repository: err = %v", err)
	}
	svc, err := guild.NewService(&mockGuildRepo{}, socialtest.Guild())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := guild.NewInactivityCheckHandler(svc, nil); !errors.Is(err, guild.ErrMissingDependency) {
		t.Errorf("handler without scheduler: err = %v", err)
	}
	if _, err := guild.NewInactivityCheckHandler(nil, &mockScheduler{}); !errors.Is(err, guild.ErrMissingDependency) {
		t.Errorf("handler without service: err = %v", err)
	}
}

func TestValidateGuildName(t *testing.T) {
	tests := []struct {
		name       string
		input      string
		wantErr    error
		wantOutput string
	}{
		{"valid ascii name", "Knights", nil, "Knights"},
		{"valid max 16 runes ascii", strings.Repeat("a", 16), nil, strings.Repeat("a", 16)},
		{"valid max 16 runes japanese", strings.Repeat("あ", 16), nil, strings.Repeat("あ", 16)},
		{"nfc normalized", "か\u3099", nil, "が"},
		{"decode_pt stripped", "Ka\u0301", nil, "Ka"},
		{"accepts backslash", `Knights\Round`, nil, `Knights\Round`},
		{"accepts slash", "Knights/Round", nil, "Knights/Round"},
		{"exceeds 16 runes ascii", strings.Repeat("a", 17), guild.ErrInvalidGuildName, ""},
		{"exceeds 16 runes japanese", strings.Repeat("あ", 17), guild.ErrInvalidGuildName, ""},
		{"empty name", "", guild.ErrInvalidGuildName, ""},
		{"whitespace only", "   ", guild.ErrInvalidGuildName, ""},
		{"leading space", " Knights", guild.ErrInvalidGuildName, ""},
		{"trailing space", "Knights ", guild.ErrInvalidGuildName, ""},
		{"internal space", "Knights of Round", guild.ErrInvalidGuildName, ""},
		{"japanese fullwidth space", "騎士団　本部", guild.ErrInvalidGuildName, ""},
		{"prohibited comma", "Knights,Round", guild.ErrInvalidGuildName, ""},
		{"prohibited at sign", "@Knights", guild.ErrInvalidGuildName, ""},
		{"prohibited fullwidth at sign", "＠Knights", guild.ErrInvalidGuildName, ""},
		{"control character", "Knights\x00", guild.ErrInvalidGuildName, ""},
		{"zero-width space", "Knights\u200B", guild.ErrInvalidGuildName, ""},
		{"bidi override", "Knights\u202E", guild.ErrInvalidGuildName, ""},
		{"zalgo text", "Z\u20D0\u20D1\u20D2algo", guild.ErrInvalidGuildName, ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := guild.ValidateGuildName(tc.input)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("ValidateGuildName(%q) err = %v; want %v", tc.input, err, tc.wantErr)
				}
			} else {
				if err != nil {
					t.Fatalf("ValidateGuildName(%q) unexpected err = %v", tc.input, err)
				}
				if got != tc.wantOutput {
					t.Errorf("ValidateGuildName(%q) = %q; want %q", tc.input, got, tc.wantOutput)
				}
			}
		})
	}
}

// assigned drops ＠あたえる's outcome where a test needs only the error.
func assigned(_ guild.AssignOutcome, err error) error { return err }

// addActiveMember seeds an approved member directly; production joins only through ＠さんか and approval.
func addActiveMember(t *testing.T, repo guild.Repository, guildID, characterID string) {
	t.Helper()
	if _, err := repo.AddMember(context.Background(), guild.Member{GuildID: guildID, CharacterID: characterID, Role: guild.RoleMember}); err != nil {
		t.Fatal(err)
	}
}
