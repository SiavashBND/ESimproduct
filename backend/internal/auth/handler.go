package auth

import (
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/siavashbnd/esimproduct/backend/internal/platform/httpx"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/middleware"
)

const refreshCookie = "refresh_token"

// Handler serves /auth endpoints.
type Handler struct {
	svc          *Service
	lim          *middleware.Limiter
	loginPerMin  int
	cookieSecure bool
}

// NewHandler creates the handler.
func NewHandler(svc *Service, lim *middleware.Limiter, loginPerMin int, cookieSecure bool) *Handler {
	return &Handler{svc: svc, lim: lim, loginPerMin: loginPerMin, cookieSecure: cookieSecure}
}

// Routes registers /auth routes. authn is the Authenticate middleware.
func (h *Handler) Routes(r chi.Router, authn func(http.Handler) http.Handler) {
	r.Post("/auth/login", httpx.Wrap(h.login))
	r.Post("/auth/refresh", httpx.Wrap(h.refresh))
	r.Group(func(r chi.Router) {
		r.Use(authn, RequireUser)
		r.Post("/auth/logout", httpx.Wrap(h.logout))
		r.Post("/auth/logout-all", httpx.Wrap(h.logoutAll))
		r.Get("/auth/me", httpx.Wrap(h.me))
	})
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type tokenResponse struct {
	AccessToken string   `json:"access_token"`
	TokenType   string   `json:"token_type"`
	ExpiresIn   int      `json:"expires_in"`
	User        UserInfo `json:"user"`
}

func clientInfo(r *http.Request) ClientInfo {
	return ClientInfo{IP: httpx.MetaFrom(r.Context()).IP, UserAgent: r.UserAgent()}
}

func (h *Handler) setCookie(w http.ResponseWriter, t *Tokens) {
	// #nosec G124 -- Secure follows COOKIE_SECURE, which config validation forces on in production
	http.SetCookie(w, &http.Cookie{
		Name: refreshCookie, Value: t.RefreshToken, Path: "/api/v1/auth", Expires: t.RefreshExpiry,
		MaxAge: int(time.Until(t.RefreshExpiry).Seconds()), HttpOnly: true, Secure: h.cookieSecure, SameSite: http.SameSiteStrictMode,
	})
}

func (h *Handler) clearCookie(w http.ResponseWriter) {
	// #nosec G124 -- Secure follows COOKIE_SECURE, which config validation forces on in production
	http.SetCookie(w, &http.Cookie{Name: refreshCookie, Value: "", Path: "/api/v1/auth", MaxAge: -1,
		HttpOnly: true, Secure: h.cookieSecure, SameSite: http.SameSiteStrictMode})
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) error {
	var req loginRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if _, err := mail.ParseAddress(email); err != nil || req.Password == "" || len(req.Password) > 256 {
		return httpx.Validation(map[string]string{"email": "a valid email is required", "password": "is required"})
	}
	ip := httpx.MetaFrom(r.Context()).IP
	for _, k := range []string{"login:ip:" + ip, "login:email:" + email} {
		if ok, retry := h.lim.Allow(k, h.loginPerMin); !ok {
			w.Header().Set("Retry-After", strconv.Itoa(retry))
			return httpx.ErrRateLimited
		}
	}
	t, err := h.svc.Login(r.Context(), email, req.Password, clientInfo(r))
	if err != nil {
		return err
	}
	h.setCookie(w, t)
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, tokenResponse{AccessToken: t.AccessToken, TokenType: "Bearer", ExpiresIn: t.ExpiresIn, User: t.User})
	return nil
}

func (h *Handler) refresh(w http.ResponseWriter, r *http.Request) error {
	c, err := r.Cookie(refreshCookie)
	if err != nil {
		return ErrInvalidRefreshToken
	}
	t, err := h.svc.Refresh(r.Context(), c.Value, clientInfo(r))
	if err != nil {
		h.clearCookie(w)
		return err
	}
	h.setCookie(w, t)
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, tokenResponse{AccessToken: t.AccessToken, TokenType: "Bearer", ExpiresIn: t.ExpiresIn, User: t.User})
	return nil
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) error {
	p, _ := PrincipalFrom(r.Context())
	if err := h.svc.Logout(r.Context(), p); err != nil {
		return err
	}
	h.clearCookie(w)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *Handler) logoutAll(w http.ResponseWriter, r *http.Request) error {
	p, _ := PrincipalFrom(r.Context())
	if err := h.svc.LogoutAll(r.Context(), p); err != nil {
		return err
	}
	h.clearCookie(w)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) error {
	p, _ := PrincipalFrom(r.Context())
	u, err := h.svc.Me(r.Context(), p)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, u)
	return nil
}
