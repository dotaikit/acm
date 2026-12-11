//go:build linux

package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPerformanceOutputShowsEffectiveCapAndSingleSample(t *testing.T) {
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer read.Close()
	original, originalFailed := os.Stdout, failed
	os.Stdout = write
	defer func() { os.Stdout, failed = original, originalFailed }()
	printSamples("Gemini switch", []time.Duration{time.Millisecond, 51 * time.Millisecond}, fixtureWriteBudget)
	printSamples("Stall", []time.Duration{10 * time.Second}, budget{p95: 11 * time.Second})
	if err := write.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(read)
	if err != nil || !strings.Contains(string(out), "\tp95 <= 50.000\tfail\n") ||
		!strings.Contains(string(out), "single_sample_ms\tStall\t10000.000\t11000.000\tpass\n") {
		t.Fatalf("timing verdicts = %q, %v", out, err)
	}
}

func TestPerformanceUsesWrapperNamedByTheMeasuredShim(t *testing.T) {
	home := t.TempDir()
	for shim, suffix := range map[string]string{
		`export PATH="$managed/libexec:$PATH"`:        "",
		`wrapper_dir="$managed/libexec/npm-bin"`:      "npm-bin",
		`wrapper_dir="$managed/libexec/npm-bin-aabb"`: "npm-bin-aabb",
	} {
		if got, want := fixtureWrapperDir(home, shim), filepath.Join(home, ".acm", "libexec", suffix); got != want {
			t.Fatalf("%q uses %q, want %q", shim, got, want)
		}
	}
}
