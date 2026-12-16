package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestLiveSimulation(t *testing.T) {
	repo := os.Getenv("KIS_TEST_REPO")
	if repo == "" {
		t.Skip("set KIS_TEST_REPO and KIS_TEST_PR to enable read-only GitHub simulation")
	}
	n, err := strconv.Atoi(os.Getenv("KIS_TEST_PR"))
	if !repositoryName.MatchString(repo) || err != nil || n < 1 {
		t.Fatal("invalid fixture")
	}
	a := testApp(t)
	a.Repo = repo
	a.Branch = "main"
	a.Token = "public"
	t.Setenv("GITHUB_API_URL", "https://api.github.com")
	a.Client = &http.Client{Timeout: 30 * time.Second, CheckRedirect: noRedirect, Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.URL.Host != "api.github.com" || !strings.HasPrefix(r.URL.Path, "/repos/"+repo+"/pulls/") {
			t.Fatal("unexpected live request")
		}
		r.Header.Del("Authorization")
		if token := os.Getenv("KIS_TEST_READ_TOKEN"); token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		return http.DefaultTransport.RoundTrip(r)
	})}
	rep, err := a.reviewPR(n, "", a.state.History, a.risk(), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Findings) == 0 || rep.SHA == "" || rep.Gate == "" {
		t.Fatal("incomplete simulation")
	}
	for _, finding := range rep.Findings {
		if finding.Status == "error" {
			t.Fatal("incomplete fixture", finding.ID)
		}
	}
	t.Logf("PR #%d, %d findings, gate %s", n, len(rep.Findings), rep.Gate)
}

func TestSignedDeliveryAndChecks(t *testing.T) {
	a := testApp(t)
	a.Repo = "org/project"
	a.Token = "review"
	a.Branch = "main"
	a.checkRuns = true
	secret := rand.Text()
	t.Setenv("GITHUB_WEBHOOK_SECRET", secret)
	if err := a.configureInbox(); err != nil {
		t.Fatal(err)
	}
	f := &Fleet{apps: []*App{a}}
	sha := strings.Repeat("a", 40)
	p := Pull{Changed: 1, State: "open", Additions: 1}
	p.Head.SHA = sha
	p.Head.Repo.FullName = a.Repo
	p.Base.Repo.FullName = a.Repo
	p.Base.Ref = "main"
	p.Base.SHA = strings.Repeat("b", 40)
	event := map[string]any{"action": "opened", "number": 3, "repository": map[string]string{"full_name": a.Repo}, "pull_request": p}
	sendEvent := func(secret string) int {
		data, _ := json.Marshal(event)
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(data)
		r := httptest.NewRequest("POST", "/github/webhook", strings.NewReader(string(data)))
		r.Header.Set("X-GitHub-Event", "pull_request")
		r.Header.Set("X-Hub-Signature-256", fmt.Sprintf("sha256=%x", mac.Sum(nil)))
		w := httptest.NewRecorder()
		f.handler().ServeHTTP(w, r)
		return w.Code
	}
	if sendEvent("wrong") != 403 || sendEvent(secret) != 202 || sendEvent(secret) != 202 {
		t.Fatal("signature or delivery")
	}
	files, _ := os.ReadDir(a.inbox.dir)
	if len(files) != 1 {
		t.Fatal("duplicate delivery")
	}
	event["repository"] = map[string]string{"full_name": "another/repo"}
	if sendEvent(secret) != 403 {
		t.Fatal("wrong repo")
	}
	var actions []string
	a.Client = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		var result any = p
		if r.Method != "GET" {
			actions = append(actions, r.Method+" "+r.URL.Path)
		}
		switch r.URL.Path {
		case "/repos/org/project/check-runs":
			result = map[string]int{"id": 12}
		case "/repos/org/project/pulls/3/files":
			result = []File{{Filename: "main.js", Patch: "@@ -1 +1,2 @@\n existing\n+debugger;", Status: "modified", Additions: 1}}
		case "/repos/org/project/pulls/3/reviews":
			b, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(b), "COMMENT") {
				t.Fatal("unexpected approval")
			}
		case "/repos/org/project/check-runs/12":
			b, _ := io.ReadAll(r.Body)
			for _, want := range []string{`"conclusion":"failure"`, `"path":"main.js"`, `"start_line":2`} {
				if !strings.Contains(string(b), want) {
					t.Fatalf("missing %s: %s", want, b)
				}
			}
		case "/repos/org/project/pulls/3":
		default:
			t.Fatal(r.URL.Path)
		}
		b, _ := json.Marshal(result)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
	})}
	a.drain()
	if len(actions) != 3 || len(a.state.Reports) != 1 {
		t.Fatal(actions, a.state.Audit)
	}
	event["repository"] = map[string]string{"full_name": a.Repo}
	if sendEvent(secret) != 202 {
		t.Fatal("redelivery")
	}
	a.drain()
	if len(actions) != 3 {
		t.Fatal("replayed delivery")
	}
}

func TestManifestCallback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state")
	t.Setenv("STATE_FILE", path)
	t.Setenv("PUBLIC_URL", "https://review.example.org")
	flow, err := newManifestFlow()
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	flow.begin(w, httptest.NewRequest("POST", "/?org=example", nil))
	if !strings.Contains(w.Body.String(), "organizations/example/settings/apps/new") || !strings.Contains(w.Body.String(), "/github/webhook") {
		t.Fatal("manifest")
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	reg := registration{123, "test-app", string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})), rand.Text()}
	flow.client.Transport = transport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "POST" || r.URL.Path != "/app-manifests/example/conversions" {
			t.Fatal("conversion")
		}
		data, _ := json.Marshal(reg)
		return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
	})
	callback := func(state string) error {
		_, err := flow.finish(httptest.NewRequest("GET", "/?code=example&state="+state, nil))
		return err
	}
	state := flow.state
	if callback("wrong") == nil || callback(state) != nil || callback(state) == nil {
		t.Fatal("state or replay")
	}
	info, err := os.Stat(registrationFile())
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("secret file")
	}
	app, err := registeredApp()
	if err != nil || app.hook != reg.Secret {
		t.Fatal("restore registration")
	}
}
