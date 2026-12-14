package cron

import (
	"strings"
	"testing"
	"time"
)

func mustParse(t *testing.T, spec string) *SpecSchedule {
	t.Helper()
	s, err := Parse(spec)
	if err != nil {
		t.Fatalf("Parse(%q) err = %v", spec, err)
	}
	return s
}

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	ts, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatalf("time.Parse(%q) err = %v", s, err)
	}
	return ts
}

func TestNext_Basic(t *testing.T) {
	t.Parallel()
	cases := []struct {
		spec string
		from string
		want string
	}{
		{"0 0 * * *", "2026-01-01T12:00:00Z", "2026-01-02T00:00:00Z"},
		{"*/15 * * * *", "2026-01-01T00:07:00Z", "2026-01-01T00:15:00Z"},
		{"*/15 * * * *", "2026-01-01T00:00:00Z", "2026-01-01T00:15:00Z"},
		{"0 9 * * *", "2026-01-01T09:00:00Z", "2026-01-02T09:00:00Z"},
		{"0 9 * * 1", "2026-01-01T00:00:00Z", "2026-01-05T09:00:00Z"}, // Monday
		{"@hourly", "2026-01-01T12:30:00Z", "2026-01-01T13:00:00Z"},
		{"@daily", "2026-01-01T12:00:00Z", "2026-01-02T00:00:00Z"},
		// Within a second of a minute boundary — the boundary itself is
		// the next fire, not the minute after it.
		{"* * * * *", "2026-01-01T23:59:59Z", "2026-01-02T00:00:00Z"},
		{"* * * * *", "2026-01-01T23:59:59.5Z", "2026-01-02T00:00:00Z"},
		{"@daily", "2026-01-01T23:59:59Z", "2026-01-02T00:00:00Z"},
		{"* * * * *", "2026-01-01T00:00:00.5Z", "2026-01-01T00:01:00Z"},
	}
	for _, tc := range cases {
		s := mustParse(t, tc.spec)
		from := mustTime(t, tc.from)
		want := mustTime(t, tc.want)
		got := s.Next(from)
		if !got.Equal(want) {
			t.Errorf("Next(%q, %s) = %s, want %s", tc.spec, tc.from, got, want)
		}
	}
}

// Vixie DoM-and-DoW OR semantic. The spec "30 4 1,15 * 5" must fire
// on the 1st of each month, the 15th of each month, AND every Friday
// at 04:30.
func TestNext_VixieDomDowOr(t *testing.T) {
	t.Parallel()
	s := mustParse(t, "30 4 1,15 * 5")
	// 2026-01-01 is a Thursday — 1st-of-month triggers.
	// 2026-01-02 is a Friday — Fri triggers at 04:30.
	// 2026-01-15 is a Thursday — 15th triggers.
	// 2026-01-09 is a Friday — Fri triggers at 04:30.
	cases := []struct {
		from, want string
	}{
		{"2026-01-01T00:00:00Z", "2026-01-01T04:30:00Z"}, // 1st
		{"2026-01-01T04:31:00Z", "2026-01-02T04:30:00Z"}, // next Friday
		{"2026-01-02T04:31:00Z", "2026-01-09T04:30:00Z"}, // next Friday
		{"2026-01-09T04:31:00Z", "2026-01-15T04:30:00Z"}, // 15th
	}
	for _, tc := range cases {
		got := s.Next(mustTime(t, tc.from))
		want := mustTime(t, tc.want)
		if !got.Equal(want) {
			t.Errorf("Next(from=%s) = %s, want %s", tc.from, got, want)
		}
	}
}

// When only one of DoM/DoW is restricted, the other is effectively
// "any" — that's just AND logic with a star field, which should fall
// out of the same predicate.
func TestNext_DomOnly(t *testing.T) {
	t.Parallel()
	s := mustParse(t, "0 0 15 * *")
	got := s.Next(mustTime(t, "2026-01-01T00:00:00Z"))
	want := mustTime(t, "2026-01-15T00:00:00Z")
	if !got.Equal(want) {
		t.Errorf("Next = %s, want %s", got, want)
	}
}

func TestNext_DowOnly(t *testing.T) {
	t.Parallel()
	s := mustParse(t, "0 0 * * 1") // every Monday
	// 2026-01-05 is the first Monday of 2026.
	got := s.Next(mustTime(t, "2026-01-01T00:00:00Z"))
	want := mustTime(t, "2026-01-05T00:00:00Z")
	if !got.Equal(want) {
		t.Errorf("Next = %s, want %s", got, want)
	}
}

