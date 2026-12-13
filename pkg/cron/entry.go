package cron

import "time"

// EntryID is a scheduler-unique handle returned by [Scheduler.Add]
// and consumed by [Scheduler.Remove] and [Scheduler.Entry]. Values
// monotonically increase within a Scheduler; do not depend on any
// property beyond uniqueness within one instance.
type EntryID int64

// Entry is a snapshot of a scheduled job. Returned by value from
// [Scheduler.Entries] so callers cannot mutate scheduler state
// through the slice.
type Entry struct {
	ID         EntryID
	Name       string
	Schedule   Schedule
	Next       time.Time
	Prev       time.Time
	Job        Job
	WrappedJob Job
}

// Valid reports whether the entry is populated (useful after a
// missing-ID lookup — [Scheduler.Entry] returns the zero value).
func (e Entry) Valid() bool { return e.ID != 0 }
