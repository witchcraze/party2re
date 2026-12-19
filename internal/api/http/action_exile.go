package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/exile"
)

// ExileService is the exile vote board exposed through the Gateway.
type ExileService interface {
	GetBoard(ctx context.Context, actorID string) (exile.Board, error)
	Petition(ctx context.Context, actorID, targetName, reason string, now time.Time) (exile.Petition, error)
	Vote(ctx context.Context, actorID, targetName string, approve bool, now time.Time) (exile.VoteResult, error)
}

type exilePetitionParams struct {
	TargetName string `json:"target_name"`
	Reason     string `json:"reason"`
}

type exileVoteParams struct {
	TargetName string `json:"target_name"`
}

// Exile results carry exile.cgi's $npc_com as their place echo.
type exilePetitionResult struct {
	exile.Petition
	commandEcho
}

type exileVoteResult struct {
	exile.VoteResult
	commandEcho
}

// WithExile configures the exile board scene and its Gateway commands.
func WithExile(service ExileService) Option {
	return func(h *Handler) {
		h.exile = service
		if service == nil {
			withEchoCommand[exilePetitionParams, exilePetitionResult]("exile_petition", nil, nil)(h)
			withEchoCommand[exileVoteParams, exileVoteResult]("exile_approve", nil, nil)(h)
			withEchoCommand[exileVoteParams, exileVoteResult]("exile_oppose", nil, nil)(h)
			return
		}
		withEchoCommand("exile_petition", func(ctx context.Context, actorID string, p exilePetitionParams) (exilePetitionResult, error) {
			petition, err := service.Petition(ctx, actorID, p.TargetName, p.Reason, time.Now().UTC())
			if err != nil {
				return exilePetitionResult{}, err
			}
			return exilePetitionResult{petition, commandEcho{target: petition.TargetName + "＠りゆう>" + petition.Reason,
				reply: petition.TargetName + "を追放者リストに追加しておいたぞ。判決がくだるのを待て！"}}, nil
		}, exileActionRejection)(h)
		for id, approve := range map[string]bool{"exile_approve": true, "exile_oppose": false} {
			withEchoCommand(id, func(ctx context.Context, actorID string, p exileVoteParams) (exileVoteResult, error) {
				vote, err := service.Vote(ctx, actorID, p.TargetName, approve, time.Now().UTC())
				if err != nil {
					return exileVoteResult{}, err
				}
				return exileVoteResult{vote, commandEcho{target: p.TargetName, reply: exileVoteReply(vote, approve)}}, nil
			}, exileActionRejection)(h)
		}
	}
}

// exileVoteReply is the knight's $npc_com (exile.cgi:146–205). Legacy overwrites
// it at each matching board line, so the newest petition the command touched speaks.
func exileVoteReply(r exile.VoteResult, approve bool) string {
	if n := len(r.Withdrawn); n > 0 && (r.Petition == nil || r.Withdrawn[n-1].CreatedAt.After(r.Petition.CreatedAt)) {
		return r.Withdrawn[n-1].TargetName + "の追放申請を取り消しました"
	}
	if r.Petition == nil {
		return ""
	}
	name := r.Petition.TargetName
	switch {
	case r.Verdict == exile.VerdictGuilty:
		return fmt.Sprintf("【議決】賛成 %d 票 / 反対 %d 票。よって %sは有罪！追放とする！以上！", r.Approvals, r.Oppositions, name)
	case r.Verdict == exile.VerdictAcquitted:
		return fmt.Sprintf("【議決】賛成 %d 票 / 反対 %d票。よって %sは無罪！申請者の%sは %d日間の眠りの刑とする！以上！", r.Approvals, r.Oppositions, name, r.Petition.ApplicantName, exile.AcquittalDays)
	case approve:
		return fmt.Sprintf("%sの追放：賛成 %d 票 / 反対 %d 票", name, r.Approvals, r.Oppositions)
	default:
		return fmt.Sprintf("%sの追放の賛成 %d 票 / 反対 %d 票", name, r.Approvals, r.Oppositions)
	}
}

func exileActionRejection(err error) (int, ErrorDetail) {
	conflict := func(code, message string) (int, ErrorDetail) {
		return http.StatusConflict, ErrorDetail{Code: code, Message: message}
	}
	switch {
	case errors.Is(err, exile.ErrInvalidTarget):
		return http.StatusBadRequest, ErrorDetail{Code: "EXILE_INVALID_INPUT", Message: "Target name and reason are required."}
	case errors.Is(err, exile.ErrInvalidReason):
		return http.StatusUnprocessableEntity, ErrorDetail{Code: "EXILE_INVALID_REASON", Message: "Exile reason is invalid or too long."}
	case errors.Is(err, exile.ErrInvalidCharacterID):
		return http.StatusBadRequest, ErrorDetail{Code: "EXILE_INVALID_CHARACTER_ID", Message: "Invalid character ID."}
	case errors.Is(err, exile.ErrTargetNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "EXILE_TARGET_NOT_FOUND", Message: "Target character does not exist."}
	case errors.Is(err, exile.ErrPetitionNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "EXILE_PETITION_NOT_FOUND", Message: "No open exile petition matched."}
	case errors.Is(err, corecharacter.ErrNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "CHARACTER_NOT_FOUND", Message: "Character not found."}
	case errors.Is(err, exile.ErrJobLevelTooLow):
		return conflict("EXILE_JOB_LEVEL_TOO_LOW", "At least 50 job changes are required.")
	case errors.Is(err, exile.ErrSelfPetition):
		return conflict("EXILE_SELF_PETITION", "You cannot petition to exile yourself.")
	case errors.Is(err, exile.ErrAlreadyPetitioned):
		return conflict("EXILE_ALREADY_PETITIONED", "The target already has an open petition.")
	case errors.Is(err, exile.ErrPetitionLimit):
		return conflict("EXILE_PETITION_LIMIT", "Wait for open petitions to be resolved.")
	case errors.Is(err, exile.ErrCancelLocked):
		return conflict("EXILE_WITHDRAWAL_LOCKED", "Petitions cannot be withdrawn shortly after a vote.")
	case errors.Is(err, exile.ErrAlreadyVoted):
		return conflict("EXILE_ALREADY_VOTED", "You already voted on this petition.")
	case errors.Is(err, exile.ErrTargetCannotVote):
		return conflict("EXILE_TARGET_CANNOT_VOTE", "The petitioned character cannot vote.")
	default:
		return 0, ErrorDetail{}
	}
}
