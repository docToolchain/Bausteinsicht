package main

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var regexpTimestamp = regexp.MustCompile(`"timestamp":\s*"[^"]*"`)

// A time outside the years 0..9999, or with an offset JSON cannot write, is read
// without a complaint but cannot be written again. These tests keep the commands
// from reporting success with empty output (found by review of #863).

func TestChangelogJSONWithADateThatCannotBeWritten(t *testing.T) {
	t.Chdir(t.TempDir())
	if _, err := executeRootCmd("init"); err != nil {
		t.Fatal(err)
	}
	id := savedSnapshotID(t, "")
	files, _ := filepath.Glob(filepath.Join(".bausteinsicht-snapshots", "*"+id+"*"))
	if len(files) == 0 {
		t.Fatal("snapshot file not found")
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	broken := regexpTimestamp.ReplaceAllString(string(data), `"timestamp": "2026-01-01T00:00:00+24:00"`)
	if broken == string(data) {
		t.Fatal("the snapshot has no timestamp to change")
	}
	if err := os.WriteFile(files[0], []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runIn(t, "changelog", "--since", id, "--until", id, "--changelog-format", "json"); err == nil || !strings.Contains(err.Error(), "rendering JSON") {
		t.Errorf("changelog: %v", err)
	}
}

func TestSnapshotListJSONWithATimestampThatCannotBeWritten(t *testing.T) {
	t.Chdir(t.TempDir())
	if _, err := executeRootCmd("init"); err != nil {
		t.Fatal(err)
	}
	savedSnapshotID(t, "")
	index := filepath.Join(".bausteinsicht-snapshots", "index.json")
	data, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	broken := regexpTimestamp.ReplaceAllString(string(data), `"timestamp": "2026-01-01T00:00:00+24:00"`)
	if broken == string(data) {
		t.Fatal("the index has no timestamp to change")
	}
	if err := os.WriteFile(index, []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := runIn(t, "snapshot", "list", "--output-format", "json"); err == nil || !strings.Contains(err.Error(), "marshaling snapshots") {
		t.Errorf("snapshot list: %v %q", err, out)
	}
}

func TestStaleJSONWithADateThatCannotBeWritten(t *testing.T) {
	src := strings.Replace(staleTestModel, `"title": "User",`, `"title": "User", "lastModified": "2020-01-01T00:00:00+24:00",`, 1)
	path := filepath.Join(t.TempDir(), "architecture.jsonc")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runIn(t, "stale", "--model", path, "--days", "0", "--format", "json"); err == nil || !strings.Contains(err.Error(), "formatting JSON") {
		t.Errorf("stale: %v", err)
	}
}

func TestStaleWithoutAWorkingDirectory(t *testing.T) {
	path := writeStaleTestModel(t)
	old := absPath
	absPath = func(string) (string, error) { return "", errors.New("getwd failed") }
	t.Cleanup(func() { absPath = old })
	if _, err := runIn(t, "stale", "--model", path); err == nil || !strings.Contains(err.Error(), "resolving model path") {
		t.Errorf("stale: %v", err)
	}
}

func TestStaleSkipsADetectedDiagramThatIsADanglingLink(t *testing.T) {
	path := writeStaleTestModel(t)
	link := filepath.Join(filepath.Dir(path), "architecture.drawio")
	if err := os.Symlink(filepath.Join(filepath.Dir(path), "gone.drawio"), link); err != nil {
		t.Skip("no symlinks here:", err)
	}
	var stderr strings.Builder
	if err := applyDrawioMarking(nil, path, "", &stderr); err != nil {
		t.Errorf("mark: %v", err)
	}
	if err := applyDrawioUnmarking(path, "", &stderr); err != nil {
		t.Errorf("unmark: %v", err)
	}
	// An explicit diagram that is not there is still an error.
	if err := applyDrawioMarking(nil, path, "gone.drawio", &stderr); err == nil {
		t.Error("an explicit diagram that is missing")
	}
}

func TestDiffRejectsAnEmptyFormat(t *testing.T) {
	dir := t.TempDir()
	src := `{"specification":{"elements":{"system":{"notation":"S"}}},"model":{},"asIs":{"elements":{},"relationships":[]},"toBe":{"elements":{},"relationships":[]},"views":{}}`
	path := filepath.Join(dir, "architecture.jsonc")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runIn(t, "diff", "--model", path, "--format", ""); err == nil || !strings.Contains(err.Error(), "invalid format") {
		t.Errorf("an explicit empty format: %v", err)
	}
}

func TestSnapshotDiffAgainstACurrentModelThatCannotBeRead(t *testing.T) {
	t.Chdir(t.TempDir())
	if _, err := executeRootCmd("init"); err != nil {
		t.Fatal(err)
	}
	id := savedSnapshotID(t, "")
	if err := os.WriteFile("broken.jsonc", []byte("{ nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runIn(t, "snapshot", "diff", id, "--model", "broken.jsonc"); err == nil || !strings.Contains(err.Error(), "loading current model") {
		t.Errorf("a current model that does not parse: %v", err)
	}
	if err := os.Remove("architecture.jsonc"); err != nil {
		t.Fatal(err)
	}
	if _, err := runIn(t, "snapshot", "diff", id); err == nil {
		t.Error("no model in the directory")
	}
}
