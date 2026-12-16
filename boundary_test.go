package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestLimits(t *testing.T) {
	for _, tc := range []struct {
		n, lines int
		ok       bool
	}{{1, 30, true}, {1, 31, false}, {3, 10, true}, {4, 1, false}} {
		p := Pull{Changed: tc.n, Additions: tc.n * tc.lines, State: "open"}
		p.Head.Repo.FullName = "org/repo"
		p.Base.Ref = "main"
		var files []File
		diff := ""
		for i := 0; i < tc.n; i++ {
			name := fmt.Sprintf("docs/chapter%d.md", i)
			patch := fmt.Sprintf("@@ -0,0 +1,%d @@", tc.lines) + strings.Repeat("\n+line", tc.lines)
			files = append(files, File{Filename: name, Status: "modified", Patch: patch, Additions: tc.lines})
			diff += fmt.Sprintf("diff --git a/%[1]s b/%[1]s\nindex abc..def 100644\n--- a/%[1]s\n+++ b/%[1]s\n%[2]s\n", name, patch)
		}
		if lowRisk(p, "org/repo", "main", files, diff) != tc.ok {
			t.Fatal(tc)
		}
		if lowRisk(p, "org/repo", "main", files, diff+"extra") {
			t.Fatal("mismatch")
		}
	}
}
func TestSameHeadGuardrailRegression(t *testing.T) {
	a := testApp(t)
	a.Token = "fake"
	a.Key = "fake"
	a.Repo = "org/repo"
	a.Branch = "main"
	a.Approve = true
	a.state.History[3].Enabled = true
	sha := strings.Repeat("a", 40)
	verdict := "flag"
	a.Client = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		var s string
		switch {
		case r.URL.Host == "api.openai.com":
			s = fmt.Sprintf(`{"status":"completed","output":[{"content":[{"type":"output_text","text":"{\"verdict\":\"%s\",\"reason\":\"simulated\"}"}]}]}`, verdict)
		case r.Method == "POST":
			var review map[string]string
			json.NewDecoder(r.Body).Decode(&review)
			t.Log("Verdict", verdict, "GitHub event", review["event"])
			if review["event"] == "APPROVE" {
				t.Error("previously flagged head was approved on retry")
			}
			s = "{}"
		case strings.HasSuffix(r.URL.Path, "/files"):
			s = `[{"filename":"README.md","status":"modified","additions":1,"deletions":1,"patch":"@@ -1 +1 @@\n-old\n+new"}]`
		case r.Header.Get("Accept") != "":
			s = "diff --git a/README.md b/README.md\nindex abc..def 100644\n--- a/README.md\n+++ b/README.md\n@@ -1 +1 @@\n-old\n+new\n"
		default:
			s = fmt.Sprintf(`{"state":"open","head":{"sha":"%s","repo":{"full_name":"org/repo"}},"base":{"ref":"main","sha":"%s","repo":{"full_name":"org/repo"}},"changed_files":1,"additions":1,"deletions":1}`, sha, strings.Repeat("b", 40))
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(s))}, nil
	})}
	for _, v := range []string{"flag", "pass", "flag"} {
		verdict = v
		w := call(a, "run", "run", fmt.Sprintf(`{"number":42,"sha":"%s"}`, sha))
		t.Log(w.Code)
		if w.Code != 422 {
			t.Fatal(w.Body.String())
		}
	}
}
