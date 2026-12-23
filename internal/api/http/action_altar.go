package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/witchcraze/party2re/internal/altar"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/wishingwell"
)

// AltarService is the Altar of Rebirth surface used by its scene and commands.
type AltarService interface {
	GetStatus(ctx context.Context, characterID string) (altar.AltarStatus, error)
	Pray(ctx context.Context, characterID string) (altar.PrayResult, error)
	Wish(ctx context.Context, characterID string, itemID string) (altar.WishResult, error)
}

// WishingWellService is the Wishing Well command surface.
type WishingWellService interface {
	Exchange(ctx context.Context, req wishingwell.ExchangeRequest) (wishingwell.ExchangeResult, error)
}

type altarWishRequest struct {
	ItemID string `json:"item_id"`
}

type wishingWellExchangeRequest struct {
	Stat string `json:"stat"`
	SP   int    `json:"sp"`
}

// AltarSceneData is the actor's orb progress and the shared Ramia presence.
type AltarSceneData struct {
	Parent string `json:"parent"`
	altar.AltarStatus
}

// StoredStats are the character's own values as the sp_change.cgi and
// job_change.cgi headers print them; the character context's include held gear.
type StoredStats struct {
	SP      int `json:"sp"`
	Attack  int `json:"attack"`
	Defense int `json:"defense"`
	Agility int `json:"agility"`
}

func storedStats(char corecharacter.Character) StoredStats {
	return StoredStats{SP: char.SP, Attack: char.Stats.Attack, Defense: char.Stats.Defense, Agility: char.Stats.Agility}
}

// WishingWellSceneData is the actor's exchange eligibility and what it spends and raises.
type WishingWellSceneData struct {
	Parent string `json:"parent"`
	wishingwell.WishingWellStatus
	StoredStats
}

// AltarPrayResult, AltarWishResult and WishingWellExchangeResult add the
// speaker's reply (reborn.cgi ＠いのる/＠ねがう, sp_change.cgi $npc_com).
type AltarPrayResult struct {
	altar.PrayResult
	Message string `json:"message"`
}

type AltarWishResult struct {
	altar.WishResult
	Message string `json:"message"`
}

type WishingWellExchangeResult struct {
	wishingwell.ExchangeResult
	StatName  string            `json:"stat_name"`
	Character characterResponse `json:"character"`
	Message   string            `json:"message"`
}

func (r AltarPrayResult) placeEcho() commandEcho { return commandEcho{reply: r.Message} }
func (r AltarWishResult) placeEcho() commandEcho {
	return commandEcho{target: r.ItemName, reply: r.Message}
}
func (r WishingWellExchangeResult) placeEcho() commandEcho {
	return commandEcho{verb: r.StatName, target: fmt.Sprint(r.SPConsumed), reply: r.Message}
}

const (
	altarOrbsInsufficientReply = "まだ祈れません。オーブが足りないのです。どうか六つおそろえください。"
	altarAwakeningReply        = "殻を破れ、不死鳥よ！　再びその翼で天を渡れ！"
)

func altarWishReply(res altar.WishResult) AltarWishResult {
	msg := res.ItemName + "をお選びですね。冒険の途中でお使いなさい。異世界への道が開きます。"
	if res.DeliveredTo == "depot" {
		msg = fmt.Sprintf("%sは%sの預かり所に届けました。冒険の途中でお使いなさい。異世界への道が開きます。", res.ItemName, res.CharacterName)
	}
	return AltarWishResult{res, msg}
}

func wishingWellExchangeReply(res wishingwell.ExchangeResult) WishingWellExchangeResult {
	name := spStatNames[res.Stat]
	return WishingWellExchangeResult{
		StatName:       name,
		ExchangeResult: res,
		Character:      toCharacterResponse(res.Character),
		Message:        fmt.Sprintf("SPを%d、確かに受け取りました。あなたの%sを%d上げましたよ。", res.SPConsumed, name, res.StatIncrease),
	}
}

// WithAltar configures the altar scene observation and its commands.
func WithAltar(service AltarService) Option {
	return func(h *Handler) {
		h.altar = service
		if service == nil {
			withActionCommand[struct{}]("altar_pray", nil, nil)(h)
			withActionCommand[altarWishRequest]("altar_wish", nil, nil)(h)
			return
		}
		withEchoCommand("altar_pray", func(ctx context.Context, actor string, _ struct{}) (AltarPrayResult, error) {
			res, err := service.Pray(ctx, actor)
			if err != nil {
				return AltarPrayResult{}, err
			}
			return AltarPrayResult{res, altarAwakeningReply}, nil
		}, altarActionRejection)(h)
		withEchoCommand("altar_wish", func(ctx context.Context, actor string, p altarWishRequest) (AltarWishResult, error) {
			res, err := service.Wish(ctx, actor, p.ItemID)
			if err != nil {
				return AltarWishResult{}, err
			}
			return altarWishReply(res), nil
		}, altarActionRejection)(h)
	}
}

