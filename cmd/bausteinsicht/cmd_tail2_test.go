package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/model"
)

const overlayDiagram = `<mxfile><diagram id="d" name="d"><mxGraphModel><root><mxCell id="0"/><mxCell id="1" parent="0"/>` +
	`<object bausteinsicht_id="a" id="v--a"><mxCell style="fillColor=#ffffff;" vertex="1" parent="1"/></object>` +
	`</root></mxGraphModel></diagram></mxfile>`

func TestOverlayJSONAndFailures(t *testing.T) {
	dir := t.TempDir()
	modelPath := filepath.Join(dir, "architecture.jsonc")
	if err := os.WriteFile(modelPath, []byte(adrTailModel), 0o600); err != nil {
		t.Fatal(err)
	}
	drawio := filepath.Join(dir, "architecture.drawio")
	metrics := filepath.Join(dir, "m.json")
	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(metrics, `{"meta": {"source": "ci", "generated": "2026-01-01", "metric_descriptions": {"cov": "coverage"}}, "metrics": [{"elementId": "a", "cov": 80}, {"elementId": "c", "cov": 20}]}`)
	noValues := filepath.Join(dir, "none.json")
	write(noValues, `{"metrics": [{"elementId": "a"}]}`)
	write(drawio, overlayDiagram)

	if out, err := runIn(t, "overlay", "apply", metrics, "--model", modelPath, "--format", "json"); err != nil || !strings.Contains(out, `"applied"`) {
		t.Errorf("apply as json: %v %q", err, out)
	}
	if out, err := runIn(t, "overlay", "remove", "--model", modelPath, "--format", "json"); err != nil || !strings.Contains(out, `"removed"`) {
		t.Errorf("remove as json: %v %q", err, out)
	}
	for _, format := range []string{"text", "json"} {
		if out, err := runIn(t, "overlay", "list", metrics, "--format", format); err != nil || !strings.Contains(out, "cov") {
			t.Errorf("list as %s: %v %q", format, err, out)
		}
	}
	if out, err := runIn(t, "overlay", "list", metrics); err != nil || !strings.Contains(out, "from: ci (2026-01-01)") || !strings.Contains(out, "— coverage") {
		t.Errorf("list header and description: %v %q", err, out)
	}
	if _, err := runIn(t, "overlay", "apply", noValues, "--model", modelPath); err == nil || !strings.Contains(err.Error(), "no metrics found") {
		t.Errorf("a file without any metric: %v", err)
	}
	if _, err := runIn(t, "overlay", "apply", filepath.Join(dir, "gone.json"), "--model", modelPath); err == nil {
		t.Error("a metrics file that is not there")
	}
	if _, err := runIn(t, "overlay", "list", filepath.Join(dir, "gone.json")); err == nil {
		t.Error("list of a metrics file that is not there")
	}
	if err := os.Remove(drawio); err != nil {
		t.Fatal(err)
	}
	if _, err := runIn(t, "overlay", "apply", metrics, "--model", modelPath); err == nil {
		t.Error("apply to a diagram that is not there")
	}
	if _, err := runIn(t, "overlay", "remove", "--model", modelPath); err == nil {
		t.Error("remove from a diagram that is not there")
	}
	for _, args := range [][]string{{"overlay", "remove"}, {"overlay", "apply", metrics}} {
		broken := filepath.Join(dir, "broken.jsonc")
		write(broken, "{ nope")
		if _, err := runIn(t, append(args, "--model", broken)...); err == nil {
			t.Errorf("%v with a broken model", args)
		}
	}
}

func TestStatusOutputsAndFailures(t *testing.T) {
	src := strings.Replace(adrTailModel, `"title": "C", "description": "short"`, `"title": "C", "status": "weird"`, 1)
	path := filepath.Join(t.TempDir(), "architecture.jsonc")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := runIn(t, "status", "--model", path); err != nil || !strings.Contains(out, "unknown status (1):") {
		t.Errorf("an element with an unknown status has its own section: %v %q", err, out)
	}
	for _, format := range []string{"text", "json"} {
		if err := executeImportCmdWithWriter(&failAfterWriter{}, "status", "--model", path, "--format", format); err == nil {
			t.Errorf("%s: a failing output is an error", format)
		}
	}
	if _, err := runIn(t, "status", "--model", path, "--filter", "nonsense"); err == nil {
		t.Error("an invalid filter")
	}
}

