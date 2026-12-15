package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/siavashbnd/esimproduct/backend/internal/audit"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/dbgen"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/httpx"
)

// Errors returned by the service.
var (
	ErrInvalidCredentials  = httpx.NewError(http.StatusUnauthorized, "INVALID_CREDENTIALS", "Email or password is incorrect")
	ErrAccountDisabled     = httpx.NewError(http.StatusForbidden, "ACCOUNT_DISABLED", "This account is disabled")
	ErrInvalidRefreshToken = httpx.NewError(http.StatusUnauthorized, "INVALID_REFRESH_TOKEN", "Refresh token is invalid or expired")
)

// Options configure the Service.
type Options struct {
	JWTSecret  []byte
	AccessTTL  time.Duration
	RefreshTTL time.Duration
}

// Service implements authentication use-cases.
type Service struct {
	pool   *pgxpool.Pool
	q      *dbgen.Queries
	hasher *Hasher
	audit  *audit.Recorder
	opt    Options
	now    func() time.Time

	// dummyHash is verified when the email is unknown, to equalise response time.
	dummyHash string

	touchMu sync.Mutex
	touched map[uuid.UUID]time.Time
}

// NewService creates the auth service.
func NewService(pool *pgxpool.Pool, hasher *Hasher, rec *audit.Recorder, opt Options) (*Service, error) {
	dummy, err := hasher.Hash("dummy-password-for-timing")
	if err != nil {
		return nil, err
	}
	return &Service{pool: pool, q: dbgen.New(pool), hasher: hasher, audit: rec, opt: opt,
		now: time.Now, dummyHash: dummy, touched: map[uuid.UUID]time.Time{}}, nil
}

// UserInfo is the identity returned to clients.
type UserInfo struct {
	ID          uuid.UUID `json:"id"`
	FullName    string    `json:"full_name"`
	Email       string    `json:"email"`
	Roles       []string  `json:"roles"`
	Permissions []string  `json:"permissions"`
}

// Tokens is the result of a successful login or refresh.
type Tokens struct {
	AccessToken   string
	ExpiresIn     int // seconds
	RefreshToken  string
	RefreshExpiry time.Time
	User          UserInfo
}

// ClientInfo describes the caller device for session bookkeeping.
type ClientInfo struct{ IP, UserAgent string }

func (s *Service) userInfo(ctx context.Context, u dbgen.User) (UserInfo, error) {
	roles, err := s.q.ListUserRoleNames(ctx, u.ID)
	if err != nil {
		return UserInfo{}, err
	}
	perms, err := s.q.ListUserPermissionCodes(ctx, u.ID)
	if err != nil {
		return UserInfo{}, err
	}
	return UserInfo{ID: u.ID, FullName: u.FullName, Email: u.Email, Roles: roles, Permissions: perms}, nil
}

// Login verifies credentials and opens a session.
func (s *Service) Login(ctx context.Context, email, password string, ci ClientInfo) (*Tokens, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	u, err := s.q.GetUserByEmail(ctx, email)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	hash := s.dummyHash
	found := err == nil
	if found {
		hash = u.PasswordHash
	}
	ok, verr := s.hasher.Verify(password, hash)
	if verr != nil {
		return nil, verr
	}
	if !found || !ok {
		_ = s.audit.Record(ctx, audit.Entry{Action: "auth.login_failed", Entity: "user", After: map[string]string{"email": email}})
		return nil, ErrInvalidCredentials
	}
	if u.Status != "active" {
		_ = s.audit.Record(ctx, audit.Entry{Action: "auth.login_blocked", Entity: "user", EntityID: u.ID.String()})
		return nil, ErrAccountDisabled
	}
	refresh, err := randomToken(32)
	if err != nil {
		return nil, err
	}
	now := s.now()
	sess, err := s.q.CreateSession(ctx, dbgen.CreateSessionParams{
		UserID: u.ID, RefreshTokenHash: HashToken(refresh), Ip: ci.IP, UserAgent: truncate(ci.UserAgent, 255),
		ExpiresAt: now.Add(s.opt.RefreshTTL),
	})
	if err != nil {
		return nil, err
	}
	info, err := s.userInfo(ctx, u)
	if err != nil {
		return nil, err
	}
	access, err := signAccessToken(s.opt.JWTSecret, u.ID, sess.ID, s.opt.AccessTTL, now)
	if err != nil {
		return nil, err
	}
	m := httpx.MetaFrom(ctx)
	m.ActorID, m.ActorType = &u.ID, "user"
	_ = s.audit.Record(ctx, audit.Entry{Action: "auth.login", Entity: "session", EntityID: sess.ID.String()})
	return &Tokens{AccessToken: access, ExpiresIn: int(s.opt.AccessTTL.Seconds()), RefreshToken: refresh,
		RefreshExpiry: sess.ExpiresAt, User: info}, nil
}

