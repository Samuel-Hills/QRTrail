package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"qrtrail/internal/api"
	"qrtrail/internal/config"
	"qrtrail/internal/events"
	"qrtrail/internal/jobs"
	"qrtrail/internal/store"
	"qrtrail/internal/web"
)

const (
	testUser     = "operator"
	testPassword = "correct horse battery"
	redirectBase = "https://qr.test/r/"
)

type env struct {
	t        *testing.T
	jar      *cookiejar.Jar
	ts       *httptest.Server
	st       *store.Store
	rec      *events.Recorder
	setupTok string
	csrf     string
	token    string // API token with read+write
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{
		Listen:          "127.0.0.1:0",
		DataDir:         dir,
		RedirectBaseURL: redirectBase,
		MaxCodesPerJob:  1000,
		SecureCookies:   false, // the test server speaks plain http
	}
	rec := events.NewRecorder(st, 10000, log)
	runner := jobs.New(st, log)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := runner.Start(ctx); err != nil {
		t.Fatal(err)
	}
	srv := api.New(api.Deps{Config: cfg, Store: st, Recorder: rec, Jobs: runner, Logger: log, Web: web.Assets()})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	tok, err := srv.IssueSetupToken(ctx)
	if err != nil {
		t.Fatal(err)
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, jar: jar, ts: ts, st: st, rec: rec, setupTok: tok}
	return e
}

type resp struct {
	status int
	body   map[string]any
	raw    []byte
	header http.Header
}

func (e *env) req(method, path string, body any, headers map[string]string) resp {
	e.t.Helper()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			e.t.Fatal(err)
		}
		rdr = bytes.NewReader(b)
	}
	r, err := http.NewRequest(method, e.ts.URL+path, rdr)
	if err != nil {
		e.t.Fatal(err)
	}
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	c := &http.Client{Jar: e.jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Do(r)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	out := resp{status: res.StatusCode, raw: raw, header: res.Header}
	_ = json.Unmarshal(raw, &out.body)
	return out
}

func (e *env) auth() map[string]string {
	if e.token != "" {
		return map[string]string{"Authorization": "Bearer " + e.token}
	}
	return map[string]string{"X-CSRF-Token": e.csrf}
}

// signIn performs first-run setup and a password login, then creates a
// read+write API token for scripted calls.
func (e *env) signIn() {
	e.t.Helper()
	if r := e.req("POST", "/api/v1/setup", map[string]string{"setup_token": "wrong", "username": testUser, "password": testPassword}, nil); r.status != http.StatusForbidden {
		e.t.Fatalf("setup with wrong token: want 403, got %d", r.status)
	}
	if r := e.req("POST", "/api/v1/setup", map[string]string{"setup_token": e.setupTok, "username": testUser, "password": testPassword}, nil); r.status != http.StatusCreated {
		e.t.Fatalf("setup: want 201, got %d %s", r.status, r.raw)
	}
	if r := e.req("POST", "/api/v1/setup", map[string]string{"setup_token": e.setupTok, "username": "other", "password": testPassword}, nil); r.status != http.StatusConflict {
		e.t.Fatalf("second setup: want 409, got %d", r.status)
	}
	r := e.req("POST", "/api/v1/auth/login", map[string]string{"username": testUser, "password": testPassword}, nil)
	if r.status != http.StatusOK {
		e.t.Fatalf("login: %d %s", r.status, r.raw)
	}
	e.csrf, _ = r.body["csrf_token"].(string)
	if e.csrf == "" {
		e.t.Fatal("login returned no CSRF token")
	}
	tr := e.req("POST", "/api/v1/tokens", map[string]any{"name": "test"}, map[string]string{"X-CSRF-Token": e.csrf})
	if tr.status != http.StatusCreated {
		e.t.Fatalf("create token: %d %s", tr.status, tr.raw)
	}
	e.token, _ = tr.body["token"].(string)
}

func (e *env) mustOK(r resp, want int) resp {
	e.t.Helper()
	if r.status != want {
		e.t.Fatalf("want HTTP %d, got %d: %s", want, r.status, r.raw)
	}
	return r
}

