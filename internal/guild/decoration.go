package guild

import (
	"context"
	"strings"
	"time"

	"github.com/witchcraze/party2re/internal/id"
)

const GoldMedal = "gold_medal"

var medalKinds = [...]string{"bronze_medal", "silver_medal", GoldMedal, "order", "trophy", "championship_cup", "champion_cup"}

// MedalKinds lists the decoration catalog in promotion order.
func MedalKinds() []string { return append([]string(nil), medalKinds[:]...) }

// Decoration is a display record, never a player membership or authority.
type Decoration struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Icon      string    `json:"icon"` // follows from Kind
	Ordinal   int       `json:"ordinal,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

func NewMedalDecoration(kind string, at time.Time) Decoration {
	return Decoration{
		ID: id.New(), Kind: kind, Icon: MedalAppearance(kind),
		CreatedAt: at.UTC(),
	}
}

// MedalAppearance names a medal's image by asset ID, medal_<kind>.
func MedalAppearance(kind string) string { return "medal_" + kind }

// WinMedalPromotion returns the tiers cleared by a match win, the medal that
// survives, and that tier's count including the new award.
func WinMedalPromotion(counts map[string]int) (cleared []string, awarded string, ordinal int) {
	for _, kind := range medalKinds[:len(medalKinds)-1] {
		if next := counts[kind] + 1; next < 5 {
			return cleared, kind, next
		}
		cleared = append(cleared, kind)
	}
	top := medalKinds[len(medalKinds)-1]
	return cleared, top, counts[top] + 1
}

// MakeGorgeous grants the guild decoration from an admitted Heaven wish.
// Transaction: RunInTx (joins the wish transaction).
// Lock Order: characters(2) -> guilds(7) -> guild_members(7) -> guild_decorations(8).
func (s *Service) MakeGorgeous(ctx context.Context, characterID string) error {
	characterID = strings.TrimSpace(characterID)
	if characterID == "" {
		return ErrCharacterNotFound
	}
	return s.txProvider.RunInTx(ctx, func(txCtx context.Context) error {
		if err := s.repo.LockCharacterForUpdate(txCtx, characterID); err != nil {
			return err
		}
		g, _, err := s.repo.GetGuildByCharacter(txCtx, characterID)
		if err != nil {
			return err
		}
		_, members, err := s.repo.GetGuildForUpdate(txCtx, g.ID)
		if err != nil {
			return err
		}
		for _, m := range members {
			if m.CharacterID == characterID && !m.IsPending {
				if err := s.repo.UpdateBgimg(txCtx, g.ID, "bg_god"); err != nil {
					return err
				}
				return s.repo.AddDecoration(txCtx, g.ID, NewMedalDecoration(GoldMedal, s.nowFunc()))
			}
		}
		return ErrCharacterNotInGuild
	})
}
