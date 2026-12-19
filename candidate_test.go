package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestCandidateBudgetIsolation(t *testing.T) {
	file := t.TempDir() + "/context.json"
	if err := os.WriteFile(file, []byte(`{"a/b":"include","x/y":"exclude"}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AI_CONTEXT_FILE", file)
	t.Setenv("AI_PROVIDER", "chat")
	t.Setenv("OPENAI_CHAT_BASE_URL", "http://127.0.0.1:11434/v1")
	t.Setenv("AI_MAX_OUTPUT_TOKENS", "100")
	calls := 0
	e := Engine{Key: "fake", Client: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		calls++
		raw, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(raw), "include") || strings.Contains(string(raw), "exclude") || !strings.Contains(string(raw), `"max_tokens":100`) {
			t.Fatal(string(raw))
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"ok"}}]}`))}, nil
	})}}
	for _, setting := range []string{"AI_MAX_REVIEW_TOKENS", "AI_MAX_COST_MICROUSD"} {
		t.Run(setting, func(t *testing.T) {
			t.Setenv(setting, "500")
			if setting == "AI_MAX_COST_MICROUSD" {
				if e.configureAI("a/b") == nil {
					t.Fatal("missing pricing accepted")
				}
				t.Setenv("AI_INPUT_USD_PER_MILLION", "1")
				t.Setenv("AI_OUTPUT_USD_PER_MILLION", "1")
			}
			if err := e.configureAI("a/b"); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 2; i++ {
				active := e.forReview()
				if _, err := active.ask([]byte("input"), "policy"); err != nil {
					t.Fatal(err)
				}
				if _, err := active.ask([]byte("input"), "policy"); err == nil {
					t.Fatal("over budget request allowed")
				}
			}
		})
	}
	if calls != 4 {
		t.Fatal(calls)
	}
}
func TestShadowSeparateFromDecision(t *testing.T) {
	a := testApp(t)
	c := Check{Version: "v1", ID: "test-shadow", Name: "Trial", Kind: "lines", Rule: "1", Revision: 1, Enabled: true}
	path := t.TempDir() + "/shadow.json"
	t.Setenv("SHADOW_CHECKS_FILE", path)
	for _, checks := range [][]Check{{c, c}, {c}} {
		data, _ := json.Marshal(checks)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		a.shadowChecks = nil
		if err := a.loadShadow(); (err == nil) != (len(checks) == 1) {
			t.Fatal(err)
		}
	}
	rep := Report{Gate: "allow", Risk: "low", Findings: []Finding{{Status: "pass"}}}
	a.runShadow(a.Engine.forReview(), &rep, Pull{Additions: 5}, nil, a.risk(), true, true, true)
	if len(rep.Shadow) != 1 || rep.Shadow[0].Status != "flag" || !rep.passed() || len(rep.Findings) != 1 || rep.Gate != "allow" || rep.Risk != "low" {
		t.Fatalf("%+v", rep)
	}
}
func TestRuntimeMetricsAndDocs(t *testing.T) {
	t.Setenv("STATE_FILE", t.TempDir()+"/state.json")
	t.Setenv("REPOSITORY", "a/b")
	t.Setenv("ADMIN_TOKEN", strings.Repeat("a", 32))
	t.Setenv("RUN_TOKEN", strings.Repeat("b", 32))
	t.Setenv("METRICS_TOKEN", os.Getenv("RUN_TOKEN"))
	if _, _, err := runtimeHandler(); err == nil {
		t.Fatal("shared credential")
	}
	t.Setenv("METRICS_TOKEN", strings.Repeat("m", 32))
	h, closeHandler, err := runtimeHandler()
	if err != nil {
		t.Fatal(err)
	}
	defer closeHandler()
	for _, tc := range []struct {
		path, key string
		code      int
	}{{"/metrics", "", 401}, {"/metrics", "ADMIN_TOKEN", 401}, {"/metrics", "METRICS_TOKEN", 200}, {"/api/v1/state", "METRICS_TOKEN", 401}, {"/docs/", "", 200}, {"/docs/index.json", "", 200}} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", tc.path, nil)
		if tc.key != "" {
			r.Header.Set("Authorization", "Bearer "+os.Getenv(tc.key))
		}
		h.ServeHTTP(w, r)
		if w.Code != tc.code {
			t.Fatal(tc, w.Code)
		}
	}
}
