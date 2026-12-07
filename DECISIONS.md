# Decisions

## a) Questions and assumptions

Questions I would ask (or asked in the first 48 hours):

1. Should a booking be confirmed instantly, or only after a checkout step? *(Assumed: the hold-then-confirm flow from the bonus is the main flow, and the API also supports instant confirm with `hold: false`.)*
2. Is there a maximum number of seats per booking? *(Assumed 10.)*
3. Can people book a show that has already started? *(Assumed no.)*
4. Should cancellation be allowed after a show starts? *(Assumed no.)*
5. Which timezone should times use? *(Assumed: stored as UTC instants, shown in the viewer's browser timezone; seed data is created in `Asia/Kolkata`.)*
6. Can the same phone number book many times for the same show? *(Assumed yes.)*

Assumptions:

- No authentication, as stated. A booking is "owned" by the phone number. Cancelling or confirming requires the same phone number, which is a convenience check, not security.
- Phone numbers are normalised (spaces, dashes and brackets removed) and then matched **exactly**: `+91 98765 43210` and `98765 43210` are different numbers. I chose this over guessing at country codes.
- Each theatre has one screen, so two shows in a theatre can never overlap in time.
- Theatres and their seat layouts come from seed data; the admin page only creates shows (that is all the brief asks for).
- Rows are letters A to Z; a seat label is the row letter plus the seat number (`C7`).

## b) Database schema and why

```
theatres(id, name, city)
seats(id, theatre_id, row_label, seat_number, label)            -- one row per physical seat
shows(id, theatre_id, movie_name, starts_at, duration_minutes, ends_at)
bookings(id, show_id, customer_name, phone, status, hold_expires_at, created_at, confirmed_at, cancelled_at)
booking_seats(id, booking_id, show_id, theatre_id, seat_id, released_at)
```

- **`seats` is a real table** (not "rows × columns" columns on the theatre), so layouts can differ per theatre and even per row (see "Orion Premiere"), and bookings can reference seats with foreign keys.
- **`booking_seats` is the core.** `released_at IS NULL` means "this booking currently occupies this seat". A partial unique index
  `UNIQUE (show_id, seat_id) WHERE released_at IS NULL` means the database itself refuses a double booking, however many app instances or threads race. Cancelling or expiring sets `released_at`, which frees the seat and keeps history.
- Composite foreign keys make wrong data unrepresentable: a booking seat's `(seat_id, theatre_id)` must exist in `seats`, its `(show_id, theatre_id)` must exist in `shows` (so a seat can't belong to a different theatre than the show), and its `(booking_id, show_id)` must match the booking.
- **`shows` has an exclusion constraint** (`EXCLUDE USING gist (theatre_id WITH =, tstzrange(starts_at, ends_at) WITH &&)`) so two shows in one theatre cannot overlap, even if two admins submit at the same moment. Back-to-back shows are allowed.
- `CHECK` constraints on status values, phone format, name length and positive durations; indexes on the lookups the app uses (`bookings(phone, created_at)`, `shows(theatre_id, starts_at)`, `booking_seats(booking_id)`, and a partial index on active holds).
- `bookings.status` is `held | confirmed | cancelled | expired`.

## c) Edge cases and how each is handled

