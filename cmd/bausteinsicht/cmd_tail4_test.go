package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// blockedPath returns a path below a regular file, which no directory can be created at.
func blockedPath(t *testing.T, dir string) string {
	t.Helper()
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return filepath.Join("blocker", "sub", "out")
}

func TestSchemaGenerateAndTemplateOutputFailures(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	bad := blockedPath(t, dir)
	modelPath := filepath.Join(dir, "architecture.jsonc")
	if err := os.WriteFile(modelPath, []byte(exportTailModel), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"schema", "generate", "--output", "../outside.json"},
		{"schema", "generate", "--output", bad + ".json"},
		{"schema", "generate", "--output", "."},
		{"generate-template", "--model", modelPath, "--output", "../outside.drawio"},
		{"generate-template", "--model", modelPath, "--output", bad + ".drawio"},
		{"generate-template", "--model", modelPath, "--output", "."},
		{"generate-template", "--model", modelPath, "--style", "nonsense", "--output", "t.drawio"},
	} {
		if _, err := runIn(t, args...); err == nil {
			t.Errorf("%v: expected an error", args)
		}
	}
	if _, err := runIn(t, "schema", "generate", "--workspace", "--output", "ws.json"); err != nil {
		t.Errorf("workspace schema: %v", err)
	}
}

func TestExportOutputFailures(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	bad := blockedPath(t, dir)
	modelPath := filepath.Join(dir, "architecture.jsonc")
	if err := os.WriteFile(modelPath, []byte(exportTailModel), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "architecture.drawio"), []byte(overlayDiagram), 0o600); err != nil {
		t.Fatal(err)
	}
	// A fake draw.io makes the export reach the point where the output directory is created.
	fake := filepath.Join(dir, "fake-drawio")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string][]string{
		"output outside":     {"export", "--no-validate", "--model", modelPath, "--output", "../outside", "--drawio-path", fake},
		"output not a dir":   {"export", "--no-validate", "--model", modelPath, "--output", bad, "--drawio-path", fake},
		"unknown view":       {"export", "--no-validate", "--model", modelPath, "--view", "nope", "--output", "out", "--drawio-path", fake},
		"missing diagram":    {"export", "--no-validate", "--model", modelPath, "--drawio", "missing.drawio", "--output", "out", "--drawio-path", fake},
		"image format":       {"export", "--no-validate", "--model", modelPath, "--image-format", "gif"},
		"missing drawio-cli": {"export", "--no-validate", "--model", modelPath, "--output", "out", "--drawio-path", "missing-binary"},
	} {
		if _, err := runIn(t, args...); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestExportSequenceAndFindSmallPaths(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	bad := blockedPath(t, dir)
	src := strings.Replace(exportTailModel, `"views"`, `"dynamicViews": [{"key": "d", "title": "D", "steps": []}], "views"`, 1)
	modelPath := filepath.Join(dir, "architecture.jsonc")
	if err := os.WriteFile(modelPath, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := runIn(t, "export-sequence", "--model", modelPath, "--no-validate"); err != nil || !strings.Contains(out, "@startuml") {
		t.Errorf("a sequence without steps is still a diagram: %v %q", err, out)
	}
	if _, err := runIn(t, "export-sequence", "--model", modelPath, "--no-validate", "--output", bad); err == nil {
		t.Error("an output directory that is a file")
	}
	if _, err := runIn(t, "export-sequence", "--model", modelPath, "--no-validate", "--output", "../outside"); err == nil {
		t.Error("an output directory outside of the working directory")
	}
	for _, typ := range []string{"element", "relationship", "view"} {
		if _, err := runIn(t, "find", "a", "--model", modelPath, "--type", typ); err != nil {
			t.Errorf("find --type %s: %v", typ, err)
		}
	}
}
