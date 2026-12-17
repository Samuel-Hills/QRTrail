package store

import (
	"context"
)

// Job statuses.
const (
	JobQueued    = "queued"
	JobRunning   = "running"
	JobSucceeded = "succeeded"
	JobFailed    = "failed"
)

// Job is a persisted background task with progress.
type Job struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	Status    string `json:"status"`
	Params    string `json:"params"`
	Total     int64  `json:"total"`
	Done      int64  `json:"done"`
	Error     string `json:"error"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// CreateJob persists a queued job.
func (s *Store) CreateJob(ctx context.Context, kind, params string, total int64) (Job, error) {
	ts := now()
	res, err := s.DB.ExecContext(ctx,
		`INSERT INTO jobs (kind, status, params, total, done, created_at, updated_at)
		 VALUES (?, 'queued', ?, ?, 0, ?, ?)`, kind, params, total, ts, ts)
	if err != nil {
		return Job{}, err
	}
	id, _ := res.LastInsertId()
	return s.JobByID(ctx, id)
}

const jobColumns = `id, kind, status, params, total, done, error, created_at, updated_at`

func scanJob(sc interface{ Scan(...any) error }) (Job, error) {
	var j Job
	err := sc.Scan(&j.ID, &j.Kind, &j.Status, &j.Params, &j.Total, &j.Done, &j.Error, &j.CreatedAt, &j.UpdatedAt)
	return j, mapNotFound(err)
}

// JobByID loads a job.
func (s *Store) JobByID(ctx context.Context, id int64) (Job, error) {
	return scanJob(s.DB.QueryRowContext(ctx, `SELECT `+jobColumns+` FROM jobs WHERE id = ?`, id))
}

// ListJobs returns recent jobs, newest first.
func (s *Store) ListJobs(ctx context.Context, limit int) ([]Job, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.DB.QueryContext(ctx,
		`SELECT `+jobColumns+` FROM jobs ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Job{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// JobsWithStatus returns jobs in the given status, oldest first.
func (s *Store) JobsWithStatus(ctx context.Context, status string) ([]Job, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT `+jobColumns+` FROM jobs WHERE status = ? ORDER BY id`, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// SetJobStatus updates a job's status and optional error text.
func (s *Store) SetJobStatus(ctx context.Context, id int64, status, errMsg string) error {
	_, err := s.DB.ExecContext(ctx,
		`UPDATE jobs SET status = ?, error = ?, updated_at = ? WHERE id = ?`,
		status, errMsg, now(), id)
	return err
}

// FailRunningJobs marks jobs left running by a previous process as failed.
// Their completed chunks are already committed, so progress is preserved.
func (s *Store) FailRunningJobs(ctx context.Context) (int64, error) {
	res, err := s.DB.ExecContext(ctx,
		`UPDATE jobs SET status = 'failed', error = 'interrupted by server restart; completed work was kept', updated_at = ?
		 WHERE status = 'running'`, now())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
