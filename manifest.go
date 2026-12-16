package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Only persist the credentials needed for installation authentication.
type registration struct {
	ID     int64  `json:"id"`
	Slug   string `json:"slug"`
	PEM    string `json:"pem"`
	Secret string `json:"webhook_secret"`
}

func registrationFile() string { return env("STATE_FILE", "data/state.json") + ".github-app" }
func (reg registration) credential() (*appCredential, error) {
	if reg.ID <= 0 || len(reg.Secret) < 24 || !regexp.MustCompile("^[A-Za-z0-9-]+$").MatchString(reg.Slug) {
		return nil, errors.New("invalid GitHub App registration")
	}
	a, err := parseCredential(strconv.FormatInt(reg.ID, 10), "https://github.com", reg.Slug, []byte(reg.PEM))
	if err != nil {
		return nil, err
	}
	a.hook = reg.Secret
	return a, nil
}

type manifestFlow struct {
	origin, state string
	expires       time.Time
	client        *http.Client
}

func newManifestFlow() (*manifestFlow, error) {
	if os.Getenv("PUBLIC_URL") == "" {
		return nil, nil
	}
	origin, err := endpoint("PUBLIC_URL", "")
	if err != nil {
		return nil, err
	}
	u, _ := url.Parse(origin)
	if u.Path != "" || env("GITHUB_API_URL", "https://api.github.com") != "https://api.github.com" || env("GITHUB_SERVER_URL", "https://github.com") != "https://github.com" {
		return nil, errors.New("PUBLIC_URL requires an HTTPS origin and GitHub.com")
	}
	return &manifestFlow{origin: origin, client: &http.Client{Timeout: 20 * time.Second, CheckRedirect: noRedirect}}, nil
}

func (m *manifestFlow) begin(w http.ResponseWriter, r *http.Request) {
	target := "https://github.com/settings/apps/new"
	if org := r.URL.Query().Get("org"); org != "" {
		if !regexp.MustCompile("^[a-zA-Z0-9-]{1,39}$").MatchString(org) {
			http.Error(w, "Invalid organization", 400)
			return
		}
		target = "https://github.com/organizations/" + org + "/settings/apps/new"
	}
	m.state = rand.Text()
	m.expires = time.Now().Add(10 * time.Minute)
	manifest := map[string]any{
		"name": "Keep It Safe " + rand.Text()[:8], "url": m.origin, "redirect_url": m.origin + "/github/app/callback", "public": false,
		"hook_attributes":     map[string]any{"url": m.origin + "/github/webhook", "active": true},
		"default_permissions": map[string]string{"checks": "write", "contents": "read", "pull_requests": "write"},
		"default_events":      []string{"pull_request"},
	}
	send(w, map[string]any{"target": target + "?state=" + m.state, "manifest": manifest})
}

func (m *manifestFlow) finish(r *http.Request) (*appCredential, error) {
	q := r.URL.Query()
	code := q.Get("code")
	if time.Now().After(m.expires) || m.state == "" || subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(m.state)) != 1 || !regexp.MustCompile("^[a-zA-Z0-9_-]{1,256}$").MatchString(code) {
		return nil, errors.New("invalid callback")
	}
	m.state = ""
	req, _ := http.NewRequestWithContext(r.Context(), "POST", "https://api.github.com/app-manifests/"+code+"/conversions", nil)
	res, err := m.client.Do(req)
	if err != nil {
		return nil, errors.New("manifest exchange failed")
	}
	defer res.Body.Close()
	var reg registration
	if res.StatusCode != 201 || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&reg) != nil {
		return nil, fmt.Errorf("conversion HTTP %d", res.StatusCode)
	}
	cred, err := reg.credential()
	if err != nil {
		return nil, err
	}
	path := registrationFile()
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	if err = savePrivate(path, reg); err != nil {
		return nil, err
	}
	return cred, nil
}

func registeredApp() (*appCredential, error) {
	data, err := os.ReadFile(registrationFile())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var reg registration
	if err = strict(data, &reg); err != nil {
		return nil, err
	}
	if strings.TrimRight(env("GITHUB_API_URL", "https://api.github.com"), "/") != "https://api.github.com" {
		return nil, errors.New("registered App requires GitHub.com")
	}
	return reg.credential()
}
