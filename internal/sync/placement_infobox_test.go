package sync

import (
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/drawio"
)

// #824: a new element goes below everything that is on the page, the metadata
// box, the legend and the doc-link icon row included, never on top of them.
func TestComputePlacementStartsBelowTheInfoBoxes(t *testing.T) {
	doc := drawio.NewDocument()
	page := doc.AddPage("view-context", "Context")
	if err := page.CreateElement(drawio.ElementData{ID: "a", Kind: "system", Title: "A", X: 40, Y: 40, Width: 160, Height: 60}, ""); err != nil {
		t.Fatal(err)
	}
	// The boxes sit below the content, as the first sync puts them: 100 + 80.
	createInfoBox(page.Root(), metadataPrefix+"context", "meta", metadataX, 180, 500)
	createInfoBox(page.Root(), legendPrefix+"context", "legend", 600, 180, 200)
	boxesBottom := 180.0 + 120.0

	pl := computePlacement(page)
	if pl.nextY < boxesBottom+elementGap {
		t.Errorf("a new element starts at y=%.0f, inside or too close to the info boxes (bottom %.0f)", pl.nextY, boxesBottom)
	}
}

func TestComputePlacementWithoutInfoBoxesIsUnchanged(t *testing.T) {
	doc := drawio.NewDocument()
	page := doc.AddPage("view-context", "Context")
	if err := page.CreateElement(drawio.ElementData{ID: "a", Kind: "system", Title: "A", X: 40, Y: 40, Width: 160, Height: 60}, ""); err != nil {
		t.Fatal(err)
	}
	if pl := computePlacement(page); pl.nextY != 100+elementGap || pl.nextX != elementGap {
		t.Errorf("start = (%.0f, %.0f), want (%.0f, %.0f)", pl.nextX, pl.nextY, elementGap, 100+elementGap)
	}
	empty := doc.AddPage("view-empty", "Empty")
	if pl := computePlacement(empty); pl.nextY != 0 {
		t.Errorf("an empty page starts at y=0, got %.0f", pl.nextY)
	}
}