func TestChangelogFailures(t *testing.T) {
	t.Chdir(t.TempDir())
	if _, err := executeRootCmd("init"); err != nil {
		t.Fatal(err)
	}
	id := savedSnapshotID(t, "")
	if _, err := runIn(t, "changelog", "--since", id, "--until", id, "--changelog-format", "xml"); err == nil || !strings.Contains(err.Error(), "invalid format") {
		t.Errorf("format: %v", err)
	}
	for _, format := range []string{"markdown", "asciidoc", "json"} {
		out := filepath.Join(t.TempDir(), "out."+format)
		if _, err := runIn(t, "changelog", "--since", id, "--until", id, "--changelog-format", format, "--output", out); err != nil {
			t.Errorf("%s to a file: %v", format, err)
		}
	}
	if _, err := runIn(t, "changelog", "--since", id, "--until", id, "--output", filepath.Join(t.TempDir(), "no", "dir", "o.md")); err == nil {
		t.Error("an output file that cannot be written")
	}
	if err := executeImportCmdWithWriter(&failAfterWriter{}, "changelog", "--since", id, "--until", id); err == nil {
		t.Error("a failing output is an error")
	}
	// A snapshot without a model, and one that does not parse.
	files, _ := filepath.Glob(filepath.Join(".bausteinsicht-snapshots", "*"+id+"*"))
	if len(files) == 0 {
		t.Fatalf("snapshot file of %s not found", id)
	}
	if err := os.WriteFile(files[0], []byte(`{"id": "`+id+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runIn(t, "changelog", "--since", id, "--until", id); err == nil || !strings.Contains(err.Error(), "no model data") {
		t.Errorf("a snapshot without a model: %v", err)
	}
	if err := os.WriteFile(files[0], []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runIn(t, "changelog", "--since", id, "--until", id); err == nil {
		t.Error("a snapshot that does not parse")
	}
}

func TestDiffFailuresAndFields(t *testing.T) {
	src := `{
  "specification": {"elements": {"system": {"notation": "S"}}},
  "model": {},
  "asIs": {"elements": {"a": {"kind": "system", "title": "A", "status": "design"}}, "relationships": []},
  "toBe": {"elements": {"a": {"kind": "system", "title": "A2", "status": "deployed"}}, "relationships": []},
  "views": {"v": {"title": "V", "include": ["a"]}}
}`
	path := filepath.Join(t.TempDir(), "architecture.jsonc")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := runIn(t, "diff", "--model", path); err != nil || !strings.Contains(out, `status: "design" → "deployed"`) {
		t.Errorf("a changed status is shown: %v %q", err, out)
	}
	for _, format := range []string{"text", "json"} {
		if err := executeImportCmdWithWriter(&failAfterWriter{}, "diff", "--model", path, "--format", format); err == nil {
			t.Errorf("%s: a failing output is an error", format)
		}
	}
	// A view of a model that is too deep cannot be resolved.
	deep := model.Element{Kind: "system", Title: "n"}
	for i := 0; i <= model.MaxElementDepth; i++ {
		deep = model.Element{Kind: "system", Title: "n", Children: map[string]model.Element{"c": deep}}
	}
	m := &model.BausteinsichtModel{
		Specification: model.Specification{Elements: map[string]model.ElementKind{"system": {Notation: "S", Container: true}}},
		Model:         map[string]model.Element{"root": deep},
		AsIs:          &model.ModelSnapshot{},
		ToBe:          &model.ModelSnapshot{},
		Views:         map[string]model.View{"v": {Title: "V", Include: []string{"root"}}},
	}
	if _, err := viewElementIDs(m, "v"); err == nil || !strings.Contains(err.Error(), "resolving view") {
		t.Errorf("%v", err)
	}
}
