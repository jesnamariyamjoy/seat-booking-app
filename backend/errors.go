package main

import (
	"errors"
	"net/http"
)

// APIError is an error that knows how to present itself over HTTP.
type APIError struct {
	Status  int      `json:"-"`
	Code    string   `json:"code"`
	Message string   `json:"message"`
	Seats   []string `json:"seats,omitempty"`
}

func (e *APIError) Error() string { return e.Message }

func newErr(status int, code, msg string) *APIError {
	return &APIError{Status: status, Code: code, Message: msg}
}

var (
	ErrShowNotFound    = newErr(http.StatusNotFound, "show_not_found", "That show does not exist.")
	ErrTheatreNotFound = newErr(http.StatusNotFound, "theatre_not_found", "That theatre does not exist.")
	ErrBookingNotFound = newErr(http.StatusNotFound, "booking_not_found", "That booking does not exist.")
	ErrShowStarted     = newErr(http.StatusConflict, "show_started", "This show has already started.")
	ErrPhoneMismatch   = newErr(http.StatusForbidden, "phone_mismatch", "The phone number does not match this booking.")
	ErrAlreadyCancel   = newErr(http.StatusConflict, "already_cancelled", "This booking is already cancelled.")
	ErrAlreadyConfirm  = newErr(http.StatusConflict, "already_confirmed", "This booking is already confirmed.")
	ErrHoldExpired     = newErr(http.StatusGone, "hold_expired", "Your seat hold expired and the seats were released. Please select your seats again.")
	ErrNotConfirmable  = newErr(http.StatusConflict, "not_confirmable", "This booking can no longer be confirmed.")
)

func invalid(msg string) *APIError {
	return newErr(http.StatusUnprocessableEntity, "validation_error", msg)
}

func badRequest(msg string) *APIError { return newErr(http.StatusBadRequest, "bad_request", msg) }

func seatsUnavailable(seats []string) *APIError {
	e := newErr(http.StatusConflict, "seats_unavailable", "")
	e.Seats = seats
	switch len(seats) {
	case 0:
		e.Message = "Some of those seats were just taken. Please pick other seats."
	case 1:
		e.Message = "Seat " + seats[0] + " was just taken by someone else. Please pick another seat."
	default:
		e.Message = "Seats " + join(seats) + " were just taken by someone else. Nothing was booked; please pick other seats."
	}
	return e
}

func join(s []string) string {
	out := ""
	for i, v := range s {
		if i > 0 {
			out += ", "
		}
		out += v
	}
	return out
}

func asAPIError(err error) (*APIError, bool) {
	var ae *APIError
	if errors.As(err, &ae) {
		return ae, true
	}
	return nil, false
}
