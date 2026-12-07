package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"time"
)

type seedTheatre struct {
	name, city string
	rows       []int // seats per row, row A first
}

func uniformRows(rows, perRow int) []int {
	r := make([]int, rows)
	for i := range r {
		r[i] = perRow
	}
	return r
}

var seedTheatres = []seedTheatre{
	{"Galaxy Cinemas", "Kochi", uniformRows(10, 10)}, // rows A-J, 10 seats each
	{"Regal Mini", "Kochi", uniformRows(6, 8)},       // rows A-F, 8 seats each
	{"Orion Premiere", "Bengaluru", []int{6, 8, 8, 10, 10, 12, 12}},
}

var seedMovies = []string{"The Last Monsoon", "Orbit Nine", "Kumbalangi Nights Revisited", "Midnight at the Observatory"}
var seedSlots = []struct{ h, m, dur int }{{10, 0, 130}, {14, 0, 140}, {18, 30, 150}, {21, 45, 120}}

// Seed creates theatres and seats once, and tops up shows for the next few days
// on every start so a fresh checkout always has bookable shows. Idempotent.
func Seed(ctx context.Context, db *sql.DB, tz string) error {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return fmt.Errorf("SEED_TIMEZONE %q: %w", tz, err)
	}
	for _, t := range seedTheatres {
		var id int
		err := db.QueryRowContext(ctx, `
			INSERT INTO theatres (name, city) VALUES ($1,$2)
			ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name RETURNING id`, t.name, t.city).Scan(&id)
		if err != nil {
			return err
		}
		for i, n := range t.rows {
			row := string(rune('A' + i))
			for s := 1; s <= n; s++ {
				if _, err := db.ExecContext(ctx, `
					INSERT INTO seats (theatre_id, row_label, seat_number) VALUES ($1,$2,$3)
					ON CONFLICT (theatre_id, row_label, seat_number) DO NOTHING`, id, row, s); err != nil {
					return err
				}
			}
		}
		now := time.Now().In(loc)
		for d := 0; d < 5; d++ {
			day := now.AddDate(0, 0, d)
			for i, sl := range seedSlots {
				start := time.Date(day.Year(), day.Month(), day.Day(), sl.h, sl.m, 0, 0, loc)
				if !start.After(now) {
					continue
				}
				movie := seedMovies[(id+d+i)%len(seedMovies)]
				// ON CONFLICT DO NOTHING (no target) also swallows exclusion-constraint overlaps.
				if _, err := db.ExecContext(ctx, `
					INSERT INTO shows (theatre_id, movie_name, starts_at, duration_minutes, ends_at)
					VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`,
					id, movie, start, sl.dur, start.Add(time.Duration(sl.dur)*time.Minute)); err != nil {
					return err
				}
			}
		}
	}
	log.Printf("seed data ready (%d theatres)", len(seedTheatres))
	return nil
}
