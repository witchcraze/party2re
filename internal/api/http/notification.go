package http

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/witchcraze/party2re/internal/notification"
	"github.com/witchcraze/party2re/internal/pagination"
)

// NotificationService defines the news operations exposed over HTTP.
type NotificationService interface {
	PublishNews(ctx context.Context, category, title, content, author string, publishedAt time.Time) (notification.NewsArticle, error)
	GetNews(ctx context.Context, id string) (notification.NewsArticle, error)
	ListNews(ctx context.Context, limit, offset int) (notification.NewsListResult, error)
}

// WithNotification configures the notification service for the Handler.
func WithNotification(n NotificationService) Option {
	return func(h *Handler) {
		h.notifications = n
	}
}

type createNewsRequest struct {
	Category string `json:"category"`
	Title    string `json:"title"`
	Content  string `json:"content"`
	Author   string `json:"author"`
}

func (h *Handler) handleListNews(w http.ResponseWriter, r *http.Request) {
	if h.notifications == nil {
		writeError(w, http.StatusNotImplemented, errors.New("notification service not configured"))
		return
	}

	params := pagination.ParseRequest(r)

	result, err := h.notifications.ListNews(r.Context(), params.Limit, params.Offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}

	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) handleGetNews(w http.ResponseWriter, r *http.Request) {
	if h.notifications == nil {
		writeError(w, http.StatusNotImplemented, errors.New("notification service not configured"))
		return
	}

	id := r.PathValue("id")
	article, err := h.notifications.GetNews(r.Context(), id)
	if err != nil {
		if errors.Is(err, notification.ErrNewsNotFound) {
			writeError(w, http.StatusNotFound, err)
			return
		}
		writeError(w, http.StatusInternalServerError, err)
		return
	}

	writeJSON(w, http.StatusOK, article)
}

func (h *Handler) handleCreateNews(w http.ResponseWriter, r *http.Request) {
	if h.notifications == nil {
		writeError(w, http.StatusNotImplemented, errors.New("notification service not configured"))
		return
	}

	if !h.authenticateAdmin(w, r) {
		return
	}

	var req createNewsRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	article, err := h.notifications.PublishNews(r.Context(), req.Category, req.Title, req.Content, req.Author, time.Time{})
	if err != nil {
		if errors.Is(err, notification.ErrEmptyTitle) || errors.Is(err, notification.ErrTitleTooLong) ||
			errors.Is(err, notification.ErrEmptyContent) || errors.Is(err, notification.ErrContentTooLong) ||
			errors.Is(err, notification.ErrCategoryTooLong) || errors.Is(err, notification.ErrAuthorTooLong) ||
			isTextValidationError(err) {
			writeError(w, http.StatusUnprocessableEntity, err)
			return
		}
		writeError(w, http.StatusInternalServerError, err)
		return
	}

	writeJSON(w, http.StatusCreated, article)
}
