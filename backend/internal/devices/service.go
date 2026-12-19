package devices

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/siavashbnd/esimproduct/backend/internal/audit"
	"github.com/siavashbnd/esimproduct/backend/internal/operations"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/crypto"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/dbgen"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/httpx"
)

// Domain errors.
var (
	ErrNotFound = httpx.NewError(404, "DEVICE_NOT_FOUND", "Device not found")
	ErrExists   = httpx.Conflict("DEVICE_EXISTS", "A device with this name or address already exists")
)

var hostRe = regexp.MustCompile(`^([a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)(\.[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*$`)

// Options tune connectivity tracking.
type Options struct {
	OfflineThreshold int           // consecutive failed syncs before a device is marked offline
	CallTimeout      time.Duration // budget for one device sync (status + ports)
}

// Service implements device use-cases.
type Service struct {
	pool   *pgxpool.Pool
	q      *dbgen.Queries
	cipher *crypto.Cipher
	reg    Registry
	audit  *audit.Recorder
	ops    *operations.Store
	opt    Options
	log    *slog.Logger

	locks sync.Map // device id -> *sync.Mutex (serialises syncs of one device)
}

// NewService creates the service.
func NewService(pool *pgxpool.Pool, c *crypto.Cipher, reg Registry, rec *audit.Recorder, ops *operations.Store, opt Options, log *slog.Logger) *Service {
	if opt.OfflineThreshold < 1 {
		opt.OfflineThreshold = 3
	}
	if opt.CallTimeout <= 0 {
		opt.CallTimeout = 15 * time.Second
	}
	return &Service{pool: pool, q: dbgen.New(pool), cipher: c, reg: reg, audit: rec, ops: ops, opt: opt, log: log}
}

