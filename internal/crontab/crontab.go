// Package crontab converts a classic crontab file (crontab(5)) into the
// equivalent astromech config, for `astromech convert`. Conversion is a
// one-time, reviewable migration step: the daemon itself never reads
// crontab syntax and never invokes a shell implicitly.
package crontab

import (
	"bufio"
	"fmt"
	"io"
	"path"
	"regexp"
	"strings"

	"github.com/jedi-knights/astromech/internal/config"
	"github.com/jedi-knights/astromech/pkg/cron"
)

// maxLines caps how many lines Convert reads. Real crontabs are tens of
// lines; the cap keeps a wrong file (a log, a binary) from running away.
const maxLines = 10_000

// defaultShell is the shell cron runs every command with unless the
// crontab sets SHELL.
const defaultShell = "/bin/sh"

// envLine matches a crontab environment assignment, "NAME = value". A job
// line can't match: its first field is a number, "*", or an @keyword.
var envLine = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(.*)$`)

// Options control a conversion.
type Options struct {
	// Service becomes the converted config's service name.
	Service string
	// System selects the /etc/crontab and /etc/cron.d format, which has a
	// user field between the schedule and the command.
	System bool
}

// Result is a converted config plus notes on what could not carry over
// exactly (dropped MAILTO, dropped user fields).
type Result struct {
	Config *config.Config
	Notes  []string
}

// state is what earlier crontab lines set for the lines after them, as in
// cron: environment, shell, and schedule timezone.
type state struct {
	env     map[string]string
	shell   string
	tz      string
	names   map[string]bool
	dropped map[string]bool // MAILTO/MAILFROM already noted
}

// Convert reads a crontab and returns the equivalent config. Every command
// becomes [shell, "-c", command], because cron runs each line through a
// shell; this keeps that behaviour but makes it explicit and reviewable.
func Convert(r io.Reader, opts Options) (Result, error) {
	st := state{env: map[string]string{}, shell: defaultShell, names: map[string]bool{}, dropped: map[string]bool{}}
	var res Result
	var jobs []config.JobConfig

	sc := bufio.NewScanner(r)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		if lineNo > maxLines {
			return Result{}, fmt.Errorf("crontab: more than %d lines; is this a crontab?", maxLines)
		}
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if m := envLine.FindStringSubmatch(line); m != nil {
			res.Notes = append(res.Notes, st.setEnv(m[1], unquote(m[2]), lineNo)...)
			continue
		}
		job, notes, err := st.parseJob(line, lineNo, opts.System)
		if err != nil {
			return Result{}, err
		}
		res.Notes = append(res.Notes, notes...)
		jobs = append(jobs, job)
	}
	if err := sc.Err(); err != nil {
		return Result{}, fmt.Errorf("crontab: read: %w", err)
	}
	if len(jobs) == 0 {
		return Result{}, fmt.Errorf("crontab: no jobs found")
	}

	res.Config = &config.Config{Service: opts.Service, Jobs: jobs}
	if err := res.Config.Validate(); err != nil {
		return Result{}, fmt.Errorf("crontab: converted config is invalid: %w", err)
	}
	return res, nil
}

// setEnv applies one environment line and returns any notes about it.
func (st *state) setEnv(name, value string, lineNo int) []string {
	switch name {
	case "SHELL":
		st.shell = value
	case "CRON_TZ":
		st.tz = value
	case "MAILTO", "MAILFROM":
		if st.dropped[name] {
			return nil
		}
		st.dropped[name] = true
		return []string{fmt.Sprintf("line %d: %s is dropped; astromech logs each job's output instead of mailing it", lineNo, name)}
	default:
		st.env[name] = value
	}
	return nil
}

// parseJob converts one job line.
func (st *state) parseJob(line string, lineNo int, system bool) (config.JobConfig, []string, error) {
	var schedule, rest string
	if strings.HasPrefix(line, "@") {
		schedule, rest = nextField(line)
	} else {
		fields := make([]string, 0, 5)
		rest = line
		for range 5 {
			var f string
			f, rest = nextField(rest)
			if f == "" {
				return config.JobConfig{}, nil, fmt.Errorf("crontab: line %d: expected 5 schedule fields and a command", lineNo)
			}
			fields = append(fields, f)
		}
		schedule = strings.Join(fields, " ")
	}
	if !config.IsReboot(schedule) {
		if _, err := cron.Parse(schedule); err != nil {
			return config.JobConfig{}, nil, fmt.Errorf("crontab: line %d: %w", lineNo, err)
		}
	}

	var notes []string
	if system {
		var user string
		user, rest = nextField(rest)
		if user == "" {
			return config.JobConfig{}, nil, fmt.Errorf("crontab: line %d: missing the user field of a system crontab", lineNo)
		}
		notes = append(notes, fmt.Sprintf("line %d: ran as user %q; astromech runs every job as its own user", lineNo, user))
	}

	cmd := strings.TrimSpace(rest)
	if cmd == "" {
		return config.JobConfig{}, nil, fmt.Errorf("crontab: line %d: missing command", lineNo)
	}
	cmd, err := unescapePercent(cmd, lineNo)
	if err != nil {
		return config.JobConfig{}, nil, err
	}

	job := config.JobConfig{
		Name:     st.uniqueName(cmd),
		Schedule: schedule,
		Command:  []string{st.shell, "-c", cmd},
		Timezone: st.tz,
	}
	if len(st.env) > 0 {
		job.Env = make(map[string]string, len(st.env))
		for k, v := range st.env {
			job.Env[k] = v
		}
	}
	return job, notes, nil
}

// uniqueName derives a job name from the command's program (pg_dump from
// "/usr/bin/pg_dump mydb"), adding -2, -3, ... for repeats.
func (st *state) uniqueName(cmd string) string {
	base := slug(path.Base(program(cmd)))
	name := base
	for n := 2; st.names[name]; n++ {
		name = fmt.Sprintf("%s-%d", base, n)
	}
	st.names[name] = true
	return name
}

// plumbing lists commands that set up or wrap the real work, so naming a
// job after them would say nothing: "cd / && run-parts ..." is run-parts.
var plumbing = map[string]bool{
	"cd": true, "test": true, "[": true, "exec": true, "env": true, "nice": true,
	"ionice": true, "nohup": true, "timeout": true, "flock": true, "sudo": true, "chronic": true,
}

// maxNameTokens caps how many tokens program inspects; it only needs the
// first few words of each command segment.
const maxNameTokens = 64

// program returns the first program in a shell command line that isn't
// plumbing, skipping variable assignments and a wrapper's flags and numeric
// arguments. Falls back to the first word when every program is plumbing.
func program(cmd string) string {
	tokens := strings.Fields(cmd)
	if len(tokens) > maxNameTokens {
		tokens = tokens[:maxNameTokens]
	}
	first := ""
	atCommand, inWrapper := true, false
	for _, tok := range tokens {
		switch tok {
		case "&&", "||", ";", "|", "(", ")", "{", "}":
			atCommand, inWrapper = true, false
			continue
		}
		tok = strings.Trim(tok, "();")
		if tok == "" || (!atCommand && !inWrapper) {
			continue
		}
		if strings.Contains(tok, "=") || (inWrapper && (strings.HasPrefix(tok, "-") || isNumber(tok))) {
			continue
		}
		if first == "" {
			first = tok
		}
		name := path.Base(tok)
		if !plumbing[name] {
			return tok
		}
		atCommand = false
		inWrapper = name != "cd" && name != "test" && name != "["
	}
	return first
}

func isNumber(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// slug lowercases s and replaces anything but letters, digits, '_', '.',
// and '-' with '-'.
func slug(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_', r == '.', r == '-':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	if out := strings.Trim(b.String(), "-."); out != "" {
		return out
	}
	return "job"
}

// unescapePercent turns "\%" into "%". An unescaped "%" means newline (and
// starts stdin) in cron, which a command list can't express, so it is an
// error rather than a silent change of meaning.
func unescapePercent(cmd string, lineNo int) (string, error) {
	var b strings.Builder
	for i := 0; i < len(cmd); i++ {
		switch {
		case cmd[i] == '\\' && i+1 < len(cmd) && cmd[i+1] == '%':
			b.WriteByte('%')
			i++
		case cmd[i] == '%':
			return "", fmt.Errorf(`crontab: line %d: unescaped %% (cron turns it into a newline and stdin) can't be converted; escape it as \%% or move the input into the command`, lineNo)
		default:
			b.WriteByte(cmd[i])
		}
	}
	return b.String(), nil
}

// nextField splits off the first whitespace-separated field.
func nextField(s string) (field, rest string) {
	s = strings.TrimLeft(s, " \t")
	if i := strings.IndexAny(s, " \t"); i >= 0 {
		return s[:i], s[i:]
	}
	return s, ""
}

// unquote strips one pair of matching surrounding quotes, as cron does for
// environment values.
func unquote(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
		return v[1 : len(v)-1]
	}
	return v
}
