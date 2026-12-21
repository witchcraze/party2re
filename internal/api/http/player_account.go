package http

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/runhost"
)

// AdminPlayerService defines administrative player management operations.
type AdminPlayerService interface {
	ListPlayers(ctx context.Context, sort string) ([]coreplayer.Player, error)
	BanPlayer(ctx context.Context, playerID string) error
	DeletePlayer(ctx context.Context, playerID string) error
}

// PlayerService defines the player account operations exposed over HTTP.
type PlayerService interface {
	AdminPlayerService
	Register(ctx context.Context, username, password string, options corecharacter.CreationOptions) (coreplayer.Player, error)
	Login(ctx context.Context, username, password string, clientIP ...string) (coreplayer.Session, error)
	Logout(ctx context.Context, sessionID string) error
	Authenticate(ctx context.Context, sessionID string) (coreplayer.Player, error)
	DeleteAccount(ctx context.Context, playerID, password string) error
	ChangePassword(ctx context.Context, playerID, keepSessionID, current, next string) error
	IssueAPIToken(ctx context.Context, playerID string, expiresAt *time.Time) (coreplayer.APIToken, string, error)
	GetAPIToken(ctx context.Context, playerID string) (coreplayer.APIToken, error)
	RevokeAPIToken(ctx context.Context, playerID string) error
}

type registerPlayerRequest struct {
	JobID               string `json:"job_id"`
	Gender              string `json:"gender"`
	ReferrerCharacterID string `json:"referrer_character_id"`
	Username            string `json:"username"`
	Password            string `json:"password"`
}

type playerResponse struct {
	ID        string    `json:"id"`
	Username  string    `json:"username"`
	CreatedAt time.Time `json:"created_at"`
}

func registrationGender(input string) corecharacter.Gender {
	switch strings.ToLower(strings.TrimSpace(input)) {
	case "m", "male", "男":
		return corecharacter.GenderMale
	case "f", "female", "女":
		return corecharacter.GenderFemale
	default:
		return ""
	}
}

