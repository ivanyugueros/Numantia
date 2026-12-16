package main

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Each repository gets its own cache, including in multi-repository mode.
type appCredential struct {
	hook           string
	id, installURL string
	key            *rsa.PrivateKey
	mu             sync.Mutex
	token          string
	expiry         time.Time
}

func loadCredential() (*appCredential, error) {
	id, slug, file := os.Getenv("GITHUB_APP_ID"), os.Getenv("GITHUB_APP_SLUG"), os.Getenv("GITHUB_APP_PRIVATE_KEY_FILE")
	if id+slug+file == "" {
		return registeredApp()
	}
	n, err := strconv.ParseUint(id, 10, 64)
	if err != nil || n == 0 || !regexp.MustCompile("^[a-zA-Z0-9-]+$").MatchString(slug) || file == "" {
		return nil, errors.New("set GITHUB_APP_ID, GITHUB_APP_SLUG and GITHUB_APP_PRIVATE_KEY_FILE together")
	}
	host, err := endpoint("GITHUB_SERVER_URL", "https://github.com")
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	return parseCredential(id, host, slug, data)
}
func parseCredential(id, host, slug string, data []byte) (*appCredential, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("expected a PEM private key")
	}
	key, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		parsed, _ := x509.ParsePKCS8PrivateKey(block.Bytes)
		key, _ = parsed.(*rsa.PrivateKey)
	}
	if key == nil || key.N.BitLen() < 2048 {
		return nil, errors.New("expected an RSA private key of at least 2048 bits")
	}
	return &appCredential{id: id, key: key, installURL: host + "/apps/" + slug + "/installations/new"}, nil
}
func (a *appCredential) jwt(now time.Time) (string, error) {
	enc := base64.RawURLEncoding.EncodeToString
	claims, _ := json.Marshal(map[string]any{"iss": a.id, "iat": now.Unix() - 60, "exp": now.Unix() + 540})
	data := enc([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + enc(claims)
	hash := sha256.Sum256([]byte(data))
	sig, err := rsa.SignPKCS1v15(rand.Reader, a.key, crypto.SHA256, hash[:])
	if err != nil {
		return "", err
	}
	return data + "." + enc(sig), nil
}
func (r Runner) credential(force bool) (string, error) {
	a := r.appAuth
	if a == nil {
		return r.Token, nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	if !force && now.Add(time.Minute).Before(a.expiry) {
		return a.token, nil
	}
	a.token = ""
	a.expiry = time.Time{}
	base, err := endpoint("GITHUB_API_URL", "https://api.github.com")
	if err != nil {
		return "", err
	}
	jwt, err := a.jwt(now)
	if err != nil {
		return "", err
	}
	call := func(method, path string, data []byte, out any) error {
		req, err := http.NewRequest(method, base+path, bytes.NewReader(data))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+jwt)
		req.Header.Set("Content-Type", "application/json")
		res, err := r.Client.Do(req)
		if err != nil {
			return errors.New("GitHub App API unavailable")
		}
		defer res.Body.Close()
		if res.StatusCode/100 != 2 {
			return fmt.Errorf("GitHub App returned HTTP %d. Check installation and repository permissions", res.StatusCode)
		}
		return json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out)
	}
	var installation struct{ ID int64 }
	if err = call("GET", "/repos/"+r.Repo+"/installation", nil, &installation); err != nil {
		return "", err
	}
	if installation.ID <= 0 {
		return "", errors.New("missing GitHub installation")
	}
	_, name, _ := strings.Cut(r.Repo, "/")
	permissions := map[string]string{"contents": "read", "pull_requests": "write"}
	if r.checkRuns {
		permissions["checks"] = "write"
	}
	body, _ := json.Marshal(map[string]any{"repositories": []string{name}, "permissions": permissions})
	var result struct {
		Token   string
		Expires time.Time `json:"expires_at"`
	}
	if err = call("POST", fmt.Sprintf("/app/installations/%d/access_tokens", installation.ID), body, &result); err != nil {
		return "", err
	}
	if result.Token == "" || !result.Expires.After(now.Add(time.Minute)) {
		return "", errors.New("invalid or expired installation token")
	}
	a.token, a.expiry = result.Token, result.Expires
	return a.token, nil
}
