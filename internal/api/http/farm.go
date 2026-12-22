package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/monster"
	"github.com/witchcraze/party2re/internal/playercontext"
)

// MonsterService is the Monster Grandpa (farm.cgi) surface used by its scene and commands.
type MonsterService interface {
	GetSummary(ctx context.Context, characterID string) (monster.MonsterBoxSummary, error)
	BringToHome(ctx context.Context, characterID, instanceID string) (monster.MonsterInstance, error)
	DepositToBox(ctx context.Context, characterID, instanceID string) (monster.MonsterInstance, error)
	Rename(ctx context.Context, characterID, instanceID, newName string) (monster.MonsterInstance, string, error)
	SendMonster(ctx context.Context, senderCharID, recipientCharID, instanceID string) (monster.MonsterInstance, error)
	ReleaseMonster(ctx context.Context, characterID, instanceID string) (monster.MonsterInstance, error)
}

type farmMonsterRequest struct {
	InstanceID string `json:"instance_id"`
}

type farmRenameRequest struct {
	InstanceID string `json:"instance_id"`
	CustomName string `json:"custom_name"`
}

type farmSendRequest struct {
	InstanceID    string `json:"instance_id"`
	RecipientName string `json:"recipient_name"`
}

// FarmSceneData is the actor's boxed and home monsters with their counts.
type FarmSceneData struct {
	Parent string `json:"parent"`
	monster.MonsterBoxSummary
}

// FarmResult is a Monster Grandpa command outcome with @モンジィ's reply.
type FarmResult struct {
	target  string
	Monster monster.MonsterInstance `json:"monster"`
	Message string                  `json:"message"`
}

// farmRecipientFullError names the recipient, as legacy's reply does.
type farmRecipientFullError struct{ name string }

func (e farmRecipientFullError) Error() string { return "recipient monster box is full: " + e.name }

func (r FarmResult) placeEcho() commandEcho { return commandEcho{target: r.target, reply: r.Message} }

// WithMonster configures the Monster Grandpa scene observation and its commands.
func WithMonster(service MonsterService) Option {
	return func(h *Handler) {
		h.monster = service
		if service == nil {
			withActionCommand[farmMonsterRequest]("farm_bring_home", nil, nil)(h)
			withActionCommand[farmRenameRequest]("farm_rename", nil, nil)(h)
			withActionCommand[farmMonsterRequest]("farm_deposit", nil, nil)(h)
			withActionCommand[farmSendRequest]("farm_send", nil, nil)(h)
			withActionCommand[farmMonsterRequest]("farm_release", nil, nil)(h)
			return
		}
		// Replies are farm.cgi's $npc_com lines.
		withEchoCommand("farm_bring_home", func(ctx context.Context, actor string, p farmMonsterRequest) (FarmResult, error) {
			char, err := h.characters.Get(ctx, actor)
			if err != nil {
				return FarmResult{}, err
			}
			inst, err := service.BringToHome(ctx, actor, p.InstanceID)
			if err != nil {
				return FarmResult{}, err
			}
			return FarmResult{target: inst.CustomName, Monster: inst, Message: char.Name + "の家に" + inst.CustomName + "が着いたぞ。仲良く暮らすんじゃよ。"}, nil
		}, farmRejection)(h)
		withEchoCommand("farm_rename", func(ctx context.Context, actor string, p farmRenameRequest) (FarmResult, error) {
			inst, former, err := service.Rename(ctx, actor, p.InstanceID, p.CustomName)
			if err != nil {
				return FarmResult{}, err
			}
			return FarmResult{target: former + "＠なまえ>" + inst.CustomName, Monster: inst, Message: former + "の新しい名は「" + inst.CustomName + "」じゃ。よく似合うのう。"}, nil
		}, farmRejection)(h)
		withEchoCommand("farm_deposit", func(ctx context.Context, actor string, p farmMonsterRequest) (FarmResult, error) {
			inst, err := service.DepositToBox(ctx, actor, p.InstanceID)
			if err != nil {
				return FarmResult{}, err
			}
			return FarmResult{target: inst.CustomName, Monster: inst, Message: inst.CustomName + "の世話はわしに任せておくれ。"}, nil
		}, farmRejection)(h)
		// Legacy addresses a gift by the recipient's name (okuru).
		withEchoCommand("farm_send", func(ctx context.Context, actor string, p farmSendRequest) (FarmResult, error) {
			recipient, err := h.recipientByName(ctx, p.RecipientName)
			if err != nil {
				return FarmResult{}, err
			}
			name := recipient.Name
			inst, err := service.SendMonster(ctx, actor, recipient.ID, p.InstanceID)
			if errors.Is(err, monster.ErrRecipientNotFound) {
				return FarmResult{}, recipientNotFoundError{name: name}
			}
			if errors.Is(err, monster.ErrRecipientBoxFull) {
				return FarmResult{}, farmRecipientFullError{name: name}
			}
			if err != nil {
				return FarmResult{}, err
			}
			return FarmResult{target: inst.CustomName + "＠あいて>" + name, Monster: inst, Message: inst.CustomName + "なら、もう" + name + "のモンスター預かり所に着いたぞ。安心しておくれ。"}, nil
		}, farmRejection)(h)
		withEchoCommand("farm_release", func(ctx context.Context, actor string, p farmMonsterRequest) (FarmResult, error) {
			inst, err := service.ReleaseMonster(ctx, actor, p.InstanceID)
			if err != nil {
				return FarmResult{}, err
			}
			return FarmResult{target: inst.CustomName, Monster: inst, Message: inst.CustomName + "を野に放したぞ。元気で暮らすんじゃぞ。"}, nil
		}, farmRejection)(h)
	}
}

