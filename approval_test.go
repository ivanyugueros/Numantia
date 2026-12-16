package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestIndependentApproval(t *testing.T) {
	t.Setenv("POLICY_REQUIRE_APPROVAL", "true")
	merge, head := strings.Repeat("a", 40), strings.Repeat("b", 40)
	for _, tc := range []struct {
		name, author, reviewer, state, sha string
		want                               bool
	}{
		{"independent", "owner", "reviewer", "APPROVED", head, true},
		{"read only", "owner", "reviewer", "APPROVED", head, false},
		{"self", "owner", "Owner", "APPROVED", head, false},
		{"stale", "owner", "reviewer", "APPROVED", merge, false},
		{"dismissed", "owner", "reviewer", "DISMISSED", head, false},
		{"changed", "owner", "reviewer", "CHANGES_REQUESTED", head, false},
		{"unmerged", "owner", "reviewer", "APPROVED", head, false},
		{"wrong branch", "owner", "reviewer", "APPROVED", head, false},
		{"after merge", "owner", "reviewer", "APPROVED", head, false},
		{"missing time", "owner", "reviewer", "APPROVED", head, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			a.git = &gitStore{Repository: "org/repo", Branch: "main", Path: ".numantia/policy.json", token: "fixture"}
			a.Client = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
				var payload any
				switch r.URL.Path {
				case "/repos/org/repo/commits":
					if r.URL.Query().Get("path") != a.git.Path || r.URL.Query().Get("sha") != merge {
						t.Fatal("unbound query")
					}
					payload = []any{map[string]any{"sha": merge}}
				case fmt.Sprintf("/repos/org/repo/commits/%s/pulls", merge):
					var merged any = "2026-01-01T00:00:00Z"
					if tc.name == "unmerged" {
						merged = nil
					}
					branch := "main"
					if tc.name == "wrong branch" {
						branch = "other"
					}
					payload = []any{map[string]any{"number": 42, "merged_at": merged, "state": "closed", "merge_commit_sha": merge, "user": map[string]string{"login": tc.author}, "head": map[string]string{"sha": head}, "base": map[string]any{"ref": branch, "repo": map[string]string{"full_name": "org/repo"}}}}
				case "/repos/org/repo/collaborators/reviewer/permission":
					permission := "write"
					if tc.name == "read only" {
						permission = "read"
					}
					payload = map[string]string{"permission": permission}
				case "/repos/org/repo/pulls/42/reviews":
					var submitted any = "2025-12-31T23:59:59Z"
					if tc.name == "after merge" {
						submitted = "2026-01-01T00:00:01Z"
					}
					if tc.name == "missing time" {
						submitted = nil
					}
					payload = []any{map[string]any{"user": map[string]string{"login": tc.reviewer, "type": "User"}, "state": tc.state, "commit_id": tc.sha, "submitted_at": submitted}}
				default:
					t.Fatal(r.URL.Path)
				}
				data, _ := json.Marshal(payload)
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
			})}
			if err := a.verifyPolicyApproval(merge); (err == nil) != tc.want {
				t.Fatal(err)
			}
		})
	}
}
