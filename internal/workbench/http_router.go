package workbench

import (
	"embed"
	"io/fs"
	"net/http"
	"os"
)

//go:embed ui
var assets embed.FS

// Handler builds the workbench handler with the default on-disk delivery
// directory (or $BAYER_MOSAIC_DIR).
func Handler() http.Handler {
	return NewHandler(os.Getenv("BAYER_MOSAIC_DIR"))
}

// NewHandler builds the workbench handler using dir for mosaic delivery
// artifacts. The single-sheet API and embedded UI are unchanged.
func NewHandler(mosaicDir string) http.Handler {
	ui, err := fs.Sub(assets, "ui")
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/demo", func(w http.ResponseWriter, r *http.Request) { reply(w, http.StatusOK, demo()) })
	mux.HandleFunc("POST /api/run", runHTTP)
	mux.HandleFunc("GET /mosaic", func(w http.ResponseWriter, r *http.Request) {
		data, err := assets.ReadFile("ui/index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(data)
	})
	mux.Handle("GET /", http.FileServer(http.FS(ui)))
	store := NewStore(mosaicDir)
	store.registerRoutes(mux)
	return mux
}