// waitJob polls a job until it succeeds, failing the test on failure.
func (e *env) waitJob(id float64) {
	e.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		r := e.mustOK(e.req("GET", fmt.Sprintf("/api/v1/jobs/%d", int64(id)), nil, e.auth()), 200)
		switch r.body["status"] {
		case "succeeded":
			return
		case "failed":
			e.t.Fatalf("job failed: %v", r.body["error"])
		}
		time.Sleep(20 * time.Millisecond)
	}
	e.t.Fatal("job did not finish in time")
}

func (e *env) redirect(publicID string, method string, ua string, query string) resp {
	e.t.Helper()
	path := "/r/" + publicID
	if query != "" {
		path += "?" + query
	}
	h := map[string]string{}
	if ua != "" {
		h["User-Agent"] = ua
	}
	return e.req(method, path, nil, h)
}

const humanUA = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1"

func TestPhase1EndToEnd(t *testing.T) {
	e := newEnv(t)

	// Unauthenticated management calls are refused before any setup.
	e.mustOK(e.req("GET", "/api/v1/campaigns", nil, nil), http.StatusUnauthorized)

	e.signIn()

	// Session cookies alone cannot change state: CSRF header is required.
	e.mustOK(e.req("POST", "/api/v1/campaigns", map[string]any{
		"name": "Zurich Posters", "destination": "https://example.com/launch",
	}, nil), http.StatusForbidden)

	cres := e.mustOK(e.req("POST", "/api/v1/campaigns", map[string]any{
		"name": "Zurich Posters", "destination": "https://example.com/launch", "tags": []string{"Print"},
	}, e.auth()), http.StatusCreated)
	campaignID := cres.body["id"].(float64)
	if cres.body["slug"] != "zurich-posters" {
		t.Fatalf("slug derived wrongly: %v", cres.body["slug"])
	}

	// Batch and generation of 250 codes via an asynchronous job.
	bres := e.mustOK(e.req("POST", fmt.Sprintf("/api/v1/campaigns/%d/batches", int(campaignID)), map[string]any{
		"name": "Launch A3", "label_prefix": "zrh", "design": "poster-a3",
	}, e.auth()), http.StatusCreated)
	batchID := bres.body["id"].(float64)
	if bres.body["label_prefix"] != "ZRH" {
		t.Fatalf("label prefix should be uppercased, got %v", bres.body["label_prefix"])
	}
	// Second batch with the same prefix must be rejected: labels are never reused.
	e.mustOK(e.req("POST", fmt.Sprintf("/api/v1/campaigns/%d/batches", int(campaignID)), map[string]any{
		"name": "Dup", "label_prefix": "ZRH",
	}, e.auth()), http.StatusConflict)

	job := e.mustOK(e.req("POST", fmt.Sprintf("/api/v1/batches/%d/generate", int(batchID)), map[string]int{"count": 250}, e.auth()), http.StatusAccepted)
	e.waitJob(job.body["id"].(float64))

	e.mustOK(e.req("POST", fmt.Sprintf("/api/v1/batches/%d/generate", int(batchID)), map[string]int{"count": 5000}, e.auth()), http.StatusBadRequest)

	// Enumerate codes and check labels are sequential and public IDs distinct.
	seen := map[string]bool{}
	labels := map[string]bool{}
	after := ""
	total := 0
	var firstPublic string
	for {
		path := fmt.Sprintf("/api/v1/codes?campaign=%d&limit=100", int(campaignID))
		if after != "" {
			path += "&after=" + after
		}
		page := e.mustOK(e.req("GET", path, nil, e.auth()), 200)
		items := page.body["items"].([]any)
		for _, it := range items {
			m := it.(map[string]any)
			pid := m["public_id"].(string)
			if seen[pid] {
				t.Fatalf("duplicate public id %s", pid)
			}
			seen[pid] = true
			labels[m["label"].(string)] = true
			if firstPublic == "" {
				firstPublic = pid
			}
			if !strings.HasPrefix(m["redirect_url"].(string), redirectBase) {
				t.Fatalf("redirect URL %v does not use base", m["redirect_url"])
			}
			total++
		}
		if page.body["next_after"] == nil {
			break
		}
		after = fmt.Sprintf("%.0f", page.body["next_after"].(float64))
	}
	if total != 250 {
		t.Fatalf("want 250 codes, got %d", total)
	}
	for _, want := range []string{"ZRH-0001", "ZRH-0250"} {
		if !labels[want] {
			t.Fatalf("missing label %s", want)
		}
	}

	// Collect two codes: one to be opened, one to be left unopened.
	openCode := firstPublic
	codeRes := e.mustOK(e.req("GET", "/api/v1/codes?label=ZRH-0001", nil, e.auth()), 200)
	codeID := codeRes.body["items"].([]any)[0].(map[string]any)["id"].(float64)

	// Redirects: 302 to the campaign destination, no cookies, no-store.
	r := e.redirect(openCode, "GET", humanUA, "")
	if r.status != http.StatusFound || r.header.Get("Location") != "https://example.com/launch" {
		t.Fatalf("redirect: status %d location %q", r.status, r.header.Get("Location"))
	}
	if len(r.header.Values("Set-Cookie")) != 0 {
		t.Fatal("public redirect must not set cookies")
	}
	if !strings.Contains(r.header.Get("Cache-Control"), "no-store") {
		t.Fatalf("redirect must not be cached: %q", r.header.Get("Cache-Control"))
	}

	// Query parameters never choose the target (no open redirect).
	r = e.redirect(openCode, "GET", humanUA, "url=https://evil.example/&next=//evil")
	if r.header.Get("Location") != "https://example.com/launch" {
		t.Fatalf("query parameter changed target: %q", r.header.Get("Location"))
	}

	// HEAD and bot requests are answered but classified separately.
	if r := e.redirect(openCode, "HEAD", humanUA, ""); r.status != http.StatusFound {
		t.Fatalf("HEAD: want 302, got %d", r.status)
	}
	e.redirect(openCode, "GET", "Slackbot-LinkExpanding 1.0", "")
	e.redirect(openCode, "GET", "", "")

	// Unknown and malformed identifiers.
	if r := e.redirect("AAAAAAAAAAAA", "GET", humanUA, ""); r.status != http.StatusNotFound {
		t.Fatalf("unknown id: want 404, got %d", r.status)
	}
	if r := e.redirect("short", "GET", humanUA, ""); r.status != http.StatusNotFound {
		t.Fatalf("malformed id: want 404, got %d", r.status)
	}
	if r := e.redirect(openCode, "POST", humanUA, ""); r.status != http.StatusMethodNotAllowed {
		t.Fatalf("POST to redirect: want 405, got %d", r.status)
	}

	// Destination precedence: code override > batch > campaign, and clearing reverts.
	e.mustOK(e.req("PATCH", fmt.Sprintf("/api/v1/batches/%d", int(batchID)), map[string]any{"destination": "https://example.com/batch"}, e.auth()), 200)
	if r := e.redirect(openCode, "GET", humanUA, ""); r.header.Get("Location") != "https://example.com/batch" {
		t.Fatalf("batch override not applied: %q", r.header.Get("Location"))
	}
	e.mustOK(e.req("PATCH", fmt.Sprintf("/api/v1/codes/%d", int(codeID)), map[string]any{"destination": "https://example.com/code"}, e.auth()), 200)
	if r := e.redirect(openCode, "GET", humanUA, ""); r.header.Get("Location") != "https://example.com/code" {
		t.Fatalf("code override not applied: %q", r.header.Get("Location"))
	}
	// The printed URL is unchanged by any of this.
	if got := e.mustOK(e.req("GET", fmt.Sprintf("/api/v1/codes/%d", int(codeID)), nil, e.auth()), 200).body["redirect_url"]; got != redirectBase+openCode {
		t.Fatalf("redirect URL changed: %v", got)
	}
	e.mustOK(e.req("PATCH", fmt.Sprintf("/api/v1/codes/%d", int(codeID)), map[string]any{"destination": nil}, e.auth()), 200)
	e.mustOK(e.req("PATCH", fmt.Sprintf("/api/v1/batches/%d", int(batchID)), map[string]any{"destination": nil}, e.auth()), 200)
	if r := e.redirect(openCode, "GET", humanUA, ""); r.header.Get("Location") != "https://example.com/launch" {
		t.Fatalf("clearing overrides should inherit campaign: %q", r.header.Get("Location"))
	}

	// Campaign destination change propagates without touching codes.
	e.mustOK(e.req("PATCH", fmt.Sprintf("/api/v1/campaigns/%d", int(campaignID)), map[string]any{"destination": "https://example.com/new"}, e.auth()), 200)
	if r := e.redirect(openCode, "GET", humanUA, ""); r.header.Get("Location") != "https://example.com/new" {
		t.Fatalf("campaign change not applied: %q", r.header.Get("Location"))
	}

	// Unsafe destinations are rejected everywhere they can be written.
	for _, bad := range []string{"http://example.com/", "javascript:alert(1)", "data:text/html,x", "https://user:pw@example.com/", "https://qr.test/r/ABCDEFGHJKLM", "https://", "https://exa mple.com"} {
		e.mustOK(e.req("PATCH", fmt.Sprintf("/api/v1/codes/%d", int(codeID)), map[string]any{"destination": bad}, e.auth()), http.StatusBadRequest)
	}

	// Inactive codes: 410 and recorded as inactive; campaign archive does the same.
	e.mustOK(e.req("PATCH", fmt.Sprintf("/api/v1/codes/%d", int(codeID)), map[string]any{"status": "disabled"}, e.auth()), 200)
	if r := e.redirect(openCode, "GET", humanUA, ""); r.status != http.StatusGone {
		t.Fatalf("disabled code: want 410, got %d", r.status)
	}
	e.mustOK(e.req("PATCH", fmt.Sprintf("/api/v1/codes/%d", int(codeID)), map[string]any{"status": "active"}, e.auth()), 200)

	// Analytics: flush the pipeline and check attribution.
	e.rec.Drain()
	an := e.mustOK(e.req("GET", fmt.Sprintf("/api/v1/analytics?campaign=%d", int(campaignID)), nil, e.auth()), 200)
	totals := an.body["totals"].(map[string]any)
	// Recorded: 6 likely-human GET redirects (open, query-string open, batch, code, revert, campaign change), 2 automated GETs (Slack preview, empty UA), 1 HEAD, 1 inactive hit. Total 10.
	if totals["requests"].(float64) != 10 {
		t.Fatalf("want 10 attributed requests, got %v", totals["requests"])
	}
	if totals["likely_human_opens"].(float64) != 6 {
		t.Fatalf("want 6 likely human opens, got %v", totals["likely_human_opens"])
	}
	if totals["suspected_automation"].(float64) != 2 {
		t.Fatalf("want 2 automated (bot + empty UA), got %v", totals["suspected_automation"])
	}
	if totals["head_requests"].(float64) != 1 || totals["inactive"].(float64) != 1 {
		t.Fatalf("head/inactive mismatch: %v", totals)
	}
	top := an.body["top_codes"].([]any)
	if len(top) != 1 || top[0].(map[string]any)["label"] != "ZRH-0001" {
		t.Fatalf("top codes wrong: %v", top)
	}
	// The per-code request count agrees with analytics.
	det := e.mustOK(e.req("GET", fmt.Sprintf("/api/v1/codes/%d", int(codeID)), nil, e.auth()), 200)
	if det.body["request_count"].(float64) != 10 {
		t.Fatalf("code request_count mismatch: %v", det.body["request_count"])
	}

	// Unattributable (unknown) ids are not stored.
	e.rec.Drain()
	an2 := e.mustOK(e.req("GET", "/api/v1/analytics", nil, e.auth()), 200)
	if an2.body["totals"].(map[string]any)["requests"].(float64) != 10 {
		t.Fatalf("unknown ids must not be recorded")
	}

	// Destination history is append-only and visible.
	hist := det.body["override_history"].([]any)
	if len(hist) != 2 { // set, then cleared
		t.Fatalf("want 2 history entries (set, cleared), got %d", len(hist))
	}

	// Pages: the dashboard is served with a restrictive CSP.
	dash := e.req("GET", "/", nil, nil)
	if dash.status != 200 || !strings.Contains(string(dash.raw), "QRTrail") {
		t.Fatalf("dashboard not served: %d", dash.status)
	}
	if !strings.Contains(dash.header.Get("Content-Security-Policy"), "script-src 'self'") {
		t.Fatal("missing CSP")
	}
}