// Device is the API representation. Host/Port are nil unless the caller may see addresses.
type Device struct {
	ID         uuid.UUID  `json:"id"`
	Name       string     `json:"name"`
	Model      string     `json:"model"`
	Serial     string     `json:"serial"`
	Adapter    string     `json:"adapter"`
	Host       *string    `json:"host,omitempty"`
	Port       *int       `json:"port,omitempty"`
	Status     string     `json:"status"`
	Firmware   string     `json:"firmware"`
	LastSeenAt *time.Time `json:"last_seen_at"`
	LastError  string     `json:"last_error"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

func toDevice(d dbgen.Device, withAddr bool) Device {
	out := Device{ID: d.ID, Name: d.Name, Model: d.Model, Serial: d.Serial, Adapter: d.Adapter, Status: d.Status,
		Firmware: d.Firmware, LastSeenAt: d.LastSeenAt, LastError: d.LastError, CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt}
	if withAddr {
		h, p := d.Host, int(d.Port)
		out.Host, out.Port = &h, &p
	}
	return out
}

// Port is the API representation of a device port.
type Port struct {
	PortNo    int32      `json:"port_no"`
	Status    string     `json:"status"`
	Signal    *int32     `json:"signal"`
	LineID    *uuid.UUID `json:"line_id"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// Event is the API representation of a device event.
type Event struct {
	ID        int64           `json:"id"`
	PortNo    *int32          `json:"port_no"`
	Type      string          `json:"type"`
	Severity  string          `json:"severity"`
	Payload   json.RawMessage `json:"payload,omitempty"`
	CreatedAt time.Time       `json:"created_at"`
}

// CreateInput registers a device.
type CreateInput struct {
	Name     string `json:"name"`
	Model    string `json:"model"`
	Serial   string `json:"serial"`
	Adapter  string `json:"adapter"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// UpdateInput is a partial update (adapter cannot change).
type UpdateInput struct {
	Name     *string `json:"name"`
	Model    *string `json:"model"`
	Serial   *string `json:"serial"`
	Host     *string `json:"host"`
	Port     *int    `json:"port"`
	Username *string `json:"username"`
	Password *string `json:"password"`
}

type creds struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func aad(id uuid.UUID) []byte { return []byte("device:" + id.String()) }

func (s *Service) seal(id uuid.UUID, c creds) ([]byte, error) {
	b, err := json.Marshal(c) // #nosec G117 -- the plaintext is AES-GCM encrypted right below, never stored or logged
	if err != nil {
		return nil, err
	}
	return s.cipher.Encrypt(b, aad(id))
}

func (s *Service) open(d dbgen.Device) (creds, error) {
	var c creds
	if len(d.CredentialsEncrypted) == 0 {
		return c, nil
	}
	b, err := s.cipher.Decrypt(d.CredentialsEncrypted, aad(d.ID))
	if err != nil {
		return c, fmt.Errorf("decrypt device credentials: %w", err)
	}
	return c, json.Unmarshal(b, &c)
}

func isUnique(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

func validHost(h string) bool {
	if len(h) == 0 || len(h) > 253 {
		return false
	}
	return net.ParseIP(h) != nil || hostRe.MatchString(h)
}

func tooLong(s string, n int) bool { return utf8.RuneCountInString(s) > n }

func (s *Service) validateCommon(d map[string]string, name, model, serial, host *string, port *int, user, pass *string) {
	if name != nil && (strings.TrimSpace(*name) == "" || tooLong(*name, 100)) {
		d["name"] = "is required and must be at most 100 characters"
	}
	if model != nil && tooLong(*model, 100) {
		d["model"] = "must be at most 100 characters"
	}
	if serial != nil && tooLong(*serial, 100) {
		d["serial"] = "must be at most 100 characters"
	}
	if host != nil && !validHost(strings.TrimSpace(*host)) {
		d["host"] = "must be a valid hostname or IP address (no scheme or port)"
	}
	if port != nil && (*port < 1 || *port > 65535) {
		d["port"] = "must be between 1 and 65535"
	}
	if user != nil && tooLong(*user, 100) {
		d["username"] = "must be at most 100 characters"
	}
	if pass != nil && tooLong(*pass, 200) {
		d["password"] = "must be at most 200 characters"
	}
}

// Create registers a device. The connection is not tested here; call Sync afterwards.
func (s *Service) Create(ctx context.Context, in CreateInput, withAddr bool) (Device, error) {
	d := map[string]string{}
	host := strings.TrimSpace(in.Host)
	name := strings.TrimSpace(in.Name)
	s.validateCommon(d, &name, &in.Model, &in.Serial, &host, &in.Port, &in.Username, &in.Password)
	if _, ok := s.reg[in.Adapter]; !ok {
		d["adapter"] = fmt.Sprintf("unsupported adapter %q (available: %s)", in.Adapter, strings.Join(s.reg.Keys(), ", "))
	}
	if len(d) > 0 {
		return Device{}, httpx.Validation(d)
	}
	id := uuid.New()
	var blob []byte
	if in.Username != "" || in.Password != "" {
		var err error
		if blob, err = s.seal(id, creds{in.Username, in.Password}); err != nil {
			return Device{}, err
		}
	}
	var out Device
	err := s.withTx(ctx, func(q *dbgen.Queries) error {
		row, err := q.CreateDevice(ctx, dbgen.CreateDeviceParams{ID: id, Name: name, Model: strings.TrimSpace(in.Model),
			Serial: strings.TrimSpace(in.Serial), Adapter: in.Adapter, Lower: host, Port: int32(in.Port), CredentialsEncrypted: blob})
		if isUnique(err) {
			return ErrExists
		}
		if err != nil {
			return err
		}
		out = toDevice(row, withAddr)
		// Host/port are operational data; credentials are never part of the audit payload.
		return s.audit.RecordTx(ctx, q, audit.Entry{Action: "device.create", Entity: "device", EntityID: id.String(),
			After: map[string]any{"name": row.Name, "adapter": row.Adapter, "model": row.Model, "serial": row.Serial}})
	})
	return out, err
}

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

// Get returns one device.
func (s *Service) Get(ctx context.Context, id uuid.UUID, withAddr bool) (Device, error) {
	d, err := s.q.GetDevice(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Device{}, ErrNotFound
	}
	if err != nil {
		return Device{}, err
	}
	return toDevice(d, withAddr), nil
}

// ListFilter filters the device list.
type ListFilter struct {
	Search, Status string
	Limit, Offset  int
}

// List returns a page of devices.
func (s *Service) List(ctx context.Context, f ListFilter, withAddr bool) ([]Device, int64, error) {
	st := pgtype.Text{String: f.Status, Valid: f.Status != ""}
	q := pgtype.Text{String: f.Search, Valid: f.Search != ""}
	rows, err := s.q.ListDevices(ctx, dbgen.ListDevicesParams{Limit: int32(f.Limit), Offset: int32(f.Offset), Status: st, Search: q})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.q.CountDevices(ctx, dbgen.CountDevicesParams{Status: st, Search: q})
	if err != nil {
		return nil, 0, err
	}
	out := make([]Device, len(rows))
	for i, r := range rows {
		out[i] = toDevice(r, withAddr)
	}
	return out, total, nil
}

// Update applies a partial update.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in UpdateInput, withAddr bool) (Device, error) {
	d := map[string]string{}
	s.validateCommon(d, in.Name, in.Model, in.Serial, in.Host, in.Port, in.Username, in.Password)
	if len(d) > 0 {
		return Device{}, httpx.Validation(d)
	}
	var out Device
	err := s.withTx(ctx, func(q *dbgen.Queries) error {
		before, err := q.GetDevice(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		p := dbgen.UpdateDeviceParams{ID: id}
		if in.Name != nil {
			p.Name = pgtype.Text{String: strings.TrimSpace(*in.Name), Valid: true}
		}
		if in.Model != nil {
			p.Model = pgtype.Text{String: strings.TrimSpace(*in.Model), Valid: true}
		}
		if in.Serial != nil {
			p.Serial = pgtype.Text{String: strings.TrimSpace(*in.Serial), Valid: true}
		}
		if in.Host != nil {
			p.Host = pgtype.Text{String: strings.TrimSpace(*in.Host), Valid: true}
		}
		if in.Port != nil {
			p.Port = pgtype.Int4{Int32: int32(*in.Port), Valid: true}
		}
		credsChanged := in.Username != nil || in.Password != nil
		if credsChanged {
			cur, err := s.open(before)
			if err != nil {
				return err
			}
			if in.Username != nil {
				cur.Username = *in.Username
			}
			if in.Password != nil {
				cur.Password = *in.Password
			}
			if p.CredentialsEncrypted, err = s.seal(id, cur); err != nil {
				return err
			}
		}
		row, err := q.UpdateDevice(ctx, p)
		if isUnique(err) {
			return ErrExists
		}
		if err != nil {
			return err
		}
		out = toDevice(row, withAddr)
		return s.audit.RecordTx(ctx, q, audit.Entry{Action: "device.update", Entity: "device", EntityID: id.String(),
			Before: map[string]any{"name": before.Name, "model": before.Model, "serial": before.Serial},
			After:  map[string]any{"name": row.Name, "model": row.Model, "serial": row.Serial, "address_changed": row.Host != before.Host || row.Port != before.Port, "credentials_changed": credsChanged}})
	})
	return out, err
}

// Delete removes a device with its ports and events.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	return s.withTx(ctx, func(q *dbgen.Queries) error {
		d, err := q.GetDevice(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := q.DeleteDevice(ctx, id); err != nil {
			return err
		}
		s.locks.Delete(id)
		return s.audit.RecordTx(ctx, q, audit.Entry{Action: "device.delete", Entity: "device", EntityID: id.String(),
			Before: map[string]any{"name": d.Name, "adapter": d.Adapter}})
	})
}

// PortSummary counts ports by state.
type PortSummary map[string]int

// Status is the stored (last known) state of a device with a port summary.
type Status struct {
	Device Device      `json:"device"`
	Ports  PortSummary `json:"ports"`
}

// GetStatus returns the last known state without contacting the device.
func (s *Service) GetStatus(ctx context.Context, id uuid.UUID, withAddr bool) (Status, error) {
	dev, err := s.Get(ctx, id, withAddr)
	if err != nil {
		return Status{}, err
	}
	ports, err := s.ListPorts(ctx, id)
	if err != nil {
		return Status{}, err
	}
	sum := PortSummary{"total": len(ports)}
	for _, p := range ports {
		sum[p.Status]++
	}
	return Status{Device: dev, Ports: sum}, nil
}

// ListPorts returns the last known ports.
func (s *Service) ListPorts(ctx context.Context, id uuid.UUID) ([]Port, error) {
	if _, err := s.q.GetDevice(ctx, id); errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	rows, err := s.q.ListDevicePorts(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]Port, len(rows))
	for i, r := range rows {
		out[i] = Port{PortNo: r.PortNo, Status: r.Status, Signal: nullInt(r.Signal), LineID: r.LineID, UpdatedAt: r.UpdatedAt}
	}
	return out, nil
}

// EventFilter filters the event list.
type EventFilter struct {
	Type, Severity string
	Limit, Offset  int
}

// ListEvents returns a page of events, newest first.
func (s *Service) ListEvents(ctx context.Context, id uuid.UUID, f EventFilter) ([]Event, int64, error) {
	if _, err := s.q.GetDevice(ctx, id); errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, ErrNotFound
	} else if err != nil {
		return nil, 0, err
	}
	t := pgtype.Text{String: f.Type, Valid: f.Type != ""}
	sv := pgtype.Text{String: f.Severity, Valid: f.Severity != ""}
	rows, err := s.q.ListDeviceEvents(ctx, dbgen.ListDeviceEventsParams{DeviceID: id, Type: t, Severity: sv, Limit: int32(f.Limit), Offset: int32(f.Offset)})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.q.CountDeviceEvents(ctx, dbgen.CountDeviceEventsParams{DeviceID: id, Type: t, Severity: sv})
	if err != nil {
		return nil, 0, err
	}
	out := make([]Event, len(rows))
	for i, r := range rows {
		out[i] = Event{ID: r.ID, PortNo: nullInt(r.PortNo), Type: r.Type, Severity: r.Severity, Payload: r.Payload, CreatedAt: r.CreatedAt}
	}
	return out, total, nil
}

func (s *Service) lock(id uuid.UUID) *sync.Mutex {
	m, _ := s.locks.LoadOrStore(id, &sync.Mutex{})
	return m.(*sync.Mutex)
}

func nullInt(v pgtype.Int4) *int32 {
	if !v.Valid {
		return nil
	}
	return &v.Int32
}

func pgInt(v *int32) pgtype.Int4 {
	if v == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: *v, Valid: true}
}
