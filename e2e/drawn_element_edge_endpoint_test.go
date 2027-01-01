package e2e

import (
	"os"
	"strings"
	"testing"

	"github.com/beevik/etree"
)

// TestForwardSyncEdgeToDrawnElementResolves (#847): when a relationship points
// at an element that was DRAWN in draw.io, the drawn cell carries draw.io's own
// random id (e.g. "x1"), not the page-scoped "<view>--<id>" convention that the
// forward pass builds connector endpoints from. Before the fix the forward pass
// emitted an edge with target="containers--onlineshop.recommendations", a cell
// that did not exist (the element's cell was "x1"), so the edge dangled and was
// invisible (the IntelliJ editor dropped the target entirely on save). Every
// rendered connector endpoint must point at a cell that exists on the page.
//
// The element is nested into the model directly here (standing in for a correct
// reverse-add) so the scenario is isolated to the forward pass; the draw.io
// cell keeps the random id a hand-drawn shape would have. Reverse-add storing a
// drawn nested element under a flat dotted key that does not resolve is tracked
// in #864; remove this manual nesting once that is fixed.
func TestForwardSyncEdgeToDrawnElementResolves(t *testing.T) {
	bin := buildBinary(t)
	dir := t.TempDir()
	runCLI(t, bin, dir, "init")
	runCLI(t, bin, dir, "sync")

	// Draw the element on the containers page the way draw.io does, BEFORE it
	// exists in the model, so sync never gives it a convention cell: an
	// <object> with a random cell id, carrying only bausteinsicht_id.
	drawioPath := dir + "/architecture.drawio"
	doc := etree.NewDocument()
	if err := doc.ReadFromFile(drawioPath); err != nil {
		t.Fatal(err)
	}
	root := doc.FindElement("//diagram[@id='view-containers']//root")
	if root == nil {
		t.Fatal("setup: no containers page root")
	}
	obj := root.CreateElement("object")
	obj.CreateAttr("id", "x1") // draw.io's own id, not the "<view>--<id>" convention
	obj.CreateAttr("label", "Recommendations")
	obj.CreateAttr("bausteinsicht_id", "onlineshop.recommendations")
	obj.CreateAttr("bausteinsicht_kind", "container")
	cell := obj.CreateElement("mxCell")
	cell.CreateAttr("style", "rounded=1;")
	cell.CreateAttr("vertex", "1")
	cell.CreateAttr("parent", "containers--onlineshop")
	geo := cell.CreateElement("mxGeometry")
	for k, v := range map[string]string{"x": "40", "y": "440", "width": "120", "height": "60", "as": "geometry"} {
		geo.CreateAttr(k, v)
	}
	if err := doc.WriteToFile(drawioPath); err != nil {
		t.Fatal(err)
	}

	// Nest the element into the model (standing in for a correct reverse-add,
	// tracked in #864), so its dot-path id onlineshop.recommendations resolves;
	// it is now on the page only as the drawn "x1" cell. onlineshop.* is
	// wildcarded into the containers view, so the element and its connector
	// render there.
	modelPath := dir + "/architecture.jsonc"
	src, err := os.ReadFile(modelPath)
	if err != nil {
		t.Fatal(err)
	}
	marker := `"children": {`
	i := strings.Index(string(src), marker)
	if i < 0 {
		t.Fatal("setup: onlineshop children block not found in the init model")
	}
	i += len(marker)
	child := "\n        \"recommendations\": {\n          \"kind\": \"container\",\n          \"title\": \"Recommendations\"\n        },"
	out := string(src[:i]) + child + string(src[i:])
	if err := os.WriteFile(modelPath, []byte(out), 0o600); err != nil {
		t.Fatal(err)
	}

	// Add the relationship to the model, then forward-render it.
	runCLI(t, bin, dir, "add", "relationship",
		"--from", "onlineshop.api", "--to", "onlineshop.recommendations", "--label", "uses")
	runCLI(t, bin, dir, "sync")

	doc = etree.NewDocument()
	if err := doc.ReadFromFile(drawioPath); err != nil {
		t.Fatal(err)
	}
	page := doc.FindElement("//diagram[@id='view-containers']")
	if page == nil {
		t.Fatal("no containers page")
	}
	cellIDs := map[string]bool{}
	for _, el := range page.FindElements(".//object") {
		if id := el.SelectAttrValue("id", ""); id != "" {
			cellIDs[id] = true
		}
	}
	for _, el := range page.FindElements(".//mxCell") {
		if id := el.SelectAttrValue("id", ""); id != "" {
			cellIDs[id] = true
		}
	}

	sawEdgeToRecommendations := false
	for _, edge := range page.FindElements(".//mxCell[@edge='1']") {
		srcRef := edge.SelectAttrValue("source", "")
		tgtRef := edge.SelectAttrValue("target", "")
		id := edge.SelectAttrValue("id", "")
		if strings.Contains(srcRef, "recommendations") || strings.Contains(tgtRef, "recommendations") {
			sawEdgeToRecommendations = true
		}
		if srcRef != "" && !cellIDs[srcRef] {
			t.Errorf("connector %q has source %q but no such cell exists on the page (dangling edge)", id, srcRef)
		}
		if tgtRef != "" && !cellIDs[tgtRef] {
			t.Errorf("connector %q has target %q but no such cell exists on the page (dangling edge)", id, tgtRef)
		}
	}
	if !sawEdgeToRecommendations {
		t.Fatal("no forward-rendered connector for onlineshop.api -> onlineshop.recommendations; the test would not catch the bug")
	}
}
