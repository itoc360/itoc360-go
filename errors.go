package itoc360

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// ErrMissingToken is returned by NewClient when the source token is empty.
var ErrMissingToken = errors.New("itoc360: source token is required")

// APIError is returned when ITOC360 responds with a non-2xx status.
//
// Message carries the server's own explanation when the response body is the
// documented {"error": "..."} object, and a short generic description
// otherwise. Neither the source token nor any request header is ever included.
type APIError struct {
	// StatusCode is the HTTP status returned by ITOC360.
	StatusCode int
	// Message is the server-supplied explanation.
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("itoc360: request failed with status %d: %s", e.StatusCode, e.Message)
}

// Unauthorized reports whether the token was missing or not recognised.
//
// ITOC360 answers 401 when no token is presented and 404 when the token
// matches no source, so both are treated as credential failures. Telling that
// 404 apart from a genuinely missing resource means reading the server's
// wording; should ITOC360 rephrase it, this method stops recognising the case
// but StatusCode and Message still describe what happened.
func (e *APIError) Unauthorized() bool {
	if e.StatusCode == http.StatusUnauthorized {
		return true
	}
	return e.StatusCode == http.StatusNotFound &&
		strings.EqualFold(strings.TrimSpace(e.Message), "source not found")
}

// SubscriptionInactive reports whether the tenant's ITOC360 subscription has
// lapsed. ITOC360 answers 402 in that case and drops the event.
func (e *APIError) SubscriptionInactive() bool {
	return e.StatusCode == 402
}

// Retryable reports whether the request is worth sending again unchanged.
// Server-side failures, rate limiting and a timed-out request are; a rejected
// payload is not.
func (e *APIError) Retryable() bool {
	switch {
	case e.StatusCode == http.StatusRequestTimeout,
		e.StatusCode == http.StatusTooManyRequests,
		e.StatusCode >= http.StatusInternalServerError:
		return true
	default:
		return false
	}
}

// ValidationError is returned when an Alert cannot be sent as written. The
// request is rejected locally and never reaches ITOC360.
type ValidationError struct {
	// Field is the name of the offending Alert field.
	Field string
	// Message explains what is wrong with it.
	Message string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("itoc360: invalid alert: %s: %s", e.Field, e.Message)
}
