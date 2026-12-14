package cron

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Field ranges for cron(5). Exported so a caller can preallocate a
// SpecSchedule without re-deriving the limits.
const (
	minSecond = 0
	maxSecond = 59
	minMinute = 0
	maxMinute = 59
	minHour   = 0
	maxHour   = 23
	minDom    = 1
	maxDom    = 31
	minMonth  = 1
	maxMonth  = 12
	minDow    = 0
	maxDow    = 6
)

// monthNames + dowNames cover cron(5) three-letter aliases,
// case-insensitive. Index into the slice gives the numeric value; a
// name not present returns -1 via lookup.
var monthNames = map[string]int{
	"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6,
	"jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12,
}

var dowNames = map[string]int{
	"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6,
}

// ErrEmptySpec is returned by [Parse] when the spec is blank after
// trimming. Sentinel so a config loader can treat an empty line as
// "skip this entry" without string-matching an error message.
var ErrEmptySpec = errors.New("cron: empty spec")

// Parse accepts a cron(5)-compatible spec and returns a SpecSchedule
// in UTC. Supported forms:
//
//   - Five fields: "minute hour day-of-month month day-of-week"
//   - @yearly / @annually / @monthly / @weekly / @daily / @midnight / @hourly
//
// Each numeric field accepts: "*", "N", "N-M", "N,M,O", "*/S",
// "N-M/S", and (month, day-of-week only) three-letter names.
//
// To attach a non-UTC location, set [SpecSchedule.Location] on the
// returned value — or use a wrapping loader that reads a per-entry
// timezone.
func Parse(spec string) (*SpecSchedule, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return nil, ErrEmptySpec
	}
	if strings.HasPrefix(spec, "@") {
		return parseKeyword(spec)
	}

	fields := strings.Fields(spec)
	if len(fields) != 5 {
		return nil, fmt.Errorf("cron: expected 5 fields, got %d in %q", len(fields), spec)
	}

	minute, err := parseField(fields[0], minMinute, maxMinute, nil)
	if err != nil {
		return nil, fmt.Errorf("cron: minute: %w", err)
	}
	hour, err := parseField(fields[1], minHour, maxHour, nil)
	if err != nil {
		return nil, fmt.Errorf("cron: hour: %w", err)
	}
	dom, err := parseField(fields[2], minDom, maxDom, nil)
	if err != nil {
		return nil, fmt.Errorf("cron: day-of-month: %w", err)
	}
	month, err := parseField(fields[3], minMonth, maxMonth, monthNames)
	if err != nil {
		return nil, fmt.Errorf("cron: month: %w", err)
	}
	dow, err := parseDowField(fields[4])
	if err != nil {
		return nil, fmt.Errorf("cron: day-of-week: %w", err)
	}

	return &SpecSchedule{
		Minute:   minute,
		Hour:     hour,
		Dom:      dom,
		Month:    month,
		Dow:      dow,
		Location: time.UTC,
		interval: strings.HasPrefix(fields[0], "*") || strings.HasPrefix(fields[1], "*"),
	}, nil
}

// parseKeyword maps @-prefixed aliases to their canonical five-field
// expansion. @reboot is deliberately not supported — it is a daemon
// startup hook, not a time-based schedule, and belongs outside a
// scheduling library.
func parseKeyword(spec string) (*SpecSchedule, error) {
	switch strings.ToLower(spec) {
	case "@yearly", "@annually":
		return Parse("0 0 1 1 *")
	case "@monthly":
		return Parse("0 0 1 * *")
	case "@weekly":
		return Parse("0 0 * * 0")
	case "@daily", "@midnight":
		return Parse("0 0 * * *")
	case "@hourly":
		return Parse("0 * * * *")
	case "@reboot":
		return nil, errors.New("cron: @reboot is not supported — it is daemon-specific")
	default:
		return nil, fmt.Errorf("cron: unknown keyword %q", spec)
	}
}

// parseDowField normalises the 0/7 Sunday redundancy before handing
// off to the shared numeric parser. Vixie allows "7" as a synonym for
// "0"; collapsing here means every downstream caller sees the
// canonical 0-6 range.
func parseDowField(expr string) (uint64, error) {
	// Replace standalone 7 with 0. Anchor on boundaries so "17" does
	// not collapse. Done case-insensitively to tolerate names.
	expr = strings.ToLower(expr)
	expr = replaceStandalone(expr, "7", "0")
	return parseField(expr, minDow, maxDow, dowNames)
}

// replaceStandalone swaps occurrences of needle for replacement only
// when the needle is a full token (surrounded by non-digit characters
// or string edges). Avoids corrupting "17" into "10".
func replaceStandalone(s, needle, replacement string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if strings.HasPrefix(s[i:], needle) &&
			(i == 0 || !isDigit(s[i-1])) &&
			(i+len(needle) == len(s) || !isDigit(s[i+len(needle)])) {
			b.WriteString(replacement)
			i += len(needle)
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// parseField is the heart of the parser: handles comma-separated
// subterms, each of which is one of `*`, `N`, `N-M`, `*/S`, `N-M/S`,
// or a name lookup. names may be nil when a field (minute, hour, DoM)
// does not accept names.
func parseField(expr string, min, max int, names map[string]int) (uint64, error) {
	var bits uint64
	for _, term := range strings.Split(expr, ",") {
		b, err := parseTerm(strings.TrimSpace(term), min, max, names)
		if err != nil {
			return 0, err
		}
		bits |= b
	}
	return bits, nil
}

func parseTerm(expr string, min, max int, names map[string]int) (uint64, error) {
	if expr == "" {
		return 0, errors.New("empty term")
	}

	// Pull off a step suffix if present.
	step := 1
	if slash := strings.Index(expr, "/"); slash >= 0 {
		var err error
		step, err = strconv.Atoi(expr[slash+1:])
		if err != nil || step <= 0 {
			return 0, fmt.Errorf("invalid step in %q", expr)
		}
		expr = expr[:slash]
	}

	var lo, hi int
	var star bool
	switch {
	case expr == "*":
		lo, hi = min, max
		star = true
	case strings.Contains(expr, "-"):
		parts := strings.SplitN(expr, "-", 2)
		var err error
		lo, err = parseValue(parts[0], names)
		if err != nil {
			return 0, err
		}
		hi, err = parseValue(parts[1], names)
		if err != nil {
			return 0, err
		}
	default:
		v, err := parseValue(expr, names)
		if err != nil {
			return 0, err
		}
		lo = v
		if step == 1 {
			hi = v
		} else {
			// "N/S" — single value plus step means "from N, stepping, to max".
			// cron(5) allows this form; useful for "0/15" = 0,15,30,45.
			hi = max
		}
	}

	if lo < min || lo > max {
		return 0, fmt.Errorf("value %d out of range [%d,%d]", lo, min, max)
	}
	if hi < min || hi > max {
		return 0, fmt.Errorf("value %d out of range [%d,%d]", hi, min, max)
	}
	if lo > hi {
		return 0, fmt.Errorf("range %d-%d is reversed", lo, hi)
	}

	var bits uint64
	for v := lo; v <= hi; v += step {
		bits |= 1 << uint(v)
	}
	if star && step == 1 {
		bits |= starBit
	}
	return bits, nil
}

func parseValue(s string, names map[string]int) (int, error) {
	s = strings.TrimSpace(s)
	if names != nil {
		if v, ok := names[strings.ToLower(s)]; ok {
			return v, nil
		}
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("not a number: %q", s)
	}
	return v, nil
}
