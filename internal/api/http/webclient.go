package http

import (
	"io/fs"
	"net/http"
)

// webClientPageCSP only forbids framing: index.html carries the page's resource
// policy in a meta element, which cannot express frame-ancestors. Assets keep the
// default policy.
const webClientPageCSP = "frame-ancestors 'none'"

// WithWebClient serves the built browser client at / and /assets/.
func WithWebClient(fsys fs.FS) Option {
	return func(h *Handler) {
		h.webClient = fsys
	}
}

func (h *Handler) handleWebIndex(w http.ResponseWriter, r *http.Request) {
	if h.webClient != nil {
		if info, err := fs.Stat(h.webClient, "index.html"); err == nil && !info.IsDir() {
			w.Header().Set("Content-Security-Policy", webClientPageCSP)
		}
	}
	h.serveWebClient(w, r, "index.html")
}

func (h *Handler) handleWebAsset(w http.ResponseWriter, r *http.Request) {
	h.serveWebClient(w, r, "assets/"+r.PathValue("file"))
}

func (h *Handler) serveWebClient(w http.ResponseWriter, r *http.Request, name string) {
	if h.webClient == nil {
		http.NotFound(w, r)
		return
	}
	// Asset names are not content-hashed, so clients revalidate every load.
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFileFS(w, r, h.webClient, name)
}
