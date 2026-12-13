package executor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"
)

// maxCapturedOutput caps stdout+stderr captured for observability. A
// runaway job (gigabytes of logs) must not take the scheduler with
// it; output beyond this is dropped with a trailing marker.
const maxCapturedOutput = 64 << 10 // 64 KiB per stream

// Shell runs a job as a subprocess via [exec.CommandContext]. Argv
// is passed as-is: never `sh -c`, never shell interpolation. Caller
// is responsible for choosing a binary on PATH and for argument
// quoting at config time.
type Shell struct {
	Name    string            // job name, used for error wrapping
	Argv    []string          // command + args; Argv[0] must be on PATH or absolute
	Env     map[string]string // overrides on top of os.Environ
	Timeout time.Duration     // 0 = no timeout (scheduler's loop can still cancel)
}

// Exec implements [Executor].
func (s Shell) Exec(ctx context.Context) (Result, error) {
	if len(s.Argv) == 0 {
		return Result{}, errors.New("shell: argv is empty")
	}

	if s.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.Timeout)
		defer cancel()
	}

	cmd := exec.CommandContext(ctx, s.Argv[0], s.Argv[1:]...)
	cmd.Env = buildEnv(s.Env)

	var stdout, stderr boundedBuffer
	stdout.cap = maxCapturedOutput
	stderr.cap = maxCapturedOutput
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	res := Result{
		ExitCode: cmd.ProcessState.ExitCode(),
		Stdout:   stdout.String(),
		Stderr:   stderr.String(),
		Attrs: map[string]any{
			"argv0": s.Argv[0],
		},
	}

	switch {
	case err == nil:
		return res, nil
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return res, fmt.Errorf("shell %q: timeout after %s: %w", s.Name, s.Timeout, ctx.Err())
	case errors.Is(ctx.Err(), context.Canceled):
		return res, fmt.Errorf("shell %q: cancelled: %w", s.Name, ctx.Err())
	default:
		return res, fmt.Errorf("shell %q: %w", s.Name, err)
	}
}

// buildEnv merges os.Environ with per-job overrides. Override keys
// replace existing ones; never just append (the duplicate would be
// resolved by the OS in an implementation-defined way).
func buildEnv(overrides map[string]string) []string {
	if len(overrides) == 0 {
		return os.Environ()
	}
	base := os.Environ()
	// Map existing keys for O(1) replacement.
	index := make(map[string]int, len(base))
	for i, kv := range base {
		for j := 0; j < len(kv); j++ {
			if kv[j] == '=' {
				index[kv[:j]] = i
				break
			}
		}
	}
	out := append([]string(nil), base...)
	for k, v := range overrides {
		entry := k + "=" + v
		if i, ok := index[k]; ok {
			out[i] = entry
		} else {
			out = append(out, entry)
		}
	}
	return out
}

// boundedBuffer is a bytes.Buffer that silently drops writes past
// its cap. Prevents a chatty subprocess from consuming unbounded
// memory in the scheduler process.
type boundedBuffer struct {
	buf bytes.Buffer
	cap int
	cut bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	remaining := b.cap - b.buf.Len()
	if remaining <= 0 {
		b.cut = true
		return len(p), nil
	}
	if len(p) > remaining {
		b.buf.Write(p[:remaining])
		b.cut = true
		return len(p), nil
	}
	return b.buf.Write(p)
}

func (b *boundedBuffer) String() string {
	if b.cut {
		return b.buf.String() + "\n…[truncated]"
	}
	return b.buf.String()
}
