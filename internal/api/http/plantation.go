package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/plantation"
	"github.com/witchcraze/party2re/internal/playercontext"
)

// PlantationService is the seed garden surface used by its scene and commands.
type PlantationService interface {
	GetStatus(ctx context.Context, characterID string) (plantation.StatusResponse, error)
	Sow(ctx context.Context, characterID string, seedID string) (plantation.SowResult, error)
	Fertilize(ctx context.Context, characterID string, fertilizerID string) (plantation.FertilizeResult, error)
	Harvest(ctx context.Context, characterID string) (plantation.HarvestResult, error)
}

type plantationSowRequest struct {
	SeedID string `json:"seed_id"`
}

type plantationFertilizeRequest struct {
	FertilizerID string `json:"fertilizer_id"`
}

// PlantationSceneData is the actor's plot, the seeds on sale and the usable
// fertilizers (item fertilizers only while held, as legacy lists them).
type PlantationSceneData struct {
	Parent string `json:"parent"`
	plantation.StatusResponse
}

// PlantationResult is a seed garden command outcome with the gardener's reply.
type PlantationResult struct {
	target   string
	Plot     *plantation.Plot          `json:"plot,omitempty"`
	Withered bool                      `json:"withered,omitempty"`
	Yields   []plantation.HarvestYield `json:"yields,omitempty"`
	Message  string                    `json:"message"`
}

func (r PlantationResult) placeEcho() commandEcho {
	return commandEcho{target: r.target, reply: r.Message}
}

// WithPlantation configures the seed garden scene observation and its commands.
func WithPlantation(service PlantationService) Option {
	return func(h *Handler) {
		h.plantation = service
		if service == nil {
			withActionCommand[plantationSowRequest]("plantation_sow", nil, nil)(h)
			withActionCommand[plantationFertilizeRequest]("plantation_fertilize", nil, nil)(h)
			withActionCommand[struct{}]("plantation_harvest", nil, nil)(h)
			return
		}
		withEchoCommand("plantation_sow", func(ctx context.Context, actor string, p plantationSowRequest) (PlantationResult, error) {
			res, err := service.Sow(ctx, actor, p.SeedID)
			if err != nil {
				return PlantationResult{}, err
			}
			return PlantationResult{target: res.SeedName, Plot: &res.Plot, Message: res.SeedName + "を土に埋めたよ。何が育つかな？"}, nil
		}, plantationRejection)(h)
		withEchoCommand("plantation_fertilize", func(ctx context.Context, actor string, p plantationFertilizeRequest) (PlantationResult, error) {
			res, err := service.Fertilize(ctx, actor, p.FertilizerID)
			if err != nil {
				return PlantationResult{}, err
			}
			return PlantationResult{target: res.FertilizerName, Plot: &res.Plot, Message: res.FertilizerName + "を畑にまいたよ。大きく育て！"}, nil
		}, plantationRejection)(h)
		withEchoCommand("plantation_harvest", func(ctx context.Context, actor string, _ struct{}) (PlantationResult, error) {
			res, err := service.Harvest(ctx, actor)
			if err != nil {
				return PlantationResult{}, err
			}
			return PlantationResult{Withered: res.Withered, Yields: res.Yields, Message: harvestMessage(res)}, nil
		}, plantationRejection)(h)
	}
}

// harvestMessage follows plantation.cgi shukaku/getSeed.
func harvestMessage(res plantation.HarvestResult) string {
	if res.Withered {
		return res.SeedName + "、残念だけど芽を出さずに枯れちゃった。"
	}
	var b strings.Builder
	b.WriteString("見て、今日の収穫だよ！\n")
	for _, y := range res.Yields {
		fmt.Fprintf(&b, "%s × %d個\n", y.ItemName, y.Quantity)
	}
	b.WriteString("採れた分は全部、倉庫に届けたよ。")
	return b.String()
}

func (h *Handler) plantationSceneData(ctx context.Context, r playercontext.Result) (any, error) {
	if h.plantation == nil {
		return nil, errSceneNotConfigured
	}
	status, err := h.plantation.GetStatus(ctx, r.Snapshot.Character.ID)
	if err != nil {
		return nil, err
	}
	return PlantationSceneData{Parent: "town", StatusResponse: status}, nil
}

func plantationRejection(err error) (int, ErrorDetail) {
	var applied plantation.FertilizerAppliedError
	switch {
	case errors.Is(err, corecharacter.ErrNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "CHARACTER_NOT_FOUND", Message: "Character not found."}
	case errors.Is(err, plantation.ErrInvalidSeedID):
		return http.StatusBadRequest, ErrorDetail{Code: "PLANTATION_INVALID_SEED", Message: "Choose one of the observed seeds."}
	case errors.Is(err, plantation.ErrInvalidFertilizerID), errors.Is(err, plantation.ErrMissingFertilizerItem):
		return http.StatusBadRequest, ErrorDetail{Code: "PLANTATION_INVALID_FERTILIZER", Message: "Choose one of the observed fertilizers."}
	case errors.Is(err, plantation.ErrInsufficientGold):
		return http.StatusConflict, ErrorDetail{Code: "PLANTATION_INSUFFICIENT_GOLD", Message: "所持金が足りないため、購入できません。"}
	case errors.Is(err, plantation.ErrPlotAlreadySown):
		return http.StatusConflict, ErrorDetail{Code: "PLANTATION_ALREADY_SOWN", Message: "畑にはすでに種がまいてあります。収穫してから次の種をまいてください。"}
	case errors.As(err, &applied):
		return http.StatusConflict, ErrorDetail{Code: "PLANTATION_ALREADY_FERTILIZED", Message: "この畑にはすでに" + applied.Name + "を使っています。"}
	case errors.Is(err, plantation.ErrNoActivePlot), errors.Is(err, plantation.ErrPlotNotFound):
		return http.StatusConflict, ErrorDetail{Code: "PLANTATION_NO_PLOT", Message: "畑が空です。種を選んでまいてください。"}
	case errors.Is(err, plantation.ErrCropNotMatured):
		return http.StatusConflict, ErrorDetail{Code: "PLANTATION_NOT_MATURED", Message: "まだ収穫できません。種をまいた翌日以降にお越しください。"}
	default:
		return 0, ErrorDetail{}
	}
}

var plantationFacility = facility{
	title: "種菜園", commands: []string{"plantation_sow", "plantation_fertilize", "plantation_harvest"},
	read: (*Handler).plantationSceneData, placeLog: true,
	npc: &npcProfile{name: "@ロータス", wordsOf: plantationWords},
}

// plantationWords are plantation.cgi @words; the tips name a random seed and
// one of the first seven fertilizers ($ferts[int(rand($#ferts-7))+1]).
func plantationWords(*Handler, context.Context, corecharacter.Character) ([]string, error) {
	seeds, ferts := plantation.AllSeeds(), plantation.AllFertilizers()
	return []string{
		"土の中から何が顔を出すかな？　わくわくするね！",
		"今日まいた分は、明日になったら採りに来てね。",
		"肥料のおかげで芽の数が増えたり、もっといいものが採れたりするんだ。",
		"枯れる心配が増す肥料もあるから、よく選んでね。",
		"持ち物を見てみて。畑の肥やしになるものもあるんだよ。",
		"気になる種は見つかった？",
		"違うものを収穫したいときは、種を替えてみてね。",
		"今日の一押しは" + seeds[random.Intn(len(seeds))].Name + "だよ。",
		"肥料なら" + ferts[random.Intn(7)].Name + "を試してみない？",
	}, nil
}
