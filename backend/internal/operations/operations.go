// Package operations exposes the read API over the operations table, which
// tracks every call that changes state in an external system (GoIP, eSIM
// provider, Google Workspace) and guards against duplicate execution through
// a unique idempotency key.
package operations

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/siavashbnd/esimproduct/backend/internal/platform/dbgen"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/httpx"
)

// Handler serves /operations.
type Handler struct{ q *dbgen.Queries }

// NewHandler creates the handler.
func NewHandler(pool *pgxpool.Pool) *Handler { return &Handler{q: dbgen.New(pool)} }

// Routes registers the routes; read guards them.
func (h *Handler) Routes(r chi.Router, read func(http.Handler) http.Handler) {
	r.With(read).Get("/operations", httpx.Wrap(h.list))
	r.With(read).Get("/operations/{id}", httpx.Wrap(h.get))
}

// DTO is the API representation of an operation.
type DTO struct {
	ID             uuid.UUID       `json:"id"`
	Kind           string          `json:"kind"`
	Target         string          `json:"target"`
	IdempotencyKey *string         `json:"idempotency_key"`
	Status         string          `json:"status"`
	Attempts       int32           `json:"attempts"`
	Result         json.RawMessage `json:"result,omitempty"`
	Error          *string         `json:"error"`
	CreatedAt      time.Time       `json:"created_at"`
	FinishedAt     *time.Time      `json:"finished_at"`
}

// ToDTO converts a row to its API representation.
func ToDTO(o dbgen.Operation) DTO {
	return DTO{ID: o.ID, Kind: o.Kind, Target: o.Target, IdempotencyKey: strPtr(o.IdempotencyKey), Status: o.Status,
		Attempts: o.Attempts, Result: o.Result, Error: strPtr(o.Error), CreatedAt: o.CreatedAt, FinishedAt: o.FinishedAt}
}

func strPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

func (h *Handler) list(w http.ResponseWriter, r *http.Request) error {
	pg, err := httpx.ParsePaging(r)
	if err != nil {
		return err
	}
	qp := r.URL.Query()
	status := qp.Get("status")
	switch status {
	case "", "pending", "running", "succeeded", "failed":
	default:
		return httpx.Validation(map[string]string{"status": "must be one of pending, running, succeeded, failed"})
	}
	rows, err := h.q.ListOperations(r.Context(), dbgen.ListOperationsParams{
		Limit: int32(pg.Limit), Offset: int32(pg.Offset), Kind: text(qp.Get("kind")), Status: text(status)})
	if err != nil {
		return err
	}
	total, err := h.q.CountOperations(r.Context(), dbgen.CountOperationsParams{Kind: text(qp.Get("kind")), Status: text(status)})
	if err != nil {
		return err
	}
	items := make([]DTO, 0, len(rows))
	for _, o := range rows {
		items = append(items, ToDTO(o))
	}
	httpx.WriteJSON(w, http.StatusOK, httpx.Page[DTO]{Items: items, Total: total, Limit: pg.Limit, Offset: pg.Offset})
	return nil
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	o, err := h.q.GetOperation(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NewError(http.StatusNotFound, "OPERATION_NOT_FOUND", "Operation not found")
	}
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, ToDTO(o))
	return nil
}
