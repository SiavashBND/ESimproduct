// Package middleware contains HTTP middlewares: request id, panic recovery,
// request logging, CORS and rate limiting.
package middleware

import (
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/siavashbnd/esimproduct/backend/internal/platform/httpx"
)

// ClientIP returns the caller IP. X-Forwarded-For is honoured only when trustProxy is set.
func ClientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			first := strings.TrimSpace(strings.Split(xff, ",")[0])
			if net.ParseIP(first) != nil {
				return first
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func newRequestID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func validRequestID(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if !(c == '-' || c == '_' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) {
			return false
		}
	}
	return true
}

// RequestID attaches request metadata (id, client IP) to the context and echoes X-Request-ID.
func RequestID(trustProxy bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := r.Header.Get("X-Request-ID")
			if !validRequestID(id) {
				id = newRequestID()
			}
			m := &httpx.Meta{RequestID: id, IP: ClientIP(r, trustProxy), ActorType: "anonymous"}
			w.Header().Set("X-Request-ID", id)
			next.ServeHTTP(w, r.WithContext(httpx.WithMeta(r.Context(), m)))
		})
	}
}

// Recover converts panics into 500 responses and logs the stack.
func Recover(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					if rec == http.ErrAbortHandler {
						panic(rec)
					}
					log.ErrorContext(r.Context(), "panic recovered",
						"panic", rec, "stack", string(debug.Stack()), "request_id", httpx.MetaFrom(r.Context()).RequestID)
					httpx.WriteError(w, r, httpx.NewError(http.StatusInternalServerError, "INTERNAL_ERROR", "An internal error occurred"))
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// RequestLog is one finished API request.
type RequestLog struct {
	RequestID string
	ActorID   *uuid.UUID
	ActorType string
	Method    string
	Path      string // route pattern, not the raw URL (low cardinality, no ids/secrets)
	Status    int
	LatencyMS int
	IP        string
}

// RequestSink receives finished request logs (e.g. persists them to the database).
type RequestSink interface{ Log(RequestLog) }

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(code int) {
	if s.status == 0 {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusWriter) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	return s.ResponseWriter.Write(b)
}

// Unwrap supports http.ResponseController.
func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// Logger writes one structured log line per request and forwards it to sink (may be nil).
// Query strings, headers and bodies are never logged.
func Logger(log *slog.Logger, sink RequestSink) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			sw := &statusWriter{ResponseWriter: w}
			next.ServeHTTP(sw, r)
			if sw.status == 0 {
				sw.status = http.StatusOK
			}
			path := r.URL.Path
			if rc := chi.RouteContext(r.Context()); rc != nil && rc.RoutePattern() != "" {
				path = rc.RoutePattern()
			}
			m := httpx.MetaFrom(r.Context())
			lat := int(time.Since(start).Milliseconds())
			lvl := slog.LevelInfo
			switch {
			case sw.status >= 500:
				lvl = slog.LevelError
			case sw.status >= 400:
				lvl = slog.LevelWarn
			}
			log.Log(r.Context(), lvl, "request",
				"request_id", m.RequestID, "method", r.Method, "path", path,
				"status", sw.status, "latency_ms", lat, "ip", m.IP, "actor_type", m.ActorType)
			if sink != nil {
				sink.Log(RequestLog{RequestID: m.RequestID, ActorID: m.ActorID, ActorType: m.ActorType,
					Method: r.Method, Path: path, Status: sw.status, LatencyMS: lat, IP: m.IP})
			}
		})
	}
}

// CORS allows the configured origins only (no wildcard, credentials enabled).
func CORS(origins []string) func(http.Handler) http.Handler {
	allowed := make(map[string]bool, len(origins))
	for _, o := range origins {
		allowed[o] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			if origin != "" && allowed[origin] {
				h := w.Header()
				h.Set("Access-Control-Allow-Origin", origin)
				h.Add("Vary", "Origin")
				h.Set("Access-Control-Allow-Credentials", "true")
				if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
					h.Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
					h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-API-Key, Idempotency-Key, X-Request-ID")
					h.Set("Access-Control-Max-Age", "600")
					w.WriteHeader(http.StatusNoContent)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// SecurityHeaders sets conservative response headers for the JSON API.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// RateLimit limits requests by key(r). key may return "" to skip limiting.
func RateLimit(l *Limiter, perMin int, key func(*http.Request) string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if k := key(r); k != "" {
				if ok, retry := l.Allow(k, perMin); !ok {
					w.Header().Set("Retry-After", strconv.Itoa(retry))
					httpx.WriteError(w, r, httpx.ErrRateLimited)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}
