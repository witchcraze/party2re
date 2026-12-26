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
	QuestRunLister
	Enroll(ctx context.Context, player, key string, a runhost.Admission) (runhost.Receipt, error)
	ReplaySolo(context.Context, string, string, runhost.Admission) (*runhost.Receipt, error)
	EnterParty(ctx context.Context, player, actor, partyID string) (runhost.Receipt, error)
	ReplayParty(ctx context.Context, player, actor, partyID string) (*runhost.Receipt, error)
	ListTiers() []challenge.ChallengeTier
	AvailableTiers(jobLevel int) []challenge.ChallengeTier
	GetHallOfFame(ctx context.Context, tierID string) (*challenge.HallOfFameEntry, error)
	ListHallOfFame(ctx context.Context) ([]challenge.HallOfFameEntry, error)
}

// WithChallenge connects Challenge entry (solo and from a Challenge lobby)
// and the catalog and hall of fame reads.
func WithChallenge(c ChallengeService) Option {
	return func(h *Handler) {
		h.challenges = c
		registerSoloStartCommand[soloStartParams](h, "challenge_start", c, runRejection)
		registerRunCommand(h, "challenge_party_start", func(ctx context.Context, player, actor string, p partyStartParams) (any, error) {
			receipt, err := c.EnterParty(ctx, player, actor, p.PartyID)
			return toRunReceipt(receipt), err
		}, partyStartReplay(c, "party_id"))
	}
}

func (h *Handler) handleListChallengeTiers(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.challenges.ListTiers())
}

func (h *Handler) handleGetChallengeHallOfFame(w http.ResponseWriter, r *http.Request) {
	hof, err := h.challenges.GetHallOfFame(r.Context(), r.PathValue("tier_id"))
	if errors.Is(err, challenge.ErrTierNotFound) || (err == nil && hof == nil) {
		writeAppError(w, http.StatusNotFound, "CHALLENGE_HALL_OF_FAME_NOT_FOUND", "Hall of fame entry not found.")
		return
	}
	if err != nil {
		writeServerError(w, http.StatusInternalServerError, err)
		return
	}
	h.nameHallOfFameJobs(hof.Members)
	writeJSON(w, http.StatusOK, hof)
}

func (h *Handler) handleListChallengeHallOfFame(w http.ResponseWriter, r *http.Request) {
	list, err := h.challenges.ListHallOfFame(r.Context())
	if err != nil {
		writeServerError(w, http.StatusInternalServerError, err)
		return
	}
	for _, entry := range list {
		h.nameHallOfFameJobs(entry.Members)
	}
	writeJSON(w, http.StatusOK, list)
}

// nameHallOfFameJobs adds the job names challenge.cgi prints to the recorded members.
func (h *Handler) nameHallOfFameJobs(members []challenge.HallOfFameMember) {
	for i := range members {
		members[i].JobName, members[i].OldJobName = h.jobName(members[i].JobID), h.jobName(members[i].OldJobID)
	}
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
		return unprocessable("CHALLENGE_STAGE_UNAVAILABLE", "That challenge stage is not available.")
	case errors.Is(err, challenge.ErrLevelTooHigh):
		return unprocessable("CHALLENGE_LEVEL_LIMIT", "Only characters at level 99 or below can enter.")
	case errors.Is(err, challenge.ErrNeedOverLvNotMet):
		return unprocessable("CHALLENGE_LEVEL_LIMIT", "Level 100 or higher is required to enter.")
	case errors.Is(err, challenge.ErrPendingLevelUp):
		return unprocessable("CHALLENGE_LEVEL_UP_STOCKED", "You cannot take a challenge while a level-up is pending. Finish leveling up first.")
	case errors.Is(err, challenge.ErrNeedJoinNotMet):
		return unprocessable("CHALLENGE_JOIN_CONDITION", "You do not meet the join condition.")
	case errors.Is(err, challenge.ErrTooManyPartyMembers):
		return unprocessable("RUN_ROSTER_INVALID", "The run roster is not admissible.")
	case errors.Is(err, challenge.ErrLeaderOnly):
		return http.StatusForbidden, ErrorDetail{Code: "RUN_NOT_LEADER", Message: firstAdvanceMessage}
	case errors.Is(err, challenge.ErrActorFallen):
		return unprocessable("RUN_UNCONSCIOUS", "A fallen character cannot do that.")
	case errors.Is(err, challenge.ErrEnemiesRemain):
		return unprocessable("RUN_ENEMIES_REMAIN", "Defeat all enemies before advancing to the next level.")
	default:
		return 0, ErrorDetail{}
	}
}
