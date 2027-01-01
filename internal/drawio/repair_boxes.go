package drawio

import (
	"sort"
	"strconv"
	"strings"

	"github.com/beevik/etree"
)

// widthEpsilon is the tolerance below which a width difference is ignored, so
// that rounding in formatFloat does not make the repair report spurious work.
const widthEpsilon = 0.5

// heightEpsilon is the same tolerance for the vertical-overflow check.
const heightEpsilon = 0.5

// BoxRepair describes the geometry change RepairElementBoxes makes (or, in a dry
// run, would make) to one element's text sub-cells (#881).
type BoxRepair struct {
	Page        string  // name of the page the element is on
	ElementID   string  // the element's bausteinsicht_id
	OldWidth    float64 // the title cell's width before the repair
	NewWidth    float64 // the available width the text cells are set to
	ShapeGrewBy float64 // height added to the shape so the text fits (0 if none)
}

// DetectBrokenBoxes reports, without changing anything, the elements whose text
// cells no longer fit their (user-resized) shape and would be changed by
// RepairElementBoxes. Sync uses it to warn and point at `repair-boxes`.
func (p *Page) DetectBrokenBoxes() []BoxRepair {
	root := p.Root()
	if root == nil {
		return nil
	}
	var broken []BoxRepair
	for _, obj := range p.FindAllElements() {
		if plan, ok := planBoxRepair(p, root, obj); ok {
			broken = append(broken, plan)
		}
	}
	return broken
}

// RepairElementBoxes makes every element's title/technology/description text
// cells span the available width of their (possibly user-resized) shape and
// re-fits their height, without touching the model, the element positions or any
// unrelated content (#881). A cell that is already the right width and tall
// enough is left as it is, so the call is idempotent. It returns one BoxRepair
// per element it changed.
func (p *Page) RepairElementBoxes() []BoxRepair {
	root := p.Root()
	if root == nil {
		return nil
	}
	var repairs []BoxRepair
	for _, obj := range p.FindAllElements() {
		plan, ok := planBoxRepair(p, root, obj)
		if !ok {
			continue
		}
		applyBoxRepair(p, root, obj)
		repairs = append(repairs, plan)
	}
	return repairs
}

// orderedTextCells returns an element's text cells sorted top-to-bottom, the
// order in which fitTextCell accumulates the vertical shift.
func orderedTextCells(root *etree.Element, cellID string) []*etree.Element {
	cells := findChildTextCells(root, cellID)
	ordered := make([]*etree.Element, 0, len(cells))
	for _, role := range []string{"title", "tech", "desc"} {
		if c, ok := cells[role]; ok {
			ordered = append(ordered, c)
		}
	}
	sort.SliceStable(ordered, func(i, j int) bool { return geomNum(ordered[i], "y") < geomNum(ordered[j], "y") })
	return ordered
}

// shapeWidth returns the current width of an element's shape.
func shapeWidth(obj *etree.Element) float64 {
	geom := obj.FindElement("mxCell/mxGeometry")
	if geom == nil {
		return 0
	}
	w, _ := strconv.ParseFloat(geom.SelectAttrValue("width", "0"), 64)
	return w
}

// shapeHeight returns the current height of an element's shape.
func shapeHeight(obj *etree.Element) float64 {
	geom := obj.FindElement("mxCell/mxGeometry")
	if geom == nil {
		return 0
	}
	h, _ := strconv.ParseFloat(geom.SelectAttrValue("height", "0"), 64)
	return h
}

// lowestCellBottom returns the largest y+height over the element's text cells,
// i.e. how far down the content reaches inside the shape.
func lowestCellBottom(cells []*etree.Element) float64 {
	bottom := 0.0
	for _, c := range cells {
		if b := geomNum(c, "y") + geomNum(c, "height"); b > bottom {
			bottom = b
		}
	}
	return bottom
}

