package sync

import (
	"strconv"
	"strings"
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/drawio"
	"github.com/docToolchain/Bausteinsicht/internal/model"
)

func TestApplyTagStyles_ValueTypesAndMisses(t *testing.T) {
	spec := &model.Specification{Tags: []model.TagDefinition{
		{ID: "styled", Style: map[string]interface{}{
			"strokeWidth": float64(2), "opacity": 0.5, "fontStyle": 1, "dashed": true, "fontColor": "#ff0000", "other": []int{1},
		}},
		{ID: "plain"},
	}}
	elem := &model.Element{Tags: []string{"styled", "plain", "undefined"}}
	got := applyTagStyles(elem, spec, "rounded=1;")
	for _, want := range []string{"rounded=1", "strokeWidth=2;", "opacity=0.5;", "fontStyle=1;", "dashed=true;", "fontColor=#ff0000;", "other=[1];"} {
		if !strings.Contains(got, want) {
			t.Errorf("style %q lacks %q", got, want)
		}
	}
	if got := applyTagStyles(&model.Element{}, spec, "base"); got != "base" {
		t.Errorf("an element without tags keeps its style: %q", got)
	}
	if got := applyTagStyles(&model.Element{Tags: []string{"plain", "undefined"}}, spec, "base"); got != "base" {
		t.Errorf("tags without a style keep the style: %q", got)
	}
}

// tooDeepModel nests elements deeper than model.MaxElementDepth, which makes
// every view of the model unresolvable.
func tooDeepModel() *model.BausteinsichtModel {
	el := model.Element{Kind: "container", Title: "leaf"}
	for i := 0; i <= model.MaxElementDepth; i++ {
		el = model.Element{Kind: "container", Title: "n", Children: map[string]model.Element{"c": el}}
	}
	return &model.BausteinsichtModel{
		Model: map[string]model.Element{"root": el},
		Views: map[string]model.View{"deep": {Title: "Deep", Include: []string{"**"}}},
	}
}

func TestApplyForward_ViewThatCannotBeResolved(t *testing.T) {
	doc := drawio.NewDocument()
	doc.AddPage("view-deep", "Deep")
	m := tooDeepModel()
	cs := &ChangeSet{ModelElementChanges: []ElementChange{{ID: "root", Type: Added}}}

	result := ApplyForward(cs, doc, minimalTemplates(t), m)
	found := false
	for _, w := range result.Warnings {
		found = found || strings.Contains(w, "resolving view deep")
	}
	if !found {
		t.Errorf("warnings: %v", result.Warnings)
	}
	// The view that cannot be resolved is not counted for drill-down links either.
	if n := subtreeElementsInView(m, model.View{Scope: "root", Include: []string{"**"}}); n != 0 {
		t.Errorf("an unresolvable view shows no elements: %d", n)
	}
}

func TestPlacementHelpers(t *testing.T) {
	if got := withoutDeletedInDrawio([]string{"a", "b", "c"}, &ChangeSet{DrawioElementChanges: []ElementChange{{ID: "b", Type: Deleted}, {ID: "c", Type: Modified}}}); strings.Join(got, ",") != "a,c" {
		t.Errorf("only the element deleted in draw.io is dropped: %v", got)
	}
	if got := withoutDeletedInDrawio([]string{"a"}, nil); len(got) != 1 {
		t.Errorf("no change set: %v", got)
	}

	doc := drawio.NewDocument()
	page := doc.AddPage("view-v", "V")
	if err := page.CreateElement(drawio.ElementData{ID: "have", Kind: "container", Title: "H", Width: 10, Height: 10}, ""); err != nil {
		t.Fatal(err)
	}
	toPlace := collectElementsToPlace(page, "scope", map[string]bool{"have": true, "scope": true, "new": true})
	if len(toPlace) != 1 || toPlace[0] != "new" {
		t.Errorf("only what is neither the scope nor on the page is placed: %v", toPlace)
	}
	if isFreshPage(page, "") || !isFreshPage(page, "have") {
		t.Errorf("a page with only its scope boundary is fresh")
	}
	if viewLayoutMode(&model.BausteinsichtModel{Views: map[string]model.View{"v": {Layout: "grid"}}}, "view-v") != "grid" ||
		viewLayoutMode(&model.BausteinsichtModel{}, "view-x") != "" {
		t.Error("viewLayoutMode")
	}
}

