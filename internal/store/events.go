package store

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

// RedirectEvent is one recorded link open. It deliberately contains no IP
// address, cookie identifier or fingerprint.
type RedirectEvent struct {
	ID                    string
	OccurredAt            string
	CodeID                int64
	CampaignID            int64
	BatchID               int64 // zero when none
	Design                string
	DestinationRevisionID int64
	Result                string
	Method                string
	Classification        string
	DeviceCategory        string
	OS                    string
	Browser               string
	ReferrerHost          string
}

// InsertEvents writes a batch of events in one transaction.
func (s *Store) InsertEvents(ctx context.Context, evs []RedirectEvent) error {
	if len(evs) == 0 {
		return nil
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO redirect_events
		(id, occurred_at, code_id, campaign_id, batch_id, design, destination_revision_id,
		 result, method, classification, device_category, os, browser, referrer_host)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, e := range evs {
		var batch any
		if e.BatchID != 0 {
			batch = e.BatchID
		}
		if _, err := stmt.ExecContext(ctx, e.ID, e.OccurredAt, e.CodeID, e.CampaignID, batch, e.Design,
			e.DestinationRevisionID, e.Result, e.Method, e.Classification,
			e.DeviceCategory, e.OS, e.Browser, e.ReferrerHost); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// AnalyticsFilter scopes an analytics query. Zero IDs mean all.
type AnalyticsFilter struct {
	CampaignID int64
	BatchID    int64
	From       time.Time // inclusive, zero = unbounded
	To         time.Time // inclusive day, zero = unbounded
}

// Totals are headline counters for a filter.
type Totals struct {
	Requests            int64 `json:"requests"`
	LikelyHumanOpens    int64 `json:"likely_human_opens"`
	SuspectedAutomation int64 `json:"suspected_automation"`
	HeadRequests        int64 `json:"head_requests"`
	Inactive            int64 `json:"inactive"`
	DestinationInvalid  int64 `json:"destination_invalid"`
}

// DayPoint is one day of a time series (UTC).
type DayPoint struct {
	Date                string `json:"date"`
	Requests            int64  `json:"requests"`
	LikelyHumanOpens    int64  `json:"likely_human_opens"`
	SuspectedAutomation int64  `json:"suspected_automation"`
}

// CodeCount is a per-code breakdown row.
type CodeCount struct {
	CodeID           int64  `json:"code_id"`
	Label            string `json:"label"`
	PublicID         string `json:"public_id"`
	Requests         int64  `json:"requests"`
	LikelyHumanOpens int64  `json:"likely_human_opens"`
}

// KeyCount is a generic category breakdown.
type KeyCount struct {
	Key   string `json:"key"`
	Count int64  `json:"count"`
}

const humanExpr = `CASE WHEN e.classification = 'likely_human' AND e.result = 'redirected' AND e.method = 'GET' THEN 1 ELSE 0 END`

func (f AnalyticsFilter) where(alias string) (string, []any) {
	var parts []string
	var args []any
	if f.CampaignID != 0 {
		parts = append(parts, alias+".campaign_id = ?")
		args = append(args, f.CampaignID)
	}
	if f.BatchID != 0 {
		parts = append(parts, alias+".batch_id = ?")
		args = append(args, f.BatchID)
	}
	if !f.From.IsZero() {
		parts = append(parts, alias+".occurred_at >= ?")
		args = append(args, f.From.UTC().Format(TimeFormat))
	}
	if !f.To.IsZero() {
		// Upper bound: the start of the day after To, exclusive.
		parts = append(parts, alias+".occurred_at < ?")
		args = append(args, f.To.UTC().AddDate(0, 0, 1).Format(TimeFormat))
	}
	if len(parts) == 0 {
		return "1=1", args
	}
	return strings.Join(parts, " AND "), args
}

// AnalyticsTotals computes headline counters.
func (s *Store) AnalyticsTotals(ctx context.Context, f AnalyticsFilter) (Totals, error) {
	w, args := f.where("e")
	var t Totals
	err := s.DB.QueryRowContext(ctx, `
		SELECT COUNT(*),
		       COALESCE(SUM(`+humanExpr+`), 0),
		       COALESCE(SUM(CASE WHEN e.classification = 'suspected_automation' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN e.classification = 'head_request' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN e.result = 'inactive' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN e.result = 'destination_invalid' THEN 1 ELSE 0 END), 0)
		FROM redirect_events e WHERE `+w, args...).
		Scan(&t.Requests, &t.LikelyHumanOpens, &t.SuspectedAutomation, &t.HeadRequests, &t.Inactive, &t.DestinationInvalid)
	return t, err
}

// AnalyticsSeries returns per-day counts, oldest first.
func (s *Store) AnalyticsSeries(ctx context.Context, f AnalyticsFilter) ([]DayPoint, error) {
	w, args := f.where("e")
	rows, err := s.DB.QueryContext(ctx, `
		SELECT substr(e.occurred_at, 1, 10), COUNT(*), COALESCE(SUM(`+humanExpr+`), 0),
		       COALESCE(SUM(CASE WHEN e.classification = 'suspected_automation' THEN 1 ELSE 0 END), 0)
		FROM redirect_events e WHERE `+w+`
		GROUP BY 1 ORDER BY 1`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DayPoint{}
	for rows.Next() {
		var d DayPoint
		if err := rows.Scan(&d.Date, &d.Requests, &d.LikelyHumanOpens, &d.SuspectedAutomation); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// AnalyticsTopCodes returns the most-opened codes.
func (s *Store) AnalyticsTopCodes(ctx context.Context, f AnalyticsFilter, limit int) ([]CodeCount, error) {
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	w, args := f.where("e")
	args = append(args, limit)
	rows, err := s.DB.QueryContext(ctx, `
		SELECT e.code_id, k.label, k.public_id, COUNT(*), COALESCE(SUM(`+humanExpr+`), 0)
		FROM redirect_events e JOIN codes k ON k.id = e.code_id
		WHERE `+w+`
		GROUP BY e.code_id ORDER BY COUNT(*) DESC, e.code_id LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CodeCount{}
	for rows.Next() {
		var c CodeCount
		if err := rows.Scan(&c.CodeID, &c.Label, &c.PublicID, &c.Requests, &c.LikelyHumanOpens); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// AnalyticsBreakdown groups requests by one of a fixed set of columns.
func (s *Store) AnalyticsBreakdown(ctx context.Context, f AnalyticsFilter, column string) ([]KeyCount, error) {
	switch column {
	case "device_category", "os", "browser", "classification":
	default:
		return nil, sql.ErrNoRows
	}
	w, args := f.where("e")
	rows, err := s.DB.QueryContext(ctx,
		`SELECT e.`+column+`, COUNT(*) FROM redirect_events e WHERE `+w+`
		 GROUP BY 1 ORDER BY COUNT(*) DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []KeyCount{}
	for rows.Next() {
		var k KeyCount
		if err := rows.Scan(&k.Key, &k.Count); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}