// Refresh rotates the refresh token and issues a new access token.
func (s *Service) Refresh(ctx context.Context, refreshToken string, ci ClientInfo) (*Tokens, error) {
	if refreshToken == "" {
		return nil, ErrInvalidRefreshToken
	}
	sess, err := s.q.GetSessionByTokenHash(ctx, HashToken(refreshToken))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrInvalidRefreshToken
	}
	if err != nil {
		return nil, err
	}
	now := s.now()
	if sess.RevokedAt != nil || !sess.ExpiresAt.After(now) {
		return nil, ErrInvalidRefreshToken
	}
	u, err := s.q.GetUserByID(ctx, sess.UserID)
	if err != nil {
		return nil, err
	}
	if u.Status != "active" {
		_ = s.q.RevokeSession(ctx, sess.ID)
		return nil, ErrAccountDisabled
	}
	next, err := randomToken(32)
	if err != nil {
		return nil, err
	}
	exp := now.Add(s.opt.RefreshTTL)
	if err := s.q.RotateSessionToken(ctx, dbgen.RotateSessionTokenParams{
		ID: sess.ID, RefreshTokenHash: HashToken(next), ExpiresAt: exp, Ip: ci.IP, UserAgent: truncate(ci.UserAgent, 255),
	}); err != nil {
		return nil, err
	}
	info, err := s.userInfo(ctx, u)
	if err != nil {
		return nil, err
	}
	access, err := signAccessToken(s.opt.JWTSecret, u.ID, sess.ID, s.opt.AccessTTL, now)
	if err != nil {
		return nil, err
	}
	m := httpx.MetaFrom(ctx)
	m.ActorID, m.ActorType = &u.ID, "user"
	return &Tokens{AccessToken: access, ExpiresIn: int(s.opt.AccessTTL.Seconds()), RefreshToken: next,
		RefreshExpiry: exp, User: info}, nil
}

// Logout revokes one session.
func (s *Service) Logout(ctx context.Context, p *Principal) error {
	if err := s.q.RevokeSession(ctx, p.SessionID); err != nil {
		return err
	}
	return s.audit.Record(ctx, audit.Entry{Action: "auth.logout", Entity: "session", EntityID: p.SessionID.String()})
}

// LogoutAll revokes every session of the user.
func (s *Service) LogoutAll(ctx context.Context, p *Principal) error {
	if err := s.q.RevokeUserSessions(ctx, p.UserID); err != nil {
		return err
	}
	return s.audit.Record(ctx, audit.Entry{Action: "auth.logout_all", Entity: "user", EntityID: p.UserID.String()})
}

// Me returns the identity of the authenticated user.
func (s *Service) Me(ctx context.Context, p *Principal) (UserInfo, error) {
	u, err := s.q.GetUserByID(ctx, p.UserID)
	if err != nil {
		return UserInfo{}, err
	}
	return s.userInfo(ctx, u)
}

// AuthenticateToken validates a bearer access token and loads the live permission set.
func (s *Service) AuthenticateToken(ctx context.Context, token string) (*Principal, error) {
	uid, sid, err := parseAccessToken(s.opt.JWTSecret, token)
	if err != nil {
		return nil, httpx.ErrUnauthorized
	}
	sess, err := s.q.GetSessionByID(ctx, sid)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, httpx.ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	// Disabling a user revokes all of their sessions, so a live session implies an active user.
	if sess.UserID != uid || sess.RevokedAt != nil || !sess.ExpiresAt.After(s.now()) {
		return nil, httpx.ErrUnauthorized
	}
	codes, err := s.q.ListUserPermissionCodes(ctx, uid)
	if err != nil {
		return nil, err
	}
	return &Principal{Type: PrincipalUser, UserID: uid, SessionID: sid, perms: toSet(codes)}, nil
}

// AuthenticateAPIKey validates an X-API-Key value.
func (s *Service) AuthenticateAPIKey(ctx context.Context, key string) (*Principal, error) {
	c, err := s.q.GetAPIClientByKeyHash(ctx, HashToken(key))
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && c.RevokedAt != nil) {
		return nil, httpx.ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	s.touch(c.ID)
	return &Principal{Type: PrincipalAPIClient, ClientID: c.ID, RateLimit: int(c.RateLimit), perms: toSet(c.Scopes)}, nil
}

// touch updates last_used_at at most once a minute per client.
func (s *Service) touch(id uuid.UUID) {
	s.touchMu.Lock()
	last, ok := s.touched[id]
	now := s.now()
	if ok && now.Sub(last) < time.Minute {
		s.touchMu.Unlock()
		return
	}
	s.touched[id] = now
	s.touchMu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.q.TouchAPIClient(ctx, id)
	}()
}

// NewPrincipal builds a principal with an explicit permission set (used by tests and tooling).
func NewPrincipal(userID uuid.UUID, perms ...string) *Principal {
	return &Principal{Type: PrincipalUser, UserID: userID, perms: toSet(perms)}
}

func toSet(codes []string) map[string]struct{} {
	m := make(map[string]struct{}, len(codes))
	for _, c := range codes {
		m[c] = struct{}{}
	}
	return m
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
