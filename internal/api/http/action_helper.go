package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/helperquest"
	"github.com/witchcraze/party2re/internal/playercontext"
)

// HelperService is the helper quest surface used by its scene and helper_complete.
type HelperService interface {
	ListQuests(ctx context.Context, now time.Time) ([]helperquest.Quest, error)
	CompleteQuest(ctx context.Context, characterID, questID string, now time.Time) (helperquest.CompletionResult, error)
}

type helperCompleteRequest struct {
	QuestID string `json:"quest_id"` // empty only exchanges expired requests
}

// HelperQuest is one board request with its reward's display name.
type HelperQuest struct {
	helperquest.Quest
	RewardName string `json:"reward_name"`
}

// HelperSceneData is the shared request board (＠みる), expired requests included.
type HelperSceneData struct {
	Parent string        `json:"parent"`
	Quests []HelperQuest `json:"quests"`
}

// HelperCompleteResult is the resolved request (null for renewal only), the
// expired requests exchanged for new ones and the clerk's reply.
type HelperCompleteResult struct {
	CompletedQuest *HelperQuest        `json:"completed_quest"`
	Renewed        []helperquest.Quest `json:"renewed"`
	Message        string              `json:"message"`
}

func (r HelperCompleteResult) placeEcho() commandEcho {
	e := commandEcho{reply: r.Message}
	if r.CompletedQuest != nil {
		e.target = r.CompletedQuest.Title
	}
	return e
}

// helperRefusal carries the request for helper.cgi's refusal $mes.
type helperRefusal struct {
	quest helperquest.Quest
	err   error
}

func (e helperRefusal) Error() string { return e.err.Error() }
func (e helperRefusal) Unwrap() error { return e.err }

// WithHelper configures the helper quest scene and helper_complete.
func WithHelper(service HelperService) Option {
	return func(h *Handler) {
		h.helpers = service
		if service == nil {
			withActionCommand[helperCompleteRequest]("helper_complete", nil, nil)(h)
			return
		}
		withEchoCommand("helper_complete", func(ctx context.Context, actor string, p helperCompleteRequest) (HelperCompleteResult, error) {
			now := time.Now().UTC()
			res, err := service.CompleteQuest(ctx, actor, p.QuestID, now)
			if errors.Is(err, helperquest.ErrGuildRequired) || errors.Is(err, helperquest.ErrInsufficientItems) {
				if quest, ok := findHelperQuest(ctx, service, p.QuestID, now); ok {
					return HelperCompleteResult{}, helperRefusal{quest, err}
				}
			}
			if err != nil {
				return HelperCompleteResult{}, err
			}
			return helperCompleteResult(res), nil
		}, helperActionRejection)(h)
	}
}

func findHelperQuest(ctx context.Context, service HelperService, id string, now time.Time) (helperquest.Quest, bool) {
	quests, err := service.ListQuests(ctx, now)
	if err != nil {
		return helperquest.Quest{}, false
	}
	for _, q := range quests {
		if q.ID == id {
			return q, true
		}
	}
	return helperquest.Quest{}, false
}

// helperCompleteResult composes ＠かいけつ's $npc_com lines (helper.cgi:112–128).
func helperCompleteResult(res helperquest.CompletionResult) HelperCompleteResult {
	out := HelperCompleteResult{Renewed: append([]helperquest.Quest{}, res.Renewed...)}
	var lines []string
	if res.CompletedQuest != nil {
		q := helperQuestView(*res.CompletedQuest)
		out.CompletedQuest = &q
		name := ""
		if res.Character != nil {
			name = res.Character.Name
		}
		lines = append(lines, fmt.Sprintf("%s をお預かりしました。お礼の %s は%sさんの預かり所へ届けておきますね。", helperDetail(q.Quest), q.RewardName, name))
	}
	for _, old := range res.Renewed {
		lines = append(lines, fmt.Sprintf("『%s』は期限まで解決されなかったため、新しい依頼に入れ替わりました。", old.Title))
	}
	out.Message = strings.Join(lines, "\n")
	return out
}

func helperQuestView(q helperquest.Quest) HelperQuest {
	return HelperQuest{Quest: q, RewardName: itemName(q.RewardItemID)}
}

// helperDetail is the legacy clear condition, e.g. "やくそう 3 個".
func helperDetail(q helperquest.Quest) string {
	unit := map[helperquest.QuestKind]string{helperquest.KindWeapon: "本", helperquest.KindArmor: "着", helperquest.KindItem: "個", helperquest.KindMonster: "匹"}[q.Kind]
	return fmt.Sprintf("%s %d %s", q.TargetName, q.RequiredCount, unit)
}

func (h *Handler) helperSceneData(ctx context.Context, _ playercontext.Result) (any, error) {
	if h.helpers == nil {
		return nil, errSceneNotConfigured
	}
	quests, err := h.helpers.ListQuests(ctx, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	views := make([]HelperQuest, 0, len(quests))
	for _, q := range quests {
		views = append(views, helperQuestView(q))
	}
	return HelperSceneData{Parent: "town", Quests: views}, nil
}

func helperActionRejection(err error) (int, ErrorDetail) {
	var refusal helperRefusal
	hasQuest := errors.As(err, &refusal)
	switch {
	case errors.Is(err, corecharacter.ErrNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "CHARACTER_NOT_FOUND", Message: "Character not found."}
	case errors.Is(err, helperquest.ErrQuestNotFound):
		return http.StatusBadRequest, ErrorDetail{Code: "HELPER_QUEST_NOT_FOUND", Message: "Choose one of the observed requests."}
	case errors.Is(err, helperquest.ErrQuestAlreadyDone):
		return http.StatusConflict, ErrorDetail{Code: "HELPER_QUEST_COMPLETED", Message: "The request is already resolved."}
	case errors.Is(err, helperquest.ErrGuildRequired):
		message := "この依頼はギルドに所属している人向けなの。ギルドに入ってから引き受けてね。"
		if hasQuest {
			message = refusal.quest.Title + "はギルド所属の人向けの依頼なの。ギルドに入ってから引き受けてね。"
		}
		return http.StatusConflict, ErrorDetail{Code: "HELPER_GUILD_REQUIRED", Message: message}
	case errors.Is(err, helperquest.ErrInsufficientItems):
		message := "必要な数に届いていないようです。預かり所や牧場を確認してみてください。"
		if hasQuest {
			message = helperDetail(refusal.quest) + " が足りていないようです。準備が整ったらまた声をかけてくださいね。"
		}
		return http.StatusConflict, ErrorDetail{Code: "HELPER_CONDITION_UNMET", Message: message}
	default:
		return 0, ErrorDetail{}
	}
}

// 手助けクエスト keeps its legacy title; the clerk uses a clean-room name
// (docs/design/rescue-and-helper.md).
var helperFacility = facility{
	title: "手助けクエスト", commands: []string{"helper_complete"}, read: (*Handler).helperSceneData, placeLog: true,
	npc: &npcProfile{name: "@ミモザ", words: []string{
		"困りごとを抱えた人からの頼みごとを引き受けているの。何でも気軽に見ていってね。",
		"品物や魔物を探している人がいるの。頼まれたものを届けてもらえると助かるわ。",
		"お礼には錬金に使う素材など、お店では並ばない品を用意しているわ。",
		"ときどき条件が厳しいレアクエストも届くの。手ごわいぶん、よそでは見かけないお礼が待っているわよ。",
		"ずっと残ったままの頼みごとは、期限を過ぎると新しい依頼に入れ替わるの。",
	}},
}
