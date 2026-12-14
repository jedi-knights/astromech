package main

import (
	"bytes"
	"runtime/debug"
	"strings"
	"testing"
)

func TestRun_VersionFlagPrintsVersion(t *testing.T) {
	// Arrange
	var out bytes.Buffer

	// Act
	err := runToExit(t, []string{"-version"}, &out)

	// Assert
	if err != nil {
		t.Fatalf("run(-version) err = %v", err)
	}
	if got := out.String(); got != version+"\n" {
		t.Errorf("run(-version) printed %q, want %q", got, version+"\n")
	}
}

func TestRun_MissingConfigIsAnError(t *testing.T) {
	// Arrange
	var out bytes.Buffer

	// Act
	err := runToExit(t, nil, &out)

	// Assert
	if err == nil || !strings.Contains(err.Error(), "-config is required") {
		t.Errorf("run() err = %v, want -config is required", err)
	}
}

// resolveVersion is tested directly: the build info it reads can't be set
// from outside a real `go install`, so this is the narrowest seam.
func TestResolveVersion(t *testing.T) {
	mainVersion := func(v string) *debug.BuildInfo { return &debug.BuildInfo{Main: debug.Module{Version: v}} }
	cases := []struct {
		name    string
		stamped string // -ldflags -X main.version value; "dev" when not stamped
		info    *debug.BuildInfo
		ok      bool
		want    string
	}{
		{"goreleaser stamp wins", "0.2.2", mainVersion("v9.9.9"), true, "0.2.2"},
		{"go install tag", "dev", mainVersion("v0.2.2"), true, "0.2.2"},
		{"go install pseudo-version", "dev", mainVersion("v0.2.3-0.20261214065406-368e571a1b2c"), true, "0.2.3-0.20261214065406-368e571a1b2c"},
		{"local build without vcs", "dev", mainVersion("(devel)"), true, "dev"},
		{"empty module version", "dev", mainVersion(""), true, "dev"},
		{"no build info", "dev", nil, false, "dev"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			got := resolveVersion(tc.stamped, tc.info, tc.ok)

			// Assert
			if got != tc.want {
				t.Errorf("resolveVersion(%q, %v) = %q, want %q", tc.stamped, tc.info, got, tc.want)
			}
		})
	}
}
