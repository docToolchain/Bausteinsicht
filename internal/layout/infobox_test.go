package layout

import (
	"strconv"
	"testing"

	"github.com/beevik/etree"
	"github.com/docToolchain/Bausteinsicht/internal/drawio"
)

// addInfoBox adds a cell like the sync does for the metadata box and the
// legend: an object with an ID but no bausteinsicht_id.
func addInfoBox(t *testing.T, page *drawio.Page, id string, x, y, w, h float64) {
	t.Helper()
	obj := page.Root().CreateElement("object")
	obj.CreateAttr("id", id)
	obj.CreateAttr("label", id)
	cell := obj.CreateElement("mxCell")
	cell.CreateAttr("vertex", "1")
	cell.CreateAttr("parent", "1")
	g := cell.CreateElement("mxGeometry")
	for k, v := range map[string]string{"x": ftoa(x), "y": ftoa(y), "width": ftoa(w), "height": ftoa(h), "as": "geometry"} {
		g.CreateAttr(k, v)
	}
}

func ftoa(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

func parseNum(t *testing.T, g *etree.Element, name string) float64 {
	t.Helper()
	v, err := strconv.ParseFloat(g.SelectAttrValue(name, "0"), 64)
	if err != nil {
		t.Fatalf("bad %s", name)
	}
	return v
}

func infoBoxGeo(t *testing.T, page *drawio.Page, id string) geo {
	t.Helper()
	for _, o := range page.Root().SelectElements("object") {
		if o.SelectAttrValue("id", "") == id {
			return geoOf(t, o.FindElement("mxCell/mxGeometry"))
		}
	}
	t.Fatalf("info box %s not on the page", id)
	return geo{}
}

func geoOf(t *testing.T, g *etree.Element) geo {
	t.Helper()
	return geo{parseNum(t, g, "x"), parseNum(t, g, "y"), parseNum(t, g, "width"), parseNum(t, g, "height")}
}

// TestLayoutDocument_MovesTheInfoBoxesBelowTheContent (#772): the metadata box
// and the legend sit where the first sync put them, below the content of that
// time. After a layout the content has another extent; the boxes must follow it
// and not touch the elements.
func TestLayoutDocument_MovesTheInfoBoxesBelowTheContent(t *testing.T) {
	doc := drawio.NewDocument()
	page := doc.AddPage("v", "v")
	for _, id := range []string{"a", "b", "c", "d"} {
		addElem(t, page, id, "", 160, 60)
	}
	addEdge(page, "a", "b")
	addEdge(page, "b", "c")
	addEdge(page, "c", "d")
	// Where the first sync put them: right under the elements as they were.
	addInfoBox(t, page, "metadata-v", 40, 100, 360, 120)
	addInfoBox(t, page, "legend-v", 300, 100, 240, 120)
	metaBefore := infoBoxGeo(t, page, "metadata-v")

	if _, err := LayoutDocument(doc, Options{}); err != nil {
		t.Fatal(err)
	}

	bottom := 0.0
	for _, id := range []string{"a", "b", "c", "d"} {
		if g := geometry(t, page, id); g.y+g.h > bottom {
			bottom = g.y + g.h
		}
	}
	for _, id := range []string{"metadata-v", "legend-v"} {
		g := infoBoxGeo(t, page, id)
		if g.y < bottom {
			t.Errorf("%s starts at y=%v, above the bottom of the content (%v)", id, g.y, bottom)
		}
		for _, e := range []string{"a", "b", "c", "d"} {
			if overlap(g, geometry(t, page, e)) {
				t.Errorf("%s overlaps element %s", id, e)
			}
		}
	}
	meta := infoBoxGeo(t, page, "metadata-v")
	if meta.x != metaBefore.x || meta.w != metaBefore.w || meta.h != metaBefore.h {
		t.Errorf("x, width and height of the metadata box must be kept: %v before, %v after", metaBefore, meta)
	}
	if legend := infoBoxGeo(t, page, "legend-v"); legend.y != meta.y {
		t.Errorf("legend (y=%v) and metadata box (y=%v) must stay on one line", legend.y, meta.y)
	}
}

// The doc-link icons of the view hang on the metadata box and move with it; a
// page without boxes, and boxes on an empty page, are left alone.
func TestLayoutDocument_DocLinkIconsFollowTheMetadataBox(t *testing.T) {
	doc := drawio.NewDocument()
	page := doc.AddPage("v", "v")
	addElem(t, page, "a", "", 160, 60)
	addElem(t, page, "b", "", 160, 60)
	addEdge(page, "a", "b")
	addInfoBox(t, page, "metadata-v", 40, 100, 360, 120)
	addInfoBox(t, page, "doclink-view-v-0", 380, 108, 24, 24)
	metaBefore, iconBefore := infoBoxGeo(t, page, "metadata-v"), infoBoxGeo(t, page, "doclink-view-v-0")

	if _, err := LayoutDocument(doc, Options{}); err != nil {
		t.Fatal(err)
	}

	meta, icon := infoBoxGeo(t, page, "metadata-v"), infoBoxGeo(t, page, "doclink-view-v-0")
	if meta.y == metaBefore.y {
		t.Fatal("the metadata box did not move")
	}
	if got, want := icon.y-meta.y, iconBefore.y-metaBefore.y; got != want {
		t.Errorf("the icon is %v below the box's top, want %v as before", got, want)
	}
}

func TestLayoutDocument_InfoBoxesWithoutContentStay(t *testing.T) {
	doc := drawio.NewDocument()
	page := doc.AddPage("v", "v")
	addInfoBox(t, page, "metadata-v", 40, 100, 360, 120)
	before := infoBoxGeo(t, page, "metadata-v")
	if _, err := LayoutDocument(doc, Options{}); err != nil {
		t.Fatal(err)
	}
	if after := infoBoxGeo(t, page, "metadata-v"); after != before {
		t.Errorf("a box on a page without elements moved from %v to %v", before, after)
	}
}
