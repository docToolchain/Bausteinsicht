package xmi_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/importer/xmi"
	"github.com/docToolchain/Bausteinsicht/internal/model"
)

const xmiHead = `<?xml version="1.0" encoding="UTF-8"?>
<xmi:XMI xmi:version="2.1" xmlns:xmi="http://www.omg.org/spec/XMI/20131001" xmlns:uml="http://www.omg.org/spec/UML/20131001">
  <uml:Model xmi:type="uml:Model" name="M" xmi:id="m">
`

const xmiTail = `
  </uml:Model>
</xmi:XMI>
`

func importXMI(t *testing.T, body string, kindMap map[string]string) (*importResult, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "model.xmi")
	if err := os.WriteFile(path, []byte(xmiHead+body+xmiTail), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := xmi.Import(path, kindMap)
	if err != nil {
		return nil, err
	}
	return &importResult{r.Model.Model, r.Warnings, len(r.Model.Relationships)}, nil
}

type importResult struct {
	model    map[string]model.Element
	warnings []string
	rels     int
}

func TestImport_StereotypesFromExtensionsAndDirectElements(t *testing.T) {
	path := filepath.Join(t.TempDir(), "model.xmi")
	src := xmiHead + `
    <packagedElement xmi:type="uml:Component" name="Billing" xmi:id="b">
      <xmi:Extension extender="EA"><stereotype name="Service"/></xmi:Extension>
    </packagedElement>
    <packagedElement xmi:type="uml:Component" name="Orders" xmi:id="o">
      <xmi:Extension extender="EA"><stereotype stereotype="database"/><other/></xmi:Extension>
    </packagedElement>
    <packagedElement xmi:type="uml:Component" name="Search" xmi:id="s">
      <stereotype name="queue"/>
    </packagedElement>
    <packagedElement xmi:type="uml:Component" name="Mail" xmi:id="m2">
      <stereotype stereotype="gateway"/>
    </packagedElement>
    <packagedElement xmi:type="uml:Component" name="Both" xmi:id="bo">
      <xmi:Extension extender="EA"><stereotype name="first"/></xmi:Extension>
      <stereotype name="second"/>
    </packagedElement>` + xmiTail
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := xmi.Import(path, map[string]string{"Service": "container"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"billing": "container", "orders": "database", "search": "queue", "mail": "gateway", "both": "first"}
	for id, kind := range want {
		if got := r.Model.Model[id].Kind; got != kind {
			t.Errorf("%s: kind %q, want %q", id, got, kind)
		}
	}
}

func TestImport_SkippedElementsAndRelationships(t *testing.T) {
	r, err := importXMI(t, `
    <packagedElement xmi:type="uml:Component" xmi:id="x1"/>
    <packagedElement name="Untyped" xmi:id="x2">
      <packagedElement xmi:type="uml:Component" name="Inner" xmi:id="x3"/>
    </packagedElement>
    <packagedElement xmi:type="uml:Component" name="A" xmi:id="a"/>
    <packagedElement xmi:type="uml:Dependency" name="no client" xmi:id="d0" supplier="a"/>
    <packagedElement xmi:type="uml:Dependency" name="lost client" xmi:id="d1" client="ghost" supplier="a"/>
    <packagedElement xmi:type="uml:Dependency" name="lost supplier" xmi:id="d2" client="a" supplier="ghost"/>`, nil)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(r.warnings, "\n")
	for _, want := range []string{`"Untyped" skipped: no xmi:type`, `client XMI ID "ghost" not found`, `supplier XMI ID "ghost" not found`} {
		if !strings.Contains(joined, want) {
			t.Errorf("no warning with %q:\n%s", want, joined)
		}
	}
	if r.rels != 0 {
		t.Errorf("no relationship can be imported: %d", r.rels)
	}
	if _, ok := r.model["a"]; !ok {
		t.Errorf("the element that is fine is imported: %v", r.model)
	}
}

func TestImport_BrokenAndMissingFiles(t *testing.T) {
	dir := t.TempDir()
	if _, err := xmi.Import(filepath.Join(dir, "missing.xmi"), nil); err == nil || !strings.Contains(err.Error(), "reading") {
		t.Errorf("a missing file: %v", err)
	}
	for name, body := range map[string]string{
		"cut inside an extension": xmiHead + `<packagedElement xmi:type="uml:Component" name="A" xmi:id="a"><xmi:Extension extender="EA"><stereotype name="x"/>`,
		"cut inside an element":   xmiHead + `<packagedElement xmi:type="uml:Component" name="A" xmi:id="a"><packagedElement xmi:type="uml:Component" name="B"`,
		"cut before the model":    `<?xml version="1.0"?><xmi:XMI xmlns:xmi="http://www.omg.org/spec/XMI/20131001"`,
		"nothing but a comment":   `<?xml version="1.0"?><!-- empty -->`,
	} {
		path := filepath.Join(dir, "broken.xmi")
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := xmi.Import(path, nil); err == nil {
			t.Errorf("%s must be an error", name)
		}
	}
}

func TestParseKindMap_IgnoresEmptyEntries(t *testing.T) {
	got, err := xmi.ParseKindMap("Service=container, ,Db=datastore,")
	if err != nil || got["Service"] != "container" || got["Db"] != "datastore" || len(got) != 2 {
		t.Errorf("kind map: %v %v", got, err)
	}
	if _, err := xmi.ParseKindMap("novalue"); err == nil {
		t.Error("an entry without = is an error")
	}
}