func TestTokenScopesAndRevocation(t *testing.T) {
	e := newEnv(t)
	e.signIn()

	ro := e.mustOK(e.req("POST", "/api/v1/tokens", map[string]any{"name": "readonly", "scopes": []string{"read"}}, e.auth()), http.StatusCreated)
	roTok := ro.body["token"].(string)
	roAuth := map[string]string{"Authorization": "Bearer " + roTok}

	e.mustOK(e.req("GET", "/api/v1/campaigns", nil, roAuth), 200)
	e.mustOK(e.req("POST", "/api/v1/campaigns", map[string]any{"name": "x", "destination": "https://example.com"}, roAuth), http.StatusForbidden)
	e.mustOK(e.req("GET", "/api/v1/campaigns", nil, map[string]string{"Authorization": "Bearer nonsense"}), http.StatusUnauthorized)

	// Revoke the read-only token; it must stop working immediately.
	e.mustOK(e.req("DELETE", fmt.Sprintf("/api/v1/tokens/%d", int(ro.body["id"].(float64))), nil, e.auth()), http.StatusNoContent)
	e.mustOK(e.req("GET", "/api/v1/campaigns", nil, roAuth), http.StatusUnauthorized)

	// Logout invalidates the session cookie-based access.
	e.mustOK(e.req("POST", "/api/v1/auth/logout", nil, map[string]string{"X-CSRF-Token": e.csrf}), http.StatusNoContent)
}

