package email

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/mail"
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
	ErrAccountNotFound = httpx.NewError(404, "EMAIL_ACCOUNT_NOT_FOUND", "Email account not found")
	ErrAccountExists   = httpx.Conflict("EMAIL_EXISTS", "An email account with this address already exists")
	ErrNotProvisioned  = httpx.Conflict("EMAIL_NOT_PROVISIONED", "The account does not exist at the provider yet")
	ErrNoProvider      = httpx.NewError(503, "EMAIL_PROVIDER_UNAVAILABLE", "The email provider is not configured")
)

// ProviderError is a provider failure with a user-readable message. Reason is one of
// not_found, exists, rate_limited, unavailable, auth, invalid or error.
type ProviderError struct {
	Reason string
	Msg    string
	Err    error
}

func (e *ProviderError) Error() string { return e.Msg }

// Unwrap returns the underlying error.
func (e *ProviderError) Unwrap() error { return e.Err }

func wrapProvider(err error) error {
	if err == nil {
		return nil
	}
	pe := &ProviderError{Err: err}
	switch {
	case errors.Is(err, ErrNotFound):
		pe.Reason, pe.Msg = "not_found", "The account does not exist at the provider"
	case errors.Is(err, ErrExists):
		pe.Reason, pe.Msg = "exists", "An account with this address already exists at the provider; run a sync to import it"
	case errors.Is(err, ErrRateLimited):
		pe.Reason, pe.Msg = "rate_limited", "The provider rate limit was reached; try again later"
	case errors.Is(err, ErrUnavailable), errors.Is(err, context.DeadlineExceeded):
		pe.Reason, pe.Msg = "unavailable", "The provider is unreachable; try again later"
	case errors.Is(err, ErrAuth):
		pe.Reason, pe.Msg = "auth", "The provider rejected the service credentials; check the delegation setup"
	case errors.Is(err, ErrInvalid):
		pe.Reason, pe.Msg = "invalid", "The provider rejected the request data"
	default:
		pe.Reason, pe.Msg = "error", "Unexpected provider error"
	}
	return pe
}

// Options tune provider access.
type Options struct {
	Provider    string        // key in the registry
	Domain      string        // when set, every address must belong to this domain
	CallTimeout time.Duration // budget for one provider attempt
	Attempts    int           // total tries for retryable errors (429/5xx)
	Backoff     time.Duration // first retry delay; doubles each retry
}

// Service implements email-account use-cases.
type Service struct {
	pool      *pgxpool.Pool
	q         *dbgen.Queries
	providers ProviderRegistry
	audit     *audit.Recorder
	ops       *operations.Store
	opt       Options
	log       *slog.Logger
	locks     sync.Map // account id -> *sync.Mutex
	syncMu    sync.Mutex
}

// NewService creates the service.
func NewService(pool *pgxpool.Pool, providers ProviderRegistry, rec *audit.Recorder, ops *operations.Store, opt Options, log *slog.Logger) *Service {
	if opt.CallTimeout <= 0 {
		opt.CallTimeout = 20 * time.Second
	}
	if opt.Attempts <= 0 {
		opt.Attempts = 4
	}
	if opt.Backoff <= 0 {
		opt.Backoff = 500 * time.Millisecond
	}
	opt.Domain = strings.ToLower(strings.TrimSpace(opt.Domain))
	return &Service{pool: pool, q: dbgen.New(pool), providers: providers, audit: rec, ops: ops, opt: opt, log: log}
}

func (s *Service) provider() (DirectoryProvider, error) {
	p, ok := s.providers[s.opt.Provider]
	if !ok {
		return nil, ErrNoProvider
	}
	return p, nil
}

// call runs fn with a per-attempt timeout, retrying rate-limit and availability errors with
// exponential backoff (backoff, 2*backoff, ...).
func call[T any](ctx context.Context, s *Service, fn func(context.Context) (T, error)) (T, error) {
	var zero T
	delay := s.opt.Backoff
	for attempt := 1; ; attempt++ {
		cctx, cancel := context.WithTimeout(ctx, s.opt.CallTimeout)
		v, err := fn(cctx)
		cancel()
		if err == nil {
			return v, nil
		}
		retry := errors.Is(err, ErrRateLimited) || errors.Is(err, ErrUnavailable)
		if !retry || attempt >= s.opt.Attempts || ctx.Err() != nil {
			return zero, wrapProvider(err)
		}
		s.log.WarnContext(ctx, "email provider call failed, retrying", "attempt", attempt, "error", err)
		select {
		case <-ctx.Done():
			return zero, wrapProvider(ctx.Err())
		case <-time.After(delay):
		}
		delay *= 2
	}
}