| Edge case | Handling |
|---|---|
| Two users book the same seat at the same instant | Partial unique index. `INSERT ... ON CONFLICT DO NOTHING` lets the loser's insert simply not happen, the app sees fewer inserted rows than requested, rolls back and returns `409 seats_unavailable` naming the seats. Tested with 60 parallel goroutines (exactly one wins) and with 40 parallel HTTP requests (`scripts/race.sh`). |
| A multi-seat booking where one seat is taken | All-or-nothing in one transaction: nothing is booked, not even the free seats; the message names the seat(s) that were taken. |
| Deadlocks between overlapping multi-seat bookings | Seats are inserted in a fixed order (`ORDER BY seat id`), so concurrent transactions queue on the same rows in the same order. Tested with 100 overlapping bookings in different seat orders. |
| Hold expires | Expired holds are treated as free **everywhere** (seat map, availability counts, new bookings) by comparing `hold_expires_at` with `now()`, so correctness does not depend on a background job. A janitor goroutine also releases them every 15 s to keep the table tidy, and new bookings release expired holds for their show first. |
| Confirming after the hold expired | `410 Gone` with a clear message; seats are released. Confirming and expiry are serialised with a row lock (`SELECT ... FOR UPDATE`), tested by racing them. |
| Confirm or cancel twice | `409 already_confirmed` / `409 already_cancelled`. |
| Cancel/confirm someone else's booking | The phone number must match: `403 phone_mismatch`. |
| Same seat twice in one request (`A1`, `a1`) | `422` before touching the database. Labels are case-insensitive. |
| Seat that doesn't exist in this theatre (`Z99`) | `422 This theatre has no seat Z99.` |
| No seats / more than 10 seats | `422` with the limit explained. |
| Bad name or phone | `422` with a specific message (name 1 to 80 characters, phone 7 to 15 digits with optional `+`). |
| Booking or confirming a show that already started | `409 show_started`. Cancelling a confirmed booking after the show started is also refused. |
| Unknown show, theatre or booking | `404` with a specific code. |
| Admin creates a show in the past, with a bad length, or for a missing theatre | `422` / `404`. |
| Admin creates overlapping shows | `409 show_overlap`, enforced by the database constraint. |
| Malformed JSON / bad ids | `400`. |
| Someone else takes a seat while I'm choosing | The seat map polls every 4 s; a selected seat that gets taken is removed from the selection with an explanation. |
| Hold timer and clock skew | The server sends "seconds left", not a timestamp, and the browser counts down locally, so a wrong device clock doesn't matter. |
| Network failure in the UI | The API client turns it into a readable message. |

## d) Incomplete, known gaps, and what I would do with more time

- **Seat hoarding:** nothing stops one person from creating many holds. I would limit active holds per phone number or per IP.
- **Phone number is not a secret**, so anyone who knows it can see and cancel those bookings. A real system needs login or a one-time code.
- **Exact phone matching** (see assumptions); I would store E.164 numbers with a country picker.
- **Polling, not push:** the seat map refreshes every 4 s. Server-sent events would update it instantly and cut load.
- **Admin is limited:** it can create shows but not edit or delete them, or manage theatres and layouts. Deleting a show that has bookings needs a policy (refund and notify) that the brief doesn't define.
- **Seed shows are topped up on every start** (so a fresh checkout always has upcoming shows). Set `SEED=false` to turn that off.
- The janitor runs inside the API process. That is safe with several instances (the release is idempotent) but a scheduled job would be cleaner at scale.
- No frontend tests, no rate limiting, no pagination of bookings, English only.
- I verified the backend, the tests, the UI flows and the nginx config in a sandbox. Verify `docker compose up --build` from a clean clone before submitting (see README).

## e) How I used AI

<!-- TODO (yours to complete): rewrite this section in your own words and add what actually happened in YOUR sessions.
     The brief wants at least one thing the AI got wrong that you caught and fixed. The two below are real, from building this. -->

I used Claude to produce the first version of the backend, frontend and Docker setup, then I read, ran and tested it.
I chose the design (database-enforced uniqueness, hold expiry that doesn't depend on a background job) after
understanding the trade-offs, and I can explain every file.

Things the AI got wrong that I fixed:

1. The first version of the "show overlaps" error message printed the clashing show's time in UTC, which would
   confuse admins in India. I removed the time from the message and kept the movie name.
2. A CSS hover rule had a colour typo (`#4b567200`, an 8-digit hex that is fully transparent), so button borders
   vanished on hover. Found while reviewing the UI and fixed.
