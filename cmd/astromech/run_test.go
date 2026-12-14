package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// These tests drive the daemon through run(), its public surface: flags and
// a config file in, logs and the ops HTTP listener out, SIGINT to stop.
// They are not parallel — run() sets the slog default and OTEL globals and
// listens for process signals.

// readyTimeout caps how long a test waits for the daemon to come up or shut
// down. Startup is sub-second locally; the margin absorbs slow CI runners.
const readyTimeout = 10 * time.Second

func TestRun_HelpFlagExitsCleanly(t *testing.T) {
	// Arrange
	var out bytes.Buffer

	// Act
	err := runToExit(t, []string{"-h"}, &out)

	// Assert
	if err != nil {
		t.Errorf("run(-h) err = %v, want nil", err)
	}
}

func TestRun_UnknownFlagIsAnError(t *testing.T) {
	// Arrange
	var out bytes.Buffer

	// Act
	err := runToExit(t, []string{"-no-such-flag"}, &out)

	// Assert
	if err == nil || !strings.Contains(err.Error(), "no-such-flag") {
		t.Errorf("run(-no-such-flag) err = %v, want an error naming the flag", err)
	}
}

func TestRun_ConfigErrors(t *testing.T) {
	cases := []struct {
		name    string
		yaml    string // empty means: point -config at a file that does not exist
		wantErr string
	}{
		{name: "missing file", yaml: "", wantErr: "no-such-file.yaml"},
		{name: "invalid config", yaml: "jobs:\n  - {name: a, schedule: '@hourly', command: ['true']}\n", wantErr: "service is required"},
		{
			name:    "every job disabled",
			yaml:    "service: s\njobs:\n  - {name: a, schedule: '@hourly', command: ['true'], enabled: false}\n",
			wantErr: "no enabled jobs",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			path := filepath.Join(t.TempDir(), "no-such-file.yaml")
			if tc.yaml != "" {
				path = writeConfig(t, tc.yaml)
			}
			var out bytes.Buffer

			// Act
			err := runToExit(t, []string{"-config", path}, &out)

			// Assert
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("run() err = %v, want it to contain %q", err, tc.wantErr)
			}
		})
	}
}

func TestRun_ServesOpsEndpointsUntilInterrupted(t *testing.T) {
	// Arrange — one job per overlap policy plus a disabled one, listener
	// address from the config file.
	addr := freeAddr(t)
	path := writeConfig(t, fmt.Sprintf(`service: run-test
http_addr: %q
jobs:
  - {name: skip-job, schedule: "@hourly", command: ["true"], policy: skip}
  - {name: delay-job, schedule: "@hourly", command: ["true"], policy: delay}
  - {name: allow-job, schedule: "@hourly", command: ["true"], policy: allow}
  - {name: off-job, schedule: "@hourly", command: ["true"], enabled: false}
`, addr))
	out := &syncBuffer{}

	// Act
	done := startRun(t, []string{"-config", path}, out)
	health := waitForStatus(t, "http://"+addr+"/healthz")
	metrics := get(t, "http://"+addr+"/metrics")
	interrupt(t)
	err := waitForExit(t, done)

	// Assert
	if health != http.StatusOK {
		t.Errorf("/healthz status = %d, want 200", health)
	}
	if !strings.Contains(metrics, "go_goroutines") {
		t.Errorf("/metrics missing Go runtime metrics; got %.200q", metrics)
	}
	if err != nil {
		t.Errorf("run() after SIGINT err = %v, want nil", err)
	}
	logs := parseLogs(t, out.String())
	if started := findLog(logs, "astromech started"); started == nil || started["jobs"] != float64(3) {
		t.Errorf("started log = %v, want jobs=3 (disabled job excluded)", started)
	}
	if skipped := findLog(logs, "astromech: skipping disabled job"); skipped == nil || skipped["name"] != "off-job" {
		t.Errorf("skipped-job log = %v, want name=off-job", skipped)
	}
	if findLog(logs, "astromech stopped") == nil {
		t.Error("no 'astromech stopped' log after SIGINT")
	}
}

func TestRun_HTTPAddrFlagOverridesConfig(t *testing.T) {
	// Arrange
	configAddr, flagAddr := freeAddr(t), freeAddr(t)
	path := writeConfig(t, fmt.Sprintf(
		"service: run-test\nhttp_addr: %q\njobs:\n  - {name: a, schedule: '@hourly', command: ['true']}\n", configAddr))
	out := &syncBuffer{}

	// Act
	done := startRun(t, []string{"-config", path, "-http-addr", flagAddr}, out)
	flagStatus := waitForStatus(t, "http://"+flagAddr+"/healthz")
	_, configErr := http.Get("http://" + configAddr + "/healthz")
	interrupt(t)
	err := waitForExit(t, done)

	// Assert
	if flagStatus != http.StatusOK {
		t.Errorf("flag address /healthz status = %d, want 200", flagStatus)
	}
	if configErr == nil {
		t.Errorf("config address %s answered; want the flag to replace it", configAddr)
	}
	if err != nil {
		t.Errorf("run() after SIGINT err = %v, want nil", err)
	}
}

