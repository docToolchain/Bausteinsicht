package e2e

// Scenarios for commands whose paths had no e2e test (#814): the specification
// and pattern commands, `add element` under a nested parent, the workspace
// commands with their errors and JSON output, and `export` with a stand-in for
// the draw.io program.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAddSpecificationAndListPatterns(t *testing.T) {
	bin := buildBinary(t)
	dir := t.TempDir()
	runCLI(t, bin, dir, "init")

	out := runCLI(t, bin, dir, "add", "specification", "element", "stream", "--notation", "Stream", "--description", "a message queue", "--container")
	for _, want := range []string{"Element type 'stream' added", "Notation: Stream", "Description: a message queue", "Container: yes"} {
		if !strings.Contains(out, want) {
			t.Errorf("element text output lacks %q:\n%s", want, out)
		}
	}
	out = runCLI(t, bin, dir, "add", "specification", "element", "topic", "--notation", "Topic", "--format", "json")
	var elem map[string]any
	if err := json.Unmarshal([]byte(out), &elem); err != nil || elem["key"] != "topic" || elem["container"] != false {
		t.Errorf("element JSON output: %v\n%s", err, out)
	}
	out = runCLI(t, bin, dir, "add", "specification", "relationship", "publishes", "--notation", "publishes to", "--description", "async", "--dashed")
	for _, want := range []string{"Relationship type 'publishes' added", "Description: async", "Style: dashed"} {
		if !strings.Contains(out, want) {
			t.Errorf("relationship text output lacks %q:\n%s", want, out)
		}
	}
	out = runCLI(t, bin, dir, "add", "specification", "relationship", "reads", "--notation", "reads", "--format", "json")
	var rel map[string]any
	if err := json.Unmarshal([]byte(out), &rel); err != nil || rel["key"] != "reads" || rel["dashed"] != false {
		t.Errorf("relationship JSON output: %v\n%s", err, out)
	}
	runCLI(t, bin, dir, "validate")

	// The new kinds can be used, and a key that exists is refused.
	runCLI(t, bin, dir, "add", "element", "--id", "orders", "--kind", "stream", "--title", "Orders")
	for _, args := range [][]string{
		{"add", "specification", "element", "stream", "--notation", "Again"},
		{"add", "specification", "relationship", "publishes", "--notation", "Again"},
	} {
		if out, code := runCLIAllowFail(t, bin, dir, args...); code != 1 || !strings.Contains(out, "adding") {
			t.Errorf("%v must exit with 1 (code %d):\n%s", args, code, out)
		}
	}

	// Patterns: none, then some, as text and as JSON.
	if out := runCLI(t, bin, dir, "add", "pattern", "list"); !strings.Contains(out, "No patterns defined") {
		t.Errorf("a model without patterns:\n%s", out)
	}
	writeFile(t, filepath.Join(dir, "architecture.jsonc"), `{
  "specification": {
    "elements": { "container": { "notation": "Container" }, "datastore": { "notation": "Data Store" } },
    "relationships": { "uses": { "notation": "uses" } },
    "patterns": {
      "svc": { "description": "service with a database",
        "elements": [ { "id": "{base}", "kind": "container", "title": "{Title}" }, { "id": "{base}-db", "kind": "datastore", "title": "{Title} DB" } ],
        "relationships": [ { "id": "{base}-reads", "from": "{base}", "to": "{base}-db", "kind": "uses", "label": "reads" } ] },
      "lone": { "description": "one container", "elements": [ { "id": "{base}", "kind": "container", "title": "{Title}" } ] }
    }
  },
  "model": {}, "relationships": [], "views": {}
}`)
	out = runCLI(t, bin, dir, "add", "pattern", "list")
	if !strings.Contains(out, "Available patterns:") || !strings.Contains(out, "svc") || !strings.Contains(out, "(2 elements, 1 relationships)") || !strings.Contains(out, "(1 elements, 0 relationships)") {
		t.Errorf("pattern list:\n%s", out)
	}
	out = runCLI(t, bin, dir, "add", "pattern", "list", "--format", "json")
	var patterns []struct {
		ID                string
		ElementCount      int
		RelationshipCount int
	}
	if err := json.Unmarshal([]byte(out), &patterns); err != nil || len(patterns) != 2 || patterns[0].ID != "lone" || patterns[1].ElementCount != 2 {
		t.Errorf("pattern list JSON (sorted by id): %v\n%s", err, out)
	}
}

