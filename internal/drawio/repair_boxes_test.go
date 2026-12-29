package drawio

import (
	"strconv"
	"strings"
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

func setObjectHeight(t *testing.T, p *Page, id string, h float64) {
	t.Helper()
	g := p.FindElement(id).FindElement("mxCell/mxGeometry")
	if g == nil {
		t.Fatalf("no geometry for object %q", id)
	}
	g.CreateAttr("height", formatFloat(h))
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

// #881 (review): after the user SHRINKS a shape in draw.io, a text cell can
// hang out below the bottom of the shape. The widths are unchanged and the
// title/tech need no more height, so the old width/height checks miss it and
// repair-boxes wrongly reported "all fit". The repair must detect the overflow
// and grow the shape to contain the cells; a dry run must report the growth.
func TestRepairElementBoxes_GrowsShapeWhenCellsOverflowBottom(t *testing.T) {
	p := fitPage(t, "API") // shape 160x140; description cell bottom at 120
	lowest := 0.0
	for _, id := range []string{"u-title", "u-tech", "u-desc"} {
		if y, h := cellGeom(t, p, id); y+h > lowest {
			lowest = y + h
		}
	}
	setObjectHeight(t, p, "u", 100) // shrink below the lowest cell: desc overflows
	if lowest <= 100 {
		t.Fatalf("precondition: lowest cell bottom %v should exceed the shrunk height 100", lowest)
	}

	// DetectBrokenBoxes (what sync warns from) must see it too.
	if broken := p.DetectBrokenBoxes(); len(broken) != 1 {
		t.Fatalf("overflow not detected read-only; got %+v", broken)
	}

	repairs := p.RepairElementBoxes()
	if len(repairs) != 1 || repairs[0].ElementID != "u" {
		t.Fatalf("overflow not detected; want one repair of u, got %+v", repairs)
	}
	if repairs[0].ShapeGrewBy <= 0 {
		t.Errorf("want reported shape growth > 0, got %v", repairs[0].ShapeGrewBy)
	}
	sh := objectHeight(t, p, "u")
	if sh < lowest {
		t.Errorf("shape height %v still below the lowest cell bottom %v", sh, lowest)
	}
	for _, id := range []string{"u-title", "u-tech", "u-desc"} {
		if y, h := cellGeom(t, p, id); y+h > sh+0.5 {
			t.Errorf("%s bottom %v still exceeds shape height %v", id, y+h, sh)
		}
	}
	if again := p.RepairElementBoxes(); len(again) != 0 {
		t.Errorf("not idempotent: a second run reported %+v", again)
	}
}

// #882 migration: an element from a diagram made before pins existed has
// unpinned text cells. repair-boxes detects that and adds pinX=both;pinY=top so
// the text follows the shape on resize, even when the geometry already fits.
func TestRepairElementBoxes_AddsMissingPins(t *testing.T) {
	p := fitPage(t, "API") // sub-cells are created pinned
	// Simulate a pre-pin diagram: strip the pins from every text cell.
	for _, id := range []string{"u-title", "u-tech", "u-desc"} {
		c := findCellByID(p.Root(), id)
		s := c.SelectAttrValue("style", "")
		s = strings.ReplaceAll(s, "pinX=both;", "")
		s = strings.ReplaceAll(s, "pinY=top;", "")
		c.CreateAttr("style", s)
	}
	if strings.Contains(cellStyle(p, "u-title"), "pinX=both") {
		t.Fatal("precondition: the title cell should be unpinned")
	}

	if broken := p.DetectBrokenBoxes(); len(broken) != 1 {
		t.Fatalf("unpinned element not detected read-only: %+v", broken)
	}
	if reps := p.RepairElementBoxes(); len(reps) != 1 || reps[0].ElementID != "u" {
		t.Fatalf("want one repair of u, got %+v", reps)
	}
	for _, id := range []string{"u-title", "u-tech", "u-desc"} {
		s := cellStyle(p, id)
		if !strings.Contains(s, "pinX=both") || !strings.Contains(s, "pinY=top") {
			t.Errorf("%s not pinned after repair: %s", id, s)
		}
	}
	if again := p.RepairElementBoxes(); len(again) != 0 {
		t.Errorf("not idempotent: a second run reported %+v", again)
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
