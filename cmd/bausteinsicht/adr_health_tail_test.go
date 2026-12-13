package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/model"
)

const adrTailModel = `{
  "specification": {
    "elements": {"system": {"notation": "S", "container": true}},
    "decisions": [
      {"id": "ADR-001", "title": "One", "status": "active", "date": "2026-01-01", "file": "adr/one.adoc"},
      {"id": "ADR-002", "title": "Two", "status": "proposed"},
      {"id": "ADR-003", "title": "Three", "status": "deprecated"},
      {"id": "ADR-004", "title": "Four", "status": "superseded"},
      {"id": "ADR-005", "title": "Five", "status": "mystery"}
    ]
  },
  "model": {
    "a": {"kind": "system", "title": "A", "decisions": ["ADR-001"],
          "children": {"b": {"kind": "system", "title": "B", "decisions": ["ADR-002"]}}},
    "c": {"kind": "system", "title": "C", "description": "short"}
  },
  "relationships": [{"from": "a", "to": "c", "decisions": ["ADR-001"]}],
  "views": {}
}`

func adrTailPath(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "architecture.jsonc")
	if err := os.WriteFile(path, []byte(adrTailModel), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestADRCommandsAndHelpers(t *testing.T) {
	path := adrTailPath(t)
	for _, args := range [][]string{
		{"adr"},
		{"adr", "list", "--model", path},
		{"adr", "list", "--model", path, "--format", "json"},
		{"adr", "list", "--model", path, "--element", "a.b"},
		{"adr", "list", "--model", path, "--element", "c"},
		{"adr", "show", "ADR-001", "--model", path},
		{"adr", "show", "ADR-005", "--model", path},
	} {
		if _, err := runIn(t, args...); err != nil {
			t.Errorf("%v: %v", args, err)
		}
	}
	for _, args := range [][]string{
		{"adr", "list", "--model", path, "--element", "nope"},
		{"adr", "list", "--model", path, "--element", "a.nope"},
		{"adr", "show", "ADR-999", "--model", path},
	} {
		if _, err := runIn(t, args...); err == nil {
			t.Errorf("%v: expected an error", args)
		}
	}
	for status, icon := range map[model.ADRStatus]string{"proposed": "◯", "deprecated": "⚠", "superseded": "✗", "active": "✓", "x": "?"} {
		if got := getStatusIcon(status); got != icon {
			t.Errorf("%s: %q", status, got)
		}
	}
	if decisionFileNote(t.TempDir(), "missing.adoc") != " (not found)" {
		t.Error("a decision file that is not there is noted")
	}
}

func TestHealthOutputs(t *testing.T) {
	path := adrTailPath(t)
	out := filepath.Join(t.TempDir(), "report.txt")
	for _, args := range [][]string{
		{"health", "--model", path},
		{"health", "--model", path, "--format", "json", "--summary"},
		{"health", "--model", path, "--output", out},
	} {
		if _, err := runIn(t, args...); err != nil {
			t.Errorf("%v: %v", args, err)
		}
	}
	if b, err := os.ReadFile(out); err != nil || !strings.Contains(string(b), "(") {
		t.Errorf("the report is written to the file: %v", err)
	}
	if _, err := runIn(t, "health", "--model", path, "--output", filepath.Join(t.TempDir(), "no", "dir", "r.txt")); err == nil {
		t.Error("an output file that cannot be written is an error")
	}
}
