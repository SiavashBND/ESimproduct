package lines

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/siavashbnd/esimproduct/backend/internal/audit"
	"github.com/siavashbnd/esimproduct/backend/internal/operations"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/dbgen"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/httpx"
)

// Profile is the API representation of an eSIM profile.
type Profile struct {
	ID          uuid.UUID       `json:"id"`
	LineID      uuid.UUID       `json:"line_id"`
	LineMSISDN  *string         `json:"line_msisdn"`
	LineICCID   *string         `json:"line_iccid"`
	Provider    string          `json:"provider"`
	ProviderRef string          `json:"provider_ref"`
	State       string          `json:"state"`
	Usage       json.RawMessage `json:"usage"`
	LastError   string          `json:"last_error"`
	SyncedAt    *time.Time      `json:"synced_at"`
	CreatedAt   time.Time       `json:"created_at"`
}

func toProfile(p dbgen.EsimProfile, msisdn, iccid pgtype.Text) Profile {
	return Profile{ID: p.ID, LineID: p.LineID, LineMSISDN: textPtr(msisdn), LineICCID: textPtr(iccid), Provider: p.Provider,
		ProviderRef: p.ProviderRef, State: p.State, Usage: p.Usage, LastError: p.LastError, SyncedAt: p.SyncedAt, CreatedAt: p.CreatedAt}
}

// GetProfile returns one profile.
func (s *Service) GetProfile(ctx context.Context, id uuid.UUID) (Profile, error) {
	r, err := s.q.GetEsimProfileView(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Profile{}, ErrProfileMissing
	}
	if err != nil {
		return Profile{}, err
	}
	return toProfile(dbgen.EsimProfile{ID: r.ID, LineID: r.LineID, Provider: r.Provider, ProviderRef: r.ProviderRef, State: r.State,
		Usage: r.Usage, LastError: r.LastError, SyncedAt: r.SyncedAt, CreatedAt: r.CreatedAt}, r.LineMsisdn, r.LineIccid), nil
}

// ProfileFilter filters the profile list.
type ProfileFilter struct {
	State, Provider string
	Limit, Offset   int
}

// ListProfiles returns a page of profiles.
func (s *Service) ListProfiles(ctx context.Context, f ProfileFilter) ([]Profile, int64, error) {
	rows, err := s.q.ListEsimProfileViews(ctx, dbgen.ListEsimProfileViewsParams{Limit: int32(f.Limit), Offset: int32(f.Offset),
		State: nullText(f.State), Provider: nullText(f.Provider)})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.q.CountEsimProfiles(ctx, dbgen.CountEsimProfilesParams{State: nullText(f.State), Provider: nullText(f.Provider)})
	if err != nil {
		return nil, 0, err
	}
	out := make([]Profile, len(rows))
	for i, r := range rows {
		out[i] = toProfile(dbgen.EsimProfile{ID: r.ID, LineID: r.LineID, Provider: r.Provider, ProviderRef: r.ProviderRef, State: r.State,
			Usage: r.Usage, LastError: r.LastError, SyncedAt: r.SyncedAt, CreatedAt: r.CreatedAt}, r.LineMsisdn, r.LineIccid)
	}
	return out, total, nil
}

// SyncResult summarises one successful profile sync.
type SyncResult struct {
	State      string     `json:"state"`
	LineStatus string     `json:"line_status"`
	ExpiresAt  *time.Time `json:"expires_at"`
	Usage      *Usage     `json:"usage,omitempty"`
}

// SyncError is returned when the provider call fails; Reason is not_found, unavailable, auth,
// iccid_mismatch or error.
type SyncError struct {
	Reason string
	Err    error
}

func (e *SyncError) Error() string { return "esim sync failed (" + e.Reason + "): " + e.Err.Error() }

// Unwrap returns the underlying error.
func (e *SyncError) Unwrap() error { return e.Err }

func (s *Service) lock(id uuid.UUID) *sync.Mutex {
	m, _ := s.locks.LoadOrStore(id, &sync.Mutex{})
	return m.(*sync.Mutex)
}

// providerLineStatus maps a provider state to a line status ("" = leave the line unchanged).
func providerLineStatus(state string) string {
	switch state {
	case StateActive:
		return "active"
	case StateSuspended:
		return "suspended"
	case StateExpired:
		return "expired"
	}
	return ""
}

