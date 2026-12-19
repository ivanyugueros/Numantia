package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type delivery struct {
	Number int
	SHA    string
	ID     string
}
type inbox struct {
	pg     *pgStore
	mu     sync.Mutex
	secret string
	dir    string
	wake   chan struct{}
}

func (a *App) configureInbox() error {
	secret := os.Getenv("GITHUB_WEBHOOK_SECRET")
	if a.appAuth != nil && a.appAuth.hook != "" {
		secret = a.appAuth.hook
	}
	if secret == "" {
		return nil
	}
	if len(secret) < 24 || secret == a.admin || secret == a.trigger || secret == a.Token || secret == a.syncToken {
		return errors.New("use a separate GITHUB_WEBHOOK_SECRET of at least 24 characters")
	}
	a.inbox = &inbox{secret: secret, dir: a.file + ".events", wake: make(chan struct{}, 1), pg: a.pg}
	if a.pg != nil {
		return nil
	}
	return os.MkdirAll(a.inbox.dir, 0700)
}

func (f *Fleet) webhook(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "POST required", 405)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
	if err != nil {
		http.Error(w, "Payload too large", 413)
		return
	}
	var event struct {
		Action     string
		Number     int
		Repository struct {
			FullName string `json:"full_name"`
		}
		Pull Pull `json:"pull_request"`
	}
	if json.Unmarshal(raw, &event) != nil {
		http.Error(w, "Invalid payload", 400)
		return
	}
	for _, a := range f.apps {
		q := a.inbox
		if q == nil {
			continue
		}
		mac := hmac.New(sha256.New, []byte(q.secret))
		mac.Write(raw)
		expected := "sha256=" + hex.EncodeToString(mac.Sum(nil))
		if !hmac.Equal([]byte(r.Header.Get("X-Hub-Signature-256")), []byte(expected)) {
			continue
		}
		kind := r.Header.Get("X-GitHub-Event")
		if kind != "pull_request" {
			w.WriteHeader(204)
			return
		}
		if !strings.EqualFold(event.Repository.FullName, a.Repo) {
			continue
		}
		switch event.Action {
		case "opened", "synchronize", "reopened", "ready_for_review":
		default:
			w.WriteHeader(204)
			return
		}
		if event.Number < 1 || !shaPattern.MatchString(event.Pull.Head.SHA) || event.Pull.Base.Repo.FullName != a.Repo {
			http.Error(w, "Invalid pull request", 400)
			return
		}
		d := delivery{event.Number, event.Pull.Head.SHA, fmt.Sprintf("%x", sha256.Sum256(raw))}
		if err := q.enqueue(d); err != nil {
			http.Error(w, "Queue unavailable", 503)
			return
		}
		w.WriteHeader(202)
		return
	}
	http.Error(w, "Invalid signature or unmanaged repository", 403)
}

func (q *inbox) enqueue(d delivery) error {
	if q.pg != nil {
		return q.enqueuePostgres(d)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	files, err := os.ReadDir(q.dir)
	if err != nil {
		return err
	}
	pending := 0
	for _, f := range files {
		if f.Name() == d.ID+".json" || f.Name() == d.ID+".done" {
			return nil
		}
		if strings.HasSuffix(f.Name(), ".json") {
			pending++
		}
	}
	if pending >= 100 {
		return errors.New("queue full")
	}
	file := filepath.Join(q.dir, d.ID+".json")
	data, _ := json.Marshal(d)
	if err = os.WriteFile(file+".tmp", data, 0600); err != nil {
		return err
	}
	if err = os.Rename(file+".tmp", file); err != nil {
		return err
	}
	select {
	case q.wake <- struct{}{}:
	default:
	}
	return nil
}

// One worker per repository. Keep only the identifiers needed to replay a delivery.
func (a *App) consume() {
	q := a.inbox
	for {
		a.drain()
		select {
		case <-q.wake:
		case <-time.After(time.Minute):
		}
	}
}

func (a *App) drain() {
	if a.pg != nil {
		a.drainPostgres()
		return
	}
	q := a.inbox
	files, err := os.ReadDir(q.dir)
	if err == nil {
		for _, f := range files {
			path := filepath.Join(q.dir, f.Name())
			if strings.HasSuffix(path, ".done") {
				if info, e := f.Info(); e == nil && time.Since(info.ModTime()) > 24*time.Hour {
					_ = os.Remove(path)
				}
				continue
			}
			if !strings.HasSuffix(path, ".json") {
				continue
			}
			var d delivery
			b, e := os.ReadFile(path)
			if e != nil || strict(b, &d) != nil || d.Number < 1 || !shaPattern.MatchString(d.SHA) {
				continue
			}
			a.busy.Lock()
			_, e = a.runReview(d.Number, d.SHA)
			if e != nil {
				a.mu.Lock()
				next := a.state
				next.log("webhook", "error", fmt.Sprintf("PR #%d %s: %v", d.Number, d.SHA, e))
				_ = a.save(next)
				a.mu.Unlock()
				fmt.Printf("Webhook review failed for %s #%d: %v\n", a.Repo, d.Number, e)
			}
			a.busy.Unlock()
			q.mu.Lock()
			if e == nil {
				e = os.Rename(path, strings.TrimSuffix(path, ".json")+".done")
			} else {
				e = os.Remove(path)
			}
			q.mu.Unlock()
			if e != nil {
				fmt.Println("Could not finalize webhook delivery")
			}
		}
	}
}

var errNoPolicy = errors.New("Git policy unavailable. Check synchronization in the dashboard.")

func (a *App) runReview(number int, sha string) (Report, error) {
	if a.git != nil {
		if _, err := a.syncGit(); err != nil || a.state.PolicyBlob == "" {
			return Report{}, errNoPolicy
		}
	}
	var rep Report
	var err error
	if os.Getenv("FORGE_PROVIDER") != "" {
		rep, err = a.reviewForge(number, sha)
	} else {
		rep, err = a.reviewPR(number, sha, a.effective(a.state.History), a.risk(), false)
	}
	if err != nil {
		return rep, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	next := a.state
	next.log("runner", "review", rep.key()+" "+rep.Decision+" "+rep.PolicyHash)
	next.Reports = append([]Report{rep}, next.Reports...)
	if len(next.Reports) > 100 {
		next.Reports = next.Reports[:100]
	}
	if a.save(next) != nil {
		return rep, errors.New("Review posted but history save failed")
	}
	return rep, nil
}
