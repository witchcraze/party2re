package http

import (
	"context"
	"errors"
	"net/http"

	"github.com/witchcraze/party2re/internal/notification"
	"github.com/witchcraze/party2re/internal/pagination"
)

// NotificationService defines the news operations exposed over HTTP.
type NotificationService interface {
	PublishNews(ctx context.Context, category, title, content string) (notification.NewsArticle, error)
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
}

func (h *Handler) handleListNews(w http.ResponseWriter, r *http.Request) {
	if h.notifications == nil {
		writeServerError(w, http.StatusNotImplemented, errors.New("notification service not configured"))
		return
	}

	params := pagination.ParseRequest(r)

	result, err := h.notifications.ListNews(r.Context(), params.Limit, params.Offset)
	if err != nil {
		writeServerError(w, http.StatusInternalServerError, err)
		return
	}

	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) handleGetNews(w http.ResponseWriter, r *http.Request) {
	if h.notifications == nil {
		writeServerError(w, http.StatusNotImplemented, errors.New("notification service not configured"))
		return
	}

	id := r.PathValue("id")
	article, err := h.notifications.GetNews(r.Context(), id)
	if err != nil {
		if errors.Is(err, notification.ErrNewsNotFound) {
			writeError(w, http.StatusNotFound, "news article not found")
			return
		}
		writeServerError(w, http.StatusInternalServerError, err)
		return
	}

	writeJSON(w, http.StatusOK, article)
}

func (h *Handler) handleCreateNews(w http.ResponseWriter, r *http.Request) {
	if h.notifications == nil {
		writeServerError(w, http.StatusNotImplemented, errors.New("notification service not configured"))
		return
	}

	if !h.authenticateAdmin(w, r) {
		return
	}

	var req createNewsRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	article, err := h.notifications.PublishNews(r.Context(), req.Category, req.Title, req.Content)
	if err != nil {
		if message := newsInputMessage(err); message != "" {
			writeError(w, http.StatusUnprocessableEntity, message)
			return
		}
		writeServerError(w, http.StatusInternalServerError, err)
		return
	}

	writeJSON(w, http.StatusCreated, article)
}

func newsInputMessage(err error) string {
	switch {
	case errors.Is(err, notification.ErrEmptyTitle):
		return "title cannot be empty"
	case errors.Is(err, notification.ErrTitleTooLong):
		return "title exceeds maximum length of 600 characters"
	case errors.Is(err, notification.ErrEmptyContent):
		return "content cannot be empty"
	case errors.Is(err, notification.ErrContentTooLong):
		return "content exceeds maximum length of 10000 characters"
	case errors.Is(err, notification.ErrCategoryTooLong):
		return "category exceeds maximum length of 50 characters"
	}
	return textValidationMessage(err)
}
