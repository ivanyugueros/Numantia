package main

import (
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

//go:embed integrations/github.yml
var workflow string

type firstRun struct {
	Repo     string `json:"repo"`
	Branch   string `json:"branch"`
	RunToken string `json:"runToken"`
}

func newService() (http.Handler, error) {
	if os.Getenv("REPOSITORY") != "" || os.Getenv("INSTALLATION_FILE") != "" {
		return startFleet(nil)
	}
	admin := os.Getenv("ADMIN_TOKEN")
	if len(admin) < 24 {
		return nil, errors.New("set ADMIN_TOKEN with at least 24 characters")
	}
	state := env("STATE_FILE", "data/state.json")
	file := state + ".setup"
	data, err := os.ReadFile(file)
	if err == nil {
		var cfg firstRun
		if err = strict(data, &cfg); err != nil {
			return nil, err
		}
		return startFleet(&cfg)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if _, err = os.Stat(state); !errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("existing state requires explicit repository configuration")
	}
	app, err := loadCredential()
	if err != nil {
		return nil, err
	}
	install := ""
	if app != nil {
		install = app.installURL
	}
	var flow *manifestFlow
	if app == nil && install == "" {
		flow, err = newManifestFlow()
		if err != nil {
			return nil, err
		}
	}
	static := (&App{}).handler()
	var mu sync.Mutex
	var live http.Handler
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if live != nil {
			h := live
			mu.Unlock()
			h.ServeHTTP(w, r)
			return
		}
		if flow != nil && install == "" && r.Method == "GET" && r.URL.Path == "/github/app/callback" {
			defer mu.Unlock()
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Referrer-Policy", "no-referrer")
			cred, err := flow.finish(r)
			if err != nil {
				http.Error(w, "Registration failed or expired. Restart registration from the console.", 400)
				return
			}
			install = cred.installURL
			http.Redirect(w, r, install, http.StatusSeeOther)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			mu.Unlock()
			static.ServeHTTP(w, r)
			return
		}
		defer mu.Unlock()
		w.Header().Set("Cache-Control", "no-store")
		if !authorized(r, admin) {
			http.Error(w, "Unauthorized", 401)
			return
		}
		if flow != nil && install == "" && r.Method == "POST" && r.URL.Path == "/api/v1/setup/manifest" {
			flow.begin(w, r)
			return
		}
		if r.Method == "GET" && r.URL.Path == "/api/v1/state" {
			send(w, map[string]any{"setup": true, "registration": flow != nil && install == "", "installURL": install, "github": os.Getenv("GITHUB_TOKEN") != ""})
			return
		}
		if r.Method != "POST" || r.URL.Path != "/api/v1/setup" {
			http.NotFound(w, r)
			return
		}
		var input struct{ Repo, Branch string }
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		d.DisallowUnknownFields()
		if d.Decode(&input) != nil || !repositoryName.MatchString(input.Repo) || len(input.Branch) > 255 || input.Branch == "" || strings.ContainsAny(input.Branch, " \r\n\t") {
			http.Error(w, "Enter owner/repository and a branch name", 400)
			return
		}
		cfg := firstRun{input.Repo, input.Branch, rand.Text()}
		f, err := configuredFleet(&cfg)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if err = savePrivate(file, cfg); err != nil {
			http.Error(w, "Could not save setup to the data volume", 500)
			return
		}
		live = f.start()
		send(w, map[string]any{"runToken": cfg.RunToken, "workflow": workflow, "installURL": install, "webhook": f.apps[0].inbox != nil})
	}), nil
}

func startFleet(cfg *firstRun) (http.Handler, error) {
	f, err := configuredFleet(cfg)
	if err != nil {
		return nil, err
	}
	return f.start(), nil
}
func (f *Fleet) start() http.Handler {
	for _, a := range f.apps {
		if a.inbox != nil {
			go a.consume()
		}
		if a.git != nil {
			go a.refreshGit()
		}
	}
	return f.handler()
}

func savePrivate(file string, cfg any) error {
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".setup-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = errors.Join(json.NewEncoder(f).Encode(cfg), f.Close()); err != nil {
		return err
	}
	return os.Link(f.Name(), file)
}
