package email_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/siavashbnd/esimproduct/backend/internal/audit"
	"github.com/siavashbnd/esimproduct/backend/internal/email"
	"github.com/siavashbnd/esimproduct/backend/internal/email/adapter/google"
	"github.com/siavashbnd/esimproduct/backend/internal/operations"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/dbgen"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/httpx"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/testutil"
)

type fx struct {
	svc  *email.Service
	mock *google.Mock
	pool *pgxpool.Pool
	q    *dbgen.Queries
	ctx  context.Context
}

func setup(t *testing.T, provider string) *fx {
	t.Helper()
	pool := testutil.NewDB(t)
	mock := google.NewMock()
	svc := email.NewService(pool, email.ProviderRegistry{"mock": mock}, audit.NewRecorder(pool), operations.NewStore(pool),
		email.Options{Provider: provider, Domain: "Corp.Example", CallTimeout: 2 * time.Second, Attempts: 3, Backoff: time.Millisecond},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	return &fx{svc: svc, mock: mock, pool: pool, q: dbgen.New(pool), ctx: httpx.WithMeta(context.Background(), &httpx.Meta{RequestID: "t", ActorType: "anonymous"})}
}

func (f *fx) create(t *testing.T, addr string) email.CreateResult {
	t.Helper()
	r, err := f.svc.CreateOperation(f.ctx, email.CreateInput{FirstName: "Ali", LastName: "Rezaei", Email: addr}, "")
	require.NoError(t, err)
	require.NotNil(t, r.Account, r.Operation.Error.String)
	return r
}

func httpErr(t *testing.T, err error) *httpx.Error {
	t.Helper()
	var he *httpx.Error
	require.ErrorAs(t, err, &he)
	return he
}

func TestCreateSuccess(t *testing.T) {
	f := setup(t, "mock")
	r := f.create(t, "Ali@Corp.Example")
	require.Equal(t, "ali@corp.example", r.Account.Email)
	require.Equal(t, "active", r.Account.Status)
	require.Equal(t, "succeeded", r.Operation.Status)
	require.Len(t, r.InitialPassword, 20)
	require.NotNil(t, r.Account.ProviderAccountID)
	u, ok := f.mock.User(*r.Account.ProviderAccountID)
	require.True(t, ok)
	require.Equal(t, "ali@corp.example", u.Email)

	// the password is never persisted in the operation or the audit log
	require.NotContains(t, string(r.Operation.Result), r.InitialPassword)
	var n int
	require.NoError(t, f.pool.QueryRow(f.ctx, "select count(*) from audit_logs where action='email.create' and (after::text like '%'||$1||'%')", r.InitialPassword).Scan(&n))
	require.Zero(t, n)
	require.NoError(t, f.pool.QueryRow(f.ctx, "select count(*) from audit_logs where action='email.create'").Scan(&n))
	require.Equal(t, 1, n)
}

func TestCreateValidationAndDuplicates(t *testing.T) {
	f := setup(t, "mock")
	uid := uuid.New()
	_, err := f.svc.CreateOperation(f.ctx, email.CreateInput{FirstName: "", LastName: "x", Email: "a@other.com", UserID: &uid, OrganizationID: &uid}, "")
	d := httpErr(t, err).Details
	require.Contains(t, d, "first_name")
	require.Contains(t, d, "email")
	require.Contains(t, d, "user_id")
	require.Contains(t, d, "organization_id")
	_, err = f.svc.CreateOperation(f.ctx, email.CreateInput{FirstName: "a", LastName: "b", Email: "not-an-email"}, "")
	require.Contains(t, httpErr(t, err).Details, "email")
	_, err = f.svc.CreateOperation(f.ctx, email.CreateInput{FirstName: "a", LastName: "b", Email: "Name <x@corp.example>"}, "")
	require.Contains(t, httpErr(t, err).Details, "email")

	f.create(t, "dup@corp.example")
	_, err = f.svc.CreateOperation(f.ctx, email.CreateInput{FirstName: "a", LastName: "b", Email: "DUP@corp.example"}, "")
	require.Equal(t, "EMAIL_EXISTS", httpErr(t, err).Code)
}

func TestCreateProviderFailures(t *testing.T) {
	f := setup(t, "mock")
	in := email.CreateInput{FirstName: "a", LastName: "b", Email: "x@corp.example"}

	// already exists at the provider -> failed operation, no local placeholder left behind
	f.mock.Seed("x@corp.example", "A", "B", false)
	r, err := f.svc.CreateOperation(f.ctx, in, "")
	require.NoError(t, err)
	require.Nil(t, r.Account)
	require.Equal(t, "failed", r.Operation.Status)
	require.Contains(t, r.Operation.Error.String, "sync")
	_, lerr := f.q.GetEmailAccountByEmail(f.ctx, "x@corp.example")
	require.Error(t, lerr)

	// retryable errors are retried with backoff, then succeed
	in.Email = "y@corp.example"
	f.mock.FailNext("CreateUser", 2, email.ErrRateLimited)
	r, err = f.svc.CreateOperation(f.ctx, in, "")
	require.NoError(t, err)
	require.NotNil(t, r.Account)
	require.Equal(t, 3+1, f.mock.Calls("CreateUser")) // 1 (exists) + 3 attempts

	// ...or give up after Attempts and report a readable message
	in.Email = "z@corp.example"
	before := f.mock.Calls("CreateUser")
	f.mock.FailAlways("CreateUser", email.ErrUnavailable)
	r, err = f.svc.CreateOperation(f.ctx, in, "")
	require.NoError(t, err)
	require.Nil(t, r.Account)
	require.Equal(t, before+3, f.mock.Calls("CreateUser"))
	require.Contains(t, r.Operation.Error.String, "unreachable")
	_, lerr = f.q.GetEmailAccountByEmail(f.ctx, "z@corp.example")
	require.Error(t, lerr)

	// non-retryable errors are not retried
	before = f.mock.Calls("CreateUser")
	f.mock.FailAlways("CreateUser", email.ErrAuth)
	r, _ = f.svc.CreateOperation(f.ctx, in, "")
	require.Equal(t, before+1, f.mock.Calls("CreateUser"))
	require.Contains(t, r.Operation.Error.String, "credentials")
}

func TestCreateIdempotency(t *testing.T) {
	f := setup(t, "mock")
	in := email.CreateInput{FirstName: "a", LastName: "b", Email: "k@corp.example"}
	r1, err := f.svc.CreateOperation(f.ctx, in, "key-1")
	require.NoError(t, err)
	require.NotNil(t, r1.Account)
	r2, err := f.svc.CreateOperation(f.ctx, in, "key-1")
	// the account now exists, so validation reports a duplicate before the replay is reached
	require.Error(t, err)
	_ = r2
	require.Equal(t, 1, f.mock.Calls("CreateUser"))

	_, err = f.svc.CreateOperation(f.ctx, email.CreateInput{FirstName: "a", LastName: "b", Email: "other@corp.example"}, "key-1")
	require.ErrorIs(t, err, operations.ErrKeyReused)
	require.Equal(t, 1, f.mock.Calls("CreateUser"))
}

func TestNoProvider(t *testing.T) {
	f := setup(t, "google_workspace")
	_, err := f.svc.CreateOperation(f.ctx, email.CreateInput{FirstName: "a", LastName: "b", Email: "a@corp.example"}, "")
	require.Equal(t, "EMAIL_PROVIDER_UNAVAILABLE", httpErr(t, err).Code)
	_, _, err = f.svc.SyncOperation(f.ctx, "")
	require.Error(t, err)
}

func TestSuspendActivate(t *testing.T) {
	f := setup(t, "mock")
	a := f.create(t, "s@corp.example").Account
	pid := *a.ProviderAccountID

	op, _, err := f.svc.SuspendedOperation(f.ctx, a.ID, true, "")
	require.NoError(t, err)
	require.Equal(t, "succeeded", op.Status)
	got, _ := f.svc.Get(f.ctx, a.ID)
	require.Equal(t, "suspended", got.Status)
	u, _ := f.mock.User(pid)
	require.True(t, u.Suspended)

	// re-applying the same state does not call the provider
	calls := f.mock.Calls("SetSuspended")
	_, _, err = f.svc.SuspendedOperation(f.ctx, a.ID, true, "")
	require.NoError(t, err)
	require.Equal(t, calls, f.mock.Calls("SetSuspended"))

	_, _, err = f.svc.SuspendedOperation(f.ctx, a.ID, false, "act-1")
	require.NoError(t, err)
	got, _ = f.svc.Get(f.ctx, a.ID)
	require.Equal(t, "active", got.Status)
	// idempotency key replays without another run
	op2, replayed, err := f.svc.SuspendedOperation(f.ctx, a.ID, false, "act-1")
	require.NoError(t, err)
	require.True(t, replayed)
	require.Equal(t, 2, f.mock.Calls("SetSuspended"))
	_ = op2
	_, _, err = f.svc.SuspendedOperation(f.ctx, a.ID, true, "act-1")
	require.ErrorIs(t, err, operations.ErrKeyReused)

	// provider error is stored on the account and reported in the operation
	f.mock.FailAlways("SetSuspended", email.ErrAuth)
	op, _, err = f.svc.SuspendedOperation(f.ctx, a.ID, true, "")
	require.NoError(t, err)
	require.Equal(t, "failed", op.Status)
	got, _ = f.svc.Get(f.ctx, a.ID)
	require.Equal(t, "active", got.Status)
	require.Contains(t, got.LastError, "credentials")
	f.mock.FailAlways("SetSuspended", nil)

	// deleted at the provider -> missing
	f.mock.Remove(pid)
	op, _, _ = f.svc.SuspendedOperation(f.ctx, a.ID, true, "")
	require.Equal(t, "failed", op.Status)
	got, _ = f.svc.Get(f.ctx, a.ID)
	require.Equal(t, "missing", got.Status)

	// unknown / unprovisioned accounts
	_, _, err = f.svc.SuspendedOperation(f.ctx, uuid.New(), true, "")
	require.Equal(t, "EMAIL_ACCOUNT_NOT_FOUND", httpErr(t, err).Code)
	row, err := f.q.CreateEmailAccount(f.ctx, dbgen.CreateEmailAccountParams{FirstName: "p", LastName: "p", Email: "p@corp.example", Provider: "mock", ServiceType: "google_workspace"})
	require.NoError(t, err)
	_, _, err = f.svc.SuspendedOperation(f.ctx, row.ID, true, "")
	require.Equal(t, "EMAIL_NOT_PROVISIONED", httpErr(t, err).Code)
}

func TestUpdate(t *testing.T) {
	f := setup(t, "mock")
	a := f.create(t, "u@corp.example").Account
	user, err := f.q.CreateUser(f.ctx, dbgen.CreateUserParams{FullName: "U", Lower: "owner@example.com", PasswordHash: "x", Status: "active"})
	require.NoError(t, err)
	org, err := f.q.CreateOrganization(f.ctx, dbgen.CreateOrganizationParams{Name: "Org", Lower: "corp.example"})
	require.NoError(t, err)

	nf := "Reza"
	got, err := f.svc.Update(f.ctx, a.ID, email.UpdateInput{FirstName: &nf,
		UserID: email.Optional[uuid.UUID]{Set: true, Value: user.ID}, OrganizationID: email.Optional[uuid.UUID]{Set: true, Value: org.ID}})
	require.NoError(t, err)
	require.Equal(t, "Reza", got.FirstName)
	require.Equal(t, "Rezaei", got.LastName)
	require.Equal(t, user.ID, *got.UserID)
	require.Equal(t, "Org", *got.OrganizationName)
	ru, _ := f.mock.User(*a.ProviderAccountID)
	require.Equal(t, "Reza", ru.FirstName)

	// absent leaves links alone, null clears them
	got, err = f.svc.Update(f.ctx, a.ID, email.UpdateInput{UserID: email.Optional[uuid.UUID]{Set: true, Null: true}})
	require.NoError(t, err)
	require.Nil(t, got.UserID)
	require.NotNil(t, got.OrganizationID)

	// validation and provider failures leave the account untouched
	empty := " "
	_, err = f.svc.Update(f.ctx, a.ID, email.UpdateInput{LastName: &empty})
	require.Contains(t, httpErr(t, err).Details, "last_name")
	bad := uuid.New()
	_, err = f.svc.Update(f.ctx, a.ID, email.UpdateInput{OrganizationID: email.Optional[uuid.UUID]{Set: true, Value: bad}})
	require.Contains(t, httpErr(t, err).Details, "organization_id")
	f.mock.FailAlways("UpdateUser", email.ErrRateLimited)
	nl := "Other"
	_, err = f.svc.Update(f.ctx, a.ID, email.UpdateInput{LastName: &nl})
	require.Equal(t, 429, httpErr(t, err).Status)
	cur, _ := f.svc.Get(f.ctx, a.ID)
	require.Equal(t, "Rezaei", cur.LastName)
	_, err = f.svc.Update(f.ctx, uuid.New(), email.UpdateInput{})
	require.Equal(t, "EMAIL_ACCOUNT_NOT_FOUND", httpErr(t, err).Code)
}

func TestSync(t *testing.T) {
	f := setup(t, "mock")
	kept := f.create(t, "kept@corp.example").Account
	gone := f.create(t, "gone@corp.example").Account
	f.mock.Remove(*gone.ProviderAccountID)
	f.mock.Seed("new@corp.example", "New", "User", true)
	// remote rename + suspension of a known account
	_, err := f.mock.UpdateUser(f.ctx, *kept.ProviderAccountID, "Renamed", "Person")
	require.NoError(t, err)
	_, err = f.mock.SetSuspended(f.ctx, *kept.ProviderAccountID, true)
	require.NoError(t, err)
	// an interrupted create: a local placeholder whose address exists remotely
	placeholder, err := f.q.CreateEmailAccount(f.ctx, dbgen.CreateEmailAccountParams{FirstName: "x", LastName: "y", Email: "half@corp.example", Provider: "mock", ServiceType: "google_workspace"})
	require.NoError(t, err)
	f.mock.Seed("half@corp.example", "Half", "Done", false)

	op, _, err := f.svc.SyncOperation(f.ctx, "")
	require.NoError(t, err)
	require.Equal(t, "succeeded", op.Status)
	res, err := f.svc.Sync(f.ctx)
	require.NoError(t, err)
	require.Equal(t, email.SyncResult{Total: 3}, res, "second sync has nothing left to change") // kept, new, half

	k, _ := f.svc.Get(f.ctx, kept.ID)
	require.Equal(t, "Renamed", k.FirstName)
	require.Equal(t, "suspended", k.Status)
	g, _ := f.svc.Get(f.ctx, gone.ID)
	require.Equal(t, "missing", g.Status)
	h, _ := f.svc.Get(f.ctx, placeholder.ID)
	require.Equal(t, "Half", h.FirstName)
	require.NotNil(t, h.ProviderAccountID)
	list, total, err := f.svc.List(f.ctx, email.ListFilter{Status: "suspended", Limit: 10})
	require.NoError(t, err)
	require.EqualValues(t, 2, total) // kept + imported "new"
	require.Len(t, list, 2)

	// provider failure surfaces in the operation
	f.mock.FailAlways("ListUsers", email.ErrUnavailable)
	op, _, err = f.svc.SyncOperation(f.ctx, "")
	require.NoError(t, err)
	require.Equal(t, "failed", op.Status)
	f.mock.FailAlways("ListUsers", nil)
}

func TestListFilters(t *testing.T) {
	f := setup(t, "mock")
	f.create(t, "alpha@corp.example")
	f.create(t, "beta@corp.example")
	l, total, err := f.svc.List(f.ctx, email.ListFilter{Search: "ALPH", Limit: 10})
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Equal(t, "alpha@corp.example", l[0].Email)
	_, total, _ = f.svc.List(f.ctx, email.ListFilter{Status: "pending", Limit: 10})
	require.Zero(t, total)
}

func TestRunSyncStopsOnCancel(t *testing.T) {
	f := setup(t, "mock")
	f.mock.Seed("r@corp.example", "R", "R", false)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { f.svc.RunSync(ctx, 10*time.Millisecond); close(done) }()
	require.Eventually(t, func() bool { return f.mock.Calls("ListUsers") >= 2 }, 3*time.Second, 10*time.Millisecond)
	cancel()
	<-done
	f.svc.RunSync(ctx, 0) // disabled: returns at once
}
