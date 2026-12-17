package api

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"qrtrail/internal/auth"
	"qrtrail/internal/ids"
	"qrtrail/internal/store"
)

// principal is the authenticated caller of a management request.
type principal struct {
	UserID   int64
	Username string
	Scopes   []string
	Session  bool   // true when authenticated by the dashboard cookie
	CSRF     string // CSRF token bound to the session
}

func (p principal) can(scope string) bool {
	for _, s := range p.Scopes {
		if s == scope {
			return true
		}
	}
	return false
}

// authenticate accepts a bearer token or a session cookie. A presented but
// invalid bearer token is rejected rather than falling back to the cookie.
func (s *Server) authenticate(r *http.Request) (principal, error) {
	ctx := r.Context()
	if h := r.Header.Get("Authorization"); h != "" {
		tok, ok := strings.CutPrefix(h, "Bearer ")
		if !ok || tok == "" {
			return principal{}, unauthorized("malformed Authorization header")
		}
		t, err := s.Store.APITokenByHash(ctx, ids.HashSecret(strings.TrimSpace(tok)))
		if err != nil {
			return principal{}, unauthorized("invalid or revoked API token")
		}
		_ = s.Store.TouchAPIToken(ctx, t.ID)
		u, err := s.Store.UserByID(ctx, t.UserID)
		if err != nil {
			return principal{}, unauthorized("invalid or revoked API token")
		}
		return principal{UserID: u.ID, Username: u.Username, Scopes: t.Scopes}, nil
	}

	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return principal{}, unauthorized("authentication required")
	}
	sess, err := s.Store.SessionByTokenHash(ctx, ids.HashSecret(c.Value))
	if err != nil {
		return principal{}, unauthorized("session expired; sign in again")
	}
	return principal{
		UserID:   sess.UserID,
		Username: sess.Username,
		Scopes:   []string{"read", "write"},
		Session:  true,
		CSRF:     sess.CSRFToken,
	}, nil
}

type setupStatusResponse struct {
	NeedsSetup bool `json:"needs_setup"`
}

func (s *Server) handleSetupStatus(w http.ResponseWriter, r *http.Request) error {
	n, err := s.Store.CountUsers(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, setupStatusResponse{NeedsSetup: n == 0})
	return nil
}

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		SetupToken string `json:"setup_token"`
		Username   string `json:"username"`
		Password   string `json:"password"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	ctx := r.Context()

	// Serialise setup attempts so two concurrent requests cannot both succeed.
	s.setupMu.Lock()
	defer s.setupMu.Unlock()

	n, err := s.Store.CountUsers(ctx)
	if err != nil {
		return err
	}
	if n > 0 {
		return conflict("setup is already complete; sign in instead")
	}
	if err := s.checkSetupToken(ctx, in.SetupToken); err != nil {
		return err
	}
	if !namePattern.MatchString(in.Username) {
		return badRequest("username must be 3-64 characters: letters, digits, '.', '_' or '-'")
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		return badRequest(err.Error())
	}
	u, err := s.Store.CreateUser(ctx, in.Username, hash)
	if err != nil {
		return err
	}
	_ = s.Store.DeleteSetting(ctx, keySetupHash)
	_ = s.Store.DeleteSetting(ctx, keySetupExpiry)
	s.Logger.Info("first-run setup complete", "username", u.Username)
	writeJSON(w, http.StatusCreated, map[string]string{"username": u.Username})
	return nil
}

func (s *Server) checkSetupToken(ctx context.Context, token string) error {
	stored, err := s.Store.GetSetting(ctx, keySetupHash)
	if err != nil {
		return forbidden("no setup token is active; restart the server to obtain one")
	}
	expiry, err := s.Store.GetSetting(ctx, keySetupExpiry)
	if err != nil {
		return forbidden("no setup token is active; restart the server to obtain one")
	}
	exp, err := time.Parse(store.TimeFormat, expiry)
	if err != nil || time.Now().UTC().After(exp) {
		return forbidden("the setup token has expired; restart the server to obtain one")
	}
	if subtle.ConstantTimeCompare([]byte(ids.HashSecret(strings.TrimSpace(token))), []byte(stored)) != 1 {
		return forbidden("invalid setup token")
	}
	return nil
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	u, err := s.verifyCredentials(r, in.Username, in.Password)
	if err != nil {
		return err
	}

	token, err := ids.NewSecret()
	if err != nil {
		return err
	}
	csrf, err := ids.NewSecret()
	if err != nil {
		return err
	}
	expires := time.Now().UTC().Add(sessionTTL)
	if err := s.Store.CreateSession(ctx, ids.HashSecret(token), u.ID, csrf, expires); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		MaxAge:   int(sessionTTL.Seconds()),
		HttpOnly: true,
		Secure:   s.Config.SecureCookies,
		SameSite: http.SameSiteLaxMode,
	})
	writeJSON(w, http.StatusOK, map[string]string{"username": u.Username, "csrf_token": csrf})
	return nil
}

// handlePasswordToken exchanges a username and password for a new API token.
// The CLI uses this once during `qrtrail login`; the token is shown only here.
func (s *Server) handlePasswordToken(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Name     string `json:"name"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	u, err := s.verifyCredentials(r, in.Username, in.Password)
	if err != nil {
		return err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = "cli"
	}
	if len(name) > 80 {
		return badRequest("token name must be at most 80 characters")
	}
	return s.issueToken(w, r, u.ID, name, []string{"read", "write"})
}

