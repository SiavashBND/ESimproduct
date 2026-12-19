package httpx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
)

func TestWriteError(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r = r.WithContext(WithMeta(r.Context(), &Meta{RequestID: "rid-1"}))

	rec := httptest.NewRecorder()
	WriteError(rec, r, Validation(map[string]string{"email": "bad"}))
	require.Equal(t, 422, rec.Code)
	require.JSONEq(t, `{"error":{"code":"VALIDATION_ERROR","message":"Request validation failed","request_id":"rid-1","details":{"email":"bad"}}}`, rec.Body.String())

	rec = httptest.NewRecorder()
	WriteError(rec, r, errors.New("db password leaked"))
	require.Equal(t, 500, rec.Code)
	require.NotContains(t, rec.Body.String(), "leaked")
}

func TestDecodeJSON(t *testing.T) {
	type in struct {
		A string `json:"a"`
	}
	dec := func(body string) error {
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		var v in
		return DecodeJSON(httptest.NewRecorder(), r, &v)
	}
	require.NoError(t, dec(`{"a":"x"}`))
	for _, bad := range []string{``, `{`, `{"a":1}`, `{"b":1}`, `{"a":"x"}{"a":"y"}`} {
		var he *Error
		require.ErrorAs(t, dec(bad), &he, bad)
		require.Equal(t, 400, he.Status, bad)
	}
	var he *Error
	require.ErrorAs(t, dec(`{"a":"`+strings.Repeat("x", 2<<20)+`"}`), &he)
	require.Equal(t, http.StatusRequestEntityTooLarge, he.Status)
}

func TestPaging(t *testing.T) {
	p, err := ParsePaging(httptest.NewRequest("GET", "/?limit=50&offset=10", nil))
	require.NoError(t, err)
	require.Equal(t, Paging{50, 10}, p)
	p, err = ParsePaging(httptest.NewRequest("GET", "/", nil))
	require.NoError(t, err)
	require.Equal(t, Paging{20, 0}, p)
	for _, q := range []string{"limit=0", "limit=101", "limit=x", "offset=-1", "offset=z", "offset=3000000000", "offset=1000000001"} {
		_, err = ParsePaging(httptest.NewRequest("GET", "/?"+q, nil))
		require.Error(t, err, q)
	}
}

func TestParseUUIDAndWrap(t *testing.T) {
	_, err := ParseUUID("nope")
	require.Error(t, err)
	_, err = ParseUUID("6f1b6f0e-0000-4000-8000-000000000001")
	require.NoError(t, err)

	rec := httptest.NewRecorder()
	Wrap(func(http.ResponseWriter, *http.Request) error { return ErrForbidden })(rec, httptest.NewRequest("GET", "/", nil))
	require.Equal(t, 403, rec.Code)
}

func TestDatabaseUnavailableIsA503(t *testing.T) {
	for _, err := range []error{
		fmt.Errorf("wrapped: %w", &net.OpError{Op: "dial", Err: errors.New("connection refused")}),
		&pgconn.PgError{Code: "57P01"}, &pgconn.PgError{Code: "08006"}, context.DeadlineExceeded, io.ErrUnexpectedEOF,
	} {
		rec := httptest.NewRecorder()
		WriteError(rec, httptest.NewRequest("GET", "/", nil), fmt.Errorf("query: %w", err))
		require.Equal(t, 503, rec.Code, "%T", err)
		require.Equal(t, "5", rec.Header().Get("Retry-After"))
		require.Contains(t, rec.Body.String(), "DATABASE_UNAVAILABLE")
	}
	// ordinary failures stay 500, and a SQL syntax/constraint problem is not "unavailable"
	for _, err := range []error{errors.New("boom"), &pgconn.PgError{Code: "23505"}, &pgconn.PgError{Code: "42P01"}} {
		rec := httptest.NewRecorder()
		WriteError(rec, httptest.NewRequest("GET", "/", nil), err)
		require.Equal(t, 500, rec.Code)
		require.NotContains(t, rec.Body.String(), "boom")
	}
}
