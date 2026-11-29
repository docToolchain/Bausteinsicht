package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestArc42ContainerOverviewByPurpose (#652): the Container View of the
// architecture documentation packs about 24 containers and their relationships
// onto one page. A newcomer first sees an overview with the four groups of
// containers (the purposes of the four detail views), and the detail views follow.
func TestArc42ContainerOverviewByPurpose(t *testing.T) {
	root := findModuleRoot(t)
	model := readDoc(t, "src/docs/arc42/architecture.jsonc")
	groups := []string{"group-core", "group-io", "group-analysis", "group-evolution"}
	i := strings.Index(model, `"containers-overview"`)
	if i < 0 {
		t.Fatal("architecture.jsonc has no view containers-overview")
	}
	view := model[i : i+900]
	for _, g := range groups {
		if !strings.Contains(view, "bausteinsicht."+g) {
			t.Errorf("the overview view does not include %s", g)
		}
		if !regexp.MustCompile(`"` + g + `":\s*\{`).MatchString(model) {
			t.Errorf("the model has no element %s", g)
		}
	}
	// The groups are containers in the picture (a Go package group), but no Go
	// packages: the full Container View, which the drift check compares with the
	// packages, must not show them.
	full := model[strings.Index(model, `"containers": {`):]
	full = full[:strings.Index(full, `"description"`)]
	for _, g := range groups {
		if !strings.Contains(full, `"exclude"`) || !strings.Contains(full, `"bausteinsicht.`+g+`"`) {
			t.Errorf("the view containers must exclude bausteinsicht.%s", g)
		}
	}

	chapter := readDoc(t, "src/docs/arc42/chapters/05_building_block_view.adoc")
	overview := strings.Index(chapter, "architecture-containers-overview.svg")
	fullView := strings.Index(chapter, "architecture-containers.svg")
	if overview < 0 || fullView < 0 || overview > fullView {
		t.Errorf("chapter 5 must show the overview (%d) before the full Container View (%d)", overview, fullView)
	}
	if !strings.Contains(chapter, "containers-overview-elements.adoc") {
		t.Error("chapter 5 must include the element table of the overview")
	}

	svg, err := os.ReadFile(filepath.Join(root, "src", "docs", "images", "arc42", "architecture-containers-overview.svg"))
	if err != nil {
		t.Fatalf("the overview diagram is missing: %v", err)
	}
	for _, title := range []string{"Core", "Import", "Analysis", "Evolution"} {
		if !strings.Contains(string(svg), title) {
			t.Errorf("the overview diagram does not name the group %q", title)
		}
	}
}
