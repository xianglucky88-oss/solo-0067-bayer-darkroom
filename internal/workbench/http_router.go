package workbench

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed ui
var assets embed.FS

func Handler() http.Handler {
	ui, err := fs.Sub(assets, "ui")
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/demo", func(w http.ResponseWriter, r *http.Request) { reply(w, http.StatusOK, demo()) })
	mux.HandleFunc("POST /api/run", runHTTP)
	mux.HandleFunc("GET /api/fluor/demo", func(w http.ResponseWriter, r *http.Request) { reply(w, http.StatusOK, fluorDemo().request) })
	mux.HandleFunc("POST /api/fluor/run", fluorHTTP)
	mux.Handle("GET /", http.FileServer(http.FS(ui)))
	return mux
}