func TestSetupTokenExpires(t *testing.T) {
	e := newEnv(t)
	if err := e.st.SetSetting(context.Background(), "setup_token_expires", time.Now().UTC().Add(-time.Minute).Format(store.TimeFormat)); err != nil {
		t.Fatal(err)
	}
	e.mustOK(e.req("POST", "/api/v1/setup", map[string]string{"setup_token": e.setupTok, "username": testUser, "password": testPassword}, nil), http.StatusForbidden)
}

func TestWeakPasswordAndUsernameRejected(t *testing.T) {
	e := newEnv(t)
	e.mustOK(e.req("POST", "/api/v1/setup", map[string]string{"setup_token": e.setupTok, "username": testUser, "password": "short"}, nil), http.StatusBadRequest)
	e.mustOK(e.req("POST", "/api/v1/setup", map[string]string{"setup_token": e.setupTok, "username": "a b", "password": testPassword}, nil), http.StatusBadRequest)
}

func TestCampaignValidation(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	bad := []map[string]any{
		{"name": "", "destination": "https://example.com"},
		{"name": "ok", "destination": "ftp://example.com"},
		{"name": "ok", "destination": "https://qr.test/r/AAAAAAAAAAAA"},
		{"name": "ok", "slug": "123", "destination": "https://example.com"},
		{"name": "ok", "destination": "https://example.com", "tags": []string{"Has Space"}},
		{"name": "ok", "destination": "https://example.com", "starts_at": "2026-02-01T00:00:00Z", "ends_at": "2026-01-01T00:00:00Z"},
		{"name": "ok", "destination": "https://example.com", "unknown_field": true},
	}
	for _, b := range bad {
		e.mustOK(e.req("POST", "/api/v1/campaigns", b, e.auth()), http.StatusBadRequest)
	}
	e.mustOK(e.req("POST", "/api/v1/campaigns", map[string]any{"name": "ok", "destination": "https://example.com"}, e.auth()), http.StatusCreated)
	e.mustOK(e.req("POST", "/api/v1/campaigns", map[string]any{"name": "ok", "destination": "https://example.com"}, e.auth()), http.StatusConflict)
}

