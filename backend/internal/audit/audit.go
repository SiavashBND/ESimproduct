// Package audit records security-relevant actions and persists API request logs.
package audit

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/siavashbnd/esimproduct/backend/internal/platform/dbgen"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/httpx"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/middleware"
)

// Entry describes one audited action. Before/After are JSON-marshalled; never put secrets in them.
type Entry struct {
	Action   string
	Entity   string
	EntityID string
	Before   any
	After    any
}

// Recorder writes audit_logs rows, taking the actor/IP/request id from the request context.
type Recorder struct {
	pool *pgxpool.Pool
	q    *dbgen.Queries
}

// NewRecorder creates a Recorder.
func NewRecorder(pool *pgxpool.Pool) *Recorder {
	return &Recorder{pool: pool, q: dbgen.New(pool)}
}

// Record writes the entry using the pool.
func (r *Recorder) Record(ctx context.Context, e Entry) error { return r.RecordTx(ctx, r.q, e) }

// RecordTx writes the entry using q, so the audit row can share a transaction with the change.
func (r *Recorder) RecordTx(ctx context.Context, q *dbgen.Queries, e Entry) error {
	m := httpx.MetaFrom(ctx)
	actorType := m.ActorType
	switch actorType {
	case "user", "api_client":
	default:
		actorType = "system"
	}
	return q.InsertAuditLog(ctx, dbgen.InsertAuditLogParams{
		ActorID: m.ActorID, ActorType: actorType, Action: e.Action, Entity: e.Entity, EntityID: e.EntityID,
		Before: marshal(e.Before), After: marshal(e.After), Ip: m.IP, RequestID: m.RequestID,
	})
}

func marshal(v any) []byte {
	if v == nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}

// ---- request log writer ------------------------------------------------

// RequestLogWriter persists request logs asynchronously so requests never wait on the log insert.
type RequestLogWriter struct {
	q      *dbgen.Queries
	log    *slog.Logger
	ch     chan middleware.RequestLog
	wg     sync.WaitGroup
	mu     sync.RWMutex // guards closed and sends on ch
	closed bool
	skip   map[string]bool
}

// NewRequestLogWriter starts the background writer. Call Close on shutdown to flush.
func NewRequestLogWriter(pool *pgxpool.Pool, log *slog.Logger) *RequestLogWriter {
	w := &RequestLogWriter{
		q: dbgen.New(pool), log: log, ch: make(chan middleware.RequestLog, 2048),
		skip: map[string]bool{"/health": true, "/ready": true, "/api/v1/health": true, "/api/v1/ready": true},
	}
	w.wg.Add(1)
	go w.run()
	return w
}

