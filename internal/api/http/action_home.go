package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
)

type sleepRequest struct {
	TargetHomeID string `json:"target_home_id"`
}

type houseBuildRequest struct {
	TownID     string `json:"town_id"`
	HouseStyle string `json:"house_style"`
}

type homeColorRequest struct {
	Color string `json:"color"`
}

type homeItemUseRequest struct {
	InstanceID string `json:"instance_id"`
}

type homePhraseTeachRequest struct {
	Phrase string `json:"phrase"`
}

type homePhraseForgetRequest struct {
	PhraseID string `json:"phrase_id"`
}

type houseBuildResult struct {
	*home.TownHouse
	commandEcho
}

type homeNoticeAckRequest struct {
	NoticeIDs []string `json:"notice_ids"`
}

type homeLetterSendRequest struct {
	RecipientName string `json:"recipient_name"`
	Content       string `json:"content"`
}

type homeLetterRequest struct {
	LetterID string `json:"letter_id"`
}

// HomeLetterResult names the letter a read or delete command applied to.
type HomeLetterResult struct {
	LetterID string `json:"letter_id"`
}

// HomeColorResult is the colour ＠からー set.
type HomeColorResult struct {
	Color string `json:"color"`
	commandEcho
}

// homePhraseTaught is the taught phrase a resident repeats (lib/home.cgi:459–461).
type homePhraseTaught struct {
	home.CompanionPhrase
	commandEcho
}

// HomeNoticeAckResult lists the notices the owner acknowledged.
type HomeNoticeAckResult struct {
	NoticeIDs []string `json:"notice_ids"`
}

// HomeForgetResult names the forgotten phrase, as legacy ＠ことばをわすれさせる.
type HomeForgetResult struct {
	PhraseID string `json:"phrase_id"`
	commandEcho
}

// WithHome configures the Home scene and its Gateway commands. Owner-only
// commands always act on the actor's own home; the scene admits them only there.
func WithHome(service HomeService) Option {
	return func(h *Handler) {
		h.homes = service
		withHomeTokenIssue(h)
		withEchoCommand("home_sleep", func(ctx context.Context, actor string, p sleepRequest) (homeSleepResponse, error) {
			value, err := service.Sleep(ctx, actor, p.TargetHomeID)
			if err != nil {
				return homeSleepResponse{}, err
			}
			return newHomeSleepResponse(value), nil
		}, homeActionRejection)(h)
		withActionCommand("home_wake", func(ctx context.Context, actor string, _ struct{}) (any, error) {
			value, err := service.Wake(ctx, actor)
			if err != nil {
				return nil, err
			}
			return newWakeResponse(value), nil
		}, homeActionRejection)(h)
		withEchoCommand("house_build", func(ctx context.Context, actor string, p houseBuildRequest) (houseBuildResult, error) {
			built, err := service.BuildHouse(ctx, actor, p.TownID, p.HouseStyle)
			if err != nil {
				return houseBuildResult{}, err
			}
			return houseBuildResult{built, commandEcho{target: p.HouseStyle,
				reply: built.OwnerName + "の家が完成しました。所有期限は" + leaseEnd(built.ExpiresAt) + "です。"}}, nil
		}, homeActionRejection)(h)
		// Legacy rows are written after the action, in the colour it just set (lib/home.cgi:205–206).
		withEchoCommand("home_color", func(ctx context.Context, actor string, p homeColorRequest) (HomeColorResult, error) {
			color, err := service.SetCharacterColor(ctx, actor, p.Color)
			if err != nil {
				return HomeColorResult{}, err
			}
			return HomeColorResult{color, commandEcho{target: color, outcome: "名前の色を" + color + "に設定しました。", color: color}}, nil
		}, homeActionRejection)(h)
		withEchoCommand("home_item_use", func(ctx context.Context, actor string, p homeItemUseRequest) (homeItemUseResponse, error) {
			value, err := service.UseHomeItem(ctx, actor, p.InstanceID)
			if err != nil {
				return homeItemUseResponse{}, err
			}
			return newHomeItemUseResponse(value), nil
		}, homeActionRejection)(h)
		withEchoCommand("home_phrase_teach", func(ctx context.Context, actor string, p homePhraseTeachRequest) (homePhraseTaught, error) {
			characters, err := h.homeCharacterCount(ctx, actor)
			if err != nil {
				return homePhraseTaught{}, err
			}
			taught, err := service.TeachCompanionPhrase(ctx, actor, p.Phrase, characters)
			if err != nil {
				return homePhraseTaught{}, err
			}
			return homePhraseTaught{taught.CompanionPhrase, commandEcho{target: taught.Phrase, speaker: taught.Resident, reply: taught.Phrase}}, nil
		}, homeActionRejection)(h)
		withEchoCommand("home_phrase_forget", func(ctx context.Context, actor string, p homePhraseForgetRequest) (HomeForgetResult, error) {
			forgotten, err := service.ForgetCompanionPhrase(ctx, p.PhraseID, actor)
			if err != nil {
				return HomeForgetResult{}, err
			}
			return HomeForgetResult{p.PhraseID, commandEcho{target: forgotten.Phrase, reply: forgotten.Phrase + "を仲間の覚えた言葉から外しました。"}}, nil
		}, homeActionRejection)(h)
		withActionCommand("home_notice_ack", func(ctx context.Context, actor string, p homeNoticeAckRequest) (any, error) {
			if err := service.ClearDeliveryNotices(ctx, actor, p.NoticeIDs); err != nil {
				return nil, err
			}
			return HomeNoticeAckResult{NoticeIDs: append([]string{}, p.NoticeIDs...)}, nil
		}, homeActionRejection)(h)
		// Legacy addresses a letter by the recipient's name (send_letter).
		withActionCommand("home_letter_send", func(ctx context.Context, actor string, p homeLetterSendRequest) (any, error) {
			recipient, err := h.recipientByName(ctx, p.RecipientName)
			if err != nil {
				return nil, err
			}
			letter, err := service.SendLetter(ctx, actor, recipient.ID, p.Content)
			if isTextValidationError(err) {
				return nil, invalidLetterError{err}
			}
			// SendLetter reports a recipient deleted after the lookup as ErrCharacterNotFound.
			if errors.Is(err, home.ErrCharacterNotFound) {
				return nil, placelog.RecipientNotFoundError{Name: recipient.Name}
			}
			return letter, err
		}, homeActionRejection)(h)
		withActionCommand("home_letter_read", func(ctx context.Context, actor string, p homeLetterRequest) (any, error) {
			return HomeLetterResult{LetterID: p.LetterID}, service.ReadLetter(ctx, p.LetterID, actor)
		}, homeActionRejection)(h)
		deleteDef, known := actionDefinition("home_letter_delete")
		if !known {
			panic("action command is not in the catalog: home_letter_delete")
		}
		if _, exists := h.actionCommands["home_letter_delete"]; exists {
			panic("action command already registered: home_letter_delete")
		}
		h.actionCommands["home_letter_delete"] = actionCommand{reject: homeActionRejection, prepare: func(raw json.RawMessage) (func(context.Context, string, string, playercontext.Result) (any, error), error) {
			var p homeLetterRequest
			if err := decodeActionParams(raw, deleteDef.RequiredParams, &p); err != nil {
				return nil, err
			}
			return func(ctx context.Context, _ string, actor string, current playercontext.Result) (any, error) {
				var dest string
				if current.Navigation != nil {
					dest = current.Navigation.Selection.Destination
				}
				var box home.LetterBox
				switch dest {
				case "home_inbox":
					box = home.LetterBoxInbox
				case "home_outbox":
					box = home.LetterBoxOutbox
				default:
					return nil, fmt.Errorf("unexpected scene for home_letter_delete: %q", dest)
				}
				return HomeLetterResult{LetterID: p.LetterID}, service.DeleteLetter(ctx, p.LetterID, actor, box)
			}, nil
		}}
	}
}

