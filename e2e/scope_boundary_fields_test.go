package e2e

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/drawio"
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

// #874: a boundary and an ordinary view of the same element can disagree
// after an upgrade or an edit made in the draw.io data panel.
func TestSyncScopeBoundaryEdits(t *testing.T) {
	bin := buildBinary(t)
	preview := "A description that is clearly longer than sixty characters …"
	for _, tc := range []struct {
		name, desc, tech string
	}{
		{"upgrade", preview, "Go"},
		{"escaped less than", "&lt;" + strings.Repeat("a", 57), "Go"},
		{"description entity", "&amp;lt;" + strings.Repeat("a", 53), "Go"},
		{"technology entity", "Service", "A&amp;amp;B"},
		{"attribute and title", "Service", "Go"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "architecture.jsonc")
			diagram := filepath.Join(dir, "architecture.drawio")
			want := strings.Replace(multiPageModel, `"title": "Shop"`,
				`"title": "Shop", "description": "`+tc.desc+`", "technology": "`+tc.tech+`"`, 1)
			writeFile(t, path, want)
			runCLI(t, bin, dir, "sync")
			doc := assertDrawioWellFormed(t, diagram)
			boundary := mustGetPage(t, doc, "inner").FindElement("shop")
			if boundary == nil {
				t.Fatal("missing shop boundary")
			}
			switch tc.name {
			case "upgrade":
				// Old sync left the preview in the model and lost both
				// technology representations on the ordinary page.
				page := mustGetPage(t, doc, "ctx")
				obj := page.FindElement("shop")
				if obj == nil {
					t.Fatal("missing shop")
				}
				obj.RemoveAttr("technology")
				root := page.Root()
				if root == nil {
					t.Fatal("missing ordinary page root")
				}
				if cell := root.FindElement("mxCell[@id='ctx--shop-tech']"); cell != nil {
					root.RemoveChild(cell)
				}
			case "description entity", "escaped less than":
				boundary.RemoveAttr("tooltip")
			case "attribute and title":
				boundary.CreateAttr("technology", "Rust")
				want = strings.Replace(want, `"Shop"`, `"Renamed"`, 1)
				writeFile(t, path, want)
				want = strings.Replace(want, `"Go"`, `"Rust"`, 1)
			}
			if err := drawio.SaveDocument(diagram, doc); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 4; i++ {
				out := runCLI(t, bin, dir, "sync")
				if got := readFile(t, path); got != want {
					t.Fatalf("sync %d changed model unexpectedly:\n%s\n%s", i+1, got, out)
				}
				if i > 0 && !strings.Contains(out, "Already in sync") {
					t.Fatalf("sync %d did not converge: %s", i+1, out)
				}
			}
		})
	}
}
