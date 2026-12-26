package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/playercontext"
)

// namingNPCName is a clean-room name; the original's belongs to another game (rule 00 §3).
const namingNPCName = "@命名師"

var (
	genderLabels        = map[corecharacter.Gender]string{corecharacter.GenderMale: "男", corecharacter.GenderFemale: "女"}
	englishGenderLabels = map[corecharacter.Gender]string{corecharacter.GenderMale: "male", corecharacter.GenderFemale: "female"}
)

type nameChangeRequest struct {
	Name string `json:"name"`
}

type genderChangeRequest struct {
	Gender corecharacter.Gender `json:"gender"`
}

type passwordChangeRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

// PasswordChangeResult is the NPC's reply; neither password is echoed or logged.
type PasswordChangeResult struct {
	Message string `json:"message"`
	commandEcho
}

// callerSessionKey carries the request's bearer credential, the session a password change keeps.
type callerSessionKey struct{}

const passwordChangedReply = "パスワードの変更は済んだぞ。\nいったんログアウトして、新しいパスワードで入れるか確かめておくれ。"

// NamingHallSceneData is the actor's gender and the fees of ＠なまえ and ＠せいてんかん.
type NamingHallSceneData struct {
	Parent           string               `json:"parent"`
	Gender           corecharacter.Gender `json:"gender"`
	NameChangeCost   int                  `json:"name_change_cost"`
	GenderChangeCost int                  `json:"gender_change_cost"`
}

// NamingResult is the actor after the change and the NPC's reply.
type NamingResult struct {
	Name    string               `json:"name"`
	Gender  corecharacter.Gender `json:"gender"`
	Gold    int                  `json:"gold"`
	Message string               `json:"message"`
	commandEcho
}

// genderRefusal carries actor facts for gender-change rejection messages.
type genderRefusal struct {
	error
	name, job string
	to        corecharacter.Gender
}

func (e genderRefusal) Unwrap() error { return e.error }

// namingCommands connects ＠なまえ, ＠ぱすわーど and ＠せいてんかん (name_change.cgi).
func namingCommands(characters CharacterService) Option {
	return func(h *Handler) {
		withEchoCommand("name_change", func(ctx context.Context, actor string, p nameChangeRequest) (NamingResult, error) {
			before, err := characters.Get(ctx, actor)
			if err != nil {
				return NamingResult{}, err
			}
			char, err := characters.ChangeName(ctx, actor, p.Name)
			if err != nil {
				return NamingResult{}, err
			}
			return namingResult(char, commandEcho{
				target:  char.Name,
				outcome: fmt.Sprintf("%sは改名料として%d Gを支払いました。", before.Name, character.NameChangeCost),
				reply: fmt.Sprintf("%sよ、お主の新しい名は「%s」じゃ。\nログインにも新しい名を使うんじゃぞ。一度ログアウトして確かめておくれ。",
					before.Name, char.Name),
			}), nil
		}, nameChangeRejection)(h)
		withEchoCommand("gender_change", func(ctx context.Context, actor string, p genderChangeRequest) (NamingResult, error) {
			to, ok := genderLabels[p.Gender]
			if !ok {
				return NamingResult{}, character.ErrInvalidGender
			}
			before, err := characters.Get(ctx, actor)
			if err != nil {
				return NamingResult{}, err
			}
			char, err := characters.ChangeGender(ctx, actor, p.Gender)
			if err != nil {
				return NamingResult{}, genderRefusal{err, before.Name, h.jobName(before.JobID), p.Gender}
			}
			return namingResult(char, commandEcho{
				target: to,
				reply: fmt.Sprintf("%sから%sへ、か。よし、目を閉じておれ。\nさあ、%sよ。お主はもう%sじゃ。",
					genderLabels[before.Gender], to, char.Name, to),
			}), nil
		}, genderChangeRejection)(h)
		withEchoCommand("password_change", func(ctx context.Context, actor string, p passwordChangeRequest) (PasswordChangeResult, error) {
			char, err := characters.Get(ctx, actor)
			if err != nil {
				return PasswordChangeResult{}, err
			}
			keep, _ := ctx.Value(callerSessionKey{}).(string)
			if err := h.players.ChangePassword(ctx, char.PlayerID, keep, p.CurrentPassword, p.NewPassword); err != nil {
				if status, _ := passwordChangeRejection(err); status == 0 { // known rejections must stay matchable
					err = redactBearerError(err, keep, "password change failed (backend message redacted)")
				}
				return PasswordChangeResult{}, err
			}
			// Legacy whispers ＠ぱすわーど>new password to the actor; the password itself is never stored.
			return PasswordChangeResult{Message: passwordChangedReply, commandEcho: commandEcho{reply: passwordChangedReply, whisper: true}}, nil
		}, passwordChangeRejection)(h)
		command := h.actionCommands["password_change"]
		command.credentials, command.callerSession = true, true
		h.actionCommands["password_change"] = command
	}
}

func namingResult(char corecharacter.Character, echo commandEcho) NamingResult {
	return NamingResult{Name: char.Name, Gender: char.Gender, Gold: char.Money, Message: echo.reply, commandEcho: echo}
}

