package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/medal"
	"github.com/witchcraze/party2re/internal/playercontext"
)

// MedalService is the medal castle surface.
type MedalService interface {
	GetRewards() []medal.Reward
	Claim(ctx context.Context, characterID string, itemID string) (corecharacter.Character, error)
}

type medalClaimRequest struct {
	ItemID string `json:"item_id"`
}

// MedalReward is one prize tier of ＠こうかん.
type MedalReward struct {
	Cost     int    `json:"cost"`
	ItemID   string `json:"item_id"`
	ItemName string `json:"item_name"`
}

// MedalSceneData is the actor's Small Medal balance and the prize tiers.
type MedalSceneData struct {
	Parent      string        `json:"parent"`
	SmallMedals int           `json:"small_medals"`
	Rewards     []MedalReward `json:"rewards"`
}

// MedalClaimResult is the exchanged prize, the remaining balance and the reply.
type MedalClaimResult struct {
	MedalReward
	SmallMedals int    `json:"small_medals"`
	Message     string `json:"message"`
}

func (r MedalClaimResult) placeEcho() commandEcho {
	return commandEcho{target: fmt.Sprintf("%d枚", r.Cost), reply: r.Message}
}

// medalShort carries the tier for medal.cgi's not-enough-medals $mes.
type medalShort struct{ cost int }

func (e medalShort) Error() string { return medal.ErrInsufficientMedals.Error() }
func (e medalShort) Unwrap() error { return medal.ErrInsufficientMedals }

// WithMedal configures the medal castle scene and its commands.
func WithMedal(service MedalService) Option {
	return func(h *Handler) {
		h.medals = service
		if service == nil {
			withActionCommand[medalClaimRequest]("medal_claim", nil, nil)(h)
			return
		}
		withEchoCommand("medal_claim", func(ctx context.Context, actor string, p medalClaimRequest) (MedalClaimResult, error) {
			reward := medalRewardView(service.GetRewards(), p.ItemID)
			char, err := service.Claim(ctx, actor, p.ItemID)
			if errors.Is(err, medal.ErrInsufficientMedals) {
				return MedalClaimResult{}, medalShort{reward.Cost}
			}
			if err != nil {
				return MedalClaimResult{}, err
			}
			return MedalClaimResult{MedalReward: reward, SmallMedals: char.SmallMedals,
				Message: fmt.Sprintf("これで小さなメダルが%d枚、わしのものじゃ！　褒美の%sは%sの預かり所に届けたぞ。", reward.Cost, reward.ItemName, char.Name)}, nil
		}, medalActionRejection)(h)
	}
}

func (h *Handler) medalSceneData(_ context.Context, r playercontext.Result) (any, error) {
	if h.medals == nil {
		return nil, errSceneNotConfigured
	}
	rewards := h.medals.GetRewards()
	views := make([]MedalReward, 0, len(rewards))
	for _, reward := range rewards {
		views = append(views, medalRewardView(rewards, reward.ItemID))
	}
	return MedalSceneData{Parent: "town", SmallMedals: r.Snapshot.Character.SmallMedals, Rewards: views}, nil
}

// medalRewardView finds itemID's tier; an unknown item yields a zero tier,
// which Claim rejects.
func medalRewardView(rewards []medal.Reward, itemID string) MedalReward {
	for _, reward := range rewards {
		if reward.ItemID == itemID {
			return MedalReward{Cost: reward.Cost, ItemID: reward.ItemID, ItemName: itemName(reward.ItemID)}
		}
	}
	return MedalReward{ItemID: itemID}
}

// itemName is the catalog display name, or the ID when the catalog lacks it.
func itemName(id string) string {
	catalog, err := coreitem.DefaultCatalog()
	if err != nil {
		return id
	}
	def, err := catalog.FindByID(id)
	if err != nil {
		return id
	}
	return def.Name
}

func medalActionRejection(err error) (int, ErrorDetail) {
	var short medalShort
	switch {
	case errors.Is(err, corecharacter.ErrNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "CHARACTER_NOT_FOUND", Message: "Character not found."}
	case errors.As(err, &short):
		return http.StatusConflict, ErrorDetail{Code: "MEDAL_INSUFFICIENT", Message: fmt.Sprintf("まだ足りんのう。その品なら小さなメダルを%d枚そろえておくれ。", short.cost)}
	case errors.Is(err, medal.ErrRewardNotFound):
		return http.StatusBadRequest, ErrorDetail{Code: "MEDAL_REWARD_NOT_FOUND", Message: "Choose one of the observed rewards."}
	default:
		return 0, ErrorDetail{}
	}
}

// The medal castle and its keeper use clean-room names (docs/design/medal.md);
// medal.cgi @words.
var medalFacility = facility{
	title: "メダル伯爵の城", commands: []string{"medal_claim"}, read: (*Handler).medalSceneData, placeLog: true,
	npc: &npcProfile{name: "@メダル伯爵", words: []string{
		"小さなメダルのことなら、このメダル伯爵に任せい！",
		"小さなメダルをくれるなら、わしの宝と取り替えてやるぞ。",
		"一枚たりとも見逃さんぞ。世界中の小さなメダルをここへ！",
		"小さなメダルの山に寝そべってみたいのう。背中が痛いかのう。",
		"ほれ、小さなメダルはないのか？　一枚でもよいぞ！",
		"小さなメダルはお主の家で使うのじゃ。それでわしの手元に届くぞ。",
		"魔物のすみかのずうっと奥に、小さなメダルが眠っておるそうじゃ。",
		"{name}の分は、どれどれ。小さなメダルを{medals}枚預かっておる。",
	}},
}
