// Package apiclients manages API keys used by external software.
package apiclients

import (
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/siavashbnd/esimproduct/backend/internal/audit"
	"github.com/siavashbnd/esimproduct/backend/internal/auth"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/dbgen"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/httpx"
)

// Handler serves /api-clients.
type Handler struct {
	q     *dbgen.Queries
	audit *audit.Recorder
}

// NewHandler creates the handler.
func NewHandler(pool *pgxpool.Pool, rec *audit.Recorder) *Handler {
	return &Handler{q: dbgen.New(pool), audit: rec}
}

// Routes registers the routes with permission guards.
func (h *Handler) Routes(r chi.Router, read, write func(http.Handler) http.Handler) {
	r.With(read).Get("/api-clients", httpx.Wrap(h.list))
	r.With(write).Post("/api-clients", httpx.Wrap(h.create))
	r.With(write).Delete("/api-clients/{id}", httpx.Wrap(h.revoke))
}

type clientDTO struct {
	ID         uuid.UUID  `json:"id"`
	Name       string     `json:"name"`
	KeyPrefix  string     `json:"key_prefix"`
	Scopes     []string   `json:"scopes"`
	RateLimit  int32      `json:"rate_limit"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
}

func toDTO(c dbgen.ApiClient) clientDTO {
	sc := c.Scopes
	if sc == nil {
		sc = []string{}
	}
	return clientDTO{ID: c.ID, Name: c.Name, KeyPrefix: c.KeyPrefix, Scopes: sc, RateLimit: c.RateLimit,
		CreatedAt: c.CreatedAt, LastUsedAt: c.LastUsedAt, RevokedAt: c.RevokedAt}
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) error {
	pg, err := httpx.ParsePaging(r)
	if err != nil {
		return err
	}
	rows, err := h.q.ListAPIClients(r.Context(), dbgen.ListAPIClientsParams{Limit: int32(pg.Limit), Offset: int32(pg.Offset)})
	if err != nil {
		return err
	}
	total, err := h.q.CountAPIClients(r.Context())
	if err != nil {
		return err
	}
	items := make([]clientDTO, 0, len(rows))
	for _, c := range rows {
		items = append(items, toDTO(c))
	}
	httpx.WriteJSON(w, http.StatusOK, httpx.Page[clientDTO]{Items: items, Total: total, Limit: pg.Limit, Offset: pg.Offset})
	return nil
}

type createRequest struct {
	Name      string   `json:"name"`
	Scopes    []string `json:"scopes"`
	RateLimit int      `json:"rate_limit"`
}

type createResponse struct {
	clientDTO
	APIKey string `json:"api_key"` // shown exactly once
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) error {
	var in createRequest
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	details := map[string]string{}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 100 {
		details["name"] = "is required and must be at most 100 characters"
	}
	if in.RateLimit == 0 {
		in.RateLimit = 120
	}
	if in.RateLimit < 1 || in.RateLimit > 100000 {
		details["rate_limit"] = "must be between 1 and 100000 requests per minute"
	}
	if len(in.Scopes) == 0 {
		details["scopes"] = "at least one scope is required"
	}
	for _, sc := range in.Scopes {
		ok, err := h.q.PermissionCodeExists(r.Context(), sc)
		if err != nil {
			return err
		}
		if !ok {
			details["scopes"] = "unknown scope: " + sc
			break
		}
	}
	if len(details) > 0 {
		return httpx.Validation(details)
	}
	key, prefix, hash, err := auth.NewAPIKey()
	if err != nil {
		return err
	}
	var createdBy *uuid.UUID
	if m := httpx.MetaFrom(r.Context()); m.ActorType == "user" {
		createdBy = m.ActorID
	}
	c, err := h.q.CreateAPIClient(r.Context(), dbgen.CreateAPIClientParams{
		Name: in.Name, KeyPrefix: prefix, KeyHash: hash, Scopes: in.Scopes, RateLimit: int32(in.RateLimit), CreatedBy: createdBy})
	if err != nil {
		return err
	}
	_ = h.audit.Record(r.Context(), audit.Entry{Action: "api_client.create", Entity: "api_client", EntityID: c.ID.String(), After: toDTO(c)})
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusCreated, createResponse{clientDTO: toDTO(c), APIKey: key})
	return nil
}

func (h *Handler) revoke(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	c, err := h.q.RevokeAPIClient(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NewError(http.StatusNotFound, "API_CLIENT_NOT_FOUND", "API client not found or already revoked")
	}
	if err != nil {
		return err
	}
	_ = h.audit.Record(r.Context(), audit.Entry{Action: "api_client.revoke", Entity: "api_client", EntityID: c.ID.String()})
	w.WriteHeader(http.StatusNoContent)
	return nil
}