func (s *Service) lock(id uuid.UUID) *sync.Mutex {
	m, _ := s.locks.LoadOrStore(id, &sync.Mutex{})
	return m.(*sync.Mutex)
}

// Account is the API representation of an email account.
type Account struct {
	ID                uuid.UUID  `json:"id"`
	UserID            *uuid.UUID `json:"user_id"`
	FirstName         string     `json:"first_name"`
	LastName          string     `json:"last_name"`
	Email             string     `json:"email"`
	OrganizationID    *uuid.UUID `json:"organization_id"`
	OrganizationName  *string    `json:"organization_name"`
	Status            string     `json:"status"`
	ServiceType       string     `json:"service_type"`
	ProviderAccountID *string    `json:"provider_account_id"`
	LastError         string     `json:"last_error"`
	SyncedAt          *time.Time `json:"synced_at"`
	CreatedAt         time.Time  `json:"created_at"`
}

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}

func nullText(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

func toAccount(a dbgen.EmailAccount, org pgtype.Text) Account {
	return Account{ID: a.ID, UserID: a.UserID, FirstName: a.FirstName, LastName: a.LastName, Email: a.Email, OrganizationID: a.OrganizationID,
		OrganizationName: textPtr(org), Status: a.Status, ServiceType: a.ServiceType, ProviderAccountID: textPtr(a.ProviderAccountID),
		LastError: a.LastError, SyncedAt: a.SyncedAt, CreatedAt: a.CreatedAt}
}

// Get returns one account.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Account, error) {
	r, err := s.q.GetEmailAccountView(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrAccountNotFound
	}
	if err != nil {
		return Account{}, err
	}
	return toAccount(viewToModel(r.ID, r.UserID, r.FirstName, r.LastName, r.Email, r.OrganizationID, r.Status, r.ServiceType, r.Provider,
		r.ProviderAccountID, r.LastError, r.SyncedAt, r.CreatedAt, r.UpdatedAt), r.OrganizationName), nil
}

func viewToModel(id uuid.UUID, user *uuid.UUID, first, last, em string, org *uuid.UUID, status, svc, prov string, pid pgtype.Text, lastErr string, synced *time.Time, created, updated time.Time) dbgen.EmailAccount {
	return dbgen.EmailAccount{ID: id, UserID: user, FirstName: first, LastName: last, Email: em, OrganizationID: org, Status: status, ServiceType: svc,
		Provider: prov, ProviderAccountID: pid, LastError: lastErr, SyncedAt: synced, CreatedAt: created, UpdatedAt: updated}
}

// ListFilter filters the account list.
type ListFilter struct {
	Status, Search         string
	OrganizationID, UserID *uuid.UUID
	Limit, Offset          int
}

// List returns a page of accounts.
func (s *Service) List(ctx context.Context, f ListFilter) ([]Account, int64, error) {
	rows, err := s.q.ListEmailAccountViews(ctx, dbgen.ListEmailAccountViewsParams{Limit: int32(f.Limit), Offset: int32(f.Offset),
		Status: nullText(f.Status), OrganizationID: f.OrganizationID, UserID: f.UserID, Search: nullText(f.Search)})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.q.CountEmailAccounts(ctx, dbgen.CountEmailAccountsParams{Status: nullText(f.Status), OrganizationID: f.OrganizationID,
		UserID: f.UserID, Search: nullText(f.Search)})
	if err != nil {
		return nil, 0, err
	}
	out := make([]Account, len(rows))
	for i, r := range rows {
		out[i] = toAccount(viewToModel(r.ID, r.UserID, r.FirstName, r.LastName, r.Email, r.OrganizationID, r.Status, r.ServiceType, r.Provider,
			r.ProviderAccountID, r.LastError, r.SyncedAt, r.CreatedAt, r.UpdatedAt), r.OrganizationName)
	}
	return out, total, nil
}

