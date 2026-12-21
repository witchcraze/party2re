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

var genderLabels = map[corecharacter.Gender]string{corecharacter.GenderMale: "男", corecharacter.GenderFemale: "女"}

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

const passwordChangedReply = "ログインするときのパスワードを新しいものに変更したぞ\n念のため、一度ログアウトしてログインしたほうがよいぞ"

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

// genderRefusal carries the facts of seitenkan's $mes lines.
type genderRefusal struct {
	error
	name, job, to string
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
			h.leavePlace(ctx, actor) // the member row carries the old name (leave_member)
			return namingResult(char, commandEcho{
				target:  char.Name,
				outcome: fmt.Sprintf("%sは %d Gをささげました", before.Name, character.NameChangeCost),
				reply: fmt.Sprintf("今から %s は %s と名乗るがよい\nログインするときのプレイヤー名も変わったから注意するんじゃぞ！\n念のため、一度ログアウトしてログインしたほうがよいぞ",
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
				return NamingResult{}, genderRefusal{err, before.Name, h.jobName(before.JobID), to}
			}
			return namingResult(char, commandEcho{
				target: to,
				reply: fmt.Sprintf("%sをやめて%sとして生きていくのだな。それでは…カッ！！\n%sは今から%sとしての人生の始まりじゃ",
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
		return http.StatusBadRequest, ErrorDetail{Code: "NAMING_INVALID_NAME", Message: "新しい名前は8文字以内で入力してください。空白や一部の記号は使えません"}
	case errors.Is(err, character.ErrNameAlreadyTaken), errors.Is(err, character.ErrSameName):
		return http.StatusConflict, ErrorDetail{Code: "NAMING_NAME_TAKEN", Message: "すでに同じ名前のプレイヤーが存在します"}
	case errors.Is(err, character.ErrInsufficientGold):
		return http.StatusConflict, ErrorDetail{Code: "NAMING_INSUFFICIENT_GOLD", Message: fmt.Sprintf("名前の変更には %d G必要じゃ", character.NameChangeCost)}
	case errors.Is(err, character.ErrInGuildDisallowed):
		return http.StatusConflict, ErrorDetail{Code: "NAMING_IN_GUILD", Message: "名前を変更するには、一度ギルドを脱退する必要があるぞ"}
	case errors.Is(err, character.ErrExileInvolvedDisallowed):
		return http.StatusConflict, ErrorDetail{Code: "NAMING_EXILE_INVOLVED", Message: "追放投票に関わっている場合は、名前を変更することはできんぞ"}
	case errors.Is(err, character.ErrActiveMarketDisallowed):
		return http.StatusConflict, ErrorDetail{Code: "NAMING_FLEAMARKET_LISTED", Message: "フリーマーケットに出品していると、名前は変更できんぞ"}
	case errors.Is(err, corecharacter.ErrNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "CHARACTER_NOT_FOUND", Message: "Character not found."}
	default:
		return 0, ErrorDetail{}
	}
}

func passwordChangeRejection(err error) (int, ErrorDetail) {
	switch {
	case errors.Is(err, coreplayer.ErrAuthentication):
		return http.StatusForbidden, ErrorDetail{Code: "NAMING_WRONG_PASSWORD", Message: "変更できませんでした。現在のパスワードを確認してください"}
	case errors.Is(err, coreplayer.ErrInvalidPassword), errors.Is(err, coreplayer.ErrPasswordTooLong):
		return http.StatusBadRequest, ErrorDetail{Code: "NAMING_INVALID_PASSWORD", Message: "パスワードは15文字以上、72バイト以内で、プレイヤー名と同じものは使えません"}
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
		return http.StatusConflict, ErrorDetail{Code: "NAMING_SAME_GENDER", Message: fmt.Sprintf("すでに%sは%sじゃぞ", facts.name, facts.to)}
	case errors.Is(err, character.ErrInsufficientGold):
		return http.StatusConflict, ErrorDetail{Code: "NAMING_INSUFFICIENT_GOLD", Message: facts.to + "に性転換するためのお金が足りぬぞ"}
	case errors.Is(err, character.ErrGenderIncompatibleWithJob):
		return http.StatusConflict, ErrorDetail{Code: "NAMING_JOB_GENDER_FIXED", Message: fmt.Sprintf("職業が %s は性転換することはできぬぞ", facts.job)}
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
		"ここは命名の館じゃ。ここではお主の名前やパスワード、性別を変えることができのじゃ",
		"名前を変えるということは運命を変えるということじゃ。とても大きなことなのじゃ",
		"命名神の怒りに触れる名前にすると、存在が消されるらしいから気をつけることじゃ",
		fmt.Sprintf("料金は以下の通りとなっておる。\n名前変更 %d G\nパスワード変更 無料\n性別変更%d G", character.NameChangeCost, character.GenderChangeCost),
		"ギルドに参加している場合は、名前を変更することができんぞ",
	}},
}
