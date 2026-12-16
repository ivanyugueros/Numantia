package main

import (
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPostgresRestartQueueAndCompliance(t *testing.T) {
	dsn := os.Getenv("NUMANTIA_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set NUMANTIA_TEST_DATABASE_URL to use a disposable PostgreSQL instance")
	}
	repo := "test/r" + strings.ToLower(rand.Text()[:12])
	t.Setenv("DATABASE_URL", dsn)
	t.Setenv("REPOSITORY", repo)
	t.Setenv("INSTALLATION_FILE", "")
	t.Setenv("POLICY_MODE", "local")
	t.Setenv("ADMIN_TOKEN", strings.Repeat("a", 32))
	t.Setenv("RUN_TOKEN", strings.Repeat("b", 32))
	t.Setenv("GITHUB_WEBHOOK_SECRET", strings.Repeat("c", 32))
	t.Setenv("STATE_FILE", filepath.Join(t.TempDir(), "state.json"))
	one, err := newFleet()
	if err != nil {
		t.Fatal(err)
	}
	two, err := newFleet()
	if err != nil {
		t.Fatal(err)
	}
	a, b := one.apps[0], two.apps[0]
	if a.pg == nil || b.pg == nil {
		t.Fatal("PostgreSQL was not configured")
	}
	t.Cleanup(func() {
		_, _ = a.pg.db.Exec("DELETE FROM numantia_events WHERE repo=$1", repo)
		_, _ = a.pg.db.Exec("DELETE FROM numantia_state WHERE repo=$1", repo)
		a.pg.db.Exec("DELETE FROM numantia_initialized WHERE repo=$1", repo)
		a.pg.db.Close()
		b.pg.db.Close()
	})
	c := a.state.History[0]
	c.Revision++
	c.Rule = "42"
	if w := apiTest(one, "ADMIN_TOKEN", repo, "checks", c); w.Code != 200 {
		t.Fatalf("save failed %d %s", w.Code, w.Body.String())
	}
	w := apiTest(two, "ADMIN_TOKEN", repo, "compliance", nil)
	if w.Code != 200 {
		t.Fatalf("compliance %d %s", w.Code, w.Body.String())
	}
	var report struct {
		Repositories map[string]struct{ Policy Policy }
	}
	if err = json.Unmarshal(w.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if got := report.Repositories[repo].Policy.Checks[0]; got != c {
		t.Fatalf("compliance returned stale check %+v", got)
	}
	event := delivery{Number: 9, SHA: strings.Repeat("a", 40), ID: strings.Repeat("d", 64)}
	if err = a.inbox.enqueue(event); err != nil {
		t.Fatal(err)
	}
	if _, err = a.pg.db.Exec("UPDATE numantia_events SET status='processing' WHERE repo=$1 AND id=$2", repo, event.ID); err != nil {
		t.Fatal(err)
	}
	b.drainPostgres()
	if err = b.inbox.enqueue(event); err != nil {
		t.Fatal(err)
	}
	b.drainPostgres()
	var count int
	var status string
	if err = a.pg.db.QueryRow("SELECT count(*),max(status) FROM numantia_events WHERE repo=$1 AND id=$2", repo, event.ID).Scan(&count, &status); err != nil {
		t.Fatal(err)
	}
	if count != 1 || status != "uncertain" {
		t.Fatalf("restart replayed or lost delivery: count=%d status=%s", count, status)
	}
}

func TestPostgresRejectsDeletedAndInvalidState(t *testing.T) {
	dsn := os.Getenv("NUMANTIA_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set NUMANTIA_TEST_DATABASE_URL")
	}
	t.Setenv("DATABASE_URL", dsn)
	repo := "test/r" + strings.ToLower(rand.Text()[:12])
	a := testApp(t)
	a.Repo = repo
	if err := a.initPostgres(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		a.pg.db.Exec("DELETE FROM numantia_state WHERE repo=$1", repo)
		a.pg.db.Exec("DELETE FROM numantia_initialized WHERE repo=$1", repo)
		a.pg.db.Close()
	})
	if err := a.withPostgresLock(func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	before := digest(a.state)
	if _, err := a.pg.db.Exec("UPDATE numantia_state SET state=$2::jsonb WHERE repo=$1", repo, `{"Repository":"other/repository"}`); err != nil {
		t.Fatal(err)
	}
	if err := a.withPostgresLock(func() error { return nil }); err == nil {
		t.Fatal("accepted wrong repository")
	}
	if digest(a.state) != before {
		t.Fatal("invalid state replaced in-memory state")
	}
	if _, err := a.pg.db.Exec("UPDATE numantia_state SET state=$2::jsonb WHERE repo=$1", repo, `{"Repository":"`+repo+`","History":[{"apiVersion":"v1","id":"invalid","revision":2,"name":"bad","kind":"lines","enabled":true,"rule":"1"}]}`); err != nil {
		t.Fatal(err)
	}
	if err := a.withPostgresLock(func() error { return nil }); err == nil {
		t.Fatal("accepted invalid history")
	}
	if digest(a.state) != before {
		t.Fatal("invalid history replaced in-memory state")
	}
	if _, err := a.pg.db.Exec("DELETE FROM numantia_state WHERE repo=$1", repo); err != nil {
		t.Fatal(err)
	}
	if err := a.withPostgresLock(func() error { return nil }); err == nil {
		t.Fatal("reseeded deleted state")
	}
	fresh := testApp(t)
	fresh.Repo = repo
	if err := fresh.initPostgres(); err != nil {
		t.Fatal(err)
	}
	defer fresh.pg.db.Close()
	if err := fresh.withPostgresLock(func() error { return nil }); err == nil {
		t.Fatal("fresh instance reseeded deleted state")
	}
	var count int
	if err := a.pg.db.QueryRow("SELECT count(*) FROM numantia_state WHERE repo=$1", repo).Scan(&count); err != nil || count != 0 {
		t.Fatal("deleted row restored", err)
	}
}
