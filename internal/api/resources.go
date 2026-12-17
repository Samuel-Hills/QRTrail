package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"qrtrail/internal/jobs"
	"qrtrail/internal/store"
	"qrtrail/internal/urlpolicy"
)

var tagPattern = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)

var validCodeStatus = map[string]bool{"active": true, "disabled": true, "archived": true}

func parseID(s string) (int64, error) {
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("invalid id %q", s)
	}
	return id, nil
}

// checkDestination applies the URL policy and refuses to point the redirect
// route at itself, which would create redirect loops.
func (s *Server) checkDestination(raw string) (string, error) {
	dest, err := urlpolicy.ValidateDestination(raw, s.Config.AllowHTTPDestinations)
	if err != nil {
		return "", badRequest(err.Error())
	}
	base, _ := url.Parse(s.Config.RedirectBaseURL)
	du, _ := url.Parse(dest)
	if base != nil && du != nil && strings.EqualFold(du.Host, base.Host) && strings.HasPrefix(du.Path, base.Path) {
		return "", badRequest("destination must not point at a QRTrail redirect URL")
	}
	return dest, nil
}

func (s *Server) campaignFromRef(r *http.Request, ref string) (store.Campaign, error) {
	c, err := s.Store.CampaignByRef(r.Context(), ref)
	if errors.Is(err, store.ErrNotFound) {
		return c, notFound("campaign")
	}
	return c, err
}

// ---- campaigns ----

func (s *Server) handleListCampaigns(w http.ResponseWriter, r *http.Request, _ principal) error {
	items, err := s.Store.ListCampaigns(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
	return nil
}

func (s *Server) handleCreateCampaign(w http.ResponseWriter, r *http.Request, _ principal) error {
	var in struct {
		Slug        string   `json:"slug"`
		Name        string   `json:"name"`
		Description string   `json:"description"`
		Tags        []string `json:"tags"`
		Destination string   `json:"destination"`
		StartsAt    *string  `json:"starts_at"`
		EndsAt      *string  `json:"ends_at"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 120 {
		return badRequest("name is required (at most 120 characters)")
	}
	slug := strings.TrimSpace(in.Slug)
	if slug == "" {
		slug = slugify(name)
	}
	if !slugPattern.MatchString(slug) || isAllDigits(slug) {
		return badRequest("slug must be 2-63 lowercase letters, digits or hyphens and not all digits")
	}
	if len(in.Description) > 2000 {
		return badRequest("description must be at most 2000 characters")
	}
	tags, err := normaliseTags(in.Tags)
	if err != nil {
		return err
	}
	dest, err := s.checkDestination(in.Destination)
	if err != nil {
		return err
	}
	starts, err := parseOptionalTime(in.StartsAt, "starts_at")
	if err != nil {
		return err
	}
	ends, err := parseOptionalTime(in.EndsAt, "ends_at")
	if err != nil {
		return err
	}
	if starts != nil && ends != nil && *ends < *starts {
		return badRequest("ends_at must not be before starts_at")
	}

	c, err := s.Store.CreateCampaign(r.Context(), store.CampaignInput{
		Slug: slug, Name: name, Description: in.Description, Tags: tags,
		Destination: dest, StartsAt: starts, EndsAt: ends,
	})
	if errors.Is(err, store.ErrConflict) {
		return conflict("a campaign with slug " + slug + " already exists")
	}
	if err != nil {
		return err
	}
	w.Header().Set("Location", fmt.Sprintf("/api/v1/campaigns/%d", c.ID))
	writeJSON(w, http.StatusCreated, c)
	return nil
}

func (s *Server) handleGetCampaign(w http.ResponseWriter, r *http.Request, _ principal) error {
	c, err := s.campaignFromRef(r, r.PathValue("ref"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, c)
	return nil
}

func (s *Server) handleUpdateCampaign(w http.ResponseWriter, r *http.Request, _ principal) error {
	var in struct {
		Name        *string   `json:"name"`
		Description *string   `json:"description"`
		Tags        *[]string `json:"tags"`
		Destination *string   `json:"destination"`
		Status      *string   `json:"status"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	c, err := s.campaignFromRef(r, r.PathValue("ref"))
	if err != nil {
		return err
	}
	var p store.CampaignPatch
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" || len(n) > 120 {
			return badRequest("name must be 1-120 characters")
		}
		p.Name = &n
	}
	if in.Description != nil {
		if len(*in.Description) > 2000 {
			return badRequest("description must be at most 2000 characters")
		}
		p.Description = in.Description
	}
	if in.Tags != nil {
		tags, err := normaliseTags(*in.Tags)
		if err != nil {
			return err
		}
		p.Tags = &tags
	}
	if in.Destination != nil {
		dest, err := s.checkDestination(*in.Destination)
		if err != nil {
			return err
		}
		p.Destination = &dest
	}
	if in.Status != nil {
		if *in.Status != "active" && *in.Status != "archived" {
			return badRequest("status must be 'active' or 'archived'")
		}
		p.Status = in.Status
	}
	updated, err := s.Store.UpdateCampaign(r.Context(), c.ID, p)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, updated)
	return nil
}

