package main

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

func TestIdentitySuccessfulCallback(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	enc := base64.RawURLEncoding.EncodeToString
	var issuer, nonce, challenge string
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"issuer": issuer, "authorization_endpoint": issuer + "/authorize", "token_endpoint": issuer + "/token", "jwks_uri": issuer + "/keys", "response_types_supported": []string{"code"}, "subject_types_supported": []string{"public"}, "id_token_signing_alg_values_supported": []string{"RS256"}})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]any{"kty": "RSA", "kid": "test", "use": "sig", "alg": "RS256", "n": enc(key.N.Bytes()), "e": "AQAB"}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Error(err)
			http.Error(w, "bad", 400)
			return
		}
		if r.Form.Get("code") != "valid" || oauth2.S256ChallengeOption(r.Form.Get("code_verifier")) == nil {
			t.Error("invalid code or verifier")
		}
		sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if enc(sum[:]) != challenge {
			t.Error("PKCE mismatch")
		}
		h := enc([]byte(`{"alg":"RS256","kid":"test","typ":"JWT"}`))
		payload, _ := json.Marshal(map[string]any{"iss": issuer, "aud": "client", "sub": "user-1", "nonce": nonce, "exp": 4102444800, "iat": 1700000000})
		data := h + "." + enc(payload)
		hash := sha256.Sum256([]byte(data))
		sig, e := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, hash[:])
		if e != nil {
			t.Error(e)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"access_token":"access","token_type":"Bearer","id_token":%q}`, data+"."+enc(sig))
	})
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()
	issuer = srv.URL
	client := srv.Client()
	ctx := oidc.ClientContext(context.Background(), client)
	provider, err := oidc.NewProvider(ctx, issuer)
	if err != nil {
		t.Fatal(err)
	}
	i := &oidcIdentity{origin: "https://app.example", roles: map[string]string{"user-1": "editor"}, pending: map[string]oidcPending{}, sessions: map[string]oidcSession{}, provider: provider, verifier: provider.Verifier(&oidc.Config{ClientID: "client"}), config: oauth2.Config{ClientID: "client", ClientSecret: "secret", Endpoint: provider.Endpoint(), RedirectURL: "https://app.example/auth/callback", Scopes: []string{oidc.ScopeOpenID}}, next: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})}
	login := httptest.NewRecorder()
	i.ServeHTTP(login, httptest.NewRequest("GET", "https://app.example/auth/login", nil))
	u, e := url.Parse(login.Header().Get("Location"))
	if e != nil {
		t.Fatal(e)
	}
	nonce = u.Query().Get("nonce")
	challenge = u.Query().Get("code_challenge")
	state := u.Query().Get("state")
	callback := httptest.NewRequest("GET", "https://app.example/auth/callback?state="+url.QueryEscape(state)+"&code=valid", nil).WithContext(ctx)
	for _, c := range login.Result().Cookies() {
		callback.AddCookie(c)
	}
	result := httptest.NewRecorder()
	i.ServeHTTP(result, callback)
	if result.Code != http.StatusSeeOther {
		t.Fatalf("callback %d %s", result.Code, result.Body.String())
	}
	var cookie *http.Cookie
	for _, c := range result.Result().Cookies() {
		if c.Name == "numantia_session" {
			cookie = c
		}
	}
	if cookie == nil || !cookie.Secure || !cookie.HttpOnly || cookie.Value == "" {
		t.Fatal("missing secure session")
	}
	request := httptest.NewRequest("GET", "https://app.example/auth/session", nil)
	request.AddCookie(cookie)
	session := httptest.NewRecorder()
	i.ServeHTTP(session, request)
	if session.Code != 200 || !strings.Contains(session.Body.String(), `"role":"editor"`) {
		t.Fatalf("session %d %s", session.Code, session.Body.String())
	}
	replay := httptest.NewRecorder()
	i.ServeHTTP(replay, callback)
	if replay.Code != 400 {
		t.Fatal("callback replay accepted")
	}
}
