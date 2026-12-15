package users

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/siavashbnd/esimproduct/backend/internal/platform/httpx"
)

// Handler serves /users.
type Handler struct{ svc *Service }

// NewHandler creates the handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Routes registers the routes with the given permission guards.
func (h *Handler) Routes(r chi.Router, read, write func(http.Handler) http.Handler) {
	r.With(read).Get("/users", httpx.Wrap(h.list))
	r.With(write).Post("/users", httpx.Wrap(h.create))
	r.With(read).Get("/users/{id}", httpx.Wrap(h.get))
	r.With(write).Patch("/users/{id}", httpx.Wrap(h.update))
	r.With(write).Post("/users/{id}/roles", httpx.Wrap(h.setRoles))
	r.With(read).Get("/users/{id}/services", httpx.Wrap(h.services))
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) error {
	pg, err := httpx.ParsePaging(r)
	if err != nil {
		return err
	}
	status := r.URL.Query().Get("status")
	if status != "" && status != "active" && status != "disabled" {
		return httpx.Validation(map[string]string{"status": "must be active or disabled"})
	}
	items, total, err := h.svc.List(r.Context(), ListFilter{Q: r.URL.Query().Get("q"), Status: status, Limit: pg.Limit, Offset: pg.Offset})
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, httpx.Page[User]{Items: items, Total: total, Limit: pg.Limit, Offset: pg.Offset})
	return nil
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) error {
	var in CreateInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	u, err := h.svc.Create(r.Context(), in)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusCreated, u)
	return nil
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	u, err := h.svc.Get(r.Context(), id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, u)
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
	u, err := h.svc.Update(r.Context(), id, in)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, u)
	return nil
}

func (h *Handler) setRoles(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	var in struct {
		Roles []string `json:"roles"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	u, err := h.svc.SetRoles(r.Context(), id, in.Roles)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, u)
	return nil
}

// services lists the services (lines, mailboxes, devices) assigned to a user.
// Later phases contribute entries; in phase 1 the list is always empty.
func (h *Handler) services(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	if _, err := h.svc.Get(r.Context(), id); err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": []any{}})
	return nil
}
