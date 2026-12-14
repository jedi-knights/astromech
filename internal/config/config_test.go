package config

import (
	"strings"
	"testing"
)

func TestParse_Valid(t *testing.T) {
	t.Parallel()
	in := []byte(`
service: astromech-example
timezone: UTC
jobs:
  - name: a
    schedule: "@hourly"
    command: ["echo", "a"]
  - name: b
    schedule: "*/15 * * * *"
    command: ["echo", "b"]
    timeout: 30s
    policy: delay
`)
	c, err := Parse(in)
	if err != nil {
		t.Fatalf("Parse err = %v", err)
	}
	if len(c.Jobs) != 2 {
		t.Errorf("jobs len = %d, want 2", len(c.Jobs))
	}
}

func TestParse_Invalid(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, body, wantErrContains string
	}{
		{"missing service", "jobs:\n  - {name: a, schedule: '@hourly', command: ['echo']}", "service is required"},
		{"empty jobs", "service: s\njobs: []", "jobs list is empty"},
		{"duplicate name", "service: s\njobs:\n  - {name: a, schedule: '@hourly', command: ['x']}\n  - {name: a, schedule: '@hourly', command: ['x']}", "duplicate job name"},
		{"missing name", "service: s\njobs:\n  - {schedule: '@hourly', command: ['x']}", "name is required"},
		{"missing schedule", "service: s\njobs:\n  - {name: a, command: ['x']}", "schedule is required"},
		{"bad schedule", "service: s\njobs:\n  - {name: a, schedule: 'not a cron', command: ['x']}", "schedule"},
		{"missing command", "service: s\njobs:\n  - {name: a, schedule: '@hourly'}", "command is required"},
		{"bad timezone", "service: s\ntimezone: Not/A/Zone\njobs:\n  - {name: a, schedule: '@hourly', command: ['x']}", "timezone"},
		{"bad policy", "service: s\njobs:\n  - {name: a, schedule: '@hourly', command: ['x'], policy: wrong}", "policy"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(tc.body))
			if err == nil {
				t.Fatal("err = nil, want error")
			}
			if !strings.Contains(err.Error(), tc.wantErrContains) {
				t.Errorf("err = %q, want contains %q", err.Error(), tc.wantErrContains)
			}
		})
	}
}

func TestJobConfig_IsEnabled(t *testing.T) {
	t.Parallel()
	var j JobConfig
	if !j.IsEnabled() {
		t.Error("nil Enabled should be true by default")
	}
	tru, fls := true, false
	j.Enabled = &tru
	if !j.IsEnabled() {
		t.Error("Enabled=true reports false")
	}
	j.Enabled = &fls
	if j.IsEnabled() {
		t.Error("Enabled=false reports true")
	}
}

func TestLocationFor(t *testing.T) {
	t.Parallel()
	c := &Config{Timezone: "UTC"}
	if loc := c.LocationFor(JobConfig{}); loc.String() != "UTC" {
		t.Errorf("fallback = %s, want UTC", loc)
	}
	if loc := c.LocationFor(JobConfig{Timezone: "America/New_York"}); loc.String() != "America/New_York" {
		t.Errorf("explicit = %s, want America/New_York", loc)
	}
}

func TestListenAddr(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, yamlAddr, flagAddr, want string
	}{
		{"yaml only", "http_addr: \":9464\"\n", "", ":9464"},
		{"flag overrides yaml", "http_addr: \":9464\"\n", ":8080", ":8080"},
		{"flag only", "", ":8080", ":8080"},
		{"neither disables listener", "", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			c, err := Parse([]byte("service: s\n" + tc.yamlAddr + "jobs:\n  - {name: a, schedule: '@hourly', command: ['x']}\n"))
			if err != nil {
				t.Fatalf("Parse err = %v", err)
			}

			// Act
			got := c.ListenAddr(tc.flagAddr)

			// Assert
			if got != tc.want {
				t.Errorf("ListenAddr(%q) = %q, want %q", tc.flagAddr, got, tc.want)
			}
		})
	}
}

func TestParse_RebootSchedule(t *testing.T) {
	cases := []struct {
		schedule string
		wantErr  bool
	}{
		{"@reboot", false},
		{"@REBOOT", false},
		{" @reboot ", false},
		{"@reboot 5", true},
	}
	for _, tc := range cases {
		t.Run(tc.schedule, func(t *testing.T) {
			// Arrange
			in := []byte("service: s\njobs:\n  - {name: a, schedule: '" + tc.schedule + "', command: ['true']}\n")

			// Act
			_, err := Parse(in)

			// Assert
			if (err != nil) != tc.wantErr {
				t.Errorf("Parse(schedule %q) err = %v, wantErr %v", tc.schedule, err, tc.wantErr)
			}
		})
	}
}
