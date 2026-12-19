package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func TestIdentitySessionAuthorization(t *testing.T) {
	called := false
	i := &oidcIdentity{origin: "https://app.example", admin: "internal-admin", sessions: map[string]oidcSession{"session": {role: "viewer", csrf: "csrf", expiry: time.Now().Add(time.Hour)}}, pending: map[string]oidcPending{}, next: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		if r.Header.Get("Authorization") != "Bearer internal-admin" {
			t.Error("missing internal credential")
		}
		w.WriteHeader(204)
	})}
	request := func(method, path, origin, csrf string) int {
		r := httptest.NewRequest(method, "https://app.example"+path, nil)
		r.AddCookie(&http.Cookie{Name: "numantia_session", Value: "session"})
		r.Header.Set("Origin", origin)
		r.Header.Set("X-CSRF-Token", csrf)
		w := httptest.NewRecorder()
		i.ServeHTTP(w, r)
		return w.Code
	}
	if request("GET", "/api/v1/state", "", "") != 204 || !called {
		t.Fatal("viewer read")
	}
	called = false
	if request("POST", "/api/v1/checks", "https://app.example", "csrf") != 403 || called {
		t.Fatal("viewer write")
	}
	i.sessions["session"] = oidcSession{role: "editor", csrf: "csrf", expiry: time.Now().Add(time.Hour)}
	if request("POST", "/api/v1/checks", "https://evil.example", "csrf") != 403 {
		t.Fatal("cross origin")
	}
	if request("POST", "/api/v1/checks", "https://app.example", "wrong") != 403 {
		t.Fatal("bad csrf")
	}
	if request("POST", "/api/v1/checks", "https://app.example", "csrf") != 204 {
		t.Fatal("editor write")
	}
	if request("POST", "/api/v1/github/verify", "https://app.example", "csrf") != 403 {
		t.Fatal("editor escalation")
	}
	if request("POST", "/auth/logout", "https://app.example", "csrf") != 204 {
		t.Fatal("logout")
	}
	if request("GET", "/auth/session", "", "") != 401 {
		t.Fatal("session survives logout")
	}
}

func TestIdentityLoginStateAndPKCE(t *testing.T) {
	i := &oidcIdentity{origin: "https://app.example", pending: map[string]oidcPending{}, sessions: map[string]oidcSession{}, config: oauth2.Config{ClientID: "client", RedirectURL: "https://app.example/auth/callback", Endpoint: oauth2.Endpoint{AuthURL: "https://idp.example/authorize"}}}
	w := httptest.NewRecorder()
	i.ServeHTTP(w, httptest.NewRequest("GET", "https://app.example/auth/login", nil))
	if w.Code != 302 {
		t.Fatal(w.Code)
	}
	u, e := url.Parse(w.Header().Get("Location"))
	if e != nil {
		t.Fatal(e)
	}
	q := u.Query()
	if q.Get("nonce") == "" || q.Get("code_challenge") == "" || q.Get("code_challenge_method") != "S256" {
		t.Fatal("missing protections")
	}
	var cookie *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == "numantia_oidc_state" {
			cookie = c
		}
	}
	if cookie == nil || !cookie.Secure || !cookie.HttpOnly || cookie.Value != q.Get("state") {
		t.Fatal("unsafe state cookie")
	}
	callback := httptest.NewRequest("GET", "https://app.example/auth/callback?state=wrong&code=x", nil)
	callback.AddCookie(cookie)
	out := httptest.NewRecorder()
	i.ServeHTTP(out, callback)
	if out.Code != 400 {
		t.Fatal("state accepted")
	}
	body, _ := json.Marshal(i.pending[cookie.Value])
	if strings.Contains(string(body), "client") {
		t.Fatal("unexpected state")
	}
}
