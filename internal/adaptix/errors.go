package adaptix

import (
	"errors"
	"fmt"
)

var (
	// ErrAuth indicates that authentication failed or that the server
	// rejected both the access token and the refresh attempt. Errors
	// wrapping it never contain passwords or tokens.
	ErrAuth = errors.New("adaptix: authentication failed")

	// ErrAPI indicates a logical API error returned by the teamserver in an
	// {"ok": false, "message": "..."} envelope. Use errors.As with *APIError
	// to retrieve the server message.
	ErrAPI = errors.New("adaptix: api error")

	// ErrTimeout indicates that a request exceeded the configured HTTP
	// timeout or the caller's context deadline. It is also wrapped together
	// with context.DeadlineExceeded so either can be checked with errors.Is.
	ErrTimeout = errors.New("adaptix: request timed out")

	// ErrResponseTooLarge indicates that a response body exceeded the
	// configured output limit plus the small read headroom and was aborted.
	ErrResponseTooLarge = errors.New("adaptix: response too large")
)

// APIError is the logical error carried by an {"ok": false, "message": "..."}
// response. It unwraps to ErrAPI so errors.Is(err, ErrAPI) works.
type APIError struct {
	Message string
}

func (e *APIError) Error() string {
	msg := e.Message
	if msg == "" {
		msg = "server returned ok=false"
	}
	return fmt.Sprintf("%s: %s", ErrAPI.Error(), msg)
}

// Unwrap makes errors.Is(err, ErrAPI) match *APIError values.
func (e *APIError) Unwrap() error { return ErrAPI }

// HTTPError reports a non-2xx HTTP response that did not carry an Adaptix
// envelope. Snippet is a whitespace-collapsed, length-bounded excerpt of the
// response body.
type HTTPError struct {
	Method     string
	Path       string
	StatusCode int
	Snippet    string
}

func (e *HTTPError) Error() string {
	msg := fmt.Sprintf("adaptix: %s %s: unexpected HTTP %d", e.Method, e.Path, e.StatusCode)
	if e.Snippet != "" {
		msg += ": " + e.Snippet
	}
	return msg
}
