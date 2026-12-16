package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

type Ref struct {
	SHA  string
	Ref  string
	Repo struct {
		FullName string `json:"full_name"`
	}
}
type Pull struct {
	User                 struct{ Login string }
	Head, Base           Ref
	Draft                bool
	State                string
	Changed              int `json:"changed_files"`
	Additions, Deletions int
}
type Report struct {
	Shadow                             []Finding `json:",omitempty"`
	Gate                               string
	ID, Model, PolicyHash              string
	Score                              int
	Factors                            []string
	Number                             int
	SHA, BaseSHA, Time, Risk, Decision string
	Findings                           []Finding
}
type Runner struct {
	checkRuns bool
	Engine
	Repo, Token, Branch string
	appAuth             *appCredential
	Approve             bool
}

func (r Runner) github(path string, payload, out any) error {
	method := "GET"
	if payload != nil {
		method = "POST"
	}
	return r.repoAPI(method, "pulls/"+path, payload, out)
}
func (r Runner) repoAPI(method, path string, payload, out any) error {
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	base, err := endpoint("GITHUB_API_URL", "https://api.github.com")
	if err != nil {
		return err
	}
	req, err := http.NewRequest(method, base+"/repos/"+r.Repo+"/"+path, body)
	if err != nil {
		return err
	}
	token, err := r.credential(false)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	if _, ok := out.(*string); ok {
		req.Header.Set("Accept", "application/vnd.github.diff")
	}
	res, err := r.Client.Do(req)
	if err != nil {
		return errors.New("GitHub unavailable")
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("GitHub returned HTTP %d", res.StatusCode)
	}
	if out == nil {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil || len(data) >= 4<<20 {
		return errors.New("GitHub response incomplete")
	}
	if s, ok := out.(*string); ok {
		*s = string(data)
		return nil
	}
	return json.Unmarshal(data, out)
}

var docPath = regexp.MustCompile(`^(README\.md|docs/([a-zA-Z0-9_-]+/)*[a-zA-Z0-9_-]+\.md)$`)
var shaPattern = regexp.MustCompile("^[0-9a-f]{40}$")
var regular = regexp.MustCompile(`^index [0-9a-f]+\.\.[0-9a-f]+ 100644$`)

func complete(p Pull, files []File) bool {
	if len(files) == 0 || len(files) != p.Changed {
		return false
	}
	adds, dels := 0, 0
	seen := map[string]bool{}
	for _, f := range files {
		if f.Filename == "" || seen[f.Filename] || f.Patch == "" || !strings.HasPrefix(f.Patch, "@@ ") {
			return false
		}
		seen[f.Filename] = true
		a, d := strings.Count(f.Patch, "\n+"), strings.Count(f.Patch, "\n-")
		if a != f.Additions || d != f.Deletions || a+d == 0 {
			return false
		}
		adds += a
		dels += d
	}
	return adds == p.Additions && dels == p.Deletions
}

// Require a second representation of the patch to verify file modes and content.
func lowRisk(p Pull, repo, branch string, files []File, diff string) bool {
	if !complete(p, files) || p.State != "open" || p.Draft || p.Base.Ref != branch || p.Head.Repo.FullName != repo || len(files) > 3 || p.Additions+p.Deletions > 30 {
		return false
	}
	parts := strings.Split("\n"+diff, "\ndiff --git ")
	if len(parts) != len(files)+1 || parts[0] != "" {
		return false
	}
	for i, f := range files {
		if !docPath.MatchString(f.Filename) || f.Previous != "" || f.Status != "modified" {
			return false
		}
		h := strings.SplitN(parts[i+1], "\n", 5)
		if len(h) != 5 || h[0] != "a/"+f.Filename+" b/"+f.Filename || !regular.MatchString(h[1]) || h[2] != "--- a/"+f.Filename || h[3] != "+++ b/"+f.Filename || strings.TrimSuffix(h[4], "\n") != f.Patch {
			return false
		}
	}
	return true
}

func (rep Report) passed() bool {
	if len(rep.Findings) == 0 {
		return false
	}
	for _, f := range rep.Findings {
		if f.Status != "pass" {
			return false
		}
	}
	return true
}
func (rep Report) comment() string {
	var b strings.Builder
	fmt.Fprintf(&b, "### Numantia · %s\n\nRisk **%s** · %d/100 · OPA **%s** · commit `%s`\n\n", rep.Decision, rep.Risk, rep.Score, rep.Gate, rep.SHA)
	for _, f := range rep.Findings {
		detail := strings.ReplaceAll(strings.Join(strings.Fields(f.Name+" — "+f.Detail), " "), "@", "＠")
		fmt.Fprintf(&b, "    %-5s [%s · %s r%d] %s\n", strings.ToUpper(f.Status), f.Kind, f.ID, f.Revision, detail)
	}
	return b.String()
}

func (rep Report) key() string { return fmt.Sprintf("%d/%s", rep.Number, rep.SHA) }

func (r *App) reviewPR(n int, expected string, checks []Check, risk RiskPolicy, simulate bool) (rep Report, reviewErr error) {
	path := fmt.Sprint(n)
	var p Pull
	rep = Report{Number: n, Time: time.Now().UTC().Format(time.RFC3339), Risk: "manual", Decision: "Review required"}
	rep.ID = digest([]any{n, time.Now().UnixNano(), r.Repo})
	rep.PolicyHash = digest([]any{checks, risk, gateSource})
	rep.Model = r.Model
	if rep.Model == "" {
		rep.Model = "gpt-4.1-mini"
	}
	if r.Token == "" && r.appAuth == nil {
		return rep, errors.New("GitHub token not configured")
	}
	if err := r.github(path, nil, &p); err != nil {
		return rep, err
	}
	if (!simulate && (p.State != "open" || p.Head.SHA != expected)) || !shaPattern.MatchString(p.Head.SHA) || !shaPattern.MatchString(p.Base.SHA) || p.Base.Repo.FullName != r.Repo {
		return rep, errors.New("PR closed, wrong repository or stale commit")
	}
	rep.SHA = p.Head.SHA
	rep.BaseSHA = p.Base.SHA
	var files []File
	if r.checkRuns && !simulate {
		var run struct{ ID int64 }
		if err := r.repoAPI("POST", "check-runs", map[string]string{"name": env("GITHUB_CHECK_NAME", "Numantia"), "head_sha": rep.SHA, "status": "in_progress"}, &run); err != nil {
			return rep, err
		}
		if run.ID <= 0 {
			return rep, errors.New("missing check run ID")
		}
		defer func() {
			if err := r.finishCheck(run.ID, rep, checks, files, reviewErr != nil); err != nil {
				reviewErr = errors.Join(reviewErr, fmt.Errorf("complete check run: %w", err))
			}
		}()
	}
	err := r.github(path+"/files?per_page=100", nil, &files)
	ok := err == nil && complete(p, files)
	engine := r.Engine.forReview()
	deterministic := false
	var policies []Check
	for _, c := range checks {
		if !c.Enabled {
			continue
		}
		if c.Kind == "rego" {
			policies = append(policies, c)
			continue
		}
		if c.Kind != "ai" && c.Kind != "plugin" {
			deterministic = true
		}
		status, detail := "error", "Incomplete patch or file limit exceeded"
		if ok && c.Kind == "plugin" {
			status, detail = r.plugin(c, rep, files, simulate)
		} else if ok {
			status, detail = engine.check(c, files, p.Additions+p.Deletions)
		}
		rep.Findings = append(rep.Findings, Finding{c.ID, c.Name, c.Kind, status, detail, c.Revision})
	}
	if !deterministic {
		rep.Findings = append(rep.Findings, Finding{"policy", "Policy", "system", "error", "Enable a deterministic check", 1})
	}
	risk.score(p, files, &rep)
	event := "COMMENT"
	verified := false
	if ok && p.Changed <= 3 && p.Additions+p.Deletions <= 30 {
		candidate := p
		if simulate {
			candidate.State = "open"
		}
		var diff string
		if r.github(path, nil, &diff) == nil && lowRisk(candidate, r.Repo, r.Branch, files, diff) {
			verified = true
		}
	}
	rep.Gate = r.applyPolicies(&rep, p, files, policies, risk, ok, deterministic, verified, simulate)
	r.runShadow(engine, &rep, p, files, risk, ok, deterministic, verified)
	if rep.Gate != "block" && verified && rep.Score <= risk.MaxLow {
		rep.Risk = "low"
	}
	var current Pull
	if err := r.github(path, nil, &current); err != nil {
		return rep, err
	}
	if current != p {
		return rep, errors.New("PR changed during review, retry with current head")
	}
	if simulate {
		rep.Decision = "Manual review"
		if !rep.passed() {
			rep.Decision = "Blocked"
		} else if rep.Gate == "approve" {
			rep.Decision = "Eligible"
		}
		return rep, nil
	}
	approved, err := r.recordDecision(&rep, r.Approve && rep.Gate == "approve" && rep.passed() && rep.Risk == "low")
	if err != nil {
		return rep, errors.New("unable to persist review decision")
	}
	if rep.Gate == "block" {
		rep.Decision = "Blocked"
	}
	if approved {
		event = "APPROVE"
		rep.Decision = "Approved"
	}
	payload := map[string]string{"event": event, "commit_id": rep.SHA, "body": rep.comment()}
	if err := r.github(path+"/reviews", payload, nil); err != nil {
		return rep, err
	}
	return rep, nil
}