// pageWithoutRoot is a page whose <root> is gone: creating a cell on it fails.
func pageWithoutRoot(t *testing.T, doc *drawio.Document, id string) *drawio.Page {
	t.Helper()
	page := doc.AddPage(id, id)
	root := page.Root()
	root.Parent().RemoveChild(root)
	if page.Root() != nil {
		t.Fatal("the root must be gone")
	}
	return page
}

func boundaryTemplates(t *testing.T) *drawio.TemplateSet {
	t.Helper()
	// A template for the boundary and for the element, both without a size.
	return boundaryTemplatesWithBoundarySize(t, "")
}

// boundaryTemplatesWithBoundarySize is boundaryTemplates with a size of the
// boundary template, e.g. ` width="100" height="60"`, so that a child can reach past it.
func boundaryTemplatesWithBoundarySize(t *testing.T, size string) *drawio.TemplateSet {
	t.Helper()
	ts, err := drawio.LoadTemplateFromBytes([]byte(`<?xml version="1.0"?>
<mxfile><diagram id="t" name="t"><mxGraphModel><root>
  <mxCell id="0"/><mxCell id="1" parent="0"/>
  <object bausteinsicht_template="container_boundary" label="" id="b"><mxCell style="swimlane;" vertex="1" parent="1"><mxGeometry` + size + ` as="geometry"/></mxCell></object>
  <object bausteinsicht_template="container" label="" id="c"><mxCell style="rounded=1;" vertex="1" parent="1"><mxGeometry as="geometry"/></mxCell></object>
</root></mxGraphModel></diagram></mxfile>`))
	if err != nil {
		t.Fatal(err)
	}
	return ts
}

func TestCreateScopeBoundary_TagsDefaultSizeAndFailure(t *testing.T) {
	spec := &model.Specification{Tags: []model.TagDefinition{{ID: "hot", Style: map[string]interface{}{"strokeColor": "#ff0000"}}}}
	flat := map[string]*model.Element{"scope": {Kind: "container", Title: "Scope", Tags: []string{"hot"}}}

	doc := drawio.NewDocument()
	page := doc.AddPage("view-v", "V")
	result := &ForwardResult{}
	createScopeBoundary("scope", "v", page, boundaryTemplates(t), flat, spec, result)
	obj := page.FindElement("scope")
	if obj == nil {
		t.Fatalf("the boundary is created: %v", result.Warnings)
	}
	if style := obj.SelectElement("mxCell").SelectAttrValue("style", ""); !strings.Contains(style, "strokeColor=#ff0000") {
		t.Errorf("the tag style is applied to the boundary: %q", style)
	}
	geo := obj.SelectElement("mxCell").SelectElement("mxGeometry")
	if geo.SelectAttrValue("width", "") != "400" || geo.SelectAttrValue("height", "") != "300" {
		t.Errorf("a template without a size gives 400x300: %v", geo.Attr)
	}

	// The scope element is not in the model, and the page cannot take a cell.
	r2 := &ForwardResult{}
	createScopeBoundary("missing", "v", doc.AddPage("view-w", "W"), boundaryTemplates(t), flat, spec, r2)
	if len(r2.Warnings) != 1 || !strings.Contains(r2.Warnings[0], "scope element not found") {
		t.Errorf("warnings: %v", r2.Warnings)
	}
	r3 := &ForwardResult{}
	createScopeBoundary("scope", "v", pageWithoutRoot(t, doc, "view-x"), boundaryTemplates(t), flat, spec, r3)
	if len(r3.Warnings) != 1 || !strings.Contains(r3.Warnings[0], "failed to create scope boundary") {
		t.Errorf("warnings: %v", r3.Warnings)
	}
}

