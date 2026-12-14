package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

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
