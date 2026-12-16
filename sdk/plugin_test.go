package sdk

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandler(t *testing.T) {
	handler := Handler("example", func(req Request) Response { return Response{"pass", "accepted"} })
	for _, tc := range []struct {
		token, body string
		status      int
	}{
		{"wrong", `{"apiVersion":"v1"}`, 401},
		{"example", `{"apiVersion":"v2"}`, 400},
		{"example", `{"apiVersion":"v1"}`, 200},
	} {
		r := httptest.NewRequest("POST", "/check", strings.NewReader(tc.body))
		r.Header.Set("Authorization", "Bearer "+tc.token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatal(w.Code)
		}
	}
}
