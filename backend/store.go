package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/lib/pq"
)

const maxSeatsPerBooking = 10

type Store struct {
	db      *sql.DB
	holdFor time.Duration
}

func NewStore(db *sql.DB, holdFor time.Duration) *Store { return &Store{db: db, holdFor: holdFor} }

// ---------- models ----------

type Theatre struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	City      string `json:"city"`
	Rows      int    `json:"rows"`
	SeatCount int    `json:"seat_count"`
}

type Show struct {
	ID             int       `json:"id"`
	TheatreID      int       `json:"theatre_id"`
	TheatreName    string    `json:"theatre_name"`
	MovieName      string    `json:"movie_name"`
	StartsAt       time.Time `json:"starts_at"`
	EndsAt         time.Time `json:"ends_at"`
	Duration       int       `json:"duration_minutes"`
	AvailableSeats *int      `json:"available_seats,omitempty"`
	TotalSeats     *int      `json:"total_seats,omitempty"`
}

type Seat struct {
	Label  string `json:"label"`
	Number int    `json:"number"`
	Status string `json:"status"` // available | held | booked
}

type SeatRow struct {
	Label string `json:"label"`
	Seats []Seat `json:"seats"`
}

type SeatMap struct {
	Show        Show      `json:"show"`
	Rows        []SeatRow `json:"rows"`
	Available   int       `json:"available"`
	HoldMinutes int       `json:"hold_minutes"`
}

type Booking struct {
	ID          int64     `json:"id"`
	ShowID      int       `json:"show_id"`
	Name        string    `json:"name"`
	Phone       string    `json:"phone"`
	Status      string    `json:"status"` // held | confirmed | cancelled | expired
	Seats       []string  `json:"seats"`
	Movie       string    `json:"movie_name"`
	Theatre     string    `json:"theatre_name"`
	StartsAt    time.Time `json:"starts_at"`
	CreatedAt   time.Time `json:"created_at"`
	HoldSeconds *int      `json:"hold_seconds_left,omitempty"`
	ShowStarted bool      `json:"show_started"`
}

// ---------- validation helpers ----------

var phoneRe = regexp.MustCompile(`^\+?[0-9]{7,15}$`)

func NormalizePhone(p string) (string, *APIError) {
	var b strings.Builder
	for i, r := range strings.TrimSpace(p) {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+' && i == 0:
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '(' || r == ')' || r == '.':
		default:
			return "", invalid("Phone number may only contain digits, spaces, dashes and a leading +.")
		}
	}
	if !phoneRe.MatchString(b.String()) {
		return "", invalid("Enter a valid phone number (7 to 15 digits).")
	}
	return b.String(), nil
}

func NormalizeName(n string) (string, *APIError) {
	n = strings.Join(strings.Fields(n), " ")
	if n == "" {
		return "", invalid("Name is required.")
	}
	if len([]rune(n)) > 80 {
		return "", invalid("Name must be 80 characters or fewer.")
	}
	return n, nil
}

func normalizeSeats(in []string) ([]string, *APIError) {
	if len(in) == 0 {
		return nil, invalid("Select at least one seat.")
	}
	if len(in) > maxSeatsPerBooking {
		return nil, invalid(fmt.Sprintf("You can book at most %d seats at a time.", maxSeatsPerBooking))
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.ToUpper(strings.TrimSpace(s))
		if s == "" {
			return nil, invalid("Seat labels cannot be empty.")
		}
		if seen[s] {
			return nil, invalid("Seat " + s + " was selected more than once.")
		}
		seen[s] = true
		out = append(out, s)
	}
	sort.Strings(out)
	return out, nil
}

// ---------- read queries ----------