func normaliseTags(in []string) ([]string, error) {
	if len(in) > 20 {
		return nil, badRequest("at most 20 tags are allowed")
	}
	out := make([]string, 0, len(in))
	for _, t := range in {
		t = strings.ToLower(strings.TrimSpace(t))
		if !tagPattern.MatchString(t) {
			return nil, badRequest("tags must be 1-32 characters: lowercase letters, digits or hyphens")
		}
		out = append(out, t)
	}
	return out, nil
}

func parseOptionalTime(v *string, field string) (*string, error) {
	if v == nil || *v == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, *v)
	if err != nil {
		return nil, badRequest(field + " must be an RFC 3339 timestamp")
	}
	// Store a normalised UTC value so lexical comparison is meaningful.
	ts := t.UTC().Format(store.TimeFormat)
	return &ts, nil
}

// ---- batches ----

func (s *Server) handleListBatches(w http.ResponseWriter, r *http.Request, _ principal) error {
	c, err := s.campaignFromRef(r, r.PathValue("ref"))
	if err != nil {
		return err
	}
	items, err := s.Store.ListBatches(r.Context(), c.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
	return nil
}

func (s *Server) handleCreateBatch(w http.ResponseWriter, r *http.Request, _ principal) error {
	var in struct {
		Name        string  `json:"name"`
		Design      string  `json:"design"`
		LabelPrefix string  `json:"label_prefix"`
		Destination *string `json:"destination"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	c, err := s.campaignFromRef(r, r.PathValue("ref"))
	if err != nil {
		return err
	}
	if c.Status != "active" {
		return conflict("campaign is archived")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 120 {
		return badRequest("name is required (at most 120 characters)")
	}
	if len(in.Design) > 80 {
		return badRequest("design must be at most 80 characters")
	}
	prefix := strings.ToUpper(strings.TrimSpace(in.LabelPrefix))
	if !labelPrefixPattern.MatchString(prefix) {
		return badRequest("label_prefix must be 2-12 uppercase letters or digits, e.g. ZRH")
	}
	var override *string
	if in.Destination != nil {
		d, err := s.checkDestination(*in.Destination)
		if err != nil {
			return err
		}
		override = &d
	}
	b, err := s.Store.CreateBatch(r.Context(), c.ID, name, in.Design, prefix, override)
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			return conflict(err.Error())
		}
		return err
	}
	w.Header().Set("Location", fmt.Sprintf("/api/v1/batches/%d", b.ID))
	writeJSON(w, http.StatusCreated, b)
	return nil
}

func (s *Server) batchFromPath(r *http.Request) (store.Batch, error) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		return store.Batch{}, notFound("batch")
	}
	b, err := s.Store.BatchByID(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		return b, notFound("batch")
	}
	return b, err
}

func (s *Server) handleGetBatch(w http.ResponseWriter, r *http.Request, _ principal) error {
	b, err := s.batchFromPath(r)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, b)
	return nil
}

func (s *Server) handleUpdateBatch(w http.ResponseWriter, r *http.Request, _ principal) error {
	var in struct {
		Name        *string        `json:"name"`
		Design      *string        `json:"design"`
		Destination nullableString `json:"destination"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	b, err := s.batchFromPath(r)
	if err != nil {
		return err
	}
	if in.Name != nil || in.Design != nil {
		if in.Name != nil && (strings.TrimSpace(*in.Name) == "" || len(*in.Name) > 120) {
			return badRequest("name must be 1-120 characters")
		}
		if in.Design != nil && len(*in.Design) > 80 {
			return badRequest("design must be at most 80 characters")
		}
		if err := s.Store.SetBatchMeta(r.Context(), b.ID, in.Name, in.Design); err != nil {
			return err
		}
	}
	if in.Destination.Set {
		if in.Destination.Null {
			if err := s.Store.SetBatchDestination(r.Context(), b.ID, nil); err != nil {
				return err
			}
		} else {
			d, err := s.checkDestination(in.Destination.Value)
			if err != nil {
				return err
			}
			if err := s.Store.SetBatchDestination(r.Context(), b.ID, &d); err != nil {
				return err
			}
		}
	}
	updated, err := s.Store.BatchByID(r.Context(), b.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, updated)
	return nil
}

func (s *Server) handleGenerate(w http.ResponseWriter, r *http.Request, _ principal) error {
	var in struct {
		Count int `json:"count"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.Count < 1 || in.Count > s.Config.MaxCodesPerJob {
		return badRequest(fmt.Sprintf("count must be between 1 and %d", s.Config.MaxCodesPerJob))
	}
	b, err := s.batchFromPath(r)
	if err != nil {
		return err
	}
	camp, err := s.Store.CampaignByID(r.Context(), b.CampaignID)
	if err != nil {
		return err
	}
	if camp.Status != "active" {
		return conflict("campaign is archived")
	}
	params, err := json.Marshal(jobs.GenerateParams{BatchID: b.ID, Count: in.Count})
	if err != nil {
		return err
	}
	job, err := s.Store.CreateJob(r.Context(), jobs.KindGenerateCodes, string(params), int64(in.Count))
	if err != nil {
		return err
	}
	if err := s.Jobs.Enqueue(job.ID); err != nil {
		_ = s.Store.SetJobStatus(r.Context(), job.ID, store.JobFailed, err.Error())
		return &apiError{Status: http.StatusServiceUnavailable, Code: "busy", Message: err.Error()}
	}
	w.Header().Set("Location", fmt.Sprintf("/api/v1/jobs/%d", job.ID))
	writeJSON(w, http.StatusAccepted, job)
	return nil
}

// ---- codes ----

type codeListItem struct {
	store.CodeRow
	RedirectURL string `json:"redirect_url"`
}

func (s *Server) redirectURL(publicID string) string {
	return s.Config.RedirectBaseURL + publicID
}

func (s *Server) handleListCodes(w http.ResponseWriter, r *http.Request, _ principal) error {
	q := r.URL.Query()
	f := store.CodeFilter{Label: q.Get("label")}
	if ref := q.Get("campaign"); ref != "" {
		c, err := s.campaignFromRef(r, ref)
		if err != nil {
			return err
		}
		f.CampaignID = c.ID
	}
	if v := q.Get("batch"); v != "" {
		id, err := parseID(v)
		if err != nil {
			return badRequest("batch must be a numeric ID")
		}
		f.BatchID = id
	}
	if v := q.Get("after"); v != "" {
		id, err := parseID(v)
		if err != nil {
			return badRequest("after must be a numeric ID")
		}
		f.AfterID = id
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 500 {
			return badRequest("limit must be between 1 and 500")
		}
		f.Limit = n
	}
	limit := f.Limit
	if limit == 0 {
		limit = 100
	}
	rows, err := s.Store.ListCodes(r.Context(), f)
	if err != nil {
		return err
	}
	items := make([]codeListItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, codeListItem{CodeRow: row, RedirectURL: s.redirectURL(row.PublicID)})
	}
	var next any
	if len(rows) == limit && len(rows) > 0 {
		next = rows[len(rows)-1].ID
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "next_after": next})
	return nil
}

// codeDetail assembles the full view of one code, including its effective
// destination and where that destination came from.
func (s *Server) codeDetail(r *http.Request, id int64) (map[string]any, error) {
	ctx := r.Context()
	c, err := s.Store.CodeByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("code")
	}
	if err != nil {
		return nil, err
	}
	res, err := s.Store.ResolveCode(ctx, c.PublicID)
	if err != nil {
		return nil, err
	}
	hist, err := s.Store.DestinationHistory(ctx, "code", c.ID)
	if err != nil {
		return nil, err
	}
	counts, err := s.Store.ListCodes(ctx, store.CodeFilter{Label: c.Label, Limit: 1})
	if err != nil {
		return nil, err
	}
	var requests int64
	if len(counts) == 1 {
		requests = counts[0].RequestCount
	}
	return map[string]any{
		"id":                 c.ID,
		"public_id":          c.PublicID,
		"label":              c.Label,
		"campaign_id":        c.CampaignID,
		"batch_id":           c.BatchID,
		"status":             c.Status,
		"created_at":         c.CreatedAt,
		"updated_at":         c.UpdatedAt,
		"redirect_url":       s.redirectURL(c.PublicID),
		"destination":        res.URL,
		"destination_source": res.Source,
		"override_history":   hist,
		"request_count":      requests,
		"campaign_status":    res.CampaignStatus,
		"batch_design":       res.Design,
	}, nil
}

func (s *Server) handleGetCode(w http.ResponseWriter, r *http.Request, _ principal) error {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		return notFound("code")
	}
	detail, err := s.codeDetail(r, id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, detail)
	return nil
}

func (s *Server) handleUpdateCode(w http.ResponseWriter, r *http.Request, _ principal) error {
	var in struct {
		Destination nullableString `json:"destination"`
		Status      *string        `json:"status"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		return notFound("code")
	}
	if _, err := s.Store.CodeByID(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("code")
		}
		return err
	}
	if in.Status != nil {
		if !validCodeStatus[*in.Status] {
			return badRequest("status must be 'active', 'disabled' or 'archived'")
		}
		if err := s.Store.SetCodeStatus(r.Context(), id, *in.Status); err != nil {
			return err
		}
	}
	if in.Destination.Set {
		if in.Destination.Null {
			if err := s.Store.SetCodeDestination(r.Context(), id, nil); err != nil {
				return err
			}
		} else {
			d, err := s.checkDestination(in.Destination.Value)
			if err != nil {
				return err
			}
			if err := s.Store.SetCodeDestination(r.Context(), id, &d); err != nil {
				return err
			}
		}
	}
	detail, err := s.codeDetail(r, id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, detail)
	return nil
}

// ---- jobs ----

func (s *Server) handleListJobs(w http.ResponseWriter, r *http.Request, _ principal) error {
	items, err := s.Store.ListJobs(r.Context(), 50)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
	return nil
}

func (s *Server) handleGetJob(w http.ResponseWriter, r *http.Request, _ principal) error {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		return notFound("job")
	}
	j, err := s.Store.JobByID(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		return notFound("job")
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, j)
	return nil
}

