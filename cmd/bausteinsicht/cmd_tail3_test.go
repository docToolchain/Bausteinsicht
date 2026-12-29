package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/model"
)

// deepModelFile is a model whose elements are nested beyond what any view can resolve.
func deepModelFile(t *testing.T) string {
	t.Helper()
	deep := `{"kind":"system","title":"leaf"}`
	for i := 0; i <= model.MaxElementDepth; i++ {
		deep = `{"kind":"system","title":"n","children":{"c":` + deep + `}}`
	}
	src := `{"specification":{"elements":{"system":{"notation":"S","container":true}}},"model":{"root":` + deep + `},` +
		`"relationships":[],"views":{"v":{"title":"V","include":["root"]}}}`
	path := filepath.Join(t.TempDir(), "deep.jsonc")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestExportDiagramOfAModelThatIsTooDeep(t *testing.T) {
	path := deepModelFile(t)
	for _, f := range []string{"plantuml", "mermaid", "dot", "d2", "html"} {
		for _, extra := range [][]string{nil, {"--format", "json"}} {
			args := append([]string{"export-diagram", "--no-validate", "--model", path, "--diagram-format", f}, extra...)
			if _, err := runIn(t, args...); err == nil {
				t.Errorf("%v: a model that is too deep is an error", args)
			}
		}
	}
}

const exportTailModel = `{
  "specification": {"elements": {"system": {"notation": "S", "container": true}, "weird": {"notation": "W"}}},
  "model": {
    "a": {"kind": "system", "title": "A"},
    "w": {"kind": "weird", "title": "W"},
    "u": {"kind": "undeclared", "title": "U"}
  },
  "relationships": [{"from": "a", "to": "w", "label": "x"}],
  "views": {"all": {"title": "All", "include": ["*"]}, "empty": {"title": "Empty", "include": ["a"], "exclude": ["a"]}}
}`

func TestExportDiagramWarningsAndFailures(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "architecture.jsonc")
	if err := os.WriteFile(path, []byte(exportTailModel), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := runIn(t, "export-diagram", "--model", path, "--no-validate")
	if err != nil || !strings.Contains(out, "resolves to 0 elements") || !strings.Contains(out, "is not declared in specification.elements") {
		t.Errorf("warnings for an empty view and an undeclared kind: %v\n%.600s", err, out)
	}
	if !strings.Contains(out, "is not a recognised C4 kind") {
		t.Errorf("a declared kind without a C4 mapping: %.600s", out)
	}
	wantErr := func(what, want string, args ...string) {
		t.Helper()
		if _, err := runIn(t, args...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want an error with %q, got %v", what, want, err)
		}
	}
	wantErr("an output directory outside of the working directory", "--output", "export-diagram", "--no-validate", "--model", path, "--output", "../outside")
	wantErr("an unknown diagram format", "unknown diagram format", "export-diagram", "--no-validate", "--model", path, "--diagram-format", "nonsense")
	// Output that is a file cannot be a directory.
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	for _, f := range []string{"plantuml", "dot"} {
		wantErr(f+": an output directory that is a file", "creating output directory", "export-diagram", "--no-validate", "--model", path, "--diagram-format", f, "--output", "blocker")
	}
	if err := executeImportCmdWithWriter(&failAfterWriter{}, "export-diagram", "--no-validate", "--model", path, "--format", "json"); err == nil || !strings.Contains(err.Error(), "writing JSON output") {
		t.Errorf("JSON to a failing output: %v", err)
	}
	if err := executeImportCmdWithWriter(&failAfterWriter{}, "export-table", "--no-validate", "--model", path, "--format", "json"); err == nil || !strings.Contains(err.Error(), "writing JSON output") {
		t.Errorf("table JSON to a failing output: %v", err)
	}
	wantErr("an unknown view", "not found", "export-table", "--no-validate", "--model", path, "--format", "json", "--view", "nope")
	wantErr("table output outside of the working directory", "--output", "export-table", "--no-validate", "--model", path, "--output", "../outside")
}

func TestLintValidateGraphWriteFailures(t *testing.T) {
	dir := t.TempDir()
	src := strings.Replace(exportTailModel, `"views"`, `"constraints": [{"id": "c1", "description": "d", "rule": "no-relationship", "from-kind": "system", "to-kind": "weird"}], "views"`, 1)
	path := filepath.Join(dir, "architecture.jsonc")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	plain := filepath.Join(dir, "plain.jsonc")
	if err := os.WriteFile(plain, []byte(exportTailModel), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"lint", "--model", path},
		{"lint", "--model", path, "--format", "json"},
		{"lint", "--model", plain},
		{"lint", "--model", plain, "--format", "json"},
		{"validate", "--model", path},
		{"validate", "--model", path, "--format", "json"},
	} {
		if err := executeImportCmdWithWriter(&failAfterWriter{}, args...); err == nil || !strings.Contains(err.Error(), "simulated write failure") {
			t.Errorf("%v: the error of the output is returned, not the semantic failure: %v", args, err)
		}
	}
	if out, err := runIn(t, "lint", "--model", path); err == nil || !strings.Contains(out, "VIOLATION [c1]") || !strings.Contains(out, "  - ") {
		t.Errorf("lint text shows the violation and its elements: %v %q", err, out)
	}
	if out, err := runIn(t, "validate", "--model", path); err == nil || !strings.Contains(out, "ERROR: [model.u]") {
		t.Errorf("validate shows the error: %v %q", err, out)
	}
}

func TestGraphOutputs(t *testing.T) {
	src := `{
  "specification": {"elements": {"system": {"notation": "S"}}},
  "model": {"a": {"kind": "system", "title": "A"}, "b": {"kind": "system", "title": "B"}, "c": {"kind": "system", "title": "C"}},
  "relationships": [{"from": "a", "to": "b"}, {"from": "b", "to": "a"}, {"from": "b", "to": "c"}],
  "views": {}
}`
	path := filepath.Join(t.TempDir(), "architecture.jsonc")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "g.txt")
	for _, args := range [][]string{
		{"graph", "--model", path, "--centrality"},
		{"graph", "--model", path, "--cycles-only"},
		{"graph", "--model", path, "--format", "json"},
		{"graph", "--model", path, "--output", out},
	} {
		if text, err := runIn(t, args...); err != nil {
			t.Errorf("%v: %v %q", args, err, text)
		}
	}
	if _, err := runIn(t, "graph", "--model", path, "--output", filepath.Join(t.TempDir(), "no", "dir", "g.txt")); err == nil {
		t.Error("an output file that cannot be written")
	}
}
