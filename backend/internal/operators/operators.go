// Package operators manages mobile network operators referenced by SIM lines.
package operators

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

var (
	countryRe = regexp.MustCompile(`^[A-Za-z]{2}$`)
	mccMncRe  = regexp.MustCompile(`^\d{5,6}$`)

	errNotFound = httpx.NewError(http.StatusNotFound, "OPERATOR_NOT_FOUND", "Operator not found")
	errExists   = httpx.Conflict("OPERATOR_EXISTS", "An operator with this name or MCC/MNC already exists")
)

// Handler serves /operators.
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
	r.With(read).Get("/operators", httpx.Wrap(h.list))
	r.With(write).Post("/operators", httpx.Wrap(h.create))
	r.With(read).Get("/operators/{id}", httpx.Wrap(h.get))
	r.With(write).Patch("/operators/{id}", httpx.Wrap(h.update))
}

type dto struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Country   string    `json:"country"`
	MccMnc    string    `json:"mcc_mnc"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func toDTO(o dbgen.Operator) dto {
	return dto{ID: o.ID, Name: o.Name, Country: o.Country, MccMnc: o.MccMnc, CreatedAt: o.CreatedAt, UpdatedAt: o.UpdatedAt}
}

func isUnique(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

// normMccMnc strips spaces/hyphens ("432 11" -> "43211").
func normMccMnc(s string) string {
	return strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(s))
}

func validate(d map[string]string, name, country, mccmnc *string) {
	if name != nil && (strings.TrimSpace(*name) == "" || utf8.RuneCountInString(*name) > 100) {
		d["name"] = "is required and must be at most 100 characters"
	}
	if country != nil && *country != "" && !countryRe.MatchString(*country) {
		d["country"] = "must be a 2-letter ISO country code such as IR"
	}
	if mccmnc != nil && *mccmnc != "" && !mccMncRe.MatchString(*mccmnc) {
		d["mcc_mnc"] = "must be 5 or 6 digits (MCC + MNC), e.g. 43211"
	}
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) error {
	pg, err := httpx.ParsePaging(r)
	if err != nil {
		return err
	}
	qs := r.URL.Query().Get("q")
	s := pgtype.Text{String: qs, Valid: qs != ""}
	rows, err := h.q.ListOperators(r.Context(), dbgen.ListOperatorsParams{Limit: int32(pg.Limit), Offset: int32(pg.Offset), Search: s})
	if err != nil {
		return err
	}
	total, err := h.q.CountOperators(r.Context(), s)
	if err != nil {
		return err
	}
	items := make([]dto, len(rows))
	for i, o := range rows {
		items[i] = toDTO(o)
	}
	httpx.WriteJSON(w, http.StatusOK, httpx.Page[dto]{Items: items, Total: total, Limit: pg.Limit, Offset: pg.Offset})
	return nil
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name    string `json:"name"`
		Country string `json:"country"`
		MccMnc  string `json:"mcc_mnc"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	in.Name, in.MccMnc = strings.TrimSpace(in.Name), normMccMnc(in.MccMnc)
	d := map[string]string{}
	validate(d, &in.Name, &in.Country, &in.MccMnc)
	if len(d) > 0 {
		return httpx.Validation(d)
	}
	o, err := h.q.CreateOperator(r.Context(), dbgen.CreateOperatorParams{Name: in.Name, Upper: in.Country, MccMnc: in.MccMnc})
	if isUnique(err) {
		return errExists
	}
	if err != nil {
		return err
	}
	_ = h.audit.Record(r.Context(), audit.Entry{Action: "operator.create", Entity: "operator", EntityID: o.ID.String(), After: toDTO(o)})
	httpx.WriteJSON(w, http.StatusCreated, toDTO(o))
	return nil
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.ParseUUID(chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	o, err := h.q.GetOperator(r.Context(), id)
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
		Name    *string `json:"name"`
		Country *string `json:"country"`
		MccMnc  *string `json:"mcc_mnc"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.MccMnc != nil {
		v := normMccMnc(*in.MccMnc)
		in.MccMnc = &v
	}
	d := map[string]string{}
	validate(d, in.Name, in.Country, in.MccMnc)
	if len(d) > 0 {
		return httpx.Validation(d)
	}
	before, err := h.q.GetOperator(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		return errNotFound
	}
	if err != nil {
		return err
	}
	p := dbgen.UpdateOperatorParams{ID: id}
	if in.Name != nil {
		p.Name = pgtype.Text{String: strings.TrimSpace(*in.Name), Valid: true}
	}
	if in.Country != nil {
		p.Country = pgtype.Text{String: *in.Country, Valid: true}
	}
	if in.MccMnc != nil {
		p.MccMnc = pgtype.Text{String: *in.MccMnc, Valid: true}
	}
	o, err := h.q.UpdateOperator(r.Context(), p)
	if isUnique(err) {
		return errExists
	}
	if err != nil {
		return err
	}
	_ = h.audit.Record(r.Context(), audit.Entry{Action: "operator.update", Entity: "operator", EntityID: id.String(), Before: toDTO(before), After: toDTO(o)})
	httpx.WriteJSON(w, http.StatusOK, toDTO(o))
	return nil
}