func isUnique(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

// CreateInput registers a new account at the provider.
type CreateInput struct {
	FirstName      string     `json:"first_name"`
	LastName       string     `json:"last_name"`
	Email          string     `json:"email"`
	UserID         *uuid.UUID `json:"user_id"`
	OrganizationID *uuid.UUID `json:"organization_id"`
}

func (s *Service) checkRefs(ctx context.Context, d map[string]string, userID, orgID *uuid.UUID) error {
	if userID != nil {
		if _, err := s.q.GetUserByID(ctx, *userID); errors.Is(err, pgx.ErrNoRows) {
			d["user_id"] = "user does not exist"
		} else if err != nil {
			return err
		}
	}
	if orgID != nil {
		if _, err := s.q.GetOrganization(ctx, *orgID); errors.Is(err, pgx.ErrNoRows) {
			d["organization_id"] = "organization does not exist"
		} else if err != nil {
			return err
		}
	}
	return nil
}

func validName(n string) bool { return n != "" && len([]rune(n)) <= 60 }

func (s *Service) validateCreate(ctx context.Context, in *CreateInput) error {
	d := map[string]string{}
	in.FirstName, in.LastName = strings.TrimSpace(in.FirstName), strings.TrimSpace(in.LastName)
	if !validName(in.FirstName) {
		d["first_name"] = "required, at most 60 characters"
	}
	if !validName(in.LastName) {
		d["last_name"] = "required, at most 60 characters"
	}
	addr, err := mail.ParseAddress(strings.TrimSpace(in.Email))
	if err != nil || addr.Name != "" || !strings.Contains(addr.Address, "@") {
		d["email"] = "must be a valid email address"
	} else {
		in.Email = strings.ToLower(addr.Address)
		if dom := in.Email[strings.LastIndex(in.Email, "@")+1:]; s.opt.Domain != "" && dom != s.opt.Domain {
			d["email"] = "must belong to the domain " + s.opt.Domain
		}
	}
	if err := s.checkRefs(ctx, d, in.UserID, in.OrganizationID); err != nil {
		return err
	}
	if len(d) > 0 {
		return httpx.Validation(d)
	}
	if _, err := s.q.GetEmailAccountByEmail(ctx, in.Email); err == nil {
		return ErrAccountExists
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	return nil
}

const pwAlphabet = "abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789!@#$%^&*"

// generatePassword returns a random 20-character password containing every character class.
func generatePassword() (string, error) {
	for {
		b := make([]byte, 20)
		for i := range b {
			n, err := rand.Int(rand.Reader, big.NewInt(int64(len(pwAlphabet))))
			if err != nil {
				return "", err
			}
			b[i] = pwAlphabet[n.Int64()]
		}
		p := string(b)
		if strings.ContainsAny(p, "abcdefghijkmnopqrstuvwxyz") && strings.ContainsAny(p, "ABCDEFGHJKLMNPQRSTUVWXYZ") &&
			strings.ContainsAny(p, "23456789") && strings.ContainsAny(p, "!@#$%^&*") {
			return p, nil
		}
	}
}

// CreateResult is the outcome of CreateOperation. InitialPassword is shown once and only on the
// first (non-replayed) successful execution; it is never stored or logged.
type CreateResult struct {
	Operation       dbgen.Operation
	Replayed        bool
	Account         *Account
	InitialPassword string
}

// CreateOperation creates the account at the provider and locally as an idempotent operation
// (kind email.create, target = address). A provider failure is reported inside the operation.
func (s *Service) CreateOperation(ctx context.Context, in CreateInput, idemKey string) (CreateResult, error) {
	prov, err := s.provider()
	if err != nil {
		return CreateResult{}, err
	}
	if err := s.validateCreate(ctx, &in); err != nil {
		return CreateResult{}, err
	}
	var res CreateResult
	op, replayed, err := s.ops.Run(ctx, "email.create", in.Email, idemKey, func(ctx context.Context) (any, error) {
		pw, err := generatePassword()
		if err != nil {
			return nil, err
		}
		row, err := s.q.CreateEmailAccount(ctx, dbgen.CreateEmailAccountParams{UserID: in.UserID, FirstName: in.FirstName, LastName: in.LastName,
			Email: in.Email, OrganizationID: in.OrganizationID, Provider: s.opt.Provider, ServiceType: "google_workspace"})
		if isUnique(err) {
			return nil, ErrAccountExists
		}
		if err != nil {
			return nil, err
		}
		ru, err := call(ctx, s, func(c context.Context) (RemoteUser, error) {
			return prov.CreateUser(c, CreateUserRequest{Email: in.Email, FirstName: in.FirstName, LastName: in.LastName, Password: pw})
		})
		if err != nil {
			// nothing exists at the provider: drop the placeholder so the address can be retried
			_ = s.q.DeleteEmailAccount(context.WithoutCancel(ctx), row.ID)
			return nil, err
		}
		row, err = s.q.SetEmailProvisioned(context.WithoutCancel(ctx), dbgen.SetEmailProvisionedParams{ID: row.ID,
			ProviderAccountID: pgtype.Text{String: ru.ID, Valid: true}, Status: statusOf(ru)})
		if err != nil {
			return nil, err
		}
		a, err := s.Get(ctx, row.ID)
		if err != nil {
			return nil, err
		}
		res.Account, res.InitialPassword = &a, pw
		return map[string]string{"account_id": row.ID.String(), "email": in.Email}, nil
	})
	if replayed || errors.Is(err, operations.ErrKeyReused) || errors.Is(err, operations.ErrInProgress) {
		return CreateResult{Operation: op, Replayed: replayed}, err
	}
	var pe *ProviderError
	if err != nil && !errors.As(err, &pe) {
		return CreateResult{Operation: op}, err
	}
	if res.Account != nil {
		_ = s.audit.Record(ctx, audit.Entry{Action: "email.create", Entity: "email_account", EntityID: res.Account.ID.String(),
			After: map[string]string{"email": in.Email, "operation_id": op.ID.String()}})
	} else {
		_ = s.audit.Record(ctx, audit.Entry{Action: "email.create_failed", Entity: "email_account", EntityID: in.Email,
			After: map[string]string{"operation_id": op.ID.String(), "error": op.Error.String}})
	}
	res.Operation = op
	return res, nil
}

func statusOf(u RemoteUser) string {
	if u.Suspended {
		return "suspended"
	}
	return "active"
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

func (o Optional[T]) ptr() *T {
	if !o.Set || o.Null {
		return nil
	}
	v := o.Value
	return &v
}

// UpdateInput edits an account. The address and provider id are immutable. Names are pushed to
// the provider first; user_id / organization_id are local links (null clears them).
type UpdateInput struct {
	FirstName      *string             `json:"first_name"`
	LastName       *string             `json:"last_name"`
	UserID         Optional[uuid.UUID] `json:"user_id"`
	OrganizationID Optional[uuid.UUID] `json:"organization_id"`
}

// Update edits an account.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in UpdateInput) (Account, error) {
	mu := s.lock(id)
	mu.Lock()
	defer mu.Unlock()
	cur, err := s.q.GetEmailAccount(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrAccountNotFound
	}
	if err != nil {
		return Account{}, err
	}
	d := map[string]string{}
	first, last := cur.FirstName, cur.LastName
	if in.FirstName != nil {
		first = strings.TrimSpace(*in.FirstName)
		if !validName(first) {
			d["first_name"] = "required, at most 60 characters"
		}
	}
	if in.LastName != nil {
		last = strings.TrimSpace(*in.LastName)
		if !validName(last) {
			d["last_name"] = "required, at most 60 characters"
		}
	}
	if err := s.checkRefs(ctx, d, in.UserID.ptr(), in.OrganizationID.ptr()); err != nil {
		return Account{}, err
	}
	if len(d) > 0 {
		return Account{}, httpx.Validation(d)
	}
	if (first != cur.FirstName || last != cur.LastName) && cur.ProviderAccountID.Valid {
		prov, err := s.provider()
		if err != nil {
			return Account{}, err
		}
		if _, err := call(ctx, s, func(c context.Context) (RemoteUser, error) {
			return prov.UpdateUser(c, cur.ProviderAccountID.String, first, last)
		}); err != nil {
			return Account{}, providerHTTP(err)
		}
	}
	row, err := s.q.UpdateEmailAccount(ctx, dbgen.UpdateEmailAccountParams{ID: id, FirstName: nullText(first), LastName: nullText(last),
		SetUser: in.UserID.Set, UserID: in.UserID.ptr(), SetOrg: in.OrganizationID.Set, OrganizationID: in.OrganizationID.ptr()})
	if err != nil {
		return Account{}, err
	}
	_ = s.audit.Record(ctx, audit.Entry{Action: "email.update", Entity: "email_account", EntityID: id.String(),
		Before: map[string]string{"first_name": cur.FirstName, "last_name": cur.LastName},
		After:  map[string]string{"first_name": row.FirstName, "last_name": row.LastName}})
	return s.Get(ctx, row.ID)
}

// providerHTTP turns a provider failure into an HTTP error for synchronous endpoints.
func providerHTTP(err error) error {
	var pe *ProviderError
	if errors.As(err, &pe) {
		status := 502
		switch pe.Reason {
		case "rate_limited":
			status = 429
		case "unavailable":
			status = 503
		case "invalid":
			status = 422
		}
		return httpx.NewError(status, "EMAIL_PROVIDER_"+strings.ToUpper(pe.Reason), pe.Msg)
	}
	return err
}

// SuspendedOperation suspends (true) or activates (false) an account as an idempotent
// operation (kind email.suspend / email.activate, target = account id). Re-applying the
// current state succeeds without calling the provider.
func (s *Service) SuspendedOperation(ctx context.Context, id uuid.UUID, suspend bool, idemKey string) (dbgen.Operation, bool, error) {
	kind, action, want := "email.activate", "email.activate", "active"
	if suspend {
		kind, action, want = "email.suspend", "email.suspend", "suspended"
	}
	acc, err := s.q.GetEmailAccount(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return dbgen.Operation{}, false, ErrAccountNotFound
	}
	if err != nil {
		return dbgen.Operation{}, false, err
	}
	if !acc.ProviderAccountID.Valid {
		return dbgen.Operation{}, false, ErrNotProvisioned
	}
	prov, err := s.provider()
	if err != nil {
		return dbgen.Operation{}, false, err
	}
	op, replayed, err := s.ops.Run(ctx, kind, id.String(), idemKey, func(ctx context.Context) (any, error) {
		mu := s.lock(id)
		mu.Lock()
		defer mu.Unlock()
		cur, err := s.q.GetEmailAccount(ctx, id)
		if err != nil {
			return nil, err
		}
		if cur.Status == want {
			return map[string]any{"status": want, "changed": false}, nil
		}
		ru, err := call(ctx, s, func(c context.Context) (RemoteUser, error) {
			return prov.SetSuspended(c, cur.ProviderAccountID.String, suspend)
		})
		if err != nil {
			var pe *ProviderError
			if errors.As(err, &pe) {
				if pe.Reason == "not_found" {
					_, _ = s.q.SetEmailStatus(context.WithoutCancel(ctx), dbgen.SetEmailStatusParams{ID: id, Status: "missing"})
				} else {
					_ = s.q.SetEmailError(context.WithoutCancel(ctx), dbgen.SetEmailErrorParams{ID: id, LastError: pe.Msg})
				}
			}
			return nil, err
		}
		if _, err := s.q.SetEmailStatus(context.WithoutCancel(ctx), dbgen.SetEmailStatusParams{ID: id, Status: statusOf(ru)}); err != nil {
			return nil, err
		}
		return map[string]any{"status": statusOf(ru), "changed": true}, nil
	})
	if replayed || errors.Is(err, operations.ErrKeyReused) || errors.Is(err, operations.ErrInProgress) {
		return op, replayed, err
	}
	var pe *ProviderError
	if err != nil && !errors.As(err, &pe) {
		return op, false, err
	}
	_ = s.audit.Record(ctx, audit.Entry{Action: action, Entity: "email_account", EntityID: id.String(),
		Before: map[string]string{"status": acc.Status}, After: map[string]string{"operation_id": op.ID.String(), "status": op.Status}})
	return op, false, nil
}

// SyncResult summarises one provider sync.
type SyncResult struct {
	Created int `json:"created"`
	Updated int `json:"updated"`
	Missing int `json:"missing"`
	Total   int `json:"total"`
}

// Sync reads every user from the provider and reconciles the local table: known accounts get
// their names and status refreshed, unknown ones are imported, and provisioned accounts that no
// longer exist at the provider are marked "missing". Syncs are serialised.
func (s *Service) Sync(ctx context.Context) (SyncResult, error) {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	prov, err := s.provider()
	if err != nil {
		return SyncResult{}, err
	}
	remote, err := call(ctx, s, prov.ListUsers)
	if err != nil {
		return SyncResult{}, err
	}
	local, err := s.q.ListProvisionedEmailAccounts(ctx, s.opt.Provider)
	if err != nil {
		return SyncResult{}, err
	}
	byID := map[string]dbgen.EmailAccount{}
	for _, l := range local {
		byID[l.ProviderAccountID.String] = l
	}
	res := SyncResult{Total: len(remote)}
	seen := map[string]bool{}
	for _, ru := range remote {
		seen[ru.ID] = true
		if l, ok := byID[ru.ID]; ok {
			if l.FirstName != ru.FirstName || l.LastName != ru.LastName || l.Status != statusOf(ru) {
				if _, err := s.q.ApplyRemoteEmail(ctx, dbgen.ApplyRemoteEmailParams{ID: l.ID, FirstName: ru.FirstName, LastName: ru.LastName,
					Status: statusOf(ru), ProviderAccountID: l.ProviderAccountID}); err != nil {
					return res, err
				}
				res.Updated++
			}
			continue
		}
		// a locally created placeholder with the same address (e.g. an interrupted create) is adopted
		if l, err := s.q.GetEmailAccountByEmail(ctx, ru.Email); err == nil {
			if _, err := s.q.ApplyRemoteEmail(ctx, dbgen.ApplyRemoteEmailParams{ID: l.ID, FirstName: ru.FirstName, LastName: ru.LastName,
				Status: statusOf(ru), ProviderAccountID: pgtype.Text{String: ru.ID, Valid: true}}); err != nil {
				return res, err
			}
			res.Updated++
			continue
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return res, err
		}
		if _, err := s.q.ImportRemoteEmail(ctx, dbgen.ImportRemoteEmailParams{FirstName: ru.FirstName, LastName: ru.LastName, Email: strings.ToLower(ru.Email),
			Status: statusOf(ru), Provider: s.opt.Provider, ProviderAccountID: pgtype.Text{String: ru.ID, Valid: true}}); err != nil {
			return res, err
		}
		res.Created++
	}
	for _, l := range local {
		if !seen[l.ProviderAccountID.String] && l.Status != "missing" {
			if _, err := s.q.SetEmailStatus(ctx, dbgen.SetEmailStatusParams{ID: l.ID, Status: "missing"}); err != nil {
				return res, err
			}
			res.Missing++
		}
	}
	return res, nil
}

// SyncOperation runs Sync as an idempotent, audited operation (kind email.sync).
func (s *Service) SyncOperation(ctx context.Context, idemKey string) (dbgen.Operation, bool, error) {
	if _, err := s.provider(); err != nil {
		return dbgen.Operation{}, false, err
	}
	op, replayed, err := s.ops.Run(ctx, "email.sync", s.opt.Provider, idemKey, func(ctx context.Context) (any, error) {
		r, err := s.Sync(ctx)
		if err != nil {
			return nil, err
		}
		return r, nil
	})
	if replayed || errors.Is(err, operations.ErrKeyReused) || errors.Is(err, operations.ErrInProgress) {
		return op, replayed, err
	}
	var pe *ProviderError
	if err != nil && !errors.As(err, &pe) {
		return op, false, err
	}
	_ = s.audit.Record(ctx, audit.Entry{Action: "email.sync", Entity: "email_provider", EntityID: s.opt.Provider,
		After: map[string]string{"operation_id": op.ID.String(), "status": op.Status}})
	return op, false, nil
}

// RunSync syncs with the provider every interval until ctx is cancelled. interval <= 0 disables it.
func (s *Service) RunSync(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		return
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if _, err := s.Sync(ctx); err != nil && !errors.Is(err, context.Canceled) {
			s.log.ErrorContext(ctx, "email sync", "error", fmt.Sprint(err))
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
