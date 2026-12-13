package cron

import (
	"context"
	"fmt"
	"log/slog"
	"runtime"
	"sync"
	"time"
)

// JobWrapper is middleware around a [Job]. Chain multiple wrappers via
// [Chain]; the outermost wrapper runs first (same semantics as
// http.Handler middleware).
type JobWrapper func(Job) Job

// Chain composes JobWrappers into a single JobWrapper. Order matters:
// Chain(a, b, c).Then(j) is a(b(c(j))). Apply outer-most first so a
// panic recoverer wraps everything beneath it.
type Chain struct {
	wrappers []JobWrapper
}

// NewChain returns a Chain that applies wrappers in order. Calling
// code is expected to pick a stable order per use case — the shared
// chain configured on a Scheduler at construction is applied to every
// entry added later.
func NewChain(wrappers ...JobWrapper) Chain {
	return Chain{wrappers: wrappers}
}

// Then wraps j in every JobWrapper in the chain, outer-most first.
func (c Chain) Then(j Job) Job {
	for i := len(c.wrappers) - 1; i >= 0; i-- {
		j = c.wrappers[i](j)
	}
	return j
}

// Recover catches panics from the wrapped Job, converts them to an
// error, and logs a structured record. Without this wrapper a Job
// panic would terminate the scheduler goroutine — not acceptable for
// a long-running daemon.
func Recover(log *slog.Logger) JobWrapper {
	return func(j Job) Job {
		return JobFunc(func(ctx context.Context) (err error) {
			defer func() {
				if r := recover(); r != nil {
					buf := make([]byte, 64<<10)
					n := runtime.Stack(buf, false)
					err = fmt.Errorf("cron: job panic: %v", r)
					if log != nil {
						log.ErrorContext(ctx, "job panic",
							"err", err,
							"stack", string(buf[:n]))
					}
				}
			}()
			return j.Run(ctx)
		})
	}
}

// SkipIfStillRunning drops a fire if the previous invocation of the
// same wrapped Job is still running. Appropriate for idempotent
// pollers where "twice at once" is worse than "missed a tick."
func SkipIfStillRunning(log *slog.Logger) JobWrapper {
	return func(j Job) Job {
		var mu sync.Mutex
		var running bool
		return JobFunc(func(ctx context.Context) error {
			mu.Lock()
			if running {
				mu.Unlock()
				if log != nil {
					log.InfoContext(ctx, "skipping job; previous invocation still running")
				}
				return nil
			}
			running = true
			mu.Unlock()
			defer func() {
				mu.Lock()
				running = false
				mu.Unlock()
			}()
			return j.Run(ctx)
		})
	}
}

// DelayIfStillRunning serialises overlapping fires: a new invocation
// blocks until the previous one finishes, then runs. Appropriate for
// jobs that MUST run every tick but cannot interleave.
//
// Note: a long-running job can accumulate a backlog of waiters. The
// scheduler itself remains responsive because each wrapped call runs
// in its own goroutine; the backlog is per-entry, not scheduler-wide.
func DelayIfStillRunning(log *slog.Logger) JobWrapper {
	return func(j Job) Job {
		var mu sync.Mutex
		return JobFunc(func(ctx context.Context) error {
			start := time.Now()
			mu.Lock()
			defer mu.Unlock()
			if delay := time.Since(start); delay > time.Minute && log != nil {
				log.InfoContext(ctx, "delayed job start", "delay", delay.String())
			}
			return j.Run(ctx)
		})
	}
}
