# Curtain Call: theatre seat booking

A small full-stack app where users pick a theatre and a show, choose one or more seats on a live seat map,
hold them for 5 minutes and confirm. Users can look up and cancel their bookings by phone number, and an
admin page creates shows.

**Stack:** Go (net/http + `database/sql`) · PostgreSQL 16 · React (Vite) · Docker Compose

## Run it (one command)

```bash
docker compose up --build
```

Then open:

| What | URL |
|---|---|
| App | http://localhost:5173 |
| Admin screen (add shows, no login) | http://localhost:5173/#admin |
| REST API | http://localhost:8080/api (try http://localhost:8080/api/theatres) |
| PostgreSQL | `localhost:5432`, user/password/db: `cinema` |

Tables (migrations) and seed data (3 theatres with different layouts, plus shows for the next 4 days) are
created automatically on start. The backend waits for the database (compose healthcheck plus connection retry).
All settings have defaults in `docker-compose.yml`; `.env.example` lists them. To reset all data:
`docker compose down -v`.

## Try the main flows

1. **Book:** open the app, choose a theatre and a showtime, click seats, enter name and phone, *Hold seats*, then *Confirm booking*.
2. **Concurrent users:** open the same show in two browsers, select the same seat in both, and hold it in both. The second one gets a clear message and the seat is removed from their selection. The maps also refresh every 4 seconds.
3. **Hold timeout:** a hold lasts 5 minutes (`HOLD_MINUTES=1` in `.env` to see it faster). After it runs out the seats free up and a late *Confirm* returns `410 Gone`.
4. **Cancel:** *My bookings*, enter the phone number used, *Cancel booking*. The seats become available again immediately.
5. **Race demo from the terminal:** `scripts/race.sh` fires 40 simultaneous requests at one seat. Expect exactly one `201` and 39 `409`.

## API

All errors look like `{"error": {"code": "seats_unavailable", "message": "...", "seats": ["A3"]}}`.

| Method & path | Purpose | Success | Errors |
|---|---|---|---|
| `GET /api/theatres` | List theatres with layout size | 200 | |
| `GET /api/theatres/{id}/shows` | Upcoming shows, with seats left | 200 | 404 |
| `GET /api/shows/{id}` | Show details and full seat map (`available` / `held` / `booked`) | 200 | 404 |
| `POST /api/admin/shows` | Create a show `{theatre_id, movie_name, starts_at (RFC 3339), duration_minutes}` | 201 | 404, 409 overlap, 422 |
| `POST /api/shows/{id}/bookings` | Book seats `{name, phone, seats: ["A1","A2"], hold: true\|false}`. `hold: true` holds for 5 min, `false` confirms immediately | 201 | 404, 409 seats taken / show started, 422 |
| `GET /api/bookings?phone=` | A person's bookings | 200 | 422 |
| `POST /api/bookings/{id}/confirm` | Confirm a hold `{phone}` | 200 | 403, 404, 409, 410 hold expired |
| `POST /api/bookings/{id}/cancel` | Cancel a booking or release a hold `{phone}` | 200 | 403, 404, 409 |

Status codes: `400` malformed request, `403` phone does not match the booking, `404` not found, `409` conflict
(seat taken, already cancelled, show started, overlapping show), `410` hold expired, `422` validation.

## Tests

The booking logic has integration tests against a real PostgreSQL (including 60 goroutines racing for one
seat, overlapping multi-seat bookings, hold expiry and the confirm/expiry race). With a Postgres running:

```bash
cd backend
TEST_DATABASE_URL='postgres://cinema:cinema@localhost:5432/cinema_test?sslmode=disable' go test -race ./...
```

The test database is wiped on every run, so use a throwaway database, never the app's one. Without
`TEST_DATABASE_URL` the tests are skipped.

## Local development without Docker

```bash
# terminal 1: a Postgres on :5432 with user/password/db "cinema", then
cd backend && go run .
# terminal 2
cd frontend && npm install && npm run dev      # http://localhost:5173, proxies /api to :8080
```

## Layout

```
backend/    Go API: main.go (config, migrations, janitor), store.go (booking engine), handlers.go (REST),
            seed.go, migrations/001_init.sql, booking_test.go
frontend/   React app: src/Book.jsx, ShowView.jsx, SeatMap.jsx, MyBookings.jsx, Admin.jsx; nginx.conf
scripts/    race.sh (concurrency demo)
DECISIONS.md  assumptions, schema, edge cases, gaps, AI usage
```
