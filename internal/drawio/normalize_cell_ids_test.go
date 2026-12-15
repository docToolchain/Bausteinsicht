package drawio

import (
	"strings"
	"testing"

	"github.com/beevik/etree"
)

// A hand-drawn element carries draw.io's own random cell id ("x1") while an
// element placed by forward sync follows the "<view>--<id>" convention.
const normalizeDoc = `<mxfile><diagram id="view-ctx" name="Ctx"><mxGraphModel><root>
<mxCell id="0"/><mxCell id="1" parent="0"/>
<object id="ctx--shop.api" bausteinsicht_id="shop.api"><mxCell vertex="1" parent="1"/></object>
<object id="x1" bausteinsicht_id="shop.recs"><mxCell vertex="1" parent="1"><mxGeometry x="40" y="440" as="geometry"/></mxCell></object>
<mxCell id="x1-title" value="Recs" vertex="1" parent="x1"/>
<mxCell id="rel-ctx--shop.api-x1-0" edge="1" source="ctx--shop.api" target="x1" parent="1"/>
</root></mxGraphModel></diagram></mxfile>`

// NormalizeCellIDs rewrites the drawn cell "x1" to the page-scoped convention
// "ctx--shop.recs", carries its sub-cell and the connector that ends at it
// across to the new id, and leaves a cell that already follows the convention
// untouched (#847).
func TestPage_NormalizeCellIDs(t *testing.T) {
	d := etree.NewDocument()
	if err := d.ReadFromString(normalizeDoc); err != nil {
		t.Fatal(err)
	}
	doc := &Document{tree: d}
	page := doc.Pages()[0]

	if n, _ := page.NormalizeCellIDs(); n != 1 {
		t.Errorf("normalized %d element cells, want 1", n)
	}

	got := ids(t, doc)
	for _, want := range []string{
		"object:ctx--shop.api<|shop.api|>",                                          // already convention — unchanged
		"object:ctx--shop.recs<|shop.recs|>",                                        // x1 -> convention
		"mxCell:ctx--shop.recs-title<ctx--shop.recs||>",                             // sub-cell follows
		"mxCell:rel-ctx--shop.api-ctx--shop.recs-0<1||ctx--shop.api>ctx--shop.recs", // connector endpoint remapped
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "x1") {
		t.Errorf("the drawn id \"x1\" still appears after normalization:\n%s", got)
	}

	// Idempotent: a second pass finds nothing to rename.
	if n, _ := page.NormalizeCellIDs(); n != 0 {
		t.Errorf("second pass normalized %d cells, want 0", n)
	}
}

// A duplicate bausteinsicht_id (one cell already at the convention, one drawn)
// must not make NormalizeCellIDs rename the drawn cell onto the taken id and
// create a duplicate; the clashing cell is left untouched (#847 review).
func TestPage_NormalizeCellIDs_SkipsCollision(t *testing.T) {
	const collisionDoc = `<mxfile><diagram id="view-ctx" name="Ctx"><mxGraphModel><root>
<mxCell id="0"/><mxCell id="1" parent="0"/>
<object id="ctx--a" bausteinsicht_id="a"><mxCell vertex="1" parent="1"/></object>
<object id="x1" bausteinsicht_id="a"><mxCell vertex="1" parent="1"/></object>
</root></mxGraphModel></diagram></mxfile>`
	d := etree.NewDocument()
	if err := d.ReadFromString(collisionDoc); err != nil {
		t.Fatal(err)
	}
	doc := &Document{tree: d}

	if n, _ := doc.Pages()[0].NormalizeCellIDs(); n != 0 {
		t.Errorf("normalized %d element cells, want 0 (the collision must be skipped)", n)
	}
	got := ids(t, doc)
	for _, want := range []string{"object:ctx--a<|a|>", "object:x1<|a|>"} {
		if !strings.Contains(got, want) {
			t.Errorf("clashing cell not left untouched (missing %q):\n%s", want, got)
		}
	}
}