// WithWishingWell configures the wishing well exchange command.
func WithWishingWell(service WishingWellService) Option {
	return func(h *Handler) {
		if service == nil {
			withActionCommand[wishingWellExchangeRequest]("wishingwell_exchange", nil, nil)(h)
			return
		}
		withEchoCommand("wishingwell_exchange", func(ctx context.Context, actor string, p wishingWellExchangeRequest) (WishingWellExchangeResult, error) {
			stat, err := parseSPExchangeStat(p.Stat)
			if err != nil {
				return WishingWellExchangeResult{}, err
			}
			res, err := service.Exchange(ctx, wishingwell.ExchangeRequest{CharacterID: actor, Stat: stat, SP: p.SP})
			if err != nil {
				return WishingWellExchangeResult{}, err
			}
			return wishingWellExchangeReply(res), nil
		}, wishingWellActionRejection)(h)
	}
}

func (h *Handler) altarSceneData(ctx context.Context, r playercontext.Result) (any, error) {
	if h.altar == nil {
		return nil, errSceneNotConfigured
	}
	status, err := h.altar.GetStatus(ctx, r.Snapshot.Character.ID)
	if err != nil {
		return nil, err
	}
	return AltarSceneData{Parent: "town", AltarStatus: status}, nil
}

func (h *Handler) wishingWellSceneData(_ context.Context, r playercontext.Result) (any, error) {
	char := r.Snapshot.Character
	return WishingWellSceneData{Parent: "town", WishingWellStatus: wishingwell.StatusOf(char), StoredStats: storedStats(char)}, nil
}

func altarActionRejection(err error) (int, ErrorDetail) {
	switch {
	case errors.Is(err, corecharacter.ErrNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "CHARACTER_NOT_FOUND", Message: "Character not found."}
	case errors.Is(err, altar.ErrInsufficientOrbs):
		return http.StatusBadRequest, ErrorDetail{Code: "ALTAR_INSUFFICIENT_ORBS", Message: altarOrbsInsufficientReply}
	case errors.Is(err, altar.ErrRamiaAwakened):
		return http.StatusConflict, ErrorDetail{Code: "ALTAR_RAMIA_AWAKENED", Message: "The phoenix is already awakened."}
	case errors.Is(err, altar.ErrRamiaNotAwakened):
		return http.StatusConflict, ErrorDetail{Code: "ALTAR_RAMIA_NOT_AWAKENED", Message: "The phoenix is not awakened."}
	case errors.Is(err, altar.ErrInvalidWishItem):
		return http.StatusBadRequest, ErrorDetail{Code: "ALTAR_INVALID_WISH_ITEM", Message: "Choose one of the observed wish items."}
	default:
		return 0, ErrorDetail{}
	}
}

func wishingWellActionRejection(err error) (int, ErrorDetail) {
	switch {
	case errors.Is(err, corecharacter.ErrNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "CHARACTER_NOT_FOUND", Message: "Character not found."}
	case errors.Is(err, wishingwell.ErrInvalidTargetStat):
		return http.StatusBadRequest, ErrorDetail{Code: "WISHINGWELL_INVALID_STAT", Message: "Choose mhp, mmp, at, df or ag."}
	case errors.Is(err, wishingwell.ErrInvalidSPAmount):
		return http.StatusBadRequest, ErrorDetail{Code: "WISHINGWELL_INVALID_SP", Message: "SP must be at least 1."}
	case errors.Is(err, wishingwell.ErrInsufficientSP):
		return http.StatusBadRequest, ErrorDetail{Code: "WISHINGWELL_INSUFFICIENT_SP", Message: "Not enough SP."}
	case errors.Is(err, wishingwell.ErrJobMemoryActive):
		return http.StatusConflict, ErrorDetail{Code: "WISHINGWELL_JOB_MEMORY", Message: "記憶から呼び戻した職のSPは、ここではお受けできません。"}
	case errors.Is(err, wishingwell.ErrOverLevelRestricted):
		return http.StatusConflict, ErrorDetail{Code: "WISHINGWELL_OVER_LEVEL", Message: "限界を超えたあなたの能力は、SPの力ではもう伸ばせません。"}
	default:
		return 0, ErrorDetail{}
	}
}

