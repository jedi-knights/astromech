package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// captureProcessStdout points the process's stdout (file descriptor 1) at a
// file for the rest of the test and returns a function that reads what was
// written. Without a collector, go-platform's trace exporter writes spans to
// stdout rather than run()'s writer, through an *os.File it captured at
// package init, so swapping the os.Stdout variable would not reach it.
func captureProcessStdout(t *testing.T) func() string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stdout")
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create stdout capture: %v", err)
	}
	saved, err := unix.Dup(1)
	if err != nil {
		t.Fatalf("save stdout: %v", err)
	}
	if err := unix.Dup2(int(f.Fd()), 1); err != nil {
		t.Fatalf("redirect stdout: %v", err)
	}
	t.Cleanup(func() {
		if err := unix.Dup2(saved, 1); err != nil {
			t.Errorf("restore stdout: %v", err)
		}
		_ = unix.Close(saved) // The saved copy is no longer needed; nothing to recover.
		_ = f.Close()         // Test-owned temp file; a close error changes nothing.
	})
	return func() string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read stdout capture: %v", err)
		}
		return string(b)
	}
}

func TestRun_TracesExporterNoneSilencesSpans(t *testing.T) {
	cases := []struct {
		name      string
		exporter  string // "" leaves OTEL_TRACES_EXPORTER unset
		wantSpans bool
	}{
		{name: "default prints spans", exporter: "", wantSpans: true},
		{name: "none prints nothing", exporter: "none", wantSpans: false},
		{name: "none is case-insensitive", exporter: "NONE", wantSpans: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange — no collector, so spans would go to stdout.
			t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
			t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "")
			t.Setenv("OTEL_TRACES_EXPORTER", tc.exporter)
			if tc.exporter == "" {
				if err := os.Unsetenv("OTEL_TRACES_EXPORTER"); err != nil {
					t.Fatalf("unset OTEL_TRACES_EXPORTER: %v", err)
				}
			}
			stdout := captureProcessStdout(t)
			addr := freeAddr(t)
			path := writeConfig(t, fmt.Sprintf(
				"service: trace-test\nhttp_addr: %q\njobs:\n  - {name: hello, schedule: '@reboot', command: [echo, hi]}\n", addr))
			out := &syncBuffer{}

			// Act
			done := startRun(t, []string{"-config", path}, out)
			waitForStatus(t, "http://"+addr+"/healthz")
			_ = waitForLog(t, out, "job output", 0) // The run has finished; its span is pending export.
			interrupt(t)
			err := waitForExit(t, done) // Shutdown flushes pending spans.

			// Assert
			if err != nil {
				t.Fatalf("run() after SIGINT err = %v, want nil", err)
			}
			if got := strings.Contains(stdout(), "astromech.job.run"); got != tc.wantSpans {
				t.Errorf("span on stdout = %v, want %v; stdout:\n%.500s", got, tc.wantSpans, stdout())
			}
		})
	}
}
