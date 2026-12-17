// Package jobs runs bounded, persisted background work. Code generation is
// split into transactional chunks, so progress survives a crash and a failed
// job can be resumed by requesting the remaining count.
package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"qrtrail/internal/store"
)

// KindGenerateCodes creates codes for one batch.
const KindGenerateCodes = "generate_codes"

const (
	chunkSize     = 500
	queueCapacity = 64
)

// ErrQueueFull is returned when too many jobs are waiting.
var ErrQueueFull = errors.New("job queue is full; try again shortly")

// GenerateParams are the persisted parameters of a generation job.
type GenerateParams struct {
	BatchID int64 `json:"batch_id"`
	Count   int   `json:"count"`
}

// Runner executes jobs one at a time in a single worker goroutine.
type Runner struct {
	store *store.Store
	queue chan int64
	log   *slog.Logger
	done  chan struct{}
}

// New creates a runner. Call Start to begin processing.
func New(st *store.Store, log *slog.Logger) *Runner {
	return &Runner{store: st, queue: make(chan int64, queueCapacity), log: log, done: make(chan struct{})}
}

// Start marks jobs interrupted by a previous shutdown, re-queues jobs that
// never started, and launches the worker until ctx is cancelled.
func (r *Runner) Start(ctx context.Context) error {
	n, err := r.store.FailRunningJobs(ctx)
	if err != nil {
		return fmt.Errorf("recover interrupted jobs: %w", err)
	}
	if n > 0 {
		r.log.Warn("marked interrupted jobs as failed", "count", n)
	}
	queued, err := r.store.JobsWithStatus(ctx, store.JobQueued)
	if err != nil {
		return fmt.Errorf("load queued jobs: %w", err)
	}
	for _, j := range queued {
		select {
		case r.queue <- j.ID:
		default:
			r.log.Warn("queue full while restoring jobs", "job_id", j.ID)
		}
	}
	go r.worker(ctx)
	return nil
}

// Enqueue schedules a persisted job. It never blocks.
func (r *Runner) Enqueue(jobID int64) error {
	select {
	case r.queue <- jobID:
		return nil
	default:
		return ErrQueueFull
	}
}

// Done is closed once the worker has stopped after its context is cancelled.
func (r *Runner) Done() <-chan struct{} { return r.done }

func (r *Runner) worker(ctx context.Context) {
	defer close(r.done)
	for {
		select {
		case <-ctx.Done():
			return
		case id := <-r.queue:
			r.run(ctx, id)
		}
	}
}

func (r *Runner) run(ctx context.Context, id int64) {
	job, err := r.store.JobByID(ctx, id)
	if err != nil {
		r.log.Error("load job", "job_id", id, "error", err)
		return
	}
	if job.Status != store.JobQueued {
		return
	}
	if err := r.store.SetJobStatus(ctx, id, store.JobRunning, ""); err != nil {
		r.log.Error("start job", "job_id", id, "error", err)
		return
	}

	var runErr error
	switch job.Kind {
	case KindGenerateCodes:
		var p GenerateParams
		if err := json.Unmarshal([]byte(job.Params), &p); err != nil {
			runErr = fmt.Errorf("decode params: %w", err)
		} else {
			runErr = r.generate(ctx, id, p)
		}
	default:
		runErr = fmt.Errorf("unknown job kind %q", job.Kind)
	}

	// Report the outcome with a fresh context so shutdown cannot hide it.
	report, cancel := context.WithCancel(context.Background())
	defer cancel()
	switch {
	case ctx.Err() != nil:
		_ = r.store.SetJobStatus(report, id, store.JobFailed, "interrupted by shutdown; completed work was kept")
		r.log.Warn("job interrupted by shutdown", "job_id", id)
	case runErr != nil:
		_ = r.store.SetJobStatus(report, id, store.JobFailed, runErr.Error())
		r.log.Error("job failed", "job_id", id, "error", runErr)
	default:
		_ = r.store.SetJobStatus(report, id, store.JobSucceeded, "")
		r.log.Info("job succeeded", "job_id", id, "kind", job.Kind)
	}
}

func (r *Runner) generate(ctx context.Context, jobID int64, p GenerateParams) error {
	remaining := p.Count
	for remaining > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		n := remaining
		if n > chunkSize {
			n = chunkSize
		}
		created, err := r.store.GenerateChunk(ctx, jobID, p.BatchID, n)
		if err != nil {
			return err
		}
		remaining -= created
	}
	return nil
}
