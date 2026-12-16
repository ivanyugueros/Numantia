package main

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFirstRun(t *testing.T) {
	for _, key := range []string{"REPOSITORY", "INSTALLATION_FILE", "GITHUB_APP_ID", "GITHUB_APP_SLUG", "GITHUB_APP_PRIVATE_KEY_FILE", "RUN_TOKEN"} {
		t.Setenv(key, "")
	}
	admin := rand.Text()
	path := filepath.Join(t.TempDir(), "state.json")
	t.Setenv("ADMIN_TOKEN", admin)
	t.Setenv("STATE_FILE", path)
	h, err := newService()
	if err != nil {
		t.Fatal(err)
	}
	api := func(method, route, token, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/v1/"+route, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	data := `{"repo":"owner/project","branch":"trunk"}`
	if api("POST", "setup", "", data).Code != 401 || api("POST", "setup", admin, "{}").Code != 400 {
		t.Fatal("setup failed open")
	}
	w := api("POST", "setup", admin, data)
	var result struct{ RunToken, Workflow string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.RunToken) < 24 || !strings.Contains(result.Workflow, "pull_request_target") {
		t.Fatal("setup failed", w.Code)
	}
	info, err := os.Stat(path + ".setup")
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("setup permissions")
	}
	h, err = newService()
	if err != nil {
		t.Fatal(err)
	}
	w = api("GET", "state", admin, "")
	if !strings.Contains(w.Body.String(), "owner/project") || strings.Contains(w.Body.String(), result.RunToken) || api("GET", "state", result.RunToken, "").Code == 200 || api("POST", "setup", admin, data).Code == 200 {
		t.Fatal("unsafe setup after restart")
	}
}
func TestAppCredential(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "test.pem")
	if err = os.WriteFile(file, pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GITHUB_APP_ID", "123")
	t.Setenv("GITHUB_APP_SLUG", "review-app")
	t.Setenv("GITHUB_APP_PRIVATE_KEY_FILE", file)
	a, err := loadCredential()
	if err != nil {
		t.Fatal(err)
	}
	r := Runner{Repo: "team/project", appAuth: a}
	calls := 0
	r.Client = &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		calls++
		parts := strings.Split(strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer "), ".")
		if len(parts) != 3 {
			t.Fatal("missing JWT")
		}
		sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
		hash := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
		if rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, hash[:], sig) != nil {
			t.Fatal("bad JWT")
		}
		data := `{"id":42}`
		switch req.Method + " " + req.URL.Path {
		case "GET /repos/team/project/installation":
		case "POST /app/installations/42/access_tokens":
			body, _ := io.ReadAll(req.Body)
			if string(body) != `{"permissions":{"contents":"read","pull_requests":"write"},"repositories":["project"]}` {
				t.Fatal("bad scope")
			}
			data = fmt.Sprintf(`{"token":"temporary","expires_at":%q}`, time.Now().Add(time.Hour).Format(time.RFC3339))
		default:
			t.Fatal("unexpected request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data))}, nil
	})}
	for i := 0; i < 2; i++ {
		if token, err := r.credential(false); err != nil || token != "temporary" {
			t.Fatal("failed mint", err)
		}
	}
	if calls != 2 {
		t.Fatal("cache miss")
	}
	a.expiry = time.Now()
	if _, err = r.credential(false); err != nil || calls != 4 {
		t.Fatal("failed renewal")
	}
}
