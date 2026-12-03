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
	mux.HandleFunc("GET /api/film-demo", func(w http.ResponseWriter, r *http.Request) { reply(w, http.StatusOK, filmDemo()) })
	mux.HandleFunc("POST /api/run", runHTTP)
	mux.HandleFunc("POST /api/film", filmHTTP)
	mux.Handle("GET /", http.FileServer(http.FS(ui)))
	return mux
}
