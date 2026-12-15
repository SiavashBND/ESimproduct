// Package organizations manages the organizations that own services.
package organizations

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/siavashbnd/esimproduct/backend/internal/audit"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/dbgen"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/httpx"
)

var domainRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

var (
	errNotFound  = httpx.NewError(http.StatusNotFound, "ORGANIZATION_NOT_FOUND", "Organization not found")
	errNameTaken = httpx.Conflict("ORGANIZATION_EXISTS", "An organization with this name already exists")
)

// Handler serves /organizations.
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
	r.With(read).Get("/organizations", httpx.Wrap(h.list))
	r.With(write).Post("/organizations", httpx.Wrap(h.create))
	r.With(read).Get("/organizations/{id}", httpx.Wrap(h.get))
	r.With(write).Patch("/organizations/{id}", httpx.Wrap(h.update))
}

type dto struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Domain    string    `json:"domain"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func toDTO(o dbgen.Organization) dto {
	return dto{ID: o.ID, Name: o.Name, Domain: o.Domain, CreatedAt: o.CreatedAt, UpdatedAt: o.UpdatedAt}
}

func isUnique(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

func validName(n string) bool   { return n != "" && utf8.RuneCountInString(n) <= 120 }
func validDomain(d string) bool { return d == "" || (len(d) <= 253 && domainRe.MatchString(d)) }

func (h *Handler) list(w http.ResponseWriter, r *http.Request) error {
	pg, err := httpx.ParsePaging(r)
	if err != nil {
		return err
	}
	qs := r.URL.Query().Get("q")
	q := pgtype.Text{String: qs, Valid: qs != ""}
	rows, err := h.q.ListOrganizations(r.Context(), dbgen.ListOrganizationsParams{Limit: int32(pg.Limit), Offset: int32(pg.Offset), Search: q})
	if err != nil {
		return err
	}
	total, err := h.q.CountOrganizations(r.Context(), q)
	if err != nil {
		return err
	}
	items := make([]dto, 0, len(rows))
	for _, o := range rows {
		items = append(items, toDTO(o))
	}
	httpx.WriteJSON(w, http.StatusOK, httpx.Page[dto]{Items: items, Total: total, Limit: pg.Limit, Offset: pg.Offset})
	return nil
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name   string `json:"name"`
		Domain string `json:"domain"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	in.Name, in.Domain = strings.TrimSpace(in.Name), strings.ToLower(strings.TrimSpace(in.Domain))
	details := map[string]string{}
	if !validName(in.Name) {
		details["name"] = "is required and must be at most 120 characters"
	}
	if !validDomain(in.Domain) {
		details["domain"] = "must be a valid domain name such as example.com"
	}
	if len(details) > 0 {
		return httpx.Validation(details)
	}
	o, err := h.q.CreateOrganization(r.Context(), dbgen.CreateOrganizationParams{Name: in.Name, Lower: in.Domain})
	if isUnique(err) {
		return errNameTaken
	}
	if err != nil {
		return err
	}
	_ = h.audit.Record(r.Context(), audit.Entry{Action: "organization.create", Entity: "organization", EntityID: o.ID.String(), After: toDTO(o)})
	httpx.WriteJSON(w, http.StatusCreated, toDTO(o))
	return nil
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	o, err := h.q.GetOrganization(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		return errNotFound
	}
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, toDTO(o))
	return nil
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	var in struct {
		Name   *string `json:"name"`
		Domain *string `json:"domain"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	p := dbgen.UpdateOrganizationParams{ID: id}
	details := map[string]string{}
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if !validName(n) {
			details["name"] = "is required and must be at most 120 characters"
		}
		p.Name = pgtype.Text{String: n, Valid: true}
	}
	if in.Domain != nil {
		d := strings.ToLower(strings.TrimSpace(*in.Domain))
		if !validDomain(d) {
			details["domain"] = "must be a valid domain name such as example.com"
		}
		p.Domain = pgtype.Text{String: d, Valid: true}
	}
	if len(details) > 0 {
		return httpx.Validation(details)
	}
	before, err := h.q.GetOrganization(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		return errNotFound
	}
	if err != nil {
		return err
	}
	o, err := h.q.UpdateOrganization(r.Context(), p)
	if isUnique(err) {
		return errNameTaken
	}
	if err != nil {
		return err
	}
	_ = h.audit.Record(r.Context(), audit.Entry{Action: "organization.update", Entity: "organization", EntityID: id.String(), Before: toDTO(before), After: toDTO(o)})
	httpx.WriteJSON(w, http.StatusOK, toDTO(o))
	return nil
}
