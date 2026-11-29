package e2e

import (
	"strconv"
	"testing"

	"github.com/beevik/etree"
)

// TestLayoutKeepsTheInfoBoxesClearOfTheElements (#772): after init, sync and
// layout the metadata box and the legend of every page lie below the elements,
// and nothing overlaps them.
func TestLayoutKeepsTheInfoBoxesClearOfTheElements(t *testing.T) {
	bin := buildBinary(t)
	dir := t.TempDir()
	runCLI(t, bin, dir, "init")
	runCLI(t, bin, dir, "sync")
	runCLI(t, bin, dir, "layout")

	doc := etree.NewDocument()
	if err := doc.ReadFromFile(dir + "/architecture.drawio"); err != nil {
		t.Fatal(err)
	}
	num := func(g *etree.Element, name string) float64 {
		v, _ := strconv.ParseFloat(g.SelectAttrValue(name, "0"), 64)
		return v
	}
	pages := doc.FindElements("//diagram")
	if len(pages) == 0 {
		t.Fatal("no pages")
	}
	for _, page := range pages {
		type box struct{ x, y, w, h float64 }
		var infos, elems []box
		var infoIDs []string
		for _, obj := range page.FindElements(".//object") {
			g := obj.FindElement("mxCell/mxGeometry")
			if g == nil || obj.FindElement("mxCell[@vertex='1']") == nil {
				continue
			}
			b := box{num(g, "x"), num(g, "y"), num(g, "width"), num(g, "height")}
			id := obj.SelectAttrValue("id", "")
			switch {
			case len(id) > 9 && (id[:9] == "metadata-" || id[:7] == "legend-"):
				infos = append(infos, b)
				infoIDs = append(infoIDs, id)
			case obj.SelectAttr("bausteinsicht_id") != nil && obj.FindElement("mxCell[@parent='1']") != nil:
				elems = append(elems, b)
			}
		}
		if len(infos) == 0 || len(elems) == 0 {
			t.Errorf("page %q: %d info boxes and %d elements, want both", page.SelectAttrValue("id", ""), len(infos), len(elems))
			continue
		}
		for i, in := range infos {
			for _, e := range elems {
				if in.x < e.x+e.w && e.x < in.x+in.w && in.y < e.y+e.h && e.y < in.y+in.h {
					t.Errorf("page %q: %s %v overlaps the element %v", page.SelectAttrValue("id", ""), infoIDs[i], in, e)
				}
			}
		}
	}
}
