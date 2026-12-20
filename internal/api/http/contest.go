package http

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/witchcraze/party2re/internal/contest"
	"github.com/witchcraze/party2re/internal/pagination"
)

type ContestService interface {
	GetOverview(ctx context.Context) (contest.ContestOverview, error)
	CaptureScreenshot(ctx context.Context, characterID string, capture contest.ScreenshotCapture) (contest.Photo, error)
	ListScreenshotFeed(ctx context.Context, limit, offset int) (pagination.Page[contest.ScreenshotFeedEntry], error)
	ListPhotos(ctx context.Context, characterID string) ([]contest.Photo, error)
	DeletePhoto(ctx context.Context, characterID, photoID string) error
	EnterContest(ctx context.Context, characterID, photoID, title string) (contest.ContestEntry, error)
	Vote(ctx context.Context, voterCharacterID, entryID, comment string) (contest.ContestVote, error)
	GetPastResults(ctx context.Context) (*contest.ContestRound, []contest.ContestEntry, error)
	GetLegends(ctx context.Context, limit, offset int) (pagination.Page[contest.ContestLegend], error)
	SettleContest(ctx context.Context, force bool) (contest.SettlementResult, error)
	ReconcileSettlementSchedule(ctx context.Context) error
}

// WithContest configures the ContestService for the Handler.
func WithContest(c ContestService) Option {
	return func(h *Handler) {
		h.contest = c
		h.registerContestCommands()
	}
}

type settleContestRequest struct {
	Force bool `json:"force"`
}

type settleContestResponse struct {
	contest.SettlementResult
	Message string `json:"message"`
	Warning string `json:"warning,omitempty"`
}

func newSettleContestResponse(result contest.SettlementResult, warning string) settleContestResponse {
	var message string
	switch {
	case result.Postponed:
		message = "Contest postponed and extended due to insufficient entries"
	case result.PrizesDistributed:
		message = fmt.Sprintf("Contest round %d successfully settled with %d entries", result.Round, result.EntryCount)
	case result.Round == result.NextRound:
		message = fmt.Sprintf("Contest round %d successfully started with %d entries", result.NextRound, result.EntryCount)
	default: // the empty active round closed and the preparing round started
		message = fmt.Sprintf("Contest round %d successfully started from preparing entries with %d entries", result.NextRound, result.EntryCount)
	}
	return settleContestResponse{SettlementResult: result, Message: message, Warning: warning}
}

func (h *Handler) handleGetContestVenue(w http.ResponseWriter, r *http.Request) {
	if h.contest == nil {
		writeServerError(w, http.StatusNotImplemented, errors.New("contest service not configured"))
		return
	}

	// The public venue page self-heals the settlement schedule, as legacy
	// contest.cgi settled on page load; the owned scene observation does not.
	if err := h.contest.ReconcileSettlementSchedule(r.Context()); err != nil {
		writeServerError(w, http.StatusInternalServerError, err)
		return
	}
	overview, err := h.contest.GetOverview(r.Context())
	if err != nil {
		writeServerError(w, http.StatusInternalServerError, err)
		return
	}
	if overview.IsPostponed {
		overview.ActiveEntries = nil // the page shows only the postponement (contest.cgi:124-128)
	}
	writeJSON(w, http.StatusOK, overview)
}

func (h *Handler) handleGetContestPast(w http.ResponseWriter, r *http.Request) {
	if h.contest == nil {
		writeServerError(w, http.StatusNotImplemented, errors.New("contest service not configured"))
		return
	}

	round, entries, err := h.contest.GetPastResults(r.Context())
	if err != nil {
		writeServerError(w, http.StatusInternalServerError, err)
		return
	}

	res := map[string]any{
		"round":   round,
		"entries": entries,
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) handleGetContestLegends(w http.ResponseWriter, r *http.Request) {
	if h.contest == nil {
		writeServerError(w, http.StatusNotImplemented, errors.New("contest service not configured"))
		return
	}

	params := pagination.ParseRequest(r)

	legends, err := h.contest.GetLegends(r.Context(), params.Limit, params.Offset)
	if err != nil {
		writeServerError(w, http.StatusInternalServerError, err)
		return
	}

	writeJSON(w, http.StatusOK, legends)
}

func (h *Handler) handleSettleContest(w http.ResponseWriter, r *http.Request) {
	if !h.authenticateAdmin(w, r) {
		return
	}

	if h.contest == nil {
		writeServerError(w, http.StatusNotImplemented, errors.New("contest service not configured"))
		return
	}

	var req settleContestRequest
	if !decodeOptionalJSON(w, r, &req) {
		return
	}

	result, err := h.contest.SettleContest(r.Context(), req.Force)
	if err != nil {
		if errors.Is(err, contest.ErrScheduleFailed) {
			slog.ErrorContext(r.Context(), "contest settlement scheduling failed", slog.Any("error", err))
			writeJSON(w, http.StatusAccepted, newSettleContestResponse(result, "contest settled, but settlement scheduling failed"))
			return
		}
		switch {
		case errors.Is(err, contest.ErrContestNotFound):
			writeError(w, http.StatusNotFound, "contest round not found")
		case errors.Is(err, contest.ErrContestNotReadyToSettle):
			// Opportunistically reconcile schedule for the unready round to recover missing reservations
			if recErr := h.contest.ReconcileSettlementSchedule(r.Context()); recErr != nil {
				writeServerError(w, http.StatusInternalServerError, recErr)
				return
			}
			writeError(w, http.StatusBadRequest, "contest round is still active and has not reached its end time")
		default:
			writeServerError(w, http.StatusInternalServerError, err)
		}
		return
	}

	writeJSON(w, http.StatusOK, newSettleContestResponse(result, ""))
}

func (h *Handler) handleListScreenshots(w http.ResponseWriter, r *http.Request) {
	if h.contest == nil {
		writeServerError(w, http.StatusNotImplemented, errors.New("contest service not configured"))
		return
	}

	params := pagination.ParseRequest(r)
	feed, err := h.contest.ListScreenshotFeed(r.Context(), params.Limit, params.Offset)
	if err != nil {
		writeServerError(w, http.StatusInternalServerError, err)
		return
	}

	writeJSON(w, http.StatusOK, feed)
}
