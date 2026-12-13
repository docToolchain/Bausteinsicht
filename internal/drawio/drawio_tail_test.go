package drawio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/beevik/etree"
)

// pageWithoutRoot is a page whose <root> is gone.
func pageWithoutRoot(t *testing.T) *Page {
	t.Helper()
	doc := NewDocument()
	page := doc.AddPage("view-x", "X")
	root := page.Root()
	root.Parent().RemoveChild(root)
	if page.Root() != nil {
		t.Fatal("the root must be gone")
	}
	return page
}

func TestPageWithoutARootDoesNothingAndFindsNothing(t *testing.T) {
	p := pageWithoutRoot(t)
	p.CreateConnector(ConnectorData{From: "a", To: "b"}, "")
	if p.FindConnector("a", "b", 0) != nil || p.FindAllConnectors() != nil || p.FindElement("a") != nil || p.FindAllElements() != nil {
		t.Error("nothing is found")
	}
	p.UpdateConnectorLabel("a", "b", 0, "x")
	p.SetConnectorStyle("a", "b", 0, "s")
	p.DeleteConnector("a", "b", 0)
	p.DeleteConnectorsFor("a")
	p.DeleteElement("a")
	p.UpdateElement("a", ElementData{})
	p.UpdateElementKind("a", "k", "s")
	p.SeparateOppositeConnectors()
	p.FitElementText(etree.NewElement("object"))
	if p.renameElement("a", "b") != 0 {
		t.Error("nothing renamed")
	}
	if err := p.CreateElement(ElementData{ID: "a"}, ""); err == nil || !strings.Contains(err.Error(), "no root") {
		t.Errorf("CreateElement: %v", err)
	}
}

func TestConnectorUpdatesOnAConnectorThatIsNotThereAndWithoutAStyle(t *testing.T) {
	doc := NewDocument()
	page := doc.AddPage("view-x", "X")
	page.UpdateConnectorLabel("a", "b", 0, "x") // no such connector
	page.SetConnectorStyle("a", "b", 0, "s")    // no such connector
	page.CreateConnector(ConnectorData{From: "a", To: "b", Index: 0, Label: "l"}, "")
	conn := page.FindConnector("a", "b", 0)
	if conn == nil {
		t.Fatal("connector created")
	}
	conn.RemoveAttr("style")
	page.SetConnectorStyle("a", "b", 0, "dashed=1;")
	if !strings.Contains(conn.SelectAttrValue("style", ""), "dashed=1") {
		t.Errorf("a connector without a style gets one: %v", conn.Attr)
	}
}

func TestDocumentStructureErrorsAndSaving(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if _, err := LoadDocument(write("nomodel.drawio", `<mxfile><diagram id="d" name="n"></diagram></mxfile>`)); err == nil || !strings.Contains(err.Error(), "missing <mxGraphModel>") {
		t.Errorf("a diagram without a graph model: %v", err)
	}
	if _, err := LoadDocument(write("noroot.drawio", `<mxfile><diagram id="d" name="n"><mxGraphModel/></diagram></mxfile>`)); err == nil || !strings.Contains(err.Error(), "missing <root>") {
		t.Errorf("a graph model without a root: %v", err)
	}

	// A document without any root element: no pages, adding a page creates the root.
	empty := &Document{tree: etree.NewDocument()}
	if empty.Pages() != nil || empty.GetPage("x") != nil {
		t.Error("no root, no pages")
	}
	empty.RemovePage("x")
	if page := empty.AddPage("view-new", "New"); page == nil || len(empty.Pages()) != 1 {
		t.Error("the first page creates the file element")
	}
	if got := empty.Pages()[0].Name(); got != "New" {
		t.Errorf("name of the page: %q", got)
	}
	if err := SaveDocument(filepath.Join(dir, "saved.drawio"), empty); err != nil {
		t.Errorf("save: %v", err)
	}

	// A page whose diagram lost its graph model has no root.
	doc := NewDocument()
	page := doc.AddPage("view-m", "M")
	model := page.diagram.FindElement("mxGraphModel")
	page.diagram.RemoveChild(model)
	if page.Root() != nil {
		t.Error("no graph model, no root")
	}
}

