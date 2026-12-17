package lines

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/siavashbnd/esimproduct/backend/internal/audit"
	"github.com/siavashbnd/esimproduct/backend/internal/operations"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/dbgen"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/httpx"
)

// Domain errors.
var (
	ErrNotFound       = httpx.NewError(404, "LINE_NOT_FOUND", "Line not found")
	ErrProfileMissing = httpx.NewError(404, "ESIM_PROFILE_NOT_FOUND", "eSIM profile not found")
	ErrExists         = httpx.Conflict("LINE_EXISTS", "A line with this number, ICCID or provider profile already exists")
	ErrPortOccupied   = httpx.Conflict("PORT_OCCUPIED", "This device port is already assigned to another line")
	ErrNotESim        = httpx.Conflict("LINE_NOT_ESIM", "Only eSIM lines have a provider profile to sync")
)

var (
	msisdnRe = regexp.MustCompile(`^\+[1-9]\d{6,14}$`)
	iccidRe  = regexp.MustCompile(`^\d{18,22}$`)
)

var (
	lineStatuses = map[string]bool{"inactive": true, "active": true, "suspended": true, "expired": true, "terminated": true}
	lineTypes    = map[string]bool{"physical": true, "esim": true}
)

// Options tune background behaviour.
type Options struct {
	SyncTimeout time.Duration // budget for one provider call
	WarnDays    int           // warn when a line expires within this many days
}

// Service implements line use-cases.
type Service struct {
	pool      *pgxpool.Pool
	q         *dbgen.Queries
	providers ProviderRegistry
	audit     *audit.Recorder
	ops       *operations.Store
	opt       Options
	log       *slog.Logger
	now       func() time.Time
	locks     sync.Map // profile id -> *sync.Mutex
}

// NewService creates the service.
func NewService(pool *pgxpool.Pool, providers ProviderRegistry, rec *audit.Recorder, ops *operations.Store, opt Options, log *slog.Logger) *Service {
	if opt.SyncTimeout <= 0 {
		opt.SyncTimeout = 15 * time.Second
	}
	if opt.WarnDays <= 0 {
		opt.WarnDays = 7
	}
	return &Service{pool: pool, q: dbgen.New(pool), providers: providers, audit: rec, ops: ops, opt: opt, log: log, now: time.Now}
}

// PortRef identifies a device port.
type PortRef struct {
	DeviceID uuid.UUID `json:"device_id"`
	PortNo   int       `json:"port_no"`
}

