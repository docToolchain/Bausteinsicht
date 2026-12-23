package drawio

import (
	"strconv"
	"testing"
)

func cellWidth(t *testing.T, p *Page, id string) float64 {
	t.Helper()
	for _, c := range p.Root().SelectElements("mxCell") {
		if c.SelectAttrValue("id", "") == id {
			g := c.SelectElement("mxGeometry")
			w, _ := strconv.ParseFloat(g.SelectAttrValue("width", "0"), 64)
			return w
		}
	}
	t.Fatalf("no cell %q", id)
	return 0
}

func cellX(t *testing.T, p *Page, id string) float64 {
	t.Helper()
	for _, c := range p.Root().SelectElements("mxCell") {
		if c.SelectAttrValue("id", "") == id {
			g := c.SelectElement("mxGeometry")
			x, _ := strconv.ParseFloat(g.SelectAttrValue("x", "0"), 64)
			return x
		}
	}
	t.Fatalf("no cell %q", id)
	return 0
}

func setObjectWidth(t *testing.T, p *Page, id string, w float64) {
	t.Helper()
	g := p.FindElement(id).FindElement("mxCell/mxGeometry")
	if g == nil {
		t.Fatalf("no geometry for object %q", id)
	}
	g.CreateAttr("width", formatFloat(w))
}

func setCellValue(t *testing.T, p *Page, id, value string) {
	t.Helper()
	for _, c := range p.Root().SelectElements("mxCell") {
		if c.SelectAttrValue("id", "") == id {
			c.CreateAttr("value", value)
			return
		}
	}
	t.Fatalf("no cell %q", id)
}

// #881: after the user widens a shape in draw.io the title/tech/description text
// cells keep their old width and clip the text. RepairElementBoxes makes every
// text cell span the resized shape; element positions are untouched and the call
// is idempotent.
func TestRepairElementBoxes_WidensTextCellsToResizedParent(t *testing.T) {
	p := fitPage(t, "API") // width 160; sub-cells created at width 160
	setObjectWidth(t, p, "u", 320)

	if w := cellWidth(t, p, "u-title"); w != 160 {
		t.Fatalf("precondition: title cell width %v, want the stale 160", w)
	}

	repairs := p.RepairElementBoxes()
	if len(repairs) != 1 || repairs[0].ElementID != "u" {
		t.Fatalf("want one repair of element u, got %+v", repairs)
	}
	if repairs[0].NewWidth != 320 {
		t.Errorf("reported new width %v, want 320", repairs[0].NewWidth)
	}
	for _, id := range []string{"u-title", "u-tech", "u-desc"} {
		if w := cellWidth(t, p, id); w != 320 {
			t.Errorf("%s width %v, want 320 (the resized shape)", id, w)
		}
		if x := cellX(t, p, id); x != 0 {
			t.Errorf("%s x moved to %v, want 0 (positions preserved)", id, x)
		}
	}

	if again := p.RepairElementBoxes(); len(again) != 0 {
		t.Errorf("not idempotent: a second run reported %+v", again)
	}
}

// A shape that is too short for its (wrapped) title must grow to make the text
// fully visible, and the repair must report that growth so a dry run can warn.
func TestRepairElementBoxes_GrowsShapeWhenTitleNeedsMoreHeight(t *testing.T) {
	p := fitPage(t, "API") // short title, no growth: parent stays 140
	// A stale diagram: a long title sits in a cell that was never re-fitted.
	setCellValue(t, p, "u-title", longTitle)
	h0 := objectHeight(t, p, "u")

	repairs := p.RepairElementBoxes()
	if len(repairs) != 1 {
		t.Fatalf("want one repair, got %+v", repairs)
	}
	if repairs[0].ShapeGrewBy <= 0 {
		t.Errorf("want the shape to grow to fit the title; reported growth %v", repairs[0].ShapeGrewBy)
	}
	if h := objectHeight(t, p, "u"); h <= h0 {
		t.Errorf("shape height %v did not grow from %v", h, h0)
	}
	if _, th := cellGeom(t, p, "u-title"); th < 3*14 {
		t.Errorf("title cell height %v cannot hold the wrapped long title", th)
	}
}

// An element whose text cells already span the shape and fit their text is left
// untouched: no repair is reported.
func TestRepairElementBoxes_LeavesAFittingElementAlone(t *testing.T) {
	p := fitPage(t, "API")
	if repairs := p.RepairElementBoxes(); len(repairs) != 0 {
		t.Errorf("a freshly created, fitting element should need no repair, got %+v", repairs)
	}
}
