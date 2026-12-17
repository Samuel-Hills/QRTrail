package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
)

// Campaign groups codes that share a default destination.
type Campaign struct {
	ID          int64    `json:"id"`
	Slug        string   `json:"slug"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
	Status      string   `json:"status"`
	StartsAt    *string  `json:"starts_at"`
	EndsAt      *string  `json:"ends_at"`
	Destination string   `json:"destination"`
	CreatedAt   string   `json:"created_at"`
	UpdatedAt   string   `json:"updated_at"`
}

// CampaignSummary adds overview counters for the campaign list.
type CampaignSummary struct {
	Campaign
	CodeCount    int64 `json:"code_count"`
	RequestCount int64 `json:"request_count"`
}

// CampaignInput is the validated data for creating a campaign.
type CampaignInput struct {
	Slug        string
	Name        string
	Description string
	Tags        []string
	Destination string
	StartsAt    *string
	EndsAt      *string
}

// CampaignPatch updates only the fields that are non-nil.
type CampaignPatch struct {
	Name        *string
	Description *string
	Tags        *[]string
	Destination *string
	Status      *string
}

const campaignSelect = `
	SELECT c.id, c.slug, c.name, c.description, c.tags, c.status, c.starts_at, c.ends_at,
	       COALESCE((SELECT r.url FROM destination_revisions r
	                 WHERE r.scope_type = 'campaign' AND r.scope_id = c.id
	                 ORDER BY r.id DESC LIMIT 1), ''),
	       c.created_at, c.updated_at
	FROM campaigns c`

func scanCampaign(sc interface{ Scan(...any) error }) (Campaign, error) {
	var c Campaign
	var tags string
	var starts, ends sql.NullString
	err := sc.Scan(&c.ID, &c.Slug, &c.Name, &c.Description, &tags, &c.Status,
		&starts, &ends, &c.Destination, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return c, mapNotFound(err)
	}
	if starts.Valid {
		c.StartsAt = &starts.String
	}
	if ends.Valid {
		c.EndsAt = &ends.String
	}
	c.Tags = []string{}
	if err := json.Unmarshal([]byte(tags), &c.Tags); err != nil {
		return c, fmt.Errorf("decode campaign tags: %w", err)
	}
	return c, nil
}

// CreateCampaign inserts a campaign and its initial destination revision.
func (s *Store) CreateCampaign(ctx context.Context, in CampaignInput) (Campaign, error) {
	if in.Tags == nil {
		in.Tags = []string{}
	}
	tags, err := json.Marshal(in.Tags)
	if err != nil {
		return Campaign{}, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Campaign{}, err
	}
	defer tx.Rollback()

	ts := now()
	res, err := tx.ExecContext(ctx,
		`INSERT INTO campaigns (slug, name, description, tags, starts_at, ends_at, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		in.Slug, in.Name, in.Description, string(tags), in.StartsAt, in.EndsAt, ts, ts)
	if isUnique(err) {
		return Campaign{}, ErrConflict
	}
	if err != nil {
		return Campaign{}, err
	}
	id, _ := res.LastInsertId()
	dest := in.Destination
	if _, err := insertRevision(ctx, tx, "campaign", id, &dest); err != nil {
		return Campaign{}, err
	}
	if err := tx.Commit(); err != nil {
		return Campaign{}, err
	}
	return s.CampaignByID(ctx, id)
}

// CampaignByID loads a campaign with its effective default destination.
func (s *Store) CampaignByID(ctx context.Context, id int64) (Campaign, error) {
	return scanCampaign(s.DB.QueryRowContext(ctx, campaignSelect+` WHERE c.id = ?`, id))
}

// CampaignByRef resolves a campaign by numeric ID or slug.
func (s *Store) CampaignByRef(ctx context.Context, ref string) (Campaign, error) {
	if id, err := strconv.ParseInt(ref, 10, 64); err == nil {
		return s.CampaignByID(ctx, id)
	}
	return scanCampaign(s.DB.QueryRowContext(ctx, campaignSelect+` WHERE c.slug = ?`, ref))
}

// ListCampaigns returns all campaigns with overview counters.
func (s *Store) ListCampaigns(ctx context.Context) ([]CampaignSummary, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT c.id, c.slug, c.name, c.description, c.tags, c.status, c.starts_at, c.ends_at,
		       COALESCE((SELECT r.url FROM destination_revisions r
		                 WHERE r.scope_type = 'campaign' AND r.scope_id = c.id
		                 ORDER BY r.id DESC LIMIT 1), ''),
		       c.created_at, c.updated_at,
		       (SELECT COUNT(*) FROM codes k WHERE k.campaign_id = c.id),
		       (SELECT COUNT(*) FROM redirect_events e WHERE e.campaign_id = c.id)
		FROM campaigns c ORDER BY c.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CampaignSummary{} // non-nil so the API returns [] rather than null
	for rows.Next() {
		var cs CampaignSummary
		var tags string
		var starts, ends sql.NullString
		if err := rows.Scan(&cs.ID, &cs.Slug, &cs.Name, &cs.Description, &tags, &cs.Status,
			&starts, &ends, &cs.Destination, &cs.CreatedAt, &cs.UpdatedAt,
			&cs.CodeCount, &cs.RequestCount); err != nil {
			return nil, err
		}
		cs.Tags = []string{}
		_ = json.Unmarshal([]byte(tags), &cs.Tags)
		if starts.Valid {
			cs.StartsAt = &starts.String
		}
		if ends.Valid {
			cs.EndsAt = &ends.String
		}
		out = append(out, cs)
	}
	return out, rows.Err()
}

// UpdateCampaign applies a patch. A destination change appends a revision.
func (s *Store) UpdateCampaign(ctx context.Context, id int64, p CampaignPatch) (Campaign, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Campaign{}, err
	}
	defer tx.Rollback()

	if p.Name != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE campaigns SET name = ? WHERE id = ?`, *p.Name, id); err != nil {
			return Campaign{}, err
		}
	}
	if p.Description != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE campaigns SET description = ? WHERE id = ?`, *p.Description, id); err != nil {
			return Campaign{}, err
		}
	}
	if p.Tags != nil {
		tags, err := json.Marshal(*p.Tags)
		if err != nil {
			return Campaign{}, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE campaigns SET tags = ? WHERE id = ?`, string(tags), id); err != nil {
			return Campaign{}, err
		}
	}
	if p.Status != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE campaigns SET status = ? WHERE id = ?`, *p.Status, id); err != nil {
			return Campaign{}, err
		}
	}
	if p.Destination != nil {
		dest := *p.Destination
		if _, err := insertRevision(ctx, tx, "campaign", id, &dest); err != nil {
			return Campaign{}, err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE campaigns SET updated_at = ? WHERE id = ?`, now(), id); err != nil {
		return Campaign{}, err
	}
	if err := tx.Commit(); err != nil {
		return Campaign{}, err
	}
	return s.CampaignByID(ctx, id)
}
