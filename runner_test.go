package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func testApp(t *testing.T) *App {
	t.Helper()
	a := &App{file: t.TempDir() + "/state.json", admin: "admin", trigger: "run"}
	if err := a.load(); err != nil {
		t.Fatal(err)
	}
	return a
}
func call(a *App, url, token, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/api/v1/"+url, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	a.handler().ServeHTTP(w, r)
	return w
}
func TestPolicyAPI(t *testing.T) {
	a := testApp(t)
	check := `{"apiVersion":"v1","name":"File check","id":"file","revision":1,"kind":"path","rule":"^src","enabled":true}`
	for _, tc := range []struct {
		token, body string
		code        int
	}{
		{"run", check, 401}, {"", check, 401},
		{"admin", strings.Replace(check, "v1", "v2", 1), 400},
		{"admin", strings.Replace(check, "^src", "[", 1), 400},
		{"admin", strings.Replace(check, "path", "lines", 1), 400},
		{"admin", strings.Replace(check, "enabled", "extra", 1), 400},
		{"admin", check, 200}, {"admin", check, 409},
		{"admin", strings.Replace(check, ":1", ":2", 1), 200},
	} {
		w := call(a, "checks", tc.token, tc.body)
		if w.Code != tc.code {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	b := &App{file: a.file}
	if err := b.load(); err != nil {
		t.Fatal(err)
	}
	if len(b.state.History) != 6 || latest(b.state.History)[4].Revision != 2 {
		t.Fatal("history lost")
	}
}

func TestReviewFlow(t *testing.T) {
	for _, scenario := range []string{"pass", "rego-deny", "rego-allow", "rego-bad", "rego-no-bypass", "manual", "ai flag", "rule flag", "large", "missing key", "uncertain", "invalid", "stale", "fork", "draft", "mode", "incomplete", "wrong SHA", "no deterministic", "code", "wrong base"} {
		t.Run(scenario, func(t *testing.T) {
			a := testApp(t)
			a.Token = "github"
			a.Repo = "org/project"
			a.Branch = "main"
			a.Key = "model"
			a.Approve = scenario != "manual"
			a.state.History[3].Enabled = true
			sha := strings.Repeat("a", 40)
			p := Pull{Changed: 1, State: "open", Additions: 1, Deletions: 1}
			p.Head.SHA = sha
			p.Head.Repo.FullName = a.Repo
			p.Base.Repo.FullName = a.Repo
			p.Base.Ref = "main"
			p.Base.SHA = strings.Repeat("b", 40)
			f := File{Filename: "README.md", Status: "modified", Additions: 1, Deletions: 1, Patch: "@@ -1 +1 @@\n-old\n+new"}
			mode := "100644"
			verdict := "pass"
			expectCode := 200
			expectEvent := "COMMENT"
			switch scenario {
			case "rego-allow", "rego-deny", "rego-bad", "rego-no-bypass":
				source := "package keepitsafe.pullrequest\nallow := true"
				expectCode = 422
				switch scenario {
				case "rego-allow":
					expectEvent = "APPROVE"
					expectCode = 200
				case "rego-deny":
					source += "\ndeny contains \"Hold README\" if {input.files[0].path == \"README.md\"}"
				case "rego-bad":
					source = "package keepitsafe.pullrequest\nallow := input.missing"
				case "rego-no-bypass":
					verdict = "flag"
				}
				a.state.History = append(a.state.History, Check{"v1", "rego-check", 1, "Custom policy", "rego", true, source})
			case "pass":
				expectEvent = "APPROVE"
			case "stale":
				expectCode = 502
				expectEvent = ""
			case "wrong SHA":
				p.Head.SHA = p.Base.SHA
				expectCode = 502
				expectEvent = ""
			case "ai flag":
				verdict = "flag"
				expectCode = 422
			case "rule flag":
				f.Patch += " debugger;"
				expectCode = 422
			case "large":
				a.state.History[0].Rule = "1"
				expectCode = 422
			case "missing key":
				a.Key = ""
				expectCode = 422
			case "invalid", "uncertain":
				verdict = "uncertain"
				expectCode = 422
			case "no deterministic":
				a.state.History = a.state.History[3:]
				expectCode = 422
			case "fork":
				p.Head.Repo.FullName = "other/project"
			case "draft":
				p.Draft = true
			case "mode":
				mode = "120000"
			case "incomplete":
				p.Changed = 2
				expectCode = 422
			case "code":
				f.Filename = "main.go"
			case "wrong base":
				p.Base.Ref = "release"
			}
			reads := 0
			posted := ""
			a.Client = &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
				var value any
				raw := ""
				switch {
				case req.URL.Host == "api.openai.com":
					if req.Header.Get("Authorization") != "Bearer model" {
						t.Fatal("unexpected auth")
					}
					reason := fmt.Sprintf(`{"verdict":"%s","reason":"evidence"}`, verdict)
					if scenario == "invalid" {
						reason = "not JSON"
					}
					value = map[string]any{"status": "completed", "output": []any{map[string]any{"content": []any{map[string]string{"type": "output_text", "text": reason}}}}}
				case req.Method == "POST":
					var review map[string]string
					if err := json.NewDecoder(req.Body).Decode(&review); err != nil {
						t.Fatal(err)
					}
					posted = review["event"]
					if scenario == "rego-deny" && !strings.Contains(review["body"], "Hold README") {
						t.Fatal(review)
					}
					if review["commit_id"] != sha || !strings.Contains(review["body"], "behavior") || !strings.HasSuffix(req.URL.Path, "/reviews") {
						t.Fatal(review)
					}
				case strings.HasSuffix(req.URL.Path, "/files"):
					value = []File{f}
				case req.Header.Get("Accept") == "application/vnd.github.diff":
					raw = fmt.Sprintf("diff --git a/%[1]s b/%[1]s\nindex abc..def %[2]s\n--- a/%[1]s\n+++ b/%[1]s\n%[3]s\n", f.Filename, mode, f.Patch)
				default:
					reads++
					if scenario == "stale" && reads > 1 {
						p.Head.SHA = p.Base.SHA
					}
					value = p
				}
				if raw == "" {
					data, _ := json.Marshal(value)
					raw = string(data)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(raw))}, nil
			})}
			w := call(a, "run", "run", fmt.Sprintf(`{"number":12,"sha":"%s"}`, sha))
			if w.Code != expectCode || posted != expectEvent {
				t.Fatalf("HTTP %d, event %q: %s", w.Code, posted, w.Body.String())
			}
		})
	}
}

func TestAmbiguousVerdicts(t *testing.T) {
	for _, raw := range []string{
		`{"verdict":"flag","verdict":"pass","reason":"unsafe"}`,
		`{"verdict":"pass","reason":"fine","extra":true}`,
		`{"verdict":"pass","reason":"fine"}{}`,
		`{"verdict":"pass","reason":" "}`,
	} {
		if result, _ := verdict(raw); result != "error" {
			t.Errorf("accepted %s", raw)
		}
	}
}
