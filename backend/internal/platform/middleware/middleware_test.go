package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/siavashbnd/esimproduct/backend/internal/platform/httpx"
)

func discard() *slog.Logger { return slog.New(slog.NewTextHandler(&strings.Builder{}, nil)) }

func TestRequestIDAndClientIP(t *testing.T) {
	var seen *httpx.Meta
	h := RequestID(false)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { seen = httpx.MetaFrom(r.Context()) }))

	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "10.0.0.5:1234"
	req.Header.Set("X-Forwarded-For", "1.2.3.4")
	req.Header.Set("X-Request-ID", "abc-123")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Equal(t, "abc-123", rec.Header().Get("X-Request-ID"))
	require.Equal(t, "10.0.0.5", seen.IP) // XFF ignored without trust

	req.Header.Set("X-Request-ID", "bad id with spaces")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Len(t, rec.Header().Get("X-Request-ID"), 24)

	require.Equal(t, "1.2.3.4", ClientIP(req, true))
	req.Header.Set("X-Forwarded-For", "garbage")
	require.Equal(t, "10.0.0.5", ClientIP(req, true))
}

func TestRecover(t *testing.T) {
	h := RequestID(false)(Recover(discard())(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") })))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	require.Equal(t, 500, rec.Code)
	require.Contains(t, rec.Body.String(), `"code":"INTERNAL_ERROR"`)
	require.Contains(t, rec.Body.String(), `"request_id"`)
	require.NotContains(t, rec.Body.String(), "boom")
}

type sink struct {
	mu sync.Mutex
	l  []RequestLog
}

func (s *sink) Log(l RequestLog) { s.mu.Lock(); s.l = append(s.l, l); s.mu.Unlock() }

func TestLoggerUsesRoutePattern(t *testing.T) {
	s := &sink{}
	r := chi.NewRouter()
	r.Use(RequestID(false), Logger(discard(), s))
	r.Get("/things/{id}", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/things/42?token=secret", nil))
	require.Len(t, s.l, 1)
	require.Equal(t, "/things/{id}", s.l[0].Path)
	require.Equal(t, 204, s.l[0].Status)
}

func TestCORS(t *testing.T) {
	h := CORS([]string{"http://panel.test"})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }))

	req := httptest.NewRequest("OPTIONS", "/x", nil)
	req.Header.Set("Origin", "http://panel.test")
	req.Header.Set("Access-Control-Request-Method", "POST")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Equal(t, 204, rec.Code)
	require.Equal(t, "http://panel.test", rec.Header().Get("Access-Control-Allow-Origin"))
	require.Equal(t, "true", rec.Header().Get("Access-Control-Allow-Credentials"))

	req.Header.Set("Origin", "http://evil.test")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Empty(t, rec.Header().Get("Access-Control-Allow-Origin"))
}

func TestRateLimit(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l := NewLimiter(ctx)
	h := RequestID(false)(RateLimit(l, 3, func(*http.Request) string { return "k" })(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {})))
	codes := []int{}
	var retry string
	for i := 0; i < 5; i++ {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
		codes = append(codes, rec.Code)
		if rec.Code == 429 {
			retry = rec.Header().Get("Retry-After")
			require.Contains(t, rec.Body.String(), "RATE_LIMITED")
		}
	}
	require.Equal(t, []int{200, 200, 200, 429, 429}, codes)
	require.NotEmpty(t, retry)
}

func TestLimiterRefillAndGC(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l := NewLimiter(ctx)
	now := time.Now()
	l.now = func() time.Time { return now }
	for i := 0; i < 60; i++ {
		ok, _ := l.Allow("a", 60)
		require.True(t, ok)
	}
	ok, wait := l.Allow("a", 60)
	require.False(t, ok)
	require.Equal(t, 1, wait)
	now = now.Add(2 * time.Second) // 60/min => 1 token per second
	ok, _ = l.Allow("a", 60)
	require.True(t, ok)

	require.Len(t, l.entries, 1)
	now = now.Add(time.Hour)
	l.gc(10 * time.Minute)
	require.Empty(t, l.entries)
}
