// Command folders serves notes grouped in folders, and tells mirrors which
// folders changed since their last sync.
package main

import (
	"flag"
	"log"
	"net/http"
	"time"
)

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	flag.Parse()

	st := newStore()

	go func() {
		for range time.Tick(30 * 24 * time.Hour) {
			st.reconcile()
		}
	}()

	srv := &http.Server{Addr: *addr, Handler: (&server{st: st}).routes(), ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(srv.ListenAndServe())
}
