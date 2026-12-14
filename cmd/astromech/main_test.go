package main

import (
	"bytes"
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