// planBoxRepair computes, read-only, whether an element's text cells need
// refitting to their shape and what the result would be. The arithmetic mirrors
// FitElementText so a plan and the applied repair agree.
func planBoxRepair(p *Page, root, obj *etree.Element) (BoxRepair, bool) {
	cellID := obj.SelectAttrValue("id", "")
	ordered := orderedTextCells(root, cellID)
	if len(ordered) == 0 {
		return BoxRepair{}, false
	}
	pw := shapeWidth(obj)
	if pw <= 0 {
		return BoxRepair{}, false
	}

	// createTextSubCell sets every text cell to the full shape width (the x
	// inset notwithstanding), so "fits" means cell width == shape width.
	avail := pw
	changed := false
	var oldW, newW float64
	shift := 0.0
	for _, c := range ordered {
		w, h := geomNum(c, "width"), geomNum(c, "height")
		id := c.SelectAttrValue("id", "")
		if hasSuffix(id, "-title") {
			oldW, newW = w, avail
		}
		if diff := avail - w; diff > widthEpsilon || diff < -widthEpsilon {
			changed = true
		}
		// Title and technology grow to their wrapped text at the available
		// width; the description keeps its height (its text is truncated).
		if hasSuffix(id, "-title") || hasSuffix(id, "-tech") {
			if need := neededTextHeight(CellText(c), c.SelectAttrValue("style", ""), avail); need > h {
				shift += need - h
			}
		}
	}
	if shift > 0 {
		changed = true
	}
	// Vertical overflow (#881 review): after the user shrinks a shape, a text
	// cell can reach below its bottom. FitElementText slides the cells and the
	// shape bottom down together, so it never removes a pre-existing overflow;
	// the shape must grow by that amount on top of any wrapping growth.
	overflow := 0.0
	if ph := shapeHeight(obj); ph > 0 {
		if o := lowestCellBottom(ordered) - ph; o > heightEpsilon {
			overflow = o
			changed = true
		}
	}
	// A diagram made before the pin migration has unpinned text cells; adding
	// the pins is a repair even when the geometry already fits (#882).
	for _, c := range ordered {
		if !hasTextPins(c) {
			changed = true
			break
		}
	}
	if !changed {
		return BoxRepair{}, false
	}
	return BoxRepair{
		Page:        p.Name(),
		ElementID:   obj.SelectAttrValue("bausteinsicht_id", ""),
		OldWidth:    oldW,
		NewWidth:    newW,
		ShapeGrewBy: shift + overflow,
	}, true
}

// applyBoxRepair widens an element's text cells to the available width of its
// shape and then re-fits their height via FitElementText (which also grows the
// shape when the text needs it). Cell x-positions are left untouched.
func applyBoxRepair(p *Page, root, obj *etree.Element) {
	cellID := obj.SelectAttrValue("id", "")
	pw := shapeWidth(obj)
	if pw <= 0 {
		return
	}
	for _, c := range orderedTextCells(root, cellID) {
		geom := c.SelectElement("mxGeometry")
		if geom == nil {
			continue
		}
		geom.CreateAttr("width", formatFloat(pw))
	}
	p.FitElementText(obj)
	growShapeToFitCells(root, obj)
	for _, c := range orderedTextCells(root, cellID) {
		ensureTextPins(c)
	}
}

// hasTextPins reports whether a text cell already carries all of textPinFlags.
func hasTextPins(c *etree.Element) bool {
	style := c.SelectAttrValue("style", "")
	for _, f := range textPinFlags {
		if !strings.Contains(style, f) {
			return false
		}
	}
	return true
}

// ensureTextPins adds the pin flags to a text cell if any are missing, so the
// cell's width follows the shape on resize in draw.io >= 33.0.2 (#882).
func ensureTextPins(c *etree.Element) {
	if hasTextPins(c) {
		return
	}
	c.CreateAttr("style", setStyleFlags(c.SelectAttrValue("style", ""), textPinFlags...))
}

// growShapeToFitCells extends an element's shape downward so that no text cell
// reaches below its bottom (#881 review). FitElementText only grows the shape
// for wrapped title/technology text; a cell left hanging out after the user
// shrank the shape needs this separate, position-preserving growth. It never
// shrinks the shape, so the call stays idempotent.
func growShapeToFitCells(root, obj *etree.Element) {
	geom := obj.FindElement("mxCell/mxGeometry")
	if geom == nil {
		return
	}
	bottom := lowestCellBottom(orderedTextCells(root, obj.SelectAttrValue("id", "")))
	if h, _ := strconv.ParseFloat(geom.SelectAttrValue("height", "0"), 64); bottom > h+heightEpsilon {
		geom.CreateAttr("height", formatFloat(bottom))
	}
}
