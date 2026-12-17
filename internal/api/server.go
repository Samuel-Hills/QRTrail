// Package api implements the public redirect route, the authenticated
// management API under /api/v1, and the dashboard static files.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"qrtrail/internal/config"
	"qrtrail/internal/events"
	"qrtrail/internal/ids"
	"qrtrail/internal/jobs"
	"qrtrail/internal/store"
)

// Version is reported by the status endpoint.
const Version = "0.1.0"

const (
	sessionCookie  = "qrtrail_session"
	sessionTTL     = 14 * 24 * time.Hour
	maxBodyBytes   = 1 << 20
	setupTokenTTL  = time.Hour
	keySetupHash   = "setup_token_hash"
	keySetupExpiry = "setup_token_expires"
)

// Deps are the collaborators the server needs.
type Deps struct {
	Config   config.Config
	Store    *store.Store
	Recorder *events.Recorder
	Jobs     *jobs.Runner
	Logger   *slog.Logger
	Web      fs.FS // dashboard files, rooted at the directory holding index.html
}

// Server is the HTTP handler tree.
type Server struct {
	Deps
	mux         *http.ServeMux
	setupMu     sync.Mutex
	loginByIP   *failureLimiter
	loginByUser *failureLimiter
}

// New builds a server and registers all routes.
func New(d Deps) *Server {
	s := &Server{
		Deps:        d,
		mux:         http.NewServeMux(),
		loginByIP:   newFailureLimiter(loginIPMaxFailures, loginWindow),
		loginByUser: newFailureLimiter(loginUserMaxFailures, loginWindow),
	}
	s.routes()
	return s
}

// Handler returns the fully wrapped HTTP handler.
func (s *Server) Handler() http.Handler {
	return s.recoverMiddleware(s.securityHeaders(s.logMiddleware(s.mux)))
}

func (s *Server) routes() {
	// Public redirect route and health probes.
	s.mux.HandleFunc("GET /r/{id}", s.handleRedirect)
	s.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	s.mux.HandleFunc("GET /readyz", s.handleReady)

	// Dashboard.
	s.mux.HandleFunc("GET /{$}", s.handleIndex)
	s.mux.Handle("GET /assets/", http.StripPrefix("/assets/", http.FileServerFS(s.Web)))

	// Setup and authentication.
	s.mux.HandleFunc("GET /api/v1/setup", s.public(s.handleSetupStatus))
	s.mux.HandleFunc("POST /api/v1/setup", s.public(s.handleSetup))
	s.mux.HandleFunc("POST /api/v1/auth/login", s.public(s.handleLogin))
	s.mux.HandleFunc("POST /api/v1/auth/tokens", s.public(s.handlePasswordToken))
	s.mux.HandleFunc("POST /api/v1/auth/logout", s.authed(s.handleLogout))
	s.mux.HandleFunc("GET /api/v1/auth/me", s.authed(s.handleMe))
	s.mux.HandleFunc("GET /api/v1/tokens", s.authed(s.handleListTokens))
	s.mux.HandleFunc("POST /api/v1/tokens", s.authed(s.handleCreateToken))
	s.mux.HandleFunc("DELETE /api/v1/tokens/{id}", s.authed(s.handleRevokeToken))

	// Campaigns, batches, codes.
	s.mux.HandleFunc("GET /api/v1/campaigns", s.authed(s.handleListCampaigns))
	s.mux.HandleFunc("POST /api/v1/campaigns", s.authed(s.handleCreateCampaign))
	s.mux.HandleFunc("GET /api/v1/campaigns/{ref}", s.authed(s.handleGetCampaign))
	s.mux.HandleFunc("PATCH /api/v1/campaigns/{ref}", s.authed(s.handleUpdateCampaign))
	s.mux.HandleFunc("GET /api/v1/campaigns/{ref}/batches", s.authed(s.handleListBatches))
	s.mux.HandleFunc("POST /api/v1/campaigns/{ref}/batches", s.authed(s.handleCreateBatch))
	s.mux.HandleFunc("GET /api/v1/batches/{id}", s.authed(s.handleGetBatch))
	s.mux.HandleFunc("PATCH /api/v1/batches/{id}", s.authed(s.handleUpdateBatch))
	s.mux.HandleFunc("POST /api/v1/batches/{id}/generate", s.authed(s.handleGenerate))
	s.mux.HandleFunc("GET /api/v1/codes", s.authed(s.handleListCodes))
	s.mux.HandleFunc("GET /api/v1/codes/{id}", s.authed(s.handleGetCode))
	s.mux.HandleFunc("PATCH /api/v1/codes/{id}", s.authed(s.handleUpdateCode))

	// Jobs, analytics, system.
	s.mux.HandleFunc("GET /api/v1/jobs", s.authed(s.handleListJobs))
	s.mux.HandleFunc("GET /api/v1/jobs/{id}", s.authed(s.handleGetJob))
	s.mux.HandleFunc("GET /api/v1/analytics", s.authed(s.handleAnalytics))
	s.mux.HandleFunc("GET /api/v1/system/status", s.authed(s.handleSystemStatus))
}

