package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"
	"time"
)

// setPollInterval shortens how often the daemon checks its config, so a
// test doesn't wait cron's full minute.
func setPollInterval(t *testing.T, d time.Duration) {
	t.Helper()
	prev := configPollInterval
	configPollInterval = d
	t.Cleanup(func() { configPollInterval = prev })
}

// rewrite replaces path's contents.
func rewrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("rewrite %s: %v", path, err)
	}
}

// waitForLog polls the daemon's output until a record with msg appears
// (after skipping the first `after` such records) and returns it.
func waitForLog(t *testing.T, out *syncBuffer, msg string, after int) map[string]any {
	t.Helper()
	deadline := time.Now().Add(readyTimeout)
	for time.Now().Before(deadline) {
		seen := 0
		for _, entry := range parseLogs(t, out.String()) {
			if entry["msg"] == msg {
				if seen == after {
					return entry
				}
				seen++
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("no %q log within %s; logs:\n%s", msg, readyTimeout, out.String())
	return nil
}

func names(v any) []string {
	var out []string
	items, _ := v.([]any) // Absent or empty attribute: no names.
	for _, item := range items {
		out = append(out, fmt.Sprint(item))
	}
	return out
}

func TestRun_ReloadsWhenConfigChanges(t *testing.T) {
	// Arrange
	setPollInterval(t, 50*time.Millisecond)
	addr := freeAddr(t)
	marker := filepath.Join(t.TempDir(), "booted")
	lateMarker := filepath.Join(t.TempDir(), "late")
	daemon := fmt.Sprintf("service: reload-test\nhttp_addr: %q\njobs:\n", addr)
	boot := fmt.Sprintf("  - {name: boot, schedule: '@reboot', command: [sh, -c, 'echo ran >> %s']}\n", marker)
	path := writeConfig(t, daemon+boot+
		"  - {name: gone, schedule: '@hourly', command: ['true']}\n"+
		"  - {name: edited, schedule: '@hourly', command: ['true']}\n"+
		"  - {name: same, schedule: '@daily', command: ['true']}\n")
	out := &syncBuffer{}
	done := startRun(t, []string{"-config", path}, out)
	waitForStatus(t, "http://"+addr+"/healthz")
	_ = waitForLines(t, marker, 1) // Waits for the @reboot run; the count is checked below.

	// Act — remove one job, change another, add one, leave the rest.
	rewrite(t, path, daemon+boot+
		"  - {name: edited, schedule: '@weekly', command: ['true']}\n"+
		"  - {name: same, schedule: '@daily', command: ['true']}\n"+
		"  - {name: fresh, schedule: '@hourly', command: ['true']}\n"+
		fmt.Sprintf("  - {name: late, schedule: '@reboot', command: [sh, -c, 'echo ran >> %s']}\n", lateMarker))
	reloaded := waitForLog(t, out, "astromech: config reloaded", 0)
	time.Sleep(200 * time.Millisecond) // Gives a wrongly re-run @reboot job time to show up.
	bootRuns := waitForLines(t, marker, 1)
	_, lateErr := os.Stat(lateMarker)
	interrupt(t)
	err := waitForExit(t, done)

	// Assert
	checks := map[string][]string{"added": {"fresh"}, "removed": {"gone"}, "changed": {"edited"}}
	for field, want := range checks {
		if got := names(reloaded[field]); !reflect.DeepEqual(got, want) {
			t.Errorf("reload %s = %v, want %v", field, got, want)
		}
	}
	if reloaded["unchanged"] != float64(2) { // same, boot
		t.Errorf("reload unchanged = %v, want 2", reloaded["unchanged"])
	}
	if got := names(reloaded["reboot_next_start"]); !reflect.DeepEqual(got, []string{"late"}) {
		t.Errorf("reload reboot_next_start = %v, want [late]", got)
	}
	if lateErr == nil {
		t.Error("a @reboot job added by a reload ran; it should wait for the next start")
	}
	if bootRuns != 1 {
		t.Errorf("@reboot job ran %d times, want 1: a reload must not re-run it", bootRuns)
	}
	if err != nil {
		t.Errorf("run() after SIGINT err = %v, want nil", err)
	}
}

func TestRun_ReloadsOnSIGHUP(t *testing.T) {
	// Arrange — polling effectively off, so only SIGHUP can trigger the reload.
	setPollInterval(t, time.Hour)
	addr := freeAddr(t)
	daemon := fmt.Sprintf("service: hup-test\nhttp_addr: %q\njobs:\n  - {name: a, schedule: '@hourly', command: ['true']}\n", addr)
	path := writeConfig(t, daemon)
	out := &syncBuffer{}
	done := startRun(t, []string{"-config", path}, out)
	waitForStatus(t, "http://"+addr+"/healthz")
	rewrite(t, path, daemon+"  - {name: b, schedule: '@hourly', command: ['true']}\n")

	// Act
	if err := syscall.Kill(os.Getpid(), syscall.SIGHUP); err != nil {
		t.Fatalf("send SIGHUP: %v", err)
	}
	reloaded := waitForLog(t, out, "astromech: config reloaded", 0)
	interrupt(t)
	err := waitForExit(t, done)

	// Assert
	if reloaded["reason"] != "SIGHUP" || !reflect.DeepEqual(names(reloaded["added"]), []string{"b"}) {
		t.Errorf("reload = %v, want reason SIGHUP and added [b]", reloaded)
	}
	if err != nil {
		t.Errorf("run() after SIGINT err = %v, want nil", err)
	}
}

func TestRun_InvalidReloadKeepsCurrentConfig(t *testing.T) {
	// Arrange
	setPollInterval(t, 50*time.Millisecond)
	addr := freeAddr(t)
	daemon := fmt.Sprintf("service: bad-reload-test\nhttp_addr: %q\njobs:\n", addr)
	path := writeConfig(t, daemon+"  - {name: a, schedule: '@hourly', command: ['true']}\n")
	out := &syncBuffer{}
	done := startRun(t, []string{"-config", path}, out)
	waitForStatus(t, "http://"+addr+"/healthz")

	// Act — a broken edit, then a fix.
	rewrite(t, path, daemon+"  - {name: a, schedule: '0 25 * * *', command: ['true']}\n")
	failed := waitForLog(t, out, "astromech: config reload failed; keeping the current config", 0)
	healthAfterFailure := waitForStatus(t, "http://"+addr+"/healthz")
	rewrite(t, path, daemon+"  - {name: a, schedule: '@hourly', command: ['true']}\n  - {name: b, schedule: '@daily', command: ['true']}\n")
	reloaded := waitForLog(t, out, "astromech: config reloaded", 0)
	interrupt(t)
	err := waitForExit(t, done)

	// Assert
	if failed["level"] != "ERROR" || failed["err"] == nil {
		t.Errorf("failed-reload log = %v, want ERROR with err", failed)
	}
	if healthAfterFailure != http.StatusOK {
		t.Errorf("healthz after failed reload = %d, want 200", healthAfterFailure)
	}
	if got := names(reloaded["added"]); !reflect.DeepEqual(got, []string{"b"}) {
		t.Errorf("reload after fix added %v, want [b] (job a kept from before)", got)
	}
	if err != nil {
		t.Errorf("run() after SIGINT err = %v, want nil", err)
	}
}

func TestRun_ReloadWarnsAboutRestartOnlySettings(t *testing.T) {
	// Arrange
	setPollInterval(t, 50*time.Millisecond)
	addr := freeAddr(t)
	job := "jobs:\n  - {name: a, schedule: '@hourly', command: ['true']}\n"
	path := writeConfig(t, fmt.Sprintf("service: first\nhttp_addr: %q\n%s", addr, job))
	out := &syncBuffer{}
	done := startRun(t, []string{"-config", path}, out)
	waitForStatus(t, "http://"+addr+"/healthz")

	// Act
	rewrite(t, path, fmt.Sprintf("service: second\nhttp_addr: %q\n%s", addr, job))
	warning := waitForLog(t, out, "astromech: config change needs a restart to take effect", 0)
	interrupt(t)
	err := waitForExit(t, done)

	// Assert
	if warning["setting"] != "service" || warning["level"] != "WARN" {
		t.Errorf("restart warning = %v, want WARN for setting service", warning)
	}
	if err != nil {
		t.Errorf("run() after SIGINT err = %v, want nil", err)
	}
}

func TestRun_ReloadLetsARemovedJobsRunFinish(t *testing.T) {
	// Arrange — a @reboot job still running when a reload removes it.
	setPollInterval(t, 50*time.Millisecond)
	addr := freeAddr(t)
	dir := t.TempDir()
	started, finished := filepath.Join(dir, "started"), filepath.Join(dir, "finished")
	daemon := fmt.Sprintf("service: inflight-test\nhttp_addr: %q\njobs:\n  - {name: keep, schedule: '@hourly', command: ['true']}\n", addr)
	slow := fmt.Sprintf("  - {name: slow, schedule: '@reboot', command: [sh, -c, 'echo x > %s; sleep 1; echo x > %s']}\n", started, finished)
	path := writeConfig(t, daemon+slow)
	out := &syncBuffer{}
	done := startRun(t, []string{"-config", path}, out)
	waitForStatus(t, "http://"+addr+"/healthz")
	_ = waitForLines(t, started, 1) // Waits until the slow run is under way.

	// Act
	rewrite(t, path, daemon)
	reloaded := waitForLog(t, out, "astromech: config reloaded", 0)
	finishedRuns := waitForLines(t, finished, 1)
	interrupt(t)
	err := waitForExit(t, done)

	// Assert
	if got := names(reloaded["removed"]); !reflect.DeepEqual(got, []string{"slow"}) {
		t.Errorf("reload removed %v, want [slow]", got)
	}
	if finishedRuns != 1 {
		t.Error("the removed job's in-progress run did not finish")
	}
	if err != nil {
		t.Errorf("run() after SIGINT err = %v, want nil", err)
	}
}

func TestRun_ReloadsConfigDirectory(t *testing.T) {
	// Arrange
	setPollInterval(t, 50*time.Millisecond)
	addr := freeAddr(t)
	dir := t.TempDir()
	rewrite(t, filepath.Join(dir, "00-daemon.yaml"), fmt.Sprintf("service: dir-reload\nhttp_addr: %q\njobs:\n  - {name: a, schedule: '@hourly', command: ['true']}\n", addr))
	out := &syncBuffer{}
	done := startRun(t, []string{"-config", dir}, out)
	waitForStatus(t, "http://"+addr+"/healthz")

	// Act — a new file dropped into the directory, as with /etc/cron.d.
	rewrite(t, filepath.Join(dir, "team.yaml"), "jobs:\n  - {name: b, schedule: '@daily', command: ['true']}\n")
	reloaded := waitForLog(t, out, "astromech: config reloaded", 0)
	interrupt(t)
	err := waitForExit(t, done)

	// Assert
	if got := names(reloaded["added"]); !reflect.DeepEqual(got, []string{"b"}) {
		t.Errorf("reload added %v, want [b]", got)
	}
	if err != nil {
		t.Errorf("run() after SIGINT err = %v, want nil", err)
	}
}
