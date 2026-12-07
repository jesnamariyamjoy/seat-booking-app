package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Integration tests: need a real PostgreSQL.
//   TEST_DATABASE_URL=postgres://cinema:cinema@localhost:5432/cinema_test?sslmode=disable go test ./...
// With docker compose running:  docker compose exec backend sh -c 'go test ./...' is not
// possible (runtime image has no toolchain); use the golang image instead, see README.

func testStore(t *testing.T, hold time.Duration) (*Store, *sql.DB, int, int) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	db, err := connect(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	var theatre, show int
	db.QueryRow(`INSERT INTO theatres (name) VALUES ('T') RETURNING id`).Scan(&theatre)
	for _, r := range []string{"A", "B", "C"} {
		for n := 1; n <= 10; n++ {
			db.Exec(`INSERT INTO seats (theatre_id,row_label,seat_number) VALUES ($1,$2,$3)`, theatre, r, n)
		}
	}
	start := time.Now().Add(48 * time.Hour)
	db.QueryRow(`INSERT INTO shows (theatre_id,movie_name,starts_at,duration_minutes,ends_at) VALUES ($1,'M',$2,120,$3) RETURNING id`,
		theatre, start, start.Add(2*time.Hour)).Scan(&show)
	return NewStore(db, hold), db, theatre, show
}

func code(err error) string {
	if ae, ok := asAPIError(err); ok {
		return ae.Code
	}
	if err != nil {
		return "other: " + err.Error()
	}
	return ""
}

func TestConcurrentSameSeatExactlyOneWinner(t *testing.T) {
	s, _, _, show := testStore(t, 5*time.Minute)
	var ok, conflict, other int32
	var wg sync.WaitGroup
	for i := 0; i < 60; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := s.CreateBooking(context.Background(), show, fmt.Sprintf("User %d", i), "9876543210", []string{"A1"}, false)
			switch code(err) {
			case "":
				atomic.AddInt32(&ok, 1)
			case "seats_unavailable":
				atomic.AddInt32(&conflict, 1)
			default:
				atomic.AddInt32(&other, 1)
				t.Errorf("unexpected: %v", err)
			}
		}(i)
	}
	wg.Wait()
	if ok != 1 || conflict != 59 || other != 0 {
		t.Fatalf("want 1 winner/59 conflicts, got ok=%d conflict=%d other=%d", ok, conflict, other)
	}
}

func TestConcurrentOverlappingMultiSeatNoDeadlockNoDoubleBooking(t *testing.T) {
	s, db, _, show := testStore(t, 5*time.Minute)
	sets := [][]string{{"A1", "A2", "A3"}, {"A3", "A2", "A4"}, {"A4", "A5", "A1"}, {"B1", "A1"}, {"A5", "A6", "A2"}}
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := s.CreateBooking(context.Background(), show, "U", "9876543210", sets[i%len(sets)], i%2 == 0)
			if c := code(err); c != "" && c != "seats_unavailable" {
				t.Errorf("unexpected error: %s", c)
			}
		}(i)
	}
	wg.Wait()
	var dupes int
	db.QueryRow(`SELECT COUNT(*) FROM (SELECT seat_id FROM booking_seats WHERE released_at IS NULL GROUP BY show_id, seat_id HAVING COUNT(*) > 1) x`).Scan(&dupes)
	if dupes != 0 {
		t.Fatalf("%d seats double-booked", dupes)
	}
	// All-or-nothing: a failed booking must leave no seats behind.
	var orphans int
	db.QueryRow(`SELECT COUNT(*) FROM bookings b WHERE NOT EXISTS (SELECT 1 FROM booking_seats WHERE booking_id=b.id)`).Scan(&orphans)
	if orphans != 0 {
		t.Fatalf("%d bookings without seats", orphans)
	}
}