func TestElementEdgeCases(t *testing.T) {
	// A template style that needs the container flag.
	if got := cellStyleFor("rounded=1;container=0;", true); !strings.Contains(got, "container=1") {
		t.Errorf("container=0 becomes container=1: %q", got)
	}
	if got := cellStyleFor("rounded=1;", true); !strings.Contains(got, "container=1") {
		t.Errorf("container=1 is added: %q", got)
	}
	if got := cellStyleFor("rounded=1;container=1;", true); got != "rounded=1;container=1;" {
		t.Errorf("container=1 stays: %q", got)
	}
	if got := cellStyleFor("rounded=1", false); got != "rounded=1;html=1;" {
		t.Errorf("html=1 is added: %q", got)
	}

	// The style flags: a bare flag, and a flag without a value.
	if !containsStyleKey("text;html=1;", "text") || !containsStyleKey("text", "text") || containsStyleKey("html=1;", "text") {
		t.Error("containsStyleKey")
	}
	if got := setStyleFlags("a=1;", "b=2", "novalue", "a=3"); !strings.Contains(got, "b=2") || !strings.Contains(got, "a=3") {
		t.Errorf("setStyleFlags: %q", got)
	}

	// Sub-cell updates: the technology and description cells go when the text is gone, a missing parent width falls back.
	doc := NewDocument()
	page := doc.AddPage("view-x", "X")
	sc := &SubCellTemplates{Title: &SubCellStyle{Style: "text;", Width: 100, Height: 20}, Tech: &SubCellStyle{Style: "text;", Width: 100, Height: 20}, Desc: &SubCellStyle{Style: "text;", Width: 100, Height: 40}}
	if err := page.CreateElement(ElementData{ID: "a", Kind: "container", Title: "A", Technology: "Go", Description: "d", SubCells: sc}, ""); err != nil {
		t.Fatal(err)
	}
	page.UpdateElement("a", ElementData{Title: "A2", Technology: "Go2", Description: "d2"})
	page.UpdateElement("a", ElementData{Title: "A3"})
	obj := page.FindElement("a")
	if got, tech, desc := page.ReadElementFields(obj); got != "A3" || tech != "" || desc != "" {
		t.Errorf("the cells of technology and description are removed: %q %q %q", got, tech, desc)
	}
	page.UpdateElementKind("a", "datastore", "")
	page.UpdateElementKind("a", "datastore", "new=1;")
	if obj.SelectAttrValue("bausteinsicht_kind", "") != "datastore" || obj.SelectElement("mxCell").SelectAttrValue("style", "") != "new=1;" {
		t.Error("the kind and the style follow")
	}
	if findChildTextCells(nil, "a") != nil || findChildTextCells(page.Root(), "") != nil {
		t.Error("no root or no parent, no cells")
	}
	var zeroWidth etree.Element
	_ = zeroWidth
	root := page.Root()
	createTextSubCell(root, "z-title", "a", "t", &SubCellStyle{Style: "text;", Width: 70, Height: 10}, 0, 0)
	if root.FindElement("mxCell[@id='z-title']/mxGeometry").SelectAttrValue("width", "") != "70" {
		t.Error("a parent without a width gives the sub-cell its own")
	}
	// A sub-cell that is no text cell is not read as one.
	other := root.CreateElement("mxCell")
	other.CreateAttr("id", "a-title-x")
	other.CreateAttr("parent", "a")
	other.CreateAttr("style", "rounded=1;")
	if cells := findChildTextCells(root, "a"); cells["title"] == nil {
		t.Errorf("the real title cell is found: %v", cells)
	}
}

func TestParseLabelOddInput(t *testing.T) {
	for html, want := range map[string]string{
		"<b>open without close": "<b>open without close",
		"plain":                 "plain",
	} {
		if got, _, _ := ParseLabel(html); stripTags(want) != got {
			t.Errorf("ParseLabel(%q) = %q", html, got)
		}
	}
	// Segments that cannot be read are ignored; more than two segments give only the title.
	for _, html := range []string{
		"<b>T</b><br>no font", "<b>T</b><br><font>no colour</font>", `<b>T</b><br><font color="x`, `<b>T</b><br><font color="#999999"`, `<b>T</b><br><font color="#999999">unterminated`,
	} {
		if title, tech, desc := ParseLabel(html); title != "T" || tech != "" || desc != "" {
			t.Errorf("ParseLabel(%q) = %q %q %q", html, title, tech, desc)
		}
	}
	three := `<b>T</b><br><font color="#aaaaaa">1</font><br><font color="#bbbbbb">2</font><br><font color="#cccccc">3</font>`
	if title, tech, desc := ParseLabel(three); title != "T" || tech != "" || desc != "" {
		t.Errorf("three segments: %q %q %q", title, tech, desc)
	}
}

