//go:build !windows

package export

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExportPage_ErrorWhenDrawioFails(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "drawio-fails")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho 'something went wrong' >&2\nexit 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	err := ExportPage(bin, ExportOptions{Format: "png", PageIndex: 1, OutputPath: filepath.Join(dir, "o.png"), InputFile: "/dev/null"})
	if err == nil || !strings.Contains(err.Error(), "draw.io export failed") || !strings.Contains(err.Error(), "something went wrong") {
		t.Errorf("a failing draw.io reports what it printed: %v", err)
	}
}

func TestPlatformPathsAreAbsolute(t *testing.T) {
	paths := platformDrawioPaths()
	if len(paths) == 0 {
		t.Fatal("a Linux system has fallback paths")
	}
	for _, p := range paths {
		if !filepath.IsAbs(p) {
			t.Errorf("%q is not absolute", p)
		}
	}
}

func TestDetectDrawioBinaryErrorNamesWhatWasSearched(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv(DrawioPathEnvVar, "")
	old := platformPaths
	platformPaths = func() []string { return []string{"/nowhere/drawio"} }
	t.Cleanup(func() { platformPaths = old })
	_, err := DetectDrawioBinary()
	if err == nil || !strings.Contains(err.Error(), "PATH: drawio not found") || !strings.Contains(err.Error(), "/nowhere/drawio not found") {
		t.Errorf("searched locations: %v", err)
	}
}
