package main

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestForgeDiff(t *testing.T) {
	good := "diff --git a/main.go b/main.go\nindex abc..def 100644\n--- a/main.go\n+++ b/main.go\n@@ -1 +1 @@\n-old\n+new\n"
	files, err := forgeDiff(good)
	if err != nil || len(files) != 1 || files[0].Additions != 1 || files[0].Deletions != 1 {
		t.Fatal(files, err)
	}
	for _, bad := range []string{"", "diff --git a/x b/y\nrename from x\nrename to y\n", "diff --git a/x b/x\nBinary files differ"} {
		if _, err = forgeDiff(bad); err == nil {
			t.Fatal("accepted", bad)
		}
	}
}
func TestForgeAuthenticationAndConsistency(t *testing.T) {
	for _, provider := range []string{"gitlab", "bitbucket"} {
		t.Run(provider, func(t *testing.T) {
			t.Setenv("FORGE_PROVIDER", provider)
			t.Setenv("FORGE_TOKEN", "forge-token")
			a := testApp(t)
			a.Repo = "org/project"
			a.Branch = "main"
			sha := strings.Repeat("a", 40)
			reads, writes := 0, 0
			a.Client = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
				if r.Header.Get("Authorization") != "Bearer forge-token" {
					t.Fatal("wrong credential")
				}
				if provider == "gitlab" && r.URL.Host != "gitlab.com" || provider == "bitbucket" && r.URL.Host != "api.bitbucket.org" {
					t.Fatal("wrong host")
				}
				var body string
				if strings.HasSuffix(r.URL.Path, "/projects/org/project") || strings.HasSuffix(r.URL.EscapedPath(), "/projects/org%2Fproject") {
					body = `{"id":42,"path_with_namespace":"org/project"}`
				} else if r.Method == "POST" {
					writes++
					body = "{}"
				} else if strings.HasSuffix(r.URL.Path, "/changes") {
					body = `{"sha":"` + sha + `","changes":[{"old_path":"README.md","new_path":"README.md","diff":"@@ -1 +1 @@\n-old\n+new"}]}`
				} else if strings.HasSuffix(r.URL.Path, "/diff") {
					body = "diff --git a/README.md b/README.md\nindex abc..def 100644\n--- a/README.md\n+++ b/README.md\n@@ -1 +1 @@\n-old\n+new\n"
				} else {
					reads++
					if provider == "gitlab" {
						body = `{"state":"opened","sha":"` + sha + `","target_project_id":42,"target_branch":"main","target":{"path_with_namespace":"org/project"}}`
					} else {
						body = `{"state":"OPEN","source":{"commit":{"hash":"` + sha + `"}},"destination":{"commit":{"hash":"` + strings.Repeat("b", 40) + `"},"branch":{"name":"main"},"repository":{"full_name":"org/project"}}}`
					}
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			rep, err := a.reviewForge(2, sha)
			if err != nil || rep.Decision == "Approved" || writes != 1 || reads != 2 {
				t.Fatal(rep, err, reads, writes)
			}
		})
	}
}
