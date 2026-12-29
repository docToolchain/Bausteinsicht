package snapshot

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"
	"time"

	"github.com/docToolchain/Bausteinsicht/internal/model"
)

func snapshotAt(id string, at time.Time) *Snapshot {
	return &Snapshot{ID: id, Timestamp: at, Model: &model.BausteinsichtModel{Model: map[string]model.Element{"a": {Kind: "system", Title: "A"}}}}
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func wantError(t *testing.T, what string, err error, contains string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), contains) {
		t.Errorf("%s: want an error with %q, got %v", what, contains, err)
	}
}

func TestManager_SaveLoadListDeleteRoundTrip(t *testing.T) {
	m := NewManager(t.TempDir())
	now := time.Now().UTC()
	older, newer := snapshotAt("older", now.Add(-time.Hour)), snapshotAt("newer", now)
	for _, s := range []*Snapshot{older, newer} {
		if err := m.Save(s); err != nil {
			t.Fatal(err)
		}
	}
	// Saving an ID again replaces its entry in the index, it does not add one.
	newer.Message = "second"
	if err := m.Save(newer); err != nil {
		t.Fatal(err)
	}

	list, err := m.List()
	if err != nil || len(list) != 2 || list[0].ID != "newer" || list[0].Message != "second" || list[0].ElementCount != 1 {
		t.Fatalf("list (newest first, one entry per ID): %+v %v", list, err)
	}
	if got, err := m.Load("older"); err != nil || got.Model.Model["a"].Title != "A" {
		t.Errorf("load: %+v %v", got, err)
	}
	if files, err := m.ListFiles(); err != nil || len(files) != 2 {
		t.Errorf("the index is not a snapshot file: %v %v", files, err)
	}

	if err := m.Delete("older"); err != nil {
		t.Fatal(err)
	}
	if m.Exists("older") || !m.Exists("newer") {
		t.Error("only the deleted snapshot is gone")
	}
	if list, _ := m.List(); len(list) != 1 || list[0].ID != "newer" {
		t.Errorf("the index follows the delete: %+v", list)
	}
}

func TestManager_LoadAndDeleteErrors(t *testing.T) {
	dir := t.TempDir()
	m := NewManager(dir)
	snapDir := filepath.Join(dir, snapshotDir)

	_, err := m.Load("missing")
	wantError(t, "Load of an unknown ID", err, "reading snapshot file")
	wantError(t, "Delete of an unknown ID", m.Delete("missing"), "deleting snapshot file")

	mustWrite(t, filepath.Join(snapDir, "broken.json"), "{not json")
	_, err = m.Load("broken")
	wantError(t, "Load of a broken file", err, "parsing snapshot")

	// The file is gone, but the index cannot be read: the delete says so.
	mustWrite(t, filepath.Join(snapDir, "x.json"), "{}")
	mustWrite(t, filepath.Join(snapDir, indexFile), "{not json")
	wantError(t, "Delete with a broken index", m.Delete("x"), "updating index")

	// Without an index a delete only removes the file.
	if err := os.Remove(filepath.Join(snapDir, indexFile)); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(snapDir, "y.json"), "{}")
	if err := m.Delete("y"); err != nil {
		t.Errorf("delete without an index: %v", err)
	}
}

func TestManager_ListErrors(t *testing.T) {
	dir := t.TempDir()
	m := NewManager(dir)
	if list, err := m.List(); err != nil || len(list) != 0 {
		t.Errorf("no index, no snapshots: %v %v", list, err)
	}
	snapDir := filepath.Join(dir, snapshotDir)

	mustWrite(t, filepath.Join(snapDir, indexFile), "[1,")
	_, err := m.List()
	wantError(t, "List with a broken index", err, "parsing index")

	// The index is a directory, which cannot be read.
	if err := os.Remove(filepath.Join(snapDir, indexFile)); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(snapDir, indexFile), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err = m.List()
	wantError(t, "List with an index that is a directory", err, "reading index")
}