func TestPlaceSingleElement_Paths(t *testing.T) {
	flat := map[string]*model.Element{"a": {Kind: "container", Title: "A", Tags: []string{"hot"}}}
	m := &model.BausteinsichtModel{Specification: model.Specification{Tags: []model.TagDefinition{{ID: "hot", Style: map[string]interface{}{"fillColor": "#f00"}}}}}
	newIn := func(page *drawio.Page) forwardRenderInputs {
		return forwardRenderInputs{page: page, templates: boundaryTemplates(t), flat: flat, model: m, result: &ForwardResult{}}
	}
	doc := drawio.NewDocument()

	// Marked as new, with a template that has no size and a tag.
	page := doc.AddPage("view-v", "V")
	in := newIn(page)
	placeSingleElement(in, "a", "v", "", position{X: 10, Y: 20}, true)
	obj := page.FindElement("a")
	if obj == nil || in.result.ElementsCreated != 1 {
		t.Fatalf("created: %v", in.result.Warnings)
	}
	if style := obj.SelectElement("mxCell").SelectAttrValue("style", ""); !strings.Contains(style, "fillColor=#f00") || !strings.Contains(style, "dashed=1") {
		t.Errorf("tag style and new-element marker: %q", style)
	}
	geo := obj.SelectElement("mxCell").SelectElement("mxGeometry")
	if geo.SelectAttrValue("width", "") != "120" || geo.SelectAttrValue("height", "") != "60" {
		t.Errorf("default size (%v)", geo.Attr)
	}

	// Already on the page: nothing happens. Unknown in the model: a warning.
	placeSingleElement(in, "a", "v", "", position{}, true)
	placeSingleElement(in, "ghost", "v", "", position{}, false)
	if in.result.ElementsCreated != 1 || len(in.result.Warnings) != 1 || !strings.Contains(in.result.Warnings[0], "element not found in model: ghost") {
		t.Errorf("created %d, warnings %v", in.result.ElementsCreated, in.result.Warnings)
	}
	// The page cannot take a cell.
	broken := newIn(pageWithoutRoot(t, doc, "view-broken"))
	placeSingleElement(broken, "a", "broken", "", position{}, false)
	if len(broken.result.Warnings) != 1 || !strings.Contains(broken.result.Warnings[0], "failed to create element a") {
		t.Errorf("warnings: %v", broken.result.Warnings)
	}
	// The same through the cursor based placement.
	broken2 := newIn(pageWithoutRoot(t, doc, "view-broken2"))
	pl := placement{childCount: map[string]int{}}
	applyElementAdded(broken2, "a", "broken2", "", &pl)
	applyElementAdded(broken2, "ghost", "broken2", "", &pl)
	if len(broken2.result.Warnings) != 2 || broken2.result.ElementsCreated != 0 {
		t.Errorf("warnings: %v", broken2.result.Warnings)
	}
}

func TestScopeBoundaryGuardsAndResizing(t *testing.T) {
	doc := drawio.NewDocument()
	page := doc.AddPage("view-v", "V")
	root := page.Root()

	// No boundary on the page: nothing to resize or expand.
	resizeScopeBoundary(page, "scope", 1, 2, 3, 4)
	expandScopeToFitChildren(page, "scope", "v")

	// A boundary object without a cell or without a geometry.
	noCell := root.CreateElement("object")
	noCell.CreateAttr("id", "v--scope")
	noCell.CreateAttr("bausteinsicht_id", "scope")
	resizeScopeBoundary(page, "scope", 1, 2, 3, 4)
	child := root.CreateElement("object")
	child.CreateAttr("id", "v--scope.kid")
	child.CreateAttr("bausteinsicht_id", "scope.kid")
	kidCell := child.CreateElement("mxCell")
	kidCell.CreateAttr("parent", "v--scope")
	kidGeo := kidCell.CreateElement("mxGeometry")
	kidGeo.CreateAttr("x", "20")
	kidGeo.CreateAttr("y", "80")
	kidGeo.CreateAttr("width", "120")
	kidGeo.CreateAttr("height", "60")
	expandScopeToFitChildren(page, "scope", "v") // the boundary has no cell
	noCell.CreateElement("mxCell")
	resizeScopeBoundary(page, "scope", 1, 2, 3, 4) // no geometry
	expandScopeToFitChildren(page, "scope", "v")   // no geometry
	noCell.SelectElement("mxCell").CreateElement("mxGeometry").CreateAttr("width", "100")
	expandScopeToFitChildren(page, "scope", "v")
	geo := noCell.SelectElement("mxCell").SelectElement("mxGeometry")
	if geo.SelectAttrValue("width", "") != "160" {
		t.Errorf("the boundary grows to the child: %v", geo.Attr)
	}

	// Children without a cell or a geometry do not count.
	bare := root.CreateElement("object")
	bare.CreateAttr("bausteinsicht_id", "bare")
	noGeo := root.CreateElement("object")
	noGeo.CreateAttr("bausteinsicht_id", "nogeo")
	noGeo.CreateElement("mxCell").CreateAttr("parent", "v--scope")
	if right, bottom := computeChildBounds(page, "v--scope"); right != 160 || bottom != 160 {
		t.Errorf("bounds %v %v", right, bottom)
	}

	// A page without a root has nothing to clear.
	clearPageElements(pageWithoutRoot(t, doc, "view-noroot"))
}

