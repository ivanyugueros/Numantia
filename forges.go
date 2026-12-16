package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

// reviewForge reviews an explicitly selected GitLab or Bitbucket Cloud PR.
// Provider credentials are never sent to user-supplied URLs.
func (a *App) reviewForge(number int, sha string) (Report, error) {
	provider := os.Getenv("FORGE_PROVIDER")
	token := os.Getenv("FORGE_TOKEN")
	if provider != "gitlab" && provider != "bitbucket" {
		return Report{}, errors.New("unsupported forge")
	}
	if token == "" || !repositoryName.MatchString(a.Repo) || number < 1 || !shaPattern.MatchString(sha) {
		return Report{}, errors.New("invalid forge configuration or PR")
	}
	base := "https://gitlab.com/api/v4/projects/" + url.PathEscape(a.Repo) + "/merge_requests/" + fmt.Sprint(number)
	if provider == "bitbucket" {
		base = "https://api.bitbucket.org/2.0/repositories/" + a.Repo + "/pullrequests/" + fmt.Sprint(number)
	}
	expectedBase := ""
	call := func(method, path string, payload any) ([]byte, error) {
		var body io.Reader
		if payload != nil {
			b, _ := json.Marshal(payload)
			body = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, base+path, body)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		client := a.Client
		if client == nil {
			client = &http.Client{Timeout: 45 * time.Second, CheckRedirect: noRedirect}
		}
		safeClient := *client
		safeClient.CheckRedirect = noRedirect
		res, err := safeClient.Do(req)
		if err != nil {
			return nil, errors.New("forge unavailable")
		}
		if provider == "bitbucket" && method == "GET" && path == "/diff" && (res.StatusCode == 301 || res.StatusCode == 302 || res.StatusCode == 307 || res.StatusCode == 308) {
			location, parseErr := url.Parse(res.Header.Get("Location"))
			res.Body.Close()
			prefix := "/2.0/repositories/" + a.Repo + "/diff/"
			if parseErr != nil || location.Scheme != "https" || location.Host != "api.bitbucket.org" || location.User != nil || location.RawQuery != "" || location.Fragment != "" || !strings.HasPrefix(location.Path, prefix) {
				return nil, errors.New("unsafe Bitbucket diff redirect")
			}
			revision := strings.TrimPrefix(location.Path, prefix)
			if !regexp.MustCompile(`^[0-9a-f]{40}(\.\.[0-9a-f]{40})?$`).MatchString(revision) || !strings.Contains(revision, sha) || expectedBase == "" || !strings.Contains(revision, expectedBase) {
				return nil, errors.New("unsafe Bitbucket diff revision")
			}
			redirectReq, _ := http.NewRequest("GET", location.String(), nil)
			redirectReq.Header.Set("Authorization", "Bearer "+token)
			res, err = safeClient.Do(redirectReq)
			if err != nil {
				return nil, errors.New("forge unavailable")
			}
		}
		defer res.Body.Close()
		if res.StatusCode/100 != 2 {
			return nil, fmt.Errorf("forge returned HTTP %d", res.StatusCode)
		}
		b, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
		if err != nil || len(b) >= 4<<20 {
			return nil, errors.New("forge response too large")
		}
		return b, nil
	}
	type glChange struct {
		Old     string `json:"old_path"`
		New     string `json:"new_path"`
		Diff    string
		NewFile bool `json:"new_file"`
		Deleted bool `json:"deleted_file"`
		Renamed bool `json:"renamed_file"`
	}
	type glMR struct {
		TargetProjectID int64 `json:"target_project_id"`
		State, SHA      string
		TargetBranch    string `json:"target_branch"`
		Target          struct {
			Path string `json:"path_with_namespace"`
		}
		Changes  []glChange
		Overflow bool
	}
	type bbMR struct {
		State  string
		Source struct {
			Commit     struct{ Hash string }
			Repository struct {
				FullName string `json:"full_name"`
			}
		}
		Destination struct {
			Commit     struct{ Hash string }
			Branch     struct{ Name string }
			Repository struct {
				FullName string `json:"full_name"`
			}
		}
	}
	var files []File
	p := Pull{}
	p.Head.SHA = sha
	p.Base.Repo.FullName = a.Repo
	p.Base.Ref = a.Branch
	p.State = "open"
	var identity []byte
	if provider == "gitlab" {
		identity, _ = call("GET", "", nil)
		var mr glMR
		if json.Unmarshal(identity, &mr) != nil || mr.State != "opened" || mr.SHA != sha || mr.TargetProjectID <= 0 || mr.TargetBranch != a.Branch {
			return Report{}, errors.New("GitLab PR changed or targets another repository")
		}
		projectBase := base
		base = "https://gitlab.com/api/v4/projects/" + url.PathEscape(a.Repo)
		projectData, projectErr := call("GET", "", nil)
		base = projectBase
		var project struct {
			ID   int64
			Path string `json:"path_with_namespace"`
		}
		if projectErr != nil || json.Unmarshal(projectData, &project) != nil || project.ID != mr.TargetProjectID || project.Path != a.Repo {
			return Report{}, errors.New("GitLab target repository mismatch")
		}
		raw, err := call("GET", "/changes", nil)
		if err != nil {
			return Report{}, err
		}
		var changes glMR
		if json.Unmarshal(raw, &changes) != nil || changes.Overflow || changes.SHA != sha || len(changes.Changes) == 0 || len(changes.Changes) > 100 {
			return Report{}, errors.New("incomplete GitLab diff")
		}
		for _, c := range changes.Changes {
			if c.NewFile || c.Deleted || c.Renamed || c.New != c.Old || !strings.HasPrefix(c.Diff, "@@ ") {
				return Report{}, errors.New("unsupported or incomplete GitLab diff")
			}
			f := File{Filename: c.New, Status: "modified", Patch: strings.TrimSuffix(c.Diff, "\n")}
			f.Additions = strings.Count(f.Patch, "\n+")
			f.Deletions = strings.Count(f.Patch, "\n-")
			files = append(files, f)
		}
	} else {
		identity, _ = call("GET", "", nil)
		var mr bbMR
		if json.Unmarshal(identity, &mr) != nil || mr.State != "OPEN" || mr.Source.Commit.Hash != sha || mr.Destination.Repository.FullName != a.Repo || mr.Destination.Branch.Name != a.Branch || !shaPattern.MatchString(mr.Destination.Commit.Hash) {
			return Report{}, errors.New("Bitbucket PR changed or targets another repository")
		}
		p.Base.SHA = mr.Destination.Commit.Hash
		expectedBase = p.Base.SHA
		raw, err := call("GET", "/diff", nil)
		if err != nil {
			return Report{}, err
		}
		files, err = forgeDiff(string(raw))
		if err != nil {
			return Report{}, err
		}
	}
	for _, f := range files {
		p.Additions += f.Additions
		p.Deletions += f.Deletions
	}
	p.Changed = len(files)
	if !complete(p, files) {
		return Report{}, errors.New("incomplete diff")
	}
	rep := Report{Number: number, SHA: sha, BaseSHA: p.Base.SHA, Time: time.Now().UTC().Format(time.RFC3339), Risk: "manual", Decision: "Manual review", ID: digest([]any{number, time.Now().UnixNano(), a.Repo}), PolicyHash: digest([]any{a.effective(a.state.History), a.risk(), gateSource})}
	var rules []Check
	engine := a.Engine.forReview()
	deterministic := false
	for _, c := range a.effective(a.state.History) {
		if !c.Enabled {
			continue
		}
		if c.Kind == "rego" {
			rules = append(rules, c)
			continue
		}
		if c.Kind != "ai" && c.Kind != "plugin" {
			deterministic = true
		}
		var status, detail string
		if c.Kind == "plugin" {
			status, detail = a.plugin(c, rep, files, false)
		} else {
			status, detail = engine.check(c, files, p.Additions+p.Deletions)
		}
		rep.Findings = append(rep.Findings, Finding{c.ID, c.Name, c.Kind, status, detail, c.Revision})
	}
	if !deterministic {
		rep.Findings = append(rep.Findings, Finding{"policy", "Policy", "system", "error", "Enable a deterministic check", 1})
	}
	risk := a.risk()
	risk.score(p, files, &rep)
	rep.Gate = a.applyPolicies(&rep, p, files, rules, risk, true, deterministic, false, true)
	a.runShadow(engine, &rep, p, files, risk, true, deterministic, false)
	if !rep.passed() || rep.Gate == "block" {
		rep.Decision = "Blocked"
	}
	now, err := call("GET", "", nil)
	if err != nil {
		return rep, errors.New("PR changed during review")
	}
	if provider == "gitlab" {
		var before, after glMR
		if json.Unmarshal(identity, &before) != nil || json.Unmarshal(now, &after) != nil || before.State != after.State || before.SHA != after.SHA || before.TargetProjectID != after.TargetProjectID || before.TargetBranch != after.TargetBranch {
			return rep, errors.New("PR changed during review")
		}
	} else {
		var before, after bbMR
		if json.Unmarshal(identity, &before) != nil || json.Unmarshal(now, &after) != nil || before != after {
			return rep, errors.New("PR changed during review")
		}
	}
	if _, err = a.recordDecision(&rep, false); err != nil {
		return rep, err
	}
	path := "/notes"
	payload := any(map[string]string{"body": rep.comment()})
	if provider == "bitbucket" {
		path = "/comments"
		payload = map[string]any{"content": map[string]string{"raw": rep.comment()}}
	}
	if _, err = call("POST", path, payload); err != nil {
		return rep, err
	}
	return rep, nil
}

