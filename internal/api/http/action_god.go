package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/god"
	"github.com/witchcraze/party2re/internal/playercontext"
)

// GodService is the God surface used by the god/u_god scenes and god_wish.
type GodService interface {
	GetWishes(ctx context.Context, characterID string, realm god.Realm) ([]god.Wish, error)
	GrantWish(ctx context.Context, characterID, wishID string) (god.WishResult, error)
}

type godWishRequest struct {
	WishID string `json:"wish_id"`
}

// GodSceneData is the realm the actor's visit stands in and its wish list.
type GodSceneData struct {
	Parent string     `json:"parent"`
	Realm  god.Realm  `json:"realm"`
	Wishes []god.Wish `json:"wishes"`
}

// godWishResponse adds the god's HTTP-owned reply to the service result.
type godWishResponse struct {
	god.WishResult
	Character characterResponse `json:"character"`
	NPCSpeech string            `json:"npc_speech"`
}

func (r godWishResponse) placeEcho() commandEcho {
	if r.Refused {
		return commandEcho{}
	}
	return commandEcho{target: r.Wish.Name, reply: r.NPCSpeech}
}

// WithGod configures the god scenes and the god_wish command.
func WithGod(service GodService) Option {
	return func(h *Handler) {
		h.god = service
		if service == nil {
			withActionCommand[godWishRequest]("god_wish", nil, nil)(h)
			return
		}
		withEchoCommand("god_wish", func(ctx context.Context, actor string, p godWishRequest) (godWishResponse, error) {
			res, err := service.GrantWish(ctx, actor, p.WishID)
			if err != nil {
				return godWishResponse{}, err
			}
			return godWishResponse{WishResult: res, Character: toCharacterResponse(res.Character), NPCSpeech: godWishNPCSpeech(res)}, nil
		}, godActionRejection)(h)
	}
}

func (h *Handler) godSceneData(ctx context.Context, r playercontext.Result) (any, error) {
	if h.god == nil {
		return nil, errSceneNotConfigured
	}
	realm := god.Realm(r.Snapshot.Character.GodVisit)
	wishes, err := h.god.GetWishes(ctx, r.Snapshot.Character.ID, realm)
	if err != nil {
		return nil, err
	}
	return GodSceneData{Parent: "town", Realm: realm, Wishes: append([]god.Wish{}, wishes...)}, nil
}

// godWishNPCSpeech is ＠ねがう's reply; both realms share the grant line
// (god.cgi:172–175, u_god.cgi:66–68), and a refusal is the wish's $mes.
func godWishNPCSpeech(res god.WishResult) string {
	name := res.Character.Name
	if !res.Refused {
		return fmt.Sprintf("%sよ、「%s」という願いは今、成就した。\nさあ、帰るがよい。%sよ、また縁があれば会おう。", name, res.Wish.Name, name)
	}
	switch res.Wish.ID {
	case god.WishLover:
		return "人の心は私にも操れぬ。まずは自分から声をかけてみよ。"
	case god.WishStats:
		return name + "よ、私が授けられる力にも限りがある。今のお前にはもう足せぬ。"
	case god.WishCelestialDragon:
		return name + "よ、今のお前こそ天竜人ではないか。"
	default: // Underworld tier limit (u_god.cgi:19–23)
		return "すでに限度に達しておる。私とて、これ以上は枠を広げられぬ。"
	}
}

func godActionRejection(err error) (int, ErrorDetail) {
	switch {
	case errors.Is(err, corecharacter.ErrNotFound), errors.Is(err, god.ErrCharacterNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "CHARACTER_NOT_FOUND", Message: "Character not found."}
	case errors.Is(err, god.ErrNotAdmitted):
		return http.StatusConflict, ErrorDetail{Code: "GOD_NOT_ADMITTED", Message: "No god visit is recorded."}
	case errors.Is(err, god.ErrWishNotFound), errors.Is(err, god.ErrInvalidWishID):
		return http.StatusBadRequest, ErrorDetail{Code: "GOD_WISH_NOT_FOUND", Message: "Choose one of the observed wishes."}
	case errors.Is(err, god.ErrWishRequirement):
		return http.StatusConflict, ErrorDetail{Code: "GOD_WISH_REQUIREMENT", Message: "The wish requirements are not met."}
	default:
		return 0, ErrorDetail{}
	}
}

// god.cgi/u_god.cgi @words and shiraberu_npc.
var (
	godWords    = []string{"{name}よ、長い道のりであったな。願いを一つ聞こう。{name}よ、何を望む？"}
	godFacility = facility{title: "天界", commands: []string{"god_wish"}, read: (*Handler).godSceneData, placeLog: true,
		npc: &npcProfile{name: "@神", words: godWords, inspect: "@神「私に頼む前に、己の手でどこまで届くか試してみよ。」",
			offer: &npcOffer{action: "god_wish", label: god.SecretMaidWish().Name, params: map[string]any{"wish_id": god.WishSecretMaid}}}}
	underworldGodFacility = facility{title: "天界?", commands: []string{"god_wish"}, read: (*Handler).godSceneData, placeLog: true,
		npc: &npcProfile{name: "@神?", words: godWords, silent: true}}
)