func nameChangeRejection(err error) (int, ErrorDetail) {
	switch {
	case errors.Is(err, character.ErrInvalidName):
		return http.StatusBadRequest, ErrorDetail{Code: "NAMING_INVALID_NAME", Message: "Player name must be 1 to 8 characters without whitespace or prohibited characters."}
	case errors.Is(err, character.ErrNameAlreadyTaken), errors.Is(err, character.ErrSameName):
		return http.StatusConflict, ErrorDetail{Code: "NAMING_NAME_TAKEN", Message: "A player with that name already exists. Choose another name."}
	case errors.Is(err, character.ErrInsufficientGold):
		return http.StatusConflict, ErrorDetail{Code: "NAMING_INSUFFICIENT_GOLD", Message: fmt.Sprintf("Not enough gold (%d G required to change name).", character.NameChangeCost)}
	case errors.Is(err, character.ErrInGuildDisallowed):
		return http.StatusConflict, ErrorDetail{Code: "NAMING_IN_GUILD", Message: "Leave your guild before changing your name."}
	case errors.Is(err, character.ErrExileInvolvedDisallowed):
		return http.StatusConflict, ErrorDetail{Code: "NAMING_EXILE_INVOLVED", Message: "You cannot change your name while involved in an exile petition."}
	case errors.Is(err, character.ErrActiveMarketDisallowed):
		return http.StatusConflict, ErrorDetail{Code: "NAMING_FLEAMARKET_LISTED", Message: "You cannot change your name while you have a Flea Market listing."}
	case errors.Is(err, corecharacter.ErrNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "CHARACTER_NOT_FOUND", Message: "Character not found."}
	default:
		return 0, ErrorDetail{}
	}
}

func passwordChangeRejection(err error) (int, ErrorDetail) {
	switch {
	case errors.Is(err, coreplayer.ErrAuthentication):
		return http.StatusForbidden, ErrorDetail{Code: "NAMING_WRONG_PASSWORD", Message: "The current password is incorrect."}
	case errors.Is(err, coreplayer.ErrInvalidPassword), errors.Is(err, coreplayer.ErrPasswordTooLong):
		return http.StatusBadRequest, ErrorDetail{Code: "NAMING_INVALID_PASSWORD", Message: "Password must be at least 15 characters, at most 72 bytes, and differ from your player name."}
	case errors.Is(err, corecharacter.ErrNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "CHARACTER_NOT_FOUND", Message: "Character not found."}
	default:
		return 0, ErrorDetail{}
	}
}

func genderChangeRejection(err error) (int, ErrorDetail) {
	var facts genderRefusal
	errors.As(err, &facts)
	switch {
	case errors.Is(err, character.ErrInvalidGender):
		return http.StatusBadRequest, ErrorDetail{Code: "NAMING_INVALID_GENDER", Message: "Choose m or f."}
	case errors.Is(err, character.ErrSameGender):
		return http.StatusConflict, ErrorDetail{Code: "NAMING_SAME_GENDER", Message: fmt.Sprintf("%s is already %s.", facts.name, englishGenderLabels[facts.to])}
	case errors.Is(err, character.ErrInsufficientGold):
		return http.StatusConflict, ErrorDetail{Code: "NAMING_INSUFFICIENT_GOLD", Message: fmt.Sprintf("Not enough gold to change gender to %s (%d G required).", englishGenderLabels[facts.to], character.GenderChangeCost)}
	case errors.Is(err, character.ErrGenderIncompatibleWithJob):
		return http.StatusConflict, ErrorDetail{Code: "NAMING_JOB_GENDER_FIXED", Message: fmt.Sprintf("Cannot change gender while job is %s.", facts.job)}
	case errors.Is(err, corecharacter.ErrNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "CHARACTER_NOT_FOUND", Message: "Character not found."}
	default:
		return 0, ErrorDetail{}
	}
}

// namingHallFacility is 命名の館.
var namingHallFacility = facility{
	title: "命名の館", commands: []string{"name_change", "password_change", "gender_change"}, placeLog: true,
	read: func(_ *Handler, _ context.Context, r playercontext.Result) (any, error) {
		return NamingHallSceneData{Parent: "town", Gender: r.Snapshot.Character.Gender,
			NameChangeCost: character.NameChangeCost, GenderChangeCost: character.GenderChangeCost}, nil
	},
	npc: &npcProfile{name: namingNPCName, words: []string{
		"お主が変えたいのは名前か、性別か。それともパスワードかの？",
		"新しい名で呼ばれるたび、お主の運命も変わってゆく。大事に選ぶのじゃぞ。",
		"命名神を怒らせるような名はよせ。名どころか、お主まで消えるというぞ。",
		fmt.Sprintf("改名は%d G、性別の変更は%d Gじゃ。パスワードなら一銭もいらん。", character.NameChangeCost, character.GenderChangeCost),
		"ギルドの一員であるうちは、今の名を通すのじゃ。",
	}},
}