func TestArchivedCampaignDisablesRedirects(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	c := e.mustOK(e.req("POST", "/api/v1/campaigns", map[string]any{"name": "Archive me", "destination": "https://example.com/a"}, e.auth()), 201)
	id := int(c.body["id"].(float64))
	b := e.mustOK(e.req("POST", fmt.Sprintf("/api/v1/campaigns/%d/batches", id), map[string]any{"name": "b", "label_prefix": "ARC"}, e.auth()), 201)
	j := e.mustOK(e.req("POST", fmt.Sprintf("/api/v1/batches/%d/generate", int(b.body["id"].(float64))), map[string]int{"count": 3}, e.auth()), 202)
	e.waitJob(j.body["id"].(float64))
	code := e.mustOK(e.req("GET", "/api/v1/codes?label=ARC-0002", nil, e.auth()), 200).body["items"].([]any)[0].(map[string]any)
	pid := code["public_id"].(string)

	e.mustOK(e.req("PATCH", fmt.Sprintf("/api/v1/campaigns/%d", id), map[string]any{"status": "archived"}, e.auth()), 200)
	if r := e.redirect(pid, "GET", humanUA, ""); r.status != http.StatusGone {
		t.Fatalf("archived campaign: want 410, got %d", r.status)
	}
	e.mustOK(e.req("POST", fmt.Sprintf("/api/v1/batches/%d/generate", int(b.body["id"].(float64))), map[string]int{"count": 1}, e.auth()), http.StatusConflict)
}

