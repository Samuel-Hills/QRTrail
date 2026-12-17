package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"qrtrail/internal/ids"
)

// Code is one physical, individually identified QR code.
type Code struct {
	ID         int64  `json:"id"`
	PublicID   string `json:"public_id"`
	Label      string `json:"label"`
	CampaignID int64  `json:"campaign_id"`
	BatchID    *int64 `json:"batch_id"`
	Status     string `json:"status"`
	CreatedAt  string `json:"created_at"`
	UpdatedAt  string `json:"updated_at"`
}

// CodeRow is a code with its lifetime request count, for list views.
type CodeRow struct {
	Code
	RequestCount int64 `json:"request_count"`
}

// CodeFilter narrows a code listing. Zero values mean "no filter".
type CodeFilter struct {
	CampaignID int64
	BatchID    int64
	Label      string
	AfterID    int64
	Limit      int
}

const codeColumns = `k.id, k.public_id, k.label, k.campaign_id, k.batch_id, k.status, k.created_at, k.updated_at`

func scanCode(sc interface{ Scan(...any) error }, c *Code) error {
	var batch sql.NullInt64
	if err := sc.Scan(&c.ID, &c.PublicID, &c.Label, &c.CampaignID, &batch, &c.Status, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return err
	}
	if batch.Valid {
		v := batch.Int64
		c.BatchID = &v
	}
	return nil
}

// GenerateChunk creates up to n codes for a batch in one transaction and
// advances the batch sequence and the job's progress atomically, so a crash
// never leaves a half-applied chunk. It returns the number of codes created.
func (s *Store) GenerateChunk(ctx context.Context, jobID, batchID int64, n int) (int, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	var campaignID, seq int64
	var prefix string
	if err := tx.QueryRowContext(ctx,
		`SELECT campaign_id, label_prefix, next_sequence FROM batches WHERE id = ?`, batchID).
		Scan(&campaignID, &prefix, &seq); err != nil {
		return 0, mapNotFound(err)
	}

	ts := now()
	for i := 0; i < n; i++ {
		pid, err := ids.NewPublicID()
		if err != nil {
			return 0, err
		}
		label := fmt.Sprintf("%s-%04d", prefix, seq+int64(i))
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO codes (public_id, label, campaign_id, batch_id, status, created_at, updated_at)
			 VALUES (?, ?, ?, ?, 'active', ?, ?)`,
			pid, label, campaignID, batchID, ts, ts); err != nil {
			return 0, err
		}
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE batches SET next_sequence = ? WHERE id = ?`, seq+int64(n), batchID); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE jobs SET done = done + ?, updated_at = ? WHERE id = ?`, n, ts, jobID); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return n, nil
}

// CodeByID loads a code (without request counts).
func (s *Store) CodeByID(ctx context.Context, id int64) (Code, error) {
	var c Code
	row := s.DB.QueryRowContext(ctx, `SELECT `+codeColumns+` FROM codes k WHERE k.id = ?`, id)
	if err := scanCode(row, &c); err != nil {
		return c, mapNotFound(err)
	}
	return c, nil
}

// CodeByLabel loads a code by its human-readable label.
func (s *Store) CodeByLabel(ctx context.Context, label string) (Code, error) {
	var c Code
	row := s.DB.QueryRowContext(ctx, `SELECT `+codeColumns+` FROM codes k WHERE k.label = ?`, label)
	if err := scanCode(row, &c); err != nil {
		return c, mapNotFound(err)
	}
	return c, nil
}

// ListCodes returns codes in ascending ID order, keyset-paginated by AfterID.
func (s *Store) ListCodes(ctx context.Context, f CodeFilter) ([]CodeRow, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 100
	}
	var where []string
	var args []any
	if f.CampaignID != 0 {
		where = append(where, "k.campaign_id = ?")
		args = append(args, f.CampaignID)
	}
	if f.BatchID != 0 {
		where = append(where, "k.batch_id = ?")
		args = append(args, f.BatchID)
	}
	if f.Label != "" {
		where = append(where, "k.label = ?")
		args = append(args, f.Label)
	}
	if f.AfterID != 0 {
		where = append(where, "k.id > ?")
		args = append(args, f.AfterID)
	}
	clause := ""
	if len(where) > 0 {
		clause = "WHERE " + strings.Join(where, " AND ")
	}
	args = append(args, f.Limit)

	rows, err := s.DB.QueryContext(ctx, `
		SELECT `+codeColumns+`,
		       (SELECT COUNT(*) FROM redirect_events e WHERE e.code_id = k.id)
		FROM codes k `+clause+` ORDER BY k.id LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CodeRow{}
	for rows.Next() {
		var cr CodeRow
		var batch sql.NullInt64
		if err := rows.Scan(&cr.ID, &cr.PublicID, &cr.Label, &cr.CampaignID, &batch,
			&cr.Status, &cr.CreatedAt, &cr.UpdatedAt, &cr.RequestCount); err != nil {
			return nil, err
		}
		if batch.Valid {
			v := batch.Int64
			cr.BatchID = &v
		}
		out = append(out, cr)
	}
	return out, rows.Err()
}

// SetCodeStatus changes a code's lifecycle state.
func (s *Store) SetCodeStatus(ctx context.Context, id int64, status string) error {
	res, err := s.DB.ExecContext(ctx,
		`UPDATE codes SET status = ?, updated_at = ? WHERE id = ?`, status, now(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetCodeDestination appends a code-level revision. nil clears the override.
func (s *Store) SetCodeDestination(ctx context.Context, id int64, url *string) error {
	if _, err := s.CodeByID(ctx, id); err != nil {
		return err
	}
	_, err := insertRevision(ctx, s.DB, "code", id, url)
	return err
}