// verifyCredentials checks a username and password, enforcing the failure
// limits. Both the client address and the username are limited, so neither
// a single host nor a single account can be guessed at without bound.
func (s *Server) verifyCredentials(r *http.Request, username, password string) (store.User, error) {
	now := time.Now()
	name := strings.ToLower(strings.TrimSpace(username))
	ipKey := "ip:" + clientIP(r)
	userKey := "user:" + name
	if wait := s.loginByIP.retryAfter(ipKey, now); wait > 0 {
		return store.User{}, tooManyAttempts(wait)
	}
	if wait := s.loginByUser.retryAfter(userKey, now); wait > 0 {
		return store.User{}, tooManyAttempts(wait)
	}

	u, err := s.Store.UserByUsername(r.Context(), name)
	if errors.Is(err, store.ErrNotFound) || (err == nil && !auth.VerifyPassword(password, u.PasswordHash)) {
		s.loginByIP.recordFailure(ipKey, now)
		s.loginByUser.recordFailure(userKey, now)
		return store.User{}, unauthorized("invalid username or password")
	}
	if err != nil {
		return store.User{}, err
	}
	s.loginByUser.reset(userKey)
	return u, nil
}

func tooManyAttempts(wait time.Duration) error {
	secs := int(wait.Seconds()) + 1
	return &apiError{
		Status:  http.StatusTooManyRequests,
		Code:    "rate_limited",
		Message: "too many failed sign-in attempts; try again in " + strconv.Itoa(secs) + " seconds",
	}
}

func (s *Server) issueToken(w http.ResponseWriter, r *http.Request, userID int64, name string, scopes []string) error {
	secret, err := ids.NewSecret()
	if err != nil {
		return err
	}
	t, err := s.Store.CreateAPIToken(r.Context(), userID, name, ids.HashSecret(secret), scopes)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id":     t.ID,
		"name":   t.Name,
		"scopes": t.Scopes,
		"token":  secret, // shown exactly once
	})
	return nil
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request, p principal) error {
	if p.Session {
		if c, err := r.Cookie(sessionCookie); err == nil {
			if err := s.Store.DeleteSession(r.Context(), ids.HashSecret(c.Value)); err != nil {
				return err
			}
		}
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: s.Config.SecureCookies, SameSite: http.SameSiteLaxMode,
	})
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) handleMe(w http.ResponseWriter, _ *http.Request, p principal) error {
	resp := map[string]any{"username": p.Username, "scopes": p.Scopes, "session": p.Session}
	if p.Session {
		resp["csrf_token"] = p.CSRF
	}
	writeJSON(w, http.StatusOK, resp)
	return nil
}

func (s *Server) handleListTokens(w http.ResponseWriter, r *http.Request, p principal) error {
	tokens, err := s.Store.ListAPITokens(r.Context(), p.UserID)
	if err != nil {
		return err
	}
	out := make([]map[string]any, 0, len(tokens))
	for _, t := range tokens {
		out = append(out, map[string]any{
			"id": t.ID, "name": t.Name, "scopes": t.Scopes, "created_at": t.CreatedAt,
			"last_used_at": nullable(t.LastUsedAt), "revoked_at": nullable(t.RevokedAt),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
	return nil
}

func (s *Server) handleCreateToken(w http.ResponseWriter, r *http.Request, p principal) error {
	var in struct {
		Name   string   `json:"name"`
		Scopes []string `json:"scopes"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 80 {
		return badRequest("token name is required (at most 80 characters)")
	}
	scopes := in.Scopes
	if len(scopes) == 0 {
		scopes = []string{"read", "write"}
	}
	for _, sc := range scopes {
		if sc != "read" && sc != "write" {
			return badRequest("scopes must be 'read' or 'write'")
		}
	}
	return s.issueToken(w, r, p.UserID, name, scopes)
}

func (s *Server) handleRevokeToken(w http.ResponseWriter, r *http.Request, p principal) error {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		return notFound("token")
	}
	if err := s.Store.RevokeAPIToken(r.Context(), p.UserID, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("token")
		}
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}
