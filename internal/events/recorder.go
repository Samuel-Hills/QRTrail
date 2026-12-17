package events

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"

	"qrtrail/internal/ids"
	"qrtrail/internal/store"
)

const (
	maxBatch      = 500
	flushInterval = 250 * time.Millisecond
	writeTimeout  = 10 * time.Second
)

// Recorder buffers events in a bounded channel and writes them in batches.
// Record never blocks: when the buffer is full the event is dropped and the
// drop is counted, so a database stall cannot slow redirects.
type Recorder struct {
	store *store.Store
	ch    chan store.RedirectEvent
	log   *slog.Logger

	Queued      atomic.Int64 // events accepted into the buffer
	Written     atomic.Int64 // events committed
	Dropped     atomic.Int64 // events discarded because the buffer was full
	LostOnWrite atomic.Int64 // events in batches that failed to commit
	WriteErrors atomic.Int64 // number of failed batch commits
}

// NewRecorder creates a recorder with the given buffer capacity.
func NewRecorder(st *store.Store, capacity int, log *slog.Logger) *Recorder {
	return &Recorder{store: st, ch: make(chan store.RedirectEvent, capacity), log: log}
}

// Record enqueues an event without blocking. The event ID is assigned here.
func (r *Recorder) Record(e store.RedirectEvent) {
	if e.ID == "" {
		id, err := ids.RandomHex(16)
		if err != nil {
			r.Dropped.Add(1)
			return
		}
		e.ID = id
	}
	select {
	case r.ch <- e:
		r.Queued.Add(1)
	default:
		r.Dropped.Add(1)
		r.log.Warn("analytics buffer full; event dropped", "dropped_total", r.Dropped.Load())
	}
}

// Pending returns the number of events waiting to be written.
func (r *Recorder) Pending() int { return len(r.ch) }

// Run writes buffered events until ctx is cancelled, then drains what remains.
func (r *Recorder) Run(ctx context.Context) {
	ticker := time.NewTicker(flushInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			r.Drain()
			return
		case <-ticker.C:
			r.Drain()
		}
	}
}

// Drain writes everything currently buffered, in batches of maxBatch.
// It is safe to call concurrently with Run and is used by tests directly.
func (r *Recorder) Drain() {
	for {
		batch := make([]store.RedirectEvent, 0, maxBatch)
	fill:
		for len(batch) < maxBatch {
			select {
			case e := <-r.ch:
				batch = append(batch, e)
			default:
				break fill
			}
		}
		if len(batch) == 0 {
			return
		}
		r.write(batch)
		if len(batch) < maxBatch {
			return
		}
	}
}

func (r *Recorder) write(batch []store.RedirectEvent) {
	ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
	defer cancel()
	if err := r.store.InsertEvents(ctx, batch); err != nil {
		// The batch is discarded rather than retried forever; the failure is
		// surfaced through the counter and the log so operators can act on it.
		r.WriteErrors.Add(1)
		r.LostOnWrite.Add(int64(len(batch)))
		r.log.Error("failed to record analytics events", "count", len(batch), "error", err)
		return
	}
	r.Written.Add(int64(len(batch)))
}
