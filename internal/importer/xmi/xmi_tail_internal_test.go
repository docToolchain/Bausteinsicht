package xmi

import (
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("read failed") }

func TestWin1252AndCharsetReader(t *testing.T) {
	if got := string(win1252ToUTF8([]byte{0x80, 'a', 0xE4})); got != "€aä" {
		t.Errorf("windows-1252: %q", got)
	}
	if _, err := charsetReader("windows-1252", failingReader{}); err == nil || !strings.Contains(err.Error(), "read failed") {
		t.Errorf("a failing reader: %v", err)
	}
}

func TestStereotypeAttrOfOtherElements(t *testing.T) {
	if got := stereotypeAttr(xml.StartElement{Name: xml.Name{Local: "other"}}); got != "" {
		t.Errorf("%q", got)
	}
}

func TestTitleCaseAndSanitize(t *testing.T) {
	if titleCase("") != "" || titleCase("élan") != "Élan" {
		t.Error("titleCase")
	}
	if sanitizeID("***") != fallbackKind {
		t.Errorf("a name of only special characters: %q", sanitizeID("***"))
	}
}

func TestImportOfAFileThatIsTooBigOrNotAFile(t *testing.T) {
	dir := t.TempDir()
	big := filepath.Join(dir, "big.xmi")
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxXMIFileSize + 1); err != nil { // a sparse file: no disk space is used
		t.Skip("cannot create a sparse file here:", err)
	}
	_ = f.Close()
	if _, err := Import(big, nil); err == nil || !strings.Contains(err.Error(), "exceeds XMI import limit") {
		t.Errorf("a file over the limit: %v", err)
	}
	if _, err := Import(dir, nil); err == nil || !strings.Contains(err.Error(), "reading") {
		t.Errorf("a directory: %v", err)
	}
}

func TestModelWithoutWrapperAndCollisionBelowAParent(t *testing.T) {
	const noWrapper = `<?xml version="1.0" encoding="UTF-8"?>
<xmi:XMI xmi:version="2.1" xmlns:xmi="http://www.omg.org/spec/XMI/20131001" xmlns:uml="http://www.omg.org/spec/UML/20131001">
  <packagedElement xmi:type="uml:Component" name="Top" xmi:id="t"/>
</xmi:XMI>`
	r, err := fromBytes([]byte(noWrapper), nil)
	if err != nil || r.Model.Model["top"].Kind == "" {
		t.Fatalf("elements directly below the root: %+v %v", r, err)
	}
	const collision = `<?xml version="1.0" encoding="UTF-8"?>
<xmi:XMI xmi:version="2.1" xmlns:xmi="http://www.omg.org/spec/XMI/20131001" xmlns:uml="http://www.omg.org/spec/UML/20131001">
  <uml:Model xmi:type="uml:Model" name="M" xmi:id="m">
    <packagedElement xmi:type="uml:Component" name="Parent" xmi:id="p">
      <packagedElement xmi:type="uml:Component" name="Child" xmi:id="c1"/>
      <packagedElement xmi:type="uml:Component" name="child" xmi:id="c2"/>
    </packagedElement>
  </uml:Model>
</xmi:XMI>`
	r, err = fromBytes([]byte(collision), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Model.Model["parent"].Children["child-2"]; !ok || len(r.Warnings) == 0 {
		t.Errorf("the second child gets a suffix: %+v %v", r.Model.Model["parent"].Children, r.Warnings)
	}
}