var altarFacility = facility{
	title: "復活の祭壇", commands: []string{"altar_pray", "altar_wish"}, read: (*Handler).altarSceneData, placeLog: true,
	present: func(_ *Handler, _ context.Context, _ playercontext.Result, data any) scenePresentation {
		// Legacy ＠いのる lists Ramia as a member until she leaves (reborn.cgi:81-84).
		if data.(AltarSceneData).RamiaPresent {
			return scenePresentation{members: []PlaceMember{{Kind: "npc", Name: altar.RamiaMemberName, Color: npcColor}}}
		}
		return scenePresentation{}
	},
	npc: &npcProfile{name: altar.NPCName, wordsOf: mikoNPCWords},
}

var wishingWellFacility = facility{
	title: "願いの泉", commands: []string{"wishingwell_exchange"}, read: (*Handler).wishingWellSceneData, placeLog: true,
	npc: &npcProfile{name: wishingwell.NPCName, words: wishingWellWords},
}

// reborn.cgi @words, chosen by the character's orb state.
var (
	mikoGuardingWords = []string{
		"この卵を、昼も夜も。私たちが見守っているのです。", "世界に散ったオーブを六つ。どうか、お供えください。",
		"卵の中で眠るのは不死鳥。再び空を舞う日を待っています。", "今日は何曜日でしょう。巡り会えるオーブが日によって違うそうですよ。",
	}
	mikoReadyWords    = []string{"ついに六つ。六つともそろったのですね。長い長い日々でした。", "声を合わせて。心を合わせて。私たちとお祈りを。"}
	mikoAwakenedWords = []string{
		"冒険の途中でこの道具を使えば、異世界への道が開きます。",
		"扉が開くのは、道具を使ったその一度きりですよ。",
		"そのとき居合わせた仲間も、あなたと一緒に異世界へ渡れます。",
	}
)

func mikoNPCWords(_ *Handler, _ context.Context, char corecharacter.Character) ([]string, error) {
	return mikoWords(char), nil
}

// mikoWords returns the lines the shrine maiden may say to char.
func mikoWords(char corecharacter.Character) []string {
	switch {
	case char.IsRamiaAwakened():
		return mikoAwakenedWords
	case char.HasAllOrbs():
		return mikoReadyWords
	default:
		return mikoGuardingWords
	}
}

// wishingWellWords are sp_change.cgi @words; {name} and {sp} are the speaker's.
var wishingWellWords = []string{
	"レベルを一つ上げるたびに、スキルポイントが1ずつたまりますよ。",
	"早くためたいのなら、同じ職に繰り返し転職してごらんなさい。",
	"{name}、手元のスキルポイントは{sp}ですね。",
	"覚えたい技があるのなら、その分のポイントは残しておきなさい。",
	"心が決まったら、スキルポイントを泉へどうぞ。",
	"ささげてくだされば、お礼に{name}の能力を伸ばしましょう。",
	"泉にささげたポイントはお返しできません。よくお考えくださいね。",
	"今の職の技を身につけるには、スキルポイントが要りますよ。",
}

func parseSPExchangeStat(s string) (corecharacter.SPExchangeStat, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "mhp", "hp", "max_hp", "maxhp", "たいりょく", "体力", "ｈｐ":
		return corecharacter.SPExchangeMaxHP, nil
	case "mmp", "mp", "max_mp", "maxmp", "まりょく", "魔力", "ｍｐ":
		return corecharacter.SPExchangeMaxMP, nil
	case "at", "atk", "attack", "こうげき", "攻撃", "攻撃力":
		return corecharacter.SPExchangeAttack, nil
	case "df", "def", "defense", "ぼうぎょ", "防御", "守備力":
		return corecharacter.SPExchangeDefense, nil
	case "ag", "agi", "agility", "すばやさ", "素早さ":
		return corecharacter.SPExchangeAgility, nil
	default:
		return "", corecharacter.ErrInvalidTargetStat
	}
}

var spStatNames = map[corecharacter.SPExchangeStat]string{
	corecharacter.SPExchangeMaxHP:   "ＨＰ",
	corecharacter.SPExchangeMaxMP:   "ＭＰ",
	corecharacter.SPExchangeAttack:  "攻撃力",
	corecharacter.SPExchangeDefense: "守備力",
	corecharacter.SPExchangeAgility: "素早さ",
}
