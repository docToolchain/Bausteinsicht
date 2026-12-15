package sync

import (
	"testing"

	"github.com/beevik/etree"
	"github.com/docToolchain/Bausteinsicht/internal/drawio"
	"github.com/docToolchain/Bausteinsicht/internal/model"
)

// draw.io serializes a UserObject (<object>) with its id as the LAST attribute.
// Every <object> that sync writes must follow that order, otherwise draw.io
// re-orders it on the next save and the file flips back and forth in git — the
// exact churn #851 removes. The byte-level self-close spacing is covered in
// internal/drawio; these tests guard the attribute order of the <object>s that
// internal/sync emits (element shapes, the back-nav button, doc-link icons and
// the metadata/legend boxes), which draw.io's byte-identity test cannot see
// because they are built here, not in internal/drawio.

// assertObjectIDLast fails unless obj's final attribute is "id".
func assertObjectIDLast(t *testing.T, obj *etree.Element) {
	t.Helper()
	if len(obj.Attr) == 0 {
		t.Errorf("<object> has no attributes")
		return
	}
	last := obj.Attr[len(obj.Attr)-1]
	if last.Key != "id" {
		keys := make([]string, len(obj.Attr))
		for i, a := range obj.Attr {
			keys[i] = a.Key
		}
		t.Errorf("<object id=%q>: last attribute is %q, want \"id\"; order: %v",
			obj.SelectAttrValue("id", ""), last.Key, keys)
	}
}

// assertAllObjectsIDLast checks every <object> anywhere under root.
func assertAllObjectsIDLast(t *testing.T, root *etree.Element) {
	t.Helper()
	objs := root.FindElements(".//object")
	if len(objs) == 0 {
		t.Fatal("no <object> elements found to check")
	}
	for _, obj := range objs {
		assertObjectIDLast(t, obj)
	}
}

func TestCreateDocIcon_IDAttributeLast(t *testing.T) {
	root := etree.NewDocument().CreateElement("root")
	// Set href and tooltip so the branches that append those attributes run;
	// id must still end up last, after all of them.
	createDocIcon(root, "1", docIcon{
		id:      "doclink-api-link",
		glyph:   "L",
		fill:    "#ffffff",
		stroke:  "#000000",
		href:    "architecture.adoc#sec-backend",
		tooltip: "Open documentation",
	}, 10, 20)

	obj := root.SelectElement("object")
	if obj == nil {
		t.Fatal("createDocIcon produced no <object>")
	}
	assertObjectIDLast(t, obj)
}

func TestCreateBackNavButton_IDAttributeLast(t *testing.T) {
	doc := drawio.NewDocument()
	page := doc.AddPage("view-shop", "Shop detail")
	m := &model.BausteinsichtModel{
		Model: map[string]model.Element{
			"shop": {Kind: "container", Title: "Shop"},
		},
		Views: map[string]model.View{
			// "overview" is the parent: it includes "shop", so the child view
			// scoped to "shop" gets a back button pointing at it.
			"overview": {Title: "Overview", Include: []string{"shop"}},
			"shop":     {Title: "Shop detail", Scope: "shop"},
		},
	}

	createBackNavButton(page, "shop", "shop", m)

	obj := findObjectByID(page.Root(), navBackPrefix+"shop")
	if obj == nil {
		t.Fatal("createBackNavButton produced no back-nav <object> (parent view not resolved?)")
	}
	assertObjectIDLast(t, obj)
}

// TestSyncObjects_IDAttributeLast is the golden check Paul asked for: render a
// real page through Run and assert id-last on every <object> the pipeline
// produced (the element shape and its doc-link icon here).
func TestSyncObjects_IDAttributeLast(t *testing.T) {
	ts := minimalTemplates(t)
	m := &model.BausteinsichtModel{
		Model: map[string]model.Element{
			"api": {Kind: "container", Title: "API", Link: "architecture.adoc#sec-backend"},
		},
	}
	doc := emptyDoc()

	Run(m, doc, emptyState(), ts, nil)

	page := requireFirstPage(t, doc)
	assertAllObjectsIDLast(t, page.Root())
}