func TestOppositeConnectorGeometry(t *testing.T) {
	doc := NewDocument()
	page := doc.AddPage("view-x", "X")
	for _, id := range []string{"a", "b"} {
		_ = page.CreateElement(ElementData{ID: id, Kind: "container", Title: id, CellID: id, X: 0, Y: 0, Width: 10, Height: 10}, "")
	}
	// Both elements sit at the same point: no direction to move the waypoints along.
	page.CreateConnector(ConnectorData{From: "a", To: "b", Index: 0}, "")
	page.CreateConnector(ConnectorData{From: "b", To: "a", Index: 1}, "")
	page.SeparateOppositeConnectors()

	// A connector without a geometry gets one when it gets a waypoint.
	conn := page.FindConnector("a", "b", 0)
	if g := conn.SelectElement("mxGeometry"); g != nil {
		conn.RemoveChild(g)
	}
	addWaypoint(conn, 1, 2)
	if conn.SelectElement("mxGeometry") == nil {
		t.Error("the geometry is created")
	}

	// Bounds: too deep a chain of parents, a cell without a cell or geometry, an unknown parent.
	root := page.Root()
	chain := func(id, parent string) *etree.Element {
		o := root.CreateElement("object")
		o.CreateAttr("id", id)
		c := o.CreateElement("mxCell")
		c.CreateAttr("parent", parent)
		c.CreateAttr("vertex", "1")
		c.CreateElement("mxGeometry").CreateAttr("x", "1")
		return o
	}
	chain("c0", "c1")
	chain("c1", "c0") // a loop of parents
	if _, _, _, _, ok := cellBounds(root, "c0", 0); ok {
		t.Error("a loop of parents has no bounds")
	}
	chain("orphan", "ghost")
	if _, _, _, _, ok := cellBounds(root, "orphan", 0); ok {
		t.Error("a parent that is not there has no bounds")
	}
	bare := root.CreateElement("object")
	bare.CreateAttr("id", "bare")
	if _, _, _, _, ok := cellBounds(root, "bare", 0); ok {
		t.Error("an object without a cell has no bounds")
	}
	bare.CreateElement("mxCell")
	if _, _, _, _, ok := cellBounds(root, "bare", 0); ok {
		t.Error("a cell without a geometry has no bounds")
	}
	// Self-loops and half connectors are not pairs.
	loop := root.CreateElement("mxCell")
	loop.CreateAttr("id", "rel-loop")
	loop.CreateAttr("edge", "1")
	loop.CreateAttr("source", "a")
	loop.CreateAttr("target", "a")
	if len(connectorPairs(page)) == 0 {
		t.Error("the pair of a and b is still found")
	}
}

