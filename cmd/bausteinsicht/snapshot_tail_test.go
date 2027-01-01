package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func snapshotTailSetup(t *testing.T) (id, snapFile string) {
	t.Helper()
	t.Chdir(t.TempDir())
	if _, err := executeRootCmd("init"); err != nil {
		t.Fatal(err)
	}
	id = savedSnapshotID(t, "")
	files, _ := filepath.Glob(filepath.Join(".bausteinsicht-snapshots", "*"+id+"*"))
	if len(files) == 0 {
		t.Fatal("snapshot file not found")
	}
	return id, files[0]
}

func TestSnapshotCommandFailures(t *testing.T) {
	id, file := snapshotTailSetup(t)
	if _, err := runIn(t, "snapshot", "restore", id, "../outside.jsonc"); err == nil {
		t.Error("restore outside of the working directory")
	}
	if _, err := runIn(t, "snapshot", "restore", id, filepath.Join("blocker", "sub", "m.jsonc")); err == nil {
		t.Error("restore below a file that does not exist as a directory")
	}
	if err := os.WriteFile("blocker", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runIn(t, "snapshot", "restore", id, filepath.Join("blocker", "sub", "m.jsonc")); err == nil {
		t.Error("restore below a file")
	}
	if err := executeImportCmdWithWriter(&failAfterWriter{}, "snapshot", "save"); err == nil {
		t.Error("a failing output of save")
	}
	if _, err := runIn(t, "snapshot", "list", "--output-format", "xml"); err == nil {
		t.Error("an unknown output format")
	}
	if _, err := runIn(t, "snapshot", "save", "--message", strings.Repeat("long ", 10)); err != nil {
		t.Fatal(err)
	}
	if out, err := runIn(t, "snapshot", "list"); err != nil || !strings.Contains(out, "...") {
		t.Errorf("long messages are shortened in the table: %v %q", err, out)
	}
	// A snapshot that does not parse cannot be restored.
	if err := os.WriteFile(file, []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runIn(t, "snapshot", "restore", id, "restored.jsonc"); err == nil {
		t.Error("restore of a snapshot that does not parse")
	}
	// A snapshot file that is a directory cannot be deleted.
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(file, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := runIn(t, "snapshot", "delete", id); err == nil {
		t.Error("delete of a snapshot that cannot be removed")
	}
}

func TestSnapshotListAndSaveWithABrokenStore(t *testing.T) {
	t.Chdir(t.TempDir())
	if _, err := executeRootCmd("init"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".bausteinsicht-snapshots", []byte("a file in the place of the store"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runIn(t, "snapshot", "save"); err == nil {
		t.Error("save into a store that is a file")
	}
	if err := os.Remove(".bausteinsicht-snapshots"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(".bausteinsicht-snapshots"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(".bausteinsicht-snapshots", "index.json"), []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runIn(t, "snapshot", "list"); err == nil {
		t.Error("list with an index that does not parse")
	}
}
