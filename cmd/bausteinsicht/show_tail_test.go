package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const showTailModel = `{
  "specification": {"elements": {"service": {"notation": "S"}}},
  "model": {
    "a": {"kind": "service", "title": "A", "description": "d", "technology": "Go", "tags": ["x", "y"],
          "metadata": {"owner": "team", "cost": "low"}},
    "b": {"kind": "service", "title": "B"}
  },
  "relationships": [
    {"from": "a", "to": "b", "label": "calls", "kind": "sync"},
    {"from": "b", "to": "a"}
  ],
  "views": {"v": {"title": "V", "include": ["a"]}}
}`

func showTailPath(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "architecture.jsonc")
	if err := os.WriteFile(path, []byte(showTailModel), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestShowTextHasEveryFieldInAStableOrder(t *testing.T) {
	out, err := runIn(t, "show", "a", "--model", showTailPath(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Tags:          [x, y]", "Technology:    Go", "→ b", "[sync]", "Views: v"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Index(out, "cost:") > strings.Index(out, "owner:") {
		t.Errorf("the metadata is sorted:\n%s", out)
	}
}

func TestShowJSONOfAnElementInNoView(t *testing.T) {
	out, err := runIn(t, "show", "b", "--format", "json", "--model", showTailPath(t))
	if err != nil || !strings.Contains(out, `"views": []`) {
		t.Errorf("an element in no view has an empty list of views: %v\n%s", err, out)
	}
}

func TestShowReportsAFailingOutput(t *testing.T) {
	path := showTailPath(t)
	for _, format := range []string{"text", "json"} {
		if err := executeImportCmdWithWriter(&failAfterWriter{}, "show", "a", "--format", format, "--model", path); err == nil {
			t.Errorf("%s: a failing output is an error", format)
		}
	}
}
