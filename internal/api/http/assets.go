package http

import (
	"net/http"

	"github.com/witchcraze/party2re/internal/assets"
)

// assetImagePath starts the address of every image.
const assetImagePath = "/assets/images/"

// WithAssets serves the images of the administrator's packs and their credits.
func WithAssets(library *assets.Library) Option {
	return func(h *Handler) {
		h.assets = library
	}
}

func (h *Handler) handleAssetImage(w http.ResponseWriter, r *http.Request) {
	img, ok := h.assets.Image(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	// The address stays the same when a pack changes, so clients revalidate.
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("ETag", img.ETag)
	http.ServeFileFS(w, r, img.Files, img.Name)
}

func (h *Handler) handleGetAssetPacks(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"packs": h.assets.Packs()})
}
