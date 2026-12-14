// Package config loads astromech's YAML crontab into validated
// in-memory entries. One file per daemon; each file lists jobs with
// a cron schedule, a command to run, and optional per-job knobs.
package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jedi-knights/astromech/pkg/cron"
	"gopkg.in/yaml.v3"
)

// Config is the root of a astromech YAML file.
//
// Example:
//
//	service: astromech-maintenance
//	timezone: America/New_York
//	jobs:
//	  - name: warm-cache
//	    schedule: "*/15 8-17 * * 1-5"
//	    command: ["curl", "-fsS", "-X", "POST", "http://localhost:8080/cache/warm"]
//	    timeout: 1m
type Config struct {
	Service  string        `yaml:"service"`
	Timezone string        `yaml:"timezone,omitempty"`
	Jobs     []JobConfig   `yaml:"jobs"`
	HTTPAddr string        `yaml:"http_addr,omitempty"` // health + metrics listener
	StopWait time.Duration `yaml:"stop_wait,omitempty"` // grace period for in-flight jobs on shutdown
}

// JobConfig is one entry in the jobs list.
type JobConfig struct {
	Name     string            `yaml:"name"`
	Schedule string            `yaml:"schedule"`
	Command  []string          `yaml:"command"`
	Env      map[string]string `yaml:"env,omitempty"`
	Timeout  time.Duration     `yaml:"timeout,omitempty"`
	Timezone string            `yaml:"timezone,omitempty"`
	Enabled  *bool             `yaml:"enabled,omitempty"`

	// Policy decides how overlapping fires behave. One of "skip",
	// "delay", "allow". Empty defaults to "skip" (idempotent poll
	// shape). Matches the built-in [cron.JobWrapper] set.
	Policy string `yaml:"policy,omitempty"`
}

// IsEnabled returns true when Enabled is nil (default on) or
// explicitly true.
func (j JobConfig) IsEnabled() bool { return j.Enabled == nil || *j.Enabled }

// Load reads and validates a astromech config from disk. path is either a
// single YAML file or a directory of them (see loadDir).
func Load(path string) (*Config, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	if info.IsDir() {
		return loadDir(path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config: read %s: %w", path, err)
	}
	return Parse(data)
}

// Parse validates a astromech config from an in-memory byte slice.
// Useful for tests and for configs sourced from a secret store.
func Parse(data []byte) (*Config, error) {
	var c Config
	if err := yaml.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("config: parse yaml: %w", err)
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

// Validate checks every job's schedule parses, name is unique and
// non-empty, command is set, and timezone (if any) loads.
func (c *Config) Validate() error {
	if c.Service == "" {
		return errors.New("config: service is required")
	}
	if c.Timezone != "" {
		if _, err := time.LoadLocation(c.Timezone); err != nil {
			return fmt.Errorf("config: timezone %q: %w", c.Timezone, err)
		}
	}
	if len(c.Jobs) == 0 {
		return errors.New("config: jobs list is empty")
	}

	seen := make(map[string]struct{}, len(c.Jobs))
	for i, j := range c.Jobs {
		if j.Name == "" {
			return fmt.Errorf("config: job #%d: name is required", i)
		}
		if _, dup := seen[j.Name]; dup {
			return fmt.Errorf("config: duplicate job name %q", j.Name)
		}
		seen[j.Name] = struct{}{}

		if j.Schedule == "" {
			return fmt.Errorf("config: job %q: schedule is required", j.Name)
		}
		if !IsReboot(j.Schedule) {
			if _, err := cron.Parse(j.Schedule); err != nil {
				return fmt.Errorf("config: job %q: schedule: %w", j.Name, err)
			}
		}
		if len(j.Command) == 0 {
			return fmt.Errorf("config: job %q: command is required", j.Name)
		}
		if j.Timezone != "" {
			if _, err := time.LoadLocation(j.Timezone); err != nil {
				return fmt.Errorf("config: job %q: timezone %q: %w", j.Name, j.Timezone, err)
			}
		}
		if p := strings.ToLower(j.Policy); p != "" && p != "skip" && p != "delay" && p != "allow" {
			return fmt.Errorf("config: job %q: policy %q must be skip|delay|allow", j.Name, j.Policy)
		}
	}
	return nil
}

// ListenAddr returns the address for the /healthz and /metrics
// listener. A non-empty override (the -http-addr flag) wins over the
// file's http_addr so an operator can rebind without editing the
// file. Empty means no listener.
func (c *Config) ListenAddr(override string) string {
	if override != "" {
		return override
	}
	return c.HTTPAddr
}

// IsReboot reports whether a job's schedule is cron's @reboot: run once
// when the daemon starts. Case-insensitive, surrounding spaces ignored.
func IsReboot(schedule string) bool {
	return strings.EqualFold(strings.TrimSpace(schedule), "@reboot")
}

// LocationFor returns the time.Location for a job, falling back to
// the file-level timezone then UTC. Validate must have already run.
func (c *Config) LocationFor(j JobConfig) *time.Location {
	tz := j.Timezone
	if tz == "" {
		tz = c.Timezone
	}
	if tz == "" {
		return time.UTC
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return time.UTC
	}
	return loc
}
