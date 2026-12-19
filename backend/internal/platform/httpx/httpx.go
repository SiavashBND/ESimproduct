// Package httpx contains HTTP helpers shared by all modules: JSON I/O,
// the unified error format, pagination and per-request metadata.
package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

// ---- request metadata -------------------------------------------------

// Meta is a mutable per-request holder, created by the RequestID middleware
// and filled in later by authentication, so that logging and auditing can
// see the actor without importing the auth package.
type Meta struct {
	RequestID string
	IP        string
	ActorID   *uuid.UUID
	ActorType string // user | api_client | anonymous
}

type metaKey struct{}

// WithMeta stores m in ctx.
func WithMeta(ctx context.Context, m *Meta) context.Context {
	return context.WithValue(ctx, metaKey{}, m)
}

// MetaFrom returns the request metadata (never nil).
func MetaFrom(ctx context.Context) *Meta {
	if m, ok := ctx.Value(metaKey{}).(*Meta); ok {
		return m
	}
	return &Meta{ActorType: "anonymous"}
}

// ---- errors ------------------------------------------------------------

// Error is an API error rendered with the unified error envelope.
type Error struct {
	Status  int
	Code    string
	Message string
	Details map[string]string
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// NewError builds an *Error.
func NewError(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

// Common errors.
var (
	ErrUnauthorized = NewError(http.StatusUnauthorized, "UNAUTHORIZED", "Authentication is required")
	ErrForbidden    = NewError(http.StatusForbidden, "FORBIDDEN", "You do not have permission to perform this action")
	ErrNotFound     = NewError(http.StatusNotFound, "NOT_FOUND", "Resource not found")
	ErrRateLimited  = NewError(http.StatusTooManyRequests, "RATE_LIMITED", "Too many requests")
)

// Validation returns a 422 error with per-field details.
func Validation(details map[string]string) *Error {
	return &Error{Status: http.StatusUnprocessableEntity, Code: "VALIDATION_ERROR", Message: "Request validation failed", Details: details}
}

// BadRequest returns a 400 error.
func BadRequest(message string) *Error {
	return NewError(http.StatusBadRequest, "BAD_REQUEST", message)
}

// Conflict returns a 409 error.
func Conflict(code, message string) *Error { return NewError(http.StatusConflict, code, message) }

type errorBody struct {
	Error struct {
		Code      string            `json:"code"`
		Message   string            `json:"message"`
		RequestID string            `json:"request_id"`
		Details   map[string]string `json:"details,omitempty"`
	} `json:"error"`
}

// WriteError renders err with the unified envelope. Unknown errors become a
// generic 500 and are logged without leaking internals to the client.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	var he *Error
	if !errors.As(err, &he) {
		if DatabaseUnavailable(err) {
			slog.Default().ErrorContext(r.Context(), "database unavailable", "error", err, "request_id", MetaFrom(r.Context()).RequestID)
			w.Header().Set("Retry-After", "5")
			he = NewError(http.StatusServiceUnavailable, "DATABASE_UNAVAILABLE", "The service is temporarily unavailable; try again shortly")
		} else {
			slog.Default().ErrorContext(r.Context(), "unhandled error", "error", err, "request_id", MetaFrom(r.Context()).RequestID)
			he = NewError(http.StatusInternalServerError, "INTERNAL_ERROR", "An internal error occurred")
		}
	}
	var b errorBody
	b.Error.Code, b.Error.Message, b.Error.Details = he.Code, he.Message, he.Details
	b.Error.RequestID = MetaFrom(r.Context()).RequestID
	WriteJSON(w, he.Status, b)
}

// DatabaseUnavailable reports whether err means PostgreSQL could not be reached (connection
// refused or lost, server shutting down, pool wait timed out) as opposed to a bug or bad query.
func DatabaseUnavailable(err error) bool {
	var ce *pgconn.ConnectError
	var pe *pgconn.PgError
	var ne net.Error
	switch {
	case errors.As(err, &ce), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return true
	case errors.As(err, &pe):
		return strings.HasPrefix(pe.Code, "08") || pe.Code == "57P01" || pe.Code == "57P02" || pe.Code == "57P03" || pe.Code == "53300"
	case errors.As(err, &ne):
		return true
	case errors.Is(err, context.DeadlineExceeded):
		return true
	}
	return false
}

// ---- JSON --------------------------------------------------------------

// WriteJSON writes v as JSON with the given status.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

const maxBody = 1 << 20 // 1 MiB

// DecodeJSON strictly decodes the request body into dst.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var mbe *http.MaxBytesError
		switch {
		case errors.As(err, &mbe):
			return NewError(http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "Request body is too large")
		case errors.Is(err, io.EOF):
			return BadRequest("Request body is required")
		default:
			return BadRequest("Malformed JSON body: " + err.Error())
		}
	}
	if dec.More() {
		return BadRequest("Request body must contain a single JSON object")
	}
	return nil
}

// ---- pagination ---------------------------------------------------------

// Page is the paginated list envelope.
type Page[T any] struct {
	Items  []T   `json:"items"`
	Total  int64 `json:"total"`
	Limit  int   `json:"limit"`
	Offset int   `json:"offset"`
}

const maxOffset = 1_000_000_000

// Paging holds validated limit/offset query parameters.
type Paging struct{ Limit, Offset int }

// ParsePaging reads ?limit=&offset= (default 20, max 100).
func ParsePaging(r *http.Request) (Paging, error) {
	p := Paging{Limit: 20}
	q := r.URL.Query()
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 100 {
			return p, Validation(map[string]string{"limit": "must be an integer between 1 and 100"})
		}
		p.Limit = n
	}
	if v := q.Get("offset"); v != "" {
		n, err := strconv.Atoi(v)
		// the cap keeps the value inside int32, which the generated queries use
		if err != nil || n < 0 || n > maxOffset {
			return p, Validation(map[string]string{"offset": "must be an integer between 0 and 1000000000"})
		}
		p.Offset = n
	}
	return p, nil
}

// ParseUUID parses a path/query id, returning a 404-style validation error.
func ParseUUID(s string) (uuid.UUID, error) {
	id, err := uuid.Parse(s)
	if err != nil {
		return uuid.Nil, Validation(map[string]string{"id": "must be a valid UUID"})
	}
	return id, nil
}

// Handler is an http handler that returns an error.
type Handler func(w http.ResponseWriter, r *http.Request) error

// Wrap adapts a Handler to http.HandlerFunc, rendering returned errors.
func Wrap(h Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			WriteError(w, r, err)
		}
	}
}
