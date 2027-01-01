package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/model"
)

func TestRenameMigrationFailsSoftly(t *testing.T) {
	skipWithoutPermissions(t)
	modelPath, drawioPath, statePath := watchFixture(t)
	dir := filepath.Dir(modelPath)
	// The diagram cannot be written: the rename is saved, the migration says so.
	if err := os.Chmod(drawioPath, 0o400); err != nil {
		t.Fatal(err)
	}
	if out, err := runIn(t, "rename", "--id", "customer", "--to", "buyer", "--model", modelPath); err != nil || !strings.Contains(out, "not migrated") {
		t.Errorf("a read-only diagram: %v %q", err, out)
	}
	_ = os.Chmod(drawioPath, 0o600)
	// The state cannot be written.
	if err := os.Chmod(statePath, 0o400); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(modelPath+".lock", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	_, _ = runIn(t, "rename", "--id", "buyer", "--to", "client", "--model", modelPath)
	// A rename without changes (a dry run) migrates nothing.
	_ = os.Chmod(dir, 0o700)
	if _, err := runIn(t, "rename", "--id", "buyer", "--to", "client", "--dry-run", "--model", modelPath); err != nil {
		t.Errorf("dry run: %v", err)
	}
}

func TestLayoutFailures(t *testing.T) {
	skipWithoutPermissions(t)
	modelPath, drawioPath, _ := watchFixture(t)
	if err := os.WriteFile(drawioPath, []byte("not xml"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runIn(t, "layout", "--model", modelPath); err == nil {
		t.Error("a diagram that does not parse")
	}
	modelPath, drawioPath, _ = watchFixture(t)
	if err := os.Chmod(drawioPath, 0o400); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(modelPath)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if _, err := runIn(t, "layout", "--model", modelPath); err == nil {
		t.Error("a diagram that cannot be saved")
	}
}

func TestEditRefusesAChangeThatBreaksTheModel(t *testing.T) {
	dir := t.TempDir()
	modelPath := writeSampleModel(t, dir)
	if err := os.WriteFile(modelPath+".lock", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := runIn(t, "update", "element", "--id", "customer", "--title", "", "--model", modelPath)
	if err == nil || !strings.Contains(err.Error(), "would make the model invalid") {
		t.Errorf("%v %q", err, out)
	}
	skipWithoutPermissions(t)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if _, err := runIn(t, "update", "element", "--id", "customer", "--title", "New", "--model", modelPath); err == nil || !strings.Contains(err.Error(), "saving model") {
		t.Errorf("a model that cannot be saved: %v", err)
	}
}

func TestSyncReportsConflicts(t *testing.T) {
	modelPath, drawioPath, _ := watchFixture(t)
	editTitleInDiagram(t, drawioPath)
	if err := runInProcess("update", "element", "--id", "customer", "--title", "Client", "--model", modelPath); err != nil {
		t.Fatal(err)
	}
	out, err := runIn(t, "sync", "--verbose", "--model", modelPath)
	if err == nil || !strings.Contains(out, "Conflicts resolved") {
		t.Errorf("both sides changed the title: %v %.200q", err, out)
	}
}

func TestReplSaveStopsAtNewValidationErrors(t *testing.T) {
	s, _ := newFileReplState(t, "")
	s.model.Model["broken"] = model.Element{Kind: "nope", Title: "B"}
	s.modified = true
	if err := s.saveCommand(); err != nil || !s.modified {
		t.Errorf("a save that would add an error is aborted, the model stays modified: %v", err)
	}
}

func TestAddElementToAModelWithoutElementsAndRelationshipKinds(t *testing.T) {
	dir := t.TempDir()
	src := `{"specification": {"elements": {"actor": {"notation": "A"}}}}`
	modelPath := filepath.Join(dir, "architecture.jsonc")
	if err := os.WriteFile(modelPath, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runIn(t, "add", "element", "--id", "first", "--kind", "actor", "--title", "First", "--model", modelPath); err != nil {
		t.Errorf("%v", err)
	}
	if _, err := runIn(t, "add", "relationship", "--from", "first", "--to", "first", "--kind", "uses", "--model", modelPath); err == nil || !strings.Contains(err.Error(), "no relationship kinds") {
		t.Errorf("%v", err)
	}
	for _, args := range [][]string{
		{"add", "specification", "element", "kinda", "--notation", "n", "--description", "described", "--format", "json"},
		{"add", "specification", "relationship", "relb", "--notation", "n", "--description", "described", "--format", "json"},
	} {
		if _, err := runIn(t, append(args, "--model", modelPath)...); err != nil {
			t.Errorf("%v: %v", args, err)
		}
	}
}
