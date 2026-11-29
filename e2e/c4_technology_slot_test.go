package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestExportDiagramKeepsTheDescriptionOfAContainerInItsSlot (#828): a container
// without technology had its description written into the technology slot of the
// C4 macro, so the diagram showed it as a technology.
func TestExportDiagramKeepsTheDescriptionOfAContainerInItsSlot(t *testing.T) {
	bin := buildBinary(t)
	dir := t.TempDir()
	const model = `{
  "specification": { "elements": { "system": { "notation": "System", "container": true }, "container": { "notation": "Container" } } },
  "model": {
    "shop": { "kind": "system", "title": "Shop", "children": {
      "api": { "kind": "container", "title": "API", "description": "Serves the orders" }
    } }
  },
  "relationships": [],
  "views": { "c": { "title": "C", "scope": "shop", "include": ["shop.*"] } }
}`
	if err := os.WriteFile(filepath.Join(dir, "architecture.jsonc"), []byte(model), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"plantuml", "mermaid"} {
		out := runCLI(t, bin, dir, "export-diagram", "--diagram-format", format, "--view", "c", "--model", "architecture.jsonc")
		if !strings.Contains(out, `Container(shop_api, "API", "", "Serves the orders")`) {
			t.Errorf("%s: the description must be the fourth argument, after an empty technology:\n%s", format, out)
		}
	}
}