func TestGenerateRejectsBadCounts(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	c := e.mustOK(e.req("POST", "/api/v1/campaigns", map[string]any{"name": "campaign c", "destination": "https://example.com"}, e.auth()), 201)
	b := e.mustOK(e.req("POST", fmt.Sprintf("/api/v1/campaigns/%d/batches", int(c.body["id"].(float64))), map[string]any{"name": "b", "label_prefix": "BAD"}, e.auth()), 201)
	path := fmt.Sprintf("/api/v1/batches/%d/generate", int(b.body["id"].(float64)))
	e.mustOK(e.req("POST", path, map[string]int{"count": 0}, e.auth()), 400)
	e.mustOK(e.req("POST", path, map[string]int{"count": -4}, e.auth()), 400)
	e.mustOK(e.req("POST", path, map[string]int{"count": 1001}, e.auth()), 400)
}

func TestClassification(t *testing.T) {
	// Covered in the events package; here we assert the redirect pipeline
	// stores a usable device category for a mobile browser.
	e := newEnv(t)
	e.signIn()
	c := e.mustOK(e.req("POST", "/api/v1/campaigns", map[string]any{"name": "dev", "destination": "https://example.com"}, e.auth()), 201)
	b := e.mustOK(e.req("POST", fmt.Sprintf("/api/v1/campaigns/%d/batches", int(c.body["id"].(float64))), map[string]any{"name": "b", "label_prefix": "DEV"}, e.auth()), 201)
	j := e.mustOK(e.req("POST", fmt.Sprintf("/api/v1/batches/%d/generate", int(b.body["id"].(float64))), map[string]int{"count": 1}, e.auth()), 202)
	e.waitJob(j.body["id"].(float64))
	pid := e.mustOK(e.req("GET", "/api/v1/codes?label=DEV-0001", nil, e.auth()), 200).body["items"].([]any)[0].(map[string]any)["public_id"].(string)
	e.redirect(pid, "GET", humanUA, "")
	e.rec.Drain()
	an := e.mustOK(e.req("GET", "/api/v1/analytics?batch="+fmt.Sprintf("%d", int(b.body["id"].(float64))), nil, e.auth()), 200)
	dev := an.body["by_device"].([]any)
	if len(dev) != 1 || dev[0].(map[string]any)["key"] != "mobile" {
		t.Fatalf("device breakdown wrong: %v", dev)
	}
	if an.body["by_os"].([]any)[0].(map[string]any)["key"] != "ios" {
		t.Fatalf("os breakdown wrong")
	}
	if an.body["by_browser"].([]any)[0].(map[string]any)["key"] != "safari" {
		t.Fatalf("browser breakdown wrong")
	}
}

func TestLoginFailuresAreRateLimited(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	bad := map[string]string{"username": testUser, "password": "definitely wrong password"}
	// Per-user limit: 10 failures per 15 minutes.
	for i := 0; i < 10; i++ {
		e.mustOK(e.req("POST", "/api/v1/auth/login", bad, nil), http.StatusUnauthorized)
	}
	r := e.mustOK(e.req("POST", "/api/v1/auth/login", bad, nil), http.StatusTooManyRequests)
	if r.body["error"].(map[string]any)["code"] != "rate_limited" {
		t.Fatalf("wrong error code: %v", r.body)
	}
	// Even the right password is refused while the account is locked.
	e.mustOK(e.req("POST", "/api/v1/auth/login", map[string]string{"username": testUser, "password": testPassword}, nil), http.StatusTooManyRequests)
}

func TestEmptyListsAreArraysNotNull(t *testing.T) {
	e := newEnv(t)
	e.signIn()
	r := e.mustOK(e.req("GET", "/api/v1/campaigns", nil, e.auth()), 200)
	if _, ok := r.body["items"].([]any); !ok {
		t.Fatalf("empty campaign list must be [], got %s", r.raw)
	}
	r = e.mustOK(e.req("GET", "/api/v1/jobs", nil, e.auth()), 200)
	if _, ok := r.body["items"].([]any); !ok {
		t.Fatalf("empty job list must be [], got %s", r.raw)
	}
}
