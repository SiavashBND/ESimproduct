package users_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/siavashbnd/esimproduct/backend/internal/audit"
	"github.com/siavashbnd/esimproduct/backend/internal/auth"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/dbgen"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/httpx"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/testutil"
	"github.com/siavashbnd/esimproduct/backend/internal/users"
)

type fx struct {
	svc  *users.Service
	q    *dbgen.Queries
	ctx  context.Context
	meta *httpx.Meta
}

func setup(t *testing.T) *fx {
	t.Helper()
	pool := testutil.NewDB(t)
	meta := &httpx.Meta{RequestID: "t", IP: "127.0.0.1", ActorType: "anonymous"}
	return &fx{
		svc: users.NewService(pool, auth.NewHasher(auth.HashParams{MemoryKiB: 8, Time: 1, Threads: 1}), audit.NewRecorder(pool)),
		q:   dbgen.New(pool), ctx: httpx.WithMeta(context.Background(), meta), meta: meta,
	}
}

func (f *fx) mk(t *testing.T, email string, roles ...string) users.User {
	t.Helper()
	u, err := f.svc.Create(f.ctx, users.CreateInput{FullName: "User", Email: email, Password: "long-enough-pass", Roles: roles})
	require.NoError(t, err)
	return u
}

func validationFields(t *testing.T, err error) map[string]string {
	t.Helper()
	var he *httpx.Error
	require.ErrorAs(t, err, &he)
	require.Equal(t, "VALIDATION_ERROR", he.Code)
	return he.Details
}

func TestCreateValidation(t *testing.T) {
	f := setup(t)
	_, err := f.svc.Create(f.ctx, users.CreateInput{FullName: " ", Email: "nope", Password: "short"})
	d := validationFields(t, err)
	require.Contains(t, d, "email")
	require.Contains(t, d, "full_name")
	require.Contains(t, d, "password")

	_, err = f.svc.Create(f.ctx, users.CreateInput{FullName: "A", Email: "a@b.co", Password: "long-enough-pass", Roles: []string{"ghost"}})
	require.Contains(t, validationFields(t, err), "roles")
	// a failed create must not leave a half-created user behind
	_, err = f.q.GetUserByEmail(f.ctx, "a@b.co")
	require.Error(t, err)
}

func TestCreateGetListUpdate(t *testing.T) {
	f := setup(t)
	a := f.mk(t, "Alice@Example.com", "operator")
	require.Equal(t, "alice@example.com", a.Email)
	require.Equal(t, "active", a.Status)
	require.Equal(t, []string{"operator"}, a.Roles)

	_, err := f.svc.Create(f.ctx, users.CreateInput{FullName: "Dup", Email: "ALICE@example.com", Password: "long-enough-pass"})
	require.ErrorIs(t, err, users.ErrEmailTaken)

	f.mk(t, "bob@example.com")
	got, err := f.svc.Get(f.ctx, a.ID)
	require.NoError(t, err)
	require.Equal(t, a.ID, got.ID)
	_, err = f.svc.Get(f.ctx, uuid.New())
	require.ErrorIs(t, err, users.ErrNotFound)

	list, total, err := f.svc.List(f.ctx, users.ListFilter{Limit: 10})
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Len(t, list, 2)
	for _, u := range list {
		require.NotNil(t, u.Roles)
	}
	list, total, _ = f.svc.List(f.ctx, users.ListFilter{Q: "ALI", Limit: 10})
	require.EqualValues(t, 1, total)
	require.Equal(t, "alice@example.com", list[0].Email)
	list, _, _ = f.svc.List(f.ctx, users.ListFilter{Limit: 1, Offset: 1})
	require.Len(t, list, 1)

	name := "Alice B."
	up, err := f.svc.Update(f.ctx, a.ID, users.UpdateInput{FullName: &name})
	require.NoError(t, err)
	require.Equal(t, name, up.FullName)
	require.Equal(t, []string{"operator"}, up.Roles)

	bad := "bogus"
	_, err = f.svc.Update(f.ctx, a.ID, users.UpdateInput{Status: &bad})
	require.Contains(t, validationFields(t, err), "status")
	short := "x"
	_, err = f.svc.Update(f.ctx, a.ID, users.UpdateInput{Password: &short})
	require.Contains(t, validationFields(t, err), "password")
	_, err = f.svc.Update(f.ctx, uuid.New(), users.UpdateInput{FullName: &name})
	require.ErrorIs(t, err, users.ErrNotFound)
}

