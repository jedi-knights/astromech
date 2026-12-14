package cron

import (
	"fmt"
	"testing"
	"time"
)

// Benchmarks for the scheduler's per-wake work. They live in package cron
// because they measure internal steps (sortByNext, Next) in isolation.

var benchSink time.Time

func BenchmarkNext(b *testing.B) {
	from := time.Date(2026, 3, 2, 10, 17, 30, 0, time.UTC)
	specs := []string{
		"* * * * *",     // every minute: first candidate matches
		"*/15 * * * *",  // minute step
		"0 9 * * 1-5",   // weekday mornings: hour and day skipping
		"30 4 1,15 * 5", // Vixie DoM/DoW OR
		"0 0 1 1 *",     // yearly: month skipping
		"0 0 29 2 *",    // leap day: ~2 years out
		"0 0 31 2 *",    // impossible: runs to the 5-year cap
	}
	for _, spec := range specs {
		s, err := Parse(spec)
		if err != nil {
			b.Fatalf("Parse(%q): %v", spec, err)
		}
		b.Run(spec, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				benchSink = s.Next(from)
			}
		})
	}
}

func BenchmarkSortByNext(b *testing.B) {
	base := time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)
	for _, n := range []int{10, 100, 1000, 10000} {
		b.Run(fmt.Sprintf("entries=%d", n), func(b *testing.B) {
			s := New()
			for i := range n {
				// Distinct, unsorted fire times, as after a wake that
				// advanced a subset of entries.
				off := time.Duration((i*7919)%n) * time.Second
				s.entries = append(s.entries, &Entry{ID: EntryID(i), Next: base.Add(off)})
			}
			b.ReportAllocs()
			for b.Loop() {
				// Re-dirty one entry per wake, as fireDue does for the job that ran.
				s.entries[0].Next = s.entries[0].Next.Add(time.Duration(n) * time.Second)
				s.sortByNext()
			}
		})
	}
}