// Impossible schedule — Feb 30 — must return the zero time within the
// five-year cap rather than looping forever.
func TestNext_ImpossibleReturnsZero(t *testing.T) {
	t.Parallel()
	s := mustParse(t, "0 0 * *  *") // valid, placeholder
	// Directly construct an impossible schedule: Feb-only, day-30-only.
	s.Month = 1 << 2       // Feb
	s.Dom = 1 << 30        // 30th
	s.Dow = starBit | 0x7F // all weekdays — star bit set so OR→AND
	got := s.Next(mustTime(t, "2026-01-01T00:00:00Z"))
	if !got.IsZero() {
		t.Errorf("Next = %s, want zero time for impossible schedule", got)
	}
}

func TestNext_HonoursLocation(t *testing.T) {
	t.Parallel()
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skipf("tz data not available: %v", err)
	}
	s := mustParse(t, "0 9 * * *")
	s.Location = ny
	// 2026-07-01 12:00 UTC = 08:00 ET. Next 09:00 ET fire is
	// 2026-07-01 13:00 UTC.
	from := mustTime(t, "2026-07-01T12:00:00Z")
	want := mustTime(t, "2026-07-01T13:00:00Z")
	got := s.Next(from)
	if !got.Equal(want) {
		t.Errorf("Next = %s, want %s", got, want)
	}
}

// DST transitions follow Vixie cron. A job whose minute or hour field starts
// with "*" is an interval job and follows real elapsed time: wall times in a
// spring-forward gap don't happen, and wall times in a fall-back repeat happen
// twice. Any other job is fixed-time: a time inside the gap runs once, right
// after the jump; a time inside the repeat runs once, on its first occurrence.
// Expected instants are UTC so they can't be misread.
func TestNext_DSTTransitions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		zone string
		spec string
		from string
		want []string // successive Next results
	}{
		// America/New_York 2026: Mar 8 02:00 EST -> 03:00 EDT; Nov 1 02:00 EDT -> 01:00 EST.
		{"spring fixed time in gap runs at the jump", "America/New_York", "30 2 * * *",
			"2026-03-07T17:00:00Z", []string{"2026-03-08T07:00:00Z", "2026-03-09T06:30:00Z"}},
		{"spring two gap times run once", "America/New_York", "0,30 2 * * *",
			"2026-03-07T17:00:00Z", []string{"2026-03-08T07:00:00Z", "2026-03-09T06:00:00Z"}},
		{"spring gap time and jump time run once", "America/New_York", "0 2,3 * * *",
			"2026-03-07T17:00:00Z", []string{"2026-03-08T07:00:00Z", "2026-03-09T06:00:00Z"}},
		{"spring fixed time after gap", "America/New_York", "30 3 * * *",
			"2026-03-07T17:00:00Z", []string{"2026-03-08T07:30:00Z", "2026-03-09T07:30:00Z"}},
		{"spring interval skips gap", "America/New_York", "*/15 * * * *",
			"2026-03-08T06:40:00Z", []string{"2026-03-08T06:45:00Z", "2026-03-08T07:00:00Z", "2026-03-08T07:15:00Z"}},
		{"spring hourly skips gap", "America/New_York", "0 * * * *",
			"2026-03-08T05:30:00Z", []string{"2026-03-08T06:00:00Z", "2026-03-08T07:00:00Z", "2026-03-08T08:00:00Z"}},
		{"spring interval inside gap hour does not run", "America/New_York", "*/30 2 * * *",
			"2026-03-07T17:00:00Z", []string{"2026-03-09T06:00:00Z", "2026-03-09T06:30:00Z"}},
		{"fall fixed time in repeat runs once", "America/New_York", "30 1 * * *",
			"2026-10-31T16:00:00Z", []string{"2026-11-01T05:30:00Z", "2026-11-02T06:30:00Z"}},
		{"fall fixed time after repeat", "America/New_York", "0 2 * * *",
			"2026-10-31T16:00:00Z", []string{"2026-11-01T07:00:00Z", "2026-11-02T07:00:00Z"}},
		{"fall hourly runs both repeats", "America/New_York", "0 * * * *",
			"2026-11-01T04:30:00Z", []string{"2026-11-01T05:00:00Z", "2026-11-01T06:00:00Z", "2026-11-01T07:00:00Z"}},
		{"fall interval runs both repeats", "America/New_York", "*/15 * * * *",
			"2026-11-01T05:40:00Z", []string{"2026-11-01T05:45:00Z", "2026-11-01T06:00:00Z", "2026-11-01T06:15:00Z"}},
		// Australia/Lord_Howe 2026: Oct 4 02:00 +10:30 -> 02:30 +11:00, a 30-minute gap.
		{"half-hour gap fixed time runs at the jump", "Australia/Lord_Howe", "15 2 * * *",
			"2026-10-03T01:30:00Z", []string{"2026-10-03T15:30:00Z", "2026-10-04T15:15:00Z"}},
		// Asia/Kolkata: +05:30, no DST. Hour stepping must keep the :30 offset.
		{"half-hour offset zone without DST", "Asia/Kolkata", "30 2 * * *",
			"2026-03-01T00:00:00Z", []string{"2026-03-01T21:00:00Z", "2026-03-02T21:00:00Z"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			loc, err := time.LoadLocation(tc.zone)
			if err != nil {
				t.Skipf("tz data not available: %v", err)
			}
			s := mustParse(t, tc.spec)
			s.Location = loc
			from := mustTime(t, tc.from)

			// Act
			var got []string
			for range tc.want {
				from = nextWithin(t, s, from)
				got = append(got, from.UTC().Format(time.RFC3339))
			}

			// Assert
			if strings.Join(got, " ") != strings.Join(tc.want, " ") {
				t.Errorf("Next(%q in %s from %s) = %v, want %v", tc.spec, tc.zone, tc.from, got, tc.want)
			}
		})
	}
}