// syncBuffer is an io.Writer safe for the daemon's goroutines to write while
// the test reads.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func writeConfig(t *testing.T, yaml string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "crontab.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

// freeAddr returns a loopback address with a port nothing is listening on.
func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve port: %v", err)
	}
	addr := l.Addr().String()
	if err := l.Close(); err != nil {
		t.Fatalf("release port: %v", err)
	}
	return addr
}

// runToExit runs a case that should return on its own (flag or config
// error). If run() instead starts the daemon and blocks, it is interrupted
// after readyTimeout and the test fails, rather than hanging until go test's
// global timeout.
func runToExit(t *testing.T, args []string, out io.Writer) error {
	t.Helper()
	done := startRun(t, args, out)
	select {
	case err := <-done:
		return err
	case <-time.After(readyTimeout):
		// startRun's cleanup interrupts the daemon.
		t.Fatalf("run(%q) started the daemon instead of returning", args)
		return nil
	}
}

// startRun runs the daemon in the background and returns its result channel.
// If the test ends (pass or fail) while the daemon is still up, cleanup
// interrupts it so its listener and signal handler cannot leak into the next
// test.
func startRun(t *testing.T, args []string, out io.Writer) <-chan error {
	t.Helper()
	done := make(chan error, 1)
	exited := make(chan struct{})
	go func() {
		done <- run(args, out)
		close(exited)
	}()
	t.Cleanup(func() {
		select {
		case <-exited:
			return
		default:
		}
		interrupt(t)
		select {
		case <-exited:
		case <-time.After(readyTimeout):
			t.Errorf("daemon still running %s after cleanup SIGINT", readyTimeout)
		}
	})
	return done
}

// waitForStatus polls url until it answers, returning the status code. The
// listener starts after run() has registered its signal handler, so an
// answer also means interrupt() is safe to call.
func waitForStatus(t *testing.T, url string) int {
	t.Helper()
	deadline := time.Now().Add(readyTimeout)
	for time.Now().Before(deadline) {
		resp, err := http.Get(url)
		if err == nil {
			_ = resp.Body.Close() // Status is all we need; a close error is not actionable here.
			return resp.StatusCode
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("%s did not answer within %s", url, readyTimeout)
	return 0
}

func get(t *testing.T, url string) string {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer func() { _ = resp.Body.Close() }() // Body fully read below; close error is not actionable.
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s: %v", url, err)
	}
	return string(body)
}

// interrupt sends SIGINT to this test process; run()'s signal handler turns it
// into a graceful shutdown instead of killing the test binary.
func interrupt(t *testing.T) {
	t.Helper()
	p, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatalf("find own process: %v", err)
	}
	if err := p.Signal(os.Interrupt); err != nil {
		t.Fatalf("send SIGINT: %v", err)
	}
}

func waitForExit(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(readyTimeout):
		t.Fatalf("run() did not return within %s of SIGINT", readyTimeout)
		return nil
	}
}

func parseLogs(t *testing.T, s string) []map[string]any {
	t.Helper()
	var logs []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(s), "\n") {
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("log line is not JSON: %q: %v", line, err)
		}
		logs = append(logs, entry)
	}
	return logs
}

func findLog(logs []map[string]any, msg string) map[string]any {
	for _, entry := range logs {
		if entry["msg"] == msg {
			return entry
		}
	}
	return nil
}

func TestRun_RebootJobRunsOnceAtStart(t *testing.T) {
	// Arrange — the @reboot job appends a line to a marker file each time it runs.
	addr := freeAddr(t)
	marker := filepath.Join(t.TempDir(), "booted")
	path := writeConfig(t, fmt.Sprintf(`service: reboot-test
http_addr: %q
jobs:
  - {name: on-boot, schedule: "@reboot", command: ["sh", "-c", "echo ran >> %s"]}
  - {name: hourly, schedule: "@hourly", command: ["true"]}
`, addr, marker))
	out := &syncBuffer{}

	// Act
	done := startRun(t, []string{"-config", path}, out)
	waitForStatus(t, "http://"+addr+"/healthz")
	_ = waitForLines(t, marker, 1)     // Waits for the first run; the count that matters is read below.
	time.Sleep(200 * time.Millisecond) // Gives a wrongly repeating job time to run again.
	runs := waitForLines(t, marker, 1)
	interrupt(t)
	err := waitForExit(t, done)

	// Assert
	if err != nil {
		t.Errorf("run() after SIGINT err = %v, want nil", err)
	}
	if runs != 1 {
		t.Errorf("@reboot job ran %d times, want exactly 1", runs)
	}
}

// waitForLines polls path until it has at least min lines (or readyTimeout
// passes) and returns the line count.
func waitForLines(t *testing.T, path string, min int) int {
	t.Helper()
	deadline := time.Now().Add(readyTimeout)
	for {
		data, err := os.ReadFile(path)
		n := 0
		if err == nil {
			n = strings.Count(string(data), "\n")
		}
		if n >= min || time.Now().After(deadline) {
			return n
		}
		time.Sleep(20 * time.Millisecond)
	}
}
