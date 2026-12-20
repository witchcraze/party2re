// Package http exposes game application services as HTTP JSON API endpoints.
// Handlers contain no domain business logic; they delegate strictly to
// application services injected at construction time.
package http

import (
	"net/http"
)

// Router returns an http.Handler wired to all API endpoints with standard security headers and CORS policy applied.
func (h *Handler) Router() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", h.handleHealth)
	mux.HandleFunc("GET /openapi.json", h.handleOpenAPI)
	mux.HandleFunc("GET /maintenance", h.handleGetMaintenance)
	mux.HandleFunc("POST /admin/maintenance", h.handleAdminSetMaintenance)
	mux.HandleFunc("PUT /admin/maintenance", h.handleAdminSetMaintenance)
	mux.HandleFunc("GET /admin/players", h.handleAdminListPlayers)
	mux.HandleFunc("POST /admin/players/{id}/ban", h.handleAdminBanPlayer)
	mux.HandleFunc("POST /admin/characters/{id}/unstuck", h.handleAdminUnstuckCharacter)
	mux.HandleFunc("POST /admin/guilds/decay-points", h.handleAdminDecayGuildPoints)
	mux.HandleFunc("GET /guilds", h.handleGetGuildListing)
	mux.HandleFunc("GET /api/v1/presence", h.handleGetPresence)
	mux.HandleFunc("GET /api/v1/registration", h.handleGetRegistration)
	mux.HandleFunc("GET /share/characters/{id}", h.handleShareCharacter)
	mux.HandleFunc("GET /share/homes/{id}", h.handleShareHome)
	mux.HandleFunc("GET /share/preview.png", h.handleSharePreview)
	mux.HandleFunc("GET /{$}", h.handleWebIndex)
	mux.HandleFunc("GET /assets/{file}", h.handleWebAsset)

	mux.HandleFunc("POST /players", h.handleRegisterPlayer)
	mux.HandleFunc("GET /players/me/character", h.handleGetMyCharacter)
	mux.HandleFunc("DELETE /players/me", h.handleDeletePlayerMe)
	mux.HandleFunc("DELETE /players/{id}", h.handleDeletePlayerByID)
	mux.HandleFunc("POST /sessions", h.handleLogin)
	mux.HandleFunc("DELETE /sessions", h.handleLogout)
	mux.HandleFunc("POST /player/tokens", h.handleCreateAPIToken)
	mux.HandleFunc("GET /player/tokens", h.handleListAPITokens)
	mux.HandleFunc("DELETE /player/tokens/{id}", h.handleRevokeAPIToken)

	mux.HandleFunc("GET /characters/{id}", h.handleGetCharacter)
	mux.HandleFunc("GET /api/v1/characters/{id}/context", h.handleGetPlayerContext)
	mux.HandleFunc("POST /api/v1/characters/{id}/actions", h.handleCharacterAction)
	mux.HandleFunc("GET /characters/{id}/profile", h.handleGetCharacterProfile)
	mux.HandleFunc("GET /characters/{id}/trajectory", h.handleGetCharacterTrajectory)

	mux.HandleFunc("GET /news", h.handleListNews)
	mux.HandleFunc("GET /news/{id}", h.handleGetNews)
	mux.HandleFunc("POST /news", h.handleCreateNews)

	mux.HandleFunc("GET /notifications", h.handleListNotifications)
	mux.HandleFunc("GET /notifications/unread-count", h.handleGetUnreadNotificationCount)
	mux.HandleFunc("POST /notifications/{id}/read", h.handleMarkNotificationAsRead)
	mux.HandleFunc("POST /notifications/read-all", h.handleMarkAllNotificationsAsRead)
	mux.HandleFunc("DELETE /notifications/{id}", h.handleDeleteNotification)

	mux.HandleFunc("GET /homes/{id}", h.handleGetHomeView)

	mux.HandleFunc("GET /rankings/monster-kills", h.handleGetMonsterKillsRanking)
	mux.HandleFunc("GET /rankings/mao-count", h.handleGetMaoCountRanking)
	mux.HandleFunc("GET /rankings/hero-count", h.handleGetHeroCountRanking)
	mux.HandleFunc("GET /rankings/job-popularity", h.handleGetJobPopularityRanking)
	mux.HandleFunc("GET /rankings/helpers", h.handleGetHelperRanking)
	mux.HandleFunc("GET /rankings/casino-wins", h.handleGetCasinoWinsRanking)
	mux.HandleFunc("GET /rankings/alchemy", h.handleGetAlchemyRanking)
	mux.HandleFunc("GET /rankings/weekly-job-change", h.handleGetWeeklyJobChangeRanking)
	mux.HandleFunc("GET /rankings/player-list", h.handleGetPlayerList)
	mux.HandleFunc("GET /rankings/{type}", h.handleGetRankingByType)
	mux.HandleFunc("POST /rankings/refresh", h.handleRefreshRankings)

	// Hall of Fame (legend.cgi)
	mux.HandleFunc("GET /legends", h.handleGetLegends)
	mux.HandleFunc("GET /legends/{category}", h.handleGetLegendCategory)

	// Challenge world records (challenge.cgi), a public side-menu page
	mux.HandleFunc("GET /challenges/tiers", h.handleListChallengeTiers)
	mux.HandleFunc("GET /challenges/hall-of-fame", h.handleListChallengeHallOfFame)
	mux.HandleFunc("GET /challenges/hall-of-fame/{tier_id}", h.handleGetChallengeHallOfFame)

	// Photo Contest & Gallery
	mux.HandleFunc("GET /contest/venue", h.handleGetContestVenue)
	mux.HandleFunc("GET /contest/past", h.handleGetContestPast)
	mux.HandleFunc("GET /contest/legends", h.handleGetContestLegends)
	mux.HandleFunc("POST /contest/settle", h.handleSettleContest)
	mux.HandleFunc("GET /screenshots", h.handleListScreenshots)

	return h.failureLogMiddleware(securityHeadersMiddleware(h.corsMiddleware(h.rateLimitMiddleware(h.maintenanceMiddleware(mux)))))
}

func (h *Handler) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
