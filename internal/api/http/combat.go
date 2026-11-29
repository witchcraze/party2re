package http

import (
	"context"
	"errors"
	"net/http"

	"github.com/witchcraze/party2re/internal/challenge"
	"github.com/witchcraze/party2re/internal/runhost"
)

// ChallengeService is the Challenge run host's entry port plus its stage
// catalog and hall of fame reads; the run commands go through WithRunHosts.
type ChallengeService interface {
	EnterSolo(ctx context.Context, player, actor, key, name, stageID string, speed int) (runhost.Receipt, error)
	EnterParty(ctx context.Context, player, actor, partyID string) (runhost.Receipt, error)
	GetPartyReceipt(ctx context.Context, player, actor, partyID string) (*runhost.Receipt, error)
	ListTiers() []challenge.ChallengeTier
	GetHallOfFame(ctx context.Context, tierID string) (*challenge.HallOfFameEntry, error)
	ListHallOfFame(ctx context.Context) ([]challenge.HallOfFameEntry, error)
}

type challengeStartParams struct {
	Name      string `json:"name"`
	StageID   string `json:"stage_id"`
	Speed     int    `json:"speed"`
	CommandID string `json:"command_id"`
}

// WithChallenge connects Challenge entry (solo and from a Challenge lobby)
// and the catalog and hall of fame reads.
func WithChallenge(c ChallengeService) Option {
	return func(h *Handler) {
		h.challenges = c
		registerRunCommand(h, "challenge_start", func(ctx context.Context, player, actor string, p challengeStartParams) (any, error) {
			if p.CommandID == "" {
				return nil, errInvalidRunParams
			}
			receipt, err := c.EnterSolo(ctx, player, actor, p.CommandID, p.Name, p.StageID, p.Speed)
			return toRunReceipt(receipt), err
		}, nil)
		registerRunCommand(h, "challenge_party_start", func(ctx context.Context, player, actor string, p partyStartParams) (any, error) {
			receipt, err := c.EnterParty(ctx, player, actor, p.PartyID)
			return toRunReceipt(receipt), err
		}, partyStartReplay(c.GetPartyReceipt, "party_id"))
	}
}

func (h *Handler) handleListChallengeTiers(w http.ResponseWriter, r *http.Request) {
	if h.challenges == nil {
		writeError(w, http.StatusNotImplemented, errors.New("challenge service not configured"))
		return
	}
	writeJSON(w, http.StatusOK, h.challenges.ListTiers())
}

func (h *Handler) handleGetChallengeHallOfFame(w http.ResponseWriter, r *http.Request) {
	if h.challenges == nil {
		writeError(w, http.StatusNotImplemented, errors.New("challenge service not configured"))
		return
	}
	hof, err := h.challenges.GetHallOfFame(r.Context(), r.PathValue("tier_id"))
	if errors.Is(err, challenge.ErrTierNotFound) || (err == nil && hof == nil) {
		writeError(w, http.StatusNotFound, errors.New("hall of fame entry not found"))
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, hof)
}

func (h *Handler) handleListChallengeHallOfFame(w http.ResponseWriter, r *http.Request) {
	if h.challenges == nil {
		writeError(w, http.StatusNotImplemented, errors.New("challenge service not configured"))
		return
	}
	list, err := h.challenges.ListHallOfFame(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// challengeRunRejection maps the Challenge room's entry and command errors,
// with susumu's messages (vs_challenge.cgi:38–45).
func challengeRunRejection(err error) (int, ErrorDetail) {
	unprocessable := func(code, message string) (int, ErrorDetail) {
		return http.StatusUnprocessableEntity, ErrorDetail{Code: code, Message: message}
	}
	switch {
	case errors.Is(err, challenge.ErrInvalidName):
		return http.StatusBadRequest, ErrorDetail{Code: "CHALLENGE_INVALID_NAME", Message: "Challenge name must be 1 to 50 characters without whitespace or prohibited characters."}
	case errors.Is(err, challenge.ErrTierNotFound), errors.Is(err, challenge.ErrJobLevelTooLow):
		return unprocessable("CHALLENGE_STAGE_UNAVAILABLE", "冒険場所が異常です")
	case errors.Is(err, challenge.ErrLevelTooHigh):
		return unprocessable("CHALLENGE_LEVEL_LIMIT", "レベル100以上では挑戦することはできません")
	case errors.Is(err, challenge.ErrNeedOverLvNotMet):
		return unprocessable("CHALLENGE_LEVEL_LIMIT", "レベル99以下では挑戦することはできません")
	case errors.Is(err, challenge.ErrPendingLevelUp):
		return unprocessable("CHALLENGE_LEVEL_UP_STOCKED", "レベルアップをストックした状態で挑戦することはできません")
	case errors.Is(err, challenge.ErrNeedJoinNotMet):
		return unprocessable("CHALLENGE_JOIN_CONDITION", "参加条件を満たしていません")
	case errors.Is(err, challenge.ErrTooManyPartyMembers):
		return unprocessable("RUN_ROSTER_INVALID", "The run roster is not admissible.")
	case errors.Is(err, challenge.ErrLeaderOnly):
		return http.StatusForbidden, ErrorDetail{Code: "RUN_FORBIDDEN", Message: "一番始めの ＠すすむ をすることができるのはリーダーのみです"}
	case errors.Is(err, challenge.ErrActorFallen):
		return unprocessable("RUN_UNCONSCIOUS", "A fallen character cannot do that.")
	case errors.Is(err, challenge.ErrEnemiesRemain):
		return unprocessable("RUN_OPERATION_UNAVAILABLE", "※敵を全て倒すまで、次のLv.に進むことはできません")
	default:
		return 0, ErrorDetail{}
	}
}