func TestApplyElementModified_UnknownElementAndKindWithoutTemplate(t *testing.T) {
	doc := drawio.NewDocument()
	page := doc.AddPage("view-v", "V")
	if err := page.CreateElement(drawio.ElementData{ID: "a", Kind: "container", Title: "A", Width: 10, Height: 10}, ""); err != nil {
		t.Fatal(err)
	}
	result := &ForwardResult{}
	flat := map[string]*model.Element{"a": {Kind: "nokind", Title: "A"}}
	applyElementModified(ElementChange{ID: "ghost", Type: Modified, Field: "title"}, page, minimalTemplates(t), flat, result)
	applyElementModified(ElementChange{ID: "a", Type: Modified, Field: "kind"}, page, minimalTemplates(t), flat, result)
	if len(result.Warnings) != 1 || !strings.Contains(result.Warnings[0], "element not found in model for update: ghost") || result.ElementsUpdated != 1 {
		t.Errorf("warnings %v, updated %d", result.Warnings, result.ElementsUpdated)
	}
	if got := page.FindElement("a").SelectAttrValue("bausteinsicht_kind", ""); got != "nokind" {
		t.Errorf("the kind attribute follows the model: %q", got)
	}

	// A change of an element outside the view is skipped, unless it is the scope.
	in := forwardRenderInputs{
		cs:        &ChangeSet{ModelElementChanges: []ElementChange{{ID: "a", Type: Modified, Field: "title"}}},
		page:      page,
		templates: minimalTemplates(t),
		flat:      flat,
		model:     &model.BausteinsichtModel{},
		result:    &ForwardResult{},
	}
	applyModelElementChanges(in, map[string]bool{"other": true}, "v", "", &placement{childCount: map[string]int{}})
	if in.result.ElementsUpdated != 0 {
		t.Errorf("an element outside the filter is not updated: %d", in.result.ElementsUpdated)
	}
}

func TestReconcileAndFindHelpers(t *testing.T) {
	doc := drawio.NewDocument()
	page := doc.AddPage("view-v", "V")
	// An element without a bausteinsicht_id is left alone by both reconcile steps.
	foreign := page.Root().CreateElement("object")
	foreign.CreateAttr("id", "x9")
	foreign.CreateAttr("bausteinsicht_id", "")
	foreign.CreateElement("mxCell")
	result := &ForwardResult{}
	reconcileViewPage(page, map[string]bool{"a": true}, map[string]*model.Element{}, "", "v", result)
	reconcileOrphanedElements(page, map[string]*model.Element{}, result)
	if page.Root().SelectElement("object") == nil {
		t.Error("an element without a bausteinsicht_id is not removed")
	}

	// A bare flag in a style has its own key.
	if styleKey("dashed") != "dashed" || styleKey("a=b") != "a" {
		t.Error("styleKey")
	}

	// The back button needs a root; a view that cannot be resolved is no parent.
	createBackNavButton(pageWithoutRoot(t, doc, "view-noroot"), "v", "scope", &model.BausteinsichtModel{})
	if id, title := findParentView(tooDeepModel(), "other", "root"); id != "" || title != "" {
		t.Errorf("an unresolvable view is not a parent: %q %q", id, title)
	}

	// findElementByID: a missing child.
	m := &model.BausteinsichtModel{Model: map[string]model.Element{"a": {Kind: "container", Children: map[string]model.Element{"b": {Kind: "container"}}}}}
	if _, ok := findElementByID(m, "a.b"); !ok {
		t.Error("a.b exists")
	}
	if _, ok := findElementByID(m, "a.nope"); ok {
		t.Error("a.nope does not exist")
	}
}