func (s *Store) ListTheatres(ctx context.Context) ([]Theatre, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT t.id, t.name, t.city, COUNT(DISTINCT se.row_label), COUNT(se.id)
		FROM theatres t LEFT JOIN seats se ON se.theatre_id = t.id
		GROUP BY t.id ORDER BY t.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Theatre{}
	for rows.Next() {
		var t Theatre
		if err := rows.Scan(&t.ID, &t.Name, &t.City, &t.Rows, &t.SeatCount); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// occupiedCond: a seat counts as taken unless its hold has expired (even if the
// background janitor has not released it yet).
const occupiedCond = `bs.released_at IS NULL AND NOT (b.status = 'held' AND b.hold_expires_at <= now())`

func (s *Store) ListShows(ctx context.Context, theatreID int) ([]Show, error) {
	var exists bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM theatres WHERE id=$1)`, theatreID).Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrTheatreNotFound
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT sh.id, sh.theatre_id, t.name, sh.movie_name, sh.starts_at, sh.ends_at, sh.duration_minutes,
		       (SELECT COUNT(*) FROM seats WHERE theatre_id = sh.theatre_id) AS total,
		       (SELECT COUNT(*) FROM booking_seats bs JOIN bookings b ON b.id = bs.booking_id
		         WHERE bs.show_id = sh.id AND `+occupiedCond+`) AS taken
		FROM shows sh JOIN theatres t ON t.id = sh.theatre_id
		WHERE sh.theatre_id = $1 AND sh.starts_at > now()
		ORDER BY sh.starts_at`, theatreID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Show{}
	for rows.Next() {
		var sh Show
		var total, taken int
		if err := rows.Scan(&sh.ID, &sh.TheatreID, &sh.TheatreName, &sh.MovieName, &sh.StartsAt, &sh.EndsAt, &sh.Duration, &total, &taken); err != nil {
			return nil, err
		}
		avail := total - taken
		sh.AvailableSeats, sh.TotalSeats = &avail, &total
		out = append(out, sh)
	}
	return out, rows.Err()
}

func (s *Store) GetSeatMap(ctx context.Context, showID int) (*SeatMap, error) {
	m := &SeatMap{HoldMinutes: int(s.holdFor / time.Minute)}
	err := s.db.QueryRowContext(ctx, `
		SELECT sh.id, sh.theatre_id, t.name, sh.movie_name, sh.starts_at, sh.ends_at, sh.duration_minutes
		FROM shows sh JOIN theatres t ON t.id = sh.theatre_id WHERE sh.id = $1`, showID).
		Scan(&m.Show.ID, &m.Show.TheatreID, &m.Show.TheatreName, &m.Show.MovieName, &m.Show.StartsAt, &m.Show.EndsAt, &m.Show.Duration)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrShowNotFound
	} else if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT se.row_label, se.seat_number, se.label,
		       CASE WHEN b.id IS NULL OR NOT (`+occupiedCond+`) THEN 'available'
		            WHEN b.status = 'held' THEN 'held'
		            ELSE 'booked' END
		FROM seats se
		LEFT JOIN booking_seats bs ON bs.seat_id = se.id AND bs.show_id = $1 AND bs.released_at IS NULL
		LEFT JOIN bookings b ON b.id = bs.booking_id
		WHERE se.theatre_id = $2
		ORDER BY se.row_label, se.seat_number`, showID, m.Show.TheatreID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var row, label, status string
		var num int
		if err := rows.Scan(&row, &num, &label, &status); err != nil {
			return nil, err
		}
		if len(m.Rows) == 0 || m.Rows[len(m.Rows)-1].Label != row {
			m.Rows = append(m.Rows, SeatRow{Label: row})
		}
		r := &m.Rows[len(m.Rows)-1]
		r.Seats = append(r.Seats, Seat{Label: label, Number: num, Status: status})
		if status == "available" {
			m.Available++
		}
	}
	return m, rows.Err()
}

const bookingSelect = `
	SELECT b.id, b.show_id, b.customer_name, b.phone,
	       CASE WHEN b.status = 'held' AND b.hold_expires_at <= now() THEN 'expired' ELSE b.status END,
	       COALESCE((SELECT string_agg(se.label, ',' ORDER BY se.row_label, se.seat_number)
	                 FROM booking_seats bs JOIN seats se ON se.id = bs.seat_id WHERE bs.booking_id = b.id), ''),
	       sh.movie_name, t.name, sh.starts_at, b.created_at,
	       CASE WHEN b.status = 'held' AND b.hold_expires_at > now()
	            THEN GREATEST(0, CEIL(EXTRACT(EPOCH FROM (b.hold_expires_at - now()))))::int END,
	       sh.starts_at <= now()
	FROM bookings b JOIN shows sh ON sh.id = b.show_id JOIN theatres t ON t.id = sh.theatre_id `

type rowScanner interface{ Scan(dest ...any) error }

func scanBooking(r rowScanner) (*Booking, error) {
	var b Booking
	var seats string
	var hold sql.NullInt64
	if err := r.Scan(&b.ID, &b.ShowID, &b.Name, &b.Phone, &b.Status, &seats, &b.Movie, &b.Theatre, &b.StartsAt, &b.CreatedAt, &hold, &b.ShowStarted); err != nil {
		return nil, err
	}
	b.Seats = []string{}
	if seats != "" {
		b.Seats = strings.Split(seats, ",")
	}
	if hold.Valid {
		v := int(hold.Int64)
		b.HoldSeconds = &v
	}
	return &b, nil
}

func (s *Store) GetBooking(ctx context.Context, id int64) (*Booking, error) {
	b, err := scanBooking(s.db.QueryRowContext(ctx, bookingSelect+`WHERE b.id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrBookingNotFound
	}
	return b, err
}

