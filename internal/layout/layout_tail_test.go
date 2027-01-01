package layout

import (
	"testing"

	"github.com/beevik/etree"
	"github.com/docToolchain/Bausteinsicht/internal/drawio"
)

func TestLayoutHelpersOnOddCells(t *testing.T) {
	doc := drawio.NewDocument()
	page := doc.AddPage("view-x", "X")
	root := page.Root()

	// A connector without a geometry is not touched; one with waypoints loses them.
	bare := root.CreateElement("mxCell")
	bare.CreateAttr("id", "rel-a-b-0")
	bare.CreateAttr("edge", "1")
	bare.CreateAttr("source", "a")
	bare.CreateAttr("target", "b")
	clearWaypoints(page)

	// A cell that is no vertex of the page, a vertex without geometry, and a cell wrapper without a cell.
	skipped := root.CreateElement("object")
	skipped.CreateAttr("id", "no-cell")
	nogeo := root.CreateElement("object")
	nogeo.CreateAttr("id", "metadata-v")
	c := nogeo.CreateElement("mxCell")
	c.CreateAttr("vertex", "1")
	c.CreateAttr("parent", "1")
	if bottom, boxes := contentBottomAndInfoBoxes(root); bottom != 0 || len(boxes) != 0 {
		t.Errorf("bottom %v, boxes %d", bottom, len(boxes))
	}
	if cellGeometry(skipped) != nil {
		t.Error("an object without a cell has no geometry")
	}
	if cellGeometry(nogeo) != nil {
		t.Error("a cell without a geometry")
	}
	g := etree.NewElement("mxGeometry")
	g.CreateAttr("y", "not a number")
	if number(g, "y") != 0 || number(g, "missing") != 0 {
		t.Error("numbers that cannot be read are 0")
	}
	if attrFloat(g, "y", 7) != 7 || attrFloat(g, "missing", 9) != 9 {
		t.Error("the fallback")
	}
}

func TestLayoutOfAPageWithoutARoot(t *testing.T) {
	doc := drawio.NewDocument()
	page := doc.AddPage("view-x", "X")
	page.Root().Parent().RemoveChild(page.Root())
	if n, p := layoutPage(page, Options{Algorithm: AlgorithmHierarchical, RankDir: "TB"}); n != 0 || p != 0 {
		t.Errorf("no root, nothing laid out: %d %d", n, p)
	}
}

func TestLayoutIgnoresCellsWithoutIDOrGeometryAndLoopsOfParents(t *testing.T) {
	doc := drawio.NewDocument()
	page := doc.AddPage("view-x", "X")
	root := page.Root()
	mk := func(id, parent string, geometry bool) {
		o := root.CreateElement("object")
		if id != "" {
			o.CreateAttr("id", id)
		}
		o.CreateAttr("bausteinsicht_id", "e-"+id)
		c := o.CreateElement("mxCell")
		c.CreateAttr("vertex", "1")
		c.CreateAttr("parent", parent)
		if geometry {
			c.CreateElement("mxGeometry").CreateAttr("as", "geometry")
		}
	}
	mk("", "1", true)       // no ID
	mk("nogeo", "1", false) // no geometry
	mk("p", "q", true)      // a loop of parents: p in q in p
	mk("q", "p", true)
	mk("ok", "1", true)
	connector := root.CreateElement("mxCell")
	connector.CreateAttr("id", "rel-ok-p-0")
	connector.CreateAttr("edge", "1")
	connector.CreateAttr("source", "p") // an end in a loop of parents
	connector.CreateAttr("target", "ok")
	connector.CreateAttr("parent", "1")
	if _, err := LayoutDocument(doc, Options{}); err != nil {
		t.Fatal(err)
	}
}
