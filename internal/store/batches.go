package store

import (
	"context"
	"database/sql"
	"fmt"
)

// Batch is a set of codes generated together for one campaign and design.
type Batch struct {
	ID                  int64   `json:"id"`
	CampaignID          int64   `json:"campaign_id"`
	Name                string  `json:"name"`
	Design              string  `json:"design"`
	LabelPrefix         string  `json:"label_prefix"`
	NextSequence        int64   `json:"next_sequence"`
	DestinationOverride *string `json:"destination_override"`
	CodeCount           int64   `json:"code_count"`
	CreatedAt           string  `json:"created_at"`
}

const batchSelect = `
	SELECT b.id, b.campaign_id, b.name, b.design, b.label_prefix, b.next_sequence,
	       (SELECT r.url FROM destination_revisions r
	        WHERE r.scope_type = 'batch' AND r.scope_id = b.id ORDER BY r.id DESC LIMIT 1),
	       (SELECT COUNT(*) FROM codes k WHERE k.batch_id = b.id),
	       b.created_at
	FROM batches b`

func scanBatch(sc interface{ Scan(...any) error }) (Batch, error) {
	var b Batch
	var override sql.NullString
	err := sc.Scan(&b.ID, &b.CampaignID, &b.Name, &b.Design, &b.LabelPrefix, &b.NextSequence,
		&override, &b.CodeCount, &b.CreatedAt)
	if err != nil {
		return b, mapNotFound(err)
	}
	if override.Valid {
		v := override.String
		b.DestinationOverride = &v
	}
	return b, nil
}

// CreateBatch inserts a batch. override may be nil to inherit the campaign destination.
func (s *Store) CreateBatch(ctx context.Context, campaignID int64, name, design, labelPrefix string, override *string) (Batch, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Batch{}, err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO batches (campaign_id, name, design, label_prefix, created_at) VALUES (?, ?, ?, ?, ?)`,
		campaignID, name, design, labelPrefix, now())
	if isUnique(err) {
		return Batch{}, fmt.Errorf("label prefix %q is already in use: %w", labelPrefix, ErrConflict)
	}
	if err != nil {
		return Batch{}, err
	}
	id, _ := res.LastInsertId()
	if override != nil {
		if _, err := insertRevision(ctx, tx, "batch", id, override); err != nil {
			return Batch{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Batch{}, err
	}
	return s.BatchByID(ctx, id)
}

// BatchByID loads a batch.
func (s *Store) BatchByID(ctx context.Context, id int64) (Batch, error) {
	return scanBatch(s.DB.QueryRowContext(ctx, batchSelect+` WHERE b.id = ?`, id))
}

// ListBatches returns the batches of one campaign.
func (s *Store) ListBatches(ctx context.Context, campaignID int64) ([]Batch, error) {
	rows, err := s.DB.QueryContext(ctx, batchSelect+` WHERE b.campaign_id = ? ORDER BY b.id`, campaignID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Batch{}
	for rows.Next() {
		b, err := scanBatch(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// SetBatchDestination appends a batch revision. nil clears the override.
func (s *Store) SetBatchDestination(ctx context.Context, batchID int64, url *string) error {
	_, err := insertRevision(ctx, s.DB, "batch", batchID, url)
	return err
}

// SetBatchMeta updates the display name and design of a batch.
func (s *Store) SetBatchMeta(ctx context.Context, batchID int64, name, design *string) error {
	if name != nil {
		if _, err := s.DB.ExecContext(ctx, `UPDATE batches SET name = ? WHERE id = ?`, *name, batchID); err != nil {
			return err
		}
	}
	if design != nil {
		if _, err := s.DB.ExecContext(ctx, `UPDATE batches SET design = ? WHERE id = ?`, *design, batchID); err != nil {
			return err
		}
	}
	return nil
}
