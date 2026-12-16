package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestGitOpsLifecycle(t *testing.T) {
	for _, mode := range []string{"gitops", "central"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("POLICY_MODE", mode)
			t.Setenv("POLICY_REPOSITORY", "team/governance")
			t.Setenv("POLICY_GITHUB_TOKEN", "private-writer")
			f := fleetFixture(t)
			a := f.apps[0]
			root := "/repos/sample/project/"
			path := ".numantia/policy.json"
			if mode == "central" {
				root = "/repos/team/governance/"
				path = ".numantia/repositories/sample/project/policy.json"
				if a.git.Path == f.apps[1].git.Path {
					t.Fatal("overlapping destinations")
				}
			}
			head := strings.Repeat("a", 40)
			blob := strings.Repeat("b", 40)
			var merged, proposed, branch string
			writes := 0
			a.Client = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
				if r.Header.Get("Authorization") != "Bearer private-writer" || !strings.HasPrefix(r.URL.Path, root) {
					t.Fatal("incorrect target or credential")
				}
				code := 200
				body := "{}"
				var in map[string]string
				if r.Method != "GET" {
					writes++
					if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
						t.Fatal(err)
					}
				}
				switch r.Method + " " + strings.TrimPrefix(r.URL.Path, root) {
				case "GET git/ref/heads/main":
					body = fmt.Sprintf(`{"object":{"sha":%q}}`, head)
				case "GET contents/" + path:
					if r.URL.Query().Get("ref") != head {
						t.Fatal("unpinned fetch")
					}
					if merged == "" {
						code = 404
					} else {
						body = fmt.Sprintf(`{"type":"file","encoding":"base64","sha":%q,"content":%q}`, blob, merged)
					}
				case "POST git/refs":
					branch = strings.TrimPrefix(in["ref"], "refs/heads/")
					if !strings.HasPrefix(branch, "numantia/") || in["sha"] != head {
						t.Fatal(in)
					}
				case "PUT contents/" + path:
					if in["branch"] != branch || branch == "" || (merged != "" && in["sha"] != blob) {
						t.Fatal("unprotected write")
					}
					proposed = in["content"]
				case "POST pulls":
					if in["head"] != branch || in["base"] != "main" || !strings.Contains(in["body"], "infra/main.tf") {
						t.Fatal(in)
					}
					body = `{"number":42}`
				default:
					t.Fatal(r.URL.Path)
				}
				return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			post := func(path string, data any) int { return apiTest(f, "ADMIN_TOKEN", a.Repo, path, data).Code }
			old := a.policy()
			check := old.Checks[0]
			check.Revision++
			check.Rule = "99"
			if post("checks", check) != 200 || writes != 3 || a.policy().Parent != old.Parent {
				t.Fatal("proposal must not activate")
			}
			if apiTest(f, "SYNC_TOKEN", a.Repo, "policy", old).Code != 403 || apiTest(f, "RUN_TOKEN", a.Repo, "git/sync", struct{}{}).Code == 200 {
				t.Fatal("token bypass")
			}
			if apiTest(f, "RUN_TOKEN", a.Repo, "run", map[string]any{"number": 1, "sha": head}).Code != 503 {
				t.Fatal("uninitialized review")
			}
			merged = proposed
			if post("git/sync", struct{}{}) != 200 || a.policy().Checks[0] != check {
				t.Fatal("sync", a.git.Status)
			}
			if err := a.load(); err != nil {
				t.Fatal(err)
			}
			if post("policy", old) != 409 {
				t.Fatal("stale policy")
			}
			p := a.policy()
			p.Risk.MaxLow = 15
			if post("policy", p) != 200 || a.risk().MaxLow == 15 || writes != 6 {
				t.Fatal("policy proposal")
			}
			blob = strings.Repeat("c", 40)
			merged = proposed
			if post("git/sync", struct{}{}) != 200 || a.risk().MaxLow != 15 {
				t.Fatal("merged risk")
			}
			p = a.policy()
			p.Repository = "another/project"
			raw, _ := json.Marshal(p)
			merged = base64.StdEncoding.EncodeToString(raw)
			blob = strings.Repeat("d", 40)
			if post("git/sync", struct{}{}) != 502 || a.risk().MaxLow != 15 {
				t.Fatal("cross-repository policy accepted")
			}
			merged = ""
			if post("git/sync", struct{}{}) != 502 {
				t.Fatal("deletion")
			}
			if strings.Contains(apiTest(f, "ADMIN_TOKEN", a.Repo, "state", nil).Body.String(), "private-writer") {
				t.Fatal("leaked credential")
			}
		})
	}
}

func TestNumantiaUpgrade(t *testing.T) {
	t.Setenv("POLICY_MODE", "gitops")
	t.Setenv("POLICY_GITHUB_TOKEN", "writer")
	t.Setenv("POLICY_DIRECTORY", "")
	a := testApp(t)
	a.Repo = "example/repo"
	a.Branch = "main"
	for _, tc := range []struct{ blob, dir, override, want string }{
		{"", "", "", ".numantia"},
		{"old", "", "", ".keep-it-safe"},
		{"old", ".numantia", "", ".numantia"},
		{"old", "", ".numantia", ".numantia"},
		{"", "", ".keep-it-safe", ".keep-it-safe"},
	} {
		a.state.PolicyBlob = tc.blob
		a.state.PolicyDirectory = tc.dir
		t.Setenv("POLICY_DIRECTORY", tc.override)
		if err := a.configureGit(); err != nil || a.git.Path != tc.want+"/policy.json" {
			t.Fatalf("path %s: %v", tc.want, err)
		}
	}
	t.Setenv("POLICY_DIRECTORY", "../other")
	if a.configureGit() == nil {
		t.Fatal("untrusted path accepted")
	}
}