// apiError is an error with an HTTP status and a stable machine code.
type apiError struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *apiError) Error() string { return e.Message }

func badRequest(msg string) error {
	return &apiError{Status: http.StatusBadRequest, Code: "invalid_request", Message: msg}
}

func notFound(what string) error {
	return &apiError{Status: http.StatusNotFound, Code: "not_found", Message: what + " not found"}
}

func conflict(msg string) error {
	return &apiError{Status: http.StatusConflict, Code: "conflict", Message: msg}
}

func forbidden(msg string) error {
	return &apiError{Status: http.StatusForbidden, Code: "forbidden", Message: msg}
}

func unauthorized(msg string) error {
	return &apiError{Status: http.StatusUnauthorized, Code: "unauthorized", Message: msg}
}

type apiHandler func(w http.ResponseWriter, r *http.Request) error
type authedHandler func(w http.ResponseWriter, r *http.Request, p principal) error

func (s *Server) public(h apiHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			s.writeError(w, r, err)
		}
	}
}

func (s *Server) authed(h authedHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, err := s.authenticate(r)
		if err != nil {
			s.writeError(w, r, err)
			return
		}
		needed := "read"
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			needed = "write"
		}
		if !p.can(needed) {
			s.writeError(w, r, forbidden("this credential lacks the '"+needed+"' scope"))
			return
		}
		if p.Session && needed == "write" && !csrfMatches(r.Header.Get("X-CSRF-Token"), p.CSRF) {
			s.writeError(w, r, forbidden("missing or invalid CSRF token"))
			return
		}
		if err := h(w, r, p); err != nil {
			s.writeError(w, r, err)
		}
	}
}

func (s *Server) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var ae *apiError
	if errors.As(err, &ae) {
		writeJSON(w, ae.Status, map[string]any{"error": ae})
		return
	}
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": &apiError{Code: "not_found", Message: "not found"}})
		return
	}
	if errors.Is(err, store.ErrConflict) {
		writeJSON(w, http.StatusConflict, map[string]any{"error": &apiError{Code: "conflict", Message: "resource already exists"}})
		return
	}
	s.Logger.Error("request failed", "method", r.Method, "path", r.URL.Path, "error", err)
	writeJSON(w, http.StatusInternalServerError, map[string]any{"error": &apiError{Code: "internal", Message: "internal error"}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// decodeJSON parses a strict JSON body with a size limit.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return badRequest("invalid JSON body: " + err.Error())
	}
	return nil
}

// nullableString distinguishes an absent field, an explicit null and a value.
type nullableString struct {
	Set   bool
	Null  bool
	Value string
}

func (n *nullableString) UnmarshalJSON(b []byte) error {
	n.Set = true
	if string(b) == "null" {
		n.Null = true
		return nil
	}
	return json.Unmarshal(b, &n.Value)
}

// ptr returns nil for "clear", a pointer to the value otherwise.
func (n nullableString) ptr() *string {
	if n.Null {
		return nil
	}
	v := n.Value
	return &v
}

var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}$`)

var labelPrefixPattern = regexp.MustCompile(`^[A-Z0-9]{2,12}$`)

var namePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{3,64}$`)

func isAllDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// slugify turns a name into a candidate slug.
func slugify(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}

func csrfMatches(got, want string) bool {
	if got == "" || want == "" || len(got) != len(want) {
		return false
	}
	var diff byte
	for i := 0; i < len(got); i++ {
		diff |= got[i] ^ want[i]
	}
	return diff == 0
}

// IssueSetupToken creates a one-time first-run token, valid for an hour, and
// returns it so the operator can read it from the server log.
func (s *Server) IssueSetupToken(ctx context.Context) (string, error) {
	tok, err := ids.NewSecret()
	if err != nil {
		return "", err
	}
	if err := s.Store.SetSetting(ctx, keySetupHash, ids.HashSecret(tok)); err != nil {
		return "", err
	}
	expires := time.Now().UTC().Add(setupTokenTTL).Format(store.TimeFormat)
	if err := s.Store.SetSetting(ctx, keySetupExpiry, expires); err != nil {
		return "", err
	}
	return tok, nil
}

func (s *Server) logMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		// Query strings are omitted: they may carry tokens or user input.
		s.Logger.Info("request", "method", r.Method, "path", r.URL.Path,
			"status", rec.status, "duration_ms", time.Since(start).Milliseconds())
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Content-Security-Policy",
			"default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; "+
				"frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				s.Logger.Error("panic serving request", "method", r.Method, "path", r.URL.Path, "panic", fmt.Sprint(rec))
				http.Error(w, "internal error", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.Ping(r.Context()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

func (s *Server) handleIndex(w http.ResponseWriter, _ *http.Request) {
	body, err := fs.ReadFile(s.Web, "index.html")
	if err != nil {
		http.Error(w, "dashboard missing", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(body)
}
