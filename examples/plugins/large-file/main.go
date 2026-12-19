// large-file is a reference Numantia v1 plugin. It checks per-file change size.
package main

import (
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/ivanyugueros/Numantia/sdk"
)

func evaluate(limit int) func(sdk.Request) sdk.Response {
	return func(req sdk.Request) sdk.Response {
		for _, f := range req.Files {
			if f.Additions+f.Deletions > limit {
				return sdk.Response{Verdict: "flag", Reason: "A file exceeds the configured change limit"}
			}
		}
		return sdk.Response{Verdict: "pass", Reason: "Every file is within the configured change limit"}
	}
}
func main() {
	token := os.Getenv("PLUGIN_TOKEN")
	if len(token) < 24 {
		log.Fatal("PLUGIN_TOKEN must contain at least 24 characters")
	}
	limit := 200
	if raw := os.Getenv("MAX_FILE_LINES"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 1000000 {
			log.Fatal("invalid MAX_FILE_LINES")
		}
		limit = n
	}
	address := os.Getenv("LISTEN")
	if address == "" {
		address = "127.0.0.1:8080"
	}
	server := http.Server{Addr: address, Handler: sdk.Handler(token, evaluate(limit)), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 16}
	log.Fatal(server.ListenAndServe())
}
