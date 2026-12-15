package sync

import (
	"strings"
	"testing"

	"github.com/beevik/etree"
	"github.com/docToolchain/Bausteinsicht/internal/drawio"
	"github.com/docToolchain/Bausteinsicht/internal/model"
)

func TestVisibleSetsOfAnUnresolvableModelAreEmpty(t *testing.T) {
	m := tooDeepModel()
	if got := computeVisibleElements(m); got == nil || len(got) != 0 {
		t.Errorf("visible elements: %v", got)
	}
	if got := computeVisibleRelationships(m); got == nil || len(got) != 0 {
		t.Errorf("visible relationships: %v", got)
	}
}

func TestComputeNewPageOnlyElements_ScopeOfAnExistingPage(t *testing.T) {
	m := &model.BausteinsichtModel{
		Model: map[string]model.Element{
			"sys": {Kind: "system", Children: map[string]model.Element{"api": {Kind: "container"}}},
			"web": {Kind: "system"},
		},
		Views: map[string]model.View{
			"old": {Scope: "sys", Include: []string{"sys.*"}},
			"new": {Include: []string{"web"}},
		},
	}
	got := computeNewPageOnlyElements(m, map[string]bool{"view-new": true})
	if !got["web"] || got["sys"] || got["sys.api"] {
		t.Errorf("only what is on the new page alone: %v", got)
	}
	if computeNewPageOnlyElements(m, nil) != nil {
		t.Error("no new pages, no result")
	}
	// A model without views has no new-page-only elements, whatever the pages are.
	if computeNewPageOnlyElements(&model.BausteinsichtModel{}, map[string]bool{"view-x": true}) != nil {
		t.Error("no views")
	}
}

func vertexObject(root *etree.Element, id, label string, attrs map[string]string) *etree.Element {
	obj := root.CreateElement("object")
	if id != "" {
		obj.CreateAttr("id", id)
	}
	if label != "" {
		obj.CreateAttr("label", label)
	}
	for k, v := range attrs {
		obj.CreateAttr(k, v)
	}
	cell := obj.CreateElement("mxCell")
	cell.CreateAttr("vertex", "1")
	cell.CreateAttr("parent", "1")
	return obj
}

func TestUnmanagedShapes(t *testing.T) {
	doc := drawio.NewDocument()
	pageWithoutRoot(t, doc, "view-noroot")
	page := doc.AddPage("view-v", "V")
	root := page.Root()

	vertexObject(root, "x1", "<b>Cache Layer</b>", nil)       // a label only
	vertexObject(root, "x2", "", nil)                         // no label
	vertexObject(root, "x3", "<b> </b>", nil)                 // a title that is empty
	vertexObject(root, docLinkPrefix+"x", "<b>Icon</b>", nil) // made by sync
	vertexObject(root, navBackPrefix+"x", "<b>Back</b>", nil) // made by sync
	vertexObject(root, "", "<b>No ID</b>", nil)               // no cell ID
	managed := vertexObject(root, "m1", "<b>Managed</b>", map[string]string{"bausteinsicht_id": "m"})
	_ = managed
	// Sub-cells without a title leave the title to the label.
	withSub := vertexObject(root, "x5", "<b>From Label</b>", nil)
	_ = withSub
	sub := root.CreateElement("mxCell")
	sub.CreateAttr("id", "x5-desc")
	sub.CreateAttr("parent", "x5")
	sub.CreateAttr("style", "text;html=1;")
	sub.CreateAttr("value", "d")
	sub.CreateAttr("vertex", "1")
	edge := root.CreateElement("object")
	edge.CreateAttr("id", "e1")
	edge.CreateAttr("label", "<b>Edge</b>")
	edge.CreateElement("mxCell").CreateAttr("edge", "1") // not a vertex
	noCell := root.CreateElement("object")
	noCell.CreateAttr("id", "n1")
	noCell.CreateAttr("label", "<b>No cell</b>")

	cs := &ChangeSet{}
	detectUnmanagedDrawioElements(cs, doc)
	if len(cs.DrawioElementChanges) != 3 {
		t.Errorf("three shapes are imported (label only, label next to sub-cells, no cell ID): %+v", cs.DrawioElementChanges)
	}
	found := false
	for _, ch := range cs.DrawioElementChanges {
		found = found || (ch.ID == "cache-layer" && ch.Type == Added && ch.NewValue == "Cache Layer")
	}
	if !found {
		t.Errorf("the shape with a label is imported: %+v", cs.DrawioElementChanges)
	}

	ids := map[string]string{}
	mapUnmanagedElementsOnPage(page, ids)
	mapUnmanagedElementsOnPage(doc.GetPage("view-noroot"), ids)
	if ids["x1"] != "cache-layer" || ids["x5"] != "from-label" || len(ids) != 2 {
		t.Errorf("cell to element ID: %v", ids)
	}
}