func (h *Handler) farmSceneData(ctx context.Context, r playercontext.Result) (any, error) {
	if h.monster == nil {
		return nil, errSceneNotConfigured
	}
	summary, err := h.monster.GetSummary(ctx, r.Snapshot.Character.ID)
	if err != nil {
		return nil, err
	}
	return FarmSceneData{Parent: "town", MonsterBoxSummary: summary}, nil
}

func farmRejection(err error) (int, ErrorDetail) {
	var missing recipientNotFoundError
	var full farmRecipientFullError
	switch {
	case errors.As(err, &missing):
		return http.StatusNotFound, ErrorDetail{Code: "RECIPIENT_NOT_FOUND", Message: missing.name + "という名前のプレイヤーが見つかりません。"}
	case errors.As(err, &full):
		return http.StatusConflict, ErrorDetail{Code: "FARM_RECIPIENT_FULL", Message: full.name + "のモンスター預かり所に空きがないため、送れません。"}
	case errors.Is(err, monster.ErrHomeFull):
		return http.StatusConflict, ErrorDetail{Code: "FARM_HOME_FULL", Message: "家が満員です。先にモンスターを預けてください。"}
	case errors.Is(err, monster.ErrDuplicatePetNameAtHome):
		return http.StatusConflict, ErrorDetail{Code: "FARM_HOME_NAME_TAKEN", Message: "家のモンスターと名前が重なっています。「＠なづける」で別の名前をつけてください。"}
	case errors.Is(err, monster.ErrBoxFull):
		return http.StatusConflict, ErrorDetail{Code: "FARM_BOX_FULL", Message: "すまんのう。預かり所は満員で、今は引き取れんのじゃ。"}
	case errors.Is(err, monster.ErrNameTooLong):
		return http.StatusBadRequest, ErrorDetail{Code: "FARM_NAME_TOO_LONG", Message: "名前が長すぎます。8文字以内にしてください。"}
	case errors.Is(err, monster.ErrInvalidName):
		return http.StatusBadRequest, ErrorDetail{Code: "FARM_INVALID_NAME", Message: "Monster name contains whitespace or a forbidden character."}
	case errors.Is(err, monster.ErrInvalidLocation):
		return http.StatusConflict, ErrorDetail{Code: "FARM_WRONG_LOCATION", Message: "That monster is not where this command takes it from."}
	// Another character's monster is reported as missing, never confirmed.
	case errors.Is(err, monster.ErrMonsterNotFound), errors.Is(err, monster.ErrForbidden):
		return http.StatusNotFound, ErrorDetail{Code: "FARM_MONSTER_NOT_FOUND", Message: "Choose one of the observed monsters."}
	case errors.Is(err, monster.ErrCharacterNotFound), errors.Is(err, corecharacter.ErrNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "CHARACTER_NOT_FOUND", Message: "Character not found."}
	default:
		return 0, ErrorDetail{}
	}
}

var farmFacility = facility{
	title: "モンスターじいさん", commands: []string{"farm_bring_home", "farm_rename", "farm_deposit", "farm_send", "farm_release"},
	read: (*Handler).farmSceneData, placeLog: true,
	npc: &npcProfile{name: "@モンジィ", wordsOf: farmWords},
}

// farmWords are farm.cgi @words. The home limit reads the box capacity
// (docs/design/monster.md#capacity); the 30-monster line is legacy's literal text.
func farmWords(_ *Handler, _ context.Context, char corecharacter.Character) ([]string, error) {
	return []string{
		"@モンジィの名は聞いたことがあろう？　モンスターの相談なら、わしの出番じゃ。",
		"何度も負かした相手に、すっかりなつかれることもあるんじゃよ。",
		"人のそばにおるのが好きなモンスターもおるからのう。",
		"{name}、あの子らには分かるんじゃなあ、その強さが。",
		fmt.Sprintf("家で一緒に暮らせるのは%d匹までじゃ。", monster.BoxCapacityForCharacter(char)),
		"ここで世話ができるのは30匹までじゃ。寂しいが、いっぱいになったら＠わかれるで野に帰してやるんじゃよ。",
		"新しい仲間を迎えたいなら、預かり所に空きを作っておくんじゃぞ。",
		"腕を磨いて相手をしのげば、仲間になってくれる見込みも増すぞ。",
		"むにゃ……。おや、何の話じゃったかの？",
	}, nil
}
