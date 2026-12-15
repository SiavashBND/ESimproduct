// Package users implements user management (CRUD, roles, status).
package users

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/siavashbnd/esimproduct/backend/internal/audit"
	"github.com/siavashbnd/esimproduct/backend/internal/auth"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/dbgen"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/httpx"
)

// Domain errors.
var (
	ErrNotFound    = httpx.NewError(404, "USER_NOT_FOUND", "User not found")
	ErrEmailTaken  = httpx.Conflict("EMAIL_TAKEN", "A user with this email already exists")
	ErrLastAdmin   = httpx.Conflict("LAST_ADMIN", "The last active administrator cannot be disabled or lose the admin role")
	ErrSelfDisable = httpx.Conflict("SELF_DISABLE", "You cannot disable your own account")
)

// User is the API representation of a user (never includes the password hash).
type User struct {
	ID        uuid.UUID `json:"id"`
	FullName  string    `json:"full_name"`
	Email     string    `json:"email"`
	Status    string    `json:"status"`
	Roles     []string  `json:"roles"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Service implements user use-cases.
type Service struct {
	pool   *pgxpool.Pool
	q      *dbgen.Queries
	hasher *auth.Hasher
	audit  *audit.Recorder
}

// NewService creates the users service.
func NewService(pool *pgxpool.Pool, hasher *auth.Hasher, rec *audit.Recorder) *Service {
	return &Service{pool: pool, q: dbgen.New(pool), hasher: hasher, audit: rec}
}

// CreateInput is the payload for creating a user.
type CreateInput struct {
	FullName string   `json:"full_name"`
	Email    string   `json:"email"`
	Password string   `json:"password"`
	Roles    []string `json:"roles"`
}

// UpdateInput is a partial update; nil fields are left unchanged.
type UpdateInput struct {
	FullName *string `json:"full_name"`
	Status   *string `json:"status"`
	Password *string `json:"password"`
}

// ListFilter filters the user list.
type ListFilter struct {
	Q      string
	Status string
	Limit  int
	Offset int
}

func validatePassword(p string) string {
	switch n := utf8.RuneCountInString(p); {
	case n < 10:
		return "must be at least 10 characters"
	case n > 128:
		return "must be at most 128 characters"
	}
	return ""
}

func validateName(n string) string {
	n = strings.TrimSpace(n)
	if n == "" || utf8.RuneCountInString(n) > 120 {
		return "is required and must be at most 120 characters"
	}
	return ""
}

func normalizeEmail(e string) (string, bool) {
	e = strings.ToLower(strings.TrimSpace(e))
	a, err := mail.ParseAddress(e)
	return e, err == nil && a.Address == e && len(e) <= 254
}

func isUnique(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

func toUser(u dbgen.User, roles []string) User {
	if roles == nil {
		roles = []string{}
	}
	return User{ID: u.ID, FullName: u.FullName, Email: u.Email, Status: u.Status, Roles: roles, CreatedAt: u.CreatedAt, UpdatedAt: u.UpdatedAt}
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

// Create registers a new user.
func (s *Service) Create(ctx context.Context, in CreateInput) (User, error) {
	email, ok := normalizeEmail(in.Email)
	details := map[string]string{}
	if !ok {
		details["email"] = "must be a valid email address"
	}
	if m := validateName(in.FullName); m != "" {
		details["full_name"] = m
	}
	if m := validatePassword(in.Password); m != "" {
		details["password"] = m
	}
	if len(details) > 0 {
		return User{}, httpx.Validation(details)
	}
	hash, err := s.hasher.Hash(in.Password)
	if err != nil {
		return User{}, err
	}
	var out User
	err = s.withTx(ctx, func(q *dbgen.Queries) error {
		u, err := q.CreateUser(ctx, dbgen.CreateUserParams{FullName: strings.TrimSpace(in.FullName), Lower: email, PasswordHash: hash, Status: "active"})
		if isUnique(err) {
			return ErrEmailTaken
		}
		if err != nil {
			return err
		}
		roles, err := s.setRoles(ctx, q, u.ID, in.Roles)
		if err != nil {
			return err
		}
		out = toUser(u, roles)
		return s.audit.RecordTx(ctx, q, audit.Entry{Action: "user.create", Entity: "user", EntityID: u.ID.String(), After: out})
	})
	return out, err
}

// setRoles replaces the role set of a user. Roles must exist. Returns the sorted names.
func (s *Service) setRoles(ctx context.Context, q *dbgen.Queries, userID uuid.UUID, names []string) ([]string, error) {
	if err := q.ClearUserRoles(ctx, userID); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, n := range names {
		if seen[n] {
			continue
		}
		seen[n] = true
		r, err := q.GetRoleByName(ctx, n)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, httpx.Validation(map[string]string{"roles": "unknown role: " + n})
		}
		if err != nil {
			return nil, err
		}
		if err := q.AddUserRole(ctx, dbgen.AddUserRoleParams{UserID: userID, RoleID: r.ID}); err != nil {
			return nil, err
		}
	}
	return q.ListUserRoleNames(ctx, userID)
}

// Get returns one user.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (User, error) {
	u, err := s.q.GetUserByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	roles, err := s.q.ListUserRoleNames(ctx, id)
	if err != nil {
		return User{}, err
	}
	return toUser(u, roles), nil
}

// List returns a page of users plus the total count.
func (s *Service) List(ctx context.Context, f ListFilter) ([]User, int64, error) {
	status := pgtype.Text{String: f.Status, Valid: f.Status != ""}
	q := pgtype.Text{String: f.Q, Valid: f.Q != ""}
	rows, err := s.q.ListUsers(ctx, dbgen.ListUsersParams{Limit: int32(f.Limit), Offset: int32(f.Offset), Status: status, Search: q})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.q.CountUsers(ctx, dbgen.CountUsersParams{Status: status, Search: q})
	if err != nil {
		return nil, 0, err
	}
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	rr, err := s.q.ListRoleNamesForUsers(ctx, ids)
	if err != nil {
		return nil, 0, err
	}
	byUser := map[uuid.UUID][]string{}
	for _, x := range rr {
		byUser[x.UserID] = append(byUser[x.UserID], x.RoleName)
	}
	out := make([]User, len(rows))
	for i, r := range rows {
		out[i] = toUser(r, byUser[r.ID])
	}
	return out, total, nil
}

func isAdmin(roles []string) bool {
	for _, r := range roles {
		if r == "admin" {
			return true
		}
	}
	return false
}

// Update applies a partial update.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in UpdateInput) (User, error) {
	details := map[string]string{}
	p := dbgen.UpdateUserParams{ID: id}
	if in.FullName != nil {
		if m := validateName(*in.FullName); m != "" {
			details["full_name"] = m
		}
		p.FullName = pgtype.Text{String: strings.TrimSpace(*in.FullName), Valid: true}
	}
	if in.Status != nil {
		if *in.Status != "active" && *in.Status != "disabled" {
			details["status"] = "must be active or disabled"
		}
		p.Status = pgtype.Text{String: *in.Status, Valid: true}
	}
	if in.Password != nil {
		if m := validatePassword(*in.Password); m != "" {
			details["password"] = m
		}
	}
	if len(details) > 0 {
		return User{}, httpx.Validation(details)
	}
	if in.Password != nil {
		h, err := s.hasher.Hash(*in.Password)
		if err != nil {
			return User{}, err
		}
		p.PasswordHash = pgtype.Text{String: h, Valid: true}
	}

	var out User
	err := s.withTx(ctx, func(q *dbgen.Queries) error {
		before, err := q.GetUserByID(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		roles, err := q.ListUserRoleNames(ctx, id)
		if err != nil {
			return err
		}
		disabling := in.Status != nil && *in.Status == "disabled" && before.Status == "active"
		if disabling {
			if a := httpx.MetaFrom(ctx).ActorID; a != nil && *a == id {
				return ErrSelfDisable
			}
			if isAdmin(roles) {
				if err := s.ensureOtherAdmin(ctx, q); err != nil {
					return err
				}
			}
		}
		u, err := q.UpdateUser(ctx, p)
		if err != nil {
			return err
		}
		if disabling || in.Password != nil {
			if err := q.RevokeUserSessions(ctx, id); err != nil {
				return err
			}
		}
		out = toUser(u, roles)
		return s.audit.RecordTx(ctx, q, audit.Entry{Action: "user.update", Entity: "user", EntityID: id.String(),
			Before: toUser(before, roles), After: struct {
				User
				PasswordChanged bool `json:"password_changed"`
			}{out, in.Password != nil}})
	})
	return out, err
}

// ensureOtherAdmin fails if the user being changed is the only active admin.
func (s *Service) ensureOtherAdmin(ctx context.Context, q *dbgen.Queries) error {
	n, err := q.CountActiveAdmins(ctx)
	if err != nil {
		return err
	}
	if n <= 1 {
		return ErrLastAdmin
	}
	return nil
}

// SetRoles replaces the roles of a user.
func (s *Service) SetRoles(ctx context.Context, id uuid.UUID, names []string) (User, error) {
	var out User
	err := s.withTx(ctx, func(q *dbgen.Queries) error {
		u, err := q.GetUserByID(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		before, err := q.ListUserRoleNames(ctx, id)
		if err != nil {
			return err
		}
		if isAdmin(before) && !isAdmin(names) && u.Status == "active" {
			if err := s.ensureOtherAdmin(ctx, q); err != nil {
				return err
			}
		}
		after, err := s.setRoles(ctx, q, id, names)
		if err != nil {
			return err
		}
		out = toUser(u, after)
		return s.audit.RecordTx(ctx, q, audit.Entry{Action: "user.set_roles", Entity: "user", EntityID: id.String(),
			Before: map[string][]string{"roles": before}, After: map[string][]string{"roles": after}})
	})
	return out, err
}

// EnsureAdmin creates the bootstrap administrator when the system has no active admin yet.
// It returns true when a user was created.
func (s *Service) EnsureAdmin(ctx context.Context, email, password, name string) (bool, error) {
	n, err := s.q.CountActiveAdmins(ctx)
	if err != nil || n > 0 {
		return false, err
	}
	if _, err := s.Create(ctx, CreateInput{FullName: name, Email: email, Password: password, Roles: []string{"admin"}}); err != nil {
		if errors.Is(err, ErrEmailTaken) {
			return false, nil // an existing non-admin user owns this email; do not escalate silently
		}
		return false, err
	}
	return true, nil
}
