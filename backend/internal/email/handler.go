package email

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/siavashbnd/esimproduct/backend/internal/operations"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/dbgen"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/httpx"
)

// Handler serves /email.
type Handler struct{ svc *Service }

// NewHandler creates the handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Routes registers the routes with permission guards.
func (h *Handler) Routes(r chi.Router, read, write func(http.Handler) http.Handler) {
	r.With(read).Get("/email/accounts", httpx.Wrap(h.list))
	r.With(write).Post("/email/accounts", httpx.Wrap(h.create))
	r.With(read).Get("/email/accounts/{id}", httpx.Wrap(h.get))
	r.With(write).Patch("/email/accounts/{id}", httpx.Wrap(h.update))
	r.With(write).Post("/email/accounts/{id}/suspend", httpx.Wrap(h.suspend(true)))
	r.With(write).Post("/email/accounts/{id}/activate", httpx.Wrap(h.suspend(false)))
	r.With(write).Post("/email/sync", httpx.Wrap(h.sync))
}

func optUUID(r *http.Request, key string, d map[string]string) *uuid.UUID {
	v := r.URL.Query().Get(key)
	if v == "" {
		return nil
	}
	id, err := uuid.Parse(v)
	if err != nil {
		d[key] = "must be a valid UUID"
		return nil
	}
	return &id
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) error {
	pg, err := httpx.ParsePaging(r)
	if err != nil {
		return err
	}
	qp := r.URL.Query()
	d := map[string]string{}
	f := ListFilter{Status: qp.Get("status"), Search: qp.Get("q"), Limit: pg.Limit, Offset: pg.Offset}
	switch f.Status {
	case "", "pending", "active", "suspended", "missing":
	default:
		d["status"] = "must be one of pending, active, suspended, missing"
	}
	f.OrganizationID = optUUID(r, "organization_id", d)
	f.UserID = optUUID(r, "user_id", d)
	if len(d) > 0 {
		return httpx.Validation(d)
	}
	items, total, err := h.svc.List(r.Context(), f)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, httpx.Page[Account]{Items: items, Total: total, Limit: pg.Limit, Offset: pg.Offset})
	return nil
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	a, err := h.svc.Get(r.Context(), id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, a)
	return nil
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	var in UpdateInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	a, err := h.svc.Update(r.Context(), id, in)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, a)
	return nil
}

func writeOp(w http.ResponseWriter, status int, op dbgen.Operation, replayed bool, extra map[string]any) {
	body := map[string]any{"operation": operations.ToDTO(op), "replayed": replayed}
	for k, v := range extra {
		body[k] = v
	}
	httpx.WriteJSON(w, status, body)
}

// create returns 201 with the account and a one-time initial_password on success. A provider
// failure is reported with HTTP 200 and operation.status = failed.
func (h *Handler) create(w http.ResponseWriter, r *http.Request) error {
	var in CreateInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	res, err := h.svc.CreateOperation(r.Context(), in, r.Header.Get("Idempotency-Key"))
	if err != nil {
		return err
	}
	if res.Account == nil {
		writeOp(w, http.StatusOK, res.Operation, res.Replayed, nil)
		return nil
	}
	w.Header().Set("Cache-Control", "no-store")
	writeOp(w, http.StatusCreated, res.Operation, false, map[string]any{"account": res.Account, "initial_password": res.InitialPassword})
	return nil
}

func (h *Handler) suspend(suspend bool) httpx.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := httpx.ParseUUID(chi.URLParam(r, "id"))
		if err != nil {
			return err
		}
		op, replayed, err := h.svc.SuspendedOperation(r.Context(), id, suspend, r.Header.Get("Idempotency-Key"))
		if err != nil {
			return err
		}
		writeOp(w, http.StatusOK, op, replayed, nil)
		return nil
	}
}

func (h *Handler) sync(w http.ResponseWriter, r *http.Request) error {
	op, replayed, err := h.svc.SyncOperation(r.Context(), r.Header.Get("Idempotency-Key"))
	if err != nil {
		return err
	}
	writeOp(w, http.StatusOK, op, replayed, nil)
	return nil
}
