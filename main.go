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
	flag.Parse()
	server := &http.Server{Addr: *address, Handler: workbench.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 45 * time.Second, IdleTimeout: 45 * time.Second}
	log.Printf("Open http://%s", *address)
	log.Fatal(server.ListenAndServe())
}
