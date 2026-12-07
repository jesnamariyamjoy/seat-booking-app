package main

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"syscall"
	"time"

	_ "github.com/lib/pq"
	_ "time/tzdata"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func connect(url string) (*sql.DB, error) {
	db, err := sql.Open("postgres", url)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(25)
	// The database container may still be starting even with a healthcheck: retry.
	var lastErr error
	for i := 1; i <= 30; i++ {
		if lastErr = db.Ping(); lastErr == nil {
			return db, nil
		}
		log.Printf("waiting for database (attempt %d/30): %v", i, lastErr)
		time.Sleep(2 * time.Second)
	}
	return nil, fmt.Errorf("database not reachable: %w", lastErr)
}

// Migrate applies embedded *.sql files in order, once each, under an advisory lock.
func Migrate(ctx context.Context, db *sql.DB) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock(727274)`); err != nil {
		return err
	}
	defer conn.ExecContext(context.Background(), `SELECT pg_advisory_unlock(727274)`)
	if _, err := conn.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (name TEXT PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL DEFAULT now())`); err != nil {
		return err
	}
	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		return err
	}
	names := []string{}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	for _, n := range names {
		var done bool
		if err := conn.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE name=$1)`, n).Scan(&done); err != nil {
			return err
		}
		if done {
			continue
		}
		sqlText, _ := migrationFS.ReadFile("migrations/" + n)
		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, string(sqlText)); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %s: %w", n, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (name) VALUES ($1)`, n); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		log.Printf("applied migration %s", n)
	}
	return nil
}

func main() {
	log.SetFlags(log.LstdFlags | log.Lmsgprefix)
	dbURL := env("DATABASE_URL", "postgres://cinema:cinema@localhost:5432/cinema?sslmode=disable")
	port := env("PORT", "8080")
	holdMin, _ := strconv.ParseFloat(env("HOLD_MINUTES", "5"), 64)
	if holdMin <= 0 {
		holdMin = 5
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	db, err := connect(dbURL)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	if err := Migrate(ctx, db); err != nil {
		log.Fatal(err)
	}
	if env("SEED", "true") == "true" {
		if err := Seed(ctx, db, env("SEED_TIMEZONE", "Asia/Kolkata")); err != nil {
			log.Fatal(err)
		}
	}

	store := NewStore(db, time.Duration(holdMin*float64(time.Minute)))

	// Janitor: release expired holds in the background. Correctness does not depend on it
	// (reads and writes treat expired holds as free); it just keeps the table tidy.
	go func() {
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if n, err := store.ReleaseExpired(ctx); err != nil {
					log.Printf("janitor: %v", err)
				} else if n > 0 {
					log.Printf("janitor: released %d seat(s) from expired holds", n)
				}
			}
		}
	}()

	srv := &http.Server{Addr: ":" + port, Handler: (&API{store: store}).Routes(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(shutdown)
	}()
	log.Printf("API listening on :%s (seat hold: %v)", port, store.holdFor)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