// ---- analytics ----

func (s *Server) handleAnalytics(w http.ResponseWriter, r *http.Request, _ principal) error {
	q := r.URL.Query()
	var f store.AnalyticsFilter
	echo := map[string]any{}

	if ref := q.Get("campaign"); ref != "" {
		c, err := s.campaignFromRef(r, ref)
		if err != nil {
			return err
		}
		f.CampaignID = c.ID
		echo["campaign_id"] = c.ID
	}
	if v := q.Get("batch"); v != "" {
		id, err := parseID(v)
		if err != nil {
			return badRequest("batch must be a numeric ID")
		}
		f.BatchID = id
		echo["batch_id"] = id
	}
	if v := q.Get("from"); v != "" {
		t, err := time.Parse("2006-01-02", v)
		if err != nil {
			return badRequest("from must be YYYY-MM-DD")
		}
		f.From = t
		echo["from"] = v
	}
	if v := q.Get("to"); v != "" {
		t, err := time.Parse("2006-01-02", v)
		if err != nil {
			return badRequest("to must be YYYY-MM-DD")
		}
		f.To = t
		echo["to"] = v
	}
	if !f.From.IsZero() && !f.To.IsZero() && f.To.Before(f.From) {
		return badRequest("to must not be before from")
	}

	ctx := r.Context()
	totals, err := s.Store.AnalyticsTotals(ctx, f)
	if err != nil {
		return err
	}
	series, err := s.Store.AnalyticsSeries(ctx, f)
	if err != nil {
		return err
	}
	top, err := s.Store.AnalyticsTopCodes(ctx, f, 20)
	if err != nil {
		return err
	}
	devices, err := s.Store.AnalyticsBreakdown(ctx, f, "device_category")
	if err != nil {
		return err
	}
	oses, err := s.Store.AnalyticsBreakdown(ctx, f, "os")
	if err != nil {
		return err
	}
	browsers, err := s.Store.AnalyticsBreakdown(ctx, f, "browser")
	if err != nil {
		return err
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"filter":     echo,
		"totals":     totals,
		"series":     series,
		"top_codes":  top,
		"by_device":  devices,
		"by_os":      oses,
		"by_browser": browsers,
		"unavailable": map[string]string{
			"unique_browsers":  "requires consent-based browser identifiers, which are not enabled",
			"visitor_location": "visitor geography and precise location are not collected in this release",
		},
		"notes": []string{
			"Counts are link opens (redirect requests), not unique people.",
			"Likely human opens are estimates from request metadata; bots and previews are filtered on a best-effort basis.",
			"Events are written asynchronously; very recent opens may take a moment to appear.",
		},
		"pipeline": map[string]int{"pending_events": s.Recorder.Pending()},
	})
	return nil
}

// ---- system ----

func (s *Server) handleSystemStatus(w http.ResponseWriter, r *http.Request, _ principal) error {
	v, err := s.Store.SchemaVersion(r.Context())
	if err != nil {
		return err
	}
	rec := s.Recorder
	writeJSON(w, http.StatusOK, map[string]any{
		"version":           Version,
		"schema_version":    v,
		"redirect_base_url": s.Config.RedirectBaseURL,
		"events": map[string]int64{
			"pending":       int64(rec.Pending()),
			"accepted":      rec.Queued.Load(),
			"written":       rec.Written.Load(),
			"dropped":       rec.Dropped.Load(),
			"lost_on_write": rec.LostOnWrite.Load(),
			"write_errors":  rec.WriteErrors.Load(),
		},
		"tracking": map[string]bool{
			"cookies_set":         false,
			"ip_addresses_stored": false,
			"precise_location":    false,
		},
	})
	return nil
}
