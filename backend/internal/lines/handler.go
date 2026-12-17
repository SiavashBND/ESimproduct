package lines

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/siavashbnd/esimproduct/backend/internal/operations"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/dbgen"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/httpx"
)

// Handler serves /lines and /esim.
type Handler struct{ svc *Service }

// NewHandler creates the handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Routes registers the routes with permission guards.
func (h *Handler) Routes(r chi.Router, read, write func(http.Handler) http.Handler) {
	r.With(read).Get("/lines", httpx.Wrap(h.list))
	r.With(write).Post("/lines", httpx.Wrap(h.create))
	r.With(read).Get("/lines/{id}", httpx.Wrap(h.get))
	r.With(write).Patch("/lines/{id}", httpx.Wrap(h.update))
	r.With(write).Post("/lines/{id}/sync", httpx.Wrap(h.syncLine))
	r.With(read).Get("/esim/profiles", httpx.Wrap(h.listProfiles))
	r.With(read).Get("/esim/profiles/{id}", httpx.Wrap(h.getProfile))
	r.With(write).Post("/esim/profiles/{id}/sync", httpx.Wrap(h.syncProfile))
}

func optUUID(r *http.Request, key string) (*uuid.UUID, error) {
	v := r.URL.Query().Get(key)
	if v == "" {
		return nil, nil
	}
	id, err := uuid.Parse(v)
	if err != nil {
		return nil, httpx.Validation(map[string]string{key: "must be a valid UUID"})
	}
	return &id, nil
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) error {
	pg, err := httpx.ParsePaging(r)
	if err != nil {
		return err
	}
	qp := r.URL.Query()
	f := ListFilter{Status: qp.Get("status"), Type: qp.Get("type"), Search: qp.Get("q"), Limit: pg.Limit, Offset: pg.Offset}
	d := map[string]string{}
	if f.Status != "" && !lineStatuses[f.Status] {
		d["status"] = "must be one of inactive, active, suspended, expired, terminated"
	}
	if f.Type != "" && !lineTypes[f.Type] {
		d["type"] = "must be physical or esim"
	}
	if v := qp.Get("expiring_days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 365 {
			d["expiring_days"] = "must be an integer between 1 and 365"
		} else {
			f.ExpiringDays = &n
		}
	}
	if f.OperatorID, err = optUUID(r, "operator_id"); err != nil {
		d["operator_id"] = "must be a valid UUID"
	}
	if f.AssignedUserID, err = optUUID(r, "assigned_user_id"); err != nil {
		d["assigned_user_id"] = "must be a valid UUID"
	}
	if len(d) > 0 {
		return httpx.Validation(d)
	}
	items, total, err := h.svc.List(r.Context(), f)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, httpx.Page[Line]{Items: items, Total: total, Limit: pg.Limit, Offset: pg.Offset})
	return nil
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) error {
	var in CreateInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	l, err := h.svc.Create(r.Context(), in)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusCreated, l)
	return nil
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	l, err := h.svc.Get(r.Context(), id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, l)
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
	l, err := h.svc.Update(r.Context(), id, in)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, l)
	return nil
}

func writeOp(w http.ResponseWriter, op dbgen.Operation, replayed bool) {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"operation": operations.ToDTO(op), "replayed": replayed})
}

// syncLine / syncProfile return 200 even when the provider fails; the outcome is inside the operation.
func (h *Handler) syncLine(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	op, replayed, err := h.svc.SyncLineOperation(r.Context(), id, r.Header.Get("Idempotency-Key"))
	if err != nil {
		return err
	}
	writeOp(w, op, replayed)
	return nil
}

func (h *Handler) syncProfile(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	op, replayed, err := h.svc.SyncOperation(r.Context(), id, r.Header.Get("Idempotency-Key"))
	if err != nil {
		return err
	}
	writeOp(w, op, replayed)
	return nil
}

func (h *Handler) listProfiles(w http.ResponseWriter, r *http.Request) error {
	pg, err := httpx.ParsePaging(r)
	if err != nil {
		return err
	}
	qp := r.URL.Query()
	switch qp.Get("state") {
	case "", StateUnknown, StateAvailable, StateActive, StateSuspended, StateExpired:
	default:
		return httpx.Validation(map[string]string{"state": "must be one of unknown, available, active, suspended, expired"})
	}
	items, total, err := h.svc.ListProfiles(r.Context(), ProfileFilter{State: qp.Get("state"), Provider: qp.Get("provider"), Limit: pg.Limit, Offset: pg.Offset})
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, httpx.Page[Profile]{Items: items, Total: total, Limit: pg.Limit, Offset: pg.Offset})
	return nil
}

func (h *Handler) getProfile(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	p, err := h.svc.GetProfile(r.Context(), id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, p)
	return nil
}