func TestManager_SaveErrors(t *testing.T) {
	// The directory for the snapshots cannot be created: a file is in the way.
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, snapshotDir), "a file")
	wantError(t, "Save with a file instead of the directory", NewManager(dir).Save(snapshotAt("a", time.Now())), "creating snapshot directory")

	// The snapshot file cannot be written: a directory has its name.
	dir = t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, snapshotDir, "a.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	wantError(t, "Save onto a directory", NewManager(dir).Save(snapshotAt("a", time.Now())), "writing snapshot file")

	// The index cannot be updated: it is broken.
	dir = t.TempDir()
	mustWrite(t, filepath.Join(dir, snapshotDir, indexFile), "{not json")
	wantError(t, "Save with a broken index", NewManager(dir).Save(snapshotAt("a", time.Now())), "updating index")
}

func TestManager_ListFiles(t *testing.T) {
	dir := t.TempDir()
	m := NewManager(dir)
	if files, err := m.ListFiles(); err != nil || len(files) != 0 {
		t.Errorf("no directory: %v %v", files, err)
	}
	snapDir := filepath.Join(dir, snapshotDir)
	mustWrite(t, filepath.Join(snapDir, "a.json"), "{}")
	mustWrite(t, filepath.Join(snapDir, "notes.txt"), "x")
	mustWrite(t, filepath.Join(snapDir, indexFile), "{}")
	if err := os.Mkdir(filepath.Join(snapDir, "sub.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	if files, err := m.ListFiles(); err != nil || len(files) != 1 || files[0] != "a.json" {
		t.Errorf("only snapshot files: %v %v", files, err)
	}

	// The directory is a file: an error, not "no snapshots". Windows reports a
	// file as a path that does not exist, which reads as "no snapshots" there.
	other := t.TempDir()
	mustWrite(t, filepath.Join(other, snapshotDir), "a file")
	if _, err := NewManager(other).ListFiles(); err == nil && runtime.GOOS != "windows" {
		t.Error("a file instead of the directory must be an error")
	}
}

func TestManager_DeleteWithAnIndexThatCannotBeRead(t *testing.T) {
	dir := t.TempDir()
	m := NewManager(dir)
	snapDir := filepath.Join(dir, snapshotDir)
	mustWrite(t, filepath.Join(snapDir, "x.json"), "{}")
	// A directory in the place of the index: it exists, but reading it fails.
	if err := os.Mkdir(filepath.Join(snapDir, indexFile), 0o755); err != nil {
		t.Fatal(err)
	}
	wantError(t, "Delete with an index that is a directory", m.Delete("x"), "updating index")
}

// The index is read before it is written. A time that json.Unmarshal accepts and
// json.Marshal refuses (the offset +24:00) must make the write fail, not replace
// the index with an empty file.
func TestManager_IndexWithATimeThatCannotBeWrittenStaysAsItWas(t *testing.T) {
	dir := t.TempDir()
	m := NewManager(dir)
	first := NewSnapshot("first", &model.BausteinsichtModel{})
	if err := m.Save(first); err != nil {
		t.Fatal(err)
	}
	if err := m.Save(NewSnapshot("second", &model.BausteinsichtModel{})); err != nil {
		t.Fatal(err)
	}
	indexPath := filepath.Join(dir, snapshotDir, indexFile)
	data, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	broken := regexp.MustCompile(`"timestamp":\s*"[^"]*"`).ReplaceAllString(string(data), `"timestamp": "2026-01-01T00:00:00+24:00"`)
	if broken == string(data) {
		t.Fatal("the index has no timestamp to change")
	}
	mustWrite(t, indexPath, broken)

	wantError(t, "Save with an index it cannot write again", m.Save(NewSnapshot("third", &model.BausteinsichtModel{})), "updating index")
	wantError(t, "Delete with an index it cannot write again", m.Delete(first.ID), "updating index")
	if got, err := os.ReadFile(indexPath); err != nil || string(got) != broken {
		t.Errorf("the index stays as it was: %v", err)
	}
}

func TestManager_SaveOfASnapshotWithATimeThatCannotBeWritten(t *testing.T) {
	snap := NewSnapshot("far away", &model.BausteinsichtModel{})
	snap.Timestamp = time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC) // json.Marshal accepts the years 0..9999
	wantError(t, "Save", NewManager(t.TempDir()).Save(snap), "marshaling snapshot")
}
