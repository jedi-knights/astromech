package cron

import (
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
