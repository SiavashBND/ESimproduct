package auth_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/siavashbnd/esimproduct/backend/internal/audit"
	"github.com/siavashbnd/esimproduct/backend/internal/auth"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/dbgen"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/httpx"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/testutil"
	"github.com/siavashbnd/esimproduct/backend/internal/users"
)

var fast = auth.HashParams{MemoryKiB: 8, Time: 1, Threads: 1}

type fixture struct {
	pool *pgxpool.Pool
	svc  *auth.Service
	ctx  context.Context
}

func setup(t *testing.T) *fixture {
	t.Helper()
	pool := testutil.NewDB(t)
	h := auth.NewHasher(fast)
	rec := audit.NewRecorder(pool)
	svc, err := auth.NewService(pool, h, rec, auth.Options{
		JWTSecret: []byte(strings.Repeat("k", 32)), AccessTTL: 15 * time.Minute, RefreshTTL: time.Hour})
	require.NoError(t, err)
	ctx := httpx.WithMeta(context.Background(), &httpx.Meta{RequestID: "t", IP: "127.0.0.1", ActorType: "anonymous"})
	_, err = users.NewService(pool, h, rec).Create(ctx, users.CreateInput{
		FullName: "Ada", Email: "Ada@Example.com", Password: "correct-horse-1", Roles: []string{"viewer"}})
	require.NoError(t, err)
	return &fixture{pool: pool, svc: svc, ctx: ctx}
}

func TestLoginSuccessAndFailures(t *testing.T) {
	f := setup(t)
	ci := auth.ClientInfo{IP: "1.1.1.1", UserAgent: "go-test"}

	tok, err := f.svc.Login(f.ctx, " ADA@example.com ", "correct-horse-1", ci)
	require.NoError(t, err)
	require.NotEmpty(t, tok.AccessToken)
	require.NotEmpty(t, tok.RefreshToken)
	require.Equal(t, 900, tok.ExpiresIn)
	require.Equal(t, "ada@example.com", tok.User.Email)
	require.Equal(t, []string{"viewer"}, tok.User.Roles)
	require.Contains(t, tok.User.Permissions, "users:read")
	require.NotContains(t, tok.User.Permissions, "users:write")

	_, err = f.svc.Login(f.ctx, "ada@example.com", "bad-password", ci)
	require.ErrorIs(t, err, auth.ErrInvalidCredentials)
	_, err = f.svc.Login(f.ctx, "nobody@example.com", "whatever-pass", ci)
	require.ErrorIs(t, err, auth.ErrInvalidCredentials)

	q := dbgen.New(f.pool)
	u, _ := q.GetUserByEmail(f.ctx, "ada@example.com")
	_, err = q.UpdateUser(f.ctx, dbgen.UpdateUserParams{ID: u.ID, Status: pgText("disabled")})
	require.NoError(t, err)
	_, err = f.svc.Login(f.ctx, "ada@example.com", "correct-horse-1", ci)
	require.ErrorIs(t, err, auth.ErrAccountDisabled)

	logs, err := q.ListAuditLogs(f.ctx, dbgen.ListAuditLogsParams{Limit: 50})
	require.NoError(t, err)
	actions := map[string]bool{}
	for _, l := range logs {
		actions[l.Action] = true
	}
	require.True(t, actions["auth.login"] && actions["auth.login_failed"] && actions["auth.login_blocked"], "%v", actions)
}

func TestRefreshRotation(t *testing.T) {
	f := setup(t)
	ci := auth.ClientInfo{}
	t1, err := f.svc.Login(f.ctx, "ada@example.com", "correct-horse-1", ci)
	require.NoError(t, err)

	t2, err := f.svc.Refresh(f.ctx, t1.RefreshToken, ci)
	require.NoError(t, err)
	require.NotEqual(t, t1.RefreshToken, t2.RefreshToken)
	require.NotEmpty(t, t2.AccessToken)

	_, err = f.svc.Refresh(f.ctx, t1.RefreshToken, ci)
	require.ErrorIs(t, err, auth.ErrInvalidRefreshToken, "old token must not work after rotation")
	_, err = f.svc.Refresh(f.ctx, "", ci)
	require.ErrorIs(t, err, auth.ErrInvalidRefreshToken)
	_, err = f.svc.Refresh(f.ctx, "garbage", ci)
	require.ErrorIs(t, err, auth.ErrInvalidRefreshToken)

	// the new token keeps working
	_, err = f.svc.Refresh(f.ctx, t2.RefreshToken, ci)
	require.NoError(t, err)
}

