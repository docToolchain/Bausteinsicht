package sync

import (
	"strconv"
	"strings"
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/drawio"
	"github.com/docToolchain/Bausteinsicht/internal/model"
)

func findConnectorCount(page *drawio.Page) int {
	return len(page.FindAllConnectors())
}

// modelWithViews returns a model with two top-level elements, a child, and two views.
func modelWithViews() *model.BausteinsichtModel {
	return &model.BausteinsichtModel{
		Model: map[string]model.Element{
			"customer": {Kind: "container", Title: "Customer"},
			"webshop": {Kind: "container", Title: "Webshop", Children: map[string]model.Element{
				"api": {Kind: "container", Title: "API"},
				"db":  {Kind: "container", Title: "Database"},
			}},
		},
		Relationships: []model.Relationship{
			{From: "customer", To: "webshop", Label: "uses"},
			{From: "webshop.api", To: "webshop.db", Label: "reads"},
		},
		Views: map[string]model.View{
			"context": {
				Title:   "System Context",
				Include: []string{"customer", "webshop"},
			},
			"containers": {
				Title:   "Container View",
				Scope:   "webshop",
				Include: []string{"customer", "webshop.*"},
			},
		},
	}
}

// docWithViewPages creates a document with pages matching the model's views.
func docWithViewPages() *drawio.Document {
	doc := drawio.NewDocument()
	doc.AddPage("view-context", "System Context")
	doc.AddPage("view-containers", "Container View")
	return doc
}

// shopContainersDoc returns a document with a single containers view page for shop tests.
func shopContainersDoc() *drawio.Document {
	doc := drawio.NewDocument()
	doc.AddPage("view-containers", "Container View")
	return doc
}

// shopModel returns a model with a shop system scope and a containers view.
// children defines the direct children of the shop element.
func shopModel(children map[string]model.Element) *model.BausteinsichtModel {
	return &model.BausteinsichtModel{
		Model: map[string]model.Element{
			"shop": {Kind: "system", Title: "Shop", Children: children},
		},
		Views: map[string]model.View{
			"containers": {
				Title:   "Container View",
				Scope:   "shop",
				Include: []string{"shop.*"},
			},
		},
	}
}

// TestApplyForward_ElementOnCorrectViewPage verifies that elements are placed
// on the page corresponding to their view, not all on the first page.
func TestApplyForward_ElementOnCorrectViewPage(t *testing.T) {
	doc := docWithViewPages()
	ts := minimalTemplates(t)
	m := modelWithViews()

	cs := &ChangeSet{
		ModelElementChanges: []ElementChange{
			{ID: "customer", Type: Added},
			{ID: "webshop", Type: Added},
			{ID: "webshop.api", Type: Added},
			{ID: "webshop.db", Type: Added},
		},
		ModelRelationshipChanges: []RelationshipChange{
			{From: "customer", To: "webshop", Type: Added, NewValue: "uses"},
			{From: "webshop.api", To: "webshop.db", Index: 1, Type: Added, NewValue: "reads"},
		},
	}

	ApplyForward(cs, doc, ts, m)

	// Context view should have customer and webshop.
	contextPage := requirePage(t, doc, "view-context")
	if contextPage == nil {
		t.Fatal("context page not found")
	}
	if contextPage.FindElement("customer") == nil {
		t.Error("expected 'customer' on context page")
	}
	if contextPage.FindElement("webshop") == nil {
		t.Error("expected 'webshop' on context page")
	}

	// Context view should NOT have api or db (those are children, not in context includes).
	if contextPage.FindElement("webshop.api") != nil {
		t.Error("'webshop.api' should NOT be on context page")
	}
	if contextPage.FindElement("webshop.db") != nil {
		t.Error("'webshop.db' should NOT be on context page")
	}

	// Container view should have customer, api, db (from includes: customer + webshop.*).
	containerPage := requirePage(t, doc, "view-containers")
	if containerPage == nil {
		t.Fatal("container page not found")
	}
	if containerPage.FindElement("customer") == nil {
		t.Error("expected 'customer' on container page")
	}
	if containerPage.FindElement("webshop.api") == nil {
		t.Error("expected 'webshop.api' on container page")
	}
	if containerPage.FindElement("webshop.db") == nil {
		t.Error("expected 'webshop.db' on container page")
	}
}

// TestApplyForward_RelationshipOnlyOnPageWithBothEndpoints verifies that
// connectors are only created on pages where both from and to elements exist.
func TestApplyForward_RelationshipOnlyOnPageWithBothEndpoints(t *testing.T) {
	doc := docWithViewPages()
	ts := minimalTemplates(t)
	m := modelWithViews()

	cs := &ChangeSet{
		ModelElementChanges: []ElementChange{
			{ID: "customer", Type: Added},
			{ID: "webshop", Type: Added},
			{ID: "webshop.api", Type: Added},
			{ID: "webshop.db", Type: Added},
		},
		ModelRelationshipChanges: []RelationshipChange{
			{From: "customer", To: "webshop", Type: Added, NewValue: "uses"},
			{From: "webshop.api", To: "webshop.db", Index: 1, Type: Added, NewValue: "reads"},
		},
	}

	ApplyForward(cs, doc, ts, m)

	// Context page: customer→webshop connector should exist (using scoped cell IDs).
	contextPage := requirePage(t, doc, "view-context")
	if contextPage.FindConnector("context--customer", "context--webshop", 0) == nil {
		t.Error("expected connector customer→webshop on context page")
	}

	// Context page: api→db connector should NOT exist (endpoints not on this page).
	if findConnectorCount(contextPage) > 1 {
		t.Error("context page should only have one connector")
	}

	// Container page: api→db connector should exist (using scoped cell IDs).
	containerPage := requirePage(t, doc, "view-containers")
	if containerPage.FindConnector("containers--webshop.api", "containers--webshop.db", 1) == nil {
		t.Error("expected connector api→db on container page")
	}
}

