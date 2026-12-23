package jobs

import (
	"context"
	"errors"
	"log/slog"
	"math/rand"
	"sync"
	"sync/atomic"
	"time"
)

// ErrQueueFull is returned when the bounded job queue cannot accept new work.
var ErrQueueFull = errors.New("job queue is full")

// ErrClosed is returned when submitting to a shutting-down pool.
var ErrClosed = errors.New("job pool is closed")

// Job represents an asynchronous unit of work with deduplication metadata.
type Job struct {
	Name      string
	Key       string
	RequestID string
	OrderID   string
	Run       func(ctx context.Context) error
}

// Pool executes background jobs with bounded concurrency, retries with jitter,
// panic recovery, and graceful drain on Shutdown.
type Pool struct {
	logger      *slog.Logger
	queue       chan Job
	maxAttempts int
	baseBackoff time.Duration

	mu     sync.RWMutex
	closed bool
	seen   map[string]struct{}

	wg     sync.WaitGroup
	queued atomic.Int64
	failed atomic.Int64
}

// NewPool starts workerCount background goroutines draining a bounded queue.
func NewPool(logger *slog.Logger, queueSize, workerCount int) *Pool {
	if queueSize <= 0 {
		queueSize = 64
	}
	if workerCount <= 0 {
		workerCount = 4
	}
	p := &Pool{
		logger:      logger,
		queue:       make(chan Job, queueSize),
		maxAttempts: 3,
		baseBackoff: 50 * time.Millisecond,
		seen:        make(map[string]struct{}),
	}
	for i := 0; i < workerCount; i++ {
		p.wg.Add(1)
		go p.worker()
	}
	return p
}

// Submit enqueues a job non-blockingly. Duplicate Keys are ignored for at-least-once
// idempotency within the process lifetime.
func (p *Pool) Submit(job Job) error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return ErrClosed
	}
	if job.Key != "" {
		if _, exists := p.seen[job.Key]; exists {
			p.mu.Unlock()
			return nil
		}
		p.seen[job.Key] = struct{}{}
	}
	p.mu.Unlock()

	select {
	case p.queue <- job:
		p.queued.Add(1)
		p.logger.Info("job queued",
			"job", job.Name,
			"request_id", job.RequestID,
		)
		return nil
	default:
		p.failed.Add(1)
		return ErrQueueFull
	}
}

// Stats returns total queued and permanently failed jobs.
func (p *Pool) Stats() (queued, failed int64) {
	return p.queued.Load(), p.failed.Load()
}

// Shutdown stops accepting new jobs and waits for queued work to drain until ctx expires.
func (p *Pool) Shutdown(ctx context.Context) error {
	p.mu.Lock()
	if !p.closed {
		p.closed = true
		close(p.queue)
	}
	p.mu.Unlock()

	done := make(chan struct{})
	go func() {
		p.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *Pool) worker() {
	defer p.wg.Done()
	for job := range p.queue {
		p.execute(job)
	}
}

func (p *Pool) execute(job Job) {
	defer func() {
		if rec := recover(); rec != nil {
			p.failed.Add(1)
			p.logger.Error("job panicked",
				"job", job.Name,
				"order_id", job.OrderID,
				"request_id", job.RequestID,
				"panic", rec,
			)
		}
	}()

	for attempt := 1; attempt <= p.maxAttempts; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		err := job.Run(ctx)
		cancel()
		if err == nil {
			return
		}

		p.logger.Warn("notify failed",
			"err", err.Error(),
			"job", job.Name,
			"attempt", attempt,
		)

		if attempt < p.maxAttempts {
			jitter := time.Duration(rand.Int63n(int64(p.baseBackoff)))
			time.Sleep(p.baseBackoff*time.Duration(attempt) + jitter)
		}
	}

	p.failed.Add(1)
	p.logger.Error("job abandoned",
		"job", job.Name,
		"attempts", p.maxAttempts,
		"order_id", job.OrderID,
	)
}