func TestExtractDrawioRelationships_RelabelledDifferentlyOnTwoPages(t *testing.T) {
	doc := drawio.NewDocument()
	for _, pageID := range []string{"view-one", "view-two"} {
		page := doc.AddPage(pageID, pageID)
		for _, id := range []string{"a", "b"} {
			vertexObject(page.Root(), pageID+"--"+id, id, map[string]string{"bausteinsicht_id": id})
		}
	}
	connector := func(pageID, label string) {
		page := doc.GetPage(pageID)
		c := page.Root().CreateElement("mxCell")
		c.CreateAttr("id", "rel-a-b-0")
		c.CreateAttr("edge", "1")
		c.CreateAttr("value", label)
		c.CreateAttr("source", pageID+"--a")
		c.CreateAttr("target", pageID+"--b")
		c.CreateAttr("parent", "1")
	}
	connector("view-one", "first edit")
	connector("view-two", "second edit")
	// A connector without a target, and the back button, are not relationships.
	bare := doc.GetPage("view-one").Root().CreateElement("mxCell")
	bare.CreateAttr("id", "rel-x-y-0")
	bare.CreateAttr("edge", "1")
	bare.CreateAttr("source", "view-one--a")

	last := map[string]RelationshipState{relKey("a", "b", 0): {From: "a", To: "b", Label: "old"}}
	cs := &ChangeSet{}
	got := extractDrawioRelationshipsFor(doc, last, cs)
	rel, ok := got[relKey("a", "b", 0)]
	if !ok || rel.Label != "first edit" || len(rel.PageIDs) != 2 {
		t.Errorf("the first edit wins: %+v", got)
	}
	if len(cs.Warnings) != 1 || !strings.Contains(cs.Warnings[0], "relabelled differently on several pages") {
		t.Errorf("warnings: %v", cs.Warnings)
	}
}

func TestConnectorIndexAndEndpoints(t *testing.T) {
	for id, want := range map[string]int{"rel-a-b-3": 3, "rel-a-b": 0, "rel-a-b-x": 0, "other": 0, "rel-": 0} {
		if got := parseConnectorIndex(id); got != want {
			t.Errorf("parseConnectorIndex(%q) = %d, want %d", id, got, want)
		}
	}
	c := etree.NewElement("mxCell")
	c.CreateAttr("source", "x")
	if _, _, ok := connectorEndpoints(c, nil); ok {
		t.Error("a connector without a target is no relationship")
	}
}

func TestIsLiftedRelationship_AllThreeForms(t *testing.T) {
	rels := map[string]RelationshipState{"k": {From: "a.x", To: "b.y"}}
	for name, c := range map[string]struct {
		from, to string
		want     bool
	}{
		"target lifted":     {"a.x", "b", true},
		"source lifted":     {"a", "b.y", true},
		"both lifted":       {"a", "b", true},
		"unrelated":         {"c", "d", false},
		"same element":      {"a", "a", false},
		"exactly the model": {"a.x", "b.y", false},
	} {
		if got := isLiftedRelationship(c.from, c.to, rels); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
