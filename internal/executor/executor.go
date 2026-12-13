// Package executor runs the external work a cron entry dispatches.
// Today the only implementation is [Shell] — a subprocess invoked
// via exec.CommandContext with an argv list, deliberately NOT a
// `sh -c` shell string. Adding an HTTP webhook or Fly Machines API
// executor is a new Go file implementing [Executor], not a
// modification here.
package executor

import "context"

// Executor runs a configured unit of work. Implementations must
// honour ctx cancellation — the scheduler's timeout and shutdown
// paths both rely on it.
type Executor interface {
	// Exec runs the job and returns an error on failure. A nil error
	// means "work completed as intended." Implementation-level
	// details (exit code, captured stdout, HTTP status) live in
	// Result and surface through observability hooks.
	Exec(ctx context.Context) (Result, error)
}

// Result is the uniform shape every executor emits for metrics and
// span attributes. Fields are optional; populate what applies.
type Result struct {
	ExitCode int
	Stdout   string
	Stderr   string
	Attrs    map[string]any
}
