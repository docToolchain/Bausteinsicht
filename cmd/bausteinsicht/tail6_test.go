package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type failingFile struct{ closed bool }

func (f *failingFile) Write([]byte) (int, error) { return 0, errors.New("disk full") }
func (f *failingFile) Close() error              { f.closed = true; return nil }

func TestCreateFileExclusivelyRemovesAFileItCouldNotWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.drawio")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	f := &failingFile{}
	old := openNewFile
	openNewFile = func(string) (io.WriteCloser, error) { return f, nil }
	t.Cleanup(func() { openNewFile = old })
	if err := createFileExclusively(path, []byte("x")); err == nil || !f.closed {
		t.Errorf("%v closed=%v", err, f.closed)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the half-written file is removed")
	}
}

const importTailDSL = `workspace "w" {
  model {
    user = person "User"
    sys = softwareSystem "Sys"
    user -> sys "uses"
  }
  views { systemContext sys "ctx" { include * } }
}`

func TestImportFailuresAroundTheOutput(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile("workspace.dsl", []byte(importTailDSL), 0o600); err != nil {
		t.Fatal(err)
	}
	// The output is a directory: the template is written first and taken back.
	if err := os.Mkdir("out.jsonc", 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := runIn(t, "import", "--from", "structurizr", "--output", "out.jsonc", "--force", "--generate-template", "workspace.dsl"); err == nil {
		t.Error("an output that is a directory")
	}
	if _, err := os.Stat("template.drawio"); err == nil {
		t.Error("the template of the failed import is removed")
	}
	skipWithoutPermissions(t)
	ro := filepath.Join(dir, "ro")
	if err := os.Mkdir(ro, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(ro, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(ro, 0o700) })
	if _, err := runIn(t, "import", "--from", "structurizr", "--output", filepath.Join("ro", "m.jsonc"), "--generate-template", "workspace.dsl"); err == nil {
		t.Error("a template that cannot be written")
	}
}

func TestSmallRemainingCommandPaths(t *testing.T) {
	dir := t.TempDir()
	// A decision file that exists is not noted as missing.
	if err := os.WriteFile(filepath.Join(dir, "one.adoc"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := decisionFileNote(dir, "one.adoc"); got != "" {
		t.Errorf("%q", got)
	}
	if labelSuffix("") != "" || labelSuffix("x") != " (x)" {
		t.Error("labelSuffix")
	}

	modelPath := writeSampleModel(t, dir)
	if _, err := runIn(t, "add", "view", "v", "--title", "V", "--include", "ghost", "--model", modelPath); err == nil {
		t.Error("a view that includes an unknown element")
	}
	// A graph without cycles has no components to list; an empty model has no centrality.
	acyclic := filepath.Join(dir, "acyclic.jsonc")
	src := strings.Replace(exportTailModel, `"relationships": [{"from": "a", "to": "w", "label": "x"}]`, `"relationships": []`, 1)
	if err := os.WriteFile(acyclic, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"graph", "--model", acyclic}, {"graph", "--model", acyclic, "--centrality"}} {
		if _, err := runIn(t, args...); err != nil {
			t.Errorf("%v: %v", args, err)
		}
	}
	empty := filepath.Join(dir, "empty.jsonc")
	if err := os.WriteFile(empty, []byte(`{"specification":{"elements":{}},"model":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runIn(t, "graph", "--model", empty, "--centrality"); err != nil {
		t.Error(err)
	}
}

func TestChangelogUntilThatIsNotAnyRef(t *testing.T) {
	t.Chdir(t.TempDir())
	if _, err := executeRootCmd("init"); err != nil {
		t.Fatal(err)
	}
	id := savedSnapshotID(t, "")
	if _, err := runIn(t, "changelog", "--since", id, "--until", "no-such-ref-anywhere"); err == nil {
		t.Error("an unknown --until")
	}
}

func TestExportDiagramWarnsOnceAndFailsToWrite(t *testing.T) {
	skipWithoutPermissions(t)
	dir := t.TempDir()
	t.Chdir(dir)
	src := strings.Replace(exportTailModel, `"views": {`, `"views": {"second": {"title": "Second", "include": ["w", "u"]}, `, 1)
	modelPath := filepath.Join(dir, "architecture.jsonc")
	if err := os.WriteFile(modelPath, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := runIn(t, "export-diagram", "--no-validate", "--model", modelPath); err != nil || strings.Count(out, `kind "weird" is not a recognised`) != 1 {
		t.Errorf("one warning per kind, however many views: %v", err)
	}
	ro := filepath.Join(dir, "ro")
	if err := os.Mkdir(ro, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(ro, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(ro, 0o700) })
	if _, err := runIn(t, "export-diagram", "--no-validate", "--model", modelPath, "--output", "ro"); err == nil {
		t.Error("an output directory that cannot be written")
	}
}

func TestStateThatCannotBeSavedAfterTheSync(t *testing.T) {
	skipWithoutPermissions(t)
	modelPath, drawioPath, statePath := watchFixture(t)
	roDir := t.TempDir()
	roState := filepath.Join(roDir, "state")
	data, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(roState, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(roDir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(roDir, 0o700) })
	editTitleInDiagram(t, drawioPath)
	// sync, the watch cycle and a rename all end at the state that cannot be written.
	if _, err := runIn(t, "sync", "--model", modelPath, "--sync-state", roState); err == nil {
		t.Error("sync")
	}
	doSync("architecture.jsonc", modelPath, drawioPath, roState, "", false, "")
	if out, err := runIn(t, "rename", "--id", "customer", "--to", "buyer", "--model", modelPath, "--sync-state", roState); err != nil || !strings.Contains(out, "not migrated") {
		t.Errorf("rename: %v %q", err, out)
	}
}

func TestWatchRefusesFilesItCannotWatch(t *testing.T) {
	skipWithoutPermissions(t)
	modelPath, drawioPath, _ := watchFixture(t)
	if err := os.Chmod(drawioPath, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(drawioPath, 0o600) })
	if _, err := runIn(t, "watch", "--model", modelPath); err == nil || !strings.Contains(err.Error(), "creating watcher") {
		t.Errorf("a diagram that cannot be read: %v", err)
	}
}
