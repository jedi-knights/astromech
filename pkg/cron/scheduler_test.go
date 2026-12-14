package cron

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeClock is deterministic enough for the scheduler-level tests
// below. It supports exactly one active timer at a time (the only
// shape the scheduler needs — single central timer). Call advance
// to move time forward and fire any pending timer. created signals
// each NewTimer call so a test can wait for the scheduler's loop
// to reach the select-on-timer point before manipulating time.
type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	timer   *fakeTimer
	created chan struct{}
}

type fakeTimer struct {
	c        chan time.Time
	fireAt   time.Time
	stopped  bool
	stopOnce sync.Once
}

func (ft *fakeTimer) C() <-chan time.Time { return ft.c }
func (ft *fakeTimer) Stop() bool {
	ft.stopOnce.Do(func() { ft.stopped = true })
	return !ft.stopped
}

func newFakeClock(start time.Time) *fakeClock {
	return &fakeClock{now: start, created: make(chan struct{}, 32)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) NewTimer(d time.Duration) Timer {
	c.mu.Lock()
	ft := &fakeTimer{c: make(chan time.Time, 1), fireAt: c.now.Add(d)}
	c.timer = ft
	c.mu.Unlock()
	select {
	case c.created <- struct{}{}:
	default:
	}
	return ft
}

// waitForTimer blocks until the scheduler has installed its next
// timer. Avoids the race where a test advances the clock before
// the scheduler goroutine has reached its select.
func (c *fakeClock) waitForTimer(t *testing.T) {
	t.Helper()
	select {
	case <-c.created:
	case <-time.After(2 * time.Second):
		t.Fatal("scheduler did not install a timer")
	}
}

// advance moves clock forward to target and, if the active timer's
// fireAt is <= target, delivers one tick.
func (c *fakeClock) advance(target time.Time) {
	c.mu.Lock()
	c.now = target
	t := c.timer
	c.mu.Unlock()
	if t == nil || t.stopped {
		return
	}
	if !t.fireAt.After(target) {
		select {
		case t.c <- target:
		default:
		}
	}
}

// --- tests ---

func TestScheduler_FiresEntry(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	clk := newFakeClock(start)
	s := New(WithClock(clk))

	var ran atomic.Int32
	done := make(chan struct{}, 1)
	_, err := s.Add("tick", "* * * * *", JobFunc(func(ctx context.Context) error {
		ran.Add(1)
		select {
		case done <- struct{}{}:
		default:
		}
		return nil
	}))
	if err != nil {
		t.Fatalf("Add err = %v", err)
	}

	s.Start()
	clk.waitForTimer(t)
	clk.advance(start.Add(1 * time.Minute))

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("job did not fire")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.Stop(ctx); err != nil {
		t.Fatalf("Stop err = %v", err)
	}
	if ran.Load() != 1 {
		t.Errorf("ran = %d, want 1", ran.Load())
	}
}

// An entry whose schedule can never fire (Next is zero) must not hold up
// the rest: the scheduler sleeps until the first entry's Next, so if the
// unfireable one sorted first it would park every other job indefinitely.
func TestScheduler_UnfireableEntryDoesNotBlockOthers(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	clk := newFakeClock(start)
	s := New(WithClock(clk))

	noop := JobFunc(func(context.Context) error { return nil })
	if _, err := s.Add("never", "0 0 31 2 *", noop); err != nil { // Feb 31: never fires.
		t.Fatalf("Add never err = %v", err)
	}
	done := make(chan struct{}, 1)
	if _, err := s.Add("tick", "* * * * *", JobFunc(func(context.Context) error {
		select {
		case done <- struct{}{}:
		default:
		}
		return nil
	})); err != nil {
		t.Fatalf("Add tick err = %v", err)
	}

	s.Start()
	clk.waitForTimer(t)
	clk.advance(start.Add(1 * time.Minute))

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("tick did not fire; the unfireable entry blocked the scheduler")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.Stop(ctx); err != nil {
		t.Fatalf("Stop err = %v", err)
	}
}

// AtStartup fires once, as soon as the scheduler starts, and never again —
// cron's @reboot.
func TestScheduler_AtStartupRunsOnceAtStart(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	clk := newFakeClock(start)
	s := New(WithClock(clk))

	var ran atomic.Int32
	if _, err := s.AddSchedule("boot", AtStartup(), JobFunc(func(context.Context) error {
		ran.Add(1)
		return nil
	})); err != nil {
		t.Fatalf("AddSchedule err = %v", err)
	}

	s.Start()
	clk.waitForTimer(t)
	clk.advance(start) // a zero-delay timer fires without time passing
	deadline := time.Now().Add(2 * time.Second)
	for ran.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	clk.advance(start.Add(24 * time.Hour)) // a day later: must not fire again
	time.Sleep(50 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.Stop(ctx); err != nil {
		t.Fatalf("Stop err = %v", err)
	}
	if got := ran.Load(); got != 1 {
		t.Errorf("startup job ran %d times, want exactly 1", got)
	}
}

func TestScheduler_AddRemove(t *testing.T) {
	t.Parallel()
	clk := newFakeClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	s := New(WithClock(clk))
	id, err := s.Add("a", "@hourly", JobFunc(func(context.Context) error { return nil }))
	if err != nil {
		t.Fatalf("Add err = %v", err)
	}
	if len(s.Entries()) != 1 {
		t.Fatalf("entries len = %d, want 1", len(s.Entries()))
	}
	s.Remove(id)
	if len(s.Entries()) != 0 {
		t.Fatalf("entries len = %d, want 0 after remove", len(s.Entries()))
	}
}

func TestScheduler_RejectsNilJob(t *testing.T) {
	t.Parallel()
	s := New()
	if _, err := s.Add("x", "* * * * *", nil); err == nil {
		t.Error("Add(nil job) err = nil, want error")
	}
}

func TestScheduler_RejectsBadSpec(t *testing.T) {
	t.Parallel()
	s := New()
	if _, err := s.Add("x", "not a cron", JobFunc(func(context.Context) error { return nil })); err == nil {
		t.Error("Add(bad spec) err = nil, want error")
	}
}

func TestScheduler_HookRunsAroundJob(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	clk := newFakeClock(start)
	h := &countingHook{}
	s := New(WithClock(clk), WithHook(h))

	done := make(chan struct{}, 1)
	wantErr := errors.New("boom")
	_, _ = s.Add("x", "* * * * *", JobFunc(func(context.Context) error {
		select {
		case done <- struct{}{}:
		default:
		}
		return wantErr
	}))
	s.Start()
	clk.waitForTimer(t)
	clk.advance(start.Add(time.Minute))
	<-done

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = s.Stop(ctx)

	if h.starts.Load() != 1 {
		t.Errorf("OnStart count = %d, want 1", h.starts.Load())
	}
	if h.dones.Load() != 1 {
		t.Errorf("OnDone count = %d, want 1", h.dones.Load())
	}
	if !errors.Is(h.lastErr, wantErr) {
		t.Errorf("hook err = %v, want %v", h.lastErr, wantErr)
	}
}

type countingHook struct {
	starts, dones atomic.Int32
	mu            sync.Mutex
	lastErr       error
}

func (h *countingHook) OnStart(ctx context.Context, _ Entry) context.Context {
	h.starts.Add(1)
	return ctx
}
func (h *countingHook) OnDone(_ context.Context, _ Entry, err error, _ time.Duration) {
	h.dones.Add(1)
	h.mu.Lock()
	h.lastErr = err
	h.mu.Unlock()
}

func TestChain_RecoverTurnsPanicIntoError(t *testing.T) {
	t.Parallel()
	j := Recover(nil)(JobFunc(func(context.Context) error { panic("nope") }))
	err := j.Run(context.Background())
	if err == nil {
		t.Fatal("wrapped job returned nil error on panic")
	}
}

func TestChain_SkipIfStillRunning(t *testing.T) {
	t.Parallel()
	block := make(chan struct{})
	release := make(chan struct{})
	var ran atomic.Int32

	raw := JobFunc(func(context.Context) error {
		ran.Add(1)
		close(block)
		<-release
		return nil
	})
	wrapped := SkipIfStillRunning(nil)(raw)

	firstDone := make(chan error, 1)
	go func() { firstDone <- wrapped.Run(context.Background()) }()
	<-block

	if err := wrapped.Run(context.Background()); err != nil {
		t.Errorf("skip call err = %v, want nil", err)
	}
	if got := ran.Load(); got != 1 {
		t.Errorf("ran count during overlap = %d, want 1 (skip)", got)
	}

	close(release)
	<-firstDone
}
