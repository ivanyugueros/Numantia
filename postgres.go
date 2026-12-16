package main

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

type pgStore struct {
	db          *sql.DB
	conn        *sql.Conn
	repo        string
	initialized bool
}

func (a *App) initPostgres() error {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return nil
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err = db.PingContext(ctx); err != nil {
		db.Close()
		return err
	}
	_, err = db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS numantia_state (repo text PRIMARY KEY, state jsonb NOT NULL);
 CREATE TABLE IF NOT EXISTS numantia_initialized (repo text PRIMARY KEY);
 CREATE TABLE IF NOT EXISTS numantia_events (repo text NOT NULL, id text NOT NULL, number integer NOT NULL, sha text NOT NULL, status text NOT NULL DEFAULT 'pending', created timestamptz NOT NULL DEFAULT now(), PRIMARY KEY(repo,id));`)
	if err != nil {
		db.Close()
		return err
	}
	a.pg = &pgStore{db: db, repo: a.Repo}
	return nil
}
func (a *App) withPostgresLock(fn func() error) error {
	if a.pg == nil {
		return fn()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := a.pg.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err = conn.ExecContext(ctx, "SELECT pg_advisory_lock(hashtextextended($1, 0))", a.Repo); err != nil {
		return err
	}
	defer func() {
		unlockCtx, unlockCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer unlockCancel()
		if _, unlockErr := conn.ExecContext(unlockCtx, "SELECT pg_advisory_unlock(hashtextextended($1, 0))", a.Repo); unlockErr != nil {
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		}
	}()
	a.pg.conn = conn
	defer func() { a.pg.conn = nil }()
	var data []byte
	err = conn.QueryRowContext(ctx, "SELECT state FROM numantia_state WHERE repo=$1", a.Repo).Scan(&data)
	if err == nil {
		var state State
		if err = json.Unmarshal(data, &state); err != nil {
			return err
		}
		if state.Repository != "" && state.Repository != a.Repo {
			return errors.New("state belongs to another repository")
		}
		a.mu.Lock()
		previous := a.state
		a.state = state
		err = a.validateState()
		if err != nil {
			a.state = previous
		}
		a.mu.Unlock()
		if err != nil {
			return err
		}
		if _, err = conn.ExecContext(ctx, "INSERT INTO numantia_initialized(repo) VALUES($1) ON CONFLICT DO NOTHING", a.Repo); err != nil {
			return err
		}
		a.pg.initialized = true
	} else if errors.Is(err, sql.ErrNoRows) {
		var initialized bool
		if err = conn.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM numantia_initialized WHERE repo=$1)", a.Repo).Scan(&initialized); err != nil {
			return err
		}
		if a.pg.initialized || initialized {
			return errors.New("Postgres state row disappeared; restore from backup")
		}
		a.mu.Lock()
		err = a.loadDisk()
		if err == nil && a.state.Repository != "" && a.state.Repository != a.Repo {
			err = errors.New("state belongs to another repository")
		}
		if err == nil {
			err = a.validateState()
		}
		if err == nil {
			a.state.Repository = a.Repo
			var raw []byte
			raw, err = json.Marshal(a.state)
			if err == nil {
				var tx *sql.Tx
				tx, err = conn.BeginTx(ctx, nil)
				if err == nil {
					_, err = tx.ExecContext(ctx, "INSERT INTO numantia_initialized(repo) VALUES($1)", a.Repo)
					if err == nil {
						_, err = tx.ExecContext(ctx, "INSERT INTO numantia_state(repo,state) VALUES($1,$2::jsonb)", a.Repo, string(raw))
					}
					if err == nil {
						err = tx.Commit()
					} else {
						_ = tx.Rollback()
					}
				}
			}
		}
		a.mu.Unlock()
		if err != nil {
			return err
		}
		a.pg.initialized = true
	} else {
		return err
	}
	return fn()
}
func (a *App) postgresSave(data []byte) error {
	if a.pg.conn == nil {
		return errors.New("Postgres write requires repository lock")
	}
	_, err := a.pg.conn.ExecContext(context.Background(), "INSERT INTO numantia_state(repo,state) VALUES($1,$2::jsonb) ON CONFLICT(repo) DO UPDATE SET state=excluded.state", a.Repo, string(data))
	return err
}
func (q *inbox) enqueuePostgres(d delivery) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tx, err := q.pg.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Separate queue lock from repository lock so arrivals do not wait on reviews.
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 1))", q.pg.repo); err != nil {
		return err
	}
	var exists bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM numantia_events WHERE repo=$1 AND id=$2)", q.pg.repo, d.ID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		var count int
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM numantia_events WHERE repo=$1 AND status IN ('pending','processing')", q.pg.repo).Scan(&count); err != nil {
			return err
		}
		if count >= 100 {
			return errors.New("queue full")
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO numantia_events(repo,id,number,sha) VALUES($1,$2,$3,$4)", q.pg.repo, d.ID, d.Number, d.SHA); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	select {
	case q.wake <- struct{}{}:
	default:
	}
	return nil
}
func (a *App) drainPostgres() {
	for a.consumeOnePostgres() {
	}
}
func (a *App) consumeOnePostgres() bool {
	consumed := false
	a.busy.Lock()
	defer a.busy.Unlock()
	err := a.withPostgresLock(func() error {
		// Exclusive ownership makes a prior processing record an interrupted attempt.
		// Require reconciliation instead of blindly resending an external review.
		result, err := a.pg.conn.ExecContext(context.Background(), "UPDATE numantia_events SET status='uncertain' WHERE repo=$1 AND status='processing'", a.Repo)
		if err != nil {
			return err
		}
		if count, _ := result.RowsAffected(); count > 0 {
			a.mu.Lock()
			next := a.state
			next.log("webhook", "uncertain", fmt.Sprintf("%d interrupted deliveries. Inspect GitHub before retrying.", count))
			err = a.save(next)
			a.mu.Unlock()
			if err != nil {
				return err
			}
		}
		var d delivery
		err = a.pg.conn.QueryRowContext(context.Background(), "SELECT id,number,sha FROM numantia_events WHERE repo=$1 AND status='pending' ORDER BY created LIMIT 1", a.Repo).Scan(&d.ID, &d.Number, &d.SHA)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		// Mark before external writes, so a crashed worker cannot replay an uncertain review.
		if _, err = a.pg.conn.ExecContext(context.Background(), "UPDATE numantia_events SET status='processing' WHERE repo=$1 AND id=$2", a.Repo, d.ID); err != nil {
			return err
		}
		consumed = true
		_, reviewErr := a.runReview(d.Number, d.SHA)
		status := "done"
		if reviewErr != nil {
			status = "failed"
			a.mu.Lock()
			next := a.state
			next.log("webhook", "error", fmt.Sprintf("PR #%d %s: %v", d.Number, d.SHA, reviewErr))
			err = a.save(next)
			a.mu.Unlock()
			if err != nil {
				return err
			}
		}
		_, err = a.pg.conn.ExecContext(context.Background(), "UPDATE numantia_events SET status=$3 WHERE repo=$1 AND id=$2", a.Repo, d.ID, status)
		return err
	})
	if err != nil {
		fmt.Println("Postgres webhook processing failed:", err)
	}
	return consumed && err == nil
}
