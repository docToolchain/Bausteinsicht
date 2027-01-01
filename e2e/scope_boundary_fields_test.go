package e2e

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/drawio"
	bsync "github.com/docToolchain/Bausteinsicht/internal/sync"
)

func syncNewScopeBoundary(t *testing.T, description string) (string, string) {
	t.Helper()
	initial := `// architecture.jsonc, step 1
{
  "specification": { "elements": {
    "system":    { "notation": "Software System", "container": true },
    "container": { "notation": "Container", "container": true },
    "component": { "notation": "Component" } } },
  "model": { "s": { "kind": "system", "title": "S", "children": {
    "c": { "kind": "container", "title": "C",
           "description": "` + description + `" } } } },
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
	return dir, edited
}

// #874: changing technology and adding a scoped view in the same sync
// used to turn the boundary's display text into model edits on later runs.
func TestSyncNewScopeBoundaryPreservesFields(t *testing.T) {
	bin := buildBinary(t)
	dir, edited := syncNewScopeBoundary(t, "A description that is clearly longer than sixty characters in total")
	path := filepath.Join(dir, "architecture.jsonc")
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
			if tc.name == "upgrade" {
				recordDiagramHash(t, dir, diagram)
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

// The same ordinary cell can be missing technology because the last sync
// wrote it that way or because the user deleted the attribute afterwards.
func TestSyncBoundaryTechnologyDeletion(t *testing.T) {
	bin := buildBinary(t)
	const (
		removeAttr = "upgrade then remove boundary attribute"
		removeLine = "upgrade then remove boundary line"
	)
	for _, name := range []string{
		"upgrade", "delete", "unknown hash", removeAttr, removeLine,
		"upgrade then rename", "delete then rename", "unknown hash then rename",
	} {
		t.Run(name, func(t *testing.T) {
			scenario, rename := strings.CutSuffix(name, " then rename")
			dir, edited := syncNewScopeBoundary(t, strings.Repeat("a", 59)+"…")
			diagram := filepath.Join(dir, "architecture.drawio")
			doc := assertDrawioWellFormed(t, diagram)
			page := mustGetPage(t, doc, "containers")
			obj := page.FindElement("s.c")
			if obj == nil || obj.SelectAttrValue("technology", "") != "Go" {
				t.Fatal("expected the ordinary cell to carry Go")
			}
			obj.RemoveAttr("technology")
			if _, tech, _ := page.ReadElementFields(obj); tech != "" {
				t.Fatal("expected technology only in the attribute")
			}
			if err := drawio.SaveDocument(diagram, doc); err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "upgrade":
				recordDiagramHash(t, dir, diagram)
			case removeAttr, removeLine:
				recordDiagramHash(t, dir, diagram)
				boundary := mustGetPage(t, doc, "components").FindElement("s.c")
				if boundary == nil {
					t.Fatal("missing boundary")
				}
				if scenario == removeAttr {
					boundary.RemoveAttr("technology")
				} else {
					boundary.CreateAttr("label", drawio.GenerateLabel("C", "", boundary.SelectAttrValue("tooltip", "")))
				}
				if err := drawio.SaveDocument(diagram, doc); err != nil {
					t.Fatal(err)
				}
			default:
				edited = strings.Replace(edited, `"technology": "Go"`, `"technology": ""`, 1)
				if scenario == "unknown hash" {
					recordDiagramHash(t, dir, "")
				}
			}
			// Migrating the IDs must not acknowledge pending diagram edits (#874).
			if rename {
				runCLI(t, bin, dir, "rename", "--id", "s.c", "--to", "api")
				edited = strings.NewReplacer(`"c":`, `"api":`, `"s.c`, `"s.api`).Replace(edited)
			}
			out := runCLI(t, bin, dir, "sync")
			if (scenario == "unknown hash" || scenario == removeAttr || scenario == removeLine) && !strings.Contains(out, "Technology conflict") {
				t.Errorf("missing conflict warning: %s", out)
			}
			for i := 0; i < 4; i++ {
				if i > 0 {
					out = runCLI(t, bin, dir, "sync")
					if !strings.Contains(out, "Already in sync") {
						t.Fatalf("unexpected further change: %s", out)
					}
				}
				if got := readFile(t, filepath.Join(dir, "architecture.jsonc")); got != edited {
					t.Fatalf("unexpected model after sync: %s\n%s", got, out)
				}
			}
		})
	}
}

// Old sync saved the hash of the already damaged diagram. Keep the state
// checksum valid so these fixtures exercise the same path as a real upgrade.
func recordDiagramHash(t *testing.T, dir, diagram string) {
	t.Helper()
	path := filepath.Join(dir, ".bausteinsicht-sync")
	state, err := bsync.LoadState(path)
	if err != nil {
		t.Fatal(err)
	}
	state.DrawioHash = ""
	if diagram != "" {
		state.DrawioHash, err = bsync.ComputeHash(diagram)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := bsync.SaveState(path, state); err != nil {
		t.Fatal(err)
	}
}