// nextWithin calls Next with a time limit, so a schedule that loops forever
// fails the test instead of hanging the run.
func nextWithin(t *testing.T, s *SpecSchedule, from time.Time) time.Time {
	t.Helper()
	res := make(chan time.Time, 1)
	go func() { res <- s.Next(from) }()
	select {
	case got := <-res:
		return got
	case <-time.After(2 * time.Second):
		t.Fatalf("Next(%s) did not return within 2s", from.UTC().Format(time.RFC3339))
		return time.Time{}
	}
}

// Every schedule must make progress in every zone, including zones whose
// clocks change at midnight (Santiago, Havana) or by 30 minutes (Lord Howe):
// Next returns a strictly later time each call, and a two-year sweep
// finishes quickly.
func TestNext_TerminatesAndAdvancesAcrossZones(t *testing.T) {
	t.Parallel()
	zones := []string{"America/New_York", "Europe/London", "America/Santiago",
		"America/Havana", "Australia/Lord_Howe", "Asia/Kolkata"}
	specs := []string{"0 0 * * *", "30 0 * * *", "30 2 * * *", "0 * * * *",
		"*/20 0-3 * * *", "0 0 1 * *", "15 1,2 * * 0"}
	// maxSteps caps each sweep: the densest spec ("0 * * * *") fires 24 times
	// a day, ~17,500 times in two years.
	const maxSteps = 20_000
	for _, zone := range zones {
		loc, err := time.LoadLocation(zone)
		if err != nil {
			t.Skipf("tz data not available: %v", err)
		}
		for _, spec := range specs {
			t.Run(zone+" "+spec, func(t *testing.T) {
				t.Parallel()
				s := mustParse(t, spec)
				s.Location = loc
				from := time.Date(2026, 1, 1, 0, 0, 0, 0, loc)
				end := from.AddDate(2, 0, 0)
				done := make(chan string, 1)
				go func() {
					prev := from
					for range maxSteps {
						next := s.Next(prev)
						if !next.After(prev) {
							done <- "Next(" + prev.Format(time.RFC3339) + ") = " + next.Format(time.RFC3339) + ", not later"
							return
						}
						if next.After(end) {
							done <- ""
							return
						}
						prev = next
					}
					done <- "sweep did not reach two years within maxSteps"
				}()
				select {
				case msg := <-done:
					if msg != "" {
						t.Error(msg)
					}
				case <-time.After(10 * time.Second):
					t.Fatal("two-year sweep did not finish within 10s")
				}
			})
		}
	}
}