// Line is the API representation of a SIM/eSIM line.
type Line struct {
	ID             uuid.UUID  `json:"id"`
	MSISDN         *string    `json:"msisdn"`
	ICCID          *string    `json:"iccid"`
	Type           string     `json:"type"`
	OperatorID     *uuid.UUID `json:"operator_id"`
	OperatorName   *string    `json:"operator_name"`
	Status         string     `json:"status"`
	ActivatedAt    *time.Time `json:"activated_at"`
	ExpiresAt      *time.Time `json:"expires_at"`
	DaysToExpiry   *int       `json:"days_to_expiry"`
	AssignedUserID *uuid.UUID `json:"assigned_user_id"`
	Port           *PortRef   `json:"port"`
	EsimProfileID  *uuid.UUID `json:"esim_profile_id,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}

func (s *Service) toLine(l dbgen.SimLine, opName pgtype.Text, dev *uuid.UUID, portNo pgtype.Int4) Line {
	out := Line{ID: l.ID, MSISDN: textPtr(l.Msisdn), ICCID: textPtr(l.Iccid), Type: l.Type, OperatorID: l.OperatorID,
		OperatorName: textPtr(opName), Status: l.Status, ActivatedAt: l.ActivatedAt, ExpiresAt: l.ExpiresAt,
		AssignedUserID: l.AssignedUserID, CreatedAt: l.CreatedAt, UpdatedAt: l.UpdatedAt}
	if l.ExpiresAt != nil {
		d := int(time.Until(*l.ExpiresAt).Hours() / 24)
		if l.ExpiresAt.Before(s.now()) {
			d = -int(s.now().Sub(*l.ExpiresAt).Hours()/24) - 1
		}
		out.DaysToExpiry = &d
	}
	if dev != nil && portNo.Valid {
		out.Port = &PortRef{DeviceID: *dev, PortNo: int(portNo.Int32)}
	}
	return out
}

// Optional distinguishes "field absent" from "explicit null" in PATCH bodies.
type Optional[T any] struct {
	Set   bool
	Null  bool
	Value T
}

// UnmarshalJSON implements json.Unmarshaler (only invoked when the field is present).
func (o *Optional[T]) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Null = true
		return nil
	}
	return json.Unmarshal(b, &o.Value)
}

// CreateInput registers a line (and, for eSIM, its provider profile).
type CreateInput struct {
	MSISDN         string     `json:"msisdn"`
	ICCID          string     `json:"iccid"`
	Type           string     `json:"type"`
	OperatorID     *uuid.UUID `json:"operator_id"`
	Status         string     `json:"status"`
	ActivatedAt    *time.Time `json:"activated_at"`
	ExpiresAt      *time.Time `json:"expires_at"`
	AssignedUserID *uuid.UUID `json:"assigned_user_id"`
	Provider       string     `json:"provider"`
	ProviderRef    string     `json:"provider_ref"`
}

// UpdateInput is a partial update. msisdn, iccid and type are immutable.
type UpdateInput struct {
	Status         *string             `json:"status"`
	OperatorID     Optional[uuid.UUID] `json:"operator_id"`
	AssignedUserID Optional[uuid.UUID] `json:"assigned_user_id"`
	ActivatedAt    Optional[time.Time] `json:"activated_at"`
	ExpiresAt      Optional[time.Time] `json:"expires_at"`
	Port           Optional[PortRef]   `json:"port"`
}

func isUnique(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

func normMSISDN(s string) string {
	s = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(strings.TrimSpace(s))
	if strings.HasPrefix(s, "00") {
		s = "+" + s[2:]
	}
	return s
}

func nullText(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

func (s *Service) withTx(ctx context.Context, fn func(q *dbgen.Queries) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(s.q.WithTx(tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// checkRefs verifies that referenced operator/user exist, with field-level errors.
func (s *Service) checkRefs(ctx context.Context, q *dbgen.Queries, d map[string]string, operatorID, userID *uuid.UUID) error {
	if operatorID != nil {
		if _, err := q.GetOperator(ctx, *operatorID); errors.Is(err, pgx.ErrNoRows) {
			d["operator_id"] = "operator does not exist"
		} else if err != nil {
			return err
		}
	}
	if userID != nil {
		if _, err := q.GetUserByID(ctx, *userID); errors.Is(err, pgx.ErrNoRows) {
			d["assigned_user_id"] = "user does not exist"
		} else if err != nil {
			return err
		}
	}
	return nil
}

// Create registers a line.
func (s *Service) Create(ctx context.Context, in CreateInput) (Line, error) {
	d := map[string]string{}
	msisdn := normMSISDN(in.MSISDN)
	iccid := strings.TrimSpace(in.ICCID)
	if msisdn == "" && iccid == "" {
		d["msisdn"] = "msisdn or iccid is required"
	}
	if msisdn != "" && !msisdnRe.MatchString(msisdn) {
		d["msisdn"] = "must be an international number such as +989121234567"
	}
	if iccid != "" && !iccidRe.MatchString(iccid) {
		d["iccid"] = "must be 18 to 22 digits"
	}
	if !lineTypes[in.Type] {
		d["type"] = "must be physical or esim"
	}
	if in.Status == "" {
		in.Status = "inactive"
	}
	if !lineStatuses[in.Status] {
		d["status"] = "must be one of inactive, active, suspended, expired, terminated"
	}
	if in.ActivatedAt != nil && in.ExpiresAt != nil && !in.ExpiresAt.After(*in.ActivatedAt) {
		d["expires_at"] = "must be after activated_at"
	}
	switch in.Type {
	case "esim":
		if _, ok := s.providers[in.Provider]; !ok {
			d["provider"] = fmt.Sprintf("unsupported provider %q (available: %s)", in.Provider, strings.Join(s.providers.Keys(), ", "))
		}
		if strings.TrimSpace(in.ProviderRef) == "" || len(in.ProviderRef) > 200 {
			d["provider_ref"] = "is required for eSIM lines (max 200 characters)"
		}
	case "physical":
		if in.Provider != "" || in.ProviderRef != "" {
			d["provider"] = "provider fields are only allowed for eSIM lines"
		}
	}
	if len(d) > 0 {
		return Line{}, httpx.Validation(d)
	}

	var out Line
	err := s.withTx(ctx, func(q *dbgen.Queries) error {
		if err := s.checkRefs(ctx, q, d, in.OperatorID, in.AssignedUserID); err != nil {
			return err
		}
		if len(d) > 0 {
			return httpx.Validation(d)
		}
		l, err := q.CreateLine(ctx, dbgen.CreateLineParams{Msisdn: nullText(msisdn), Iccid: nullText(iccid), Type: in.Type,
			OperatorID: in.OperatorID, Status: in.Status, ActivatedAt: in.ActivatedAt, ExpiresAt: in.ExpiresAt, AssignedUserID: in.AssignedUserID})
		if isUnique(err) {
			return ErrExists
		}
		if err != nil {
			return err
		}
		var profileID *uuid.UUID
		if in.Type == "esim" {
			p, err := q.CreateEsimProfile(ctx, dbgen.CreateEsimProfileParams{LineID: l.ID, Provider: in.Provider, ProviderRef: strings.TrimSpace(in.ProviderRef)})
			if isUnique(err) {
				return ErrExists
			}
			if err != nil {
				return err
			}
			profileID = &p.ID
		}
		out = s.toLine(l, pgtype.Text{}, nil, pgtype.Int4{})
		out.EsimProfileID = profileID
		return s.audit.RecordTx(ctx, q, audit.Entry{Action: "line.create", Entity: "line", EntityID: l.ID.String(), After: out})
	})
	return out, err
}

// Get returns one line (with its eSIM profile id when it has one).
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Line, error) {
	r, err := s.q.GetLineView(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Line{}, ErrNotFound
	}
	if err != nil {
		return Line{}, err
	}
	out := s.toLine(viewLine(r), r.OperatorName, r.PortDeviceID, r.PortNo)
	if p, err := s.q.GetEsimProfileByLine(ctx, id); err == nil {
		out.EsimProfileID = &p.ID
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return Line{}, err
	}
	return out, nil
}

func viewLine(r dbgen.GetLineViewRow) dbgen.SimLine {
	return dbgen.SimLine{ID: r.ID, Msisdn: r.Msisdn, Iccid: r.Iccid, Type: r.Type, OperatorID: r.OperatorID, Status: r.Status,
		ActivatedAt: r.ActivatedAt, ExpiresAt: r.ExpiresAt, AssignedUserID: r.AssignedUserID, ExpiryNotifiedAt: r.ExpiryNotifiedAt,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

// ListFilter filters the line list.
type ListFilter struct {
	Status, Type, Search string
	OperatorID           *uuid.UUID
	AssignedUserID       *uuid.UUID
	ExpiringDays         *int
	Limit, Offset        int
}

// List returns a page of lines.
func (s *Service) List(ctx context.Context, f ListFilter) ([]Line, int64, error) {
	var days pgtype.Int4
	if f.ExpiringDays != nil {
		days = pgtype.Int4{Int32: int32(*f.ExpiringDays), Valid: true}
	}
	rows, err := s.q.ListLineViews(ctx, dbgen.ListLineViewsParams{Limit: int32(f.Limit), Offset: int32(f.Offset),
		Status: nullText(f.Status), Type: nullText(f.Type), OperatorID: f.OperatorID, AssignedUserID: f.AssignedUserID,
		Search: nullText(f.Search), ExpiringDays: days})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.q.CountLines(ctx, dbgen.CountLinesParams{Status: nullText(f.Status), Type: nullText(f.Type), OperatorID: f.OperatorID,
		AssignedUserID: f.AssignedUserID, Search: nullText(f.Search), ExpiringDays: days})
	if err != nil {
		return nil, 0, err
	}
	out := make([]Line, len(rows))
	for i, r := range rows {
		out[i] = s.toLine(dbgen.SimLine{ID: r.ID, Msisdn: r.Msisdn, Iccid: r.Iccid, Type: r.Type, OperatorID: r.OperatorID, Status: r.Status,
			ActivatedAt: r.ActivatedAt, ExpiresAt: r.ExpiresAt, AssignedUserID: r.AssignedUserID, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt},
			r.OperatorName, r.PortDeviceID, r.PortNo)
	}
	return out, total, nil
}

// Update applies a partial update, including user and device-port assignment.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in UpdateInput) (Line, error) {
	d := map[string]string{}
	if in.Status != nil && !lineStatuses[*in.Status] {
		d["status"] = "must be one of inactive, active, suspended, expired, terminated"
	}
	if in.Port.Set && !in.Port.Null && in.Port.Value.PortNo < 0 {
		d["port"] = "port_no must not be negative"
	}
	if in.OperatorID.Set && !in.OperatorID.Null && in.OperatorID.Value == uuid.Nil {
		d["operator_id"] = "must be a valid UUID or null"
	}
	if len(d) > 0 {
		return Line{}, httpx.Validation(d)
	}
	err := s.withTx(ctx, func(q *dbgen.Queries) error {
		before, err := q.GetLineView(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		var op, usr *uuid.UUID
		if in.OperatorID.Set && !in.OperatorID.Null {
			op = &in.OperatorID.Value
		}
		if in.AssignedUserID.Set && !in.AssignedUserID.Null {
			usr = &in.AssignedUserID.Value
		}
		if err := s.checkRefs(ctx, q, d, op, usr); err != nil {
			return err
		}
		act, exp := before.ActivatedAt, before.ExpiresAt
		if in.ActivatedAt.Set {
			act = nil
			if !in.ActivatedAt.Null {
				act = &in.ActivatedAt.Value
			}
		}
		if in.ExpiresAt.Set {
			exp = nil
			if !in.ExpiresAt.Null {
				exp = &in.ExpiresAt.Value
			}
		}
		if act != nil && exp != nil && !exp.After(*act) {
			d["expires_at"] = "must be after activated_at"
		}
		if len(d) > 0 {
			return httpx.Validation(d)
		}
		p := dbgen.UpdateLineParams{ID: id,
			SetOperator: in.OperatorID.Set, OperatorID: op, SetUser: in.AssignedUserID.Set, AssignedUserID: usr,
			SetActivated: in.ActivatedAt.Set, ActivatedAt: act, SetExpires: in.ExpiresAt.Set, ExpiresAt: exp}
		if in.Status != nil {
			p.Status = nullText(*in.Status)
		}
		if _, err := q.UpdateLine(ctx, p); err != nil {
			return err
		}
		if in.Port.Set {
			if err := s.assignPort(ctx, q, id, in.Port); err != nil {
				return err
			}
		}
		after, err := q.GetLineView(ctx, id)
		if err != nil {
			return err
		}
		return s.audit.RecordTx(ctx, q, audit.Entry{Action: "line.update", Entity: "line", EntityID: id.String(),
			Before: s.toLine(viewLine(before), before.OperatorName, before.PortDeviceID, before.PortNo),
			After:  s.toLine(viewLine(after), after.OperatorName, after.PortDeviceID, after.PortNo)})
	})
	if err != nil {
		return Line{}, err
	}
	return s.Get(ctx, id)
}

func (s *Service) assignPort(ctx context.Context, q *dbgen.Queries, lineID uuid.UUID, port Optional[PortRef]) error {
	if err := q.ClearLinePort(ctx, &lineID); err != nil {
		return err
	}
	if port.Null {
		return nil
	}
	pr := port.Value
	if _, err := q.GetDevice(ctx, pr.DeviceID); errors.Is(err, pgx.ErrNoRows) {
		return httpx.Validation(map[string]string{"port": "device does not exist"})
	} else if err != nil {
		return err
	}
	if _, err := q.GetDevicePort(ctx, dbgen.GetDevicePortParams{DeviceID: pr.DeviceID, PortNo: int32(pr.PortNo)}); errors.Is(err, pgx.ErrNoRows) {
		return httpx.Validation(map[string]string{"port": "port is unknown; sync the device first so its ports are discovered"})
	} else if err != nil {
		return err
	}
	n, err := q.AssignLinePort(ctx, dbgen.AssignLinePortParams{DeviceID: pr.DeviceID, PortNo: int32(pr.PortNo), LineID: &lineID})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrPortOccupied
	}
	return nil
}
