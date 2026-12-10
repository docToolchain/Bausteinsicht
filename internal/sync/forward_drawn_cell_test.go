package sync

import (
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/drawio"
	"github.com/docToolchain/Bausteinsicht/internal/model"
)

// TestApplyForward_ConnectorToDrawnCellResolves (#847): an element drawn in
// draw.io keeps draw.io's own random cell id (e.g. "x1"), not the page-scoped
// "<view>--<id>" convention. A relationship to such an element must still
// render as a connector whose endpoint points at that cell. Before the fix the
// forward pass built the endpoint from the convention ("containers--shop.recs"),
// a cell that did not exist, so the edge dangled and was invisible.
func TestApplyForward_ConnectorToDrawnCellResolves(t *testing.T) {
	doc := drawio.NewDocument()
	doc.AddPage("view-containers", "Container View")
	ts := minimalTemplates(t)

	// A hand-drawn element: draw.io assigned the cell its own random id "x1"
	// and carried only the bausteinsicht_id, not the "<view>--<id>" convention.
	page := requirePage(t, doc, "view-containers")
	root := page.Root()
	obj := root.CreateElement("object")
	obj.CreateAttr("id", "x1")
	obj.CreateAttr("label", "Recs")
	obj.CreateAttr("bausteinsicht_id", "shop.recs")
	obj.CreateAttr("bausteinsicht_kind", "container")
	cell := obj.CreateElement("mxCell")
	cell.CreateAttr("vertex", "1")
	cell.CreateAttr("parent", "1")
	cell.CreateAttr("style", "rounded=1;")
	cell.CreateElement("mxGeometry").CreateAttr("as", "geometry")

	m := &model.BausteinsichtModel{
		Model: map[string]model.Element{
			"shop": {Kind: "container", Title: "Shop", Children: map[string]model.Element{
				"api":  {Kind: "container", Title: "API"},
				"recs": {Kind: "container", Title: "Recs"},
			}},
		},
		Relationships: []model.Relationship{
			{From: "shop.api", To: "shop.recs", Kind: "uses"},
		},
		Views: map[string]model.View{
			"containers": {Title: "Container View", Include: []string{"shop.api", "shop.recs"}},
		},
	}

	cs := &ChangeSet{
		ModelElementChanges: []ElementChange{
			{ID: "shop.api", Type: Added},
		},
		ModelRelationshipChanges: []RelationshipChange{
			{From: "shop.api", To: "shop.recs", Type: Added, Index: 0, Kind: "uses"},
		},
	}

	ApplyForward(cs, doc, ts, m)

	// Every connector endpoint must point at a cell that exists on the page.
	ids := map[string]bool{}
	for _, el := range page.Root().ChildElements() {
		if id := el.SelectAttrValue("id", ""); id != "" {
			ids[id] = true
		}
	}
	connectors := page.FindAllConnectors()
	if len(connectors) == 0 {
		t.Fatal("no connector rendered for shop.api -> shop.recs; the test would not catch the bug")
	}
	for _, c := range connectors {
		for _, attr := range []string{"source", "target"} {
			ref := c.SelectAttrValue(attr, "")
			if ref != "" && !ids[ref] {
				t.Errorf("connector %s=%q points at no cell on the page (dangling edge)", attr, ref)
			}
		}
	}
}
