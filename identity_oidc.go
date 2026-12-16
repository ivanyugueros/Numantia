package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

type oidcPending struct {
	nonce, verifier string
	expiry          time.Time
}
type oidcSession struct {
	role, csrf string
	expiry     time.Time
}
type oidcIdentity struct {
	mu            sync.Mutex
	pending       map[string]oidcPending
	sessions      map[string]oidcSession
	roles         map[string]string
	provider      *oidc.Provider
	config        oauth2.Config
	verifier      *oidc.IDTokenVerifier
	origin, admin string
	next          http.Handler
}

func identityRandom() string {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b[:])
}
func newIdentity(next http.Handler, admin string) (http.Handler, error) {
	issuer := os.Getenv("OIDC_ISSUER")
	if issuer == "" {
		return next, nil
	}
	if _, err := endpoint("OIDC_ISSUER", ""); err != nil {
		return nil, err
	}
	origin := strings.TrimRight(os.Getenv("OIDC_ORIGIN"), "/")
	u, e := url.Parse(origin)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return nil, errors.New("OIDC_ORIGIN must be an HTTPS origin")
	}
	client := os.Getenv("OIDC_CLIENT_ID")
	secret := os.Getenv("OIDC_CLIENT_SECRET")
	var roles map[string]string
	if client == "" || secret == "" || json.Unmarshal([]byte(os.Getenv("OIDC_SUBJECT_ROLES")), &roles) != nil || len(roles) == 0 {
		return nil, errors.New("configure OIDC_CLIENT_ID, OIDC_CLIENT_SECRET and OIDC_SUBJECT_ROLES")
	}
	for subject, role := range roles {
		if subject == "" || (role != "viewer" && role != "editor" && role != "admin") {
			return nil, errors.New("invalid OIDC subject role")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	provider, e := oidc.NewProvider(ctx, issuer)
	if e != nil {
		return nil, e
	}
	for _, address := range []string{provider.Endpoint().AuthURL, provider.Endpoint().TokenURL} {
		endpoint, err := url.Parse(address)
		if err != nil || endpoint.Scheme != "https" || endpoint.User != nil || endpoint.Hostname() == "" {
			return nil, errors.New("OIDC endpoints require HTTPS")
		}
	}
	i := &oidcIdentity{pending: map[string]oidcPending{}, sessions: map[string]oidcSession{}, roles: roles, provider: provider, verifier: provider.Verifier(&oidc.Config{ClientID: client}), origin: origin, admin: admin, next: next}
	i.config = oauth2.Config{ClientID: client, ClientSecret: secret, Endpoint: provider.Endpoint(), RedirectURL: origin + "/auth/callback", Scopes: []string{oidc.ScopeOpenID}}
	return i, nil
}
func (i *oidcIdentity) cookie(w http.ResponseWriter, name, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: age})
}
func (i *oidcIdentity) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	switch r.URL.Path {
	case "/auth/login":
		if r.Method != "GET" {
			http.Error(w, "Method not allowed", 405)
			return
		}
		state, nonce, verifier := identityRandom(), identityRandom(), oauth2.GenerateVerifier()
		i.mu.Lock()
		now := time.Now()
		for k, p := range i.pending {
			if now.After(p.expiry) {
				delete(i.pending, k)
			}
		}
		if len(i.pending) >= 1000 {
			i.mu.Unlock()
			http.Error(w, "Try later", 503)
			return
		}
		i.pending[state] = oidcPending{nonce, verifier, now.Add(5 * time.Minute)}
		i.mu.Unlock()
		i.cookie(w, "numantia_oidc_state", state, 300)
		http.Redirect(w, r, i.config.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)), http.StatusFound)
		return
	case "/auth/callback":
		if r.Method != "GET" {
			http.Error(w, "Method not allowed", 405)
			return
		}
		c, e := r.Cookie("numantia_oidc_state")
		state := r.URL.Query().Get("state")
		if e != nil || state == "" || subtle.ConstantTimeCompare([]byte(c.Value), []byte(state)) != 1 {
			http.Error(w, "Invalid state", 400)
			return
		}
		i.mu.Lock()
		p, ok := i.pending[state]
		delete(i.pending, state)
		i.mu.Unlock()
		i.cookie(w, "numantia_oidc_state", "", -1)
		if !ok || time.Now().After(p.expiry) {
			http.Error(w, "Expired state", 400)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		tok, e := i.config.Exchange(ctx, r.URL.Query().Get("code"), oauth2.VerifierOption(p.verifier))
		if e != nil {
			http.Error(w, "Login failed", 401)
			return
		}
		raw, ok := tok.Extra("id_token").(string)
		if !ok {
			http.Error(w, "Missing ID token", 401)
			return
		}
		id, e := i.verifier.Verify(ctx, raw)
		if e != nil || id.Nonce != p.nonce {
			http.Error(w, "Invalid ID token", 401)
			return
		}
		role := i.roles[id.Subject]
		if role == "" {
			http.Error(w, "Access denied", 403)
			return
		}
		key, csrf := identityRandom(), identityRandom()
		expiry := time.Now().Add(8 * time.Hour)
		if id.Expiry.Before(expiry) {
			expiry = id.Expiry
		}
		i.mu.Lock()
		for sid, old := range i.sessions {
			if time.Now().After(old.expiry) {
				delete(i.sessions, sid)
			}
		}
		if len(i.sessions) >= 10000 {
			i.mu.Unlock()
			http.Error(w, "Session capacity reached", 503)
			return
		}
		i.sessions[key] = oidcSession{role, csrf, expiry}
		i.mu.Unlock()
		i.cookie(w, "numantia_session", key, int(time.Until(expiry).Seconds()))
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	case "/auth/session":
		session, ok := i.session(r)
		if !ok {
			http.Error(w, "Unauthorized", 401)
			return
		}
		send(w, map[string]string{"role": session.role, "csrf": session.csrf})
		return
	case "/auth/logout":
		s, ok := i.session(r)
		if r.Method != "POST" || !ok || r.Header.Get("Origin") != i.origin || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(s.csrf)) != 1 {
			http.Error(w, "Forbidden", 403)
			return
		}
		c, _ := r.Cookie("numantia_session")
		i.mu.Lock()
		delete(i.sessions, c.Value)
		i.mu.Unlock()
		i.cookie(w, "numantia_session", "", -1)
		w.WriteHeader(204)
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/api/") || r.Header.Get("Authorization") != "" {
		i.next.ServeHTTP(w, r)
		return
	}
	s, ok := i.session(r)
	if !ok {
		i.next.ServeHTTP(w, r)
		return
	}
	if !identityRoleAllowed(s.role, r.Method, r.URL.Path) {
		http.Error(w, "Forbidden", 403)
		return
	}
	if r.Method != "GET" && (r.Header.Get("Origin") != i.origin || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(s.csrf)) != 1) {
		http.Error(w, "Forbidden", 403)
		return
	}
	clone := r.Clone(r.Context())
	clone.Header = r.Header.Clone()
	clone.Header.Set("Authorization", "Bearer "+i.admin)
	i.next.ServeHTTP(w, clone)
}
func (i *oidcIdentity) session(r *http.Request) (oidcSession, bool) {
	c, e := r.Cookie("numantia_session")
	if e != nil {
		return oidcSession{}, false
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	s, ok := i.sessions[c.Value]
	if ok && time.Now().After(s.expiry) {
		delete(i.sessions, c.Value)
		return oidcSession{}, false
	}
	return s, ok
}
