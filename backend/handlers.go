package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"
)

type API struct{ store *Store }

func (a *API) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, map[string]string{"status": "ok"}) })
	mux.HandleFunc("GET /api/theatres", a.listTheatres)
	mux.HandleFunc("GET /api/theatres/{id}/shows", a.listShows)
	mux.HandleFunc("GET /api/shows/{id}", a.getShow)
	mux.HandleFunc("POST /api/admin/shows", a.createShow)
	mux.HandleFunc("POST /api/shows/{id}/bookings", a.createBooking)
	mux.HandleFunc("GET /api/bookings", a.listBookings)
	mux.HandleFunc("POST /api/bookings/{id}/confirm", a.confirmBooking)
	mux.HandleFunc("POST /api/bookings/{id}/cancel", a.cancelBooking)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, newErr(http.StatusNotFound, "not_found", "No such endpoint."))
	})
	return cors(logging(mux))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	if ae, ok := asAPIError(err); ok {
		writeJSON(w, ae.Status, map[string]any{"error": ae})
		return
	}
	log.Printf("internal error: %v", err)
	writeJSON(w, 500, map[string]any{"error": newErr(500, "internal_error", "Something went wrong on our side. Please try again.")})
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		writeErr(w, badRequest("Request body must be valid JSON."))
		return false
	}
	return true
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, badRequest("The id in the URL must be a positive number."))
		return 0, false
	}
	return id, true
}

func (a *API) listTheatres(w http.ResponseWriter, r *http.Request) {
	t, err := a.store.ListTheatres(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, t)
}

func (a *API) listShows(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	s, err := a.store.ListShows(r.Context(), int(id))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, s)
}

func (a *API) getShow(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	m, err := a.store.GetSeatMap(r.Context(), int(id))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, m)
}

func (a *API) createShow(w http.ResponseWriter, r *http.Request) {
	var in struct {
		TheatreID int       `json:"theatre_id"`
		MovieName string    `json:"movie_name"`
		StartsAt  time.Time `json:"starts_at"`
		Duration  int       `json:"duration_minutes"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.StartsAt.IsZero() {
		writeErr(w, invalid("starts_at is required (RFC 3339, e.g. 2026-12-20T18:30:00+05:30)."))
		return
	}
	sh, err := a.store.CreateShow(r.Context(), in.TheatreID, in.MovieName, in.StartsAt, in.Duration)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, sh)
}

func (a *API) createBooking(w http.ResponseWriter, r *http.Request) {
	showID, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Name  string   `json:"name"`
		Phone string   `json:"phone"`
		Seats []string `json:"seats"`
		Hold  bool     `json:"hold"`
	}
	if !decode(w, r, &in) {
		return
	}
	b, err := a.store.CreateBooking(r.Context(), int(showID), in.Name, in.Phone, in.Seats, in.Hold)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, b)
}

func (a *API) listBookings(w http.ResponseWriter, r *http.Request) {
	raw := r.URL.Query().Get("phone")
	if raw == "" {
		writeErr(w, badRequest("Query parameter 'phone' is required."))
		return
	}
	phone, aerr := NormalizePhone(raw)
	if aerr != nil {
		writeErr(w, aerr)
		return
	}
	b, err := a.store.ListBookingsByPhone(r.Context(), phone)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, b)
}

func (a *API) phoneAction(fn func(*Store, *http.Request, int64, string) (*Booking, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		var in struct {
			Phone string `json:"phone"`
		}
		if !decode(w, r, &in) {
			return
		}
		b, err := fn(a.store, r, id, in.Phone)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, 200, b)
	}
}

func (a *API) confirmBooking(w http.ResponseWriter, r *http.Request) {
	a.phoneAction(func(s *Store, r *http.Request, id int64, p string) (*Booking, error) {
		return s.ConfirmBooking(r.Context(), id, p)
	})(w, r)
}

func (a *API) cancelBooking(w http.ResponseWriter, r *http.Request) {
	a.phoneAction(func(s *Store, r *http.Request, id int64, p string) (*Booking, error) {
		return s.CancelBooking(r.Context(), id, p)
	})(w, r)
}

// ---------- middleware ----------

func cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(c int) { s.status = c; s.ResponseWriter.WriteHeader(c) }

func logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: 200}
		next.ServeHTTP(sw, r)
		log.Printf("%s %s -> %d (%s)", r.Method, r.URL.Path, sw.status, time.Since(start).Round(time.Millisecond))
	})
}

var _ = errors.New