func (h *Handler) handleRegisterPlayer(w http.ResponseWriter, r *http.Request) {
	var req registerPlayerRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	p, err := h.players.Register(r.Context(), req.Username, req.Password, corecharacter.CreationOptions{
		JobID: req.JobID, Gender: registrationGender(req.Gender), ReferrerCharacterID: req.ReferrerCharacterID,
	})
	if err != nil {
		switch {
		case errors.Is(err, coreplayer.ErrRegistrationLimitReached):
			writeAppError(w, http.StatusConflict, "registration_limit_reached", "登録できる人数の上限に達しました")
		case errors.Is(err, character.ErrNameAlreadyTaken):
			writeAppError(w, http.StatusConflict, "name_taken", "この名前は使用中です。別の名前を選んでください")
		case errors.Is(err, corecharacter.ErrInvalidName):
			writeAppError(w, http.StatusUnprocessableEntity, "invalid_name", "名前は1〜8文字で入力してください。空白や一部の記号は使えません")
		case errors.Is(err, coreplayer.ErrInvalidPassword):
			writeAppError(w, http.StatusUnprocessableEntity, "invalid_password", "パスワードは15文字以上で、プレイヤー名と同じにはできません")
		case errors.Is(err, coreplayer.ErrPasswordTooLong):
			writeAppError(w, http.StatusUnprocessableEntity, "password_too_long", "パスワードが長すぎます")
		case errors.Is(err, corecharacter.ErrInvalidGender):
			writeAppError(w, http.StatusUnprocessableEntity, "invalid_gender", "性別を選び直してください")
		case errors.Is(err, corecharacter.ErrInvalidStarterJob):
			writeAppError(w, http.StatusUnprocessableEntity, "invalid_starter_job", "最初の職業を選び直してください")
		default:
			writeServerError(w, http.StatusInternalServerError, err)
		}
		return
	}
	writeJSON(w, http.StatusCreated, playerResponse{
		ID:        p.ID,
		Username:  p.Username,
		CreatedAt: p.CreatedAt,
	})
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type sessionResponse struct {
	ID        string    `json:"id"`
	PlayerID  string    `json:"player_id"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (h *Handler) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	clientIP := ExtractClientIP(r, h.trustedProxies...)
	session, err := h.players.Login(r.Context(), req.Username, req.Password, clientIP)
	if err != nil {
		if errors.Is(err, coreplayer.ErrAuthentication) {
			writeError(w, http.StatusUnauthorized, "authentication failed")
			return
		}
		if errors.Is(err, coreplayer.ErrPlayerBanned) {
			writeError(w, http.StatusForbidden, "player account is banned")
			return
		}
		writeServerError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusCreated, sessionResponse{
		ID:        session.ID,
		PlayerID:  session.PlayerID,
		ExpiresAt: session.ExpiresAt,
	})
}

func (h *Handler) handleLogout(w http.ResponseWriter, r *http.Request) {
	sessionID := sessionIDFromRequest(r)
	if sessionID == "" {
		writeError(w, http.StatusUnauthorized, "missing session")
		return
	}
	if err := h.players.Logout(r.Context(), sessionID); err != nil {
		if errors.Is(err, coreplayer.ErrInvalidSession) {
			writeError(w, http.StatusUnauthorized, "session is invalid")
			return
		}
		writeServerError(w, http.StatusInternalServerError, redactBearerError(err, sessionID, "session revocation failed (backend message redacted)"))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type deletePlayerRequest struct {
	Password string `json:"password"`
}

func (h *Handler) handleDeletePlayerMe(w http.ResponseWriter, r *http.Request) {
	player, ok := h.authenticatePlayer(w, r)
	if !ok {
		return
	}

	h.deleteOwnAccount(w, r, player.ID)
}

func (h *Handler) handleDeletePlayerByID(w http.ResponseWriter, r *http.Request) {
	player, ok := h.authenticatePlayer(w, r)
	if !ok {
		return
	}

	targetID := r.PathValue("id")
	if targetID == "" {
		writeError(w, http.StatusBadRequest, "missing player id")
		return
	}

	admin := h.isAdminRequest(r)
	if player.ID != targetID && !admin {
		writeError(w, http.StatusForbidden, "forbidden: cannot delete another player")
		return
	}
	if admin {
		h.deletePlayerByAdmin(w, r, targetID)
		return
	}

	h.deleteOwnAccount(w, r, targetID)
}

func (h *Handler) deleteOwnAccount(w http.ResponseWriter, r *http.Request, targetID string) {
	var req deletePlayerRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Password == "" {
		writeAppError(w, http.StatusUnauthorized, "wrong_password", "本人確認ができませんでした。パスワードを入力し直してください")
		return
	}
	h.writeDeleteAccountResult(w, targetID, h.players.DeleteAccount(r.Context(), targetID, req.Password))
}

func (h *Handler) deletePlayerByAdmin(w http.ResponseWriter, r *http.Request, targetID string) {
	var req deletePlayerRequest
	if !decodeOptionalJSON(w, r, &req) {
		return
	}
	h.writeDeleteAccountResult(w, targetID, h.players.DeletePlayer(r.Context(), targetID))
}

func (h *Handler) writeDeleteAccountResult(w http.ResponseWriter, targetID string, err error) {
	if err != nil {
		switch {
		case errors.Is(err, coreplayer.ErrAuthentication):
			writeAppError(w, http.StatusUnauthorized, "wrong_password", "本人確認ができませんでした。パスワードを入力し直してください")
		case errors.Is(err, coreplayer.ErrPlayerNotFound):
			writeError(w, http.StatusNotFound, "player not found")
		default:
			writeDeletionError(w, err)
		}
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"deleted":   true,
		"player_id": targetID,
	})
}

func writeDeletionError(w http.ResponseWriter, err error) {
	if errors.Is(err, runhost.ErrBusy) {
		writeAppError(w, http.StatusConflict, runBusyCode, "A character has unfinished run work.")
		return
	}
	writeServerError(w, http.StatusInternalServerError, err)
}