func TestPartialConflictBooksNothing(t *testing.T) {
	s, _, _, show := testStore(t, 5*time.Minute)
	ctx := context.Background()
	if _, err := s.CreateBooking(ctx, show, "A", "9876543210", []string{"B2"}, false); err != nil {
		t.Fatal(err)
	}
	_, err := s.CreateBooking(ctx, show, "B", "9123456789", []string{"B1", "B2", "B3"}, false)
	ae, _ := asAPIError(err)
	if ae == nil || ae.Code != "seats_unavailable" || len(ae.Seats) != 1 || ae.Seats[0] != "B2" {
		t.Fatalf("want seats_unavailable [B2], got %v", err)
	}
	m, _ := s.GetSeatMap(ctx, show)
	if m.Available != 29 {
		t.Fatalf("B1/B3 must stay free; available=%d", m.Available)
	}
}

func TestValidationEdgeCases(t *testing.T) {
	s, _, _, show := testStore(t, 5*time.Minute)
	ctx := context.Background()
	cases := []struct {
		name  string
		show  int
		who   string
		phone string
		seats []string
		want  string
	}{
		{"no seats", show, "A", "9876543210", nil, "validation_error"},
		{"duplicate seat", show, "A", "9876543210", []string{"A1", "a1"}, "validation_error"},
		{"unknown seat", show, "A", "9876543210", []string{"Z99"}, "validation_error"},
		{"too many", show, "A", "9876543210", []string{"A1", "A2", "A3", "A4", "A5", "A6", "A7", "A8", "A9", "A10", "B1"}, "validation_error"},
		{"bad phone", show, "A", "12ab", []string{"A1"}, "validation_error"},
		{"blank name", show, "  ", "9876543210", []string{"A1"}, "validation_error"},
		{"missing show", 9999, "A", "9876543210", []string{"A1"}, "show_not_found"},
	}
	for _, c := range cases {
		if got := code(func() error { _, e := s.CreateBooking(ctx, c.show, c.who, c.phone, c.seats, false); return e }()); got != c.want {
			t.Errorf("%s: want %s got %s", c.name, c.want, got)
		}
	}
}

func TestCannotBookStartedShow(t *testing.T) {
	s, db, theatre, _ := testStore(t, 5*time.Minute)
	var past int
	db.QueryRow(`INSERT INTO shows (theatre_id,movie_name,starts_at,duration_minutes,ends_at)
		VALUES ($1,'Old', now() - interval '1 hour', 120, now() + interval '1 hour') RETURNING id`, theatre).Scan(&past)
	_, err := s.CreateBooking(context.Background(), past, "A", "9876543210", []string{"A1"}, false)
	if code(err) != "show_started" {
		t.Fatalf("got %v", err)
	}
}

