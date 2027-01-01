package sync

import (
	"strings"
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/drawio"
	"github.com/docToolchain/Bausteinsicht/internal/model"
)

func TestBuildMetadataLabel_DescriptionRepoAuthor(t *testing.T) {
	got := buildMetadataLabel(model.View{Title: "T <1>", Description: "About & more"}, model.Config{Repo: "r/x", Author: "Ann"}, "m.jsonc", "2026-01-01 10:00")
	for _, want := range []string{"<b>T &lt;1&gt;</b>", "<br>About &amp; more", "Repo: r/x<br>", "Source: m.jsonc", "Last synced: 2026-01-01 10:00", "<br>Author: Ann"} {
		if !strings.Contains(got, want) {
			t.Errorf("label lacks %q:\n%s", want, got)
		}
	}
	bare := buildMetadataLabel(model.View{Title: "T"}, model.Config{}, "m.jsonc", "now")
	if strings.Contains(bare, "Repo:") || strings.Contains(bare, "Author:") {
		t.Errorf("no repo and no author:\n%s", bare)
	}
}

func TestInfoBoxesOnPagesWithoutRoot(t *testing.T) {
	doc := drawio.NewDocument()
	broken := pageWithoutRoot(t, doc, "view-broken")
	if createMetadata(broken, "broken", model.View{Title: "T"}, model.Config{}, "m", "t") {
		t.Error("no root, no metadata box")
	}
	if createLegend(broken, "broken", model.Specification{}, minimalTemplates(t), map[string]bool{}, map[string]*model.Element{}) {
		t.Error("no root, no legend")
	}
	if computeMaxY(broken) != 0 || computeContentWidth(broken) != 0 {
		t.Error("no root, no extent")
	}
	if refreshSyncTime(broken, "broken", "t") {
		t.Error("no root, nothing to refresh")
	}
	if pageFingerprint(broken, "broken") != "" {
		t.Error("no root, no fingerprint")
	}
}

func TestLegendIsUpdatedInPlaceAndOnlyIfItChanged(t *testing.T) {
	doc := drawio.NewDocument()
	page := doc.AddPage("view-v", "V")
	flat := map[string]*model.Element{"a": {Kind: "container", Title: "A"}}
	spec := model.Specification{Elements: map[string]model.ElementKind{"container": {Notation: "Container"}}}
	if !createLegend(page, "v", spec, minimalTemplates(t), map[string]bool{"a": true}, flat) {
		t.Fatal("the legend is created")
	}
	if createLegend(page, "v", spec, minimalTemplates(t), map[string]bool{"a": true}, flat) {
		t.Error("an unchanged legend is not rewritten")
	}
	spec.Elements["container"] = model.ElementKind{Notation: "Renamed container"}
	if !createLegend(page, "v", spec, minimalTemplates(t), map[string]bool{"a": true}, flat) {
		t.Error("a changed legend is rewritten")
	}
	if !strings.Contains(page.Root().SelectElement("object").SelectAttrValue("label", ""), "Renamed container") {
		t.Error("the new text is in the legend")
	}
}

func TestInfoBoxGeometryAndExtentsWithOddCells(t *testing.T) {
	doc := drawio.NewDocument()
	page := doc.AddPage("view-v", "V")
	root := page.Root()

	// A box without a cell, then one without a geometry, then a good one.
	noCell := root.CreateElement("object")
	noCell.CreateAttr("id", "nocell")
	noGeo := root.CreateElement("object")
	noGeo.CreateAttr("id", "nogeo")
	noGeo.CreateElement("mxCell")
	if _, _, _, _, ok := infoBoxGeometry(root, "nocell"); ok {
		t.Error("a box without a cell has no geometry")
	}
	if _, _, _, _, ok := infoBoxGeometry(root, "nogeo"); ok {
		t.Error("a box without a geometry has none")
	}
	if _, _, _, _, ok := infoBoxGeometry(root, "absent"); ok {
		t.Error("an absent box has none")
	}
	createInfoBox(root, "box", "l", 10, 20, 300)
	if x, y, w, h, ok := infoBoxGeometry(root, "box"); !ok || x != 10 || y != 20 || w != 300 || h != 120 {
		t.Errorf("geometry: %v %v %v %v %v", x, y, w, h, ok)
	}

	// A bare mxCell counts for the extents; something that is neither a cell nor has one does not.
	bare := root.CreateElement("mxCell")
	bare.CreateAttr("id", "bare")
	g := bare.CreateElement("mxGeometry")
	g.CreateAttr("x", "500")
	g.CreateAttr("y", "700")
	g.CreateAttr("width", "50")
	g.CreateAttr("height", "50")
	root.CreateElement("other")
	if computeMaxY(page) != 750 || computeContentWidth(page) != 550 {
		t.Errorf("extents: %v %v", computeMaxY(page), computeContentWidth(page))
	}
}

func TestExtractFillColor(t *testing.T) {
	styles := map[string]drawio.TemplateStyle{"a": {Style: "rounded=1;fillColor=#abc;"}, "b": {Style: "rounded=1;"}}
	if extractFillColor(styles, "a") != "#abc" || extractFillColor(styles, "b") != "#666666" || extractFillColor(styles, "c") != "#666666" {
		t.Error("fill colour: from the style, or the default grey")
	}
}
