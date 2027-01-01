package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var (
	shapeWidthReU   = regexp.MustCompile(`(?s)bausteinsicht_id="u".*?<mxGeometry[^>]*\bwidth="([0-9.]+)"`)
	titleWidthReU   = regexp.MustCompile(`(?s)<mxCell id="[^"]*u-title".*?<mxGeometry[^>]*\bwidth="([0-9.]+)"`)
	anyGeomWidthDup = regexp.MustCompile(`width="([0-9.]+)"`)
	shapeHeightReU  = regexp.MustCompile(`(?s)(bausteinsicht_id="u".*?<mxGeometry[^>]*\bheight=")([0-9.]+)(")`)
)

func heightOf(t *testing.T, xml string) float64 {
	t.Helper()
	m := shapeHeightReU.FindStringSubmatch(xml)
	if m == nil {
		t.Fatalf("no shape height for u found in:\n%s", xml)
	}
	v, _ := strconv.ParseFloat(m[2], 64)
	return v
}

func widthOf(t *testing.T, re *regexp.Regexp, xml, what string) float64 {
	t.Helper()
	m := re.FindStringSubmatch(xml)
	if m == nil {
		t.Fatalf("no %s width found in:\n%s", what, xml)
	}
	v, _ := strconv.ParseFloat(m[1], 64)
	return v
}

