package cron

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// Clock is the time surface the Scheduler uses. In production it's
// always [RealClock]; tests substitute a fake to drive time forward
// deterministically without sleeping.
type Clock interface {
	Now() time.Time
	NewTimer(d time.Duration) Timer
}

// Timer is a narrow abstraction over *time.Timer so a fake clock can
// implement it. Mirrors the one-shot timer contract (Stop + C).
type Timer interface {
	C() <-chan time.Time
	Stop() bool
}

// RealClock is the [Clock] used outside tests.
type RealClock struct{}

func (RealClock) Now() time.Time { return time.Now() }
func (RealClock) NewTimer(d time.Duration) Timer {
	return realTimer{t: time.NewTimer(d)}
}

type realTimer struct{ t *time.Timer }

func (r realTimer) C() <-chan time.Time { return r.t.C }
func (r realTimer) Stop() bool          { return r.t.Stop() }

// Hook is a callback the Scheduler invokes around every job run. Used
// to wire observability (spans, metrics) without coupling the
// scheduler to any OTEL types. Error from the job, if any, is passed
// to OnDone.
type Hook interface {
	OnStart(ctx context.Context, entry Entry) context.Context
	OnDone(ctx context.Context, entry Entry, err error, elapsed time.Duration)
}

// noopHook is the default when no [Option] supplies a hook.
type noopHook struct{}

func (noopHook) OnStart(ctx context.Context, _ Entry) context.Context { return ctx }
func (noopHook) OnDone(context.Context, Entry, error, time.Duration)  {}

// Option configures a [Scheduler] at construction.
type Option func(*Scheduler)

// WithLocation sets the default timezone for parsed schedules when
// their own Location is nil. Entries added with an already-located
// Schedule keep theirs.
func WithLocation(loc *time.Location) Option {
	return func(s *Scheduler) { s.location = loc }
}

// WithLogger supplies a structured logger. The Scheduler logs
// lifecycle events (start/stop, entry add/remove, slow runs) and
// panics via the Chain's Recover wrapper. Pass nil to silence.
func WithLogger(log *slog.Logger) Option {
	return func(s *Scheduler) { s.log = log }
}

// WithChain attaches JobWrappers applied to every entry's Job on
// Add. The Scheduler's default chain is empty — bring your own
// Recover.
func WithChain(c Chain) Option {
	return func(s *Scheduler) { s.chain = c }
}

// WithClock substitutes a non-real [Clock]. Reserved for tests.
func WithClock(c Clock) Option {
	return func(s *Scheduler) { s.clock = c }
}

// WithHook registers a hook invoked around every job run. Use this
// to wire OTEL spans/metrics without pulling OTEL into pkg/cron.
func WithHook(h Hook) Option {
	return func(s *Scheduler) { s.hook = h }
}

// Scheduler runs [Job]s on [Schedule]s. All state mutation (add,
// remove, snapshot) is funnelled through a control channel so the
// main loop owns the entry slice without a lock on the hot path.
type Scheduler struct {
	entries  []*Entry
	chain    Chain
	hook     Hook
	log      *slog.Logger
	location *time.Location
	clock    Clock

	nextID atomic.Int64
	addCh  chan *Entry
	rmCh   chan EntryID
	snapCh chan chan []Entry

	running atomic.Bool

	stopCh   chan struct{}
	stopOnce sync.Once
	runWG    sync.WaitGroup // tracks in-flight job goroutines
}

