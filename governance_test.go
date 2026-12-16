package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ivanyugueros/pr-runner/sdk"
)

func fleetFixture(t *testing.T) *Fleet {
	t.Helper()
	t.Setenv("REPOSITORY", "sample/project")
	t.Setenv("INSTALLATION_FILE", "examples/installation.json")
	t.Setenv("STATE_FILE", filepath.Join(t.TempDir(), "state.json"))
	for _, key := range []string{"ADMIN_TOKEN", "RUN_TOKEN", "BACKEND_RUN_TOKEN", "PLUGIN_TOKEN", "SYNC_TOKEN"} {
		t.Setenv(key, strings.Repeat(key, 5))
	}
	f, err := newFleet()
	if err != nil {
		t.Fatal(err)
	}
	return f
}
func apiTest(f *Fleet, token, repo, path string, body any) *httptest.ResponseRecorder {
	method, raw := "GET", []byte{}
	if body != nil {
		method = "POST"
		raw, _ = json.Marshal(body)
	}
	req := httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(string(raw)))
	req.Header.Set("X-Repository", repo)
	req.Header.Set("Authorization", "Bearer "+os.Getenv(token))
	w := httptest.NewRecorder()
	f.handler().ServeHTTP(w, req)
	return w
}
func TestFleetPolicyAndIsolation(t *testing.T) {
	f := fleetFixture(t)
	a, b := f.apps[0], f.apps[1]
	if a.file == b.file || len(a.effective(a.state.History)) != 5 {
		t.Fatal("isolation")
	}
	for _, tc := range []struct {
		key, repo, path string
		code            int
	}{
		{"RUN_TOKEN", "", "state", 401}, {"RUN_TOKEN", b.Repo, "run", 401}, {"SYNC_TOKEN", "", "state", 401}, {"SYNC_TOKEN", b.Repo, "policy", 401}, {"BACKEND_RUN_TOKEN", "", "compliance", 401}, {"ADMIN_TOKEN", b.Repo, "state", 200}, {"ADMIN_TOKEN", "", "compliance", 200},
	} {
		if w := apiTest(f, tc.key, tc.repo, tc.path, nil); w.Code != tc.code {
			t.Fatal(tc, w.Code)
		}
	}
	b.exceptions[0].Until = time.Now().Add(time.Hour)
	if b.effective(nil)[0].Enabled || !a.effective(nil)[0].Enabled {
		t.Fatal("exception leaked")
	}
	b.exceptions[0].Until = time.Now().Add(-time.Hour)
	if !b.effective(nil)[0].Enabled {
		t.Fatal("exception did not expire")
	}
	p := a.policy()
	p.Checks[0].Rule = "7"
	p.Checks[0].Revision++
	for range 2 {
		w := apiTest(f, "SYNC_TOKEN", "", "policy", p)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if len(a.state.History) != 5 || len(b.state.History) != 4 || len(a.state.Audit) != 2 {
		t.Fatal("duplicate or misrouted update")
	}
	p.Risk.PerLine = 3
	if w := apiTest(f, "SYNC_TOKEN", "", "policy", p); w.Code != 409 {
		t.Fatal("accepted stale policy", w.Code)
	}
	p = a.policy()
	p.Checks = p.Checks[1:]
	if w := apiTest(f, "SYNC_TOKEN", "", "policy", p); w.Code != 400 {
		t.Fatal("accepted deleted check")
	}
	p = a.policy()
	p.Checks[0].ID = "org-missing"
	if w := apiTest(f, "SYNC_TOKEN", "", "policy", p); w.Code != 400 {
		t.Fatal("accepted inherited check")
	}
	if w := apiTest(f, "SYNC_TOKEN", "", "policy", map[string]string{"apiVersion": "v1"}); w.Code != 400 {
		t.Fatal("accepted malformed policy")
	}
	f2, err := newFleet()
	if err != nil || len(f2.apps[0].state.History) != 5 {
		t.Fatal("restart", err)
	}
}
func TestSimulationPluginAndRisk(t *testing.T) {
	f := fleetFixture(t)
	a := f.apps[0]
	a.Token = "fake"
	a.Approve = true
	p := a.policy()
	p.Checks = append(p.Checks, Check{"v1", "external", 1, "External", "plugin", true, "migration-review"})
	p.Risk.Components = []Component{{"^docs/", []string{"owner"}, 11, 15}}
	calls := 0
	a.Client = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "plugins.example.org" {
			calls++
			w := httptest.NewRecorder()
			sdk.Handler(os.Getenv("PLUGIN_TOKEN"), func(in sdk.Request) sdk.Response {
				if !in.Simulation || in.Repository != a.Repo || in.Files[0].Filename != "docs/a.md" {
					t.Fatal(in)
				}
				return sdk.Response{Verdict: "flag", Reason: "review"}
			}).ServeHTTP(w, r)
			return w.Result(), nil
		}
		if r.Method != "GET" {
			t.Fatal("simulation attempted GitHub write")
		}
		s := fmt.Sprintf(`{"state":"closed","user":{"login":"contributor"},"head":{"sha":"%s","repo":{"full_name":"sample/project"}},"base":{"ref":"main","sha":"%s","repo":{"full_name":"sample/project"}},"changed_files":1,"additions":1,"deletions":1}`, strings.Repeat("a", 40), strings.Repeat("b", 40))
		if strings.HasSuffix(r.URL.Path, "/files") {
			s = `[{"filename":"docs/a.md","status":"modified","additions":1,"deletions":1,"patch":"@@ -1 +1 @@\n-old\n+new"}]`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(s))}, nil
	})}
	before := digest(a.state)
	w := apiTest(f, "ADMIN_TOKEN", a.Repo, "simulate", map[string]any{"numbers": []int{12, 13}, "policy": p})
	var reports []Report
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &reports) != nil || len(reports) != 2 || reports[0].Score != 31 || reports[0].Decision != "Blocked" || calls != 2 || digest(a.state) != before {
		t.Fatal(w.Code, w.Body.String())
	}
}
func TestModelFeedback(t *testing.T) {
	f := fleetFixture(t)
	a := f.apps[0]
	for i, m := range []string{"one", "one", "two"} {
		status := []string{"flag", "pass", "flag"}[i]
		a.state.Reports = append(a.state.Reports, Report{Number: 9, SHA: "same", Model: m, ID: fmt.Sprint(i), PolicyHash: "same", Findings: []Finding{{Kind: "ai", ID: "test", Status: status}}})
	}
	w := apiTest(f, "ADMIN_TOKEN", a.Repo, "feedback", map[string]string{"report": "0", "check": "test", "label": "false-positive"})
	m := metrics(a.state)
	if w.Code != 200 || m.Disagreements != 1 || m.ModelDisagreements != 1 || m.Models["one"].FalsePositives != 1 {
		t.Fatal(w.Body.String(), m)
	}
}

func TestLegacyStateMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	data := fmt.Sprintf(`{"History":%s,"Reports":[{"Number":33,"SHA":"old","Findings":[{"Status":"flag"}]}]}`, defaults)
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("INSTALLATION_FILE", "examples/installation.json")
	t.Setenv("STATE_FILE", path)
	t.Setenv("REPOSITORY", "sample/project")
	for _, key := range []string{"ADMIN_TOKEN", "RUN_TOKEN", "BACKEND_RUN_TOKEN", "PLUGIN_TOKEN", "SYNC_TOKEN"} {
		t.Setenv(key, strings.Repeat(key, 5))
	}
	f, err := newFleet()
	if err != nil {
		t.Fatal(err)
	}
	if !f.apps[0].state.Blocked["33/old"] || f.apps[1].state.Blocked["33/old"] {
		t.Fatal("ledger migration failed")
	}
}

func TestRiskWeights(t *testing.T) {
	p := Pull{Changed: 1, Additions: 5}
	p.User.Login = "Alex"
	risk := RiskPolicy{MaxLow: 10, PerLine: 1, PerFile: 2, Components: []Component{{"^docs/", []string{"alex"}, 4, 20}}, AIFlag: 60}
	files := []File{{Filename: "docs/start.md"}}
	var rep Report
	risk.score(p, files, &rep)
	if rep.Score != 11 {
		t.Fatal(rep)
	}
	p.User.Login = "other"
	rep = Report{Findings: []Finding{{Kind: "ai", Status: "flag"}}}
	risk.score(p, files, &rep)
	if rep.Score != 91 {
		t.Fatal(rep)
	}
}
