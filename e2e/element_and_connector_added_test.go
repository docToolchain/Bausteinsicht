package e2e

import (
	"strings"
	"testing"

	"github.com/beevik/etree"
)

// TestSyncImportsAShapeTogetherWithItsConnector (#773): a shape drawn in draw.io
// with a connector from an existing element is imported with its connector in
// one sync; the connector is not rejected for an endpoint that is new.
func TestSyncImportsAShapeTogetherWithItsConnector(t *testing.T) {
	bin := buildBinary(t)
	dir := t.TempDir()
	runCLI(t, bin, dir, "init")
	runCLI(t, bin, dir, "sync")
	model := dir + "/architecture.jsonc"
	before := relationshipCount(t, model)

	doc := etree.NewDocument()
	if err := doc.ReadFromFile(dir + "/architecture.drawio"); err != nil {
		t.Fatal(err)
	}
	var customer *etree.Element
	for _, o := range doc.FindElements("//diagram[1]//object") {
		if o.SelectAttrValue("bausteinsicht_id", "") == "customer" {
			customer = o
			break
		}
	}
	if customer == nil {
		t.Fatal("setup: no cell for the element customer")
	}
	root := customer.Parent()
	obj := root.CreateElement("object")
	obj.CreateAttr("id", "x1")
	obj.CreateAttr("label", "Brand New")
	obj.CreateAttr("bausteinsicht_id", "brandnew")
	obj.CreateAttr("bausteinsicht_kind", "container")
	cell := obj.CreateElement("mxCell")
	cell.CreateAttr("style", "rounded=1;")
	cell.CreateAttr("vertex", "1")
	cell.CreateAttr("parent", "1")
	geo := cell.CreateElement("mxGeometry")
	for k, v := range map[string]string{"x": "900", "y": "20", "width": "120", "height": "60", "as": "geometry"} {
		geo.CreateAttr(k, v)
	}
	edge := root.CreateElement("mxCell")
	edge.CreateAttr("id", "e1")
	edge.CreateAttr("value", "uses")
	edge.CreateAttr("style", "endArrow=block;")
	edge.CreateAttr("edge", "1")
	edge.CreateAttr("parent", "1")
	edge.CreateAttr("source", customer.SelectAttrValue("id", ""))
	edge.CreateAttr("target", "x1")
	edge.CreateElement("mxGeometry").CreateAttr("relative", "1")
	if err := doc.WriteToFile(dir + "/architecture.drawio"); err != nil {
		t.Fatal(err)
	}

	out := runCLI(t, bin, dir, "sync")
	if strings.Contains(out, "rejected") {
		t.Errorf("the connector to the new shape was rejected:\n%s", out)
	}
	if got := relationshipCount(t, model); got != before+1 {
		t.Errorf("relationships: %d before, %d after, want one more\n%s", before, got, out)
	}
	if out := runCLI(t, bin, dir, "validate"); !strings.Contains(out, "valid") {
		t.Errorf("validate after the import:\n%s", out)
	}
}
