-- Schema for the theatre seat booking app.
-- Correctness under concurrency is enforced by the database itself
-- (see the partial unique index on booking_seats), not only by app code.

CREATE EXTENSION IF NOT EXISTS btree_gist;

CREATE TABLE theatres (
    id          SERIAL PRIMARY KEY,
    name        TEXT NOT NULL UNIQUE,
    city        TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- One row per physical seat. Layouts can differ per theatre (and per row).
CREATE TABLE seats (
    id          SERIAL PRIMARY KEY,
    theatre_id  INT  NOT NULL REFERENCES theatres(id) ON DELETE CASCADE,
    row_label   TEXT NOT NULL CHECK (row_label ~ '^[A-Z]$'),
    seat_number INT  NOT NULL CHECK (seat_number > 0),
    label       TEXT GENERATED ALWAYS AS (row_label || seat_number::text) STORED,
    UNIQUE (theatre_id, row_label, seat_number),
    UNIQUE (theatre_id, label),
    UNIQUE (id, theatre_id)            -- target for the composite FK below
);

CREATE TABLE shows (
    id               SERIAL PRIMARY KEY,
    theatre_id       INT  NOT NULL REFERENCES theatres(id) ON DELETE CASCADE,
    movie_name       TEXT NOT NULL CHECK (length(btrim(movie_name)) BETWEEN 1 AND 120),
    starts_at        TIMESTAMPTZ NOT NULL,
    duration_minutes INT  NOT NULL DEFAULT 150 CHECK (duration_minutes BETWEEN 30 AND 300),
    ends_at          TIMESTAMPTZ NOT NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (ends_at > starts_at),
    UNIQUE (id, theatre_id),
    -- One screen per theatre: two shows in the same theatre may never overlap.
    EXCLUDE USING gist (theatre_id WITH =, tstzrange(starts_at, ends_at) WITH &&)
);
CREATE INDEX shows_theatre_start_idx ON shows (theatre_id, starts_at);

CREATE TABLE bookings (
    id              BIGSERIAL PRIMARY KEY,
    show_id         INT  NOT NULL REFERENCES shows(id) ON DELETE CASCADE,
    customer_name   TEXT NOT NULL CHECK (length(btrim(customer_name)) BETWEEN 1 AND 80),
    phone           TEXT NOT NULL CHECK (phone ~ '^\+?[0-9]{7,15}$'),
    status          TEXT NOT NULL CHECK (status IN ('held', 'confirmed', 'cancelled', 'expired')),
    hold_expires_at TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    confirmed_at    TIMESTAMPTZ,
    cancelled_at    TIMESTAMPTZ,
    UNIQUE (id, show_id)
);
CREATE INDEX bookings_phone_idx ON bookings (phone, created_at DESC);
CREATE INDEX bookings_show_idx  ON bookings (show_id);
CREATE INDEX bookings_held_idx  ON bookings (hold_expires_at) WHERE status = 'held';

-- A seat taken by a booking for a show. released_at IS NULL means "currently
-- occupying the seat" (held or confirmed). Cancel/expiry sets released_at, which
-- frees the seat but keeps the history.
CREATE TABLE booking_seats (
    id          BIGSERIAL PRIMARY KEY,
    booking_id  BIGINT NOT NULL,
    show_id     INT    NOT NULL,
    theatre_id  INT    NOT NULL,
    seat_id     INT    NOT NULL,
    released_at TIMESTAMPTZ,
    FOREIGN KEY (booking_id, show_id)    REFERENCES bookings(id, show_id) ON DELETE CASCADE,
    -- The seat must belong to the same theatre that the show is in.
    FOREIGN KEY (show_id, theatre_id)    REFERENCES shows(id, theatre_id) ON DELETE CASCADE,
    FOREIGN KEY (seat_id, theatre_id)    REFERENCES seats(id, theatre_id) ON DELETE CASCADE
);
-- THE concurrency guarantee: a seat can be active in at most one booking per show.
CREATE UNIQUE INDEX booking_seats_one_active_per_seat
    ON booking_seats (show_id, seat_id) WHERE released_at IS NULL;
CREATE INDEX booking_seats_booking_idx ON booking_seats (booking_id);
