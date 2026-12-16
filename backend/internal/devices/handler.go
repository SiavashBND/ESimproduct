package devices

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/siavashbnd/esimproduct/backend/internal/auth"
	"github.com/siavashbnd/esimproduct/backend/internal/operations"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/httpx"
)

// Handler serves /devices.
type Handler struct{ svc *Service }

// NewHandler creates the handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Routes registers the routes with permission guards.
func (h *Handler) Routes(r chi.Router, read, write func(http.Handler) http.Handler) {
	r.With(read).Get("/devices", httpx.Wrap(h.list))
	r.With(write).Post("/devices", httpx.Wrap(h.create))
	r.With(read).Get("/devices/{id}", httpx.Wrap(h.get))
	r.With(write).Patch("/devices/{id}", httpx.Wrap(h.update))
	r.With(write).Delete("/devices/{id}", httpx.Wrap(h.delete))
	r.With(read).Get("/devices/{id}/status", httpx.Wrap(h.status))
	r.With(read).Get("/devices/{id}/ports", httpx.Wrap(h.ports))
	r.With(read).Get("/devices/{id}/events", httpx.Wrap(h.events))
	r.With(write).Post("/devices/{id}/sync", httpx.Wrap(h.sync))
}

// seesAddress: device network addresses are visible only to callers who may manage devices.
func seesAddress(r *http.Request) bool {
	p, ok := auth.PrincipalFrom(r.Context())
	return ok && p.Can("devices:write")
}

func idParam(r *http.Request) (uuid.UUID, error) {
	u, err := httpx.ParseUUID(chi.URLParam(r, "id"))
	return u, err
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) error {
	pg, err := httpx.ParsePaging(r)
	if err != nil {
		return err
	}
	qp := r.URL.Query()
	switch qp.Get("status") {
	case "", "unknown", "online", "offline":
	default:
		return httpx.Validation(map[string]string{"status": "must be one of unknown, online, offline"})
	}
	items, total, err := h.svc.List(r.Context(), ListFilter{Search: qp.Get("q"), Status: qp.Get("status"), Limit: pg.Limit, Offset: pg.Offset}, seesAddress(r))
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, httpx.Page[Device]{Items: items, Total: total, Limit: pg.Limit, Offset: pg.Offset})
	return nil
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) error {
	var in CreateInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	d, err := h.svc.Create(r.Context(), in, true)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusCreated, d)
	return nil
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	d, err := h.svc.Get(r.Context(), id, seesAddress(r))
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, d)
	return nil
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	var in UpdateInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	d, err := h.svc.Update(r.Context(), id, in, true)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, d)
	return nil
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	if err := h.svc.Delete(r.Context(), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *Handler) status(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	s, err := h.svc.GetStatus(r.Context(), id, seesAddress(r))
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, s)
	return nil
}

func (h *Handler) ports(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	p, err := h.svc.ListPorts(r.Context(), id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": p})
	return nil
}

func (h *Handler) events(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	pg, err := httpx.ParsePaging(r)
	if err != nil {
		return err
	}
	qp := r.URL.Query()
	switch qp.Get("severity") {
	case "", "info", "warning", "error":
	default:
		return httpx.Validation(map[string]string{"severity": "must be one of info, warning, error"})
	}
	items, total, err := h.svc.ListEvents(r.Context(), id, EventFilter{Type: qp.Get("type"), Severity: qp.Get("severity"), Limit: pg.Limit, Offset: pg.Offset})
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, httpx.Page[Event]{Items: items, Total: total, Limit: pg.Limit, Offset: pg.Offset})
	return nil
}

// sync runs a manual sync as an idempotent operation. The HTTP status is 200 even when the
// device is unreachable: the outcome (succeeded/failed, error text) is inside the operation.
func (h *Handler) sync(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r)
	if err != nil {
		return err
	}
	op, replayed, err := h.svc.SyncOperation(r.Context(), id, r.Header.Get("Idempotency-Key"))
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"operation": operations.ToDTO(op), "replayed": replayed})
	return nil
}
