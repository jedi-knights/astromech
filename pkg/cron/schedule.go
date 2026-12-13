package cron

import "time"

// Schedule computes the next fire time after a given instant. Zero
// return means "never fire again" — the scheduler will drop the
// entry on the next tick.
type Schedule interface {
	Next(t time.Time) time.Time
}

// SpecSchedule matches a cron spec by bit set per field. A set bit at
// position N in [Minute] means "minute N is allowed"; same shape for
// every other field. The [starBit] top bit flags a field as
// unrestricted (originally "*"), which [SpecSchedule.Next] needs to
// implement Vixie's DoM/DoW OR semantic.
//
// Zero value is not usable — construct via [Parse].
type SpecSchedule struct {
	Second   uint64
	Minute   uint64
	Hour     uint64
	Dom      uint64
	Month    uint64
	Dow      uint64
	Location *time.Location
}

// starBit marks a field as "*" so [SpecSchedule.Next] can distinguish
// "every value" from "exactly value 63." Bit 63 is above every real
// field range (max is minute, 0-59).
const starBit = 1 << 63

// Next returns the next activation at or after t, in the schedule's
// location. Returns a zero time if no match is found within five
// years — the only realistic cause is a schedule like "Feb 30" that
// can never match.
//
// Vixie quirk: when BOTH Dom and Dow are restricted (neither has the
// starBit), the entry fires when EITHER matches. When one is
// unrestricted the other alone decides, which falls out of the same
// predicate without a special case.
func (s *SpecSchedule) Next(t time.Time) time.Time {
	loc := s.Location
	if loc == nil {
		loc = time.UTC
	}

	from := t.In(loc)

	// Start at the first candidate strictly after from: the next whole
	// minute for the five-field (minute-grained) form, else the next
	// whole second. Derive it from from directly — rounding to the
	// second first and then to the minute skips a boundary when from
	// is within a second of it (23:59:59 would yield 00:01).
	if s.Second == 0 {
		t = from.Truncate(time.Minute).Add(time.Minute)
	} else {
		t = from.Truncate(time.Second).Add(time.Second)
	}
	if !t.After(from) {
		panic("cron: Next start candidate must be strictly after input")
	}

	// Cap at five years to guarantee termination on impossible
	// schedules (e.g. "0 0 31 2 *"). Chosen generous enough that any
	// real schedule finds its next fire well under the limit.
	deadline := t.AddDate(5, 0, 0)

	for {
		if t.After(deadline) {
			return time.Time{}
		}

		// Month — advance a day at a time until the month bit matches.
		for 1<<uint(t.Month())&s.Month == 0 {
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, loc)
			if t.After(deadline) {
				return time.Time{}
			}
		}

		// Day — Vixie OR semantic.
		if !s.dayMatches(t) {
			t = t.AddDate(0, 0, 1)
			t = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
			continue
		}

		if 1<<uint(t.Hour())&s.Hour == 0 {
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, loc)
			continue
		}

		if 1<<uint(t.Minute())&s.Minute == 0 {
			t = t.Add(time.Minute).Truncate(time.Minute)
			continue
		}

		if s.Second != 0 && 1<<uint(t.Second())&s.Second == 0 {
			t = t.Add(time.Second).Truncate(time.Second)
			continue
		}

		return t
	}
}

// dayMatches encodes the Vixie DoM/DoW rule. See package doc.
func (s *SpecSchedule) dayMatches(t time.Time) bool {
	domMatch := 1<<uint(t.Day())&s.Dom > 0
	dowMatch := 1<<uint(t.Weekday())&s.Dow > 0
	if s.Dom&starBit > 0 || s.Dow&starBit > 0 {
		return domMatch && dowMatch
	}
	return domMatch || dowMatch
}
