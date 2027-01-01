//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeDrawio writes a draw.io stand-in that creates its --output file, or fails when failing is set.
func fakeDrawio(t *testing.T, failing bool) string {
	t.Helper()
	script := `#!/bin/sh
while [ $# -gt 0 ]; do
  if [ "$1" = "--output" ]; then out="$2"; fi
  shift
done
`
	if failing {
		script += "echo 'render failed' >&2\nexit 3\n"
	} else {
		script += "echo image > \"$out\"\n"
	}
	path := filepath.Join(t.TempDir(), "fake-drawio")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestExportWithAStandInForDrawio(t *testing.T) {
	modelPath, _, _ := watchFixture(t)
	t.Chdir(filepath.Dir(modelPath))
	rel := "images"

	good := fakeDrawio(t, false)
	for _, args := range [][]string{
		{"export", "--model", modelPath, "--output", rel, "--drawio-path", good},
		{"export", "--model", modelPath, "--output", rel, "--drawio-path", good, "--verbose", "--view", "all", "--image-format", "svg"},
		{"export", "--model", modelPath, "--output", rel, "--drawio-path", good, "--format", "json"},
	} {
		if text, err := runIn(t, args...); err != nil {
			t.Errorf("%v: %v %q", args, err, text)
		}
	}
	if _, err := os.Stat(filepath.Join(rel, "architecture-all.png")); err != nil {
		t.Errorf("the image of the view is written: %v", err)
	}
	// A failing draw.io makes the export fail and says why (the diagram still has the page of the view).
	if out, err := runIn(t, "export", "--model", modelPath, "--output", rel, "--drawio-path", fakeDrawio(t, true)); err == nil || !strings.Contains(out, "render failed") {
		t.Errorf("a failing draw.io: %v %q", err, out)
	}
	// A view without a page in the diagram has nothing to export.
	diagram := filepath.Join(filepath.Dir(modelPath), "architecture.drawio")
	data, _ := os.ReadFile(diagram)
	if err := os.WriteFile(diagram, []byte(strings.ReplaceAll(string(data), `id="view-all"`, `id="other"`)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runIn(t, "export", "--model", modelPath, "--output", rel, "--drawio-path", good); err == nil || !strings.Contains(err.Error(), "no matching pages") {
		t.Errorf("no matching pages: %v", err)
	}
}
