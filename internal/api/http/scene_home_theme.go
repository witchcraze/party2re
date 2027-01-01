package http

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/witchcraze/party2re/internal/theme"
)

// ThemeService offers the image packs a player can choose for their own screen.
type ThemeService interface {
	Choices() []theme.Choice
	Current(ctx context.Context, characterID string) (string, error)
	Choose(ctx context.Context, characterID, id string) (theme.Choice, error)
}

// HomeTheme is a choice of ＠けしき by the name it is typed with.
type HomeTheme struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type homeThemeRequest struct {
	Theme string `json:"theme"`
}

func homeTheme(c theme.Choice) HomeTheme {
	switch c.ID {
	case theme.Default:
		c.Name = "おまかせ"
	case theme.Hours:
		c.Name = "時間帯にあわせる"
	}
	return HomeTheme{ID: c.ID, Name: c.Name}
}

func homeThemes(choices []theme.Choice) []HomeTheme {
	themes := make([]HomeTheme, len(choices))
	for i, c := range choices {
		themes[i] = homeTheme(c)
	}
	return themes
}

// WithThemes configures ＠けしき and the theme in the player's own context.
func WithThemes(themes ThemeService) Option {
	return func(h *Handler) {
		h.themes = themes
		withActionCommand("home_theme", func(ctx context.Context, actor string, p homeThemeRequest) (any, error) {
			chosen, err := themes.Choose(ctx, actor, p.Theme)
			if err != nil {
				return nil, err
			}
			return homeTheme(chosen), nil
		}, func(err error) (int, ErrorDetail) {
			if !errors.Is(err, theme.ErrUnknown) {
				return 0, ErrorDetail{}
			}
			var offered []string
			for _, t := range homeThemes(themes.Choices()) {
				offered = append(offered, t.ID+" ("+t.Name+")")
			}
			return http.StatusBadRequest, ErrorDetail{Code: "HOME_THEME_UNKNOWN", Message: "Choose one of these themes: " + strings.Join(offered, ", ") + "."}
		})(h)
	}
}