func TestForwardSmallHelpers(t *testing.T) {
	// A template with sub-cell styles gives the element sub-cells.
	ts := drawio.TemplateStyle{TitleStyle: &drawio.SubCellStyle{Style: "t"}, TechStyle: &drawio.SubCellStyle{Style: "x"}, DescStyle: &drawio.SubCellStyle{Style: "d"}}
	if sub := subCellsFromTemplate(ts); sub == nil || sub.Title.Style != "t" || sub.Tech.Style != "x" || sub.Desc.Style != "d" {
		t.Errorf("sub-cells: %+v", sub)
	}
	if subCellsFromTemplate(drawio.TemplateStyle{}) != nil {
		t.Error("no sub-cell styles, no sub-cells")
	}

	// reconcileViewPage without a filter leaves the page as it is. The model
	// knows "a", so without the nil-filter guard the element would be removed
	// as being outside the view.
	doc := drawio.NewDocument()
	page := doc.AddPage("view-v", "V")
	if err := page.CreateElement(drawio.ElementData{ID: "a", Kind: "container", Title: "A", Width: 10, Height: 10}, ""); err != nil {
		t.Fatal(err)
	}
	reconcileViewPage(page, nil, map[string]*model.Element{"a": {Title: "A"}}, "", "v", &ForwardResult{})
	if page.FindElement("a") == nil {
		t.Error("no filter, no reconciliation")
	}

	// Children of a boundary that is not on the page: nothing to expand.
	kid := page.Root().CreateElement("object")
	kid.CreateAttr("id", "v--gone.kid")
	kid.CreateAttr("bausteinsicht_id", "gone.kid")
	kc := kid.CreateElement("mxCell")
	kc.CreateAttr("parent", "v--gone")
	kg := kc.CreateElement("mxGeometry")
	kg.CreateAttr("width", "50")
	kg.CreateAttr("height", "50")
	expandScopeToFitChildren(page, "gone", "v")
}

func TestApplyChangesToPage_ExpandsTheScopeBoundaryForNewChildren(t *testing.T) {
	doc := drawio.NewDocument()
	page := doc.AddPage("view-v", "V")
	flat := map[string]*model.Element{
		"scope":     {Kind: "container", Title: "Scope"},
		"scope.kid": {Kind: "container", Title: "Kid"},
	}
	m := &model.BausteinsichtModel{Model: map[string]model.Element{"scope": {Kind: "container", Title: "Scope", Children: map[string]model.Element{"kid": {Kind: "container", Title: "Kid"}}}}}
	result := &ForwardResult{}
	// A boundary that is smaller than its child: the child reaches past its edges.
	templates := boundaryTemplatesWithBoundarySize(t, ` width="20" height="20"`)
	createScopeBoundary("scope", "v", page, templates, flat, &m.Specification, result)
	size := func() (w, h float64) {
		geo := page.FindElement("scope").SelectElement("mxCell").SelectElement("mxGeometry")
		w, _ = strconv.ParseFloat(geo.SelectAttrValue("width", "0"), 64)
		h, _ = strconv.ParseFloat(geo.SelectAttrValue("height", "0"), 64)
		return w, h
	}
	beforeW, beforeH := size()
	in := forwardRenderInputs{
		cs:        &ChangeSet{ModelElementChanges: []ElementChange{{ID: "scope.kid", Type: Added}}},
		page:      page,
		templates: templates,
		flat:      flat,
		model:     m,
		result:    result,
	}
	applyChangesToPage(in, map[string]bool{"scope": true, "scope.kid": true}, "v", "scope")
	if page.FindElement("scope.kid") == nil || result.ElementsCreated != 1 {
		t.Fatalf("the child is created: %v", result.Warnings)
	}
	afterW, afterH := size()
	if afterW <= beforeW && afterH <= beforeH {
		t.Errorf("the boundary grows to hold the new child: %vx%v before, %vx%v after", beforeW, beforeH, afterW, afterH)
	}
}

func TestPlaceElementsWithLayout_SkipsWhatTheLayoutDoesNotPosition(t *testing.T) {
	doc := drawio.NewDocument()
	page := doc.AddPage("view-v", "V")
	flat := map[string]*model.Element{"a": {Kind: "container", Title: "A"}}
	in := forwardRenderInputs{page: page, templates: minimalTemplates(t), flat: flat, model: &model.BausteinsichtModel{}, result: &ForwardResult{}}
	placeElementsWithLayout(in, "v", "", []string{"a", "ghost"}, "layered")
	if page.FindElement("a") == nil || page.FindElement("ghost") != nil {
		t.Errorf("only the element of the model is placed: %v", in.result.Warnings)
	}
}
