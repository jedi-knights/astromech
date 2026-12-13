package executor

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestShell_RunsCommand(t *testing.T) {
	t.Parallel()
	s := Shell{Name: "echo", Argv: []string{"echo", "hello"}}
	res, err := s.Exec(context.Background())
	if err != nil {
		t.Fatalf("Exec err = %v", err)
	}
	if res.ExitCode != 0 {
		t.Errorf("exit = %d, want 0", res.ExitCode)
	}
	if !strings.Contains(res.Stdout, "hello") {
		t.Errorf("stdout = %q, want contains 'hello'", res.Stdout)
	}
}

func TestShell_CapturesExitCode(t *testing.T) {
	t.Parallel()
	s := Shell{Name: "false", Argv: []string{"false"}}
	res, err := s.Exec(context.Background())
	if err == nil {
		t.Fatal("Exec err = nil, want non-nil for non-zero exit")
	}
	if res.ExitCode == 0 {
		t.Errorf("exit = 0, want non-zero")
	}
}

func TestShell_Timeout(t *testing.T) {
	t.Parallel()
	s := Shell{Name: "sleep", Argv: []string{"sleep", "5"}, Timeout: 50 * time.Millisecond}
	start := time.Now()
	_, err := s.Exec(context.Background())
	if err == nil {
		t.Fatal("Exec err = nil, want timeout")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("elapsed = %s, timeout should have fired within 1s", elapsed)
	}
}

func TestShell_EmptyArgv(t *testing.T) {
	t.Parallel()
	s := Shell{Name: "nothing", Argv: nil}
	_, err := s.Exec(context.Background())
	if err == nil {
		t.Fatal("empty argv should fail")
	}
}

func TestShell_EnvOverride(t *testing.T) {
	t.Parallel()
	// sh is universally present on macOS/Linux dev hosts; using it only
	// here to echo an env var back. The Shell executor itself never
	// invokes a shell on the user's behalf — this is the test probing
	// env propagation.
	s := Shell{
		Name: "env",
		Argv: []string{"sh", "-c", "echo $ASTROMECH_TEST_VAR"},
		Env:  map[string]string{"ASTROMECH_TEST_VAR": "cucumber"},
	}
	res, err := s.Exec(context.Background())
	if err != nil {
		t.Fatalf("Exec err = %v", err)
	}
	if !strings.Contains(res.Stdout, "cucumber") {
		t.Errorf("stdout = %q, want contains 'cucumber'", res.Stdout)
	}
}

func TestBoundedBuffer_Caps(t *testing.T) {
	t.Parallel()
	b := boundedBuffer{cap: 4}
	n, err := b.Write([]byte("hello"))
	if err != nil {
		t.Fatalf("Write err = %v", err)
	}
	if n != 5 {
		t.Errorf("Write reported n = %d, want 5 (full input)", n)
	}
	s := b.String()
	if !strings.HasPrefix(s, "hell") {
		t.Errorf("String = %q, want prefix 'hell'", s)
	}
	if !strings.Contains(s, "truncated") {
		t.Errorf("String = %q, want truncation marker", s)
	}
}
