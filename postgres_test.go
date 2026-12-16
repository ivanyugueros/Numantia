package main

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestPostgresConcurrentRepositories(t *testing.T) {
	dsn := os.Getenv("NUMANTIA_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set NUMANTIA_TEST_DATABASE_URL for PostgreSQL integration tests")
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
		t.Fatal("fleet did not initialize PostgreSQL")
	}
	t.Cleanup(func() {
		a.pg.db.Exec("DELETE FROM numantia_events WHERE repo=$1", repo)
		a.pg.db.Exec("DELETE FROM numantia_state WHERE repo=$1", repo)
		a.pg.db.Exec("DELETE FROM numantia_initialized WHERE repo=$1", repo)
		a.pg.db.Close()
		b.pg.db.Close()
	})
	check := a.state.History[0]
	check.Revision++
	check.Rule = "42"
	codes := make(chan int, 2)
	var wg sync.WaitGroup
	for _, f := range []*Fleet{one, two} {
		wg.Add(1)
		go func(f *Fleet) { defer wg.Done(); codes <- apiTest(f, "ADMIN_TOKEN", repo, "checks", check).Code }(f)
	}
	wg.Wait()
	close(codes)
	counts := map[int]int{}
	for code := range codes {
		counts[code]++
	}
	if counts[200] != 1 || counts[409] != 1 {
		t.Fatalf("expected one successful concurrent revision and one conflict, got %v", counts)
	}
	approvals := make(chan bool, 2)
	errs := make(chan error, 2)
	for _, app := range []*App{a, b} {
		wg.Add(1)
		go func(app *App) {
			defer wg.Done()
			app.busy.Lock()
			defer app.busy.Unlock()
			err := app.withPostgresLock(func() error {
				rep := Report{Number: 9, SHA: strings.Repeat("a", 40)}
				ok, err := app.recordDecision(&rep, true)
				approvals <- ok
				return err
			})
			errs <- err
		}(app)
	}
	wg.Wait()
	close(approvals)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	approved := 0
	for ok := range approvals {
		if ok {
			approved++
		}
	}
	if approved != 1 {
		t.Fatalf("approval reservations = %d, want 1", approved)
	}
	event := delivery{Number: 5, SHA: strings.Repeat("a", 40), ID: strings.Repeat("d", 64)}
	for _, app := range []*App{a, b} {
		wg.Add(1)
		go func(app *App) {
			defer wg.Done()
			if err := app.inbox.enqueue(event); err != nil {
				t.Error(err)
			}
		}(app)
	}
	wg.Wait()
	var count int
	if err := a.pg.db.QueryRow("SELECT count(*) FROM numantia_events WHERE repo=$1 AND id=$2", repo, event.ID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("duplicate webhook count %d, error %v", count, err)
	}
}
