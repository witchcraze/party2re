package guild_test

import (
	"context"
	"errors"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/testutil/socialtest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

func TestService_StatusOfferFlags(t *testing.T) {
	ctx := context.Background()
	knights := guild.Guild{ID: "g1", Name: "Knights", LeaderCharacterID: "leader"}
	members := []guild.Member{
		{GuildID: "g1", CharacterID: "leader", Role: guild.RoleLeader, Title: guild.DefaultTitleLeader},
		{GuildID: "g1", CharacterID: "member", Role: guild.RoleMember, Title: "隊員"},
		{GuildID: "g1", CharacterID: "applicant", Role: guild.RoleMember, Title: guild.DefaultTitlePending, IsPending: true},
	}

	repo := &mockGuildRepo{
		getGuildFn: func(_ context.Context, guildID string) (guild.Guild, []guild.Member, error) {
			if guildID != knights.ID {
				return guild.Guild{}, nil, guild.ErrGuildNotFound
			}
			return knights, members, nil
		},
		getGuildByCharFn: func(_ context.Context, characterID string) (guild.Guild, guild.Member, error) {
			switch characterID {
			case "leader":
				return knights, members[0], nil
			case "member":
				return knights, members[1], nil
			default:
				return guild.Guild{}, guild.Member{}, guild.ErrCharacterNotInGuild
			}
		},
	}
	svc, err := guild.NewService(repo, socialtest.Guild(), guild.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name        string
		characterID string
		selectedID  string
		want        guild.Status
		wantGuild   bool
		wantSelect  bool
	}{
		{
			name:        "unaffiliated without selection",
			characterID: "wanderer",
			want: guild.Status{
				CanCreate: true,
				CanApply:  true,
			},
		},
		{
			name:        "unaffiliated selecting guild can apply",
			characterID: "wanderer",
			selectedID:  "g1",
			wantSelect:  true,
			want: guild.Status{
				CanCreate: true,
				CanApply:  true,
			},
		},
		{
			name:        "pending applicant selecting own target guild cannot reapply",
			characterID: "applicant",
			selectedID:  "g1",
			wantSelect:  true,
			want: guild.Status{
				CanCreate: true,
				CanApply:  false,
			},
		},
		{
			name:        "regular member can only leave",
			characterID: "member",
			selectedID:  "g1",
			wantGuild:   true,
			wantSelect:  true,
			want: guild.Status{
				CanLeave: true,
			},
		},
		{
			name:        "leader can manage and leave",
			characterID: "leader",
			wantGuild:   true,
			want: guild.Status{
				IsLeader:           true,
				CanChangeMark:      true,
				CanChangeWallpaper: true,
				CanLeave:           true,
				CanDisband:         true,
				CanUpdateColor:     true,
				CanUpdateNotice:    true,
				CanAssign:          true,
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := svc.Status(ctx, tc.characterID, tc.selectedID)
			if err != nil {
				t.Fatalf("Status: %v", err)
			}
			if (got.Guild != nil) != tc.wantGuild || (got.Member != nil) != tc.wantGuild {
				t.Fatalf("affiliation = (%v, %v), want present=%v", got.Guild, got.Member, tc.wantGuild)
			}
			if (got.Selected != nil) != tc.wantSelect {
				t.Fatalf("selected = %v, want present=%v", got.Selected, tc.wantSelect)
			}
			got.Guild, got.Member, got.Selected = nil, nil, nil
			if got != tc.want {
				t.Fatalf("flags = %+v, want %+v", got, tc.want)
			}
		})
	}

	if _, err := svc.Status(ctx, "   ", ""); !errors.Is(err, guild.ErrCharacterNotFound) {
		t.Fatalf("blank character err = %v, want ErrCharacterNotFound", err)
	}
	if _, err := svc.Status(ctx, "wanderer", "missing"); !errors.Is(err, guild.ErrGuildNotFound) {
		t.Fatalf("missing selected guild err = %v, want ErrGuildNotFound", err)
	}

	sentinel := errors.New("db down")
	errRepo := &mockGuildRepo{
		getGuildByCharFn: func(context.Context, string) (guild.Guild, guild.Member, error) {
			return guild.Guild{}, guild.Member{}, sentinel
		},
	}
	errSvc, err := guild.NewService(errRepo, socialtest.Guild(), guild.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := errSvc.Status(ctx, "wanderer", ""); !errors.Is(err, sentinel) {
		t.Fatalf("repo err = %v, want %v", err, sentinel)
	}
}

func TestService_FindByCharacter(t *testing.T) {
	ctx := context.Background()
	down := errors.New("lookup down")
	knights := guild.Guild{ID: "g1", Name: "Knights", LeaderCharacterID: "leader"}
	member := guild.Member{GuildID: "g1", CharacterID: "member", Role: guild.RoleMember, Title: "隊員"}

	for _, tc := range []struct {
		name    string
		id      string
		repoErr error
		wantOK  bool
		wantErr error
	}{
		{"member", "member", nil, true, nil},
		{"not a member", "wanderer", guild.ErrCharacterNotInGuild, false, nil},
		{"lookup failure", "member", down, false, down},
		{"blank character id", "   ", nil, false, guild.ErrCharacterNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, err := guild.NewService(&mockGuildRepo{
				getGuildByCharFn: func(context.Context, string) (guild.Guild, guild.Member, error) {
					if tc.repoErr != nil {
						return guild.Guild{}, guild.Member{}, tc.repoErr
					}
					return knights, member, nil
				},
			}, socialtest.Guild(), guild.WithTransactionProvider(txtest.Passthrough{}))
			if err != nil {
				t.Fatal(err)
			}
			g, m, ok, err := svc.FindByCharacter(ctx, tc.id)
			if ok != tc.wantOK || !errors.Is(err, tc.wantErr) {
				t.Fatalf("got ok=%v err=%v, want ok=%v err=%v", ok, err, tc.wantOK, tc.wantErr)
			}
			if tc.wantOK && (g.ID != knights.ID || m.CharacterID != member.CharacterID) {
				t.Fatalf("got (%+v, %+v), want (%+v, %+v)", g, m, knights, member)
			}
		})
	}
}

func TestService_HasGuildAndIsMember(t *testing.T) {
	ctx := context.Background()
	down := errors.New("guild db down")
	knights := guild.Guild{ID: "g1", Name: "Knights", LeaderCharacterID: "leader"}
	member := guild.Member{GuildID: "g1", CharacterID: "member", Role: guild.RoleMember}

	var guildErr error
	var memberErr error
	svc, err := guild.NewService(&mockGuildRepo{
		getGuildFn: func(_ context.Context, id string) (guild.Guild, []guild.Member, error) {
			if guildErr != nil {
				return guild.Guild{}, nil, guildErr
			}
			if id == "g1" {
				return knights, []guild.Member{member}, nil
			}
			return guild.Guild{}, nil, guild.ErrGuildNotFound
		},
		getGuildByCharFn: func(_ context.Context, id string) (guild.Guild, guild.Member, error) {
			if memberErr != nil {
				return guild.Guild{}, guild.Member{}, memberErr
			}
			if id == "member" {
				return knights, member, nil
			}
			return guild.Guild{}, guild.Member{}, guild.ErrCharacterNotInGuild
		},
	}, socialtest.Guild(), guild.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}

	if ok, err := svc.HasGuild(ctx, "actor", "g1"); err != nil || !ok {
		t.Fatalf("existing guild = (%t, %v), want (true, nil)", ok, err)
	}
	if ok, err := svc.HasGuild(ctx, "actor", "missing"); err != nil || ok {
		t.Fatalf("missing guild = (%t, %v), want (false, nil)", ok, err)
	}
	if ok, err := svc.HasGuild(ctx, "actor", "   "); err != nil || ok {
		t.Fatalf("blank guild = (%t, %v), want (false, nil)", ok, err)
	}
	guildErr = down
	if ok, err := svc.HasGuild(ctx, "actor", "g1"); ok || !errors.Is(err, down) {
		t.Fatalf("guild read error = (%t, %v), want (false, %v)", ok, err, down)
	}

	if ok, err := svc.IsMember(ctx, corecharacter.Character{ID: "member"}); err != nil || !ok {
		t.Fatalf("member = (%t, %v), want (true, nil)", ok, err)
	}
	if ok, err := svc.IsMember(ctx, corecharacter.Character{ID: "wanderer"}); err != nil || ok {
		t.Fatalf("non-member = (%t, %v), want (false, nil)", ok, err)
	}
	memberErr = down
	if ok, err := svc.IsMember(ctx, corecharacter.Character{ID: "member"}); ok || !errors.Is(err, down) {
		t.Fatalf("membership read error = (%t, %v), want (false, %v)", ok, err, down)
	}
}