// Legacy ＠はなす in a home (home.cgi hanasu) has a resident speak one of the
// visited home's taught phrases.
const homeNobodyHere = "家の中からは返事がありません。"

func (h *Handler) homeCharacterCount(ctx context.Context, ownerID string) (int, error) {
	rows, err := h.placeMembers.Read(ctx, placelog.Place{Kind: "home", ID: ownerID}, time.Now())
	if err != nil {
		return 0, err
	}
	return len(rows), nil
}

// homeTalk speaks for a weighted resident of the observed home. Without phrases
// the resident stays silent, as legacy logs no empty $npc_com.
func homeTalk(h *Handler, ctx context.Context, current playercontext.Result) (NPCResult, error) {
	ownerID := homeOwner(current.Navigation, current.Snapshot.Character.ID)
	characters, err := h.homeCharacterCount(ctx, ownerID)
	if err != nil {
		return NPCResult{}, err
	}
	talk, err := h.homes.TalkToCompanion(ctx, ownerID, characters)
	if errors.Is(err, home.ErrNoPetsAtHome) {
		return NPCResult{Dialogue: homeNobodyHere, Private: true}, nil
	}
	if err != nil {
		return NPCResult{}, err
	}
	h.appendNPCLog(ctx, current, talkVerb, talk.PetName, talk.Phrase, "")
	if talk.Phrase == "" {
		return NPCResult{}, nil
	}
	return NPCResult{NPCName: talk.PetName, Dialogue: talk.Phrase}, nil
}

// invalidLetterError keeps letter text failures apart from phrase text
// failures; it deliberately does not unwrap.
type invalidLetterError struct{ error }

