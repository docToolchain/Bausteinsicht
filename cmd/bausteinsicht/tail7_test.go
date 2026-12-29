package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/drawio"
	"github.com/docToolchain/Bausteinsicht/internal/model"
	bsync "github.com/docToolchain/Bausteinsicht/internal/sync"
)

func TestWorkspaceMergeAndValidateFailures(t *testing.T) {
	dir, config := mergeWorkspace(t)
	if _, err := runIn(t, "workspace", "merge", filepath.Join(dir, "missing.jsonc"), filepath.Join(dir, "o.jsonc")); err == nil {
		t.Error("merge with a missing config")
	}
	if _, err := runIn(t, "workspace", "validate", filepath.Join(dir, "missing.jsonc")); err == nil {
		t.Error("validate with a missing config")
	}
	// The merged model is invalid: a model with a relationship to an element that does not exist.
	bad := strings.Replace(mergeTestModel, `"relationships":[]`, `"relationships":[{"from":"s","to":"ghost"}]`, 1)
	if err := os.WriteFile(filepath.Join(dir, "b", "architecture.jsonc"), []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runIn(t, "workspace", "merge", config, filepath.Join(dir, "o.jsonc")); err == nil || !strings.Contains(err.Error(), "validation failed") {
		t.Errorf("an invalid merged model: %v", err)
	}
	// validate lists the errors together with a model that cannot be loaded.
	if err := os.WriteFile(filepath.Join(dir, "b", "architecture.jsonc"), []byte("{ nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgWithTypo := strings.Replace(`{"workspace":{"name":"ws"},"depthh":1,"models":[{"id":"a","path":"a/architecture.jsonc","prefix":"a"},{"id":"b","path":"b/architecture.jsonc","prefix":"b"}]}`, "\n", "", -1)
	typo := filepath.Join(dir, "typo.jsonc")
	if err := os.WriteFile(typo, []byte(cfgWithTypo), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := runIn(t, "workspace", "validate", typo); err == nil || !strings.Contains(out, "unknown key") {
		t.Errorf("unknown keys are listed: %v %.300q", err, out)
	}
	// The merged model cannot be written.
	if err := os.WriteFile(filepath.Join(dir, "b", "architecture.jsonc"), []byte(mergeTestModel), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runIn(t, "workspace", "merge", config, filepath.Join(dir, "no", "dir", "o.jsonc")); err == nil {
		t.Error("an output that cannot be written")
	}
}

func TestExportCommandsReportABrokenModelBeforeExporting(t *testing.T) {
	broken := filepath.Join(t.TempDir(), "broken.jsonc")
	if err := os.WriteFile(broken, []byte("{ nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runIn(t, "export-table", "--model", broken); err == nil || !strings.Contains(err.Error(), "loading model") {
		t.Errorf("%v", err)
	}
}

func TestSyncStateAndDiagramThatCannotBeBuilt(t *testing.T) {
	modelPath, drawioPath, _ := watchFixture(t) // made with the real functions
	oldBuild, oldSave := buildSyncState, saveDiagram
	t.Cleanup(func() { buildSyncState, saveDiagram = oldBuild, oldSave })
	buildSyncState = func(*model.BausteinsichtModel, *drawio.Document, string, string) (*bsync.SyncState, error) {
		return nil, errors.New("hash failed")
	}
	// init: the state cannot be built
	t.Chdir(t.TempDir())
	if _, err := runIn(t, "init"); err == nil || !strings.Contains(err.Error(), "building sync state") {
		t.Errorf("init: %v", err)
	}
	// sync: the same
	editTitleInDiagram(t, drawioPath)
	if _, err := runIn(t, "sync", "--model", modelPath); err == nil || !strings.Contains(err.Error(), "building sync state") {
		t.Errorf("sync: %v", err)
	}
	// init: the diagram cannot be saved
	buildSyncState = oldBuild
	saveDiagram = func(string, *drawio.Document) error { return errors.New("disk full") }
	t.Chdir(t.TempDir())
	if _, err := runIn(t, "init"); err == nil || !strings.Contains(err.Error(), "writing") {
		t.Errorf("init: %v", err)
	}
}

func TestAddViewToAViewWhoseIncludeIsNull(t *testing.T) {
	src := `{"specification":{"elements":{"actor":{"notation":"A"}}},"model":{"c":{"kind":"actor","title":"C"},"d":{"kind":"actor","title":"D"}},"views":{"v":{"title":"V","include":null}}}`
	path := filepath.Join(t.TempDir(), "architecture.jsonc")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runIn(t, "add", "view", "v", "--include", "c", "--model", path); err != nil {
		t.Errorf("the patch does not apply, the model is rewritten: %v", err)
	}
}
