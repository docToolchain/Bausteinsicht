package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAddCommandsReportAModelThatCannotBeSaved(t *testing.T) {
	skipWithoutPermissions(t)
	for name, args := range map[string][]string{
		"element":                {"add", "element", "--id", "newone", "--kind", "actor", "--title", "N"},
		"relationship":           {"add", "relationship", "--from", "customer", "--to", "customer", "--label", "x"},
		"view (new)":             {"add", "view", "fresh", "--title", "Fresh", "--include", "customer"},
		"specification element":  {"add", "specification", "element", "fresh", "--notation", "n"},
		"specification relation": {"add", "specification", "relationship", "fresh", "--notation", "n"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			modelPath := writeSampleModel(t, dir)
			if err := os.WriteFile(modelPath+".lock", nil, 0o600); err != nil { // the lock must be takeable in the read-only directory
				t.Fatal(err)
			}
			if err := os.Chmod(dir, 0o500); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
			if _, err := runIn(t, append(args, "--model", modelPath)...); err == nil || !strings.Contains(err.Error(), "saving model") {
				t.Errorf("%v", err)
			}
		})
	}
}

func TestAddElementBelowNestedParents(t *testing.T) {
	dir := t.TempDir()
	modelPath := writeSampleModel(t, dir)
	for _, args := range [][]string{
		{"add", "element", "--id", "sub", "--kind", "container", "--title", "Sub", "--parent", "webshop"},
		{"add", "element", "--id", "deeper", "--kind", "container", "--title", "Deeper", "--parent", "webshop.sub"},
		{"add", "element", "--id", "deepest", "--kind", "container", "--title", "Deepest", "--parent", "webshop.sub.deeper"},
	} {
		if out, err := runIn(t, append(args, "--model", modelPath)...); err != nil {
			t.Fatalf("%v: %v %q", args, err, out)
		}
	}
	if out, err := runIn(t, "show", "webshop.sub.deeper.deepest", "--model", modelPath); err != nil {
		t.Errorf("the nested element is there: %v %q", err, out)
	}
}

func TestAddFromPatternSmallPaths(t *testing.T) {
	dir := t.TempDir()
	src := `{
  "specification": {
    "elements": {"container": {"notation": "C", "container": true}},
    "patterns": {"ok": {"description": "one", "elements": [{"id": "{base}", "kind": "container", "title": "{Title}"}], "relationships": []}}
  }
}`
	modelPath := filepath.Join(dir, "architecture.jsonc")
	if err := os.WriteFile(modelPath, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runIn(t, "add", "add-from-pattern", "missing", "--id", "x", "--model", modelPath); err == nil {
		t.Error("an unknown pattern")
	}
	// A model without any element takes the pattern's first one.
	if out, err := runIn(t, "add", "add-from-pattern", "ok", "--id", "first", "--model", modelPath); err != nil {
		t.Errorf("%v %q", err, out)
	}
	if _, err := runIn(t, "add", "pattern", "list", "--model", modelPath, "--format", "json"); err != nil {
		t.Errorf("list as json: %v", err)
	}
	skipWithoutPermissions(t)
	if err := os.WriteFile(modelPath+".lock", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if _, err := runIn(t, "add", "add-from-pattern", "ok", "--id", "second", "--model", modelPath); err == nil {
		t.Error("a model that cannot be saved")
	}
}
