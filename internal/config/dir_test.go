package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeFiles creates name→content files in a fresh directory and returns it.
func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	return dir
}

func TestLoad_DirectoryMergesFiles(t *testing.T) {
	// Arrange — like /etc/cron.d: one file owns the daemon settings, others
	// only add jobs. Non-YAML files, dotfiles, and subdirectories are ignored.
	dir := writeFiles(t, map[string]string{
		"00-daemon.yaml": "service: svc\nhttp_addr: \":9464\"\nstop_wait: 45s\njobs:\n  - {name: a, schedule: '@hourly', command: ['true']}\n",
		"billing.yml":    "timezone: America/New_York\njobs:\n  - {name: b, schedule: '0 9 * * *', command: ['true']}\n  - {name: c, schedule: '0 9 * * *', command: ['true'], timezone: Europe/London}\n",
		"README.md":      "not config",
		".hidden.yaml":   "service: ignored\njobs: []\n",
	})
	if err := os.Mkdir(filepath.Join(dir, "sub.yaml"), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	// Act
	c, err := Load(dir)

	// Assert
	if err != nil {
		t.Fatalf("Load(dir) err = %v", err)
	}
	if c.Service != "svc" || c.HTTPAddr != ":9464" || c.StopWait != 45*time.Second {
		t.Errorf("daemon settings = (%q, %q, %s), want (svc, :9464, 45s)", c.Service, c.HTTPAddr, c.StopWait)
	}
	var names []string
	zones := map[string]string{}
	for _, j := range c.Jobs {
		names = append(names, j.Name)
		zones[j.Name] = c.LocationFor(j).String()
	}
	if got := strings.Join(names, ","); got != "a,b,c" {
		t.Errorf("jobs = %s, want a,b,c (file name order)", got)
	}
	want := map[string]string{"a": "UTC", "b": "America/New_York", "c": "Europe/London"}
	for name, zone := range want {
		if zones[name] != zone {
			t.Errorf("job %s zone = %s, want %s (file timezone is that file's default)", name, zones[name], zone)
		}
	}
}

func TestLoad_DirectoryErrors(t *testing.T) {
	job := func(name string) string {
		return "  - {name: " + name + ", schedule: '@hourly', command: ['true']}\n"
	}
	cases := []struct {
		name    string
		files   map[string]string
		wantErr []string // substrings the error must contain
	}{
		{
			name:    "duplicate job across files",
			files:   map[string]string{"a.yaml": "service: s\njobs:\n" + job("x"), "b.yaml": "jobs:\n" + job("x")},
			wantErr: []string{`duplicate job name "x"`, "a.yaml", "b.yaml"},
		},
		{
			name:    "service in two files",
			files:   map[string]string{"a.yaml": "service: s\njobs:\n" + job("x"), "b.yaml": "service: t\njobs:\n" + job("y")},
			wantErr: []string{"service", "a.yaml", "b.yaml"},
		},
		{
			name:    "http_addr in two files",
			files:   map[string]string{"a.yaml": "service: s\nhttp_addr: ':1'\njobs:\n" + job("x"), "b.yaml": "http_addr: ':2'\njobs:\n" + job("y")},
			wantErr: []string{"http_addr", "a.yaml", "b.yaml"},
		},
		{
			name:    "service missing everywhere",
			files:   map[string]string{"a.yaml": "jobs:\n" + job("x")},
			wantErr: []string{"service is required"},
		},
		{
			name:    "invalid yaml names the file",
			files:   map[string]string{"a.yaml": "service: s\njobs:\n" + job("x"), "bad.yaml": "jobs: [unterminated\n"},
			wantErr: []string{"bad.yaml"},
		},
		{
			name:    "no config files",
			files:   map[string]string{"notes.txt": "nothing here"},
			wantErr: []string{"no *.yaml or *.yml files"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			dir := writeFiles(t, tc.files)

			// Act
			_, err := Load(dir)

			// Assert
			if err == nil {
				t.Fatalf("Load(dir) err = nil, want error containing %q", tc.wantErr)
			}
			for _, want := range tc.wantErr {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("err = %q, want it to contain %q", err, want)
				}
			}
		})
	}
}

func TestLoad_SingleFileUnchanged(t *testing.T) {
	// Arrange
	dir := writeFiles(t, map[string]string{"one.yaml": "service: s\ntimezone: Asia/Tokyo\njobs:\n  - {name: a, schedule: '@hourly', command: ['true']}\n"})

	// Act
	c, err := Load(filepath.Join(dir, "one.yaml"))

	// Assert
	if err != nil {
		t.Fatalf("Load(file) err = %v", err)
	}
	if c.Service != "s" || len(c.Jobs) != 1 || c.LocationFor(c.Jobs[0]).String() != "Asia/Tokyo" {
		t.Errorf("Load(file) = service %q, %d jobs, zone %s; want s, 1, Asia/Tokyo", c.Service, len(c.Jobs), c.LocationFor(c.Jobs[0]))
	}
}