func TestAddElementUnderANestedParentAndItsErrors(t *testing.T) {
	bin := buildBinary(t)
	dir := t.TempDir()
	runCLI(t, bin, dir, "init")

	out, _, code := runCLISplit(t, bin, dir, "add", "element", "--id", "audit", "--kind", "component", "--title", "Audit", "--parent", "onlineshop.api", "--technology", "Go", "--description", "writes the audit log", "--format", "json")
	if code != 0 {
		t.Fatalf("add element: exit %d\n%s", code, out)
	}
	var added map[string]string
	if err := json.Unmarshal([]byte(out), &added); err != nil || added["id"] != "onlineshop.api.audit" || added["technology"] != "Go" || added["description"] != "writes the audit log" {
		t.Errorf("JSON output: %v\n%s", err, out)
	}
	if shown := runCLI(t, bin, dir, "show", "onlineshop.api.audit"); !strings.Contains(shown, "Audit") {
		t.Errorf("the element is in the model:\n%s", shown)
	}
	runCLI(t, bin, dir, "validate")

	for _, c := range []struct {
		name string
		args []string
		want string
	}{
		{"unknown parent", []string{"--id", "x", "--kind", "component", "--title", "X", "--parent", "nope"}, `parent "nope" not found`},
		{"parent that is not a container", []string{"--id", "x", "--kind", "component", "--title", "X", "--parent", "customer"}, "not a container"},
		{"duplicate below the parent", []string{"--id", "audit", "--kind", "component", "--title", "X", "--parent", "onlineshop.api"}, "already exists under"},
		{"duplicate at the top level", []string{"--id", "customer", "--kind", "actor", "--title", "X"}, "already exists at top level"},
		{"unknown kind", []string{"--id", "x", "--kind", "nokind", "--title", "X"}, "unknown element kind"},
		{"empty title", []string{"--id", "x", "--kind", "actor", "--title", ""}, "title must not be empty"},
		{"invalid id", []string{"--id", "1x", "--kind", "actor", "--title", "X"}, "invalid element ID"},
	} {
		out, code := runCLIAllowFail(t, bin, dir, append([]string{"add", "element"}, c.args...)...)
		if code != 1 || !strings.Contains(out, c.want) {
			t.Errorf("%s: want exit 1 and %q, got %d:\n%s", c.name, c.want, code, out)
		}
	}
}

