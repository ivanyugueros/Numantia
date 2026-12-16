// Package sdk defines the Keep It Safe v1 HTTPS plugin protocol.
package sdk

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
)

type File struct {
	Filename             string
	Previous             string `json:"previous_filename"`
	Status               string
	Additions, Deletions int
	Patch                string
}
type Request struct {
	Version    string `json:"apiVersion"`
	Repository string `json:"repository"`
	Number     int    `json:"number"`
	SHA        string `json:"sha"`
	Simulation bool   `json:"simulation"`
	Check      string `json:"check"`
	Revision   int    `json:"revision"`
	Files      []File `json:"files"`
}
type Response struct {
	Verdict string `json:"verdict"`
	Reason  string `json:"reason"`
}

func Handler(token string, check func(Request) Response) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if token == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			http.Error(w, "unauthorized", 401)
			return
		}
		var input Request
		if r.Method != "POST" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&input) != nil || input.Version != "v1" {
			http.Error(w, "invalid request", 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(check(input))
	})
}
