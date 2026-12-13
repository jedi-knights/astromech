package cron

import (
	"errors"
	"testing"
	"time"
)

func TestParse_Keywords(t *testing.T) {
	t.Parallel()
	cases := []struct {
		spec     string
		wantSpec string
	}{
		{"@hourly", "0 * * * *"},
		{"@daily", "0 0 * * *"},
		{"@midnight", "0 0 * * *"},
		{"@weekly", "0 0 * * 0"},
		{"@monthly", "0 0 1 * *"},
		{"@yearly", "0 0 1 1 *"},
		{"@annually", "0 0 1 1 *"},
		{"@HOURLY", "0 * * * *"}, // case-insensitive
	}
	for _, tc := range cases {
		got, err := Parse(tc.spec)
		if err != nil {
			t.Fatalf("Parse(%q) err = %v", tc.spec, err)
		}
		want, err := Parse(tc.wantSpec)
		if err != nil {
			t.Fatalf("Parse(%q) err = %v", tc.wantSpec, err)
		}
		if *got != *want {
			t.Errorf("Parse(%q) = %+v, want %+v", tc.spec, got, want)
		}
	}
}

func TestParse_Reboot(t *testing.T) {
	t.Parallel()
	_, err := Parse("@reboot")
	if err == nil {
		t.Fatal("Parse(@reboot) err = nil, want explicit rejection")
	}
}

func TestParse_EmptySpec(t *testing.T) {
	t.Parallel()
	_, err := Parse("   ")
	if !errors.Is(err, ErrEmptySpec) {
		t.Errorf("Parse(blank) err = %v, want ErrEmptySpec", err)
	}
}

func TestParse_Shapes(t *testing.T) {
	t.Parallel()
	cases := []string{
		"* * * * *",
		"0 0 * * *",
		"*/15 * * * *",
		"0-59/5 * * * *",
		"0 0 1,15 * *",
		"0 9-17 * * 1-5",
		"30 4 1,15 * 5",
		"0 0 * JAN MON",
		"0 0 * * SUN",
		"0 0 * * 7", // 7 collapses to 0
	}
	for _, spec := range cases {
		if _, err := Parse(spec); err != nil {
			t.Errorf("Parse(%q) err = %v", spec, err)
		}
	}
}

func TestParse_Invalid(t *testing.T) {
	t.Parallel()
	cases := []string{
		"",
		"* * * *",     // 4 fields
		"* * * * * *", // 6 fields
		"60 * * * *",  // minute out of range
		"* 24 * * *",  // hour out of range
		"* * 0 * *",   // dom too low
		"* * * 13 *",  // month out of range
		"* * * * 8",   // dow too high (after 7->0 collapse, 8 still invalid)
		"*/0 * * * *", // zero step
		"5-3 * * * *", // reversed range
		"notanumber * * * *",
		"@weird",
	}
	for _, spec := range cases {
		if _, err := Parse(spec); err == nil {
			t.Errorf("Parse(%q) err = nil, want error", spec)
		}
	}
}

func TestParse_Step_SingleValuePlusStep(t *testing.T) {
	t.Parallel()
	// "0/15" on minute → 0,15,30,45
	s, err := Parse("0/15 * * * *")
	if err != nil {
		t.Fatalf("Parse err = %v", err)
	}
	for _, m := range []int{0, 15, 30, 45} {
		if s.Minute&(1<<uint(m)) == 0 {
			t.Errorf("minute %d not set", m)
		}
	}
	for _, m := range []int{1, 7, 14, 16, 29, 31, 46, 59} {
		if s.Minute&(1<<uint(m)) != 0 {
			t.Errorf("minute %d unexpectedly set", m)
		}
	}
}

func TestParse_Star_SetsStarBit(t *testing.T) {
	t.Parallel()
	s, err := Parse("* * * * *")
	if err != nil {
		t.Fatalf("Parse err = %v", err)
	}
	if s.Dom&starBit == 0 || s.Dow&starBit == 0 {
		t.Errorf("star bit not set on both Dom and Dow: Dom=%x Dow=%x", s.Dom, s.Dow)
	}
	// Restricted field must NOT carry star bit.
	s2, err := Parse("0 0 1 * *")
	if err != nil {
		t.Fatalf("Parse err = %v", err)
	}
	if s2.Dom&starBit != 0 {
		t.Errorf("Dom star bit set for restricted field: Dom=%x", s2.Dom)
	}
	if s2.Dow&starBit == 0 {
		t.Errorf("Dow star bit missing for *: Dow=%x", s2.Dow)
	}
}

func TestParse_Location(t *testing.T) {
	t.Parallel()
	s, err := Parse("0 0 * * *")
	if err != nil {
		t.Fatalf("Parse err = %v", err)
	}
	if s.Location != time.UTC {
		t.Errorf("Location = %v, want UTC", s.Location)
	}
}
