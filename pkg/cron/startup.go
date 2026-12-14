package cron

import (
	"sync/atomic"
	"time"
)

// AtStartup returns a Schedule that fires once, as soon as the scheduler
// runs it, and never again — cron's @reboot. Add it before or after Start:
// either way the job runs on the scheduler's next pass, through the same
// Chain and Hook as every other entry.
//
// [Parse] does not accept "@reboot", because it returns a time-based
// [SpecSchedule]; callers that support the keyword map it to AtStartup.
// Each call returns a fresh schedule; do not share one between entries.
func AtStartup() Schedule {
	return &startupSchedule{}
}

// startupSchedule answers its first Next with the instant it was asked
// about, which the scheduler treats as due now, and every later Next with
// the zero time, which parks the entry for good.
type startupSchedule struct {
	asked atomic.Bool
}

func (s *startupSchedule) Next(t time.Time) time.Time {
	if s.asked.CompareAndSwap(false, true) {
		return t
	}
	return time.Time{}
}