func TestWorkspaceValidateListMergeOutputAndErrors(t *testing.T) {
	bin := buildBinary(t)
	cfgText := `{
  "workspace": { "name": "landscape", "description": "all teams" },
  "models": [ { "id": "team_a", "path": "a.jsonc", "prefix": "a" }, { "id": "team_b", "path": "b.jsonc", "elements": ["billing"], "depth": 1 } ],
  "crossModelRelationships": [ { "id": "pay", "from": "team_a:shop", "to": "team_b:billing", "kind": "uses" } ],
  "views": { "all": { "title": "All" } }
}`
	dir, cfg := writeWorkspace(t, cfgText)

	// list: text with the description, the counts, and JSON.
	out := runCLI(t, bin, dir, "workspace", "list", cfg)
	for _, want := range []string{"Workspace: landscape", "Description: all teams", "Prefix: a", "Cross-Model Relationships: 1", "Workspace Views: 1"} {
		if !strings.Contains(out, want) {
			t.Errorf("list lacks %q:\n%s", want, out)
		}
	}
	if out := runCLI(t, bin, dir, "workspace", "list", cfg, "--format", "json"); !json.Valid([]byte(out)) || !strings.Contains(out, `"landscape"`) {
		t.Errorf("list JSON:\n%s", out)
	}

	// validate: ok as text and JSON; a broken model and an unknown key as errors.
	if out := runCLI(t, bin, dir, "workspace", "validate", cfg); !strings.Contains(out, "Workspace configuration is valid (2 models)") {
		t.Errorf("validate:\n%s", out)
	}
	if out := runCLI(t, bin, dir, "workspace", "validate", cfg, "--format", "json"); !strings.Contains(out, `"valid":true`) || !strings.Contains(out, `"models":2`) {
		t.Errorf("validate JSON:\n%s", out)
	}
	merged := filepath.Join(dir, "merged.json")
	if out := runCLI(t, bin, dir, "workspace", "merge", cfg, merged, "--format", "json"); !strings.Contains(out, "Models merged successfully") {
		t.Errorf("merge JSON:\n%s", out)
	}
	if out, code := runCLIAllowFail(t, bin, dir, "workspace", "merge", cfg, merged); code != 2 || !strings.Contains(out, "exists") {
		t.Errorf("merge into an existing file without --force (code %d):\n%s", code, out)
	}
	runCLI(t, bin, dir, "workspace", "merge", cfg, merged, "--force")

	if err := os.WriteFile(filepath.Join(dir, "b.jsonc"), []byte(`{"specification":{"elements":{"system":{"notation":"S"}}},"model":{"billing":{"kind":"nokind","title":"B"}},"views":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	out, code := runCLIAllowFail(t, bin, dir, "workspace", "validate", cfg)
	if code != 2 || !strings.Contains(out, "team_b") || !strings.Contains(out, "validation failed") {
		t.Errorf("a broken model (code %d):\n%s", code, out)
	}
	out, code = runCLIAllowFail(t, bin, dir, "workspace", "validate", cfg, "--format", "json")
	if code != 2 || !strings.Contains(out, `"valid":false`) || !strings.Contains(out, `"errors"`) {
		t.Errorf("a broken model as JSON (code %d):\n%s", code, out)
	}
	if out, code := runCLIAllowFail(t, bin, dir, "workspace", "merge", cfg, filepath.Join(dir, "other.json")); code != 2 || !strings.Contains(out, "merging models") {
		t.Errorf("merge of a broken model (code %d):\n%s", code, out)
	}

	// An unknown key, a missing model file and a missing configuration.
	dir2, cfg2 := writeWorkspace(t, `{ "workspace": { "name": "w" }, "models": [ { "id": "team_a", "path": "a.jsonc", "depthh": 2 } ] }`)
	if out, code := runCLIAllowFail(t, bin, dir2, "workspace", "validate", cfg2); code != 2 || !strings.Contains(out, "unknown key") {
		t.Errorf("an unknown key (code %d):\n%s", code, out)
	}
	dir3, cfg3 := writeWorkspace(t, `{ "workspace": { "name": "w" }, "models": [ { "id": "ghost", "path": "ghost.jsonc" } ] }`)
	for _, sub := range []string{"validate", "merge"} {
		args := []string{"workspace", sub, cfg3}
		if sub == "merge" {
			args = append(args, filepath.Join(dir3, "out.json"))
		}
		if out, code := runCLIAllowFail(t, bin, dir3, args...); code != 2 || !strings.Contains(out, "loading models") {
			t.Errorf("%s with a missing model file (code %d):\n%s", sub, code, out)
		}
	}
	for _, sub := range []string{"validate", "list"} {
		if out, code := runCLIAllowFail(t, bin, dir, "workspace", sub, filepath.Join(dir, "missing.json")); code != 2 || !strings.Contains(out, "loading workspace config") {
			t.Errorf("%s of a missing configuration (code %d):\n%s", sub, code, out)
		}
	}
}

// A shell script that stands in for the draw.io program: it writes the output
// file that --output names, or fails for the page with FAIL in its name.
func writeFakeDrawio(t *testing.T, dir string) string {
	t.Helper()
	fake := filepath.Join(dir, "fake-drawio")
	script := `#!/bin/sh
out=""
while [ "$#" -gt 0 ]; do
  if [ "$1" = "--output" ]; then out="$2"; fi
  shift
done
case "$out" in
  *containers*) echo "boom on containers" >&2; exit 3 ;;
esac
[ -n "$out" ] && echo fake > "$out"
exit 0
`
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return fake
}

func TestExportWithAStandInForDrawio(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for draw.io is a shell script")
	}
	bin := buildBinary(t)
	dir := t.TempDir()
	runCLI(t, bin, dir, "init")
	runCLI(t, bin, dir, "sync")
	fake := writeFakeDrawio(t, dir)
	outDir := filepath.Join(dir, "img")

	// One view, as text and as JSON, with --verbose.
	out := runCLI(t, bin, dir, "export", "--drawio-path", fake, "--view", "context", "--output", outDir, "--verbose")
	if !strings.Contains(out, "Exported:") || !strings.Contains(out, "Using draw.io CLI") || !strings.Contains(out, `Exporting view "context"`) {
		t.Errorf("export of one view:\n%s", out)
	}
	if _, err := os.Stat(outDir); err != nil {
		t.Errorf("the output directory must be created: %v", err)
	}
	out = runCLI(t, bin, dir, "export", "--drawio-path", fake, "--view", "context", "--output", outDir, "--format", "json")
	var res struct {
		Files   []string
		Errors  []string
		Success bool
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil || !res.Success || len(res.Files) != 1 {
		t.Errorf("export JSON: %v\n%s", err, out)
	}

	// All views: one of them fails, which is reported and exits with 1.
	out, code := runCLIAllowFail(t, bin, dir, "export", "--drawio-path", fake, "--output", outDir)
	if code != 1 || !strings.Contains(out, "Exported:") || !strings.Contains(out, `view "containers"`) || !strings.Contains(out, "1 export(s) failed") {
		t.Errorf("a failing view (code %d):\n%s", code, out)
	}
	out, code = runCLIAllowFail(t, bin, dir, "export", "--drawio-path", fake, "--output", outDir, "--format", "json")
	if code != 1 || !strings.Contains(out, `"success": false`) || !strings.Contains(out, `"errors"`) {
		t.Errorf("a failing view as JSON (code %d):\n%s", code, out)
	}

	// The errors before draw.io is started.
	for _, c := range []struct {
		name string
		args []string
		want string
	}{
		{"unknown view", []string{"--view", "nope"}, `view "nope" not found in model`},
		{"unknown image format", []string{"--image-format", "gif"}, "unsupported image format"},
		{"unknown draw.io", []string{"--drawio-path", filepath.Join(dir, "no-such-program")}, ""},
	} {
		out, code := runCLIAllowFail(t, bin, dir, append([]string{"export", "--output", outDir}, c.args...)...)
		if code != 2 || !strings.Contains(out, c.want) {
			t.Errorf("%s: want exit 2 and %q, got %d:\n%s", c.name, c.want, code, out)
		}
	}

	// A diagram without the page of the view, and a model without views.
	runCLI(t, bin, dir, "add", "view", "extra", "--title", "Extra", "--include", "customer")
	if out, code := runCLIAllowFail(t, bin, dir, "export", "--drawio-path", fake, "--view", "extra", "--output", outDir); code != 2 || !strings.Contains(out, "no matching pages") {
		t.Errorf("a view without a page (code %d):\n%s", code, out)
	}
	empty := t.TempDir()
	writeFile(t, filepath.Join(empty, "architecture.jsonc"), `{"specification":{"elements":{"actor":{"notation":"Actor"}}},"model":{},"views":{}}`)
	if out, code := runCLIAllowFail(t, bin, empty, "export", "--drawio-path", fake); code != 2 || !strings.Contains(out, "no views to export") {
		t.Errorf("a model without views (code %d):\n%s", code, out)
	}
	if out, code := runCLIAllowFail(t, bin, dir, "export", "--drawio-path", fake, "--output", outDir, "--drawio", filepath.Join(dir, "missing.drawio")); code != 2 || !strings.Contains(out, "loading draw.io file") {
		t.Errorf("a missing diagram (code %d):\n%s", code, out)
	}
}
