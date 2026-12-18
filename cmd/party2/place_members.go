package main

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/witchcraze/party2re/internal/api/http"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
)

// placeMemberLogout removes the account's character from its place member
// list on logout, as legacy ろぐあうと calls leave_member (lib/system.cgi:944-975).
// The member list is display context, so a failed removal only logs: the
// entry expires on its own and logout still proceeds.
type placeMemberLogout struct {
	http.PlayerService
	characters interface {
		GetForPlayer(ctx context.Context, playerID string) (corecharacter.Character, error)
	}
	members interface {
		Leave(ctx context.Context, characterID string) error
	}
}

func (s placeMemberLogout) Logout(ctx context.Context, sessionID string) error {
	var charID string
	if !strings.HasPrefix(strings.TrimSpace(sessionID), coreplayer.APITokenPrefix) {
		if p, err := s.Authenticate(ctx, sessionID); err == nil {
			char, err := s.characters.GetForPlayer(ctx, p.ID)
			if err == nil {
				charID = char.ID
			} else if !errors.Is(err, corecharacter.ErrNotFound) {
				slog.WarnContext(ctx, "place member not removed on logout", slog.String("error", err.Error()))
			}
		} else if !errors.Is(err, coreplayer.ErrAuthentication) && !errors.Is(err, coreplayer.ErrPlayerBanned) {
			slog.WarnContext(ctx, "place members not removed on logout because authentication failed")
		}
	}
	if err := s.PlayerService.Logout(ctx, sessionID); err != nil {
		return err
	}
	if charID != "" {
		if err := s.members.Leave(ctx, charID); err != nil {
			slog.WarnContext(ctx, "place member not removed on logout", slog.String("character_id", charID), slog.String("error", err.Error()))
		}
	}
	return nil
}
