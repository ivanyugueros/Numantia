package main

import (
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

//go:embed ui/* docs/site
var web embed.FS

type State struct {
	ApprovalBinding string
	GitBaseline     map[string]int
	PolicyBlob      string
	PolicyDirectory string
	Repository      string
	GovernanceHash  string
	Risk            *RiskPolicy
	Audit           []Event
	Labels          map[string]string
	Blocked         map[string]bool
	Reserved        map[string]bool
	History         []Check
	Reports         []Report
}
type App struct {
	shadowChecks []Check
	pg           *pgStore
	inbox        *inbox
	git          *gitStore
	names        []string
	org          []Check
	exceptions   []Exception
	syncToken    string
	Runner
	admin, trigger, file string
	busy                 sync.Mutex
	mu                   sync.RWMutex
	state                State
}

func (a *App) load() error {
	if a.pg != nil {
		return a.withPostgresLock(func() error { return nil })
	}
	if err := a.loadDisk(); err != nil {
		return err
	}
	return a.validateState()
}
func (a *App) loadDisk() error {
	data, err := os.ReadFile(a.file)
	if errors.Is(err, os.ErrNotExist) {
		if err = json.Unmarshal(defaults, &a.state.History); err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else if err = json.Unmarshal(data, &a.state); err != nil {
		return err
	}
	return nil
}
func (a *App) validateState() error {
	if err := a.risk().validate(); err != nil {
		return err
	}
	if a.state.Blocked == nil {
		a.state.Blocked = map[string]bool{}
	}
	if a.state.Reserved == nil {
		a.state.Reserved = map[string]bool{}
	}
	for _, rep := range a.state.Reports {
		key := rep.key()
		if rep.Decision == "Approved" {
			a.state.Reserved[key] = true
		}
		for _, f := range rep.Findings {
			if f.Status == "flag" {
				a.state.Blocked[key] = true
			}
		}
	}
	revisions := map[string]int{}
	for _, c := range a.state.History {
		b, _ := json.Marshal(c)
		if _, err := parseCheck(b); err != nil {
			return err
		}
		if revisions[c.ID] == 0 && a.state.GitBaseline[c.ID] > 0 {
			revisions[c.ID] = a.state.GitBaseline[c.ID] - 1
		}
		revisions[c.ID]++
		if revisions[c.ID] != c.Revision {
			return errors.New("invalid policy history")
		}
	}
	return nil
}
func (a *App) save(next State) error {
	next.Repository = a.Repo
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if a.pg != nil {
		if err = a.postgresSave(data); err != nil {
			return err
		}
		a.state = next
		return nil
	}
	if err = os.MkdirAll(filepath.Dir(a.file), 0700); err != nil {
		return err
	}
	tmp := a.file + ".tmp"
	if err = os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	if err = os.Rename(tmp, a.file); err != nil {
		return err
	}
	a.state = next
	return nil
}
func send(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}
func authorized(r *http.Request, token string) bool {
	return token != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) == 1
}
func (a *App) api(w http.ResponseWriter, r *http.Request) {
	admin := authorized(r, a.admin)
	if !admin && !(r.URL.Path == "/api/v1/policy" && authorized(r, a.syncToken)) && !(r.URL.Path == "/api/v1/run" && authorized(r, a.trigger)) {
		http.Error(w, "Invalid access token", 401)
		return
	}
	if a.pg == nil && r.Method == "GET" {
		a.dispatch(w, r, admin)
		return
	}
	if !a.busy.TryLock() {
		http.Error(w, "Review in progress, retry shortly", 409)
		return
	}
	defer a.busy.Unlock()
	if err := a.withPostgresLock(func() error { a.dispatch(w, r, admin); return nil }); err != nil {
		http.Error(w, "Storage unavailable", 503)
	}
}
func (a *App) dispatch(w http.ResponseWriter, r *http.Request, admin bool) {
	if admin && r.Method == "POST" && r.URL.Path == "/api/v1/github/verify" && a.appAuth != nil {
		if _, err := a.credential(true); err != nil {
			http.Error(w, err.Error(), 502)
			return
		}
		send(w, map[string]bool{"verified": true})
		return
	}
	if r.Method == "GET" && r.URL.Path == "/api/v1/state" {
		install := ""
		if a.appAuth != nil {
			install = a.appAuth.installURL
		}
		a.mu.RLock()
		defer a.mu.RUnlock()
		send(w, map[string]any{"forge": os.Getenv("FORGE_PROVIDER"), "shadowChecks": a.shadowChecks, "webhook": a.inbox != nil, "checkRuns": a.checkRuns, "git": a.git, "repo": a.Repo, "repos": a.names, "org": a.org, "exceptions": a.exceptions, "risk": a.risk(), "metrics": metrics(a.state), "audit": a.state.Audit, "labels": a.state.Labels, "approval": a.Approve, "model": a.Key != "", "installURL": install, "github": a.Token != "" || a.appAuth != nil, "checks": a.effective(a.state.History), "history": a.state.History, "reports": a.state.Reports})
		return
	}
	if r.Method == "GET" && r.URL.Path == "/api/v1/policy" {
		a.mu.RLock()
		defer a.mu.RUnlock()
		send(w, a.policy())
		return
	}
	if r.Method != "POST" {
		http.Error(w, "Method not allowed", 405)
		return
	}
	if r.URL.Path == "/api/v1/suggest" {
		a.suggest(w, r)
		return
	}
	if r.URL.Path == "/api/v1/simulate" && os.Getenv("FORGE_PROVIDER") != "" {
		http.Error(w, "Simulation requires GitHub", 400)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
	if err != nil {
		http.Error(w, "Request too large", 413)
		return
	}
	next := a.state
	switch r.URL.Path {
	case "/api/v1/rego/validate":
		var draft struct{ Source string }
		if strict(data, &draft) != nil || len([]rune(draft.Source)) > 16384 {
			http.Error(w, "Expected source with at most 16384 characters", 400)
			return
		}
		if _, err := compilePolicy(draft.Source); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		send(w, map[string]bool{"valid": true})
	case "/api/v1/policy", "/api/v1/simulate", "/api/v1/feedback":
		a.manage(w, r, data)
		return
	case "/api/v1/git/sync":
		if a.git == nil {
			http.Error(w, "Local mode", 400)
			return
		}
		if _, err := a.syncGit(); err != nil {
			http.Error(w, err.Error(), 502)
			return
		}
		send(w, map[string]bool{"synced": true})
	case "/api/v1/checks":
		c, err := parseCheck(data)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if strings.HasPrefix(c.ID, "org-") {
			http.Error(w, "org- is reserved for inherited rules", 400)
			return
		}
		rev := 1
		for _, old := range latest(next.History) {
			if old.ID == c.ID {
				rev = old.Revision + 1
			}
		}
		if c.Revision != rev {
			http.Error(w, "Revision conflict. Refresh the check list.", 409)
			return
		}
		if a.git != nil {
			p := a.policy()
			p.Checks = latest(append(p.Checks, c))
			a.propose(w, p)
			return
		}
		next.PolicyBlob = ""
		next.History = append(next.History, c)
		next.log("admin", "check", c.ID+" r"+fmt.Sprint(c.Revision))
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.save(next) != nil {
			http.Error(w, "Unable to save check", 500)
			return
		}
		send(w, c)
	case "/api/v1/run":
		var input struct {
			Number int
			SHA    string
		}
		if json.Unmarshal(data, &input) != nil || input.Number < 1 || !shaPattern.MatchString(input.SHA) {
			http.Error(w, "Provide a PR number and 40-character head SHA", 400)
			return
		}
		rep, err := a.runReview(input.Number, input.SHA)
		if err != nil {
			code := 502
			if errors.Is(err, errNoPolicy) {
				code = 503
			}
			http.Error(w, err.Error(), code)
			return
		}
		if !rep.passed() {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(422)
		}
		send(w, rep)
	default:
		http.NotFound(w, r)
	}
}
func (a *App) handler() http.Handler {
	mux := http.NewServeMux()
	docs, _ := fs.Sub(web, "docs/site")
	mux.Handle("/docs/", http.StripPrefix("/docs/", http.FileServer(http.FS(docs))))
	assets, _ := fs.Sub(web, "ui")
	mux.Handle("/", http.FileServer(http.FS(assets)))
	mux.HandleFunc("/api/", a.api)
	mux.HandleFunc("GET /schemas/check-v1.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/schema+json")
		w.Write(schema)
	})
	mux.HandleFunc("GET /schemas/policy-v1.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/schema+json")
		w.Write(policySchema)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { fmt.Fprintln(w, "ok") })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self' https://github.com")
		mux.ServeHTTP(w, r)
	})
}
func env(name, fallback string) string {
	if s := os.Getenv(name); s != "" {
		return s
	}
	return fallback
}
func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
func serve() error {
	service, closeHandler, err := runtimeHandler()
	if err != nil {
		return err
	}
	defer closeHandler()
	addr := env("LISTEN", "127.0.0.1:3000")
	fmt.Println("Numantia listening on", addr)
	server := http.Server{Addr: addr, Handler: service, ReadTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, ReadHeaderTimeout: 5 * time.Second}
	return server.ListenAndServe()
}

// Keep these decisions outside the bounded dashboard history. Persist before
// delivery so a timeout or process restart cannot permit a duplicate approval.
func (a *App) recordDecision(rep *Report, approve bool) (bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	key := rep.key()
	next := a.state
	flag := false
	for _, f := range rep.Findings {
		if f.Status == "flag" {
			flag = true
		}
	}
	if next.Blocked[key] {
		if !flag {
			rep.Findings = append(rep.Findings, Finding{"prior-flag", "Earlier guardrail", "system", "flag", "A prior review flagged this commit. Submit a new commit or request human review.", 1})
		}
		return false, nil
	}
	if flag {
		next.Blocked = maps.Clone(next.Blocked)
		next.Blocked[key] = true
		return false, a.save(next)
	}
	if !approve || next.Reserved[key] {
		return false, nil
	}
	next.Reserved = maps.Clone(next.Reserved)
	next.Reserved[key] = true
	return true, a.save(next)
}