func TestPasswordIsHashedAndNeverLogged(t *testing.T) {
	f := setup(t)
	u := f.mk(t, "h@example.com")
	row, _ := f.q.GetUserByID(f.ctx, u.ID)
	require.Contains(t, row.PasswordHash, "$argon2id$")
	require.NotContains(t, row.PasswordHash, "long-enough-pass")

	np := "another-long-pass"
	_, err := f.svc.Update(f.ctx, u.ID, users.UpdateInput{Password: &np})
	require.NoError(t, err)
	logs, _ := f.q.ListAuditLogs(f.ctx, dbgen.ListAuditLogsParams{Limit: 50})
	for _, l := range logs {
		require.NotContains(t, string(l.After), "argon2id")
		require.NotContains(t, string(l.After), "another-long-pass")
		require.NotContains(t, string(l.Before), "argon2id")
	}
}

func TestDisableRevokesSessionsAndGuardsAdmins(t *testing.T) {
	f := setup(t)
	admin1 := f.mk(t, "a1@example.com", "admin")
	viewer := f.mk(t, "v@example.com", "viewer")
	_, err := f.q.CreateSession(f.ctx, dbgen.CreateSessionParams{UserID: viewer.ID, RefreshTokenHash: "h", ExpiresAt: farFuture()})
	require.NoError(t, err)

	disabled := "disabled"
	u, err := f.svc.Update(f.ctx, viewer.ID, users.UpdateInput{Status: &disabled})
	require.NoError(t, err)
	require.Equal(t, "disabled", u.Status)
	active, _ := f.q.ListActiveUserSessions(f.ctx, viewer.ID)
	require.Empty(t, active)

	// last active admin cannot be disabled or demoted
	_, err = f.svc.Update(f.ctx, admin1.ID, users.UpdateInput{Status: &disabled})
	require.ErrorIs(t, err, users.ErrLastAdmin)
	_, err = f.svc.SetRoles(f.ctx, admin1.ID, []string{"viewer"})
	require.ErrorIs(t, err, users.ErrLastAdmin)

	// with a second admin it is allowed
	admin2 := f.mk(t, "a2@example.com", "admin")
	_, err = f.svc.SetRoles(f.ctx, admin1.ID, []string{"viewer"})
	require.NoError(t, err)

	// self-disable is refused
	f.meta.ActorID, f.meta.ActorType = &admin2.ID, "user"
	other := f.mk(t, "a3@example.com", "admin")
	_ = other
	_, err = f.svc.Update(f.ctx, admin2.ID, users.UpdateInput{Status: &disabled})
	require.ErrorIs(t, err, users.ErrSelfDisable)
}

func TestSetRoles(t *testing.T) {
	f := setup(t)
	u := f.mk(t, "r@example.com", "viewer")
	got, err := f.svc.SetRoles(f.ctx, u.ID, []string{"operator", "viewer", "operator"})
	require.NoError(t, err)
	require.Equal(t, []string{"operator", "viewer"}, got.Roles)
	got, err = f.svc.SetRoles(f.ctx, u.ID, nil)
	require.NoError(t, err)
	require.Empty(t, got.Roles)

	_, err = f.svc.SetRoles(f.ctx, u.ID, []string{"ghost"})
	require.Contains(t, validationFields(t, err), "roles")
	// the failed replacement was rolled back
	rn, _ := f.q.ListUserRoleNames(f.ctx, u.ID)
	require.Empty(t, rn)
	_, err = f.svc.SetRoles(f.ctx, uuid.New(), []string{"viewer"})
	require.ErrorIs(t, err, users.ErrNotFound)
}

func TestEnsureAdmin(t *testing.T) {
	f := setup(t)
	created, err := f.svc.EnsureAdmin(f.ctx, "root@example.com", "bootstrap-pass-1", "Root")
	require.NoError(t, err)
	require.True(t, created)
	created, err = f.svc.EnsureAdmin(f.ctx, "root2@example.com", "bootstrap-pass-1", "Root")
	require.NoError(t, err)
	require.False(t, created, "must be idempotent once an admin exists")
	n, _ := f.q.CountActiveAdmins(f.ctx)
	require.EqualValues(t, 1, n)

	_, err = f.svc.EnsureAdmin(f.ctx, "weak@example.com", "x", "W")
	// admin exists, so weak input is not even evaluated
	require.NoError(t, err)
}

func farFuture() time.Time { return time.Now().Add(24 * time.Hour) }