func TestCancelFreesSeatsAndRules(t *testing.T) {
	s, _, _, show := testStore(t, 5*time.Minute)
	ctx := context.Background()
	b, err := s.CreateBooking(ctx, show, "A", "9876543210", []string{"C1", "C2"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if c := code(func() error { _, e := s.CancelBooking(ctx, b.ID, "9000000000"); return e }()); c != "phone_mismatch" {
		t.Fatalf("wrong phone: %s", c)
	}
	if _, err := s.CancelBooking(ctx, b.ID, "+91 98765-43210"); code(err) != "phone_mismatch" {
		// "+91..." is a different normalised string than "9876543210" by design
		t.Fatalf("formats are matched exactly after normalisation: %v", err)
	}
	if got, err := s.CancelBooking(ctx, b.ID, "98765 43210"); err != nil || got.Status != "cancelled" {
		t.Fatalf("cancel failed: %v %v", got, err)
	}
	if c := code(func() error { _, e := s.CancelBooking(ctx, b.ID, "9876543210"); return e }()); c != "already_cancelled" {
		t.Fatalf("double cancel: %s", c)
	}
	if _, err := s.CreateBooking(ctx, show, "B", "9123456789", []string{"C1", "C2"}, false); err != nil {
		t.Fatalf("seats should be bookable again: %v", err)
	}
}

func TestHoldExpiryReleasesSeatsAndConfirmFails(t *testing.T) {
	s, _, _, show := testStore(t, 1*time.Second)
	ctx := context.Background()
	b, err := s.CreateBooking(ctx, show, "A", "9876543210", []string{"A1"}, true)
	if err != nil || b.Status != "held" {
		t.Fatalf("hold: %v %v", b, err)
	}
	// While held, others cannot take the seat.
	if _, err := s.CreateBooking(ctx, show, "B", "9123456789", []string{"A1"}, false); code(err) != "seats_unavailable" {
		t.Fatalf("held seat must be unavailable: %v", err)
	}
	time.Sleep(1500 * time.Millisecond)
	// Without the janitor having run, the seat already shows as free...
	m, _ := s.GetSeatMap(ctx, show)
	if m.Available != 30 {
		t.Fatalf("expired hold should read as free, available=%d", m.Available)
	}
	// ...the late confirm is rejected...
	if c := code(func() error { _, e := s.ConfirmBooking(ctx, b.ID, "9876543210"); return e }()); c != "hold_expired" {
		t.Fatalf("late confirm: %s", c)
	}
	// ...and someone else can now book it.
	if _, err := s.CreateBooking(ctx, show, "B", "9123456789", []string{"A1"}, false); err != nil {
		t.Fatalf("seat should be free after expiry: %v", err)
	}
}

func TestHoldThenConfirm(t *testing.T) {
	s, _, _, show := testStore(t, 5*time.Minute)
	ctx := context.Background()
	b, _ := s.CreateBooking(ctx, show, "A", "9876543210", []string{"A1", "A2"}, true)
	got, err := s.ConfirmBooking(ctx, b.ID, "9876543210")
	if err != nil || got.Status != "confirmed" || got.HoldSeconds != nil {
		t.Fatalf("confirm: %+v %v", got, err)
	}
	if _, err := s.ConfirmBooking(ctx, b.ID, "9876543210"); !errors.Is(err, ErrAlreadyConfirm) {
		t.Fatalf("double confirm: %v", err)
	}
}

func TestConcurrentConfirmAndExpirySafe(t *testing.T) {
	s, db, _, show := testStore(t, 1*time.Second)
	ctx := context.Background()
	b, _ := s.CreateBooking(ctx, show, "A", "9876543210", []string{"A1"}, true)
	time.Sleep(900 * time.Millisecond) // race the expiry boundary
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(2)
		go func() { defer wg.Done(); s.ConfirmBooking(ctx, b.ID, "9876543210") }()
		go func() { defer wg.Done(); s.ReleaseExpired(ctx) }()
	}
	wg.Wait()
	var status string
	var active int
	db.QueryRow(`SELECT status FROM bookings WHERE id=$1`, b.ID).Scan(&status)
	db.QueryRow(`SELECT COUNT(*) FROM booking_seats WHERE booking_id=$1 AND released_at IS NULL`, b.ID).Scan(&active)
	if (status == "confirmed") != (active == 1) {
		t.Fatalf("inconsistent: status=%s activeSeats=%d", status, active)
	}
}

func TestShowOverlapRejected(t *testing.T) {
	s, _, theatre, _ := testStore(t, 5*time.Minute)
	ctx := context.Background()
	start := time.Now().Add(48*time.Hour + 90*time.Minute) // inside the existing show
	if c := code(func() error { _, e := s.CreateShow(ctx, theatre, "Clash", start, 120); return e }()); c != "show_overlap" {
		t.Fatalf("overlap: %s", c)
	}
	if c := code(func() error { _, e := s.CreateShow(ctx, theatre, "Past", time.Now().Add(-time.Hour), 120); return e }()); c != "validation_error" {
		t.Fatalf("past: %s", c)
	}
	if c := code(func() error { _, e := s.CreateShow(ctx, 999, "X", time.Now().Add(100*time.Hour), 120); return e }()); c != "theatre_not_found" {
		t.Fatalf("theatre: %s", c)
	}
	if _, err := s.CreateShow(ctx, theatre, "Fine", time.Now().Add(72*time.Hour), 120); err != nil {
		t.Fatal(err)
	}
}
