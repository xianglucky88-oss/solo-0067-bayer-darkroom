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
	mux.HandleFunc("GET /api/demo", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("scene") == "cards" {
			reply(w, http.StatusOK, demoCards())
			return
		}
		reply(w, http.StatusOK, demo())
	})
	mux.HandleFunc("POST /api/run", runHTTP)
	// 圈选过程中的即时证据反馈；/api/calibrate 与 /api/analyze 是同一契约的别名。
	mux.HandleFunc("POST /api/cards", cardsHTTP)
	mux.HandleFunc("POST /api/calibrate", cardsHTTP)
	mux.HandleFunc("POST /api/analyze", cardsHTTP)
	mux.Handle("GET /", http.FileServer(http.FS(ui)))
	return mux
}
