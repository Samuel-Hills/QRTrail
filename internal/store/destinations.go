package store

import (
	"context"
	"database/sql"
	"errors"
)

// Destination precedence is asset (code) > batch > campaign.

// Source names the scope that supplied an effective destination.
const (
	SourceCode     = "code"
	SourceBatch    = "batch"
	SourceCampaign = "campaign"
)

// Resolved is a code together with everything the redirect path needs.
type Resolved struct {
	CodeID         int64
	PublicID       string
	Label          string
	CodeStatus     string
	CampaignID     int64
	CampaignStatus string
	BatchID        int64 // zero when the code is not in a batch
	Design         string
	URL            string
	Source         string
	RevisionID     int64
}

func insertRevision(ctx context.Context, q querier, scopeType string, scopeID int64, url *string) (int64, error) {
	var u sql.NullString
	if url != nil {
		u = sql.NullString{String: *url, Valid: true}
	}
	res, err := q.ExecContext(ctx,
		`INSERT INTO destination_revisions (scope_type, scope_id, url, created_at) VALUES (?, ?, ?, ?)`,
		scopeType, scopeID, u, now())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// DestinationHistory returns the revisions of one scope, newest first.
type DestinationRevision struct {
	ID        int64   `json:"id"`
	URL       *string `json:"url"`
	CreatedAt string  `json:"created_at"`
}

// DestinationHistory lists revisions for a scope, newest first.
func (s *Store) DestinationHistory(ctx context.Context, scopeType string, scopeID int64) ([]DestinationRevision, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT id, url, created_at FROM destination_revisions
		 WHERE scope_type = ? AND scope_id = ? ORDER BY id DESC LIMIT 100`, scopeType, scopeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DestinationRevision{}
	for rows.Next() {
		var r DestinationRevision
		var u sql.NullString
		if err := rows.Scan(&r.ID, &u, &r.CreatedAt); err != nil {
			return nil, err
		}
		if u.Valid {
			v := u.String
			r.URL = &v
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ResolveCode loads a code by public ID and computes its effective
// destination in a single round trip. Returns ErrNotFound for unknown IDs.
func (s *Store) ResolveCode(ctx context.Context, publicID string) (Resolved, error) {
	var r Resolved
	var batchID sql.NullInt64
	var design sql.NullString
	var codeRevID, batchRevID, campRevID sql.NullInt64
	var codeURL, batchURL sql.NullString
	var campURL string

	err := s.DB.QueryRowContext(ctx, `
		SELECT k.id, k.public_id, k.label, k.status,
		       k.campaign_id, cp.status, k.batch_id, b.design,
		       (SELECT r.id  FROM destination_revisions r WHERE r.scope_type='code' AND r.scope_id=k.id ORDER BY r.id DESC LIMIT 1),
		       (SELECT r.url FROM destination_revisions r WHERE r.scope_type='code' AND r.scope_id=k.id ORDER BY r.id DESC LIMIT 1),
		       (SELECT r.id  FROM destination_revisions r WHERE r.scope_type='batch' AND r.scope_id=k.batch_id ORDER BY r.id DESC LIMIT 1),
		       (SELECT r.url FROM destination_revisions r WHERE r.scope_type='batch' AND r.scope_id=k.batch_id ORDER BY r.id DESC LIMIT 1),
		       (SELECT r.id  FROM destination_revisions r WHERE r.scope_type='campaign' AND r.scope_id=k.campaign_id ORDER BY r.id DESC LIMIT 1),
		       COALESCE((SELECT r.url FROM destination_revisions r WHERE r.scope_type='campaign' AND r.scope_id=k.campaign_id ORDER BY r.id DESC LIMIT 1), '')
		FROM codes k
		JOIN campaigns cp ON cp.id = k.campaign_id
		LEFT JOIN batches b ON b.id = k.batch_id
		WHERE k.public_id = ?`, publicID).Scan(
		&r.CodeID, &r.PublicID, &r.Label, &r.CodeStatus,
		&r.CampaignID, &r.CampaignStatus, &batchID, &design,
		&codeRevID, &codeURL,
		&batchRevID, &batchURL,
		&campRevID, &campURL,
	)
	if err != nil {
		return r, mapNotFound(err)
	}
	if batchID.Valid {
		r.BatchID = batchID.Int64
	}
	r.Design = design.String

	switch {
	case codeURL.Valid && codeURL.String != "":
		r.URL, r.Source, r.RevisionID = codeURL.String, SourceCode, codeRevID.Int64
	case batchURL.Valid && batchURL.String != "":
		r.URL, r.Source, r.RevisionID = batchURL.String, SourceBatch, batchRevID.Int64
	default:
		r.URL, r.Source, r.RevisionID = campURL, SourceCampaign, campRevID.Int64
	}
	if r.URL == "" {
		return r, errors.New("campaign has no destination")
	}
	return r, nil
}