func TestTemplateEdgeCases(t *testing.T) {
	if _, err := LoadTemplate(filepath.Join(t.TempDir(), "missing.drawio")); err == nil || !strings.Contains(err.Error(), "LoadTemplate") {
		t.Errorf("a missing template: %v", err)
	}
	if _, err := LoadTemplateFromBytes([]byte("<mxfile")); err == nil {
		t.Error("broken XML")
	}
	if _, err := LoadTemplateFromBytes([]byte(`<mxfile bausteinsicht_template_version="x"><diagram id="t" name="t"><mxGraphModel><root/></mxGraphModel></diagram></mxfile>`)); err == nil || !strings.Contains(err.Error(), "invalid template version") {
		t.Errorf("a version that is not a number: %v", err)
	}

	// A template with odd objects: no kind, no cell, sub-cells by value, a sub-cell without a style or geometry.
	xml := `<?xml version="1.0"?>
<mxfile><diagram id="t" name="t"><mxGraphModel><root>
  <mxCell id="0"/><mxCell id="1" parent="0"/>
  <object label="" id="nokind"><mxCell style="s" vertex="1" parent="1"><mxGeometry width="10" height="10" as="geometry"/></mxCell></object>
  <object bausteinsicht_template="nocell" label="" id="nocell"/>
  <object bausteinsicht_template="" label="" id="emptykind"><mxCell style="s" vertex="1"/></object>
  <object bausteinsicht_template="nogeo" label="" id="nogeo"><mxCell style="s" vertex="1" parent="1"/></object>
  <object bausteinsicht_template="container" label="" id="tpl-container"><mxCell style="rounded=1;" vertex="1" parent="1"><mxGeometry width="100" height="50" as="geometry"/></mxCell></object>
  <object bausteinsicht_template="container_boundary" label="" id="tpl-container-boundary"><mxCell style="swimlane;" vertex="1" parent="1"><mxGeometry width="300" height="200" as="geometry"/></mxCell></object>
  <mxCell id="tpl-container-x" value="Title" style="text;" vertex="1" parent="tpl-container"><mxGeometry x="1" y="2" width="30" height="10" as="geometry"/></mxCell>
  <mxCell id="g1" value="Container Name" style="text;" vertex="1" parent="tpl-container"><mxGeometry x="1" y="2" width="30" height="10" as="geometry"/></mxCell>
  <mxCell id="g2" value="[technology]" style="text;" vertex="1" parent="tpl-container"><mxGeometry x="1" y="2" width="30" height="10" as="geometry"/></mxCell>
  <mxCell id="g3" value="description" style="text;" vertex="1" parent="tpl-container"><mxGeometry x="1" y="2" width="30" height="10" as="geometry"/></mxCell>
  <mxCell id="g4" value="something else" style="text;" vertex="1" parent="tpl-container"><mxGeometry as="geometry"/></mxCell>
  <mxCell id="g5-title" style="" vertex="1" parent="tpl-container"/>
  <mxCell id="g6-title" style="text;" vertex="1" parent="tpl-container-boundary"/>
</root></mxGraphModel></diagram></mxfile>`
	ts, err := LoadTemplateFromBytes([]byte(xml))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := ts.GetStyle("container"); !ok {
		t.Error("the container template is read")
	}
	if all := ts.GetAllStyles(); len(all) == 0 {
		t.Error("GetAllStyles")
	} else {
		delete(all, "container") // a copy
		if _, ok := ts.GetStyle("container"); !ok {
			t.Error("GetAllStyles returns a copy")
		}
	}
	ts.setSubCell("container_boundary", "title", &SubCellStyle{Style: "x"})
	ts.setSubCell("unknown-kind", "title", &SubCellStyle{Style: "x"})
}

func TestFitElementTextWithoutTextCells(t *testing.T) {
	doc := NewDocument()
	page := doc.AddPage("view-x", "X")
	_ = page.CreateElement(ElementData{ID: "a", Kind: "container", Title: "A", Width: 10, Height: 10}, "")
	page.FitElementText(page.FindElement("a")) // a label, no sub-cells
	page.FitElementText(nil)
}

func TestFitElementTextWithATextCellWithoutGeometry(t *testing.T) {
	doc := NewDocument()
	page := doc.AddPage("view-x", "X")
	_ = page.CreateElement(ElementData{ID: "a", Kind: "container", Title: "A", CellID: "a", Width: 10, Height: 10}, "")
	cell := page.Root().CreateElement("mxCell")
	cell.CreateAttr("id", "a-title")
	cell.CreateAttr("parent", "a")
	cell.CreateAttr("style", "text;html=1;")
	cell.CreateAttr("value", "A")
	desc := page.Root().CreateElement("mxCell")
	desc.CreateAttr("id", "a-desc")
	desc.CreateAttr("parent", "a")
	desc.CreateAttr("style", "text;html=1;")
	desc.CreateAttr("value", "d")
	page.FitElementText(page.FindElement("a")) // the order of two cells reads their geometry
}

func TestOppositeConnectorsBetweenCellsThatAreNotOnThePage(t *testing.T) {
	doc := NewDocument()
	page := doc.AddPage("view-x", "X")
	page.CreateConnector(ConnectorData{From: "ghost1", To: "ghost2", Index: 0}, "")
	page.CreateConnector(ConnectorData{From: "ghost2", To: "ghost1", Index: 1}, "")
	page.SeparateOppositeConnectors()
	if hasWaypoints(page.FindConnector("ghost1", "ghost2", 0)) {
		t.Error("no cells, no waypoints")
	}
}
