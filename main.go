package main

import (
	"example.com/bayer-darkroom/internal/workbench"
	"flag"
	"log"
	"net/http"
	"time"
)

func main() {
	address := flag.String("addr", "127.0.0.1:8167", "listen address")
	mosaicDir := flag.String("mosaic-dir", "", "directory for mosaic delivery artifacts (default: temporary directory)")
	flag.Parse()
	handler := workbench.NewHandler(*mosaicDir)
	server := &http.Server{Addr: *address, Handler: handler, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 60 * time.Second, WriteTimeout: 300 * time.Second, IdleTimeout: 120 * time.Second}
	log.Printf("Open http://%s", *address)
	log.Fatal(server.ListenAndServe())
}
