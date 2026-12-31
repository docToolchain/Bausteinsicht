package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// #874: changing technology and adding a scoped view in the same sync
// used to turn the boundary's display text into model edits on later runs.
func TestSyncNewScopeBoundaryPreservesFields(t *testing.T) {
	const initial = `// architecture.jsonc, step 1
{
  "specification": { "elements": {
    "system":    { "notation": "Software System", "container": true },
    "container": { "notation": "Container", "container": true },
    "component": { "notation": "Component" } } },
  "model": { "s": { "kind": "system", "title": "S", "children": {
    "c": { "kind": "container", "title": "C",
           "description": "A description that is clearly longer than sixty characters in total" } } } },
  "views": { "containers": { "title": "Containers", "scope": "s", "include": ["s.*"] } }
}`
	bin, dir := buildBinary(t), t.TempDir()
	path := filepath.Join(dir, "architecture.jsonc")
	writeFile(t, path, initial)
	runCLI(t, bin, dir, "sync")

	edited := strings.NewReplacer(
		`"title": "C",`, `"title": "C", "technology": "Go", "children": {"x": {"kind": "component", "title": "X"}},`,
		`"views": {`, `"views": { "components": {"title": "Components", "scope": "s.c", "include": ["s.c.*"]},`,
	).Replace(initial)
	writeFile(t, path, edited)
	runCLI(t, bin, dir, "sync")
	doc := assertDrawioWellFormed(t, filepath.Join(dir, "architecture.drawio"))
	boundary := mustGetPage(t, doc, "components").FindElement("s.c")
	if boundary == nil || boundary.SelectAttrValue("bausteinsicht_kind", "") != "container_boundary" {
		t.Fatal("s.c was not rendered as the components boundary")
	}
	if got := boundary.SelectAttrValue("technology", ""); got != "Go" {
		t.Errorf("boundary technology = %q", got)
	}
	if got := boundary.SelectAttrValue("tooltip", ""); got != "A description that is clearly longer than sixty characters in total" {
		t.Errorf("boundary tooltip = %q", got)
	}
	for i := 1; i <= 3; i++ {
		out := runCLI(t, bin, dir, "sync")
		if !strings.Contains(out, "Already in sync") {
			t.Errorf("extra sync %d should be a no-op: %s", i, out)
		}
		if got := readFile(t, path); got != edited {
			t.Errorf("extra sync %d changed the JSONC:\n%s\n%s", i, got, out)
		}
	}
}
