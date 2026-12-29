package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #882: sync pins the element text sub-cells (pinX=both;pinY=top) so their
// width follows the shape when it is resized by hand in draw.io (>= 33.0.2).
func TestSync_PinsTextSubCells(t *testing.T) {
	bin := buildBinary(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "m.jsonc")
	if err := os.WriteFile(path, []byte(`{"specification":{"elements":{"system":{"notation":"System"}},"relationships":{"uses":{"notation":"uses"}}},
 "model":{"u":{"kind":"system","title":"Billing","technology":"Go","description":"Handles invoices and payments"},"s":{"kind":"system","title":"Core","technology":"Go","description":"Shared core services"}},
 "relationships":[{"from":"u","to":"s","kind":"uses","label":"calls"}],
 "views":{"v":{"title":"V","include":["*"]}}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	runCLI(t, bin, dir, "--model", path, "sync")

	data, err := os.ReadFile(filepath.Join(dir, "architecture.drawio"))
	if err != nil {
		t.Fatal(err)
	}
	xml := string(data)
	// Both systems have title/tech/desc sub-cells → at least six pinned cells.
	if n := strings.Count(xml, "pinX=both"); n < 6 {
		t.Errorf("expected pinned text sub-cells (pinX=both), found %d:\n%s", n, xml)
	}
	if !strings.Contains(xml, "pinY=top") {
		t.Error("expected pinY=top on text sub-cells")
	}
}