// SyncProfile fetches the profile from its provider and stores state, usage and expiry.
// Syncs of one profile are serialised. A terminated line keeps its status.
func (s *Service) SyncProfile(ctx context.Context, id uuid.UUID) (SyncResult, error) {
	mu := s.lock(id)
	mu.Lock()
	defer mu.Unlock()

	p, err := s.q.GetEsimProfile(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return SyncResult{}, ErrProfileMissing
	}
	if err != nil {
		return SyncResult{}, err
	}
	prov, ok := s.providers[p.Provider]
	if !ok {
		return SyncResult{}, fmt.Errorf("provider %q is not available", p.Provider)
	}
	cctx, cancel := context.WithTimeout(ctx, s.opt.SyncTimeout)
	defer cancel()
	info, err := prov.GetProfile(cctx, p.ProviderRef)
	if err != nil {
		return SyncResult{}, s.fail(ctx, p.ID, classify(err), err)
	}
	line, err := s.q.GetLine(ctx, p.LineID)
	if err != nil {
		return SyncResult{}, err
	}
	if info.ICCID != "" && line.Iccid.Valid && info.ICCID != line.Iccid.String {
		return SyncResult{}, s.fail(ctx, p.ID, "iccid_mismatch", fmt.Errorf("provider reports a different ICCID than the line"))
	}
	state := info.State
	switch state {
	case StateAvailable, StateActive, StateSuspended, StateExpired:
	default:
		state = StateUnknown
	}
	var usage []byte
	if info.Usage != nil {
		usage, _ = json.Marshal(info.Usage)
	}
	res := SyncResult{State: state, LineStatus: line.Status, Usage: info.Usage}
	err = s.withTx(context.WithoutCancel(ctx), func(q *dbgen.Queries) error {
		if _, err := q.SaveEsimSync(ctx, dbgen.SaveEsimSyncParams{ID: p.ID, State: state, Usage: usage, LastError: ""}); err != nil {
			return err
		}
		upd := dbgen.ApplyProviderLineStateParams{ID: line.ID, ExpiresAt: info.ExpiresAt}
		if st := providerLineStatus(state); st != "" && line.Status != "terminated" {
			upd.Status = nullText(st)
		}
		l, err := q.ApplyProviderLineState(ctx, upd)
		if err != nil {
			return err
		}
		res.LineStatus, res.ExpiresAt = l.Status, l.ExpiresAt
		return nil
	})
	return res, err
}

func classify(err error) string {
	switch {
	case errors.Is(err, ErrProfileNotFound):
		return "not_found"
	case errors.Is(err, ErrProviderAuth):
		return "auth"
	case errors.Is(err, ErrProviderUnavailable), errors.Is(err, context.DeadlineExceeded):
		return "unavailable"
	}
	return "error"
}

func (s *Service) fail(ctx context.Context, id uuid.UUID, reason string, cause error) error {
	msg := cause.Error()
	if len(msg) > 300 {
		msg = msg[:300]
	}
	if err := s.q.SaveEsimSyncError(context.WithoutCancel(ctx), dbgen.SaveEsimSyncErrorParams{ID: id, LastError: msg}); err != nil {
		return err
	}
	return &SyncError{Reason: reason, Err: cause}
}

// SyncOperation runs SyncProfile as an idempotent, audited operation (kind esim.sync, target = profile id).
// A provider failure is reported inside the returned operation, not as an error.
func (s *Service) SyncOperation(ctx context.Context, profileID uuid.UUID, idemKey string) (dbgen.Operation, bool, error) {
	if _, err := s.q.GetEsimProfile(ctx, profileID); errors.Is(err, pgx.ErrNoRows) {
		return dbgen.Operation{}, false, ErrProfileMissing
	} else if err != nil {
		return dbgen.Operation{}, false, err
	}
	op, replayed, err := s.ops.Run(ctx, "esim.sync", profileID.String(), idemKey, func(ctx context.Context) (any, error) {
		r, err := s.SyncProfile(ctx, profileID)
		if err != nil {
			return nil, err
		}
		return r, nil
	})
	if replayed || errors.Is(err, operations.ErrKeyReused) || errors.Is(err, operations.ErrInProgress) {
		return op, replayed, err
	}
	var se *SyncError
	if err != nil && !errors.As(err, &se) {
		return op, false, err
	}
	_ = s.audit.Record(ctx, audit.Entry{Action: "esim.sync", Entity: "esim_profile", EntityID: profileID.String(),
		After: map[string]string{"operation_id": op.ID.String(), "status": op.Status}})
	return op, false, nil
}