func (s *Store) ListBookingsByPhone(ctx context.Context, phone string) ([]Booking, error) {
	rows, err := s.db.QueryContext(ctx, bookingSelect+`WHERE b.phone = $1 ORDER BY sh.starts_at DESC, b.id DESC`, phone)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Booking{}
	for rows.Next() {
		b, err := scanBooking(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *b)
	}
	return out, rows.Err()
}

// ---------- write: admin ----------

func (s *Store) CreateShow(ctx context.Context, theatreID int, movie string, startsAt time.Time, duration int) (*Show, error) {
	movie = strings.Join(strings.Fields(movie), " ")
	if movie == "" || len([]rune(movie)) > 120 {
		return nil, invalid("Movie name is required (max 120 characters).")
	}
	if duration == 0 {
		duration = 150
	}
	if duration < 30 || duration > 300 {
		return nil, invalid("Duration must be between 30 and 300 minutes.")
	}
	if !startsAt.After(time.Now()) {
		return nil, invalid("Show start time must be in the future.")
	}
	endsAt := startsAt.Add(time.Duration(duration) * time.Minute)
	var id int
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO shows (theatre_id, movie_name, starts_at, duration_minutes, ends_at)
		VALUES ($1,$2,$3,$4,$5) RETURNING id`, theatreID, movie, startsAt, duration, endsAt).Scan(&id)
	if err != nil {
		var pe *pq.Error
		if errors.As(err, &pe) {
			switch pe.Code {
			case "23503": // foreign_key_violation
				return nil, ErrTheatreNotFound
			case "23P01": // exclusion_violation: overlapping show
				return nil, s.overlapError(ctx, theatreID, startsAt, endsAt)
			}
		}
		return nil, err
	}
	sh := &Show{ID: id, TheatreID: theatreID, MovieName: movie, StartsAt: startsAt, EndsAt: endsAt, Duration: duration}
	_ = s.db.QueryRowContext(ctx, `SELECT name FROM theatres WHERE id=$1`, theatreID).Scan(&sh.TheatreName)
	return sh, nil
}

func (s *Store) overlapError(ctx context.Context, theatreID int, from, to time.Time) error {
	var movie string
	err := s.db.QueryRowContext(ctx, `
		SELECT movie_name FROM shows
		WHERE theatre_id=$1 AND tstzrange(starts_at, ends_at) && tstzrange($2, $3) LIMIT 1`, theatreID, from, to).Scan(&movie)
	msg := "This theatre has only one screen and another show overlaps that time slot."
	if err == nil {
		msg = fmt.Sprintf("This theatre has only one screen, and \"%s\" already overlaps that time slot. Pick a time after it ends.", movie)
	}
	return newErr(409, "show_overlap", msg)
}

// ---------- write: bookings ----------

// releaseExpired frees seats of holds whose time ran out. showID 0 = all shows.
func releaseExpired(ctx context.Context, q interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, showID int) (int64, error) {
	res, err := q.ExecContext(ctx, `
		WITH exp AS (
			UPDATE bookings SET status = 'expired'
			WHERE status = 'held' AND hold_expires_at <= now() AND ($1 = 0 OR show_id = $1)
			RETURNING id)
		UPDATE booking_seats SET released_at = now()
		WHERE released_at IS NULL AND booking_id IN (SELECT id FROM exp)`, showID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Store) ReleaseExpired(ctx context.Context) (int64, error) {
	return releaseExpired(ctx, s.db, 0)
}

// CreateBooking books seats atomically. If hold is true the seats are held for
// the hold window and the booking must be confirmed; otherwise it is confirmed at once.
// All-or-nothing: if any requested seat is unavailable, nothing is booked.
func (s *Store) CreateBooking(ctx context.Context, showID int, name, phone string, seatLabels []string, hold bool) (*Booking, error) {
	name, aerr := NormalizeName(name)
	if aerr != nil {
		return nil, aerr
	}
	phone, aerr = NormalizePhone(phone)
	if aerr != nil {
		return nil, aerr
	}
	labels, aerr := normalizeSeats(seatLabels)
	if aerr != nil {
		return nil, aerr
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var theatreID int
	var started bool
	err = tx.QueryRowContext(ctx, `SELECT theatre_id, starts_at <= now() FROM shows WHERE id = $1`, showID).Scan(&theatreID, &started)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrShowNotFound
	} else if err != nil {
		return nil, err
	}
	if started {
		return nil, ErrShowStarted
	}

	// Every requested seat must exist in this theatre's layout.
	var found []string
	rows, err := tx.QueryContext(ctx, `SELECT label FROM seats WHERE theatre_id = $1 AND label = ANY($2)`, theatreID, pq.Array(labels))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var l string
		if err := rows.Scan(&l); err != nil {
			rows.Close()
			return nil, err
		}
		found = append(found, l)
	}
	rows.Close()
	if len(found) != len(labels) {
		have := map[string]bool{}
		for _, f := range found {
			have[f] = true
		}
		var missing []string
		for _, l := range labels {
			if !have[l] {
				missing = append(missing, l)
			}
		}
		return nil, invalid("This theatre has no seat " + join(missing) + ".")
	}

	// Expired holds still occupy rows in the unique index until released: free them first.
	if _, err := releaseExpired(ctx, tx, showID); err != nil {
		return nil, err
	}

	status, expiresExpr := "confirmed", "NULL::timestamptz"
	if hold {
		status, expiresExpr = "held", "now() + make_interval(secs => $5::double precision)"
	}
	args := []any{showID, name, phone, status}
	if hold {
		args = append(args, s.holdFor.Seconds())
	}
	var bookingID int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO bookings (show_id, customer_name, phone, status, hold_expires_at, confirmed_at)
		VALUES ($1,$2,$3,$4,`+expiresExpr+`, CASE WHEN $4 = 'confirmed' THEN now() END) RETURNING id`, args...).Scan(&bookingID)
	if err != nil {
		return nil, err
	}

	// Insert seats in a stable order (ORDER BY) so concurrent bookings lock rows in the
	// same order and cannot deadlock. ON CONFLICT DO NOTHING means a taken seat is simply
	// not inserted (the partial unique index decides the winner), so we can count it.
	res, err := tx.ExecContext(ctx, `
		INSERT INTO booking_seats (booking_id, show_id, theatre_id, seat_id)
		SELECT $1, $2, $3, se.id FROM seats se
		WHERE se.theatre_id = $3 AND se.label = ANY($4) ORDER BY se.id
		ON CONFLICT (show_id, seat_id) WHERE released_at IS NULL DO NOTHING`, bookingID, showID, theatreID, pq.Array(labels))
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); int(n) != len(labels) {
		tx.Rollback() // nothing is booked, not even the seats that were free
		return nil, s.unavailableSeats(ctx, showID, labels)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetBooking(ctx, bookingID)
}

