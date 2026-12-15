// Package roles exposes the read-only RBAC catalogue (roles and permissions).
package roles

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/siavashbnd/esimproduct/backend/internal/platform/dbgen"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/httpx"
)

// Handler serves /roles and /permissions.
type Handler struct{ q *dbgen.Queries }

// NewHandler creates the handler.
func NewHandler(pool *pgxpool.Pool) *Handler { return &Handler{q: dbgen.New(pool)} }

// Routes registers the routes; read guards them.
func (h *Handler) Routes(r chi.Router, read func(http.Handler) http.Handler) {
	r.With(read).Get("/roles", httpx.Wrap(h.roles))
	r.With(read).Get("/permissions", httpx.Wrap(h.permissions))
}

type roleDTO struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
}

func (h *Handler) roles(w http.ResponseWriter, r *http.Request) error {
	rs, err := h.q.ListRoles(r.Context())
	if err != nil {
		return err
	}
	rp, err := h.q.ListRolePermissionCodes(r.Context())
	if err != nil {
		return err
	}
	perms := map[string][]string{}
	for _, x := range rp {
		perms[x.RoleName] = append(perms[x.RoleName], x.PermissionCode)
	}
	items := make([]roleDTO, 0, len(rs))
	for _, ro := range rs {
		p := perms[ro.Name]
		if p == nil {
			p = []string{}
		}
		items = append(items, roleDTO{Name: ro.Name, Description: ro.Description, Permissions: p})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
	return nil
}

func (h *Handler) permissions(w http.ResponseWriter, r *http.Request) error {
	ps, err := h.q.ListPermissions(r.Context())
	if err != nil {
		return err
	}
	type dto struct {
		Code        string `json:"code"`
		Description string `json:"description"`
	}
	items := make([]dto, 0, len(ps))
	for _, p := range ps {
		items = append(items, dto{Code: p.Code, Description: p.Description})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
	return nil
}
