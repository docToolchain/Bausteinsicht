package e2e

// TestNewElementDoesNotCoverTheInfoBoxes covers #824: a new element on a page
// that already has its metadata box and legend is placed below them, not on top.

import (
	"path/filepath"
	"strconv"
	"testing"

	"github.com/beevik/etree"
)

func TestNewElementDoesNotCoverTheInfoBoxes(t *testing.T) {
	bin := buildBinary(t)
	dir := t.TempDir()
	runCLI(t, bin, dir, "init")
	runCLI(t, bin, dir, "add", "element", "--id", "support", "--kind", "actor", "--title", "Support Agent")
	runCLI(t, bin, dir, "add", "view", "context", "--include", "support")
	runCLI(t, bin, dir, "sync")

	doc := etree.NewDocument()
	if err := doc.ReadFromFile(filepath.Join(dir, "architecture.drawio")); err != nil {
		t.Fatal(err)
	}
	var page *etree.Element
	for _, d := range doc.FindElements("//diagram") {
		if d.SelectAttrValue("id", "") == "view-context" {
			page = d
		}
	}
	if page == nil {
		t.Fatal("page of the view context not found")
	}

	rect := func(obj *etree.Element) (x, y, w, h float64) {
		geom := obj.SelectElement("mxCell").SelectElement("mxGeometry")
		num := func(name string) float64 {
			v, _ := strconv.ParseFloat(geom.SelectAttrValue(name, "0"), 64)
			return v
		}
		return num("x"), num("y"), num("width"), num("height")
	}
	var support *etree.Element
	var boxes []*etree.Element
	for _, obj := range page.FindElements(".//object") {
		switch id := obj.SelectAttrValue("id", ""); {
		case obj.SelectAttrValue("bausteinsicht_id", "") == "support":
			support = obj
		case len(id) > 9 && id[:9] == "metadata-", len(id) > 7 && id[:7] == "legend-":
			boxes = append(boxes, obj)
		}
	}
	if support == nil || len(boxes) == 0 {
		t.Fatalf("the new element and the info boxes must be on the page (support=%v, boxes=%d)", support != nil, len(boxes))
	}
	sx, sy, sw, sh := rect(support)
	for _, box := range boxes {
		bx, by, bw, bh := rect(box)
		if sx < bx+bw && bx < sx+sw && sy < by+bh && by < sy+sh {
			t.Errorf("the new element (%.0f,%.0f %.0fx%.0f) covers %s (%.0f,%.0f %.0fx%.0f)",
				sx, sy, sw, sh, box.SelectAttrValue("id", ""), bx, by, bw, bh)
		}
	}
}