func (s *Store) unavailableSeats(ctx context.Context, showID int, labels []string) error {
	rows, err := s.db.QueryContext(ctx, `
		SELECT se.label FROM booking_seats bs JOIN seats se ON se.id = bs.seat_id
		WHERE bs.show_id = $1 AND bs.released_at IS NULL AND se.label = ANY($2)
		ORDER BY se.row_label, se.seat_number`, showID, pq.Array(labels))
	if err != nil {
		return seatsUnavailable(nil)
	}
	defer rows.Close()
	var taken []string
	for rows.Next() {
		var l string
		if rows.Scan(&l) == nil {
			taken = append(taken, l)
		}
	}
	return seatsUnavailable(taken)
}

type lockedBooking struct {
	status  string
	phone   string
	expired bool
	started bool
}

func lockBooking(ctx context.Context, tx *sql.Tx, id int64, phone string) (*lockedBooking, error) {
	var lb lockedBooking
	err := tx.QueryRowContext(ctx, `
		SELECT b.status, b.phone, (b.hold_expires_at IS NOT NULL AND b.hold_expires_at <= now()), sh.starts_at <= now()
		FROM bookings b JOIN shows sh ON sh.id = b.show_id
		WHERE b.id = $1 FOR UPDATE OF b`, id).Scan(&lb.status, &lb.phone, &lb.expired, &lb.started)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrBookingNotFound
	} else if err != nil {
		return nil, err
	}
	if lb.phone != phone {
		return nil, ErrPhoneMismatch
	}
	return &lb, nil
}

