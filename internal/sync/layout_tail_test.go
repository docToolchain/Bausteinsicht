package sync

import (
	"strings"
	"testing"

	"github.com/beevik/etree"
	"github.com/docToolchain/Bausteinsicht/internal/drawio"
	"github.com/docToolchain/Bausteinsicht/internal/model"
)

func wideTemplates(t *testing.T) *drawio.TemplateSet {
	t.Helper()
	ts, err := drawio.LoadTemplateFromBytes([]byte(`<?xml version="1.0"?>
<mxfile><diagram id="t" name="t"><mxGraphModel><root>
  <mxCell id="0"/><mxCell id="1" parent="0"/>
  <object bausteinsicht_template="container" label="" id="c"><mxCell style="rounded=1;" vertex="1" parent="1"><mxGeometry width="2000" height="40" as="geometry"/></mxCell></object>
</root></mxGraphModel></diagram></mxfile>`))
	if err != nil {
		t.Fatal(err)
	}
	return ts
}

func TestLayoutHelpers(t *testing.T) {
	flat := map[string]*model.Element{"a": {Kind: "container"}, "b": {Kind: "container"}, "p": {Kind: "person"}, "nokind": {Kind: "nosuchkind"}}

	// The scope element itself is not grouped.
	kids, actors, others := groupElementsByScope([]string{"s", "s.a", "p", "b"}, "s", map[string]*model.Element{"p": {Kind: "actor"}, "b": {Kind: "container"}, "s.a": {Kind: "container"}})
	if len(kids) != 1 || len(actors) != 1 || len(others) != 1 {
		t.Errorf("groups: %v %v %v", kids, actors, others)
	}

	// A row that is as wide as the reference is not moved.
	pos := map[string]position{"a": {X: 5}}
	centerRow([]string{"a", "gone"}, 100, 100, pos)
	if pos["a"].X != 5 {
		t.Errorf("not moved: %v", pos)
	}
	centerRow([]string{"a", "gone"}, 100, 300, pos)
	if pos["a"].X != 105 {
		t.Errorf("centered: %v", pos)
	}

	if minBoundaryContentWidth(nil, flat, minimalTemplates(t), defaultLayoutConfig) != 0 {
		t.Error("no elements, no width")
	}

	// Sizes: unknown element, kind without a template, template without a size.
	for name, c := range map[string]struct {
		id string
		ts *drawio.TemplateSet
	}{"unknown element": {"ghost", minimalTemplates(t)}, "no template": {"nokind", minimalTemplates(t)}, "no size": {"a", boundaryTemplates(t)}} {
		if w, h := elementSize(c.id, flat, c.ts); w != defaultWidth || h != defaultHeight {
			t.Errorf("%s: %v x %v", name, w, h)
		}
	}
	if w, h := elementSize("a", flat, wideTemplates(t)); w != 2000 || h != 40 {
		t.Errorf("template size: %v x %v", w, h)
	}
}

func TestComputeGridLayout_ElementWiderThanThePage(t *testing.T) {
	flat := map[string]*model.Element{"a": {Kind: "container"}, "b": {Kind: "container"}}
	lr := computeGridLayout([]string{"b", "a"}, flat, wideTemplates(t))
	if len(lr.Positions) != 2 || lr.Positions["a"].Y == lr.Positions["b"].Y {
		t.Errorf("one column, one element per row: %v", lr.Positions)
	}
}

func TestBFSLayoutPieces(t *testing.T) {
	// Direct and resolved connections to an actor, and between scope children.
	idSet := map[string]bool{"s.a": true, "s.b": true}
	actors := map[string]bool{"user": true}
	adj := map[string]map[string]bool{"s.a": {}, "s.b": {}}
	conn := map[string]bool{}
	for _, rel := range []model.Relationship{
		{From: "s.a", To: "user"},
		{From: "user", To: "s.b"},
		{From: "s.a.deep", To: "s.b.deep"},
		{From: "s.a.deep", To: "user"},
		{From: "user", To: "s.b.deep"},
	} {
		addRelationshipToAdjacency(rel, idSet, actors, adj, conn)
	}
	if !conn["s.a"] || !conn["s.b"] || !adj["s.a"]["s.b"] || !adj["s.b"]["s.a"] {
		t.Errorf("adjacency %v, actor connections %v", adj, conn)
	}

	// BFS stops when a row has no neighbours; the rest comes last.
	rows := assignBFSRows([]string{"x", "y", "z"}, map[string]map[string]bool{"x": {}, "y": {}, "z": {}}, map[string]bool{"x": true})
	if len(rows) != 2 || len(rows[0]) != 1 || len(rows[1]) != 2 {
		t.Errorf("rows: %v", rows)
	}

	// Rows wrap when they get too wide; nothing placed gives no height.
	flat := map[string]*model.Element{"a": {Kind: "container"}, "b": {Kind: "container"}, "c": {Kind: "container"}}
	in := elemLayoutInputs{flat: flat, templates: minimalTemplates(t), cfg: defaultLayoutConfig}
	positions := map[string]position{}
	_, h := placeBFSRows([][]string{{"a", "b", "c"}}, in, position{X: 10, Y: 10}, 200, positions)
	if positions["c"].Y <= positions["a"].Y || h <= 0 {
		t.Errorf("a wide row wraps: %v (height %v)", positions, h)
	}
	if _, h := placeBFSRows(nil, in, position{}, 200, map[string]position{}); h != 0 {
		t.Errorf("no rows, no height: %v", h)
	}
	if _, h := placeLayered(nil, in, map[string]int{}, 0, position{}, map[string]position{}); h != 0 {
		t.Errorf("no elements, no height: %v", h)
	}
}

func TestSmallSyncHelpers(t *testing.T) {
	if getAttr(etree.NewElement("x"), "missing") != "" {
		t.Error("a missing attribute is empty")
	}
	// filterConflictingDrawioChanges: nothing won by the model keeps every change.
	changes := []ElementChange{{ID: "a", Field: "title"}, {ID: "b", Field: "title"}}
	if got := filterConflictingDrawioChanges(changes, []ResolvedConflict{{Conflict: Conflict{ElementID: "a", Field: "title"}, Winner: "drawio"}}); len(got) != 2 {
		t.Errorf("no model wins: %v", got)
	}
	if got := filterConflictingDrawioChanges(changes, []ResolvedConflict{{Conflict: Conflict{ElementID: "a", Field: "title"}, Winner: "model"}}); len(got) != 1 || got[0].ID != "b" {
		t.Errorf("the change that lost is dropped: %v", got)
	}
	// A page without a root has no connectors to reconcile or label.
	doc := drawio.NewDocument()
	broken := pageWithoutRoot(t, doc, "view-broken")
	if reconcileViewConnectors(broken, "broken", map[string]bool{}) != 0 {
		t.Error("no root, nothing removed")
	}
	synchronizeConnectorTechnology(broken, "broken", []viewConnector{{from: "a", to: "b", technology: "x"}})
	// A technology label whose connector is not on the page is not created.
	page := doc.AddPage("view-v", "V")
	synchronizeConnectorTechnology(page, "v", []viewConnector{{from: "a", to: "b", technology: "x"}, {from: "a", to: "b"}})
	if len(page.Root().SelectElements("mxCell")) != 2 {
		t.Errorf("only the base cells: %d", len(page.Root().SelectElements("mxCell")))
	}
	if !strings.HasPrefix(docLinkPrefix, "doclink") {
		t.Error("prefix")
	}
}
