package http

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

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
	img, ok := h.assets.Image(r.PathValue("id"), r.URL.Query().Get("pack"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	// Without its present version an address outlives the picture, so clients revalidate.
	w.Header().Set("Cache-Control", "no-cache")
	if r.URL.Query().Get("v") == img.Version {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	w.Header().Set("ETag", img.ETag)
	http.ServeFileFS(w, r, img.Files, img.Name)
}

// handleGetAssetImages lists the version and the display of every image, which
// a client reads once per visit and revalidates by ETag, with the packs of the
// hours when the administrator set them.
func (h *Handler) handleGetAssetImages(w http.ResponseWriter, r *http.Request) {
	images, known := h.assets.Listings(r.URL.Query().Get("pack"))
	if !known {
		writeAppError(w, http.StatusNotFound, "ASSET_PACK_UNKNOWN", "No image pack in use has this ID.")
		return
	}
	list := map[string]any{"images": images}
	if hours := h.assets.Hours(); len(hours) > 0 {
		list["hours"] = hours
	}
	body, err := json.Marshal(list)
	if err != nil {
		writeServerError(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("ETag", fmt.Sprintf(`"%x"`, sha256.Sum256(body)))
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
}

func (h *Handler) handleGetAssetPacks(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"packs": h.assets.Packs()})
}
