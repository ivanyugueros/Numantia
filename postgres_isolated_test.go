package main

import (
	"crypto/rand"
	"os"
	"strings"
	"sync"
	"testing"
)

// Exercise the store directly without enabling a database on the production server.
func TestIsolatedStore(t *testing.T) {
	dsn := os.Getenv("NUMANTIA_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL required")
	}
	t.Setenv("DATABASE_URL", dsn)
	repo := "fixture/" + strings.ToLower(rand.Text())
	first, second := testApp(t), testApp(t)
	for _, a := range []*App{first, second} {
		a.Repo = repo
		if err := a.initPostgres(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { a.pg.db.Close() })
	}
	t.Cleanup(func() {
		for _, q := range []string{"DELETE FROM numantia_events WHERE repo=$1", "DELETE FROM numantia_state WHERE repo=$1", "DELETE FROM numantia_initialized WHERE repo=$1"} {
			if _, err := first.pg.db.Exec(q, repo); err != nil {
				t.Error(err)
			}
		}
	})
	var wg sync.WaitGroup
	delivered := make(chan bool, 2)
	for _, a := range []*App{first, second} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := a.withPostgresLock(func() error {
				rep := Report{Number: 9, SHA: strings.Repeat("a", 40)}
				ok, err := a.recordDecision(&rep, true)
				delivered <- ok
				return err
			})
			if err != nil {
				t.Error(err)
			}
			q := inbox{pg: a.pg, wake: make(chan struct{}, 1)}
			if err = q.enqueuePostgres(delivery{Number: 9, SHA: strings.Repeat("a", 40), ID: "duplicate"}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	close(delivered)
	count := 0
	for ok := range delivered {
		if ok {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected one approval reservation, got %d", count)
	}
	var n int
	if err := first.pg.db.QueryRow("SELECT count(*) FROM numantia_events WHERE repo=$1", repo).Scan(&n); err != nil || n != 1 {
		t.Fatalf("events %d, err %v", n, err)
	}

	if _, err := first.pg.db.Exec("UPDATE numantia_events SET status='processing' WHERE repo=$1", repo); err != nil {
		t.Fatal(err)
	}
	q := inbox{pg: first.pg, wake: make(chan struct{}, 1)}
	for _, id := range []string{"queued1", "queued2"} {
		if err := q.enqueuePostgres(delivery{Number: 9, SHA: strings.Repeat("a", 40), ID: id}); err != nil {
			t.Fatal(err)
		}
	}
	// No GitHub token is configured. Both new events should fail locally in one drain.
	first.drainPostgres()
	var uncertain, failed int
	err := first.pg.db.QueryRow("SELECT count(*) FILTER(WHERE status='uncertain'),count(*) FILTER(WHERE status='failed') FROM numantia_events WHERE repo=$1", repo).Scan(&uncertain, &failed)
	if err != nil || uncertain != 1 || failed != 2 {
		t.Fatalf("queue reconciliation %d, failures %d, error %v", uncertain, failed, err)
	}
}
