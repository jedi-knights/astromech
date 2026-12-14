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

	// interval is Vixie's "wildcard job": the minute or hour field starts
	// with "*" (e.g. "*/15 * * * *", "0 * * * *"). Interval jobs follow real
	// elapsed time across DST changes; all others are fixed-time jobs. Set
	// by [Parse]; a hand-built SpecSchedule is treated as fixed-time.
	interval bool
}

// starBit marks a field as "*" so [SpecSchedule.Next] can distinguish
// "every value" from "exactly value 63." Bit 63 is above every real
// field range (max is minute, 0-59).
const starBit = 1 << 63

// Next returns the next activation strictly after t, in the schedule's
// location. Returns a zero time if no match is found within five
// years — the only realistic cause is a schedule like "Feb 30" that
// can never match.
//
// Vixie quirk: when BOTH Dom and Dow are restricted (neither has the
// starBit), the entry fires when EITHER matches. When one is
// unrestricted the other alone decides, which falls out of the same
// predicate without a special case.
//
// DST follows Vixie cron. Interval jobs (see [SpecSchedule.interval])
// follow real elapsed time: wall times in a spring-forward gap do not
// happen, and wall times in a fall-back repeat happen twice. Fixed-time
// jobs run a time that falls in the gap once, at the instant of the
// jump, and a time in the repeat once, on its first occurrence.
func (s *SpecSchedule) Next(t time.Time) time.Time {
	loc := s.Location
	if loc == nil {
		loc = time.UTC
	}
	from := t.In(loc)

	next := s.nextMatch(from, loc)
	if !s.interval {
		next = s.adjustFixedForDST(from, next, loc)
	}
	if !next.IsZero() && !next.After(from) {
		panic("cron: Next must return a time strictly after its input")
	}
	return next
}

// nextMatch is the real-time search: the first instant strictly after
// from whose wall clock in loc matches every field. Every step moves t
// strictly forward, so the five-year deadline always terminates it.
func (s *SpecSchedule) nextMatch(from time.Time, loc *time.Location) time.Time {
	var t time.Time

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

		// Month — jump to the first of the next month until the month bit matches.
		for 1<<uint(t.Month())&s.Month == 0 {
			t = forward(t, time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, loc))
			if t.After(deadline) {
				return time.Time{}
			}
		}

		// Day — Vixie OR semantic.
		if !s.dayMatches(t) {
			next := t.AddDate(0, 0, 1)
			t = forward(t, time.Date(next.Year(), next.Month(), next.Day(), 0, 0, 0, 0, loc))
			continue
		}

		// Hour — step to the next hour boundary in absolute time. Building
		// it with time.Date(..., hour+1, ...) loops forever on a
		// spring-forward day: Go maps the skipped 02:00 back to 01:00.
		if 1<<uint(t.Hour())&s.Hour == 0 {
			toNextHour := time.Duration(60-t.Minute())*time.Minute -
				time.Duration(t.Second())*time.Second - time.Duration(t.Nanosecond())
			t = forward(t, t.Add(toNextHour))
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

// forward returns next if it is strictly after prev, else prev plus one
// minute. time.Date can map a wall time that a DST change skips to an
// earlier instant; this guarantees every search step makes progress.
func forward(prev, next time.Time) time.Time {
	if next.After(prev) {
		return next
	}
	return prev.Truncate(time.Minute).Add(time.Minute)
}

// maxZoneTransitions caps how many DST transitions adjustFixedForDST scans:
// the search window is at most five years, and zones change at most twice a
// year, so 16 leaves ample margin.
const maxZoneTransitions = 16

// maxRepeatSkips caps how many fall-back repeats a fixed-time job may skip
// in one call: one per minute of a repeated wall-clock span, and no zone
// repeats more than a day.
const maxRepeatSkips = 24 * 60

// adjustFixedForDST applies Vixie's fixed-time DST rules to next, the
// real-time match after from: a wall time skipped by a spring-forward
// change runs at the instant of the change, and the second occurrence of
// a repeated wall time is skipped.
func (s *SpecSchedule) adjustFixedForDST(from, next time.Time, loc *time.Location) time.Time {
	for range maxRepeatSkips {
		until := next
		if until.IsZero() {
			until = from.AddDate(5, 0, 0)
		}
		if jump, ok := s.skippedMatch(from, until); ok {
			return jump.In(loc)
		}
		if next.IsZero() || !isRepeatedWallTime(next) {
			return next
		}
		from = next
		next = s.nextMatch(from, loc)
	}
	return next
}

// skippedMatch reports the first spring-forward change in (from, until]
// whose skipped wall-clock span contains a time this schedule matches, and
// returns the instant of that change.
func (s *SpecSchedule) skippedMatch(from, until time.Time) (time.Time, bool) {
	cur := from
	for range maxZoneTransitions {
		_, change := cur.ZoneBounds()
		if change.IsZero() || change.After(until) {
			return time.Time{}, false
		}
		_, before := change.Add(-time.Nanosecond).Zone()
		_, after := change.Zone()
		if gap := after - before; gap > 0 {
			// wallBefore holds, in UTC fields, the wall clock just before
			// the jump (e.g. 02:00); the gap is the next `gap` seconds of it.
			wallBefore := change.UTC().Add(time.Duration(before) * time.Second)
			for m := 0; m < gap/60; m++ {
				if s.wallMatches(wallBefore.Add(time.Duration(m) * time.Minute)) {
					return change, true
				}
			}
		}
		cur = change
	}
	return time.Time{}, false
}

// isRepeatedWallTime reports whether t is the second occurrence of its wall
// clock time: it falls within the first `overlap` of a zone that began when
// a fall-back change set clocks back by `overlap`.
func isRepeatedWallTime(t time.Time) bool {
	start, _ := t.ZoneBounds()
	if start.IsZero() {
		return false
	}
	_, before := start.Add(-time.Nanosecond).Zone()
	_, after := start.Zone()
	overlap := before - after
	return overlap > 0 && t.Before(start.Add(time.Duration(overlap)*time.Second))
}

// wallMatches reports whether a wall-clock time, carried in w's fields,
// matches every field of the schedule.
func (s *SpecSchedule) wallMatches(w time.Time) bool {
	if 1<<uint(w.Month())&s.Month == 0 || !s.dayMatches(w) ||
		1<<uint(w.Hour())&s.Hour == 0 || 1<<uint(w.Minute())&s.Minute == 0 {
		return false
	}
	return s.Second == 0 || 1<<uint(w.Second())&s.Second != 0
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