// Only ordinary modified text files are accepted. Binary files, renames,
// unsupported headers and patches with no hunks fail closed.
func forgeDiff(diff string) ([]File, error) {
	parts := strings.Split(diff, "diff --git ")
	if len(parts) < 2 || strings.TrimSpace(parts[0]) != "" || len(parts) > 101 {
		return nil, errors.New("incomplete diff")
	}
	var files []File
	for _, part := range parts[1:] {
		lines := strings.Split(part, "\n")
		if len(lines) < 5 {
			return nil, errors.New("invalid diff")
		}
		names := strings.Fields(lines[0])
		if len(names) != 2 || !strings.HasPrefix(names[0], "a/") || !strings.HasPrefix(names[1], "b/") || names[0][2:] != names[1][2:] {
			return nil, errors.New("unsupported diff path")
		}
		i := 1
		for i < len(lines) && !strings.HasPrefix(lines[i], "@@ ") {
			if strings.HasPrefix(lines[i], "new file") || strings.HasPrefix(lines[i], "deleted file") || strings.HasPrefix(lines[i], "rename ") || strings.Contains(lines[i], "Binary") {
				return nil, errors.New("unsupported diff")
			}
			i++
		}
		if i >= len(lines) {
			return nil, errors.New("missing diff hunk")
		}
		patch := strings.TrimSuffix(strings.Join(lines[i:], "\n"), "\n")
		f := File{Filename: names[1][2:], Status: "modified", Patch: patch}
		f.Additions = strings.Count(patch, "\n+")
		f.Deletions = strings.Count(patch, "\n-")
		files = append(files, f)
	}
	return files, nil
}