// TestApplyForward_RelationshipLifting verifies that relationships are lifted
// to parent elements when the original endpoint is not on the page.
// Example: customer → webshop.frontend should render as customer → webshop
// on the context page where only customer and webshop are present.
func TestApplyForward_RelationshipLifting(t *testing.T) {
	doc := drawio.NewDocument()
	doc.AddPage("view-context", "System Context")
	doc.AddPage("view-containers", "Container View")
	ts := minimalTemplates(t)

	m := &model.BausteinsichtModel{
		Model: map[string]model.Element{
			"customer": {Kind: "actor", Title: "Customer"},
			"webshop": {Kind: "system", Title: "Online Shop", Children: map[string]model.Element{
				"frontend": {Kind: "container", Title: "Frontend"},
				"api":      {Kind: "container", Title: "API"},
			}},
		},
		Relationships: []model.Relationship{
			{From: "customer", To: "webshop.frontend", Label: "uses"},
			{From: "webshop.frontend", To: "webshop.api", Label: "calls"},
		},
		Views: map[string]model.View{
			"context": {
				Title:   "System Context",
				Include: []string{"customer", "webshop"},
			},
			"containers": {
				Title:   "Container View",
				Scope:   "webshop",
				Include: []string{"customer", "webshop.*"},
			},
		},
	}

	cs := &ChangeSet{
		ModelElementChanges: []ElementChange{
			{ID: "customer", Type: Added},
			{ID: "webshop", Type: Added},
			{ID: "webshop.frontend", Type: Added},
			{ID: "webshop.api", Type: Added},
		},
		ModelRelationshipChanges: []RelationshipChange{
			{From: "customer", To: "webshop.frontend", Index: 0, Type: Added, NewValue: "uses"},
			{From: "webshop.frontend", To: "webshop.api", Index: 1, Type: Added, NewValue: "calls"},
		},
	}

	ApplyForward(cs, doc, ts, m)

	// Context page: customer → webshop.frontend should be lifted to customer → webshop
	contextPage := requirePage(t, doc, "view-context")
	if contextPage == nil {
		t.Fatal("context page not found")
	}

	conns := contextPage.FindAllConnectors()
	if len(conns) == 0 {
		t.Fatal("expected at least one connector on context page (lifted relationship)")
	}

	// Should have a connector from customer to webshop (lifted from webshop.frontend)
	found := false
	for _, c := range conns {
		src := c.SelectAttrValue("source", "")
		tgt := c.SelectAttrValue("target", "")
		if src == "context--customer" && tgt == "context--webshop" {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected lifted connector customer→webshop on context page")
	}

	// Container page: customer → webshop.frontend should NOT be lifted (frontend is on the page)
	containerPage := requirePage(t, doc, "view-containers")
	if containerPage == nil {
		t.Fatal("container page not found")
	}
	if containerPage.FindConnector("containers--customer", "containers--webshop.frontend", 0) == nil {
		t.Error("expected original connector customer→webshop.frontend on container page")
	}
}

// TestApplyForward_RelationshipLiftingDedup verifies that when multiple child
// relationships lift to the same parent pair, only one connector is created.
func TestApplyForward_RelationshipLiftingDedup(t *testing.T) {
	doc := drawio.NewDocument()
	doc.AddPage("view-context", "System Context")
	ts := minimalTemplates(t)

	m := &model.BausteinsichtModel{
		Model: map[string]model.Element{
			"a": {Kind: "system", Title: "A", Children: map[string]model.Element{
				"x": {Kind: "container", Title: "X"},
				"y": {Kind: "container", Title: "Y"},
			}},
			"b": {Kind: "system", Title: "B", Children: map[string]model.Element{
				"z": {Kind: "container", Title: "Z"},
			}},
		},
		Relationships: []model.Relationship{
			{From: "a.x", To: "b.z", Label: "calls"},
			{From: "a.y", To: "b.z", Label: "reads"},
		},
		Views: map[string]model.View{
			"context": {
				Title:   "System Context",
				Include: []string{"a", "b"},
			},
		},
	}

	cs := &ChangeSet{
		ModelElementChanges: []ElementChange{
			{ID: "a", Type: Added},
			{ID: "b", Type: Added},
			{ID: "a.x", Type: Added},
			{ID: "a.y", Type: Added},
			{ID: "b.z", Type: Added},
		},
		ModelRelationshipChanges: []RelationshipChange{
			{From: "a.x", To: "b.z", Index: 0, Type: Added, NewValue: "calls"},
			{From: "a.y", To: "b.z", Index: 1, Type: Added, NewValue: "reads"},
		},
	}

	ApplyForward(cs, doc, ts, m)

	contextPage := requirePage(t, doc, "view-context")
	conns := contextPage.FindAllConnectors()

	// Both relationships lift to a→b, but only one connector should be created.
	if len(conns) != 1 {
		t.Errorf("expected 1 connector (deduped), got %d", len(conns))
	}
}

// TestApplyForward_DirectRelSuppressesLifted verifies that when a direct
// relationship a→b exists AND a child relationship a→b.c lifts to a→b,
// only one connector is created (the direct one wins). (#197)
func TestApplyForward_DirectRelSuppressesLifted(t *testing.T) {
	doc := drawio.NewDocument()
	doc.AddPage("view-overview", "Overview")
	ts := minimalTemplates(t)

	m := &model.BausteinsichtModel{
		Model: map[string]model.Element{
			"a": {Kind: "system", Title: "A"},
			"b": {Kind: "system", Title: "B", Children: map[string]model.Element{
				"c": {Kind: "container", Title: "C"},
			}},
		},
		Relationships: []model.Relationship{
			{From: "a", To: "b", Label: "direct", Kind: "uses"},
			{From: "a", To: "b.c", Label: "indirect", Kind: "uses"},
		},
		Views: map[string]model.View{
			"overview": {
				Title:   "Overview",
				Include: []string{"a", "b"},
			},
		},
	}

	cs := &ChangeSet{
		ModelElementChanges: []ElementChange{
			{ID: "a", Type: Added},
			{ID: "b", Type: Added},
			{ID: "b.c", Type: Added},
		},
		ModelRelationshipChanges: []RelationshipChange{
			{From: "a", To: "b", Index: 0, Type: Added, NewValue: "direct"},
			{From: "a", To: "b.c", Index: 1, Type: Added, NewValue: "indirect"},
		},
	}

	ApplyForward(cs, doc, ts, m)

	page := requirePage(t, doc, "view-overview")
	conns := page.FindAllConnectors()

	if len(conns) != 1 {
		t.Errorf("expected 1 connector (direct suppresses lifted), got %d", len(conns))
	}
	if len(conns) == 1 {
		label := conns[0].SelectAttrValue("value", "")
		if label != "direct" {
			t.Errorf("expected connector label %q, got %q", "direct", label)
		}
	}
}

// TestApplyForward_ScopeBoundingBox verifies that the scope element of a view
// is rendered as a boundary/swimlane on the page, with children nested inside.
func TestApplyForward_ScopeBoundingBox(t *testing.T) {
	doc := drawio.NewDocument()
	doc.AddPage("view-containers", "Container View")
	ts := minimalTemplates(t)

	m := &model.BausteinsichtModel{
		Model: map[string]model.Element{
			"customer": {Kind: "actor", Title: "Customer"},
			"shop": {Kind: "system", Title: "Online Shop", Children: map[string]model.Element{
				"api": {Kind: "container", Title: "API", Technology: "Go"},
				"db":  {Kind: "container", Title: "Database", Technology: "PostgreSQL"},
			}},
		},
		Relationships: []model.Relationship{},
		Views: map[string]model.View{
			"containers": {
				Title:   "Container View",
				Scope:   "shop",
				Include: []string{"customer", "shop.*"},
			},
		},
	}

	cs := &ChangeSet{
		ModelElementChanges: []ElementChange{
			{ID: "customer", Type: Added},
			{ID: "shop.api", Type: Added},
			{ID: "shop.db", Type: Added},
		},
	}

	ApplyForward(cs, doc, ts, m)

	page := requirePage(t, doc, "view-containers")
	if page == nil {
		t.Fatal("container page not found")
	}

	// The scope element "shop" should appear as a boundary.
	scopeElem := page.FindElement("shop")
	if scopeElem == nil {
		t.Fatal("expected scope element 'shop' as boundary on container page")
	}

	// It should have a bausteinsicht_kind attribute indicating it's a boundary.
	kind := scopeElem.SelectAttrValue("bausteinsicht_kind", "")
	if kind != "system_boundary" {
		t.Errorf("scope element kind: got %q, want %q", kind, "system_boundary")
	}

	// Children (api, db) should be parented to the scope boundary cell.
	scopeCellID := scopeElem.SelectAttrValue("id", "")
	apiElem := page.FindElement("shop.api")
	if apiElem == nil {
		t.Fatal("expected 'shop.api' on container page")
	}
	apiCell := apiElem.FindElement("mxCell")
	if apiCell == nil {
		t.Fatal("shop.api has no mxCell")
	}
	apiParent := apiCell.SelectAttrValue("parent", "")
	if apiParent != scopeCellID {
		t.Errorf("shop.api parent: got %q, want scope cell ID %q", apiParent, scopeCellID)
	}

	// customer should NOT be parented to the scope (it's external).
	custElem := page.FindElement("customer")
	if custElem == nil {
		t.Fatal("expected 'customer' on container page")
	}
	custCell := custElem.FindElement("mxCell")
	if custCell == nil {
		t.Fatal("customer has no mxCell")
	}
	custParent := custCell.SelectAttrValue("parent", "")
	if custParent == scopeCellID {
		t.Error("customer should NOT be parented to scope boundary")
	}
}

// TestApplyForward_ChildElementsUseRelativeCoordinates verifies that new child
// elements placed inside a scope boundary receive coordinates relative to the
// parent boundary cell, not absolute page coordinates. Regression test for #330.
func TestApplyForward_ChildElementsUseRelativeCoordinates(t *testing.T) {
	doc := shopContainersDoc()
	ts := minimalTemplates(t)
	m := shopModel(map[string]model.Element{
		"api": {Kind: "container", Title: "API"},
		"db":  {Kind: "container", Title: "DB"},
	})

	cs := &ChangeSet{
		ModelElementChanges: []ElementChange{
			{ID: "shop.api", Type: Added},
			{ID: "shop.db", Type: Added},
		},
	}

	ApplyForward(cs, doc, ts, m)

	page := requirePage(t, doc, "view-containers")

	for _, id := range []string{"shop.api", "shop.db"} {
		elem := page.FindElement(id)
		if elem == nil {
			t.Fatalf("expected element %q on page", id)
		}
		cell := elem.FindElement("mxCell")
		if cell == nil {
			t.Fatalf("%q has no mxCell", id)
		}
		geo := cell.FindElement("mxGeometry")
		if geo == nil {
			t.Fatalf("%q has no mxGeometry", id)
		}
		x, _ := strconv.ParseFloat(geo.SelectAttrValue("x", "-1"), 64)
		y, _ := strconv.ParseFloat(geo.SelectAttrValue("y", "-1"), 64)

		// Relative coordinates must be small (within parent boundary).
		// Before fix, children received absolute page coordinates (e.g. y > 1000).
		if x < 0 || x > 600 {
			t.Errorf("%q: expected relative x in [0,600], got %v", id, x)
		}
		if y < 0 || y > 400 {
			t.Errorf("%q: expected relative y in [0,400], got %v", id, y)
		}
	}

}

// TestApplyForward_ScopeBoundaryExpandsForManyChildren verifies that when children
// are added incrementally to an existing scope boundary that is too small, the
// boundary is expanded to contain all child elements (#330).
func TestApplyForward_ScopeBoundaryExpandsForManyChildren(t *testing.T) {
	doc := shopContainersDoc()
	ts := minimalTemplates(t)

	// First sync: m1 has only shop.a — fresh page places exactly one child.
	// This makes the page non-fresh for the next sync.
	m1 := shopModel(map[string]model.Element{
		"a": {Kind: "container", Title: "A"},
	})
	cs1 := &ChangeSet{
		ModelElementChanges: []ElementChange{
			{ID: "shop.a", Type: Added},
		},
	}
	ApplyForward(cs1, doc, ts, m1)

	// Second sync (incremental): m2 adds b/c/d; page already has shop.a so
	// populateNewPage takes the incremental cursor path and childCount > 0,
	// triggering expandScopeToFitChildren.
	// Grid col 2 → x=340, width=120, right=460; + childStartX(20) padding = 480.
	// This exceeds the default boundary width (400), so expandScopeToFitChildren
	// must grow the boundary.
	m2 := shopModel(map[string]model.Element{
		"a": {Kind: "container", Title: "A"},
		"b": {Kind: "container", Title: "B"},
		"c": {Kind: "container", Title: "C"},
		"d": {Kind: "container", Title: "D"},
	})
	cs2 := &ChangeSet{
		ModelElementChanges: []ElementChange{
			{ID: "shop.b", Type: Added},
			{ID: "shop.c", Type: Added},
			{ID: "shop.d", Type: Added},
		},
	}
	ApplyForward(cs2, doc, ts, m2)

	page := requirePage(t, doc, "view-containers")

	// Scope boundary must be wide enough to contain 3 children in one row:
	// col 2 at x=340, width=120, + childStartX(20) margin → needs >= 480.
	scopeElem := page.FindElement("shop")
	if scopeElem == nil {
		t.Fatal("scope element 'shop' not found on page")
	}
	cell := scopeElem.FindElement("mxCell")
	if cell == nil {
		t.Fatal("scope element has no mxCell")
	}
	geo := cell.FindElement("mxGeometry")
	if geo == nil {
		t.Fatal("scope element has no mxGeometry")
	}
	w, _ := strconv.ParseFloat(geo.SelectAttrValue("width", "0"), 64)
	if w < 480 {
		t.Errorf("scope boundary width: got %v, want >= 480 (3 children in one row overflow default 400)", w)
	}
}

// TestApplyForward_RelayoutClearsAndRepopulates verifies that the Relayout option
// removes all existing managed elements and re-places them via the layout engine.
func TestApplyForward_RelayoutClearsAndRepopulates(t *testing.T) {
	doc := shopContainersDoc()
	ts := minimalTemplates(t)
	m := shopModel(map[string]model.Element{
		"a": {Kind: "container", Title: "A"},
		"b": {Kind: "container", Title: "B"},
	})

	// First sync: populate the page normally.
	cs := &ChangeSet{
		ModelElementChanges: []ElementChange{
			{ID: "shop.a", Type: Added},
			{ID: "shop.b", Type: Added},
		},
	}
	ApplyForward(cs, doc, ts, m)

	page := requirePage(t, doc, "view-containers")
	if page.FindElement("shop.a") == nil {
		t.Fatal("shop.a not placed after first sync")
	}

	// Second sync with Relayout=true: should clear and re-place.
	csEmpty := &ChangeSet{}
	ApplyForward(csEmpty, doc, ts, m, ForwardOptions{Relayout: true})

	page = requirePage(t, doc, "view-containers")
	if page.FindElement("shop.a") == nil {
		t.Error("shop.a missing after relayout — clearPageElements removed it and layout did not re-place")
	}
	if page.FindElement("shop.b") == nil {
		t.Error("shop.b missing after relayout")
	}
}

// TestResolveElementFields_ElementNotOnPage verifies that resolveElementFields
// falls back to model values when the element is not found on the page.
func TestResolveElementFields_ElementNotOnPage(t *testing.T) {
	doc := shopContainersDoc()
	m := shopModel(map[string]model.Element{
		"a": {Kind: "container", Title: "Model Title", Technology: "Go"},
	})

	page := requirePage(t, doc, "view-containers")
	elem := m.Model["shop"]
	children := elem.Children
	child := children["a"]

	ch := ElementChange{ID: "shop.a", Field: "title"}
	title, tech, desc := resolveElementFields(ch, page, &child)

	if title != "Model Title" {
		t.Errorf("expected model title, got %q", title)
	}
	if tech != "Go" {
		t.Errorf("expected model technology, got %q", tech)
	}
	_ = desc
}

// TestExpandScopeToFitChildren_NoChildren verifies that expandScopeToFitChildren
// does nothing when no children are parented to the scope.
func TestExpandScopeToFitChildren_NoChildren(t *testing.T) {
	doc := shopContainersDoc()
	ts := minimalTemplates(t)
	m := shopModel(map[string]model.Element{
		"a": {Kind: "container", Title: "A"},
	})

	cs := &ChangeSet{
		ModelElementChanges: []ElementChange{{ID: "shop.a", Type: Added}},
	}
	ApplyForward(cs, doc, ts, m)

	page := requirePage(t, doc, "view-containers")
	scopeElem := page.FindElement("shop")
	if scopeElem == nil {
		t.Fatal("scope element not found")
	}
	cell := scopeElem.FindElement("mxCell")
	if cell == nil {
		t.Fatal("scope mxCell not found")
	}
	geo := cell.FindElement("mxGeometry")
	if geo == nil {
		t.Fatal("scope mxGeometry not found")
	}
	wBefore := geo.SelectAttrValue("width", "")

	// Call with a scopeID that has no parented children on the page.
	expandScopeToFitChildren(page, "shop", "view-containers-nonexistent")

	// Width should be unchanged since no children match the nonexistent viewID parent.
	wAfter := geo.SelectAttrValue("width", "")
	if wBefore != wAfter {
		t.Errorf("width changed unexpectedly: %s → %s", wBefore, wAfter)
	}
}

// TestResolveElementFields_TechnologyAndDescriptionFields verifies that the
// technology and description switch cases override only the specified field
// while keeping the other fields from the current draw.io state.
func TestResolveElementFields_TechnologyAndDescriptionFields(t *testing.T) {
	doc := shopContainersDoc()
	ts := minimalTemplates(t)
	m := shopModel(map[string]model.Element{
		"a": {Kind: "container", Title: "Title A", Technology: "Go", Description: "Desc A"},
	})
	cs := &ChangeSet{
		ModelElementChanges: []ElementChange{{ID: "shop.a", Type: Added}},
	}
	ApplyForward(cs, doc, ts, m)

	page := requirePage(t, doc, "view-containers")
	flat, _ := model.FlattenElements(m)
	elem := flat["shop.a"]

	t.Run("technology", func(t *testing.T) {
		ch := ElementChange{ID: "shop.a", Field: "technology"}
		_, tech, _ := resolveElementFields(ch, page, elem)
		if tech != "Go" {
			t.Errorf("expected technology %q, got %q", "Go", tech)
		}
	})

	t.Run("description", func(t *testing.T) {
		ch := ElementChange{ID: "shop.a", Field: "description"}
		_, _, desc := resolveElementFields(ch, page, elem)
		if desc != "Desc A" {
			t.Errorf("expected description %q, got %q", "Desc A", desc)
		}
	})
}

// TestApplyForward_RelayoutClearsRelationships verifies that the Relayout option
// removes connector mxCells (rel- prefix) so they are re-placed after clearing.
func TestApplyForward_RelayoutClearsRelationships(t *testing.T) {
	doc := docWithViewPages()
	ts := minimalTemplates(t)
	m := modelWithViews()

	cs := &ChangeSet{
		ModelElementChanges: []ElementChange{
			{ID: "customer", Type: Added},
			{ID: "webshop", Type: Added},
		},
		ModelRelationshipChanges: []RelationshipChange{
			{From: "customer", To: "webshop", Type: Added, NewValue: "uses"},
		},
	}
	ApplyForward(cs, doc, ts, m)

	contextPage := requirePage(t, doc, "view-context")
	connsBefore := findConnectorCount(contextPage)
	if connsBefore == 0 {
		t.Fatal("expected at least one connector after first sync")
	}

	csEmpty := &ChangeSet{}
	ApplyForward(csEmpty, doc, ts, m, ForwardOptions{Relayout: true})

	contextPage = requirePage(t, doc, "view-context")
	connsAfter := findConnectorCount(contextPage)
	if connsAfter == 0 {
		t.Errorf("expected connectors to be re-placed after relayout, got 0")
	}
}

// TestApplyForward_ScopeBoundaryExpandsHeightForManyChildren verifies that when
// children overflow the scope's default height, expandScopeToFitChildren also
// grows the height (not just width).
//
// Uses a two-step sync: first sync makes the page non-fresh (1 child via layout
// engine), then the second sync adds 7 more via the incremental path. Child index
// 6 lands on row 2 (y=280), producing maxBottom=360 which exceeds the default
// scope height of 300 and triggers the height-expansion branch.
func TestApplyForward_ScopeBoundaryExpandsHeightForManyChildren(t *testing.T) {
	doc := shopContainersDoc()
	ts := minimalTemplates(t)

	// First sync: single child makes the page non-fresh for subsequent syncs.
	m1 := shopModel(map[string]model.Element{
		"a": {Kind: "container", Title: "A"},
	})
	cs1 := &ChangeSet{
		ModelElementChanges: []ElementChange{{ID: "shop.a", Type: Added}},
	}
	ApplyForward(cs1, doc, ts, m1)

	// Second sync (incremental): 7 new children → childIndex 0-6 → row 2 at y=280.
	// maxBottom = 280 + 60 (template height) + 20 (childStartX margin) = 360 > 300.
	allChildren := map[string]model.Element{
		"a": {Kind: "container", Title: "A"},
		"b": {Kind: "container", Title: "B"},
		"c": {Kind: "container", Title: "C"},
		"d": {Kind: "container", Title: "D"},
		"e": {Kind: "container", Title: "E"},
		"f": {Kind: "container", Title: "F"},
		"g": {Kind: "container", Title: "G"},
		"h": {Kind: "container", Title: "H"},
	}
	m2 := shopModel(allChildren)
	cs2 := &ChangeSet{
		ModelElementChanges: []ElementChange{
			{ID: "shop.b", Type: Added},
			{ID: "shop.c", Type: Added},
			{ID: "shop.d", Type: Added},
			{ID: "shop.e", Type: Added},
			{ID: "shop.f", Type: Added},
			{ID: "shop.g", Type: Added},
			{ID: "shop.h", Type: Added},
		},
	}
	ApplyForward(cs2, doc, ts, m2)

	page := requirePage(t, doc, "view-containers")
	scopeElem := page.FindElement("shop")
	if scopeElem == nil {
		t.Fatal("scope element 'shop' not found")
	}
	cell := scopeElem.FindElement("mxCell")
	if cell == nil {
		t.Fatal("scope has no mxCell")
	}
	geo := cell.FindElement("mxGeometry")
	if geo == nil {
		t.Fatal("scope has no mxGeometry")
	}
	h, _ := strconv.ParseFloat(geo.SelectAttrValue("height", "0"), 64)
	if h <= 300 {
		t.Errorf("scope height not expanded: got %v, expected > 300 (row 2 overflows default 300)", h)
	}
}

// TestApplyForward_DeletedElementRemovedFromViewPages verifies that when an
// element is deleted from the model, it is removed from all view pages where
// it previously appeared. Regression test for #85.
func TestApplyForward_DeletedElementRemovedFromViewPages(t *testing.T) {
	ts := minimalTemplates(t)
	m := modelWithViews()

	// Round 1: add all elements to doc.
	doc := docWithViewPages()
	csAdd := &ChangeSet{
		ModelElementChanges: []ElementChange{
			{ID: "customer", Type: Added},
			{ID: "webshop", Type: Added},
			{ID: "webshop.api", Type: Added},
			{ID: "webshop.db", Type: Added},
		},
		ModelRelationshipChanges: []RelationshipChange{
			{From: "customer", To: "webshop", Type: Added, NewValue: "uses"},
			{From: "webshop.api", To: "webshop.db", Index: 1, Type: Added, NewValue: "reads"},
		},
	}
	ApplyForward(csAdd, doc, ts, m)

	// Verify db exists on container page before deletion.
	containerPage := requirePage(t, doc, "view-containers")
	if containerPage.FindElement("webshop.db") == nil {
		t.Fatal("precondition: webshop.db should exist on container page before deletion")
	}

	// Round 2: remove webshop.db from the model.
	delete(m.Model["webshop"].Children, "db")
	// Update relationships: remove the one referencing db.
	m.Relationships = []model.Relationship{
		{From: "customer", To: "webshop", Label: "uses"},
	}
	// Also update the containers view to exclude db.
	m.Views["containers"] = model.View{
		Title:   "Container View",
		Scope:   "webshop",
		Include: []string{"customer", "webshop.api"},
	}

	csDel := &ChangeSet{
		ModelElementChanges: []ElementChange{
			{ID: "webshop.db", Type: Deleted},
		},
		ModelRelationshipChanges: []RelationshipChange{
			{From: "webshop.api", To: "webshop.db", Index: 1, Type: Deleted},
		},
	}
	result := ApplyForward(csDel, doc, ts, m)

	// The element should be removed from the container page.
	if containerPage.FindElement("webshop.db") != nil {
		t.Error("webshop.db should be removed from container page after deletion")
	}

	if result.ElementsDeleted == 0 {
		t.Error("expected at least 1 element deleted in forward result")
	}
}

// TestApplyForward_DeletedRelationshipRemovedFromViewPages verifies that when
// a relationship is deleted from the model, its connector is removed from
// view pages. Regression test for #85.
func TestApplyForward_DeletedRelationshipRemovedFromViewPages(t *testing.T) {
	ts := minimalTemplates(t)
	m := modelWithViews()

	// Round 1: add all elements and relationships.
	doc := docWithViewPages()
	csAdd := &ChangeSet{
		ModelElementChanges: []ElementChange{
			{ID: "customer", Type: Added},
			{ID: "webshop", Type: Added},
			{ID: "webshop.api", Type: Added},
			{ID: "webshop.db", Type: Added},
		},
		ModelRelationshipChanges: []RelationshipChange{
			{From: "customer", To: "webshop", Type: Added, NewValue: "uses"},
			{From: "webshop.api", To: "webshop.db", Index: 1, Type: Added, NewValue: "reads"},
		},
	}
	ApplyForward(csAdd, doc, ts, m)

	// Verify connector exists before deletion.
	containerPage := requirePage(t, doc, "view-containers")
	if containerPage.FindConnector("containers--webshop.api", "containers--webshop.db", 1) == nil {
		t.Fatal("precondition: api→db connector should exist on container page")
	}

	// Round 2: delete the api→db relationship.
	m.Relationships = []model.Relationship{
		{From: "customer", To: "webshop", Label: "uses"},
	}

	csDel := &ChangeSet{
		ModelRelationshipChanges: []RelationshipChange{
			{From: "webshop.api", To: "webshop.db", Index: 1, Type: Deleted},
		},
	}
	result := ApplyForward(csDel, doc, ts, m)

	// The connector should be removed from the container page.
	if containerPage.FindConnector("containers--webshop.api", "containers--webshop.db", 1) != nil {
		t.Error("api→db connector should be removed from container page after deletion")
	}

	if result.ConnectorsDeleted == 0 {
		t.Error("expected at least 1 connector deleted in forward result")
	}
}

// TestApplyForward_ScopeBoundaryUpdatedOnModify verifies that when a scope
// element's properties change, the scope boundary on its view page is also
// updated. Regression test for #84.
func TestApplyForward_ScopeBoundaryUpdatedOnModify(t *testing.T) {
	ts := minimalTemplates(t)
	m := modelWithViews()

	// Round 1: add all elements (creates scope boundary for "webshop" on containers page).
	doc := docWithViewPages()
	csAdd := &ChangeSet{
		ModelElementChanges: []ElementChange{
			{ID: "customer", Type: Added},
			{ID: "webshop", Type: Added},
			{ID: "webshop.api", Type: Added},
			{ID: "webshop.db", Type: Added},
		},
	}
	ApplyForward(csAdd, doc, ts, m)

	// Verify boundary exists with original title.
	containerPage := requirePage(t, doc, "view-containers")
	boundary := containerPage.FindElement("webshop")
	if boundary == nil {
		t.Fatal("precondition: scope boundary for webshop should exist on containers page")
	}
	origLabel := boundary.SelectAttrValue("label", "")
	if origLabel == "" {
		t.Fatal("precondition: scope boundary should have a label")
	}

	// Round 2: modify the scope element's technology.
	m.Model["webshop"] = model.Element{
		Kind:       "container",
		Title:      "Webshop",
		Technology: "Kubernetes",
		Children: map[string]model.Element{
			"api": {Kind: "container", Title: "API"},
			"db":  {Kind: "container", Title: "Database"},
		},
	}

	csMod := &ChangeSet{
		ModelElementChanges: []ElementChange{
			{ID: "webshop", Type: Modified},
		},
	}
	result := ApplyForward(csMod, doc, ts, m)

	// The boundary label on the containers page should reflect the new technology.
	boundary = containerPage.FindElement("webshop")
	if boundary == nil {
		t.Fatal("scope boundary for webshop should still exist after modify")
	}
	newLabel := boundary.SelectAttrValue("label", "")
	expectedLabel := drawio.GenerateLabel("Webshop", "Kubernetes", "")
	if newLabel != expectedLabel {
		t.Errorf("scope boundary label not updated:\ngot:  %s\nwant: %s", newLabel, expectedLabel)
	}

	if result.ElementsUpdated == 0 {
		t.Error("expected at least 1 element updated in forward result")
	}
}

// TestExcludeRemovesElementFromPage verifies that when a view's exclude list
// changes to exclude an element that was previously on the page, the element
// and its connectors are removed during forward sync — even when the ChangeSet
// is empty (no model changes, only view configuration changes). Fix for #102.
func TestExcludeRemovesElementFromPage(t *testing.T) {
	ts := minimalTemplates(t)
	m := modelWithViews()

	// Round 1: add all elements and relationships.
	doc := docWithViewPages()
	csAdd := &ChangeSet{
		ModelElementChanges: []ElementChange{
			{ID: "customer", Type: Added},
			{ID: "webshop", Type: Added},
			{ID: "webshop.api", Type: Added},
			{ID: "webshop.db", Type: Added},
		},
		ModelRelationshipChanges: []RelationshipChange{
			{From: "customer", To: "webshop", Type: Added, NewValue: "uses"},
			{From: "webshop.api", To: "webshop.db", Index: 1, Type: Added, NewValue: "reads"},
		},
	}
	ApplyForward(csAdd, doc, ts, m)

	// Verify preconditions: webshop.db is on the container page with a connector.
	containerPage := requirePage(t, doc, "view-containers")
	if containerPage == nil {
		t.Fatal("precondition: container page not found")
	}
	if containerPage.FindElement("webshop.db") == nil {
		t.Fatal("precondition: webshop.db should exist on container page")
	}
	if containerPage.FindConnector("containers--webshop.api", "containers--webshop.db", 1) == nil {
		t.Fatal("precondition: api→db connector should exist on container page")
	}

	// Round 2: add webshop.db to the view's exclude list.
	// The element still exists in the model — only the view config changes.
	m.Views["containers"] = model.View{
		Title:   "Container View",
		Scope:   "webshop",
		Include: []string{"customer", "webshop.*"},
		Exclude: []string{"webshop.db"},
	}

	// Empty ChangeSet: no model changes, only view exclude changed.
	csEmpty := &ChangeSet{}
	result := ApplyForward(csEmpty, doc, ts, m)

	// The excluded element should be removed from the page.
	if containerPage.FindElement("webshop.db") != nil {
		t.Error("webshop.db should be removed from container page after being excluded from view")
	}

	// Connectors referencing the excluded element should also be removed.
	if containerPage.FindConnector("containers--webshop.api", "containers--webshop.db", 1) != nil {
		t.Error("api→db connector should be removed after webshop.db is excluded from view")
	}

	// Result counters should reflect the removals.
	if result.ElementsDeleted == 0 {
		t.Error("expected at least 1 element deleted in forward result")
	}
	if result.ConnectorsDeleted == 0 {
		t.Error("expected at least 1 connector deleted in forward result")
	}

	// Elements that are still in the view should remain untouched.
	if containerPage.FindElement("customer") == nil {
		t.Error("customer should still be on container page")
	}
	if containerPage.FindElement("webshop.api") == nil {
		t.Error("webshop.api should still be on container page")
	}
}

// TestApplyForward_DeleteElementRemovesConnectors verifies that when an
// element is deleted from the model, any connectors referencing that element
// are also removed from the page — even when no explicit relationship deletion
// is in the ChangeSet. This prevents orphaned connectors that reverse sync
// would otherwise pick up as phantom relationships. Regression test for #101.
func TestApplyForward_DeleteElementRemovesConnectors(t *testing.T) {
	ts := minimalTemplates(t)
	m := modelWithViews()

	// Round 1: add all elements and relationships.
	doc := docWithViewPages()
	csAdd := &ChangeSet{
		ModelElementChanges: []ElementChange{
			{ID: "customer", Type: Added},
			{ID: "webshop", Type: Added},
			{ID: "webshop.api", Type: Added},
			{ID: "webshop.db", Type: Added},
		},
		ModelRelationshipChanges: []RelationshipChange{
			{From: "customer", To: "webshop", Type: Added, NewValue: "uses"},
			{From: "webshop.api", To: "webshop.db", Index: 1, Type: Added, NewValue: "reads"},
		},
	}
	ApplyForward(csAdd, doc, ts, m)

	// Verify preconditions on the container page.
	containerPage := requirePage(t, doc, "view-containers")
	if containerPage.FindElement("webshop.db") == nil {
		t.Fatal("precondition: webshop.db should exist on container page")
	}
	if containerPage.FindConnector("containers--webshop.api", "containers--webshop.db", 1) == nil {
		t.Fatal("precondition: api→db connector should exist on container page")
	}

	// Round 2: delete webshop.db from the model.
	// Note: we include the element deletion but intentionally omit the
	// explicit relationship deletion to test the orphan-cleanup path.
	delete(m.Model["webshop"].Children, "db")
	m.Relationships = []model.Relationship{
		{From: "customer", To: "webshop", Label: "uses"},
	}
	m.Views["containers"] = model.View{
		Title:   "Container View",
		Scope:   "webshop",
		Include: []string{"customer", "webshop.api"},
	}

	csDel := &ChangeSet{
		ModelElementChanges: []ElementChange{
			{ID: "webshop.db", Type: Deleted},
		},
		// No ModelRelationshipChanges — the element deletion should
		// clean up connectors referencing the deleted element.
	}
	result := ApplyForward(csDel, doc, ts, m)

	// The element should be removed.
	if containerPage.FindElement("webshop.db") != nil {
		t.Error("webshop.db should be removed from container page after deletion")
	}

	// The connector referencing the deleted element should also be removed.
	if containerPage.FindConnector("containers--webshop.api", "containers--webshop.db", 1) != nil {
		t.Error("api→db connector should be removed when webshop.db is deleted")
	}

	// The customer→webshop connector on the context page should be unaffected.
	contextPage := requirePage(t, doc, "view-context")
	if contextPage.FindConnector("context--customer", "context--webshop", 0) == nil {
		t.Error("customer→webshop connector on context page should be unaffected")
	}

	if result.ElementsDeleted == 0 {
		t.Error("expected at least 1 element deleted in forward result")
	}
	if result.ConnectorsDeleted == 0 {
		t.Error("expected at least 1 connector deleted in forward result")
	}
}

// TestApplyForward_NoViewsFallback verifies backward compatibility:
// when no views are defined, elements go to the first page.
func TestApplyForward_NoViewsFallback(t *testing.T) {
	doc := emptyDoc()
	ts := minimalTemplates(t)
	m := modelWithElem("api", "container", "API")
	// m.Views is nil — should fall back to first page.

	cs := &ChangeSet{
		ModelElementChanges: []ElementChange{
			{ID: "api", Type: Added},
		},
	}

	result := ApplyForward(cs, doc, ts, m)

	if result.ElementsCreated != 1 {
		t.Fatalf("expected 1 element created, got %d", result.ElementsCreated)
	}

	page := requireFirstPage(t, doc)
	if page.FindElement("api") == nil {
		t.Error("expected 'api' on first page when no views defined")
	}
}

// TestApplyForward_DrillDownNavigationLinks verifies that elements with a
// detail view (a view whose scope matches the element) get a link attribute
// pointing to that view's page. (#198)
func TestApplyForward_DrillDownNavigationLinks(t *testing.T) {
	doc := drawio.NewDocument()
	doc.AddPage("view-context", "System Context")
	doc.AddPage("view-containers", "Container View")
	ts := minimalTemplates(t)

	m := &model.BausteinsichtModel{
		Model: map[string]model.Element{
			"customer": {Kind: "actor", Title: "Customer"},
			"shop": {Kind: "system", Title: "Shop", Children: map[string]model.Element{
				"api": {Kind: "container", Title: "API"},
			}},
		},
		Relationships: []model.Relationship{},
		Views: map[string]model.View{
			"context": {
				Title:   "System Context",
				Include: []string{"customer", "shop"},
			},
			"containers": {
				Title:   "Container View",
				Scope:   "shop",
				Include: []string{"customer", "shop.*"},
			},
		},
	}

	cs := &ChangeSet{
		ModelElementChanges: []ElementChange{
			{ID: "customer", Type: Added},
			{ID: "shop", Type: Added},
			{ID: "shop.api", Type: Added},
		},
	}

	ApplyForward(cs, doc, ts, m)

	// "shop" on context page should have a link to the containers view.
	contextPage := requirePage(t, doc, "view-context")
	shopElem := contextPage.FindElement("shop")
	if shopElem == nil {
		t.Fatal("shop element not found on context page")
	}
	link := shopElem.SelectAttrValue("link", "")
	if link != "data:page/id,view-containers" {
		t.Errorf("expected link %q on shop, got %q", "data:page/id,view-containers", link)
	}

	// "customer" should NOT have a link (no view scoped to customer).
	custElem := contextPage.FindElement("customer")
	if custElem == nil {
		t.Fatal("customer element not found on context page")
	}
	custLink := custElem.SelectAttrValue("link", "")
	if custLink != "" {
		t.Errorf("expected no link on customer, got %q", custLink)
	}
}

// TestApplyForward_BackNavigationButton verifies that detail views (views with
// a scope) get a back-navigation button linking to the parent view. (#198)
func TestApplyForward_BackNavigationButton(t *testing.T) {
	doc := drawio.NewDocument()
	doc.AddPage("view-context", "System Context")
	doc.AddPage("view-containers", "Container View")
	ts := minimalTemplates(t)

	m := &model.BausteinsichtModel{
		Model: map[string]model.Element{
			"shop": {Kind: "system", Title: "Shop", Children: map[string]model.Element{
				"api": {Kind: "container", Title: "API"},
			}},
		},
		Relationships: []model.Relationship{},
		Views: map[string]model.View{
			"context": {
				Title:   "System Context",
				Include: []string{"shop"},
			},
			"containers": {
				Title:   "Container View",
				Scope:   "shop",
				Include: []string{"shop.*"},
			},
		},
	}

	cs := &ChangeSet{
		ModelElementChanges: []ElementChange{
			{ID: "shop", Type: Added},
			{ID: "shop.api", Type: Added},
		},
	}

	ApplyForward(cs, doc, ts, m)

	// The containers page should have a back-navigation button.
	containerPage := requirePage(t, doc, "view-containers")
	root := containerPage.Root()
	var navFound bool
	for _, obj := range root.SelectElements("object") {
		if strings.Contains(obj.SelectAttrValue("id", ""), "nav-back") {
			navFound = true
			navLink := obj.SelectAttrValue("link", "")
			if !strings.Contains(navLink, "data:page/id,view-") {
				t.Errorf("expected navigation link on back button, got %q", navLink)
			}
			break
		}
	}
	if !navFound {
		t.Error("expected back-navigation button on containers page")
	}
}

// TestApplyForward_ConnectorToScopeElement verifies that a relationship
// targeting the scope (boundary) element of a view is rendered as a connector.
// Regression test for #217.
func TestApplyForward_ConnectorToScopeElement(t *testing.T) {
	doc := drawio.NewDocument()
	doc.AddPage("view-detail", "Detail View")
	ts := minimalTemplates(t)

	m := &model.BausteinsichtModel{
		Model: map[string]model.Element{
			"parent": {Kind: "system", Title: "Parent System", Children: map[string]model.Element{
				"child": {Kind: "container", Title: "Child Service"},
			}},
		},
		Relationships: []model.Relationship{
			{From: "parent.child", To: "parent", Label: "reports to"},
		},
		Views: map[string]model.View{
			"detail": {
				Title:   "Detail View",
				Scope:   "parent",
				Include: []string{"parent.*"},
			},
		},
	}

	cs := &ChangeSet{
		ModelElementChanges: []ElementChange{
			{ID: "parent.child", Type: Added},
		},
		ModelRelationshipChanges: []RelationshipChange{
			{From: "parent.child", To: "parent", Index: 0, Type: Added, NewValue: "reports to"},
		},
	}

	ApplyForward(cs, doc, ts, m)

	page := requirePage(t, doc, "view-detail")
	if page == nil {
		t.Fatal("detail page not found")
	}

	// The scope element "parent" should be rendered as a boundary.
	if page.FindElement("parent") == nil {
		t.Fatal("expected scope element 'parent' as boundary on detail page")
	}

	// The child element should be on the page.
	if page.FindElement("parent.child") == nil {
		t.Fatal("expected 'parent.child' on detail page")
	}

	// A connector from parent.child to parent (the scope/boundary) should exist.
	conns := page.FindAllConnectors()
	found := false
	for _, c := range conns {
		src := c.SelectAttrValue("source", "")
		tgt := c.SelectAttrValue("target", "")
		if src == "detail--parent.child" && tgt == "detail--parent" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected connector parent.child→parent (scope) on detail page, got %d connectors", len(conns))
	}
}

// TestApplyForward_NewlyIncludedElementOnExistingPage verifies that when a
// view's include list changes to reference an element that already exists in
// the model (and is therefore not in the ChangeSet), the forward sync creates
// that element on the existing page. This is the bug reported in #231.
func TestApplyForward_NewlyIncludedElementOnExistingPage(t *testing.T) {
	// Setup: a model with two containers, a view that initially only shows one.
	m := &model.BausteinsichtModel{
		Model: map[string]model.Element{
			"system": {Kind: "system", Title: "My System", Children: map[string]model.Element{
				"svc_a": {Kind: "container", Title: "Service A"},
				"svc_b": {Kind: "container", Title: "Service B"},
			}},
		},
		Relationships: []model.Relationship{},
		Views: map[string]model.View{
			"detail": {
				Title:   "Detail View",
				Scope:   "system",
				Include: []string{"system.svc_a", "system.svc_b"},
			},
		},
	}

	doc := drawio.NewDocument()
	doc.AddPage("view-detail", "Detail View")

	ts := minimalTemplates(t)

	// First sync: only svc_a is added (svc_b already exists in sync state
	// but is newly included in this view — no ChangeSet entry for it).
	cs := &ChangeSet{
		ModelElementChanges: []ElementChange{
			{ID: "system.svc_a", Type: Added},
		},
	}

	// The page already exists (not new), and svc_b is in the view's resolved
	// set but NOT in the ChangeSet. The forward sync must still create it.
	ApplyForward(cs, doc, ts, m)

	page := requirePage(t, doc, "view-detail")
	if page == nil {
		t.Fatal("detail page not found")
	}

	if page.FindElement("system.svc_a") == nil {
		t.Error("expected 'system.svc_a' on detail page (was in ChangeSet)")
	}

	// This is the key assertion for #231: svc_b is in the view's resolved
	// element set but was NOT in the ChangeSet. It must still be created.
	if page.FindElement("system.svc_b") == nil {
		t.Error("expected 'system.svc_b' on detail page (newly included, not in ChangeSet) — see #231")
	}
}

// TestApplyForward_NewlyIncludedElementGetsConnectors verifies that when
// an element is populated on an existing page (not via ChangeSet), its
// relationships are also rendered as connectors. This extends #231 to
// cover the connector case.
func TestApplyForward_NewlyIncludedElementGetsConnectors(t *testing.T) {
	m := &model.BausteinsichtModel{
		Model: map[string]model.Element{
			"parent": {Kind: "system", Title: "Parent", Children: map[string]model.Element{
				"child_a": {Kind: "component", Title: "Child A"},
				"child_b": {Kind: "component", Title: "Child B"},
			}},
			"ext": {Kind: "container", Title: "External"},
		},
		Relationships: []model.Relationship{
			{From: "ext", To: "parent.child_a", Label: "calls A"},
			{From: "ext", To: "parent.child_b", Label: "calls B"},
			{From: "parent.child_a", To: "parent.child_b", Label: "delegates"},
		},
		Views: map[string]model.View{
			"detail": {
				Title:   "Detail View",
				Scope:   "parent",
				Include: []string{"parent.*", "ext"},
			},
		},
	}

	doc := drawio.NewDocument()
	doc.AddPage("view-detail", "Detail View")
	ts := minimalTemplates(t)

	// Only child_a is in the ChangeSet. child_b and ext are already in
	// sync state but newly included in this view — no ChangeSet entries.
	cs := &ChangeSet{
		ModelElementChanges: []ElementChange{
			{ID: "parent.child_a", Type: Added},
		},
		ModelRelationshipChanges: []RelationshipChange{
			{From: "ext", To: "parent.child_a", Index: 0, Type: Added, NewValue: "calls A"},
		},
	}

	ApplyForward(cs, doc, ts, m)

	page := requirePage(t, doc, "view-detail")
	if page == nil {
		t.Fatal("detail page not found")
	}

	// All three elements should be on the page.
	if page.FindElement("parent.child_a") == nil {
		t.Fatal("expected child_a on page")
	}
	if page.FindElement("parent.child_b") == nil {
		t.Fatal("expected child_b on page (populated, not in ChangeSet)")
	}
	if page.FindElement("ext") == nil {
		t.Fatal("expected ext on page (populated, not in ChangeSet)")
	}

	// Connector from ChangeSet should exist.
	if page.FindConnector("detail--ext", "detail--parent.child_a", 0) == nil {
		t.Error("expected connector ext→child_a (from ChangeSet)")
	}

	// Connectors NOT in ChangeSet should also be created for populated elements.
	if page.FindConnector("detail--ext", "detail--parent.child_b", 1) == nil {
		t.Error("expected connector ext→child_b (populated, not in ChangeSet) — see #231")
	}
	if page.FindConnector("detail--parent.child_a", "detail--parent.child_b", 2) == nil {
		t.Error("expected connector child_a→child_b (populated, not in ChangeSet) — see #231")
	}
}

// TestApplyForward_ChildElementAdded_IncrementalPathRelativeCoordinates is the
// regression test for the core bug from #330: when a child is added via the
// incremental path (page is non-fresh because a sibling was placed in a prior
// sync), it must receive coordinates relative to its parent boundary, not
// absolute page coordinates.
//
// The previous test (TestApplyForward_ChildElementsUseRelativeCoordinates) runs
// on a fresh page and therefore exercises placeSingleElement (layout engine),
// not applyElementAdded (incremental path). This test exercises the incremental
// path by adding a second child after a first one is already on the page.
func TestApplyForward_ChildElementAdded_IncrementalPathRelativeCoordinates(t *testing.T) {
	doc := shopContainersDoc()
	ts := minimalTemplates(t)

	// Sync 1: fresh page — shop.a placed via layout engine.
	m1 := shopModel(map[string]model.Element{
		"a": {Kind: "container", Title: "A"},
	})
	ApplyForward(&ChangeSet{ModelElementChanges: []ElementChange{
		{ID: "shop.a", Type: Added},
	}}, doc, ts, m1)

	// Sync 2: non-fresh page — shop.b must be placed via applyElementAdded
	// (incremental path) with coordinates relative to the parent boundary.
	m2 := shopModel(map[string]model.Element{
		"a": {Kind: "container", Title: "A"},
		"b": {Kind: "container", Title: "B"},
	})
	ApplyForward(&ChangeSet{ModelElementChanges: []ElementChange{
		{ID: "shop.b", Type: Added},
	}}, doc, ts, m2)

	page := requirePage(t, doc, "view-containers")
	elem := page.FindElement("shop.b")
	if elem == nil {
		t.Fatal("shop.b not found on page after incremental sync")
	}
	cell := elem.FindElement("mxCell")
	if cell == nil {
		t.Fatal("shop.b has no mxCell")
	}
	geo := cell.FindElement("mxGeometry")
	if geo == nil {
		t.Fatal("shop.b has no mxGeometry")
	}
	x, _ := strconv.ParseFloat(geo.SelectAttrValue("x", "-1"), 64)
	y, _ := strconv.ParseFloat(geo.SelectAttrValue("y", "-1"), 64)
	// Relative coordinates must be small (within parent boundary).
	// Before the fix, children placed via the incremental path received
	// absolute page coordinates (e.g. y > 1000).
	if x < 0 || x > 600 {
		t.Errorf("shop.b incremental: expected relative x in [0,600], got %v", x)
	}
	if y < 0 || y > 400 {
		t.Errorf("shop.b incremental: expected relative y in [0,400], got %v", y)
	}
}

// TestApplyForward_ChildElementAdded_NoStackingOnMultipleSyncs verifies that
// three children added in three consecutive syncs (one new child each) are
// placed at distinct positions. Before the fix, childCount was not seeded from
// existing children, so every sync started at grid index 0 and stacked all
// incrementally added children at the same coordinates.
func TestApplyForward_ChildElementAdded_NoStackingOnMultipleSyncs(t *testing.T) {
	doc := shopContainersDoc()
	ts := minimalTemplates(t)

	sync := func(m *model.BausteinsichtModel, ids ...string) {
		changes := make([]ElementChange, len(ids))
		for i, id := range ids {
			changes[i] = ElementChange{ID: id, Type: Added}
		}
		ApplyForward(&ChangeSet{ModelElementChanges: changes}, doc, ts, m)
	}

	m1 := shopModel(map[string]model.Element{"a": {Kind: "container", Title: "A"}})
	sync(m1, "shop.a")

	m2 := shopModel(map[string]model.Element{
		"a": {Kind: "container", Title: "A"},
		"b": {Kind: "container", Title: "B"},
	})
	sync(m2, "shop.b")

	m3 := shopModel(map[string]model.Element{
		"a": {Kind: "container", Title: "A"},
		"b": {Kind: "container", Title: "B"},
		"c": {Kind: "container", Title: "C"},
	})
	sync(m3, "shop.c")

	page := requirePage(t, doc, "view-containers")
	type pos struct{ x, y float64 }
	coords := map[string]pos{}
	for _, id := range []string{"shop.a", "shop.b", "shop.c"} {
		elem := page.FindElement(id)
		if elem == nil {
			t.Fatalf("%s not found on page", id)
		}
		geo := elem.FindElement("mxCell").FindElement("mxGeometry")
		x, _ := strconv.ParseFloat(geo.SelectAttrValue("x", "0"), 64)
		y, _ := strconv.ParseFloat(geo.SelectAttrValue("y", "0"), 64)
		coords[id] = pos{x, y}
	}

	if coords["shop.a"] == coords["shop.b"] {
		t.Errorf("shop.a and shop.b share position %+v", coords["shop.a"])
	}
	if coords["shop.b"] == coords["shop.c"] {
		t.Errorf("shop.b and shop.c share position %+v — childCount not seeded from existing children", coords["shop.b"])
	}
}

// A field update must preserve the cell's full values, including concurrent
// edits which have not reached the model yet (#874).
func TestResolveElementFields_Boundary(t *testing.T) {
	full := strings.Repeat("界", 70)
	doc := docWithElem("app", "Edited", "", full)
	page := requireFirstPage(t, doc)
	obj := page.FindElement("app")
	if obj == nil {
		t.Fatal("missing app")
	}
	obj.CreateAttr("technology", "Go")
	elem := &model.Element{Title: "New", Technology: "Rust", Description: "New description"}

	title, tech, desc := resolveElementFields(ElementChange{ID: "app", Field: fieldTitle}, page, elem)
	if title != elem.Title || tech != "Go" || desc != full {
		t.Errorf("title update got (%q, %q, %q)", title, tech, desc)
	}

	obj.CreateAttr("label", drawio.GenerateLabel("Edited", "Java", full))
	title, tech, desc = resolveElementFields(ElementChange{ID: "app", Field: fieldDescription}, page, elem)
	if title != "Edited" || tech != "Java" || desc != elem.Description {
		t.Errorf("description update got (%q, %q, %q)", title, tech, desc)
	}
}