// Log implements middleware.RequestSink. Drops the entry if the buffer is full.
func (w *RequestLogWriter) Log(l middleware.RequestLog) {
	if w.skip[l.Path] {
		return
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.closed {
		return
	}
	select {
	case w.ch <- l:
	default:
		w.log.Warn("request log buffer full, dropping entry")
	}
}

func (w *RequestLogWriter) run() {
	defer w.wg.Done()
	for l := range w.ch {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := w.q.InsertRequestLog(ctx, dbgen.InsertRequestLogParams{
			RequestID: l.RequestID, ActorID: l.ActorID, ActorType: l.ActorType, Method: l.Method, Path: l.Path,
			Status: int32(l.Status), LatencyMs: int32(l.LatencyMS), Ip: l.IP,
		})
		cancel()
		if err != nil {
			w.log.Error("persist request log", "error", err)
		}
	}
}

// Close flushes pending entries and stops the writer.
func (w *RequestLogWriter) Close() {
	w.mu.Lock()
	if !w.closed {
		w.closed = true
		close(w.ch)
	}
	w.mu.Unlock()
	w.wg.Wait()
}

// ---- HTTP: GET /logs/audit, GET /logs/requests ---------------------------

// Handler serves the log endpoints.
type Handler struct{ q *dbgen.Queries }

// NewHandler creates the handler.
func NewHandler(pool *pgxpool.Pool) *Handler { return &Handler{q: dbgen.New(pool)} }

// Routes registers the log routes. read guards both endpoints.
func (h *Handler) Routes(r chi.Router, read func(http.Handler) http.Handler) {
	r.With(read).Get("/logs/audit", httpx.Wrap(h.listAudit))
	r.With(read).Get("/logs/requests", httpx.Wrap(h.listRequests))
}

type auditDTO struct {
	ID        int64           `json:"id"`
	ActorID   *uuid.UUID      `json:"actor_id"`
	ActorType string          `json:"actor_type"`
	Action    string          `json:"action"`
	Entity    string          `json:"entity"`
	EntityID  string          `json:"entity_id"`
	Before    json.RawMessage `json:"before,omitempty"`
	After     json.RawMessage `json:"after,omitempty"`
	IP        string          `json:"ip"`
	RequestID string          `json:"request_id"`
	CreatedAt time.Time       `json:"created_at"`
}

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

func (h *Handler) listAudit(w http.ResponseWriter, r *http.Request) error {
	pg, err := httpx.ParsePaging(r)
	if err != nil {
		return err
	}
	qp := r.URL.Query()
	var actor *uuid.UUID
	if v := qp.Get("actor_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return httpx.Validation(map[string]string{"actor_id": "must be a valid UUID"})
		}
		actor = &id
	}
	rows, err := h.q.ListAuditLogs(r.Context(), dbgen.ListAuditLogsParams{
		Limit: int32(pg.Limit), Offset: int32(pg.Offset),
		Entity: text(qp.Get("entity")), Action: text(qp.Get("action")), ActorID: actor,
	})
	if err != nil {
		return err
	}
	total, err := h.q.CountAuditLogs(r.Context(), dbgen.CountAuditLogsParams{
		Entity: text(qp.Get("entity")), Action: text(qp.Get("action")), ActorID: actor,
	})
	if err != nil {
		return err
	}
	items := make([]auditDTO, 0, len(rows))
	for _, a := range rows {
		items = append(items, auditDTO{ID: a.ID, ActorID: a.ActorID, ActorType: a.ActorType, Action: a.Action,
			Entity: a.Entity, EntityID: a.EntityID, Before: a.Before, After: a.After, IP: a.Ip,
			RequestID: a.RequestID, CreatedAt: a.CreatedAt})
	}
	httpx.WriteJSON(w, http.StatusOK, httpx.Page[auditDTO]{Items: items, Total: total, Limit: pg.Limit, Offset: pg.Offset})
	return nil
}

type requestLogDTO struct {
	ID        int64      `json:"id"`
	RequestID string     `json:"request_id"`
	ActorID   *uuid.UUID `json:"actor_id"`
	ActorType string     `json:"actor_type"`
	Method    string     `json:"method"`
	Path      string     `json:"path"`
	Status    int32      `json:"status"`
	LatencyMS int32      `json:"latency_ms"`
	IP        string     `json:"ip"`
	CreatedAt time.Time  `json:"created_at"`
}

func (h *Handler) listRequests(w http.ResponseWriter, r *http.Request) error {
	pg, err := httpx.ParsePaging(r)
	if err != nil {
		return err
	}
	qp := r.URL.Query()
	var minStatus pgtype.Int4
	if v := qp.Get("status_min"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 100 || n > 599 {
			return httpx.Validation(map[string]string{"status_min": "must be an HTTP status between 100 and 599"})
		}
		minStatus = pgtype.Int4{Int32: int32(n), Valid: true} // #nosec G109 G115 -- n is range-checked to 100..599 above
	}
	rows, err := h.q.ListRequestLogs(r.Context(), dbgen.ListRequestLogsParams{
		Limit: int32(pg.Limit), Offset: int32(pg.Offset), StatusMin: minStatus, Path: text(qp.Get("path")),
	})
	if err != nil {
		return err
	}
	total, err := h.q.CountRequestLogs(r.Context(), dbgen.CountRequestLogsParams{StatusMin: minStatus, Path: text(qp.Get("path"))})
	if err != nil {
		return err
	}
	items := make([]requestLogDTO, 0, len(rows))
	for _, l := range rows {
		items = append(items, requestLogDTO{ID: l.ID, RequestID: l.RequestID, ActorID: l.ActorID, ActorType: l.ActorType,
			Method: l.Method, Path: l.Path, Status: l.Status, LatencyMS: l.LatencyMs, IP: l.Ip, CreatedAt: l.CreatedAt})
	}
	httpx.WriteJSON(w, http.StatusOK, httpx.Page[requestLogDTO]{Items: items, Total: total, Limit: pg.Limit, Offset: pg.Offset})
	return nil
}
