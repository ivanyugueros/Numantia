package main

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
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

// Configuration is operator-controlled. Never accept a destination or ref from the dashboard.
type gitStore struct {
	Mode, Repository, Branch, Path string
	token                          string
	Status                         string
}

func (a *App) configureGit() error {
	mode := env("POLICY_MODE", "local")
	if flag := os.Getenv("POLICY_REQUIRE_APPROVAL"); flag != "" && flag != "true" && flag != "false" {
		return errors.New("POLICY_REQUIRE_APPROVAL must be true or false")
	}
	if mode == "local" && os.Getenv("POLICY_REQUIRE_APPROVAL") == "true" {
		return errors.New("mandatory approval requires GitOps")
	}
	if mode == "local" {
		return nil
	}
	g := &gitStore{Mode: mode, Repository: a.Repo, Branch: a.Branch, Path: ".numantia/policy.json", token: os.Getenv("POLICY_GITHUB_TOKEN"), Status: "Waiting for first sync"}
	switch mode {
	case "central":
		g.Repository = os.Getenv("POLICY_REPOSITORY")
		g.Branch = env("POLICY_BRANCH", "main")
		g.Path = ".numantia/repositories/" + a.Repo + "/policy.json"
	case "gitops":
	default:
		return errors.New("POLICY_MODE must be local, gitops or central")
	}
	dir := a.state.PolicyDirectory
	if dir == "" {
		dir = ".numantia"
		if a.state.PolicyBlob != "" {
			dir = ".keep-it-safe"
		}
	}
	dir = env("POLICY_DIRECTORY", dir)
	if dir != ".numantia" && dir != ".keep-it-safe" {
		return errors.New("POLICY_DIRECTORY must be .numantia or .keep-it-safe")
	}
	g.Path = dir + strings.TrimPrefix(g.Path, ".numantia")
	if !repositoryName.MatchString(g.Repository) || !regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9_./-]*$`).MatchString(g.Branch) || strings.Contains(g.Branch, "..") || strings.Contains(g.Branch, "//") || strings.HasSuffix(g.Branch, "/") {
		return errors.New("invalid policy repository or branch")
	}
	if g.token == "" || g.token == a.admin || g.token == a.trigger || g.token == a.syncToken {
		return errors.New("set a separate POLICY_GITHUB_TOKEN")
	}
	if _, err := endpoint("GITHUB_SERVER_URL", "https://github.com"); err != nil {
		return err
	}
	a.git = g
	return nil
}

var missingGitFile = errors.New("policy file missing")

func (a *App) gitRequest(method, path string, in, out any) error {
	base, err := endpoint("GITHUB_API_URL", "https://api.github.com")
	if err != nil {
		return err
	}
	data, err := json.Marshal(in)
	if err != nil {
		return err
	}
	if in == nil {
		data = nil
	}
	req, err := http.NewRequest(method, base+"/repos/"+a.git.Repository+"/"+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+a.git.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := a.Client.Do(req)
	if err != nil {
		return errors.New("policy repository unavailable")
	}
	defer res.Body.Close()
	if res.StatusCode == 404 && method == "GET" && strings.HasPrefix(path, "contents/") {
		return missingGitFile
	}
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("policy repository returned HTTP %d", res.StatusCode)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(out)
}

// Resolve the trusted branch once, then read the file at that exact commit.
func (a *App) syncGit() (head string, err error) {
	g := a.git
	defer func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		if err != nil {
			g.Status = "Sync failed. " + err.Error()
		} else if a.state.PolicyBlob == "" {
			g.Status = "No policy file yet. Open a PR to initialize."
		} else {
			g.Status = "Synced at " + head[:8]
		}
	}()
	var ref struct{ Object struct{ SHA string } }
	if err = a.gitRequest("GET", "git/ref/heads/"+g.Branch, nil, &ref); err != nil {
		return "", err
	}
	head = ref.Object.SHA
	if !shaPattern.MatchString(head) {
		return "", errors.New("invalid policy branch head")
	}
	var file struct{ SHA, Content, Encoding, Type string }
	err = a.gitRequest("GET", "contents/"+g.Path+"?ref="+head, nil, &file)
	if errors.Is(err, missingGitFile) && a.state.PolicyBlob == "" {
		return head, nil
	}
	if err != nil {
		return "", err
	}
	if !shaPattern.MatchString(file.SHA) || file.Type != "file" || file.Encoding != "base64" {
		return "", errors.New("expected a regular policy file under 1 MiB")
	}
	dir, _, _ := strings.Cut(g.Path, "/")
	if file.SHA == a.state.PolicyBlob && a.state.PolicyDirectory == dir && a.state.ApprovalBinding == a.approvalBinding() {
		return head, nil
	}
	if err := a.verifyPolicyApproval(head); err != nil {
		return "", err
	}
	data, err := base64.StdEncoding.DecodeString(file.Content)
	if err != nil {
		return "", err
	}
	var p Policy
	if err = strict(data, &p); err != nil {
		return "", fmt.Errorf("invalid Git policy: %w", err)
	}
	current := a.policy()
	// A new volume may start from an already versioned, protected Git snapshot.
	// Keep the actual starting revisions without manufacturing earlier history.
	var seed []Check
	if err = json.Unmarshal(defaults, &seed); err != nil {
		return "", err
	}
	bootstrap := p.Parent != current.Parent && a.state.PolicyBlob == "" && a.state.Risk == nil && digest(seed) == digest(a.state.History)
	next := a.state
	if bootstrap {
		snapshot := &App{}
		snapshot.Repo = a.Repo
		snapshot.state.History = p.Checks
		if len(p.Checks) == 0 {
			return "", errors.New("empty Git policy")
		}
		if _, err = snapshot.validatePolicy(p); err != nil {
			return "", err
		}
		next.GitBaseline = map[string]int{}
		for _, c := range p.Checks {
			next.GitBaseline[c.ID] = c.Revision
		}
		next.History = p.Checks
	} else {
		changes, err := a.validatePolicy(p)
		if err != nil {
			return "", err
		}
		changed := len(changes) > 0 || digest(p.Risk) != digest(current.Risk)
		if changed && p.Parent != current.Parent {
			return "", errors.New("policy parent mismatch. Rebase against the exported snapshot")
		}
		next.History = append(next.History, changes...)
	}
	next.PolicyDirectory = dir
	next.PolicyBlob = file.SHA
	next.ApprovalBinding = a.approvalBinding()
	next.Risk = &p.Risk
	next.log("git", "sync", g.Repository+"@"+head+" "+g.Path)
	a.mu.Lock()
	defer a.mu.Unlock()
	return head, a.save(next)
}

func (a *App) refreshGit() {
	for {
		if a.busy.TryLock() {
			_ = a.withPostgresLock(func() error { _, err := a.syncGit(); return err })
			a.busy.Unlock()
		}
		time.Sleep(time.Minute)
	}
}

// Run deterministic and Rego checks without sending data to AI providers or plugins.
func (a *App) preview(p Policy) string {
	var lines []string
	for _, path := range []string{"README.md", "infra/main.tf"} {
		files := []File{{Filename: path, Status: "modified", Additions: 1, Patch: "@@ -1 +1,2 @@\n existing\n+example"}}
		pull := Pull{Changed: 1, Additions: 1, State: "open"}
		pull.Head.Repo.FullName = a.Repo
		pull.Base.Ref = a.Branch
		var rep Report
		var rules []Check
		deterministic := false
		for _, c := range a.effective(p.Checks) {
			if !c.Enabled || c.Kind == "ai" || c.Kind == "plugin" {
				continue
			}
			if c.Kind == "rego" {
				rules = append(rules, c)
				continue
			}
			deterministic = true
			status, detail := a.check(c, files, 1)
			rep.Findings = append(rep.Findings, Finding{c.ID, c.Name, c.Kind, status, detail, c.Revision})
		}
		p.Risk.score(pull, files, &rep)
		gate := a.applyPolicies(&rep, pull, files, rules, p.Risk, true, deterministic, path == "README.md", true)
		lines = append(lines, fmt.Sprintf("- %s → %s (risk %d/100)", path, gate, rep.Score))
	}
	return strings.Join(lines, "\n")
}

func (a *App) propose(w http.ResponseWriter, p Policy) {
	g := a.git
	head, err := a.syncGit()
	if err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	current := a.policy()
	if p.Parent != current.Parent {
		http.Error(w, "Policy changed in Git. Refresh and retry.", 409)
		return
	}
	changes, err := a.validatePolicy(p)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	if len(changes) == 0 && digest(p.Risk) == digest(current.Risk) && a.state.PolicyBlob != "" {
		http.Error(w, "No policy changes", 409)
		return
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil || len(data) >= 1<<20 {
		http.Error(w, "Policy exceeds GitHub's 1 MiB limit", 400)
		return
	}
	var validated Policy
	if err = strict(data, &validated); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	body := "Review the v1 policy for " + a.Repo + ". Only the merged policy will become active.\n\nSynthetic simulation (AI and plugins excluded)\n\n" + a.preview(p)
	branch := "numantia/policy-" + strings.ToLower(rand.Text())
	title := "Update Numantia policy for " + a.Repo
	commit := map[string]string{"message": title, "branch": branch, "content": base64.StdEncoding.EncodeToString(append(data, '\n'))}
	if a.state.PolicyBlob != "" {
		commit["sha"] = a.state.PolicyBlob
	}
	var pr struct{ Number int }
	err = a.gitRequest("POST", "git/refs", map[string]string{"ref": "refs/heads/" + branch, "sha": head}, nil)
	if err == nil {
		err = a.gitRequest("PUT", "contents/"+g.Path, commit, nil)
	}
	if err == nil {
		err = a.gitRequest("POST", "pulls", map[string]string{"title": title, "body": body, "head": branch, "base": g.Branch}, &pr)
	}
	if err != nil || pr.Number < 1 {
		http.Error(w, fmt.Sprintf("Could not open PR on %s. Check branch %s and write permissions. %v", g.Repository, branch, err), 502)
		return
	}
	host, _ := endpoint("GITHUB_SERVER_URL", "https://github.com")
	link, _ := url.JoinPath(host, g.Repository, "pull", fmt.Sprint(pr.Number))
	next := a.state
	next.log("admin", "proposal", link)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.save(next) != nil {
		http.Error(w, "PR opened but audit write failed. "+link, 500)
		return
	}
	send(w, map[string]string{"pullRequest": link})
}