// New constructs a Scheduler. Call [Scheduler.Start] to begin the
// loop; [Scheduler.Stop] to halt and wait for in-flight jobs.
func New(opts ...Option) *Scheduler {
	s := &Scheduler{
		hook:     noopHook{},
		clock:    RealClock{},
		location: time.UTC,
		addCh:    make(chan *Entry),
		rmCh:     make(chan EntryID),
		snapCh:   make(chan chan []Entry),
		stopCh:   make(chan struct{}),
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// Add registers a Job under the given cron spec. Returns an EntryID
// for later Remove, and any parse error. Safe to call before or
// after Start; while running, the new entry is picked up by the
// main loop on its next wakeup.
func (s *Scheduler) Add(name, spec string, j Job) (EntryID, error) {
	if j == nil {
		return 0, errors.New("cron: nil job")
	}
	sched, err := Parse(spec)
	if err != nil {
		return 0, err
	}
	if sched.Location == nil || sched.Location == time.UTC {
		if s.location != nil {
			sched.Location = s.location
		}
	}
	return s.AddSchedule(name, sched, j)
}

// AddSchedule is the non-string form of Add — useful when a caller
// wants a custom [Schedule] implementation (e.g., "once at T").
func (s *Scheduler) AddSchedule(name string, sched Schedule, j Job) (EntryID, error) {
	if j == nil {
		return 0, errors.New("cron: nil job")
	}
	if sched == nil {
		return 0, errors.New("cron: nil schedule")
	}
	id := EntryID(s.nextID.Add(1))
	e := &Entry{
		ID:         id,
		Name:       name,
		Schedule:   sched,
		Job:        j,
		WrappedJob: s.chain.Then(j),
	}
	if s.running.Load() {
		s.addCh <- e
	} else {
		e.Next = sched.Next(s.clock.Now())
		s.entries = append(s.entries, e)
	}
	return id, nil
}

// Remove drops the entry with the given ID. No-op if the ID is
// unknown. Safe to call before or after Start.
func (s *Scheduler) Remove(id EntryID) {
	if s.running.Load() {
		s.rmCh <- id
		return
	}
	s.entries = removeEntry(s.entries, id)
}

// Entries returns a snapshot copy of the current entry set. The
// slice is safe to retain; the pointers inside are not — treat each
// returned Entry as read-only.
func (s *Scheduler) Entries() []Entry {
	if !s.running.Load() {
		return snapshot(s.entries)
	}
	reply := make(chan []Entry, 1)
	s.snapCh <- reply
	return <-reply
}

// Entry looks up one entry by ID. Returns a zero Entry (Valid()
// false) when unknown.
func (s *Scheduler) Entry(id EntryID) Entry {
	for _, e := range s.Entries() {
		if e.ID == id {
			return e
		}
	}
	return Entry{}
}

// Start begins the scheduler loop in a new goroutine. Returns
// immediately. Double-Start is a no-op.
func (s *Scheduler) Start() {
	if !s.running.CompareAndSwap(false, true) {
		return
	}
	s.recomputeNext(s.clock.Now())
	go s.run()
}

// Stop halts the scheduler, waits for in-flight jobs to finish, and
// returns. Idempotent. After Stop the Scheduler cannot be restarted —
// construct a new one if needed.
func (s *Scheduler) Stop(ctx context.Context) error {
	s.stopOnce.Do(func() {
		close(s.stopCh)
	})
	done := make(chan struct{})
	go func() {
		s.runWG.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// run is the main loop. Single central timer; wakes on earliest
// entry's Next or on a control message. Fires every entry whose
// Next has passed (several at once is possible after a backlog or a
// sleep).
func (s *Scheduler) run() {
	for {
		s.sortByNext()
		var timer Timer
		if len(s.entries) == 0 || s.entries[0].Next.IsZero() {
			// No entries or all unfireable — park for a long time
			// (100 years is fine; control channels will wake us).
			timer = s.clock.NewTimer(100 * 365 * 24 * time.Hour)
		} else {
			delay := s.entries[0].Next.Sub(s.clock.Now())
			if delay < 0 {
				delay = 0
			}
			timer = s.clock.NewTimer(delay)
		}

		select {
		case now := <-timer.C():
			s.fireDue(now)

		case e := <-s.addCh:
			timer.Stop()
			e.Next = e.Schedule.Next(s.clock.Now())
			s.entries = append(s.entries, e)
			if s.log != nil {
				s.log.Info("cron: entry added",
					"id", e.ID, "name", e.Name, "next", e.Next)
			}

		case id := <-s.rmCh:
			timer.Stop()
			s.entries = removeEntry(s.entries, id)
			if s.log != nil {
				s.log.Info("cron: entry removed", "id", id)
			}

		case reply := <-s.snapCh:
			timer.Stop()
			reply <- snapshot(s.entries)

		case <-s.stopCh:
			timer.Stop()
			return
		}
	}
}

// fireDue runs every entry whose Next time is at or before now. Each
// job runs in its own goroutine so a slow job does not block the
// scheduler. The waitgroup lets Stop block until every launched
// goroutine returns.
func (s *Scheduler) fireDue(now time.Time) {
	for _, e := range s.entries {
		if e.Next.IsZero() || e.Next.After(now) {
			continue
		}
		e.Prev = e.Next
		e.Next = e.Schedule.Next(now)
		s.runWG.Add(1)
		entry := *e
		go s.runEntry(entry)
	}
}

// runEntry wraps a single fire with Hook.OnStart / OnDone so
// observability is uniform across every job.
func (s *Scheduler) runEntry(e Entry) {
	defer s.runWG.Done()
	ctx := context.Background()
	ctx = s.hook.OnStart(ctx, e)
	start := s.clock.Now()
	err := e.WrappedJob.Run(ctx)
	elapsed := s.clock.Now().Sub(start)
	s.hook.OnDone(ctx, e, err, elapsed)
	if err != nil && s.log != nil {
		s.log.Error("cron: job failed",
			"id", e.ID, "name", e.Name,
			"elapsed_ms", elapsed.Milliseconds(),
			"err", err)
	}
}

// sortByNext orders entries by Next, earliest first, with unfireable
// (zero Next) entries last. slices.SortFunc rather than sort.Slice: no
// reflection-based swapper, so no per-wake allocation.
func (s *Scheduler) sortByNext() {
	slices.SortFunc(s.entries, func(a, b *Entry) int {
		switch az, bz := a.Next.IsZero(), b.Next.IsZero(); {
		case az && bz:
			return 0
		case az:
			return 1
		case bz:
			return -1
		}
		return a.Next.Compare(b.Next)
	})
}

// recomputeNext fills in Next for every entry; called once at Start
// so pre-Start Add()s get populated before the first sort.
func (s *Scheduler) recomputeNext(now time.Time) {
	for _, e := range s.entries {
		if e.Next.IsZero() {
			e.Next = e.Schedule.Next(now)
		}
	}
}

func removeEntry(es []*Entry, id EntryID) []*Entry {
	for i, e := range es {
		if e.ID == id {
			return append(es[:i], es[i+1:]...)
		}
	}
	return es
}

func snapshot(es []*Entry) []Entry {
	out := make([]Entry, len(es))
	for i, e := range es {
		out[i] = *e
	}
	return out
}