func (s *Store) ConfirmBooking(ctx context.Context, id int64, phone string) (*Booking, error) {
	phone, aerr := NormalizePhone(phone)
	if aerr != nil {
		return nil, aerr
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	lb, err := lockBooking(ctx, tx, id, phone)
	if err != nil {
		return nil, err
	}
	switch {
	case lb.status == "confirmed":
		return nil, ErrAlreadyConfirm
	case lb.status == "cancelled":
		return nil, ErrAlreadyCancel
	case lb.status == "expired" || (lb.status == "held" && lb.expired):
		if _, err := releaseExpired(ctx, tx, 0); err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		return nil, ErrHoldExpired
	case lb.started:
		return nil, ErrShowStarted
	}
	if _, err := tx.ExecContext(ctx, `UPDATE bookings SET status='confirmed', hold_expires_at=NULL, confirmed_at=now() WHERE id=$1`, id); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetBooking(ctx, id)
}

// CancelBooking cancels a confirmed booking or releases a hold; seats become available again.
func (s *Store) CancelBooking(ctx context.Context, id int64, phone string) (*Booking, error) {
	phone, aerr := NormalizePhone(phone)
	if aerr != nil {
		return nil, aerr
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	lb, err := lockBooking(ctx, tx, id, phone)
	if err != nil {
		return nil, err
	}
	switch {
	case lb.status == "cancelled":
		return nil, ErrAlreadyCancel
	case lb.status == "expired" || (lb.status == "held" && lb.expired):
		return nil, newErr(409, "hold_expired", "This hold already expired, so there is nothing to cancel.")
	case lb.started:
		return nil, newErr(409, "show_started", "This show has already started, so the booking can no longer be cancelled.")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE bookings SET status='cancelled', cancelled_at=now(), hold_expires_at=NULL WHERE id=$1`, id); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE booking_seats SET released_at=now() WHERE booking_id=$1 AND released_at IS NULL`, id); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetBooking(ctx, id)
}
