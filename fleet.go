package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

type Installation struct {
	Version       string                       `json:"apiVersion"`
	Repositories  []Project                    `json:"repositories"`
	Organizations map[string][]json.RawMessage `json:"organizations"`
	Plugins       map[string]Plugin            `json:"plugins"`
}
type Project struct {
	Repo       string      `json:"repo"`
	RunEnv     string      `json:"runTokenEnv"`
	GitEnv     string      `json:"githubTokenEnv"`
	SyncEnv    string      `json:"syncTokenEnv"`
	Branch     string      `json:"branch"`
	Approve    bool        `json:"autoApprove"`
	Exceptions []Exception `json:"exceptions"`
}
type Exception struct {
	ID     string    `json:"id"`
	Reason string    `json:"reason"`
	Until  time.Time `json:"until"`
}
type Fleet struct {
	apps  []*App
	names []string
}

func strict(data []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("expected one JSON document")
	}
	return nil
}

var envName = regexp.MustCompile("^[A-Z_][A-Z0-9_]*$")

func secret(name string) (string, error) {
	if !envName.MatchString(name) || os.Getenv(name) == "" {
		return "", fmt.Errorf("missing environment variable %q", name)
	}
	return os.Getenv(name), nil
}
func newFleet() (*Fleet, error) { return configuredFleet(nil) }
func configuredFleet(setup *firstRun) (*Fleet, error) {
	admin := os.Getenv("ADMIN_TOKEN")
	if len(admin) < 24 {
		return nil, errors.New("set ADMIN_TOKEN with at least 24 characters")
	}
	for _, key := range []string{"GITHUB_API_URL", "OPENAI_BASE_URL"} {
		if _, err := endpoint(key, "https://localhost"); err != nil {
			return nil, err
		}
	}
	cfg := Installation{Version: "v1", Repositories: []Project{{Repo: os.Getenv("REPOSITORY"), RunEnv: "RUN_TOKEN", Branch: os.Getenv("BASE_BRANCH"), Approve: strings.EqualFold(os.Getenv("AUTO_APPROVE"), "true")}}}
	if setup != nil {
		cfg.Repositories[0].Repo = setup.Repo
		cfg.Repositories[0].Branch = setup.Branch
	}
	path := os.Getenv("INSTALLATION_FILE")
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		cfg = Installation{}
		if err = strict(data, &cfg); err != nil {
			return nil, err
		}
	}
	if cfg.Version != "v1" || len(cfg.Repositories) == 0 {
		return nil, errors.New("installation requires apiVersion v1 and repositories")
	}
	signed, err := signedPolicy(os.Getenv("OPA_BUNDLE"), os.Getenv("OPA_PUBLIC_KEY"))
	if err != nil {
		return nil, err
	}
	orgs := map[string][]Check{}
	for owner, rules := range cfg.Organizations {
		if _, exists := orgs[strings.ToLower(owner)]; exists {
			return nil, errors.New("duplicate organization")
		}
		owner = strings.ToLower(owner)
		ids := map[string]bool{}
		for _, raw := range rules {
			c, err := parseCheck(raw)
			if err != nil || !strings.HasPrefix(c.ID, "org-") || c.ID == signedID || ids[c.ID] {
				return nil, fmt.Errorf("invalid or duplicate organization check for %s", owner)
			}
			orgs[owner] = append(orgs[owner], c)
			ids[c.ID] = true
		}
	}
	for id, p := range cfg.Plugins {
		if err := p.validate(id); err != nil {
			return nil, err
		}
	}
	f := &Fleet{}
	seen := map[string]bool{}
	tokens := map[string]bool{admin: true}
	if mt := os.Getenv("METRICS_TOKEN"); mt != "" {
		if len(mt) < 24 || mt == admin {
			return nil, errors.New("use a distinct METRICS_TOKEN of at least 24 characters")
		}
		tokens[mt] = true
	}
	if forge := os.Getenv("FORGE_PROVIDER"); forge != "" {
		if (forge != "gitlab" && forge != "bitbucket") || os.Getenv("FORGE_TOKEN") == "" {
			return nil, errors.New("set FORGE_PROVIDER to gitlab or bitbucket with FORGE_TOKEN")
		}
		if os.Getenv("GITHUB_WEBHOOK_SECRET") != "" || os.Getenv("GITHUB_APP_ID") != "" || os.Getenv("GITHUB_TOKEN") != "" || os.Getenv("POLICY_MODE") == "gitops" {
			return nil, errors.New("use CI and local or central policies for non-GitHub repositories")
		}
	}
	for _, pr := range cfg.Repositories {
		if !repositoryName.MatchString(pr.Repo) || seen[strings.ToLower(pr.Repo)] {
			return nil, fmt.Errorf("invalid or duplicate repository %q", pr.Repo)
		}
		seen[strings.ToLower(pr.Repo)] = true
		var run string
		if setup != nil {
			run = setup.RunToken
		} else {
			run, err = secret(pr.RunEnv)
		}
		if err != nil {
			return nil, err
		}
		if len(run) < 24 || tokens[run] {
			return nil, errors.New("use distinct run and admin tokens of at least 24 characters")
		}
		tokens[run] = true
		a := &App{admin: admin, trigger: run, file: env("STATE_FILE", "data/state.json")}
		a.Repo = pr.Repo
		if err := a.initPostgres(); err != nil {
			return nil, err
		}
		if path != "" && a.Repo != os.Getenv("REPOSITORY") {
			a.file = filepath.Join(filepath.Dir(a.file), "repositories", a.Repo, "state.json")
		}
		a.Token = os.Getenv("GITHUB_TOKEN")
		if pr.GitEnv != "" {
			a.Token, err = secret(pr.GitEnv)
			if err != nil {
				return nil, err
			}
		} else {
			a.appAuth, err = loadCredential()
			if err != nil {
				return nil, err
			}
		}
		if pr.SyncEnv != "" {
			a.syncToken, err = secret(pr.SyncEnv)
			if err != nil {
				return nil, err
			}
			if len(a.syncToken) < 24 || tokens[a.syncToken] {
				return nil, errors.New("use distinct sync tokens of at least 24 characters")
			}
			tokens[a.syncToken] = true
		}
		if err := a.configureInbox(); err != nil {
			return nil, err
		}
		a.checkRuns = strings.EqualFold(os.Getenv("GITHUB_CHECKS"), "true") || (a.appAuth != nil && a.appAuth.hook != "")
		a.Key = os.Getenv("OPENAI_API_KEY")
		a.Model = os.Getenv("OPENAI_MODEL")
		if err := a.configureAI(a.Repo); err != nil {
			return nil, err
		}
		if err := a.loadShadow(); err != nil {
			return nil, err
		}
		a.Client = &http.Client{Timeout: 45 * time.Second, CheckRedirect: noRedirect}
		a.Plugins = cfg.Plugins
		a.Branch = pr.Branch
		if a.Branch == "" {
			a.Branch = "main"
		}
		a.Approve = pr.Approve && os.Getenv("FORGE_PROVIDER") == ""

		a.org = orgs[strings.ToLower(strings.Split(a.Repo, "/")[0])]
		for _, ex := range pr.Exceptions {
			found := false
			for _, c := range a.org {
				if c.ID == ex.ID {
					found = true
				}
			}
			if !found || strings.TrimSpace(ex.Reason) == "" || ex.Until.IsZero() {
				return nil, errors.New("exceptions require an inherited ID, expiry and reason")
			}
		}
		a.exceptions = pr.Exceptions
		if signed != nil {
			a.org = append(slices.Clone(a.org), *signed)
		}
		if err := a.load(); err != nil {
			return nil, err
		}
		if err := a.configureGit(); err != nil {
			return nil, err
		}
		if a.state.Repository != "" && a.state.Repository != a.Repo {
			return nil, errors.New("state belongs to another repository")
		}
		for _, c := range latest(a.state.History) {
			for _, inherited := range a.org {
				if c.ID == inherited.ID {
					return nil, fmt.Errorf("inherited ID conflict: %s", c.ID)
				}
			}
		}
		f.apps = append(f.apps, a)
		f.names = append(f.names, a.Repo)
	}
	for _, a := range f.apps {
		a.names = f.names
		// Persist governance changes only after validating every project.
		if err := a.withPostgresLock(func() error {
			if path != "" || signed != nil || a.state.GovernanceHash != "" {
				data, _ := json.Marshal(map[string]any{"branch": a.Branch, "autoApprove": a.Approve, "inherited": a.org, "exceptions": a.exceptions})
				hash := digest(data)
				if hash != a.state.GovernanceHash {
					next := a.state
					next.GovernanceHash = hash
					next.log("operator", "installation", string(data))
					if err := a.save(next); err != nil {
						return err
					}
				}
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return f, nil
}

// CI credentials select exactly one repository. Only the console administrator
// may select another repository using a header.
func (f *Fleet) handler() http.Handler {
	handlers := make([]http.Handler, len(f.apps))
	for i, a := range f.apps {
		handlers[i] = a.handler()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/github/webhook" {
			f.webhook(w, r)
			return
		}
		if r.Method == "GET" && r.URL.Path == "/api/v1/compliance" && authorized(r, f.apps[0].admin) {
			w.Header().Set("Cache-Control", "no-store")
			for _, app := range f.apps {
				if app.pg != nil {
					app.busy.Lock()
					err := app.withPostgresLock(func() error { return nil })
					app.busy.Unlock()
					if err != nil {
						http.Error(w, "Storage unavailable", 503)
						return
					}
				}
			}
			f.compliance(w)
			return
		}
		name := r.Header.Get("X-Repository")
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			handlers[0].ServeHTTP(w, r)
			return
		}
		for i, a := range f.apps {
			if name != "" && name != a.Repo {
				continue
			}
			if authorized(r, a.admin) || authorized(r, a.trigger) || authorized(r, a.syncToken) {
				handlers[i].ServeHTTP(w, r)
				return
			}
		}
		http.Error(w, "Invalid access token or repository", 401)
	})
}
func (a *App) effective(local []Check) []Check {
	out := append([]Check(nil), a.org...)
	for i, c := range out {
		for _, ex := range a.exceptions {
			if ex.ID == c.ID && time.Now().Before(ex.Until) {
				out[i].Enabled = false
			}
		}
	}
	return append(out, latest(local)...)
}

func (f *Fleet) compliance(w http.ResponseWriter) {
	snapshot := map[string]any{}
	for _, a := range f.apps {
		a.mu.RLock()
		snapshot[a.Repo] = map[string]any{"branch": a.Branch, "autoApprove": a.Approve, "organizationChecks": a.org, "exceptions": a.exceptions, "effectiveChecks": a.effective(a.state.History), "policy": a.policy(), "history": a.state.History, "reviews": a.state.Reports, "feedback": a.state.Labels, "metrics": metrics(a.state), "events": a.state.Audit}
		a.mu.RUnlock()
	}
	send(w, map[string]any{"apiVersion": "v1", "generatedAt": time.Now().UTC(), "repositories": snapshot})
}
