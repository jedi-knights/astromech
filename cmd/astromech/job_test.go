package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jedi-knights/astromech/internal/executor"
)

// executorJob is the adapter run() registers for every YAML job. Schedules
// are minute-grained, so no job fires within a fast daemon test; these tests
// drive the adapter directly with real commands instead.

// jobTimeout bounds each job run so a hung command fails the test quickly.
const jobTimeout = 10 * time.Second

func TestExecutorJob_LogsOutput(t *testing.T) {
	cases := []struct {
		name      string
		argv      []string
		wantErr   bool
		wantLog   bool // whether a "job output" record is expected at all
		wantLevel string
		wantExit  float64
		wantOut   string // expected stdout field ("" means absent)
		wantErrS  string // expected stderr field ("" means absent)
	}{
		{
			name: "success with stdout and stderr", argv: []string{"sh", "-c", "echo hello; echo warn >&2"},
			wantLog: true, wantLevel: "INFO", wantExit: 0, wantOut: "hello\n", wantErrS: "warn\n",
		},
		{
			name: "failure keeps stderr at error level", argv: []string{"sh", "-c", "echo boom >&2; exit 3"},
			wantErr: true, wantLog: true, wantLevel: "ERROR", wantExit: 3, wantErrS: "boom\n",
		},
		{
			name: "silent success logs nothing", argv: []string{"true"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			var logs bytes.Buffer
			job := executorJob{
				Name:  "job-under-test",
				Shell: executor.Shell{Name: "job-under-test", Argv: tc.argv},
				Log:   slog.New(slog.NewJSONHandler(&logs, nil)),
			}
			ctx, cancel := context.WithTimeout(context.Background(), jobTimeout)
			defer cancel()

			// Act
			err := job.Run(ctx)

			// Assert
			if (err != nil) != tc.wantErr {
				t.Fatalf("Run() err = %v, wantErr %v", err, tc.wantErr)
			}
			rec := outputRecord(t, logs.String())
			if !tc.wantLog {
				if rec != nil {
					t.Errorf("unexpected job output record: %v", rec)
				}
				return
			}
			if rec == nil {
				t.Fatalf("no job output record; logs: %q", logs.String())
			}
			checks := map[string]any{"level": tc.wantLevel, "name": "job-under-test", "exit_code": tc.wantExit}
			for k, want := range checks {
				if rec[k] != want {
					t.Errorf("%s = %v, want %v", k, rec[k], want)
				}
			}
			for field, want := range map[string]string{"stdout": tc.wantOut, "stderr": tc.wantErrS} {
				got, present := rec[field]
				switch {
				case want == "" && present:
					t.Errorf("%s present (%q), want it omitted when empty", field, got)
				case want != "" && got != want:
					t.Errorf("%s = %q, want %q", field, got, want)
				}
			}
		})
	}
}

// outputRecord returns the "job output" log record, or nil if there is none.
func outputRecord(t *testing.T, logs string) map[string]any {
	t.Helper()
	for _, line := range strings.Split(strings.TrimSpace(logs), "\n") {
		if line == "" {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("log line is not JSON: %q: %v", line, err)
		}
		if rec["msg"] == "job output" {
			return rec
		}
	}
	return nil
}
