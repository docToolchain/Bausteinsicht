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

	if n := page.NormalizeCellIDs(); n != 1 {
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
	if n := page.NormalizeCellIDs(); n != 0 {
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

	if n := doc.Pages()[0].NormalizeCellIDs(); n != 0 {
		t.Errorf("normalized %d element cells, want 0 (the collision must be skipped)", n)
	}
	got := ids(t, doc)
	for _, want := range []string{"object:ctx--a<|a|>", "object:x1<|a|>"} {
		if !strings.Contains(got, want) {
			t.Errorf("clashing cell not left untouched (missing %q):\n%s", want, got)
		}
	}
}