// SyncLineOperation syncs the profile of an eSIM line.
func (s *Service) SyncLineOperation(ctx context.Context, lineID uuid.UUID, idemKey string) (dbgen.Operation, bool, error) {
	l, err := s.q.GetLine(ctx, lineID)
	if errors.Is(err, pgx.ErrNoRows) {
		return dbgen.Operation{}, false, ErrNotFound
	}
	if err != nil {
		return dbgen.Operation{}, false, err
	}
	if l.Type != "esim" {
		return dbgen.Operation{}, false, ErrNotESim
	}
	p, err := s.q.GetEsimProfileByLine(ctx, lineID)
	if err != nil {
		return dbgen.Operation{}, false, err
	}
	return s.SyncOperation(ctx, p.ID, idemKey)
}

// SyncAll syncs every profile, at most `concurrency` at a time (scheduled sync).
func (s *Service) SyncAll(ctx context.Context, concurrency int) {
	ids, err := s.q.ListAllEsimProfileIDs(ctx)
	if err != nil {
		s.log.ErrorContext(ctx, "esim poller: list profiles", "error", err)
		return
	}
	sem := make(chan struct{}, max(1, concurrency))
	var wg sync.WaitGroup
	for _, id := range ids {
		sem <- struct{}{}
		wg.Add(1)
		go func(id uuid.UUID) {
			defer func() { <-sem; wg.Done() }()
			if _, err := s.SyncProfile(ctx, id); err != nil {
				var se *SyncError
				if !errors.As(err, &se) && !errors.Is(err, context.Canceled) {
					s.log.ErrorContext(ctx, "esim poller: sync", "error", err, "profile_id", id)
				}
			}
		}(id)
	}
	wg.Wait()
}

// RunSync syncs all profiles every interval until ctx is cancelled. interval <= 0 disables it.
func (s *Service) RunSync(ctx context.Context, interval time.Duration) {
	every(ctx, interval, func() { s.SyncAll(ctx, 5) })
}

// RunMaintenance checks line expiry every interval until ctx is cancelled. interval <= 0 disables it.
func (s *Service) RunMaintenance(ctx context.Context, interval time.Duration) {
	every(ctx, interval, func() {
		if _, _, err := s.CheckExpiry(ctx); err != nil {
			s.log.ErrorContext(ctx, "line expiry check", "error", err)
		}
	})
}

func every(ctx context.Context, interval time.Duration, fn func()) {
	if interval <= 0 {
		return
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	fn()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			fn()
		}
	}
}

// CheckExpiry (1) records one "line.expiry_warning" per line that expires within WarnDays and
// (2) marks active lines whose expiry has passed as expired ("line.expired"). Both are written to
// the audit log with actor "system". Returns the number of warnings and expirations.
func (s *Service) CheckExpiry(ctx context.Context) (warned, expired int, err error) {
	sysCtx := httpx.WithMeta(ctx, &httpx.Meta{RequestID: "system:expiry", ActorType: "system"})
	soon, err := s.q.ListLinesToWarn(ctx, int32(s.opt.WarnDays))
	if err != nil {
		return 0, 0, err
	}
	for _, l := range soon {
		days := int(time.Until(*l.ExpiresAt).Hours() / 24)
		err := s.withTx(sysCtx, func(q *dbgen.Queries) error {
			if err := q.MarkExpiryNotified(sysCtx, l.ID); err != nil {
				return err
			}
			return s.audit.RecordTx(sysCtx, q, audit.Entry{Action: "line.expiry_warning", Entity: "line", EntityID: l.ID.String(),
				After: map[string]any{"msisdn": textPtr(l.Msisdn), "iccid": textPtr(l.Iccid), "expires_at": l.ExpiresAt, "days_left": days}})
		})
		if err != nil {
			return warned, expired, err
		}
		s.log.WarnContext(ctx, "line expires soon", "line_id", l.ID, "days_left", days)
		warned++
	}
	past, err := s.q.ListLinesToExpire(ctx)
	if err != nil {
		return warned, expired, err
	}
	for _, l := range past {
		err := s.withTx(sysCtx, func(q *dbgen.Queries) error {
			if err := q.SetLineStatus(sysCtx, dbgen.SetLineStatusParams{ID: l.ID, Status: "expired"}); err != nil {
				return err
			}
			return s.audit.RecordTx(sysCtx, q, audit.Entry{Action: "line.expired", Entity: "line", EntityID: l.ID.String(),
				Before: map[string]string{"status": "active"}, After: map[string]string{"status": "expired"}})
		})
		if err != nil {
			return warned, expired, err
		}
		expired++
	}
	return warned, expired, nil
}
