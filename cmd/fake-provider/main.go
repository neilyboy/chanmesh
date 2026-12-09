package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"github.com/neilyboy/chanmesh/internal/testprovider"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:19092", "listen address")
	variant := flag.String("variant", "primary", "primary or alternate")
	flag.Parse()
	server := &http.Server{Addr: *listen, Handler: testprovider.Handler(*variant, time.Now()), ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.ListenAndServe())
}
