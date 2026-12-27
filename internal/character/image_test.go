package character

import (
	"context"
	"errors"
	"strings"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type fixedImageUnlocks ImageUnlocks

func (u *fixedImageUnlocks) ImageUnlocks(context.Context, string) (ImageUnlocks, error) {
	return ImageUnlocks(*u), nil
}

// custom_image.cgi write_exe: aura always, avatar only after its unlock, and
// the bio written elsewhere is kept.
func TestService_UpdateImage(t *testing.T) {
	ctx := context.Background()
	const oldAvatar = "https://i.imgur.com/old12.gif"
	for _, tc := range []struct {
		name       string
		unlocks    ImageUnlocks
		aura       int
		avatarID   string
		wantErr    error
		wantAvatar string
	}{
		{"image locked", ImageUnlocks{}, 1, "", ErrImageLocked, oldAvatar},
		{"aura only keeps avatar before its unlock", ImageUnlocks{Image: true}, 8, "", nil, oldAvatar},
		{"avatar input before its unlock", ImageUnlocks{Image: true}, 1, "abcde", ErrAvatarLocked, oldAvatar},
		{"avatar set", ImageUnlocks{Image: true, Avatar: true}, 0, "Ab3de12345", nil, "https://i.imgur.com/Ab3de12345.gif"},
		{"avatar cleared", ImageUnlocks{Image: true, Avatar: true}, 2, "", nil, ""},
		{"avatar ID too short", ImageUnlocks{Image: true, Avatar: true}, 2, "abcd", ErrInvalidAvatarURL, oldAvatar},
		{"avatar ID path", ImageUnlocks{Image: true, Avatar: true}, 2, "abcde.gif?x", ErrInvalidAvatarURL, oldAvatar},
		{"aura above range", ImageUnlocks{Image: true, Avatar: true}, 9, "", ErrInvalidAuraEffect, oldAvatar},
		{"aura below range", ImageUnlocks{Image: true, Avatar: true}, -1, "", ErrInvalidAuraEffect, oldAvatar},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := newMockRepository()
			unlocks := fixedImageUnlocks(tc.unlocks)
			service, _ := NewService(repo, WithImageUnlocks(&unlocks), WithTransactionProvider(txtest.Passthrough{}), WithTransactionRunner(txtest.UnusedRunner{}))
			char, _ := service.Create(ctx, "player-1", "Hero")
			repo.profiles[char.ID] = Profile{CharacterID: char.ID, AvatarURL: oldAvatar, AuraEffect: 3, BioData: map[string]string{"hobby": "h"}}

			_, err := service.UpdateImage(ctx, char.ID, tc.aura, tc.avatarID)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			stored := repo.profiles[char.ID]
			wantAura := 3
			if tc.wantErr == nil {
				wantAura = tc.aura
			}
			if stored.AvatarURL != tc.wantAvatar || stored.AuraEffect != wantAura || stored.BioData["hobby"] != "h" {
				t.Fatalf("stored %+v", stored)
			}
			view, err := service.GetImage(ctx, char.ID)
			wantID := ""
			if tc.unlocks.Avatar {
				wantID = strings.TrimSuffix(strings.TrimPrefix(tc.wantAvatar, "https://i.imgur.com/"), ".gif")
			}
			if err != nil || view.AvatarID != wantID || view.AuraEffect != wantAura || view.AvatarUnlocked != tc.unlocks.Avatar {
				t.Fatalf("GetImage = %+v, %v", view, err)
			}
			repo.profiles[char.ID] = Profile{CharacterID: char.ID, AvatarURL: "/icon/wish.gif"}
			if view, err := service.GetImage(ctx, char.ID); err != nil || view.AvatarID != "" {
				t.Fatalf("an avatar from elsewhere gave ID %q, %v", view.AvatarID, err)
			}
		})
	}
}

type errImageUnlocks struct {
	unlocks ImageUnlocks
	err     error
}

func (u errImageUnlocks) ImageUnlocks(context.Context, string) (ImageUnlocks, error) {
	return u.unlocks, u.err
}

func TestService_CanEditImage(t *testing.T) {
	ctx := context.Background()
	actor := corecharacter.Character{ID: "hero"}

	allowed, _ := NewService(newMockRepository(), WithImageUnlocks(errImageUnlocks{unlocks: ImageUnlocks{Image: true}}), WithTransactionProvider(txtest.Passthrough{}), WithTransactionRunner(txtest.UnusedRunner{}))
	if ok, err := allowed.CanEditImage(ctx, actor); err != nil || !ok {
		t.Fatalf("unlocked = (%t, %v), want (true, nil)", ok, err)
	}

	denied, _ := NewService(newMockRepository(), WithImageUnlocks(errImageUnlocks{}), WithTransactionProvider(txtest.Passthrough{}), WithTransactionRunner(txtest.UnusedRunner{}))
	if ok, err := denied.CanEditImage(ctx, actor); err != nil || ok {
		t.Fatalf("locked = (%t, %v), want (false, nil)", ok, err)
	}

	readErr := errors.New("unlock read failed")
	failing, _ := NewService(newMockRepository(), WithImageUnlocks(errImageUnlocks{err: readErr}), WithTransactionProvider(txtest.Passthrough{}), WithTransactionRunner(txtest.UnusedRunner{}))
	if ok, err := failing.CanEditImage(ctx, actor); ok || !errors.Is(err, readErr) {
		t.Fatalf("failing = (%t, %v), want (false, %v)", ok, err, readErr)
	}

	unconfigured, _ := NewService(newMockRepository(), WithTransactionProvider(txtest.Passthrough{}), WithTransactionRunner(txtest.UnusedRunner{}))
	if ok, err := unconfigured.CanEditImage(ctx, actor); ok || err == nil {
		t.Fatalf("unconfigured = (%t, %v), want error", ok, err)
	}
}