func homeActionRejection(err error) (int, ErrorDetail) {
	if status, detail := speechRejection(err); status != 0 {
		return status, detail
	}
	var refusal home.ItemRefusal
	var stillSleeping home.StillSleepingError
	switch {
	case errors.As(err, &refusal):
		return http.StatusBadRequest, ErrorDetail{Code: "HOME_ITEM_CANNOT_USE", Message: itemRefusalMessage(refusal)}
	case errors.Is(err, home.ErrAlreadySleeping):
		return http.StatusConflict, ErrorDetail{Code: "HOME_ALREADY_SLEEPING", Message: "Character is already sleeping."}
	case errors.As(err, &stillSleeping) && stillSleeping.Remaining > 0:
		secs := int(math.Ceil(stillSleeping.Remaining.Seconds()))
		return http.StatusConflict, ErrorDetail{
			Code:    "HOME_STILL_SLEEPING",
			Message: fmt.Sprintf("Sleep duration has not elapsed; recovery is not ready (%dm%02ds remaining).", secs/60, secs%60),
		}
	case errors.Is(err, home.ErrStillSleeping):
		return http.StatusConflict, ErrorDetail{Code: "HOME_STILL_SLEEPING", Message: "Sleep duration has not elapsed; recovery is not ready."}
	case errors.Is(err, home.ErrNotSleeping):
		return http.StatusConflict, ErrorDetail{Code: "HOME_NOT_SLEEPING", Message: "Character is not sleeping."}
	case errors.Is(err, home.ErrWakeInProgress):
		return http.StatusConflict, ErrorDetail{Code: "HOME_WAKE_IN_PROGRESS", Message: "Wake recovery is already in progress."}
	case errors.Is(err, home.ErrCharacterNotFound), errors.Is(err, corecharacter.ErrNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "CHARACTER_NOT_FOUND", Message: "Character not found."}
	case errors.Is(err, home.ErrInvalidTownID):
		return http.StatusBadRequest, ErrorDetail{Code: "HOME_INVALID_TOWN", Message: "Invalid town."}
	case errors.Is(err, home.ErrInvalidHouseStyle):
		return http.StatusBadRequest, ErrorDetail{Code: "HOME_INVALID_HOUSE_STYLE", Message: "This house style cannot be built in this town."}
	case errors.Is(err, home.ErrInsufficientFunds):
		return http.StatusBadRequest, ErrorDetail{Code: "HOME_INSUFFICIENT_GOLD", Message: "Insufficient gold."}
	case errors.Is(err, home.ErrTownMaxHousesReached):
		return http.StatusConflict, ErrorDetail{Code: "HOME_TOWN_FULL", Message: "This town has reached its house limit."}
	case errors.Is(err, home.ErrAlreadyOwnsHouse):
		return http.StatusConflict, ErrorDetail{Code: "HOME_ALREADY_OWNED", Message: "You already own a house."}
	case errors.Is(err, corecharacter.ErrInvalidColor):
		return http.StatusBadRequest, ErrorDetail{Code: "HOME_INVALID_COLOR", Message: "Enter a 6-digit hex color code starting with #."}
	case errors.Is(err, home.ErrItemNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "HOME_ITEM_NOT_FOUND", Message: "Choose one of the observed home items."}
	case errors.Is(err, home.ErrCannotUseHere):
		return http.StatusBadRequest, ErrorDetail{Code: "HOME_ITEM_CANNOT_USE", Message: "Choose an item that can be used at Home."}
	case errors.Is(err, home.ErrNoPetsAtHome):
		return http.StatusConflict, ErrorDetail{Code: "HOME_NO_RESIDENTS", Message: "There is no monster at Home to teach."}
	case errors.Is(err, home.ErrPhraseTooLong):
		return http.StatusBadRequest, ErrorDetail{Code: "HOME_PHRASE_TOO_LONG", Message: "Phrase must be 120 characters or fewer."}
	case errors.Is(err, home.ErrEmptyPhrase), isTextValidationError(err):
		return http.StatusBadRequest, ErrorDetail{Code: "HOME_INVALID_PHRASE", Message: "Phrase must be one nonempty line of plain text."}
	case errors.Is(err, home.ErrPhraseNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "HOME_PHRASE_NOT_FOUND", Message: "Choose one of the observed phrases."}
	// Another character's letter is indistinguishable from a missing one.
	case errors.Is(err, home.ErrLetterNotFound), errors.Is(err, home.ErrForbidden):
		return http.StatusNotFound, ErrorDetail{Code: "HOME_LETTER_NOT_FOUND", Message: "Choose one of the observed letters."}
	case errors.Is(err, home.ErrLetterThrottled):
		return http.StatusTooManyRequests, ErrorDetail{Code: "HOME_LETTER_THROTTLED", Message: "Letters are being sent too quickly. Wait before sending another."}
	case errors.Is(err, home.ErrEmptyContent), errors.Is(err, home.ErrContentTooLong), errors.As(err, new(invalidLetterError)):
		return http.StatusBadRequest, ErrorDetail{Code: "HOME_INVALID_LETTER", Message: "Letter must be nonempty plain text within the length limit."}
	default:
		return 0, ErrorDetail{}
	}
}
