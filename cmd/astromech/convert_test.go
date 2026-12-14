package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jedi-knights/astromech/internal/config"
)

func TestRun_ConvertPrintsLoadableYAML(t *testing.T) {
	// Arrange
	path := filepath.Join(t.TempDir(), "crontab")
	in := "MAILTO=ops@example.com\n30 2 * * * root pg_dump mydb > /backups/db.sql\n"
	if err := os.WriteFile(path, []byte(in), 0o600); err != nil {
		t.Fatalf("write crontab: %v", err)
	}
	var out bytes.Buffer

	// Act
	err := runToExit(t, []string{"convert", "-system", "-service", "nightly", path}, &out)

	// Assert
	if err != nil {
		t.Fatalf("convert err = %v", err)
	}
	c, err := config.Parse(out.Bytes())
	if err != nil {
		t.Fatalf("output does not load: %v\n%s", err, out.String())
	}
	if c.Service != "nightly" || len(c.Jobs) != 1 || c.Jobs[0].Command[2] != "pg_dump mydb > /backups/db.sql" {
		t.Errorf("converted = service %q, jobs %+v", c.Service, c.Jobs)
	}
	for _, want := range []string{"# Converted from " + path, `ran as user "root"`, "MAILTO is dropped"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output missing %q:\n%s", want, out.String())
		}
	}
}

func TestRun_ConvertErrors(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "bad")
	if err := os.WriteFile(bad, []byte("0 1 * * * echo 50%\n"), 0o600); err != nil {
		t.Fatalf("write crontab: %v", err)
	}
	cases := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{"no file", []string{"convert"}, "usage"},
		{"two files", []string{"convert", "a", "b"}, "usage"},
		{"missing file", []string{"convert", filepath.Join(t.TempDir(), "nope")}, "nope"},
		{"unconvertible line", []string{"convert", bad}, "line 1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			var out bytes.Buffer

			// Act
			err := runToExit(t, tc.args, &out)

			// Assert
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("run(%q) err = %v, want it to contain %q", tc.args, err, tc.wantErr)
			}
			if out.Len() != 0 {
				t.Errorf("run(%q) printed %q on error, want nothing", tc.args, out.String())
			}
		})
	}
}