// #881: after a shape is widened in draw.io its text fields keep their old width
// and clip the text. `repair-boxes` makes them span the shape; `--dry-run` only
// reports; and `sync` warns that broken boxes exist and points at the command.
func TestRepairBoxes_RefitsTextToResizedShape(t *testing.T) {
	bin := buildBinary(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "m.jsonc")
	if err := os.WriteFile(path, []byte(`{"specification":{"elements":{"system":{"notation":"System"}},"relationships":{"uses":{"notation":"uses"}}},
 "model":{"u":{"kind":"system","title":"Billing","technology":"Go","description":"Handles invoices and payments"},"s":{"kind":"system","title":"Core"}},
 "relationships":[{"from":"u","to":"s","kind":"uses","label":"calls"}],
 "views":{"v":{"title":"V","include":["*"]}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	drawioPath := filepath.Join(dir, "architecture.drawio")

	runCLI(t, bin, dir, "--model", path, "sync")

	// The user widens the shape of element u by 200px in draw.io; its text
	// sub-cells keep their old width and now clip the text.
	before, err := os.ReadFile(drawioPath)
	if err != nil {
		t.Fatal(err)
	}
	oldShapeW := widthOf(t, shapeWidthReU, string(before), "shape of u")
	newShapeW := oldShapeW + 200
	widened := shapeWidthReU.ReplaceAllStringFunc(string(before), func(s string) string {
		return anyGeomWidthDup.ReplaceAllString(s, `width="`+strconv.FormatFloat(newShapeW, 'f', -1, 64)+`"`)
	})
	if widened == string(before) {
		t.Fatal("failed to widen the shape of u in the diagram")
	}
	if err := os.WriteFile(drawioPath, []byte(widened), 0o644); err != nil {
		t.Fatal(err)
	}
	if w := widthOf(t, titleWidthReU, widened, "title of u"); w != oldShapeW {
		t.Fatalf("precondition: title width %v, want the stale %v", w, oldShapeW)
	}

	// sync notices the broken boxes and points at repair-boxes.
	_, stderr, code := runCLISplit(t, bin, dir, "--model", path, "sync")
	if code != 0 {
		t.Fatalf("sync exit %d: %s", code, stderr)
	}
	if !strings.Contains(stderr, "repair-boxes") || !strings.Contains(stderr, "no longer fit") {
		t.Errorf("sync did not warn about broken boxes:\n%s", stderr)
	}

	// Dry run reports but writes nothing.
	snapshot, err := os.ReadFile(drawioPath)
	if err != nil {
		t.Fatal(err)
	}
	out := runCLI(t, bin, dir, "--model", path, "repair-boxes", "--dry-run")
	if !strings.Contains(out, "Would refit") || !strings.Contains(out, "- u (") {
		t.Errorf("dry run did not report element u:\n%s", out)
	}
	after, err := os.ReadFile(drawioPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(snapshot) {
		t.Error("dry run changed the diagram")
	}

	// Apply: the title cell now spans the resized shape.
	out = runCLI(t, bin, dir, "--model", path, "repair-boxes")
	if !strings.Contains(out, "Refitted") {
		t.Errorf("repair did not report work:\n%s", out)
	}
	repaired, err := os.ReadFile(drawioPath)
	if err != nil {
		t.Fatal(err)
	}
	if w := widthOf(t, titleWidthReU, string(repaired), "title of u"); w != newShapeW {
		t.Errorf("title width %v after repair, want the shape width %v", w, newShapeW)
	}

	// Idempotent: a second run finds nothing to do.
	out = runCLI(t, bin, dir, "--model", path, "repair-boxes")
	if !strings.Contains(out, "already fit") {
		t.Errorf("repair was not idempotent:\n%s", out)
	}
}

// #882 migration: repair-boxes adds the pinX/pinY keys to a diagram made
// before pins existed, so its text follows the shape on resize. Dry run reports
// only; apply writes; a second run is idempotent.
func TestRepairBoxes_AddsPinsToPrePinDiagram(t *testing.T) {
	bin := buildBinary(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "m.jsonc")
	if err := os.WriteFile(path, []byte(`{"specification":{"elements":{"system":{"notation":"System"}},"relationships":{"uses":{"notation":"uses"}}},
 "model":{"u":{"kind":"system","title":"Billing","technology":"Go","description":"Handles invoices and payments"},"s":{"kind":"system","title":"Core"}},
 "relationships":[{"from":"u","to":"s","kind":"uses","label":"calls"}],
 "views":{"v":{"title":"V","include":["*"]}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	drawioPath := filepath.Join(dir, "architecture.drawio")

	runCLI(t, bin, dir, "--model", path, "sync")

	// Simulate a pre-pin diagram: strip the pins that sync wrote.
	synced, err := os.ReadFile(drawioPath)
	if err != nil {
		t.Fatal(err)
	}
	stripped := strings.ReplaceAll(strings.ReplaceAll(string(synced), "pinX=both;", ""), "pinY=top;", "")
	if strings.Contains(stripped, "pinX=both") {
		t.Fatal("failed to strip pins from the diagram")
	}
	if err := os.WriteFile(drawioPath, []byte(stripped), 0o644); err != nil {
		t.Fatal(err)
	}

	// Dry run reports but writes nothing.
	snapshot, err := os.ReadFile(drawioPath)
	if err != nil {
		t.Fatal(err)
	}
	out := runCLI(t, bin, dir, "--model", path, "repair-boxes", "--dry-run")
	if !strings.Contains(out, "Would refit") || !strings.Contains(out, "- u (") {
		t.Errorf("dry run did not report element u:\n%s", out)
	}
	after, err := os.ReadFile(drawioPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(snapshot) {
		t.Error("dry run changed the diagram")
	}

	// Apply: the pins come back.
	out = runCLI(t, bin, dir, "--model", path, "repair-boxes")
	if !strings.Contains(out, "Refitted") {
		t.Errorf("repair did not report work:\n%s", out)
	}
	repaired, err := os.ReadFile(drawioPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(repaired), "pinX=both") || !strings.Contains(string(repaired), "pinY=top") {
		t.Error("repair-boxes did not re-add the pins")
	}

	// Idempotent: a second run finds nothing to do.
	out = runCLI(t, bin, dir, "--model", path, "repair-boxes")
	if !strings.Contains(out, "already fit") {
		t.Errorf("repair was not idempotent:\n%s", out)
	}
}

// #881 (review): after a shape is SHRUNK in draw.io a text field can hang out
// below its bottom while its width still matches. `sync` must still warn, and
// `repair-boxes` must grow the shape to contain the fields (dry run reports
// only, apply writes, second run is idempotent).
func TestRepairBoxes_GrowsShapeShrunkBelowItsText(t *testing.T) {
	bin := buildBinary(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "m.jsonc")
	if err := os.WriteFile(path, []byte(`{"specification":{"elements":{"system":{"notation":"System"}},"relationships":{"uses":{"notation":"uses"}}},
 "model":{"u":{"kind":"system","title":"Billing","technology":"Go","description":"Handles invoices and payments"},"s":{"kind":"system","title":"Core"}},
 "relationships":[{"from":"u","to":"s","kind":"uses","label":"calls"}],
 "views":{"v":{"title":"V","include":["*"]}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	drawioPath := filepath.Join(dir, "architecture.drawio")

	runCLI(t, bin, dir, "--model", path, "sync")

	// The user drags the bottom of element u up to 20px, far below its text.
	before, err := os.ReadFile(drawioPath)
	if err != nil {
		t.Fatal(err)
	}
	const shrunk = 20.0
	shrinkenXML := shapeHeightReU.ReplaceAllString(string(before), `${1}`+strconv.FormatFloat(shrunk, 'f', -1, 64)+`${3}`)
	if shrinkenXML == string(before) {
		t.Fatal("failed to shrink the shape of u in the diagram")
	}
	if err := os.WriteFile(drawioPath, []byte(shrinkenXML), 0o644); err != nil {
		t.Fatal(err)
	}

	// sync notices the overflowing boxes and points at repair-boxes.
	_, stderr, code := runCLISplit(t, bin, dir, "--model", path, "sync")
	if code != 0 {
		t.Fatalf("sync exit %d: %s", code, stderr)
	}
	if !strings.Contains(stderr, "repair-boxes") || !strings.Contains(stderr, "no longer fit") {
		t.Errorf("sync did not warn about the overflowing box:\n%s", stderr)
	}

	// Dry run reports but writes nothing.
	snapshot, err := os.ReadFile(drawioPath)
	if err != nil {
		t.Fatal(err)
	}
	out := runCLI(t, bin, dir, "--model", path, "repair-boxes", "--dry-run")
	if !strings.Contains(out, "Would refit") || !strings.Contains(out, "- u (") {
		t.Errorf("dry run did not report element u:\n%s", out)
	}
	after, err := os.ReadFile(drawioPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(snapshot) {
		t.Error("dry run changed the diagram")
	}

	// Apply: the shape grows back to contain its text fields.
	out = runCLI(t, bin, dir, "--model", path, "repair-boxes")
	if !strings.Contains(out, "Refitted") {
		t.Errorf("repair did not report work:\n%s", out)
	}
	repaired, err := os.ReadFile(drawioPath)
	if err != nil {
		t.Fatal(err)
	}
	if h := heightOf(t, string(repaired)); h <= shrunk {
		t.Errorf("shape height %v after repair, want it grown above the shrunk %v", h, shrunk)
	}

	// Idempotent: a second run finds nothing to do.
	out = runCLI(t, bin, dir, "--model", path, "repair-boxes")
	if !strings.Contains(out, "already fit") {
		t.Errorf("repair was not idempotent:\n%s", out)
	}
}