// A sub-cell that hangs on a renamed cell through an <object> wrapper (a
// doc-link icon whose inner mxCell has parent="x1"), and a label that hangs on
// a renamed connector ("<connector>-tech"), must get the new cell id too —
// otherwise the next sync creates a second icon and recreates the label, losing
// its position (#847 review, finding 1).
func TestPage_NormalizeCellIDs_SubCellsFollow(t *testing.T) {
	const doc = `<mxfile><diagram id="view-ctx" name="Ctx"><mxGraphModel><root>
<mxCell id="0"/><mxCell id="1" parent="0"/>
<object id="x1" bausteinsicht_id="a"><mxCell vertex="1" parent="1"><mxGeometry x="40" y="40" as="geometry"/></mxCell></object>
<object id="ctx--b" bausteinsicht_id="b"><mxCell vertex="1" parent="1"/></object>
<object id="doclink-x1-link" label="L" link="a.adoc"><mxCell vertex="1" parent="x1"/></object>
<mxCell id="rel-x1-ctx--b-0" edge="1" source="x1" target="ctx--b" parent="1"/>
<mxCell id="rel-x1-ctx--b-0-tech" value="HTTP" vertex="1" parent="rel-x1-ctx--b-0"/>
</root></mxGraphModel></diagram></mxfile>`
	d := etree.NewDocument()
	if err := d.ReadFromString(doc); err != nil {
		t.Fatal(err)
	}
	document := &Document{tree: d}
	root := document.Pages()[0].Root()

	if n, _ := document.Pages()[0].NormalizeCellIDs(); n != 1 {
		t.Fatalf("normalized %d element cells, want 1", n)
	}

	// The icon object id and the connector-tech label id carry the new cell id.
	for _, want := range []string{"doclink-ctx--a-link", "rel-ctx--a-ctx--b-0", "rel-ctx--a-ctx--b-0-tech"} {
		if root.FindElement("//*[@id='"+want+"']") == nil {
			t.Errorf("expected a cell with id %q after normalization", want)
		}
	}
	// The icon's inner mxCell parent moved with it.
	if icon := root.FindElement("//object[@id='doclink-ctx--a-link']/mxCell"); icon != nil {
		if p := icon.SelectAttrValue("parent", ""); p != "ctx--a" {
			t.Errorf("icon inner mxCell parent = %q, want \"ctx--a\"", p)
		}
	}
	// No id or reference still carries the drawn "x1".
	out, _ := d.WriteToString()
	if strings.Contains(out, "x1") {
		t.Errorf("the drawn id \"x1\" still appears after normalization:\n%s", out)
	}
}

// A drawn element whose convention id is already occupied by an unmanaged cell
// (one that carries no bausteinsicht_id) cannot be normalized; instead of
// leaving its edges dangling silently, NormalizeCellIDs returns a warning that
// names the element and the id (#847 review, finding 2).
func TestPage_NormalizeCellIDs_WarnsOnTakenID(t *testing.T) {
	const doc = `<mxfile><diagram id="view-ctx" name="Ctx"><mxGraphModel><root>
<mxCell id="0"/><mxCell id="1" parent="0"/>
<mxCell id="ctx--a" vertex="1" parent="1"/>
<object id="x1" bausteinsicht_id="a"><mxCell vertex="1" parent="1"/></object>
</root></mxGraphModel></diagram></mxfile>`
	d := etree.NewDocument()
	if err := d.ReadFromString(doc); err != nil {
		t.Fatal(err)
	}
	document := &Document{tree: d}

	n, warnings := document.Pages()[0].NormalizeCellIDs()
	if n != 0 {
		t.Errorf("normalized %d cells, want 0 (the id is taken)", n)
	}
	if len(warnings) != 1 {
		t.Fatalf("got %d warnings, want 1: %v", len(warnings), warnings)
	}
	for _, want := range []string{"x1", "ctx--a", "dangle"} {
		if !strings.Contains(warnings[0], want) {
			t.Errorf("warning %q does not mention %q", warnings[0], want)
		}
	}
}
