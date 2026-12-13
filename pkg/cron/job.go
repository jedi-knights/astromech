package cron

import "context"

// Job is the unit of work the scheduler runs on each fire. Keep this
// interface narrow — all cross-cutting concerns (recover, skip-if-
// running, retry) live in JobWrapper chains, not in Job
// implementations. A Job may inspect ctx.Err() to cooperate with
// scheduler shutdown; it is expected to return promptly on
// cancellation.
type Job interface {
	Run(ctx context.Context) error
}

// JobFunc adapts a plain function into a Job. Matches the ergonomics
// of http.HandlerFunc.
type JobFunc func(ctx context.Context) error

// Run implements [Job].
func (f JobFunc) Run(ctx context.Context) error { return f(ctx) }