func TestRefreshExpiredAndRevoked(t *testing.T) {
	f := setup(t)
	tok, _ := f.svc.Login(f.ctx, "ada@example.com", "correct-horse-1", auth.ClientInfo{})
	_, err := f.pool.Exec(f.ctx, "UPDATE sessions SET expires_at = now() - interval '1 minute'")
	require.NoError(t, err)
	_, err = f.svc.Refresh(f.ctx, tok.RefreshToken, auth.ClientInfo{})
	require.ErrorIs(t, err, auth.ErrInvalidRefreshToken)

	tok, _ = f.svc.Login(f.ctx, "ada@example.com", "correct-horse-1", auth.ClientInfo{})
	_, err = f.pool.Exec(f.ctx, "UPDATE sessions SET revoked_at = now()")
	require.NoError(t, err)
	_, err = f.svc.Refresh(f.ctx, tok.RefreshToken, auth.ClientInfo{})
	require.ErrorIs(t, err, auth.ErrInvalidRefreshToken)
}

func TestRefreshDisabledUser(t *testing.T) {
	f := setup(t)
	tok, _ := f.svc.Login(f.ctx, "ada@example.com", "correct-horse-1", auth.ClientInfo{})
	_, err := f.pool.Exec(f.ctx, "UPDATE users SET status='disabled'")
	require.NoError(t, err)
	_, err = f.svc.Refresh(f.ctx, tok.RefreshToken, auth.ClientInfo{})
	require.ErrorIs(t, err, auth.ErrAccountDisabled)
}

func TestAuthenticateTokenAndLogout(t *testing.T) {
	f := setup(t)
	tok, _ := f.svc.Login(f.ctx, "ada@example.com", "correct-horse-1", auth.ClientInfo{})

	p, err := f.svc.AuthenticateToken(f.ctx, tok.AccessToken)
	require.NoError(t, err)
	require.Equal(t, auth.PrincipalUser, p.Type)
	require.True(t, p.Can("users:read"))
	require.False(t, p.Can("users:write"))

	me, err := f.svc.Me(f.ctx, p)
	require.NoError(t, err)
	require.Equal(t, "Ada", me.FullName)

	_, err = f.svc.AuthenticateToken(f.ctx, "junk")
	require.Error(t, err)

	require.NoError(t, f.svc.Logout(f.ctx, p))
	_, err = f.svc.AuthenticateToken(f.ctx, tok.AccessToken)
	require.ErrorIs(t, err, httpx.ErrUnauthorized, "revoked session must invalidate the access token immediately")
}

func TestLogoutAll(t *testing.T) {
	f := setup(t)
	a, _ := f.svc.Login(f.ctx, "ada@example.com", "correct-horse-1", auth.ClientInfo{})
	b, _ := f.svc.Login(f.ctx, "ada@example.com", "correct-horse-1", auth.ClientInfo{})
	p, _ := f.svc.AuthenticateToken(f.ctx, a.AccessToken)
	require.NoError(t, f.svc.LogoutAll(f.ctx, p))
	for _, tk := range []string{a.AccessToken, b.AccessToken} {
		_, err := f.svc.AuthenticateToken(f.ctx, tk)
		require.Error(t, err)
	}
}

func TestAuthenticateAPIKey(t *testing.T) {
	f := setup(t)
	key, prefix, hash, err := auth.NewAPIKey()
	require.NoError(t, err)
	q := dbgen.New(f.pool)
	c, err := q.CreateAPIClient(f.ctx, dbgen.CreateAPIClientParams{
		Name: "ext", KeyPrefix: prefix, KeyHash: hash, Scopes: []string{"organizations:read"}, RateLimit: 30})
	require.NoError(t, err)

	p, err := f.svc.AuthenticateAPIKey(f.ctx, key)
	require.NoError(t, err)
	require.Equal(t, auth.PrincipalAPIClient, p.Type)
	require.Equal(t, c.ID, p.ID())
	require.Equal(t, 30, p.RateLimit)
	require.True(t, p.Can("organizations:read"))
	require.False(t, p.Can("users:read"))

	require.Eventually(t, func() bool {
		got, _ := q.GetAPIClientByID(f.ctx, c.ID)
		return got.LastUsedAt != nil
	}, 2*time.Second, 20*time.Millisecond)

	_, err = f.svc.AuthenticateAPIKey(f.ctx, "esk_wrong")
	require.ErrorIs(t, err, httpx.ErrUnauthorized)
	_, err = q.RevokeAPIClient(f.ctx, c.ID)
	require.NoError(t, err)
	_, err = f.svc.AuthenticateAPIKey(f.ctx, key)
	require.ErrorIs(t, err, httpx.ErrUnauthorized)
}

func pgText(s string) pgtype.Text { return pgtype.Text{String: s, Valid: true} }
