package drawio

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDrawioSelfClose_PreservesCommentsAndCData guards that the space-before-"/>"
// transform only touches element tags, not "/>" that appears as content inside an
// XML comment or CDATA section (#849 review).
func TestDrawioSelfClose_PreservesCommentsAndCData(t *testing.T) {
	in := []byte("<root>\n" +
		"<mxCell id=\"0\"/>\n" +
		"<!-- a sample <br/> inside a comment -->\n" +
		"<![CDATA[ keep <x/> verbatim ]]>\n" +
		"<mxCell id=\"1\" parent=\"0\"/>\n" +
		"</root>")
	got := string(drawioSelfClose(in))

	for _, want := range []string{`<mxCell id="0" />`, `<mxCell id="1" parent="0" />`} {
		if !strings.Contains(got, want) {
			t.Errorf("element self-close not spaced (%q) in:\n%s", want, got)
		}
	}
	for _, keep := range []string{"<br/> inside a comment", "<x/> verbatim"} {
		if !strings.Contains(got, keep) {
			t.Errorf("comment/CDATA content was modified (lost %q) in:\n%s", keep, got)
		}
	}
}

// TestSaveDocument_DrawioByteCompatible is the golden round-trip: a file saved
// by draw.io, loaded and saved unchanged by Bausteinsicht, must come back
// byte-identical, so sync/watch does not fight the editor over whitespace and
// formatting in git diffs.
func TestSaveDocument_DrawioByteCompatible(t *testing.T) {
	ref := "../../templates/default.drawio"
	orig, err := os.ReadFile(ref)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := LoadDocument(ref)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "roundtrip.drawio")
	if err := SaveDocument(out, doc); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(got, orig) {
		return
	}
	ol := bytes.Split(orig, []byte("\n"))
	gl := bytes.Split(got, []byte("\n"))
	n := len(ol)
	if len(gl) < n {
		n = len(gl)
	}
	for i := 0; i < n; i++ {
		if !bytes.Equal(ol[i], gl[i]) {
			t.Fatalf("round-trip not byte-identical, first diff at line %d:\n orig: %q\n got : %q",
				i+1, string(ol[i]), string(gl[i]))
		}
	}
	t.Fatalf("round-trip not byte-identical: orig has %d lines, got %d", len(ol), len(gl))
}

// TestCreateElement_IDAttributeLast: draw.io writes the id attribute last on an
// <object> cell (bausteinsicht_id ... id). Bausteinsicht must do the same so a
// created cell does not flip attribute order against the editor on the next
// save.
func TestCreateElement_IDAttributeLast(t *testing.T) {
	doc := NewDocument()
	page := doc.AddPage("view-x", "X")
	if err := page.CreateElement(ElementData{ID: "shop.api", Kind: "container", Title: "API"}, "rounded=1;"); err != nil {
		t.Fatal(err)
	}
	obj := page.FindElement("shop.api")
	if obj == nil {
		t.Fatal("created object not found")
	}
	if len(obj.Attr) == 0 {
		t.Fatal("object has no attributes")
	}
	last := obj.Attr[len(obj.Attr)-1]
	if last.Key != "id" {
		keys := make([]string, len(obj.Attr))
		for i, a := range obj.Attr {
			keys[i] = a.Key
		}
		t.Errorf("last <object> attribute is %q, want \"id\"; order: %v", last.Key, keys)
	}
}
